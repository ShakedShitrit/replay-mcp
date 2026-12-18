// Package clip records one replay window to a trimmed video plus a telemetry
// sidecar: stage the replay, record through OBS, sync game frames to video
// time, trim with ffmpeg.
package clip

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ShakedShitrit/replay-mcp/internal/bridge"
	"github.com/ShakedShitrit/replay-mcp/internal/obs"
	"github.com/ShakedShitrit/replay-mcp/internal/telemetry"
)

// Recorder holds what recording needs.
type Recorder struct {
	Bridge  *bridge.Client
	OBS     *obs.Client
	FFmpeg  string
	Encoder string // ffmpeg video encoder, e.g. h264_nvenc (falls back to libx264)
	Width   int
	Height  int
	FPS     int
}

// Request describes one clip.
type Request struct {
	ReplayID    string
	ReplayPath  string
	MapName     string
	StartFrame  int
	EndFrame    int
	AnchorFrame int
	// Speed is the replay playback speed while recording (0.25 = native slow motion).
	Speed float64
	// CleanHUD hides the replay HUD, scoreboard and nameplates while recording.
	CleanHUD bool
	// FX are Replay FX settings (the replay_fx names) applied after the seek, once the reloaded replay is
	// parked and paused. A reload resets them, and applying them while it loads is what we avoid (BUG-0001).
	FX map[string]any
	// MuteCvars are BakkesMod cvars that switch an on-screen overlay on (a plugin's indicator, say) and are set to 0
	// while recording, then put back. One that does not exist is ignored. The player's view shows the
	// "BALL CAM" label of the ReplayBallCam plugin (cvar indicator_enabled) that the clean HUD does not hide.
	MuteCvars []string
	// FocusPlayer puts the camera in that player's own view (player point of view) after the seek, once the
	// replay is parked; the camera mode is put back afterwards. Empty keeps the current camera.
	FocusPlayer string
	// PrerollFrames are played (and recorded, then trimmed) before StartFrame so cameras settle.
	PrerollFrames int
	OutDir        string
	Name          string
}

// Result points at the produced files.
type Result struct {
	Video     string   `json:"video"`
	Telemetry string   `json:"telemetry"`
	Meta      string   `json:"meta"`
	Duration  float64  `json:"duration"`
	Frames    int      `json:"telemetry_frames"`
	Touches   int      `json:"touches"`
	AnchorT   float64  `json:"anchor_t,omitempty"`
	SyncMs    float64  `json:"sync_uncertainty_ms"`
	RawFile   string   `json:"raw_recording"`
	Warnings  []string `json:"warnings,omitempty"`
}

type hudState struct {
	All         *bool `json:"all"`
	ReplayHUD   bool  `json:"replay_hud"`
	MatchInfo   bool  `json:"match_info"`
	PlayerNames bool  `json:"player_names"`
}

func (r *Recorder) call(ctx context.Context, d time.Duration, method string, params, out any) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return r.Bridge.Call(ctx, method, params, out)
}

