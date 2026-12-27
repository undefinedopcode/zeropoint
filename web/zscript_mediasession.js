// The Media Session API (navigator.mediaSession, MediaMetadata,
// ChapterInformation): what the page says of what it's playing, and its
// handlers for the desktop's player controls and media keys. The work is
// mediasession.go's: host.msSet(title, artist, album, art, state, actions,
// duration, position, rate) tells it all the page has said (art: its
// pictures as "sizes|address" lines; actions: those with handlers;
// duration -1: no position told); host.msHook(f): f(action, value) is
// called for a control used. Run after the interfaces, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var nav = g.navigator;
  if (!nav || !g.Navigator || !g.document) return;
  var P = g.Promise, URL = g.URL, micro = g.queueMicrotask, base = Object.getOwnPropertyDescriptor(g.Node.prototype, "baseURI").get, doc = g.document;
  var report = g.reportError;
  function def(o, name, f, n) { Object.defineProperty(f, "length", { value: n }); Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function get(o, name, f, set) {
    Object.defineProperty(f, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: f, set: set, configurable: true, enumerable: true });
  }
  var make = {}, metas = new WeakMap(), chaps = new WeakMap();
  function meta(m) { var x = metas.get(m); if (!x) throw new TypeError("Illegal invocation"); return x; }
  function isObj(v) { return typeof v === "object" && v !== null || typeof v === "function"; }

  // The dictionaries (where: what's being read, for the errors).
  function dict(v, where, name) {
    if (v === undefined || v === null) return {};
    if (!isObj(v)) throw new TypeError(where + "The provided value is not of type '" + name + "'.");
    return v;
  }
  function str(v) { return v === undefined ? "" : String(v); }
  function list(v, where, of) {
    if (v === undefined) return [];
    if (!isObj(v) || v[Symbol.iterator] === undefined || v[Symbol.iterator] === null) throw new TypeError(where + "The provided value cannot be converted to a sequence.");
    var out = [];
    for (var x of v) out.push(of(x));
    return out;
  }
  function images(v, where) {
    return list(v, where, function (im) {
      im = dict(im, where, "MediaImage");
      var sizes = str(im.sizes), src = im.src, type = str(im.type);
      if (src === undefined) throw new TypeError(where + "Failed to read the 'src' property from 'MediaImage': Required member is undefined.");
      return { sizes: sizes, src: String(src), type: type };
    });
  }
  function resolved(l, where) {
    l.forEach(function (im) {
      try { im.src = new URL(im.src, base.call(doc)).href; } catch (e) { throw new TypeError(where + "'" + im.src + "' can't be resolved to a valid URL."); }
    });
    return l;
  }
  function frozen(l) { return Object.freeze(l.map(function (im) { return Object.freeze({ sizes: im.sizes, src: im.src, type: im.type }); })); }

  var ChapterInformation = class ChapterInformation {
    constructor(t, title, start, art) {
      if (t !== make) throw new TypeError("Failed to construct 'ChapterInformation': Illegal constructor");
      chaps.set(this, { title: title, startTime: start, artwork: frozen(art) });
    }
  };
  ["title", "startTime", "artwork"].forEach(function (k) {
    get(ChapterInformation.prototype, k, function () { var x = chaps.get(this); if (!x) throw new TypeError("Illegal invocation"); return x[k]; });
  });

  var MediaMetadata = class MediaMetadata {
    constructor() {
      var w = "Failed to construct 'MediaMetadata': ", read = w + "Failed to read the '";
      var d = dict(arguments[0], w, "MediaMetadataInit");
      var album = str(d.album), artist = str(d.artist), art = images(d.artwork, read + "artwork' property from 'MediaMetadataInit': ");
      var cw = read + "chapterInfo' property from 'MediaMetadataInit': ";
      var chapters = list(d.chapterInfo, cw, function (c) {
        c = dict(c, cw, "ChapterInformationInit");
        var a = images(c.artwork, cw), s = c.startTime === undefined ? 0 : Number(c.startTime);
        if (!isFinite(s)) throw new TypeError(cw + "Failed to read the 'startTime' property from 'ChapterInformationInit': The provided double value is non-finite.");
        return { title: str(c.title), start: s, art: a };
      });
      var title = str(d.title);
      resolved(art, w);
      metas.set(this, { title: title, artist: artist, album: album, art: art, chapters: Object.freeze(chapters.map(function (c) {
        return new ChapterInformation(make, c.title, c.start, resolved(c.art, w));
      })) });
    }
  };
  ["title", "artist", "album"].forEach(function (k) {
    get(MediaMetadata.prototype, k, function () { return meta(this)[k]; }, function (v) { var x = meta(this); x[k] = String(v); if (metadata === this) tell(); });
  });
  get(MediaMetadata.prototype, "artwork", function () { return frozen(meta(this).art); }, function (v) {
    var x = meta(this), w = "Failed to set the 'artwork' property on 'MediaMetadata': ";
    x.art = resolved(images(v, w), w);
    if (metadata === this) tell();
  });
  get(MediaMetadata.prototype, "chapterInfo", function () { return meta(this).chapters; });

  // The session.
  var actions = ["play", "pause", "previoustrack", "nexttrack", "seekbackward", "seekforward", "skipad", "stop", "seekto",
    "togglemicrophone", "togglecamera", "hangup", "previousslide", "nextslide", "enterpictureinpicture"];
  var metadata = null, state = "none", handlers = new Map(), pos = null, telling = false;
  function tell() {
    if (telling) return;
    telling = true;
    micro(function () {
      telling = false;
      var m = metadata && metas.get(metadata);
      host.msSet(m ? m.title : "", m ? m.artist : "", m ? m.album : "", m ? m.art.map(function (im) { return im.sizes.replace(/[|\n]/g, " ") + "|" + im.src; }).join("\n") : "",
        state, Array.from(handlers.keys()).join(" "), pos ? pos.duration : -1, pos ? pos.position : 0, pos ? pos.rate : 1);
    });
  }
  var MediaSession = class MediaSession {
    constructor(t) { if (t !== make) throw new TypeError("Failed to construct 'MediaSession': Illegal constructor"); }
  };
  var MP = MediaSession.prototype;
  function self(s) { if (s !== session) throw new TypeError("Illegal invocation"); }
  get(MP, "metadata", function () { self(this); return metadata; }, function (v) {
    self(this);
    if (v !== null && v !== undefined && !(isObj(v) && metas.has(v))) throw new TypeError("Failed to set the 'metadata' property on 'MediaSession': Failed to convert value to 'MediaMetadata'.");
    metadata = v || null;
    tell();
  });
  get(MP, "playbackState", function () { self(this); return state; }, function (v) {
    self(this);
    v = String(v);
    if (v !== "none" && v !== "paused" && v !== "playing") return;
    state = v;
    tell();
  });
  def(MP, "setActionHandler", { setActionHandler(action, handler) {
    self(this);
    var w = "Failed to execute 'setActionHandler' on 'MediaSession': ";
    if (arguments.length < 2) throw new TypeError(w + "2 arguments required, but only " + arguments.length + " present.");
    action = String(action);
    if (actions.indexOf(action) < 0) throw new TypeError(w + "The provided value '" + action + "' is not a valid enum value of type MediaSessionAction.");
    if (handler !== null && handler !== undefined && typeof handler !== "function") throw new TypeError(w + "parameter 2 is not of type 'Function'.");
    if (handler) handlers.set(action, handler); else handlers.delete(action);
    tell();
  } }.setActionHandler, 2);
  // (Chrome's do nothing but take a boolean)
  ["setCameraActive", "setMicrophoneActive"].forEach(function (name) {
    def(MP, name, ({ [name](active) {
      if (this !== session) return P.reject(new TypeError("Illegal invocation"));
      if (!arguments.length) return P.reject(new TypeError("Failed to execute '" + name + "' on 'MediaSession': 1 argument required, but only 0 present."));
      return P.resolve();
    } })[name], 1);
  });
  def(MP, "setPositionState", { setPositionState() {
    self(this);
    var w = "Failed to execute 'setPositionState' on 'MediaSession': ", d = dict(arguments[0], w, "MediaPositionState");
    function num(k, any) {
      var v = d[k];
      if (v === undefined) return undefined;
      v = Number(v);
      if (!any && !isFinite(v)) throw new TypeError(w + "Failed to read the '" + k + "' property from 'MediaPositionState': The provided double value is non-finite.");
      return v;
    }
    var dur = num("duration", true), rate = num("playbackRate"), at = num("position");
    if (dur === undefined && rate === undefined && at === undefined) { pos = null; tell(); return; }
    if (dur === undefined) throw new TypeError(w + "The duration must be provided.");
    if (dur !== dur) throw new TypeError(w + "The provided duration cannot be NaN.");
    if (dur < 0) throw new TypeError(w + "The provided duration cannot be less than zero.");
    if (at !== undefined && at < 0) throw new TypeError(w + "The provided position cannot be less than zero.");
    if (at !== undefined && at > dur) throw new TypeError(w + "The provided position cannot be greater than the duration.");
    if (rate === 0) throw new TypeError(w + "The provided playbackRate cannot be equal to zero.");
    pos = { duration: dur, position: at || 0, rate: rate === undefined ? 1 : rate };
    tell();
  } }.setPositionState, 0);

  host.msHook(function (action, v) {
    var f = handlers.get(action);
    if (!f) return false;
    var d = { action: action };
    if (action === "seekto") { d.seekTime = v; d.fastSeek = false; }
    else if (action === "seekforward" || action === "seekbackward") { if (v) d.seekOffset = v; }
    try { f(d); } catch (e) { report.call(g, e); }
    return true;
  });

  [ChapterInformation, MediaMetadata, MediaSession].forEach(function (C) {
    delete C.prototype.constructor; // (WebIDL's comes last)
    Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    Object.defineProperty(C, "length", { value: 0 });
    Object.defineProperty(g, C.name, { value: C, writable: true, configurable: true });
  });
  var session = new MediaSession(make);
  get(g.Navigator.prototype, "mediaSession", function () { if (this !== nav) throw new TypeError("Illegal invocation"); return session; });
})(this);
