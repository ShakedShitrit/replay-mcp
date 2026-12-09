package moment

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
)

// Candidate is a possibly montage-worthy moment.
type Candidate struct {
	Replay string `json:"replay"`
	Kind   string `json:"kind"` // goal, aerial_goal, double_touch, double_touch_goal, high_aerial, aerial
	Score  int    `json:"score"`
	Window Window `json:"window"`
}

// Kinds lists the candidate kinds Find can return.
var Kinds = []string{"goal", "aerial_goal", "double_touch", "double_touch_goal", "high_aerial", "aerial"}

const (
	highAerialCarZ    = 1000.0
	doubleTouchWindow = 2.5
	// A real double touch has the car airborne for both hits, separated by the
	// ball travelling (off a wall, backboard or just up) — not a dribble's
	// continuous contact, which registers touches a few frames apart.
	doubleTouchMinGap = 0.4
	doubleTouchCarZ   = 300.0
	doubleTouchBallZ  = 300.0
)

// Find lists candidates in one replay. player and kinds filter (empty = all).
func Find(idx *replayfile.Index, replay, player string, kinds []string, opt Options) []Candidate {
	opt.defaults()
	want := map[string]bool{}
	for _, k := range kinds {
		want[k] = true
	}
	keep := func(kind, who string) bool {
		if player != "" && !strings.EqualFold(who, player) {
			return false
		}
		return len(want) == 0 || want[kind]
	}

	var out []Candidate
	goalShot := map[int]bool{}
	doubles := doubleTouches(idx)

	for i := range idx.Goals {
		g := idx.Goals[i]
		kind, score := "goal", 50
		if g.Shot != nil {
			goalShot[g.Shot.Frame] = true
			if g.Shot.Aerial {
				kind, score = "aerial_goal", 75
				if g.Shot.CarZ > highAerialCarZ {
					score += 10
				}
			}
			if _, ok := doubles[g.Shot.Frame]; ok {
				kind, score = "double_touch_goal", 95
			}
		}
		if g.Shot != nil {
			score += int(g.Shot.BallSpeedKPH / 20) // up to ~+6 for a 120 kph shot
		}
		if keep(kind, g.Scorer) {
			out = append(out, Candidate{Replay: replay, Kind: kind, Score: score, Window: goalWindow(idx, &g, opt)})
		}
	}

	for frame, first := range doubles {
		if goalShot[frame] {
			continue
		}
		second := touchAt(idx, frame)
		if second == nil || !keep("double_touch", second.Player) {
			continue
		}
		w := touchWindow(idx, second, opt)
		w.Description = fmt.Sprintf("double touch by %s at %s (first touch %.1fs earlier, ball z=%.0f)",
			second.Player, second.Clock, second.Time-first.Time, first.BallZ)
		out = append(out, Candidate{Replay: replay, Kind: "double_touch", Score: 70, Window: w})
	}

	for i := range idx.Touches {
		t := idx.Touches[i]
		if !t.Aerial || goalShot[t.Frame] || doubles[t.Frame] != nil {
			continue
		}
		kind, score := "aerial", 30
		if t.CarZ > highAerialCarZ {
			kind, score = "high_aerial", 45
		}
		if keep(kind, t.Player) {
			out = append(out, Candidate{Replay: replay, Kind: kind, Score: score, Window: touchWindow(idx, &t, opt)})
		}
	}

	Sort(out)
	return out
}

// Sort orders candidates by score, then by replay and time.
func Sort(cs []Candidate) {
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].Score != cs[j].Score {
			return cs[i].Score > cs[j].Score
		}
		if cs[i].Replay != cs[j].Replay {
			return cs[i].Replay < cs[j].Replay
		}
		return cs[i].Window.Anchor < cs[j].Window.Anchor
	})
}

// doubleTouches maps the frame of each second touch to the first touch of an
// airborne double touch: same player, no one else in between, ball in the air.
func doubleTouches(idx *replayfile.Index) map[int]*replayfile.Touch {
	out := map[int]*replayfile.Touch{}
	for i := 1; i < len(idx.Touches); i++ {
		a, b := idx.Touches[i-1], idx.Touches[i]
		gap := b.Time - a.Time
		if a.Player == b.Player && gap >= doubleTouchMinGap && gap <= doubleTouchWindow &&
			a.CarZ > doubleTouchCarZ && b.CarZ > doubleTouchCarZ &&
			a.BallZ > doubleTouchBallZ && b.BallZ > doubleTouchBallZ {
			first := a
			out[b.Frame] = &first
		}
	}
	return out
}

func touchAt(idx *replayfile.Index, frame int) *replayfile.Touch {
	for i := range idx.Touches {
		if idx.Touches[i].Frame == frame {
			return &idx.Touches[i]
		}
	}
	return nil
}
