package telemetry

import "testing"

func TestBuildMapsWallClockAndProjects(t *testing.T) {
	sync := Sync{VideoAt: 2.0, WallAt: 1_000_000} // recording was at 2.0 s when the wall clock read 1,000,000 ms
	cam := &CamSample{Loc: [3]float64{0, 0, 0}, Rot: [3]float64{0, 0, 0}, FOV: 90}
	var samples []Sample
	for i := 0; i < 10; i++ {
		samples = append(samples, Sample{
			Wall: 1_000_000 + float64(i)*100, Frame: 100 + i, Cam: cam,
			Ball: &Body{Loc: [3]float64{1000, 0, 0}, Vel: [3]float64{1000, 0, 0}},
			Cars: []Car{{Player: "me", Team: 0, Loc: [3]float64{1000, 1000, 0}}},
		})
	}
	touches := []Touch{{Wall: 1_000_350, Frame: 103, Player: "me"}, {Wall: 1_000_360, Frame: 103, Player: "me"}, {Wall: 999_000, Frame: 90, Player: "early"}}

	// Clip covers raw video 2.2 s .. 2.6 s, i.e. samples 2..6.
	sc := Build(samples, touches, sync, 2.2, 2.6, VideoInfo{Width: 1920, Height: 1080, FPS: 60}, ReplayInfo{AnchorFrame: 104})

	if len(sc.Frames) != 5 || sc.Frames[0].Frame != 102 || sc.Frames[0].T != 0 || sc.Frames[4].T != 0.4 {
		t.Fatalf("frames = %d, first %+v last %+v", len(sc.Frames), sc.Frames[0], sc.Frames[len(sc.Frames)-1])
	}
	b := sc.Frames[0].Ball
	if b.Screen.X != 0.5 || b.Screen.Y != 0.5 || !b.Screen.Visible || b.SpeedKPH != 36 {
		t.Errorf("ball = %+v, want centred, visible, 36 kph", b)
	}
	if c := sc.Frames[0].Cars[0].Screen; c.X < 1 || c.X > 1.02 || !c.Visible {
		t.Errorf("car screen = %+v, want centred just past the right edge, still visible", c)
	}
	if len(sc.Events) != 2 || sc.Events[0].Type != "touch" || sc.Events[0].T != 0.15 || sc.Events[1].Type != "anchor" || sc.Replay.AnchorT != 0.2 {
		t.Errorf("events = %+v anchor_t = %v", sc.Events, sc.Replay.AnchorT)
	}
	if len(sc.Players) != 1 || sc.Players[0].Name != "me" {
		t.Errorf("players = %+v", sc.Players)
	}
}

func TestCameraCuts(t *testing.T) {
	at := func(t float64, x float64) Frame {
		return Frame{T: t, Frame: int(t * 30), Camera: CameraFrame{Loc: [3]float64{x, 0, 0}}}
	}
	// A camera following a car (80 uu per sample) is not a cut; a 3600 uu jump is.
	frames := []Frame{at(0.0, 0), at(0.033, 80), at(0.066, 160), at(0.1, 3800), at(0.133, 3880)}
	cuts := cameraCuts(frames)
	if len(cuts) != 1 || cuts[0].Type != "camera_cut" || cuts[0].T != 0.1 {
		t.Errorf("cuts = %+v, want one camera_cut at 0.1", cuts)
	}
}
