// Speech synthesis (the Web Speech API's speechSynthesis,
// SpeechSynthesisUtterance, SpeechSynthesisVoice and their events),
// only when the app speaks: host.speechVoices() is null otherwise. The
// queue is here; the speaking is speech.go's: host.speechSay(id, text,
// voice, lang, rate, volume) (an error code, or ""), host.speechStop(),
// host.speechPause(p), host.speechElapsed() and host.speechHook(f):
// f(id, kind, elapsed, code) as an utterance starts, ends or fails.
// elapsedTime is in milliseconds, as browsers have it. No boundary or
// mark events (the synthesizer doesn't say where words fall), and pitch
// is kept but not heard.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.EventTarget || !g.Event || !host.speechVoices) return;
  var list = host.speechVoices();
  if (!list) return;
  var $ = host.priv("speech"), make = {};
  var EventC = g.Event, later = g.setTimeout;
  function def(o, name, f, en) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: en !== false }); }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || s.kind !== kind) throw new TypeError("Illegal invocation");
    return s;
  }
  function illegal() { throw new TypeError("Illegal constructor"); }
  function handler(proto, kind, name) {
    var slot = host.priv("on" + name);
    acc(proto, "on" + name, function () { st(this, kind); return this[slot] || null; }, function (f) {
      st(this, kind);
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  }
  function float(v, cls, attr) {
    v = +v;
    if (!isFinite(v)) throw new TypeError("Failed to set the '" + attr + "' property on '" + cls + "': The provided float value is non-finite.");
    return Math.fround(v);
  }

  class SpeechSynthesisVoice { constructor() { if (arguments[0] !== make) illegal(); } }
  [["voiceURI", 0], ["name", 1], ["lang", 2], ["localService", 3], ["default", 4]].forEach(function (k) {
    acc(SpeechSynthesisVoice.prototype, k[0], function () { return st(this, "voice").v[k[1]]; });
  });
  var voices = list.map(function (v) {
    var o = new SpeechSynthesisVoice(make);
    Object.defineProperty(o, $, { value: { kind: "voice", v: v } });
    return o;
  });

  class SpeechSynthesisUtterance extends g.EventTarget {
    constructor() {
      super();
      var text = arguments[0];
      Object.defineProperty(this, $, { value: { kind: "utt", text: text === undefined ? "" : String(text), lang: "", voice: null, volume: 1, rate: 1, pitch: 1 } });
    }
  }
  var UP = SpeechSynthesisUtterance.prototype;
  acc(UP, "text", function () { return st(this, "utt").text; }, function (v) { st(this, "utt").text = String(v); });
  acc(UP, "lang", function () { return st(this, "utt").lang; }, function (v) { st(this, "utt").lang = String(v); });
  acc(UP, "voice", function () { return st(this, "utt").voice; }, function (v) {
    var s = st(this, "utt");
    if (v !== null && v !== undefined && !(typeof v === "object" && v[$] && v[$].kind === "voice"))
      throw new TypeError("Failed to set the 'voice' property on 'SpeechSynthesisUtterance': The provided value is not of type 'SpeechSynthesisVoice'.");
    s.voice = v === undefined ? null : v;
  });
  ["volume", "rate", "pitch"].forEach(function (k) {
    acc(UP, k, function () { return st(this, "utt")[k]; }, function (v) { var s = st(this, "utt"); s[k] = float(v, "SpeechSynthesisUtterance", k); });
  });
  ["start", "end", "error", "pause", "resume", "mark", "boundary"].forEach(function (t) { handler(UP, "utt", t); });

  function readInit(cls, init, needError) {
    var fail = "Failed to construct '" + cls + "': ";
    if (init === undefined || init === null) throw new TypeError(fail + "2 arguments required.");
    if (typeof init !== "object" && typeof init !== "function") throw new TypeError(fail + "The provided value is not of type '" + cls + "Init'.");
    var u = init.utterance;
    if (u === undefined) throw new TypeError(fail + "Failed to read the 'utterance' property from '" + cls + "Init': Required member is undefined.");
    if (u === null || typeof u !== "object" || !u[$] || u[$].kind !== "utt")
      throw new TypeError(fail + "Failed to read the 'utterance' property from '" + cls + "Init': Failed to convert value to 'SpeechSynthesisUtterance'.");
    var d = { utterance: u, charIndex: 0, charLength: 0, elapsedTime: 0, name: "" };
    if (init.charIndex !== undefined) d.charIndex = init.charIndex >>> 0;
    if (init.charLength !== undefined) d.charLength = init.charLength >>> 0;
    if (init.elapsedTime !== undefined) d.elapsedTime = float(init.elapsedTime, cls, "elapsedTime");
    if (init.name !== undefined) d.name = String(init.name);
    if (needError) {
      var e = init.error;
      if (e === undefined) throw new TypeError(fail + "Failed to read the 'error' property from '" + cls + "Init': Required member is undefined.");
      e = String(e);
      if (codes.indexOf(e) < 0) throw new TypeError(fail + "Failed to read the 'error' property from '" + cls + "Init': The provided value '" + e + "' is not a valid enum value of type SpeechSynthesisErrorCode.");
      d.error = e;
    }
    return d;
  }
  var codes = ["canceled", "interrupted", "audio-busy", "audio-hardware", "network", "synthesis-unavailable", "synthesis-failed",
    "language-unavailable", "voice-unavailable", "text-too-long", "invalid-argument", "not-allowed"];

  class SpeechSynthesisEvent extends EventC {
    constructor(type, init) {
      if (arguments.length < 2) throw new TypeError("Failed to construct 'SpeechSynthesisEvent': 2 arguments required, but only " + arguments.length + " present.");
      type = String(type);
      var d = readInit(new.target === SpeechSynthesisErrorEvent ? "SpeechSynthesisErrorEvent" : "SpeechSynthesisEvent", init, new.target === SpeechSynthesisErrorEvent);
      super(type, init);
      Object.defineProperty(this, $, { value: d });
    }
  }
  function ev(o) {
    var d = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!d || !d.utterance) throw new TypeError("Illegal invocation");
    return d;
  }
  ["utterance", "charIndex", "charLength", "elapsedTime", "name"].forEach(function (k) {
    acc(SpeechSynthesisEvent.prototype, k, function () { return ev(this)[k]; });
  });
  class SpeechSynthesisErrorEvent extends SpeechSynthesisEvent {
    constructor(type, init) { super(...arguments); }
  }
  acc(SpeechSynthesisErrorEvent.prototype, "error", function () {
    var d = ev(this);
    if (!("error" in d)) throw new TypeError("Illegal invocation");
    return d.error;
  });

  // The queue: what's to be spoken, and what's being spoken (current:
  // {u, id, started}).
  // (holding is pause()'s at once, paused only once its event's due)
  var queue = [], current = null, paused = false, holding = false, ids = 0;
  function fire(u, type, elapsed, code) {
    var init = { utterance: u, elapsedTime: elapsed || 0 };
    var e;
    if (code) {
      init.error = code;
      e = new SpeechSynthesisErrorEvent(type, init);
    } else e = new SpeechSynthesisEvent(type, init);
    host.fireTrusted(u, e);
  }
  function next() {
    if (holding || current || !queue.length) return;
    var c = current = queue.shift();
    var s = c.u[$];
    var code = host.speechSay(c.id, s.text, s.voice ? s.voice[$].v[0] : "", s.lang, s.rate, s.volume);
    if (code) {
      later(function () {
        if (current !== c) return;
        current = null;
        fire(c.u, "error", 0, code);
        next();
      });
    }
  }
  host.speechHook(function (id, kind, elapsed, code) {
    var c = current;
    if (!c || c.id !== id) return;
    if (kind === "start") {
      c.started = true;
      fire(c.u, "start", elapsed);
      return;
    }
    current = null;
    fire(c.u, kind, elapsed, kind === "error" ? code : "");
    next();
  });

  class SpeechSynthesis extends g.EventTarget {
    constructor() {
      if (arguments[0] !== make) illegal();
      super();
      Object.defineProperty(this, $, { value: { kind: "synth" } });
    }
  }
  var SP = SpeechSynthesis.prototype;
  acc(SP, "pending", function () { st(this, "synth"); return queue.length > 0; });
  acc(SP, "speaking", function () { st(this, "synth"); return !!current; });
  acc(SP, "paused", function () { st(this, "synth"); return paused; });
  handler(SP, "synth", "voiceschanged");
  def(SP, "speak", function speak(u) {
    st(this, "synth");
    if (arguments.length < 1) throw new TypeError("Failed to execute 'speak' on 'SpeechSynthesis': 1 argument required, but only 0 present.");
    if (u === null || typeof u !== "object" || !u[$] || u[$].kind !== "utt")
      throw new TypeError("Failed to execute 'speak' on 'SpeechSynthesis': parameter 1 is not of type 'SpeechSynthesisUtterance'.");
    queue.push({ u: u, id: ++ids, started: false });
    next();
  });
  def(SP, "cancel", function cancel() {
    st(this, "synth");
    var c = current, q = queue;
    current = null;
    queue = [];
    if (c) host.speechStop();
    later(function () {
      if (c) fire(c.u, "error", 0, c.started ? "interrupted" : "canceled");
      q.forEach(function (x) { fire(x.u, "error", 0, "canceled"); });
    });
  });
  def(SP, "pause", function pause() {
    st(this, "synth");
    holding = true;
    host.speechPause(true);
    later(function () {
      if (paused || !holding) return;
      paused = true;
      if (current && current.started) fire(current.u, "pause", host.speechElapsed());
    });
  });
  def(SP, "resume", function resume() {
    st(this, "synth");
    holding = false;
    host.speechPause(false);
    later(function () {
      if (!paused || holding) return;
      paused = false;
      if (current && current.started) fire(current.u, "resume", host.speechElapsed());
      next();
    });
  });
  def(SP, "getVoices", function getVoices() { st(this, "synth"); return voices.slice(); });
  Object.defineProperty(SP.speak, "length", { value: 1 });

  var synth = new SpeechSynthesis(make);
  [["SpeechSynthesis", SpeechSynthesis], ["SpeechSynthesisUtterance", SpeechSynthesisUtterance], ["SpeechSynthesisVoice", SpeechSynthesisVoice],
    ["SpeechSynthesisEvent", SpeechSynthesisEvent], ["SpeechSynthesisErrorEvent", SpeechSynthesisErrorEvent]].forEach(function (c) {
    Object.defineProperty(c[1].prototype, Symbol.toStringTag, { value: c[0], configurable: true });
    def(g, c[0], c[1], false);
  });
  acc(g, "speechSynthesis", function () {
    if (this !== undefined && this !== null && this !== g && this !== g.window) throw new TypeError("Illegal invocation");
    return synth;
  });
})(this);
