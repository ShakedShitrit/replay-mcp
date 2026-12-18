// How far a clip's video runs behind (or ahead of) its telemetry, measured from the picture.
//
//   node measure-sync.mjs <clip.mp4> <clip.telemetry.json>
//
// record_clip trims every clip to start at telemetry time 0, but the start sync has a small error (0.0-0.2 s after the camera-motion sync, about a second on old clips that fell back to the
// raw OBS timecode). That error moves where the goal lands in the cut: with the clip's anchor_t, a video that shows events `lag` seconds later than the telemetry says has the goal at
// anchor_t + lag. This finds `lag` by comparing how fast the camera moves in the telemetry with how much the picture changes from frame to frame, and prints it as JSON:
//   {"lag": 0.12, "corr": 0.53, "margin": 0.2, "anchor_t": 6.706}
// corr is the correlation at the best lag, margin how much better it is than the next best lag farther than 0.2 s away. A clear answer has corr >= 0.45 and margin >= 0.08; otherwise a warning is
// printed and lag falls back to 0 (use the clip's own sync warning to decide). Needs ffmpeg.
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";

const [clip, telemetryPath] = process.argv.slice(2);
if (!clip || !telemetryPath) {
  console.error("usage: node measure-sync.mjs <clip.mp4> <clip.telemetry.json>");
  process.exit(2);
}
const FPS = 60;
const W = 96;
const H = 54;
const tel = JSON.parse(readFileSync(telemetryPath, "utf8"));
const frames = (tel.frames ?? []).filter((f) => f.camera?.loc && f.camera?.rot);
if (frames.length < 20) {
  console.error("the telemetry has too few camera samples");
  process.exit(1);
}

// camera speed per second between consecutive samples, at the midpoint time
const tm = [];
const spd = [];
for (let i = 1; i < frames.length; i++) {
  const a = frames[i - 1];
  const b = frames[i];
  const dt = Math.max(b.t - a.t, 1e-3);
  let d2 = 0;
  let rot = 0;
  for (let k = 0; k < 3; k++) {
    d2 += (b.camera.loc[k] - a.camera.loc[k]) ** 2;
    rot += Math.abs((((b.camera.rot[k] - a.camera.rot[k]) + 540) % 360) - 180);
  }
  tm.push((a.t + b.t) / 2);
  spd.push((Math.sqrt(d2) / 100 + rot) / dt);
}

// picture motion per video frame
const r = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-i", clip, "-vf", `fps=${FPS},scale=${W}:${H},format=gray`, "-f", "rawvideo", "-"], { maxBuffer: 1 << 29 });
if (r.status !== 0) {
  console.error("ffmpeg failed on " + clip);
  process.exit(1);
}
const n = Math.floor(r.stdout.length / (W * H));
const vm = [];
for (let f = 1; f < n; f++) {
  let s = 0;
  for (let p = 0; p < W * H; p++) s += Math.abs(r.stdout[f * W * H + p] - r.stdout[(f - 1) * W * H + p]);
  vm.push(s / (W * H));
}
const tv = vm.map((_, i) => (i + 0.5) / FPS);

function interp(xs, ys, x) {
  if (x <= xs[0]) return ys[0];
  if (x >= xs[xs.length - 1]) return ys[ys.length - 1];
  let lo = 0;
  let hi = xs.length - 1;
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (xs[mid] <= x) lo = mid;
    else hi = mid;
  }
  return ys[lo] + ((ys[hi] - ys[lo]) * (x - xs[lo])) / (xs[hi] - xs[lo]);
}
const tEnd = Math.min(tv[tv.length - 1], tm[tm.length - 1]) - 0.5;
const grid = [];
for (let t = 0.5; t < tEnd; t += 1 / FPS) grid.push(t);
const norm = (v) => {
  const m = v.reduce((a, b) => a + b, 0) / v.length;
  const sd = Math.sqrt(v.reduce((a, b) => a + (b - m) ** 2, 0) / v.length) + 1e-9;
  return v.map((x) => (x - m) / sd);
};
if (grid.length < 60) {
  console.error("the clip is too short to measure");
  process.exit(1);
}
const a = norm(grid.map((t) => interp(tm, spd, t)));
const res = [];
for (let lag = -1.6; lag <= 1.6001; lag += 1 / FPS) {
  const b = norm(grid.map((t) => interp(tv.map((x) => x - lag), vm, t))); // video event time = telemetry time + lag
  let c = 0;
  for (let i = 0; i < a.length; i++) c += a[i] * b[i];
  res.push({ lag, c: c / a.length });
}
res.sort((x, y) => y.c - x.c);
const best = res[0];
const next = res.find((x) => Math.abs(x.lag - best.lag) > 0.2) ?? { c: -1 };
const margin = best.c - next.c;
const clear = best.c >= 0.45 && margin >= 0.08;
const round = (x, d) => Math.round(x * 10 ** d) / 10 ** d;
console.log(JSON.stringify({ lag: clear ? round(best.lag, 2) : 0, best_lag: round(best.lag, 2), clear, corr: round(best.c, 2), margin: round(margin, 2), anchor_t: tel.replay?.anchor_t ?? null }));
if (!clear) console.error(`warning: the camera motion does not pin the offset (correlation ${best.c.toFixed(2)}, margin ${margin.toFixed(2)}); lag set to 0. Look at the goal in the clip to confirm it lands at anchor_t.`);
