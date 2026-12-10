// Turns a word-timing transcript into a words.js file for the text-behind template.
//
//   node embed-words.mjs <transcript.json> <words.js> [--offset <seconds>] [--duration <seconds>]
//
// transcript.json: [{ "text": "word", "start": 12.3, "end": 12.7 }, ...]  (what
// `npx hyperframes transcribe` writes, or lyrics you timed yourself), in SONG seconds.
// --offset    where in the song the clip begins; words are shifted so 0 = the clip's first frame
// --duration  drop words after this many clip seconds (use the clip's duration)
import { readFileSync, writeFileSync } from "node:fs";

const args = process.argv.slice(2);
const pos = [];
let offset = 0;
let duration = Infinity;
for (let i = 0; i < args.length; i++) {
  if (args[i] === "--offset") offset = Number(args[++i]);
  else if (args[i] === "--duration") duration = Number(args[++i]);
  else pos.push(args[i]);
}
const [src, out] = pos;
if (!src || !out || !Number.isFinite(offset) || !(duration > 0)) {
  console.error("usage: node embed-words.mjs <transcript.json> <words.js> [--offset seconds] [--duration seconds]");
  process.exit(2);
}

const raw = JSON.parse(readFileSync(src, "utf8"));
const list = Array.isArray(raw) ? raw : raw.words;
if (!Array.isArray(list)) {
  console.error("transcript.json must be an array of { text, start, end } (or { words: [...] })");
  process.exit(1);
}
const words = list
  .map((w) => ({ text: String(w.text ?? w.word ?? "").trim(), start: Number(w.start) - offset, end: Number(w.end) - offset }))
  .filter((w) => w.text && Number.isFinite(w.start) && Number.isFinite(w.end) && w.end > 0 && w.start < duration)
  .map((w) => ({ text: w.text, start: Math.max(0, +w.start.toFixed(3)), end: Math.min(duration, +w.end.toFixed(3)) }));

writeFileSync(out, `window.RL_WORDS = ${JSON.stringify(words)};\n`);
console.log(`${words.length} of ${list.length} words (offset ${offset}s) -> ${out}`);
