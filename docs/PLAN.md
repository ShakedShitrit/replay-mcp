# Plan: `replay-mcp`, a Rocket League replay control MCP and the `rl-montage` skill

> Restored from the plan-mode file of 2026-12-08 and updated on 2026-12-09 to match
> the decisions made and the code written since then. A "Status" section at the
> end tracks what is done.

## Context
The goal: give Claude a set of replays and moments ("replay X, 2:13 left, my ceiling shot"), and have Claude:
1. find the exact frames,
2. stage the shot (camera, cosmetics, stadium, Replay FX, HUD),
3. record a clean clip,
4. edit a montage in HyperFrames, with transitions driven by real scene data (ball and car screen positions, team colors, camera motion).

Rocket League has no public API. The only way to control a live replay is from inside the game through BakkesMod. ReplayManipulatorOpenSource (MIT, C++ BakkesMod plugin) already does cosmetics, names, stadium, ball hiding, per-player camera and dollycam loading, but only through an ImGui UI with no IPC. This project adds:
- remote control,
- live and recorded telemetry,
- programmable cameras,
- Replay FX control (the in-replay `F` menu),
- recording,
- replay indexing,

all exposed as MCP tools, plus a skill that runs the full montage workflow.

### Decisions
- The MCP is written in **Go**. Module: `github.com/ShakedShitrit/replay-mcp`.
- **No third-party replay parser binaries.** rrrocket was dropped because it is an unvetted binary. Go parses only the `.replay` **header** itself (players, goals, score, map, frame count, recorder name). Everything that needs the simulation (clock, frame→time map, touches, positions, camera) comes from **our own plugin inside the game**, which is the single source of truth.
- **Transport: Windows named pipe `\\.\pipe\replaybridge`**, newline-delimited JSON-RPC 2.0. No TCP port and no token file. The pipe is local to the machine.
- Recording: **OBS (obs-websocket v5) by default**; ffmpeg as a fallback backend.
- Moments are given as the **in-game clock** (for example "2:13", or "+0:45" in overtime).
- **Shareable, nothing personal hard-coded.** No player names, usernames or user folders in code or the skill. "Who am I" comes from the replay header (`PlayerName`, the player who saved the replay) or from the optional `my_names` config. Paths are found at runtime with fallbacks (OneDrive Documents, `%APPDATA%`, `%LOCALAPPDATA%`).

## Architecture
```
Claude ──MCP(stdio)──> replay-mcp.exe (Go) ──named pipe \\.\pipe\replaybridge (NDJSON JSON-RPC)──> ReplayBridge.dll (BakkesMod plugin, inside RL)
                            │ ├─ replayfile: .replay header parser (pure Go) + index cache (header + in-game scan)
                            │ ├─ OBS obs-websocket v5 (record, screenshot)  | ffmpeg (sync probe, trim; fallback recorder)
                            │ └─ workspace/  clips/*.mp4 + *.telemetry.json + *.meta.json
                            └─ skills/rl-montage → hands clips + telemetry to /hyperframes
```

## Repo layout (current)
```
replay-mcp/
  go.mod
  cmd/replay-mcp/main.go          # MCP server (modelcontextprotocol/go-sdk), config load
  cmd/bridgectl/main.go           # debug CLI: call any plugin method from the shell
  internal/config/                # JSON config: $REPLAY_MCP_CONFIG or %APPDATA%\replay-mcp\config.json
                                  #   demos_dir, workspace, cache_dir, my_names, ffmpeg_path,
                                  #   bridge.pipe, obs.{addr,password,source}, recorder.{backend,fps,width,height,encoder}
  internal/bridge/                # pipe client (dial_windows.go via go-winio), JSON-RPC calls, notifications, reconnect
  internal/replayfile/            # header.go (pure-Go header parser), index.go, loader.go (cache by file hash)
  internal/moment/                # resolve "2:13" / "+0:45" → frame window; find.go = candidate moments
  internal/camera/                # vector math, world→screen projection (UE horizontal FOV, aspect), ball sphere outline
  internal/obs/                   # obs-websocket v5 client (goobs)
  internal/telemetry/             # sidecar schema + writer, screen-space enrichment
  internal/clip/                  # record_clip orchestration; sync.go = resume-onset video sync
  internal/tools/                 # MCP tools: offline.go, live.go, look.go, capture.go
  plugin/ReplayBridge/            # C++ BakkesMod plugin (CMake; nlohmann-json vendored)
    src/PipeServer.*              # named pipe server thread, NDJSON
    src/Bridge.*, Dispatcher.*    # method → handler, run on the game thread; WaitJob.h for long calls
    src/handlers/{Replay,Scene,Camera,Fx,Telemetry,Misc,Debug}Handlers.cpp
    src/Scanner.*                 # replay.scan: fast play-through → frame/time map, clock segments, touches
    src/Cosmetics.*               # loadouts, paints, decals, visibility, map, stadium colours (ReplayManipulator approach, MIT)
    src/Reflection.*              # minimal UE3 reflection for state the SDK does not wrap (Replay FX)
  skills/rl-montage/              # TODO (M6)
  scripts/install.ps1             # TODO (M6)
```

