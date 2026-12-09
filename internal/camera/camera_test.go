package camera

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestProjectAxisAligned(t *testing.T) {
	v := View{FOV: 90, Width: 1600, Height: 900}
	cases := []struct {
		name    string
		p       Vec3
		x, y    float64
		visible bool
	}{
		{"centre", Vec3{X: 100}, 0.5, 0.5, true},
		{"right edge", Vec3{X: 100, Y: 100}, 1, 0.5, true},
		{"top edge", Vec3{X: 100, Z: 100 * 9.0 / 16}, 0.5, 0, true},
		{"left half", Vec3{X: 200, Y: -100}, 0.25, 0.5, true},
	}
	for _, c := range cases {
		sp := v.Project(c.p, 0)
		if !near(sp.X, c.x) || !near(sp.Y, c.y) || sp.Visible != c.visible {
			t.Errorf("%s: got (%.4f, %.4f, %v), want (%.4f, %.4f, %v)", c.name, sp.X, sp.Y, sp.Visible, c.x, c.y, c.visible)
		}
	}
	if sp := v.Project(Vec3{X: -100}, 0); sp.Visible {
		t.Error("point behind camera reported visible")
	}
}

func TestProjectBallRadius(t *testing.T) {
	v := View{FOV: 90, Width: 1920, Height: 1080}
	// Ball radius 92.75 uu at 927.5 uu, tan(45°)=1: tangents at ±tan(asin(0.1)) of the half-width.
	sp := v.Project(Vec3{X: 927.5}, 92.75)
	want := math.Tan(math.Asin(0.1)) * 960
	if !near(sp.RadiusPx, want) || !near(sp.RadiusYPx, want) || !near(sp.X, 0.5) {
		t.Errorf("radius = %v x %v px at x=%v, want %v centred", sp.RadiusPx, sp.RadiusYPx, sp.X, want)
	}
}

func TestProjectSphereNearEdgeStretches(t *testing.T) {
	v := View{FOV: 110, Width: 1920, Height: 1080}
	c := Vec3{X: 400, Y: 450} // close and far right
	sp, pt := v.Project(c, 100), v.Project(c, 0)
	if sp.X <= pt.X {
		t.Errorf("outline centre %v not pushed outward past the centre point %v", sp.X, pt.X)
	}
	if sp.RadiusPx <= sp.RadiusYPx {
		t.Errorf("outline not stretched sideways: %v x %v", sp.RadiusPx, sp.RadiusYPx)
	}
}

func TestLookAtCentresTarget(t *testing.T) {
	from := Vec3{X: -2000, Y: 1500, Z: 600}
	targets := []Vec3{{X: 0, Y: 0, Z: 93}, {X: 3000, Y: -4000, Z: 1500}, {X: -2000, Y: 1600, Z: 0}}
	for _, to := range targets {
		v := View{Location: from, Rotation: LookAt(from, to), FOV: 100, Width: 1920, Height: 1080}
		sp := v.Project(to, 0)
		if !near(sp.X, 0.5) || !near(sp.Y, 0.5) {
			t.Errorf("LookAt(%v): target projects to (%.6f, %.6f), want centre", to, sp.X, sp.Y)
		}
	}
}

func TestRollRotatesScreen(t *testing.T) {
	// 90° roll: a point to the camera's world-right should appear straight above or below centre.
	v := View{Rotation: Rotator{Roll: 90}, FOV: 90, Width: 1000, Height: 1000}
	sp := v.Project(Vec3{X: 100, Y: 50}, 0)
	if !near(sp.X, 0.5) || near(sp.Y, 0.5) {
		t.Errorf("rolled projection = (%.4f, %.4f), want x=0.5 and y off-centre", sp.X, sp.Y)
	}
}

func TestUnrealUnitsRoundTrip(t *testing.T) {
	r := FromUnreal(-3000, 16384, 0)
	if !near(r.Yaw, 90) {
		t.Errorf("yaw = %v, want 90", r.Yaw)
	}
	if p, y, ro := r.ToUnreal(); p != -3000 || y != 16384 || ro != 0 {
		t.Errorf("round trip = %d %d %d", p, y, ro)
	}
}
