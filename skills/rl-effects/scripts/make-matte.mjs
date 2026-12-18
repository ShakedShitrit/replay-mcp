// Turns a green-screen recording (record_clip matte:true, the "<name>_green" clip) into a
// transparent video of just the cars, ball and effects, ready to layer on top of other things.
//
//   node make-matte.mjs <green.mp4> <matte.webm> [options]
//
//   --color auto       the green screen colour as RRGGBB, or "auto" (default): the most common colour of the
//                       recording. The game's green is not one fixed value: it was 00FE00 on some maps, 24DA24 and
//                       11DE11 on others, so a hard-coded colour leaves the scenery in the matte.
//   --keyer smart       (default, needs --normal) a pixel is background when it is the key colour PLUS added light, i.e. no colour channel is
//                       darker than the key. A goal explosion's glow washes the green screen into a lighter, tinted green; a plain colour key sees
//                       that as an object and keeps big patches of stadium scenery (taken from the normal pass) in the matte, above the words,
//                       which hides them. Real objects, including green cars and the ball's green reflections, are darker than the key in
//                       some channel, so they stay. Small gaps inside objects (white highlights) are filled again from a plain colour key.
//                       Near-white pixels (red and blue both above --white 215, 0 = off) count as objects too: a white rim or flash is white in
//                       both passes, and without this the white parts of an explosion became holes.
//                       Falls back to colorkey without --normal. --margin 8 and --close 12 tune it.
//   --keyer colorkey    colorkey compares the whole colour, chromakey only the hue. chromakey also throws away every dark or
//                       green-tinted bit of a car or ball (a green reflection on the ball has the key's hue), which left holes and flickering
//                       specks; measured on real clips it dropped about 65% of such pixels, colorkey about 20% (those are edge pixels).
//   --similarity 0.03   how close to the colour counts as background (colorkey 0.03, chromakey 0.06 by default)
//   --blend 0.01        softness of the edge (colorkey 0.01, chromakey 0.03 by default)
//   --normal <normal.mp4>  take the colours from the normal pass and only the transparency from the green
//                       pass. Recommended: in the green pass the cars pick up green light from the
//                       environment, and despilling it shifts paint colours (a lime car turned orange).
//   --shift <seconds>   how much later the green pass shows each event than the normal pass (from measure-lag.mjs). The green pass is
//                       moved by that much before keying, so the matte comes out lined up with the normal clip and its colours are taken
//                       from the same moment as its shape. Without it, passes that are not frame-aligned give a ghostly ball and cars
//                       with see-through holes (the colours come from one moment and the shape from another). The matte then needs no
//                       matteShift in the spec. Always pass it when measure-lag.mjs says the lag is not 0.
//   --no-despill        without --normal: keep the green tint some edges and the glass ball pick up
//   --preview <normal.mp4> <png> [seconds]
//                       also write a check image: normal | green | matte over red | composite,
//                       cropped to the middle of the frame, at `seconds` (default 1.5)
//   --ffmpeg <path>     ffmpeg executable (default: ffmpeg on PATH)
//
// The output is VP9 with an alpha channel (WebM), which a HyperFrames <video> plays with transparency.
import { spawnSync } from "node:child_process";

