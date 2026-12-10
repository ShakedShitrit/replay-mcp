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

See [docs/PLAN.md](docs/PLAN.md) for the design, the plugin and tool reference, and what is and is not done.
