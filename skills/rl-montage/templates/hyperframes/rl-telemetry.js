// Helpers for building HyperFrames compositions from replay-mcp clips.
//
// Load the clips' data first (see embed-telemetry.mjs), then this file:
//   <script src="data/a.js"></script> <script src="rl-telemetry.js"></script>
//
// Everything here is a pure function of the embedded data (no clocks, no random,
// no network), so it is safe inside a seekable timeline. Times are CLIP seconds
// (seconds into that clip's .mp4); positions are pixels of the clip's own video
// frame unless noted. A composition of the same size as the clips needs no scaling.
(function () {
  const clips = (window.RL_CLIPS = window.RL_CLIPS || {});

  function clip(name) {
    const c = clips[name];
    if (!c) throw new Error("rl-telemetry: no data loaded for clip '" + name + "'");
    return c;
  }

  // sample returns the two frames around t and the blend between them.
  function bracket(frames, t) {
    if (t <= frames[0].t) return [frames[0], frames[0], 0];
    const last = frames[frames.length - 1];
    if (t >= last.t) return [last, last, 0];
    let lo = 0;
    let hi = frames.length - 1;
    while (hi - lo > 1) {
      const mid = (lo + hi) >> 1;
      if (frames[mid].t <= t) lo = mid;
      else hi = mid;
    }
    const a = frames[lo];
    const b = frames[hi];
    return [a, b, (t - a.t) / (b.t - a.t || 1)];
  }

  // blend interpolates a screen point; falls back to the nearer sample when the
  // two disagree on visibility (interpolating through "off screen" is meaningless).
  function blend(a, b, u, w, h) {
    if (!a || !b) return null;
    const p = a.v && b.v ? null : u < 0.5 ? a : b;
    const mix = (k) => (p ? p[k] : a[k] + (b[k] - a[k]) * u);
    return { x: mix("x") * w, y: mix("y") * h, r: mix("r"), ry: mix("ry"), visible: !!(p ? p.v : 1) };
  }

  const RL = {
    clip,

    // anchorT: the clip second of the key moment (shot or goal).
    anchorT: (name) => clip(name).anchor_t,
    duration: (name) => clip(name).video.duration,

    // ballAt: {x, y, r, ry, visible} in video pixels at clip time t (null if the ball is hidden).
    ballAt(name, t) {
      const c = clip(name);
      const [a, b, u] = bracket(c.frames, t);
      return blend(a.ball, b.ball, u, c.video.width, c.video.height);
    },

    // carAt: the same for a player's car (null if the player is not in the clip).
    carAt(name, player, t) {
      const c = clip(name);
      const [a, b, u] = bracket(c.frames, t);
      return blend(a.cars[player], b.cars[player], u, c.video.width, c.video.height);
    },

    // reliable: false for the ~0.12 s after a Director camera cut. The plugin reports the new
    // camera slightly before the game draws it, so screen positions there are wrong. Clips
    // recorded with a held camera, a camera track or a shot preset have no camera_cut events.
    reliable(name, t) {
      return !clip(name).events.some((e) => e.type === "camera_cut" && t >= e.t - 0.02 && t <= e.t + 0.12);
    },

    // eventsOf: events of one type ("touch", "anchor"), optionally by one player.
    eventsOf(name, type, player) {
      return clip(name).events.filter((e) => e.type === type && (!player || e.player === player));
    },

    // visibleBallTime: the first clip time at or after `from` where the ball is on
    // screen with at least `margin` (default 0.25 = 25%) of the frame around its centre.
    // A central ball is what ballMatchCut needs: the incoming clip is zoomed about its
    // ball, so a ball near an edge would leave an empty edge while it settles.
    // `maxRadius` (pixels) also requires the ball to be no bigger than that: the incoming
    // ball can only be matched to the outgoing one if it is not larger than the outgoing
    // ball at full zoom (outgoing r x zoom, e.g. 43 x 4 = 174).
    visibleBallTime(name, from, margin, maxRadius) {
      const m = margin === undefined ? 0.25 : margin;
      const small = (r) => maxRadius === undefined || r <= maxRadius;
      const inside = (v) => v > m && v < 1 - m;
      const f = clip(name).frames.find(
        (fr) => fr.t >= (from || 0) && fr.ball && fr.ball.v && inside(fr.ball.x) && inside(fr.ball.y) && small(fr.ball.r) && RL.reliable(name, fr.t)
      );
      return f ? f.t : null;
    },

    // ballDirection: unit vector of the ball's on-screen motion at t (for whip pans).
    ballDirection(name, t, dt) {
      const d = dt || 0.1;
      const a = RL.ballAt(name, t - d);
      const b = RL.ballAt(name, t + d);
      if (!a || !b) return { x: 1, y: 0 };
      const dx = b.x - a.x;
      const dy = b.y - a.y;
      const len = Math.hypot(dx, dy) || 1;
      return { x: dx / len, y: dy / len };
    },

    // pin: keeps `el` (position: absolute; left/top: 0) on a tracked point from clip
    // time t0 to t1, starting at composition time `at`. target is "ball" or a player name.
    // dx/dy offset it in pixels. `fps` is how finely the path is sampled.
    pin(tl, el, o) {
      const step = 1 / (o.fps || 30);
      const get = (t) => (o.target === "ball" ? RL.ballAt(o.clip, t) : RL.carAt(o.clip, o.target, t));
      for (let t = o.t0; t < o.t1; t += step) {
        const p = get(t);
        if (!p) continue;
        tl.to(el, { x: p.x + (o.dx || 0), y: p.y + (o.dy || 0), duration: step, ease: "none" }, o.at + (t - o.t0));
      }
    },

    // ballMatchCut: a cut that hides itself in the ball. `out` and `in` are
    // {el, clip, t}: the wrapper element holding each video, the clip name, and the
    // clip time at the cut. The outgoing shot zooms into the ball (and carries it toward
    // where the incoming ball sits); the incoming shot starts zoomed so its ball has the
    // same position and size at the cut, then settles.
    // `at` is the composition time of the cut (the incoming video's data-start).
    // Both wrappers need position: absolute; inset: 0 and no data-start of their own.
    ballMatchCut(tl, o) {
      const zoom = o.zoom || 4;
      const outDur = o.outDur || 0.35;
      const inDur = o.inDur || 0.5;
      const bo = RL.ballAt(o.out.clip, o.out.t);
      const bi = RL.ballAt(o.in.clip, o.in.t);
      const inFrame = (name, b) => {
        const v = clip(name).video;
        return b && b.visible && b.x > 0 && b.x < v.width && b.y > 0 && b.y < v.height;
      };
      if (!RL.reliable(o.out.clip, o.out.t) || !RL.reliable(o.in.clip, o.in.t)) {
        throw new Error("ballMatchCut: a Director camera cut is within 0.12 s of the cut time, so the ball position is unreliable; move the cut or re-record with a shot preset");
      }
      if (!inFrame(o.out.clip, bo) || !inFrame(o.in.clip, bi)) {
        throw new Error("ballMatchCut: the ball is not inside the frame at the cut; pick other times (see visibleBallTime)");
      }
      const k = o.scale || 1; // composition pixels per clip pixel
      const ox = bo.x * k;
      const oy = bo.y * k;
      const ix = bi.x * k;
      const iy = bi.y * k;
      // Incoming scale that makes its ball as large as the outgoing one at full zoom.
      const s0 = Math.min(12, Math.max(1, (bo.r * zoom) / Math.max(bi.r, 1)));
      // Both frames must still cover the whole composition while the cut happens. The
      // outgoing frame (zoomed about its ball) can carry the ball a long way; the
      // incoming one (s0x about its ball) less so. Meet at the point nearest the outgoing
      // ball that both can cover, and only fail if there is none.
      const W = clip(o.in.clip).video.width * k;
      const H = clip(o.in.clip).video.height * k;
      const meet = (out, inn, size) => {
        const lo = Math.max(out - (zoom - 1) * (size - out), size - s0 * (size - inn));
        const hi = Math.min(out + (zoom - 1) * out, s0 * inn);
        if (lo > hi + 0.5) return null;
        return Math.min(hi, Math.max(lo, out));
      };
      const cx = meet(ox, ix, W);
      const cy = meet(oy, iy, H);
      if (cx === null || cy === null) {
        throw new Error(
          "ballMatchCut: the incoming ball is too close to the frame edge, or too large next to the outgoing ball, for this cut; " +
            "pick the incoming time with RL.visibleBallTime(clip, from, 0.25, outgoingRadius * zoom)"
        );
      }

      tl.fromTo(
        o.out.el,
        { scale: 1, x: 0, y: 0, transformOrigin: ox + "px " + oy + "px" },
        { scale: zoom, x: cx - ox, y: cy - oy, duration: outDur, ease: "power3.in" },
        o.at - outDur
      );
      tl.set(o.out.el, { opacity: 0 }, o.at);
      tl.set(o.in.el, { opacity: 0 }, 0);
      tl.set(o.in.el, { opacity: 1 }, o.at);
      tl.fromTo(
        o.in.el,
        { scale: s0, x: cx - ix, y: cy - iy, transformOrigin: ix + "px " + iy + "px" },
        { scale: 1, x: 0, y: 0, duration: inDur, ease: "power3.out" },
        o.at
      );
    },
  };

  window.RL = RL;
})();
