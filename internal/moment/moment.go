// Package moment turns human moment references ("2:13", "+0:45", "goal 3")
// into replay time windows, and finds montage-worthy candidates.
package moment

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
)

// Clock is a parsed in-game clock reading.
type Clock struct {
	Seconds  int // remaining in regulation, elapsed in overtime
	Overtime bool
}

// ParseClock accepts "2:13", "133", "+0:45" and "OT 0:45".
func ParseClock(s string) (Clock, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	var c Clock
	switch {
	case strings.HasPrefix(s, "+"):
		c.Overtime, s = true, s[1:]
	case strings.HasPrefix(s, "ot"):
		c.Overtime, s = true, strings.TrimSpace(s[2:])
	}
	min, sec := "0", s
	if i := strings.IndexByte(s, ':'); i >= 0 {
		min, sec = s[:i], s[i+1:]
	}
	mi, err1 := strconv.Atoi(min)
	si, err2 := strconv.Atoi(sec)
	if err1 != nil || err2 != nil || mi < 0 || si < 0 || (strings.Contains(s, ":") && si > 59) {
		return Clock{}, fmt.Errorf("bad clock %q: use m:ss, e.g. 2:13 or +0:45 for overtime", s)
	}
	c.Seconds = mi*60 + si
	return c, nil
}

func (c Clock) String() string {
	if c.Overtime {
		return "+" + replayfile.FormatClock(c.Seconds)
	}
	return replayfile.FormatClock(c.Seconds)
}

// ErrNotScanned means the clock is unknown until the replay is scanned in game.
var ErrNotScanned = errors.New("replay not scanned yet: the in-game clock comes from the ReplayBridge plugin — run replay_scan with Rocket League open, or use goal=N")

// Window is a replay time range to stage and record.
type Window struct {
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	StartFrame int     `json:"start_frame"`
	EndFrame   int     `json:"end_frame"`
	// Anchor is the key instant (the shot or goal) the window is built around.
	Anchor      float64           `json:"anchor"`
	AnchorFrame int               `json:"anchor_frame"`
	AnchorKind  string            `json:"anchor_kind"` // goal, touch, clock
	AnchorClock string            `json:"anchor_clock"`
	Player      string            `json:"player,omitempty"`
	Description string            `json:"description"`
	Goal        *replayfile.Goal  `json:"goal,omitempty"`
	Touch       *replayfile.Touch `json:"touch,omitempty"`
}

// Options control resolution.
type Options struct {
	Player string  // prefer events by this player (case-insensitive)
	Pre    float64 // seconds before the anchor (default 5)
	Post   float64 // seconds after the anchor (default 3)
	// Slack widens the clock match, in seconds, to tolerate the user being off by a bit.
	Slack int
}

func (o *Options) defaults() {
	if o.Pre <= 0 {
		o.Pre = 5
	}
	if o.Post <= 0 {
		o.Post = 3
	}
	if o.Slack < 0 {
		o.Slack = 0
	}
}

// Resolve finds candidate windows for a clock reading, best first.
//
// The clock only shows whole seconds and freezes during kickoffs, so one reading
// can span several seconds of replay. Goals inside the matched span win, then
// touches by the preferred player, then any touch; with no events the span itself
// becomes the window.
func Resolve(idx *replayfile.Index, clock Clock, opt Options) ([]Window, error) {
	opt.defaults()
	if !idx.Scanned {
		return nil, ErrNotScanned
	}
	spans := clockSpans(idx, clock, opt.Slack)
	if len(spans) == 0 {
		return nil, fmt.Errorf("clock %s never appears in this replay (clock runs %s → %s)", clock, firstClock(idx), idx.ClockAt(idx.NumFrames-1))
	}

	var out []Window
	for _, sp := range spans {
		// A goal registers at most ~1s after the shot, and the clock freezes on the goal, so
		// look a little past the span for goals.
		for i := range idx.Goals {
			g := idx.Goals[i]
			if g.Time >= sp.start-0.5 && g.Time <= sp.end+1.5 {
				out = append(out, goalWindow(idx, &g, opt))
			}
		}
		for i := range idx.Touches {
			tc := idx.Touches[i]
			if tc.Time >= sp.start && tc.Time <= sp.end {
				out = append(out, touchWindow(idx, &tc, opt))
			}
		}
		if len(out) == 0 {
			mid := (sp.start + sp.end) / 2
			out = append(out, makeWindow(idx, mid, "clock", opt, fmt.Sprintf("clock %s (no detected touch)", clock)))
		}
	}
	rank(out, opt.Player)
	return dedupe(out), nil
}

// ResolveGoal returns the window for the n-th goal (1-based).
func ResolveGoal(idx *replayfile.Index, n int, opt Options) (Window, error) {
	opt.defaults()
	if n < 1 || n > len(idx.Goals) {
		return Window{}, fmt.Errorf("goal %d out of range (replay has %d goals)", n, len(idx.Goals))
	}
	g := idx.Goals[n-1]
	return goalWindow(idx, &g, opt), nil
}

