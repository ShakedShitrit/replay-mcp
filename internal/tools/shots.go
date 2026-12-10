package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ShakedShitrit/replay-mcp/internal/moment"
	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
	"github.com/ShakedShitrit/replay-mcp/internal/shots"
)

// RegisterShots adds the programmable camera: raw keyframe tracks and shot presets.
func RegisterShots(s *mcp.Server, d *Deps) {
	var names []string
	for _, p := range shots.Presets() {
		names = append(names, p.Name+" ("+p.Description+")")
	}
	mcp.AddTool(s, &mcp.Tool{
		Name: "shot_preset",
		Description: "Load a ready-made camera move for one moment of the open replay. Presets: " + strings.Join(names, "; ") + ". " +
			"Give the moment like record_clip (clock, goal, player, pre, post, or start_frame/end_frame). The camera follows the track until camera release/mode; " +
			"record_clip's `shot` does this for you and cleans up afterwards.",
	}, d.shotPreset)

	mcp.AddTool(s, &mcp.Tool{
		Name: "camera_track",
		Description: "Keyframed camera on the replay timeline, re-recorded identically at any speed. action: set (keys, interp) | get | clear. " +
			"keys: [{t: replay seconds, pos, look | rot {pitch,yaw,roll}, fov?, roll?}]; pos/look: {x,y,z} | \"ball\" | \"car:<player>\" | " +
			"{target: ball|car:<player>, offset: {x,y,z}, frame: world|heading (x forward, y right, z up)}. interp: linear | smooth (default) | spline.",
	}, d.cameraTrack)
}

// momentSpec is how tools name a moment: explicit frames, a goal number or a clock time.
type momentSpec struct {
	StartFrame, EndFrame, AnchorFrame int
	Clock                             string
	Goal                              int
	Player                            string
	Pre, Post                         float64
}

// resolvedMoment is a window in frames plus who the moment is about.
type resolvedMoment struct {
	Start, End, Anchor int
	Player             string
	Team               int
	BallAt             *replayfile.Vec3
}

func (d *Deps) resolveMoment(idx *replayfile.Index, m momentSpec) (resolvedMoment, error) {
	r := resolvedMoment{Start: m.StartFrame, End: m.EndFrame, Anchor: m.AnchorFrame, Player: d.player(idx, m.Player)}
	if r.End <= r.Start {
		opt := moment.Options{Player: r.Player, Pre: m.Pre, Post: m.Post}
		var w moment.Window
		var err error
		switch {
		case m.Goal > 0:
			w, err = moment.ResolveGoal(idx, m.Goal, opt)
		case m.Clock != "":
			var c moment.Clock
			if c, err = moment.ParseClock(m.Clock); err == nil {
				var ws []moment.Window
				if ws, err = moment.Resolve(idx, c, opt); err == nil {
					w = ws[0]
				}
			}
		default:
			err = fmt.Errorf("give start_frame/end_frame, clock or goal")
		}
		if err != nil {
			return r, err
		}
		r.Start, r.End, r.Anchor = w.StartFrame, w.EndFrame, w.AnchorFrame
		switch {
		case w.Goal != nil && w.Goal.Shot != nil:
			r.Player, r.Team, r.BallAt = w.Goal.Shot.Player, w.Goal.Shot.Team, &w.Goal.Shot.BallPos
		case w.Goal != nil:
			r.Player, r.Team = w.Goal.Scorer, w.Goal.Team
		case w.Touch != nil:
			r.Player, r.Team, r.BallAt = w.Touch.Player, w.Touch.Team, &w.Touch.BallPos
		case w.Player != "":
			r.Player = w.Player
		}
	}
	if r.Anchor <= r.Start || r.Anchor >= r.End {
		r.Anchor = (r.Start + r.End) / 2
	}
	if r.Player == "" {
		r.Player = d.player(idx, "me")
	}
	for _, p := range idx.Players {
		if strings.EqualFold(p.Name, r.Player) && p.Team >= 0 {
			r.Team = p.Team
		}
	}
	return r, nil
}

