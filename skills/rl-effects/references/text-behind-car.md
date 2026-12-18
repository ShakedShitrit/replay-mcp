# Text behind the car (lyrics)

**The layering is always exactly this, bottom to top, all timed frame-exact to each other:**

1. the **normal clip** (no effects, the plain recording) as the background,
2. the **words**,
3. the **green-pass clip with the green keyed out** (the whole keyed clip: cars, ball, boost trails, explosions, everything that is not green) on top of the words.

Nothing is cut out of the keyed clip, nothing is masked and nothing is switched on and off by position. The two recordings must be the same game moment
at the same time: for every clip run `measure-lag.mjs`, key with `make-matte.mjs --normal <normal> --shift <lag>` and confirm with `check-matte.mjs` (see "Two passes must line up").

The effect: a song plays, the words appear one (or two) at a time in huge type, each in a different font, scaled to fill
the screen, and the cars and ball stay **in front** of the words. Usually shot from a player's point of view; a chase
camera works too.

## What you need from the user

- **The song** as an audio file they have the right to use, and **where in it** the clip starts (a time, or a lyric line).
- **The moment** (replay + clock time or goal) and roughly how long the clip should be. The clip must be as long as the part
  of the song you want, so plan the window: `pre + post` seconds, or record at `speed: 0.5` to double the length.
- **The words.** Either they paste the lyrics, or you transcribe the song (below). Never write lyrics yourself.
- Optional: text colour, aspect ratio (a vertical version is recipe 8 in effect-recipes.md), a font mood.

## Steps

1. **Plan the clip length.** Song segment length = clip duration. Resolve the moment (`moment_resolve`), set `pre`/`post`
   so they add up. **The default camera for this effect is the player's own view**: `record_clip ... pov:"scorer"` (or `"me"`,
   or a player name). Use a `shot` preset such as `ball_chase` for some clips to vary the montage, not as the default.
   Both are the same on the normal and the green pass (measured for `pov`: the same game frame lines up within 8 ms, camera position
   within 12 uu, field of view identical).
2. **Preview** (`preview_frame`) at the start, the shot and the end: the car should stay in the lower or middle part of the frame
   so the text has room above and around it.
3. **Record both passes:** `record_clip {..., pov:"scorer", matte:true, name:"take1"}` (or `shot:"ball_chase"` instead of `pov`) gives
   `take1.mp4` and `take1_green.mp4`.
4. **Prepare the clip** (measures, keys and checks in one go, about a minute):
   `node scripts/prepare-clip.mjs take1.mp4 take1_green.mp4 --out <project>/clips --name take1 --telemetry take1.telemetry.json`
   It measures the lag between the passes and between video and telemetry, keys the matte lined up with and coloured from the normal clip, checks it, and prints the clip entry for
   `spec.json`. If it fails it says why; do not use a clip it rejected. (By hand the same steps are `measure-lag.mjs`, `make-matte.mjs --normal ... --shift <lag>`,
   `check-matte.mjs`; see two-pass-matte.md.)
5. **Word timings.** Cut the song segment, then transcribe it **after asking the user** (it downloads a speech model, from
   75 MB up to 3 GB):
   ```bash
   npx hyperframes transcribe song.mp3 --model medium.en     # English music; --model small --language xx otherwise
   ```
   The result is `[{id, text, start, end}]` in song seconds. Singing transcribes worse than speech: show the user the
   words, and fix wrong ones by editing `text` in the JSON (keep the timings). If the user pasted the lyrics, replace
   the transcribed words with theirs in order, keeping the transcript's timings.
6. **Embed the words:** `node scripts/embed-words.mjs transcript.json words.js --offset <song seconds where the clip starts> --duration <clip duration>`.
7. **Build the composition** from `templates/text-behind/`: copy the files into a HyperFrames project, put `take1.mp4` at
   `clips/pair.mp4`, the matte at `clips/pair_matte.webm`, the song at `audio/song.mp3`, set every `data-duration` to the
   clip duration and the audio's `data-media-start` to the same offset as in step 6.
8. **Check and look:** `npx hyperframes check`, then snapshot at the start, at several words, and at a frame where a car
   overlaps the text. The car must be in front. Adjust `LOOK` (colour, `seed` for different font choices, `maxChars`).
9. Preview, get the user's approval, then render.

## Several goals in one montage

One lyric stream runs across all the clips, with the song underneath, so the montage is built from a spec rather than by hand:

