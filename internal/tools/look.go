package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// RegisterLook adds the tools that change how a replay looks: cosmetics, map,
// stadium colours and Replay FX.
func RegisterLook(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "cosmetics",
		Description: "Change how players' cars look in the open replay. action: get (all players or `player`) | set | reset. " +
			"set takes `player` plus any of: items {slot: name|id|0 to unequip} (slots: body, decal, wheels, boost, antenna, topper, paint_finish, custom_finish, engine_audio, trail, goal_explosion), " +
			"paints {slot: paint name like \"Titanium White\"|null}, team_color_index / custom_color_index (palette indices from items action=colors), " +
			"team_color_rgb / custom_color_rgb (\"#RRGGBB\"), decal (installed AlphaConsole decal name, \"\" clears), hidden (hide the car). Overrides stay applied across seeks.",
	}, d.cosmetics)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "items",
		Description: "Browse what cosmetics can use. action: search (query, slot?, limit?) | paints | colors (team/custom palettes with indices) | slots | decals (installed AlphaConsole car decals and ball textures).",
	}, d.items)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "ball",
		Description: "Ball look in the open replay: hidden (true hides the ball) and/or decal (installed ball texture name, \"\" clears).",
	}, d.ball)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "car_rotate",
		Description: "Turn a player's car in place by `degrees` (yaw) at the current frame — useful for staging a paused shot.",
	}, d.carRotate)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "map",
		Description: "Replace the stadium/arena the replay is shown on (like ReplayManipulator's map changer). action: list | change (map = internal name from list, \"\" = the replay's own map). Reloads at the current frame; the choice survives seeks.",
	}, d.mapTool)

	mcp.AddTool(s, &mcp.Tool{
		Name: "stadium_colors",
		Description: "Stadium team colours (needs the ColorChanger BakkesMod plugin). Any of: enabled, cars (also recolour cars), blue_primary, blue_secondary, orange_primary, orange_secondary as \"#RRGGBB\". " +
			"Call with no arguments to read the current values.",
	}, d.stadiumColors)

	mcp.AddTool(s, &mcp.Tool{
		Name: "replay_fx",
		Description: "The replay's built-in Replay FX (the F menu). action: get | set | reset. set takes any of: focus_distance (0-1), focus_blur (2-32), focus_strength (0-1), " +
			"green_screen (None, Red, Green, Blue, Black, White), filter (None, Sepia, Grayscale, SceneDepth, Glowy, Sobel, Comic_Book, Sobel_Striker, Toon, Chromatic, Night_Vision, SubPar, Outlines), " +
			"filter_intensity (0-1), vignette (0-1). These are the player's saved preferences: reset when done. A replay reload resets them: the server re-applies what you set after replay_open, replay_control seek and preview_frame with a frame, and record_clip applies them after its own seek. A map change does not re-apply them.",
	}, d.replayFX)
}

type cosmeticsArgs struct {
	Action         string         `json:"action" jsonschema:"get, set or reset"`
	Player         string         `json:"player,omitempty" jsonschema:"player name"`
	Items          map[string]any `json:"items,omitempty" jsonschema:"slot -> item name or id (0 unequips)"`
	Paints         map[string]any `json:"paints,omitempty" jsonschema:"slot -> paint name or null"`
	TeamColorIndex *int           `json:"team_color_index,omitempty"`
	CustomColorIdx *int           `json:"custom_color_index,omitempty"`
	TeamColorRGB   *string        `json:"team_color_rgb,omitempty" jsonschema:"#RRGGBB"`
	CustomColorRGB *string        `json:"custom_color_rgb,omitempty" jsonschema:"#RRGGBB"`
	Decal          *string        `json:"decal,omitempty" jsonschema:"AlphaConsole decal name; empty clears"`
	Hidden         *bool          `json:"hidden,omitempty" jsonschema:"hide this player's car"`
}

