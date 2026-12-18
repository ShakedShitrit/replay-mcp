// How far the green pass is behind the normal pass, measured to the frame from the pictures themselves.
//
//   node measure-lag.mjs <normal.mp4> <green.mp4>
//
// Everything in the green pass that is not the key colour (the cars, the ball, boost, explosions) is rendered by the game exactly as in
// the normal pass, so those pixels must be identical in both when the two are lined up. This tries every shift of up to half a second and
// prints the one where they match best, in seconds, as {"lag": 0.3, "error": .., "atZero": .., "margin": ..}. Positive: the green pass shows each event later than the normal pass.
// Give the lag to make-matte.mjs as `--shift <lag>` (prepare-clip.mjs does all of this for you). With the matte keyed that way the spec needs no matteShift.
//
// "error" is the mean colour difference at the best shift, "atZero" the same with no shift, "margin" how much worse the next best shift is; a margin of 3 or less means the match is
// not clear (a clip that is mostly still, or has almost no car or ball on screen): look at both clips together before trusting it. Needs ffmpeg.
import { spawnSync } from "node:child_process";

const [normal, green] = process.argv.slice(2);
if (!normal || !green) {
  console.error("usage: node measure-lag.mjs <normal.mp4> <green.mp4>");
  process.exit(2);
}
const FPS = 60;
const W = 240;
const H = 135;
const N = W * H;
function frames(file) {
  const r = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-i", file, "-vf", `fps=${FPS},scale=${W}:${H}`, "-pix_fmt", "rgb24", "-f", "rawvideo", "-"], { maxBuffer: 1 << 30 });
  if (r.status !== 0) throw new Error(`ffmpeg failed on ${file}`);
  return { data: r.stdout, n: Math.floor(r.stdout.length / (N * 3)) };
}
const a = frames(normal);
const g = frames(green);
const n = Math.min(a.n, g.n);
// The key colour: the most common colour (quantized) of a frame from the middle of the green pass. Pixels close to it are background and left out of the comparison.
// (Not "anything green": a lime car is green too and is exactly what has to be compared.)
const key = (() => {
  const f = Math.floor(g.n / 2);
  const counts = new Map();
  for (let p = 0; p < N; p++) {
    const o = (f * N + p) * 3;
    const k = ((g.data[o] >> 3) << 10) | ((g.data[o + 1] >> 3) << 5) | (g.data[o + 2] >> 3);
    counts.set(k, (counts.get(k) ?? 0) + 1);
  }
  const best = [...counts.entries()].sort((a, b) => b[1] - a[1])[0][0];
  return [((best >> 10) & 31) * 8 + 4, ((best >> 5) & 31) * 8 + 4, (best & 31) * 8 + 4];
})();
const isKey = (d, o) => Math.abs(d[o] - key[0]) + Math.abs(d[o + 1] - key[1]) + Math.abs(d[o + 2] - key[2]) < 56;
function error(k) {
  // compares normal frame i with green frame i + k, on every second frame to keep it quick
  let sum = 0;
  let count = 0;
  for (let i = Math.max(0, -k); i < Math.min(n, n - k); i += 2) {
    const ao = i * N * 3;
    const go = (i + k) * N * 3;
    for (let p = 0; p < N; p++) {
      const o = go + p * 3;
      if (isKey(g.data, o)) continue;
      const q = ao + p * 3;
      sum += Math.abs(a.data[q] - g.data[o]) + Math.abs(a.data[q + 1] - g.data[o + 1]) + Math.abs(a.data[q + 2] - g.data[o + 2]);
      count++;
    }
  }
  return count > 2000 ? sum / count : Infinity;
}
const results = [];
for (let k = -FPS / 2; k <= FPS / 2; k++) results.push([k, error(k)]);
const sorted = [...results].sort((x, y) => x[1] - y[1]);
const [best, bestErr] = sorted[0];
const next = sorted.find(([k]) => Math.abs(k - best) > 1) ?? [0, Infinity];
const atZero = results.find(([k]) => k === 0)[1];
const r1 = (x) => Math.round(x * 10) / 10;
console.log(JSON.stringify({ lag: Math.round((best / FPS) * 1000) / 1000, error: r1(bestErr), atZero: r1(atZero), margin: r1(next[1] - bestErr) }));
if (!(next[1] - bestErr > 3)) console.error("warning: the match is not clear, check the two clips together before using this lag");
