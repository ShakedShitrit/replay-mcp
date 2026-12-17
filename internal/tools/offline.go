// Package tools registers replay-mcp's MCP tools.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ShakedShitrit/replay-mcp/internal/bridge"
	"github.com/ShakedShitrit/replay-mcp/internal/config"
	"github.com/ShakedShitrit/replay-mcp/internal/moment"
	"github.com/ShakedShitrit/replay-mcp/internal/obs"
	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
)

// Deps are the shared services tools use.
type Deps struct {
	Config *config.Config
	Loader *replayfile.Loader
	Bridge *bridge.Client
	OBS    *obs.Client

	fxMu sync.Mutex
	fx   map[string]any // Replay FX the caller set; re-applied after reloads, see reapplyFX
}

// RegisterOffline adds the tools that work from .replay files alone, without the game running.
func RegisterOffline(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "replay_list",
		Description: "List saved Rocket League replays in the demos folder, newest first. Use the returned name or path as the `replay` argument of other tools.",
	}, d.replayList)

	mcp.AddTool(s, &mcp.Tool{
		Name: "replay_index",
		Description: "Summarise a replay from its file header (no game needed): map, date, duration, score, player stats and every goal with frame, scorer and approximate time. " +
			"If the replay was scanned in game (scanned=true), goals also carry the in-game clock, the shot touch and assister, and aerial touches are listed. " +
			"Clocks are the in-game clock: \"2:13\" remaining, \"+0:45\" into overtime. Times are replay seconds.",
	}, d.replayIndex)

	mcp.AddTool(s, &mcp.Tool{
		Name: "moment_resolve",
		Description: "Turn a moment reference into an exact replay time window to stage and record. Give `clock` as shown in game (\"2:13\", \"+0:45\" for overtime) or `goal` as the goal number. " +
			"`clock` needs the replay scanned in game first; `goal` works offline. " +
			"Returns candidate windows best-first: goals in that clock second win, then touches by `player`, then other touches. The anchor is the shot touch for goals.",
	}, d.momentResolve)

	mcp.AddTool(s, &mcp.Tool{
		Name: "replay_find_moments",
		Description: "Scan replays for montage-worthy moments and rank them: double_touch_goal, aerial_goal, double_touch, high_aerial, goal, aerial. " +
			"Filter by `player` (a name, or \"me\" for whoever recorded each replay) and `kinds`. Defaults to the 10 newest replays.",
	}, d.findMoments)
}

type replayListArgs struct {
	Limit int `json:"limit,omitempty" jsonschema:"max replays to return (default 25)"`
}

func (d *Deps) replayList(ctx context.Context, _ *mcp.CallToolRequest, a replayListArgs) (*mcp.CallToolResult, any, error) {
	files, err := d.Loader.List()
	if err != nil {
		return nil, nil, fmt.Errorf("list %s: %w", d.Config.DemosDir, err)
	}
	if a.Limit <= 0 {
		a.Limit = 25
	}
	total := len(files)
	if len(files) > a.Limit {
		files = files[:a.Limit]
	}
	return jsonResult(map[string]any{"demos_dir": d.Config.DemosDir, "total": total, "replays": files})
}

type replayIndexArgs struct {
	Replay      string `json:"replay" jsonschema:"replay name (file name without .replay) or full path"`
	AllTouches  bool   `json:"all_touches,omitempty" jsonschema:"include every detected touch, not just aerial ones"`
	ClockDetail bool   `json:"clock_detail,omitempty" jsonschema:"include raw clock segments"`
}

func (d *Deps) replayIndex(ctx context.Context, _ *mcp.CallToolRequest, a replayIndexArgs) (*mcp.CallToolResult, any, error) {
	idx, err := d.Loader.Load(a.Replay)
	if err != nil {
		return nil, nil, err
	}
	s := idx.Summary()
	if !a.AllTouches {
		var aerial []replayfile.Touch
		for _, t := range s.Touches {
			if t.Aerial {
				aerial = append(aerial, t)
			}
		}
		s.Touches = aerial
	}
	if !a.ClockDetail {
		s.ClockSegments = nil
	}
	return jsonResult(s)
}

