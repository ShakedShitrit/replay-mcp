package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
)

// RegisterLive adds the tools that drive Rocket League through the ReplayBridge plugin.
func RegisterLive(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "bridge_status",
		Description: "Check the connection to Rocket League (ReplayBridge plugin) and describe the open replay, if any. Call this first before live tools.",
	}, d.bridgeStatus)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "replay_open",
		Description: "Open a replay in Rocket League and wait until it is playing. Optionally start at `time` (replay seconds).",
	}, d.replayOpen)

	mcp.AddTool(s, &mcp.Tool{
		Name: "replay_control",
		Description: "Control playback of the open replay. action: info | play | pause | seek (time or frame) | speed (speed, 1 = normal, 0.25 = slow motion) | wait_until (time). " +
			"Seeks and waits reply once the playhead has arrived.",
	}, d.replayControl)

	mcp.AddTool(s, &mcp.Tool{
		Name: "replay_scan",
		Description: "Scan a replay in game (plays it through fast, ~1 min for a 5 min match) to learn the in-game clock at every frame, exact ball touches, shots and assists. " +
			"Needed once per replay before moment_resolve by clock; results are cached. Opens the replay first if needed.",
	}, d.replayScan)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "scene_snapshot",
		Description: "Everything at the playhead: clock, ball (position, velocity, speed), every car (player, team, position, rotation, velocity, boost, supersonic), players, camera pose and screen size. Units: Unreal units (1 uu = 1 cm), degrees.",
	}, d.sceneSnapshot)

	mcp.AddTool(s, &mcp.Tool{
		Name: "camera",
		Description: "Control the replay camera. action: get | modes | mode (mode) | set (location, rotation or look_at, fov, hold) | release | focus (player) | player_settings (player + fov/distance/height/pitch/stiffness/swivel_speed/transition_speed). " +
			"`set` switches to the free-fly camera and, with hold (default true), pins the pose every frame until release. Rotation is degrees {pitch, yaw, roll}.",
	}, d.camera)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "hud_set",
		Description: "Show or hide replay UI for clean capture: all (whole HUD incl. boost meter), replay_hud (timeline/controls), match_info (scoreboard), player_names (nameplates). Omit a field to leave it unchanged.",
	}, d.hudSet)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "player_rename",
		Description: "Change the displayed name of a player in the open replay (scoreboard and nameplate). Omit name to restore the original.",
	}, d.playerRename)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cvar",
		Description: "Read or set one BakkesMod cvar (escape hatch for settings the other tools don't cover). Omit value to read. Console commands can't be run.",
	}, d.cvar)
}

func (d *Deps) call(ctx context.Context, timeout time.Duration, method string, params any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out json.RawMessage
	if err := d.Bridge.Call(ctx, method, params, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func rawResult(raw json.RawMessage, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, err
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, nil, err
	}
	return jsonResult(v)
}

type noArgs struct{}

func (d *Deps) bridgeStatus(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	var ping struct {
		Version  string `json:"version"`
		InReplay bool   `json:"in_replay"`
	}
	raw, err := d.call(ctx, 5*time.Second, "bridge.ping", nil)
	if err != nil {
		return nil, nil, err
	}
	_ = json.Unmarshal(raw, &ping)
	out := map[string]any{"connected": true, "plugin_version": ping.Version, "in_replay": ping.InReplay}
	if ping.InReplay {
		if info, err := d.call(ctx, 5*time.Second, "replay.info", nil); err == nil {
			out["replay"] = json.RawMessage(info)
		}
	}
	return jsonResult(out)
}

type replayOpenArgs struct {
	Replay string  `json:"replay" jsonschema:"replay name or path"`
	Time   float64 `json:"time,omitempty" jsonschema:"start at this replay time in seconds (default 0)"`
}

func (d *Deps) replayOpen(ctx context.Context, _ *mcp.CallToolRequest, a replayOpenArgs) (*mcp.CallToolResult, any, error) {
	idx, err := d.Loader.Load(a.Replay)
	if err != nil {
		return nil, nil, err
	}
	res, err := d.openReplay(ctx, idx, a.Time)
	if err == nil {
		d.reapplyFX(ctx)
	}
	return rawResult(res, err)
}

// openReplay opens idx at replay time t. The game's start time is counted in
// frame/RecordFPS units, not replay seconds (frames are not evenly spaced), so
// t is converted through the frame table.
func (d *Deps) openReplay(ctx context.Context, idx *replayfile.Index, t float64) (json.RawMessage, error) {
	start := 0.0
	if t > 0 {
		start = float64(idx.FrameAt(t)) / idx.FPS
	}
	return d.call(ctx, 90*time.Second, "replay.open", map[string]any{
		"path": idx.Path, "time": start, "expected_id": idx.ReplayID, "timeout": 75,
	})
}

// ensureOpen opens idx at replay time t unless it is already the open replay.
func (d *Deps) ensureOpen(ctx context.Context, idx *replayfile.Index, t float64) error {
	if raw, err := d.call(ctx, 5*time.Second, "replay.info", nil); err == nil {
		var info struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &info) == nil && strings.EqualFold(info.ID, idx.ReplayID) {
			return nil
		}
	}
	_, err := d.openReplay(ctx, idx, t)
	return err
}

