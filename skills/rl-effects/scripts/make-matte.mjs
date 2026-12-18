// Turns a green-screen recording (record_clip matte:true, the "<name>_green" clip) into a
// transparent video of the cars, ball and effects, ready to layer on top of the words.
//
//   node make-matte.mjs <green.mp4> <matte.webm> --normal <normal.mp4> --shift <seconds> [options]
//
// WHAT IT DOES: the green is keyed out of the green-pass clip, and that is the matte's transparency. It is computed from the green pass's own pixels, per pixel and
// softly: no mask shape, no morphology, no fill of squares (an earlier "smart" key did that and cut hard, blocky bites out of the words next to goal explosions; removed).
// Only the COLOURS are different: they are taken from the normal clip at the same frame, because the green pass is lit with a little green (a lime car goes dark, flames turn
// red-orange and the purple explosion glow turns teal once the green is despilled). The normal clip has the true colours and, lined up frame for frame (--shift), they sit
// exactly on the keyed shapes.
//
// THE KEY (--keyer additive, the default with --normal): a pixel is background when it is the key colour PLUS added light, that is no colour channel is darker than the key.
// A goal explosion lights the whole screen, which turns the green background into a lighter, tinted green; a hue or colour key keeps that glow as solid patches of stadium
// scenery above the words (47% of one frame; the words came out chopped). Real objects are darker than the key in some channel, so they stay; near-white pixels and yellow/orange
// flames are kept too (they are bright in both passes). Small see-through gaps inside an object (a bright highlight on the ball) are filled with a smooth blur, limited to
// pixels the plain chroma key also calls non-background, so nothing grows into empty space. Measured on real frames: balls, cars (a lime car too), flames and the
// explosion wing stay solid, the glow wash becomes see-through.
//
//   --normal <normal.mp4>  the normal pass of the same clip (colours). Strongly recommended. Without it the matte uses the green pass's own colours (despilled).
//   --shift <seconds>   how much later the green pass shows each event than the normal pass (measure-lag.mjs prints it). The green pass is moved by that much first, so
//                       the matte comes out lined up with the normal clip and the spec needs no matteShift. Always pass it when measure-lag.mjs says the lag is not 0;
//                       without it the colours come from one moment and the shape from another (a pale, see-through ball and hollow cars).
//   --color auto        the green screen colour as RRGGBB, or "auto" (default): the most common colour of the recording. The game's green is not one fixed value
//                       (00FE00 on some maps, 24DA24 and 11DE11 on others), so a hard-coded colour leaves the scenery in the matte.
//   --similarity 0.06   how close to the key colour counts as background (higher loses green-tinted parts of cars and balls, lower leaves scenery)
//   --blend 0.03        softness of the edge
//   --keyer additive|chromakey|colorkey  additive (default with --normal, see above), or the plain hue key (chromakey, 0.06/0.03) or whole-colour key (colorkey, 0.03/0.01).
//                       The plain keys keep a goal explosion's glow wash as solid scenery-coloured patches above the words.
//   --margin 12 --ramp 6 --fill 14   additive key: tolerance below the key colour, softness of the ramp, and blur radius (px at 1080p) of the gap fill
//   --no-despill        without --normal: keep the green tint (default is to despill)
//   --preview <normal.mp4> <png> [seconds]
//                       also write a check image: normal | green | matte over red | composite, cropped to the middle of the frame
//   --ffmpeg <path>     ffmpeg executable (default: ffmpeg on PATH)
//
// The output is VP9 with an alpha channel (WebM), which a HyperFrames <video> plays with transparency.
import { spawnSync } from "node:child_process";

