// Checks a finished montage render against its spec before anyone calls it done.
//
//   node verify-render.mjs <render.mp4> <spec.json>
//
// 1. Timing: for every clip, finds which frame of the plain clip each moment of the render shows (up to 6 frames either way at 60 fps) and prints the offset. 0 or -1/+1 is fine
//    (the renderer rounds to a frame); 2 or more means the clip is cut at the wrong time or something in the render is off. Exit code 1 if any clip is 2+ frames out.
// 2. Pictures: writes two contact sheets next to the render, `<render>_sheet.png` (12 evenly spaced frames) and `<render>_goals.png` (the goal moment of every clip, 0.3 s after the
//    goal). LOOK AT THEM (and at any moment the user complains about) before saying the render is done: the script cannot see a chopped word or a see-through ball.
// The spec is the one build-text-montage.mjs reads (clips[].mediaStart, or anchorT/telemetry + lag + lead as there). Needs ffmpeg.
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync, mkdirSync, rmSync } from "node:fs";
import { dirname, join, basename } from "node:path";
import { tmpdir } from "node:os";

const [render, specPath] = process.argv.slice(2);
if (!render || !specPath || !existsSync(render) || !existsSync(specPath)) {
  console.error("usage: node verify-render.mjs <render.mp4> <spec.json>");
  process.exit(2);
}
const spec = JSON.parse(readFileSync(specPath, "utf8"));
const dir = dirname(specPath);
const W = 240;
const H = 135;
const FPS = 60;
const MAX = 6;

function gray(file, ss, t) {
  const r = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-ss", String(Math.max(0, ss)), "-t", String(t), "-i", file, "-vf", `fps=${FPS},scale=${W}:${H}`, "-pix_fmt", "gray", "-f", "rawvideo", "-"], { maxBuffer: 1 << 29 });
  if (r.status !== 0) throw new Error("ffmpeg failed on " + file);
  return { data: r.stdout, n: Math.floor(r.stdout.length / (W * H)) };
}
function mediaStart(c) {
  if (c.mediaStart != null) return c.mediaStart;
  const tel = c.telemetry ? JSON.parse(readFileSync(join(dir, c.telemetry), "utf8")) : null;
  const anchor = c.anchorT ?? tel?.replay?.anchor_t;
  if (anchor == null) throw new Error("a clip has no mediaStart, anchorT or telemetry");
  return Math.max(0, anchor + (c.lag ?? 0) - (c.lead ?? 4));
}
const med = (v) => [...v].sort((a, b) => a - b)[Math.floor(v.length / 2)];
function medianAbsDiff(a, fa, b, fb) {
  const d = new Array(W * H);
  for (let p = 0; p < W * H; p++) d[p] = Math.abs(a.data[fa * W * H + p] - b.data[fb * W * H + p]);
  return med(d);
}

let bad = 0;
let t0 = 0;
const goalTimes = [];
spec.clips.forEach((c, i) => {
  const ms = mediaStart(c);
  const pre = Math.min(0.5, ms);
  const plain = gray(join(dir, c.base), ms - pre, c.duration + pre + 0.5);
  const got = gray(render, t0, c.duration);
  const base = Math.round(pre * FPS);
  const offs = [];
  for (const t of [0.8, 1.6, 2.4, 3.2, 4.0, 4.6].filter((x) => x < c.duration - 0.2)) {
    const f = Math.round(t * FPS);
    if (f >= got.n) continue;
    let best = 0;
    let bestErr = Infinity;
    for (let k = -MAX; k <= MAX; k++) {
      const j = base + f + k;
      if (j < 0 || j >= plain.n) continue;
      const e = medianAbsDiff(plain, j, got, f);
      if (e < bestErr) { bestErr = e; best = k; }
    }
    offs.push(best);
  }
  const m = med(offs);
  const flag = Math.abs(m) >= 2;
  if (flag) bad++;
  console.log(`clip ${i + 1} (${basename(c.base)}): the render shows the plain clip ${m === 0 ? "on time" : (m > 0 ? "+" : "") + m + " frames"} (offsets ${offs.join(",")})${flag ? "   <-- OUT OF TIME" : ""}`);
  goalTimes.push(t0 + (c.lead ?? 4) + 0.3);
  t0 += c.duration;
});

const out = render.replace(/\.mp4$/, "");
const total = t0;
const sheet = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", "-i", render, "-vf", `fps=12/${total},scale=480:-1,tile=4x3`, "-frames:v", "1", `${out}_sheet.png`]);
const tmp = join(tmpdir(), "verify-render-" + process.pid);
mkdirSync(tmp, { recursive: true });
goalTimes.forEach((t, i) => spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", "-ss", String(t), "-i", render, "-frames:v", "1", "-vf", "scale=480:-1", join(tmp, `g${i + 1}.png`)]));
const goals = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", "-framerate", "1", "-i", join(tmp, "g%d.png"), "-vf", `tile=${Math.min(goalTimes.length, 3)}x${Math.ceil(goalTimes.length / 3)}`, "-frames:v", "1", `${out}_goals.png`]);
rmSync(tmp, { recursive: true, force: true });
console.log(sheet.status === 0 ? `sheet: ${out}_sheet.png` : "could not write the sheet");
console.log(goals.status === 0 ? `goals: ${out}_goals.png` : "could not write the goals sheet");
console.log(bad ? `BAD: ${bad} clip(s) are out of time` : "timing ok. Now LOOK at the two sheets (and at any moment the user mentioned): the script cannot see a chopped word or a see-through ball.");
process.exit(bad ? 1 : 0);
