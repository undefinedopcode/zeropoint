// Media capture (https://w3c.github.io/mediacapture-main/):
// navigator.mediaDevices (getUserMedia, enumerateDevices), MediaStream,
// MediaStreamTrack and their events, OverconstrainedError. The devices,
// their pictures and sound, and the say over who may use them are the
// engine's (web/capture.go), reached through capture(op, ...args); this
// side has the tracks' settings, and picks them by the constraints (the
// spec's SelectSettings). Media elements play streams through the
// prelude's streamHooks. Run after the prelude, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!host.capture || typeof g.document === "undefined") return;
  var call = host.capture;
  var EventTarget = g.EventTarget, Event = g.Event, DOMException = g.DOMException, Promise = g.Promise;
  var $ = host.priv("capture");
  var dispatch = EventTarget.prototype.dispatchEvent;

  // ------------------------------------------------------------ helpers --
  function iface(name, f, parent) {
    Object.defineProperty(f, "name", { value: name, configurable: true });
    if (parent) {
      Object.setPrototypeOf(f.prototype, parent.prototype);
      Object.setPrototypeOf(f, parent);
    }
    Object.defineProperty(f.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(f, "prototype", { writable: false });
    Object.defineProperty(g, name, { value: f, writable: true, configurable: true, enumerable: false });
  }
  function def(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function ro(o, name, get) { acc(o, name, get); }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || kind && !s[kind]) throw new TypeError("Illegal invocation");
    return s;
  }
  function needNew(nt, name) { if (!nt) throw new TypeError("Failed to construct '" + name + "': Please use the 'new' operator, this DOM object constructor cannot be called as a function."); }
  function illegal() { throw new TypeError("Illegal constructor"); }
  function handler(proto, name) {
    var slot = host.priv("on" + name);
    acc(proto, "on" + name, function () { return this[slot] || null; }, function (f) {
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  }
  function uuid() {
    if (g.crypto && g.crypto.randomUUID) return g.crypto.randomUUID();
    return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, function (c) {
      var r = Math.random() * 16 | 0;
      return (c === "x" ? r : r & 3 | 8).toString(16);
    });
  }
  function copy(o) {
    if (Array.isArray(o)) return o.map(copy);
    if (o === null || typeof o !== "object") return o;
    var r = {};
    Object.keys(o).forEach(function (k) { if (o[k] !== undefined) r[k] = copy(o[k]); });
    return r;
  }
  function permDenied() { return new DOMException("Permission denied", "NotAllowedError"); }

  // ------------------------------------------------- OverconstrainedError --
  function OverconstrainedError(constraint, message) {
    needNew(new.target, "OverconstrainedError");
    var e = Reflect.construct(DOMException, [message === undefined ? "" : String(message), "OverconstrainedError"], new.target);
    Object.defineProperty(e, $, { value: { constraint: String(constraint) } });
    return e;
  }
  iface("OverconstrainedError", OverconstrainedError, DOMException);
  ro(OverconstrainedError.prototype, "constraint", function () { return st(this).constraint; });
  function overconstrained(c) { return new OverconstrainedError(c, "Constraints could be not satisfied."); }

  // -------------------------------------------------------- the devices --
  // devices(): the engine's, as this origin sees them: {kind, id,
  // label, group, facing, modes: [[w, h, fps]...], rate, channels}
  function devices() {
    return call("devices").map(function (d) {
      return { kind: d[0], id: d[1], label: d[2], group: d[3], facing: d[4], modes: d[5], rate: d[6], channels: d[7] };
    });
  }
  var kindPerm = { videoinput: "camera", audioinput: "microphone", audiooutput: "microphone" };
  // exposed: whether the page may see a kind's devices (it's captured
  // from one: the spec's [[canExposeCameraInfo]] and
  // [[canExposeMicrophoneInfo]]; speakers go with microphones)
  var capturing = { videoinput: 0, audioinput: 0 }, captured = { videoinput: false, audioinput: false };
  function exposed(kind) { return captured[kind === "audiooutput" ? "audioinput" : kind]; }

  // caps: what a device can do, as getCapabilities says
  function caps(d) {
    if (d.kind === "videoinput") {
      var W = 0, H = 0, F = 0;
      d.modes.forEach(function (m) { W = Math.max(W, m[0]); H = Math.max(H, m[1]); F = Math.max(F, m[2]); });
      return {
        aspectRatio: { max: W, min: 1 / H }, deviceId: d.id, facingMode: d.facing ? [d.facing] : [],
        frameRate: { max: F, min: 1 }, groupId: d.group, height: { max: H, min: 1 },
        resizeMode: ["none", "crop-and-scale"], width: { max: W, min: 1 }
      };
    }
    return {
      autoGainControl: [false], channelCount: { max: d.channels, min: 1 }, deviceId: d.id,
      echoCancellation: [false], groupId: d.group, latency: { max: 0.01, min: 0.01 },
      noiseSuppression: [false], sampleRate: { max: d.rate, min: d.rate }, sampleSize: { max: 16, min: 16 },
      voiceIsolation: [false]
    };
  }

  // ------------------------------------------------------ constraints --
  var videoKeys = ["width", "height", "aspectRatio", "frameRate", "facingMode", "resizeMode", "deviceId", "groupId"];
  var audioKeys = ["sampleRate", "sampleSize", "channelCount", "echoCancellation", "autoGainControl", "noiseSuppression",
    "voiceIsolation", "latency", "deviceId", "groupId"];
  var numKeys = { width: 1, height: 1, aspectRatio: 1, frameRate: 1, sampleRate: 1, sampleSize: 1, channelCount: 1, latency: 1 };
  var boolKeys = { echoCancellation: 1, autoGainControl: 1, noiseSuppression: 1, voiceIsolation: 1 };
  // (in the order a failure's blamed on: what picks the device, then
  // its mode, then the rest)
  var supported = ["deviceId", "groupId", "facingMode", "resizeMode", "width", "height", "aspectRatio", "frameRate",
    "sampleRate", "sampleSize", "channelCount", "echoCancellation", "autoGainControl", "noiseSuppression", "voiceIsolation", "latency"];

  // norm: a constraint set as {key: {exact, min, max, ideal}} (strings'
  // exact and ideal arrays); in an advanced set, a bare value is exact
  function norm(set, advanced) {
    var out = {};
    if (set === null || typeof set !== "object") return out;
    supported.forEach(function (k) {
      var v = set[k];
      if (v === undefined) return;
      var c = {};
      if (numKeys[k]) {
        if (typeof v === "object" && v !== null) {
          ["exact", "min", "max", "ideal"].forEach(function (p) { if (v[p] !== undefined) c[p] = +v[p]; });
        } else c[advanced ? "exact" : "ideal"] = +v;
      } else if (boolKeys[k]) {
        if (typeof v === "object" && v !== null) {
          if (v.exact !== undefined) c.exact = !!v.exact;
          if (v.ideal !== undefined) c.ideal = !!v.ideal;
        } else c[advanced ? "exact" : "ideal"] = !!v;
      } else {
        var list = function (x) { return Array.isArray(x) ? x.map(String) : [String(x)]; };
        if (typeof v === "object" && v !== null && !Array.isArray(v)) {
          if (v.exact !== undefined) c.exact = list(v.exact);
          if (v.ideal !== undefined) c.ideal = list(v.ideal);
        } else c[advanced ? "exact" : "ideal"] = list(v);
      }
      out[k] = c;
    });
    return out;
  }
  function required(c) { return c.exact !== undefined || c.min !== undefined || c.max !== undefined; }

  // dist: a constraint's fitness distance for a setting (undefined: the
  // device has no such setting)
  function dist(k, c, v) {
    if (v === undefined) return required(c) ? Infinity : 0;
    if (numKeys[k]) {
      var eps = k === "aspectRatio" || k === "frameRate" || k === "latency" ? 1e-6 : 0;
      if (c.exact !== undefined && Math.abs(v - c.exact) > eps) return Infinity;
      if (c.min !== undefined && v < c.min - eps) return Infinity;
      if (c.max !== undefined && v > c.max + eps) return Infinity;
      if (c.ideal === undefined || Math.abs(v - c.ideal) <= eps) return 0;
      return Math.abs(v - c.ideal) / Math.max(Math.abs(v), Math.abs(c.ideal));
    }
    if (boolKeys[k]) {
      if (c.exact !== undefined && v !== c.exact) return Infinity;
      return c.ideal === undefined || v === c.ideal ? 0 : 1;
    }
    if (c.exact !== undefined && c.exact.indexOf(v) < 0) return Infinity;
    return c.ideal === undefined || c.ideal.indexOf(v) >= 0 ? 0 : 1;
  }
  // fitness: a set's distance for a candidate's settings
  // (constraints of the other kind's don't count)
  function fitness(set, cand, keys) {
    var sum = 0;
    for (var k in set) if (keys.indexOf(k) >= 0) sum += dist(k, set[k], cand.s[k]);
    return sum;
  }

  // candidates: the settings a device may be given, for the sets asked
  // for: each mode as it is, and cropped and scaled to what's asked
  function candidates(d, sets) {
    var out = [];
    if (d.kind === "audioinput") {
      var base = { deviceId: d.id, groupId: d.group, sampleRate: d.rate, sampleSize: 16, echoCancellation: false,
        autoGainControl: false, noiseSuppression: false, voiceIsolation: false, latency: 0.01 };
      for (var ch = d.channels; ch >= 1; ch--) {
        var s = copy(base);
        s.channelCount = ch;
        out.push({ d: d, s: s });
      }
      return out;
    }
    d.modes.forEach(function (m) {
      var W = m[0], H = m[1], F = m[2];
      function make(w, h, fps, resize) {
        var s = { deviceId: d.id, groupId: d.group, width: w, height: h, aspectRatio: w / h, frameRate: fps, resizeMode: resize };
        if (d.facing) s.facingMode = d.facing;
        out.push({ d: d, s: s, mode: m });
      }
      make(W, H, F, "none");
      sets.forEach(function (set) {
        function target(c, dflt, hi) {
          var v = !c ? dflt : c.exact !== undefined ? c.exact : c.ideal !== undefined ? c.ideal : dflt;
          if (v === null) return null;
          if (c && c.min !== undefined) v = Math.max(v, c.min);
          if (c && c.max !== undefined) v = Math.min(v, c.max);
          return Math.min(v, hi);
        }
        var ar = set.aspectRatio && (set.aspectRatio.exact !== undefined ? set.aspectRatio.exact : set.aspectRatio.ideal);
        var w = target(set.width, null, W), h = target(set.height, null, H);
        if (w === null && h === null) {
          h = Math.min(480, H);
          w = ar ? h * ar : Math.min(640, W);
          if (w > W) { w = W; h = ar ? W / ar : h; }
        } else if (w === null) w = ar ? h * ar : h * W / H;
        else if (h === null) h = ar ? w / ar : w * H / W;
        // (what was made up keeps within what was asked, keeping its
        // shape)
        var bound = function (c, v) {
          if (c && c.min !== undefined) v = Math.max(v, c.min);
          if (c && c.max !== undefined) v = Math.min(v, c.max);
          return v;
        };
        var bw = bound(set.width, w);
        if (bw !== w) { if (!set.height) h = h * bw / w; w = bw; }
        var bh = bound(set.height, h);
        if (bh !== h) { if (!set.width) w = w * bh / h; h = bh; }
        w = Math.round(Math.min(Math.max(w, 1), W));
        h = Math.round(Math.min(Math.max(h, 1), H));
        var fps = target(set.frameRate, Math.min(30, F), F);
        fps = Math.max(1, fps);
        make(w, h, fps, "crop-and-scale");
      });
    });
    return out;
  }

  // The defaults, for what's not asked for (ties go to them, and to a
  // mode as it is).
  var defaults = norm({ width: 640, height: 480, frameRate: 30, channelCount: 1 });

  // select: the device and settings for a kind, by constraints (basic
  // and advanced sets), among devs: {cand} or {failed: constraint}
  function select(devs, kind, cs) {
    var keys = kind === "videoinput" ? videoKeys : audioKeys;
    var basic = norm(cs), adv = Array.isArray(cs && cs.advanced) ? cs.advanced.map(function (a) { return norm(a, true); }) : [];
    // (IDs longer than any are: none matches, as Chrome has it)
    for (var lk in basic) {
      var lc = basic[lk];
      if (Array.isArray(lc.exact || lc.ideal) && (lc.exact || []).concat(lc.ideal || []).some(function (x) { return x.length > 500; })) return { failed: lk };
    }
    var cands = [];
    devs.forEach(function (d) { if (d.kind === kind) cands = cands.concat(candidates(d, [basic].concat(adv))); });
    var ok = cands.filter(function (c) { c.f = fitness(basic, c, keys); return c.f < Infinity; });
    if (!ok.length) {
      // (the first required constraint, in order, that leaves none that
      // meet those before it)
      var left = cands, one = {};
      for (var k in basic) {
        if (!required(basic[k]) || keys.indexOf(k) < 0) continue;
        one[k] = basic[k];
        left = left.filter(function (c) { return fitness(one, c, keys) < Infinity; });
        if (!left.length) return { failed: k };
      }
      return { failed: "" };
    }
    adv.forEach(function (set) {
      var some = ok.filter(function (c) { return fitness(set, c, keys) < Infinity; });
      if (some.length) ok = some;
    });
    var dflt = {};
    for (var k2 in defaults) if (!basic[k2]) dflt[k2] = defaults[k2];
    ok.forEach(function (c) { c.f += 0.001 * fitness(dflt, c, keys) + (c.s.resizeMode === "crop-and-scale" ? 1e-6 : 0); });
    ok.sort(function (a, b) { return a.f - b.f; });
    return { cand: ok[0] };
  }

  // checkConstraints: what's not a MediaTrackConstraints throws
  function checkConstraints(c, what) {
    if (c === undefined || c === null || typeof c === "boolean") return;
    if (typeof c !== "object") throw new TypeError("Failed to execute '" + what + "': The provided value is not of type 'MediaTrackConstraints'.");
    if (c.advanced !== undefined && (typeof c.advanced !== "object" || c.advanced === null || typeof c.advanced[Symbol.iterator] !== "function")) {
      throw new TypeError("Failed to execute '" + what + "': The provided value cannot be converted to a sequence.");
    }
  }

  // ---------------------------------------------------- MediaStreamTrack --
  var tracks = new Map(); // (the engine's id → the track)
  function MediaStreamTrack() { illegal(); }
  iface("MediaStreamTrack", MediaStreamTrack, EventTarget);
  var TP = MediaStreamTrack.prototype;
  function newTrack(id, d, cand, constraints) {
    var t = Object.create(TP);
    EventTarget.call(t);
    Object.defineProperty(t, $, { value: {
      track: true, id: id, uuid: uuid(), kind: d.kind === "videoinput" ? "video" : "audio", label: d.label, d: d,
      settings: cand.s, mode: cand.mode, constraints: constraints, enabled: true, state: "live", hint: ""
    } });
    tracks.set(id, t);
    capturing[d.kind]++;
    return t;
  }
  function ended(s) {
    if (s.state === "ended") return;
    s.state = "ended";
    if (!s.d.graph) capturing[s.d.kind]--;
    tracks.delete(s.id);
    call("stop", s.id);
    if (s.streams) s.streams.forEach(function (ms) { checkEnded(ms); });
  }
  ro(TP, "kind", function () { return st(this, "track").kind; });
  ro(TP, "id", function () { return st(this, "track").uuid; });
  ro(TP, "label", function () { return st(this, "track").label; });
  acc(TP, "enabled", function () { return st(this, "track").enabled; }, function (v) {
    var s = st(this, "track");
    s.enabled = !!v;
    if (s.state === "live") call("enable", s.id, s.enabled);
  });
  ro(TP, "muted", function () { return !!st(this, "track").muted; });
  ro(TP, "readyState", function () { return st(this, "track").state; });
  acc(TP, "contentHint", function () { return st(this, "track").hint; }, function (v) {
    var s = st(this, "track");
    v = String(v);
    var ok = s.kind === "video" ? ["", "motion", "detail", "text"] : ["", "speech", "speech-recognition", "music"];
    if (ok.indexOf(v) >= 0) s.hint = v;
  });
  handler(TP, "mute");
  handler(TP, "unmute");
  handler(TP, "ended");
  def(TP, "stop", function stop() { ended(st(this, "track")); });
  def(TP, "clone", function clone() {
    var s = st(this, "track");
    var id = s.state === "live" ? call("clone", s.id) : 0;
    var t = Object.create(TP);
    EventTarget.call(t);
    var c = { track: true, id: id, uuid: uuid(), kind: s.kind, label: s.label, d: s.d, settings: copy(s.settings), mode: s.mode,
      constraints: copy(s.constraints), enabled: s.enabled, state: id ? "live" : "ended", hint: s.hint };
    Object.defineProperty(t, $, { value: c });
    if (id) { tracks.set(id, t); if (!s.d.graph) capturing[s.d.kind]++; }
    return t;
  });
  def(TP, "getCapabilities", function getCapabilities() { var d = st(this, "track").d; return d.graph ? {} : caps(d); });
  def(TP, "getConstraints", function getConstraints() {
    var c = st(this, "track").constraints;
    return c && typeof c === "object" ? copy(c) : {};
  });
  def(TP, "getSettings", function getSettings() {
    var s = st(this, "track");
    var r = copy(s.settings);
    if (s.state === "ended") {
      // (only what's the device's own)
      var keep = {};
      ["deviceId", "facingMode", "groupId"].forEach(function (k) { if (r[k] !== undefined) keep[k] = r[k]; });
      return keep;
    }
    if (s.kind === "video") r.aspectRatio = Math.round(r.aspectRatio * 1e4) / 1e4;
    return r;
  });
  def(TP, "applyConstraints", function applyConstraints(c) {
    var t = this;
    return new Promise(function (resolve, reject) {
      var s = st(t, "track");
      checkConstraints(c, "applyConstraints' on 'MediaStreamTrack");
      if (c === undefined || c === null) c = {};
      if (s.state === "ended" || s.d.graph) { resolve(); return; }
      var r = select([s.d], s.d.kind, c);
      if (!r.cand) { reject(overconstrained(r.failed)); return; }
      try {
        apply(s, r.cand);
      } catch (e) { reject(e); return; }
      s.constraints = copy(c);
      resolve();
    });
  });
  // apply: a track takes new settings (and a camera's track perhaps
  // another mode)
  function apply(s, cand) {
    if (s.kind === "video") {
      if (cand.mode !== s.mode) { call("mode", s.id, cand.mode[0], cand.mode[1], cand.mode[2]); s.mode = cand.mode; }
      call("size", s.id, cand.s.width, cand.s.height, cand.s.frameRate < cand.mode[2] ? cand.s.frameRate : 0);
    }
    s.settings = cand.s;
  }

  // the engine says a track's device has gone
  host.captureHook(function (kind, id, data) {
    if (kind === "perm") { var f = requests.get(id); if (f) { requests.delete(id); f(data); } return; }
    if (kind === "ended") {
      var t = tracks.get(id);
      if (!t) return;
      ended(st(t));
      t.dispatchEvent(new Event("ended"));
    }
  });

  // ----------------------------------------------------- MediaStreamTrackEvent --
  function MediaStreamTrackEvent(type, init) {
    needNew(new.target, "MediaStreamTrackEvent");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'MediaStreamTrackEvent': 2 arguments required, but only " + arguments.length + " present.");
    if (init === null || typeof init !== "object" || !("track" in init)) throw new TypeError("Failed to construct 'MediaStreamTrackEvent': Failed to read the 'track' property from 'MediaStreamTrackEventInit': Required member is undefined.");
    if (!(init.track instanceof MediaStreamTrack)) throw new TypeError("Failed to construct 'MediaStreamTrackEvent': Failed to read the 'track' property from 'MediaStreamTrackEventInit': Failed to convert value to 'MediaStreamTrack'.");
    var e = Reflect.construct(Event, [type, init], new.target);
    Object.defineProperty(e, $, { value: { event: true, track: init.track } });
    return e;
  }
  iface("MediaStreamTrackEvent", MediaStreamTrackEvent, Event);
  ro(MediaStreamTrackEvent.prototype, "track", function () { return st(this, "event").track; });

  // ----------------------------------------------------------- MediaStream --
  function MediaStream(arg) {
    needNew(new.target, "MediaStream");
    var self = Reflect.construct(EventTarget, [], new.target);
    var list = [];
    if (arg !== undefined) {
      if (arg instanceof MediaStream) list = st(arg, "stream").tracks.slice();
      else if (arg !== null && typeof arg === "object" && typeof arg[Symbol.iterator] === "function") {
        Array.from(arg).forEach(function (t) {
          if (!(t instanceof MediaStreamTrack)) throw new TypeError("Failed to construct 'MediaStream': Failed to convert value to 'MediaStreamTrack'.");
          if (list.indexOf(t) < 0) list.push(t);
        });
      } else throw new TypeError("Failed to construct 'MediaStream': The provided value cannot be converted to a sequence.");
    }
    Object.defineProperty(self, $, { value: { stream: true, uuid: uuid(), tracks: list } });
    list.forEach(function (t) { inStream(t, self, true); });
    return self;
  }
  iface("MediaStream", MediaStream, EventTarget);
  var SP = MediaStream.prototype;
  // graphStream(id, rate): a MediaStream of a Web Audio graph's track
  // (a MediaStreamAudioDestinationNode's)
  Object.defineProperty(MediaStream, host.priv("captureHooks"), { value: {
    graphStream: function (id, rate) {
      var d = { kind: "audioinput", id: "", label: "", group: "", rate: rate, channels: 2, graph: true };
      var s = { deviceId: "", groupId: "", sampleRate: rate, channelCount: 2 };
      var t = newTrack(id, d, { s: s }, {});
      capturing.audioinput--; // (not a microphone)
      st(t).graph = true;
      return new MediaStream([t]);
    },
    // remoteTrack(id, kind): a WebRTC receiver's track (muted till media
    // comes)
    remoteTrack: function (id, kind) {
      var d = { kind: kind === "video" ? "videoinput" : "audioinput", id: "", label: "", group: "", modes: [], rate: 48000, channels: 2, graph: true };
      var t = newTrack(id, d, { s: { deviceId: "", groupId: "" } }, {});
      capturing[d.kind]--;
      st(t).muted = true;
      return t;
    },
    // remoteStream(id): a stream of a remote's (its id the remote's)
    remoteStream: function (id) {
      var ms = new MediaStream();
      st(ms).uuid = id;
      return ms;
    },
    // setMuted(track, muted): a remote track's media stops or starts
    setMuted: function (t, muted) {
      var s = st(t, "track");
      if (!!s.muted === muted || s.state === "ended") return;
      s.muted = muted;
      t.dispatchEvent(new Event(muted ? "mute" : "unmute"));
    },
    // engineId(track): the engine's id for a live track (0: none)
    engineId: function (t) { var s = st(t, "track"); return s.state === "live" ? s.id : 0; },
    // end(track): a track ends (no event: its receiver's gone)
    end: function (t) { ended(st(t, "track")); },
    // streamEvent(stream, type, track): addtrack or removetrack (the
    // stream's changed by its remote), and the track's in it or not
    streamTrack: function (ms, t, add) {
      var s = st(ms, "stream"), i = s.tracks.indexOf(t);
      if (add ? i >= 0 : i < 0) return;
      if (add) s.tracks.push(t); else s.tracks.splice(i, 1);
      inStream(t, ms, add);
      retrack(ms);
      ms.dispatchEvent(new MediaStreamTrackEvent(add ? "addtrack" : "removetrack", { track: t }));
      if (!add) checkEnded(ms);
    }
  } });
  function isActive(s) { return s.tracks.some(function (t) { return st(t).state === "live"; }); }
  ro(SP, "id", function () { return st(this, "stream").uuid; });
  ro(SP, "active", function () { return isActive(st(this, "stream")); });
  handler(SP, "addtrack");
  handler(SP, "removetrack");
  function kinds(ms, kind) { return st(ms, "stream").tracks.filter(function (t) { return !kind || st(t).kind === kind; }); }
  def(SP, "getTracks", function getTracks() { return kinds(this); });
  def(SP, "getAudioTracks", function getAudioTracks() { return kinds(this, "audio"); });
  def(SP, "getVideoTracks", function getVideoTracks() { return kinds(this, "video"); });
  def(SP, "getTrackById", function getTrackById(id) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'getTrackById' on 'MediaStream': 1 argument required, but only 0 present.");
    id = String(id);
    return kinds(this).filter(function (t) { return st(t).uuid === id; })[0] || null;
  });
  def(SP, "addTrack", function addTrack(t) {
    var s = st(this, "stream");
    if (!(t instanceof MediaStreamTrack)) throw new TypeError("Failed to execute 'addTrack' on 'MediaStream': parameter 1 is not of type 'MediaStreamTrack'.");
    if (s.tracks.indexOf(t) < 0) { s.tracks.push(t); inStream(t, this, true); retrack(this); }
  });
  def(SP, "removeTrack", function removeTrack(t) {
    var s = st(this, "stream");
    if (!(t instanceof MediaStreamTrack)) throw new TypeError("Failed to execute 'removeTrack' on 'MediaStream': parameter 1 is not of type 'MediaStreamTrack'.");
    var i = s.tracks.indexOf(t);
    if (i >= 0) { s.tracks.splice(i, 1); inStream(t, this, false); retrack(this); checkEnded(this); }
  });
  def(SP, "clone", function clone() {
    var s = st(this, "stream");
    return new MediaStream(s.tracks.map(function (t) { return t.clone(); }));
  });

  // ------------------------------------------------------- MediaDeviceInfo --
  function MediaDeviceInfo() { illegal(); }
  iface("MediaDeviceInfo", MediaDeviceInfo);
  var DP = MediaDeviceInfo.prototype;
  ro(DP, "deviceId", function () { return st(this, "info").id; });
  ro(DP, "kind", function () { return st(this, "info").kind; });
  ro(DP, "label", function () { return st(this, "info").label; });
  ro(DP, "groupId", function () { return st(this, "info").group; });
  def(DP, "toJSON", function toJSON() {
    var s = st(this, "info");
    return { deviceId: s.id, kind: s.kind, label: s.label, groupId: s.group };
  });
  function InputDeviceInfo() { illegal(); }
  iface("InputDeviceInfo", InputDeviceInfo, MediaDeviceInfo);
  def(InputDeviceInfo.prototype, "getCapabilities", function getCapabilities() {
    var s = st(this, "info");
    return s.d ? caps(s.d) : {};
  });
  function info(d, show) {
    var o = Object.create(d.kind === "audiooutput" ? DP : InputDeviceInfo.prototype);
    Object.defineProperty(o, $, { value: show
      ? { info: true, id: d.id, kind: d.kind, label: d.label, group: d.group, d: d.kind === "audiooutput" ? null : d }
      : { info: true, id: "", kind: d.kind, label: "", group: "", d: null } });
    return o;
  }

  // ---------------------------------------------------------- MediaDevices --
  var requests = new Map(), reqSeq = 0;
  // ask: the permissions named, granted (or not), as a promise
  function ask(names) {
    return new Promise(function (resolve) {
      var id = ++reqSeq;
      requests.set(id, resolve);
      call.apply(null, ["request", id].concat(names));
    });
  }
  function MediaDevices() { illegal(); }
  iface("MediaDevices", MediaDevices, EventTarget);
  var MP = MediaDevices.prototype;
  handler(MP, "devicechange");
  function active() { return !!g.document && g.document.defaultView === g; }
  def(MP, "enumerateDevices", function enumerateDevices() {
    var self = this;
    return new Promise(function (resolve) {
      st(self, "devices");
      if (!active()) return; // (a document gone: it never settles)
      var out = [], seen = {};
      ["audioinput", "videoinput", "audiooutput"].forEach(function (kind) {
        // (what the document's not allowed isn't there at all)
        if (kind !== "audiooutput" && !call("allowed", kindPerm[kind])) return;
        var show = exposed(kind);
        if (kind === "audiooutput" && !show) return; // (speakers are listed once a microphone's been used)
        devices().forEach(function (d) {
          if (d.kind !== kind || !show && seen[kind]) return;
          seen[kind] = true;
          out.push(info(d, show));
        });
      });
      resolve(out);
    });
  });
  def(MP, "getSupportedConstraints", function getSupportedConstraints() {
    var r = {};
    supported.forEach(function (k) { r[k] = true; });
    return r;
  });
  def(MP, "getUserMedia", function getUserMedia(constraints) {
    var self = this;
    return new Promise(function (resolve, reject) {
      st(self, "devices");
      if (constraints === undefined || constraints === null) constraints = {};
      if (typeof constraints !== "object") throw new TypeError("Failed to execute 'getUserMedia' on 'MediaDevices': The provided value is not of type 'MediaStreamConstraints'.");
      var want = { audio: constraints.audio, video: constraints.video };
      checkConstraints(want.audio, "getUserMedia' on 'MediaDevices");
      checkConstraints(want.video, "getUserMedia' on 'MediaDevices");
      var kinds = [];
      if (want.audio !== undefined && want.audio !== false) kinds.push("audioinput");
      if (want.video !== undefined && want.video !== false) kinds.push("videoinput");
      if (!kinds.length) throw new TypeError("Failed to execute 'getUserMedia' on 'MediaDevices': At least one of audio and video must be requested");
      if (!active()) throw new DOMException("The document is not fully active.", "InvalidStateError");
      var perms = kinds.map(function (k) { return kindPerm[k]; });
      if (perms.some(function (p) { return call("state", p) === "denied"; })) { reject(permDenied()); return; }
      var devs = devices();
      if (kinds.some(function (k) { return !devs.some(function (d) { return d.kind === k; }); })) {
        reject(new DOMException("Requested device not found", "NotFoundError"));
        return;
      }
      ask(perms).then(function (granted) {
        if (!granted) { reject(permDenied()); return; }
        devs = devices();
        var picks = [];
        for (var i = 0; i < kinds.length; i++) {
          var cs = kinds[i] === "audioinput" ? want.audio : want.video;
          var r = select(devs, kinds[i], typeof cs === "object" ? cs : {});
          if (!r.cand) { reject(overconstrained(r.failed)); return; }
          picks.push([r.cand, typeof cs === "object" ? copy(cs) : {}]);
        }
        var made = [];
        try {
          picks.forEach(function (p) {
            var c = p[0], v = c.d.kind === "videoinput";
            var m = v ? c.mode : [0, 0, 0];
            var id = call("open", c.d.id, v, m[0], m[1], m[2], v ? c.s.width : 0, v ? c.s.height : 0,
              v && c.s.frameRate < m[2] ? c.s.frameRate : 0);
            made.push(newTrack(id, c.d, c, p[1]));
            captured[c.d.kind] = true;
          });
        } catch (e) {
          made.forEach(function (t) { t.stop(); });
          reject(e);
          return;
        }
        resolve(new MediaStream(made));
      });
    });
  });

  var devicesObj = Object.create(MP);
  EventTarget.call(devicesObj);
  Object.defineProperty(devicesObj, $, { value: { devices: true } });
  if (g.isSecureContext) {
    // (on Navigator.prototype if navigator's one, else on navigator: never
    // on what every object inherits)
    var N = g.Navigator && g.navigator instanceof g.Navigator ? g.Navigator.prototype : g.navigator;
    acc(N, "mediaDevices", function () { return devicesObj; });
  } else {
    // ([SecureContext]: not there over http)
    ["MediaDevices", "InputDeviceInfo", "MediaDeviceInfo"].forEach(function (n) { delete g[n]; });
  }

  // ------------------------------------------------------ canvas capture --
  // canvas.captureStream(rate): a track of what's drawn: taken each
  // animation frame (rate a second at most; 30 with none said), or with
  // a rate of 0 only when requestFrame asks
  function CanvasCaptureMediaStreamTrack() { illegal(); }
  iface("CanvasCaptureMediaStreamTrack", CanvasCaptureMediaStreamTrack, MediaStreamTrack);
  var CP = CanvasCaptureMediaStreamTrack.prototype;
  ro(CP, "canvas", function () { return st(this, "track").canvas; });
  def(CP, "requestFrame", function requestFrame() { st(this, "track").want = true; });
  if (g.HTMLCanvasElement) {
    def(g.HTMLCanvasElement.prototype, "captureStream", function captureStream(rate) {
      if (!(this instanceof g.HTMLCanvasElement)) throw new TypeError("Illegal invocation");
      var c = this, fr;
      if (rate !== undefined) {
        fr = +rate;
        if (!(fr >= 0) || !isFinite(fr)) throw new DOMException("Failed to execute 'captureStream' on 'HTMLCanvasElement': Given frame rate is not supported.", "NotSupportedError");
      }
      var id = call("canvas", c);
      var d = { kind: "videoinput", id: "", label: "", group: "", modes: [], graph: true };
      var set = { deviceId: "", groupId: "", width: c.width, height: c.height, aspectRatio: c.height ? c.width / c.height : 0, resizeMode: "none" };
      if (fr !== undefined) set.frameRate = fr;
      var t = newTrack(id, d, { s: set }, {});
      capturing.videoinput--; // (not a camera)
      Object.setPrototypeOf(t, CP);
      var s = st(t);
      s.canvas = c;
      s.want = true; // (the first picture's taken)
      var every = fr === undefined ? 1000 / 30 : fr > 0 ? 1000 / fr : Infinity, last = -Infinity;
      (function tick(now) {
        if (s.state !== "live") return;
        if (s.want || now - last >= every - 1) {
          s.want = false;
          last = now;
          s.settings.width = c.width;
          s.settings.height = c.height;
          call("canvasFrame", id, c);
        }
        g.requestAnimationFrame(tick);
      })(g.performance.now());
      return new MediaStream([t]);
    });
  }

  // -------------------------------------------------- in media elements --
  var Media = g.HTMLMediaElement;
  var hooks = Media && Media[host.priv("streamHooks")];
  if (hooks) {
    // play(el, object, video): a player of a MediaStream's live tracks
    // (0: it isn't one)
    hooks.is = function (obj) { return obj instanceof MediaStream; };
    hooks.play = function (el, obj, video) {
      if (!(obj instanceof MediaStream)) return 0;
      var id = call.apply(null, ["play", video].concat(liveIds(obj)));
      var s = st(obj);
      (s.players || (s.players = new Map())).set(el, id);
      return id;
    };
    hooks.stop = function (el, obj) { if (obj instanceof MediaStream && st(obj).players) st(obj).players.delete(el); };
  }
  // inStream: a track's in a stream (or isn't now)
  function inStream(t, ms, yes) {
    var s = st(t);
    if (yes) (s.streams || (s.streams = new Set())).add(ms);
    else if (s.streams) s.streams.delete(ms);
  }
  // checkEnded: the elements playing a stream with nothing left for them
  // (an <audio>, no sound) end, a task later
  function checkEnded(ms) {
    var ps = st(ms).players;
    if (!ps) return;
    ps.forEach(function (id, el) {
      var any = st(ms).tracks.some(function (t) {
        var s = st(t);
        return s.state === "live" && (el instanceof g.HTMLVideoElement || s.kind === "audio");
      });
      if (!any) host.task(function () { if (ps.get(el) === id && hooks.ended) hooks.ended(id); });
    });
  }
  function liveIds(ms) {
    return st(ms).tracks.map(function (t) { return st(t); }).filter(function (s) { return s.state === "live"; })
      .map(function (s) { return s.id; });
  }
  // retrack: the elements playing a stream play what it has now
  function retrack(ms) {
    var ps = st(ms).players;
    if (ps) ps.forEach(function (id) { call.apply(null, ["retrack", id].concat(liveIds(ms))); });
  }

  // ---------------------------------------- device orientation and motion --
  // DeviceOrientationEvent and DeviceMotionEvent ([SecureContext]): the
  // machine has no orientation or motion sensors this reads (a desktop's
  // don't), so none come; pages may make and dispatch their own.
  if (g.isSecureContext) {
    var num = function (v) { return v === undefined || v === null ? null : +v; };
    var dict = function (v, what) {
      if (v === undefined || v === null) return {};
      if (typeof v !== "object" && typeof v !== "function") throw new TypeError("Failed to construct '" + what + "': The provided value is not of type '" + what + "Init'.");
      return v;
    };
    var DeviceOrientationEvent = function DeviceOrientationEvent(type, init) {
      if (!new.target) throw new TypeError("Failed to construct 'DeviceOrientationEvent': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (arguments.length < 1) throw new TypeError("Failed to construct 'DeviceOrientationEvent': 1 argument required, but only 0 present.");
      init = dict(init, "DeviceOrientationEvent");
      var ev = Reflect.construct(Event, [type, init], new.target);
      Object.defineProperty(ev, $, { value: { orientation: true, alpha: num(init.alpha), beta: num(init.beta), gamma: num(init.gamma), absolute: !!init.absolute } });
      return ev;
    };
    iface("DeviceOrientationEvent", DeviceOrientationEvent, Event);
    ["alpha", "beta", "gamma", "absolute"].forEach(function (k) { ro(DeviceOrientationEvent.prototype, k, function () { return st(this, "orientation")[k]; }); });

    // DeviceMotionEventAcceleration and DeviceMotionEventRotationRate: an
    // event's readings.
    var reading = function (name, keys) {
      var C = function () { illegal(); };
      iface(name, C);
      keys.forEach(function (k) { ro(C.prototype, k, function () { return st(this, "reading")[k]; }); });
      return function (v) {
        if (v === undefined || v === null) return null;
        var o = Object.create(C.prototype), r = { reading: true };
        keys.forEach(function (k) { r[k] = num(v[k]); });
        Object.defineProperty(o, $, { value: r });
        return o;
      };
    };
    var accel = reading("DeviceMotionEventAcceleration", ["x", "y", "z"]);
    var rot = reading("DeviceMotionEventRotationRate", ["alpha", "beta", "gamma"]);
    var DeviceMotionEvent = function DeviceMotionEvent(type, init) {
      if (!new.target) throw new TypeError("Failed to construct 'DeviceMotionEvent': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (arguments.length < 1) throw new TypeError("Failed to construct 'DeviceMotionEvent': 1 argument required, but only 0 present.");
      init = dict(init, "DeviceMotionEvent");
      var ev = Reflect.construct(Event, [type, init], new.target);
      Object.defineProperty(ev, $, { value: { motion: true, acceleration: accel(init.acceleration), accelerationIncludingGravity: accel(init.accelerationIncludingGravity),
        rotationRate: rot(init.rotationRate), interval: init.interval === undefined ? 0 : +init.interval } });
      return ev;
    };
    iface("DeviceMotionEvent", DeviceMotionEvent, Event);
    ["acceleration", "accelerationIncludingGravity", "rotationRate", "interval"].forEach(function (k) { ro(DeviceMotionEvent.prototype, k, function () { return st(this, "motion")[k]; }); });
    // (the window's handlers)
    ["deviceorientation", "deviceorientationabsolute", "devicemotion"].forEach(function (t) {
      var slot = host.priv("on" + t);
      acc(g, "on" + t, function () { return this[slot] || null; }, function (f) {
        if (this[slot]) this.removeEventListener(t, this[slot]);
        this[slot] = typeof f === "function" ? f : null;
        if (this[slot]) this.addEventListener(t, this[slot]);
      });
    });
  }
})(this);