const args = process.argv.slice(2);
const pos = [];
const opt = { color: "auto", similarity: "0.06", blend: "0.03", despill: true, ffmpeg: "ffmpeg", preview: null, normal: null, shift: "0", keyer: "additive", margin: "12", ramp: "6", fill: "14", similarity: null, blend: null };
for (let i = 0; i < args.length; i++) {
  const a = args[i];
  if (a === "--no-despill") opt.despill = false;
  else if (a === "--color" || a === "--similarity" || a === "--blend" || a === "--ffmpeg" || a === "--normal" || a === "--shift" || a === "--keyer" || a === "--margin" || a === "--ramp" || a === "--fill") opt[a.slice(2)] = args[++i];
  else if (a === "--preview") {
    opt.preview = { normal: args[++i], png: args[++i], at: /^[0-9.]+$/.test(args[i + 1] ?? "") ? args[++i] : "1.5" };
  } else pos.push(a);
}
const [green, out] = pos;
if (!["additive", "colorkey", "chromakey"].includes(opt.keyer)) {
  console.error("--keyer is additive, colorkey or chromakey");
  process.exit(2);
}
if (opt.keyer === "additive" && !opt.normal) {
  console.log("--keyer additive needs --normal; using chromakey");
  opt.keyer = "chromakey";
}
const colorish = opt.keyer === "colorkey";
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

// The additive key as a filter chain: input label in, gray alpha out under the label `out` (see the header for what it does).
function additiveAlpha(inLabel, pre, out) {
  const [kr, kg, kb] = [0, 2, 4].map((i) => parseInt(opt.color.slice(i, i + 2), 16));
  const m = Number(opt.margin);
  const ramp = Number(opt.ramp);
  const blur = Number(opt.fill);
  const tight = `format=yuva444p,chromakey=0x${opt.color}:0.06:0.03,alphaextract,format=gray`;
  return (
    `${inLabel}${pre}format=gbrp,split=4[ks1][ks2][ks3][ks4];` +
    // darker than the key in some channel (the sum of how far below key - margin each channel is), as a steep ramp
    `[ks1]format=rgb24,lutrgb=r='clip(${kr}-${m}-val,0,255)':g='clip(${kg}-${m}-val,0,255)':b='clip(${kb}-${m}-val,0,255)',` +
    `colorchannelmixer=rr=1:rg=1:rb=1:gr=1:gg=1:gb=1:br=1:bg=1:bb=1,format=gray,lut=y='clip(val*255/${ramp},0,255)'[kd];` +
    // near-white: the smaller of red and blue is high
    `[ks2]extractplanes=r+b[kpr][kpb];[kpr][kpb]blend=all_mode=darken,lut=y='clip((val-150)*255/80,0,255)'[kw];` +
    // yellow/orange (flames): red well above blue; glow is mint or purple, where red is not above blue
    `[ks3]format=rgb24,colorchannelmixer=rr=1:rg=0:rb=-1:gr=1:gg=0:gb=-1:br=1:bg=0:bb=-1,format=gray,lut=y='clip((val-60)*255/60,0,255)'[kf];` +
    `[ks4]${tight}[kt];` +
    `[kd][kw]blend=all_mode=lighten[kdw];[kdw][kf]blend=all_mode=lighten,split[ka][kb];` +
    // smooth fill of small gaps: where the neighbourhood is mostly solid, take the plain key's alpha
    `[kb]gblur=sigma=${blur},lut=y='clip((val-89)*255/64,0,255)'[kfw];[kfw][kt]blend=all_mode=darken[kfwt];` +
    `[ka][kfwt]blend=all_mode=lighten,gblur=sigma=0.6,format=gray[${out}];`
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
    (opt.keyer === "additive" ? additiveAlpha("[1:v]", align, "a0") + "[a0]split[a][am];" : `[1:v]${align}${keyOnly},alphaextract,format=gray,split[a][am];`) +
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
      ? (opt.keyer === "additive" ? additiveAlpha("[1]", "", "ka") : `[1]${keyOnly},alphaextract,format=gray[ka];`) + `[0]format=rgb24[kn];[kn][ka]alphamerge[k];`
      : `[1]${key}[k];`) +
      `color=c=red:s=1920x1080[bg];[bg]format=rgba[bgr];[bgr][k]overlay=shortest=1[keyed];[0][k]overlay=shortest=1[comp];` +
      `[0]${crop}[a];[1]${crop}[b];[keyed]${crop}[c];[comp]${crop}[d];[a][b][c][d]xstack=inputs=4:layout=0_0|w0_0|0_h0|w0_h0`,
    "-frames:v", "1", png,
  ]);
  console.log(`preview -> ${png} (top: normal, green; bottom: matte over red, composite)`);
}