## In-game plugin: ReplayBridge (C++)
- **Transport:** a named pipe server thread reads NDJSON JSON-RPC requests. Handlers run **on the game thread** (wrappers are not thread-safe), drained from a tick hook. Long operations (wait, scan) run as jobs that complete over several ticks, and the reply goes back through the pipe thread.
- **Lifecycle:** `replay.opened` / `replay.closed` notifications. Cosmetic overrides are stored and re-applied from the loadout and material hooks, as ReplayManipulator does, so they survive seeks and reloads.
- **Reflection:** Replay FX and a few other values are not in the BakkesMod SDK. `Reflection` finds the game's name and object tables by scanning for content that looks right and calibrates offsets against known layouts. Nothing is hard-coded per game build, and every memory access is SEH-guarded.
- **Methods (implemented):**
  - `bridge.ping`, `bridge.methods`
  - `replay.open`, `replay.info`, `replay.pause`, `replay.seek`, `replay.speed`, `replay.wait_until`, `replay.scan`
  - `clock.now`
  - `scene.snapshot`: ball, cars (team, name, transform, velocity, boost, paint), team colours, map, camera
  - `camera.get`, `camera.set`, `camera.mode`, `camera.modes`, `camera.focus`, `camera.player_settings`, `camera.release`
  - `fx.get`, `fx.set`, `fx.reset`: Replay FX (focus distance, blur and strength, and the other F-menu values)
  - Cosmetics, registered by `Cosmetics`: loadout get/set/reset, item search, paints and colour palettes, decals and ball textures (AlphaConsole format), ball hide, car rotate, map change, stadium colours (through the ColorChanger plugin)
  - `player.rename`, `hud.set`, `cvar` (read or set one cvar; console commands can't be run)
  - `telemetry.start`, `telemetry.stop`
  - `reflect.*`, `debug.*`: diagnostics only
  - `camera.track.set`, `camera.track.get`: a track is a set of keyframes (replay time → position, look-at target or rotation, FOV, roll). Positions and aim points are a fixed point, the ball, or a car, with an offset in world or heading space. Interpolation is linear, smooth or spline (Catmull-Rom). It is evaluated every frame against the *replay time*, so re-records match at any playback speed. `camera.release` and `camera.mode` end it.

## Go MCP server: tool surface
- **Offline** (`offline.go`): `replay_list`, `replay_index`, `moment_resolve`, `replay_find_moments`. The header provides goals and score. Clock mapping and touches come from the cached result of an in-game `replay_scan`.
- **Live** (`live.go`): `bridge_status`, `replay_open`, `replay_control`, `replay_scan`, `scene_snapshot`, `camera`, `hud_set`, `player_rename`, `cvar`.
- **Look** (`look.go`): `cosmetics`, `items`, `ball`, `car_rotate`, `map`, `stadium_colors`, `replay_fx`.
- **Capture** (`capture.go`): `obs_status`, `preview_frame` (returns an **image** so Claude can judge the framing before recording), `record_clip`.
- **Shots** (`shots.go`, package `internal/shots`): `camera_track` (raw keyframes), `shot_preset` (Go generates the keyframes: `ball_chase`, `orbit_car`, `goal_line_low`, `reveal_pullback`, `top_down`, `follow_then_whip`), and `record_clip shot=<preset>`, which applies a preset for one clip and restores the camera mode.
- **Planned:** `record_batch(shots.json)`.

### `record_clip` steps
1. Stage the scene: cosmetics, FX, camera, and hide the HUD (restored afterwards).
2. Seek to `start - preroll` and pause.
3. Start the OBS recording and wait for `RecordStateChanged: started`.
4. Start telemetry, then unpause.
5. `wait_until(end)`, then stop the recorder and telemetry.
6. **Sync by the moment playback resumes, not by the OBS timecode.** The OBS timecode leaves out the capture delay, which varied from about 0.2 s to over 1 s. The paused frames are perfectly still, so the first video frame that changes is the first frame drawn after unpausing. It is matched to the first telemetry sample after resume, which pins timing to within ±8 ms. A green flash through Replay FX was tried and dropped because FX changes take effect a few hundred ms late.
7. Trim to the exact window with ffmpeg and write `clip.mp4`, `clip.telemetry.json` and `clip.meta.json`.

Slow motion is recorded natively by playing the replay at `speed<1`, so it is real smooth slow-mo, and the telemetry records the speed.

## Telemetry sidecar (the key to the transitions)
Each frame stores:
- `t_video` and `replay_time`, the clock, and the playback speed,
- camera position, rotation and FOV (the FOV the game is actually drawing with),
- ball world position and velocity, plus **screen {x,y (0–1), visible, radius}**. The radius comes from the ball's true projected sphere outline, which is stretched near the screen edges at wide FOVs, and uses the real ball size reported by the plugin (Dropshot's ball is bigger),
- each car's world position and rotation, plus screen {x, y, visible, bbox}, team, name, and `paint_hex`,
- events with `t_video`: goals, touches, demos.

