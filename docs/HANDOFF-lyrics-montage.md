# Handoff: lyrics-behind-the-cars montage (in progress)

Written 2026-12-10 when the budget ran short. Read this and `docs/BUG-0001-rocket-league-crashes.md`, then continue. No question to the user is
pending; every decision below was made by them or follows from what they said.

## What the user asked

Combine several of their goals from different replays (replays with **hyped titles**: they picked that reading of "robastic names") into one
montage with the text-behind-the-cars effect, using
the user's own copy of the song ("Jocelyn Flores" mp3) as the music. The lyrics they want start at **0:43**; start the music
a little before with a volume fade-in from 0 to 100%. Answers they gave: about **25 s** total (5 goals of ~5 s), transcribe with **medium.en**.
Skill: `rl-effects` (recipe in `skills/rl-effects/references/text-behind-car.md`, "Several goals in one montage").

## Decisions already made

- Chase camera preset `ball_chase` for every clip (the only preset that is safe for replays not scanned in game).
- Clips, in montage order (replay file names are in `%USERPROFILE%\OneDrive\Documents\My Games\Rocket League\TAGame\Demos`, full 32-hex names):

| # | Title | Replay | Goal (scored by the user) | Status |
|---|---|---|---|---|
| 1 | flicks | `759DCB7011F1C02A6144F6805A80F8CE` | 4 | **recorded**, both passes: `c1_flicks.mp4`, `c1_flicks_green.mp4`, 6.62 s, `anchor_t` 5.36 |
| 2 | peak passes | `DD528B774391F538FEC7C3B32BFB5B18` | 3 | **recorded**, both passes: `c2_passes*.mp4`, 5.12 s, `anchor_t` 4.08 |
| 3 | cinema | `3CDFF124403383DA6F397F92969DC790` | 4 | **recorded** (both passes, re-done 2026-12-17), 5.09 s, `anchor_t` 4.06 |
| 4 | wtf wall skimmer | `3F8B359A49981745EBEA52A4C3A7DEC0` | 3 | **recorded**, 5.14 s, `anchor_t` 4.10 |
| 5 | clutch | `CFB191D811F1D7BC82D1169ED443298E` | 6 | **recorded**, 6.85 s, `anchor_t` 5.58 |

  Clips are under `<videos folder>\rl-montage\clips\<replay file name>\`. Record with:
  `replay_open {replay, time: 70}` first (the running MCP server predates the fix that opens the replay for you), then
  `record_clip {replay, goal, pre:4, post:1, shot:"ball_chase", matte:true, name:"cN_xxx"}`. Windows come out about 5-6.6 s long because
  unscanned replays do not map frames to seconds at 30 fps; that is expected.
- Each clip is trimmed to the **5.0 s around its goal** in the composition: `mediaStart = anchor_t - 4`, `duration = 5.0` (c1: 1.36, c2: 0.08).
  Both passes of a clip use the same trim. Checked for c1: the same game frame sits at the same clip time in both passes within 8 ms.
  `resume sync failed` warnings are harmless for this effect (they only affect telemetry-vs-video timing).
- Song: start at song second **39.8**, fade-in **2.0 s**, fade-out 1.0 s, total **25.0 s** (song 39.8-64.8). That puts all four cuts (at 5, 10, 15, 20 s)
  within 0.1 s of a word start. First lyric word shown: "wanna" (song 42.41, montage 2.61 s); earlier words are dropped.
- Words: `audio/transcript.json` (Whisper medium.en, 300 tokens, 64 were `♪`/punctuation), cleaned to `audio/words_clean.json`, from the 0:43 line to
  `audio/words_from_043.json` (183 words); **`words.js` already built** (`embed-words.mjs --offset 39.8 --duration 25` -> 92 words in the window).
  The transcription of sung vocals can have wrong words: show the user a render and let them correct words (edit `audio/words_from_043.json`,
  keep the timings, rerun `embed-words.mjs`).

## The project

`<videos folder>\rl-montage\projects\jocelyn-lyrics` (HyperFrames project): `audio/song.mp3`, `audio/transcript.json`,
`audio/words_clean.json`, `audio/words_from_043.json`, `words.js`, `lyric-cards.js`. `index.html` there is still the empty scaffold: it will be
replaced by the generator. Copy or key the clips into `clips/` (names like `c1.mp4`, `c1_matte.webm`).

## Remaining steps

1. Resolve or work around the crashes (BUG-0001). Relaunch Rocket League as needed (the user does that); the plugin loads itself.
2. Record clip 3's green pass (or all of clip 3), clips 4 and 5 (see table).
3. Key each clip (about 1 min each):
   `node ~/.claude/skills/rl-effects/scripts/make-matte.mjs <name>_green.mp4 <name>_matte.webm --normal <name>.mp4 --preview <name>.mp4 <name>_check.png 2`
   and **look at each `_check.png`** (green or lime cars can be partly keyed out; see `two-pass-matte.md`). c1 and c2 are not keyed yet.
4. Copy the clips and mattes into the project's `clips/`, write `spec.json` (shape in the header of
   `skills/rl-effects/scripts/build-text-montage.mjs`) with five clips of `duration: 5`, the trims above, `audio: {src: "audio/song.mp3", start: 39.8,
   fadeIn: 2, fadeOut: 1}`, then `node build-text-montage.mjs spec.json index.html`.
5. `npx hyperframes check` (run from the project folder, from **PowerShell** if you ever transcribe again), `npx hyperframes snapshot` at the cuts, look at the frames,
   then render only after the user approves: `npx hyperframes render --output renders/jocelyn_montage.mp4 --fps 60 --quality draft` first, `looks` after approval.
   (Tested earlier: render of a 5 s text-behind project took 1m28s.)
6. Tell the user: the words come from automatic transcription and may need correcting; the song is theirs; where the render is.

## Facts worth remembering

- The MCP server in the user's Claude Code session is the build from before the `record_clip` open-the-replay fix; a restart picks up
  `bin\replay-mcp.exe` (already rebuilt). To rebuild while it runs, rename the exe first (see memory `dev-workflow-gotchas`).
- Transcription model medium.en is now cached in `~/.cache/hyperframes/whisper`; no new download is needed.
- Everything committed up to `403f617` plus this handoff; the generator `build-text-montage.mjs` and the Git Bash/PowerShell note are in the repo.

## Update 2026-12-17

- All five clips are recorded and keyed; mattes and copies of the normal clips are in the project's `clips/` folder (`c1.mp4`, `c1_matte.webm`, ... `c5`), with `cN_check.png` alignment images.
- **Found while keying: the game's green screen is not one colour** (`#00FE00` on three maps, `#22D922` on Park night, `#10DE10` on Park). `make-matte.mjs` now detects it (`--color auto`, the default); the two clips keyed with a fixed colour had the whole scene in the matte and were re-keyed.
- `spec.json` written in the project (five 5.0 s clips trimmed around each goal, song from 39.8 s, fade-in 2 s, fade-out 1 s); `index.html` generated; `npx hyperframes check` passes (0 errors; 19 editorial warnings that some word cards are on screen under 0.4 s, expected for this fast song).
- Draft render: `renders/jocelyn_draft.mp4` (60 fps, `--quality draft`). Remaining: look at it, show the user, get approval and word corrections, then render with `--quality looks`.
- **Done 2026-12-17:** full-quality render `renders/jocelyn_montage.mp4` (1080p60, 25 s, `--quality looks`) next to the draft. Checked on frames: text behind the cars and ball on all five clips, a different font per card, first 2.6 s without text, audio fades in (measured about -9 dB, -3 dB, 0 dB over the first seconds against the unfaded song) and out in the last second.
- Open: the words come from automatic transcription of sung vocals; the user should read the render and correct any wrong words (edit `audio/words_from_043.json`, keep the timings, rerun `embed-words.mjs --offset 39.8 --duration 25`, regenerate nothing else, re-render). Several cards are on screen under 0.4 s (HyperFrames craft warnings); intended for this song's pace.
- Crash test: 9 plugin reloads in the clip run and none crashed (see BUG-0001 work log); BUG-0001 stays open until 20+ reloads.

