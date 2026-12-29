// EditContext, TextFormat and HTMLElement.editContext: typing in an element
// goes to its EditContext's text (the page shows it as it likes) rather
// than the document. The engine has which element has one (host.ecOf,
// host.ecSet), and calls what host.setContextFn is given with what the user
// does in it: contextFn(element, inputType, data, ranges). As Chrome's are.
// Run after the interfaces, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.document || !g.EventTarget || !g.HTMLElement || !g.DOMRect) return;
  var EventTarget = g.EventTarget, DOMException = g.DOMException, DOMRect = g.DOMRect;
  var StaticRange = g.StaticRange, selection = g.getSelection;
  var $ = host.priv("editContext"), $f = host.priv("textFormat"), rectOf = g.DOMRectReadOnly.prototype;

  function iface(f, name) {
    Object.defineProperty(f.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(g, name, { value: f, writable: true, configurable: true, enumerable: false });
  }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function dict(v, what, name) {
    if (v === undefined || v === null) return {};
    if (typeof v !== "object" && typeof v !== "function") throw new TypeError("Failed to construct '" + what + "': The provided value is not of type '" + name + "'.");
    return v;
  }
  function st(o) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s) throw new TypeError("Illegal invocation");
    return s;
  }
  function long(v) { return v === undefined ? 0 : v >>> 0; }

  // --------------------------------------------------------- EditContext --
  class EditContext extends EventTarget {
    constructor() {
      super();
      var d = dict(arguments[0], "EditContext", "EditContextInit");
      var end = long(d.selectionEnd), start = long(d.selectionStart), text = d.text === undefined ? "" : String(d.text), me = this;
      this[$] = { text: text, start: Math.min(start, text.length), end: Math.min(end, text.length), el: null, first: 0, rects: [], at: null, from: 0, to: 0,
        // (its events, made and told in the window it's of)
        fire: function (type, init, kind) { host.fireTrusted(me, new g[kind || "TextUpdateEvent"](type, Object.assign({ cancelable: true }, init))); } };
    }
  }
  var P = EditContext.prototype;
  ["text", "selectionStart", "selectionEnd", "characterBoundsRangeStart"].forEach(function (k, i) {
    var f = ["text", "start", "end", "first"][i];
    acc(P, k, function () { return st(this)[f]; });
  });
  ["textupdate", "textformatupdate", "characterboundsupdate", "compositionstart", "compositionend"].forEach(function (name) {
    var slot = host.priv("on" + name);
    acc(P, "on" + name, function () { st(this); return this[slot] || null; }, function (f) {
      st(this);
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  });
  function def(name, n, f) {
    var m = { [name]: function () {
      var s = st(this);
      if (arguments.length < n) throw new TypeError("Failed to execute '" + name + "' on 'EditContext': " + n + " argument" + (n > 1 ? "s" : "") + " required, but only " + arguments.length + " present.");
      return f.apply(s, arguments);
    } }[name];
    Object.defineProperty(m, "length", { value: n, configurable: true });
    Object.defineProperty(P, name, { value: m, writable: true, configurable: true, enumerable: true });
  }
  function isRect(r) { return r !== null && typeof r === "object" && r instanceof DOMRect; }
  function copy(r) { return new DOMRect(r.x, r.y, Math.max(0, r.width), Math.max(0, r.height)); }
  def("attachedElements", 0, function () { return this.el ? [this.el] : []; });
  def("characterBounds", 0, function () { return this.rects.map(copy); });
  def("updateCharacterBounds", 2, function (start, bounds) {
    var w = "Failed to execute 'updateCharacterBounds' on 'EditContext': ", list = [];
    start = start >>> 0;
    if (bounds === null || typeof bounds !== "object" && typeof bounds !== "function" || typeof bounds[Symbol.iterator] !== "function") throw new TypeError(w + "The provided value cannot be converted to a sequence.");
    for (var r of bounds) {
      if (!isRect(r)) throw new TypeError(w + "Failed to convert value to 'DOMRect'.");
      list.push(copy(r));
    }
    this.first = start; this.rects = list;
  });
  ["updateControlBounds", "updateSelection", "updateSelectionBounds"].forEach(function (name) {
    if (name === "updateSelection") {
      def(name, 2, function (a, b) {
        a = a >>> 0; b = b >>> 0;
        this.start = Math.min(a, this.text.length); this.end = Math.min(b, this.text.length);
      });
    } else {
      def(name, 1, function (r) { if (!isRect(r)) throw new TypeError("Failed to execute '" + name + "' on 'EditContext': parameter 1 is not of type 'DOMRect'."); if (name === "updateSelectionBounds" || !this.at) this.at = [r.x, r.y, r.width, r.height]; });
    }
  });
  def("updateText", 3, function (a, b, text) {
    a = a >>> 0; b = b >>> 0; text = String(text);
    if (a > b) { var t = a; a = b; b = t; }
    this.text = this.text.slice(0, a) + text + this.text.slice(b); // (the selection stays, past its end or not)
  });
  iface(EditContext, "EditContext");

  // ---------------------------------------------------------- TextFormat --
  var styles = ["none", "solid", "dotted", "dashed", "wavy"], thicks = ["none", "thin", "thick"];
  class TextFormat {
    constructor() {
      var d = dict(arguments[0], "TextFormat", "TextFormatInit");
      function one(k, of, type) {
        var v = d[k];
        if (v === undefined) return "none";
        v = String(v);
        if (of.indexOf(v) < 0) throw new TypeError("Failed to construct 'TextFormat': Failed to read the '" + k + "' property from 'TextFormatInit': The provided value '" + v + "' is not a valid enum value of type " + type + ".");
        return v;
      }
      var end = long(d.rangeEnd), start = long(d.rangeStart);
      this[$f] = { rangeStart: start, rangeEnd: end, underlineStyle: one("underlineStyle", styles, "UnderlineStyle"),
        underlineThickness: one("underlineThickness", thicks, "UnderlineThickness") };
    }
  }
  ["rangeStart", "rangeEnd", "underlineStyle", "underlineThickness"].forEach(function (k) {
    acc(TextFormat.prototype, k, function () {
      var s = this !== null && typeof this === "object" ? this[$f] : undefined;
      if (!s) throw new TypeError("Illegal invocation");
      return s[k];
    });
  });
  iface(TextFormat, "TextFormat");

  // --------------------------------------------- HTMLElement.editContext --
  acc(g.HTMLElement.prototype, "editContext", function () { return host.ecOf(this); }, function (v) {
    var was = host.ecOf(this), no = "Failed to set the 'editContext' property on 'HTMLElement': ";
    if (v === undefined) v = null;
    if (v !== null && !(typeof v === "object" && v[$])) throw new TypeError(no + "Failed to convert value to 'EditContext'.");
    if (!host.ecMay(this)) throw new DOMException(no + "This element does not support EditContext", "NotSupportedError");
    if (v === was) return;
    if (v && v[$].el) throw new DOMException(no + "An EditContext can be only be associated with a single element", "NotSupportedError");
    if (comp && was && comp.s === was[$]) finish();
    if (was) was[$].el = null;
    if (v) v[$].el = this;
    host.ecSet(this, v, v && v[$]);
  });

  // ------------------------------------------------------ what's typed --
  // back and ahead are how much a deleting key takes: a character as it's
  // seen, or a word with the spaces before it.
  var seg = null;
  function back(t, word) {
    if (word) { t = t.slice(-1000); var m = /(?:[\p{L}\p{N}\p{M}_]+|[^\s\p{L}\p{N}\p{M}_]+)?\s*$/u.exec(t); return m[0].length || (t ? 1 : 0); }
    if (!t) return 0;
    seg = seg || new g.Intl.Segmenter(undefined, { granularity: "grapheme" });
    var n = 0;
    t = t.slice(-128);
    for (var s of seg.segment(t)) n = s.segment.length;
    return n;
  }
  function ahead(t, word) {
    if (word) { t = t.slice(0, 1000); var m = /^\s*(?:[\p{L}\p{N}\p{M}_]+|[^\s\p{L}\p{N}\p{M}_]+)?/u.exec(t); return m[0].length || (t ? 1 : 0); }
    if (!t) return 0;
    seg = seg || new g.Intl.Segmenter(undefined, { granularity: "grapheme" });
    for (var s of seg.segment(t.slice(0, 128))) return s.segment.length;
    return 0;
  }
  function put(s, a, b, text) {
    s.text = s.text.slice(0, a) + text + s.text.slice(b);
    s.start = s.end = a + text.length;
    s.fire("textupdate", { updateRangeStart: a, updateRangeEnd: b, text: text, selectionStart: s.start, selectionEnd: s.end });
  }
  // What an input method's writing: whose text (s), from a to b in it. As
  // Chrome's, the page has no beforeinput of it.
  var comp = null;
  function formats(s, a, b) {
    s.fire("textformatupdate", { textFormats: a < b ? [new TextFormat({ rangeStart: a, rangeEnd: b, underlineStyle: "solid", underlineThickness: "thin" })] : [] }, "TextFormatUpdateEvent");
  }
  function finish() {
    var c = comp;
    comp = null;
    c.s.from = c.s.to = 0;
    host.composing(false, null);
    formats(c.s, 0, 0);
    c.s.fire("compositionend", { data: c.text }, "CompositionEvent");
  }
  function compose(text, at, last) {
    var el = host.ecNow(), s = el && host.ecOf(el)[$];
    if (comp && comp.s !== s) finish();
    if (!s) return;
    if (!comp) {
      if (!text) return;
      comp = { s: s, a: Math.min(s.start, s.end), b: Math.max(s.start, s.end), text: "" };
      host.composing(true, null);
      s.fire("compositionstart", { data: text }, "CompositionEvent");
      if (!comp) return;
    }
    var c = comp, b = c.b;
    s.text = s.text.slice(0, c.a) + text + s.text.slice(b);
    c.b = c.a + text.length; c.text = text;
    s.from = c.a; s.to = c.b;
    s.start = s.end = c.a + (last ? text.length : at);
    s.fire("textupdate", { updateRangeStart: c.a, updateRangeEnd: b, text: text, selectionStart: s.start, selectionEnd: s.end });
    if (comp !== c) return;
    if (last || !text) { finish(); return; }
    formats(s, c.a, c.b);
    if (comp === c) s.fire("characterboundsupdate", { rangeStart: c.a, rangeEnd: c.b, cancelable: false }, "CharacterBoundsUpdateEvent");
  }
  host.setComposeFn(1, function (before, after, commit, text, at) {
    var el = host.ecNow(), s = el && host.ecOf(el)[$];
    if (!s) return;
    if ((before || after) && !comp) {
      var a = Math.max(0, Math.min(s.start, s.end) - before), b = Math.min(s.text.length, Math.max(s.start, s.end) + after);
      if (a < b) put(s, a, b, "");
    }
    if (commit) { if (comp) compose(commit, 0, true); else typed(el, "insertText", commit, false, null); }
    if (text || comp && !commit) compose(text, at, false);
  }, function () { if (comp) finish(); });
  host.setContextFn(typed);
  function typed (el, inputType, data, ranges, dt) {
    if (host.ecOf(el)[$].start !== host.ecOf(el)[$].end) inputType = inputType.replace(/^deleteWord/, "deleteContent");
    var at = ranges && selection().getRangeAt(0);
    ranges = at && [new StaticRange({ startContainer: at.startContainer, startOffset: at.startOffset, endContainer: at.endContainer, endOffset: at.endOffset })];
    if (!host.fireInput(el, "beforeinput", inputType, inputType === "insertText" ? data : null, true, dt, ranges)) return;
    el = host.ecNow(); // (its context, or the focus, may be another's by now)
    var c = el && host.ecOf(el);
    if (!c) return;
    var s = c[$], n = s.text.length, a = Math.min(s.start, s.end, n), b = Math.min(Math.max(s.start, s.end), n);
    if (inputType === "insertText") { put(s, a, b, data); return; }
    var m = /^delete(Content|Word)(Backward|Forward)$/.exec(inputType);
    if (!m) return;
    if (a === b) {
      if (m[2] === "Backward") a -= back(s.text.slice(0, a), m[1] === "Word");
      else b += ahead(s.text.slice(b), m[1] === "Word");
    }
    if (a !== b) put(s, a, b, "");
  }
})(globalThis);
