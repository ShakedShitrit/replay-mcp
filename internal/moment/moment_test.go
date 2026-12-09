package moment

import (
	"testing"

	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
)

func TestParseClock(t *testing.T) {
	cases := map[string]Clock{
		"2:13":    {Seconds: 133},
		" 0:05 ":  {Seconds: 5},
		"133":     {Seconds: 133},
		"+0:45":   {Seconds: 45, Overtime: true},
		"OT 1:02": {Seconds: 62, Overtime: true},
	}
	for in, want := range cases {
		got, err := ParseClock(in)
		if err != nil || got != want {
			t.Errorf("ParseClock(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "2:75", "abc", "1:-3"} {
		if _, err := ParseClock(bad); err == nil {
			t.Errorf("ParseClock(%q) succeeded, want error", bad)
		}
	}
}

// fixture: 30 fps, 10 s; clock 2:13 for frames 0-29, then ticks down each second,
// except 2:10 is frozen for 2 s (a kickoff). Goal at frame 150 by Shak, aerial shot at 120.
func fixture() *replayfile.Index {
	idx := &replayfile.Index{NumFrames: 300, Duration: 299.0 / 30, Scanned: true}
	for i := 0; i < 300; i++ {
		idx.FrameTimes = append(idx.FrameTimes, float64(i)/30)
	}
	seg := func(secs, start, end int) replayfile.ClockSegment {
		return replayfile.ClockSegment{SecondsRemaining: secs, StartFrame: start, EndFrame: end,
			StartTime: float64(start) / 30, EndTime: float64(end) / 30}
	}
	idx.ClockSegments = []replayfile.ClockSegment{
		seg(133, 0, 29), seg(132, 30, 59), seg(131, 60, 89), seg(130, 90, 149), seg(129, 150, 179), seg(128, 180, 299),
	}
	shot := replayfile.Touch{Frame: 120, Time: 4, Clock: "2:10", Player: "Shak", Team: 0, CarZ: 650, BallZ: 700, Aerial: true}
	idx.Touches = []replayfile.Touch{
		{Frame: 30, Time: 1, Clock: "2:12", Player: "Mate", Team: 0, BallZ: 93},
		{Frame: 100, Time: 100.0 / 30, Clock: "2:10", Player: "Opp", Team: 1, BallZ: 400, CarZ: 380, Aerial: true},
		shot,
	}
	idx.Goals = []replayfile.Goal{{Index: 1, Frame: 150, Time: 5, Clock: "2:09", Scorer: "Shak", Team: 0, Shot: &shot}}
	return idx
}

func TestResolvePrefersGoalInClockSpan(t *testing.T) {
	idx := fixture()
	ws, err := Resolve(idx, Clock{Seconds: 130}, Options{Player: "shak"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) < 2 {
		t.Fatalf("got %d windows, want goal + Opp touch", len(ws))
	}
	g := ws[0]
	if g.AnchorKind != "goal" || g.AnchorFrame != 120 || g.Player != "Shak" {
		t.Fatalf("best window = %+v, want Shak's goal anchored at shot frame 120", g)
	}
	if g.Start != 0 || g.End != 7 {
		t.Errorf("window = [%v, %v], want [0, 7] (pre 5 clamped, post 3)", g.Start, g.End)
	}
	// The goal's shot must not also appear as a separate touch window.
	for _, w := range ws[1:] {
		if w.AnchorFrame == 120 {
			t.Errorf("duplicate window for shot frame: %+v", w)
		}
	}
}

func TestResolveClockWithoutEvents(t *testing.T) {
	ws, err := Resolve(fixture(), Clock{Seconds: 131}, Options{Pre: 1, Post: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 1 || ws[0].AnchorKind != "clock" || ws[0].Anchor != 2.5 {
		t.Fatalf("got %+v, want one clock window anchored mid-second at 2.5s", ws)
	}
}

func TestResolveMissingClock(t *testing.T) {
	if _, err := Resolve(fixture(), Clock{Seconds: 200}, Options{}); err == nil {
		t.Fatal("want error for a clock that never appears")
	}
	ws, err := Resolve(fixture(), Clock{Seconds: 200}, Options{Slack: 70})
	if err != nil || len(ws) == 0 {
		t.Fatalf("slack should widen the match: %v", err)
	}
}

func TestFindRanksAerialGoalFirst(t *testing.T) {
	cs := Find(fixture(), "r1", "", nil, Options{})
	if len(cs) != 2 {
		t.Fatalf("got %d candidates %+v, want aerial goal + Opp aerial", len(cs), cs)
	}
	if cs[0].Kind != "aerial_goal" || cs[1].Kind != "aerial" {
		t.Errorf("kinds = %s, %s; want aerial_goal, aerial", cs[0].Kind, cs[1].Kind)
	}
	if only := Find(fixture(), "r1", "Opp", nil, Options{}); len(only) != 1 || only[0].Window.Player != "Opp" {
		t.Errorf("player filter: got %+v", only)
	}
}
