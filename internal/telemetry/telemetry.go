// Package telemetry turns the plugin's per-frame samples into the clip sidecar:
// every video frame's camera, ball and cars, with screen-space positions, so an
// editor (HyperFrames) can anchor zooms, masks and match cuts on real objects.
package telemetry

import (
	"cmp"
	"encoding/json"
	"math"
	"sort"

	"github.com/ShakedShitrit/replay-mcp/internal/camera"
)

// Sample is one plugin "telemetry" event.
type Sample struct {
	Wall  float64    `json:"wall"` // plugin wall clock, unix ms
	Frame int        `json:"frame"`
	Time  float64    `json:"time"`
	Speed float64    `json:"speed"`
	Clock int        `json:"clock"`
	Cam   *CamSample `json:"cam"`
	Ball  *Body      `json:"ball"`
	Cars  []Car      `json:"cars"`
}

// CamSample is the camera pose; rotation is [pitch, yaw, roll] in degrees, FOV horizontal.
type CamSample struct {
	Loc [3]float64 `json:"loc"`
	Rot [3]float64 `json:"rot"`
	FOV float64    `json:"fov"`
}

// Body is a moving object.
type Body struct {
	Loc    [3]float64 `json:"loc"`
	Vel    [3]float64 `json:"vel"`
	Hidden bool       `json:"hidden"`
	// Radius is the ball's size in uu (0 when not reported).
	Radius float64 `json:"radius,omitempty"`
}

// Car is one car in a sample.
type Car struct {
	Player     string     `json:"player"`
	Team       int        `json:"team"`
	Loc        [3]float64 `json:"loc"`
	Rot        [3]float64 `json:"rot"`
	Vel        [3]float64 `json:"vel"`
	Boost      float64    `json:"boost"`
	Supersonic bool       `json:"supersonic"`
	Ground     bool       `json:"ground"`
}

// Touch is one plugin "touch" event.
type Touch struct {
	Wall   float64    `json:"wall"`
	Frame  int        `json:"frame"`
	Player string     `json:"player"`
	Team   int        `json:"team"`
	Ball   [3]float64 `json:"ball"`
}

// Sync maps plugin wall-clock time onto recording time: video_t = VideoAt + (wall - WallAt)/1000.
type Sync struct {
	VideoAt float64 `json:"video_at"`
	WallAt  float64 `json:"wall_at"`
	// Uncertainty is ± milliseconds of the measurement bracket.
	Uncertainty float64 `json:"uncertainty_ms"`
	// Method is how it was measured: "marker" (flash found in the video) or "obs_timecode".
	Method string `json:"method,omitempty"`
}

// VideoTime converts a plugin wall time to seconds into the raw recording.
func (s Sync) VideoTime(wall float64) float64 { return s.VideoAt + (wall-s.WallAt)/1000 }

// Sidecar is clip.telemetry.json.
type Sidecar struct {
	Version int        `json:"version"`
	Video   VideoInfo  `json:"video"`
	Replay  ReplayInfo `json:"replay"`
	Players []Player   `json:"players"`
	Frames  []Frame    `json:"frames"`
	Events  []Event    `json:"events"`
	Notes   []string   `json:"notes,omitempty"`
}