func (d *Deps) cosmetics(ctx context.Context, _ *mcp.CallToolRequest, a cosmeticsArgs) (*mcp.CallToolResult, any, error) {
	const t = 30 * time.Second
	switch a.Action {
	case "get":
		p := map[string]any{}
		if a.Player != "" {
			p["player"] = a.Player
		}
		return rawResult(d.call(ctx, t, "cosmetics.get", p))
	case "reset":
		p := map[string]any{}
		if a.Player != "" {
			p["player"] = a.Player
		}
		return rawResult(d.call(ctx, t, "cosmetics.reset", p))
	case "set":
		if a.Player == "" {
			return nil, nil, fmt.Errorf("set needs player")
		}
		p := map[string]any{"player": a.Player}
		if len(a.Items) > 0 {
			p["items"] = a.Items
		}
		if len(a.Paints) > 0 {
			p["paints"] = a.Paints
		}
		set := func(k string, v any, ok bool) {
			if ok {
				p[k] = v
			}
		}
		set("team_color_index", deref(a.TeamColorIndex), a.TeamColorIndex != nil)
		set("custom_color_index", deref(a.CustomColorIdx), a.CustomColorIdx != nil)
		set("team_color_rgb", deref(a.TeamColorRGB), a.TeamColorRGB != nil)
		set("custom_color_rgb", deref(a.CustomColorRGB), a.CustomColorRGB != nil)
		set("decal", deref(a.Decal), a.Decal != nil)
		set("hidden", deref(a.Hidden), a.Hidden != nil)
		return rawResult(d.call(ctx, t, "cosmetics.set", p))
	default:
		return nil, nil, fmt.Errorf("unknown action %q", a.Action)
	}
}

type itemsArgs struct {
	Action string `json:"action" jsonschema:"search, paints, colors, slots or decals"`
	Query  string `json:"query,omitempty" jsonschema:"name substring, for search"`
	Slot   string `json:"slot,omitempty" jsonschema:"restrict search to a slot"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max results (default 30)"`
}

func (d *Deps) items(ctx context.Context, _ *mcp.CallToolRequest, a itemsArgs) (*mcp.CallToolResult, any, error) {
	const t = 60 * time.Second
	switch a.Action {
	case "search":
		p := map[string]any{"query": a.Query}
		if a.Slot != "" {
			p["slot"] = a.Slot
		}
		if a.Limit > 0 {
			p["limit"] = a.Limit
		}
		return rawResult(d.call(ctx, t, "items.search", p))
	case "paints", "colors", "slots":
		return rawResult(d.call(ctx, t, "items."+a.Action, nil))
	case "decals":
		return rawResult(d.call(ctx, t, "cosmetics.decals", nil))
	default:
		return nil, nil, fmt.Errorf("unknown action %q", a.Action)
	}
}

type ballArgs struct {
	Hidden *bool   `json:"hidden,omitempty"`
	Decal  *string `json:"decal,omitempty" jsonschema:"ball texture name; empty clears"`
}

func (d *Deps) ball(ctx context.Context, _ *mcp.CallToolRequest, a ballArgs) (*mcp.CallToolResult, any, error) {
	p := map[string]any{}
	if a.Hidden != nil {
		p["hidden"] = *a.Hidden
	}
	if a.Decal != nil {
		p["decal"] = *a.Decal
	}
	return rawResult(d.call(ctx, 10*time.Second, "ball.set", p))
}

type carRotateArgs struct {
	Player  string  `json:"player"`
	Degrees float64 `json:"degrees" jsonschema:"yaw change in degrees (positive = clockwise from above)"`
}

func (d *Deps) carRotate(ctx context.Context, _ *mcp.CallToolRequest, a carRotateArgs) (*mcp.CallToolResult, any, error) {
	return rawResult(d.call(ctx, 5*time.Second, "car.rotate", map[string]any{"player": a.Player, "degrees": a.Degrees}))
}

type mapArgs struct {
	Action string `json:"action" jsonschema:"list or change"`
	Map    string `json:"map,omitempty" jsonschema:"internal map name for change; empty string restores the original"`
}

func (d *Deps) mapTool(ctx context.Context, _ *mcp.CallToolRequest, a mapArgs) (*mcp.CallToolResult, any, error) {
	switch a.Action {
	case "list":
		return rawResult(d.call(ctx, 10*time.Second, "map.list", nil))
	case "change":
		return rawResult(d.call(ctx, 90*time.Second, "map.change", map[string]any{"map": a.Map}))
	default:
		return nil, nil, fmt.Errorf("unknown action %q", a.Action)
	}
}

