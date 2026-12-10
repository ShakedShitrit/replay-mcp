package shots

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildAll(t *testing.T) {
	m := Moment{Start: 138.8, Anchor: 143.8, End: 146.8, Player: "someone", Team: 0, BallAt: &Vec{-3037, 1912, 134}}
	for _, p := range Presets() {
		tr, err := Build(p.Name, m)
		if err != nil {
			t.Fatalf("%s: %v", p.Name, err)
		}
		if len(tr.Keys) < 2 || tr.Keys[0].T != m.Start || tr.Keys[len(tr.Keys)-1].T != m.End {
			t.Errorf("%s: keys must span the window: %+v", p.Name, tr.Keys)
		}
		for i := 1; i < len(tr.Keys); i++ {
			if tr.Keys[i].T < tr.Keys[i-1].T {
				t.Errorf("%s: keys out of order", p.Name)
			}
		}
	}
	if _, err := Build("nope", m); err == nil {
		t.Error("unknown preset accepted")
	}
}

func TestGoalSide(t *testing.T) {
	blue, _ := Build("goal_line_low", Moment{Start: 0, Anchor: 1, End: 2, Team: 0})
	orange, _ := Build("goal_line_low", Moment{Start: 0, Anchor: 1, End: 2, Team: 1})
	if blue.Keys[0].Pos.Point.Y <= goalLineY || orange.Keys[0].Pos.Point.Y >= -goalLineY {
		t.Errorf("goal cams on the wrong side: blue %v, orange %v", blue.Keys[0].Pos.Point, orange.Keys[0].Pos.Point)
	}
}

func TestAnchorJSON(t *testing.T) {
	b, _ := json.Marshal(Key{T: 1, Pos: point(Vec{1, 2, 3}), Look: target("car:x", Vec{0, 0, 60}), FOV: 90})
	s := string(b)
	if !strings.Contains(s, `"pos":{"x":1,"y":2,"z":3}`) || !strings.Contains(s, `"look":{"target":"car:x","offset":{"x":0,"y":0,"z":60}}`) {
		t.Errorf("json = %s", s)
	}
}