// Record stages, records and trims one clip.
func (r *Recorder) Record(ctx context.Context, req Request) (res *Result, err error) {
	if req.EndFrame <= req.StartFrame {
		return nil, errors.New("end_frame must be after start_frame")
	}
	if req.Speed <= 0 {
		req.Speed = 1
	}
	if req.PrerollFrames <= 0 {
		req.PrerollFrames = 30
	}
	if err := os.MkdirAll(req.OutDir, 0o755); err != nil {
		return nil, err
	}

	// 1. The right replay must be open.
	var info struct {
		ID string `json:"id"`
	}
	_ = r.call(ctx, 5*time.Second, "replay.info", nil, &info)
	if !strings.EqualFold(info.ID, req.ReplayID) {
		if err := r.call(ctx, 90*time.Second, "replay.open", map[string]any{"path": req.ReplayPath, "expected_id": req.ReplayID, "timeout": 75}, nil); err != nil {
			return nil, fmt.Errorf("open replay: %w", err)
		}
	}

	// 2. Clean HUD (restored afterwards).
	var prevHUD hudState
	if req.CleanHUD {
		if err := r.call(ctx, 5*time.Second, "hud.set", map[string]any{}, &prevHUD); err == nil {
			_ = r.call(ctx, 5*time.Second, "hud.set", map[string]any{"all": false, "replay_hud": false, "match_info": false, "player_names": false}, nil)
			restore := map[string]any{"replay_hud": prevHUD.ReplayHUD, "match_info": prevHUD.MatchInfo, "player_names": prevHUD.PlayerNames}
			if prevHUD.All != nil {
				restore["all"] = *prevHUD.All
			}
			defer r.call(context.Background(), 5*time.Second, "hud.set", restore, nil)
		}
	}

	for _, name := range req.MuteCvars {
		var cv struct {
			Value string `json:"value"`
		}
		if err := r.call(ctx, 5*time.Second, "cvar", map[string]any{"name": name}, &cv); err != nil {
			continue // not installed
		}
		if err := r.call(ctx, 5*time.Second, "cvar", map[string]any{"name": name, "value": "0"}, nil); err == nil {
			prev := cv.Value
			defer r.call(context.Background(), 5*time.Second, "cvar", map[string]any{"name": name, "value": prev}, nil)
		}
	}

	// 3. Park just before the window, paused, at the recording speed.
	start := max(0, req.StartFrame-req.PrerollFrames)
	if err := r.call(ctx, 60*time.Second, "replay.seek", map[string]any{"frame": start, "pause": true}, nil); err != nil {
		return nil, fmt.Errorf("seek: %w", err)
	}
	if err := r.call(ctx, 5*time.Second, "replay.speed", map[string]any{"speed": req.Speed}, nil); err != nil {
		return nil, fmt.Errorf("speed: %w", err)
	}
	defer r.call(context.Background(), 5*time.Second, "replay.speed", map[string]any{"speed": 1}, nil)

	if len(req.FX) > 0 {
		if err := r.call(ctx, 15*time.Second, "fx.set", req.FX, nil); err != nil {
			return nil, fmt.Errorf("replay fx: %w", err)
		}
		time.Sleep(300 * time.Millisecond) // let the picture change before recording starts
	}

	if req.FocusPlayer != "" {
		var cam struct {
			Mode string `json:"mode"`
		}
		_ = r.call(ctx, 5*time.Second, "camera.get", nil, &cam)
		if err := r.call(ctx, 10*time.Second, "camera.focus", map[string]any{"player": req.FocusPlayer}, nil); err != nil {
			return nil, fmt.Errorf("player view of %q: %w", req.FocusPlayer, err)
		}
		defer func() {
			if cam.Mode != "" {
				_ = r.call(context.Background(), 5*time.Second, "camera.mode", map[string]any{"mode": cam.Mode}, nil)
			}
		}()
		time.Sleep(300 * time.Millisecond) // let the view settle before recording starts
	}

	// 3b. Freeze the camera while parked. Some Director shots (StadiumSide) keep
	// panning in real time while paused, which leaves no still frames for the
	// resume sync. The pose shown now is held and handed back right after resume.
	thaw := r.freezeCamera(ctx)

	// 4. Collect telemetry from here on (drop anything stale first).
	drain(r.Bridge.Events())
	collected := make(chan collectedEvents, 1)
	stopCollect := make(chan struct{})
	go collect(r.Bridge.Events(), stopCollect, collected)
	telemetryOn := false
	defer func() {
		if telemetryOn {
			_ = r.call(context.Background(), 5*time.Second, "telemetry.stop", nil, nil)
		}
	}()

	// 5. Record.
	sess, err := r.OBS.StartRecording(r.Width, r.Height, r.FPS)
	if err != nil {
		close(stopCollect)
		return nil, err
	}
	stopped := false
	defer func() {
		if !stopped {
			_, _ = sess.Stop()
		}
	}()
	time.Sleep(300 * time.Millisecond) // a little lead-in so the window never starts at the file's first frame
	if err := r.call(ctx, 5*time.Second, "telemetry.start", nil, nil); err != nil {
		close(stopCollect)
		return nil, fmt.Errorf("telemetry: %w", err)
	}
	telemetryOn = true

	// 6. Sync: bracket OBS's timecode between two plugin clock readings.
	sync, err := r.measureSync(ctx, sess)
	if err != nil {
		close(stopCollect)
		return nil, err
	}

	// 7. Play through the window.
	if err := r.call(ctx, 5*time.Second, "replay.pause", map[string]any{"paused": false}, nil); err != nil {
		close(stopCollect)
		thaw()
		return nil, fmt.Errorf("play: %w", err)
	}
	// After resume, so the first moving frame is still the resume itself.
	thaw()
	frames := req.EndFrame + 6 - start
	budget := time.Duration(float64(frames)/20/req.Speed*float64(time.Second)) + 30*time.Second
	waitErr := r.call(ctx, budget, "replay.wait_until", map[string]any{"frame": req.EndFrame + 6, "timeout": budget.Seconds()}, nil)
	_ = r.call(context.Background(), 5*time.Second, "replay.pause", map[string]any{"paused": true}, nil)
	_ = r.call(context.Background(), 5*time.Second, "telemetry.stop", nil, nil)
	telemetryOn = false
	time.Sleep(200 * time.Millisecond)
	raw, stopErr := sess.Stop()
	stopped = true
	close(stopCollect)
	ev := <-collected
	if waitErr != nil {
		return nil, fmt.Errorf("playback: %w", waitErr)
	}
	if stopErr != nil {
		return nil, stopErr
	}

	// 8. Pin video time on the resume (see sync.go); the OBS timecode misses the capture delay.
	var warnings []string
	obsSync := sync
	if err := waitStable(raw, 10*time.Second); err != nil {
		return nil, err
	}
	if err := r.checkPicture(ctx, raw); err != nil {
		return nil, err
	}
	syncErr := errors.New("telemetry never saw playback resume")
	if wall, ok := resumeWall(ev.samples); ok {
		var rs telemetry.Sync
		if rs, syncErr = r.locateResume(ctx, raw, wall, sync.VideoTime(wall)); syncErr == nil {
			sync = rs
		}
	}
	if syncErr != nil {
		// The paused picture was not still enough to see playback resume: align by camera motion instead.
		if cs, err := r.cameraSync(ctx, raw, ev.samples, sync); err == nil {
			warnings = append(warnings, fmt.Sprintf("resume sync failed (%v); aligned by camera motion instead (video is %+.2f s from the OBS timecode)", syncErr, cs.VideoAt-sync.VideoAt))
			sync = cs
		} else {
			warnings = append(warnings, "resume sync and camera-motion sync both failed, using the OBS timecode (the video is probably about a second behind the telemetry): "+syncErr.Error()+"; "+err.Error())
		}
	}

	// 9. Map the window onto the raw recording and trim.
	clipStart, ok1 := telemetry.FrameTime(ev.samples, sync, req.StartFrame)
	clipEnd, ok2 := telemetry.FrameTime(ev.samples, sync, req.EndFrame)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("telemetry did not cover frames %d-%d (%d samples)", req.StartFrame, req.EndFrame, len(ev.samples))
	}
	name := req.Name
	if name == "" {
		name = fmt.Sprintf("%s_%d-%d", shortID(req.ReplayID), req.StartFrame, req.EndFrame)
		if !SafeName(name) {
			name = fmt.Sprintf("clip_%d-%d", req.StartFrame, req.EndFrame)
		}
	}
	if !SafeName(name) {
		return nil, fmt.Errorf("invalid clip name %q", name)
	}
	base := filepath.Join(req.OutDir, name)
	video := base + ".mp4"
	if err := waitStable(raw, 10*time.Second); err != nil {
		return nil, err
	}
	trimWarnings, err := r.trim(ctx, raw, video, clipStart, clipEnd-clipStart)
	warnings = append(warnings, trimWarnings...)
	if err != nil {
		return nil, err
	}

	sc := telemetry.Build(ev.samples, ev.touches, sync, clipStart, clipEnd,
		telemetry.VideoInfo{File: filepath.Base(video), Width: r.Width, Height: r.Height, FPS: r.FPS, Duration: round(clipEnd - clipStart)},
		telemetry.ReplayInfo{ID: req.ReplayID, Path: req.ReplayPath, Map: req.MapName, StartFrame: req.StartFrame,
			EndFrame: req.EndFrame, AnchorFrame: req.AnchorFrame, Speed: req.Speed})
	data, err := sc.Marshal()
	if err != nil {
		return nil, err
	}
	res = &Result{
		Video: video, Telemetry: base + ".telemetry.json", Meta: base + ".meta.json",
		Duration: round(clipEnd - clipStart), Frames: len(sc.Frames), Touches: countTouches(sc.Events),
		AnchorT: sc.Replay.AnchorT, SyncMs: round(sync.Uncertainty), RawFile: raw, Warnings: warnings,
	}
	if err := os.WriteFile(res.Telemetry, data, 0o644); err != nil {
		return nil, err
	}
	meta, _ := json.MarshalIndent(map[string]any{"request": req, "result": res, "sync": sync, "obs_sync": obsSync,
		"capture_delay_ms": round((sync.VideoAt - obsSync.VideoTime(sync.WallAt)) * 1000), "recorded_at": time.Now().Format(time.RFC3339)}, "", " ")
	if err := os.WriteFile(res.Meta, meta, 0o644); err != nil {
		return nil, err
	}
	return res, nil
}

