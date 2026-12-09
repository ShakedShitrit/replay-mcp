package replayfile

import (
	"fmt"
	"math"
	"sort"
)

// Index is everything replay-mcp knows about a replay. Header fields come from
// the .replay file (offline); clock and touch data come from an in-game scan by
// the ReplayBridge plugin and are present only when Scanned is true.
type Index struct {
	Path      string  `json:"path"`
	Hash      string  `json:"hash"`
	ReplayID  string  `json:"replay_id"`
	Name      string  `json:"name,omitempty"`
	Date      string  `json:"date,omitempty"`
	MapName   string  `json:"map_name"`
	MatchType string  `json:"match_type,omitempty"`
	TeamSize  int     `json:"team_size"`
	Score     [2]int  `json:"score"`
	NumFrames int     `json:"num_frames"`
	FPS       float64 `json:"fps"`
	Duration  float64 `json:"duration"`
	// RecordedBy is the player whose client saved the replay.
	RecordedBy string `json:"recorded_by,omitempty"`

	Players []Player `json:"players"`
	Goals   []Goal   `json:"goals"`

	// Scanned reports whether in-game scan data (clock, touches, exact times) is merged.
	Scanned bool    `json:"scanned"`
	Touches []Touch `json:"touches,omitempty"`
	// ClockSegments are contiguous frame ranges where the in-game clock shows one value.
	ClockSegments []ClockSegment `json:"clock_segments,omitempty"`
	// OvertimeStart is the replay time overtime play began, or 0.
	OvertimeStart float64 `json:"overtime_start,omitempty"`
	// FrameTimes maps frame → replay seconds. Cached, but stripped from tool output.
	FrameTimes []float64 `json:"frame_times,omitempty"`
}

// Player is a participant from the replay's PlayerStats.
type Player struct {
	Name     string `json:"name"`
	Team     int    `json:"team"`
	Platform string `json:"platform,omitempty"`
	Score    int    `json:"score"`
	Goals    int    `json:"goals"`
	Assists  int    `json:"assists"`
	Saves    int    `json:"saves"`
	Shots    int    `json:"shots"`
	Bot      bool   `json:"bot,omitempty"`
}

// Goal is a scored goal. Clock, Shot and Assister need scan data.
type Goal struct {
	Index    int     `json:"index"`
	Frame    int     `json:"frame"`
	Time     float64 `json:"time"`
	Clock    string  `json:"clock,omitempty"`
	Scorer   string  `json:"scorer"`
	Team     int     `json:"team"`
	Assister string  `json:"assister,omitempty"`
	// Shot is the scorer's last touch before the goal, when one was recorded.
	Shot *Touch `json:"shot,omitempty"`
}

// Touch is a car→ball contact reported by the game's touch event.
type Touch struct {
	Frame  int     `json:"frame"`
	Time   float64 `json:"time"`
	Clock  string  `json:"clock,omitempty"`
	Player string  `json:"player"`
	Team   int     `json:"team"`
	BallZ  float64 `json:"ball_z"`
	CarZ   float64 `json:"car_z"`
	// BallSpeedKPH is the ball speed right after the touch.
	BallSpeedKPH float64 `json:"ball_speed_kph"`
	Aerial       bool    `json:"aerial"`
	BallPos      Vec3    `json:"ball_pos"`
}

// ClockSegment is a run of frames showing the same clock value.
type ClockSegment struct {
	SecondsRemaining int     `json:"seconds_remaining"`
	Overtime         bool    `json:"overtime"`
	StartFrame       int     `json:"start_frame"`
	EndFrame         int     `json:"end_frame"`
	StartTime        float64 `json:"start_time"`
	EndTime          float64 `json:"end_time"`
}

// Vec3 is a position in Unreal units (X forward, Y right, Z up; 1 uu = 1 cm).
type Vec3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// Scan is what the ReplayBridge plugin reports after playing a replay through.
type Scan struct {
	FrameTimes    []float64      `json:"frame_times"`
	ClockSegments []ClockSegment `json:"clock_segments"`
	OvertimeStart float64        `json:"overtime_start,omitempty"`
	Touches       []Touch        `json:"touches"`
}

const (
	aerialCarZ       = 250.0 // car height above which a touch counts as aerial
	assistWindowSecs = 8.0
)

// FromHeader builds an offline Index from a parsed header.
func FromHeader(h *Header) *Index {
	p := h.Properties
	idx := &Index{
		ReplayID:   propStr(p, "Id"),
		Name:       propStr(p, "ReplayName"),
		Date:       propStr(p, "Date"),
		MapName:    propStr(p, "MapName"),
		MatchType:  propStr(p, "MatchType"),
		TeamSize:   propInt(p, "TeamSize"),
		Score:      [2]int{propInt(p, "Team0Score"), propInt(p, "Team1Score")},
		NumFrames:  propInt(p, "NumFrames"),
		FPS:        propFloat(p, "RecordFPS"),
		RecordedBy: propStr(p, "PlayerName"),
	}
	if idx.FPS <= 0 {
		idx.FPS = 30
	}
	idx.Duration = round2(float64(idx.NumFrames) / idx.FPS)

	for _, ps := range propList(p, "PlayerStats") {
		idx.Players = append(idx.Players, Player{
			Name:     propStr(ps, "Name"),
			Team:     propInt(ps, "Team"),
			Platform: propStr(ps, "Platform"),
			Score:    propInt(ps, "Score"),
			Goals:    propInt(ps, "Goals"),
			Assists:  propInt(ps, "Assists"),
			Saves:    propInt(ps, "Saves"),
			Shots:    propInt(ps, "Shots"),
			Bot:      propBool(ps, "bBot"),
		})
	}
	for i, g := range propList(p, "Goals") {
		frame := propInt(g, "frame")
		idx.Goals = append(idx.Goals, Goal{
			Index:  i + 1,
			Frame:  frame,
			Time:   idx.TimeAt(frame),
			Scorer: propStr(g, "PlayerName"),
			Team:   propInt(g, "PlayerTeam"),
		})
	}
	return idx
}

