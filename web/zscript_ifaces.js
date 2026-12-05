// The interfaces of the browser's single objects (navigator, screen,
// history, performance, location, the window), DOMRect and Selection,
// as WebIDL makes them: a constructor scripts can't call, and the
// members on its prototype (location's stay its own: they're
// [LegacyUnforgeable]). Run after the prelude, before the interfaces
// are tagged (finishInterfaces). It gives the engine back what it makes
// rects with.
(function (g) {
  "use strict";
  function illegal(name) {
    var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
    return C;
  }
  function define(name, C) {
    Object.defineProperty(g, name, { value: C, writable: true, configurable: true });
  }
  // iface gives obj interface name (inheriting parent's), its own
  // members moved to the prototype unless keepOwn.
  function iface(name, parent, obj, keepOwn) {
    var C = typeof g[name] === "function" ? g[name] : null;
    if (!C) {
      C = illegal(name);
      C.prototype = Object.create(parent ? parent.prototype : Object.prototype, {
        constructor: { value: C, writable: true, configurable: true }
      });
      if (parent) Object.setPrototypeOf(C, parent);
      define(name, C);
    }
    var P = C.prototype;
    if (obj && !keepOwn) {
      Object.getOwnPropertyNames(obj).forEach(function (k) {
        var d = Object.getOwnPropertyDescriptor(obj, k);
        if (!d.configurable || Object.prototype.hasOwnProperty.call(P, k)) return;
        if ("value" in d && typeof d.value !== "function") {
          var v = d.value;
          var get = { ["get " + k]: function () { if (this !== obj) throw new TypeError("Illegal invocation"); return v; } }["get " + k];
          var set;
          if (d.writable) set = { ["set " + k]: function (x) { if (this !== obj) throw new TypeError("Illegal invocation"); v = x; } }["set " + k];
          Object.defineProperty(P, k, { get: get, set: set, enumerable: true, configurable: true });
        } else {
          d.enumerable = true;
          Object.defineProperty(P, k, d);
        }
        delete obj[k];
      });
    }
    if (obj) Object.setPrototypeOf(obj, P);
    return C;
  }

  // navigator: no plugins or PDF viewer here, so empty lists, as
  // browsers without one give.
  var nav = g.navigator;
  function emptyList(name, itemName) {
    var C = illegal(name);
    var P = C.prototype;
    Object.defineProperty(P, "length", { get: function length() { return 0; }, enumerable: true, configurable: true });
    P.item = function item() { return null; };
    P.namedItem = function namedItem() { return null; };
    if (name === "PluginArray") P.refresh = function refresh() {};
    P[Symbol.iterator] = Array.prototype.values;
    define(name, C);
    define(itemName, illegal(itemName));
    return Object.create(P);
  }
  if (nav) {
    var plugins = emptyList("PluginArray", "Plugin"), mimes = emptyList("MimeTypeArray", "MimeType");
    Object.defineProperty(nav, "plugins", { value: plugins, configurable: true, writable: true });
    Object.defineProperty(nav, "mimeTypes", { value: mimes, configurable: true, writable: true });
    if (!("pdfViewerEnabled" in nav)) Object.defineProperty(nav, "pdfViewerEnabled", { value: false, configurable: true, writable: true });
    if (nav.userAgentData) iface("NavigatorUAData", null, nav.userAgentData);
    iface("Navigator", null, nav);
    define("clientInformation", nav);
  }
  if (g.screen) iface("Screen", g.EventTarget, g.screen);
  if (g.history) iface("History", null, g.history);
  if (g.performance) iface("Performance", g.EventTarget, g.performance);
  if (g.location) iface("Location", null, g.location, true);
  if (g.document && g.document.implementation) iface("DOMImplementation", null, g.document.implementation);

  // The window: its members stay its own (Window is [Global]); its
  // prototype is Window's.
  var W = illegal("Window");
  W.prototype = Object.getPrototypeOf(g);
  Object.defineProperty(W.prototype, "constructor", { value: W, writable: true, configurable: true });
  Object.setPrototypeOf(W, g.EventTarget);
  define("Window", W);
  delete g[Symbol.toStringTag]; // the engine's "global": a window is a Window
  // The window's attributes are accessors, as WebIDL makes them: the
  // [Replaceable] ones become a script's own value when set; location
  // navigates; name is the window's name.
  // (A worker's are configurable: its scope takes them away.)
  var unforgeable = g.__forWorker ? {} : { window: 1, document: 1, location: 1, top: 1 };
  delete g.__forWorker;
  var replaceable = { self: 1, frames: 1, screen: 1, performance: 1, clientInformation: 1, opener: 1, parent: 1, length: 1, origin: 1 };
  ["window", "self", "document", "location", "frames", "navigator", "clientInformation", "screen", "history", "performance",
   "localStorage", "sessionStorage", "crypto", "customElements", "closed", "frameElement", "opener", "origin",
   "isSecureContext", "name"].forEach(function (k) {
    var d = Object.getOwnPropertyDescriptor(g, k);
    if (!d || !("value" in d) || !d.configurable) return;
    var v = d.value, set;
    if (k === "location") set = function (x) { v.href = x; };
    else if (k === "name" || k === "opener") set = function (x) { v = k === "name" ? String(x) : x; };
    else if (replaceable[k]) set = function (x) { Object.defineProperty(g, k, { value: x, writable: true, enumerable: true, configurable: true }); };
    Object.defineProperty(g, k, {
      get: { ["get " + k]: function () { return v; } }["get " + k],
      set: set && { ["set " + k]: set }["set " + k],
      enumerable: true, configurable: !unforgeable[k]
    });
  });
  // Where the window is on the screen: not known here (as under Wayland).
  ["screenX", "screenY", "screenLeft", "screenTop"].forEach(function (k) {
    if (!(k in g)) Object.defineProperty(g, k, { get: { ["get " + k]: function () { return 0; } }["get " + k], enumerable: true, configurable: true });
  });

  // DOMRect and DOMRectReadOnly.
  var rects = new WeakMap();
  function r(o) { var v = rects.get(o); if (!v) throw new TypeError("Illegal invocation"); return v; }
  class DOMRectReadOnly {
    constructor(x, y, width, height) { rects.set(this, { x: +(x || 0), y: +(y || 0), w: +(width || 0), h: +(height || 0) }); }
    static fromRect(o) { o = o || {}; return new this(o.x, o.y, o.width, o.height); }
    get x() { return r(this).x; }
    get y() { return r(this).y; }
    get width() { return r(this).w; }
    get height() { return r(this).h; }
    get top() { var v = r(this); return Math.min(v.y, v.y + v.h); }
    get right() { var v = r(this); return Math.max(v.x, v.x + v.w); }
    get bottom() { var v = r(this); return Math.max(v.y, v.y + v.h); }
    get left() { var v = r(this); return Math.min(v.x, v.x + v.w); }
    toJSON() { return { x: this.x, y: this.y, width: this.width, height: this.height, top: this.top, right: this.right, bottom: this.bottom, left: this.left }; }
  }
  class DOMRect extends DOMRectReadOnly {
    get x() { return r(this).x; } set x(v) { r(this).x = +v; }
    get y() { return r(this).y; } set y(v) { r(this).y = +v; }
    get width() { return r(this).w; } set width(v) { r(this).w = +v; }
    get height() { return r(this).h; } set height(v) { r(this).h = +v; }
  }
  define("DOMRectReadOnly", DOMRectReadOnly);
  define("DOMRect", DOMRect);
  function DOMRectList() { throw new TypeError("Illegal constructor"); }
  DOMRectList.prototype.item = function item(i) { return this[i] || null; };
  DOMRectList.prototype[Symbol.iterator] = Array.prototype.values;
  define("DOMRectList", DOMRectList);
  function rectList(list) {
    var o = Object.create(DOMRectList.prototype);
    list.forEach(function (x, i) { Object.defineProperty(o, i, { value: x, enumerable: true, configurable: true }); });
    return o;
  }
  Object.defineProperty(DOMRectList.prototype, "length", { get: function length() { var n = 0; while (n in this) n++; return n; }, enumerable: true, configurable: true });

  // AbstractRange and StaticRange; Range is an AbstractRange.
  class AbstractRange {
    constructor() { if (new.target === AbstractRange) throw new TypeError("Illegal constructor"); }
    get collapsed() { return this.startContainer === this.endContainer && this.startOffset === this.endOffset; }
  }
  class StaticRange extends AbstractRange {
    constructor(init) {
      super();
      if (!init) throw new TypeError("Failed to construct 'StaticRange': 1 argument required, but only 0 present.");
      var s = { sc: init.startContainer, so: init.startOffset >>> 0, ec: init.endContainer, eo: init.endOffset >>> 0 };
      ranges.set(this, s);
    }
  }
  var ranges = new WeakMap();
  function sr(o) { var v = ranges.get(o); if (!v) throw new TypeError("Illegal invocation"); return v; }
  define("AbstractRange", AbstractRange);
  define("StaticRange", StaticRange);
  if (g.Range) { Object.setPrototypeOf(g.Range.prototype, AbstractRange.prototype); Object.setPrototypeOf(g.Range, AbstractRange); }
  // The boundary points are AbstractRange's: a StaticRange's its own, a
  // Range's (live) the prelude's.
  [["startContainer", "sc"], ["startOffset", "so"], ["endContainer", "ec"], ["endOffset", "eo"]].forEach(function (b) {
    var k = b[0], d = g.Range && Object.getOwnPropertyDescriptor(g.Range.prototype, k), live = d && d.get;
    if (d) delete g.Range.prototype[k];
    Object.defineProperty(AbstractRange.prototype, k, { enumerable: true, configurable: true, get: { ["get " + k]: function () {
      var v = ranges.get(this);
      if (v) return v[b[1]];
      if (live) return live.call(this);
      throw new TypeError("Illegal invocation");
    } }["get " + k] });
  });
  if (g.Range) delete g.Range.prototype.collapsed;

  // Selection: the ranges scripts make (the user's own selection is the
  // engine's, and only its text is known here).
  var userText = g.getSelection;
  var sel = { ranges: [], backward: false };
  function Selection() { throw new TypeError("Illegal constructor"); }
  var S = Selection.prototype;
  function range0() { return sel.ranges[0] || null; }
  function acc(name, f) { Object.defineProperty(S, name, { get: { ["get " + name]: f }["get " + name], enumerable: true, configurable: true }); }
  acc("rangeCount", function () { return sel.ranges.length; });
  acc("anchorNode", function () { var x = range0(); return x ? (sel.backward ? x.endContainer : x.startContainer) : null; });
  acc("anchorOffset", function () { var x = range0(); return x ? (sel.backward ? x.endOffset : x.startOffset) : 0; });
  acc("focusNode", function () { var x = range0(); return x ? (sel.backward ? x.startContainer : x.endContainer) : null; });
  acc("focusOffset", function () { var x = range0(); return x ? (sel.backward ? x.startOffset : x.endOffset) : 0; });
  acc("baseNode", function () { return this.anchorNode; });
  acc("baseOffset", function () { return this.anchorOffset; });
  acc("extentNode", function () { return this.focusNode; });
  acc("extentOffset", function () { return this.focusOffset; });
  acc("isCollapsed", function () { var x = range0(); return !x || x.collapsed; });
  acc("type", function () { var x = range0(); return !x ? (userText && String(userText()) ? "Range" : "None") : x.collapsed ? "Caret" : "Range"; });
  acc("direction", function () { var x = range0(); return !x || x.collapsed ? "none" : sel.backward ? "backward" : "forward"; });
  S.getRangeAt = function getRangeAt(i) {
    if (i < 0 || i >= sel.ranges.length) throw new DOMException("Failed to execute 'getRangeAt' on 'Selection': " + i + " is not a valid index.", "IndexSizeError");
    return sel.ranges[i];
  };
  S.addRange = function addRange(x) { if (!sel.ranges.length) { sel.ranges = [x]; sel.backward = false; } };
  S.removeRange = function removeRange(x) {
    var i = sel.ranges.indexOf(x);
    if (i < 0) throw new DOMException("The given range isn't in document.", "NotFoundError");
    sel.ranges.splice(i, 1);
  };
  S.removeAllRanges = S.empty = function removeAllRanges() { sel.ranges = []; sel.backward = false; };
  S.collapse = S.setPosition = function collapse(n, o) {
    if (n === null) { sel.ranges = []; return; }
    var x = document.createRange(); x.setStart(n, o || 0); x.collapse(true); sel.ranges = [x]; sel.backward = false;
  };
  S.collapseToStart = function collapseToStart() {
    var x = range0(); if (!x) throw new DOMException("there is no selection", "InvalidStateError");
    this.collapse(x.startContainer, x.startOffset);
  };
  S.collapseToEnd = function collapseToEnd() {
    var x = range0(); if (!x) throw new DOMException("there is no selection", "InvalidStateError");
    this.collapse(x.endContainer, x.endOffset);
  };
  S.setBaseAndExtent = function setBaseAndExtent(a, ao, f, fo) {
    var x = document.createRange(), back = false;
    x.setStart(a, ao); x.setEnd(a, ao);
    if (x.comparePoint && x.comparePoint(f, fo) < 0) { back = true; x.setStart(f, fo); } else x.setEnd(f, fo);
    sel.ranges = [x]; sel.backward = back;
  };
  S.extend = function extend(n, o) {
    var x = range0(); if (!x) throw new DOMException("there is no selection", "InvalidStateError");
    this.setBaseAndExtent(this.anchorNode, this.anchorOffset, n, o || 0);
  };
  S.selectAllChildren = function selectAllChildren(n) { var x = document.createRange(); x.selectNodeContents(n); sel.ranges = [x]; sel.backward = false; };
  S.deleteFromDocument = function deleteFromDocument() { var x = range0(); if (x) x.deleteContents(); };
  S.containsNode = function containsNode(n, partial) {
    var x = range0(); if (!x) return false;
    var y = document.createRange(); y.selectNode(n);
    var a = x.compareBoundaryPoints(Range.START_TO_START, y), b = x.compareBoundaryPoints(Range.END_TO_END, y);
    if (partial) return x.compareBoundaryPoints(Range.START_TO_END, y) <= 0 ? false : x.compareBoundaryPoints(Range.END_TO_START, y) < 0;
    return a <= 0 && b >= 0;
  };
  S.modify = function modify() {};
  S.getComposedRanges = function getComposedRanges() { return sel.ranges.map(function (x) { return new StaticRange({ startContainer: x.startContainer, startOffset: x.startOffset, endContainer: x.endContainer, endOffset: x.endOffset }); }); };
  S.toString = function toString() { var x = range0(); return x ? x.toString() : userText ? String(userText()) : ""; };
  define("Selection", Selection);
  var theSelection = Object.create(S);
  var getSelection = function getSelection() { return theSelection; };
  define("getSelection", getSelection);
  if (g.Document) Object.defineProperty(g.Document.prototype, "getSelection", { value: getSelection, writable: true, enumerable: true, configurable: true });
  return { rectList: rectList, DOMRect: DOMRect };
})(globalThis);