func (r *Recorder) measureSync(ctx context.Context, sess *obs.Session) (telemetry.Sync, error) {
	var best telemetry.Sync
	best.Uncertainty = math.Inf(1)
	for i := 0; i < 3; i++ {
		var a, b struct {
			Wall float64 `json:"wall"`
		}
		if err := r.call(ctx, 5*time.Second, "clock.now", nil, &a); err != nil {
			return best, err
		}
		tc, err := sess.Timecode()
		if err != nil {
			return best, err
		}
		if err := r.call(ctx, 5*time.Second, "clock.now", nil, &b); err != nil {
			return best, err
		}
		if half := (b.Wall - a.Wall) / 2; half < best.Uncertainty {
			best = telemetry.Sync{VideoAt: tc, WallAt: a.Wall + half, Uncertainty: half, Method: "obs_timecode"}
		}
	}
	return best, nil
}

// trim cuts [start, start+dur) out of raw into out, re-encoding for frame accuracy.
func (r *Recorder) trim(ctx context.Context, raw, out string, start, dur float64) ([]string, error) {
	var warnings []string
	encoders := []string{r.Encoder}
	if r.Encoder != "libx264" {
		encoders = append(encoders, "libx264")
	}
	var lastErr error
	for _, enc := range encoders {
		args := []string{"-y", "-hide_banner", "-loglevel", "error",
			"-ss", fmt.Sprintf("%.4f", start), "-i", raw, "-t", fmt.Sprintf("%.4f", dur),
			"-c:v", enc}
		if enc == "libx264" {
			args = append(args, "-preset", "medium", "-crf", "16")
		} else {
			args = append(args, "-preset", "p6", "-cq", "18", "-b:v", "0")
		}
		args = append(args, "-r", fmt.Sprint(r.FPS), "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", out)
		cmd := exec.CommandContext(ctx, r.FFmpeg, args...)
		outb, err := cmd.CombinedOutput()
		if err == nil {
			return warnings, nil
		}
		lastErr = fmt.Errorf("ffmpeg (%s): %v: %s", enc, err, strings.TrimSpace(string(outb)))
		warnings = append(warnings, lastErr.Error())
	}
	return warnings, lastErr
}

