// Package obs drives OBS Studio through obs-websocket v5: a dedicated scene that
// captures Rocket League, recording sessions, and source screenshots.
package obs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/andreykaipov/goobs"
	"github.com/andreykaipov/goobs/api/requests/config"
	"github.com/andreykaipov/goobs/api/requests/inputs"
	"github.com/andreykaipov/goobs/api/requests/scenes"
	"github.com/andreykaipov/goobs/api/requests/sources"

	cfgpkg "github.com/ShakedShitrit/replay-mcp/internal/config"
)

const (
	// SceneName is the scene replay-mcp owns; the user's own scenes are never modified.
	SceneName = "replay-mcp"
	// InputName is the Game Capture source inside SceneName.
	InputName = "replay-mcp: Rocket League"
	// rlWindow is OBS's "title:class:executable" window spec for Rocket League.
	rlWindow = "Rocket League (64-bit, DX11, Cooked):LaunchUnrealUWindowsClient:RocketLeague.exe"
)

// ErrNotReachable explains how to make OBS reachable.
var ErrNotReachable = errors.New("OBS is not reachable: start OBS and enable Tools → WebSocket Server Settings → Enable WebSocket server")

// Client is a lazily connected obs-websocket client. Safe for concurrent use.
type Client struct {
	cfg cfgpkg.OBSConfig

	mu sync.Mutex
	c  *goobs.Client
}

// New returns a client; nothing connects until first use.
func New(cfg cfgpkg.OBSConfig) *Client { return &Client{cfg: cfg} }

// websocketConfig is OBS's own obs-websocket settings file.
type websocketConfig struct {
	ServerEnabled  bool   `json:"server_enabled"`
	ServerPort     int    `json:"server_port"`
	AuthRequired   bool   `json:"auth_required"`
	ServerPassword string `json:"server_password"`
}

func readWebsocketConfig() (*websocketConfig, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "obs-studio", "plugin_config", "obs-websocket", "config.json"))
	if err != nil {
		return nil, err
	}
	var c websocketConfig
	return &c, json.Unmarshal(data, &c)
}

// conn returns a live connection, connecting (and reconnecting) as needed.
func (o *Client) conn() (*goobs.Client, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.c != nil {
		if _, err := o.c.General.GetVersion(); err == nil {
			return o.c, nil
		}
		_ = o.c.Disconnect()
		o.c = nil
	}
	addr, password := o.cfg.Addr, o.cfg.Password
	// Password and port default to OBS's own settings, read at connect time and never stored.
	if wc, err := readWebsocketConfig(); err == nil {
		if !wc.ServerEnabled {
			return nil, ErrNotReachable
		}
		if password == "" && wc.AuthRequired {
			password = wc.ServerPassword
		}
		if o.cfg.Addr == "" || o.cfg.Addr == "localhost:4455" {
			addr = fmt.Sprintf("localhost:%d", wc.ServerPort)
		}
	}
	var opts []goobs.Option
	if password != "" {
		opts = append(opts, goobs.WithPassword(password))
	}
	c, err := goobs.New(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrNotReachable, err)
	}
	o.c = c
	return c, nil
}

// Close disconnects.
func (o *Client) Close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.c != nil {
		_ = o.c.Disconnect()
		o.c = nil
	}
}

// Status describes OBS for diagnostics.
type Status struct {
	Version      string `json:"obs_version"`
	Recording    bool   `json:"recording"`
	SceneReady   bool   `json:"scene_ready"`
	ProgramScene string `json:"program_scene"`
	Video        string `json:"video"`
}

// GetStatus reports OBS version, recording state and whether the capture scene exists.
func (o *Client) GetStatus() (*Status, error) {
	c, err := o.conn()
	if err != nil {
		return nil, err
	}
	v, err := c.General.GetVersion()
	if err != nil {
		return nil, err
	}
	st := &Status{Version: v.ObsVersion}
	if rs, err := c.Record.GetRecordStatus(); err == nil {
		st.Recording = rs.OutputActive
	}
	if sl, err := c.Scenes.GetSceneList(); err == nil {
		st.ProgramScene = sl.CurrentProgramSceneName
		for _, s := range sl.Scenes {
			if s.SceneName == SceneName {
				st.SceneReady = true
			}
		}
	}
	if vs, err := c.Config.GetVideoSettings(); err == nil {
		st.Video = fmt.Sprintf("%.0fx%.0f@%.0f", vs.OutputWidth, vs.OutputHeight, vs.FpsNumerator/max(vs.FpsDenominator, 1))
	}
	return st, nil
}