type momentResolveArgs struct {
	Replay string  `json:"replay" jsonschema:"replay name or path"`
	Clock  string  `json:"clock,omitempty" jsonschema:"in-game clock, e.g. 2:13 or +0:45 for overtime"`
	Goal   int     `json:"goal,omitempty" jsonschema:"goal number (1-based), instead of clock"`
	Player string  `json:"player,omitempty" jsonschema:"prefer events by this player; \"me\" = whoever recorded the replay"`
	Pre    float64 `json:"pre,omitempty" jsonschema:"seconds before the anchor (default 5)"`
	Post   float64 `json:"post,omitempty" jsonschema:"seconds after the anchor (default 3)"`
	Slack  int     `json:"slack,omitempty" jsonschema:"also match clock values this many seconds away (default 0)"`
}

func (d *Deps) momentResolve(ctx context.Context, _ *mcp.CallToolRequest, a momentResolveArgs) (*mcp.CallToolResult, any, error) {
	idx, err := d.Loader.Load(a.Replay)
	if err != nil {
		return nil, nil, err
	}
	opt := moment.Options{Player: d.player(idx, a.Player), Pre: a.Pre, Post: a.Post, Slack: a.Slack}
	if a.Goal > 0 {
		w, err := moment.ResolveGoal(idx, a.Goal, opt)
		if err != nil {
			return nil, nil, err
		}
		return jsonResult(map[string]any{"replay": idx.Path, "windows": []moment.Window{w}})
	}
	if a.Clock == "" {
		return nil, nil, fmt.Errorf("give either clock or goal")
	}
	c, err := moment.ParseClock(a.Clock)
	if err != nil {
		return nil, nil, err
	}
	ws, err := moment.Resolve(idx, c, opt)
	if err != nil {
		return nil, nil, err
	}
	if len(ws) > 5 {
		ws = ws[:5]
	}
	return jsonResult(map[string]any{"replay": idx.Path, "clock": c.String(), "windows": ws})
}

type findMomentsArgs struct {
	Replays []string `json:"replays,omitempty" jsonschema:"replay names or paths; empty scans the newest replays"`
	Newest  int      `json:"newest,omitempty" jsonschema:"when replays is empty, how many newest replays to scan (default 10)"`
	Player  string   `json:"player,omitempty" jsonschema:"only moments by this player; \"me\" = whoever recorded each replay"`
	Kinds   []string `json:"kinds,omitempty" jsonschema:"filter: goal, aerial_goal, double_touch, double_touch_goal, high_aerial, aerial"`
	Limit   int      `json:"limit,omitempty" jsonschema:"max candidates to return (default 20)"`
}

func (d *Deps) findMoments(ctx context.Context, _ *mcp.CallToolRequest, a findMomentsArgs) (*mcp.CallToolResult, any, error) {
	refs := a.Replays
	if len(refs) == 0 {
		files, err := d.Loader.List()
		if err != nil {
			return nil, nil, err
		}
		if a.Newest <= 0 {
			a.Newest = 10
		}
		for i := 0; i < len(files) && i < a.Newest; i++ {
			refs = append(refs, files[i].Path)
		}
	}
	for _, k := range a.Kinds {
		if !contains(moment.Kinds, k) {
			return nil, nil, fmt.Errorf("unknown kind %q (valid: %s)", k, strings.Join(moment.Kinds, ", "))
		}
	}
	var all []moment.Candidate
	failed := map[string]string{}
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		idx, err := d.Loader.Load(ref)
		if err != nil {
			failed[ref] = err.Error()
			continue
		}
		all = append(all, moment.Find(idx, idx.Path, d.player(idx, a.Player), a.Kinds, moment.Options{})...)
	}
	moment.Sort(all)
	if a.Limit <= 0 {
		a.Limit = 20
	}
	total := len(all)
	if len(all) > a.Limit {
		all = all[:a.Limit]
	}
	out := map[string]any{"scanned": len(refs), "total": total, "candidates": all}
	if len(failed) > 0 {
		out["failed"] = failed
	}
	return jsonResult(out)
}

// player resolves "me" to the user's name in this replay: the first configured
// my_names entry that played in it, else whoever recorded the replay.
func (d *Deps) player(idx *replayfile.Index, p string) string {
	if !strings.EqualFold(strings.TrimSpace(p), "me") {
		return p
	}
	for _, name := range d.Config.MyNames {
		for _, pl := range idx.Players {
			if strings.EqualFold(pl.Name, name) {
				return pl.Name
			}
		}
	}
	return idx.RecordedBy
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
