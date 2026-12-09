// Package config loads replay-mcp settings from a JSON file, filling in
// Windows defaults for anything left unset.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Config is the full replay-mcp configuration.
type Config struct {
	// DemosDir is where Rocket League saves replays.
	DemosDir string `json:"demos_dir"`
	// Workspace holds recorded clips, telemetry sidecars and shot lists.
	Workspace string `json:"workspace"`
	// CacheDir holds in-game replay scans keyed by file hash.
	CacheDir string `json:"cache_dir"`
	// MyNames are the user's in-game names, for when "me" should match accounts other
	// than the one that recorded the replay. Optional: "me" defaults to the recorder.
	MyNames []string `json:"my_names,omitempty"`
	// FFmpegPath is used for trimming and as the fallback recorder.
	FFmpegPath string `json:"ffmpeg_path"`

	Bridge   BridgeConfig   `json:"bridge"`
	OBS      OBSConfig      `json:"obs"`
	Recorder RecorderConfig `json:"recorder"`
}

// BridgeConfig points at the ReplayBridge BakkesMod plugin.
type BridgeConfig struct {
	// Pipe is the named pipe the plugin serves. Windows restricts it to the current user.
	Pipe string `json:"pipe"`
}

// OBSConfig points at obs-websocket v5.
type OBSConfig struct {
	Addr     string `json:"addr"`
	Password string `json:"password"`
	// Source is the capture source used for preview screenshots.
	Source string `json:"source"`
}

// RecorderConfig picks the capture backend and output format.
type RecorderConfig struct {
	Backend string `json:"backend"` // "obs" or "ffmpeg"
	FPS     int    `json:"fps"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	// Encoder is the ffmpeg video encoder for the ffmpeg backend, e.g. h264_nvenc.
	Encoder string `json:"encoder"`
}

// DefaultPath returns the config path: $REPLAY_MCP_CONFIG, else %APPDATA%\replay-mcp\config.json.
func DefaultPath() string {
	if p := os.Getenv("REPLAY_MCP_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "replay-mcp.json"
	}
	return filepath.Join(dir, "replay-mcp", "config.json")
}

// Load reads the config at path. A missing file is not an error: defaults are used.
func Load(path string) (*Config, error) {
	cfg := &Config{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return nil, err
	}
	cfg.applyDefaults()
	return cfg, nil
}

func (c *Config) applyDefaults() {
	home, _ := os.UserHomeDir()
	localAppData := os.Getenv("LOCALAPPDATA")

	if c.DemosDir == "" {
		c.DemosDir = findDemosDir(home)
	}
	if c.Workspace == "" {
		c.Workspace = filepath.Join(home, "Videos", "rl-montage")
	}
	if c.CacheDir == "" {
		c.CacheDir = filepath.Join(localAppData, "replay-mcp", "cache")
	}
	if c.FFmpegPath == "" {
		c.FFmpegPath = "ffmpeg"
	}
	if c.Bridge.Pipe == "" {
		c.Bridge.Pipe = `\\.\pipe\replaybridge`
	}
	if c.OBS.Addr == "" {
		c.OBS.Addr = "localhost:4455"
	}
	if c.OBS.Source == "" {
		c.OBS.Source = "Rocket League"
	}
	if c.Recorder.Backend == "" {
		c.Recorder.Backend = "obs"
	}
	if c.Recorder.FPS == 0 {
		c.Recorder.FPS = 60
	}
	if c.Recorder.Width == 0 || c.Recorder.Height == 0 {
		c.Recorder.Width, c.Recorder.Height = 1920, 1080
	}
	if c.Recorder.Encoder == "" {
		c.Recorder.Encoder = "h264_nvenc"
	}
}

// findDemosDir prefers the OneDrive-redirected Documents folder when it has replays.
func findDemosDir(home string) string {
	rel := filepath.Join("My Games", "Rocket League", "TAGame", "Demos")
	candidates := []string{
		filepath.Join(home, "OneDrive", "Documents", rel),
		filepath.Join(home, "Documents", rel),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return candidates[len(candidates)-1]
}