1. Record each goal with `record_clip ... pov:"scorer", matte:true, name:"c1"` (then `c2`, ...; make a minority of them `shot:"ball_chase"` for
   variety) and run `prepare-clip.mjs` on each pair (it keys and checks the matte and prints the entry for `spec.json`). Both passes of one clip must use the same camera (`matte:true` does that). Presets other
   than `ball_chase` depend on exact replay time, which is only known for replays scanned in game; `pov` and `ball_chase` do not.
2. Write `spec.json` (see the header of `scripts/build-text-montage.mjs`): the clips in order with their durations, the song with
   `start` (the song second at the first frame; begin a little before the first lyric you want) and `fadeIn` / `fadeOut`
   seconds, and the look. The fade is a volume automation lane on the `<audio>`, so it works in preview and render.
3. Make the words relative to the same start: `node embed-words.mjs transcript.json words.js --offset <audio.start> --duration <total>`.
4. `node build-text-montage.mjs spec.json index.html`, copy `lyric-cards.js` next to it, then `npx hyperframes check`.
5. Render, then **`node scripts/verify-render.mjs <render.mp4> spec.json`** and look at the two contact sheets it writes and at the moments the user cares about (goals,
   explosions, the first seconds). That is the definition of done: a passing `check` is not proof that the video is right. If something looks wrong, `references/troubleshooting.md`
   lists the known causes and `node scripts/selftest.mjs` tells you whether the scripts are at fault.

Cuts between clips are hard cuts. If you want them on the beat, choose the clip durations so each cut falls on a word start
(`words.js` has the times).

## Keeping the text readable and in time

- **Where the text goes.** `build-text-montage.mjs` (`look.place: "auto"`, default) looks at each card's time span in the mattes and puts the
  card at the height (of six) where the cars, ball and effects cover it least; `"center"` keeps everything in the middle. It needs `words.js` and
  `lyric-cards.js` next to the spec. The goal-explosion effects are big and cover whatever is behind them; that part is the effect.
- **Nudging the words.** `look.shift` (seconds, default 0) moves every word later (positive) or earlier (negative). The render's audio is exactly in
  sync with the song (measured), and at the start the transcript's word times agree with the vocal onsets within a few milliseconds, but singing is
  not transcribed perfectly: if the words feel early or late, change `shift` by 0.1 or 0.2 and re-render. Wrong words are fixed in the words JSON.
- **Fast words join a card.** A card that would be on screen under `minShow` (0.45 s) takes the next quick words too (up to 3 words and `maxChars + 8`
  characters), revealed one by one, so fast passages show a short phrase instead of a flicker. On a 25 s excerpt of a fast song this took cards under
  0.4 s from 24 to 6. HyperFrames' craft check still warns about some three-word cards (it wants about a second); at the singer's pace that is not possible.
- **Ad-libs and gibberish before the line.** Singers often mumble or ad-lib just before a line, and the transcriber turns it into words that are then spread evenly in time, pushing the real line early. Drop those words, and place the first real word by the beat: the following words of a sung line tend to come at a steady spacing (the Jocelyn Flores opening is about 0.45 s apart), so choose the vocal onsets that give that rhythm, not simply the strongest onset (the strongest one was the end of the gibberish).
- **Check the word times before you build.** Whisper cannot place every word when singing is mixed with instruments, and then it spreads words
  **evenly** (a run of four or more words about 0.49 s apart is the sign). Those times are estimates and visibly miss the music. Plot the vocal-band
  energy (300-3400 Hz) against the word starts, and for such a stretch move each word to the nearest strong vocal onset within about 0.3 s, keeping the
  order (a small dynamic-programming snap; the first line of the Jocelyn Flores montage moved by 60-190 ms this way). Words elsewhere were already
  within a few milliseconds of the onsets and should be left alone.
- **Goal explosions.** In player view the goal explosion fills the screen for a moment. It is not green, so it is in the matte, in front of the words: that is
  the plain layering doing its job, and the words are partly hidden for that moment. If that is not wanted, `look.hideMatteAbove` (default 0 = off; 0.25 is
  a sensible value) switches the matte layer off while it covers more than that share of the frame, and then the cars and ball are behind the words too. Do not
  try to keep only the cars and the ball in front (masks from the telemetry were tried: the telemetry is only accurate to about 0.1-0.2 s, so fast balls and cars were cut away).
  The generator also computes `mediaStart` for you from the telemetry (`anchor_t + lag - lead`, `lag` per clip, `lead` default 4); give `mediaStart` yourself for any other cut.
