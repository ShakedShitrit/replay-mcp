// Package shots turns a moment (a replay window around a shot or goal) into a
// camera track for the ReplayBridge plugin: keyframes on the replay timeline
// that place the camera relative to the ball, a car or fixed points.
//
// Geometry is Soccar's: goal lines at y = ±5120, blue (team 0) attacks +Y.
package shots

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

const goalLineY = 5120.0

// Moment is what a preset is built from. Times are replay seconds.
type Moment struct {
	Start, Anchor, End float64
	// Player is the player the shot is about (car targets use "car:<Player>").
	Player string
	// Team is the attacking team of Player: 0 = blue (attacks +Y), 1 = orange (attacks -Y).
	Team int
	// BallAt is the ball position at the anchor, when known (used to place static cameras).
	BallAt *Vec
}

type Vec struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// Anchor is a camera position or aim point: Point for a fixed spot, otherwise
// Target ("ball" or "car:<player>") plus an Offset in the given Frame.
type Anchor struct {
	Point  *Vec   `json:"-"`
	Target string `json:"target,omitempty"`
	Offset Vec    `json:"offset"`
	Frame  string `json:"frame,omitempty"` // world (default) or heading
}

// MarshalJSON writes a fixed point as plain {x,y,z}, as the plugin expects.
func (a Anchor) MarshalJSON() ([]byte, error) {
	if a.Point != nil {
		return []byte(fmt.Sprintf(`{"x":%g,"y":%g,"z":%g}`, a.Point.X, a.Point.Y, a.Point.Z)), nil
	}
	type plain Anchor
	return json.Marshal(plain(a))
}

type Key struct {
	T    float64 `json:"t"`
	Pos  Anchor  `json:"pos"`
	Look Anchor  `json:"look"`
	FOV  float64 `json:"fov"`
}

// Track is the camera.track.set payload.
type Track struct {
	Interp string `json:"interp"`
	Keys   []Key  `json:"keys"`
}

// Preset describes one shot style.
type Preset struct {
	Name        string
	Description string
	build       func(m Moment) Track
}

var presets = []Preset{
	{"ball_chase", "Behind the player, toward their own goal, aimed at the ball; follows the play.", ballChase},
	{"orbit_car", "Circles the player's car through the moment, aimed at the car.", orbitCar},
	{"goal_line_low", "Fixed inside the attacked goal, low, aimed at the ball coming in.", goalLineLow},
	{"reveal_pullback", "Starts tight on the car, pulls back and up to reveal the ball and goal by the shot.", revealPullback},
	{"top_down", "High above the ball looking straight down, following it.", topDown},
	{"follow_then_whip", "Chases the player, then whips to the goal-line view just after the shot.", followThenWhip},
}

// Presets lists the available presets.
func Presets() []Preset { return presets }

// Build makes the track for preset name.
func Build(name string, m Moment) (Track, error) {
	if m.End <= m.Start {
		return Track{}, fmt.Errorf("empty window %.2f-%.2f", m.Start, m.End)
	}
	if m.Anchor < m.Start || m.Anchor > m.End {
		m.Anchor = (m.Start + m.End) / 2
	}
	for _, p := range presets {
		if p.Name == name {
			t := p.build(m)
			sort.SliceStable(t.Keys, func(i, j int) bool { return t.Keys[i].T < t.Keys[j].T })
			return t, nil
		}
	}
	return Track{}, fmt.Errorf("unknown preset %q", name)
}

// dir is +1 when the player attacks +Y, -1 otherwise.
func (m Moment) dir() float64 {
	if m.Team == 1 {
		return -1
	}
	return 1
}

func (m Moment) car() string { return "car:" + m.Player }

func ball(off Vec) Anchor             { return Anchor{Target: "ball", Offset: off} }
func target(t string, off Vec) Anchor { return Anchor{Target: t, Offset: off} }
func point(v Vec) Anchor              { return Anchor{Point: &v} }

func ballChase(m Moment) Track {
	pos := target(m.car(), Vec{0, -m.dir() * 700, 260})
	return Track{Interp: "smooth", Keys: []Key{
		{T: m.Start, Pos: pos, Look: ball(Vec{}), FOV: 100},
		{T: m.End, Pos: pos, Look: ball(Vec{}), FOV: 100},
	}}
}

func orbitCar(m Moment) Track {
	const n, radius, height = 7, 600.0, 160.0
	look := target(m.car(), Vec{0, 0, 60})
	var keys []Key
	for i := 0; i < n; i++ {
		f := float64(i) / (n - 1)
		// Half a turn, starting from behind the car's attack direction.
		a := -math.Pi/2*m.dir() + (f-0.5)*math.Pi
		keys = append(keys, Key{
			T:    m.Start + f*(m.End-m.Start),
			Pos:  target(m.car(), Vec{radius * math.Cos(a), radius * math.Sin(a), height}),
			Look: look, FOV: 90,
		})
	}
	return Track{Interp: "spline", Keys: keys}
}

// goalCam is a low spot inside the attacked goal, shifted toward the ball's side.
func (m Moment) goalCam() Vec {
	x := 0.0
	if m.BallAt != nil {
		x = math.Max(-600, math.Min(600, m.BallAt.X*0.4))
	}
	return Vec{x, m.dir() * (goalLineY + 550), 110}
}

func goalLineLow(m Moment) Track {
	pos := point(m.goalCam())
	return Track{Interp: "smooth", Keys: []Key{
		{T: m.Start, Pos: pos, Look: ball(Vec{}), FOV: 80},
		{T: m.End, Pos: pos, Look: ball(Vec{}), FOV: 80},
	}}
}

func revealPullback(m Moment) Track {
	d := m.dir()
	return Track{Interp: "spline", Keys: []Key{
		{T: m.Start, Pos: target(m.car(), Vec{0, -d * 260, 90}), Look: target(m.car(), Vec{0, 0, 40}), FOV: 85},
		{T: m.Anchor, Pos: target(m.car(), Vec{0, -d * 950, 520}), Look: ball(Vec{}), FOV: 95},
		{T: m.End, Pos: target(m.car(), Vec{0, -d * 1700, 950}), Look: ball(Vec{}), FOV: 100},
	}}
}

func topDown(m Moment) Track {
	// A small offset keeps the aim off the exact vertical, where yaw is undefined.
	pos := ball(Vec{0, -m.dir() * 200, 2600})
	return Track{Interp: "smooth", Keys: []Key{
		{T: m.Start, Pos: pos, Look: ball(Vec{}), FOV: 70},
		{T: m.End, Pos: pos, Look: ball(Vec{}), FOV: 70},
	}}
}

func followThenWhip(m Moment) Track {
	chase := target(m.car(), Vec{0, -m.dir() * 700, 260})
	goal := point(m.goalCam())
	whipStart := math.Max(m.Start, m.Anchor-0.1)
	whipEnd := math.Min(m.End, m.Anchor+0.15)
	return Track{Interp: "smooth", Keys: []Key{
		{T: m.Start, Pos: chase, Look: ball(Vec{}), FOV: 100},
		{T: whipStart, Pos: chase, Look: ball(Vec{}), FOV: 100},
		{T: whipEnd, Pos: goal, Look: ball(Vec{}), FOV: 80},
		{T: m.End, Pos: goal, Look: ball(Vec{}), FOV: 80},
	}}
}