// openIndex loads the index of the replay currently open in the game.
func (d *Deps) openIndex(ctx context.Context) (*replayfile.Index, error) {
	raw, err := d.call(ctx, 5*time.Second, "replay.info", nil)
	if err != nil {
		return nil, err
	}
	var info struct {
		File string `json:"file"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, err
	}
	return d.Loader.Load(info.File)
}

type replayControlArgs struct {
	Action string   `json:"action" jsonschema:"info, play, pause, seek, speed or wait_until"`
	Time   *float64 `json:"time,omitempty" jsonschema:"replay seconds, for seek and wait_until"`
	Frame  *int     `json:"frame,omitempty" jsonschema:"replay frame, for seek"`
	Speed  float64  `json:"speed,omitempty" jsonschema:"playback speed for action=speed"`
}

func (d *Deps) replayControl(ctx context.Context, _ *mcp.CallToolRequest, a replayControlArgs) (*mcp.CallToolResult, any, error) {
	switch a.Action {
	case "info":
		return rawResult(d.call(ctx, 5*time.Second, "replay.info", nil))
	case "play", "pause":
		return rawResult(d.call(ctx, 5*time.Second, "replay.pause", map[string]any{"paused": a.Action == "pause"}))
	case "speed":
		if a.Speed <= 0 {
			return nil, nil, fmt.Errorf("speed must be > 0")
		}
		return rawResult(d.call(ctx, 5*time.Second, "replay.speed", map[string]any{"speed": a.Speed}))
	case "seek":
		p := map[string]any{}
		switch {
		case a.Frame != nil:
			p["frame"] = *a.Frame
		case a.Time != nil:
			// The plugin seeks by frame only.
			idx, err := d.openIndex(ctx)
			if err != nil {
				return nil, nil, err
			}
			p["frame"] = idx.FrameAt(*a.Time)
		default:
			return nil, nil, fmt.Errorf("seek needs time or frame")
		}
		res, err := d.call(ctx, 20*time.Second, "replay.seek", p)
		if err == nil {
			d.reapplyFX(ctx)
		}
		return rawResult(res, err)
	case "wait_until":
		if a.Time == nil {
			return nil, nil, fmt.Errorf("wait_until needs time")
		}
		return rawResult(d.call(ctx, 10*time.Minute, "replay.wait_until", map[string]any{"time": *a.Time, "timeout": 590}))
	default:
		return nil, nil, fmt.Errorf("unknown action %q", a.Action)
	}
}

type replayScanArgs struct {
	Replay string  `json:"replay" jsonschema:"replay name or path"`
	Speed  float64 `json:"speed,omitempty" jsonschema:"scan playback speed (default 4)"`
	Force  bool    `json:"force,omitempty" jsonschema:"rescan even if a cached scan exists"`
}

func (d *Deps) replayScan(ctx context.Context, _ *mcp.CallToolRequest, a replayScanArgs) (*mcp.CallToolResult, any, error) {
	idx, err := d.Loader.Load(a.Replay)
	if err != nil {
		return nil, nil, err
	}
	if idx.Scanned && !a.Force {
		return jsonResult(map[string]any{"cached": true, "index": scanSummary(idx)})
	}

	var info struct {
		ID string `json:"id"`
	}
	if raw, err := d.call(ctx, 5*time.Second, "replay.info", nil); err == nil {
		_ = json.Unmarshal(raw, &info)
	}
	if !strings.EqualFold(info.ID, idx.ReplayID) {
		if _, err := d.openReplay(ctx, idx, 0); err != nil {
			return nil, nil, fmt.Errorf("open replay for scan: %w", err)
		}
	}

	speed := a.Speed
	if speed <= 0 {
		speed = 4
	}
	// Real-time budget: replay length / speed, plus generous slack for loading and seeks.
	budget := time.Duration(idx.Duration/speed*float64(time.Second))*2 + 2*time.Minute
	raw, err := d.call(ctx, budget, "replay.scan", map[string]any{"speed": speed, "timeout": budget.Seconds() - 10})
	if err != nil {
		return nil, nil, err
	}
	var res struct {
		replayfile.Scan
		Diagnostics json.RawMessage `json:"diagnostics"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, nil, fmt.Errorf("decode scan: %w", err)
	}
	if err := idx.ApplyScan(&res.Scan); err != nil {
		return nil, nil, err
	}
	if err := d.Loader.SaveScan(idx.Hash, &res.Scan); err != nil {
		return nil, nil, fmt.Errorf("save scan: %w", err)
	}
	return jsonResult(map[string]any{"cached": false, "diagnostics": res.Diagnostics, "index": scanSummary(idx)})
}

