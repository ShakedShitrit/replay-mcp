# Handing clips to HyperFrames

Read `/hyperframes` first (it routes to the right workflow) and `/hyperframes-core` for the composition
contract. A montage of several clips is a `general-video` composition; add music with `music-to-video` or
`media-use`. This file covers only what is specific to replay-mcp clips.

## What you have per clip

- `<name>.mp4`: 1920x1080 (or the configured size) at the recorder FPS (60 by default), game audio included, HUD hidden.
- `<name>.telemetry.json`: per-frame camera, ball and car positions with **screen coordinates**, plus touch and anchor events. Schema: [telemetry-schema.md](telemetry-schema.md).
- `<name>.meta.json`: how it was recorded (window, speed, sync method). Check `sync.method` is `resume_onset`.

## Set up a project

1. Start from `templates/hyperframes/` (copy `index.html` and `rl-telemetry.js` into the HyperFrames project; see its README).
2. Copy clips into the project's `clips/` folder. Keep their names plain.
3. Embed each sidecar: `node embed-telemetry.mjs <clip>.telemetry.json data/<name>.js <name>`. A composition must not fetch files at render time, so the data is loaded as a script, which also keeps renders deterministic.
4. Put the helpers on the page: the `data/*.js` files, then `rl-telemetry.js`, before your timeline script.

## Composition rules that matter for these clips

- A `<video>` carries its own `data-start`/`data-duration`; **never wrap it in another element that has `data-start`**. Animate an **untimed** wrapper (the `.stage` divs in the template) when you need to scale, move or fade a video.
- Never put `crossorigin` on `<video>`.
- Trim with `data-media-start` (seconds into the clip) and `data-duration`.
- Clip game audio: keep it on the `<video>` (`data-has-audio="true"`, no `muted`) or mute the video and use a separate `<audio id="...">` for music; every `<audio>` needs an `id`.
- Telemetry times are **clip seconds**. A video at composition time `S` with `data-media-start` `M` shows clip time `t = M + (now - S)` (times the playback rate if you change it).
- Register one paused GSAP timeline on `window.__timelines["<root data-composition-id>"]`.

**Prefer a preset or held camera for anything anchored on the ball.** Director-camera clips have `camera_cut` events; around them the telemetry is off for about 0.1 s. The helpers skip those moments (`RL.reliable`, `visibleBallTime`) and `ballMatchCut` refuses them, but a `shot` preset has no such gaps.

## Recipes (all in `rl-telemetry.js`)

`ballAt(clip, t)` returns `{x, y, r, ry, visible}` in video pixels. `carAt(clip, player, t)` is the same for a car.
`eventsOf(clip, "touch", player?)` and `anchorT(clip)` give event times. A clip with `speed` 0.5 still reports **clip** seconds.

**Ball match cut** (`RL.ballMatchCut`): the outgoing clip zooms into the ball; the incoming clip starts zoomed with its ball
at the same screen position and size, then settles. Choose cut times where both balls are central: `RL.visibleBallTime(clip, from, margin, maxRadius)` gives the first moment where the ball is inside the middle of the frame, not near a Director camera cut, and (with `maxRadius`) no bigger than the outgoing ball at full zoom. For the incoming clip use `RL.visibleBallTime("b", 0, 0.25, RL.ballAt("a", t).r * zoom)`. The outgoing shot carries the ball toward the incoming ball's side while it zooms, and `ballMatchCut` throws if no cut position keeps both frames covering the screen. Snap the incoming time to a video frame (`Math.round(t * fps) / fps`) before using it as `data-media-start`. Good cut points: just after a touch (the ball is the subject),
or the last second of a build-up that ends on the ball.

**Whip pan**: `RL.ballDirection(clip, t)` gives the ball's on-screen direction. Move the outgoing stage along that direction with a fast
`x`/`y` tween and motion blur (a `filter: blur()` tween on the wrapper), and start the next clip arriving from the opposite side.

**Mask wipe on the ball**: use `RL.ballAt` for the centre and radius of a circular `clip-path` on the incoming stage and grow it from the ball's position.

**Speed ramp on a touch**: use `eventsOf(clip, "touch")` for the touch time `t`, then set `data-playback-rate` windows around it (see
`/hyperframes-core` creator-editing-recipes for retiming). Record at `speed: 0.5` when you want real slow motion, and at 1 when you will ramp.

**Pinned callouts**: `RL.pin(tl, el, {clip, target: "<player>" | "ball", t0, t1, at, dx, dy})` follows a car or the ball. Build it on the stage that holds the video so it zooms with it.

**Team colours**: the `players` list has each player's team (0 blue, 1 orange). Use the team to colour labels and wipes.

**Beat sync**: if the user supplies music, use `music-to-video` for the beat grid and put cuts on beats; place each clip's anchor (`anchorT`) on a strong beat when possible.

## Before rendering

1. `npx hyperframes check` (lint, layout, contrast); fix errors first.
2. `npx hyperframes snapshot` at each cut and at the first and last frame of each clip, and look at them.
3. Preview, get the user's approval, then render.
