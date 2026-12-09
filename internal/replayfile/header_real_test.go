package replayfile

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestRealReplayHeaders parses every replay in $REPLAY_MCP_DEMOS. Skipped when unset.
func TestRealReplayHeaders(t *testing.T) {
	dir := os.Getenv("REPLAY_MCP_DEMOS")
	if dir == "" {
		t.Skip("set REPLAY_MCP_DEMOS to a Demos folder to run")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.replay"))
	if len(paths) == 0 {
		t.Fatalf("no replays in %s", dir)
	}
	for i, p := range paths {
		h, err := ReadHeader(p)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
			continue
		}
		idx := FromHeader(h)
		// Per-team counts can differ: the header credits own goals to the last
		// toucher's team. The total must still match.
		if len(idx.Goals) != idx.Score[0]+idx.Score[1] {
			t.Errorf("%s: %d goals != score %v", filepath.Base(p), len(idx.Goals), idx.Score)
		}
		if idx.NumFrames == 0 || len(idx.Players) == 0 {
			t.Errorf("%s: missing frames/players: %+v", filepath.Base(p), idx)
		}
		if i == 0 && testing.Verbose() {
			keys := make([]string, 0, len(h.Properties))
			for k := range h.Properties {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			t.Logf("%s engine=%d licensee=%d net=%d type=%s keys=%v", filepath.Base(p), h.EngineVersion, h.LicenseeVersion, h.NetVersion, h.GameType, keys)
			t.Logf("Goals=%v", h.Properties["Goals"])
			t.Logf("PlayerStats[0]=%v", first(h.Properties["PlayerStats"]))
			t.Logf("HighLights[0]=%v", first(h.Properties["HighLights"]))
		}
	}
	t.Logf("parsed %d replay headers", len(paths))
}

func first(v any) any {
	if s, ok := v.([]map[string]any); ok && len(s) > 0 {
		return s[0]
	}
	return nil
}
