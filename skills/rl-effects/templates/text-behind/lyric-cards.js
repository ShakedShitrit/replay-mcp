// Turns timed words (a transcript or the lyrics with timings) into big on-screen text cards:
// one or two words per card, a different font per card, each scaled to fill the frame.
//
//   const cards = RLFX.fontCards(RLFX.groupWords(words, { maxChars: 14 }), { seed: 3 });
//   const els = RLFX.build(document.getElementById("lyrics"), cards, { width: 1920, height: 1080 });
//   RLFX.animate(tl, cards, els);            // each card on at its start, off at its end
//
// words: [{ text, start, end }] in composition seconds (the song's time, offset to the video).
// Deterministic: no clocks, no Math.random (fonts are picked with a seeded generator), so it is
// safe inside a seekable HyperFrames timeline. Build after document.fonts.ready so the fonts
// are loaded when the text is measured.
(function () {
  // Heavy display faces that HyperFrames bundles with its renderer (no network, no @font-face needed).
  // League Gothic and Archivo Black exist in weight 400 only. Light faces (Space Mono, JetBrains Mono, EB Garamond)
  // are left out on purpose: huge, white and over bright scenery they are the cards nobody can read.
  const FONT_POOL = [
    { family: "League Gothic", weight: 400, upper: true },
    { family: "Archivo Black", weight: 400, upper: true },
    { family: "Playfair Display", weight: 900, upper: false },
    { family: "Oswald", weight: 700, upper: true },
    { family: "Montserrat", weight: 900, upper: true },
    { family: "Poppins", weight: 900, upper: false },
    { family: "Outfit", weight: 900, upper: true },
  ];

  // groupWords: join neighbouring words into one card while the card stays short.
  //   maxWords   most words on a card (default 2)
  //   maxChars   most characters on a card (default 14); a long word gets a card to itself
  //   maxGap     a pause longer than this (seconds) always starts a new card (default 0.4)
  //   minHold    shortest time a card stays up (default 0.2)
  //   minShow    a card that would be on screen shorter than this (default 0.45 s) takes the next fast words too,
  //              up to 3 words and maxChars + 8 characters, so quick passages show a short phrase, not a flicker
  //   tail       how long the last card stays after its last word (default 0.5)
  function groupWords(words, o) {
    const opt = Object.assign({ maxWords: 2, maxChars: 14, maxGap: 0.4, minHold: 0.2, minShow: 0.45, tail: 0.5 }, o);
    const cards = [];
    let cur = null;
    for (const w of words) {
      const text = String(w.text).trim();
      if (!text) continue;
      const joined = cur ? cur.text + " " + text : text;
      const endsPhrase = cur && /[.,!?;:]$/.test(cur.text);
      const fits = cur && cur.count < opt.maxWords && joined.length <= opt.maxChars;
      const tooBrief = cur && w.start - cur.start < opt.minShow && cur.count < 3 && joined.length <= opt.maxChars + 8;
      if (cur && (fits || tooBrief) && w.start - cur.last <= opt.maxGap && !endsPhrase) {
        cur.text = joined;
        cur.count++;
        cur.last = w.end;
        cur.words.push({ text, start: w.start });
      } else {
        if (cur) cards.push(cur);
        cur = { text, start: w.start, last: w.end, count: 1, words: [{ text, start: w.start }] };
      }
    }
    if (cur) cards.push(cur);
    // A card stays up until the next one starts (so the screen is never empty mid-line), but
    // not through a long instrumental gap.
    return cards.map((c, i) => {
      const next = cards[i + 1];
      let end = next ? next.start : c.last + opt.tail;
      if (next && end - c.last > opt.tail + 0.4) end = c.last + opt.tail;
      end = Math.max(end, c.start + opt.minHold);
      return { text: c.text, start: c.start, end, words: c.words };
    });
  }

  function mulberry32(a) {
    return function () {
      a |= 0;
      a = (a + 0x6d2b79f5) | 0;
      let t = Math.imul(a ^ (a >>> 15), 1 | a);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }

  // fontCards: give every card a font from the pool, never the same one twice in a row.
  // The same seed always gives the same fonts.
  function fontCards(cards, o) {
    const opt = Object.assign({ seed: 1, pool: FONT_POOL }, o);
    const rnd = mulberry32(opt.seed);
    let prev = -1;
    return cards.map((c) => {
      let i;
      do i = Math.floor(rnd() * opt.pool.length);
      while (i === prev && opt.pool.length > 1);
      prev = i;
      return Object.assign({}, c, { font: opt.pool[i] });
    });
  }

  // fitSize: the font size (px) at which text of width `widthAt100` (measured at 100px) fills the box.
  function fitSize(widthAt100, box, o) {
    const opt = Object.assign({ fill: 0.86, maxHeight: 0.8, minSize: 80 }, o);
    const byWidth = (box.width * opt.fill * 100) / Math.max(widthAt100, 1);
    return Math.max(opt.minSize, Math.min(byWidth, box.height * opt.maxHeight));
  }

  // build: one absolutely positioned, centred card element per card, all hidden until animate().
  // Each card is measured in the DOM at 100px, so the fit is exact for whatever font renders.
  function build(stage, cards, o) {
    const opt = Object.assign({ width: 1920, height: 1080, color: "#ffffff", lineHeight: 0.9, halo: true, ys: null }, o);
    return cards.map((c, ci) => {
      const card = document.createElement("div");
      card.className = "lyric-card";
      // ys[ci] is the card's vertical centre as a fraction of the height (0.5 = middle). The box is shifted by
      // dy pixels (top/bottom), not transformed, because the pop animation owns the card's transform.
      const dy = opt.ys && opt.ys[ci] != null ? Math.round((opt.ys[ci] - 0.5) * opt.height) : 0;
      card.style.cssText = "position:absolute;left:0;right:0;top:" + dy + "px;bottom:" + -dy + "px;display:flex;align-items:center;justify-content:center;opacity:0;";
      const span = document.createElement("span");
      // One span per word, so a card with two words can show the second one when it is sung. All words are
      // laid out from the start (hidden ones keep their space), so the line is measured and centred as a whole.
      (c.words || [{ text: c.text }]).forEach((w, j) => {
        if (j > 0) span.appendChild(document.createTextNode(" "));
        const wd = document.createElement("span");
        wd.className = "w";
        wd.textContent = c.font.upper ? w.text.toUpperCase() : w.text;
        span.appendChild(wd);
      });
      span.style.cssText =
        "font-family:'" + c.font.family + "',sans-serif;font-weight:" + c.font.weight + ";font-size:100px;line-height:" +
        opt.lineHeight + ";color:" + opt.color + ";white-space:pre;" +
        (opt.halo ? "text-shadow:0 0 3px rgba(0,0,0,.85),0 0 14px rgba(0,0,0,.6),0 6px 34px rgba(0,0,0,.5);" : "");
      card.appendChild(span);
      stage.appendChild(card);
      span.style.fontSize = fitSize(span.getBoundingClientRect().width, opt, opt).toFixed(1) + "px";
      return card;
    });
  }

  // animate: show each card from its start to its end. style "pop" adds a quick scale-in.
  // reveal "word" (default): the second word of a card appears when it is sung, not with the first;
  // "card": all words of a card appear together.
  function animate(tl, cards, els, o) {
    const opt = Object.assign({ style: "cut", popFrom: 1.12, popTime: 0.12, reveal: "word" }, o);
    cards.forEach((c, i) => {
      if (opt.reveal === "word" && c.words && c.words.length > 1) {
        const spans = els[i].querySelectorAll(".w");
        c.words.forEach((w, j) => {
          if (j === 0 || !spans[j]) return;
          tl.set(spans[j], { opacity: 0 }, 0);
          tl.set(spans[j], { opacity: 1 }, Math.max(w.start, c.start));
        });
      }
      tl.set(els[i], { opacity: 1 }, c.start);
      if (opt.style === "pop") tl.fromTo(els[i], { scale: opt.popFrom }, { scale: 1, duration: opt.popTime, ease: "power2.out" }, c.start);
      tl.set(els[i], { opacity: 0 }, c.end);
    });
  }

  window.RLFX = { FONT_POOL, groupWords, fontCards, fitSize, build, animate };
})();
