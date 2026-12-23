// Web Animations: Animation, KeyframeEffect, DocumentTimeline and
// element.animate(), document.timeline and getAnimations. The timing
// model (playing, pausing, seeking, finishing, playback rates, the ready
// and finished promises, the finish, cancel and remove events) is here;
// the engine steps what each animation shows, each frame, from what it's
// told (host.animSet: keyframes, timing, start time, hold time, playback
// rate), above the element's CSS animations and transitions. Run after
// the prelude, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.Element || !g.Document || !g.document) return;
  var EventTarget = g.EventTarget, Event = g.Event, DOMException = g.DOMException, Promise = g.Promise;
  var raf = g.requestAnimationFrame, queueMicrotask = g.queueMicrotask;
  var dispatch = EventTarget.prototype.dispatchEvent;
  var $$s = host.priv("animState"), $$e = host.priv("animEffect"), $$tl = host.priv("animTimeline");

  function def(o, name, v) {
    if (typeof v === "function" && !v.name) Object.defineProperty(v, "name", { value: name, configurable: true });
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }
  function accessors(C, props) {
    for (var k in props) {
      var d = props[k];
      if (d[0]) Object.defineProperty(d[0], "name", { value: "get " + k, configurable: true });
      if (d[1]) Object.defineProperty(d[1], "name", { value: "set " + k, configurable: true });
      Object.defineProperty(C.prototype, k, { get: d[0], set: d[1], enumerable: true, configurable: true });
    }
  }
  function slot(o, $$) {
    var s = o == null ? undefined : o[$$];
    if (!s) throw new TypeError("Illegal invocation");
    if (s.css) sync(o);
    return s;
  }

  // ------------------------------------------------------- timelines --
  class AnimationTimeline {
    constructor() { throw new TypeError("Illegal constructor"); }
  }
  accessors(AnimationTimeline, {
    currentTime: [function () { var s = slot(this, $$tl); return now() - s.origin; }],
    duration: [function () { slot(this, $$tl); return null; }],
  });
  class DocumentTimeline extends AnimationTimeline {
    constructor(options) {
      var o = options == null ? {} : options;
      var self = Object.create(new.target.prototype);
      self[$$tl] = { origin: Number(o.originTime) || 0 };
      return self;
    }
  }
  var timelines = new WeakMap();
  function timelineOf(doc) {
    var t = timelines.get(doc);
    if (!t) {
      t = new DocumentTimeline();
      timelines.set(doc, t);
    }
    return t;
  }
  // The timelines' time stands still through a task (as a frame's does
  // in browsers): a script reading it, and setting times from it, gets
  // the same time each time.
  var taskNow = null;
  function now() {
    if (taskNow === null) {
      taskNow = host.animNow();
      queueMicrotask(function () { taskNow = null; });
    }
    return taskNow;
  }
  function tlNow(tl) {
    var s = tl && tl[$$tl];
    return s ? now() - s.origin : null;
  }

  // ------------------------------------------------- AnimationPlaybackEvent --
  class AnimationPlaybackEvent extends Event {
    constructor(type, init) {
      super(type, init);
      var i = init || {};
      Object.defineProperty(this, "currentTime", { value: i.currentTime == null ? null : Number(i.currentTime), enumerable: true });
      Object.defineProperty(this, "timelineTime", { value: i.timelineTime == null ? null : Number(i.timelineTime), enumerable: true });
    }
  }

  // --------------------------------------------------------- timing --
  var directions = { normal: 1, reverse: 1, alternate: 1, "alternate-reverse": 1 };
  var fills = { none: 1, forwards: 1, backwards: 1, both: 1, auto: 1 };

  // timing checks an EffectTiming (or a number: the duration) into t.
  function timing(t, o, partial) {
    if (typeof o === "number" || o instanceof Number) {
      o = { duration: Number(o) };
    } else if (o == null) {
      o = {};
    } else if (typeof o !== "object" && typeof o !== "function") {
      throw new TypeError("Failed to convert value to 'EffectTiming'.");
    }
    var n = {};
    if (o.delay !== undefined) {
      n.delay = Number(o.delay);
      if (!isFinite(n.delay)) throw new TypeError("delay must be a finite number");
    }
    if (o.endDelay !== undefined) {
      n.endDelay = Number(o.endDelay);
      if (!isFinite(n.endDelay)) throw new TypeError("endDelay must be a finite number");
    }
    if (o.fill !== undefined) {
      n.fill = String(o.fill);
      if (!fills[n.fill]) throw new TypeError("The provided value '" + n.fill + "' is not a valid enum value of type FillMode.");
    }
    if (o.iterationStart !== undefined) {
      n.iterationStart = Number(o.iterationStart);
      if (!(n.iterationStart >= 0) || !isFinite(n.iterationStart)) throw new TypeError("iterationStart must be non-negative");
    }
    if (o.iterations !== undefined) {
      n.iterations = Number(o.iterations);
      if (!(n.iterations >= 0)) throw new TypeError("iterations must be non-negative");
    }
    if (o.duration !== undefined) {
      if (typeof o.duration === "string" || o.duration instanceof String) {
        if (String(o.duration) !== "auto") throw new TypeError("duration must be 'auto' or a number");
        n.duration = "auto";
      } else {
        n.duration = Number(o.duration);
        if (!(n.duration >= 0)) throw new TypeError("duration must be non-negative or auto");
      }
    }
    if (o.direction !== undefined) {
      n.direction = String(o.direction);
      if (!directions[n.direction]) throw new TypeError("The provided value '" + n.direction + "' is not a valid enum value of type PlaybackDirection.");
    }
    if (o.easing !== undefined) n.easing = easing(o.easing);
    Object.assign(t, n);
    return t;
  }
  function easing(v) {
    v = String(v);
    var c = host.animEasing(v);
    if (!c) throw new TypeError("'" + v + "' is not a valid value for easing");
    return c;
  }
  function defaultTiming() {
    return { delay: 0, endDelay: 0, fill: "auto", iterationStart: 0, iterations: 1, duration: "auto", direction: "normal", easing: "linear" };
  }
  function durOf(t) { return typeof t.duration === "number" ? t.duration : 0; }
  function activeOf(t) {
    var d = durOf(t);
    return d === 0 || t.iterations === 0 ? 0 : d * t.iterations;
  }
  function endOf(t) { return Math.max(t.delay + activeOf(t) + t.endDelay, 0); }

  // computed is an effect's computed timing at its animation's time local
  // (null: none), playing at rate.
  function computed(t, local, rate) {
    var dur = durOf(t), iters = t.iterations, active = activeOf(t), end = endOf(t);
    var out = { delay: t.delay, endDelay: t.endDelay, fill: t.fill === "auto" ? "none" : t.fill, iterationStart: t.iterationStart,
      iterations: iters, duration: dur, direction: t.direction, easing: t.easing, endTime: end, activeDuration: active,
      localTime: local, progress: null, currentIteration: null };
    if (local === null) return out;
    Object.defineProperty(out, "phase", { value: 0, writable: true }); // (not one of its keys)
    var fill = out.fill, before = Math.min(Math.max(t.delay, 0), end), activeEnd = Math.min(Math.max(t.delay + active, 0), end);
    var phase, at;
    if (local < before || rate < 0 && local === before) {
      phase = out.phase = 0;
      if (fill !== "backwards" && fill !== "both") return out;
      at = Math.max(local - t.delay, 0);
    } else if (local > activeEnd || local === activeEnd && rate >= 0) {
      phase = out.phase = 2;
      if (fill !== "forwards" && fill !== "both") return out;
      at = Math.max(Math.min(local - t.delay, active), 0);
    } else {
      phase = out.phase = 1;
      at = local - t.delay;
    }
    var overall = dur === 0 ? (phase === 0 ? t.iterationStart : t.iterationStart + iters) : at / dur + t.iterationStart;
    var simple = overall === Infinity ? t.iterationStart % 1 : overall % 1;
    if (simple === 0 && phase !== 0 && at === active && iters !== 0 && overall !== 0) simple = 1;
    var iter = phase === 2 && iters === Infinity ? Infinity : simple === 1 ? Math.floor(overall) - 1 : Math.floor(overall);
    var rev = t.direction === "reverse" ||
      (t.direction === "alternate" || t.direction === "alternate-reverse") && ((iter !== Infinity && iter % 2 !== 0) !== (t.direction === "alternate-reverse"));
    var p = rev ? 1 - simple : simple;
    out.progress = t.easing === "linear" ? p : host.animEaseAt(t.easing, p);
    out.currentIteration = iter;
    return out;
  }

  // ------------------------------------------------------- keyframes --
  var special = { offset: 1, easing: 1, composite: 1 };
  // cssProp is the CSS name of a keyframe's property (as IDL names it).
  function cssProp(k) {
    if (k.slice(0, 2) === "--") return k;
    if (k === "cssFloat") return "float";
    if (k === "cssOffset") return "offset";
    var c = k.replace(/[A-Z]/g, function (m) { return "-" + m.toLowerCase(); });
    if (c.slice(0, 7) === "webkit-") c = "-" + c;
    return c;
  }
  // animatable says whether IDL name k is a property keyframes animate:
  // a CSS property (custom ones too), but not animation's or
  // transition's.
  var styleProto = g.CSSStyleDeclaration && g.CSSStyleDeclaration.prototype;
  var notAnimated = { contain: 1, direction: 1, textCombineUpright: 1, textOrientation: 1, unicodeBidi: 1, willChange: 1,
    writingMode: 1, float: 1 };
  function animatable(k) {
    if (k.slice(0, 2) === "--") return true;
    if (!/^[a-zA-Z]+$/.test(k) || /^(animation|transition)/.test(k) || notAnimated[k]) return false;
    return !styleProto || k in styleProto;
  }
  // valid says whether v is a value property k (an IDL name) takes.
  var supports = g.CSS && g.CSS.supports;
  function valid(k, v) {
    try { return !supports || supports.call(g.CSS, cssProp(k), v); } catch (e) { return true; }
  }
  function propsOf(o) {
    var ks = [];
    for (var k in o) if (!special[k] && animatable(k)) ks.push(k);
    return ks.sort();
  }
  function offsetOf(v) {
    if (v === undefined || v === null) return null;
    var n = Number(v);
    if (typeof v === "string" && isNaN(n)) {
      var m = /^\s*calc\(\s*([^()]*)\)\s*$/i.exec(v);
      if (m) n = Number(m[1]);
    }
    if (!isFinite(n)) throw new TypeError("Non-finite offset");
    if (n < 0 || n > 1) throw new TypeError("Offsets must be null or in the range [0,1].");
    return n;
  }
  function composite(v) {
    if (v === undefined) return "auto";
    v = v === null ? "null" : String(v);
    if (v !== "auto" && v !== "replace" && v !== "add" && v !== "accumulate") throw new TypeError("Invalid composite");
    return v;
  }
  // keyframes checks a keyframes argument into its list: {offset,
  // easing, composite, props: {idlName: value}}.
  function keyframes(k) {
    var out = [];
    if (k == null) return out;
    if (typeof k !== "object" && typeof k !== "function") throw new TypeError("Failed to convert keyframes");
    var it = k[Symbol.iterator];
    if (it !== undefined && it !== null) {
      if (typeof it !== "function") throw new TypeError("Keyframes are not iterable");
      for (var f of k) {
        if (f == null) f = {};
        else if (typeof f !== "object") throw new TypeError("Keyframes must be objects");
        var kf = { offset: offsetOf(f.offset), easing: f.easing === undefined ? "linear" : easing(f.easing), composite: composite(f.composite), props: {} };
        propsOf(f).forEach(function (p) {
          var v = String(f[p]);
          if (valid(p, v)) kf.props[p] = v;
        });
        out.push(kf);
      }
      var last = -Infinity;
      out.forEach(function (f) {
        if (f.offset === null) return;
        if (f.offset < last) throw new TypeError("Offsets must be monotonically non-decreasing.");
        last = f.offset;
      });
      return out;
    }
    // Property-indexed: each property's values spread evenly.
    var byOff = [];
    propsOf(k).forEach(function (p) {
      var v = k[p], vs = Array.isArray(v) ? v.map(String) : [String(v)];
      vs.forEach(function (x, i) {
        var off = vs.length === 1 ? 1 : i / (vs.length - 1);
        var f = byOff.find(function (f) { return f.computed === off; });
        if (!f) byOff.push(f = { computed: off, offset: null, easing: "linear", composite: "auto", props: {} });
        if (valid(p, x)) f.props[p] = x;
      });
    });
    byOff.sort(function (a, b) { return a.computed - b.computed; });
    var offs = k.offset, eases = k.easing, comps = k.composite;
    if (offs !== undefined && offs !== null) {
      (Array.isArray(offs) ? offs : [offs]).forEach(function (o, i) { if (byOff[i]) byOff[i].offset = offsetOf(o); else offsetOf(o); });
    }
    if (eases !== undefined) {
      var es = (Array.isArray(eases) ? eases : [eases]).map(easing);
      if (es.length) byOff.forEach(function (f, i) { f.easing = es[i % es.length]; });
    }
    if (comps !== undefined) {
      var cs = (Array.isArray(comps) ? comps : [comps]).map(composite);
      if (cs.length) byOff.forEach(function (f, i) { f.composite = cs[i % cs.length]; });
    }
    var lastOff = -Infinity;
    byOff.forEach(function (f) {
      if (f.offset === null) return;
      if (f.offset < lastOff) throw new TypeError("Offsets must be monotonically non-decreasing.");
      lastOff = f.offset;
    });
    byOff.forEach(function (f) { delete f.computed; out.push(f); });
    return out;
  }
  // computedOffsets are the frames' offsets, missing ones spread evenly.
  function computedOffsets(fs) {
    var offs = fs.map(function (f) { return f.offset; });
    if (offs.length === 0) return offs;
    if (offs.length === 1 && offs[0] === null) return [1];
    if (offs[0] === null) offs[0] = 0;
    if (offs[offs.length - 1] === null) offs[offs.length - 1] = 1;
    for (var i = 1; i < offs.length;) {
      if (offs[i] !== null) { i++; continue; }
      var j = i;
      while (offs[j] === null) j++;
      var a = offs[i - 1], b = offs[j];
      for (var x = i; x < j; x++) offs[x] = a + (b - a) * (x - i + 1) / (j - i + 1);
      i = j;
    }
    return offs;
  }

  // ----------------------------------------------------- the effects --
  // pseudoOf is a pseudoElement given: null, or the selector as it's
  // written.
  function pseudoOf(v) {
    if (v === null || v === undefined) return null;
    var p = host.pseudoSelector(String(v));
    if (p === null) throw new DOMException("'" + v + "' is not a valid pseudo-element.", "SyntaxError");
    return p;
  }
  class AnimationEffect {
    constructor() { throw new TypeError("Illegal constructor"); }
    getTiming() {
      var e = slot(this, $$e), t = e.timing;
      if (e.anim) slot(e.anim, $$s);
      return { delay: t.delay, endDelay: t.endDelay, fill: t.fill, iterationStart: t.iterationStart, iterations: t.iterations,
        duration: t.duration, direction: t.direction, easing: t.easing };
    }
    getComputedTiming() {
      var e = slot(this, $$e), a = e.anim;
      if (a) slot(a, $$s);
      return computed(e.timing, a ? currentTime(a) : null, a ? a[$$s].rate : 1);
    }
    updateTiming(t) {
      var e = slot(this, $$e), n = Object.assign({}, e.timing);
      timing(n, t === undefined ? {} : t, true);
      e.timing = n;
      e.timed = true;
      if (e.anim) changed(e.anim);
    }
  }
  class KeyframeEffect extends AnimationEffect {
    constructor(target, frames, options) {
      var self = Object.create(new.target.prototype);
      if (target instanceof KeyframeEffect && arguments.length === 1) {
        var src = slot(target, $$e);
        self[$$e] = { target: src.target, pseudo: src.pseudo, frames: src.frames.map(function (f) { return Object.assign({}, f, { props: Object.assign({}, f.props) }); }),
          timing: Object.assign({}, src.timing), composite: src.composite, anim: null };
        return self;
      }
      if (target !== null && target !== undefined && !(target instanceof g.Element)) throw new TypeError("Failed to construct 'KeyframeEffect': parameter 1 is not of type 'Element'.");
      var t = defaultTiming();
      timing(t, options);
      var comp = "replace";
      if (options && typeof options === "object" && options.composite !== undefined) {
        comp = composite(options.composite);
        if (comp === "auto") throw new TypeError("Invalid composite");
      }
      var pseudo = options && typeof options === "object" && options.pseudoElement != null ? pseudoOf(options.pseudoElement) : null;
      self[$$e] = { target: target || null, pseudo: pseudo, frames: keyframes(frames), timing: t, composite: comp, anim: null };
      return self;
    }
    getKeyframes() {
      var e = slot(this, $$e), offs = computedOffsets(e.frames);
      return e.frames.map(function (f, i) {
        var css = e.anim && e.anim[$$s].css, o = { offset: f.offset, easing: f.easing, composite: f.composite };
        if (!css) o.computedOffset = offs[i];
        for (var p in f.props) o[p] = f.props[p];
        if (css) o.computedOffset = offs[i];
        return o;
      });
    }
    setKeyframes(k) {
      var e = slot(this, $$e);
      e.frames = keyframes(k);
      e.framed = true;
      if (e.anim) changed(e.anim);
    }
  }
  accessors(KeyframeEffect, {
    target: [function () { return slot(this, $$e).target; }, function (t) {
      var e = slot(this, $$e);
      if (t !== null && !(t instanceof g.Element)) throw new TypeError("Failed to set the 'target' property: not an Element");
      if (e.anim && e.target && e.target !== t) host.animDrop(e.target, e.pseudo || "", e.anim[$$s].id);
      e.target = t;
      if (e.anim) changed(e.anim);
    }],
    pseudoElement: [function () { return slot(this, $$e).pseudo; }, function (v) {
      var e = slot(this, $$e), p = pseudoOf(v);
      if (e.anim && e.target && e.pseudo !== p) host.animDrop(e.target, e.pseudo || "", e.anim[$$s].id);
      e.pseudo = p;
      if (e.anim) changed(e.anim);
    }],
    composite: [function () { return slot(this, $$e).composite; }, function (v) {
      v = String(v);
      var e = slot(this, $$e);
      if (v !== "replace" && v !== "add" && v !== "accumulate") return;
      e.composite = v;
      if (e.anim) changed(e.anim);
    }],
  });

  // --------------------------------------------------- the animations --
  var nextId = 1;
  var live = new Set(); // animations that aren't idle (or are pending)
  var events = [];      // events for the next frame
  var ticking = false;

  function promiseState(s, which) {
    var p = {};
    p.promise = new Promise(function (res, rej) { p.res = res; p.rej = rej; });
    // (Marked handled; the derived promise is resolved with undefined, not
    // passed the animation, whose "then" a page may define.)
    p.promise.then(function () {}, function () {});
    p.settled = false;
    s[which] = p;
  }
  function settle(p, ok, v) {
    if (p.settled) return;
    p.settled = true;
    if (ok) p.res(v); else p.rej(v);
  }

  class Animation extends EventTarget {
    constructor(effect, timeline) {
      super();
      if (effect !== undefined && effect !== null && !(effect instanceof AnimationEffect)) throw new TypeError("Failed to construct 'Animation': parameter 1 is not of type 'AnimationEffect'.");
      var s = { id: nextId++, effect: null, timeline: timeline === undefined ? timelineOf(g.document) : timeline,
        start: null, hold: null, rate: 1, pendingRate: null, pendingPlay: false, pendingPause: false, prev: null,
        replace: "active", name: "", handlers: {}, notified: false };
      this[$$s] = s;
      promiseState(s, "ready");
      settle(s.ready, true, this);
      promiseState(s, "finished");
      if (effect) setEffect(this, effect);
    }
    play() { play(this, true); overrides(this); }
    pause() { pause(this); overrides(this); }
    finish() { finish(this); }
    cancel() { cancel(this); }
    reverse() {
      var s = slot(this, $$s), was = s.pendingRate;
      if (!s.timeline) throw new DOMException("Can't reverse an animation with no timeline", "InvalidStateError");
      updateRate(this, -(s.pendingRate !== null ? s.pendingRate : s.rate));
      try {
        play(this, true);
      } catch (e) {
        s.pendingRate = was;
        throw e;
      }
      overrides(this);
    }
    updatePlaybackRate(r) { updateRate(this, Number(r)); }
    persist() {
      var s = slot(this, $$s), was = s.replace;
      s.replace = "persisted";
      if (was === "removed") changed(this); // (it shows again)
    }
    commitStyles() {
      var s = slot(this, $$s), e = s.effect && s.effect[$$e];
      if (!e || !e.target) return;
      if (e.pseudo !== null) throw new DOMException("Can't commit styles of a pseudo-element", "NoModificationAllowedError");
      var t = e.target;
      if (!t.isConnected) throw new DOMException("Target element is not rendered.", "InvalidStateError");
      var sp = spec(this, e);
      sp.timing.fill = "both"; // (its value now, if it doesn't fill: as browsers commit it)
      var vs = JSON.parse(host.animCommit(t, JSON.stringify(sp)) || "null");
      if (!vs || !t.style) return;
      for (var p in vs) t.style.setProperty(p, vs[p]);
    }
  }
  accessors(Animation, {
    id: [function () { return slot(this, $$s).name; }, function (v) { slot(this, $$s).name = String(v); }],
    effect: [function () { return slot(this, $$s).effect; }, function (v) { setEffect(this, v); }],
    timeline: [function () { return slot(this, $$s).timeline; }, function (v) { slot(this, $$s).timeline = v; changed(this); }],
    startTime: [function () { return slot(this, $$s).start; }, function (v) { setStart(this, v == null ? null : Number(v)); overrides(this); }],
    currentTime: [function () { slot(this, $$s); return currentTime(this); }, function (v) { setCurrent(this, v == null ? null : Number(v)); }],
    playbackRate: [function () { return slot(this, $$s).rate; }, function (v) {
      var s = slot(this, $$s), prev = currentTime(this);
      s.pendingRate = null;
      s.rate = Number(v);
      if (prev !== null) setCurrent(this, prev);
      else changed(this);
    }],
    overallProgress: [function () {
      var s = slot(this, $$s), ct = currentTime(this), end = endTime(this);
      if (!s.effect || ct === null) return null;
      if (end === 0) return ct < 0 ? 0 : 1;
      return end === Infinity ? 0 : Math.min(1, Math.max(0, ct / end));
    }],
    playState: [function () { slot(this, $$s); return playState(this); }],
    replaceState: [function () { return slot(this, $$s).replace; }],
    pending: [function () { var s = slot(this, $$s); return s.pendingPlay || s.pendingPause; }],
    ready: [function () { return slot(this, $$s).ready.promise; }],
    finished: [function () { return slot(this, $$s).finished.promise; }],
  });
  ["finish", "cancel", "remove"].forEach(function (t) {
    Object.defineProperty(Animation.prototype, "on" + t, {
      get: function () { return slot(this, $$s).handlers[t] || null; },
      set: function (f) { slot(this, $$s).handlers[t] = typeof f === "function" ? f : null; },
      enumerable: true, configurable: true,
    });
  });

  function setEffect(a, eff) {
    var s = a[$$s];
    if (eff === undefined) eff = null;
    if (eff !== null && !(eff instanceof AnimationEffect)) throw new TypeError("Failed to set the 'effect' property: not an AnimationEffect");
    if (eff === s.effect) return;
    var old = s.effect && s.effect[$$e];
    if (old) {
      if (old.target) host.animDrop(old.target, old.pseudo || "", s.id);
      old.anim = null;
    }
    if (eff) {
      var e = eff[$$e];
      if (e.anim && e.anim !== a) setEffect(e.anim, null);
      e.anim = a;
    }
    s.effect = eff;
    changed(a);
  }

  function endTime(a) {
    var e = a[$$s].effect;
    return e ? endOf(e[$$e].timing) : 0;
  }
  function currentTime(a) {
    var s = a[$$s];
    if (s.hold !== null) return s.hold;
    var now = tlNow(s.timeline);
    if (s.start === null || now === null) return null;
    return (now - s.start) * s.rate;
  }
  function effectiveRate(s) { return s.pendingRate !== null ? s.pendingRate : s.rate; }
  function applyPendingRate(s) {
    if (s.pendingRate !== null) {
      s.rate = s.pendingRate;
      s.pendingRate = null;
    }
  }
  function playState(a) {
    var s = a[$$s], ct = currentTime(a);
    if (ct === null && s.start === null && !s.pendingPlay && !s.pendingPause) return "idle";
    if (s.pendingPause || s.start === null && !s.pendingPlay) return "paused";
    if (ct !== null && (effectiveRate(s) > 0 && ct >= endTime(a) || effectiveRate(s) < 0 && ct <= 0)) return "finished";
    return "running";
  }
  function newReady(s) {
    if (s.ready.settled) promiseState(s, "ready");
  }
  function resolveReady(a) { settle(a[$$s].ready, true, a); }

  function play(a, rewind) {
    var s = slot(a, $$s);
    var abortedPause = s.pendingPause, hasPending = false, seek = null;
    var ct = currentTime(a), r = effectiveRate(s), end = endTime(a);
    if (r > 0 && rewind && (ct === null || ct < 0 || ct >= end)) {
      seek = 0;
    } else if (r < 0 && rewind && (ct === null || ct <= 0 || ct > end)) {
      if (end === Infinity) throw new DOMException("Can't play an infinite animation in reverse", "InvalidStateError");
      seek = end;
    } else if (r === 0 && ct === null) {
      seek = 0;
    }
    if (seek !== null) {
      s.hold = seek;
      s.start = null;
    } else if (s.hold !== null) {
      s.start = null;
    }
    if (s.pendingPlay || s.pendingPause) {
      s.pendingPause = false;
      hasPending = true;
    }
    if (s.hold === null && seek === null && !abortedPause && s.pendingRate === null) return;
    if (!hasPending) newReady(s);
    s.pendingPlay = true;
    finishedState(a, false, false);
    changed(a);
  }
  function pause(a) {
    var s = slot(a, $$s);
    if (s.pendingPause || playState(a) === "paused" && !s.pendingPlay) return;
    var seek = null;
    if (currentTime(a) === null) {
      if (s.rate >= 0) seek = 0;
      else {
        if (endTime(a) === Infinity) throw new DOMException("Can't pause an infinite animation in reverse", "InvalidStateError");
        seek = endTime(a);
      }
    }
    if (seek !== null) s.hold = seek;
    var hasPending = s.pendingPlay;
    s.pendingPlay = false;
    if (!hasPending) newReady(s);
    s.pendingPause = true;
    finishedState(a, false, false);
    changed(a);
  }
  function finish(a) {
    var s = slot(a, $$s), r = effectiveRate(s), end = endTime(a);
    if (r === 0 || r > 0 && end === Infinity) throw new DOMException("Can't finish an animation that won't end", "InvalidStateError");
    applyPendingRate(s);
    var limit = s.rate > 0 ? end : 0;
    silently(a, limit);
    var now = tlNow(s.timeline);
    if (s.start === null && now !== null) s.start = now - limit / s.rate;
    if (s.pendingPause && s.start !== null) {
      s.hold = null;
      s.pendingPause = false;
      resolveReady(a);
    }
    if (s.pendingPlay && s.start !== null) {
      s.pendingPlay = false;
      resolveReady(a);
    }
    finishedState(a, true, true);
    changed(a);
  }
  function cancel(a) {
    var s = slot(a, $$s);
    if (playState(a) !== "idle") {
      if (s.pendingPlay || s.pendingPause) {
        s.pendingPlay = s.pendingPause = false;
        settle(s.ready, false, new DOMException("The user aborted a request.", "AbortError"));
        promiseState(s, "ready");
        settle(s.ready, true, a);
      }
      settle(s.finished, false, new DOMException("The user aborted a request.", "AbortError"));
      promiseState(s, "finished");
      s.notified = false;
      events.push([a, "cancel", null]);
      schedule();
    }
    s.hold = s.start = null;
    changed(a);
  }
  function updateRate(a, r) {
    var s = a[$$s], st = playState(a);
    s.pendingRate = r;
    if (s.pendingPlay || s.pendingPause) return;
    if (st === "idle" || st === "paused" || currentTime(a) === null) {
      applyPendingRate(s);
    } else if (st === "finished") {
      var now = tlNow(s.timeline), ct = s.start !== null && now !== null ? (now - s.start) * s.rate : null;
      if (r === 0) s.start = now;
      else if (ct !== null && now !== null) s.start = now - ct / r;
      applyPendingRate(s);
      finishedState(a, false, false);
    } else {
      play(a, false);
      return;
    }
    changed(a);
  }
  function silently(a, t) {
    var s = a[$$s], now = tlNow(s.timeline);
    if (s.hold !== null || s.start === null || now === null || s.rate === 0) s.hold = t;
    else s.start = now - t / s.rate;
    if (!s.timeline) s.start = null;
    s.prev = null;
  }
  function setCurrent(a, t) {
    var s = slot(a, $$s);
    if (t === null) {
      if (currentTime(a) !== null) throw new TypeError("currentTime may not be set to null");
      return;
    }
    silently(a, t);
    if (s.pendingPause) {
      s.hold = t;
      applyPendingRate(s);
      s.start = null;
      s.pendingPause = false;
      resolveReady(a);
    }
    finishedState(a, true, false);
    changed(a);
  }
  function setStart(a, t) {
    var s = slot(a, $$s), prev = currentTime(a);
    applyPendingRate(s);
    s.start = t;
    if (t !== null) {
      if (s.rate !== 0) s.hold = null;
    } else {
      s.hold = prev;
    }
    if (s.pendingPlay || s.pendingPause) {
      s.pendingPlay = s.pendingPause = false;
      resolveReady(a);
    }
    finishedState(a, true, false);
    changed(a);
  }

  // finishedState is "update an animation's finished state".
  function finishedState(a, seeked, sync) {
    var s = a[$$s], ct = currentTime(a), end = endTime(a), now = tlNow(s.timeline);
    if (ct !== null && s.start !== null && !s.pendingPlay) {
      if (s.rate > 0 && ct >= end) {
        s.hold = seeked ? ct : Math.max(s.prev === null ? end : s.prev, end);
      } else if (s.rate < 0 && ct <= 0) {
        s.hold = seeked ? ct : Math.min(s.prev === null ? 0 : s.prev, 0);
      } else if (s.rate !== 0 && now !== null && seeked && s.hold !== null) {
        s.start = now - s.hold / s.rate;
        s.hold = null;
      }
    }
    s.prev = currentTime(a);
    var finished = playState(a) === "finished";
    if (finished && !s.notified) {
      if (sync) notify(a);
      else queueMicrotask(function () { if (playState(a) === "finished" && !s.notified) notify(a); });
    }
    if (!finished && s.notified) {
      s.notified = false;
      if (s.finished.settled) promiseState(s, "finished");
    }
  }
  function notify(a) {
    var s = a[$$s];
    s.notified = true;
    settle(s.finished, true, a);
    events.push([a, "finish", currentTime(a)]);
    schedule();
  }

  // CSS animations and transitions: the engine's, each with an object
  // here once a script has asked for it. sync takes in what's become of
  // it since (the page's styles may have paused it, retimed it or ended
  // it); once a script changes it, it goes as its object says
  // (host.cssAnimSet).
  var cssObjects = new Map(), ended = [], syncing = false;
  // end: a's is over. Its object is kept a while longer: its last event
  // may be still to come, and is of the same object.
  function end(c) {
    c.over = true;
    ended.push(c.id);
    if (ended.length > 256) cssObjects.delete(ended.shift());
  }
  host.onAnimObject(function (info, target) { return cssObject(JSON.parse(info), target); });
  class CSSAnimation extends Animation {
    constructor() { throw new TypeError("Illegal constructor"); }
  }
  accessors(CSSAnimation, { animationName: [function () { return slot(this, $$s).css.name; }] });
  class CSSTransition extends Animation {
    constructor() { throw new TypeError("Illegal constructor"); }
  }
  accessors(CSSTransition, { transitionProperty: [function () { return slot(this, $$s).css.name; }] });
  function cssTiming(t) {
    return { delay: t.delay, endDelay: 0, fill: t.fill, iterationStart: 0, iterations: t.iterations < 0 ? Infinity : t.iterations,
      duration: t.duration, direction: t.direction, easing: t.easing };
  }
  function cssObject(info, target) {
    var a = cssObjects.get(info.id);
    if (a) { sync(a); return a; }
    var eff = new KeyframeEffect(target, null), e = eff[$$e];
    e.pseudo = info.pseudo || null;
    e.timing = cssTiming(info.timing);
    e.composite = info.timing.composite || "replace";
    Object.defineProperty(e, "frames", { configurable: true, enumerable: true,
      get: function () {
        var fs = (JSON.parse(host.cssAnimFrames(info.id)) || []).map(function (f) {
          var props = {};
          for (var p in f.props) props[p === "float" ? "cssFloat" : p.slice(0, 2) === "--" ? p : p.replace(/^-/, "").replace(/-([a-z])/g, function (m, c) { return c.toUpperCase(); })] = f.props[p];
          return { offset: f.offset, easing: f.easing, composite: f.composite, props: props };
        });
        Object.defineProperty(e, "frames", { value: fs, writable: true, configurable: true, enumerable: true });
        return fs;
      },
      set: function (v) { Object.defineProperty(e, "frames", { value: v, writable: true, configurable: true, enumerable: true }); } });
    a = new Animation(null, timelineOf(g.document));
    Object.setPrototypeOf(a, (info.trans ? CSSTransition : CSSAnimation).prototype);
    var s = a[$$s];
    s.effect = eff;
    e.anim = a;
    s.start = info.start;
    s.hold = info.hold;
    // mine: it goes as this says; ignore: animation-play-state no longer
    // counts; over: the engine's is no more.
    s.css = { id: info.id, name: info.name, rev: info.rev, play: info.play, mine: false, ignore: false, over: false };
    cssObjects.set(info.id, a);
    live.add(a);
    finishedState(a, false, false);
    schedule();
    return a;
  }
  function overrides(a) { var c = a[$$s].css; if (c) c.ignore = true; }
  function sync(a) {
    var s = a[$$s], c = s && s.css;
    if (!c || c.over || syncing) return;
    syncing = true;
    try {
      var st = JSON.parse(host.cssAnimNow(c.id) || "null");
      if (!st || st.gone || st.done) {
        end(c);
        if (!st || st.gone) cancel(a);
        else finishedState(a, false, false);
        return;
      }
      if (st.rev === c.rev) return;
      c.rev = st.rev;
      var e = s.effect && s.effect[$$e];
      if (e && !e.timed && st.timing) e.timing = cssTiming(st.timing);
      var flipped = st.play !== c.play;
      c.play = st.play;
      if (!c.mine) {
        s.start = st.start;
        s.hold = st.hold;
        finishedState(a, false, false);
      } else {
        if (flipped && !c.ignore) { if (st.pause) pause(a); else play(a, false); }
        else changed(a);
      }
      schedule();
    } finally { syncing = false; }
  }

  // changed: the animation's state changed; the engine is told.
  function changed(a) {
    var s = a[$$s], e = s.effect && s.effect[$$e];
    if (s.css) {
      var none = playState(a) === "idle";
      if (none) live.delete(a);
      else live.add(a);
      if (!s.css.over) {
        s.css.mine = true;
        host.cssAnimSet(s.css.id, none || !e || !e.target ? "" : JSON.stringify(spec(a, e)));
      }
      if (s.pendingPlay || s.pendingPause || playState(a) === "running") schedule();
      return;
    }
    var idle = playState(a) === "idle";
    if (idle) live.delete(a);
    else live.add(a);
    if (e && e.target) {
      // (Only a view transition's pseudo-elements have nodes of their
      // own to step them on: others' animations aren't drawn.)
      if (idle || s.replace === "removed") host.animDrop(e.target, e.pseudo || "", s.id);
      else host.animSet(e.target, e.pseudo || "", s.id, JSON.stringify(spec(a, e)));
    }
    if (s.pendingPlay || s.pendingPause || playState(a) === "running") schedule();
  }
  function spec(a, e) {
    var s = a[$$s], t = e.timing, offs = s.css && !e.framed ? [] : computedOffsets(e.frames);
    return {
      frames: s.css && !e.framed ? [] : e.frames.map(function (f, i) {
        var css = [];
        for (var p in f.props) css.push(cssProp(p) + ": " + f.props[p]);
        return { offset: offs[i], easing: f.easing, css: css.join("; "), composite: f.composite };
      }),
      timing: { delay: t.delay, endDelay: t.endDelay, duration: durOf(t), iterations: t.iterations === Infinity ? 0 : t.iterations,
        infinite: t.iterations === Infinity, iterationStart: t.iterationStart, direction: t.direction, fill: t.fill, easing: t.easing },
      start: s.timeline ? s.start : null, hold: s.hold, rate: s.rate, composite: e.composite,
    };
  }

  // The frame's step: pending plays and pauses take effect, what's done
  // finishes, what's replaced is removed, and the events go out.
  function schedule() {
    if (ticking) return;
    ticking = true;
    raf.call(g, tick);
  }
  function tick() {
    ticking = false;
    taskNow = host.animNow();
    queueMicrotask(function () { taskNow = null; });
    var frameTime = taskNow;
    live.forEach(function (a) {
      var s = a[$$s];
      if (s.css) sync(a);
      if (s.pendingPlay) {
        var tl = tlNow(s.timeline);
        if (tl !== null) {
          s.pendingPlay = false;
          if (s.hold !== null) {
            applyPendingRate(s);
            s.start = s.rate === 0 ? tl : tl - s.hold / s.rate;
            if (s.rate !== 0) s.hold = null;
          } else if (s.start !== null && s.pendingRate !== null) {
            var m = (tl - s.start) * s.rate;
            applyPendingRate(s);
            if (s.rate === 0) s.hold = m;
            else s.start = tl - m / s.rate;
          }
          resolveReady(a);
          finishedState(a, false, false);
          changed(a);
        }
      } else if (s.pendingPause) {
        var tl2 = tlNow(s.timeline);
        if (s.start !== null && s.hold === null && tl2 !== null) s.hold = (tl2 - s.start) * s.rate;
        applyPendingRate(s);
        s.start = null;
        s.pendingPause = false;
        resolveReady(a);
        finishedState(a, false, false);
        changed(a);
      } else {
        var was = s.hold;
        finishedState(a, false, false);
        if (s.hold !== was && !(s.css && !s.css.mine)) changed(a);
      }
    });
    replaced();
    var evs = events;
    events = [];
    evs.forEach(function (x) {
      var a = x[0], typ = x[1];
      var ev = new AnimationPlaybackEvent(typ, { currentTime: x[2], timelineTime: frameTime });
      var h = a[$$s].handlers[typ];
      if (h) {
        try { h.call(a, ev); } catch (e) { g.reportError ? g.reportError(e) : setTimeout(function () { throw e; }); }
      }
      dispatch.call(a, ev);
    });
    live.forEach(function (a) {
      var s = a[$$s];
      if (s.pendingPlay || s.pendingPause || playState(a) === "running") schedule();
    });
  }

  // replaced removes the finished, filling animations that later ones
  // cover the properties of (so pages animating the same element over
  // and over don't pile them up).
  function filling(a) {
    var e = a[$$s].effect && a[$$s].effect[$$e];
    if (!e) return false;
    var f = e.timing.fill;
    return f === "forwards" || f === "both";
  }
  // groupOf is the key animations of target (or its pseudo-element) go
  // by: those of other pseudo-elements don't replace them.
  var pseudoKeys = new WeakMap();
  function groupOf(target, pseudo) {
    if (pseudo === null) return target;
    var m = pseudoKeys.get(target);
    if (!m) pseudoKeys.set(target, m = {});
    return m[pseudo] || (m[pseudo] = {});
  }
  function replaced() {
    var byTarget = new Map();
    live.forEach(function (a) {
      var e = a[$$s].effect && a[$$s].effect[$$e];
      if (!e || !e.target || a[$$s].css) return;
      var key = groupOf(e.target, e.pseudo);
      var l = byTarget.get(key);
      if (!l) byTarget.set(key, l = []);
      l.push(a);
    });
    byTarget.forEach(function (l) {
      if (l.length < 2) return;
      l.sort(function (x, y) { return x[$$s].id - y[$$s].id; });
      var covered = {};
      for (var i = l.length - 1; i >= 0; i--) {
        var a = l[i], s = a[$$s], e = s.effect[$$e];
        var props = [];
        e.frames.forEach(function (f) { for (var p in f.props) props.push(cssProp(p)); });
        var replaceable = s.replace === "active" && playState(a) === "finished" && filling(a);
        if (replaceable && props.length && props.every(function (p) { return covered[p]; })) {
          s.replace = "removed";
          live.delete(a);
          host.animDrop(e.target, e.pseudo || "", s.id);
          events.push([a, "remove", currentTime(a)]);
          continue;
        }
        if (playState(a) !== "finished" || filling(a)) props.forEach(function (p) { covered[p] = true; });
      }
    });
  }

  // relevant says whether a is among what getAnimations gives.
  function relevant(a) {
    var s = a[$$s];
    if (s.replace === "removed" || !s.effect) return false;
    if (playState(a) === "idle") return false;
    var c = computed(s.effect[$$e].timing, currentTime(a), s.rate);
    // Current (to come or under way, as it plays), or in effect.
    return c.phase === 1 || c.phase === 0 && s.rate > 0 || c.phase === 2 && s.rate < 0 || c.progress !== null;
  }
  function animationsOf(test) {
    var css = [], out = [], list = host.cssAnims();
    function want(a) {
      var e = a[$$s].effect && a[$$s].effect[$$e];
      return e && e.target && test(e.target, e.pseudo) && relevant(a);
    }
    // (transitions and CSS animations first, as the engine orders them)
    if (list) JSON.parse(list[0]).forEach(function (info, i) {
      var a = cssObject(info, list[1][i]);
      if (want(a)) css.push(a);
    });
    live.forEach(function (a) {
      if (want(a) && css.indexOf(a) < 0) out.push(a);
    });
    return css.concat(out.sort(function (x, y) { return x[$$s].id - y[$$s].id; }));
  }

  def(g, "AnimationTimeline", AnimationTimeline);
  def(g, "DocumentTimeline", DocumentTimeline);
  def(g, "AnimationEffect", AnimationEffect);
  def(g, "KeyframeEffect", KeyframeEffect);
  def(g, "Animation", Animation);
  def(g, "AnimationPlaybackEvent", AnimationPlaybackEvent);
  def(g, "CSSAnimation", CSSAnimation);
  def(g, "CSSTransition", CSSTransition);
  Object.defineProperty(g.Document.prototype, "timeline", {
    get: function timeline() { return timelineOf(this); }, enumerable: true, configurable: true,
  });
  var E = g.Element.prototype;
  def(E, "animate", function animate(frames, options) {
    var eff = new KeyframeEffect(this, frames, options);
    var tl = options && typeof options === "object" && options.timeline !== undefined ? options.timeline : timelineOf(this.ownerDocument || g.document);
    var a = new Animation(eff, tl);
    if (options && typeof options === "object" && options.id !== undefined) a.id = options.id;
    a.play();
    return a;
  });
  // flush brings styles up to date (starting the transitions a change
  // to them would), as getAnimations does.
  var computedStyle = g.getComputedStyle;
  function flush(el) {
    if (el && computedStyle) try { computedStyle.call(g, el).getPropertyValue("opacity"); } catch (e) {}
  }
  def(E, "getAnimations", function getAnimations(options) {
    var el = this, sub = options && options.subtree;
    flush(el);
    return animationsOf(function (t, pseudo) { return t === el && (sub || pseudo === null) || sub && t !== el && el.contains(t); });
  });
  def(g.Document.prototype, "getAnimations", function getAnimations() {
    var d = this;
    flush(d.documentElement);
    return animationsOf(function (t) { return t.isConnected && t.getRootNode() === d; });
  });
})(globalThis);
