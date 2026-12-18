# BUG-0001: Rocket League crashes during replay reloads

Status: **open; mitigation built, not yet tested in the game.** Opened 2026-12-10. Three crashes in 50 minutes while recording clips.
Nothing below has been confirmed as the cause. Next step: reload the plugin, run the workload in "Plan" step 2 and record the result in the work log.

## Symptom

`RocketLeague.exe` dies while the plugin or MCP tools are driving a replay. The MCP side sees `connection to ReplayBridge lost: EOF`,
or `replay.seek: context deadline exceeded` (when the crash is in the middle of a call). The game then has to be relaunched and the
replay reopened; Claude Code and the MCP server keep running and reconnect on their own.

## Evidence

All times 2026-12-10. Windows Application log, event Id 1000, `RocketLeague.exe` (1.0.10897.0). GPU: GTX 1060 6GB, NVIDIA driver 32.0.15.8266.

| # | Time | Faulting module | Offset | What was happening | Dump |
|---|---|---|---|---|---|
| 1 | 21:06:22 | `nvwgf2umx.dll` (NVIDIA D3D11 driver) | `0x492bf4` | `preview_frame frame=2330` (a seek, which reloads the replay) with a `ball_chase` camera track active. The game log ends on its first line of the reload: `Fully load package: GameInfo_Replay_SF.upk`. | none |
| 2 | 21:49:41 | `nvwgf2umx.dll` | `0x269154` | Right after `replay_open` of a new replay (an underwater map), at the start of `record_clip ... matte:true`. | `RL-...2026.12.10-21.10.51.dmp` |
| 3 | 21:53:35 | **unknown** (address `0x211bab7f5b0`, not in any module) | n/a | Start of the **green pass** of `record_clip matte:true` (the `replay.seek` after the normal pass had just finished). | none |

Earlier crash for comparison: 2026-12-08 22:07, `bakkesmod.dll` offset `0x142e2b`, during earlier plugin work. No other crashes in the 14 days checked.

### What the dump of crash #2 shows (`scripts/minidump-stack.py`)

- Exception `0xc0000005`, a **read of address `0x90`** (null pointer plus a field offset) inside `nvwgf2umx.dll`, on the game's render thread.
- Call chain on that thread: `RocketLeague.exe` -> `d3d11.dll` -> `nvwgf2umx.dll`. **No BakkesMod, ReplayBridge or OBS frames on the crashing stack.**
- In-process at the time: `bakkesmod.dll` + about 30 BakkesMod plugins (including `replaybridge.dll`), OBS `graphics-hook64.dll` (game capture), the Steam overlay (`gameoverlayrenderer64.dll`), the NVIDIA App overlay (`MessageBus.dll`), `discord_game_sdk.dll`.
- The `Launch-backup-*.log` of each crashed session ends abruptly; the "duplicate NetIndex" error bursts before it are normal on every reload and are not the cause.

### The timing lead