type collectedEvents struct {
	samples []telemetry.Sample
	touches []telemetry.Touch
}

func (c *collectedEvents) add(ev bridge.Event) {
	switch ev.Event {
	case "telemetry":
		var s telemetry.Sample
		if json.Unmarshal(ev.Data, &s) == nil {
			c.samples = append(c.samples, s)
		}
	case "touch":
		var t telemetry.Touch
		if json.Unmarshal(ev.Data, &t) == nil {
			c.touches = append(c.touches, t)
		}
	}
}

func countTouches(events []telemetry.Event) int {
	n := 0
	for _, e := range events {
		if e.Type == "touch" {
			n++
		}
	}
	return n
}

func collect(events <-chan bridge.Event, stop <-chan struct{}, out chan<- collectedEvents) {
	var c collectedEvents
	for {
		select {
		case ev := <-events:
			c.add(ev)
		case <-stop:
			// Pick up anything already queued.
			for {
				select {
				case ev := <-events:
					c.add(ev)
				default:
					out <- c
					return
				}
			}
		}
	}
}

func drain(events <-chan bridge.Event) {
	for {
		select {
		case <-events:
		default:
			return
		}
	}
}

// waitStable waits until OBS has finished writing the file.
func waitStable(path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last int64 = -1
	for time.Now().Before(deadline) {
		st, err := os.Stat(path)
		if err == nil && st.Size() > 0 && st.Size() == last {
			return nil
		}
		if err == nil {
			last = st.Size()
		}
		time.Sleep(250 * time.Millisecond)
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("recording file missing: %w", err)
	}
	return nil
}