// scanSummary is the index without per-frame data or the full touch list.
func scanSummary(idx *replayfile.Index) map[string]any {
	aerial := 0
	for _, t := range idx.Touches {
		if t.Aerial {
			aerial++
		}
	}
	return map[string]any{
		"replay": idx.Path, "map": idx.MapName, "duration": idx.Duration, "score": idx.Score,
		"goals": idx.Goals, "touches": len(idx.Touches), "aerial_touches": aerial,
		"clock_segments": len(idx.ClockSegments), "overtime_start": idx.OvertimeStart,
	}
}

func (d *Deps) sceneSnapshot(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	return rawResult(d.call(ctx, 5*time.Second, "scene.snapshot", nil))
}

type vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type rot struct {
	Pitch float64 `json:"pitch"`
	Yaw   float64 `json:"yaw"`
	Roll  float64 `json:"roll"`
}

type cameraArgs struct {
	Action   string  `json:"action" jsonschema:"get, modes, mode, set, release, focus or player_settings"`
	Mode     string  `json:"mode,omitempty" jsonschema:"camera mode name for action=mode (see action=modes)"`
	Location *vec3   `json:"location,omitempty" jsonschema:"camera position in Unreal units, for set"`
	Rotation *rot    `json:"rotation,omitempty" jsonschema:"camera rotation in degrees, for set"`
	LookAt   *vec3   `json:"look_at,omitempty" jsonschema:"aim at this world point instead of giving rotation, for set"`
	FOV      float64 `json:"fov,omitempty" jsonschema:"horizontal field of view in degrees"`
	Hold     *bool   `json:"hold,omitempty" jsonschema:"for set: keep re-applying the pose every frame (default true)"`
	Player   string  `json:"player,omitempty" jsonschema:"player name for focus and player_settings"`

	Distance        float64 `json:"distance,omitempty"`
	Height          float64 `json:"height,omitempty"`
	Pitch           float64 `json:"pitch,omitempty"`
	Stiffness       float64 `json:"stiffness,omitempty"`
	SwivelSpeed     float64 `json:"swivel_speed,omitempty"`
	TransitionSpeed float64 `json:"transition_speed,omitempty"`
}

