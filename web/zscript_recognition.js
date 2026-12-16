// Speech recognition (the Web Speech API's SpeechRecognition, its
// results and events, SpeechRecognitionPhrase and the old grammar
// lists, with webkit names as Chrome's), only when the app recognizes
// speech (host.recOn()) and in a secure context. The listening is
// recognition.go's: host.recStart(id, lang, phrases (lines), continuous,
// track id), host.recStop(id), host.recAbort(id), host.recLang(lang)
// (whether it's recognized) and host.recHook(f): f(id, kind, text) for
// each event (kind its type; text a result's transcript, an error's
// code). Results are final (no interim ones), one alternative each, and
// their confidence isn't known (0).
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.EventTarget || !g.Event || !host.recOn || !host.recOn() || !g.isSecureContext) return;
  var $ = host.priv("recognition"), make = {};
  var EventC = g.Event, P = g.Promise, later = g.setTimeout, freeze = Object.freeze;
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
  function float(v, cls, what) {
    v = +v;
    if (!isFinite(v)) throw new TypeError("Failed to " + what + " '" + cls + "': The provided float value is non-finite.");
    return Math.fround(v);
  }
  function dom(name, msg) { return new g.DOMException(msg, name); }
  // (index properties, on a list that doesn't change)
  function indexed(o, items) {
    items.forEach(function (x, i) { Object.defineProperty(o, i, { value: x, enumerable: true }); });
    return o;
  }

  // The old grammar lists: kept, and not used.
  class SpeechGrammar {
    constructor() {
      if (arguments[0] !== make) illegal();
      Object.defineProperty(this, $, { value: { kind: "grammar", src: "", weight: 1 } });
    }
  }
  acc(SpeechGrammar.prototype, "src", function () { return st(this, "grammar").src; }, function (v) { st(this, "grammar").src = String(v); });
  acc(SpeechGrammar.prototype, "weight", function () { return st(this, "grammar").weight; }, function (v) { st(this, "grammar").weight = float(v, "SpeechGrammar", "set the 'weight' property on"); });
  var gproxy = {
    get: function (t, k, r) {
      if (typeof k === "string" && /^(0|[1-9][0-9]*)$/.test(k)) return t[$].items[+k];
      return Reflect.get(t, k, r);
    },
    has: function (t, k) {
      if (typeof k === "string" && /^(0|[1-9][0-9]*)$/.test(k)) return +k < t[$].items.length;
      return Reflect.has(t, k);
    }
  };
  class SpeechGrammarList {
    constructor() {
      Object.defineProperty(this, $, { value: { kind: "grammars", items: [] } });
      return new Proxy(this, gproxy);
    }
  }
  var GL = SpeechGrammarList.prototype;
  acc(GL, "length", function () { return st(this, "grammars").items.length; });
  def(GL, "item", function item(i) {
    var s = st(this, "grammars");
    if (arguments.length < 1) throw new TypeError("Failed to execute 'item' on 'SpeechGrammarList': 1 argument required, but only 0 present.");
    return s.items[i >>> 0] || null;
  });
  function addGrammar(list, n, src, weight, name) {
    var s = st(list, "grammars");
    if (n < 1) throw new TypeError("Failed to execute '" + name + "' on 'SpeechGrammarList': 1 argument required, but only 0 present.");
    var gr = new SpeechGrammar(make);
    gr[$].src = String(src);
    gr[$].weight = weight === undefined ? 1 : float(weight, "SpeechGrammarList", "execute '" + name + "' on");
    s.items.push(gr);
  }
  def(GL, "addFromUri", function addFromUri(src, weight) {
    var u = String(src);
    try { u = new g.URL(u, g.document ? g.document.baseURI : undefined).href; } catch (e) {}
    addGrammar(this, arguments.length, u, weight, "addFromUri");
  });
  def(GL, "addFromString", function addFromString(s, weight) { addGrammar(this, arguments.length, "data:application/xml," + encodeURIComponent(String(s)), weight, "addFromString"); });
  Object.defineProperty(GL.addFromUri, "length", { value: 1 });
  Object.defineProperty(GL.addFromString, "length", { value: 1 });

  class SpeechRecognitionPhrase {
    constructor(phrase, boost) {
      if (arguments.length < 1) throw new TypeError("Failed to construct 'SpeechRecognitionPhrase': 1 argument required, but only 0 present.");
      phrase = String(phrase);
      boost = boost === undefined ? 1 : float(boost, "SpeechRecognitionPhrase", "construct");
      if (boost < 0 || boost > 10) throw dom("SyntaxError", "Failed to construct 'SpeechRecognitionPhrase': The boost value must be between 0 and 10.");
      if (phrase === "") throw dom("SyntaxError", "Failed to construct 'SpeechRecognitionPhrase': The phrase must not be empty.");
      Object.defineProperty(this, $, { value: { kind: "phrase", phrase: phrase, boost: boost } });
    }
  }
  Object.defineProperty(SpeechRecognitionPhrase, "length", { value: 1 });
  acc(SpeechRecognitionPhrase.prototype, "phrase", function () { return st(this, "phrase").phrase; });
  acc(SpeechRecognitionPhrase.prototype, "boost", function () { return st(this, "phrase").boost; });

  class SpeechRecognitionAlternative { constructor() { if (arguments[0] !== make) illegal(); } }
  acc(SpeechRecognitionAlternative.prototype, "transcript", function () { return st(this, "alt").transcript; });
  acc(SpeechRecognitionAlternative.prototype, "confidence", function () { return st(this, "alt").confidence; });
  class SpeechRecognitionResult { constructor() { if (arguments[0] !== make) illegal(); } }
  var RP = SpeechRecognitionResult.prototype;
  acc(RP, "length", function () { return st(this, "result").alts.length; });
  acc(RP, "isFinal", function () { return st(this, "result").final; });
  acc(RP, "speechStartTime", function () { return st(this, "result").t0; });
  acc(RP, "speechEndTime", function () { return st(this, "result").t1; });
  def(RP, "item", function item(i) { return st(this, "result").alts[i >>> 0] || null; });
  class SpeechRecognitionResultList { constructor() { if (arguments[0] !== make) illegal(); } }
  acc(SpeechRecognitionResultList.prototype, "length", function () { return st(this, "results").items.length; });
  def(SpeechRecognitionResultList.prototype, "item", function item(i) { return st(this, "results").items[i >>> 0] || null; });
  function newResult(text) {
    var alt = new SpeechRecognitionAlternative(make);
    Object.defineProperty(alt, $, { value: { kind: "alt", transcript: text, confidence: 0 } });
    var r = new SpeechRecognitionResult(make);
    Object.defineProperty(r, $, { value: { kind: "result", alts: [alt], final: true, t0: 0, t1: 0 } });
    return indexed(r, [alt]);
  }
  function newResults(items) {
    var l = new SpeechRecognitionResultList(make);
    Object.defineProperty(l, $, { value: { kind: "results", items: items.slice() } });
    return indexed(l, items);
  }

  var codes = ["no-speech", "aborted", "audio-capture", "network", "not-allowed", "service-not-allowed", "language-not-supported", "phrases-not-supported"];
  function init(cls, o) {
    if (o === undefined || o === null) throw new TypeError("Failed to construct '" + cls + "': 2 arguments required, but only 1 present.");
    if (typeof o !== "object" && typeof o !== "function") throw new TypeError("Failed to construct '" + cls + "': The provided value is not of type '" + cls + "Init'.");
    return o;
  }
  class SpeechRecognitionEvent extends EventC {
    constructor(type, dict) {
      if (arguments.length < 1) throw new TypeError("Failed to construct 'SpeechRecognitionEvent': 2 arguments required, but only 0 present.");
      type = String(type);
      var o = init("SpeechRecognitionEvent", dict);
      var results = o.results;
      if (results === undefined) throw new TypeError("Failed to construct 'SpeechRecognitionEvent': Failed to read the 'results' property from 'SpeechRecognitionEventInit': Required member is undefined.");
      if (results === null || typeof results !== "object" || !results[$] || results[$].kind !== "results")
        throw new TypeError("Failed to construct 'SpeechRecognitionEvent': Failed to read the 'results' property from 'SpeechRecognitionEventInit': Failed to convert value to 'SpeechRecognitionResultList'.");
      var idx = o.resultIndex === undefined ? 0 : o.resultIndex >>> 0;
      super(type, o);
      Object.defineProperty(this, $, { value: { kind: "recevent", results: results, index: idx } });
    }
  }
  acc(SpeechRecognitionEvent.prototype, "resultIndex", function () { return st(this, "recevent").index; });
  acc(SpeechRecognitionEvent.prototype, "results", function () { return st(this, "recevent").results; });
  class SpeechRecognitionErrorEvent extends EventC {
    constructor(type, dict) {
      if (arguments.length < 1) throw new TypeError("Failed to construct 'SpeechRecognitionErrorEvent': 2 arguments required, but only 0 present.");
      type = String(type);
      var o = init("SpeechRecognitionErrorEvent", dict);
      var e = o.error;
      if (e === undefined) throw new TypeError("Failed to construct 'SpeechRecognitionErrorEvent': Failed to read the 'error' property from 'SpeechRecognitionErrorEventInit': Required member is undefined.");
      e = String(e);
      if (codes.indexOf(e) < 0) throw new TypeError("Failed to construct 'SpeechRecognitionErrorEvent': Failed to read the 'error' property from 'SpeechRecognitionErrorEventInit': The provided value '" + e + "' is not a valid enum value of type SpeechRecognitionErrorCode.");
      var msg = o.message === undefined ? "" : String(o.message);
      super(type, o);
      Object.defineProperty(this, $, { value: { kind: "recerror", error: e, message: msg } });
    }
  }
  acc(SpeechRecognitionErrorEvent.prototype, "error", function () { return st(this, "recerror").error; });
  acc(SpeechRecognitionErrorEvent.prototype, "message", function () { return st(this, "recerror").message; });

  // live: id → the SpeechRecognition listening.
  var live = new Map(), ids = 0;
  host.recHook(function (id, kind, text) {
    var r = live.get(id);
    if (!r) return;
    var s = r[$];
    var ev;
    if (kind === "result") {
      s.results.push(newResult(text));
      ev = new SpeechRecognitionEvent("result", { results: newResults(s.results), resultIndex: s.results.length - 1 });
    } else if (kind === "error") ev = new SpeechRecognitionErrorEvent("error", { error: text, message: "" });
    else ev = new EventC(kind);
    if (kind === "end") {
      live.delete(id);
      s.id = 0;
    }
    host.fireTrusted(r, ev);
  });

  class SpeechRecognition extends g.EventTarget {
    constructor() {
      super();
      Object.defineProperty(this, $, { value: { kind: "reco", grammars: new SpeechGrammarList(), lang: "", continuous: false, interimResults: false,
        unspokenPunctuation: false, maxAlternatives: 1, processLocally: false, phrases: [], id: 0, results: [] } });
    }
  }
  def(SpeechRecognition, "available", function available(options) {
    return check(options, "available").then(function (langs) {
      return langs.every(function (l) { return host.recLang(l); }) ? "available" : "unavailable";
    });
  });
  def(SpeechRecognition, "install", function install(options) {
    return check(options, "install").then(function (langs) {
      return langs.every(function (l) { return host.recLang(l); });
    });
  });
  // check reads SpeechRecognitionOptions: its langs, each a language tag
  // (a promise of them, or rejected).
  function check(options, method) {
    var fail = "Failed to execute '" + method + "' on 'SpeechRecognition': ";
    try {
      if (!host.recOn()) throw dom("InvalidStateError", fail + "The document is not active.");
      if (options === undefined || options === null || typeof options !== "object" && typeof options !== "function")
        throw new TypeError(fail + "The provided value is not of type 'SpeechRecognitionOptions'.");
      var langs = options.langs;
      if (langs === undefined) throw new TypeError(fail + "Failed to read the 'langs' property from 'SpeechRecognitionOptions': Required member is undefined.");
      if (langs === null || typeof langs !== "object" || typeof langs[Symbol.iterator] !== "function")
        throw new TypeError(fail + "Failed to read the 'langs' property from 'SpeechRecognitionOptions': The provided value cannot be converted to a sequence.");
      var out = [];
      for (var l of langs) {
        l = String(l);
        try { g.Intl.getCanonicalLocales(l); } catch (e) { throw dom("SyntaxError", fail + "'" + l + "' is not a valid language tag."); }
        out.push(l);
      }
      return P.resolve(out);
    } catch (e) {
      return P.reject(e);
    }
  }
  var SR = SpeechRecognition.prototype;
  acc(SR, "grammars", function () { return st(this, "reco").grammars; }, function (v) {
    var s = st(this, "reco");
    if (v === null || typeof v !== "object" || !v[$] || v[$].kind !== "grammars")
      throw new TypeError("Failed to set the 'grammars' property on 'SpeechRecognition': The provided value is not of type 'SpeechGrammarList'.");
    s.grammars = v;
  });
  acc(SR, "lang", function () { return st(this, "reco").lang; }, function (v) { st(this, "reco").lang = String(v); });
  ["continuous", "interimResults", "unspokenPunctuation", "processLocally"].forEach(function (k) {
    acc(SR, k, function () { return st(this, "reco")[k]; }, function (v) { st(this, "reco")[k] = !!v; });
  });
  acc(SR, "maxAlternatives", function () { return st(this, "reco").maxAlternatives; }, function (v) { st(this, "reco").maxAlternatives = v >>> 0; });
  acc(SR, "phrases", function () { return st(this, "reco").phrases; }, function (v) {
    var s = st(this, "reco");
    if (v === null || typeof v !== "object" || typeof v[Symbol.iterator] !== "function")
      throw new TypeError("Failed to set the 'phrases' property on 'SpeechRecognition': The provided value cannot be converted to a sequence.");
    var out = [];
    for (var p of v) {
      if (p === null || typeof p !== "object" || !p[$] || p[$].kind !== "phrase")
        throw new TypeError("Failed to set the 'phrases' property on 'SpeechRecognition': Failed to convert value to 'SpeechRecognitionPhrase'.");
      out.push(p);
    }
    s.phrases = out;
  });
  def(SR, "start", function start(track) {
    var s = st(this, "reco");
    var fail = "Failed to execute 'start' on 'SpeechRecognition': ";
    var tid = 0;
    if (arguments.length > 0) {
      if (!g.MediaStreamTrack || !(track instanceof g.MediaStreamTrack))
        throw new TypeError(fail + "parameter 1 is not of type 'MediaStreamTrack'.");
      if (track.kind !== "audio") throw dom("InvalidStateError", fail + "The track's kind is not audio.");
      if (track.readyState !== "live") throw dom("InvalidStateError", fail + "The track is not live.");
      tid = track[host.priv("capture")].id;
    }
    if (s.id) throw dom("InvalidStateError", fail + "recognition has already started.");
    s.id = ++ids;
    s.results = [];
    live.set(s.id, this);
    host.recStart(s.id, s.lang, s.phrases.map(function (p) { return p[$].phrase; }).join("\n"), s.continuous, tid);
  });
  Object.defineProperty(SR.start, "length", { value: 0 });
  def(SR, "stop", function stop() { var s = st(this, "reco"); if (s.id) host.recStop(s.id); });
  def(SR, "abort", function abort() { var s = st(this, "reco"); if (s.id) host.recAbort(s.id); });
  ["audiostart", "soundstart", "speechstart", "speechend", "soundend", "audioend", "result", "nomatch", "error", "start", "end"].forEach(function (t) { handler(SR, "reco", t); });

  [["SpeechRecognition", SpeechRecognition], ["SpeechRecognitionEvent", SpeechRecognitionEvent], ["SpeechRecognitionErrorEvent", SpeechRecognitionErrorEvent],
    ["SpeechRecognitionAlternative", SpeechRecognitionAlternative], ["SpeechRecognitionResult", SpeechRecognitionResult],
    ["SpeechRecognitionResultList", SpeechRecognitionResultList], ["SpeechRecognitionPhrase", SpeechRecognitionPhrase],
    ["SpeechGrammar", SpeechGrammar], ["SpeechGrammarList", SpeechGrammarList]].forEach(function (c) {
    Object.defineProperty(c[1].prototype, Symbol.toStringTag, { value: c[0], configurable: true });
    def(g, c[0], c[1], false);
  });
  // (Chrome's and Safari's names, which pages look for)
  [["webkitSpeechRecognition", SpeechRecognition], ["webkitSpeechRecognitionEvent", SpeechRecognitionEvent],
    ["webkitSpeechGrammar", SpeechGrammar], ["webkitSpeechGrammarList", SpeechGrammarList]].forEach(function (c) { def(g, c[0], c[1], false); });
})(this);
