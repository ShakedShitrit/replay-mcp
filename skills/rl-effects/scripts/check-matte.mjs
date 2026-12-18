// Checks that a keyed matte is lined up with its normal clip: the same moment, to the frame.
//
//   node check-matte.mjs <normal.mp4> <matte.webm> [--start <seconds>] [--duration <seconds>]
//
// A matte that is early or late against the normal clip shows ghosting (a doubled ball and cars, text that seems to cut the wrong shapes). For a few moments this finds the
// frame offset (at 60 fps, up to 6 frames either way) where the brightness pattern of the matte's solid pixels best matches the normal clip, and prints it: 0 means lined up.
// It does not compare colours: a plain matte keeps the green pass's own colours, which differ from the normal clip's (a green tint, and glow blended with the green screen).
// --start/--duration pick the stretch that ends up in the montage (the clip's mediaStart and duration); defaults 0 and 5.
// Exit code 1 if the typical offset is 2 frames or more, or if the matte does not look like the normal clip at all (wrong clip). Run it for every clip before you render.
// Needs ffmpeg.
import { spawnSync } from "node:child_process";

const args = process.argv.slice(2);
const pos = [];
let start = 0;
let duration = 5;
for (let i = 0; i < args.length; i++) {
  if (args[i] === "--start") start = Number(args[++i]);
  else if (args[i] === "--duration") duration = Number(args[++i]);
  else pos.push(args[i]);
}
const [normal, matte] = pos;
if (!normal || !matte || !Number.isFinite(start) || !(duration > 0)) {
  console.error("usage: node check-matte.mjs <normal.mp4> <matte.webm> [--start s] [--duration s]");
  process.exit(2);
}
const W = 320;
const H = 180;
const FPS = 60;
const MAXSHIFT = 6;
function decode(file, extra, fmt, ch) {
  const r = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", ...extra, "-ss", String(start), "-t", String(duration), "-i", file,
    "-vf", `fps=${FPS},scale=${W}:${H}`, "-pix_fmt", fmt, "-f", "rawvideo", "-"], { maxBuffer: 1 << 30 });
  if (r.status !== 0) throw new Error(`ffmpeg failed on ${file}`);
  return { data: r.stdout, n: Math.floor(r.stdout.length / (W * H * ch)) };
}
const a = decode(normal, [], "rgb24", 3);
const m = decode(matte, ["-c:v", "libvpx-vp9"], "rgba", 4);
const n = Math.min(a.n, m.n);
const luma = (d, o) => 0.299 * d[o] + 0.587 * d[o + 1] + 0.114 * d[o + 2];

// correlation of brightness between normal frame fa and matte frame fm, over the pixels where the matte frame is solid
function corr(fa, fm) {
  let count = 0;
  let sx = 0;
  let sy = 0;
  let sxx = 0;
  let syy = 0;
  let sxy = 0;
  for (let p = 0; p < W * H; p++) {
    const mo = (fm * W * H + p) * 4;
    if (m.data[mo + 3] < 250) continue;
    const x = luma(a.data, (fa * W * H + p) * 3);
    const y = luma(m.data, mo);
    sx += x; sy += y; sxx += x * x; syy += y * y; sxy += x * y;
    count++;
  }
  if (count < 200) return null; // too little solid matte here to compare
  const vx = sxx / count - (sx / count) ** 2;
  const vy = syy / count - (sy / count) ** 2;
  if (vx < 4 || vy < 4) return null; // flat patch, nothing to line up
  return (sxy / count - (sx / count) * (sy / count)) / Math.sqrt(vx * vy);
}

const offsets = [];
const corrs = [];
const lines = [];
for (let f = MAXSHIFT + 2; f < n - MAXSHIFT - 2; f += 20) {
  let best = null;
  for (let k = -MAXSHIFT; k <= MAXSHIFT; k++) {
    const c = corr(f, f + k);
    if (c !== null && (best === null || c > best.c)) best = { k, c };
  }
  if (!best) continue;
  offsets.push(best.k);
  corrs.push(best.c);
  lines.push(`${(start + f / FPS).toFixed(2)}s: best match at ${best.k >= 0 ? "+" : ""}${best.k} frames (correlation ${best.c.toFixed(2)})`);
}
console.log(lines.join("\n"));
if (offsets.length < 3) {
  console.log("not enough solid matte to judge (fewer than 3 usable moments)");
  process.exit(0);
}
const med = (v) => [...v].sort((x, y) => x - y)[Math.floor(v.length / 2)];
const mo = med(offsets);
const mc = med(corrs);
if (mc < 0.6) {
  console.log(`BAD: the matte does not look like the normal clip (median correlation ${mc.toFixed(2)}); wrong clip, or off by more than ${MAXSHIFT} frames`);
  process.exit(1);
}
if (Math.abs(mo) >= 2) {
  console.log(`BAD: the matte is ${Math.abs(mo)} frames ${mo > 0 ? "late" : "early"} against the normal clip (typical offset ${mo}); re-key it with --shift`);
  process.exit(1);
}
console.log(`ok: ${offsets.length} moments, typical offset ${mo} frames, median correlation ${mc.toFixed(2)}`);