- **Two passes must line up, or the cars and ball look ghostly.** Each pass has its own start sync and the green pass can end up a fraction of a second
  from the normal pass (0.3 s was seen, and one frame on another clip). `make-matte.mjs --normal` takes the matte's **colours from the normal pass and its shape from the
  green pass**, so when they are not lined up the colours come from one moment and the shape from another: the ball turns pale and transparent and dark cars become
  see-through outlines. That was the "invisible ball and car" in v2-v5 of the Jocelyn Flores montage; it hit clip 1 (0.3 s) worst. Every clip pair, in this order:
  1. `node scripts/measure-lag.mjs <name>.mp4 <name>_green.mp4` (compares the non-green pixels of the green pass with the normal pass, exact to a frame) gives the lag;
  2. `node scripts/make-matte.mjs <name>_green.mp4 <name>_matte.webm --normal <name>.mp4 --shift <lag>` keys it already lined up with the normal clip, so the spec needs no `matteShift`
     (`matteShift` in the spec is only for a matte keyed without `--shift`);
  3. `node scripts/check-matte.mjs <name>.mp4 <name>_matte.webm --start <mediaStart>` must print `ok` with a typical offset of 0 or 1 frames (2 or more fails: the matte is early or late; a wrong clip fails too).
  4. After rendering, look at real frames of the **render** next to the plain clip (ball and cars present and solid) before you say it is done.
- **Show the goal (the default, not a rule).** Record each goal with `pre:5, post:3` and trim to `mediaStart = anchor_t + lag - 4`, `duration 5`: the goal lands 4 s in with a second of
  the explosion after it. `record_clip` now corrects its start sync with the camera's motion when the resume sync fails; before that, such clips
  were about a second behind the telemetry and were cut a second before the goal.

## How the words are laid out (`lyric-cards.js`)

- **Grouping.** Neighbouring words share a card when there are at most two, together at most 14 characters, no pause longer than
  0.4 s between them and no sentence punctuation in between. Long words get a card to themselves. A card stays up until the next
  one starts, so the screen is not empty mid-line, but not through a long instrumental gap.
- **Fonts.** One font per card from a pool of heavy bundled display faces (League Gothic, Archivo Black, Playfair Display, Oswald, Montserrat,
  Poppins, Outfit), never the same one twice in a row. The light faces (Space Mono, JetBrains Mono, EB Garamond) are not in the pool: huge, white
  and over bright scenery they were unreadable. Every card also gets a dark halo behind the letters. A `seed` makes the choice
  repeatable; change it for a different set. Bundled fonts render offline with no setup; using other fonts needs local font files.
- **Size.** Each card is measured in the page and scaled so the text is 86% of the frame width (the pop-in starts at 112%, so 92% ran off the edge), up to 80% of its height.
  Short words come out enormous, long ones smaller.
- **One word at a time.** A card with two words shows the second word when it is sung (`reveal: "word"`, the default), not together with the first; the whole line is laid out from the start, so the first word sits where it will end up. `reveal: "card"` shows both at once.
- **Motion.** `cut` (hard on/off) or `pop` (a quick scale-in). Anything fancier (a shake on the beat, a colour flash) is a
  GSAP tween on the card elements; keep it seekable (no clocks, no random) and follow `/hyperframes-animation`.

## Pitfalls

- **On Windows, run `npx hyperframes transcribe` from PowerShell or cmd, not Git Bash.** HyperFrames compiles whisper.cpp on first use with the MinGW compiler on your PATH, and under Git Bash the program loads Git's own older MinGW runtime DLLs first and dies with exit code `3221225785` (`0xC0000139`, "entry point not found") and no other message. The model download is fine; just rerun it from PowerShell.
- `hyperframes check` reports layout notes like "text sits partly behind a transparent video's matte". That is the effect working; read them as information. Its craft check does warn if the last line is on screen under about 2 s: let the final card hold (extend the last word's `end` in `words.js`).
- Text over a bright field can disappear: use a stroke or a drop shadow on the cards, or a darker base layer (`filter: brightness(.7)` on a wrapper of the base video).
- If a car crosses where text appears, that is the point of the effect. If the matte shows scenery, widen the key (`--similarity`).
- Forgetting the same camera on both passes gives a ghost car in the composite. Re-record both.
- The words do not follow the audio if `--offset` and the audio's `data-media-start` disagree.
- The song file's rights are the user's concern; do not ship someone else's track in a repo or share it without them.