// ApplyScan merges in-game scan data, filling clocks, exact times, shots and assists.
func (x *Index) ApplyScan(s *Scan) error {
	if len(s.FrameTimes) == 0 {
		return fmt.Errorf("scan has no frame times")
	}
	x.FrameTimes = s.FrameTimes
	x.ClockSegments = s.ClockSegments
	x.OvertimeStart = s.OvertimeStart
	x.Touches = append([]Touch(nil), s.Touches...)
	x.Scanned = true
	x.Duration = round2(s.FrameTimes[len(s.FrameTimes)-1])

	sort.Slice(x.Touches, func(i, j int) bool { return x.Touches[i].Frame < x.Touches[j].Frame })
	for i := range x.Touches {
		t := &x.Touches[i]
		t.Clock = x.ClockAt(t.Frame)
		t.Aerial = t.CarZ > aerialCarZ
	}
	for i := range x.Goals {
		g := &x.Goals[i]
		g.Time = x.TimeAt(g.Frame)
		g.Clock = x.ClockAt(g.Frame)
		g.Shot, g.Assister = x.shotAndAssist(*g)
	}
	return nil
}

// TimeAt returns the replay time of a frame (estimated from FPS before a scan).
func (x *Index) TimeAt(frame int) float64 {
	if len(x.FrameTimes) == 0 {
		if x.FPS <= 0 {
			return 0
		}
		return round2(float64(frame) / x.FPS)
	}
	return x.FrameTimes[clampInt(frame, 0, len(x.FrameTimes)-1)]
}

// FrameAt returns the last frame at or before replay time t.
func (x *Index) FrameAt(t float64) int {
	if len(x.FrameTimes) == 0 {
		return clampInt(int(t*x.FPS), 0, max(0, x.NumFrames-1))
	}
	i := sort.Search(len(x.FrameTimes), func(i int) bool { return x.FrameTimes[i] > t })
	return clampInt(i-1, 0, len(x.FrameTimes)-1)
}

// SegmentAt returns the clock segment containing frame, if any.
func (x *Index) SegmentAt(frame int) (ClockSegment, bool) {
	i := sort.Search(len(x.ClockSegments), func(i int) bool { return x.ClockSegments[i].EndFrame >= frame })
	if i < len(x.ClockSegments) && x.ClockSegments[i].StartFrame <= frame {
		return x.ClockSegments[i], true
	}
	return ClockSegment{}, false
}

// ClockAt formats the in-game clock at frame: "2:13", or "+0:45" in overtime. Empty before a scan.
func (x *Index) ClockAt(frame int) string {
	seg, ok := x.SegmentAt(frame)
	if !ok {
		return ""
	}
	if seg.Overtime {
		elapsed := 0
		if x.OvertimeStart > 0 {
			elapsed = int(math.Max(0, x.TimeAt(frame)-x.OvertimeStart))
		}
		return "+" + FormatClock(elapsed)
	}
	return FormatClock(seg.SecondsRemaining)
}

// shotAndAssist finds the scorer's last touch before a goal and the teammate who touched it before that.
func (x *Index) shotAndAssist(g Goal) (*Touch, string) {
	var shot *Touch
	for i := len(x.Touches) - 1; i >= 0; i-- {
		t := x.Touches[i]
		if t.Frame > g.Frame {
			continue
		}
		if g.Time-t.Time > assistWindowSecs {
			break
		}
		if shot == nil {
			if t.Player != g.Scorer {
				return nil, "" // own goal or deflection: no clean shot
			}
			tc := t
			shot = &tc
			continue
		}
		if t.Player == g.Scorer {
			continue
		}
		if t.Team == g.Team {
			return shot, t.Player
		}
		break
	}
	return shot, ""
}

// Summary returns a copy without bulky per-frame data, for tool output.
func (x *Index) Summary() *Index {
	c := *x
	c.FrameTimes = nil
	return &c
}

// FormatClock renders seconds as m:ss.
func FormatClock(secs int) string {
	if secs < 0 {
		secs = 0
	}
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}

// Sub returns v - o.
func (v Vec3) Sub(o Vec3) Vec3 { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }

// Scale returns v * s.
func (v Vec3) Scale(s float64) Vec3 { return Vec3{v.X * s, v.Y * s, v.Z * s} }

// Len returns |v|.
func (v Vec3) Len() float64 { return math.Sqrt(v.X*v.X + v.Y*v.Y + v.Z*v.Z) }

func propStr(p map[string]any, k string) string {
	s, _ := p[k].(string)
	return s
}

func propInt(p map[string]any, k string) int {
	switch v := p[k].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return 0
}

func propFloat(p map[string]any, k string) float64 {
	switch v := p[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

func propBool(p map[string]any, k string) bool {
	b, _ := p[k].(bool)
	return b
}

func propList(p map[string]any, k string) []map[string]any {
	l, _ := p[k].([]map[string]any)
	return l
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return max(lo, min(v, hi))
}
