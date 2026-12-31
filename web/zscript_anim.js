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
    currentTime: [function () { var s = slot(this, $$tl); return s.prog ? percent(tlNow(this)) : now() - s.origin; }],
    duration: [function () { return slot(this, $$tl).prog ? percent(100) : null; }],
  });
  class DocumentTimeline extends AnimationTimeline {
    constructor(options) {
      var o = options == null ? {} : options;
      var self = Object.create(new.target.prototype);
      self[$$tl] = { origin: Number(o.originTime) || 0 };
      return self;
    }
  }
  // Scroll and view timelines: the engine takes their times, percentages,
  // once a frame. prog: one is; id: the engine's for it.
  var axes = { block: 1, inline: 1, x: 1, y: 1 }, progressObjects = new Map();
  function progressState(tl) { return JSON.parse(host.timelineState(tl[$$tl].id)[0]); }
  // (another window's is one too)
  function isTimeline(tl) { return tl instanceof AnimationTimeline || Object.prototype.toString.call(tl) === "[object DocumentTimeline]"; }
  function isProg(tl) { return !!(tl && tl[$$tl] && tl[$$tl].prog); } // (another window's has none)
  function percent(v) { return v === null ? null : new g.CSSUnitValue(v, "percent"); }
  function px(v) { return new g.CSSUnitValue(v, "px"); }
  class ScrollTimeline extends AnimationTimeline {
    constructor() {
      var options = arguments[0], o = options == null ? {} : options, fail = "Failed to construct 'ScrollTimeline': Failed to read the '";
      var axis = o.axis === undefined ? "block" : String(o.axis), src = o.source;
      if (!axes[axis]) throw new TypeError(fail + "axis' property from 'ScrollTimelineOptions': The provided value '" + axis + "' is not a valid enum value of type ScrollAxis.");
      if (src === undefined) src = g.document.scrollingElement;
      else if (src !== null && !(src instanceof g.Element)) throw new TypeError(fail + "source' property from 'ScrollTimelineOptions': Failed to convert value to 'Element'.");
      var self = Object.create(new.target.prototype);
      self[$$tl] = { prog: true, id: host.newTimeline(false, src, axis, "") };
      progressObjects.set(self[$$tl].id, self);
      return self;
    }
  }
  accessors(ScrollTimeline, {
    source: [function () { return host.timelineState(slot(this, $$tl).id, true)[1]; }],
    axis: [function () { slot(this, $$tl); return progressState(this).axis; }],
  });
  function insetOf(v) {
    var one = function (x) {
      if (typeof x === "string") return x;
      if (x instanceof g.CSSStyleValue) return String(x);
      throw new TypeError("Failed to construct 'ViewTimeline': Invalid inset");
    };
    if (v === undefined) return "auto";
    var s = Array.isArray(v) ? v.map(one).join(" ") : one(v);
    if (Array.isArray(v) && (v.length < 1 || v.length > 2) || !host.validInset(s)) throw new TypeError("Failed to construct 'ViewTimeline': Invalid inset");
    return s;
  }
  class ViewTimeline extends ScrollTimeline {
    constructor(options) {
      if (!arguments.length) throw new TypeError("Failed to construct 'ViewTimeline': 1 argument required, but only 0 present.");
      var o = options == null ? {} : options, fail = "Failed to construct 'ViewTimeline': Failed to read the '";
      var axis = o.axis === undefined ? "block" : String(o.axis), sub = o.subject === undefined ? null : o.subject;
      if (!axes[axis]) throw new TypeError(fail + "axis' property from 'ViewTimelineOptions': The provided value '" + axis + "' is not a valid enum value of type ScrollAxis.");
      if (sub !== null && !(sub instanceof g.Element)) throw new TypeError(fail + "subject' property from 'ViewTimelineOptions': Failed to convert value to 'Element'.");
      var self = Object.create(new.target.prototype);
      self[$$tl] = { prog: true, id: host.newTimeline(true, sub, axis, insetOf(o.inset)) };
      progressObjects.set(self[$$tl].id, self);
      return self;
    }
  }
  accessors(ViewTimeline, {
    subject: [function () { return host.timelineState(slot(this, $$tl).id, true)[2]; }],
    startOffset: [function () { slot(this, $$tl); var s = progressState(this); return s.now === null ? null : px(s.start); }],
    endOffset: [function () { slot(this, $$tl); var s = progressState(this); return s.now === null ? null : px(s.end); }],
  });
  // progressOf is the object for the engine's timeline id.
  function progressOf(id) {
    var t = progressObjects.get(id);
    if (!t) {
      var st = JSON.parse(host.timelineState(id)[0]);
      t = Object.create((st.view ? ViewTimeline : ScrollTimeline).prototype);
      t[$$tl] = { prog: true, id: id };
      progressObjects.set(id, t);
    }
    return t;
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
    if (tl && !s) {
      var t = tl.currentTime; // (another window's)
      return typeof t === "number" ? t : null;
    }
    return !s ? null : s.prog ? progressState(tl).now : now() - s.origin;
  }

  // ------------------------------------------------- AnimationPlaybackEvent --
  class AnimationPlaybackEvent extends Event {
    constructor(type, init) {
      super(type, init);
      var i = init || {};
      function time(v) { return v == null ? null : typeof v === "object" ? v : Number(v); }
      eventTimes.set(this, { currentTime: time(i.currentTime), timelineTime: time(i.timelineTime) });
    }
  }
  var eventTimes = new WeakMap();
  ["currentTime", "timelineTime"].forEach(function (k) {
    Object.defineProperty(AnimationPlaybackEvent.prototype, k, { get: Object.getOwnPropertyDescriptor({ get [k]() {
      var x = eventTimes.get(this);
      if (!x) throw new TypeError("Illegal invocation");
      return x[k];
    } }, k).get, enumerable: true, configurable: true });
  });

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
  // shownEasing is an easing as scripts read it (kept to its last digit).
  function shownEasing(v) { return v.startsWith("cubic-") ? host.easingText(v) : v; }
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
  // edge: its timeline is at an end (as the engine has it).
  function computed(t, local, rate, edge) {
    var dur = durOf(t), iters = t.iterations, active = activeOf(t), end = endOf(t);
    var out = { delay: t.delay, endDelay: t.endDelay, fill: t.fill === "auto" ? "none" : t.fill, iterationStart: t.iterationStart,
      iterations: iters, duration: dur, direction: t.direction, easing: t.easing, endTime: end, activeDuration: active,
      localTime: local, progress: null, currentIteration: null };
    if (local === null) return out;
    Object.defineProperty(out, "phase", { value: 0, writable: true }); // (not one of its keys)
    var fill = out.fill, before = Math.min(Math.max(t.delay, 0), end), activeEnd = Math.min(Math.max(t.delay + active, 0), end);
    var phase, at;
    if (edge && Math.abs(local - activeEnd) < 1e-3) local = activeEnd;
    else if (edge && Math.abs(local - before) < 1e-3) local = before;
    if (local < before || rate < 0 && local === before && !edge) {
      phase = out.phase = 0;
      if (fill !== "backwards" && fill !== "both") return out;
      at = Math.max(local - t.delay, 0);
    } else if (local > activeEnd || local === activeEnd && rate >= 0 && !edge) {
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
  var aStyle = null; // (a style, for the names it has)
  var notAnimated = { contain: 1, direction: 1, textCombineUpright: 1, textOrientation: 1, unicodeBidi: 1, willChange: 1,
    writingMode: 1, float: 1 };
  function animatable(k) {
    if (k.slice(0, 2) === "--" || k === "cssOffset") return true;
    if (!/^[a-zA-Z]+$/.test(k) || /^(animation|transition)/.test(k) || notAnimated[k]) return false;
    if (!aStyle && g.document) aStyle = g.document.createElement("i").style;
    return !aStyle || k in aStyle;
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
  // offsetOf is an offset given: null, a number, or {rangeName, offset},
  // a percentage of a view timeline's range.
  var rangeNames = { cover: 1, contain: 1, entry: 1, exit: 1, "entry-crossing": 1, "exit-crossing": 1, scroll: 1 };
  function offsetOf(v) {
    if (v === undefined || v === null) return null;
    var N = g.CSSNumericValue;
    if (N && (typeof v === "object" || typeof v === "string" && isNaN(Number(v)))) {
      var name = null, at = v;
      if (typeof v === "string") {
        var m = /^\s*([a-z-]+)\s+(?=[^\s])([^]*)$/i.exec(v);
        if (m) { name = m[1].toLowerCase(); at = m[2]; }
        try { at = N.parse(at); } catch (e) { throw new TypeError("timeline offset must be of the form [timeline-range-name] <percentage>"); }
      } else if (!(v instanceof N)) {
        name = String(v.rangeName);
        at = v.offset;
        if (!(at instanceof N)) throw new TypeError("Invalid timeline offset");
      }
      if (name !== null) {
        if (!rangeNames[name]) throw new TypeError("The provided value '" + name + "' is not a valid enum value of type TimelineRangeName.");
        return { rangeName: name, offset: at.to("percent") };
      }
      var t = at.type();
      v = t.percent ? at.to("percent").value / 100 : at.to("number").value;
    }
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
        if (f.offset === null || typeof f.offset === "object") return;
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
      if (f.offset === null || typeof f.offset === "object") return;
      if (f.offset < lastOff) throw new TypeError("Offsets must be monotonically non-decreasing.");
      lastOff = f.offset;
    });
    byOff.forEach(function (f) { delete f.computed; out.push(f); });
    return out;
  }
  // computedOffsets are the frames' offsets, missing ones spread evenly.
  // Those along a view timeline are where on(name, percent) has them
  // (null: nowhere).
  function computedOffsets(fs, on) {
    if (fs.some(function (f) { return f.offset !== null && typeof f.offset === "object"; })) {
      var plain = computedOffsets(fs.filter(function (f) { return f.offset === null || typeof f.offset !== "object"; })), next = 0;
      return fs.map(function (f) {
        if (f.offset === null || typeof f.offset !== "object") return plain[next++];
        return on ? on(f.offset.rangeName, f.offset.offset.value) : null;
      });
    }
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
        duration: t.duration, direction: t.direction, easing: shownEasing(t.easing) };
    }
    getComputedTiming() {
      var e = slot(this, $$e), a = e.anim;
      if (a) slot(a, $$s);
      if (!a || !isProg(a[$$s].timeline)) return computed(e.timing, a ? currentTime(a) : null, a ? a[$$s].rate : 1);
      var r = computed(timingOf(a), currentTime(a), a[$$s].rate, progressState(a[$$s].timeline).edge || endTime(a) === 0);
      r.delay = e.timing.delay;
      r.endDelay = e.timing.endDelay;
      ["duration", "activeDuration", "endTime", "localTime"].forEach(function (k) { r[k] = percent(r[k]); });
      return r;
    }
    updateTiming(t) {
      var e = slot(this, $$e), n = Object.assign({}, e.timing);
      timing(n, t === undefined ? {} : t, true);
      if (e.anim) fits(e.anim[$$s].timeline, n);
      e.timing = n;
      // (what a script set, the page's styles don't any more)
      if (e.css) for (var k in t) if (t[k] !== undefined) e.set[k] = true;
      if (e.anim) { finishedState(e.anim, false, false); changed(e.anim); }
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
      var e = slot(this, $$e);
      if (e.anim) slot(e.anim, $$s);
      var frames = e.frames, offs = computedOffsets(frames, e.anim && rangeOffset(e.anim));
      return frames.map(function (f, i) {
        var css = e.anim && e.anim[$$s].css, o = { offset: f.offset, easing: shownEasing(f.easing), composite: f.composite };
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
      if (e.css) e.set.composite = true;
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
        start: null, hold: null, rate: 1, auto: false, rangeStart: "normal", rangeEnd: "normal", pendingRate: null, pendingPlay: false, pendingPause: false, prev: null,
        replace: "active", name: "", handlers: {}, notified: false };
      if (s.timeline !== null && !isTimeline(s.timeline)) throw new TypeError("Failed to construct 'Animation': parameter 2 is not of type 'AnimationTimeline'.");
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
      var s = slot(this, $$s), was = s.pendingRate, stood = playState(this) === "paused";
      if (!s.timeline) throw new DOMException("Can't reverse an animation with no timeline", "InvalidStateError");
      s.pendingRate = 0 - effectiveRate(s);
      try {
        play(this, true);
      } catch (e) {
        s.pendingRate = was;
        throw e;
      }
      if (stood !== (playState(this) === "paused")) overrides(this);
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
      host.styleAll(t.style, function () { for (var p in vs) t.style.setProperty(p, vs[p]); });
    }
  }
  accessors(Animation, {
    id: [function () { return slot(this, $$s).name; }, function (v) { slot(this, $$s).name = String(v); }],
    effect: [function () { return slot(this, $$s).effect; }, function (v) { setEffect(this, v); }],
    timeline: [function () { return slot(this, $$s).timeline; }, function (v) { setTimeline(this, v); }],
    startTime: [function () { var s = slot(this, $$s); align(s); return timeOut(s, s.start); }, function (v) {
      var t = timeIn(slot(this, $$s), v, "startTime"), was = playState(this) === "paused";
      setStart(this, t);
      if (was !== (playState(this) === "paused")) overrides(this);
    }],
    currentTime: [function () { return timeOut(slot(this, $$s), currentTime(this)); }, function (v) { setCurrent(this, timeIn(slot(this, $$s), v, "currentTime")); }],
    rangeStart: [function () { return rangeOut(slot(this, $$s).rangeStart, false); }, function (v) { setRange(this, "rangeStart", v); }],
    rangeEnd: [function () { return rangeOut(slot(this, $$s).rangeEnd, true); }, function (v) { setRange(this, "rangeEnd", v); }],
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
      if (old.css) unstyle(old, true);
      old.anim = null;
    }
    if (eff) {
      var e = eff[$$e];
      if (e.anim && e.anim !== a) setEffect(e.anim, null);
      e.anim = a;
    }
    s.effect = eff;
    finishedState(a, false, false);
    changed(a);
  }

  // On a progress timeline times are percentages, of CSSUnitValues.
  function timeOut(s, v) { return isProg(s.timeline) ? percent(v) : v; }
  function timeIn(s, v, what) {
    if (v === null || v === undefined) return null;
    var fail = "Failed to set the '" + what + "' property on 'Animation': ", numeric = g.CSSNumericValue && v instanceof g.CSSNumericValue;
    if (isProg(s.timeline)) {
      if (!numeric) {
        if (!isFinite(Number(v))) throw new TypeError(fail + "The provided double value is non-finite.");
        throw new TypeError(fail + "Invalid " + what + ". Setting " + what + " using absolute time values is not supported for progress based animations.");
      }
      try { return v.to("percent").value; } catch (e) {
        throw new TypeError(fail + "Invalid " + what + ". CSSNumericValue must be a percentage for progress based animations.");
      }
    }
    if (numeric) {
      try { return v.to("ms").value; } catch (e) {}
      try { return v.to("number").value; } catch (e) {}
      throw new TypeError(fail + "Invalid " + what + ". CSSNumericValue must be either a number or a time value for time based animations.");
    }
    v = Number(v);
    if (!isFinite(v)) throw new TypeError(fail + "The provided double value is non-finite.");
    return v;
  }
  // An animation's range on its timeline: kept as CSS has it.
  function rangeOut(v, end) {
    if (v === "normal") return v;
    var r = host.timelineRange(v, end);
    return { rangeName: r[0], offset: g.CSSNumericValue.parse(r[1]) };
  }
  function rangeIn(v, end) {
    var bad = function () { return new TypeError("Invalid timeline range"); };
    if (v === null || v === undefined) v = {};
    if (typeof v === "object") {
      var name = v.rangeName === undefined ? "none" : String(v.rangeName), at = v.offset;
      if (name !== "none" && !rangeNames[name]) throw bad();
      if (at === undefined) at = percent(end ? 100 : 0);
      if (!(at instanceof g.CSSNumericValue)) throw bad();
      v = (name === "none" ? "" : name + " ") + at;
    } else if (typeof v !== "string") throw bad();
    var r = null;
    try { r = host.timelineRange(v, end); } catch (e) {}
    if (!r) throw bad();
    return r[0] === "normal" ? "normal" : (r[0] === "none" ? "" : r[0] + " ") + r[1];
  }
  function setRange(a, which, v) {
    var s = slot(a, $$s);
    s[which] = rangeIn(v, which === "rangeEnd");
    if (s.css) s.css[which] = true;
    if (isProg(s.timeline)) finishedState(a, false, false);
    changed(a);
  }
  function span(s) { return JSON.parse(host.timelineSpan(s.timeline[$$tl].id, s.rangeStart, s.rangeEnd)); }
  // rangeOffset gives where a percentage of a range is in a's own.
  function rangeOffset(a) {
    var s = a[$$s];
    if (!isProg(s.timeline) || !progressState(s.timeline).view) return null;
    return function (name, v) {
      var own = span(s), at = JSON.parse(host.timelineSpan(s.timeline[$$tl].id, name + " " + v + "%", "normal"))[0];
      return own[1] === own[0] ? null : (at - own[0]) / (own[1] - own[0]);
    };
  }
  // align: one that starts where its range does starts there still.
  function align(s) {
    if (s.auto && s.start !== null && isProg(s.timeline)) s.start = span(s)[effectiveRate(s) < 0 ? 1 : 0];
  }
  // timingOf is a's effect's timing, on a progress timeline made to fill
  // its range (as the engine's fitted).
  function timingOf(a) {
    var s = a[$$s], t = s.effect[$$e].timing;
    if (!isProg(s.timeline)) return t;
    var r = span(s), all = Math.max(0, r[1] - r[0]), n = Object.assign({}, t, { delay: 0, endDelay: 0, duration: 0 });
    if (t.iterations === Infinity) return n;
    if (typeof t.duration !== "number") {
      if (t.iterations > 0) n.duration = all / t.iterations;
      return n;
    }
    var whole = t.delay + t.duration * t.iterations + t.endDelay;
    if (whole > 0 && whole < Infinity) {
      n.delay = t.delay * all / whole;
      n.endDelay = t.endDelay * all / whole;
      n.duration = t.duration * all / whole;
    }
    return n;
  }
  // fits throws if timing t can't go by timeline tl.
  function fits(tl, t) {
    if (!isProg(tl)) return;
    if (t.iterations === Infinity) throw new TypeError("Effect iterations cannot be Infinity when used with Scroll Timelines");
    if (t.duration === "auto" && (t.delay || t.endDelay)) throw new DOMException("Effect duration \"auto\" with time-based delays is not yet implemented when used with Scroll Timelines", "NotSupportedError");
  }
  function setTimeline(a, tl) {
    var s = slot(a, $$s);
    if (tl === undefined) tl = null;
    if (tl !== null && !isTimeline(tl)) throw new TypeError("Failed to set the 'timeline' property on 'Animation': Failed to convert value to 'AnimationTimeline'.");
    if (tl === s.timeline) return;
    if (s.effect) fits(tl, s.effect[$$e].timing);
    var was = playState(a), ct = currentTime(a), end = endTime(a), from = isProg(s.timeline), to = isProg(tl);
    var progress = ct === null ? null : end === 0 || end === Infinity ? 0 : ct / end;
    var pausing = s.pendingPause;
    s.timeline = tl;
    if (s.css) s.css.timeline = true;
    if (to) {
      applyPendingRate(s);
      s.auto = true;
      s.start = null;
      if (was === "running" || was === "finished") {
        s.hold = null;
        if (!s.pendingPlay && !s.pendingPause) newReady(s);
        s.pendingPlay = true;
        s.pendingPause = false;
      } else if (was === "paused" && progress !== null) {
        s.hold = progress * endTime(a);
      }
    } else if (from) {
      s.auto = false;
      if (progress !== null) {
        silently(a, progress * endTime(a));
        if (was === "paused" && !pausing || tl === null) { s.hold = progress * endTime(a); s.start = null; }
      }
    }
    if (s.start !== null) s.hold = null;
    finishedState(a, false, false);
    changed(a);
  }

  function endTime(a) { return a[$$s].effect ? endOf(timingOf(a)) : 0; }
  // moving is a's time by its timeline, whatever it's held at.
  function moving(a) {
    var s = a[$$s], now = tlNow(s.timeline);
    align(s);
    return s.start === null || now === null ? null : (now - s.start) * s.rate;
  }
  function currentTime(a) {
    var s = a[$$s];
    align(s);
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
    if (rewind && isProg(s.timeline)) {
      // It goes from where its range starts, once it's known.
      var held = s.hold, pend = s.pendingPlay || s.pendingPause || playState(a) !== "paused";
      s.auto = true;
      s.start = null;
      s.hold = pend ? null : held;
      s.pendingPause = false;
      newReady(s);
      s.pendingPlay = true;
      finishedState(a, false, false);
      changed(a);
      return;
    }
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
    if (currentTime(a) === null && isProg(s.timeline)) {
      s.auto = true;
    } else if (currentTime(a) === null) {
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
    s.auto = false;
    if (s.hold !== null || s.start === null || now === null || s.rate === 0) s.hold = t;
    else s.start = now - t / s.rate;
    if (!s.timeline) s.start = null;
    s.prev = null;
  }
  function setCurrent(a, t) {
    var s = slot(a, $$s);
    if (t === null) {
      if (currentTime(a) !== null) throw new TypeError("Failed to set the 'currentTime' property on 'Animation': currentTime may not be changed from resolved to unresolved");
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
    s.auto = false;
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
    var s = a[$$s], end = endTime(a), now = tlNow(s.timeline), prog = isProg(s.timeline);
    var ct = !seeked && s.start !== null && now !== null ? moving(a) : currentTime(a);
    if (ct !== null && s.start !== null && !s.pendingPlay && !s.pendingPause) {
      if (s.rate > 0 && ct >= end) {
        s.hold = seeked ? ct : Math.max(s.prev === null ? end : s.prev, end);
      } else if (s.rate < 0 && ct <= 0) {
        s.hold = seeked ? ct : Math.min(s.prev === null ? 0 : s.prev, 0);
      } else if (s.rate !== 0 && now !== null && seeked && s.hold !== null) {
        s.start = now - s.hold / s.rate;
        s.hold = null;
      } else if (now !== null && s.rate !== 0) {
        s.hold = null; // (scrolled back from its end, or that's later now)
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
    events.push([a, "finish", timeOut(s, currentTime(a))]);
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
      duration: t.auto ? "auto" : t.duration, direction: t.direction, easing: t.easing };
  }
  // unstyle has an effect of a CSS animation go by the page's styles no
  // longer: its keyframes are those it had (bare: but for the ends that
  // were its element's own values).
  function unstyle(e, bare) {
    e.bare = bare;
    e.frames = e.frames;
    e.css = false;
  }
  function cssObject(info, target) {
    var a = cssObjects.get(info.id);
    if (a) { sync(a); return a; }
    var eff = new KeyframeEffect(target, null), e = eff[$$e];
    e.pseudo = info.pseudo || null;
    e.timing = cssTiming(info.timing);
    e.composite = info.timing.composite || "replace";
    // css: it goes by the page's styles, but for what a script set.
    e.css = true;
    e.set = {};
    Object.defineProperty(e, "frames", { configurable: true, enumerable: true,
      get: function () {
        return (JSON.parse(host.cssAnimFrames(info.id, !!e.bare)) || []).map(function (f) {
          var props = {};
          for (var p in f.props) props[p === "float" ? "cssFloat" : p === "offset" ? "cssOffset" : p.slice(0, 2) === "--" ? p : p.replace(/^-/, "").replace(/-([a-z])/g, function (m, c) { return c.toUpperCase(); })] = f.props[p];
          return { offset: f.range ? { rangeName: f.range, offset: percent(f.offset * 100) } : f.offset, easing: f.easing, composite: f.composite, props: props };
        });
      },
      set: function (v) { Object.defineProperty(e, "frames", { value: v, writable: true, configurable: true, enumerable: true }); } });
    a = new Animation(null, timelineOf(g.document));
    Object.setPrototypeOf(a, (info.trans ? CSSTransition : CSSAnimation).prototype);
    var s = a[$$s];
    s.effect = eff;
    e.anim = a;
    cssTimeline(s, info, info.timing);
    // mine: it goes as this says; ignore: animation-play-state no longer
    // counts; over: the engine's is no more; target and pseudo: whose it
    // is, whatever its effect is on.
    s.css = { id: info.id, name: info.name, rev: info.rev, play: info.play, mine: false, ignore: false, over: false,
      target: target, pseudo: e.pseudo };
    cssObjects.set(info.id, a);
    live.add(a);
    takeState(a, info);
    schedule();
    return a;
  }
  // cssTimeline gives s the timeline and range the page's styles do, but
  // what a script has set.
  function cssTimeline(s, st, t) {
    var c = s.css || {};
    if (!c.timeline) {
      var id = st.tl || 0;
      var tl = id > 0 ? progressOf(id) : id < 0 ? null : timelineOf(g.document);
      if (!s.css || tl !== s.timeline) {
        s.timeline = tl;
        s.auto = id > 0;
        s.pendingPlay = id < 0; // (it waits for one)
      }
    }
    if (t && !c.rangeStart) s.rangeStart = t.rangeStart || "normal";
    if (t && !c.rangeEnd) s.rangeEnd = t.rangeEnd || "normal";
  }
  // overrides: a script plays or pauses it, whatever animation-play-state
  // says from here on.
  function overrides(a) {
    var c = a[$$s].css;
    if (!c) return;
    c.ignore = true;
    if (!c.mine && !c.over) changed(a);
  }
  // takeState has a go as the engine says it does.
  function takeState(a, st) {
    var s = a[$$s];
    s.start = st.start;
    s.hold = st.hold;
    s.css.fresh = st.fresh;
    if (st.fresh) {
      if (!s.pendingPlay && !s.pendingPause) newReady(s);
      s.pendingPlay = !st.pause;
      s.pendingPause = st.pause;
    } else if ((s.pendingPlay || s.pendingPause) && (s.timeline || st.start !== null)) {
      s.pendingPlay = s.pendingPause = false;
      resolveReady(a);
    }
    finishedState(a, false, false);
  }
  function sync(a) {
    var s = a[$$s], c = s && s.css;
    if (!c || c.over || syncing) return;
    syncing = true;
    try {
      var st = JSON.parse(host.cssAnimNow(c.id) || "null");
      if (!st || st.gone || st.done) {
        var ge = s.effect && s.effect[$$e];
        if (ge && ge.css) unstyle(ge, true);
        end(c);
        host.cssAnimForget(c.id);
        if (!st || st.gone) cancel(a);
        else {
          if (s.pendingPlay || s.pendingPause) takeState(a, st);
          finishedState(a, false, false);
        }
        return;
      }
      if (st.rev === c.rev) return;
      c.rev = st.rev;
      var e = s.effect && s.effect[$$e];
      if (e && e.css && st.timing) {
        var t = cssTiming(st.timing);
        for (var k in t) if (!e.set[k]) e.timing[k] = t[k];
        if (!e.set.composite) e.composite = st.timing.composite || "replace";
      }
      cssTimeline(s, st, st.timing);
      var flipped = st.play !== c.play;
      c.play = st.play;
      if (!c.mine) {
        takeState(a, st);
      } else {
        if (playState(a) === "idle") return;
        finishedState(a, false, false);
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
      // Its effect on another element, or once the page has it no more, is
      // stepped as a script's own is.
      var c = s.css, away = !none && !!e && !!e.target && (c.over || e.target !== c.target || e.pseudo !== c.pseudo);
      if (!c.over) {
        c.mine = true;
        host.cssAnimSet(c.id, none ? "" : JSON.stringify(spec(a, e, away)));
      }
      if (away) host.animSet(e.target, e.pseudo || "", s.id, JSON.stringify(spec(a, e, false, true)));
      else if (c.away && e && e.target) host.animDrop(e.target, e.pseudo || "", s.id);
      c.away = away;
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
  // spec is what the engine is told of a: elsewhere, its effect is on
  // another element; all, its keyframes too if they're the page's.
  function spec(a, e, elsewhere, all) {
    var s = a[$$s], none = !e || !e.target;
    if (none) e = { timing: defaultTiming(), frames: [], composite: "replace" };
    var t = e.timing, own = !(e.css && !e.framed) || !!all, frames = own ? e.frames : [], offs = computedOffsets(frames, function () { return 0; });
    align(s);
    return {
      own: own, noEffect: none, elsewhere: !!elsewhere,
      frames: frames.map(function (f, i) {
        var css = [];
        for (var p in f.props) css.push(cssProp(p) + ": " + f.props[p]);
        var named = f.offset !== null && typeof f.offset === "object";
        return { offset: named ? f.offset.offset.value / 100 : offs[i], range: named ? f.offset.rangeName : "", easing: f.easing, css: css.join("; "), composite: f.composite };
      }),
      timing: { delay: t.delay, endDelay: t.endDelay, duration: Math.min(durOf(t), 1e200), iterations: t.iterations === Infinity ? 0 : t.iterations,
        auto: typeof t.duration !== "number", infinite: t.iterations === Infinity, iterationStart: t.iterationStart, direction: t.direction, fill: t.fill, easing: t.easing },
      start: s.timeline ? s.start : null, hold: s.hold, rate: s.rate, composite: e.composite,
      tl: isProg(s.timeline) ? s.timeline[$$tl].id : 0, auto: s.auto, rangeStart: s.rangeStart, rangeEnd: s.rangeEnd,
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
    if (!ticking) return; // (this frame's was as it began)
    ticking = false;
    taskNow = host.animNow();
    queueMicrotask(function () { taskNow = null; });
    var frameTime = taskNow;
    live.forEach(function (a) {
      var s = a[$$s];
      if (s.css) {
        sync(a);
        if (!s.css.mine && !s.css.over) { finishedState(a, false, false); return; }
      }
      if (s.pendingPlay) {
        var tl = tlNow(s.timeline);
        if (tl === null && s.auto && isProg(s.timeline)) {
          s.start = 0; // (waiting for a time, it's known where it starts)
          align(s);
        }
        if (tl !== null) {
          s.pendingPlay = false;
          if (s.auto && isProg(s.timeline)) {
            applyPendingRate(s);
            s.start = 0;
            s.hold = null;
            align(s);
          }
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
        if (isProg(s.timeline)) {
          if (tl2 === null) return; // (till it has a time)
          if (s.start === null && s.hold === null) { s.start = 0; align(s); }
        }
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
      var ev = new AnimationPlaybackEvent(typ, { currentTime: x[2], timelineTime: timeOut(a[$$s], isProg(a[$$s].timeline) ? tlNow(a[$$s].timeline) : frameTime) });
      if (host.trust) host.trust(ev);
      var h = a[$$s].handlers[typ];
      if (h) {
        try { h.call(a, ev); } catch (e) { g.reportError ? g.reportError(e) : setTimeout(function () { throw e; }); }
      }
      dispatch.call(a, ev);
    });
    live.forEach(function (a) {
      var s = a[$$s];
      if (!s.timeline || isProg(s.timeline)) { // (scheduled as that moves: onTimelines)
        if (s.css && s.css.fresh && !s.css.mine) schedule();
        return;
      }
      if (s.pendingPlay || s.pendingPause || playState(a) === "running") schedule();
    });
  }
  if (host.onTimelines) host.onTimelines(schedule);
  if (host.onFrame) host.onFrame(tick);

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
    if (!s.timeline || isProg(s.timeline)) return true;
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
      if (a[$$s].css) sync(a); // (one that's gone, say)
      if (want(a) && css.indexOf(a) < 0) out.push(a);
    });
    return css.concat(out.sort(function (x, y) { return x[$$s].id - y[$$s].id; }));
  }

  def(g, "AnimationTimeline", AnimationTimeline);
  def(g, "DocumentTimeline", DocumentTimeline);
  if (host.newTimeline) {
    def(g, "ScrollTimeline", ScrollTimeline);
    def(g, "ViewTimeline", ViewTimeline);
  }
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
    fits(tl, eff[$$e].timing);
    var a = new Animation(eff, tl);
    if (options && typeof options === "object") {
      if (options.rangeStart !== undefined) a[$$s].rangeStart = rangeIn(options.rangeStart, false);
      if (options.rangeEnd !== undefined) a[$$s].rangeEnd = rangeIn(options.rangeEnd, true);
    }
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