const args = process.argv.slice(2);
const pos = [];
const opt = { color: "auto", similarity: "0.06", blend: "0.03", despill: true, ffmpeg: "ffmpeg", preview: null, normal: null, shift: "0", keyer: "smart", margin: "8", close: "12", white: "215", similarity: null, blend: null };
for (let i = 0; i < args.length; i++) {
  const a = args[i];
  if (a === "--no-despill") opt.despill = false;
  else if (a === "--color" || a === "--similarity" || a === "--blend" || a === "--ffmpeg" || a === "--normal" || a === "--shift" || a === "--keyer" || a === "--margin" || a === "--close" || a === "--white") opt[a.slice(2)] = args[++i];
  else if (a === "--preview") {
    opt.preview = { normal: args[++i], png: args[++i], at: /^[0-9.]+$/.test(args[i + 1] ?? "") ? args[++i] : "1.5" };
  } else pos.push(a);
}
const [green, out] = pos;
if (!["smart", "colorkey", "chromakey"].includes(opt.keyer)) {
  console.error("--keyer is smart, colorkey or chromakey");
  process.exit(2);
}
if (opt.keyer === "smart" && !opt.normal) {
  console.log("--keyer smart needs --normal; using colorkey");
  opt.keyer = "colorkey";
}
const colorish = opt.keyer !== "chromakey";
if (opt.similarity === null) opt.similarity = colorish ? "0.03" : "0.06";
if (opt.blend === null) opt.blend = colorish ? "0.01" : "0.03";
if (!Number.isFinite(Number(opt.shift)) || Math.abs(Number(opt.shift)) > 5) {
  console.error("--shift is a number of seconds between -5 and 5");
  process.exit(2);
}
if (!green || !out || !(opt.color === "auto" || /^[0-9a-fA-F]{6}$/.test(opt.color)) || [opt.similarity, opt.blend].some((v) => !(Number(v) >= 0 && Number(v) <= 1))) {
  console.error("usage: node make-matte.mjs <green.mp4> <matte.webm> [--color RRGGBB] [--similarity 0-1] [--blend 0-1] [--no-despill] [--preview <normal.mp4> <png> [seconds]]");
  process.exit(2);
}

// Find the background colour: the most common colour of a small downscaled frame. The green screen is
// flat, so it fills most of the picture; if no colour does, the recording is not a green pass.
function detectKeyColor() {
  const r = spawnSync(opt.ffmpeg, ["-hide_banner", "-loglevel", "error", "-ss", "1", "-i", green, "-frames:v", "1",
    "-vf", "scale=64:36", "-f", "rawvideo", "-pix_fmt", "rgb24", "-"], { maxBuffer: 1 << 20 });
  if (r.error || r.status !== 0 || r.stdout.length < 64 * 36 * 3) {
    console.error("could not read a frame from " + green + " to find the green screen colour; pass --color RRGGBB");
    process.exit(1);
  }
  const count = new Map();
  for (let i = 0; i + 2 < r.stdout.length; i += 3) {
    const k = (r.stdout[i] << 16) | (r.stdout[i + 1] << 8) | r.stdout[i + 2];
    count.set(k, (count.get(k) ?? 0) + 1);
  }
  const [best, n] = [...count.entries()].sort((a, b) => b[1] - a[1])[0];
  if (n < 0.3 * 64 * 36) {
    console.error("no colour fills 30% of the frame, so this does not look like a green pass; pass --color RRGGBB");
    process.exit(1);
  }
  return best.toString(16).padStart(6, "0").toUpperCase();
}
if (opt.color === "auto") opt.color = detectKeyColor();
console.log(`key colour #${opt.color}`);
const shiftS = Number(opt.shift);
// Moves the green pass so that its frame at time t + shift lines up with the normal pass at time t.
const align = shiftS > 0 ? `trim=start=${shiftS},setpts=PTS-STARTPTS,` : shiftS < 0 ? `tpad=start_duration=${-shiftS}:start_mode=clone,` : "";
const keyOnly = colorish ? `format=rgba,colorkey=0x${opt.color}:${opt.similarity}:${opt.blend}` : `format=yuva444p,chromakey=0x${opt.color}:${opt.similarity}:${opt.blend}`;
const key = keyOnly + (opt.despill ? ",despill=type=green" : "");

