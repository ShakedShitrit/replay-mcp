# Workflow in detail

## 1. Find the moments

```
replay_list                                  # newest first; names are file names without .replay
replay_index  {replay}                       # players, score, goals (with the shot that scored)
replay_scan   {replay}                       # in-game, ~1/4 of the replay's length; caches clock + touches
moment_resolve {replay, clock:"2:13"}        # windows around what happened at that clock value
moment_resolve {replay, goal:2}              # the same, by goal number
replay_find_moments {replays:[...], player:"me", kinds:["aerial_goal","high_aerial"]}
```

- `clock` is the in-game clock: `"2:13"` counts down, `"+0:45"` is overtime. The clock ticks in whole seconds, so a value can cover a goal and a touch; `moment_resolve` ranks the candidates (goal, then touches by `player`). `slack` widens the match by a few seconds if the user is unsure.
- `player: "me"` resolves to whoever recorded the replay, or the first name in the user's `my_names` config that played in it.
- Windows have `pre` (default 5 s) before the anchor and `post` (default 3 s) after it. Use a larger `pre` for build-ups and a smaller `post` for a quick cut.
- Present the result as a table and **ask the user to confirm** before recording.

## 2. Stage

```
replay_open    {replay, time?}                # loads it in the game (can take several seconds)
replay_control {action:"seek", frame:2398}    # exact frame, pauses there
replay_control {action:"seek", time:143.7}    # replay seconds
preview_frame  {frame?, width?}               # image of what the game shows
```

Cosmetics (all override what the replay recorded, and survive seeks):

```
cosmetics {action:"get"}                                           # every player's loadout
cosmetics {action:"set", player:"<name>", items:{body:"Octane", wheels:"OEM"}, paints:{body:"Crimson"}}
cosmetics {action:"set", player:"<name>", team_color_rgb:"#ff2d55", custom_color_rgb:"#00e5ff"}
cosmetics {action:"set", player:"<name>", decal:"<AlphaConsole decal>", hidden:false}
cosmetics {action:"reset"}
items {action:"search", query:"octane", slot:"body"}               # find ids/names
items {action:"decals"} / {action:"paints"} / {action:"colors"} / {action:"slots"}
ball {hidden?, decal?}                  car_rotate {player, degrees}
map {action:"list"} / {action:"change", map:"Park_Night_P"}        # reloads at the current frame
stadium_colors {enabled:true, blue_primary:"#...", orange_primary:"#..."}   # needs ColorChanger
player_rename {player, name}            # omit name to restore
```

Replay FX (the in-game `F` menu):

```
replay_fx {action:"set", focus_distance:0.05, focus_blur:16, focus_strength:0.6}
replay_fx {action:"set", filter:"Comic_Book", filter_intensity:0.8, vignette:0.5, green_screen:"None"}
replay_fx {action:"reset"}
```
`focus_distance` 0–1, `focus_blur` 2–32, `focus_strength` 0–1, `vignette` and `filter_intensity` 0–1. Read the current values with `get` before changing them.

Camera:

```
camera {action:"get"} / {action:"modes"} / {action:"mode", mode:"Camera_Director"}
camera {action:"focus", player:"<name>"}                  # player camera
camera {action:"set", location:{x,y,z}, look_at:{x,y,z}, fov:90}   # holds until release
camera {action:"release"}
camera {action:"player_settings", player, fov, distance, height, pitch, stiffness, swivel_speed}
shot_preset {replay, preset:"reveal_pullback", goal:2}
camera_track {action:"set", interp:"spline", keys:[...]}  # see shot-recipes.md
```

## 3. Record

```
record_clip {replay, goal:2, shot:"reveal_pullback", speed:1, name:"goal2_reveal"}
record_clip {replay, clock:"1:22", player:"me", pre:6, post:2, speed:0.5, name:"aerial_slowmo"}
record_clip {replay, start_frame:2291, end_frame:2464, anchor_frame:2398, name:"manual"}
```

- A clip takes about its own length in real time (twice that at `speed: 0.5`).
- Output goes under the configured workspace: `<workspace>/clips/<replay id>/<name>.mp4`, `.telemetry.json`, `.meta.json`. The result lists the paths.
- `warnings` in the result matter: if it says the resume sync failed, overlays drawn from the telemetry may lag the video by up to a second. Re-record.
- Slow motion is recorded natively (the replay plays at `speed`), so it is smooth, not interpolated. The sidecar's `speed` field says what it was.

## 4. Worked example

User: "replay 0123ABCD… goal 2, and PlayerTwo's aerial around 1:22, make a 15 s montage with a ball-anchored cut".

1. `replay_scan` (if no clock data yet), `moment_resolve goal:2`, `moment_resolve clock:"1:22" player:"PlayerTwo"`; confirm the table.
2. `replay_open`, then `preview_frame` at each anchor to check cosmetics/FX.
3. `record_clip goal:2 shot:"reveal_pullback" name:"a"`, then `record_clip clock:"1:22" player:"PlayerTwo" shot:"ball_chase" name:"b"`.
4. Copy `templates/hyperframes/` to a new project folder, copy the clips into `clips/`, run `embed-telemetry.mjs` on each sidecar, set the template's timings from the clip lengths and anchors, and render per [hyperframes-handoff.md](hyperframes-handoff.md).