func (d *Deps) camera(ctx context.Context, _ *mcp.CallToolRequest, a cameraArgs) (*mcp.CallToolResult, any, error) {
	const t = 5 * time.Second
	switch a.Action {
	case "get":
		return rawResult(d.call(ctx, t, "camera.get", nil))
	case "modes":
		return rawResult(d.call(ctx, t, "camera.modes", nil))
	case "mode":
		return rawResult(d.call(ctx, t, "camera.mode", map[string]any{"mode": a.Mode}))
	case "release":
		return rawResult(d.call(ctx, t, "camera.release", nil))
	case "focus":
		return rawResult(d.call(ctx, t, "camera.focus", map[string]any{"player": a.Player}))
	case "set":
		p := map[string]any{}
		if a.Location != nil {
			p["location"] = a.Location
		}
		if a.Rotation != nil {
			p["rotation"] = a.Rotation
		}
		if a.LookAt != nil {
			p["look_at"] = a.LookAt
		}
		if a.FOV > 0 {
			p["fov"] = a.FOV
		}
		if a.Hold != nil {
			p["hold"] = *a.Hold
		}
		if len(p) == 0 {
			return nil, nil, fmt.Errorf("set needs location, rotation, look_at or fov")
		}
		return rawResult(d.call(ctx, t, "camera.set", p))
	case "player_settings":
		p := map[string]any{"player": a.Player}
		for k, v := range map[string]float64{"fov": a.FOV, "distance": a.Distance, "height": a.Height, "pitch": a.Pitch,
			"stiffness": a.Stiffness, "swivel_speed": a.SwivelSpeed, "transition_speed": a.TransitionSpeed} {
			if v != 0 {
				p[k] = v
			}
		}
		return rawResult(d.call(ctx, t, "camera.player_settings", p))
	default:
		return nil, nil, fmt.Errorf("unknown action %q", a.Action)
	}
}

type hudArgs struct {
	All         *bool `json:"all,omitempty" jsonschema:"false hides the whole HUD (boost meter, scoreboard, everything); true shows it again"`
	ReplayHUD   *bool `json:"replay_hud,omitempty" jsonschema:"timeline and playback controls"`
	MatchInfo   *bool `json:"match_info,omitempty" jsonschema:"scoreboard / clock"`
	PlayerNames *bool `json:"player_names,omitempty" jsonschema:"nameplates above cars"`
}

func (d *Deps) hudSet(ctx context.Context, _ *mcp.CallToolRequest, a hudArgs) (*mcp.CallToolResult, any, error) {
	p := map[string]any{}
	if a.All != nil {
		p["all"] = *a.All
	}
	if a.ReplayHUD != nil {
		p["replay_hud"] = *a.ReplayHUD
	}
	if a.MatchInfo != nil {
		p["match_info"] = *a.MatchInfo
	}
	if a.PlayerNames != nil {
		p["player_names"] = *a.PlayerNames
	}
	return rawResult(d.call(ctx, 5*time.Second, "hud.set", p))
}

type renameArgs struct {
	Player string `json:"player" jsonschema:"current player name"`
	Name   string `json:"name,omitempty" jsonschema:"new display name; omit to restore"`
}

func (d *Deps) playerRename(ctx context.Context, _ *mcp.CallToolRequest, a renameArgs) (*mcp.CallToolResult, any, error) {
	return rawResult(d.call(ctx, 5*time.Second, "player.rename", map[string]any{"player": a.Player, "name": a.Name}))
}

type cvarArgs struct {
	Name  string  `json:"name" jsonschema:"cvar name"`
	Value *string `json:"value,omitempty" jsonschema:"new value; omit to read"`
}

func (d *Deps) cvar(ctx context.Context, _ *mcp.CallToolRequest, a cvarArgs) (*mcp.CallToolResult, any, error) {
	p := map[string]any{"name": a.Name}
	if a.Value != nil {
		p["value"] = *a.Value
	}
	return rawResult(d.call(ctx, 5*time.Second, "cvar", p))
}
