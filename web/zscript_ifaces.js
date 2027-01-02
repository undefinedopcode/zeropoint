// The interfaces of the browser's single objects (navigator, screen,
// history, performance, location, the window), DOMRect, DOMPoint,
// DOMMatrix and Selection, as WebIDL makes them: a constructor scripts
// can't call, and the members on its prototype (location's stay its own:
// they're [LegacyUnforgeable]). Run after the prelude, before the
// interfaces are tagged (finishInterfaces). It gives the engine back what
// it makes rects with.
(function (g) {
  "use strict";
  var host = g.__host || {};
  delete g.__host;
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

  // navigator: the PDF viewer, as a plugin under the names HTML gives it.
  var nav = g.navigator;
  function fixed(o, k, v, shown) { Object.defineProperty(o, k, { value: v, enumerable: !!shown, configurable: true }); }
  function listOf(name, key) {
    var C = illegal(name), P = C.prototype;
    var of = new WeakMap(); // each list's items
    Object.defineProperty(P, "length", { get: function length() { return of.get(this).length; }, enumerable: true, configurable: true });
    P.item = function item(index) { return of.get(this)[index >>> 0] || null; };
    P.namedItem = function namedItem(name) {
      name = String(name);
      return of.get(this).find(function (x) { return x[key] === name; }) || null;
    };
    if (name === "PluginArray") P.refresh = function refresh() {};
    Object.defineProperty(P, Symbol.iterator, { value: Array.prototype.values, writable: true, configurable: true });
    define(name, C);
    return function (o, items) {
      o = o || Object.create(P);
      of.set(o, items);
      items.forEach(function (x, i) { fixed(o, i, x, true); });
      items.forEach(function (x) { fixed(o, x[key], x); });
      return o;
    };
  }
  // valued gives objects of prototype P read-only attributes.
  function valued(P, keys) {
    var of = new WeakMap(); // each one's
    keys.forEach(function (k) {
      Object.defineProperty(P, k, { get: Object.getOwnPropertyDescriptor({ get [k]() { return of.get(this)[k]; } }, k).get, enumerable: true, configurable: true });
    });
    return function (vals) {
      var o = Object.create(P);
      of.set(o, vals);
      return o;
    };
  }
  if (nav) {
    var pluginArray = listOf("PluginArray", "name"), mimeArray = listOf("MimeTypeArray", "type"), plugin = listOf("Plugin", "type");
    var Mime = illegal("MimeType");
    define("MimeType", Mime);
    var newPlugin = valued(g.Plugin.prototype, ["name", "filename", "description"]);
    var newMime = valued(Mime.prototype, ["type", "suffixes", "description", "enabledPlugin"]);
    var about = "Portable Document Format";
    var made = ["PDF Viewer", "Chrome PDF Viewer", "Chromium PDF Viewer", "Microsoft Edge PDF Viewer", "WebKit built-in PDF"].map(function (name) {
      var p = newPlugin({ name: name, filename: "internal-pdf-viewer", description: about });
      plugin(p, ["application/pdf", "text/pdf"].map(function (type) {
        return newMime({ type: type, suffixes: "pdf", description: about, enabledPlugin: p });
      }));
      return p;
    });
    Object.defineProperty(nav, "plugins", { value: pluginArray(null, made), configurable: true, writable: true });
    Object.defineProperty(nav, "mimeTypes", { value: mimeArray(null, [made[0][0], made[0][1]]), configurable: true, writable: true });
    if (!("pdfViewerEnabled" in nav)) Object.defineProperty(nav, "pdfViewerEnabled", { value: true, configurable: true, writable: true });
    if (nav.userAgentData) iface("NavigatorUAData", null, nav.userAgentData);
    iface("Navigator", null, nav);
    define("clientInformation", nav);
  }
  if (g.screen) {
    iface("Screen", g.EventTarget, g.screen);
    // (constructor after the interface's own attributes, before its
    // partials' (onchange, isExtended), as Chrome has them)
    var SP = g.Screen.prototype;
    ["constructor", "onchange", "isExtended"].forEach(function (k) {
      var d = Object.getOwnPropertyDescriptor(SP, k);
      if (d) { delete SP[k]; Object.defineProperty(SP, k, d); }
    });
  }
  // window.chrome, as a page has it in Chrome without extensions: how
  // it loaded (loadTimes and csi, older than Navigation Timing), and what
  // app it's in (none).
  if (g.document && g.performance && g.performance.timing) (function (perf, timing) {
    function entry() { return perf.getEntriesByType("navigation")[0]; }
    function secs(k) { return timing[k] / 1000; }
    var types = { reload: "Reload", back_forward: "BackForward" };
    function app(name, f) {
      return { [name]() {
        if (arguments.length) throw new TypeError("Error in invocation of app." + name + "(): ");
        return f();
      } }[name];
    }
    var chrome = {};
    // (these two have no names, and can be constructed: as Chrome's)
    chrome.loadTimes = (0, function () {
      var e = entry(), proto = e.nextHopProtocol, h2 = proto === "h2", tls = proto !== "" && g.document.URL.slice(0, 6) === "https:";
      var paint = perf.getEntriesByType("paint")[0];
      return {
        requestTime: secs("navigationStart"), startLoadTime: secs("navigationStart"), commitLoadTime: secs("responseStart"),
        finishDocumentLoadTime: secs("domContentLoadedEventEnd"), finishLoadTime: secs("loadEventEnd"),
        firstPaintTime: paint ? (perf.timeOrigin + paint.startTime) / 1000 : 0, firstPaintAfterLoadTime: 0,
        navigationType: types[e.type] || "Other",
        wasFetchedViaSpdy: h2, wasNpnNegotiated: tls, npnNegotiatedProtocol: tls ? proto : proto && "unknown",
        wasAlternateProtocolAvailable: false, connectionInfo: proto || "unknown"
      };
    });
    chrome.csi = (0, function () {
      return { startE: timing.navigationStart, onloadT: timing.loadEventEnd, pageT: perf.now(),
        tran: { reload: 16, back_forward: 6 }[entry().type] || 15 };
    });
    chrome.app = {
      isInstalled: false,
      getDetails: app("getDetails", function () { return null; }),
      getIsInstalled: app("getIsInstalled", function () { return false; }),
      installState: { installState() {
        var f = arguments[0];
        if (typeof f === "function") g.setTimeout(function () { f("not_installed"); }, 0);
      } }.installState,
      runningState: app("runningState", function () { return "cannot_run"; }),
      InstallState: { DISABLED: "disabled", INSTALLED: "installed", NOT_INSTALLED: "not_installed" },
      RunningState: { CANNOT_RUN: "cannot_run", READY_TO_RUN: "ready_to_run", RUNNING: "running" }
    };
    Object.defineProperty(g, "chrome", { value: chrome, writable: true, enumerable: true, configurable: true });
  })(g.performance, g.performance.timing);
  if (g.history) iface("History", null, g.history);
  if (g.navigator && g.navigator.languages) Object.freeze(g.navigator.languages);
  if (g.performance) iface("Performance", g.EventTarget, g.performance);
  if (g.location) (function (L) {
    // Location is [LegacyUnforgeable]: its members are its own, and fixed
    // (brand-checked, non-configurable), valueOf is Object.prototype's,
    // and it's an exotic object whose prototype can't be changed nor it
    // made non-extensible (a Proxy, for those).
    iface("Location", null, L, true);
    var LP;
    function check(self) { if (self !== LP && self !== L) throw new TypeError("Illegal invocation"); }
    var lengths = { __proto__: null, assign: 1, replace: 1 };
    Object.getOwnPropertyNames(L).forEach(function (k) {
      var d = Object.getOwnPropertyDescriptor(L, k);
      if (!d.configurable) return;
      if (typeof d.value === "function") {
        let f = d.value, need = lengths[k] || 0;
        var m = { [k]: function () {
          check(this);
          if (arguments.length < need) throw new TypeError("Failed to execute '" + k + "' on 'Location': 1 argument required, but only 0 present.");
          return f.apply(L, arguments);
        } }[k];
        Object.defineProperty(m, "length", { value: lengths[k] || 0, configurable: true });
        d = { value: m, writable: false };
      } else if (d.get || d.set) {
        var get = d.get, set = d.set;
        d = {
          get: get && { ["get " + k]: function () { check(this); return get.call(L); } }["get " + k],
          set: set && { ["set " + k]: function (v) { check(this); if (arguments.length < 1) throw new TypeError("Failed to set the '" + k + "' property on 'Location': 1 argument required, but only 0 present."); set.call(L, v); } }["set " + k]
        };
      } else return;
      d.enumerable = true;
      d.configurable = false;
      Object.defineProperty(L, k, d);
    });
    Object.defineProperty(L, "valueOf", { value: Object.prototype.valueOf });
    Object.defineProperty(L, Symbol.toPrimitive, { value: undefined });
    LP = new Proxy(L, {
      preventExtensions: function () { return false; }
    });
    Object.defineProperty(g, "location", { value: LP, writable: true, enumerable: true, configurable: true });
  })(g.location);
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
  var replaceable = { self: 1, frames: 1, screen: 1, visualViewport: 1, performance: 1, clientInformation: 1, opener: 1, parent: 1, length: 1, origin: 1 };
  ["window", "self", "document", "location", "frames", "navigator", "clientInformation", "screen", "visualViewport", "history", "performance",
   "localStorage", "sessionStorage", "crypto", "customElements", "closed", "frameElement", "opener", "origin",
   "isSecureContext", "name"].forEach(function (k) {
    var d = Object.getOwnPropertyDescriptor(g, k);
    if (!d || !("value" in d) || !d.configurable) return;
    var v = d.value, set;
    if (k === "location") set = function (x) { v.href = x; };
    else if (k === "name") set = function (x) { v = String(x); };
    // (opener = null disowns the opener; another value replaces the
    // attribute with the script's own property)
    else if (k === "opener") set = function (x) { if (x === null) v = null; else Object.defineProperty(g, k, { value: x, writable: true, enumerable: true, configurable: true }); };
    else if (replaceable[k]) set = function (x) { Object.defineProperty(g, k, { value: x, writable: true, enumerable: true, configurable: true }); };
    Object.defineProperty(g, k, {
      get: { ["get " + k]: function () { return v; } }["get " + k],
      set: set && { ["set " + k]: set }["set " + k],
      enumerable: true, configurable: !unforgeable[k]
    });
  });
  // (viewport, screenX and the like come after)
  ["parent", "innerWidth", "innerHeight", "outerWidth", "outerHeight", "devicePixelRatio", "scrollX", "scrollY",
   "pageXOffset", "pageYOffset", "scheduler", "external", "navigation", "viewport"].forEach(replace);
  function replace(k) {
    var d = Object.getOwnPropertyDescriptor(g, k);
    if (!d || !d.configurable || d.set) return;
    var get = d.get, v = d.value;
    Object.defineProperty(g, k, {
      get: get || { ["get " + k]: function () { return v; } }["get " + k],
      set: { ["set " + k]: function (x) { Object.defineProperty(g, k, { value: x, writable: true, enumerable: true, configurable: true }); } }["set " + k],
      enumerable: true, configurable: true
    });
  }
  // Where the window is on the screen: not known here (as under Wayland).
  ["screenX", "screenY", "screenLeft", "screenTop"].forEach(function (k) {
    if (!(k in g)) Object.defineProperty(g, k, { get: { ["get " + k]: function () { return 0; } }["get " + k], enumerable: true, configurable: true });
    replace(k);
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

  // DOMPoint and DOMMatrix, and their read-only kinds (Geometry
  // Interfaces). A matrix is its 16 values column by column (m11 m12 m13
  // m14 m21 ..., so a, b, c, d, e, f are 0, 1, 4, 5, 12, 13), and whether
  // it's 2D; a point (x, y, z, w) goes to M·p.
  var points = new WeakMap(), mats = new WeakMap();
  function pt(o) { var v = points.get(o); if (!v) throw new TypeError("Illegal invocation"); return v; }
  function mt(o) { var v = mats.get(o); if (!v) throw new TypeError("Illegal invocation"); return v; }
  function or(v, d) { return v === undefined ? d : +v; }
  class DOMPointReadOnly {
    constructor(x, y, z, w) { points.set(this, { x: or(x, 0), y: or(y, 0), z: or(z, 0), w: or(w, 1) }); }
    static fromPoint(o) { o = o || {}; return new this(o.x, o.y, o.z, o.w); }
    get x() { return pt(this).x; }
    get y() { return pt(this).y; }
    get z() { return pt(this).z; }
    get w() { return pt(this).w; }
    matrixTransform(m) { pt(this); return transformed(matrixInit(m, "matrixTransform", "DOMPointReadOnly").m, this); }
    toJSON() { var p = pt(this); return { x: p.x, y: p.y, z: p.z, w: p.w }; }
  }
  class DOMPoint extends DOMPointReadOnly {
    get x() { return pt(this).x; } set x(v) { pt(this).x = +v; }
    get y() { return pt(this).y; } set y(v) { pt(this).y = +v; }
    get z() { return pt(this).z; } set z(v) { pt(this).z = +v; }
    get w() { return pt(this).w; } set w(v) { pt(this).w = +v; }
  }
  // DOMQuad: four points, its own.
  var quads = new WeakMap();
  function qd(o) { var v = quads.get(o); if (!v) throw new TypeError("Illegal invocation"); return v; }
  class DOMQuad {
    constructor(p1, p2, p3, p4) { quads.set(this, [p1, p2, p3, p4].map(function (p) { return DOMPoint.fromPoint(p); })); }
    static fromQuad(q) { q = q || {}; return new DOMQuad(q.p1, q.p2, q.p3, q.p4); }
    static fromRect(o) {
      o = o || {};
      var x = or(o.x, 0), y = or(o.y, 0), w = or(o.width, 0), h = or(o.height, 0);
      return new DOMQuad({ x: x, y: y }, { x: x + w, y: y }, { x: x + w, y: y + h }, { x: x, y: y + h });
    }
    get p1() { return qd(this)[0]; }
    get p2() { return qd(this)[1]; }
    get p3() { return qd(this)[2]; }
    get p4() { return qd(this)[3]; }
    getBounds() {
      var q = qd(this), xs = q.map(function (p) { return p.x; }), ys = q.map(function (p) { return p.y; });
      var l = Math.min.apply(null, xs), t = Math.min.apply(null, ys);
      return new DOMRect(l, t, Math.max.apply(null, xs) - l, Math.max.apply(null, ys) - t);
    }
    toJSON() { var q = qd(this); return { p1: q[0], p2: q[1], p3: q[2], p4: q[3] }; }
  }
  function transformed(m, p) {
    p = p || {};
    var x = or(p.x, 0), y = or(p.y, 0), z = or(p.z, 0), w = or(p.w, 1);
    return new DOMPoint(m[0] * x + m[4] * y + m[8] * z + m[12] * w, m[1] * x + m[5] * y + m[9] * z + m[13] * w,
      m[2] * x + m[6] * y + m[10] * z + m[14] * w, m[3] * x + m[7] * y + m[11] * z + m[15] * w);
  }

  var IDENTITY = [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1];
  var NAMES = ["m11", "m12", "m13", "m14", "m21", "m22", "m23", "m24", "m31", "m32", "m33", "m34", "m41", "m42", "m43", "m44"];
  var SHORT = { a: 0, b: 1, c: 4, d: 5, e: 12, f: 13 };
  // a×b: b's transform, then a's.
  function mul(a, b) {
    var c = new Array(16);
    for (var col = 0; col < 4; col++) {
      for (var r = 0; r < 4; r++) {
        var s = 0;
        for (var k = 0; k < 4; k++) s += a[k * 4 + r] * b[col * 4 + k];
        c[col * 4 + r] = s;
      }
    }
    return c;
  }
  function of2D(a, b, c, d, e, f) { return [a, b, 0, 0, c, d, 0, 0, 0, 0, 1, 0, e, f, 0, 1]; }
  function rad(deg) { return deg * Math.PI / 180; }
  // The rotation about (x, y, z) by deg degrees (CSS's rotate3d).
  function rotation(x, y, z, deg) {
    var len = Math.sqrt(x * x + y * y + z * z);
    if (len === 0 || !deg) return IDENTITY;
    x /= len; y /= len; z /= len;
    if (!x && !y) { // (about z: exactly, by quarter turns)
      var q = ((deg % 360) + 360) % 360, r = q % 90, n = (q - r) / 90;
      var s0 = r < 45 ? Math.sin(rad(r)) : Math.cos(rad(90 - r)), c0 = r <= 45 ? Math.cos(rad(r)) : Math.sin(rad(90 - r));
      if (!r) { s0 = 0; c0 = 1; }
      var sn = [s0, c0, -s0, -c0][n] || 0, cs = [c0, -s0, -c0, s0][n] || 0;
      sn *= z;
      return of2D(cs, sn, -sn || 0, cs, 0, 0);
    }
    var half = rad(deg) / 2, sc = Math.sin(half) * Math.cos(half), sq = Math.sin(half) * Math.sin(half);
    return [1 - 2 * (y * y + z * z) * sq, 2 * (x * y * sq + z * sc), 2 * (x * z * sq - y * sc), 0,
      2 * (x * y * sq - z * sc), 1 - 2 * (x * x + z * z) * sq, 2 * (y * z * sq + x * sc), 0,
      2 * (x * z * sq + y * sc), 2 * (y * z * sq - x * sc), 1 - 2 * (x * x + y * y) * sq, 0,
      0, 0, 0, 1];
  }
  function translation(x, y, z) { return [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, x, y, z, 1]; }
  function scaling(x, y, z) { return [x, 0, 0, 0, 0, y, 0, 0, 0, 0, z, 0, 0, 0, 0, 1]; }
  function scaled(m, sx, sy, sz, ox, oy, oz) {
    return mul(mul(mul(m, translation(ox, oy, oz)), scaling(sx, sy, sz)), translation(-ox, -oy, -oz));
  }
  function same(x, y) { return x === y || (x !== x && y !== y); }
  // A DOMMatrixInit, validated and fixed up: { m, is2D }.
  function matrixInit(o, fn, iface) {
    if (o === undefined || o === null) o = {};
    else if (typeof o !== "object" && typeof o !== "function") throw new TypeError("Failed to execute '" + fn + "' on '" + iface + "': The provided value is not of type 'DOMMatrixInit'.");
    var m = IDENTITY.slice(), is3D = false;
    Object.keys(SHORT).forEach(function (s) {
      var i = SHORT[s], l = NAMES[i], sv = o[s], lv = o[l];
      if (sv !== undefined && lv !== undefined && !same(+sv, +lv))
        throw new TypeError("Failed to execute '" + fn + "' on '" + iface + "': The '" + s + "' property should equal the '" + l + "' property.");
      if (lv !== undefined) m[i] = +lv; else if (sv !== undefined) m[i] = +sv;
    });
    [2, 3, 6, 7, 8, 9, 10, 11, 14, 15].forEach(function (i) {
      var v = o[NAMES[i]];
      if (v !== undefined) m[i] = +v;
      if (m[i] !== IDENTITY[i]) is3D = true;
    });
    var is2D = o.is2D;
    if (is2D !== undefined && is2D !== null) {
      is2D = !!is2D;
      if (is2D && is3D) throw new TypeError("Failed to execute '" + fn + "' on '" + iface + "': The is2D member is set to true but the input matrix is a 3d matrix.");
    } else is2D = !is3D;
    return { m: m, is2D: is2D };
  }

  // A CSS transform list (as a string makes a matrix), or a SyntaxError.
  var FN3D = { matrix3d: 1, translate3d: 1, translateZ: 1, scale3d: 1, scaleZ: 1, rotate3d: 1, rotateX: 1, rotateY: 1, rotateZ: 1, perspective: 1 };
  function parseTransform(str, fn) {
    var bad = function () { return new DOMException("Failed to " + fn + ": Failed to parse '" + str + "'.", "SyntaxError"); };
    var s = String(str).trim(), m = IDENTITY.slice(), is2D = true;
    if (s === "" || s.toLowerCase() === "none") return { m: m, is2D: true };
    var re = /\s*([a-zA-Z0-9]+)\(([^)]*)\)\s*/y, at = 0, f;
    while (at < s.length) {
      re.lastIndex = at;
      if (!(f = re.exec(s))) throw bad();
      at = re.lastIndex;
      var name = f[1], args = f[2].trim() === "" ? [] : f[2].split(",").map(function (a) {
        var t = /^\s*([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)([a-z%]*)\s*$/i.exec(a);
        if (!t) throw bad();
        return { n: +t[1], u: t[2].toLowerCase() };
      });
      var num = function (a) { if (!a || a.u) throw bad(); return a.n; };
      var len = function (a) { if (!a || (a.u !== "px" && !(a.u === "" && a.n === 0))) throw bad(); return a.n; };
      var ang = function (a) {
        if (!a) throw bad();
        switch (a.u) {
          case "deg": return a.n;
          case "rad": return a.n * 180 / Math.PI;
          case "grad": return a.n * 0.9;
          case "turn": return a.n * 360;
          case "": if (a.n === 0) return 0;
        }
        throw bad();
      };
      var sc = function (a) { if (a && a.u === "%") return a.n / 100; return num(a); };
      var count = function (lo, hi) { if (args.length < lo || args.length > hi) throw bad(); };
      var t;
      switch (name.toLowerCase()) {
        case "matrix": count(6, 6); t = of2D.apply(null, args.map(num)); break;
        case "matrix3d": count(16, 16); t = args.map(num); break;
        case "translate": count(1, 2); t = translation(len(args[0]), args[1] ? len(args[1]) : 0, 0); break;
        case "translatex": count(1, 1); t = translation(len(args[0]), 0, 0); break;
        case "translatey": count(1, 1); t = translation(0, len(args[0]), 0); break;
        case "translatez": count(1, 1); t = translation(0, 0, len(args[0])); break;
        case "translate3d": count(3, 3); t = translation(len(args[0]), len(args[1]), len(args[2])); break;
        case "scale": count(1, 2); t = scaling(sc(args[0]), args[1] ? sc(args[1]) : sc(args[0]), 1); break;
        case "scalex": count(1, 1); t = scaling(sc(args[0]), 1, 1); break;
        case "scaley": count(1, 1); t = scaling(1, sc(args[0]), 1); break;
        case "scalez": count(1, 1); t = scaling(1, 1, sc(args[0])); break;
        case "scale3d": count(3, 3); t = scaling(sc(args[0]), sc(args[1]), sc(args[2])); break;
        case "rotate": case "rotatez": count(1, 1); t = rotation(0, 0, 1, ang(args[0])); break;
        case "rotatex": count(1, 1); t = rotation(1, 0, 0, ang(args[0])); break;
        case "rotatey": count(1, 1); t = rotation(0, 1, 0, ang(args[0])); break;
        case "rotate3d": count(4, 4); t = rotation(num(args[0]), num(args[1]), num(args[2]), ang(args[3])); break;
        case "skew": count(1, 2); t = of2D(1, Math.tan(rad(args[1] ? ang(args[1]) : 0)), Math.tan(rad(ang(args[0]))), 1, 0, 0); break;
        case "skewx": count(1, 1); t = of2D(1, 0, Math.tan(rad(ang(args[0]))), 1, 0, 0); break;
        case "skewy": count(1, 1); t = of2D(1, Math.tan(rad(ang(args[0]))), 0, 1, 0, 0); break;
        case "perspective": count(1, 1); t = IDENTITY.slice(); t[11] = -1 / Math.max(len(args[0]), 1); break;
        default: throw bad();
      }
      Object.keys(FN3D).forEach(function (k) { if (k.toLowerCase() === name.toLowerCase()) is2D = false; });
      m = mul(m, t);
    }
    return { m: m, is2D: is2D };
  }

  function newMatrix(C, st) { var o = Object.create(C.prototype); mats.set(o, { m: st.m.slice(), is2D: st.is2D }); return o; }
  // A copy of o as a DOMMatrix, for the read-only kind's methods.
  function copy(o) { return newMatrix(DOMMatrix, mt(o)); }
  function fromArray(C, a, fn) {
    if (a.length === 6) return newMatrix(C, { m: of2D.apply(null, Array.from(a)), is2D: true });
    if (a.length === 16) return newMatrix(C, { m: Array.from(a), is2D: false });
    throw new TypeError("Failed to execute '" + fn + "' on '" + C.name + "': The sequence must contain 6 elements for a 2D matrix or 16 elements for a 3D matrix.");
  }
  // The operations, on a matrix's state (the …Self methods).
  var ops = {
    multiply: function (s, o) { var x = matrixInit(o, "multiplySelf", "DOMMatrix"); s.m = mul(s.m, x.m); if (!x.is2D) s.is2D = false; },
    preMultiply: function (s, o) { var x = matrixInit(o, "preMultiplySelf", "DOMMatrix"); s.m = mul(x.m, s.m); if (!x.is2D) s.is2D = false; },
    translate: function (s, tx, ty, tz) {
      tz = or(tz, 0);
      s.m = mul(s.m, translation(or(tx, 0), or(ty, 0), tz));
      if (tz !== 0) s.is2D = false;
    },
    scale: function (s, sx, sy, sz, ox, oy, oz) {
      sx = or(sx, 1); sy = or(sy, sx); sz = or(sz, 1); oz = or(oz, 0);
      s.m = scaled(s.m, sx, sy, sz, or(ox, 0), or(oy, 0), oz);
      if (sz !== 1 || oz !== 0) s.is2D = false;
    },
    scale3d: function (s, k, ox, oy, oz) {
      k = or(k, 1);
      s.m = scaled(s.m, k, k, k, or(ox, 0), or(oy, 0), or(oz, 0));
      if (k !== 1) s.is2D = false;
    },
    rotate: function (s, rx, ry, rz) {
      if (ry === undefined && rz === undefined) { rz = or(rx, 0); rx = ry = 0; } else { rx = or(rx, 0); ry = or(ry, 0); rz = or(rz, 0); }
      s.m = mul(mul(mul(s.m, rotation(0, 0, 1, rz)), rotation(0, 1, 0, ry)), rotation(1, 0, 0, rx));
      if (rx !== 0 || ry !== 0) s.is2D = false;
    },
    rotateFromVector: function (s, x, y) {
      x = or(x, 0); y = or(y, 0);
      s.m = mul(s.m, rotation(0, 0, 1, x === 0 && y === 0 ? 0 : Math.atan2(y, x) * 180 / Math.PI));
    },
    rotateAxisAngle: function (s, x, y, z, angle) {
      x = or(x, 0); y = or(y, 0);
      s.m = mul(s.m, rotation(x, y, or(z, 0), or(angle, 0)));
      if (x !== 0 || y !== 0) s.is2D = false;
    },
    skewX: function (s, sx) { s.m = mul(s.m, of2D(1, 0, Math.tan(rad(or(sx, 0))), 1, 0, 0)); },
    skewY: function (s, sy) { s.m = mul(s.m, of2D(1, Math.tan(rad(or(sy, 0))), 0, 1, 0, 0)); },
    invert: function (s) {
      var m = s.m, inv;
      if (s.is2D) {
        var det = m[0] * m[5] - m[1] * m[4];
        if (det !== 0 && isFinite(det)) {
          inv = of2D(m[5] / det, -m[1] / det, -m[4] / det, m[0] / det,
            (m[4] * m[13] - m[5] * m[12]) / det, (m[1] * m[12] - m[0] * m[13]) / det);
        }
      } else inv = invert4(m);
      if (inv && inv.every(isFinite)) s.m = inv;
      else { s.m = IDENTITY.map(function () { return NaN; }); s.is2D = false; }
    }
  };
  function invert4(m) {
    var a = m, i = new Array(16);
    i[0] = a[5] * a[10] * a[15] - a[5] * a[11] * a[14] - a[9] * a[6] * a[15] + a[9] * a[7] * a[14] + a[13] * a[6] * a[11] - a[13] * a[7] * a[10];
    i[4] = -a[4] * a[10] * a[15] + a[4] * a[11] * a[14] + a[8] * a[6] * a[15] - a[8] * a[7] * a[14] - a[12] * a[6] * a[11] + a[12] * a[7] * a[10];
    i[8] = a[4] * a[9] * a[15] - a[4] * a[11] * a[13] - a[8] * a[5] * a[15] + a[8] * a[7] * a[13] + a[12] * a[5] * a[11] - a[12] * a[7] * a[9];
    i[12] = -a[4] * a[9] * a[14] + a[4] * a[10] * a[13] + a[8] * a[5] * a[14] - a[8] * a[6] * a[13] - a[12] * a[5] * a[10] + a[12] * a[6] * a[9];
    i[1] = -a[1] * a[10] * a[15] + a[1] * a[11] * a[14] + a[9] * a[2] * a[15] - a[9] * a[3] * a[14] - a[13] * a[2] * a[11] + a[13] * a[3] * a[10];
    i[5] = a[0] * a[10] * a[15] - a[0] * a[11] * a[14] - a[8] * a[2] * a[15] + a[8] * a[3] * a[14] + a[12] * a[2] * a[11] - a[12] * a[3] * a[10];
    i[9] = -a[0] * a[9] * a[15] + a[0] * a[11] * a[13] + a[8] * a[1] * a[15] - a[8] * a[3] * a[13] - a[12] * a[1] * a[11] + a[12] * a[3] * a[9];
    i[13] = a[0] * a[9] * a[14] - a[0] * a[10] * a[13] - a[8] * a[1] * a[14] + a[8] * a[2] * a[13] + a[12] * a[1] * a[10] - a[12] * a[2] * a[9];
    i[2] = a[1] * a[6] * a[15] - a[1] * a[7] * a[14] - a[5] * a[2] * a[15] + a[5] * a[3] * a[14] + a[13] * a[2] * a[7] - a[13] * a[3] * a[6];
    i[6] = -a[0] * a[6] * a[15] + a[0] * a[7] * a[14] + a[4] * a[2] * a[15] - a[4] * a[3] * a[14] - a[12] * a[2] * a[7] + a[12] * a[3] * a[6];
    i[10] = a[0] * a[5] * a[15] - a[0] * a[7] * a[13] - a[4] * a[1] * a[15] + a[4] * a[3] * a[13] + a[12] * a[1] * a[7] - a[12] * a[3] * a[5];
    i[14] = -a[0] * a[5] * a[14] + a[0] * a[6] * a[13] + a[4] * a[1] * a[14] - a[4] * a[2] * a[13] - a[12] * a[1] * a[6] + a[12] * a[2] * a[5];
    i[3] = -a[1] * a[6] * a[11] + a[1] * a[7] * a[10] + a[5] * a[2] * a[11] - a[5] * a[3] * a[10] - a[9] * a[2] * a[7] + a[9] * a[3] * a[6];
    i[7] = a[0] * a[6] * a[11] - a[0] * a[7] * a[10] - a[4] * a[2] * a[11] + a[4] * a[3] * a[10] + a[8] * a[2] * a[7] - a[8] * a[3] * a[6];
    i[11] = -a[0] * a[5] * a[11] + a[0] * a[7] * a[9] + a[4] * a[1] * a[11] - a[4] * a[3] * a[9] - a[8] * a[1] * a[7] + a[8] * a[3] * a[5];
    i[15] = a[0] * a[5] * a[10] - a[0] * a[6] * a[9] - a[4] * a[1] * a[10] + a[4] * a[2] * a[9] + a[8] * a[1] * a[6] - a[8] * a[2] * a[5];
    var det = a[0] * i[0] + a[1] * i[4] + a[2] * i[8] + a[3] * i[12];
    if (det === 0 || !isFinite(det)) return null;
    return i.map(function (v) { return v / det; });
  }

  class DOMMatrixReadOnly {
    constructor(init) {
      var name = new.target === DOMMatrix ? "DOMMatrix" : "DOMMatrixReadOnly", st;
      if (init === undefined) st = { m: IDENTITY.slice(), is2D: true };
      else if (typeof init === "object" && init !== null && typeof init[Symbol.iterator] === "function") {
        var a = Array.from(init, Number);
        if (a.length === 6) st = { m: of2D.apply(null, a), is2D: true };
        else if (a.length === 16) st = { m: a, is2D: false };
        else throw new TypeError("Failed to construct '" + name + "': The sequence must contain 6 elements for a 2D matrix or 16 elements for a 3D matrix.");
      } else {
        if (typeof document === "undefined") throw new TypeError("Failed to construct '" + name + "': Can't parse a string in a worker.");
        st = parseTransform(init, "construct '" + name + "'");
      }
      mats.set(this, st);
    }
    static fromMatrix(o) { return newMatrix(this, matrixInit(o, "fromMatrix", this.name)); }
    static fromFloat32Array(a) { if (!(a instanceof Float32Array)) throw new TypeError("Failed to execute 'fromFloat32Array' on '" + this.name + "': parameter 1 is not of type 'Float32Array'."); return fromArray(this, a, "fromFloat32Array"); }
    static fromFloat64Array(a) { if (!(a instanceof Float64Array)) throw new TypeError("Failed to execute 'fromFloat64Array' on '" + this.name + "': parameter 1 is not of type 'Float64Array'."); return fromArray(this, a, "fromFloat64Array"); }
    get is2D() { return mt(this).is2D; }
    get isIdentity() { var m = mt(this).m; return m.every(function (v, i) { return v === IDENTITY[i]; }); }
    translate(tx, ty, tz) { return copy(this).translateSelf(tx, ty, tz); }
    scale(sx, sy, sz, ox, oy, oz) { return copy(this).scaleSelf(sx, sy, sz, ox, oy, oz); }
    scaleNonUniform(sx, sy) { return copy(this).scaleSelf(or(sx, 1), or(sy, 1), 1, 0, 0, 0); }
    scale3d(k, ox, oy, oz) { return copy(this).scale3dSelf(k, ox, oy, oz); }
    rotate(rx, ry, rz) { return copy(this).rotateSelf(rx, ry, rz); }
    rotateFromVector(x, y) { return copy(this).rotateFromVectorSelf(x, y); }
    rotateAxisAngle(x, y, z, angle) { return copy(this).rotateAxisAngleSelf(x, y, z, angle); }
    skewX(sx) { return copy(this).skewXSelf(sx); }
    skewY(sy) { return copy(this).skewYSelf(sy); }
    multiply(o) { return copy(this).multiplySelf(o); }
    flipX() { return copy(this).multiplySelf({ a: -1 }); }
    flipY() { return copy(this).multiplySelf({ d: -1 }); }
    inverse() { return copy(this).invertSelf(); }
    transformPoint(p) { return transformed(mt(this).m, p); }
    toFloat32Array() { return new Float32Array(mt(this).m); }
    toFloat64Array() { return new Float64Array(mt(this).m); }
    toJSON() {
      var st = mt(this), o = {};
      Object.keys(SHORT).forEach(function (k) { o[k] = st.m[SHORT[k]]; });
      NAMES.forEach(function (k, i) { o[k] = st.m[i]; });
      o.is2D = st.is2D;
      o.isIdentity = this.isIdentity;
      return o;
    }
    toString() {
      var st = mt(this);
      if (!st.m.every(isFinite)) throw new DOMException("Failed to execute 'toString' on 'DOMMatrixReadOnly': Cannot be serialized with NaN or Infinity values.", "InvalidStateError");
      if (st.is2D) return "matrix(" + [0, 1, 4, 5, 12, 13].map(function (i) { return String(st.m[i]); }).join(", ") + ")";
      return "matrix3d(" + st.m.map(String).join(", ") + ")";
    }
  }
  class DOMMatrix extends DOMMatrixReadOnly {
    setMatrixValue(s) {
      var st = mt(this);
      if (typeof document === "undefined") throw new TypeError("Failed to execute 'setMatrixValue' on 'DOMMatrix': Can't parse a string in a worker.");
      var p = parseTransform(s, "execute 'setMatrixValue' on 'DOMMatrix'");
      st.m = p.m; st.is2D = p.is2D;
      return this;
    }
  }
  Object.keys(ops).forEach(function (k) {
    var name = k === "invert" ? "invertSelf" : k + "Self", op = ops[k];
    var f = { [name]: function () { var st = mt(this); op.apply(null, [st].concat(Array.prototype.slice.call(arguments))); return this; } }[name];
    Object.defineProperty(DOMMatrix.prototype, name, { value: f, writable: true, configurable: true });
  });
  // The values: read-only on DOMMatrixReadOnly; DOMMatrix's set them (a
  // 3D one other than the identity's makes the matrix 3D).
  NAMES.concat(Object.keys(SHORT)).forEach(function (k) {
    var i = k in SHORT ? SHORT[k] : NAMES.indexOf(k), flat = !(k in SHORT) && [2, 3, 6, 7, 8, 9, 10, 11, 14, 15].indexOf(i) >= 0;
    var get = { ["get " + k]: function () { return mt(this).m[i]; } }["get " + k];
    Object.defineProperty(DOMMatrixReadOnly.prototype, k, { get: get, enumerable: true, configurable: true });
    Object.defineProperty(DOMMatrix.prototype, k, {
      get: get, enumerable: true, configurable: true,
      set: { ["set " + k]: function (v) { var st = mt(this); st.m[i] = +v; if (flat && st.m[i] !== IDENTITY[i]) st.is2D = false; } }["set " + k]
    });
  });
  define("DOMPointReadOnly", DOMPointReadOnly);
  define("DOMPoint", DOMPoint);
  define("DOMQuad", DOMQuad);
  define("DOMMatrixReadOnly", DOMMatrixReadOnly);
  define("DOMMatrix", DOMMatrix);
  define("WebKitCSSMatrix", DOMMatrix);

  // AbstractRange and StaticRange; Range is an AbstractRange.
  class AbstractRange {
    constructor() { if (new.target === AbstractRange) throw new TypeError("Illegal constructor"); }
    get collapsed() { return this.startContainer === this.endContainer && this.startOffset === this.endOffset; }
  }
  class NodeRange extends AbstractRange {
    constructor() { super(); if (new.target === NodeRange) throw new TypeError("Illegal constructor"); }
  }
  var nodeType = g.Node && Object.getOwnPropertyDescriptor(g.Node.prototype, "nodeType");
  function nodeTypeOf(v) { try { return nodeType.get.call(v); } catch (e) { return 0; } }
  class StaticRange extends NodeRange {
    constructor(init) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'StaticRange': 1 argument required, but only 0 present.");
      var fail = "Failed to construct 'StaticRange': ";
      if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError(fail + "The provided value is not of type 'StaticRangeInit'.");
      function take(k, node) { // (in the order of their names)
        var v = init === undefined || init === null ? undefined : init[k], at = fail + "Failed to read the '" + k + "' property from 'StaticRangeInit': ";
        if (v === undefined) throw new TypeError(at + "Required member is undefined.");
        if (!node) return v >>> 0;
        if (v === null || typeof v !== "object" || !nodeTypeOf(v)) throw new TypeError(at + "Failed to convert value to 'Node'.");
        return v;
      }
      var ec = take("endContainer", true), eo = take("endOffset"), sc = take("startContainer", true), so = take("startOffset");
      [sc, ec].forEach(function (n) {
        var t = nodeTypeOf(n);
        if (t === 10 || t === 2) throw new DOMException("Neither startContainer nor endContainer can be a DocumentType or Attribute node.", "InvalidNodeTypeError");
      });
      var s = { sc: sc, so: so, ec: ec, eo: eo };
      ranges.set(this, s);
    }
  }
  var ranges = new WeakMap();
  function sr(o) { var v = ranges.get(o); if (!v) throw new TypeError("Illegal invocation"); return v; }
  define("AbstractRange", AbstractRange);
  define("StaticRange", StaticRange);
  // (NodeRange: a range whose ends are in nodes, as both are)
  define("NodeRange", NodeRange);
  if (g.Range) { Object.setPrototypeOf(g.Range.prototype, NodeRange.prototype); Object.setPrototypeOf(g.Range, NodeRange); }
  // The boundary points are AbstractRange's: a StaticRange's its own, a
  // Range's (live) the prelude's.
  [["startContainer", "sc"], ["startOffset", "so"], ["endContainer", "ec"], ["endOffset", "eo"]].forEach(function (b) {
    var k = b[0], d = g.Range && Object.getOwnPropertyDescriptor(g.Range.prototype, k), live = d && d.get;
    if (d) delete g.Range.prototype[k];
    Object.defineProperty((/Container/.test(k) ? NodeRange : AbstractRange).prototype, k, { enumerable: true, configurable: true, get: { ["get " + k]: function () {
      var v = ranges.get(this);
      if (v) return v[b[1]];
      if (/Offset/.test(k) && host.opaqueOf && host.opaqueOf(this)) return host.opaqueAt(this, k === "endOffset");
      if (live) return live.call(this);
      throw new TypeError("Illegal invocation");
    } }["get " + k] });
  });
  if (g.Range) delete g.Range.prototype.collapsed;
  // OpaqueRange: a range of a text field's value (opaquerange.go).
  if (host.opaqueNew && g.HTMLInputElement) {
    var OpaqueRange = function OpaqueRange() { throw new TypeError("Failed to construct 'OpaqueRange': Illegal constructor"); }, OP = OpaqueRange.prototype;
    Object.setPrototypeOf(OP, AbstractRange.prototype);
    Object.setPrototypeOf(OpaqueRange, AbstractRange);
    var ops = {
      disconnect() { host.opaqueDrop(this); },
      getBoundingClientRect() { return host.opaqueRects(this, false); },
      getClientRects() { return host.opaqueRects(this, true); }
    };
    Object.keys(ops).forEach(function (k) { Object.defineProperty(OP, k, { value: ops[k], writable: true, enumerable: true, configurable: true }); });
    define("OpaqueRange", OpaqueRange);
    ["Input", "TextArea"].forEach(function (n) {
      var I = "HTML" + n + "Element", C = g[I];
      Object.defineProperty(C.prototype, "createValueRange", { value: { createValueRange(start, end) {
        if (arguments.length < 2) throw new TypeError("Failed to execute 'createValueRange' on '" + I + "': 2 arguments required, but only " + arguments.length + " present.");
        var r = Object.create(OP);
        host.opaqueNew(r, this, start >>> 0, end >>> 0);
        return r;
      } }.createValueRange, writable: true, enumerable: true, configurable: true });
    });
  }

  // (Selection is zscript_editing.js's.)
  // Members that are some elements' (a form control's value, a form's
  // submit, a table's rows) are made on HTMLElement and belong on their
  // interfaces, as browsers have them: `"value" in div` is false, and
  // template sanitizers ask that of an uncustomized element to decide
  // what a custom element's binding is. (Not where an interface, or one
  // it extends, has its own: HTMLMediaElement's currentSrc.)
  (function () {
    var HP = g.HTMLElement.prototype;
    var C = "Button FieldSet Input Object Output Select TextArea";
    var owners = {
      assignedElements: "Slot", assignedNodes: "Slot",
      caption: "Table", tHead: "Table", tFoot: "Table", tBodies: "Table", rows: "Table TableSection TextArea FrameSet",
      cells: "TableRow", rowIndex: "TableRow", sectionRowIndex: "TableRow", cellIndex: "TableCell", colSpan: "TableCell", rowSpan: "TableCell", span: "TableCol",
      cols: "TextArea FrameSet", checked: "Input", selected: "Option", index: "Option", text: "Anchor Option Script Title",
      defaultValue: "Input TextArea Output", checkValidity: C + " Form", reportValidity: C + " Form", setCustomValidity: C, validity: C,
      show: "Dialog", showModal: "Dialog", close: "Dialog", complete: "Image", naturalWidth: "Image", naturalHeight: "Image", currentSrc: "Image",
      content: "Meta Template", elements: "Form FieldSet", form: C + " Label Legend Option",
      width: "Canvas Embed IFrame Image Input Object Video Source TableCol TableCell HR Pre Table",
      height: "Canvas Embed IFrame Image Input Object Video Source TableCell",
      length: "Form Select", maxLength: "Input TextArea", minLength: "Input TextArea",
      options: "Select DataList", selectedIndex: "Select", selectedOptions: "Select", relList: "Anchor Area Link Form",
      requestSubmit: "Form", reset: "Form", submit: "Form", size: "Input Select HR Font", start: "OList",
      type: "Anchor Button Embed Input Link Object OList UList LI Script Select Source Style TextArea Output FieldSet",
      value: "Button Data Input LI Meter Option Output Param Progress Select TextArea"
    };
    Object.keys(owners).forEach(function (k) {
      var from = HP, d = Object.getOwnPropertyDescriptor(HP, k);
      if (!d) d = Object.getOwnPropertyDescriptor(from = g.Element.prototype, k);
      if (!d) return;
      delete from[k];
      owners[k].split(" ").forEach(function (n) {
        var I = g["HTML" + n + "Element"];
        if (I && I.prototype && !(k in I.prototype)) Object.defineProperty(I.prototype, k, d);
      });
    });
    delete g.Element.prototype.msMatchesSelector; // (no browser's now)
  })();
  return { rectList: rectList, DOMRect: DOMRect };
})(globalThis);
