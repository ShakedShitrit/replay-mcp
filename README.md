# replay-mcp

Let Claude find, stage, record and edit Rocket League replay moments.

- **replay-mcp** (Go): an MCP server with tools to index replays, resolve in-game clock times to moments, control a replay in the game, change cosmetics, stadium and Replay FX, move a programmable camera, and record clips through OBS with a per-frame telemetry file (camera, ball and car positions, on-screen coordinates).
- **ReplayBridge** (C++): a BakkesMod plugin running inside Rocket League that the server talks to over the `\.\pipe\replaybridge` named pipe. No third-party replay-parser binaries are used.
- **rl-montage** (skill): the workflow for turning replays and clock times into clips and a HyperFrames montage with ball-anchored transitions.
- **rl-effects** (skill): designs a video effect from a description or an example video (for example lyrics behind the car, using a green-screen pass) and builds it.

Requirements: Windows, Rocket League with [BakkesMod](https://bakkesmod.com), OBS (WebSocket server on), Go, CMake with the Visual Studio C++ tools, Node, and [Claude Code](https://claude.com/claude-code). A HyperFrames project for the editing step.

```powershell
git clone https://github.com/ShakedShitrit/replay-mcp.git
cd replay-mcp
.\scripts\install.ps1 -DryRun   # see what it will do
.\scripts\install.ps1
```

Then start Rocket League and OBS and ask Claude to run `bridge_status` and `obs_status`.
Optional settings (replay folder, workspace, OBS password, your player names) go in `%APPDATA%\replay-mcp\config.json`.

## Making effects (rl-effects)

The lyrics-behind-the-cars style montage is built from two recordings per clip (a normal pass and a green-screen pass, `record_clip matte:true`), keyed into a transparent matte and layered
as **normal clip, then the words, then the keyed green-pass clip on top**. The scripts in `skills/rl-effects/scripts` do the fiddly parts and check themselves:

| Step | Command |
|---|---|
| Per clip: measure, key, check, print the spec entry | `node prepare-clip.mjs clip.mp4 clip_green.mp4 --out <project>/clips --name c1 --telemetry clip.telemetry.json` |
| Build the composition from a spec | `node build-text-montage.mjs spec.json index.html` |
| After rendering: check timing, write contact sheets to look at | `node verify-render.mjs render.mp4 spec.json` |
| Something looks wrong? Are the scripts at fault? | `node selftest.mjs` (about a minute, no game needed) |

`skills/rl-effects/references/troubleshooting.md` lists every known symptom with its cause and fix. A render is done only after `verify-render.mjs` has run **and its sheets have been looked at**.

`record_clip` refuses to report success on a frozen recording (Rocket League minimized or OBS not capturing the game) and says how to fix it.

See [docs/PLAN.md](docs/PLAN.md) for the design, the plugin and tool reference, and what is and is not done.
