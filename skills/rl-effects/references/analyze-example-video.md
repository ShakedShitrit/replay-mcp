# Taking an example video apart

You cannot watch a video. You can read still frames, measure change over time, and read the audio. That is enough to
reconstruct most edits, as long as you look at the right frames and say what you could not tell.

Work in a scratch folder, never in the user's media folder. Needs `ffmpeg` and `ffprobe`.

## 1. Facts

```bash
ffprobe -v error -show_entries format=duration:stream=codec_type,codec_name,width,height,r_frame_rate -of default=nw=1 example.mp4
```
Duration, size and frame rate give the aspect ratio (vertical 9:16 is common for short-form), the pace and the budget. Note if there is audio.

## 2. See it

```bash
# one frame every 0.5 s, as a contact sheet of 5 columns (read the PNG)
ffmpeg -i example.mp4 -vf "fps=2,scale=384:-1,tile=5x6" -frames:v 1 sheet.png

# every cut (scene change), with its time
ffmpeg -i example.mp4 -vf "select='gt(scene,0.3)',showinfo" -f null - 2>&1 | grep -o "pts_time:[0-9.]*"

# a single frame at full size
ffmpeg -ss 3.2 -i example.mp4 -frames:v 1 frame.png
```
Read the contact sheet first for the overall look, then pull full-size frames where something happens. If the
video is long, sample it: the first 10 seconds usually show the whole recipe.

## 3. Measure the timing

- **Cuts and beats.** The scene-change list gives edit points. If the video has a song, compare cut times with the beat:
  evenly spaced cuts of 0.4-0.6 s are on the beat of a song at 100-150 BPM.
- **Text timing.** Pull frames just before and after each text change; the interval between changes is how long each
  word or card stays. Words that change every 0.3-0.6 s are being timed to the lyrics.
- **Motion.** `ffmpeg -vf "select='gte(scene,0.05)'"` lists frames with movement; long flat stretches are holds or freezes.
- **Audio.** If the user has the song, get word timings by transcribing it (see text-behind-car.md). Do not transcribe
  someone else's example just to copy its lyrics.

## 4. Work out the layers

For each moment you pulled, answer:

- What is the background plate: gameplay, a still, a colour, another clip?
- Is anything **between** the scene and the foreground? Text hidden by a car or ball means the car is a separate layer on top:
  that is the two-pass matte (two-pass-matte.md). Check frames where text and a car overlap and see which is in front.
- What is the camera: behind the car, a player's point of view, a fixed shot, a fast orbit? Is it the same for the whole clip?
- What is on screen besides the action: HUD (almost always hidden), nameplates, text, overlays, borders?
- Is there a colour treatment: a filter, black and white, a vignette, contrast, a tint? (Rocket League's Replay FX has some
  of these built in: `replay_fx filter`, `vignette`.)
- Is the speed constant, or slowed or frozen around a touch?

## 5. Text

- **Count the fonts.** Several different faces in one video means a font per card. Describe each (heavy sans, condensed, serif, mono,
  script), then map to the bundled set in `/hyperframes-creative` typography.md. Say that it is the nearest match, not the same font.
- **Size.** Is the text filling the width? Large text that changes size per word is fitted to the frame (lyric-cards.js does this).
- **Case, colour, stroke, shadow, position** (centred, thirds). A fixed position that does not follow the action is the simplest.

## 6. Report back

Give the user a short reconstruction, in their words, before building anything:

> "The clip is 9:16, 7 s, a player-view shot on one goal. Each lyric word or pair of words appears huge in a different
> bold font, about every 0.4 s on the beat, **behind the car** (the car stays in front). Slight vignette, no HUD. I would
> do that with two recordings (normal and green screen), the song, and HyperFrames. I cannot tell which camera setting it used."

Then list what you will ask for (the moment, the song and where to start it, the look) and what you are assuming. If a
part of the example cannot be done with these tools, say so and offer the closest thing.
