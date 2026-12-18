---
name: rl-effects
description: Design and build a video effect for Rocket League clips from a description or from an example video the user sends (for example song lyrics shown huge behind the car, one word per beat, a different font per word). Breaks the effect into layers and recordings, records them with the replay-mcp tools (including a green-screen pass for cars-only mattes), and builds the result in HyperFrames. Use when the user wants a specific look, trend or edit style, not just plain clips; use rl-montage for finding and recording plain moments.
---

# rl-effects

Turns "I want it to look like this" into a recipe that can be recorded and rendered. It builds on
**rl-montage** (finding moments, staging, recording, handing clips to HyperFrames) and the
**replay-mcp** tools. Read rl-montage's SKILL.md first if you have not used these tools in this session.

## The method

1. **Understand the effect.** From words: ask what it should look like, and what the viewer should feel.
   From an example video the user sends: take it apart first, see
   [references/analyze-example-video.md](references/analyze-example-video.md). You cannot watch video, but you can
   read frames and measure timing; say plainly what you could and could not tell.
2. **Write it down as layers and passes.** Every effect here is a stack: what is recorded (one pass or
   several, and what differs between them), what is drawn on top or underneath, and what drives the timing
   (a song, touches, the clock). Check it against [references/effect-recipes.md](references/effect-recipes.md); most
   trends are a known recipe with different settings.
3. **Say what you will do, and what you cannot.** Tell the user the plan in a few lines: the moment, the
   camera, the passes, the layers, the audio. Name anything that is not possible or not verified (see the
   status column in the recipes). Ask only what you cannot decide yourself: which moment, which song and where in it,
   the aspect ratio, a look reference.
4. **Record the passes** with replay-mcp (usually `record_clip` with `pov:"scorer"` and `matte: true`; the player's own view is the default
   look for most effects here, with a `shot` preset for some clips as variety). Use a camera that is the same on every pass: the player's view,
   a `shot` preset, a held camera or a camera track.
5. **Prepare the layers.** Key green-screen passes into transparent mattes
   ([references/two-pass-matte.md](references/two-pass-matte.md)); get word timings for text
   ([references/text-behind-car.md](references/text-behind-car.md)).
6. **Build and check in HyperFrames.** Start from `templates/`, snapshot the key frames, look at them, fix, and only
   then render with the user's approval. Follow `/hyperframes-core` for the composition rules.

## Rules

- **The user owns the song, the lyrics and the example.** Take the technique from an example video, never its footage,
  audio or text. Do not write song lyrics from memory: the user supplies the audio, and the timed words come from
  transcribing it (`npx hyperframes transcribe`, which downloads a speech model: ask first) or from lyrics the user pastes.
- **Layer order for text behind the car, always:** the normal clip at the bottom, the words above it, and the green-pass clip with the green keyed out on top of the words; the
  two clips timed to the frame (`measure-lag.mjs`). Do not cut the cars out of the matte, mask it or hide parts of it unless the user asks.
- **One camera for every pass.** A green-screen pass only lines up with the normal pass when the camera does the same
  thing in both. Presets, held cameras and camera tracks do. The Director camera cuts on its own and can differ between
  runs, so do not use it for a matte.
- **Hide the HUD** (the default in `record_clip`) on every pass.
- **Definition of done.** Never tell the user a render is finished until you have run `verify-render.mjs` and **looked at its contact sheets and at the moments the user mentioned**.
  Use `prepare-clip.mjs` for every clip pair (it measures, keys and checks); a clip it rejects is not used. A matte that looks fine in one preview can still have a ghostly ball
  when the two passes are not lined up, and a passing `hyperframes check` says nothing about the picture. If something looks wrong, read `references/troubleshooting.md` and run
  `node scripts/selftest.mjs` to see whether the scripts or the footage are at fault.
- **Check alignment before building.** `make-matte.mjs --preview` writes a frame with the normal pass, the green
  pass and the matte over red; look at it for ghosting before you do anything else.
- **Say what is verified.** The recipes list what has been tested end to end and what has not. Do not describe an
  untested recipe as working; offer it as an experiment and check the first result.
- **Never hard-code the user's name, paths or replays.** Same as rl-montage.
- **Ask before downloads.** Transcription models and any fonts outside HyperFrames' bundled set are downloads.

## What is in here

| Path | What it is |
|---|---|
| `references/analyze-example-video.md` | How to take an example video apart with ffmpeg: frames, cuts, timing, layer order, fonts, audio. |
| `references/effect-recipes.md` | The effects this toolkit can make, how each is built, and how far each has been tested. |
| `references/two-pass-matte.md` | The green-screen technique: recording, keying, alignment, what goes wrong. |
| `references/text-behind-car.md` | The lyrics-behind-the-car effect step by step, including timing and fonts. |
| `references/troubleshooting.md` | Symptom, cause, fix for everything that went wrong so far (recording, matte, montage). |
| `scripts/prepare-clip.mjs` | One command per recorded clip pair: measures both lags, keys the matte, checks it, prints the entry for `spec.json`. Start here. |
| `scripts/make-matte.mjs` | Keys a green-screen recording into a transparent WebM (additive keyer, colours from the normal clip, `--shift` for the pass lag), with a check image. |
| `scripts/measure-lag.mjs` | Measures, to the frame, how far the green pass is behind the normal pass; feed it to `make-matte.mjs --shift`. |
| `scripts/check-matte.mjs` | Checks a matte is the right clip and (with `--green --lag`) that its shape is lined up with the green pass. |
| `scripts/measure-sync.mjs` | How far a clip's video runs behind its telemetry (where the goal lands in the cut). |
| `scripts/verify-render.mjs` | Checks a finished render's timing per clip and writes contact sheets to look at. The last step before "done". |
| `scripts/selftest.mjs` | Builds synthetic clips and checks every script against the failures that cost debugging time. Run it first when something looks wrong. |
| `scripts/embed-words.mjs` | Turns a transcript into the words file the text template reads. |
| `scripts/build-text-montage.mjs` | Writes the composition for several clips, one lyric stream and a song with a fade-in, from a spec. |
| `templates/text-behind/` | HyperFrames composition and lyric-card builder for the text-behind effect. |
