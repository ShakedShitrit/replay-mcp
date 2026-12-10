# Shot recipes

Pick the camera from what the moment is. Presets are in `shot_preset` / `record_clip shot=`; they follow the
shot's player and the ball automatically, and work for either team (blue attacks +Y, orange attacks -Y).

| Moment | Preset | Why | Speed |
|---|---|---|---|
| Ground shot, flick, dribble goal | `ball_chase` | Behind the player, always aimed at the ball. Reads as gameplay. | 1 |
| Aerial, double touch, flip reset | `orbit_car` | Half a turn around the car; shows the mechanic. | 0.5 around the touch |
| Long shot, shot into the corner | `goal_line_low` | Fixed inside the net, low, aimed at the ball: the ball arrives at the lens. | 1, slow for the last second |
| Big reveal (ceiling shot, redirect) | `reveal_pullback` | Starts tight on the car, pulls back and up to show ball and goal at the shot. | 1 |
| Team play, passes, rotations | `top_down` | Whole pitch layout, ball-centred. Use as an establishing cut. | 1 |
| A goal you want to end on | `follow_then_whip` | Chase, then a fast whip to the goal-line view just after the shot. | 1 |

Slow motion is `speed: 0.5` (or `0.25`) on the whole clip. For a "slow only the touch" look, record the
clip at 1, and ramp speed in HyperFrames using the telemetry touch events (see hyperframes-handoff.md).

## Build-up, hit, finish

A strong moment is usually three beats. Record them as separate clips so the edit can cut between angles:

1. **Build-up** (`pre` 4–6 s, `ball_chase` or `top_down`): how the play developed.
2. **The hit** (±1.5 s around the anchor, `orbit_car` or `reveal_pullback`, `speed` 0.5): the touch.
3. **The finish** (`post` 2–3 s, `goal_line_low` or `follow_then_whip`): the ball in the net, then the reaction.

## Look

- Keep the HUD hidden (default). A visible scoreboard cuts badly in a montage.
- Depth of field: `replay_fx` `focus_distance`, `focus_blur` and `focus_strength` are the F-menu sliders. Their effect depends on the camera and the scene and the ranges here were not tuned for looks, so try values and judge with `preview_frame` at several moments.
- `vignette` 0.3–0.6 for a cinematic frame; `1` is the default and quite heavy.
- A custom `filter` shifts the whole palette; keep it the same across clips of one montage.
- Hide the ball (`ball hidden:true`) for car-only mechanics shots; pair with `orbit_car`.
- Re-check cosmetics after `replay_open` and `map change`; preview before recording.

## Custom camera tracks

`camera_track set` takes keyframes on the **replay timeline** (replay seconds, not clip seconds). Get replay
seconds from a moment's `start`/`anchor`/`end`. Each key has a position (`pos`), an aim (`look`, or a fixed `rot`),
and optional `fov` and `roll`:

```json
{
  "interp": "spline",
  "keys": [
    {"t": 141.0, "pos": {"target": "car:SomePlayer", "offset": {"x": 0, "y": -300, "z": 120}},
                 "look": {"target": "car:SomePlayer", "offset": {"x": 0, "y": 0, "z": 40}}, "fov": 85},
    {"t": 143.8, "pos": {"target": "ball", "offset": {"x": 0, "y": -900, "z": 400}},
                 "look": "ball", "fov": 100}
  ]
}
```

- `pos` / `look`: `{x,y,z}` (fixed point), `"ball"`, `"car:<player>"`, or `{target, offset, frame}`. `frame: "heading"` makes the offset relative to the target's facing (x forward, y right, z up); `"world"` (default) uses pitch coordinates.
- `interp`: `linear`, `smooth` (ease per segment, default) or `spline` (Catmull-Rom positions; needs 3+ keys to curve).
- Because keys use replay time, the same track records identically at any `speed`.
- Targets that disappear (a demolished car) hold their last position.
- Pitch is about 8192 x 10240 uu (x ±4096, y ±5120), goals at y ±5120, ceiling at z 2044.
- Load with `camera_track`, check with `preview_frame frame=` at the key times, then record with `record_clip` (no `shot`); end it with `camera_track clear`.