The static header holds map, team colors, resolution and fps. In HyperFrames, this lets clips:
- zoom or mask-wipe centered on the ball,
- match-cut from the ball in one clip to the ball in the next,
- whip transitions aligned with the ball's velocity direction,
- run speed ramps keyed on touch events,
- show name callouts pinned to cars,
- use team-color palettes.

## Skill: `rl-montage` (M6)
`SKILL.md` covers:
- **Prerequisites check:** `bridge_status` and `obs_status`.
- **Workflow:**
  1. Collect replays and moments from the user. Identify "me" from the replay header or `my_names`, never a hard-coded name.
  2. `replay_index` (and `replay_scan` if the replay has no cached scan), then `moment_resolve`, then confirm the moments with the user in a table.
  3. Plan shots per moment from `shot-recipes.md` (the build-up, the hit and the goal angle).
  4. `preview_frame` and iterate on the framing, cosmetics and FX.
  5. `record_clip` (later `record_batch`).
  6. Hand off to `/hyperframes` (general-video, montage) with the clips and sidecars.
  7. Use `hyperframes-handoff.md`, which documents the telemetry-driven transition recipes and the template helpers (`ballAt(t)`, `carAt(id,t)`, `eventsOf(kind)`), plus beat sync via `music-to-video` when music is provided.
- **Guardrails:** always hide the HUD for montage clips, keep the replay paused while staging, re-snapshot after a map change, and prefer fixed or held cameras for ball-anchored transitions until the Director camera issue is fixed.
- **References:** `workflow.md`, `shot-recipes.md`, `telemetry-schema.md`, `hyperframes-handoff.md`, `troubleshooting.md`, plus `templates/hyperframes/`.

## Milestones
1. **Go skeleton + offline indexing:** config, MCP server, header parser, index cache, clock→frame resolver, find_moments. *Verify:* unit tests on a real `.replay`; `moment_resolve("2:13")` lands inside the scorer's goal window.
2. **Plugin core:** pipe server, dispatcher, replay control, scan, scene snapshot, camera, cvar access, HUD toggle. *Verify:* `bridgectl` opens a replay, seeks, pauses, sets the camera and prints a snapshot.
3. **Recording + preview + telemetry:** OBS recorder, `preview_frame`, telemetry sampler, `record_clip` with resume-onset sync. *Verify:* a 6 s clip of a goal is trimmed to within ±1 frame, and the projected ball overlay drawn on the video lands on the ball.
4. **Cosmetics/stadium/names/items/FX:** ReplayManipulator-style features behind RPC, `items` search, map change, stadium colours, Replay FX. *Verify:* change paint, decal, name, stadium and FX, confirm with `preview_frame`, and check that the changes survive seeks.
5. **Camera tracks + shot presets:** keyframe evaluation in the plugin, preset generators in Go. *Verify:* record the same preset at 1× and 0.5× and diff the per-frame camera in the telemetry; they should match at equal replay times.
6. **Skill + HyperFrames template + installer:** `SKILL.md` and references, the template composition, `scripts/install.ps1` (build the plugin, copy the DLL, add the plugin load line, `claude mcp add`, install the skill). *Verify end to end:* given 2 replays and 3 clock times, Claude produces a rendered montage with at least one ball-anchored match-cut transition.

