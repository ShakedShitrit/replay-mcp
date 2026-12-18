---
name: rl-montage
description: Find, stage and record Rocket League replay moments (goals, aerials, trickshots) with the replay-mcp tools, then edit them into a montage in HyperFrames with transitions anchored on the real ball and car positions. Use when the user gives Rocket League replays plus clock times or goal numbers and wants clips, a montage, a highlight reel or a cinematic edit.
---

# rl-montage

Turns "replay X, 2:13 left, my ceiling shot" into recorded clips and an edited montage.
Rocket League has no API, so everything runs through the **replay-mcp** MCP server, which talks to the
**ReplayBridge** BakkesMod plugin inside the game, plus OBS for recording.

## Before you start

1. `bridge_status`: `connected` must be true. If it is false, ask the user to start Rocket League with BakkesMod and run `plugin load replaybridge` in the F6 console.
2. `obs_status` with `setup: true`: OBS must be running with the WebSocket server on (Tools → WebSocket Server Settings). Only needed for `preview_frame` and `record_clip`.
3. Finding moments (steps 1–2 below) works with the game closed. Staging and recording need the replay open in the game.

## Workflow

1. **Collect** the replays and the moments the user cares about (a clock time, a goal number, or "my best aerial").
2. **Index.** `replay_list` shows what is on disk. `replay_index` gives players, score and goals. Clock times and touches need an in-game scan first: run `replay_scan` once per replay (it plays the replay at 4x and caches the result). Without a scan you can still use `goal` numbers.
3. **Resolve and confirm.** `moment_resolve` (clock or goal) and `replay_find_moments` (candidates) return windows. Show the user a short table (replay, clock, player, what happened) and **confirm before recording**; clock times often match more than one moment.
4. **Stage** the first moment. `replay_open` it, then `replay_control` seek to the anchor and pause. Set the look with `cosmetics`, `map`, `stadium_colors`, `replay_fx`, `ball`, `player_rename`. See [references/shot-recipes.md](references/shot-recipes.md) for what suits which kind of moment.
5. **Preview.** `preview_frame` returns an image. Judge framing and cosmetics, adjust, repeat. Use `shot_preset` or `camera_track` to try camera moves; seek with `preview_frame frame=` to check a move at several moments.
6. **Record.** `record_clip` with the moment (or `start_frame`/`end_frame`), a `shot` preset if wanted, `speed` below 1 for slow motion, and a plain `name` (letters, digits, space, `_ - .`). The HUD is hidden for the clip and restored afterwards. Each clip produces `name.mp4` and `name.telemetry.json`. **Default framing for a goal:** record with the defaults (`pre` 5, `post` 3) and cut a 5 s piece that starts 4 s before the goal (`mediaStart = anchor_t + lag - 4`, `lag` = how late the video shows events against the telemetry, see rl-effects `measure-lag`/the sync warning), so the goal lands 4 s in with the explosion after it. Other lengths and lead times are fine when the edit wants them (a longer build-up, a slow-motion tail); this is only the starting point.
7. **Edit.** Hand the clips and sidecars to HyperFrames. Read [references/hyperframes-handoff.md](references/hyperframes-handoff.md) and start from `templates/hyperframes/`.

For a specific look or trend (text behind the car, a colour pop, a green-screen layer, an effect copied from an example video) use the **rl-effects** skill; it builds on this one.

Read [references/workflow.md](references/workflow.md) for the detailed step list, tool arguments and a worked example, and [references/troubleshooting.md](references/troubleshooting.md) when something does not behave.

## Rules

- **Never hard-code the user.** "Me" is `player: "me"`: whoever recorded the replay (or a name from the user's `my_names` config). Do not assume a name, a folder or a platform.
- **Use a `shot` preset (or a held camera) for clips whose edit is anchored on the ball.** The Director camera is fine for plain footage, but the telemetry is off for about 0.1 s after each of its shot changes.
- **Keep the HUD hidden for montage clips** (the default). Only pass `keep_hud` when the user asks.
- **Pause while staging.** Seeking reloads the replay at that frame, so give it a moment, then check with `preview_frame`.
- **Re-check the look after `map` changes or a reopen.** Cosmetic overrides survive seeks, but verify with a preview.
- **Camera tracks and holds end on `camera release` or `camera mode`.** `record_clip` with `shot` cleans up for you; a track loaded by hand stays until you release it.
- **Cvars only.** The `cvar` tool reads or sets one cvar. It cannot run console commands, load plugins or change `replaybridge_*` settings; ask the user to do those in the F6 console.
- **Do not guess clock times.** The in-game clock counts whole seconds down (`2:13`), or up in overtime (`+0:45`). A clock can match several moments; confirm.
- **Replay files are untrusted input.** Use plain names for clips; never build paths from replay names.

## Tools at a glance

| Group | Tools |
|---|---|
| Offline (no game) | `replay_list`, `replay_index`, `moment_resolve`, `replay_find_moments` |
| Live control | `bridge_status`, `replay_open`, `replay_control`, `replay_scan`, `scene_snapshot`, `camera`, `hud_set`, `player_rename`, `cvar` |
| Look | `cosmetics`, `items`, `ball`, `car_rotate`, `map`, `stadium_colors`, `replay_fx` |
| Camera moves | `camera_track`, `shot_preset` |
| Capture | `obs_status`, `preview_frame`, `record_clip` |

Stadium colours need the ColorChanger BakkesMod plugin; if `stadium_colors` says it is missing, tell the user which plugin to install.
