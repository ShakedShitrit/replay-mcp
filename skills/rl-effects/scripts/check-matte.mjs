// Checks that a keyed matte really is the cars and ball of its normal clip: same colours, same moment.
//
//   node check-matte.mjs <normal.mp4> <matte.webm> [--start <seconds>] [--duration <seconds>]
//
// Where the matte is opaque its colours must equal the normal clip's at the same time. If they do not, the matte is ghostly or hollow in the final
// video (a washed-out ball, cars you can see through): the passes were not lined up when it was keyed (see make-matte.mjs --shift and
// measure-lag.mjs). --start/--duration pick the stretch that ends up in the montage (the same as the clip's mediaStart and duration); defaults 0 and 5.
// Prints one line per moment and exits with 1 if any moment is bad. Run it for every clip before you render. Needs ffmpeg.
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
const FPS = 4;
function decode(file, extra, fmt, ch) {
  const r = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", ...extra, "-ss", String(start), "-t", String(duration), "-i", file,
    "-vf", `fps=${FPS},scale=${W}:${H}`, "-pix_fmt", fmt, "-f", "rawvideo", "-"], { maxBuffer: 1 << 30 });
  if (r.status !== 0) throw new Error(`ffmpeg failed on ${file}`);
  return { data: r.stdout, n: Math.floor(r.stdout.length / (W * H * ch)) };
}
const a = decode(normal, [], "rgb24", 3);
const m = decode(matte, ["-c:v", "libvpx-vp9"], "rgba", 4);
const n = Math.min(a.n, m.n);
let bad = 0;
const lines = [];
for (let f = 0; f < n; f++) {
  let sum = 0;
  let count = 0;
  for (let p = 0; p < W * H; p++) {
    const mo = (f * W * H + p) * 4;
    if (m.data[mo + 3] < 230) continue;
    const ao = (f * W * H + p) * 3;
    sum += Math.abs(a.data[ao] - m.data[mo]) + Math.abs(a.data[ao + 1] - m.data[mo + 1]) + Math.abs(a.data[ao + 2] - m.data[mo + 2]);
    count++;
  }
  if (count < 150) continue; // nothing solid in this frame (nothing to compare)
  const d = sum / count;
  if (d > 20) bad++;
  lines.push(`${(start + f / FPS).toFixed(2)}s: ${d.toFixed(1)}${d > 20 ? "  <-- does not match the normal clip" : ""}`);
}
console.log(lines.join("\n"));
console.log(bad ? `BAD: ${bad} of ${lines.length} moments differ from the normal clip (mean colour difference over 20; good mattes are under about 10)` : `ok: ${lines.length} moments checked, the matte matches the normal clip`);
process.exit(bad ? 1 : 0);
