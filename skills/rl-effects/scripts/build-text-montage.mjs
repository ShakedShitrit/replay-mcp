// Writes the HyperFrames index.html for a text-behind-the-cars montage: several clips played one after
// another, one lyric stream running across all of them BEHIND the cars, and a song that fades in.
//
//   node build-text-montage.mjs <spec.json> [index.html]
//
// spec.json:
// {
//   "width": 1920, "height": 1080,
//   "clips": [ { "base": "clips/a.mp4", "matte": "clips/a_matte.webm", "duration": 5.0, "mediaStart": 0 }, ... ],
//   "audio": { "src": "audio/song.mp3", "start": 40.5, "fadeIn": 2.5, "fadeOut": 1.5 },
//   "look":  { "color": "#ffffff", "seed": 3, "maxChars": 14, "animate": "pop" }
// }
// look.shift (seconds, default 0) moves every word later (positive) or earlier (negative); look.place "auto" (default) puts each
// card at the height where the cars and ball cover it least, from the mattes; "center" keeps every card in the middle.
// look.hideMatteAbove (default 0.25, 0 = never): while the matte covers more than this share of the frame (the goal explosion fills
// the screen in player view and would swallow the words), the matte is cut down to circles around the cars and the ball (from the
// telemetry; without it the whole matte is switched off) so the words stay readable on top and the cars and ball stay in front.
// clips[].telemetry (path to the clip's .telemetry.json, optional) and clips[].lag (seconds the video shows events later than the
// telemetry, from the sync probe; default 0) give two things: mediaStart when you leave it out, as anchor_t + lag - lead (lead,
// default 4 s: the goal lands 4 s into the clip with the rest of the clip after it; set clips[].lead or mediaStart for another
// cut), and the positions of the cars and ball, which keep the matte on while an explosion hides the rest of it.
// clips[].matteShift (seconds, default 0, from measure-lag.mjs) starts the matte that much later in its file than the normal clip.
// clips[].duration is in seconds and is also where the next clip starts; mediaStart trims into the clip.
// audio.start is the song time (seconds) at the first frame. words.js must hold words relative to that
// first frame (embed-words.mjs --offset <audio.start>). Needs rl-telemetry-free lyric-cards.js next to index.html.
import { readFileSync, writeFileSync, existsSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { dirname, join } from "node:path";

const [specPath, outPath = "index.html"] = process.argv.slice(2);
if (!specPath) {
  console.error("usage: node build-text-montage.mjs <spec.json> [index.html]");
  process.exit(2);
}
const spec = JSON.parse(readFileSync(specPath, "utf8"));
const W = spec.width ?? 1920;
const H = spec.height ?? 1080;
const clips = spec.clips ?? [];
const audio = spec.audio;
const look = { color: "#ffffff", seed: 3, maxChars: 14, animate: "pop", shift: 0, place: "auto", hideMatteAbove: 0.25, ...(spec.look ?? {}) };
if (!clips.length) {
  console.error("spec.clips must list at least one clip");
  process.exit(1);
}
const safe = /^[A-Za-z0-9_\-./ ]+$/;
for (const c of clips) {
  if (![c.base, c.matte].every((p) => typeof p === "string" && safe.test(p) && !p.includes("..")) || !(c.duration > 0)) {
    console.error(`bad clip entry: ${JSON.stringify(c)} (relative paths without "..", duration > 0)`);
    process.exit(1);
  }
}
const specDir = dirname(specPath);
const teles = clips.map((c) => {
  if (!c.telemetry) return null;
  if (!safe.test(c.telemetry) || c.telemetry.includes("..")) { console.error(`bad telemetry path: ${c.telemetry}`); process.exit(1); }
  return JSON.parse(readFileSync(join(specDir, c.telemetry), "utf8"));
});
clips.forEach((c, i) => {
  if (c.mediaStart == null) {
    const anchor = c.anchorT ?? teles[i]?.replay?.anchor_t;
    if (anchor == null) { console.error(`clip ${i + 1}: give mediaStart, anchorT or a telemetry file`); process.exit(1); }
    c.mediaStart = Math.max(0, Math.round((anchor + (c.lag ?? 0) - (c.lead ?? 4)) * 1000) / 1000);
  }
});
if (audio && (!safe.test(audio.src) || audio.src.includes("..") || !(audio.start >= 0))) {
  console.error("audio needs a relative src and start >= 0");
  process.exit(1);
}
const r3 = (n) => Math.round(n * 1000) / 1000;
const total = r3(clips.reduce((s, c) => s + c.duration, 0));

let t = 0;
const pairs = clips
  .map((c, i) => {
    const start = r3(t);
    t += c.duration;
    const media = c.mediaStart ? ` data-media-start="${r3(c.mediaStart)}"` : "";
    const attrs = `data-start="${start}" data-duration="${r3(c.duration)}"${media}`;
    const mediaM = (c.mediaStart ?? 0) + (c.matteShift ?? 0);
    const attrsM = `data-start="${start}" data-duration="${r3(c.duration)}"${mediaM > 0 ? ` data-media-start="${r3(mediaM)}"` : ""}`;
    return (
      `      <video id="base-${i}" class="clip layer base" src="${c.base}" muted playsinline ${attrs} data-track-index="0"></video>\n` +
      `      <video id="cars-${i}" class="clip layer cars" src="${c.matte}" muted playsinline ${attrsM} data-track-index="2"></video>`
    );
  })
  .join("\n");

let audioTag = "";
if (audio) {
  const fadeIn = Math.min(audio.fadeIn ?? 0, total);
  const fadeOut = Math.min(audio.fadeOut ?? 0, total - fadeIn);
  const points = [{ t: 0, v: fadeIn > 0 ? 0 : 1 }];
  if (fadeIn > 0) points.push({ t: r3(fadeIn), v: 1 });
  if (fadeOut > 0) points.push({ t: r3(total - fadeOut), v: 1 }, { t: total, v: 0 });
  else points.push({ t: total, v: 1 });
  const lane = JSON.stringify({ version: 1, lanes: [{ target: "volume", points }] });
  audioTag =
    `      <audio id="song" src="${audio.src}" data-start="0" data-duration="${total}" data-media-start="${r3(audio.start)}"\n` +
    `             data-track-index="3" data-volume="1" data-automation='${lane}'></audio>\n`;
}

// --- where each card goes ----------------------------------------------------------------------------
// The words sit behind the cars and the ball, so a card in the wrong place is mostly hidden. For every card, look at the
// matte (alpha) of the clip(s) under it over its whole time on screen and pick the height with the least cover.
const FPSA = 12;
const AW = 96;
const AH = 54;
function matteAlpha(path) {
  const r = spawnSync("ffmpeg", ["-hide_banner", "-loglevel", "error", "-c:v", "libvpx-vp9", "-i", path,
    "-vf", `alphaextract,fps=${FPSA},scale=${AW}:${AH},format=gray`, "-f", "rawvideo", "-"], { maxBuffer: 1 << 28 });
  if (r.status !== 0) return null;
  const n = Math.floor(r.stdout.length / (AW * AH));
  return { n, data: r.stdout };
}
let alphaCache = null;
function alphasFor(dir) {
  if (!alphaCache) alphaCache = clips.map((c) => matteAlpha(join(dir, c.matte)));
  return alphaCache;
}
// Circles (cx, cy, radius in output pixels) around the ball and the cars that are on screen, from the clip's telemetry,
// for montage time T inside clip i. Null when the clip has no telemetry.
function discsAt(i, T, start) {
  const tel = teles[i];
  if (!tel?.frames?.length) return null;
  const c = clips[i];
  const tt = T - start + c.mediaStart - (c.lag ?? 0);
  const fr = tel.frames;
  let lo = 0;
  let hi = fr.length - 1;
  while (lo < hi) { const mid = (lo + hi) >> 1; if (fr[mid].t < tt) lo = mid + 1; else hi = mid; }
  const f = lo > 0 && Math.abs(fr[lo - 1].t - tt) < Math.abs(fr[lo].t - tt) ? fr[lo - 1] : fr[lo];
  const out = [];
  const add = (sc, grow) => {
    if (!sc?.visible) return;
    const rad = Math.max(sc.r ?? 0, sc.ry ?? 0) * grow;
    if (!(rad > 0) || rad > W) return;
    out.push([Math.round(sc.x * W), Math.round(sc.y * H), Math.max(40, Math.round(rad))]);
  };
  add(f.ball?.screen, 1.3);
  (f.cars ?? []).forEach((car) => add(car.screen, 1.3));
  return out;
}
// Montage-time intervals where a clip's matte covers more than look.hideMatteAbove of the frame for at least 0.1 s, padded by 0.1 s each side.
function hideIntervals(dir) {
  if (!(look.hideMatteAbove > 0)) return [];
  const al = alphasFor(dir);
  const out = [];
  let t0 = 0;
  clips.forEach((c, i) => {
    const a = al[i];
    const media = (c.mediaStart ?? 0) + (c.matteShift ?? 0);
    if (a) {
      let from = null;
      const close = (to) => { if (from !== null && to - from >= 0.1) out.push([i, r3(Math.max(0, from - 0.1)), r3(Math.min(c.duration, to + 0.1))]); from = null; };
      for (let t = 0; t < c.duration; t += 1 / FPSA) {
        const f = Math.min(a.n - 1, Math.max(0, Math.round((t + media) * FPSA)));
        let on = 0;
        for (let k = 0; k < AW * AH; k++) if (a.data[f * AW * AH + k] > 90) on++;
        const cover = on / (AW * AH);
        if (cover > look.hideMatteAbove) { if (from === null) from = t; } else close(t);
      }
      close(c.duration);
    }
    t0 += c.duration;
  });
  let base = 0;
  const starts = clips.map((c) => { const s0 = base; base += c.duration; return s0; });
  // Overlapping or touching intervals of one clip become one (a "show" at the end of one must not undo the next "hide").
  const merged = [];
  for (const iv of out) {
    const last = merged[merged.length - 1];
    if (last && last[0] === iv[0] && iv[1] <= last[2] + 0.05) last[2] = Math.max(last[2], iv[2]);
    else merged.push([...iv]);
  }
  return merged.map(([i, a, b]) => {
    const A = r3(starts[i] + a);
    const B = r3(starts[i] + b);
    if (!teles[i]) return [i, A, B, null];
    const samples = [];
    for (let T = A; T < B; T += 1 / 30) samples.push([r3(T), discsAt(i, T, starts[i])]);
    return [i, A, B, samples];
  });
}
function placeCards(dir) {
  const wordsFile = join(dir, "words.js");
  const cardsFile = join(dir, "lyric-cards.js");
  if (!existsSync(wordsFile) || !existsSync(cardsFile)) return null;
  const win = {};
  new Function("window", readFileSync(wordsFile, "utf8"))(win);
  new Function("window", readFileSync(cardsFile, "utf8"))(win);
  const words = (win.RL_WORDS || []).map((w) => ({ ...w, start: w.start + look.shift, end: w.end + look.shift }));
  const cards = win.RLFX.groupWords(words, { maxChars: look.maxChars });
  const alphas = alphasFor(dir);
  let t0 = 0;
  const spans = clips.map((c) => { const o = { start: t0, end: t0 + c.duration, media: (c.mediaStart ?? 0) + (c.matteShift ?? 0) }; t0 += c.duration; return o; });
  const candidates = [0.28, 0.36, 0.44, 0.5, 0.58, 0.66];
  const half = 0.16; // text band: about a third of the height
  const stats = [];
  const placed = cards.map((card) => {
    const cover = candidates.map(() => 0);
    let samples = 0;
    for (let t = card.start; t < Math.min(card.end, t0); t += 1 / FPSA) {
      const ci = spans.findIndex((sp) => t >= sp.start && t < sp.end);
      const al = ci >= 0 ? alphas[ci] : null;
      if (!al) continue;
      const f = Math.min(al.n - 1, Math.max(0, Math.round((t - spans[ci].start + spans[ci].media) * FPSA)));
      const base = f * AW * AH;
      candidates.forEach((y, k) => {
        let on = 0;
        let total = 0;
        for (let row = Math.floor((y - half) * AH); row < Math.ceil((y + half) * AH); row++) {
          if (row < 0 || row >= AH) continue;
          for (let col = Math.floor(AW * 0.04); col < Math.ceil(AW * 0.96); col++) {
            total++;
            if (al.data[base + row * AW + col] > 90) on++;
          }
        }
        cover[k] += total ? on / total : 0;
      });
      samples++;
    }
    if (!samples) return 0.5;
    stats.push({ card, centre: cover[3] / samples, cover: cover.map((c) => c / samples) });
    // Least covered height; a small pull toward 0.44 keeps text from wandering for no reason.
    let best = 3;
    let bestScore = Infinity;
    candidates.forEach((y, k) => {
      const score = cover[k] / samples + 0.04 * Math.abs(y - 0.44);
      if (score < bestScore) { bestScore = score; best = k; }
    });
    stats[stats.length - 1].chosen = cover[best] / samples;
    return candidates[best];
  });
  if (stats.length) {
    const avg = (f) => stats.reduce((a, x) => a + f(x), 0) / stats.length;
    console.log(`text covered by the cars/ball/effects: ${(avg((x) => x.centre) * 100).toFixed(0)}% of the band with every card in the middle, ${(avg((x) => x.chosen) * 100).toFixed(0)}% with the chosen heights; cards over 40% covered: ${stats.filter((x) => x.centre > 0.4).length} -> ${stats.filter((x) => x.chosen > 0.4).length} of ${stats.length}`);
    const worst = stats.filter((x) => x.chosen > 0.3).sort((a, b) => b.chosen - a.chosen).slice(0, 5);
    if (worst.length) console.log("still most covered (card start s): " + worst.map((x) => `${x.card.start.toFixed(1)} (${(x.chosen * 100).toFixed(0)}%)`).join(", "));
  }
  return placed;
}
const hide = hideIntervals(dirname(specPath));
if (hide.length) console.log("matte cut down while it covers most of the frame:", hide.map(([i, a, b]) => `clip ${i + 1} ${a}-${b}s`).join(", "));
let ys = null;
if (look.place === "auto") {
  ys = placeCards(dirname(specPath));
  if (!ys) console.error("placement skipped: words.js and lyric-cards.js must be next to the spec");
}

const html = `<!doctype html>
<!-- Generated by build-text-montage.mjs from ${specPath.replace(/.*[\\/]/, "")}. Re-run it instead of editing the timing by hand. -->
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=${W}, height=${H}" />
    <title>Text Behind Cars Montage</title>
    <script src="https://cdn.jsdelivr.net/npm/gsap@3.14.2/dist/gsap.min.js"></script>
    <style>
      body { margin: 0; background: #000; color: #fff; font-family: sans-serif; }
      #root { position: relative; width: 100%; height: 100%; overflow: hidden; }
      .layer { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
      /* Stacking is explicit: every normal clip below the words, every cars matte above them. */
      .base { z-index: 1; }
      #lyrics { z-index: 2; position: absolute; inset: 0; }
      .cars { z-index: 3; }
    </style>
  </head>
  <body>
    <div id="root" data-composition-id="text-montage" data-start="0" data-width="${W}" data-height="${H}" data-duration="${total}">
${pairs}
      <div id="lyrics"></div>
${audioTag}    </div>

    <script src="words.js"></script>
    <script src="lyric-cards.js"></script>
    <script>
      const LOOK = ${JSON.stringify(look)};
      const HIDE = ${JSON.stringify(hide)};
      const YS = ${JSON.stringify(ys ? ys.map((y) => Math.round(y * 1000) / 1000) : null)};
      // The words are measured in the page, so the fonts must be loaded first.
      document.fonts.ready.then(() => {
        const words = window.RL_WORDS.map((w) => ({ ...w, start: w.start + LOOK.shift, end: w.end + LOOK.shift }));
        const cards = RLFX.fontCards(RLFX.groupWords(words, { maxChars: LOOK.maxChars }), { seed: LOOK.seed });
        const els = RLFX.build(document.getElementById("lyrics"), cards, { width: ${W}, height: ${H}, color: LOOK.color, ys: YS });
        const tl = gsap.timeline({ paused: true });
        RLFX.animate(tl, cards, els, { style: LOOK.animate });
        // While an explosion fills the frame the matte is cut down to circles around the cars and the ball (a mask that follows
        // them from the telemetry); with no telemetry the whole matte is switched off for that stretch.
        const mask = (discs) => discs.length
          ? discs.map((d) => "radial-gradient(circle " + d[2] + "px at " + d[0] + "px " + d[1] + "px,#000 96%,transparent 100%)").join(",")
          : "linear-gradient(transparent,transparent)";
        for (const [i, a, b, samples] of HIDE) {
          const el = "#cars-" + i;
          if (samples) {
            for (const [T, discs] of samples) { const m = mask(discs || []); tl.set(el, { css: { maskImage: m, webkitMaskImage: m } }, T); }
            tl.set(el, { css: { maskImage: "none", webkitMaskImage: "none" } }, b);
          } else {
            tl.set(el, { opacity: 0 }, a);
            tl.set(el, { opacity: 1 }, b);
          }
        }
        window.__timelines["text-montage"] = tl;
      });
    </script>
  </body>
</html>
`;
writeFileSync(outPath, html);
if (ys) console.log("card heights:", ys.map((y) => y.toFixed(2)).join(" "));
console.log(`${clips.length} clips, ${total}s${audio ? `, song from ${r3(audio.start)}s with a ${audio.fadeIn ?? 0}s fade in` : ""} -> ${outPath}`);
