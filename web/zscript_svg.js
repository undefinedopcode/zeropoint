// The SVG DOM: SVG elements' members, by interface (the interfaces are
// made in Go, by tag: svgdom.go). Their animated values reflect their
// attributes, read and written as they're used: SVGAnimatedLength (and
// SVGLength's units), Number, Integer, String, Boolean, Enumeration,
// Rect (viewBox), PreserveAspectRatio, Angle, the lists (numbers,
// lengths, points, transforms, strings). An animVal is what the SVG
// animations make of the attribute now (host.smilAttr), read-only. Geometry (getBBox, getCTM,
// getScreenCTM, getTotalLength, getPointAtLength) is the engine's
// (host.svgGeom), from the same attributes the picture is drawn from.
// Run after the prelude, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.SVGElement || !g.document) return;
  var geom = host.svgGeom;
  var E = g.Element.prototype;
  var getAttr = E.getAttribute, setAttr = E.setAttribute, hasAttr = E.hasAttribute, removeAttr = E.removeAttribute,
    getAttrNS = E.getAttributeNS, closest = E.closest;
  var DOMException = g.DOMException;
  var XLINK = "http://www.w3.org/1999/xlink";
  var $ = host.priv("svgdom");

  // ------------------------------------------------------------ helpers --
  function illegal() { throw new TypeError("Illegal constructor"); }
  function iface(name, parent) {
    var C = { [name]: function () { illegal(); } }[name];
    if (parent) {
      Object.setPrototypeOf(C, parent);
      C.prototype = Object.create(parent.prototype, { constructor: { value: C, writable: true, configurable: true } });
    }
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(C, "prototype", { writable: false });
    Object.defineProperty(g, name, { value: C, writable: true, configurable: true, enumerable: false });
    return C;
  }
  function consts(C, map) {
    Object.keys(map).forEach(function (k) {
      Object.defineProperty(C, k, { value: map[k], enumerable: true });
      Object.defineProperty(C.prototype, k, { value: map[k], enumerable: true });
    });
  }
  function acc(o, name, get, set) {
    Object.defineProperty(o, name, { get: { [name]: get }[name], set: set ? { [name]: set }[name] : undefined, enumerable: true, configurable: true });
  }
  function method(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, enumerable: true, configurable: true }); }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || s.kind !== kind) throw new TypeError("Illegal invocation");
    return s;
  }
  function make(C, s) {
    var o = Object.create(C.prototype);
    Object.defineProperty(o, $, { value: s });
    return o;
  }
  // [SameObject] members: one object for each element and attribute.
  var cache = new WeakMap();
  function same(el, key, mk) {
    var m = cache.get(el);
    if (!m) cache.set(el, m = Object.create(null));
    return m[key] || (m[key] = mk());
  }
  var smil = host.smil, smilAttr = host.smilAttr;
  function attr(el, name, ro) { // (ro: as animated)
    if (ro) {
      var a = smilAttr(el, name);
      if (a !== null) return a;
    }
    if (name === "href") {
      var v = getAttrNS.call(el, null, "href");
      if (v === null) v = getAttrNS.call(el, XLINK, "href");
      return v !== null ? v : getAttr.call(el, "xlink:href");
    }
    return getAttr.call(el, name);
  }

  // ------------------------------------------------------------- errors --
  function setting(C, k) { return "Failed to set the '" + k + "' property on '" + C + "': "; }
  function running(C, k) { return "Failed to execute '" + k + "' on '" + C + "': "; }
  function readOnly(at) { throw new DOMException(at + "This object is read-only.", "NoModificationAllowedError"); }
  function need(args, n, C, k) {
    if (args.length < n) throw new TypeError(running(C, k) + n + " argument" + (n > 1 ? "s" : "") + " required, but only " + args.length + " present.");
  }
  var MAX = 3.4028234663852886e38;
  // f32 is a float as SVG keeps them, those too big at the biggest.
  function f32(v) { return v > MAX ? MAX : v < -MAX ? -MAX : Math.fround(v); }
  // float is WebIDL's float, dbl its double.
  function float(v, at) {
    v = +v;
    if (!isFinite(v) || !isFinite(Math.fround(v))) throw new TypeError(at + "The provided float value is non-finite.");
    return Math.fround(v);
  }
  function dbl(v, at) {
    v = +v;
    if (!isFinite(v)) throw new TypeError(at + "The provided double value is non-finite.");
    return v;
  }
  // fmt is a number as lists, points and transforms write it (six
  // digits), css as CSS does (1e-05).
  function trim0(s) { return s.indexOf(".") < 0 ? s : s.replace(/\.?0+$/, ""); }
  function fmt(n) {
    n = +n || 0;
    var s = n.toPrecision(6);
    return s.indexOf("e") < 0 ? trim0(s) : s;
  }
  function css(n) {
    n = +n || 0;
    if (n && Math.abs(n) < 1e-4) var s = n.toExponential(5); else s = n.toPrecision(6);
    var e = s.indexOf("e");
    if (e < 0) return trim0(s);
    var x = s.slice(e + 2);
    return trim0(s.slice(0, e)) + "e" + s[e + 1] + (x.length < 2 ? "0" + x : x);
  }
  var NUM = "[+-]?(?:\\d+(?:\\.\\d+)?|\\.\\d+)(?:[eE][+-]?\\d+)?";
  var WS = "[ \\t\\n\\r\\f]";
  var numRE = new RegExp("^" + WS + "*(" + NUM + ")" + WS + "*$");
  function num(v, def) {
    var m = v === null || v === undefined ? null : numRE.exec(v);
    return m ? f32(+m[1]) : def;
  }
  // numbers are a list's, set apart by white space or one comma (or by
  // nothing, where a sign or point begins the next); null if it's wrong.
  var numAt = new RegExp(NUM, "y"), sepAt = new RegExp(WS + "*(,?)" + WS + "*", "y");
  function numbers(s) {
    if (s === null) return [];
    s = String(s).replace(new RegExp("^" + WS + "+|" + WS + "+$", "g"), "");
    var out = [], at = 0;
    while (at < s.length) {
      numAt.lastIndex = at;
      var m = numAt.exec(s);
      if (!m) return null;
      out.push(f32(+m[0]));
      sepAt.lastIndex = numAt.lastIndex;
      var sep = sepAt.exec(s);
      at = sepAt.lastIndex;
      if (at < s.length && !sep[0] && !/[+\-.]/.test(s[at])) return null;
    }
    return out;
  }

  // ----------------------------------------------------- the properties --
  // A property is what one attribute of an element says, parsed when it's
  // asked for and again when the attribute has changed: its value is an
  // object that the SVG DOM's objects (as many as are asked for: each
  // list[0] is another) are views of. A view is { kind, t: the value, ro }.
  // A value's of is the property it's in: changing it writes the attribute
  // again; null, once it's taken out or the attribute's changed: it's then
  // its own.
  function property(el, name, parse, write, extra) {
    return same(el, (extra && extra.ro ? "aprop " : "prop ") + name, function () {
      return Object.assign({ el: el, name: name, parse: parse, write: write, raw: undefined, v: null }, extra);
    });
  }
  function sync(p) {
    var raw = attr(p.el, p.name, p.ro);
    if (raw !== p.raw) {
      p.raw = raw;
      p.parse(p, raw);
    }
    return p;
  }
  function commit(p) {
    var v = p.write(p);
    p.raw = v;
    setAttr.call(p.el, p.name, v);
  }
  function changed(t) { if (t.of) commit(t.of); }
  // t's value, up to date (one that's not an item of a list: an item is
  // let go when its attribute changes).
  function now(s) {
    var t = s.t;
    if (t.of) sync(t.of);
    if (t.from) { // a transform's matrix: as that is now
      var m = t.from.m;
      t.a = m[0]; t.b = m[1]; t.c = m[2]; t.d = m[3]; t.e = m[4]; t.f = m[5];
    }
    return t;
  }
  function write(s, C, k, method) {
    if (s.ro) readOnly((method ? running : setting)(C, k));
    return now(s);
  }

  // ------------------------------------------------------------ SVGLength --
  var SVGLength = iface("SVGLength");
  consts(SVGLength, { SVG_LENGTHTYPE_UNKNOWN: 0, SVG_LENGTHTYPE_NUMBER: 1, SVG_LENGTHTYPE_PERCENTAGE: 2, SVG_LENGTHTYPE_EMS: 3,
    SVG_LENGTHTYPE_EXS: 4, SVG_LENGTHTYPE_PX: 5, SVG_LENGTHTYPE_CM: 6, SVG_LENGTHTYPE_MM: 7, SVG_LENGTHTYPE_IN: 8,
    SVG_LENGTHTYPE_PT: 9, SVG_LENGTHTYPE_PC: 10 });
  var units = ["", "", "%", "em", "ex", "px", "cm", "mm", "in", "pt", "pc"];
  var lenRE = new RegExp("^" + WS + "*(" + NUM + ")(%|[a-z]+)?" + WS + "*$", "i");
  // A length is {v, unit} (unit "" for none), or {calc: its text, v: 0}.
  function parseLength(s) {
    if (s === null) return null;
    var m = lenRE.exec(s);
    if (m) {
      var u = m[2] ? m[2].toLowerCase() : "";
      if (units.indexOf(u) < 0 && lengthPx("1" + u, null) === null) return null;
      return { v: f32(+m[1]), unit: u };
    }
    if (!/^\s*[a-z-]+\(/i.test(s)) return null;
    var c = host.svgLength(null, String(s).trim(), 0, true);
    return c === null ? null : { v: 0, unit: "", calc: c };
  }
  function lengthPx(text, el, base) { return host.svgLength(el, text, base || 0, false); }
  function unitOf(t) { return t.calc ? 0 : t.unit === "" ? 1 : Math.max(0, units.indexOf(t.unit)); }
  function lengthText(t) { return t.calc || css(t.v) + t.unit; }
  function percentBase(t) {
    var vp = geom(t.el, "viewport", 0) || [0, 0];
    return t.axis === "x" ? vp[0] : t.axis === "y" ? vp[1] : Math.sqrt((vp[0] * vp[0] + vp[1] * vp[1]) / 2);
  }
  // unitSize is what one of a unit is in user units, for t's element and axis.
  function unitSize(t, unit, at) {
    switch (unit) {
      case "": case "px": return 1;
      case "cm": return 96 / 2.54;
      case "mm": return 96 / 25.4;
      case "in": return 96;
      case "pt": return 4 / 3;
      case "pc": return 16;
      case "q": return 96 / 101.6;
    }
    if (!t.el || !t.el.isConnected) throw new DOMException(at + "Could not resolve relative length.", "NotSupportedError");
    if (unit === "%") return percentBase(t) / 100;
    var px = lengthPx("1000" + unit, t.el);
    return px === null ? 0 : px / 1000;
  }
  function userUnits(t, at) {
    if (t.calc) return t.el && t.el.isConnected ? f32(lengthPx(t.calc, t.el, percentBase(t)) || 0) : 0;
    return f32(t.v * unitSize(t, t.unit, at));
  }
  function setLength(t, p) { t.v = p.v; t.unit = p.unit; t.calc = p.calc; }
  function newLength(t, ro) { return make(SVGLength, { kind: "len", t: t, ro: ro }); }
  var LP = SVGLength.prototype, LN = "SVGLength";
  acc(LP, "unitType", function () { return unitOf(now(st(this, "len"))); });
  acc(LP, "value", function () {
    return userUnits(now(st(this, "len")), "Failed to read the 'value' property from 'SVGLength': ");
  }, function (v) {
    var s = st(this, "len"), at = setting(LN, "value");
    v = float(v, at);
    var t = write(s, LN, "value");
    if (t.calc) { t.calc = undefined; t.unit = ""; }
    var u = unitSize(t, t.unit, at);
    t.v = u ? f32(v / u) : 0;
    changed(t);
  });
  acc(LP, "valueInSpecifiedUnits", function () { return now(st(this, "len")).v; }, function (v) {
    var s = st(this, "len");
    v = float(v, setting(LN, "valueInSpecifiedUnits"));
    var t = write(s, LN, "valueInSpecifiedUnits");
    if (t.calc) { t.calc = undefined; t.unit = ""; }
    t.v = v;
    changed(t);
  });
  acc(LP, "valueAsString", function () { return lengthText(now(st(this, "len"))); }, function (v) {
    var s = st(this, "len"); v = String(v);
    var t = write(s, LN, "valueAsString"), p = parseLength(v);
    if (!p) throw new DOMException(setting(LN, "valueAsString") + "The value provided ('" + v + "') is invalid.", "SyntaxError");
    setLength(t, p);
    changed(t);
  });
  method(LP, "newValueSpecifiedUnits", function newValueSpecifiedUnits(u, v) {
    var s = st(this, "len"), at = running(LN, "newValueSpecifiedUnits");
    need(arguments, 2, LN, "newValueSpecifiedUnits");
    u = u & 0xffff; v = float(v, at);
    var t = write(s, LN, "newValueSpecifiedUnits", true);
    if (u < 1 || u > 10) throw new DOMException(at + "Cannot set value with unknown or invalid units (" + u + ").", "NotSupportedError");
    setLength(t, { v: v, unit: units[u] });
    changed(t);
  });
  method(LP, "convertToSpecifiedUnits", function convertToSpecifiedUnits(u) {
    var s = st(this, "len"), at = running(LN, "convertToSpecifiedUnits");
    need(arguments, 1, LN, "convertToSpecifiedUnits");
    u = u & 0xffff;
    var t = write(s, LN, "convertToSpecifiedUnits", true);
    if (u < 1 || u > 10) throw new DOMException(at + "Cannot convert to unknown or invalid units (" + u + ").", "NotSupportedError");
    var user = userUnits(t, at), size = unitSize(t, units[u], at);
    setLength(t, { v: size ? f32(user / size) : 0, unit: units[u] });
    changed(t);
  });
  function parseLengthProp(p, raw) {
    if (!p.v) p.v = { of: p, el: p.el, axis: p.axis };
    setLength(p.v, parseLength(raw) || parseLength(p.def || "0"));
  }

  // ----------------------------------------------------- SVGAngle --
  var SVGAngle = iface("SVGAngle");
  consts(SVGAngle, { SVG_ANGLETYPE_UNKNOWN: 0, SVG_ANGLETYPE_UNSPECIFIED: 1, SVG_ANGLETYPE_DEG: 2, SVG_ANGLETYPE_RAD: 3, SVG_ANGLETYPE_GRAD: 4 });
  // (5 is a turn, which the DOM has no number for)
  var aunits = ["", "", "deg", "rad", "grad", "turn"], adeg = [1, 1, 1, 180 / Math.PI, 0.9, 360];
  var angRE = new RegExp("^" + WS + "*(" + NUM + ")(deg|rad|grad|turn)?" + WS + "*$");
  // An angle is {v, u}: turns are kept as degrees, of an unknown unit.
  function parseAngle(s, turns) {
    var m = s === null ? null : angRE.exec(s);
    if (!m) return null;
    var u = m[2] ? m[2].toLowerCase() : "";
    if (u === "turn") return turns ? { v: f32(+m[1]), u: 5 } : null;
    return { v: f32(+m[1]), u: u ? aunits.indexOf(u) : 1 };
  }
  function newAngle(t, ro) { return make(SVGAngle, { kind: "ang", t: t, ro: ro }); }
  var AP = SVGAngle.prototype, AN = "SVGAngle";
  acc(AP, "unitType", function () { return now(st(this, "ang")).u % 5; });
  acc(AP, "value", function () { var t = now(st(this, "ang")); return f32(t.v * adeg[t.u]); }, function (v) {
    var s = st(this, "ang");
    v = float(v, setting(AN, "value"));
    var t = write(s, AN, "value");
    t.v = f32(v / adeg[t.u]);
    changed(t);
  });
  acc(AP, "valueInSpecifiedUnits", function () { return now(st(this, "ang")).v; }, function (v) {
    var s = st(this, "ang");
    v = float(v, setting(AN, "valueInSpecifiedUnits"));
    write(s, AN, "valueInSpecifiedUnits").v = v;
    changed(s.t);
  });
  acc(AP, "valueAsString", function () { var t = now(st(this, "ang")); return css(t.v) + aunits[t.u]; }, function (v) {
    var s = st(this, "ang"); v = String(v);
    var t = write(s, AN, "valueAsString"), p = parseAngle(v, false);
    if (!p) throw new DOMException(setting(AN, "valueAsString") + "The value provided ('" + v + "') is invalid.", "SyntaxError");
    t.v = p.v; t.u = p.u;
    changed(t);
  });
  method(AP, "newValueSpecifiedUnits", function newValueSpecifiedUnits(u, v) {
    var s = st(this, "ang"), at = running(AN, "newValueSpecifiedUnits");
    need(arguments, 2, AN, "newValueSpecifiedUnits");
    u = u & 0xffff; v = float(v, at);
    var t = write(s, AN, "newValueSpecifiedUnits", true);
    if (u < 1 || u > 4) throw new DOMException(at + "Cannot set value with unknown or invalid units (" + u + ").", "NotSupportedError");
    t.v = v; t.u = u;
    changed(t);
  });
  method(AP, "convertToSpecifiedUnits", function convertToSpecifiedUnits(u) {
    var s = st(this, "ang"), at = running(AN, "convertToSpecifiedUnits");
    need(arguments, 1, AN, "convertToSpecifiedUnits");
    u = u & 0xffff;
    var t = write(s, AN, "convertToSpecifiedUnits", true);
    if (u < 1 || u > 4) throw new DOMException(at + "Cannot convert to unknown or invalid units (" + u + ").", "NotSupportedError");
    t.v = f32(t.v * adeg[t.u] / adeg[u]); t.u = u;
    changed(t);
  });

  // ------------------------------------------------------- SVGNumber --
  var SVGNumber = iface("SVGNumber");
  acc(SVGNumber.prototype, "value", function () { return now(st(this, "num")).v; }, function (v) {
    var s = st(this, "num");
    v = float(v, setting("SVGNumber", "value"));
    write(s, "SVGNumber", "value").v = v;
    changed(s.t);
  });

  // -------------------------------------- SVGPoint, SVGRect, SVGMatrix --
  // members gives C's prototype numbers of its value; as is float or dbl.
  function members(C, name, kind, keys, as) {
    keys.forEach(function (k) {
      acc(C.prototype, k, function () { return now(st(this, kind))[k]; }, function (v) {
        var s = st(this, kind);
        v = as(v, setting(name, k));
        write(s, name, k)[k] = v;
        (s.t.wrote || changed)(s.t);
      });
    });
  }
  var SVGPoint = iface("SVGPoint"), SVGRect = iface("SVGRect"), SVGMatrix = iface("SVGMatrix");
  members(SVGPoint, "SVGPoint", "pt", ["x", "y"], float);
  members(SVGRect, "SVGRect", "rect", ["x", "y", "width", "height"], float);
  members(SVGMatrix, "SVGMatrix", "mat", ["a", "b", "c", "d", "e", "f"], dbl);
  function newPoint(x, y) { return make(SVGPoint, { kind: "pt", t: { x: f32(x), y: f32(y) } }); }
  function newRect(x, y, w, h) { return make(SVGRect, { kind: "rect", t: { x: f32(x), y: f32(y), width: f32(w), height: f32(h) } }); }
  function matrixOf(m, wrote, ro) {
    return make(SVGMatrix, { kind: "mat", ro: ro, t: { a: m[0], b: m[1], c: m[2], d: m[3], e: m[4], f: m[5], wrote: wrote } });
  }
  function isA(o, kind) { return o !== null && typeof o === "object" && o[$] !== undefined && o[$].kind === kind; }
  function view(o, kind, type, C, k, n) {
    if (!isA(o, kind)) throw new TypeError(running(C, k) + "parameter " + (n || 1) + " is not of type '" + type + "'.");
    return now(o[$]);
  }
  method(SVGPoint.prototype, "matrixTransform", function matrixTransform(matrix) {
    var t = now(st(this, "pt"));
    need(arguments, 1, "SVGPoint", "matrixTransform");
    var m = view(matrix, "mat", "SVGMatrix", "SVGPoint", "matrixTransform");
    return newPoint(m.a * t.x + m.c * t.y + m.e, m.b * t.x + m.d * t.y + m.f);
  });
  function nums6(t) { return [t.a, t.b, t.c, t.d, t.e, t.f]; }
  function mul(m, n) {
    return [m[0] * n[0] + m[2] * n[1], m[1] * n[0] + m[3] * n[1], m[0] * n[2] + m[2] * n[3], m[1] * n[2] + m[3] * n[3],
      m[0] * n[4] + m[2] * n[5] + m[4], m[1] * n[4] + m[3] * n[5] + m[5]];
  }
  var rad = Math.PI / 180;
  var XP = SVGMatrix.prototype;
  // op is a method of SVGMatrix whose arguments are n floats, giving the
  // matrix it's multiplied by.
  function op(k, n, f) {
    method(XP, k, function () {
      var m = nums6(now(st(this, "mat"))), a = [];
      need(arguments, n, "SVGMatrix", k);
      for (var i = 0; i < n; i++) a.push(float(arguments[i], running("SVGMatrix", k)));
      return matrixOf(mul(m, f.apply(null, a)));
    });
    Object.defineProperty(XP[k], "name", { value: k, configurable: true });
    Object.defineProperty(XP[k], "length", { value: n, configurable: true });
  }
  op("translate", 2, function (x, y) { return [1, 0, 0, 1, x, y]; });
  op("scale", 1, function (k) { return [k, 0, 0, k, 0, 0]; });
  op("scaleNonUniform", 2, function (x, y) { return [x, 0, 0, y, 0, 0]; });
  function rotation(a) { var c = Math.cos(a), s = Math.sin(a); return [c, s, -s, c, 0, 0]; }
  op("rotate", 1, function (a) { return rotation(a * rad); });
  op("rotateFromVector", 2, function (x, y) {
    if (!x || !y) throw new DOMException(running("SVGMatrix", "rotateFromVector") + "Arguments cannot be zero.", "InvalidAccessError");
    return rotation(Math.atan2(y, x));
  });
  op("flipX", 0, function () { return [-1, 0, 0, 1, 0, 0]; });
  op("flipY", 0, function () { return [1, 0, 0, -1, 0, 0]; });
  op("skewX", 1, function (a) { return [1, 0, Math.tan(a * rad), 1, 0, 0]; });
  op("skewY", 1, function (a) { return [1, Math.tan(a * rad), 0, 1, 0, 0]; });
  method(XP, "multiply", function multiply(secondMatrix) {
    var m = nums6(now(st(this, "mat")));
    need(arguments, 1, "SVGMatrix", "multiply");
    return matrixOf(mul(m, nums6(view(secondMatrix, "mat", "SVGMatrix", "SVGMatrix", "multiply"))));
  });
  method(XP, "inverse", function inverse() {
    var m = nums6(now(st(this, "mat"))), d = m[0] * m[3] - m[1] * m[2];
    if (!d || !isFinite(d)) throw new DOMException(running("SVGMatrix", "inverse") + "The matrix is not invertible.", "InvalidStateError");
    return matrixOf([m[3] / d, -m[1] / d, -m[2] / d, m[0] / d, (m[2] * m[5] - m[3] * m[4]) / d, (m[1] * m[4] - m[0] * m[5]) / d]);
  });

  // ------------------------------------------------------------ lists --
  // A list's property's value is its items, each of them a value. spec:
  // item (its class's name) and kind; parse(raw) gives the items (null:
  // it's wrong); text(item) writes one, between sep; copy(item) is
  // another like it; view(item, ro) an object for it.
  function listIface(name, spec) {
    var C = iface(name), P = C.prototype, strings = spec.kind === "str";
    function live(s) { return sync(s.p).v; }
    function writer(s, k, method) { if (s.ro) (method === false ? readOnly(k) : readOnly(running(name, k))); return live(s); }
    function let_(items) { if (!strings) items.forEach(function (t) { t.of = null; }); }
    function parse(p, raw) {
      if (p.v) let_(p.v);
      p.v = (raw === null ? [] : spec.parse(raw, p)) || [];
      if (!strings) p.v.forEach(function (t) { t.of = p; t.el = p.el; t.axis = p.axis; });
    }
    function text(p) { return p.v.map(spec.text).join(p.sep || " "); }
    // take is the value to put in for item: its own, if that's in no list.
    function take(s, item) {
      if (strings) return item;
      var o = item[$], t = now(o);
      if (o.ro || t.of || t.wrote) t = spec.copy(t);
      t.of = s.p; t.el = s.p.el; t.axis = s.p.axis;
      return t;
    }
    function check(item, k) {
      if (strings) return String(item);
      if (!isA(item, spec.kind)) throw new TypeError(running(name, k) + "parameter 1 is not of type '" + spec.item + "'.");
      return item;
    }
    function bound(i, items, at) {
      if (i >= items.length) throw new DOMException(at + "The index provided (" + i + ") is greater than the maximum bound (" + items.length + ").", "IndexSizeError");
    }
    function give(t, ro) { return strings ? t : spec.view(t, ro); }
    function put(s, i, item) {
      let_([s.p.v[i]]);
      var t = s.p.v[i] = take(s, item);
      commit(s.p);
      return t;
    }
    acc(P, "length", function () { return live(st(this, name)).length; });
    acc(P, "numberOfItems", function () { return live(st(this, name)).length; });
    method(P, "appendItem", function appendItem(newItem) {
      var s = st(this, name);
      need(arguments, 1, name, "appendItem");
      newItem = check(newItem, "appendItem");
      var items = writer(s, "appendItem"), t = take(s, newItem);
      items.push(t);
      commit(s.p);
      return give(t);
    });
    method(P, "clear", function clear() {
      var s = st(this, name), items = writer(s, "clear");
      if (!items.length) return;
      let_(items);
      s.p.v = [];
      s.p.raw = null;
      removeAttr.call(s.p.el, s.p.name);
    });
    method(P, "getItem", function getItem(index) {
      var s = st(this, name);
      need(arguments, 1, name, "getItem");
      var items = live(s), i = index >>> 0;
      bound(i, items, running(name, "getItem"));
      return give(items[i], s.ro);
    });
    method(P, "initialize", function initialize(newItem) {
      var s = st(this, name);
      need(arguments, 1, name, "initialize");
      newItem = check(newItem, "initialize");
      var t = take(s, (writer(s, "initialize"), newItem));
      let_(s.p.v.filter(function (x) { return x !== t; }));
      s.p.v = [t];
      commit(s.p);
      return give(t);
    });
    method(P, "insertItemBefore", function insertItemBefore(newItem, index) {
      var s = st(this, name);
      need(arguments, 2, name, "insertItemBefore");
      newItem = check(newItem, "insertItemBefore");
      var items = writer(s, "insertItemBefore"), t = take(s, newItem);
      items.splice(Math.min(index >>> 0, items.length), 0, t);
      commit(s.p);
      return give(t);
    });
    method(P, "removeItem", function removeItem(index) {
      var s = st(this, name);
      need(arguments, 1, name, "removeItem");
      var items = writer(s, "removeItem"), i = index >>> 0;
      bound(i, items, running(name, "removeItem"));
      var t = items.splice(i, 1)[0];
      let_([t]);
      commit(s.p);
      return give(t);
    });
    method(P, "replaceItem", function replaceItem(newItem, index) {
      var s = st(this, name);
      need(arguments, 2, name, "replaceItem");
      newItem = check(newItem, "replaceItem");
      var items = writer(s, "replaceItem"), i = index >>> 0;
      bound(i, items, running(name, "replaceItem"));
      return give(put(s, i, newItem));
    });
    Object.defineProperty(P, Symbol.iterator, { value: Array.prototype[Symbol.iterator], writable: true, configurable: true });
    // (indexed access: list[i])
    function indexOf(k) { return typeof k === "string" && /^(0|[1-9]\d{0,9})$/.test(k) && +k < 4294967295 ? +k : -1; }
    function setAt(s, i, v) {
      var at = "Failed to set an indexed property [" + i + "] on '" + name + "': ";
      if (strings) v = String(v);
      else if (!isA(v, spec.kind)) throw new TypeError(at + "parameter 2 is not of type '" + spec.item + "'.");
      var items = writer(s, at, false);
      bound(i, items, at);
      put(s, i, v);
      return true;
    }
    var traps = {
      get: function (t, k, r) {
        var i = indexOf(k);
        if (i < 0) return Reflect.get(t, k, r);
        var s = t[$], items = live(s);
        return i < items.length ? give(items[i], s.ro) : undefined;
      },
      set: function (t, k, v, r) {
        var i = indexOf(k);
        return i < 0 ? Reflect.set(t, k, v, t) : setAt(t[$], i, v);
      },
      has: function (t, k) { var i = indexOf(k); return i < 0 ? Reflect.has(t, k) : i < live(t[$]).length; },
      ownKeys: function (t) {
        return Object.keys(live(t[$])).concat(Reflect.ownKeys(t));
      },
      getOwnPropertyDescriptor: function (t, k) {
        var i = indexOf(k);
        if (i < 0) return Reflect.getOwnPropertyDescriptor(t, k);
        var s = t[$], items = live(s);
        return i < items.length ? { value: give(items[i], s.ro), writable: true, enumerable: true, configurable: true } : undefined;
      },
      defineProperty: function (t, k, d) {
        var i = indexOf(k);
        return i < 0 ? Reflect.defineProperty(t, k, d) : "value" in d && setAt(t[$], i, d.value);
      },
      deleteProperty: function (t, k) { var i = indexOf(k); return i < 0 ? Reflect.deleteProperty(t, k) : i >= live(t[$]).length; }
    };
    // of el's attribute; extra is the property's (axis, sep).
    return function (el, attrName, ro, extra) {
      var o = Object.create(P);
      // (hidden from the page's own keys: priv symbols are)
      Object.defineProperty(o, $, { value: { kind: name, p: property(el, attrName, parse, text, ro ? Object.assign({ ro: true }, extra) : extra), ro: ro }, configurable: true });
      return new Proxy(o, traps);
    };
  }
  var NumberList = listIface("SVGNumberList", {
    item: "SVGNumber", kind: "num",
    parse: function (raw) { var v = numbers(raw); return v && v.map(function (n) { return { v: n }; }); },
    text: function (t) { return fmt(t.v); },
    copy: function (t) { return { v: t.v }; },
    view: function (t, ro) { return make(SVGNumber, { kind: "num", t: t, ro: ro }); }
  });
  var LengthList = listIface("SVGLengthList", {
    item: "SVGLength", kind: "len",
    parse: function (raw) {
      var s = String(raw).trim().replace(/,\s*$/, "").trim(), out = [];
      if (s === "") return out;
      // (parentheses keep a calc()'s spaces in it)
      var parts = s.match(/(?:[^\s,()]|\((?:[^()]|\((?:[^()]|\([^()]*\))*\))*\))+|,/g) || [], comma = true;
      for (var i = 0; i < parts.length; i++) {
        if (parts[i] === ",") { if (comma) return null; comma = true; continue; }
        var p = parseLength(parts[i]);
        if (!p) return null;
        out.push(p); comma = false;
      }
      return out;
    },
    text: lengthText,
    copy: function (t) { return { v: t.v, unit: t.unit, calc: t.calc }; },
    view: newLength
  });
  var PointList = listIface("SVGPointList", {
    item: "SVGPoint", kind: "pt",
    parse: function (raw) {
      var v = numbers(raw), out = [];
      if (v) for (var i = 0; i + 1 < v.length; i += 2) out.push({ x: v[i], y: v[i + 1] });
      return out;
    },
    text: function (t) { return fmt(t.x) + " " + fmt(t.y); },
    copy: function (t) { return { x: t.x, y: t.y }; },
    view: function (t, ro) { return make(SVGPoint, { kind: "pt", t: t, ro: ro }); }
  });
  var StringList = listIface("SVGStringList", {
    item: "DOMString", kind: "str",
    parse: function (raw, p) {
      raw = String(raw);
      if (p.sep === ",") return raw.split(",").map(function (t) { return t.trim(); });
      return raw.split(/[ \t\n\r\f]+/).filter(function (t) { return t !== ""; });
    },
    text: function (t) { return t; }
  });

  // ------------------------------------------------------- transforms --
  // A transform is {type, m (its matrix), angle, cx, cy}.
  var SVGTransform = iface("SVGTransform");
  consts(SVGTransform, { SVG_TRANSFORM_UNKNOWN: 0, SVG_TRANSFORM_MATRIX: 1, SVG_TRANSFORM_TRANSLATE: 2, SVG_TRANSFORM_SCALE: 3,
    SVG_TRANSFORM_ROTATE: 4, SVG_TRANSFORM_SKEWX: 5, SVG_TRANSFORM_SKEWY: 6 });
  var tnames = ["", "matrix", "translate", "scale", "rotate", "skewX", "skewY"];
  var targs = [null, [6], [1, 2], [1, 2], [1, 3], [1], [1]];
  function setTransform(t, type, a) {
    t.type = type; t.angle = 0; t.cx = t.cy = 0;
    switch (type) {
      case 1: t.m = a; break;
      case 2: t.m = [1, 0, 0, 1, a[0], a.length > 1 ? a[1] : 0]; break;
      case 3: t.m = [a[0], 0, 0, a.length > 1 ? a[1] : a[0], 0, 0]; break;
      case 4:
        t.angle = a[0]; t.cx = a[1] || 0; t.cy = a[2] || 0;
        t.m = mul(mul([1, 0, 0, 1, t.cx, t.cy], rotation(a[0] * rad)), [1, 0, 0, 1, -t.cx, -t.cy]);
        break;
      case 5: t.angle = a[0]; t.m = [1, 0, Math.tan(a[0] * rad), 1, 0, 0]; break;
      case 6: t.angle = a[0]; t.m = [1, Math.tan(a[0] * rad), 0, 1, 0, 0]; break;
    }
    return t;
  }
  function transformText(t) {
    var m = t.m, a = m;
    switch (t.type) {
      case 2: a = [m[4], m[5]]; break;
      case 3: a = [m[0], m[3]]; break;
      case 4: a = t.cx || t.cy ? [t.angle, t.cx, t.cy] : [t.angle]; break;
      case 5: case 6: a = [t.angle]; break;
    }
    return tnames[t.type] + "(" + a.map(fmt).join(" ") + ")";
  }
  function parseTransforms(raw) {
    var out = [], re = /[ \t\n\r\f]*(matrix|translate|scale|rotate|skewX|skewY)[ \t\n\r\f]*\(([^)]*)\)[ \t\n\r\f]*(,?)/y, m, at = 0, s = String(raw), comma = false;
    while ((m = re.exec(s))) {
      var a = numbers(m[2]), type = tnames.indexOf(m[1]);
      if (!a || targs[type].indexOf(a.length) < 0 || /,\s*$/.test(m[2])) return null;
      out.push(setTransform({}, type, a));
      at = re.lastIndex;
      comma = m[3] !== "";
    }
    return s.slice(at).trim() || comma ? null : out;
  }
  function newTransform(t, ro) { return make(SVGTransform, { kind: "tr", t: t || setTransform({}, 1, [1, 0, 0, 1, 0, 0]), ro: ro }); }
  var TP = SVGTransform.prototype, TN = "SVGTransform";
  acc(TP, "type", function () { return now(st(this, "tr")).type; });
  acc(TP, "matrix", function () {
    // (changing it changes the transform, into a matrix)
    var s = st(this, "tr"), t = now(s);
    if (!s.mx) {
      s.mx = matrixOf(t.m, function (m) { setTransform(t, 1, nums6(m)); changed(t); }, s.ro);
      s.mx[$].t.from = t;
    }
    return s.mx;
  });
  acc(TP, "angle", function () { return now(st(this, "tr")).angle; });
  method(TP, "setMatrix", function setMatrix(matrix) {
    var s = st(this, "tr");
    need(arguments, 1, TN, "setMatrix");
    var m = nums6(view(matrix, "mat", "SVGMatrix", TN, "setMatrix"));
    setTransform(write(s, TN, "setMatrix", true), 1, m);
    changed(s.t);
  });
  [["setTranslate", 2, 2], ["setScale", 3, 2], ["setRotate", 4, 3], ["setSkewX", 5, 1], ["setSkewY", 6, 1]].forEach(function (d) {
    var k = d[0], n = d[2];
    method(TP, k, function () {
      var s = st(this, "tr"), a = [];
      need(arguments, n, TN, k);
      for (var i = 0; i < n; i++) a.push(float(arguments[i], running(TN, k)));
      setTransform(write(s, TN, k, true), d[1], a);
      changed(s.t);
    });
    Object.defineProperty(TP[k], "name", { value: k, configurable: true });
    Object.defineProperty(TP[k], "length", { value: n, configurable: true });
  });
  function copyTransform(t) { return { type: t.type, m: t.m.slice(), angle: t.angle, cx: t.cx, cy: t.cy }; }
  var TransformList = listIface("SVGTransformList", {
    item: "SVGTransform", kind: "tr", parse: parseTransforms, text: transformText, copy: copyTransform, view: newTransform
  });
  var TLP = g.SVGTransformList.prototype;
  function fromMatrix(C) {
    return function createSVGTransformFromMatrix(matrix) {
      need(arguments, 1, C, "createSVGTransformFromMatrix");
      return newTransform(setTransform({}, 1, nums6(view(matrix, "mat", "SVGMatrix", C, "createSVGTransformFromMatrix"))));
    };
  }
  method(TLP, "createSVGTransformFromMatrix", fromMatrix("SVGTransformList"));
  method(TLP, "consolidate", function consolidate() {
    var s = st(this, "SVGTransformList");
    if (s.ro) readOnly(running("SVGTransformList", "consolidate"));
    var p = sync(s.p);
    if (!p.v.length) return null;
    var m = [1, 0, 0, 1, 0, 0];
    p.v.forEach(function (t) { m = mul(m, t.m); t.of = null; });
    // (the attribute keeps its text till something's changed, as in Chrome)
    p.v = [setTransform({ of: p, el: p.el }, 1, m)];
    return newTransform(p.v[0]);
  });

  // ---------------------------------------------- SVGPreserveAspectRatio --
  var SVGPreserveAspectRatio = iface("SVGPreserveAspectRatio");
  var aligns = ["", "none", "xMinYMin", "xMidYMin", "xMaxYMin", "xMinYMid", "xMidYMid", "xMaxYMid", "xMinYMax", "xMidYMax", "xMaxYMax"];
  consts(SVGPreserveAspectRatio, { SVG_PRESERVEASPECTRATIO_UNKNOWN: 0, SVG_PRESERVEASPECTRATIO_NONE: 1, SVG_PRESERVEASPECTRATIO_XMINYMIN: 2,
    SVG_PRESERVEASPECTRATIO_XMIDYMIN: 3, SVG_PRESERVEASPECTRATIO_XMAXYMIN: 4, SVG_PRESERVEASPECTRATIO_XMINYMID: 5,
    SVG_PRESERVEASPECTRATIO_XMIDYMID: 6, SVG_PRESERVEASPECTRATIO_XMAXYMID: 7, SVG_PRESERVEASPECTRATIO_XMINYMAX: 8,
    SVG_PRESERVEASPECTRATIO_XMIDYMAX: 9, SVG_PRESERVEASPECTRATIO_XMAXYMAX: 10,
    SVG_MEETORSLICE_UNKNOWN: 0, SVG_MEETORSLICE_MEET: 1, SVG_MEETORSLICE_SLICE: 2 });
  function parseRatio(p, raw) {
    var f = raw === null ? [] : String(raw).trim().split(/\s+/);
    var a = aligns.indexOf(f[0]), m = f[1] === "slice" ? 2 : 1;
    if (a < 1 || (f[1] && f[1] !== "meet" && f[1] !== "slice") || f.length > 2) { a = 6; m = 1; }
    if (!p.v) p.v = { of: p };
    p.v.align = a; p.v.meetOrSlice = m;
  }
  function ratioText(p) { return aligns[p.v.align] + (p.v.align === 1 ? "" : p.v.meetOrSlice === 2 ? " slice" : " meet"); }
  [["align", 10, "The alignment provided is invalid."], ["meetOrSlice", 2, "The meetOrSlice provided is invalid."]].forEach(function (d) {
    var k = d[0], CN = "SVGPreserveAspectRatio";
    acc(SVGPreserveAspectRatio.prototype, k, function () { return now(st(this, "par"))[k]; }, function (v) {
      var s = st(this, "par"); v = v & 0xffff;
      var t = write(s, CN, k);
      if (v < 1 || v > d[1]) throw new DOMException(setting(CN, k) + d[2], "NotSupportedError");
      t[k] = v;
      changed(t);
    });
  });

  // ------------------------------------------------------- the animated --
  // An SVGAnimated…: baseVal and animVal, by base(s, ro) (and base.set).
  function animated(name, base) {
    var C = iface(name);
    acc(C.prototype, "baseVal", function () { return base(st(this, name), false); },
      base.set ? function (v) { base.set(st(this, name), v, setting(name, "baseVal")); } : undefined);
    acc(C.prototype, "animVal", function () { return base(st(this, name), true); });
    return function (el, attrName, extra) {
      var key = name + " " + attrName + (extra && extra.pair !== undefined ? " " + extra.pair : "");
      return same(el, key, function () { return make(C, Object.assign({ kind: name, el: el, name: attrName }, extra)); });
    };
  }
  // kept is a base whose objects are made once.
  function kept(mk) {
    return function (s, ro) {
      var k = ro ? "a" : "b";
      return s[k] || (s[k] = mk(s, ro));
    };
  }
  // viewed is one that views a property's one value.
  function viewed(kind, C, parse, write) {
    return kept(function (s, ro) {
      var p = sync(property(s.el, s.name, parse, write, { axis: s.axis, def: s.def, ro: ro }));
      return make(C, { kind: kind, t: p.v, ro: ro });
    });
  }
  function listed(mk) { return kept(function (s, ro) { return mk(s.el, s.name, ro, { axis: s.axis }); }); }
  var aLength = animated("SVGAnimatedLength", viewed("len", SVGLength, parseLengthProp, function (p) { return lengthText(p.v); }));
  var aAngle = animated("SVGAnimatedAngle", viewed("ang", SVGAngle, function (p, raw) {
    var a = parseAngle(raw, true) || { v: 0, u: 1 };
    if (!p.v) p.v = { of: p };
    p.v.v = a.v; p.v.u = a.u;
  }, function (p) { return css(p.v.v) + aunits[p.v.u]; }));
  var aLengthList = animated("SVGAnimatedLengthList", listed(LengthList));
  var aNumberList = animated("SVGAnimatedNumberList", listed(NumberList));
  var aTransformList = animated("SVGAnimatedTransformList", listed(TransformList));
  var aPAR = animated("SVGAnimatedPreserveAspectRatio", viewed("par", SVGPreserveAspectRatio, parseRatio, ratioText));
  function pairOf(s, ro) {
    var v = numbers(attr(s.el, s.name, ro));
    if (!v || v.length < 1 || v.length > 2) return [s.def, s.def];
    if (v.length < 2) v.push(v[0]);
    if (s.integer) {
      v = v.map(Math.trunc);
      if (v[0] <= 0 || v[1] <= 0) return [s.def, s.def];
    }
    return v;
  }
  function numGet(s, ro) {
    var raw = attr(s.el, s.name, ro);
    // (one that's been set is that, whatever the attribute would be)
    if (!ro && s.set && s.set.raw === raw) return s.set.v;
    if (s.pair !== undefined) return pairOf(s, ro)[s.pair];
    if (raw === null) return s.def;
    if (s.integer) {
      var m = /^[ \t\n\r\f]*([+-]?\d+)[ \t\n\r\f]*$/.exec(raw);
      return m && Math.abs(+m[1]) < 2147483648 ? +m[1] : s.def;
    }
    if (s.percent && /%\s*$/.test(raw)) return f32(num(raw.trim().slice(0, -1), s.def * 100) / 100);
    return num(raw, s.def);
  }
  function numSet(s, v, at) {
    v = s.integer ? v | 0 : float(v, at);
    var text = s.integer ? String(v) : fmt(v);
    if (s.pair !== undefined) {
      var cur = pairOf(s);
      text = s.pair === 0 ? text + " " + fmt(cur[1]) : fmt(cur[0]) + " " + text;
    }
    setAttr.call(s.el, s.name, text);
    s.set = { raw: text, v: v };
  }
  var numBase = function (s, ro) { return numGet(s, ro); };
  numBase.set = numSet;
  var aNumber = animated("SVGAnimatedNumber", numBase);
  var aInteger = animated("SVGAnimatedInteger", numBase);
  var strBase = function (s, ro) { var v = attr(s.el, s.name, ro); return v === null ? (s.def || "") : v; };
  strBase.set = function (s, v) {
    if (s.name === "href" && s.el.localName === "script") v = host.trustedText("TrustedScriptURL", v, "SVGScriptElement href", "set the 'baseVal' property on 'SVGAnimatedString'");
    // (an xlink:href set, without href, is the one changed)
    if (s.name === "href" && !E.hasAttributeNS.call(s.el, null, "href") && E.hasAttributeNS.call(s.el, XLINK, "href")) E.setAttributeNS.call(s.el, XLINK, "xlink:href", String(v));
    else E.setAttributeNS.call(s.el, null, s.name, String(v));
  };
  var aString = animated("SVGAnimatedString", strBase);
  var boolBase = function (s, ro) { return attr(s.el, s.name, ro) === "true"; };
  boolBase.set = function (s, v) { setAttr.call(s.el, s.name, v ? "true" : "false"); };
  var aBoolean = animated("SVGAnimatedBoolean", boolBase);
  var enumBase = function (s, ro) {
    var v = attr(s.el, s.name, ro);
    if (s.orient) return v === "auto" ? 1 : v === "auto-start-reverse" ? 0 : 2;
    if (v === null) return s.def;
    var i = s.values.indexOf(v);
    // (a value the DOM has no number for is 0)
    return i > 0 ? i > (s.max || i) ? 0 : i : s.def;
  };
  enumBase.set = function (s, v, at) {
    v = v & 0xffff;
    var max = s.max || (s.orient ? 2 : s.values.length - 1);
    if (v === 0) throw new TypeError(at + "The enumeration value provided is 0, which is not settable.");
    if (v > max) throw new TypeError(at + "The enumeration value provided (" + v + ") is larger than the largest allowed value (" + max + ").");
    setAttr.call(s.el, s.name, s.orient ? v === 1 ? "auto" : "0" : s.values[v]);
  };
  var aEnumeration = animated("SVGAnimatedEnumeration", enumBase);
  // viewBox: a rect whose changes are the attribute's
  var aRect = animated("SVGAnimatedRect", viewed("rect", SVGRect, function (p, raw) {
    var v = numbers(raw);
    if (!v || v.length !== 4 || /,\s*$/.test(raw)) v = [0, 0, 0, 0];
    if (!p.v) p.v = { of: p };
    p.v.x = v[0]; p.v.y = v[1]; p.v.width = v[2]; p.v.height = v[3];
  }, function (p) { return [p.v.x, p.v.y, p.v.width, p.v.height].map(fmt).join(" "); }));
  var unitTypes = ["", "userSpaceOnUse", "objectBoundingBox"];
  var SVGUnitTypes = iface("SVGUnitTypes");
  consts(SVGUnitTypes, { SVG_UNIT_TYPE_UNKNOWN: 0, SVG_UNIT_TYPE_USERSPACEONUSE: 1, SVG_UNIT_TYPE_OBJECTBOUNDINGBOX: 2 });

  // --------------------------------------------------- member makers --
  // member and action are acc and method for an interface of elements: only
  // those are asked.
  function checked(P, f) {
    var C = P.constructor;
    return f && function (v) {
      if (!(this instanceof C)) throw new TypeError("Illegal invocation");
      return f.apply(this, arguments);
    };
  }
  function member(P, name, get, set) { acc(P, name, checked(P, get), checked(P, set)); }
  function action(P, name, f) {
    var n = f.length;
    f = checked(P, f);
    Object.defineProperty(f, "name", { value: name, configurable: true });
    Object.defineProperty(f, "length", { value: n, configurable: true });
    method(P, name, f);
  }
  function proto(name) { return g[name] && g[name].prototype; }
  function lengths(P, spec) {
    // spec: name -> [axis, default]
    Object.keys(spec).forEach(function (k) {
      var a = spec[k];
      member(P, k, function () { return aLength(this, k, { axis: a[0], def: a[1] }); });
    });
  }
  function nums(P, spec, extra) {
    Object.keys(spec).forEach(function (k) {
      var a = spec[k], attrName = typeof a === "object" ? a[0] : k, d = typeof a === "object" ? a[1] : a;
      var x = Object.assign({ def: d }, extra || {});
      if (typeof a === "object" && a.length > 2) x.pair = a[2];
      member(P, k, function () { return aNumber(this, attrName, x); });
    });
  }
  function ints(P, spec) {
    Object.keys(spec).forEach(function (k) {
      var a = spec[k];
      var x = { def: a[1], integer: true };
      if (a.length > 2) x.pair = a[2];
      member(P, k, function () { return aInteger(this, a[0], x); });
    });
  }
  function strs(P, spec) {
    Object.keys(spec).forEach(function (k) { member(P, k, function () { return aString(this, spec[k]); }); });
  }
  // (max is the last value the DOM has a number for, if it's not all)
  function enums(P, k, attrName, values, def, C, prefix, max) {
    member(P, k, function () { return aEnumeration(this, attrName, { values: values, def: def, max: max }); });
    if (C && prefix) {
      var m = {};
      m[prefix + "UNKNOWN"] = 0;
      values.forEach(function (v, i) { if (i && i <= (max || i)) m[prefix + v.toUpperCase().replace(/-/g, "_")] = i; });
      consts(C, m);
    }
  }
  function viewBoxed(P) {
    member(P, "viewBox", function () { return aRect(this, "viewBox"); });
    member(P, "preserveAspectRatio", function () { return aPAR(this, "preserveAspectRatio"); });
  }
  function hrefed(P) { member(P, "href", function () { return aString(this, "href"); }); }

  // ------------------------------------------------------------ elements --
  var SE = g.SVGElement.prototype;
  // ownerSVG is the <svg> el is in, if it's not in a <foreignObject> there.
  function ownerSVG(el) {
    for (var p = el.parentNode; p instanceof g.SVGElement && !(p instanceof g.SVGForeignObjectElement); p = p.parentNode) if (p instanceof g.SVGSVGElement) return p;
    return null;
  }
  member(SE, "className", function () { return aString(this, "class"); });
  member(SE, "ownerSVGElement", function () {
    return ownerSVG(this);
  });
  member(SE, "viewportElement", function () {
    return ownerSVG(this);
  });

  // SVGTests (requiredExtensions, systemLanguage) and the graphics'
  function tests(P) {
    member(P, "requiredExtensions", function () { return same(this, "re", function () { return StringList(this, "requiredExtensions", false, { sep: " " }); }.bind(this)); });
    member(P, "systemLanguage", function () { return same(this, "sl", function () { return StringList(this, "systemLanguage", false, { sep: "," }); }.bind(this)); });
  }
  var GE = proto("SVGGraphicsElement");
  tests(GE);
  member(GE, "transform", function () { return aTransformList(this, "transform"); });
  action(GE, "getBBox", function getBBox() {
    var b = geom(this, "bbox", 0) || [0, 0, 0, 0];
    return newRect(b[0], b[1], b[2], b[3]);
  });
  action(GE, "getCTM", function getCTM() { return matrixOf(this.isConnected && geom(this, "ctm", 0) || [1, 0, 0, 1, 0, 0]); });
  action(GE, "getScreenCTM", function getScreenCTM() { return matrixOf(this.isConnected && geom(this, "screen", 0) || [1, 0, 0, 1, 0, 0]); });
  member(GE, "nearestViewportElement", function () { return this.viewportElement; });
  member(GE, "farthestViewportElement", function () {
    var far = null;
    for (var p = this.parentNode; p && p.nodeType === 1; p = p.parentNode) if (p instanceof g.SVGSVGElement) far = p;
    return far;
  });
  var GeoE = proto("SVGGeometryElement");
  nums(GeoE, { pathLength: ["pathLength", 0] });
  action(GeoE, "getTotalLength", function getTotalLength() { return (geom(this, "length", 0) || [0])[0]; });
  action(GeoE, "getPointAtLength", function getPointAtLength(distance) {
    need(arguments, 1, "SVGGeometryElement", "getPointAtLength");
    var at = running("SVGGeometryElement", "getPointAtLength");
    var p = geom(this, "point", float(distance, at));
    if (!p) throw new DOMException(at + "The element's path is empty.", "InvalidStateError");
    return newPoint(p[0], p[1]);
  });
  // pointInit is a DOMPointInit's x and y (none: 0, 0), or null if one's
  // not finite.
  function pointInit(p, C, k) {
    var x = 0, y = 0;
    if (p !== undefined && p !== null) {
      if (typeof p !== "object" && typeof p !== "function") throw new TypeError(running(C, k) + "The provided value is not of type 'DOMPointInit'.");
      if (p.x !== undefined) x = +p.x;
      if (p.y !== undefined) y = +p.y;
    }
    return isFinite(x) && isFinite(y) ? [x, y] : null;
  }
  ["isPointInFill", "isPointInStroke"].forEach(function (k) {
    action(GeoE, k, function () {
      var p = pointInit(arguments[0], "SVGGeometryElement", k);
      return !!p && !!geom(this, k, p[0], p[1]);
    });
  });

  lengths(proto("SVGRectElement"), { x: ["x"], y: ["y"], width: ["x"], height: ["y"], rx: ["x"], ry: ["y"] });
  lengths(proto("SVGCircleElement"), { cx: ["x"], cy: ["y"], r: [""] });
  lengths(proto("SVGEllipseElement"), { cx: ["x"], cy: ["y"], rx: ["x"], ry: ["y"] });
  lengths(proto("SVGLineElement"), { x1: ["x"], y1: ["y"], x2: ["x"], y2: ["y"] });
  ["SVGPolylineElement", "SVGPolygonElement"].forEach(function (n) {
    var P = proto(n);
    member(P, "points", function () { return same(this, "points", function () { return PointList(this, "points", false); }.bind(this)); });
    member(P, "animatedPoints", function () { return same(this, "apoints", function () { return PointList(this, "points", true); }.bind(this)); });
  });

  var SVG = g.SVGSVGElement, SP = SVG.prototype;
  lengths(SP, { x: ["x"], y: ["y"], width: ["x", "100%"], height: ["y", "100%"] });
  viewBoxed(SP);
  // currentScale and currentTranslate: the outermost <svg>'s zoom and pan.
  // (Kept and given back: nothing's drawn by them.)
  function outermost(el) { return el.isConnected && el.ownerSVGElement === null; }
  var scale = new WeakMap();
  member(SP, "currentScale", function () { return outermost(this) && scale.has(this) ? scale.get(this) : 1; }, function (v) {
    v = float(v, setting("SVGSVGElement", "currentScale"));
    if (outermost(this)) scale.set(this, v);
  });
  member(SP, "currentTranslate", function () { return same(this, "ct", function () { return newPoint(0, 0); }); });
  action(SP, "createSVGNumber", function createSVGNumber() { return make(SVGNumber, { kind: "num", t: { v: 0 } }); });
  action(SP, "createSVGLength", function createSVGLength() { return newLength({ v: 0, unit: "" }); });
  action(SP, "createSVGAngle", function createSVGAngle() { return newAngle({ v: 0, u: 1 }); });
  action(SP, "createSVGPoint", function createSVGPoint() { return newPoint(0, 0); });
  action(SP, "createSVGMatrix", function createSVGMatrix() { return matrixOf([1, 0, 0, 1, 0, 0]); });
  action(SP, "createSVGRect", function createSVGRect() { return newRect(0, 0, 0, 0); });
  action(SP, "createSVGTransform", function createSVGTransform() { return newTransform(); });
  action(SP, "createSVGTransformFromMatrix", fromMatrix("SVGSVGElement"));
  // What's in a rect (of this <svg>'s user space): shapes, texts, images
  // and uses, by their boxes.
  function inRect(el, r, whole) {
    if (!(el instanceof g.SVGGeometryElement || el instanceof g.SVGTextElement || el instanceof g.SVGImageElement || el instanceof g.SVGUseElement)) return false;
    var c = g.getComputedStyle(el);
    if (c.pointerEvents === "none") return false;
    return !!geom(el, whole ? "enclosed" : "intersects", r.x, r.y, r.width, r.height);
  }
  // A container's in it (or crosses it) if all that's drawn in it is.
  function allIn(el, r, whole) {
    if (el instanceof g.SVGGElement || el instanceof g.SVGAElement || el instanceof g.SVGSwitchElement || el instanceof g.SVGSVGElement) {
      var any = false;
      for (var k = el.firstElementChild; k; k = k.nextElementSibling) {
        if (!(k instanceof g.SVGGraphicsElement)) continue;
        if (!allIn(k, r, whole)) return false;
        any = true;
      }
      return any;
    }
    return inRect(el, r, whole);
  }
  ["Intersection", "Enclosure"].forEach(function (what) {
    var whole = what === "Enclosure", c = "check" + what, l = "get" + what + "List";
    action(SP, c, function (element, rect) {
      need(arguments, 2, "SVGSVGElement", c);
      if (!(element instanceof g.SVGElement)) throw new TypeError(running("SVGSVGElement", c) + "parameter 1 is not of type 'SVGElement'.");
      return allIn(element, view(rect, "rect", "SVGRect", "SVGSVGElement", c, 2), whole);
    });
    action(SP, l, function (rect, referenceElement) {
      need(arguments, 2, "SVGSVGElement", l);
      var r = view(rect, "rect", "SVGRect", "SVGSVGElement", l), of = referenceElement;
      if (of !== null && of !== undefined && !(of instanceof g.SVGElement)) throw new TypeError(running("SVGSVGElement", l) + "parameter 2 is not of type 'SVGElement'.");
      var root = this, list = E.querySelectorAll.call(this, "*");
      return host.svgNodes(Array.prototype.filter.call(list, function (el) {
        return (!of || of !== el && of.contains(el)) && inRect(el, r, whole);
      }));
    });
  });
  action(SP, "getElementById", function getElementById(id) {
    id = String(id);
    var all = this.getElementsByTagName("*");
    for (var i = 0; i < all.length; i++) if (all[i].id === id) return all[i];
    return null;
  });
  // (redraws aren't held: the page draws when it's changed)
  action(SP, "suspendRedraw", function suspendRedraw() { return 1; });
  action(SP, "unsuspendRedraw", function unsuspendRedraw() {});
  action(SP, "unsuspendRedrawAll", function unsuspendRedrawAll() {});
  action(SP, "forceRedraw", function forceRedraw() {});
  action(SP, "deselectAll", function deselectAll() { var s = g.getSelection(); if (s) s.removeAllRanges(); });

  ["SVGUseElement", "SVGImageElement", "SVGForeignObjectElement"].forEach(function (n) {
    lengths(proto(n), { x: ["x"], y: ["y"], width: ["x"], height: ["y"] });
  });
  // SVGZoomAndPan.
  var panned = new WeakMap(); // what's been set, and the attribute then
  function zooms(C) {
    consts(C, { SVG_ZOOMANDPAN_UNKNOWN: 0, SVG_ZOOMANDPAN_DISABLE: 1, SVG_ZOOMANDPAN_MAGNIFY: 2 });
    member(C.prototype, "zoomAndPan", function () {
      var raw = getAttr.call(this, "zoomAndPan"), set = panned.get(this);
      if (set && set.raw === raw) return set.v;
      return raw === null || raw === "magnify" ? 2 : raw === "disable" ? 1 : 0;
    }, function (v) {
      v = v & 0xffff;
      panned.set(this, { v: v === 1 || v === 2 ? v : 0, raw: getAttr.call(this, "zoomAndPan") });
    });
  }
  zooms(SVG);
  zooms(g.SVGViewElement);
  hrefed(proto("SVGUseElement"));
  hrefed(proto("SVGImageElement"));
  member(proto("SVGImageElement"), "preserveAspectRatio", function () { return aPAR(this, "preserveAspectRatio"); });
  strs(proto("SVGAElement"), { target: "target" });
  hrefed(proto("SVGAElement"));
  // decode: its picture, by an <img> of it.
  action(proto("SVGImageElement"), "decode", function decode() {
    var href = attr(this, "href"), doc = this.ownerDocument;
    if (!href) return Promise.reject(new DOMException("The source image cannot be decoded.", "EncodingError"));
    var img = doc.createElementNS("http://www.w3.org/1999/xhtml", "img");
    if (this.crossOrigin !== null) img.crossOrigin = this.crossOrigin;
    img.src = new g.URL(href, this.baseURI).href;
    return img.decode();
  });
  viewBoxed(proto("SVGSymbolElement"));
  viewBoxed(proto("SVGViewElement"));
  hrefed(proto("SVGScriptElement"));
  hrefed(proto("SVGMPathElement"));

  // --------------------------------------------------------- animations --
  action(SP, "pauseAnimations", function pauseAnimations() { smil(this, "pause", 0); });
  action(SP, "unpauseAnimations", function unpauseAnimations() { smil(this, "unpause", 0); });
  action(SP, "animationsPaused", function animationsPaused() { return !!smil(this, "paused", 0); });
  action(SP, "getCurrentTime", function getCurrentTime() { return Math.fround(smil(this, "now", 0) || 0); });
  action(SP, "setCurrentTime", function setCurrentTime(seconds) {
    need(arguments, 1, "SVGSVGElement", "setCurrentTime");
    smil(this, "seek", float(seconds, running("SVGSVGElement", "setCurrentTime")));
  });
  var AP = proto("SVGAnimationElement");
  member(AP, "targetElement", function () { return smil(this, "target", 0); });
  action(AP, "getStartTime", function getStartTime() {
    var t = smil(this, "start", 0);
    if (t === null) throw new DOMException(running("SVGAnimationElement", "getStartTime") + "No current interval.", "InvalidStateError");
    return f32(t);
  });
  action(AP, "getCurrentTime", function getCurrentTime() { var o = this.ownerSVGElement; while (o && o.ownerSVGElement) o = o.ownerSVGElement; return o ? Math.fround(smil(o, "now", 0) || 0) : 0; });
  action(AP, "getSimpleDuration", function getSimpleDuration() {
    var d = smil(this, "dur", 0);
    if (d === null) throw new DOMException(running("SVGAnimationElement", "getSimpleDuration") + "No simple duration defined.", "NotSupportedError");
    return f32(d);
  });
  action(AP, "beginElement", function beginElement() { smil(this, "begin", 0); });
  action(AP, "beginElementAt", function beginElementAt(offset) { need(arguments, 1, "SVGAnimationElement", "beginElementAt"); smil(this, "begin", float(offset, running("SVGAnimationElement", "beginElementAt"))); });
  action(AP, "endElement", function endElement() { smil(this, "end", 0); });
  action(AP, "endElementAt", function endElementAt(offset) { need(arguments, 1, "SVGAnimationElement", "endElementAt"); smil(this, "end", float(offset, running("SVGAnimationElement", "endElementAt"))); });

  var MK = g.SVGMarkerElement, MP = MK.prototype;
  lengths(MP, { refX: ["x"], refY: ["y"], markerWidth: ["x", "3"], markerHeight: ["y", "3"] });
  enums(MP, "markerUnits", "markerUnits", ["", "userSpaceOnUse", "strokeWidth"], 2, MK, "SVG_MARKERUNITS_");
  consts(MK, { SVG_MARKER_ORIENT_UNKNOWN: 0, SVG_MARKER_ORIENT_AUTO: 1, SVG_MARKER_ORIENT_ANGLE: 2 });
  member(MP, "orientType", function () { return aEnumeration(this, "orient", { values: ["", "auto"], def: 2, orient: true }); });
  member(MP, "orientAngle", function () { return aAngle(this, "orient"); });
  action(MP, "setOrientToAuto", function setOrientToAuto() { setAttr.call(this, "orient", "auto"); });
  action(MP, "setOrientToAngle", function setOrientToAngle(a) {
    need(arguments, 1, "SVGMarkerElement", "setOrientToAngle");
    view(a, "ang", "SVGAngle", "SVGMarkerElement", "setOrientToAngle");
    setAttr.call(this, "orient", a.valueAsString);
  });
  viewBoxed(MP);

  var GR = g.SVGGradientElement, GRP = GR.prototype;
  enums(GRP, "gradientUnits", "gradientUnits", unitTypes, 2);
  enums(GRP, "spreadMethod", "spreadMethod", ["", "pad", "reflect", "repeat"], 1, GR, "SVG_SPREADMETHOD_");
  member(GRP, "gradientTransform", function () { return aTransformList(this, "gradientTransform"); });
  hrefed(GRP);
  lengths(proto("SVGLinearGradientElement"), { x1: ["x", "0%"], y1: ["y", "0%"], x2: ["x", "100%"], y2: ["y", "0%"] });
  lengths(proto("SVGRadialGradientElement"), { cx: ["x", "50%"], cy: ["y", "50%"], r: ["", "50%"], fx: ["x", "50%"], fy: ["y", "50%"], fr: ["", "0%"] });
  nums(proto("SVGStopElement"), { offset: ["offset", 0] }, { percent: true });

  var PT = proto("SVGPatternElement");
  enums(PT, "patternUnits", "patternUnits", unitTypes, 2);
  enums(PT, "patternContentUnits", "patternContentUnits", unitTypes, 1);
  member(PT, "patternTransform", function () { return aTransformList(this, "patternTransform"); });
  lengths(PT, { x: ["x"], y: ["y"], width: ["x"], height: ["y"] });
  viewBoxed(PT);
  hrefed(PT);
  tests(PT);
  var CP = proto("SVGClipPathElement");
  enums(CP, "clipPathUnits", "clipPathUnits", unitTypes, 1);
  member(CP, "transform", function () { return aTransformList(this, "transform"); });
  var MS = proto("SVGMaskElement");
  enums(MS, "maskUnits", "maskUnits", unitTypes, 2);
  enums(MS, "maskContentUnits", "maskContentUnits", unitTypes, 1);
  lengths(MS, { x: ["x", "-10%"], y: ["y", "-10%"], width: ["x", "120%"], height: ["y", "120%"] });
  tests(MS);
  var FI = proto("SVGFilterElement");
  enums(FI, "filterUnits", "filterUnits", unitTypes, 2);
  enums(FI, "primitiveUnits", "primitiveUnits", unitTypes, 1);
  lengths(FI, { x: ["x", "-10%"], y: ["y", "-10%"], width: ["x", "120%"], height: ["y", "120%"] });
  hrefed(FI);

  var TC = g.SVGTextContentElement, TCP = TC.prototype;
  lengths(TCP, { textLength: ["x"] });
  enums(TCP, "lengthAdjust", "lengthAdjust", ["", "spacing", "spacingAndGlyphs"], 1, TC, "LENGTHADJUST_");
  // The text's characters (UTF-16 units, as SVG counts them) as they're
  // laid out: eleven numbers each (geom "chars").
  var CN = 11;
  function chars(el) { return geom(el, "chars", 0) || []; }
  function charAt(name, c, args) {
    need(args, 1, "SVGTextContentElement", name);
    var i = args[0] >>> 0, n = c.length / CN;
    if (i >= n) throw new DOMException(running("SVGTextContentElement", name) + "The charnum provided (" + i + ") is greater than or equal to the maximum bound (" + n + ").", "IndexSizeError");
    return i * CN;
  }
  action(TCP, "getNumberOfChars", function getNumberOfChars() { return chars(this).length / CN; });
  action(TCP, "getComputedTextLength", function getComputedTextLength() {
    var c = chars(this), w = 0;
    for (var i = 6; i < c.length; i += CN) w += c[i];
    return f32(w);
  });
  action(TCP, "getSubStringLength", function getSubStringLength(charnum, nchars) {
    need(arguments, 2, "SVGTextContentElement", "getSubStringLength");
    var c = chars(this), i = charAt("getSubStringLength", c, arguments), to = Math.min(c.length, i + (nchars >>> 0) * CN), w = 0;
    for (; i < to; i += CN) w += c[i + 6];
    return f32(w);
  });
  action(TCP, "getStartPositionOfChar", function getStartPositionOfChar(charnum) {
    var c = chars(this), i = charAt("getStartPositionOfChar", c, arguments);
    return newPoint(c[i + 1], c[i + 2]);
  });
  action(TCP, "getEndPositionOfChar", function getEndPositionOfChar(charnum) {
    var c = chars(this), i = charAt("getEndPositionOfChar", c, arguments);
    return newPoint(c[i + 3], c[i + 4]);
  });
  action(TCP, "getExtentOfChar", function getExtentOfChar(charnum) {
    var c = chars(this), i = charAt("getExtentOfChar", c, arguments);
    return newRect(c[i + 7], c[i + 8], c[i + 9], c[i + 10]);
  });
  action(TCP, "getRotationOfChar", function getRotationOfChar(charnum) {
    var c = chars(this), i = charAt("getRotationOfChar", c, arguments);
    return f32(c[i + 5]);
  });
  action(TCP, "getCharNumAtPosition", function getCharNumAtPosition() {
    var point = arguments[0];
    var p = pointInit(point, "SVGTextContentElement", "getCharNumAtPosition");
    return p ? geom(this, "charAt", p[0], p[1])[0] : -1;
  });
  action(TCP, "selectSubString", function selectSubString(charnum, nchars) { charAt("selectSubString", chars(this), arguments); });
  var TPP = proto("SVGTextPositioningElement");
  ["x", "y", "dx", "dy"].forEach(function (k) {
    member(TPP, k, function () { return aLengthList(this, k, { axis: k === "x" || k === "dx" ? "x" : "y" }); });
  });
  member(TPP, "rotate", function () { return aNumberList(this, "rotate"); });
  var TXP = g.SVGTextPathElement;
  lengths(TXP.prototype, { startOffset: ["x"] });
  enums(TXP.prototype, "method", "method", ["", "align", "stretch"], 1, TXP, "TEXTPATH_METHODTYPE_");
  enums(TXP.prototype, "spacing", "spacing", ["", "auto", "exact"], 2, TXP, "TEXTPATH_SPACINGTYPE_");
  enums(TXP.prototype, "side", "side", ["", "left", "right"], 1, TXP, "TEXTPATH_SIDETYPE_");
  hrefed(TXP.prototype);

  // ------------------------------------------------- filter primitives --
  function primitive(name) {
    var P = proto(name);
    lengths(P, { x: ["x", "0%"], y: ["y", "0%"], width: ["x", "100%"], height: ["y", "100%"] });
    strs(P, { result: "result" });
    return P;
  }
  function in1(P) { strs(P, { in1: "in" }); }
  var P;
  P = primitive("SVGFEBlendElement"); in1(P); strs(P, { in2: "in2" });
  enums(P, "mode", "mode", ["", "normal", "multiply", "screen", "darken", "lighten", "overlay", "color-dodge", "color-burn", "hard-light",
    "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity"], 1, g.SVGFEBlendElement, "SVG_FEBLEND_MODE_");
  P = primitive("SVGFEColorMatrixElement"); in1(P);
  enums(P, "type", "type", ["", "matrix", "saturate", "hueRotate", "luminanceToAlpha"], 1, g.SVGFEColorMatrixElement, "SVG_FECOLORMATRIX_TYPE_");
  member(P, "values", function () { return aNumberList(this, "values"); });
  P = primitive("SVGFEComponentTransferElement"); in1(P);
  var CTF = g.SVGComponentTransferFunctionElement;
  P = CTF.prototype;
  enums(P, "type", "type", ["", "identity", "table", "discrete", "linear", "gamma"], 1, CTF, "SVG_FECOMPONENTTRANSFER_TYPE_");
  member(P, "tableValues", function () { return aNumberList(this, "tableValues"); });
  nums(P, { slope: 1, intercept: 0, amplitude: 1, exponent: 1, offset: 0 });
  P = primitive("SVGFECompositeElement"); in1(P); strs(P, { in2: "in2" });
  enums(P, "operator", "operator", ["", "over", "in", "out", "atop", "xor", "arithmetic", "lighter"], 1, g.SVGFECompositeElement, "SVG_FECOMPOSITE_OPERATOR_", 6);
  nums(P, { k1: 0, k2: 0, k3: 0, k4: 0 });
  P = primitive("SVGFEConvolveMatrixElement"); in1(P);
  ints(P, { orderX: ["order", 3, 0], orderY: ["order", 3, 1], targetX: ["targetX", 0], targetY: ["targetY", 0] });
  member(P, "kernelMatrix", function () { return aNumberList(this, "kernelMatrix"); });
  nums(P, { divisor: 1, bias: 0, kernelUnitLengthX: ["kernelUnitLength", 0, 0], kernelUnitLengthY: ["kernelUnitLength", 0, 1] });
  enums(P, "edgeMode", "edgeMode", ["", "duplicate", "wrap", "none"], 1, g.SVGFEConvolveMatrixElement, "SVG_EDGEMODE_");
  member(P, "preserveAlpha", function () { return aBoolean(this, "preserveAlpha"); });
  P = primitive("SVGFEDiffuseLightingElement"); in1(P);
  nums(P, { surfaceScale: 1, diffuseConstant: 1, kernelUnitLengthX: ["kernelUnitLength", 0, 0], kernelUnitLengthY: ["kernelUnitLength", 0, 1] });
  P = primitive("SVGFEDisplacementMapElement"); in1(P); strs(P, { in2: "in2" });
  nums(P, { scale: 0 });
  var chans = ["", "R", "G", "B", "A"];
  enums(P, "xChannelSelector", "xChannelSelector", chans, 4, g.SVGFEDisplacementMapElement, "SVG_CHANNEL_");
  enums(P, "yChannelSelector", "yChannelSelector", chans, 4);
  nums(proto("SVGFEDistantLightElement"), { azimuth: 0, elevation: 0 });
  nums(proto("SVGFEPointLightElement"), { x: 0, y: 0, z: 0 });
  nums(proto("SVGFESpotLightElement"), { x: 0, y: 0, z: 0, pointsAtX: 0, pointsAtY: 0, pointsAtZ: 0, specularExponent: 1, limitingConeAngle: 0 });
  function stdDev(P, def) {
    nums(P, { stdDeviationX: ["stdDeviation", def, 0], stdDeviationY: ["stdDeviation", def, 1] });
    action(P, "setStdDeviation", function setStdDeviation(stdDeviationX, stdDeviationY) {
      var C = P.constructor.name, at = running(C, "setStdDeviation");
      need(arguments, 2, C, "setStdDeviation");
      setAttr.call(this, "stdDeviation", fmt(float(stdDeviationX, at)) + " " + fmt(float(stdDeviationY, at)));
    });
  }
  P = primitive("SVGFEDropShadowElement"); in1(P);
  nums(P, { dx: 2, dy: 2 }); stdDev(P, 2);
  primitive("SVGFEFloodElement");
  P = primitive("SVGFEGaussianBlurElement"); in1(P); stdDev(P, 0);
  P = primitive("SVGFEImageElement"); hrefed(P);
  member(P, "preserveAspectRatio", function () { return aPAR(this, "preserveAspectRatio"); });
  primitive("SVGFEMergeElement");
  in1(proto("SVGFEMergeNodeElement"));
  P = primitive("SVGFEMorphologyElement"); in1(P);
  enums(P, "operator", "operator", ["", "erode", "dilate"], 1, g.SVGFEMorphologyElement, "SVG_MORPHOLOGY_OPERATOR_");
  nums(P, { radiusX: ["radius", 0, 0], radiusY: ["radius", 0, 1] });
  P = primitive("SVGFEOffsetElement"); in1(P); nums(P, { dx: 0, dy: 0 });
  P = primitive("SVGFESpecularLightingElement"); in1(P);
  nums(P, { surfaceScale: 1, specularConstant: 1, specularExponent: 1, kernelUnitLengthX: ["kernelUnitLength", 0, 0], kernelUnitLengthY: ["kernelUnitLength", 0, 1] });
  P = primitive("SVGFETileElement"); in1(P);
  P = primitive("SVGFETurbulenceElement");
  nums(P, { baseFrequencyX: ["baseFrequency", 0, 0], baseFrequencyY: ["baseFrequency", 0, 1], seed: 0 });
  ints(P, { numOctaves: ["numOctaves", 1] });
  enums(P, "stitchTiles", "stitchTiles", ["", "stitch", "noStitch"], 2, g.SVGFETurbulenceElement, "SVG_STITCHTYPE_");
  enums(P, "type", "type", ["", "fractalNoise", "turbulence"], 2, g.SVGFETurbulenceElement, "SVG_TURBULENCE_TYPE_");
})(this);