## Status (2026-12-09)
| Milestone | State |
|---|---|
| M1 offline indexing | Done (header parser + cached in-game scan instead of rrrocket) |
| M2 plugin core | Done |
| M3 recording + telemetry | Done, with one known limit: with the Director camera the plugin reports a shot change about 0.06 s before the game draws it, so ball/car screen positions are wrong for ~0.1 s after each cut. The sidecar now marks these as `camera_cut` events and the editing helpers avoid them; fixed/held/track cameras (presets) are exact |
| M4 cosmetics / stadium / FX | Done (loadouts, paints, decals, ball, car rotate, map change, stadium colours, Replay FX, rename) |
| M5 camera tracks + presets | Done: all six presets checked on screen; 1× vs 0.5× recordings of `reveal_pullback` agree (camera-minus-car offset within 20 uu, the rest being sub-frame sampling) |
| M6 skill + template + installer | Written: `skills/rl-montage` (SKILL.md, 5 references), `templates/hyperframes` (helper library, telemetry embed script, starter composition), `scripts/install.ps1` (dry run and server build tested; plugin/MCP/skill install steps not run). The ball match cut was verified in a browser with GSAP and real clips (ball position and size continuous across the cut, no empty edges). `hyperframes check` passes with no findings on the match-cut template project and a real 10.7 s render (1m10s) shows the ball at about the same screen position and size either side of the cut. **Not tested:** the full 2-replay/3-clock-time run, and a real song's audio |
| rl-effects skill | Written (`skills/rl-effects`: method, analysing example videos, effect recipes with honest status, two-pass matte, text-behind-car; `make-matte.mjs`, `embed-words.mjs`, `templates/text-behind`). Verified with real recordings: two-pass recording (`record_clip matte:true`), keying to a VP9 alpha WebM, alignment at two moments, the layered effect in Chrome, lyric card grouping/fit. HyperFrames itself (run via `npx hyperframes`, v0.10.32): `check` passes on the template project and a real 5 s render (1080p60, audio track, 1m28s) shows the words behind the cars. Not run: transcription of a real song, audio sync against a real song |
| rl-effects hardening (2026-12-18) | Built and checked on a real five-clip montage. `make-matte.mjs` `--keyer additive` (the key colour plus added light is background: explosion glow becomes see-through, green cars, balls and flames stay solid, colours from the normal pass, `--shift` for the pass lag); `prepare-clip.mjs` (measure + key + check per clip), `measure-lag.mjs` / `measure-sync.mjs` (frame-exact pass lag; video-to-telemetry lag), `check-matte.mjs` (right clip; shape lined up with the green pass), `verify-render.mjs` (per-clip timing of a finished render plus contact sheets), `selftest.mjs` (17 checks on synthetic clips, one per bug that cost debugging time), `references/troubleshooting.md`. `record_clip` now syncs by camera motion when the resume sync fails (clips were cut about a second before the goal) and fails with a clear message on a frozen picture (minimized window, stale OBS capture). Removed after failing on real frames: a 'smart' key with a morphological fill (blocky bites out of the words), telemetry masks around cars and ball, hiding the matte during explosions |
| ffmpeg recorder backend | Config option exists; recorder not implemented |

