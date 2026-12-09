package tools

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ShakedShitrit/replay-mcp/internal/clip"
	"github.com/ShakedShitrit/replay-mcp/internal/moment"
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
			"speed < 1 records native slow motion. Stage cosmetics, camera and replay_fx first. Uses OBS; takes about the clip's length in real time.",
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
}

func (d *Deps) recordClip(ctx context.Context, _ *mcp.CallToolRequest, a recordArgs) (*mcp.CallToolResult, any, error) {
	idx, err := d.Loader.Load(a.Replay)
	if err != nil {
		return nil, nil, err
	}
	start, end, anchor := a.StartFrame, a.EndFrame, a.AnchorFrame
	if end <= start {
		opt := moment.Options{Player: d.player(idx, a.Player), Pre: a.Pre, Post: a.Post}
		var w moment.Window
		switch {
		case a.Goal > 0:
			w, err = moment.ResolveGoal(idx, a.Goal, opt)
		case a.Clock != "":
			var c moment.Clock
			if c, err = moment.ParseClock(a.Clock); err == nil {
				var ws []moment.Window
				if ws, err = moment.Resolve(idx, c, opt); err == nil {
					w = ws[0]
				}
			}
		default:
			err = fmt.Errorf("give start_frame/end_frame, clock or goal")
		}
		if err != nil {
			return nil, nil, err
		}
		start, end, anchor = w.StartFrame, w.EndFrame, w.AnchorFrame
	}
	if a.Name != "" && !clip.SafeName(a.Name) {
		return nil, nil, fmt.Errorf("name must be a plain file name (letters, digits, space, _ - .), got %q", a.Name)
	}
	dir := idx.ReplayID
	if !clip.SafeName(dir) {
		dir = idx.Hash
	}
	rec := &clip.Recorder{
		Bridge: d.Bridge, OBS: d.OBS, FFmpeg: d.Config.FFmpegPath, Encoder: d.Config.Recorder.Encoder,
		Width: d.Config.Recorder.Width, Height: d.Config.Recorder.Height, FPS: d.Config.Recorder.FPS,
	}
	res, err := rec.Record(ctx, clip.Request{
		ReplayID: idx.ReplayID, ReplayPath: idx.Path, MapName: idx.MapName,
		StartFrame: start, EndFrame: end, AnchorFrame: anchor,
		Speed: a.Speed, CleanHUD: !a.KeepHUD, Name: a.Name,
		OutDir: filepath.Join(d.Config.Workspace, "clips", dir),
	})
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(res)
}
