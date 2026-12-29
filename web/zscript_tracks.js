// Text tracks: TextTrack and its lists, cues (VTTCue) and regions, the
// <track> element's processing model (fetching and parsing its WebVTT
// file), a media element's textTracks and addTextTrack, and "time
// marches on": which cues are active as the media element plays, with
// their enter, exit and cuechange events. The cues showing are handed
// to the engine to draw over the video (host.mediaCues). The media
// element's side (zscript_prelude.js) calls in through textHooks when
// its time changes in ways it alone knows of (a seek, a load, playing
// and pausing). Run after the prelude, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var Media = g.HTMLMediaElement, TrackEl = g.HTMLTrackElement;
  if (!Media || !TrackEl || !g.document) return;
  var hooks = Media[host.priv("textHooks")];
  if (!hooks) return;
  var M = Media.prototype, T = TrackEl.prototype;
  var EventTarget = g.EventTarget, Event = g.Event, TrackEvent = g.TrackEvent, DOMException = g.DOMException;
  var Promise = g.Promise;
  var $$track = host.priv("textTrack"), $$cue = host.priv("textCue"), $$region = host.priv("vttRegion"), $$list = host.priv("ttList");

  // What pages may replace, kept as they were.
  var D = g.Document.prototype, N = g.Node.prototype, E = g.Element.prototype;
  var createElement = D.createElement, createText = D.createTextNode, createPI = D.createProcessingInstruction,
    createFragment = D.createDocumentFragment, appendChild = N.appendChild, setAttribute = E.setAttribute,
    getAttribute = E.getAttribute, hasAttribute = E.hasAttribute, dispatch = EventTarget.prototype.dispatchEvent;
  var fetch = g.fetch, responseText = g.Response.prototype.text;
  var innerHTML = Object.getOwnPropertyDescriptor(E, "innerHTML");
  var textContent = Object.getOwnPropertyDescriptor(N, "textContent");
  var parentNodeOf = Object.getOwnPropertyDescriptor(N, "parentNode").get;
  var baseURIOf = Object.getOwnPropertyDescriptor(N, "baseURI").get;

  function def(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  // iface: a global interface object, as WebIDL has it.
  function iface(name, f) {
    Object.defineProperty(f, "prototype", { writable: false });
    Object.defineProperty(g, name, { value: f, writable: true, configurable: true, enumerable: false });
  }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function illegal() { return new TypeError("Illegal invocation"); }
  function noCtor() { throw new TypeError("Illegal constructor"); }
  function fire(target, ev) { dispatch.call(target, ev); }
  function task(f) { host.task(f); }
  function isMedia(x) { return x instanceof Media; }
  function parentOf(n) { return parentNodeOf.call(n); }
  function handler(proto, name) {
    var slot = host.priv("on" + name);
    acc(proto, "on" + name, function () { return this[slot] || null; }, function (f) {
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  }
  function num(v, what, iface, unrestricted) {
    v = +v;
    if (!unrestricted && !isFinite(v)) throw new TypeError("Failed to set the '" + what + "' property on '" + iface + "': The provided double value is non-finite.");
    return v;
  }
  function range(v, what, iface) {
    if (v < 0 || v > 100) throw new DOMException("Failed to set the '" + what + "' property on '" + iface + "': The provided double value (" + v + ") is outside the range (0, 100).", "IndexSizeError");
    return v;
  }

  // ---------------------------------------------------- WebVTT parsing --
  // As WebVTT has it (https://w3c.github.io/webvtt/#file-parsing):
  // input is the file's text (BOM gone); out are its cues, its regions
  // and its style blocks' text, or null if it isn't a WebVTT file.
  function isDigit(c) { return c >= "0" && c <= "9"; }
  function isWS(c) { return c === " " || c === "\t" || c === "\n" || c === "\f" || c === "\r"; }
  function splitWS(s) { return s.split(/[ \t\n\f\r]+/).filter(function (x) { return x !== ""; }); }

  // timestamp(s, p): [seconds, the position after], or null.
  function timestamp(s, p) {
    var hours = false, v1, v2, v3, v4, at;
    if (p >= s.length || !isDigit(s[p])) return null;
    for (at = p; p < s.length && isDigit(s[p]); p++);
    v1 = +s.slice(at, p);
    if (p - at !== 2 || v1 > 59) hours = true;
    if (s[p] !== ":") return null;
    for (at = ++p; p < s.length && isDigit(s[p]); p++);
    if (p - at !== 2) return null;
    v2 = +s.slice(at, p);
    if (hours || s[p] === ":") {
      if (s[p] !== ":") return null;
      for (at = ++p; p < s.length && isDigit(s[p]); p++);
      if (p - at !== 2) return null;
      v3 = +s.slice(at, p);
    } else { v3 = v2; v2 = v1; v1 = 0; }
    if (s[p] !== ".") return null;
    for (at = ++p; p < s.length && isDigit(s[p]); p++);
    if (p - at !== 3) return null;
    v4 = +s.slice(at, p);
    if (v2 > 59 || v3 > 59) return null;
    return [v1 * 3600 + v2 * 60 + v3 + v4 / 1000, p];
  }
  function percent(s) {
    if (!/^\d+(\.\d+)?%$/.test(s)) return null;
    var n = parseFloat(s);
    return n >= 0 && n <= 100 ? n : null;
  }
  // timingsAndSettings fills c (a cue's state) from a timing line.
  function timingsAndSettings(line, regions, c) {
    var p = 0;
    while (p < line.length && isWS(line[p])) p++;
    var t = timestamp(line, p);
    if (!t) return false;
    c.start = t[0];
    p = t[1];
    while (p < line.length && isWS(line[p])) p++;
    if (line.slice(p, p + 3) !== "-->") return false;
    p += 3;
    while (p < line.length && isWS(line[p])) p++;
    t = timestamp(line, p);
    if (!t) return false;
    c.end = t[0];
    cueSettings(line.slice(t[1]), regions, c);
    return true;
  }
  function cueSettings(input, regions, c) {
    splitWS(input).forEach(function (setting) {
      var i = setting.indexOf(":");
      if (i <= 0 || i === setting.length - 1) return;
      var name = setting.slice(0, i), value = setting.slice(i + 1), j, a, b, n;
      switch (name) {
        case "region":
          c.region = null;
          for (j = regions.length - 1; j >= 0; j--) if (regions[j][$$region].id === value) { c.region = regions[j]; break; }
          break;
        case "vertical":
          if (value === "rl" || value === "lr") { c.vertical = value; c.region = null; }
          break;
        case "line":
          j = value.indexOf(",");
          a = j < 0 ? value : value.slice(0, j);
          b = j < 0 ? null : value.slice(j + 1);
          if (!/\d/.test(a)) return;
          if (a[a.length - 1] === "%") {
            n = percent(a);
            if (n === null) return;
          } else {
            if (/[^-0-9.]/.test(a) || a.indexOf("-", 1) > 0 || (a.match(/\./g) || []).length > 1) return;
            j = a.indexOf(".");
            if (j >= 0 && !(isDigit(a[j - 1]) && isDigit(a[j + 1]))) return;
            n = parseFloat(a) + 0; // (-0 is 0)
            if (!isFinite(n)) return;
          }
          if (b !== null && b !== "start" && b !== "center" && b !== "end") return;
          c.line = n;
          c.snap = a[a.length - 1] !== "%";
          c.lineAlign = b === null ? "start" : b;
          break;
        case "position":
          j = value.indexOf(",");
          a = j < 0 ? value : value.slice(0, j);
          b = j < 0 ? null : value.slice(j + 1);
          n = percent(a);
          if (n === null) return;
          if (b !== null && b !== "line-left" && b !== "center" && b !== "line-right") return;
          c.position = n;
          c.positionAlign = b === null ? "auto" : b;
          break;
        case "size":
          n = percent(value);
          if (n !== null) c.size = n;
          break;
        case "align":
          if (value === "start" || value === "center" || value === "end" || value === "left" || value === "right") c.align = value;
          break;
      }
    });
  }
  function regionSettings(input, r) {
    splitWS(input).forEach(function (setting) {
      var i = setting.indexOf(":");
      if (i <= 0 || i === setting.length - 1) return;
      var name = setting.slice(0, i), value = setting.slice(i + 1), n, x, y;
      switch (name) {
        case "id": r.id = value; break;
        case "width": n = percent(value); if (n !== null) r.width = n; break;
        case "lines": if (/^\d+$/.test(value)) r.lines = Math.min(+value, 4294967295); break;
        case "regionanchor":
        case "viewportanchor":
          i = value.indexOf(",");
          if (i < 0) return;
          x = percent(value.slice(0, i));
          y = percent(value.slice(i + 1));
          if (x === null || y === null) return;
          if (name === "regionanchor") { r.anchorX = x; r.anchorY = y; } else { r.viewX = x; r.viewY = y; }
          break;
        case "scroll": if (value === "up") r.scroll = "up"; break;
      }
    });
  }
  function parseVTT(input) {
    if (input.charCodeAt(0) === 0xFEFF) input = input.slice(1);
    input = input.replace(/\0/g, "\uFFFD").replace(/\r\n?/g, "\n");
    var n = input.length, pos = 0, seenCue = false;
    var out = { cues: [], regions: [], styles: [] };
    if (n < 6 || input.slice(0, 6) !== "WEBVTT" || n > 6 && input[6] !== " " && input[6] !== "\t" && input[6] !== "\n") return null;
    function line() {
      var e = input.indexOf("\n", pos);
      if (e < 0) e = n;
      var l = input.slice(pos, e);
      pos = e;
      return l;
    }
    function lfs() { while (pos < n && input[pos] === "\n") pos++; }
    function block(inHeader) {
      var count = 0, prev = pos, buffer = "", eof = false, arrow = false, cue = null, style = false, region = null, l;
      for (;;) {
        l = line();
        count++;
        if (pos >= n) eof = true; else pos++;
        if (l.indexOf("-->") >= 0) {
          if (!inHeader && (count === 1 || count === 2 && !arrow)) {
            arrow = true;
            prev = pos;
            cue = newCueState(0, 0, "");
            cue.id = buffer;
            if (!timingsAndSettings(l, out.regions, cue)) cue = null;
            else { buffer = ""; seenCue = true; }
          } else { pos = prev; break; }
        } else if (l === "") break;
        else {
          if (!inHeader && count === 2) {
            if (!seenCue && /^STYLE[ \t]*$/.test(buffer)) { style = true; buffer = ""; }
            else if (!seenCue && /^REGION[ \t]*$/.test(buffer)) { region = newRegionState(); buffer = ""; }
          }
          if (buffer !== "") buffer += "\n";
          buffer += l;
          prev = pos;
        }
        if (eof) break;
      }
      if (cue) { cue.text = buffer; return { cue: cue }; }
      if (style) return { style: buffer };
      if (region) { regionSettings(buffer, region); return { region: region }; }
      return null;
    }
    line();
    if (pos >= n) return out;
    pos++;
    if (pos >= n) return out;
    if (input[pos] !== "\n") block(true); else pos++;
    lfs();
    while (pos < n) {
      var b = block(false);
      if (b && b.cue) out.cues.push(b.cue);
      else if (b && b.style !== undefined) out.styles.push(b.style);
      else if (b && b.region) out.regions.push(regionObject(b.region));
      lfs();
    }
    return out;
  }

  // Cue text (https://w3c.github.io/webvtt/#cue-text-parsing-rules): a
  // tree of { kind, classes, annotation, lang, kids, text, time }.
  var refDoc = null;
  function charRef(s, p) {
    // The longest run a character reference could be, read as HTML reads
    // text: [text, length].
    var m = /^&(#[xX]?[0-9A-Fa-f]*;?|[A-Za-z0-9]*;?)/.exec(s.slice(p, p + 64));
    var src = m ? m[0] : "&";
    if (src === "&") return ["&", 1];
    if (!refDoc) refDoc = g.document.implementation.createHTMLDocument("");
    var span = createElement.call(refDoc, "span");
    innerHTML.set.call(span, src);
    return [textContent.get.call(span), src.length];
  }
  function tokenize(s, at) {
    var p = at.p, state = "data", result = "", buffer = "", classes = [], c;
    function done(tok) { at.p = p; return tok; }
    for (;;) {
      c = p < s.length ? s[p] : null;
      switch (state) {
        case "data":
          if (c === "&") { var r = charRef(s, p); result += r[0]; p += r[1]; continue; }
          if (c === "<") { if (result === "") state = "tag"; else return done({ type: "text", value: result }); }
          else if (c === null) return done({ type: "text", value: result });
          else result += c;
          break;
        case "tag":
          if (c === "\t" || c === "\n" || c === "\f" || c === " ") state = "annotation";
          else if (c === ".") state = "class";
          else if (c === "/") state = "end";
          else if (c !== null && isDigit(c)) { result = c; state = "time"; }
          else if (c === ">") { p++; return done({ type: "start", name: "", classes: [], annotation: "" }); }
          else if (c === null) return done({ type: "start", name: "", classes: [], annotation: "" });
          else { result = c; state = "start"; }
          break;
        case "start":
          if (c === "\t" || c === "\f" || c === " ") state = "annotation";
          else if (c === "\n") { buffer = c; state = "annotation"; }
          else if (c === ".") state = "class";
          else if (c === ">") { p++; return done({ type: "start", name: result, classes: classes, annotation: "" }); }
          else if (c === null) return done({ type: "start", name: result, classes: classes, annotation: "" });
          else result += c;
          break;
        case "class":
          if (c === "\t" || c === "\f" || c === " ") { classes.push(buffer); buffer = ""; state = "annotation"; }
          else if (c === "\n") { classes.push(buffer); buffer = c; state = "annotation"; }
          else if (c === ".") { classes.push(buffer); buffer = ""; }
          else if (c === ">") { p++; classes.push(buffer); return done({ type: "start", name: result, classes: classes, annotation: "" }); }
          else if (c === null) { classes.push(buffer); return done({ type: "start", name: result, classes: classes, annotation: "" }); }
          else buffer += c;
          break;
        case "annotation":
          if (c === "&") { var a = charRef(s, p); buffer += a[0]; p += a[1]; continue; }
          if (c === ">" || c === null) {
            if (c === ">") p++;
            return done({ type: "start", name: result, classes: classes, annotation: buffer.replace(/^[ \t\n\f\r]+|[ \t\n\f\r]+$/g, "").replace(/[ \t\n\f\r]+/g, " ") });
          }
          buffer += c;
          break;
        case "end":
          if (c === ">") { p++; return done({ type: "end", name: result }); }
          if (c === null) return done({ type: "end", name: result });
          result += c;
          break;
        case "time":
          if (c === ">") { p++; return done({ type: "time", value: result }); }
          if (c === null) return done({ type: "time", value: result });
          result += c;
          break;
      }
      p++;
    }
  }
  var kindOfTag = { c: "c", i: "i", b: "b", u: "u", ruby: "ruby", rt: "rt", v: "v", lang: "lang" };
  function cueTree(text, lang) {
    var root = { kind: "root", kids: [] }, cur = root, langs = [lang || ""], at = { p: 0 }, tok;
    root.parent = null;
    if (text === "") root.kids.push({ kind: "text", text: "" }); // (one empty Text)
    while (at.p < text.length) {
      tok = tokenize(text, at);
      if (tok.type === "text") cur.kids.push({ kind: "text", text: tok.value });
      else if (tok.type === "start") {
        var k = kindOfTag[tok.name];
        if (!k || k === "rt" && cur.kind !== "ruby") continue;
        var node = { kind: k, classes: tok.classes.filter(function (x) { return x !== ""; }), kids: [], parent: cur };
        if (k === "v") node.annotation = tok.annotation;
        if (k === "lang") { langs.push(tok.annotation); node.lang = tok.annotation; }
        cur.kids.push(node);
        cur = node;
      } else if (tok.type === "end") {
        if (kindOfTag[tok.name] && cur.kind === kindOfTag[tok.name]) {
          if (cur.kind === "lang") langs.pop();
          cur = cur.parent;
        } else if (tok.name === "ruby" && cur.kind === "rt") cur = cur.parent.parent;
      } else if (tok.type === "time") {
        var t = timestamp(tok.value, 0);
        if (t && t[1] === tok.value.length) cur.kids.push({ kind: "time", time: t[0] });
      }
    }
    return root;
  }
  function clock(t) {
    var ms = Math.round(t * 1000), h = Math.floor(ms / 3600000), m = Math.floor(ms / 60000) % 60, s = Math.floor(ms / 1000) % 60;
    function two(x) { return (x < 10 ? "0" : "") + x; }
    return two(h) + ":" + two(m) + ":" + two(s) + "." + ("00" + ms % 1000).slice(-3);
  }
  var tagOfKind = { c: "span", i: "i", b: "b", u: "u", ruby: "ruby", rt: "rt", v: "span", lang: "span" };
  function cueHTML(text) {
    var doc = g.document, frag = createFragment.call(doc);
    (function build(kids, into) {
      kids.forEach(function (k) {
        var n;
        if (k.kind === "text") n = createText.call(doc, k.text);
        else if (k.kind === "time") n = createPI.call(doc, "timestamp", clock(k.time));
        else {
          n = createElement.call(doc, tagOfKind[k.kind]);
          if (k.classes.length) setAttribute.call(n, "class", k.classes.join(" "));
          if (k.kind === "v") setAttribute.call(n, "title", k.annotation);
          if (k.kind === "lang") setAttribute.call(n, "lang", k.lang);
          build(k.kids, n);
        }
        appendChild.call(into, n);
      });
    })(cueTree(text).kids, frag);
    return frag;
  }

  // ------------------------------------------------------------ regions --
  function newRegionState() { return { id: "", width: 100, lines: 3, anchorX: 0, anchorY: 100, viewX: 0, viewY: 100, scroll: "" }; }
  function regionObject(r) { var o = Object.create(VTTRegion.prototype); o[$$region] = r; return o; }
  function rs(o) { var r = o && o[$$region]; if (!r) throw illegal(); return r; }
  function VTTRegion() {
    if (!new.target) throw new TypeError("Failed to construct 'VTTRegion': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$region] = newRegionState();
  }
  acc(VTTRegion.prototype, "id", function () { return rs(this).id; }, function (v) { rs(this).id = String(v); });
  acc(VTTRegion.prototype, "width", function () { return rs(this).width; }, function (v) { var r = rs(this); r.width = range(num(v, "width", "VTTRegion"), "width", "VTTRegion"); });
  acc(VTTRegion.prototype, "lines", function () { return rs(this).lines; }, function (v) { rs(this).lines = (+v >>> 0); });
  [["regionAnchorX", "anchorX"], ["regionAnchorY", "anchorY"], ["viewportAnchorX", "viewX"], ["viewportAnchorY", "viewY"]].forEach(function (p) {
    acc(VTTRegion.prototype, p[0], function () { return rs(this)[p[1]]; }, function (v) { var r = rs(this); r[p[1]] = range(num(v, p[0], "VTTRegion"), p[0], "VTTRegion"); });
  });
  acc(VTTRegion.prototype, "scroll", function () { return rs(this).scroll; }, function (v) { v = String(v); var r = rs(this); if (v === "" || v === "up") r.scroll = v; });
  iface("VTTRegion", VTTRegion);

  // --------------------------------------------------------------- cues --
  var cueSeq = 0;
  function newCueState(start, end, text) {
    return { id: "", start: start, end: end, pause: false, text: text, track: null, active: false, seq: ++cueSeq,
      region: null, vertical: "", snap: true, line: "auto", lineAlign: "start", position: "auto", positionAlign: "auto",
      size: 100, align: "center", vtt: true };
  }
  function cs(o) { var c = o && o[$$cue]; if (!c) throw illegal(); return c; }
  function cueObject(c) { var o = Object.create(VTTCue.prototype); o[$$cue] = c; c.obj = o; return o; }
  function TextTrackCue() { noCtor(); }
  Object.setPrototypeOf(TextTrackCue.prototype, EventTarget.prototype);
  Object.setPrototypeOf(TextTrackCue, EventTarget);
  var TC = TextTrackCue.prototype;
  acc(TC, "track", function () { var c = cs(this); return c.track ? c.track.obj : null; });
  acc(TC, "id", function () { return cs(this).id; }, function (v) { cs(this).id = String(v); });
  acc(TC, "startTime", function () { return cs(this).start; }, function (v) { var c = cs(this); v = num(v, "startTime", "TextTrackCue"); if (c.start !== v) { c.start = v; cueMoved(c); } });
  acc(TC, "endTime", function () { return cs(this).end; }, function (v) { var c = cs(this); v = num(v, "endTime", "TextTrackCue", true); if (c.end !== v) { c.end = v; cueMoved(c); } });
  acc(TC, "pauseOnExit", function () { return cs(this).pause; }, function (v) { cs(this).pause = !!v; });
  handler(TC, "enter");
  handler(TC, "exit");
  iface("TextTrackCue", TextTrackCue);

  function VTTCue(startTime, endTime, text) {
    if (!new.target) throw new TypeError("Failed to construct 'VTTCue': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (arguments.length < 3) throw new TypeError("Failed to construct 'VTTCue': 3 arguments required, but only " + arguments.length + " present.");
    var s = +startTime, e = +endTime;
    if (!isFinite(s)) throw new TypeError("Failed to construct 'VTTCue': The provided double value is non-finite.");
    if (e !== e || e === -Infinity) throw new TypeError("Failed to construct 'VTTCue': The provided double value is non-finite.");
    var c = newCueState(s, e, String(text));
    this[$$cue] = c;
    c.obj = this;
  }
  VTTCue.prototype = Object.create(TC, { constructor: { value: VTTCue, writable: true, configurable: true } });
  Object.setPrototypeOf(VTTCue, TextTrackCue);
  var VC = VTTCue.prototype;
  function enumAcc(name, key, values) {
    acc(VC, name, function () { return cs(this)[key]; }, function (v) { var c = cs(this); v = String(v); if (values.indexOf(v) >= 0) { c[key] = v; cueChanged(c); } });
  }
  acc(VC, "region", function () { return cs(this).region; }, function (v) {
    var c = cs(this);
    if (v !== null && v !== undefined && !(v && v[$$region])) throw new TypeError("Failed to set the 'region' property on 'VTTCue': The provided value is not of type 'VTTRegion'.");
    c.region = v || null;
    cueChanged(c);
  });
  enumAcc("vertical", "vertical", ["", "rl", "lr"]);
  acc(VC, "snapToLines", function () { return cs(this).snap; }, function (v) { var c = cs(this); c.snap = !!v; cueChanged(c); });
  // (double or "auto": a string, or an object, is the keyword or a TypeError)
  function autoOr(v, what) {
    if (typeof v === "number") { if (!isFinite(v)) throw new TypeError("Failed to set the '" + what + "' property on 'VTTCue': The provided double value is non-finite."); return v; }
    if (String(v) === "auto") return "auto";
    throw new TypeError("Failed to set the '" + what + "' property on 'VTTCue': The provided value '" + String(v) + "' is not a valid enum value of type AutoKeyword.");
  }
  acc(VC, "line", function () { return cs(this).line; }, function (v) { var c = cs(this); c.line = autoOr(v, "line"); cueChanged(c); });
  enumAcc("lineAlign", "lineAlign", ["start", "center", "end"]);
  acc(VC, "position", function () { return cs(this).position; }, function (v) {
    var c = cs(this);
    v = autoOr(v, "position");
    if (v !== "auto") range(v, "position", "VTTCue");
    c.position = v;
    cueChanged(c);
  });
  enumAcc("positionAlign", "positionAlign", ["line-left", "center", "line-right", "auto"]);
  acc(VC, "size", function () { return cs(this).size; }, function (v) { var c = cs(this); c.size = range(num(v, "size", "VTTCue"), "size", "VTTCue"); cueChanged(c); });
  enumAcc("align", "align", ["start", "center", "end", "left", "right"]);
  acc(VC, "text", function () { return cs(this).text; }, function (v) { var c = cs(this); c.text = String(v); cueChanged(c); });
  def(VC, "getCueAsHTML", function getCueAsHTML() { return cueHTML(cs(this).text); });
  iface("VTTCue", VTTCue);

  // -------------------------------------------------------- cue lists --
  // A list object's entries are its own indexed properties, kept as the
  // list changes (as a live list's are).
  function listObject(proto, items) {
    var o = Object.create(proto);
    o[$$list] = { items: [], shown: 0 };
    return o;
  }
  function setList(o, items) {
    var l = o[$$list], i;
    for (i = 0; i < items.length; i++) Object.defineProperty(o, i, { value: items[i], configurable: true, enumerable: true, writable: false });
    for (; i < l.shown; i++) delete o[i];
    l.items = items.slice();
    l.shown = items.length;
  }
  function items(o) { var l = o && o[$$list]; if (!l) throw illegal(); return l.items; }
  function TextTrackCueList() { noCtor(); }
  acc(TextTrackCueList.prototype, "length", function () { return items(this).length; });
  def(TextTrackCueList.prototype, "getCueById", function getCueById(id) {
    id = String(id);
    if (id === "") return null;
    var l = items(this);
    for (var i = 0; i < l.length; i++) if (l[i][$$cue].id === id) return l[i];
    return null;
  });
  TextTrackCueList.prototype[Symbol.iterator] = Array.prototype[Symbol.iterator];
  iface("TextTrackCueList", TextTrackCueList);

  // -------------------------------------------------------------- tracks --
  // A track's state: its cues in cue order, its lists, its media element
  // (and <track>, if it's one's).
  function ts(o) { var t = o && o[$$track]; if (!t) throw illegal(); return t; }
  function TextTrack() { noCtor(); }
  Object.setPrototypeOf(TextTrack.prototype, EventTarget.prototype);
  Object.setPrototypeOf(TextTrack, EventTarget);
  var TT = TextTrack.prototype;
  function newTrack(kind, label, language, el) {
    var o = Object.create(TT);
    var t = { obj: o, kind: kind, label: label, language: language, mode: "disabled", cues: [], media: null, el: el || null,
      readiness: el ? 0 : 2, cueList: listObject(TextTrackCueList.prototype), activeList: listObject(TextTrackCueList.prototype), added: 0 };
    o[$$track] = t;
    return t;
  }
  var kinds = ["subtitles", "captions", "descriptions", "chapters", "metadata"];
  acc(TT, "kind", function () { var t = ts(this); return t.el ? t.el.kind : t.kind; });
  acc(TT, "label", function () { var t = ts(this); return t.el ? (getAttribute.call(t.el, "label") || "") : t.label; });
  acc(TT, "language", function () { var t = ts(this); return t.el ? (getAttribute.call(t.el, "srclang") || "") : t.language; });
  acc(TT, "id", function () { var t = ts(this); return t.el ? (getAttribute.call(t.el, "id") || "") : ""; });
  acc(TT, "inBandMetadataTrackDispatchType", function () { ts(this); return ""; });
  acc(TT, "sourceBuffer", function () { ts(this); return null; });
  acc(TT, "mode", function () { return ts(this).mode; }, function (v) {
    var t = ts(this);
    v = String(v);
    if (v !== "disabled" && v !== "hidden" && v !== "showing") return;
    setMode(t, v);
  });
  acc(TT, "cues", function () { var t = ts(this); if (t.mode === "disabled") return null; relistCues(t); return t.cueList; });
  acc(TT, "activeCues", function () { var t = ts(this); if (t.mode === "disabled") return null; relistCues(t); return t.activeList; });
  def(TT, "addCue", function addCue(cue) {
    var t = ts(this);
    if (!(cue && cue[$$cue])) throw new TypeError("Failed to execute 'addCue' on 'TextTrack': parameter 1 is not of type 'TextTrackCue'.");
    var c = cue[$$cue];
    if (c.track) takeCue(c.track, c);
    c.seq = ++cueSeq;
    putCue(t, c);
    newlyIntroduced(t, c);
    changed(t);
  });
  def(TT, "removeCue", function removeCue(cue) {
    var t = ts(this);
    if (!(cue && cue[$$cue])) throw new TypeError("Failed to execute 'removeCue' on 'TextTrack': parameter 1 is not of type 'TextTrackCue'.");
    var c = cue[$$cue];
    if (c.track !== t) throw new DOMException("Failed to execute 'removeCue' on 'TextTrack': The specified cue is not listed in the TextTrack's list of cues.", "NotFoundError");
    takeCue(t, c);
    changed(t);
  });
  handler(TT, "cuechange");
  iface("TextTrack", TextTrack);

  // relistCues: a track's lists, live, show its cues (and those active).
  function relistCues(t) {
    setList(t.cueList, t.cues.map(function (c) { return c.obj; }));
    setList(t.activeList, t.cues.filter(function (c) { return c.active; }).map(function (c) { return c.obj; }));
  }
  function cueOrder(a, b) { return a.start - b.start || b.end - a.end || a.seq - b.seq; }
  function putCue(t, c) {
    c.track = t;
    var l = t.cues, i = l.length;
    while (i > 0 && cueOrder(l[i - 1], c) > 0) i--;
    l.splice(i, 0, c);
    relistCues(t);
  }
  function takeCue(t, c) {
    var i = t.cues.indexOf(c);
    if (i >= 0) t.cues.splice(i, 1);
    c.track = null;
    c.active = false;
    relistCues(t);
  }
  function cueMoved(c) {
    var t = c.track;
    if (!t) return;
    var i = t.cues.indexOf(c);
    if (i >= 0) t.cues.splice(i, 1);
    putCue(t, c);
    changed(t);
  }
  function cueChanged(c) { if (c.track) shown(c.track); }
  // newlyIntroduced: a cue added to a track of a media element (a missed
  // cue it is not, the next time time marches on).
  function newlyIntroduced(t, c) { var m = t.media && mt(t.media); if (m) m.fresh.push(c); }
  function changed(t) { if (t.media) soon(t.media); }
  function shown(t) { if (t.media && t.mode === "showing") paint(t.media); }

  function setMode(t, v) {
    if (t.mode === v) return;
    var was = t.mode;
    t.mode = v;
    if (v === "disabled") t.cues.forEach(function (c) { c.active = false; });
    if (t.el && v !== "disabled") startLoading(t);
    if (v === "disabled") release(t.media);
    if (t.media) {
      var m = mt(t.media);
      if (!m.changePending) {
        m.changePending = true;
        task(function () { m.changePending = false; fire(m.list, new Event("change")); });
      }
      soon(t.media);
      if (was === "showing" || v === "showing") paint(t.media);
    }
  }

  // TextTrackList: a media element's tracks (those of its <track>s in
  // tree order, then those addTextTrack made).
  function TextTrackList() { noCtor(); }
  Object.setPrototypeOf(TextTrackList.prototype, EventTarget.prototype);
  Object.setPrototypeOf(TextTrackList, EventTarget);
  var TL = TextTrackList.prototype;
  function lst(o) { var m = o && o[$$list]; if (!m) throw illegal(); return m; }
  acc(TL, "length", function () { return lst(this).items.length; });
  def(TL, "getTrackById", function getTrackById(id) {
    id = String(id);
    var l = lst(this).items;
    for (var i = 0; i < l.length; i++) if (l[i].id === id) return l[i];
    return null;
  });
  TL[Symbol.iterator] = Array.prototype[Symbol.iterator];
  handler(TL, "change");
  handler(TL, "addtrack");
  handler(TL, "removetrack");
  iface("TextTrackList", TextTrackList);
  // (a SourceBuffer's: its in-band text tracks, of which there are none)
  hooks.emptyList = function () { var l = Object.create(TL); l[$$list] = { items: [], shown: 0 }; return l; };

  // A media element's text track state.
  var medias = new WeakMap();
  function mt(el) {
    var m = medias.get(el);
    if (!m) {
      var list = Object.create(TL);
      list[$$list] = { items: [], shown: 0 };
      m = { el: el, list: list, tracks: [], waiters: [], last: null, jumped: true, fresh: [], selected: false, selecting: false,
        changePending: false, timer: 0, soon: false, painted: "" };
      medias.set(el, m);
    }
    return m;
  }
  function relist(m) {
    // <track>s' tracks in tree order first, then the others as added.
    var els = m.tracks.filter(function (t) { return t.el; }), rest = m.tracks.filter(function (t) { return !t.el; });
    els.sort(function (a, b) { return a.el === b.el ? 0 : a.el.compareDocumentPosition(b.el) & 4 ? -1 : 1; });
    rest.sort(function (a, b) { return a.added - b.added; });
    m.tracks = els.concat(rest);
    setList(m.list, m.tracks.map(function (t) { return t.obj; }));
  }
  var added = 0;
  function addTrack(el, t) {
    var m = mt(el);
    t.media = el;
    t.added = ++added;
    m.tracks.push(t);
    relist(m);
    task(function () { fire(m.list, new TrackEvent("addtrack", { track: t.obj })); });
  }
  function removeTrack(el, t) {
    var m = mt(el), i = m.tracks.indexOf(t);
    if (i < 0) return;
    m.tracks.splice(i, 1);
    t.media = null;
    t.cues.forEach(function (c) { c.active = false; });
    relist(m);
    task(function () { fire(m.list, new TrackEvent("removetrack", { track: t.obj })); });
    release(el);
    soon(el);
    paint(el);
  }

  // syncTracks: the <track> children el has now are its (the parser's
  // are told of only once it's done).
  function syncTracks(el) {
    for (var k = el.firstElementChild; k; k = k.nextElementSibling) {
      if (k instanceof TrackEl && trackOf(k).media !== el) moved(k);
    }
  }
  acc(M, "textTracks", function () { if (!isMedia(this)) throw illegal(); syncTracks(this); return mt(this).list; });
  def(M, "addTextTrack", function addTextTrack(kind, label, language) {
    if (!isMedia(this)) throw illegal();
    if (arguments.length < 1) throw new TypeError("Failed to execute 'addTextTrack' on 'HTMLMediaElement': 1 argument required, but only 0 present.");
    kind = String(kind);
    if (kinds.indexOf(kind) < 0) throw new TypeError("Failed to execute 'addTextTrack' on 'HTMLMediaElement': The provided value '" + kind + "' is not a valid enum value of type TextTrackKind.");
    var t = newTrack(kind, label === undefined ? "" : String(label), language === undefined ? "" : String(language), null);
    t.mode = "hidden";
    addTrack(this, t);
    return t.obj;
  });

  // ------------------------------------------------------------ <track> --
  var trackEls = new WeakMap();
  function trackOf(el) {
    var t = trackEls.get(el);
    if (!t) { t = newTrack("", "", "", el); trackEls.set(el, t); }
    return t;
  }
  [["NONE", 0], ["LOADING", 1], ["LOADED", 2], ["ERROR", 3]].forEach(function (k) {
    Object.defineProperty(TrackEl, k[0], { value: k[1], enumerable: true });
    Object.defineProperty(T, k[0], { value: k[1], enumerable: true });
  });
  acc(T, "readyState", function () { if (!(this instanceof TrackEl)) throw illegal(); return trackOf(this).readiness; });
  acc(T, "track", function () {
    if (!(this instanceof TrackEl)) throw illegal();
    var p = parentOf(this);
    if (p && isMedia(p)) syncTracks(p);
    return trackOf(this).obj;
  });

  // moved: a <track> was put in, or taken out of, an element.
  function moved(el) {
    var t = trackOf(el), p = parentOf(el);
    if (t.media && t.media !== p) removeTrack(t.media, t);
    if (p && isMedia(p) && t.media !== p) {
      addTrack(p, t);
      autoSelect(p);
      if (t.mode !== "disabled") startLoading(t); // (enabled before it had a media element)
    }
  }
  // autoSelect: the media element's automatic text track selection, a
  // task after a <track>'s been added (once, until it loads again).
  function autoSelect(el) {
    var m = mt(el);
    if (m.selected || m.selecting) return;
    m.selecting = true;
    task(function () { doSelect(el); });
  }
  // doSelect: honor user preferences (ours are none: the defaults).
  function doSelect(el) {
    var m = mt(el);
    m.selecting = false;
    if (m.selected) return;
    m.selected = true;
    (function () {
      select(m, ["subtitles", "captions"]);
      select(m, ["descriptions"]);
      select(m, ["chapters"]);
      m.tracks.forEach(function (t) {
        if (t.el && t.el.kind === "metadata" && hasAttribute.call(t.el, "default") && t.mode === "disabled") setMode(t, "hidden");
      });
      release(el);
    })();
  }
  function select(m, set) {
    var cands = m.tracks.filter(function (t) { return set.indexOf(t.obj.kind) >= 0; });
    if (cands.some(function (t) { return t.mode === "showing"; })) return;
    for (var i = 0; i < cands.length; i++) {
      var t = cands[i];
      if (t.el && hasAttribute.call(t.el, "default") && t.mode === "disabled") { setMode(t, "showing"); return; }
    }
  }

  // startLoading: the track processing model, from its fetch to its
  // load (or error) event.
  function startLoading(t) {
    if (t.loading || t.readiness === 2 || t.readiness === 3) return;
    var p = parentOf(t.el);
    if (!p || !isMedia(p) || t.mode === "disabled") return;
    t.loading = true;
    var gen = t.gen = (t.gen || 0) + 1;
    t.srcSeen = currentSrc(t.el);
    Promise.resolve().then(function () {
      if (t.gen !== gen) return;
      t.readiness = 1;
      var src = currentSrc(t.el), url = null;
      if (src !== null) { try { url = new URL(src, baseURIOf.call(t.el)).href; } catch (e) {} }
      var media = parentOf(t.el), cors = media && isMedia(media) ? getAttribute.call(media, "crossorigin") : null;
      function fail() {
        if (t.gen !== gen) return;
        t.loading = false;
        t.readiness = 3;
        task(function () { fire(t.el, new Event("error")); });
        release(t.media);
      }
      if (url === null || src === "") { fail(); return; }
      var opts = cors === null ? { mode: "same-origin", credentials: "same-origin" } : { mode: "cors", credentials: cors === "use-credentials" ? "include" : "same-origin" };
      host.forTrack(true);
      var got;
      try { got = fetch.call(g, url, opts); } finally { host.forTrack(false); }
      got.then(function (r) {
        if (!r.ok) throw new Error("status");
        return responseText.call(r);
      }).then(function (text) {
        if (t.gen !== gen) return;
        var out = parseVTT(text);
        if (!out) { fail(); return; }
        out.cues.forEach(function (c) { cueObject(c); putCue(t, c); newlyIntroduced(t, c); });
        t.loading = false;
        t.readiness = 2;
        changed(t);
        task(function () { fire(t.el, new Event("load")); });
        release(t.media);
      }, fail);
    });
  }
  function currentSrc(el) { return hasAttribute.call(el, "src") ? el.src : null; }
  // srcChanged: a <track>'s src changed: its cues go, and it loads again
  // if it's enabled.
  function srcChanged(el) {
    var t = trackOf(el);
    if (t.srcSeen !== undefined && t.srcSeen === currentSrc(el)) return; // (set to what it was)
    var aborted = t.loading && t.readiness === 1 && t.mode !== "disabled"; // (its fetch had begun)
    t.cues.slice().forEach(function (c) { takeCue(t, c); });
    t.loading = false;
    if (aborted) task(function () { fire(el, new Event("error")); }); // (the load it was in the middle of failed)
    t.gen = (t.gen || 0) + 1; // (what was loading is dropped)
    t.readiness = 0;
    changed(t);
    if (t.mode !== "disabled") startLoading(t);
  }

  // ------------------------------------------------- time marches on --
  // soon: time marches on, once the script that changed things is done.
  function soon(el) {
    var m = mt(el);
    if (m.soon) return;
    m.soon = true;
    Promise.resolve().then(function () { m.soon = false; marches(el, false); });
  }
  function marches(el, monotonic) {
    var m = mt(el), now = el.currentTime, current = [], other = [], missed = [], nothing = el.readyState === 0;
    var tracks = m.tracks.filter(function (t) { return t.mode !== "disabled"; });
    tracks.forEach(function (t) {
      t.cues.forEach(function (c) { (!nothing && c.start <= now && c.end > now ? current : other).push(c); });
    });
    var normal = monotonic && !m.jumped && m.last !== null && now >= m.last;
    if (normal && now > m.last) missed = other.filter(function (c) {
      // (a cue ending before it starts ends when it starts; those at the
      // last time were done then)
      var end = Math.max(c.start, c.end);
      return c.start >= m.last && end <= now && (c.start > m.last || end > m.last);
    });
    m.last = now;
    m.jumped = false;
    missed = missed.filter(function (c) { return m.fresh.indexOf(c) < 0; });
    m.fresh = [];
    schedule(el, m, tracks, now);
    if (current.every(function (c) { return c.active; }) && !other.some(function (c) { return c.active; }) && !missed.length) return;
    if (normal && !el.paused && other.some(function (c) { return c.pause && (c.active || missed.indexOf(c) >= 0); })) el.pause();
    var events = [], affected = [];
    function prepare(type, c, time) {
      events.push({ type: type, cue: c, time: time });
      if (affected.indexOf(c.track) < 0) affected.push(c.track);
    }
    missed.forEach(function (c) { prepare("enter", c, c.start); });
    other.forEach(function (c) { if (c.active || missed.indexOf(c) >= 0) prepare("exit", c, Math.max(c.start, c.end)); });
    current.forEach(function (c) { if (!c.active) prepare("enter", c, c.start); });
    events.sort(function (a, b) {
      return a.time - b.time || trackOrder(m, a.cue.track, b.cue.track) || cueOrder(a.cue, b.cue) || (a.type === "enter" ? 0 : 1) - (b.type === "enter" ? 0 : 1);
    });
    events.forEach(function (e) { task(function () { fire(e.cue.obj, new Event(e.type)); }); });
    affected.sort(function (a, b) { return trackOrder(m, a, b); });
    affected.forEach(function (t) {
      task(function () {
        fire(t.obj, new Event("cuechange"));
        if (t.el) fire(t.el, new Event("cuechange"));
      });
    });
    current.forEach(function (c) { c.active = true; });
    other.forEach(function (c) { c.active = false; });
    tracks.forEach(relistCues);
    paint(el);
  }
  function trackOrder(m, a, b) { return m.tracks.indexOf(a) - m.tracks.indexOf(b); }
  // schedule: time marches on again at the next cue's start or end,
  // while the element plays.
  function schedule(el, m, tracks, now) {
    if (m.timer) { g.clearTimeout(m.timer); m.timer = 0; }
    if (el.paused || el.seeking) return;
    var next = Infinity;
    tracks.forEach(function (t) {
      t.cues.forEach(function (c) {
        if (c.start > now && c.start < next) next = c.start;
        if (c.end > now && c.end < next) next = c.end;
      });
    });
    if (next === Infinity) return;
    var rate = el.playbackRate || 1;
    m.timer = g.setTimeout(function () { m.timer = 0; marches(el, true); }, Math.max(0, (next - now) / rate * 1000) + 1);
  }

  // The media element's side tells of what moves its time.
  hooks.time = function (el, why) {
    if (why === "load") syncTracks(el);
    var m = medias.get(el);
    if (!m || !m.tracks.length) return;
    if (why === "seek" || why === "load") m.jumped = true;
    if (why === "load") { m.last = null; if (m.selecting) doSelect(el); } // (its task would have run by now)
    marches(el, true); // (m.jumped says when it wasn't monotonic)
  };
  // wait: whether el has pending text tracks (those loading, or that
  // may be selected yet); f runs once it has none.
  function pending(m) {
    return m.selecting || m.tracks.some(function (t) { return t.el && t.mode !== "disabled" && t.readiness < 2; });
  }
  hooks.wait = function (el, f) {
    syncTracks(el);
    var m = mt(el);
    if (!pending(m)) return false;
    m.waiters.push(f);
    return true;
  };
  function release(el) {
    var m = el && medias.get(el);
    if (!m || !m.waiters.length || pending(m)) return;
    var ws = m.waiters;
    m.waiters = [];
    task(function () { ws.forEach(function (f) { f(); }); });
  }
  hooks.track = function (el, why) {
    if (!(el instanceof TrackEl)) return;
    if (why === "track-src") srcChanged(el);
    else moved(el);
  };

  // ----------------------------------------------------------- showing --
  // paint: tells the engine which cues to draw over the video now: those
  // active in its showing tracks, with their settings and their text's
  // runs (each with its italic, bold and underline).
  function paint(el) {
    var m = mt(el), shows = [];
    m.tracks.forEach(function (t) {
      if (t.mode !== "showing" || (t.obj.kind !== "subtitles" && t.obj.kind !== "captions")) return;
      t.cues.forEach(function (c) {
        if (!c.active || !c.vtt) return;
        var runs = [];
        (function walk(kids, st) {
          kids.forEach(function (k) {
            if (k.kind === "text") { runs.push([k.text, st.i ? 1 : 0, st.b ? 1 : 0, st.u ? 1 : 0]); return; }
            if (k.kind === "time" || k.kind === "rt") return;
            walk(k.kids || [], { i: st.i || k.kind === "i", b: st.b || k.kind === "b", u: st.u || k.kind === "u" });
          });
        })(cueTree(c.text).kids, {});
        var r = c.region && c.region[$$region];
        shows.push({ runs: runs, vertical: c.vertical, snap: c.snap, line: c.line, lineAlign: c.lineAlign, position: c.position,
          positionAlign: c.positionAlign, size: c.size, align: c.align, order: m.tracks.indexOf(t) * 1e6 + t.cues.indexOf(c),
          region: r && c.line === "auto" && c.size === 100 && c.vertical === "" ? r : null });
      });
    });
    var json = JSON.stringify(shows);
    if (json === m.painted) return;
    m.painted = json;
    if (host.mediaCues) host.mediaCues(el, json);
  }
})(globalThis);