## Update 2026-12-17 (v2: player POV, one word at a time)

User feedback on v1: some lyrics did not match the time, and wanted player point of view as the default with some clips not in POV.
- **Timing:** the render's audio is exactly in sync with the song (0 ms lag, measured). The likely cause was the cards: a two-word card showed *both* words at the first word's start, so the second appeared early. `lyric-cards.js` now reveals each word at its own start (`reveal: "word"`, default). Whisper's word times for singing can still be off; an audio-onset check could not verify them (a mixed song has onsets everywhere), so if lines are still off, ask the user which, or try `whisper-cli --dtw medium.en` for better token times.
- **POV:** new `record_clip pov:"scorer"|"me"|<name>` (camera focus applied after the seek, camera mode restored). Measured: same game frame within 8 ms in both passes, camera position within 12 uu (median 2), identical FOV. Clips 1, 2 and 4 re-recorded in POV (`p1`, `p2`, `p4`); clips 3 and 5 stay on the chase camera. `spec.json` updated.
- **"BALL CAM" label:** player view shows the label of the user's `replayballcam` BakkesMod plugin, which the clean HUD does not hide and which was in both passes. `record_clip` now switches the plugin's cvar `indicator_enabled` to 0 while recording and restores it (`clip.Request.MuteCvars`); verified gone, and the setting is back at 1 afterwards.
- Crash test: 27 plugin reloads in this run without a crash (BUG-0001 work log).

