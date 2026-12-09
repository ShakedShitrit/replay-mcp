package clip

import (
	"testing"

	"github.com/ShakedShitrit/replay-mcp/internal/telemetry"
)

func TestMotionOnset(t *testing.T) {
	// 4-pixel grey frames: 12 identical, then moving.
	var data []byte
	for i := 0; i < 12; i++ {
		data = append(data, 50, 60, 70, 80)
	}
	data = append(data, 52, 63, 70, 80, 60, 60, 75, 90)
	diffs := frameDiffs(data, 4)
	if len(diffs) != 13 || diffs[0] != 0 || diffs[11] != 1.25 {
		t.Fatalf("diffs = %v", diffs)
	}
	if i, ok := motionOnset(diffs); !ok || i != 12 {
		t.Errorf("onset = %d, %v; want frame 12", i, ok)
	}
	if _, ok := motionOnset([]float64{0, 0, 0, 2, 2}); ok {
		t.Error("onset without a long enough still run")
	}
	// Held camera: a quiet resume (cars and ball only) after an encoder blip, then a cut.
	quiet := []float64{0.12, 0, 0.08, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0.06, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0.03, 0.12, 0.19, 0.05, 0.17, 18.4}
	if i, ok := motionOnset(quiet); !ok || i != 27 {
		t.Errorf("quiet onset = %d, %v; want frame 27 (the blip at 14 is not motion)", i, ok)
	}
}

func TestResumeWall(t *testing.T) {
	s := []telemetry.Sample{{Wall: 1, Frame: 7}, {Wall: 2, Frame: 7}, {Wall: 3, Frame: 8}}
	if w, ok := resumeWall(s); !ok || w != 3 {
		t.Errorf("resumeWall = %v, %v", w, ok)
	}
	if _, ok := resumeWall(s[:2]); ok {
		t.Error("resume found while paused")
	}
}

func TestSafeName(t *testing.T) {
	for _, s := range []string{"test_goal2_v7", "47AA008211F1F0DEFB935084F4D6E9E4", "my clip.v2"} {
		if !SafeName(s) {
			t.Errorf("SafeName(%q) = false", s)
		}
	}
	for _, s := range []string{"", ".", "..", `..\x`, "../x", `C:\x`, "a/b", "a\x00b"} {
		if SafeName(s) {
			t.Errorf("SafeName(%q) = true", s)
		}
	}
}