// EnsureScene creates the replay-mcp scene and its Rocket League Game Capture if missing.
func (o *Client) EnsureScene() error {
	c, err := o.conn()
	if err != nil {
		return err
	}
	sl, err := c.Scenes.GetSceneList()
	if err != nil {
		return err
	}
	exists := false
	for _, s := range sl.Scenes {
		if s.SceneName == SceneName {
			exists = true
		}
	}
	if !exists {
		if _, err := c.Scenes.CreateScene(&scenes.CreateSceneParams{SceneName: ptr(SceneName)}); err != nil {
			return fmt.Errorf("create scene: %w", err)
		}
	}
	if _, err := c.Inputs.GetInputSettings(&inputs.GetInputSettingsParams{InputName: ptr(InputName)}); err == nil {
		return nil
	}
	_, err = c.Inputs.CreateInput(&inputs.CreateInputParams{
		SceneName: ptr(SceneName),
		InputName: ptr(InputName),
		InputKind: ptr("game_capture"),
		InputSettings: map[string]any{
			"capture_mode":   "window",
			"window":         rlWindow,
			"priority":       2, // match by executable
			"capture_cursor": false,
		},
		SceneItemEnabled: ptr(true),
	})
	if err != nil {
		return fmt.Errorf("create game capture: %w", err)
	}
	return nil
}

// Screenshot returns a PNG of the Rocket League capture at the given width (height keeps 16:9).
// Game Capture only hooks while its scene is live, so the replay-mcp scene is put on
// program for the duration of the call and the previous scene restored afterwards.
func (o *Client) Screenshot(width int) ([]byte, error) {
	if err := o.EnsureScene(); err != nil {
		return nil, err
	}
	c, err := o.conn()
	if err != nil {
		return nil, err
	}
	if width <= 0 {
		width = 1280
	}
	if sl, err := c.Scenes.GetSceneList(); err == nil && sl.CurrentProgramSceneName != SceneName {
		prev := sl.CurrentProgramSceneName
		if _, err := c.Scenes.SetCurrentProgramScene(&scenes.SetCurrentProgramSceneParams{SceneName: ptr(SceneName)}); err != nil {
			return nil, fmt.Errorf("switch scene: %w", err)
		}
		defer c.Scenes.SetCurrentProgramScene(&scenes.SetCurrentProgramSceneParams{SceneName: ptr(prev)})
	}
	var img []byte
	deadline := time.Now().Add(4 * time.Second)
	for {
		res, err := c.Sources.GetSourceScreenshot(&sources.GetSourceScreenshotParams{
			SourceName:  ptr(SceneName),
			ImageFormat: ptr("png"),
			ImageWidth:  ptr(float64(width)),
			ImageHeight: ptr(float64(width * 9 / 16)),
		})
		if err != nil {
			return nil, fmt.Errorf("screenshot: %w", err)
		}
		b64 := res.ImageData
		if i := strings.IndexByte(b64, ','); i >= 0 {
			b64 = b64[i+1:]
		}
		if img, err = base64.StdEncoding.DecodeString(b64); err != nil {
			return nil, err
		}
		if !blank(img) || time.Now().After(deadline) {
			break
		}
		time.Sleep(250 * time.Millisecond) // capture still hooking into the game
	}
	if blank(img) {
		return nil, errors.New("the Rocket League capture is blank: the game must be visible on screen (not minimized; borderless or windowed works best) for OBS to capture it")
	}
	return img, nil
}

// blank reports whether a PNG is a single flat colour (an unhooked capture).
func blank(data []byte) bool {
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	b := im.Bounds()
	r0, g0, b0, a0 := im.At(b.Min.X, b.Min.Y).RGBA()
	for y := b.Min.Y; y < b.Max.Y; y += max(1, b.Dy()/24) {
		for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/24) {
			if r, g, bb, a := im.At(x, y).RGBA(); r != r0 || g != g0 || bb != b0 || a != a0 {
				return false
			}
		}
	}
	return true
}

