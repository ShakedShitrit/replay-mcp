package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ShakedShitrit/replay-mcp/internal/clip"
)

// RegisterCapture adds OBS-backed tools: status, preview screenshots and clip recording.
func RegisterCapture(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "obs_status",
		Description: "Check OBS: reachable, version, recording state, and whether replay-mcp's capture scene exists (creates it when setup=true).",
	}, d.obsStatus)

	mcp.AddTool(s, &mcp.Tool{
		Name: "preview_frame",
		Description: "Screenshot of what Rocket League currently shows (through OBS), returned as an image so you can judge framing, cosmetics and FX before recording. " +
			"Optionally seeks to `frame` first (paused).",
	}, d.previewFrame)

	mcp.AddTool(s, &mcp.Tool{
		Name: "record_clip",
		Description: "Record one moment of a replay to an MP4 plus a telemetry sidecar (.telemetry.json: per-frame camera, ball and car positions with screen-space x/y, touch and anchor events) for editing in HyperFrames. " +
			"Give the window as start_frame/end_frame, or as a moment like moment_resolve (clock, goal, player, pre, post). " +
			"speed < 1 records native slow motion. shot applies a camera preset for the clip; pov puts the camera in a player's own view instead. Stage cosmetics, camera and replay_fx first. Uses OBS; takes about the clip's length in real time.",
	}, d.recordClip)
}

type obsStatusArgs struct {
	Setup bool `json:"setup,omitempty" jsonschema:"create the replay-mcp scene and Rocket League capture if missing"`
}

func (d *Deps) obsStatus(ctx context.Context, _ *mcp.CallToolRequest, a obsStatusArgs) (*mcp.CallToolResult, any, error) {
	if a.Setup {
		if err := d.OBS.EnsureScene(); err != nil {
			return nil, nil, err
		}
	}
	st, err := d.OBS.GetStatus()
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(st)
}

type previewArgs struct {
	Frame *int `json:"frame,omitempty" jsonschema:"seek to this frame (paused) before the screenshot"`
	Width int  `json:"width,omitempty" jsonschema:"image width in pixels (default 1280)"`
}

func (d *Deps) previewFrame(ctx context.Context, _ *mcp.CallToolRequest, a previewArgs) (*mcp.CallToolResult, any, error) {
	if a.Frame != nil {
		if _, err := d.call(ctx, 60*time.Second, "replay.seek", map[string]any{"frame": *a.Frame, "pause": true}); err != nil {
			return nil, nil, err
		}
		d.reapplyFX(ctx)
		time.Sleep(150 * time.Millisecond) // let a frame render after the seek
	}
	png, err := d.OBS.Screenshot(a.Width)
	if err != nil {
		return nil, nil, err
	}
	caption := "current frame"
	if a.Frame != nil {
		caption = fmt.Sprintf("frame %d", *a.Frame)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.ImageContent{Data: png, MIMEType: "image/png"},
		&mcp.TextContent{Text: caption},
	}}, nil, nil
}

type recordArgs struct {
	Replay      string  `json:"replay" jsonschema:"replay name or path"`
	StartFrame  int     `json:"start_frame,omitempty"`
	EndFrame    int     `json:"end_frame,omitempty"`
	AnchorFrame int     `json:"anchor_frame,omitempty" jsonschema:"the key frame (shot/goal), marked in the sidecar"`
	Clock       string  `json:"clock,omitempty" jsonschema:"in-game clock like 2:13 or +0:45 (needs a scan)"`
	Goal        int     `json:"goal,omitempty" jsonschema:"goal number instead of clock"`
	Player      string  `json:"player,omitempty" jsonschema:"prefer this player's moment; \"me\" = whoever recorded the replay"`
	Pre         float64 `json:"pre,omitempty" jsonschema:"seconds before the anchor (default 5)"`
	Post        float64 `json:"post,omitempty" jsonschema:"seconds after the anchor (default 3)"`
	Speed       float64 `json:"speed,omitempty" jsonschema:"playback speed while recording; 0.5 or 0.25 = slow motion (default 1)"`
	KeepHUD     bool    `json:"keep_hud,omitempty" jsonschema:"keep scoreboard, nameplates and replay controls visible"`
	Name        string  `json:"name,omitempty" jsonschema:"file name (without extension)"`
	POV         string  `json:"pov,omitempty" jsonschema:"player point of view: scorer (whoever the moment is about), me, or a player name. Alternative to shot; the usual look for text-behind-car clips"`
	Shot        string  `json:"shot,omitempty" jsonschema:"camera preset for this clip (see shot_preset); default keeps the current camera"`
	Matte       bool    `json:"matte,omitempty" jsonschema:"also record the same moment with the green screen on (saved as <name>_green) for keying cars and ball out of the scene; needs name"`
}

