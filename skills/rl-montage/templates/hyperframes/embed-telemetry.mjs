// Turns a clip's .telemetry.json into a plain script a HyperFrames composition can load.
//
//   node embed-telemetry.mjs <clip.telemetry.json> <out.js> [name]
//
// A composition must not fetch files while rendering, so the data is embedded:
// the output sets window.RL_CLIPS[name], which rl-telemetry.js reads. `name`
// defaults to the sidecar's file name without ".telemetry.json". Only what the
// helpers use is kept, so the file stays small.
import { readFileSync, writeFileSync } from "node:fs";
import { basename } from "node:path";

const [src, out, nameArg] = process.argv.slice(2);
if (!src || !out) {
  console.error("usage: node embed-telemetry.mjs <clip.telemetry.json> <out.js> [name]");
  process.exit(2);
}
const name = nameArg ?? basename(src).replace(/\.telemetry\.json$/i, "");
if (!/^[A-Za-z0-9_-]+$/.test(name)) {
  console.error(`clip name "${name}" must be letters, digits, _ or -`);
  process.exit(2);
}

const s = JSON.parse(readFileSync(src, "utf8"));
const r = (v, d = 1) => Math.round(v * 10 ** d) / 10 ** d;
const scr = (p) => ({ x: r(p.x, 4), y: r(p.y, 4), r: r(p.r ?? 0), ry: r(p.ry ?? p.r ?? 0), v: p.visible ? 1 : 0 });

const data = {
  video: { width: s.video.width, height: s.video.height, fps: s.video.fps, duration: s.video.duration },
  anchor_t: s.replay.anchor_t ?? null,
  speed: s.replay.speed,
  players: s.players,
  events: s.events,
  frames: s.frames.map((f) => ({
    t: r(f.t, 4),
    clock: f.clock,
    fov: r(f.camera.fov, 2),
    ball: f.ball ? { ...scr(f.ball.screen), kph: r(f.ball.speed_kph) } : null,
    cars: Object.fromEntries((f.cars ?? []).map((c) => [c.player, { ...scr(c.screen), boost: r(c.boost, 2) }])),
  })),
};

writeFileSync(out, `(window.RL_CLIPS = window.RL_CLIPS || {})[${JSON.stringify(name)}] = ${JSON.stringify(data)};\n`);
console.log(`${name}: ${data.frames.length} samples, ${data.events.length} events -> ${out}`);