type span struct{ start, end float64 }

func clockSpans(idx *replayfile.Index, c Clock, slack int) []span {
	var spans []span
	if c.Overtime {
		if idx.OvertimeStart <= 0 {
			return nil
		}
		s := idx.OvertimeStart + float64(c.Seconds-slack)
		e := idx.OvertimeStart + float64(c.Seconds+1+slack)
		if s > idx.Duration {
			return nil
		}
		return []span{{math.Max(s, idx.OvertimeStart), math.Min(e, idx.Duration)}}
	}
	for _, seg := range idx.ClockSegments {
		if seg.Overtime {
			continue
		}
		if abs(seg.SecondsRemaining-c.Seconds) <= slack {
			// A segment ends one frame before the next begins; extend to the next frame's time.
			end := idx.TimeAt(seg.EndFrame + 1)
			if n := len(spans); n > 0 && seg.StartTime-spans[n-1].end < 0.05 {
				spans[n-1].end = end
				continue
			}
			spans = append(spans, span{seg.StartTime, end})
		}
	}
	return spans
}

func goalWindow(idx *replayfile.Index, g *replayfile.Goal, opt Options) Window {
	anchorT, kind := g.Time, "goal"
	desc := fmt.Sprintf("goal #%d by %s", g.Index, g.Scorer)
	if g.Clock != "" {
		desc += " at " + g.Clock
	} else {
		desc += fmt.Sprintf(" at ~%.0fs (approximate until scanned)", g.Time)
	}
	if g.Shot != nil {
		anchorT = g.Shot.Time
		desc += fmt.Sprintf(" (%s shot at %.0f kph, ball z=%.0f)", touchKind(g.Shot), g.Shot.BallSpeedKPH, g.Shot.BallZ)
	}
	if g.Assister != "" {
		desc += ", assist " + g.Assister
	}
	w := makeWindow(idx, anchorT, kind, opt, desc)
	// Always keep the ball crossing the line in frame.
	if g.Time+1.0 > w.End {
		w.End = math.Min(g.Time+1.0, idx.Duration)
		w.EndFrame = idx.FrameAt(w.End)
	}
	w.Player, w.Goal = g.Scorer, g
	return w
}

func touchWindow(idx *replayfile.Index, t *replayfile.Touch, opt Options) Window {
	desc := fmt.Sprintf("%s touch by %s at %s (%.0f kph, ball z=%.0f)", touchKind(t), t.Player, t.Clock, t.BallSpeedKPH, t.BallZ)
	w := makeWindow(idx, t.Time, "touch", opt, desc)
	w.Player, w.Touch = t.Player, t
	return w
}

func makeWindow(idx *replayfile.Index, anchor float64, kind string, opt Options, desc string) Window {
	start := math.Max(0, anchor-opt.Pre)
	end := math.Min(idx.Duration, anchor+opt.Post)
	af := idx.FrameAt(anchor)
	return Window{
		Start: round2(start), End: round2(end),
		StartFrame: idx.FrameAt(start), EndFrame: idx.FrameAt(end),
		Anchor: round2(anchor), AnchorFrame: af, AnchorKind: kind,
		AnchorClock: idx.ClockAt(af), Description: desc,
	}
}

func touchKind(t *replayfile.Touch) string {
	switch {
	case t.CarZ > 1000:
		return "high aerial"
	case t.Aerial:
		return "aerial"
	default:
		return "ground"
	}
}

// rank orders windows: preferred player's goals, their touches, other goals, other touches.
func rank(ws []Window, player string) {
	score := func(w Window) int {
		s := 0
		if player != "" && strings.EqualFold(w.Player, player) {
			s += 100
		}
		switch w.AnchorKind {
		case "goal":
			s += 50
		case "touch":
			s += 10
			if w.Touch != nil && w.Touch.Aerial {
				s += 5
			}
		}
		return s
	}
	sort.SliceStable(ws, func(i, j int) bool { return score(ws[i]) > score(ws[j]) })
}

// dedupe drops touch windows already covered by a goal's shot.
func dedupe(ws []Window) []Window {
	seen := map[int]bool{}
	var out []Window
	for _, w := range ws {
		if w.AnchorKind == "touch" && seen[w.AnchorFrame] {
			continue
		}
		if seen[w.AnchorFrame] && w.AnchorKind == "goal" {
			continue
		}
		seen[w.AnchorFrame] = true
		out = append(out, w)
	}
	return out
}

func firstClock(idx *replayfile.Index) string {
	if len(idx.ClockSegments) == 0 {
		return "?"
	}
	return idx.ClockAt(idx.ClockSegments[0].StartFrame)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