func (d *Deps) recordClip(ctx context.Context, _ *mcp.CallToolRequest, a recordArgs) (*mcp.CallToolResult, any, error) {
	idx, err := d.Loader.Load(a.Replay)
	if err != nil {
		return nil, nil, err
	}
	r, err := d.resolveMoment(idx, momentSpec{a.StartFrame, a.EndFrame, a.AnchorFrame, a.Clock, a.Goal, a.Player, a.Pre, a.Post})
	if err != nil {
		return nil, nil, err
	}
	if a.POV != "" && a.Shot != "" {
		return nil, nil, fmt.Errorf("pov and shot are alternatives: pick one")
	}
	focus := ""
	switch strings.ToLower(strings.TrimSpace(a.POV)) {
	case "":
	case "scorer":
		focus = r.Player
	default:
		focus = d.player(idx, strings.TrimSpace(a.POV))
	}
	if a.Matte && a.Name == "" {
		return nil, nil, fmt.Errorf("matte needs a name: the green pass is saved as <name>_green")
	}
	if a.Name != "" && !clip.SafeName(a.Name) {
		return nil, nil, fmt.Errorf("name must be a plain file name (letters, digits, space, _ - .), got %q", a.Name)
	}
	dir := idx.ReplayID
	if !clip.SafeName(dir) {
		dir = idx.Hash
	}
	if a.Shot != "" {
		// The preset is loaded into the open replay, so it has to be open first.
		if err := d.ensureOpen(ctx, idx, idx.TimeAt(max(0, r.Start-30))); err != nil {
			return nil, nil, fmt.Errorf("open replay: %w", err)
		}
		endShot, err := d.applyShot(ctx, idx, a.Shot, r)
		if err != nil {
			return nil, nil, err
		}
		defer endShot()
	}
	rec := &clip.Recorder{
		Bridge: d.Bridge, OBS: d.OBS, FFmpeg: d.Config.FFmpegPath, Encoder: d.Config.Recorder.Encoder,
		Width: d.Config.Recorder.Width, Height: d.Config.Recorder.Height, FPS: d.Config.Recorder.FPS,
	}
	req := clip.Request{
		ReplayID: idx.ReplayID, ReplayPath: idx.Path, MapName: idx.MapName,
		StartFrame: r.Start, EndFrame: r.End, AnchorFrame: r.Anchor,
		Speed: a.Speed, CleanHUD: !a.KeepHUD, Name: a.Name, FX: d.fxSnapshot(), FocusPlayer: focus,
		OutDir: filepath.Join(d.Config.Workspace, "clips", dir),
	}
	if !a.KeepHUD {
		req.MuteCvars = []string{"indicator_enabled"} // ReplayBallCam's "BALL CAM" label
	}
	res, err := rec.Record(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	if !a.Matte {
		return jsonResult(res)
	}
	green, err := d.recordGreenPass(ctx, rec, req)
	if err != nil {
		return nil, nil, fmt.Errorf("the normal pass was recorded (%s) but the green pass failed: %w", res.Video, err)
	}
	return jsonResult(map[string]any{
		"normal": res,
		"green":  green,
		"next":   "key the green clip into a transparent matte (rl-effects skill: scripts/make-matte.mjs), then layer normal, your graphics, matte",
	})
}

// recordGreenPass records req again with the Replay FX green screen on, as <name>_green, and
// puts the green screen back as it was. The camera must be deterministic for the two passes
// to line up, which is why the matte option is meant for presets, held cameras and tracks.
func (d *Deps) recordGreenPass(ctx context.Context, rec *clip.Recorder, req clip.Request) (*clip.Result, error) {
	var fx map[string]struct {
		Value any `json:"value"` // a name for list controls, a number for sliders
	}
	raw, err := d.call(ctx, 15*time.Second, "fx.get", nil)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		return nil, err
	}
	prev, _ := fx["green_screen"].Value.(string)
	if prev == "" {
		prev = "None"
	}
	// The green screen is applied inside Record, after its seek, once the replay is parked; and put back after.
	defer d.call(context.Background(), 15*time.Second, "fx.set", map[string]any{"green_screen": prev})
	fxs := map[string]any{}
	for k, v := range req.FX {
		fxs[k] = v
	}
	fxs["green_screen"] = "Green"
	req.FX = fxs
	req.Name += "_green"
	return rec.Record(ctx, req)
}
