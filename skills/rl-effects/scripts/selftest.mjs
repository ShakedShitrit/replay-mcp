// Self-test for the rl-effects scripts. Builds tiny synthetic green-screen clips with ffmpeg (no game needed, about a minute) and checks the behaviours that went wrong on real clips.
//
//   node selftest.mjs
//
// Run it after changing any script here, and when something looks wrong in a render (it tells you whether the scripts or the footage are at fault). Exit code 1 if anything fails.
// What it covers, each one a bug that cost real debugging time:
//   - measure-lag.mjs finds a green pass that runs 0.2 s behind the normal pass (an unaligned pair gave a pale, see-through ball and hollow cars)
//   - make-matte.mjs (additive keyer): a dark-green object stays solid, a bright highlight inside it is filled (invisible ball), the goal-explosion glow (key green plus added light)
//     is see-through (it used to be kept as a patch of scenery above the words), the background is see-through, and the matte lands where the object is in the NORMAL clip
//   - check-matte.mjs accepts that matte, rejects one keyed without --shift (shape not lined up) and one from another clip
//   - build-text-montage.mjs writes the layers in the right order (normal clip below, words, keyed matte on top) and computes mediaStart from anchorT + lag - lead
import { spawnSync } from "node:child_process";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const work = mkdtempSync(join(tmpdir(), "rl-effects-selftest-"));
const W = 640;
const H = 360;
const results = [];
const check = (name, ok, detail = "") => {
  results.push(ok);
  console.log(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? "  (" + detail + ")" : ""}`);
};
const run = (cmd, args, opts = {}) => spawnSync(cmd, args, { encoding: "utf8", maxBuffer: 1 << 28, ...opts });
const node = (script, args) => run(process.execPath, [join(here, script), ...args]);
if (run("ffmpeg", ["-version"]).status !== 0) {
  console.error("ffmpeg is not on PATH; the self-test needs it");
  process.exit(2);
}

// --- synthetic clips -------------------------------------------------------------------------------------
// Object: a dark lime "car" (90,190,40) moving right, with a bright light grey-blue "highlight" (200,235,245) inside it (a glass ball's highlight).
// Glow: a static box that is lit green in the green pass (150,255,170: the key plus added light) and lightened scenery in the normal pass.
const KEY = "00FE00";
function makeClip(out, kind, delay) {
  const x = `20+(t-${delay})*120`;
  const obj = `color=c=0x5ABE28:s=60x40:r=60:d=3,format=rgb24[o];color=c=0xC8EBF5:s=16x10:r=60:d=3,format=rgb24[h];`;
  const bg = kind === "normal"
    ? `testsrc2=s=${W}x${H}:r=60:d=3,format=rgb24,drawbox=x=380:y=40:w=200:h=110:color=white@0.35:t=fill[bg];`
    : `color=c=0x${KEY}:s=${W}x${H}:r=60:d=3,format=rgb24,drawbox=x=380:y=40:w=200:h=110:color=0x96FFAA:t=fill[bg];`;
  const fc = `${bg}${obj}[bg][o]overlay=x='${x}':y=200:eval=frame[a];[a][h]overlay=x='${x}+22':y='215':eval=frame`;
  const r = run("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", "-filter_complex", fc, "-c:v", "libx264", "-crf", "12", "-pix_fmt", "yuv420p", out]);
  return r.status === 0 ? null : r.stderr.trim().split("\n").slice(-2).join(" | ");
}
const normal = join(work, "normal.mp4");
const green = join(work, "green.mp4");
const greenAligned = join(work, "green_aligned.mp4");
let err = makeClip(normal, "normal", 0) ?? makeClip(green, "green", 0.2) ?? makeClip(greenAligned, "green", 0);
if (err) {
  check("build synthetic clips", false, err);
  process.exit(1);
}
check("build synthetic clips", true);

// --- measure-lag -----------------------------------------------------------------------------------------
const lagOut = node("measure-lag.mjs", [normal, green]);
let lag = NaN;
try { lag = JSON.parse(lagOut.stdout.trim().split("\n").pop()).lag; } catch { /* reported below */ }
check("measure-lag finds a green pass that is 0.2 s late", Math.abs(lag - 0.2) <= 0.04, `measured ${lag}`);
const zeroOut = node("measure-lag.mjs", [normal, greenAligned]);
let zero = NaN;
try { zero = JSON.parse(zeroOut.stdout.trim().split("\n").pop()).lag; } catch { /* reported below */ }
check("measure-lag reports 0 for an aligned pair", Math.abs(zero) <= 0.02, `measured ${zero}`);

// --- make-matte (additive keyer) ---------------------------------------------------------------------------
const matte = join(work, "matte.webm");
const mm = node("make-matte.mjs", [green, matte, "--normal", normal, "--shift", "0.2"]);
check("make-matte runs", mm.status === 0 && existsSync(matte), mm.status === 0 ? "" : (mm.stderr || mm.stdout).trim().split("\n").slice(-2).join(" | "));
function alphaAt(file, t, px) {
  const r = run("ffmpeg", ["-hide_banner", "-loglevel", "error", "-c:v", "libvpx-vp9", "-ss", String(t), "-i", file, "-frames:v", "1", "-vf", "alphaextract,format=gray", "-f", "rawvideo", "-"], { encoding: "buffer", maxBuffer: 1 << 26 });
  if (r.status !== 0 || r.stdout.length < W * H) return null;
  return px.map(([x, y]) => r.stdout[y * W + x] / 255);
}
if (existsSync(matte)) {
  const t = 1.5; // in the NORMAL clip the object covers x 200-260, y 200-240 (the green pass, 0.2 s late, has it 24 px further left: x 176-236)
  const a = alphaAt(matte, t, [[208, 232], [230, 220], [250, 225], [185, 225], [480, 95], [100, 330], [300, 300]]);
  const f = (i) => (a ? a[i].toFixed(2) : "no frame");
  check("the dark-green object is solid", a && a[0] > 0.95, f(0));
  check("a bright highlight inside the object is filled (the ball does not go see-through)", a && a[1] > 0.9, f(1));
  check("the matte is lined up with the NORMAL clip: solid where the object is there ...", a && a[2] > 0.95, f(2));
  check("... and see-through where only the late green pass had it (this is what --shift fixes)", a && a[3] < 0.1, f(3));
  check("the explosion glow (key green plus light) is see-through", a && a[4] < 0.1, f(4));
  check("the plain background is see-through", a && a[5] < 0.05 && a[6] < 0.05, a ? a[5].toFixed(2) + " / " + a[6].toFixed(2) : "no frame");
}

// --- check-matte -----------------------------------------------------------------------------------------
const ok = node("check-matte.mjs", [normal, matte, "--green", green, "--lag", "0.2"]);
check("check-matte accepts a matte that is lined up (same clip and shape)", ok.status === 0, (ok.stdout || "").trim().split("\n").slice(-2).join(" / "));
const unshifted = join(work, "matte_unshifted.webm");
node("make-matte.mjs", [green, unshifted, "--normal", normal]); // keyed without --shift: the green pass is 0.2 s late
const bad = node("check-matte.mjs", [normal, unshifted, "--green", green, "--lag", "0.2"]);
check("check-matte rejects a matte keyed without --shift (shape not lined up)", bad.status === 1 && /shape/.test(bad.stdout), (bad.stdout || "").trim().split("\n").slice(0, 1).join(""));
const wrong = join(work, "wrong.mp4");
run("ffmpeg", ["-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", `mandelbrot=s=${W}x${H}:r=60`, "-t", "3", "-pix_fmt", "yuv420p", wrong]);
const wrongRes = node("check-matte.mjs", [wrong, matte]);
check("check-matte rejects a matte that belongs to a different clip", wrongRes.status === 1, (wrongRes.stdout || "").trim().split("\n").pop());

// --- build-text-montage -----------------------------------------------------------------------------------
const proj = join(work, "proj");
mkdirSync(join(proj, "clips"), { recursive: true });
copyFileSync(normal, join(proj, "clips", "a.mp4"));
copyFileSync(matte, join(proj, "clips", "a_matte.webm"));
copyFileSync(join(here, "..", "templates", "text-behind", "lyric-cards.js"), join(proj, "lyric-cards.js"));
writeFileSync(join(proj, "words.js"), 'window.RL_WORDS = [{ "text": "test", "start": 0.5, "end": 1.2 }];\n');
writeFileSync(join(proj, "spec.json"), JSON.stringify({ look: { place: "center" }, clips: [{ base: "clips/a.mp4", matte: "clips/a_matte.webm", anchorT: 4.1, lag: 0.1, duration: 2 }] }));
const gen = node("build-text-montage.mjs", [join(proj, "spec.json"), join(proj, "index.html")]);
check("build-text-montage runs", gen.status === 0 && existsSync(join(proj, "index.html")), gen.status === 0 ? "" : (gen.stderr || "").trim().split("\n").slice(-2).join(" | "));
if (existsSync(join(proj, "index.html"))) {
  const html = readFileSync(join(proj, "index.html"), "utf8");
  const z = (cls) => Number((html.match(new RegExp(`\\.${cls} \\{[^}]*z-index: (\\d+)`)) ?? [])[1] ?? NaN);
  check("layer order: normal clip below the words, the keyed matte above them", z("base") < z("cars") && html.includes("#lyrics { z-index: 2") && z("base") < 2 && 2 < z("cars"), `base ${z("base")}, words 2, cars ${z("cars")}`);
  const media = Number((html.match(/id="base-0"[^>]*data-media-start="([0-9.]+)"/) ?? [])[1] ?? NaN);
  check("mediaStart is computed as anchorT + lag - lead (4.1 + 0.1 - 4 = 0.2)", Math.abs(media - 0.2) < 0.001, `got ${media}`);
  check("the matte layer is never switched off or masked unless asked", !/maskImage/.test(html) && html.includes("const HIDE = []"));
}

if (process.env.SELFTEST_KEEP) console.log("kept the test files in " + work);
else rmSync(work, { recursive: true, force: true });
const failed = results.filter((r) => !r).length;
console.log(failed ? `\n${failed} of ${results.length} checks FAILED` : `\nall ${results.length} checks passed`);
process.exit(failed ? 1 : 0);
