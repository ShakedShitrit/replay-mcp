# Effect recipes

What this toolkit can make, how each effect is built, and **how far each has been tested**. Status words:

- **Verified**: built from real recordings and checked on screen, as far as stated.
- **Same parts**: uses only parts that are verified in another recipe, but the recipe itself has not been built.
- **Idea**: plausible with these tools; nothing built. Offer it as an experiment and check the first result.

Recipes 1 and 5 have been through HyperFrames for real: `npx hyperframes check` passes and a render (1080p60) shows the words behind
the cars and the ball match cut. The rest were checked in Chrome with the real clips, or not built. Run `npx hyperframes check` and
snapshot the frames before rendering.

| # | Effect | Recordings | Layers (bottom to top) | Status |
|---|---|---|---|---|
| 1 | **Text behind the car** (lyrics, one or two words at a time, a font per word) | Normal + green pass, same camera | normal, words, cars matte, song | Verified end to end: recording, keying, alignment, `hyperframes check` passes, a real render has the words behind the cars with a different font per card and an audio track. Not run: transcription of a real song, audio sync against a real song |
| 2 | **Colour pop** (scene black and white, cars in colour) | Normal + green pass | normal in grayscale, cars matte in colour | Same parts as 1 |
| 3 | **New background behind the cars** (a gradient, a loop, a photo) | Green pass only | background, cars matte | Same parts as 1 |
| 4 | **Glow or outline on the cars only** | Green pass | normal, glowing copy of the matte, matte | Idea (CSS filter or drop-shadow on the matte layer) |
| 5 | **Ball match cut** between two clips | Any two clips (presets recommended) | per rl-montage | Verified: `hyperframes check` passes with no findings and a real 10.7 s render shows the ball at about the same screen position and size either side of the cut |
| 6 | **Label that follows a car or the ball** | Any clip | clip, label | Same parts (`RL.pin`); tracking math tested, not looked at in motion |
| 7 | **Slow motion on the touch** | One normal clip, or recorded at `speed` 0.5 | clip with a speed change at the touch | Idea in HyperFrames (playback-rate windows keyed on `RL.eventsOf(...)`); native slow motion via `speed` is verified |
| 8 | **Vertical (9:16) version following the car** | Any clip | crop of the clip that follows the car | Idea: pan a 9:16 window over the 16:9 clip using `RL.carAt`; the recording stays 16:9 |
| 9 | **Cinematic grade** (vignette, depth of field, filter) | Any | none, set before recording | Verified that the settings apply; the look is for the user to judge |

## Building from a recipe

1. Pick the camera first. Anything with a matte needs a `shot` preset, a held camera or a camera track.
2. Record with `record_clip ... matte:true` (recipes 1-4), or normal (5-9). Preview the framing before recording.
3. Key the green pass: `node scripts/make-matte.mjs <name>_green.mp4 <name>_matte.webm --preview <name>.mp4 check.png`.
4. Copy the matching template (`templates/text-behind/` for 1; for 2-4, change the layers in that composition: replace the
   words layer with a grayscale/colour-grade on the base video, a background video, or a glow on the matte).
5. Check, snapshot, show the user, then render.

## Sketches for the "same parts" recipes

**Colour pop (2).** In the composition, give the base video `filter: grayscale(1) contrast(1.1)` (apply it to a wrapper that has no
`data-start`, not to the timed video) and leave the matte unfiltered on top. Optionally pulse the grayscale to 0 on a touch.

**New background (3).** Skip the normal pass: record with `matte: true` anyway (it is one call) and use only the green pass and its
matte, or key an existing green recording. Put any `<video>`/image/gradient under the matte.

**Slow motion on the touch (7).** For a smooth result record the window at `speed: 0.5`. For a ramp inside one clip use
the touch times from the sidecar and set `data-playback-rate` windows (see `/hyperframes-core`, creator-editing-recipes).

**Vertical (8).** Compose at 1080x1920. Put the 16:9 clip in a wrapper scaled to fill the height, and move the wrapper's `x` each
frame so the car's `RL.carAt(...).x` stays in the middle; ease it so the pan does not jitter.

## When the example is something else

Take it apart with analyze-example-video.md, then ask: which layer is the new idea? Most effects are a recording choice
(camera, FX, slow motion), a layer between or above the recordings, or a timing source (song, touches, clock). If it needs
something these tools cannot do (a car model change mid-clip, for example), say so and give the nearest alternative.
