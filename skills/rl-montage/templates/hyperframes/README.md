# HyperFrames starter for replay-mcp clips

| File | What it is |
|---|---|
| `index.html` | Two clips joined by a ball match cut, with a label pinned to a car. Edit the marked values. |
| `rl-telemetry.js` | `window.RL`: `ballAt`, `carAt`, `eventsOf`, `anchorT`, `visibleBallTime`, `ballDirection`, `pin`, `ballMatchCut`. |
| `embed-telemetry.mjs` | `node embed-telemetry.mjs <clip>.telemetry.json data/<name>.js <name>` turns a sidecar into a script the composition can load (renders must not fetch files). |

Set up a project:

1. Create or open a HyperFrames project and copy this folder's files into it (`index.html`, `rl-telemetry.js`).
2. Copy the recorded clips to `clips/a.mp4`, `clips/b.mp4` (any names; update `src` and the clip names).
3. For each clip: `node embed-telemetry.mjs <clip>.telemetry.json data/a.js a` (and `b`).
4. Set the timing attributes (see the comment at the top of `index.html`), check with `npx hyperframes check`, preview, then render.

Everything in `rl-telemetry.js` is a pure function of the embedded data, so it is safe in a seekable timeline.
The match-cut and pin helpers assume the composition is the same size as the clips (1920x1080 by default);
pass `scale` (composition pixels per clip pixel) to `ballMatchCut` otherwise.