// VideoInfo describes the trimmed clip.
type VideoInfo struct {
	File     string  `json:"file"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	FPS      int     `json:"fps"`
	Duration float64 `json:"duration"`
	Sync     Sync    `json:"sync"`
}

// ReplayInfo ties the clip to its source.
type ReplayInfo struct {
	ID          string  `json:"id"`
	Path        string  `json:"path"`
	Map         string  `json:"map"`
	StartFrame  int     `json:"start_frame"`
	EndFrame    int     `json:"end_frame"`
	AnchorFrame int     `json:"anchor_frame,omitempty"`
	AnchorT     float64 `json:"anchor_t,omitempty"` // clip seconds of the anchor (shot/goal)
	Speed       float64 `json:"speed"`
}

// Player is a static per-player record.
type Player struct {
	Name string `json:"name"`
	Team int    `json:"team"`
}

// Frame is one telemetry sample in clip time.
type Frame struct {
	T      float64     `json:"t"` // seconds into the clip
	Frame  int         `json:"frame"`
	Clock  int         `json:"clock"`
	Speed  float64     `json:"speed"`
	Camera CameraFrame `json:"camera"`
	Ball   *BallFrame  `json:"ball,omitempty"`
	Cars   []CarFrame  `json:"cars"`
}

// CameraFrame is the camera pose for one frame.
type CameraFrame struct {
	Loc [3]float64 `json:"loc"`
	Rot [3]float64 `json:"rot"`
	FOV float64    `json:"fov"`
}

// Screen is a projected point: x/y are 0–1 from the top-left.
type Screen struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Visible bool    `json:"visible"`
	R       float64 `json:"r,omitempty"`  // on-screen horizontal radius, pixels
	RY      float64 `json:"ry,omitempty"` // vertical radius (outlines stretch near the edges)
}

// BallFrame is the ball for one frame.
type BallFrame struct {
	Loc      [3]float64 `json:"loc"`
	SpeedKPH float64    `json:"speed_kph"`
	Screen   Screen     `json:"screen"`
	Hidden   bool       `json:"hidden,omitempty"`
}

// CarFrame is one car for one frame.
type CarFrame struct {
	Player     string     `json:"player"`
	Loc        [3]float64 `json:"loc"`
	Boost      float64    `json:"boost"`
	Supersonic bool       `json:"supersonic,omitempty"`
	OnGround   bool       `json:"on_ground,omitempty"`
	Screen     Screen     `json:"screen"`
}

// Event is something that happened in the clip.
type Event struct {
	T      float64 `json:"t"`
	Type   string  `json:"type"` // touch, anchor, camera_cut
	Player string  `json:"player,omitempty"`
	Team   int     `json:"team,omitempty"`
	Frame  int     `json:"frame"`
}

const (
	touchDedupe = 0.15 // seconds
	// A camera that moves further than this between two samples (about 1/30 s) has cut
	// to another shot (the Director camera does this); no car or ball-following camera does.
	cameraCutDistance = 1000.0 // uu
	ballRadius        = 92.75  // uu, standard ball; samples carry the real one
	carRadius         = 120.0  // uu, rough on-screen size of a car
)

// Build assembles the sidecar for the clip window [clipStart, clipEnd) in raw-video seconds.
func Build(samples []Sample, touches []Touch, sync Sync, clipStart, clipEnd float64, video VideoInfo, replay ReplayInfo) *Sidecar {
	sc := &Sidecar{Version: 1, Video: video, Replay: replay}
	seenPlayers := map[string]bool{}
	for _, s := range samples {
		t := sync.VideoTime(s.Wall) - clipStart
		if t < -0.001 || t > clipEnd-clipStart+0.001 || s.Cam == nil {
			continue
		}
		view := camera.View{
			Location: vec(s.Cam.Loc),
			Rotation: camera.Rotator{Pitch: s.Cam.Rot[0], Yaw: s.Cam.Rot[1], Roll: s.Cam.Rot[2]},
			FOV:      s.Cam.FOV, Width: video.Width, Height: video.Height,
		}
		f := Frame{
			T: round(t, 4), Frame: s.Frame, Clock: s.Clock, Speed: s.Speed,
			Camera: CameraFrame{Loc: round3(s.Cam.Loc), Rot: round3(s.Cam.Rot), FOV: round(s.Cam.FOV, 2)},
		}
		if s.Ball != nil {
			f.Ball = &BallFrame{
				Loc:      round3(s.Ball.Loc),
				SpeedKPH: round(length(s.Ball.Vel)*0.036, 1),
				Screen:   screen(view.Project(vec(s.Ball.Loc), cmp.Or(s.Ball.Radius, ballRadius))),
				Hidden:   s.Ball.Hidden,
			}
		}
		for _, c := range s.Cars {
			if !seenPlayers[c.Player] {
				seenPlayers[c.Player] = true
				sc.Players = append(sc.Players, Player{Name: c.Player, Team: c.Team})
			}
			f.Cars = append(f.Cars, CarFrame{
				Player: c.Player, Loc: round3(c.Loc), Boost: round(c.Boost, 3),
				Supersonic: c.Supersonic, OnGround: c.Ground,
				Screen: screen(view.Project(vec(c.Loc), carRadius)),
			})
		}
		sc.Frames = append(sc.Frames, f)
	}
	sc.Events = append(sc.Events, cameraCuts(sc.Frames)...)
	lastTouch := map[string]float64{}
	for _, tc := range touches {
		t := sync.VideoTime(tc.Wall) - clipStart
		if t < 0 || t > clipEnd-clipStart {
			continue
		}
		// The game's hit event fires several times per contact; keep one per player per 0.15 s.
		if last, ok := lastTouch[tc.Player]; ok && t-last < touchDedupe {
			continue
		}
		lastTouch[tc.Player] = t
		sc.Events = append(sc.Events, Event{T: round(t, 4), Type: "touch", Player: tc.Player, Team: tc.Team, Frame: tc.Frame})
	}
	if replay.AnchorFrame > 0 {
		if t, ok := FrameTime(samples, sync, replay.AnchorFrame); ok && t >= clipStart && t <= clipEnd {
			sc.Replay.AnchorT = round(t-clipStart, 4)
			sc.Events = append(sc.Events, Event{T: sc.Replay.AnchorT, Type: "anchor", Frame: replay.AnchorFrame})
		}
	}
	sort.SliceStable(sc.Events, func(i, j int) bool { return sc.Events[i].T < sc.Events[j].T })
	return sc
}

// cameraCuts finds the samples where the camera jumped to another shot. The plugin
// reports the new camera a couple of video frames before the game draws it, so the
// screen positions in the sidecar are wrong from the cut's t for about 0.1 s.
func cameraCuts(frames []Frame) []Event {
	var out []Event
	for i := 1; i < len(frames); i++ {
		if length(sub3(frames[i].Camera.Loc, frames[i-1].Camera.Loc)) > cameraCutDistance {
			out = append(out, Event{T: frames[i].T, Type: "camera_cut", Frame: frames[i].Frame})
		}
	}
	return out
}

func sub3(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

// FrameTime returns the raw-video time of the first sample at or after `frame`.
func FrameTime(samples []Sample, sync Sync, frame int) (float64, bool) {
	for _, s := range samples {
		if s.Frame >= frame {
			return sync.VideoTime(s.Wall), true
		}
	}
	return 0, false
}

// Marshal renders the sidecar as compact JSON.
func (s *Sidecar) Marshal() ([]byte, error) { return json.Marshal(s) }

func screen(p camera.ScreenPoint) Screen {
	return Screen{X: round(p.X, 4), Y: round(p.Y, 4), Visible: p.Visible, R: round(p.RadiusPx, 1), RY: round(p.RadiusYPx, 1)}
}

func vec(v [3]float64) camera.Vec3 { return camera.Vec3{X: v[0], Y: v[1], Z: v[2]} }

func length(v [3]float64) float64 { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }

func round(f float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(f*p) / p
}

func round3(v [3]float64) [3]float64 {
	return [3]float64{round(v[0], 1), round(v[1], 1), round(v[2], 1)}
}