// SafeName reports whether s can be used as a single file or folder name: letters,
// digits, space, '_', '-' and '.', no path separators and not "." or "..". Replay
// IDs come from .replay headers, which may be shared files, so they are checked too.
func SafeName(s string) bool {
	if s == "" || len(s) > 120 || strings.Trim(s, ".") == "" {
		return false
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(" _-.", r)
		if !ok {
			return false
		}
	}
	return true
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func round(f float64) float64 { return math.Round(f*1000) / 1000 }

// directorMode is the replay camera mode whose shots can keep panning while paused.
const directorMode = "Camera_Director"

// freezeCamera holds the camera at the pose it shows now and returns a func that
// hands it back to the mode it was in. Only the Director camera needs it: a held
// camera, a camera track (driven by replay time) or a player view is still while
// paused, and handing a player view back "by mode" would change it. Any camera the
// plugin can't read is left alone too.
func (r *Recorder) freezeCamera(ctx context.Context) (thaw func()) {
	var cam struct {
		Mode     string         `json:"mode"`
		Hold     bool           `json:"hold"`
		Track    bool           `json:"track"`
		FOV      float64        `json:"fov"`
		Location map[string]any `json:"location"`
		Rotation map[string]any `json:"rotation"`
	}
	if err := r.call(ctx, 5*time.Second, "camera.get", nil, &cam); err != nil || cam.Hold || cam.Track || cam.Mode != directorMode || cam.Location == nil {
		return func() {}
	}
	if err := r.call(ctx, 5*time.Second, "camera.set", map[string]any{
		"location": cam.Location, "rotation": cam.Rotation, "fov": cam.FOV, "hold": true,
	}, nil); err != nil {
		return func() {}
	}
	time.Sleep(300 * time.Millisecond) // let the switch to the held pose settle before recording
	return func() {
		bg := context.Background()
		_ = r.call(bg, 5*time.Second, "camera.release", nil, nil)
		if cam.Mode != "" {
			_ = r.call(bg, 5*time.Second, "camera.mode", map[string]any{"mode": cam.Mode}, nil)
		}
	}
}
