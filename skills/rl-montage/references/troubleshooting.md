# Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `bridge_status` says not connected | The game is not running, BakkesMod is not injected, or the plugin is not loaded. Ask the user to run `plugin load replaybridge` in the F6 console. After a rebuild: `plugin unload replaybridge`, then `plugin load replaybridge`. |
| Every live tool fails with "no replay is open" | `replay_open` the replay first. Replays also close if the user leaves the replay viewer. |
| `obs_status` unreachable | OBS is not running or its WebSocket server is off (Tools → WebSocket Server Settings). Then `obs_status` with `setup: true` creates the capture scene. |
| `preview_frame` is black | The OBS "Rocket League" source is not capturing the game window. Open OBS and check the source; run `obs_status setup:true`. |
| `moment_resolve` by clock finds nothing | The replay has not been scanned. Run `replay_scan` once, or use `goal`. Also try `slack: 2`; the clock ticks in whole seconds. |
| Clock matches several moments | Expected. Show the candidates and let the user pick; `player` ranks one player's events first. |
| `record_clip` warning "resume sync failed" | The recording could not be aligned to the game, so overlays may lag. Re-record. If it repeats, check OBS is capturing the game and not paused/recording elsewhere. |
| Clip ends before the goal, or overlays are a second off | The start sync fell back to the raw OBS timecode, which runs about a second behind the game. `record_clip` now falls back to camera-motion sync first (its warning says "aligned by camera motion"); if both fail it says so, and the clip needs a longer `post`. Old clips can be checked by correlating the sidecar's camera speed with the video's frame-to-frame change. |
| `record_clip` fails with "the recording shows a frozen picture" | OBS is capturing something that does not move: Rocket League is minimized or covered by another window, or OBS's game-capture source is hooked to a previous game process (an older build reported success and the clip was the main menu). Restore the game window; if it persists, open the source's Properties in OBS and press OK (or hide and show it), then record again. |
| `record_clip` says the green pass failed (`fx.set: context deadline exceeded`) or the connection was lost | The game crashed or hung at the replay reload (BUG-0001, docs/BUG-0001-rocket-league-crashes.md). Relaunch the game and BakkesMod and record again; relaunch every 10-15 clips. |
| Anything wrong in an effect montage (ghostly ball, scenery over the words, chopped words) | See `skills/rl-effects/references/troubleshooting.md`, and run `node skills/rl-effects/scripts/selftest.mjs` to find out whether the scripts or the footage are at fault. |
| Clip has a HUD | `keep_hud` was set, or `hud_set` was changed. `hud_set {all:false}` hides it again. |
| Camera does nothing / snaps back | A held camera or track is active, or the mode is not Fly. `camera release` then `camera mode`. `camera set` clears the focus player automatically. |
| Replay FX sliders do nothing | They only apply in the replay viewer; use `replay_fx get` to see current values. After a game update the plugin's reflection layer may not find the settings; tell the user and check the plugin log. |
| Cosmetics reverted | They re-apply on loadout hooks and survive seeks. After `replay_open` or `map change` re-check with `cosmetics get` and `preview_frame`; reapply if needed. |
| `stadium_colors` fails | Needs the ColorChanger BakkesMod plugin (bakkesplugins.com); load it from the F6 console or the BakkesMod plugin manager. |
| `cvar` refuses a name | `replaybridge_*` settings and console commands are blocked on purpose; the user changes them in the F6 console. |
| Ball ring / pinned label misses the ball in HyperFrames | The telemetry is clip-time; check `data-media-start` and playback rate in the composition, and that `video.sync.method` is `resume_onset`. |
| `ballMatchCut` throws | The ball is not inside the frame, is too close to the edge for the zoom, or a Director `camera_cut` is within 0.12 s. Use `RL.visibleBallTime(clip, from)` or move the cut, or re-record the clip with a `shot` preset. |
| Overlay is off for a moment in a Director clip | The Director camera cut to a new shot; see `camera_cut` in telemetry-schema.md. Avoid anchoring effects there, or record with a preset. |
| Render is silent | Every `<audio>` needs an `id`; a `muted` video has no sound. |

## Where to look

- The plugin logs (prefixed `[ReplayBridge]`) to the BakkesMod console (F6) and to `bakkesmod.log` in the BakkesMod folder under `%APPDATA%`.
- `bridgectl` (built with the server) calls any plugin method directly: `bridgectl bridge.methods`, `bridgectl replay.info`.
- Raw recordings stay in OBS's recording folder; the trimmed clip and sidecar are under the replay-mcp workspace (`<workspace>/clips/<replay id>/`).
