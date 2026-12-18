# The two-pass matte (cars and ball without the stadium)

Rocket League's Replay FX has a **green screen** setting: it replaces everything except the cars, ball and
their effects with one flat colour. Record the same moment twice, once normally and once with the green
screen on, and you have the scene plus a cars-only layer you can key. Put anything between the two and it appears
to be inside the scene, behind the cars.

## Record

```
record_clip {replay, goal | clock | start_frame/end_frame, shot:"ball_chase", name:"take1", matte:true}
```

- `matte: true` records the normal pass as `take1.mp4`, then the green pass as `take1_green.mp4` with the same
  window, speed and camera, and puts the green screen setting back as it was. A `name` is required.
- Camera: the player's own view (`pov:"scorer"`, `"me"` or a name), a `shot` preset, a held camera (`camera set`) or a camera track.
  All of them show the same picture on both passes. Measured for `pov`: same game frame within 8 ms, camera position within 12 uu (median 2), rotation
  within 0.4 degrees, identical field of view. Do **not** use the Director camera: it picks its own shots.
- The HUD is hidden on both passes (the default). Cosmetics, map and other Replay FX apply to both, so set them before.
- To record the passes by hand instead: `replay_fx set green_screen:Green`, record, `replay_fx set green_screen:None`.
  The plugin opens the F-menu itself when it needs to, and re-applies the setting after the replay reloads.

## Key

**The easy way, and the way to use:** `node scripts/prepare-clip.mjs take1.mp4 take1_green.mp4 --out <project>/clips --name take1 --telemetry take1.telemetry.json`
measures both lags, keys the matte, checks it and prints the entry for `spec.json` (about a minute; it refuses a clip whose check fails).

The same steps by hand:

```
node scripts/measure-lag.mjs take1.mp4 take1_green.mp4          # prints the lag of the green pass in seconds
node scripts/make-matte.mjs take1_green.mp4 take1_matte.webm --normal take1.mp4 --shift <lag> --preview take1.mp4 check.png 2.0
node scripts/check-matte.mjs take1.mp4 take1_matte.webm --green take1_green.mp4 --lag <lag>
```

- Output: VP9 with alpha (`.webm`), the same size and frame rate as the recording. About a minute for a clip of 5-8 s at 1080p60.
- **Always pass `--normal <name>.mp4`.** It takes the colours from the normal pass and only the transparency from the green pass. In the
  green pass the cars pick up green light from the environment (a lime car measured 154 green against 112 in the normal pass), and
  removing it afterwards (`despill`, used without `--normal`) shifts paint colours: a lime-yellow car came out orange.
- **The game's green is not one fixed colour.** Measured: `#00FE00` on three maps, `#24DA24` on Park (night), `#11DE11` on Park, `#00FE20` on a goal-2 test clip. The script finds it itself (the most common colour of the frame) and prints `key colour #RRGGBB`; a hard-coded colour left the whole scene in the matte on two maps. Pass `--color RRGGBB` only if detection complains. `--similarity` and `--blend` widen or
  soften the edge; `--no-despill` keeps the green tint some edges pick up.
- **The keyer (`--keyer additive`, the default with `--normal`).** The transparency is computed from the green pass's own pixels, per pixel and softly; there is no mask shape, no morphology and
  no filling of squares. Two earlier versions were tried and failed, both measured on real frames:
  1. A plain hue or colour key (`chromakey`/`colorkey`). A goal explosion lights the whole screen, which turns the green background into a lighter, tinted green that no key tolerance matches, so the
     glow is kept as **solid patches of stadium scenery above the words** (47% of one frame; the words looked chopped). `chromakey` also drops dark or green-tinted parts of cars and balls (about 65% of them).
  2. A "smart" key with hard thresholds and a morphological fill. It removed the glow but cut **hard, blocky bites out of the words** next to explosions (square holes from the fill and from the
     thresholds). It was removed from the script.
  The additive key calls a pixel background when it is the key colour **plus added light**, i.e. no colour channel is darker than the key (with a small margin and a steep soft ramp). Real objects are darker than the key in some channel, so they stay, **including green cars**; near-white pixels and yellow/orange
  flames (bright in both passes) are kept too; the glow wash becomes see-through. Small see-through gaps inside an object (a bright highlight on the ball) are filled with a smooth blur
  limited to pixels the plain chroma key also calls non-background, so nothing grows into empty space.
- **Colours come from the normal pass (`--normal`).** The green pass is lit with a little green: a lime car goes dark, flames turn red-orange and the purple glow turns teal once despilled (measured), so the matte takes each pixel's colour from the normal clip at the same frame. This changes colours only, never shapes, which is why `--shift` (the lag from `measure-lag.mjs`) is required.
- **If a car is still partly keyed out,** check it in `check.png` and with `check-matte.mjs`; a car whose paint is almost exactly the screen's green is the hard case (tell the user: a different car paint is the fix).
- `check.png`: top row normal and green pass, bottom row the matte over red and the composite. Look for: a red or
  green fringe around the car, parts of the scene left in the matte, and a doubled car in
  the composite (the passes are out of line).
- **Verify, do not assume.** `check-matte.mjs` with `--green` and `--lag` fails when the matte's shape is not the green pass's shape at the measured lag (a matte keyed without `--shift`), and without
  them it fails on a matte of the wrong clip. `node scripts/selftest.mjs` runs the whole key on synthetic clips and fails if any behaviour above regresses.

## Layer

Bottom to top: normal pass, your graphics, matte. In HyperFrames the matte is a `<video src="...webm">` above the graphics;
its transparency is preserved. Both videos get the same `data-start` and `data-duration`.

## What to expect

- **Alignment.** The two passes are synced to the replay separately (about ±8 ms each), so a fast-moving subject can
  differ by a few pixels. With a camera that follows the action the cars barely move on screen, and it holds; it was
  exact at 1.5 s and 3.5 s of a test clip. If the composite shows a ghost, re-record or reduce the camera speed.
- **The ball is slightly different.** Glass-style balls pick up green in the green pass; despill hides most of it. The matte
  version of the ball is what shows on top, so it can look a little cooler than the normal pass.
- **Effects drawn with the cars are in the matte too:** boost flames and exhaust smoke came through in the test clip. Nameplates are hidden with the HUD.
- **Transparency.** Glass and flames are semi-transparent in the matte, so text behind them shows through a little. That is usually the look you want.
- **Slow motion** is recorded natively (`speed`), and both passes use the same speed.

## Other uses of the same two clips

See effect-recipes.md: a colour pop (scene in black and white, cars in colour), a new background behind the cars, a
glow or outline on the cars only, text and shapes behind the cars.
