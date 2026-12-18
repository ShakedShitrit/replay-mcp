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

```
node scripts/make-matte.mjs take1_green.mp4 take1_matte.webm --normal take1.mp4 --shift <lag from measure-lag.mjs> --preview take1.mp4 check.png 2.0
```

- Output: VP9 with alpha (`.webm`), the same size and frame rate as the recording. About a minute for a clip of 5-8 s at 1080p60.
- **Always pass `--normal <name>.mp4`.** It takes the colours from the normal pass and only the transparency from the green pass. In the
  green pass the cars pick up green light from the environment (a lime car measured 154 green against 112 in the normal pass), and
  removing it afterwards (`despill`, used without `--normal`) shifts paint colours: a lime-yellow car came out orange.
- **The game's green is not one fixed colour.** Measured: `#00FE00` on three maps, `#24DA24` on Park (night), `#11DE11` on Park, `#00FE20` on a goal-2 test clip. The script finds it itself (the most common colour of the frame) and prints `key colour #RRGGBB`; a hard-coded colour left the whole scene in the matte on two maps. Pass `--color RRGGBB` only if detection complains. `--similarity` and `--blend` widen or
  soften the edge; `--no-despill` keeps the green tint some edges pick up.
- **The keyer (`--keyer smart`, the default).** A plain colour key has two failure modes, both measured on real clips:
  1. **Glow washes.** A goal explosion lights the whole screen, which turns the green background into a lighter, tinted green that no key tolerance matches.
     A colour key then keeps huge patches of it as "object", and because `--normal` fills the matte with the normal pass's colours, those patches show **stadium scenery above the words**
     (47% of one frame; the words looked chopped, with only some letters visible). The smart key calls a pixel background when it is the key colour **plus added light**, i.e. no channel is
     darker than the key. Real objects are darker than the key in some channel, so they stay. It took that frame from 47% to 11% opaque.
  2. **Green-tinted objects.** `chromakey` compares only the hue, so a dark or green-tinted part of a ball or car (a green reflection) counts as background and becomes a hole: it dropped about 65% of
     such pixels, `colorkey` (whole colour, default inside the smart key) about 20% (mostly edge pixels). **Green cars are kept** (100% of a lime car's pixels, checked), which a "drop everything green" rule would not do.
  Near-white pixels (`--white 215`) count as objects, because a white rim or flash is white in both passes (without it the white parts of an explosion became holes), and small gaps inside objects are
  filled from the plain colour key (`--close 12`). Without `--normal` the script falls back to `colorkey`. A few small scenery fragments can remain at the very end of an explosion.
- **If a car is still partly keyed out,** check it in `check.png` and with `check-matte.mjs`; a car whose paint is almost exactly the screen's green is the hard case (tell the user: a different car paint is the fix).
- `check.png`: top row normal and green pass, bottom row the matte over red and the composite. Look for: a red or
  green fringe around the car (raise `--blend`, keep despill), parts of the scene left in the matte, and a doubled car in
  the composite (the passes are out of line).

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
