# Troubleshooting the rl-effects pipeline

Find the symptom, read the cause, apply the fix. Every row is something that really went wrong while building the lyrics montage and cost real debugging time.
**Before debugging anything, run `node scripts/selftest.mjs`** (about a minute, no game needed). If it fails, a script is broken; if it passes, the scripts are fine and the cause is in the footage or the spec.

## Recording

| Symptom | Cause | Fix |
|---|---|---|
| `record_clip` says "the recording shows a frozen picture" (on an old build the clip was simply the main menu) | OBS is not capturing the game: Rocket League is minimized or covered, or OBS's game-capture source is hooked to a previous game process | Restore the game window (not minimized, nothing over it). If it persists: in OBS open the game-capture source's Properties and press OK (or hide and show the source). Record again |
| `ReplayBridge is not reachable ... pipe not found` | The game is running without BakkesMod's ReplayBridge plugin (relaunched after BakkesMod, or the plugin was not loaded) | Start BakkesMod so it injects into the running game; in the F6 console `plugin load replaybridge` if needed |
| `connection to ReplayBridge lost: EOF`, `context deadline exceeded` | The game crashed or hung (BUG-0001, see docs/BUG-0001-rocket-league-crashes.md); crashes cluster at a replay reload, often the green pass's start | Relaunch the game and BakkesMod, record again. Relaunch every 10-15 clips; the normal pass is kept, only the green pass needs redoing |
| The goal is cut off: the clip ends before the goal, or the explosion is missing | The start sync fell back to the raw OBS timecode (a second behind the telemetry), so the cut is early | New builds sync by camera motion first. Run `measure-sync.mjs <clip> <telemetry>`; the cut is `mediaStart = anchor_t + lag - 4`. Record with `pre:5, post:3` |
| `resume sync failed ... aligned by camera motion instead` | Informational: the paused picture was not still enough to see playback resume | Nothing to do; `measure-sync.mjs` shows the residual (usually under 0.2 s) |

## Matte (keying)

| Symptom | Cause | Fix |
|---|---|---|
| The ball is pale and see-through, dark cars are hollow outlines | The matte's colours came from one moment and its shape from another: the green pass was not lined up with the normal pass (0.3 s apart was seen) | `measure-lag.mjs`, then `make-matte.mjs --normal ... --shift <lag>`, or just `prepare-clip.mjs`. `check-matte.mjs --green ... --lag ...` catches it |
| A big patch of stadium scenery sits over the words after a goal; words look chopped | A goal explosion lights the whole screen, turning the green into a lighter, tinted green; a hue or colour key keeps that glow as solid scenery-coloured patches | The default `--keyer additive` (key colour plus added light = background). Do not use `chromakey`/`colorkey` for explosion clips |
| Hard, blocky, square bites out of the letters next to an explosion | A "smart" key with hard thresholds and a morphological fill cut square holes (removed from the script) | Use the current `make-matte.mjs`; nothing may mask or fill the matte's shape |
| A green car (lime paint) is dark or missing | Despilling the green pass crushes green paint; a hue key drops it | Keep colours from the normal pass (`--normal`); the additive key keeps green cars (checked) |
| Flames are red-orange and the explosion glow is teal | The matte's colours came from the green pass (despilled) instead of the normal pass | Always pass `--normal` |
| The ball's bright highlight is see-through | Bright light grey-blue looks like "key plus light" | The additive key fills small gaps smoothly; if a clip still shows it, raise `--fill` (default 14) |
| Scenery speckles or a green edge around cars | Key tolerance too low, or the map's green is not the usual colour | `--color auto` (default) detects it; check `<name>_check.png` from `--preview` |
| The matte has the wrong tint | `--normal` not given | Pass `--normal <clip>.mp4` |

## Montage (words and timing)

| Symptom | Cause | Fix |
|---|---|---|
| The first lyric line is early or late | The transcriber could not place words (singing over instruments) and spread them evenly, about 0.49 s apart; or an ad-lib before the line became words | See "Ad-libs" and "Check the word times" in text-behind-car.md; place the first real word by the beat; `look.shift` nudges everything |
| Words flash by too fast to read | Fast passage | `lyric-cards.js` merges quick words into one card (`minShow`); the HyperFrames "line_unread" warnings for 3-word cards are expected at that pace |
| A word runs off the edge of the frame | The pop-in starts at 112% size | The fit is 86% of the width; keep it |
| The words are hidden behind scenery or an effect | By design the keyed clip is on top; an explosion wing legitimately covers words. Scenery covering them is the keying bug above | Check the matte at that time (`make-matte.mjs --preview`), run `selftest.mjs` |
| Cars/ball "invisible" in the final video | Almost always the pass-alignment bug (see Matte); in older versions also a step that hid or masked the matte during explosions (removed) | Re-key with `prepare-clip.mjs`, then `verify-render.mjs` and LOOK at the sheets |

## Before you say it is done

`node scripts/verify-render.mjs <render.mp4> <spec.json>` (timing of every clip in the finished video, plus two contact sheets), then **look at the sheets and at the moments the user mentioned** (goals, explosions, the first seconds). A single preview frame or a passing check is not proof that the video is right.