// The smart key as a filter chain: input label in, gray alpha out under the label `out`.
// 1. wide: opaque where some channel is darker than (key - margin), i.e. the pixel is not just the key plus added light;
// 2. tight: the plain colour key; 3. final = wide, plus whatever the tight key keeps inside holes of the wide matte up to 2 * close pixels across.
function smartAlpha(inLabel, pre, out) {
  const [kr, kg, kb] = [0, 2, 4].map((i) => parseInt(opt.color.slice(i, i + 2), 16));
  const m = Number(opt.margin);
  const n = Number(opt.close);
  const white = Number(opt.white);
  const dil = Array(n).fill("dilation").join(",");
  const ero = Array(n).fill("erosion").join(",");
  return (
    `${inLabel}${pre}format=gbrp,split=3[sw][sx][st];` +
    `[sw]format=rgb24,lutrgb=r='clip(${kr}-${m}-val,0,255)':g='clip(${kg}-${m}-val,0,255)':b='clip(${kb}-${m}-val,0,255)',` +
    `colorchannelmixer=rr=1:rg=1:rb=1:gr=1:gg=1:gb=1:br=1:bg=1:bb=1,format=gray,lut=y='if(gt(val,3),255,0)'[sw0];` +
    // near-white: the smaller of red and blue is high
    `[sx]extractplanes=r+b[spr][spb];[spr][spb]blend=all_mode=darken,lut=y='if(gt(val,${white > 0 ? white : 256}),255,0)'[swh];[sw0][swh]blend=all_mode=lighten,split[swa][swb];` +
    `[swb]${dil},${ero}[sclosed];[st]format=rgba,colorkey=0x${opt.color}:${opt.similarity}:${opt.blend},alphaextract,format=gray[stight];` +
    `[stight][sclosed]blend=all_mode=darken[sfill];[swa][sfill]blend=all_mode=lighten,gblur=sigma=0.6,format=gray[${out}];`
  );
}

function ffmpeg(argv) {
  const r = spawnSync(opt.ffmpeg, ["-hide_banner", "-loglevel", "error", "-y", ...argv], { encoding: "utf8" });
  if (r.error) {
    console.error(`could not run ${opt.ffmpeg}: ${r.error.message}`);
    process.exit(1);
  }
  if (r.status !== 0) {
    console.error(r.stderr.trim());
    process.exit(1);
  }
}

const encode = ["-c:v", "libvpx-vp9", "-b:v", "0", "-crf", "22", "-deadline", "good", "-cpu-used", "4", "-row-mt", "1", "-auto-alt-ref", "0", "-an", out];
if (opt.normal) {
  // Colours from the normal pass, alpha from the keyed green pass (both passes are aligned frame for frame).
  ffmpeg([
    "-i", opt.normal, "-i", green, "-filter_complex",
    // Colour is zeroed where the alpha is 0, so the encoder does not spend bits on scenery nobody sees.
    (opt.keyer === "smart" ? smartAlpha("[1:v]", align, "a0") + "[a0]split[a][am];" : `[1:v]${align}${keyOnly},alphaextract,format=gray,split[a][am];`) +
      `[am]lut=y='if(gt(val,2),255,0)',format=rgb24[m];` +
      // Convert to YUV before attaching the alpha: letting ffmpeg pick the conversion after alphamerge gave green cars.
      `[0:v]format=rgb24[n];[n][m]blend=all_mode=multiply,format=rgb24[nc];[nc]format=yuv444p[ncy];[ncy][a]alphamerge,format=yuva420p`,
    ...encode,
  ]);
} else {
  ffmpeg(["-i", green, "-vf", `${align}${key},format=yuva420p`, ...encode]);
}
console.log(`matte -> ${out}`);

if (opt.preview) {
  const { normal, png, at } = opt.preview;
  const crop = "crop=iw*0.55:ih*0.55:iw*0.2:ih*0.25";
  ffmpeg([
    "-ss", at, "-i", normal, "-ss", String(Math.max(0, Number(at) + shiftS)), "-i", green,
    "-filter_complex",
    (opt.normal
      ? (opt.keyer === "smart" ? smartAlpha("[1]", "", "ka") : `[1]${keyOnly},alphaextract,format=gray[ka];`) + `[0]format=rgb24[kn];[kn][ka]alphamerge[k];`
      : `[1]${key}[k];`) +
      `color=c=red:s=1920x1080[bg];[bg]format=rgba[bgr];[bgr][k]overlay=shortest=1[keyed];[0][k]overlay=shortest=1[comp];` +
      `[0]${crop}[a];[1]${crop}[b];[keyed]${crop}[c];[comp]${crop}[d];[a][b][c][d]xstack=inputs=4:layout=0_0|w0_0|0_h0|w0_h0`,
    "-frames:v", "1", png,
  ]);
  console.log(`preview -> ${png} (top: normal, green; bottom: matte over red, composite)`);
}
