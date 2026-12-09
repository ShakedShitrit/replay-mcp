// Package camera holds Unreal-convention camera math: rotation axes,
// world→screen projection and look-at, shared by telemetry and shot presets.
package camera

import (
	"math"

	"github.com/ShakedShitrit/replay-mcp/internal/replayfile"
)

// Vec3 is a world position in Unreal units (X forward, Y right, Z up).
type Vec3 = replayfile.Vec3

// UnrealRotUnits is the size of a full turn in Unreal rotator units.
const UnrealRotUnits = 65536.0

// Rotator is a camera orientation in degrees.
type Rotator struct {
	Pitch float64 `json:"pitch"`
	Yaw   float64 `json:"yaw"`
	Roll  float64 `json:"roll"`
}

// FromUnreal converts rotator units (BakkesMod's Rotator ints) to degrees.
func FromUnreal(pitch, yaw, roll int) Rotator {
	k := 360 / UnrealRotUnits
	return Rotator{float64(pitch) * k, float64(yaw) * k, float64(roll) * k}
}

// ToUnreal converts degrees to rotator units.
func (r Rotator) ToUnreal() (pitch, yaw, roll int) {
	k := UnrealRotUnits / 360
	return int(math.Round(r.Pitch * k)), int(math.Round(r.Yaw * k)), int(math.Round(r.Roll * k))
}

// Axes returns forward, right and up unit vectors, matching UE's FRotationMatrix.
func (r Rotator) Axes() (fwd, right, up Vec3) {
	sp, cp := math.Sincos(rad(r.Pitch))
	sy, cy := math.Sincos(rad(r.Yaw))
	sr, cr := math.Sincos(rad(r.Roll))
	fwd = Vec3{X: cp * cy, Y: cp * sy, Z: sp}
	right = Vec3{X: sr*sp*cy - cr*sy, Y: sr*sp*sy + cr*cy, Z: -sr * cp}
	up = Vec3{X: -(cr*sp*cy + sr*sy), Y: cy*sr - cr*sp*sy, Z: cr * cp}
	return
}

// View is a camera pose plus lens and output size.
type View struct {
	Location Vec3    `json:"location"`
	Rotation Rotator `json:"rotation"`
	// FOV is the horizontal field of view in degrees.
	FOV    float64 `json:"fov"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
}

// ScreenPoint is a projected position; X and Y are 0–1 from the top-left.
type ScreenPoint struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Depth   float64 `json:"depth"`
	Visible bool    `json:"visible"`
	// RadiusPx and RadiusYPx are the horizontal and vertical half-extents, in
	// pixels, of a sphere of the requested world radius.
	RadiusPx  float64 `json:"radius_px,omitempty"`
	RadiusYPx float64 `json:"radius_y_px,omitempty"`
}

const nearPlane = 10.0

// Project maps a world point onto the screen. With radius > 0 (uu) it projects a
// sphere instead: X/Y become the centre of its on-screen outline and RadiusPx /
// RadiusYPx its half-extents. Near the edges of a wide FOV the outline is pushed
// outward and stretched, so this differs noticeably from the centre point.
func (v View) Project(p Vec3, radius float64) ScreenPoint {
	fwd, right, up := v.Rotation.Axes()
	d := p.Sub(v.Location)
	z := dot(d, fwd)
	if z <= nearPlane {
		return ScreenPoint{Depth: z}
	}
	tanH := math.Tan(rad(v.FOV) / 2)
	aspect := float64(v.Width) / float64(v.Height)
	ndcX := dot(d, right) / (z * tanH)
	ndcY := dot(d, up) / (z * tanH) * aspect
	sp := ScreenPoint{
		X:     0.5 + 0.5*ndcX,
		Y:     0.5 - 0.5*ndcY,
		Depth: z,
	}
	sp.Visible = sp.X >= 0 && sp.X <= 1 && sp.Y >= 0 && sp.Y <= 1
	if radius > 0 {
		// Screen columns are planes through the camera containing its up axis (rows:
		// its right axis); the outline's extremes are where such planes touch the sphere.
		x0, x1, okX := tangentSpan(dot(d, right), z, radius)
		y0, y1, okY := tangentSpan(dot(d, up), z, radius)
		if okX && okY {
			x0, x1 = 0.5+0.5*x0/tanH, 0.5+0.5*x1/tanH
			y0, y1 = 0.5-0.5*y1/tanH*aspect, 0.5-0.5*y0/tanH*aspect
			sp.X, sp.Y = (x0+x1)/2, (y0+y1)/2
			sp.RadiusPx = (x1 - x0) / 2 * float64(v.Width)
			sp.RadiusYPx = (y1 - y0) / 2 * float64(v.Height)
			sp.Visible = x1 >= 0 && x0 <= 1 && y1 >= 0 && y0 <= 1
		} else {
			sp.RadiusPx = radius / (z * tanH) * float64(v.Width) / 2
			sp.RadiusYPx = sp.RadiusPx
		}
	}
	return sp
}

// tangentSpan returns the tangents (lateral/forward) of the two planes through the
// camera, along one screen axis, that touch a sphere at lateral offset a and depth z.
func tangentSpan(a, z, r float64) (lo, hi float64, ok bool) {
	l := math.Hypot(a, z)
	if r >= l {
		return 0, 0, false
	}
	phi, half := math.Atan2(a, z), math.Asin(r/l)
	if phi+half >= math.Pi/2 || phi-half <= -math.Pi/2 {
		return 0, 0, false
	}
	return math.Tan(phi - half), math.Tan(phi + half), true
}

// LookAt returns the rotation (no roll) that points from `from` at `to`.
func LookAt(from, to Vec3) Rotator {
	d := to.Sub(from)
	horiz := math.Hypot(d.X, d.Y)
	return Rotator{
		Pitch: deg(math.Atan2(d.Z, horiz)),
		Yaw:   deg(math.Atan2(d.Y, d.X)),
	}
}

func dot(a, b Vec3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func rad(d float64) float64 { return d * math.Pi / 180 }
func deg(r float64) float64 { return r * 180 / math.Pi }
