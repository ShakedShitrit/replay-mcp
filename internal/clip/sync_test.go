package clip

import (
	"math"
	"testing"

	"github.com/ShakedShitrit/replay-mcp/internal/telemetry"
)

func TestMotionOnset(t *testing.T) {
	// 4-pixel grey frames: 12 identical, then moving.
	var data []byte
	for i := 0; i < 12; i++ {
		data = append(data, 50, 60, 70, 80)
	}
	data = append(data, 52, 63, 70, 80, 60, 60, 75, 90)
	diffs := frameDiffs(data, 4)
	if len(diffs) != 13 || diffs[0] != 0 || diffs[11] != 1.25 {
		t.Fatalf("diffs = %v", diffs)
	}
	if i, ok := motionOnset(diffs); !ok || i != 12 {
		t.Errorf("onset = %d, %v; want frame 12", i, ok)
	}
	if _, ok := motionOnset([]float64{0, 0, 0, 2, 2}); ok {
		t.Error("onset without a long enough still run")
	}
	// Held camera: a quiet resume (cars and ball only) after an encoder blip, then a cut.
	quiet := []float64{0.12, 0, 0.08, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0.06, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0.03, 0.12, 0.19, 0.05, 0.17, 18.4}
	if i, ok := motionOnset(quiet); !ok || i != 27 {
		t.Errorf("quiet onset = %d, %v; want frame 27 (the blip at 14 is not motion)", i, ok)
	}
}

func TestResumeWall(t *testing.T) {
	s := []telemetry.Sample{{Wall: 1, Frame: 7}, {Wall: 2, Frame: 7}, {Wall: 3, Frame: 8}}
	if w, ok := resumeWall(s); !ok || w != 3 {
		t.Errorf("resumeWall = %v, %v", w, ok)
	}
	if _, ok := resumeWall(s[:2]); ok {
		t.Error("resume found while paused")
	}
}

func TestSafeName(t *testing.T) {
	for _, s := range []string{"test_goal2_v7", "0123456789ABCDEF0123456789ABCDEF", "my clip.v2"} {
		if !SafeName(s) {
			t.Errorf("SafeName(%q) = false", s)
		}
	}
	for _, s := range []string{"", ".", "..", `..\x`, "../x", `C:\x`, "a/b", "a\x00b"} {
		if SafeName(s) {
			t.Errorf("SafeName(%q) = true", s)
		}
	}
}

func TestLagByMotion(t *testing.T) {
	const fps = 30.0
	// A camera with a few bursts of motion, seen by the video 0.9 s later.
	var ct, cv []float64
	for i := 0; i < 240; i++ {
		tt := float64(i) / 30
		ct = append(ct, tt)
		v := 0.0
		for _, b := range []float64{1.5, 3.2, 5.0, 6.1} {
			if tt > b && tt < b+0.5 {
				v = 100 + 40*math.Sin(tt*7)
			}
		}
		cv = append(cv, v)
	}
	vm := make([]float64, 270)
	for k := range vm {
		tv := (float64(k)+0.5)/fps - 0.9
		for i := range ct {
			if tv >= ct[i] && tv < ct[i]+1.0/30 {
				vm[k] = cv[i]
			}
		}
	}
	lag, peak, margin := lagByMotion(vm, fps, ct, cv, -0.6, 2.0)
	if math.Abs(lag-0.9) > 0.07 || peak < 0.8 || margin < 0.2 {
		t.Errorf("lag %.2f peak %.2f margin %.2f, want about 0.90 with a clear peak", lag, peak, margin)
	}
	// Nothing moving: no trustworthy answer.
	flat := make([]float64, 270)
	if _, p, _ := lagByMotion(flat, fps, ct, cv, -0.6, 2.0); p > 0.1 {
		t.Errorf("flat video gave correlation %.2f", p)
	}
}

func TestPictureFrozen(t *testing.T) {
	still := make([]float64, 100) // a main menu or a minimized window: nothing changes
	for i := range still {
		still[i] = 0.001
	}
	still[40] = 0.31 // one blip (a menu animation) does not make it a replay
	if !pictureFrozen(still) {
		t.Error("a picture with one blip should count as frozen")
	}
	playing := make([]float64, 100)
	for i := range playing {
		playing[i] = 0.001
		if i >= 30 {
			playing[i] = 0.8 // paused for the first 30 frames, then the replay plays
		}
	}
	if pictureFrozen(playing) {
		t.Error("a recording that plays for most of its length is not frozen")
	}
	if pictureFrozen(make([]float64, 5)) {
		t.Error("a very short series cannot be judged and must not be reported as frozen")
	}
}
