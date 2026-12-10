# Telemetry sidecar (`<clip>.telemetry.json`)

One file per clip, in **clip time** (seconds from the first frame of the trimmed `.mp4`). Version 1.

```json
{
  "version": 1,
  "video":  {"file": "a.mp4", "width": 1920, "height": 1080, "fps": 60, "duration": 7.981,
             "sync": {"video_at": 1.358, "wall_at": 1796925588009.6, "uncertainty_ms": 8.33, "method": "resume_onset"}},
  "replay": {"id": "0123ABCD…", "path": "…", "map": "ShatterShot_P",
             "start_frame": 2291, "end_frame": 2464, "anchor_frame": 2398, "anchor_t": 5.0256, "speed": 1},
  "players": [{"name": "PlayerOne", "team": 0}, {"name": "PlayerTwo", "team": 1}],
  "frames": [ { … } ],
  "events": [ { … } ]
}
```

## `frames[]`: one entry per game frame the plugin sampled

```json
{"t": 0.8327, "frame": 2308, "clock": 87, "speed": 1,
 "camera": {"loc": [-2642.5, 2703.5, 521.1], "rot": [-18.4, 89.1, 0], "fov": 85.7},
 "ball":   {"loc": [-2564.6, 3012.8, 206.3], "speed_kph": 53.5,
            "screen": {"x": 0.394, "y": 1.017, "visible": true, "r": 261.6, "ry": 290.1}},
 "cars":   [{"player": "PlayerOne", "loc": [-2640.1, 3034.5, 382.1], "boost": 0.544, "on_ground": true, "supersonic": false,
             "screen": {"x": 0.505, "y": 0.582, "visible": true, "r": 368.2, "ry": 369.3}}]}
```

| Field | Meaning |
|---|---|
| `t` | Seconds into the clip. Samples are one per **game** frame (about 30 per game second, fewer per video second at slow motion), not one per video frame; interpolate between them. |
| `frame`, `clock` | Replay frame number and the in-game clock (whole seconds remaining; overtime counts up). |
| `speed` | Playback speed at that sample (1, 0.5, …). |
| `camera.loc` / `rot` / `fov` | World position in Unreal units (uu); rotation `[pitch, yaw, roll]` in degrees; **horizontal** FOV in degrees, the one the game actually drew with. |
| `ball.loc`, `speed_kph` | World position and speed. |
| `*.screen.x`, `.y` | Position in the video frame, **0–1 from the top-left** (can fall outside 0–1 when the object is off screen). Multiply by the video width/height for pixels. |
| `*.screen.visible` | True when the point is in front of the camera and inside the frame. |
| `*.screen.r`, `.ry` | On-screen radius in **video pixels**, horizontal and vertical. The ball's outline stretches toward the screen edges at wide FOV, so `ry` can exceed `r`. Cars: a rough size, not a bounding box. |
| `cars[].player` | Player name (as shown in the replay; honours `player_rename`). |
| `cars[].boost` | 0–1. `on_ground`, `supersonic` are only present when true. |

## `events[]`

```json
{"t": 5.0256, "type": "anchor", "frame": 2398}
{"t": 0.799,  "type": "touch",  "player": "PlayerOne", "team": 0, "frame": 2307}
```

- `anchor`: the key moment the clip was built around (the shot or the goal). Also `replay.anchor_t`.
- `touch`: a ball touch by a car. Touches within 0.15 s of each other are merged.
- `camera_cut`: the Director camera cut to another shot (the camera jumped more than 1000 uu between two samples). **The plugin reports the new camera about 0.06 s before the game draws it**, so screen positions are wrong from this event's `t` until about 0.12 s later. `RL.reliable(clip, t)` tells you. Clips recorded with a held camera, a camera track or a `shot` preset have none.

## Accuracy

- `video.sync.method`: `resume_onset` means the video was aligned on the exact frame where playback resumed (about ±8 ms). `obs_timecode` means that fallback was used and overlays may lag by up to a second: re-record.
- Screen positions come from the camera pose and FOV. They match the video when the camera is held or driven by a track. With the Director camera they match except for about 0.1 s after each `camera_cut`.
- All world coordinates are Unreal units: the pitch is about x ±4096, y ±5120, ceiling z 2044; the ball radius is about 93 uu.