// buildShot makes the preset's track for a resolved moment.
func buildShot(idx *replayfile.Index, preset string, r resolvedMoment) (shots.Track, error) {
	m := shots.Moment{
		Start: idx.TimeAt(r.Start), Anchor: idx.TimeAt(r.Anchor), End: idx.TimeAt(r.End),
		Player: r.Player, Team: r.Team,
	}
	if r.BallAt != nil {
		m.BallAt = &shots.Vec{X: r.BallAt.X, Y: r.BallAt.Y, Z: r.BallAt.Z}
	}
	return shots.Build(preset, m)
}

type shotPresetArgs struct {
	Replay      string  `json:"replay" jsonschema:"replay name or path (must be the open replay)"`
	Preset      string  `json:"preset" jsonschema:"preset name"`
	StartFrame  int     `json:"start_frame,omitempty"`
	EndFrame    int     `json:"end_frame,omitempty"`
	AnchorFrame int     `json:"anchor_frame,omitempty"`
	Clock       string  `json:"clock,omitempty" jsonschema:"in-game clock like 2:13 or +0:45"`
	Goal        int     `json:"goal,omitempty" jsonschema:"goal number instead of clock"`
	Player      string  `json:"player,omitempty" jsonschema:"whose moment; \"me\" = whoever recorded the replay"`
	Pre         float64 `json:"pre,omitempty" jsonschema:"seconds before the anchor (default 5)"`
	Post        float64 `json:"post,omitempty" jsonschema:"seconds after the anchor (default 3)"`
}

func (d *Deps) shotPreset(ctx context.Context, _ *mcp.CallToolRequest, a shotPresetArgs) (*mcp.CallToolResult, any, error) {
	idx, err := d.Loader.Load(a.Replay)
	if err != nil {
		return nil, nil, err
	}
	r, err := d.resolveMoment(idx, momentSpec{a.StartFrame, a.EndFrame, a.AnchorFrame, a.Clock, a.Goal, a.Player, a.Pre, a.Post})
	if err != nil {
		return nil, nil, err
	}
	track, err := buildShot(idx, a.Preset, r)
	if err != nil {
		return nil, nil, err
	}
	return rawResult(d.call(ctx, 5*time.Second, "camera.track.set", track))
}

type cameraTrackArgs struct {
	Action string            `json:"action" jsonschema:"set, get or clear"`
	Keys   []json.RawMessage `json:"keys,omitempty" jsonschema:"keyframes for set"`
	Interp string            `json:"interp,omitempty" jsonschema:"linear, smooth or spline"`
}

func (d *Deps) cameraTrack(ctx context.Context, _ *mcp.CallToolRequest, a cameraTrackArgs) (*mcp.CallToolResult, any, error) {
	switch a.Action {
	case "set":
		p := map[string]any{"keys": a.Keys}
		if a.Interp != "" {
			p["interp"] = a.Interp
		}
		return rawResult(d.call(ctx, 5*time.Second, "camera.track.set", p))
	case "get":
		return rawResult(d.call(ctx, 5*time.Second, "camera.track.get", nil))
	case "clear":
		return rawResult(d.call(ctx, 5*time.Second, "camera.release", nil))
	default:
		return nil, nil, fmt.Errorf("unknown action %q", a.Action)
	}
}

// applyShot loads preset for r and returns a func that ends it and puts the
// camera back in the mode it was in.
func (d *Deps) applyShot(ctx context.Context, idx *replayfile.Index, preset string, r resolvedMoment) (func(), error) {
	track, err := buildShot(idx, preset, r)
	if err != nil {
		return nil, err
	}
	var cam struct {
		Mode string `json:"mode"`
	}
	if raw, err := d.call(ctx, 5*time.Second, "camera.get", nil); err == nil {
		_ = json.Unmarshal(raw, &cam)
	}
	if _, err := d.call(ctx, 5*time.Second, "camera.track.set", track); err != nil {
		return nil, err
	}
	return func() {
		bg := context.Background()
		_, _ = d.call(bg, 5*time.Second, "camera.release", nil)
		if cam.Mode != "" {
			_, _ = d.call(bg, 5*time.Second, "camera.mode", map[string]any{"mode": cam.Mode})
		}
	}, nil
}
