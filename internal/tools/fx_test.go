package tools

import "testing"

func TestFxMemory(t *testing.T) {
	d := &Deps{}
	if d.fxSnapshot() != nil {
		t.Fatal("snapshot of nothing should be nil")
	}
	d.fxRemember(map[string]any{"green_screen": "Green", "vignette": 0.4})
	d.fxRemember(map[string]any{"vignette": 0.6})
	snap := d.fxSnapshot()
	if snap["green_screen"] != "Green" || snap["vignette"] != 0.6 {
		t.Fatalf("snapshot = %v", snap)
	}
	snap["green_screen"] = "Red" // a copy: changing it must not change what is remembered
	if d.fxSnapshot()["green_screen"] != "Green" {
		t.Fatal("snapshot is not a copy")
	}
	d.fxForget()
	if d.fxSnapshot() != nil {
		t.Fatal("forget should clear")
	}
}
