// How far the green pass is behind the normal pass, measured from the pictures themselves.
//
//   node measure-lag.mjs <normal.mp4> <green.mp4>
//
// Both passes use the same camera, so how much the frame changes from one frame to the next has the same shape in both. This finds
// the shift that lines them up and prints it in seconds: put it in the spec as "matteShift" (the matte starts that much later in its
// file than the normal clip does). Positive: the green pass shows each event later than the normal pass. Needs ffmpeg.
import { spawnSync } from "node:child_process";

const [normal, green] = process.argv.slice(2);
if (!normal || !green) {
  console.error("usage: node measure-lag.mjs <normal.mp4> <green.mp4>");
  process.exit(2);
}
const FPS = 60;
const W = 96;
const H = 54;
function motion(file) {
  const r = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-i", file, "-vf", `fps=${FPS},scale=${W}:${H},format=gray`, "-f", "rawvideo", "-"], { maxBuffer: 1 << 30 });
  if (r.status !== 0) throw new Error(`ffmpeg failed on ${file}`);
  const n = Math.floor(r.stdout.length / (W * H));
  const d = new Float64Array(n - 1);
  for (let f = 1; f < n; f++) {
    let s = 0;
    for (let i = 0; i < W * H; i++) s += Math.abs(r.stdout[f * W * H + i] - r.stdout[(f - 1) * W * H + i]);
    d[f - 1] = s / (W * H);
  }
  return d;
}
function corr(a, b, k) {
  // compares a[i] with b[i + k]
  const lo = Math.max(0, -k);
  const hi = Math.min(a.length, b.length - k);
  const n = hi - lo;
  if (n < FPS * 2) return -1;
  let ma = 0;
  let mb = 0;
  for (let i = lo; i < hi; i++) { ma += a[i]; mb += b[i + k]; }
  ma /= n; mb /= n;
  let sab = 0, saa = 0, sbb = 0;
  for (let i = lo; i < hi; i++) {
    const x = a[i] - ma, y = b[i + k] - mb;
    sab += x * y; saa += x * x; sbb += y * y;
  }
  return saa && sbb ? sab / Math.sqrt(saa * sbb) : -1;
}
const a = motion(normal);
const b = motion(green);
let best = 0, bestC = -2, second = -2;
const scores = [];
for (let k = -FPS; k <= FPS; k++) scores.push([k, corr(a, b, k)]);
for (const [k, c] of scores) if (c > bestC) { bestC = c; best = k; }
for (const [k, c] of scores) if (Math.abs(k - best) > 3 && c > second) second = c;
console.log(JSON.stringify({ lag: Math.round((best / FPS) * 1000) / 1000, corr: Math.round(bestC * 100) / 100, margin: Math.round((bestC - second) * 100) / 100 }));
if (bestC < 0.3 || bestC - second < 0.05) console.error("warning: weak match, check the lag by looking at the two clips at the same time");
