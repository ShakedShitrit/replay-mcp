// Takes one recorded clip pair from record_clip (matte:true) to a ready, checked matte and the lines for the montage spec, in one command.
//
//   node prepare-clip.mjs <clip.mp4> <clip_green.mp4> --out <project/clips> --name <short name> [--telemetry <clip.telemetry.json>] [--lead 4]
//
// What it does, in order (each step is also a script of its own, see the skill):
//   1. measure-lag.mjs   how far the green pass is behind the normal pass (to the frame)
//   2. measure-sync.mjs  how far the video runs behind the telemetry (decides where the goal lands), when --telemetry is given
//   3. make-matte.mjs    keys the green out (additive keyer), lined up with the normal clip and coloured from it
//   4. check-matte.mjs   confirms it is the right clip and that its shape is lined up with the green pass
// It copies the normal clip (and the telemetry) next to the matte as <name>.mp4, <name>_matte.webm, <name>.telemetry.json, and prints the clip entry for spec.json,
// with mediaStart left out so build-text-montage.mjs computes it (anchor_t + lag - lead, lead 4 s by default: the goal lands 4 s into a 5 s cut; use another lead or
// a mediaStart of your own for another cut). Exits with 1 and says why when a step fails, so nothing broken reaches the render.
import { spawnSync } from "node:child_process";
import { copyFileSync, existsSync, mkdirSync, writeFileSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const pos = [];
const opt = { out: null, name: null, telemetry: null, lead: "4" };
for (let i = 0; i < args.length; i++) {
  if (["--out", "--name", "--telemetry", "--lead"].includes(args[i])) opt[args[i].slice(2)] = args[++i];
  else pos.push(args[i]);
}
const [normal, green] = pos;
if (!normal || !green || !opt.out || !opt.name || !/^[A-Za-z0-9_-]+$/.test(opt.name)) {
  console.error("usage: node prepare-clip.mjs <clip.mp4> <clip_green.mp4> --out <dir> --name <letters, digits, _ or -> [--telemetry <file>] [--lead 4]");
  process.exit(2);
}
for (const f of [normal, green, opt.telemetry].filter(Boolean)) {
  if (!existsSync(f)) {
    console.error(`not found: ${f}`);
    process.exit(2);
  }
}
const script = (name, a) => spawnSync(process.execPath, [join(here, name), ...a], { encoding: "utf8", maxBuffer: 1 << 28 });
const fail = (msg) => {
  console.error("FAILED: " + msg);
  process.exit(1);
};
const parse = (r, what) => {
  const line = (r.stdout || "").trim().split("\n").filter((l) => l.startsWith("{")).pop();
  if (r.status !== 0 || !line) fail(`${what}: ${(r.stderr || r.stdout || "no output").trim().split("\n").slice(-3).join(" | ")}`);
  return JSON.parse(line);
};
mkdirSync(opt.out, { recursive: true });

console.log("1/4 lag between the normal and the green pass ...");
const lagRes = script("measure-lag.mjs", [normal, green]);
const lag = parse(lagRes, "measure-lag");
console.log(`    green pass is ${lag.lag >= 0 ? "+" : ""}${lag.lag} s from the normal pass (error ${lag.error}, at 0: ${lag.atZero}, margin ${lag.margin})`);
if (!(lag.margin > 3)) fail("the pass alignment is not clear (margin " + lag.margin + "); look at both clips side by side before using them. Re-recording the pair usually fixes it");

let syncLag = 0;
let anchor = null;
if (opt.telemetry) {
  console.log("2/4 lag between the video and the telemetry ...");
  const sync = parse(script("measure-sync.mjs", [normal, opt.telemetry]), "measure-sync");
  syncLag = sync.lag;
  anchor = sync.anchor_t;
  console.log(`    video shows events ${syncLag >= 0 ? "+" : ""}${syncLag} s after the telemetry${sync.clear ? "" : ` (not clear: best guess ${sync.best_lag} s, using 0)`}`);
} else {
  console.log("2/4 skipped (no --telemetry): give the cut's mediaStart yourself in the spec");
}

console.log("3/4 keying the matte ...");
const matte = join(opt.out, `${opt.name}_matte.webm`);
const mm = script("make-matte.mjs", [green, matte, "--normal", normal, "--shift", String(lag.lag)]);
if (mm.status !== 0) fail("make-matte: " + (mm.stderr || mm.stdout).trim().split("\n").slice(-3).join(" | "));
copyFileSync(normal, join(opt.out, `${opt.name}.mp4`));
if (opt.telemetry) copyFileSync(opt.telemetry, join(opt.out, `${opt.name}.telemetry.json`));

console.log("4/4 checking the matte ...");
const start = anchor !== null ? Math.max(0, anchor + syncLag - Number(opt.lead)) : 0;
const ck = script("check-matte.mjs", [join(opt.out, `${opt.name}.mp4`), matte, "--start", String(start.toFixed(3)), "--green", green, "--lag", String(lag.lag)]);
const verdictLines = (ck.stdout || "").trim().split("\n").filter((l) => /^(shape|ok|BAD)/.test(l));
const verdict = verdictLines.join(" | ");
verdictLines.forEach((l) => console.log("    " + l.slice(0, 200)));
if (ck.status !== 0) fail("check-matte: " + verdict);

const dir = basename(resolve(opt.out));
const entry = { base: `${dir}/${opt.name}.mp4`, matte: `${dir}/${opt.name}_matte.webm`, ...(opt.telemetry ? { telemetry: `${dir}/${opt.name}.telemetry.json`, lag: syncLag } : {}), duration: 5, ...(opt.lead !== "4" ? { lead: Number(opt.lead) } : {}) };
writeFileSync(join(opt.out, `${opt.name}.prepare.json`), JSON.stringify({ lag, syncLag, anchor_t: anchor, check: verdict, entry }, null, 2));
console.log("\nready. Clip entry for spec.json (mediaStart is computed from the telemetry):");
console.log(JSON.stringify(entry));
