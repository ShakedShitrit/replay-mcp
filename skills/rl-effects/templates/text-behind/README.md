# text-behind template

| File | What it is |
|---|---|
| `index.html` | The composition: normal clip, words, cars matte, song. Edit the `LOOK` block and the timing attributes. |
| `lyric-cards.js` | `window.RLFX`: `groupWords`, `fontCards`, `fitSize`, `build`, `animate`. |

You also need, in the HyperFrames project: `clips/pair.mp4`, `clips/pair_matte.webm`, `audio/song.mp3`, and `words.js`
(made with `scripts/embed-words.mjs`). The full steps are in `references/text-behind-car.md`.

The words are built after `document.fonts.ready`, because they are measured in the page. The bundled fonts need no
`@font-face`; any other font does (and HyperFrames' lint will say so).

Layer order (do not change it): the normal clip at the bottom (z-index 1), the words (2), the keyed green-pass clip on top (3). The two clips must be timed to the frame; see measure-lag.mjs.
