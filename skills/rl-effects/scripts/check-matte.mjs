// Checks a keyed matte. Two checks, because they catch different things:
//
//   node check-matte.mjs <normal.mp4> <matte.webm> [--start <s>] [--duration <s>] [--green <green.mp4> --lag <s>]
//
// 1. SAME CLIP (always): over the matte's solid pixels the brightness pattern must match the normal clip at the same moment (found by trying up to 6 frames either way at 60 fps; the typical
//    offset must be 0 or +-1). This catches a matte of the wrong clip or the wrong stretch. It does NOT see a wrongly shaped matte: with --normal the colours of the matte ARE the normal clip's,
//    so they always agree with it, however the shape was cut.
// 2. SHAPE (with --green and --lag, where lag is what measure-lag.mjs printed): the matte's solid shape must be the green pass's own object shape at the moment the lag says it lines up with the
//    normal clip (the green pass shifted by `lag`). Best of +-8 frames is found by overlap of the two masks; the typical offset must be 0 or +-1. This is the check that catches a matte keyed without
//    --shift (the pale, see-through ball and hollow cars of an unaligned pair). prepare-clip.mjs runs both.
// --start/--duration pick the stretch that ends up in the montage (the clip's mediaStart and duration); defaults 0 and 5. Exit code 1 if either check fails. Needs ffmpeg.
import { spawnSync } from "node:child_process";

const args = process.argv.slice(2);
const pos = [];
let start = 0;
let duration = 5;
let greenPath = null;
let lagSec = 0;
for (let i = 0; i < args.length; i++) {
  if (args[i] === "--start") start = Number(args[++i]);
  else if (args[i] === "--duration") duration = Number(args[++i]);
  else if (args[i] === "--green") greenPath = args[++i];
  else if (args[i] === "--lag") lagSec = Number(args[++i]);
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

// ---- shape check (matte mask against the green pass shifted by lag) ----
let shapeBad = false;
if (greenPath) {
  const SW = 320;
  const SH = 180;
  const PRE = 0.2;
  const dec = (file, extra, ss, t, fmt, ch) => {
    const q = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", ...extra, "-ss", String(Math.max(0, ss)), "-t", String(t), "-i", file, "-vf", `fps=${FPS},scale=${SW}:${SH}`, "-pix_fmt", fmt, "-f", "rawvideo", "-"], { maxBuffer: 1 << 29 });
    if (q.status !== 0) throw new Error("ffmpeg failed on " + file);
    return { data: q.stdout, n: Math.floor(q.stdout.length / (SW * SH * ch)) };
  };
  const mAlpha = dec(matte, ["-c:v", "libvpx-vp9"], start, duration, "rgba", 4);
  // The decode cannot start before 0, so the real pre-roll can be shorter than PRE (a clip cut at the very start of its file): count the frames actually decoded before the matte's first moment.
  const gStart = Math.max(0, start + lagSec - PRE);
  const gr = dec(greenPath, [], gStart, duration + 2 * PRE, "rgb24", 3);
  // key colour of the green pass: most common quantized colour of a middle frame
  const mid = Math.floor(gr.n / 2);
  const counts = new Map();
  for (let p = 0; p < SW * SH; p++) {
    const o = (mid * SW * SH + p) * 3;
    const k = ((gr.data[o] >> 3) << 10) | ((gr.data[o + 1] >> 3) << 5) | (gr.data[o + 2] >> 3);
    counts.set(k, (counts.get(k) ?? 0) + 1);
  }
  const kb = [...counts.entries()].sort((x, y) => y[1] - x[1])[0][0];
  const key = [((kb >> 10) & 31) * 8 + 4, ((kb >> 5) & 31) * 8 + 4, (kb & 31) * 8 + 4];
  // solid object in the green pass: darker than the key in some channel (not the glow, which is key plus light)
  const gMask = (f, p) => {
    const o = (f * SW * SH + p) * 3;
    return gr.data[o] < key[0] - 24 || gr.data[o + 1] < key[1] - 24 || gr.data[o + 2] < key[2] - 24;
  };
  const mMask = (f, p) => mAlpha.data[(f * SW * SH + p) * 4 + 3] >= 128;
  const base = Math.round((start + lagSec - gStart) * FPS);
  const SMAX = 8;
  const offs = [];
  const nm = Math.min(mAlpha.n, gr.n - base - SMAX - 1);
  for (let f = 4; f < nm - 4; f += 12) {
    let inter0 = 0;
    for (let p = 0; p < SW * SH; p++) if (mMask(f, p)) inter0++;
    if (inter0 < 60) continue; // too little solid matte to judge
    let best = 0;
    let bestIou = -1;
    for (let k = -SMAX; k <= SMAX; k++) {
      const g = base + f + k;
      if (g < 0 || g >= gr.n) continue;
      let i = 0;
      let u = 0;
      for (let p = 0; p < SW * SH; p++) {
        const a1 = mMask(f, p);
        const b1 = gMask(g, p);
        if (a1 && b1) i++;
        if (a1 || b1) u++;
      }
      const iou = u ? i / u : 0;
      if (iou > bestIou) { bestIou = iou; best = k; }
    }
    offs.push(best);
  }
  if (offs.length < 3) {
    console.log("shape: not enough solid matte to judge");
  } else {
    const sorted = [...offs].sort((x, y) => x - y);
    const mo = sorted[Math.floor(sorted.length / 2)];
    shapeBad = Math.abs(mo) >= 2;
    console.log(`shape: the matte is the green pass's shape ${mo === 0 ? "on time" : Math.abs(mo) + " frames " + (mo > 0 ? "later" : "earlier") + " than the lag says"} (offsets ${offs.join(",")})${shapeBad ? "   <-- BAD: re-key it with --shift " + lagSec : ""}`);
  }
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
if (shapeBad) {
  console.log("BAD: the matte's shape is not lined up with the green pass (see above)");
  process.exit(1);
}
console.log(`ok: ${offsets.length} moments, typical offset ${mo} frames, median correlation ${mc.toFixed(2)}${greenPath ? "; shape lined up" : ""}`);