type stadiumArgs struct {
	Enabled         *bool   `json:"enabled,omitempty"`
	Cars            *bool   `json:"cars,omitempty" jsonschema:"also recolour cars with the team colours"`
	BluePrimary     *string `json:"blue_primary,omitempty"`
	BlueSecondary   *string `json:"blue_secondary,omitempty"`
	OrangePrimary   *string `json:"orange_primary,omitempty"`
	OrangeSecondary *string `json:"orange_secondary,omitempty"`
}

func (d *Deps) stadiumColors(ctx context.Context, _ *mcp.CallToolRequest, a stadiumArgs) (*mcp.CallToolResult, any, error) {
	p := map[string]any{}
	for k, v := range map[string]any{"enabled": a.Enabled, "cars": a.Cars, "blue_primary": a.BluePrimary,
		"blue_secondary": a.BlueSecondary, "orange_primary": a.OrangePrimary, "orange_secondary": a.OrangeSecondary} {
		switch x := v.(type) {
		case *bool:
			if x != nil {
				p[k] = *x
			}
		case *string:
			if x != nil {
				p[k] = *x
			}
		}
	}
	return rawResult(d.call(ctx, 10*time.Second, "stadium.colors", p))
}

type fxArgs struct {
	Action          string   `json:"action" jsonschema:"get, set or reset"`
	FocusDistance   *float64 `json:"focus_distance,omitempty" jsonschema:"0-1"`
	FocusBlur       *float64 `json:"focus_blur,omitempty" jsonschema:"2-32"`
	FocusStrength   *float64 `json:"focus_strength,omitempty" jsonschema:"0-1"`
	GreenScreen     *string  `json:"green_screen,omitempty" jsonschema:"None, Red, Green, Blue, Black, White"`
	Filter          *string  `json:"filter,omitempty" jsonschema:"image filter name or None"`
	FilterIntensity *float64 `json:"filter_intensity,omitempty" jsonschema:"0-1"`
	Vignette        *float64 `json:"vignette,omitempty" jsonschema:"0-1"`
}

func (d *Deps) replayFX(ctx context.Context, _ *mcp.CallToolRequest, a fxArgs) (*mcp.CallToolResult, any, error) {
	const t = 15 * time.Second
	switch a.Action {
	case "get":
		return rawResult(d.call(ctx, t, "fx.get", nil))
	case "reset":
		d.fxForget()
		return rawResult(d.call(ctx, t, "fx.reset", nil))
	case "set":
		p := map[string]any{}
		for k, v := range map[string]*float64{"focus_distance": a.FocusDistance, "focus_blur": a.FocusBlur, "focus_strength": a.FocusStrength,
			"filter_intensity": a.FilterIntensity, "vignette": a.Vignette} {
			if v != nil {
				p[k] = *v
			}
		}
		for k, v := range map[string]*string{"green_screen": a.GreenScreen, "filter": a.Filter} {
			if v != nil {
				p[k] = *v
			}
		}
		if len(p) == 0 {
			return nil, nil, fmt.Errorf("set needs at least one control")
		}
		res, err := d.call(ctx, t, "fx.set", p)
		if err == nil {
			d.fxRemember(p)
		}
		return rawResult(res, err)
	default:
		return nil, nil, fmt.Errorf("unknown action %q", a.Action)
	}
}

// fxRemember keeps the FX the caller set. A replay reload resets them, so seeks and opens apply them again afterwards.
func (d *Deps) fxRemember(p map[string]any) {
	d.fxMu.Lock()
	defer d.fxMu.Unlock()
	if d.fx == nil {
		d.fx = map[string]any{}
	}
	for k, v := range p {
		d.fx[k] = v
	}
}

func (d *Deps) fxForget() {
	d.fxMu.Lock()
	defer d.fxMu.Unlock()
	d.fx = nil
}

// fxSnapshot returns a copy of the remembered FX (nil when there are none).
func (d *Deps) fxSnapshot() map[string]any {
	d.fxMu.Lock()
	defer d.fxMu.Unlock()
	if len(d.fx) == 0 {
		return nil
	}
	out := make(map[string]any, len(d.fx))
	for k, v := range d.fx {
		out[k] = v
	}
	return out
}

// reapplyFX puts the remembered FX back after a reload has finished. It runs from the tools, after the seek has
// returned and the replay is parked: never from inside the plugin's load (BUG-0001).
func (d *Deps) reapplyFX(ctx context.Context) {
	if snap := d.fxSnapshot(); snap != nil {
		_, _ = d.call(ctx, 15*time.Second, "fx.set", snap)
	}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