## Update 2026-12-17 (v3 in progress: user feedback on v2)

User on v2: green screen and lyrics "don't work good", text barely visible on some clips, music not perfectly aligned with the lyrics at the beginning, most clips cut off before the goal.
- **Cut before the goal: found and fixed.** Measured by correlating the sidecar's camera motion with the video's frame-to-frame change: clips whose start sync fell back to the raw OBS timecode (p1, p2, p4) show events about 1.0-1.15 s later than the sidecar says; clips with `resume_onset` sync (c3, c5) are within 0.12 s. The recordings ended 1 s after the sidecar's goal, i.e. at the real goal. New: `cameraSync` in `internal/clip/sync.go` (unit-tested) runs when the resume sync fails. **p1, p2, p4 must be re-recorded** with `pre:5, post:3`, then trimmed with `mediaStart = anchor_t - 4`, `duration 5`. c3 and c5 are fine.
- **Readability:** light fonts removed from the pool, a dark halo on all text, per-card automatic height chosen from the mattes (`look.place: "auto"`); all in the skill. The generator ran once on the old clips (18 s).
- **Lyric timing:** the render's audio is 0 ms off; the first 8 words are within 5 ms (median) of vocal-band onsets. Added `look.shift` (seconds) to nudge all words. Needs one concrete example from the user (time in the video, which word, early or late) before changing anything else.
- **Blocked on the user:** the game was relaunched at 20:01 without BakkesMod running, so the ReplayBridge pipe does not exist. The user must start BakkesMod (it injects into the running game) before the three clips can be re-recorded.
- **2026-12-17 later, analysis done while the user was out:** (1) the first lyric line was *estimated* by Whisper (7 words exactly 0.49 s apart, 40.9-43.9 s; the only such stretch in the window) and missed the vocal onsets by 100-220 ms; `audio/words_from_043_snapped.json` has the snapped times (wanna 42.22, put 42.85, 10 43.30, shots 44.02, in 44.49, my 44.67, brain 45.00) and `words.js` was rebuilt from it. (2) The cars/ball cover only 9% of the text band on average (placement lowers it to 4%), so occlusion by the matte was not the main readability problem: contrast (light fonts, now removed; halo added) and cards flashing by (24 of 50 under 0.4 s; now 6 of 39 with `minShow`) were. (3) The explosion effects still hide text at the goal (e.g. 24.8 s). All of this is in the skill and the project's `index.html`/`words.js` are regenerated; **nothing has been rendered yet with these changes** because clips 1, 2, 4 still need re-recording.
- **2026-12-18:** user told us what "green screen doesn't work" meant: at the BRAIN card (5 s) of v2 the words showed only through "holes". Cause found on the new frames: the goal explosion (not green, so part of the matte above the text) fills the screen. Fixed in the generator (matte switched off while it covers >25% of the frame). Also found a 0.3 s lag between the normal and green pass of q1 (green fell back to the OBS timecode); `measure-lag.mjs` + `matteShift`. Clips `q1,q2,q4` re-recorded (offsets to the telemetry +0.12/+0.03/+0.20 s), keyed, `spec.json` updated (mediaStart = anchor_t + lag - 4), v3 draft rendered, text fit lowered to 86%. Crash #4 happened during the first attempt at q2 (see BUG-0001). Full-quality render `renders/jocelyn_montage_v3.mp4`.
- After re-recording: key (`make-matte.mjs ... --normal`), update `spec.json` (new names, `mediaStart = anchor_t - 4`), `node build-text-montage.mjs spec.json index.html`, `npx hyperframes check`, render `--quality looks`.
- **2026-12-18 later (v4):** user: first lyric line still off because of ad-lib gibberish before "wanna put 10 shots in my brain"; goal alignment good (made the documented default, other options kept); cars/balls sometimes invisible. Findings: the matte itself keeps cars and ball (checked against telemetry; only missing at the goal when the ball bursts); the invisibility came from v3's "switch the whole matte off during explosions", which let the text cover them. Now the matte is masked to circles around ball and cars (screen positions from telemetry) during those moments. First line re-timed by beat spacing (wanna 42.56, put 43.01, 10 43.56, shots 44.02, in 44.49, my 44.67, brain 45.00); the earlier snap had put "wanna" on the end of the gibberish (42.22). Generator now takes `telemetry`/`lag`/`lead` per clip and computes `mediaStart`. Render: `renders/jocelyn_montage_v4.mp4`.
- **2026-12-18 v5:** user rejected the v4 approach: the layering must simply be normal clip (bottom), words, whole keyed green-pass clip on top, frame-exact. Removed the telemetry masks and made hiding the matte opt-in (`look.hideMatteAbove`, default 0). Verified the pass alignment to the frame with the new `measure-lag.mjs` (compares the non-green pixels of the green pass with the normal pass): q1 +0.300 s, q2 0, c3 0, q4 -0.017 s (now applied), c5 0. Render `renders/jocelyn_montage_v5.mp4`. Lesson: the masks were timed from telemetry (0.1-0.2 s accuracy) and cut fast balls/cars away.
- **2026-12-18 v6 (root cause of the "invisible ball and car"):** `make-matte.mjs --normal` took the matte's colours from the normal pass and its shape from the green pass, assuming they were frame-aligned. Clip q1's passes were 0.3 s apart (q4: 1 frame), so colours and shape came from different moments: pale transparent ball, see-through black cars. Fixed with `make-matte.mjs --shift <lag>` (aligns the green pass before keying; the spec then has no `matteShift`), new `check-matte.mjs` (matte colours must equal the normal clip's; all five clips ok) and `measure-lag.mjs`. q1 and q4 re-keyed. v6 render `renders/jocelyn_montage_v6.mp4`, checked by comparing real render frames with the plain clips in the first 10 s (ball and cars solid at 3.3 s, 3.9 s, 6.3 s, 8.1 s). Lesson: verify the finished video against the plain clips before reporting done.
- **2026-12-18 v7 (what was left after v6):** the ball/car interiors were already solid; the minor remaining defect was **glow washes**: during goal explosions the green screen turns lighter/tinted, the colour key kept it as object and `--normal` filled it with stadium scenery, which sat above the words and chopped them (clip 2 at 9.7 s: 47% of the frame). New default `make-matte.mjs --keyer smart` (background = key plus added light; near-white counts as object; small gaps filled; green cars checked and kept). All five clips re-keyed, all pass `check-matte.mjs`; v7 rendered (`renders/jocelyn_montage_v7.mp4`) and compared with v6 on the explosion frames (the "GOAL" scenery patch no longer cuts "PUT YOUR" at 9.7 s). Text heights changed slightly because placement is computed from the mattes. Known leftovers: small scenery fragments at the very end of explosions (c3 4.8 s, c5 4.8 s), and the wing's white parts can show a letter through a hole (14.3 s).
- **2026-12-18 v10 (user: "it is a masking problem, there shouldn't be any masking, only keying"):** screenshots `renders/tf is this debugging*.PNG` showed hard, blocky bites out of letters next to goal explosions ("help" at 14.6-14.8 s). Cause: my "smart" key (hard thresholds + morphological fill) created square holes, and before that the plain colour key kept the explosion's glow wash as solid scenery patches over the words. Findings: compression of the matte file is not the cause (stored alpha equals the key's alpha, mean error 0.13). Plain keying of the green pass alone has wrong colours (lime car dark, flames red-orange, glow teal), so colours come from the normal pass (aligned with `--shift`). Final: `--keyer additive` (key colour plus added light = background; per pixel, soft; no mask shape, no morphology), smart keyer removed. All five clips re-keyed, aligned (check-matte offsets 0/-1 frames), v10 rendered (`renders/jocelyn_montage_v10.mp4`) and compared with v7 on the screenshot frames: "help" whole, AMED/PUT YOUR/FUCKING clean, balls/cars/lime car solid. check-matte.mjs now checks alignment (brightness correlation over solid pixels at +-6 frames), not colours. Known leftover: a small scenery fragment under the wing in clip 2 at 4.3 s.

## Update 2026-12-18 (final: hardening so nobody debugs this again)

The montage is finished (v10, approved by the user). What was built so the same problems cannot return:
- `skills/rl-effects/scripts/prepare-clip.mjs` (one command per clip pair), `measure-lag.mjs` / `measure-sync.mjs`, `make-matte.mjs --keyer additive`, `check-matte.mjs` (right clip; shape lined up with the green pass), `verify-render.mjs` (per-clip timing of a finished render plus contact sheets), `selftest.mjs` (17 checks on synthetic clips, one for each bug that cost debugging time), `references/troubleshooting.md` (symptom, cause, fix).
- `record_clip` fails with a clear message on a frozen recording (game minimized or OBS not capturing); it used to report success on a clip of the main menu. Unit-tested and checked against 23 real recordings (none flagged).
- Rules for the next person: the layering is normal clip, words, keyed green clip on top, with no masking or hiding; a render is done only after `verify-render.mjs` has run and its sheets have been looked at.