`ReplayBridge.dll` was installed at **20:40:31**. That build added `KeepFx` (re-applies remembered Replay FX after each reload) and
`OpenFxMenu` (calls the game's `GFxHUD_Replay_TA.OpenReplayFXMenu` when a colour or filter set faults). All three crashes are after it.
The day's earlier reloads (dozens, before 20:40) did not crash. `KeepFx` runs a reflection scan plus `ProcessEvent` calls
(`SetListValue`, and possibly `OpenReplayFXMenu`) on the first tick after the new HUD appears, i.e. while the new replay is still
building its renderer resources. After any matte recording `fx_state` stays non-empty (`green_screen: "None"` after the restore), so
**every reload after the first matte recording runs that code.** Crash #3's signature (execution in unmapped memory) fits a
call into something stale or half-built better than it fits a plain driver bug.

## Hypotheses

| | Hypothesis | For | Against / unknown | Test |
|---|---|---|---|---|
| H1 | **Our `KeepFx` / `OpenFxMenu` runs ProcessEvent into the GFx/settings objects while the replay is reloading** and destabilises the renderer | Timing (all crashes after 20:40 build); crashes are at reload starts; crash #3 is in unmapped memory; the stack of #2 only proves the *crash site* is the driver, not who put it in a bad state | Clips 1 and 2 recorded fine with the same code; no direct proof | A/B: build with `KeepFx` disabled, run the same reload workload |
| H2 | OBS game-capture hook (`graphics-hook64.dll`) conflicts with the driver during level load | It hooks the same D3D11 path; common cause of driver crashes | Not on the crashing stack; today's earlier hours were crash-free with the same hook | Switch the OBS source to Window Capture (Windows Graphics Capture, no injection) and rerun |
| H3 | NVIDIA driver bug (GTX 1060 on a 2026 driver), made worse by many reloads / long uptime | Fault is inside `nvwgf2umx.dll` twice; first session was 88 min old | Crash #2 happened 39 min in; #3 is not in the driver | Try another driver version; count reloads before each crash |
| H4 | Replay reload by `PlayReplayFromTime` while a camera track / hold is active (`ApplyCameraTrack` every tick) | A track was active in #1; `ApplyCameraTrack` calls `SetLocation/SetRotation/SetFOV/SetFocusActor/SetCameraMode` every tick during load | Dozens of earlier reloads with a track active were fine | A/B: skip track/hold application until `ReplayReady` |
| H5 | Many BakkesMod plugins hooking the same frame | 30 plugins loaded | Dec 8 crash was in bakkesmod.dll itself | Launch with only `replaybridge` loaded |

## Plan

Do these in order; each step should end with a note appended to this file (result, build id, number of reloads survived).

1. **Instrument (small, safe).** Make crashes self-documenting:
   - Plugin: write a line to `bakkesmod.log` at the start and end of every reload-related action (`replay.seek` reload, `KeepFx` apply, `OpenFxMenu`, `ApplyCameraTrack` first tick after a reload) with a monotonic counter, so the last line before a crash names the last action.
   - Add `scripts/minidump-stack.py` output to the triage notes (already in the repo).
   - Go: `bridge` client should report "the game process ended" quickly when the pipe drops instead of waiting for 20-90 s timeouts, and `record_clip` should say which pass and step failed (it already says which pass).
2. **A/B test of H1 and H4 (the actionable ones).** Add a cvar-free switch: `Bridge.fx_keep_enabled` and `Bridge.hold_during_load` toggled by an env var or a plugin cvar `replaybridge_fx_keep` (user sets it in F6; the `cvar` tool refuses `replaybridge_*` on purpose).
   - Variant A (current): `KeepFx` on.
   - Variant B: `KeepFx` off. Instead the Go side re-applies FX explicitly **after** the seek has finished and the replay is paused and stable (`record_clip`: after `replay.seek`, call `fx.set` for the remembered values; this is one deliberate call outside the load).
   - Workload for each: 12 consecutive `record_clip matte:true` of goal 2 of the test replay (47AA0082...) with `ball_chase`, or 24 seeks. Count crashes. Relaunch the game between variants. Because the crash rate is intermittent, a variant is only "better" after 20+ reloads without a crash; say so honestly in the note.
   - Variant C: B plus the camera track/hold only applied once `ReplayReady()` is true.
3. **If H1/H4 do not move it:** H2 (OBS Window Capture; add `obs.capture: "window"|"game"` to the config and to `obs_status setup:true`), then H3/H5 (driver, only `replaybridge` loaded).
4. **Make crashes cheap regardless of the cause.**
   - `record_clip` / a future `record_batch` must be resumable: skip a clip whose `.mp4`, `.telemetry.json` and (for matte) `_green` files already exist and are complete; on `connection lost`, stop with a message "game crashed: relaunch it and call again".
   - Advice in the skills: relaunch the game every ~10 reloads; open each replay once; avoid `preview_frame frame=` (it forces a reload).
5. **Close out:** update `docs/PLAN.md` status, the `rl-effects` and `rl-montage` troubleshooting tables, and delete the hypotheses that were ruled out here.

## How to triage the next crash (copy-paste)

```powershell
Get-WinEvent -FilterHashtable @{LogName='Application'; Id=1000; StartTime=(Get-Date).AddHours(-2)} | Where-Object { $_.Message -match 'RocketLeague' } | Select TimeCreated, Message
```
- Newest `Launch-backup-*.log` in `Documents\My Games\Rocket League\TAGame\Logs` = the crashed session; the last lines say what the game was loading.
- A `.dmp` in the same folder (not always written): `python scripts/minidump-stack.py <dmp>`.
- `bakkesmod.log` in `%APPDATA%\bakkesmod\bakkesmod` has `[ReplayBridge]` lines.

## Work log

- 2026-12-10 21:06 crash #1; analysed event log + game log (nvwgf2umx.dll, ends at replay package load). Noted as "driver, cause unknown".
- 2026-12-10 21:49 crash #2; parsed the minidump by hand (script now in repo). Null read in the driver, no BakkesMod/OBS frames on the stack.
- 2026-12-10 21:53 crash #3; faulting module unknown (heap address), no dump. Noticed all three crashes follow the 20:40 plugin build (KeepFx/OpenFxMenu). Wrote this report and the plan; no code changed for the bug yet.
- 2026-12-17 **Plan step 1 and variants B+C implemented** (commit after 84692e9). Not yet run in the game.
  - Plugin: `KeepFx` (automatic FX re-apply after a reload) is now **off by default**; the cvar `replaybridge_fx_keep` (F6, user only) turns the old behaviour back on for the A side of the A/B test.
  - Plugin: `ApplyCameraHold` (hold and track) does nothing until `ReplayReady("")` is true, so no camera calls happen while a replay is loading.
  - Plugin: `Bridge::Trail` appends timestamped lines to `<bakkesmod>/data/replaybridge/trail.log` (open, write, close per line, so a crash cannot lose it): `reload #N begin ...` for every plugin-started reload, `KeepFx apply`, `OpenReplayFXMenu`. After the next crash read the last lines of that file first.
  - Server: remembers the FX set through `replay_fx` and re-applies them **after** `replay_open`, `replay_control seek` and `preview_frame frame=` have returned; `record_clip` passes them to the recorder, which applies them after its own seek once the replay is parked. The matte's green pass uses the same path (`clip.Request.FX`), so the green screen is applied at the stable moment and restored afterwards.
  - Go tests pass; plugin builds; DLL staged at `%APPDATA%akkesmodakkesmod\plugins\ReplayBridge.dll` (the running game still has the old one in memory until `plugin unload replaybridge` + `plugin load replaybridge`).
  - To run next: variant B+C = this build with the cvar at its default 0. Workload = the remaining montage recordings (clip 3 green pass, clips 4 and 5 with `matte:true`), then 12 more `record_clip matte:true` of goal 2 of the test replay. Note crashes, `trail.log`, and the number of reloads survived below. A build that survives 20+ reloads is encouraging, not proof.
- 2026-12-17 **First run of variant B+C** (new plugin with `KeepFx` off, new server driven directly because the session's MCP server was still the old build). Three `record_clip matte:true` (6 passes): `trail.log` shows 9 plugin reloads (open + two seeks per clip), `OpenReplayFXMenu` called only after the green pass's seek, **no crash**; game still running afterwards. That is 9 reloads: encouraging, far from the 20+ needed. Keep counting in later runs.
- 2026-12-17 later: the same build (KeepFx off, camera calls wait for the replay) went through **27 plugin reloads** (5 clips x 2 passes + 3 POV clips twice) with no crash, and the game was still running afterwards. Still short of proof, but 27 > the 20 target; if the next 20+ also pass, close this bug as "mitigated by BUG-0001 changes, root cause not isolated" and keep `trail.log`.
- 2026-12-17 19:04: an event 1000 for `bakkesmod.dll` (`0xc0000409`, fast-fail). The game log of that session shows a **normal exit** (`appRequestExit`, "Game engine shut down", "Exiting", log closed 19:04:29) and the fault came while the process was unloading: a shutdown fault after the user closed the game, not a gameplay crash and not during recording. No dump. Noted because the Dec 8 crash was also in `bakkesmod.dll`; if it recurs, check whether `replaybridge.dll`'s `onUnload` (pipe server stop, hook removal) is involved.
- 2026-12-18 16:24:07 **crash #4**: `RocketLeague.exe`, faulting module `ntdll.dll` offset `0xa7528`, `0xc0000005`, no dump. Hit at the start of the **green pass of a `record_clip matte:true pov:scorer`** (replay DD528B77..., clip q2_passes): the normal pass finished, `trail.log` ends on `reload #8 begin: frame 6006` (16:24:01), the plugin stopped answering (`fx.set: context deadline exceeded`), the game window showed "not responding". The game log's last lines are `GFxData_Settings_TA:GetUserSetting` script warnings ("Could not find user setting CameraPreset"), which are normal noise. Same place as crash #3: a reload followed by the green pass's FX set. The session had 8 plugin reloads, so the "27 clean reloads" are not a guarantee. Open.