### Retest 2026-12-09 (evening)
- Working: all offline tools, `bridge_status`, `replay_open`, seek by frame, `scene_snapshot`, `camera` get/modes/mode/release, `replay_fx` get/set/reset (values read back), `hud_set`, `cosmetics` get/set/reset, `items`, `map list`, `ball`.
- Fixed: `replay_open time` and `replay_control seek time` used frame/fps instead of replay seconds (Go); `player_rename` restore wrote the overridden name back (plugin).
- Fixed: Replay FX `focus_blur` ↔ `focus_strength` were swapped (confirmed with the F-menu slider: Focus Blur = `CameraDOFKernel`, 2-32); `KeepHud` ran outside the `bridge_` null check.
- Working with OBS: `obs_status`, `preview_frame`, `record_clip` (goal #2, 7.98 s, 5 touches).
- Fixed: `camera set` hold didn't keep the pose because the fly camera keeps re-placing itself around its focus actor (the focused player). `camera.set` now clears the focus (`SetFocusActor("None")`); verified holding while paused and playing. A post-hook on `CameraState_ReplayFly_TA.UpdatePOV` also re-applies the hold.
- Fixed: resume sync failed when the pre-roll pause landed on a Director **StadiumSide** shot, which keeps panning while paused. `record_clip` now freezes the current camera pose while parked and hands control back to the previous mode right after resume, and the onset detector accepts small but sustained motion (a held camera only sees the cars and ball move). Verified: `test_goal2_v7` synced at ±8 ms and the ball overlay sat on the ball at most of the sampled times. A later check found the Director camera's shot changes still leave a ~0.06 s window where the telemetry camera leads the video (see the status table and the section below).

### Director camera overlay: mostly fixed, one known limit
In Director camera mode, the ball overlay misses the ball around the moment of the shot during playback. Frozen at that exact frame it matches perfectly, so the projection math is right. During playback the Director camera seems to draw a different view than the one the plugin samples (an extra zoom or pan). A debug plugin build that logs every camera value the game exposes was staged to find which one matches the video. Clips with fixed or held cameras match exactly. When this is done, turn the plugin's debug switch back off.

## Notes and risks
- BakkesMod does not work in online ranked matches. The plugin only acts inside replays.
- Code adapted from ReplayManipulator keeps its MIT attribution.
- Reflection-based features (Replay FX) depend on game memory layout; they find everything at runtime and fail cleanly if a scan doesn't match after a game update.
- Stadium colours require the ColorChanger BakkesMod plugin.
- Untrusted inputs: replay headers and AlphaConsole packs are often shared files. Clip names and folders must be plain names (`clip.SafeName`), pack texture paths must stay inside their folder, and the old `console.exec` escape hatch was replaced by `cvar`, which sets one registered cvar through the cvar API (never the console parser) and refuses `replaybridge_*`.
- Follow-up: the Go client doesn't verify who owns `\\.\pipe\replaybridge`. Another Windows user on the same PC could create it first and feed fake replies. Fix by checking the pipe server's process owner (GetNamedPipeServerProcessId) or by using a per-user pipe name.

### Replay FX and the green screen (found while building rl-effects)
- Choosing a green-screen **colour** (or an image filter) faults (`ProcessEvent faulted`) unless the Special FX panel is open; `None` and the slider controls work either way. The plugin now opens the panel itself (`GFxHUD_Replay_TA.OpenReplayFXMenu`) when a list setting faults, looks the setting up again and retries once.
- The plugin remembers the FX that `fx.set` applied and re-applies them after the replay reloads (seek, open, map change), once the new HUD exists; it gives up after 20 failed tries. `fx.reset` forgets them. Before this, a `record_clip` seek reloaded the replay and dropped the green screen.
- The game's green is `#00FE20`. With the HUD hidden the green screen still renders (cars, ball, flames and smoke on flat green).
- `record_clip` freezes the camera before recording only in Director mode (a player view is handed back by mode, which would change it).

### Director camera: what is known
A Director shot change shows up in the plugin's camera sample (`GetPOV`) about 0.06 s (3 video frames) before the game draws it; this was the same in both recordings checked (telemetry cut at 2.577 s, video cut at 2.633 s). Outside those windows the overlay sits on the ball. Not yet understood: whether the lead is the camera blending, a render-queue delay, or the sample point in the tick. Until it is, the sidecar emits `camera_cut` events and `rl-telemetry.js` (`reliable`, `visibleBallTime`, `ballMatchCut`) avoids [cut − 0.02 s, cut + 0.12 s]. Camera tracks, `shot` presets and held cameras do not have the problem.