// Session is an active recording that restores OBS state when stopped.
type Session struct {
	o          *Client
	prevScene  string
	prevVideo  *config.GetVideoSettingsResponse
	videoTouch bool
	stopped    bool
}

// StartRecording switches to the capture scene at w×h@fps and starts recording,
// returning once OBS reports the output active.
func (o *Client) StartRecording(w, h, fps int) (*Session, error) {
	if err := o.EnsureScene(); err != nil {
		return nil, err
	}
	c, err := o.conn()
	if err != nil {
		return nil, err
	}
	if rs, err := c.Record.GetRecordStatus(); err == nil && rs.OutputActive {
		return nil, errors.New("OBS is already recording; stop it first")
	}
	s := &Session{o: o}
	if sl, err := c.Scenes.GetSceneList(); err == nil {
		s.prevScene = sl.CurrentProgramSceneName
	}
	if vs, err := c.Config.GetVideoSettings(); err == nil {
		s.prevVideo = vs
		if int(vs.OutputWidth) != w || int(vs.OutputHeight) != h || int(vs.FpsNumerator/max(vs.FpsDenominator, 1)) != fps {
			if _, err := c.Config.SetVideoSettings(&config.SetVideoSettingsParams{
				BaseWidth: ptr(float64(w)), BaseHeight: ptr(float64(h)),
				OutputWidth: ptr(float64(w)), OutputHeight: ptr(float64(h)),
				FpsNumerator: ptr(float64(fps)), FpsDenominator: ptr(1.0),
			}); err != nil {
				return nil, fmt.Errorf("set video settings: %w", err)
			}
			s.videoTouch = true
		}
	}
	if _, err := c.Scenes.SetCurrentProgramScene(&scenes.SetCurrentProgramSceneParams{SceneName: ptr(SceneName)}); err != nil {
		s.restore()
		return nil, fmt.Errorf("switch scene: %w", err)
	}
	if _, err := c.Record.StartRecord(); err != nil {
		s.restore()
		return nil, fmt.Errorf("start recording: %w", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if rs, err := c.Record.GetRecordStatus(); err == nil && rs.OutputActive && rs.OutputDuration > 0 {
			return s, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_, _ = s.Stop()
	return nil, errors.New("OBS did not start recording within 10s")
}

// Timecode returns how far into the recording OBS is, in seconds.
func (s *Session) Timecode() (float64, error) {
	c, err := s.o.conn()
	if err != nil {
		return 0, err
	}
	rs, err := c.Record.GetRecordStatus()
	if err != nil {
		return 0, err
	}
	return rs.OutputDuration / 1000, nil // OutputDuration is milliseconds
}

// Stop ends the recording, restores the previous scene and video settings, and returns the file path.
func (s *Session) Stop() (string, error) {
	if s.stopped {
		return "", nil
	}
	s.stopped = true
	c, err := s.o.conn()
	if err != nil {
		return "", err
	}
	res, err := c.Record.StopRecord()
	s.restore()
	if err != nil {
		return "", fmt.Errorf("stop recording: %w", err)
	}
	return res.OutputPath, nil
}

func (s *Session) restore() {
	c, err := s.o.conn()
	if err != nil {
		return
	}
	if s.prevScene != "" && s.prevScene != SceneName {
		_, _ = c.Scenes.SetCurrentProgramScene(&scenes.SetCurrentProgramSceneParams{SceneName: ptr(s.prevScene)})
	}
	if s.videoTouch && s.prevVideo != nil {
		// OBS refuses video changes while an output is active; wait for the stop to land.
		for i := 0; i < 40; i++ {
			if rs, err := c.Record.GetRecordStatus(); err == nil && !rs.OutputActive {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		v := s.prevVideo
		_, _ = c.Config.SetVideoSettings(&config.SetVideoSettingsParams{
			BaseWidth: ptr(v.BaseWidth), BaseHeight: ptr(v.BaseHeight),
			OutputWidth: ptr(v.OutputWidth), OutputHeight: ptr(v.OutputHeight),
			FpsNumerator: ptr(v.FpsNumerator), FpsDenominator: ptr(v.FpsDenominator),
		})
	}
}

func ptr[T any](v T) *T { return &v }
