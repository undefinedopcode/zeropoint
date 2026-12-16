// The SVG DOM: SVG elements' members, by interface (the interfaces are
// made in Go, by tag: svgdom.go). Their animated values reflect their
// attributes, read and written as they're used: SVGAnimatedLength (and
// SVGLength's units), Number, Integer, String, Boolean, Enumeration,
// Rect (viewBox), PreserveAspectRatio, Angle, the lists (numbers,
// lengths, points, transforms, strings). No SVG animation runs, so an
// animVal is its baseVal, read-only. Geometry (getBBox, getCTM,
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
  function readOnly() { throw new DOMException("The object is read-only.", "NoModificationAllowedError"); }
  // [SameObject] members: one object for each element and attribute.
  var cache = new WeakMap();
  function same(el, key, mk) {
    var m = cache.get(el);
    if (!m) cache.set(el, m = Object.create(null));
    return m[key] || (m[key] = mk());
  }
  function attr(el, name) {
    if (name === "href") {
      var v = getAttr.call(el, "href");
      if (v === null) v = getAttrNS.call(el, XLINK, "href");
      return v !== null ? v : getAttr.call(el, "xlink:href");
    }
    return getAttr.call(el, name);
  }
  function num(v, def) {
    if (v === null || v === undefined) return def;
    v = String(v).trim();
    if (!/^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/.test(v)) return def;
    return +v;
  }
  function numbers(s) {
    if (s === null) return [];
    var out = [];
    String(s).split(/[\s,]+/).forEach(function (t) { if (t !== "") out.push(num(t, NaN)); });
    return out.some(isNaN) ? [] : out;
  }
  function fmt(n) { return String(+n.toPrecision(7)); }

  // ------------------------------------------------------------ SVGLength --
  var SVGLength = iface("SVGLength");
  consts(SVGLength, { SVG_LENGTHTYPE_UNKNOWN: 0, SVG_LENGTHTYPE_NUMBER: 1, SVG_LENGTHTYPE_PERCENTAGE: 2, SVG_LENGTHTYPE_EMS: 3,
    SVG_LENGTHTYPE_EXS: 4, SVG_LENGTHTYPE_PX: 5, SVG_LENGTHTYPE_CM: 6, SVG_LENGTHTYPE_MM: 7, SVG_LENGTHTYPE_IN: 8,
    SVG_LENGTHTYPE_PT: 9, SVG_LENGTHTYPE_PC: 10 });
  var units = ["", "", "%", "em", "ex", "px", "cm", "mm", "in", "pt", "pc"];
  function parseLength(s) {
    var m = /^\s*([+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)(%|em|ex|px|cm|mm|in|pt|pc)?\s*$/i.exec(s === null ? "" : String(s));
    if (!m) return null;
    return { v: +m[1], u: m[2] ? units.indexOf(m[2].toLowerCase()) : 1 };
  }
  // what one of unit u is in user units, for el's axis
  function unitSize(u, el, axis) {
    switch (u) {
      case 1: case 5: return 1;
      case 6: return 96 / 2.54;
      case 7: return 96 / 25.4;
      case 8: return 96;
      case 9: return 4 / 3;
      case 10: return 16;
      case 3: case 4:
        var fs = 16;
        if (el) { var c = g.getComputedStyle(el); fs = parseFloat(c && c.fontSize) || 16; }
        return u === 3 ? fs : fs / 2;
      case 2:
        if (!el) throw new DOMException("Could not resolve relative length.", "NotSupportedError");
        var vp = geom(el, "viewport", 0) || [0, 0];
        var base = axis === "x" ? vp[0] : axis === "y" ? vp[1] : Math.sqrt((vp[0] * vp[0] + vp[1] * vp[1]) / 2);
        return base / 100;
    }
    return 1;
  }
  // A length: reflecting el's attribute (and its default), or its own.
  function newLength(s) { return make(SVGLength, Object.assign({ kind: "len" }, s)); }
  function lenGet(s) {
    if (s.el) {
      var raw = s.list ? s.list.items[s.i] : attr(s.el, s.name);
      var p = s.list ? raw : parseLength(raw);
      if (!p) p = parseLength(s.def || "0") || { v: 0, u: 1 };
      return p;
    }
    return s.own;
  }
  function lenSet(s, p) {
    if (s.ro) readOnly();
    if (s.el) {
      if (s.list) { s.list.items[s.i] = p; s.list.write(); }
      else setAttr.call(s.el, s.name, fmt(p.v) + units[p.u]);
    } else s.own = p;
  }
  var LP = SVGLength.prototype;
  acc(LP, "unitType", function () { return lenGet(st(this, "len")).u; });
  acc(LP, "value", function () {
    var s = st(this, "len"), p = lenGet(s);
    return p.v * unitSize(p.u, s.el, s.axis);
  }, function (v) {
    var s = st(this, "len"); v = +v;
    if (!isFinite(v)) throw new TypeError("Failed to set the 'value' property on 'SVGLength': The provided float value is non-finite.");
    var p = lenGet(s);
    lenSet(s, { v: v / unitSize(p.u, s.el, s.axis), u: p.u });
  });
  acc(LP, "valueInSpecifiedUnits", function () { return lenGet(st(this, "len")).v; }, function (v) {
    var s = st(this, "len"); v = +v;
    if (!isFinite(v)) throw new TypeError("Failed to set the 'valueInSpecifiedUnits' property on 'SVGLength': The provided float value is non-finite.");
    lenSet(s, { v: v, u: lenGet(s).u });
  });
  acc(LP, "valueAsString", function () { var p = lenGet(st(this, "len")); return fmt(p.v) + units[p.u]; }, function (v) {
    var s = st(this, "len"), p = parseLength(v);
    if (!p) throw new DOMException("The value provided ('" + v + "') is invalid.", "SyntaxError");
    lenSet(s, p);
  });
  method(LP, "newValueSpecifiedUnits", function newValueSpecifiedUnits(u, v) {
    var s = st(this, "len"); u = u >>> 0 & 0xffff; v = +v;
    if (u < 1 || u > 10) throw new DOMException("Cannot set value with unknown or invalid units (" + u + ").", "NotSupportedError");
    if (!isFinite(v)) throw new TypeError("Failed to execute 'newValueSpecifiedUnits' on 'SVGLength': The provided float value is non-finite.");
    lenSet(s, { v: v, u: u });
  });
  method(LP, "convertToSpecifiedUnits", function convertToSpecifiedUnits(u) {
    var s = st(this, "len"); u = u >>> 0 & 0xffff;
    if (u < 1 || u > 10) throw new DOMException("Cannot convert to unknown or invalid units (" + u + ").", "NotSupportedError");
    var p = lenGet(s), user = p.v * unitSize(p.u, s.el, s.axis);
    lenSet(s, { v: user / unitSize(u, s.el, s.axis), u: u });
  });

  // ----------------------------------------------------- SVGAngle --
  var SVGAngle = iface("SVGAngle");
  consts(SVGAngle, { SVG_ANGLETYPE_UNKNOWN: 0, SVG_ANGLETYPE_UNSPECIFIED: 1, SVG_ANGLETYPE_DEG: 2, SVG_ANGLETYPE_RAD: 3, SVG_ANGLETYPE_GRAD: 4 });
  var aunits = ["", "", "deg", "rad", "grad"], adeg = [0, 1, 1, 180 / Math.PI, 0.9];
  function parseAngle(s) {
    var m = /^\s*([+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)(deg|rad|grad|turn)?\s*$/i.exec(s === null ? "" : String(s));
    if (!m) return null;
    var u = m[2] ? m[2].toLowerCase() : "";
    if (u === "turn") return { v: +m[1] * 360, u: 2 };
    return { v: +m[1], u: u ? aunits.indexOf(u) : 1 };
  }
  function angGet(s) { return s.el ? (parseAngle(attr(s.el, s.name)) || { v: 0, u: 1 }) : s.own; }
  function angSet(s, p) {
    if (s.ro) readOnly();
    if (s.el) setAttr.call(s.el, s.name, fmt(p.v) + aunits[p.u]); else s.own = p;
  }
  var AP = SVGAngle.prototype;
  acc(AP, "unitType", function () { return angGet(st(this, "ang")).u; });
  acc(AP, "value", function () { var p = angGet(st(this, "ang")); return p.v * adeg[p.u]; },
    function (v) { var s = st(this, "ang"), p = angGet(s); angSet(s, { v: +v / adeg[p.u], u: p.u }); });
  acc(AP, "valueInSpecifiedUnits", function () { return angGet(st(this, "ang")).v; },
    function (v) { var s = st(this, "ang"); angSet(s, { v: +v, u: angGet(s).u }); });
  acc(AP, "valueAsString", function () { var p = angGet(st(this, "ang")); return fmt(p.v) + aunits[p.u]; }, function (v) {
    var p = parseAngle(v);
    if (!p) throw new DOMException("The value provided ('" + v + "') is invalid.", "SyntaxError");
    angSet(st(this, "ang"), p);
  });
  method(AP, "newValueSpecifiedUnits", function newValueSpecifiedUnits(u, v) {
    u = u >>> 0 & 0xffff;
    if (u < 1 || u > 4) throw new DOMException("Cannot set value with unknown or invalid units (" + u + ").", "NotSupportedError");
    angSet(st(this, "ang"), { v: +v, u: u });
  });
  method(AP, "convertToSpecifiedUnits", function convertToSpecifiedUnits(u) {
    var s = st(this, "ang"); u = u >>> 0 & 0xffff;
    if (u < 1 || u > 4) throw new DOMException("Cannot convert to unknown or invalid units (" + u + ").", "NotSupportedError");
    var p = angGet(s);
    angSet(s, { v: p.v * adeg[p.u] / adeg[u], u: u });
  });

  // ------------------------------------------------------- SVGNumber --
  var SVGNumber = iface("SVGNumber");
  acc(SVGNumber.prototype, "value", function () {
    var s = st(this, "num");
    return s.list ? s.list.items[s.i] : s.own;
  }, function (v) {
    var s = st(this, "num"); v = +v;
    if (s.ro) readOnly();
    if (!isFinite(v)) throw new TypeError("Failed to set the 'value' property on 'SVGNumber': The provided float value is non-finite.");
    if (s.list) { s.list.items[s.i] = v; s.list.write(); } else s.own = v;
  });

  // ------------------------------------------------------------ lists --
  // A list reflecting el's attribute: items parsed from it (again when
  // it changes), written back when changed; each item an object of its
  // own (an SVGNumber, SVGLength, DOMPoint or SVGTransform).
  function listIface(name, itemOK, parse, write, wrap, unwrap) {
    var C = iface(name);
    function sync(s) {
      var raw = s.el ? attr(s.el, s.name) : null;
      if (s.el && raw !== s.raw) {
        s.raw = raw;
        s.items = parse(raw, s);
        s.objs = [];
      }
      return s;
    }
    function obj(s, i) {
      if (!s.objs[i]) s.objs[i] = wrap(s, i);
      return s.objs[i];
    }
    function make1(s) {
      s.kind = name;
      s.items = []; s.objs = []; s.raw = undefined;
      s.write = function () {
        if (s.ro) readOnly();
        var v = write(s.items, s);
        s.raw = v;
        if (s.el) setAttr.call(s.el, s.name, v);
      };
      return make(C, s);
    }
    var P = C.prototype;
    function len() { return sync(st(this, name)).items.length; }
    acc(P, "length", len);
    acc(P, "numberOfItems", len);
    function index(s, i, n) {
      i = i >>> 0;
      if (i >= n) throw new DOMException("The index provided (" + i + ") is greater than or equal to the maximum bound (" + n + ").", "IndexSizeError");
      return i;
    }
    function check(s) { if (s.ro) readOnly(); }
    function take(s, item) {
      if (!itemOK(item)) throw new TypeError("Failed to execute on '" + name + "': parameter 1 is not of the right type.");
      return unwrap(item, s);
    }
    method(P, "clear", function clear() { var s = sync(st(this, name)); check(s); s.items = []; s.objs = []; s.write(); });
    method(P, "initialize", function initialize(item) {
      var s = sync(st(this, name)); check(s);
      var v = take(s, item);
      s.items = [v]; s.objs = []; s.write();
      return obj(s, 0);
    });
    method(P, "getItem", function getItem(i) { var s = sync(st(this, name)); return obj(s, index(s, i, s.items.length)); });
    method(P, "insertItemBefore", function insertItemBefore(item, i) {
      var s = sync(st(this, name)); check(s);
      var v = take(s, item); i = Math.min(i >>> 0, s.items.length);
      s.items.splice(i, 0, v); s.objs = []; s.write();
      return obj(s, i);
    });
    method(P, "replaceItem", function replaceItem(item, i) {
      var s = sync(st(this, name)); check(s);
      i = index(s, i, s.items.length);
      s.items[i] = take(s, item); s.objs = []; s.write();
      return obj(s, i);
    });
    method(P, "removeItem", function removeItem(i) {
      var s = sync(st(this, name)); check(s);
      i = index(s, i, s.items.length);
      var o = obj(s, i);
      // (the item taken out is its own now)
      var detached = unwrap(o, s);
      s.items.splice(i, 1); s.objs = []; s.write();
      return wrap({ items: [detached], objs: [], write: function () {} }, 0);
    });
    method(P, "appendItem", function appendItem(item) {
      var s = sync(st(this, name)); check(s);
      s.items.push(take(s, item)); s.objs = []; s.write();
      return obj(s, s.items.length - 1);
    });
    // (indexed access: list[i])
    var proxied = function (o) {
      return new Proxy(o, {
        get: function (t, k) {
          if (typeof k === "string" && /^\d+$/.test(k)) { var s = sync(t[$]); return +k < s.items.length ? obj(s, +k) : undefined; }
          var v = Reflect.get(t, k, t);
          return v;
        },
        set: function (t, k, v) {
          if (typeof k === "string" && /^\d+$/.test(k)) { P.replaceItem.call(t, v, +k); return true; }
          return Reflect.set(t, k, v, t);
        },
        has: function (t, k) {
          if (typeof k === "string" && /^\d+$/.test(k)) return +k < sync(t[$]).items.length;
          return Reflect.has(t, k);
        }
      });
    };
    return function (s) { return proxied(make1(s)); };
  }
  var NumberList = listIface("SVGNumberList", function (x) { return x instanceof SVGNumber; },
    function (raw) { return numbers(raw); }, function (items) { return items.map(fmt).join(" "); },
    function (s, i) { return make(SVGNumber, { kind: "num", list: s, i: i, ro: s.ro }); },
    function (x) { return x.value; });
  var LengthList = listIface("SVGLengthList", function (x) { return x instanceof SVGLength; },
    function (raw) {
      if (raw === null) return [];
      var out = [];
      String(raw).trim().split(/[\s,]+/).forEach(function (t) { var p = t && parseLength(t); if (p) out.push(p); });
      return out;
    }, function (items) { return items.map(function (p) { return fmt(p.v) + units[p.u]; }).join(" "); },
    function (s, i) { return newLength({ el: s.el, list: s, i: i, axis: s.axis, ro: s.ro }); },
    function (x) { var p = lenGet(x[$]); return { v: p.v, u: p.u }; });
  function isPoint(x) { return x !== null && typeof x === "object" && typeof x.x === "number" && typeof x.y === "number"; }
  var PointList = listIface("SVGPointList", isPoint,
    function (raw) {
      var v = numbers(raw), out = [];
      for (var i = 0; i + 1 < v.length; i += 2) out.push([v[i], v[i + 1]]);
      return out;
    }, function (items) { return items.map(function (p) { return fmt(p[0]) + "," + fmt(p[1]); }).join(" "); },
    function (s, i) {
      // a DOMPoint whose x and y are the list's
      var pt = new g.DOMPoint(s.items[i][0], s.items[i][1]);
      Object.defineProperty(pt, "x", { get: function () { return s.items[i] ? s.items[i][0] : 0; }, set: function (v) { if (s.ro) readOnly(); s.items[i][0] = +v; s.write(); }, enumerable: true, configurable: true });
      Object.defineProperty(pt, "y", { get: function () { return s.items[i] ? s.items[i][1] : 0; }, set: function (v) { if (s.ro) readOnly(); s.items[i][1] = +v; s.write(); }, enumerable: true, configurable: true });
      return pt;
    }, function (x) { return [+x.x, +x.y]; });
  var StringList = listIface("SVGStringList", function (x) { return true; },
    function (raw, s) { return raw === null ? [] : String(raw).split(s.sep === "," ? /\s*,\s*/ : /\s+/).filter(function (t) { return t !== ""; }); },
    function (items, s) { return items.join(s.sep === "," ? ", " : " "); },
    function (s, i) { return s.items[i]; }, function (x) { return String(x); });

  // ------------------------------------------------------- transforms --
  var SVGTransform = iface("SVGTransform");
  consts(SVGTransform, { SVG_TRANSFORM_UNKNOWN: 0, SVG_TRANSFORM_MATRIX: 1, SVG_TRANSFORM_TRANSLATE: 2, SVG_TRANSFORM_SCALE: 3,
    SVG_TRANSFORM_ROTATE: 4, SVG_TRANSFORM_SKEWX: 5, SVG_TRANSFORM_SKEWY: 6 });
  function tmatrix(t) {
    var a = t.args, r;
    switch (t.type) {
      case 1: return a.slice(0, 6);
      case 2: return [1, 0, 0, 1, a[0], a.length > 1 ? a[1] : 0];
      case 3: return [a[0], 0, 0, a.length > 1 ? a[1] : a[0], 0, 0];
      case 4:
        r = a[0] * Math.PI / 180;
        var c = Math.cos(r), s = Math.sin(r), cx = a[1] || 0, cy = a[2] || 0;
        return [c, s, -s, c, cx - c * cx + s * cy, cy - s * cx - c * cy];
      case 5: return [1, 0, Math.tan(a[0] * Math.PI / 180), 1, 0, 0];
      case 6: return [1, Math.tan(a[0] * Math.PI / 180), 0, 1, 0, 0];
    }
    return [1, 0, 0, 1, 0, 0];
  }
  var tnames = ["", "matrix", "translate", "scale", "rotate", "skewX", "skewY"];
  function parseTransforms(raw) {
    if (raw === null) return [];
    var out = [], re = /\s*(matrix|translate|scale|rotate|skewX|skewY)\s*\(([^)]*)\)\s*,?/g, m, at = 0;
    var s = String(raw);
    while ((m = re.exec(s)) && m.index === at) {
      var a = numbers(m[2]), type = tnames.indexOf(m[1]);
      out.push({ type: type, args: a });
      at = re.lastIndex;
    }
    return s.slice(at).trim() ? [] : out;
  }
  function writeTransforms(items) {
    return items.map(function (t) {
      var a = t.type === 1 ? tmatrix(t) : t.args;
      return tnames[t.type] + "(" + a.map(fmt).join(" ") + ")";
    }).join(" ");
  }
  function trGet(s) { return s.list ? s.list.items[s.i] : s.own; }
  function trSet(s, t) {
    if (s.ro) readOnly();
    if (s.list) { s.list.items[s.i] = t; s.list.write(); } else s.own = t;
  }
  var TP = SVGTransform.prototype;
  acc(TP, "type", function () { return trGet(st(this, "tr")).type; });
  acc(TP, "angle", function () { var t = trGet(st(this, "tr")); return t.type >= 4 ? t.args[0] : 0; });
  acc(TP, "matrix", function () {
    var s = st(this, "tr"), m = tmatrix(trGet(s));
    // a DOMMatrix whose changes are the transform's
    var dm = new g.DOMMatrix(m);
    ["a", "b", "c", "d", "e", "f"].forEach(function (k, i) {
      Object.defineProperty(dm, k, { get: function () { return tmatrix(trGet(s))[i]; }, set: function (v) {
        var cur = tmatrix(trGet(s)); cur[i] = +v; trSet(s, { type: 1, args: cur });
      }, enumerable: true, configurable: true });
    });
    return dm;
  });
  function matrixArgs(m) {
    if (m === null || typeof m !== "object") throw new TypeError("Failed to execute 'setMatrix' on 'SVGTransform': The provided value is not of type 'DOMMatrix2DInit'.");
    var get = function (k, l, d) { return m[k] !== undefined ? +m[k] : m[l] !== undefined ? +m[l] : d; };
    return [get("a", "m11", 1), get("b", "m12", 0), get("c", "m21", 0), get("d", "m22", 1), get("e", "m41", 0), get("f", "m42", 0)];
  }
  method(TP, "setMatrix", function setMatrix(m) { trSet(st(this, "tr"), { type: 1, args: matrixArgs(m) }); });
  method(TP, "setTranslate", function setTranslate(x, y) { trSet(st(this, "tr"), { type: 2, args: [+x, +y] }); });
  method(TP, "setScale", function setScale(x, y) { trSet(st(this, "tr"), { type: 3, args: [+x, +y] }); });
  method(TP, "setRotate", function setRotate(a, x, y) { trSet(st(this, "tr"), { type: 4, args: [+a, +x, +y] }); });
  method(TP, "setSkewX", function setSkewX(a) { trSet(st(this, "tr"), { type: 5, args: [+a] }); });
  method(TP, "setSkewY", function setSkewY(a) { trSet(st(this, "tr"), { type: 6, args: [+a] }); });
  function newTransform(t) { return make(SVGTransform, { kind: "tr", own: t || { type: 1, args: [1, 0, 0, 1, 0, 0] } }); }
  var TransformList = listIface("SVGTransformList", function (x) { return x instanceof SVGTransform; },
    parseTransforms, writeTransforms,
    function (s, i) { return make(SVGTransform, { kind: "tr", list: s, i: i, ro: s.ro }); },
    function (x) { var t = trGet(x[$]); return { type: t.type, args: t.args.slice() }; });
  var TLP = g.SVGTransformList.prototype;
  method(TLP, "createSVGTransformFromMatrix", function createSVGTransformFromMatrix(m) { return newTransform({ type: 1, args: matrixArgs(m) }); });
  method(TLP, "consolidate", function consolidate() {
    var s = st(this, "SVGTransformList");
    var items = this.numberOfItems; // (syncs)
    if (!items) return null;
    var m = [1, 0, 0, 1, 0, 0];
    s.items.forEach(function (t) {
      var n = tmatrix(t);
      m = [m[0] * n[0] + m[2] * n[1], m[1] * n[0] + m[3] * n[1], m[0] * n[2] + m[2] * n[3], m[1] * n[2] + m[3] * n[3],
        m[0] * n[4] + m[2] * n[5] + m[4], m[1] * n[4] + m[3] * n[5] + m[5]];
    });
    s.items = [{ type: 1, args: m }]; s.objs = []; s.write();
    return this.getItem(0);
  });

  // ---------------------------------------------- SVGPreserveAspectRatio --
  var SVGPreserveAspectRatio = iface("SVGPreserveAspectRatio");
  var aligns = ["", "none", "xMinYMin", "xMidYMin", "xMaxYMin", "xMinYMid", "xMidYMid", "xMaxYMid", "xMinYMax", "xMidYMax", "xMaxYMax"];
  consts(SVGPreserveAspectRatio, { SVG_PRESERVEASPECTRATIO_UNKNOWN: 0, SVG_PRESERVEASPECTRATIO_NONE: 1, SVG_PRESERVEASPECTRATIO_XMINYMIN: 2,
    SVG_PRESERVEASPECTRATIO_XMIDYMIN: 3, SVG_PRESERVEASPECTRATIO_XMAXYMIN: 4, SVG_PRESERVEASPECTRATIO_XMINYMID: 5,
    SVG_PRESERVEASPECTRATIO_XMIDYMID: 6, SVG_PRESERVEASPECTRATIO_XMAXYMID: 7, SVG_PRESERVEASPECTRATIO_XMINYMAX: 8,
    SVG_PRESERVEASPECTRATIO_XMIDYMAX: 9, SVG_PRESERVEASPECTRATIO_XMAXYMAX: 10,
    SVG_MEETORSLICE_UNKNOWN: 0, SVG_MEETORSLICE_MEET: 1, SVG_MEETORSLICE_SLICE: 2 });
  function parPar(raw) {
    var f = raw === null ? [] : String(raw).trim().split(/\s+/);
    var a = aligns.indexOf(f[0]), m = f[1] === "slice" ? 2 : 1;
    if (a < 1 || (f[1] && f[1] !== "meet" && f[1] !== "slice") || f.length > 2) return { a: 6, m: 1 };
    return { a: a, m: m };
  }
  function parSet(s, a, m) {
    if (s.ro) readOnly();
    setAttr.call(s.el, s.name, aligns[a] + (m === 2 ? " slice" : ""));
  }
  acc(SVGPreserveAspectRatio.prototype, "align", function () { var s = st(this, "par"); return parPar(attr(s.el, s.name)).a; }, function (v) {
    var s = st(this, "par"); v = v >>> 0 & 0xffff;
    if (v < 1 || v > 10) throw new TypeError("The alignment provided is invalid.");
    parSet(s, v, parPar(attr(s.el, s.name)).m);
  });
  acc(SVGPreserveAspectRatio.prototype, "meetOrSlice", function () { var s = st(this, "par"); return parPar(attr(s.el, s.name)).m; }, function (v) {
    var s = st(this, "par"); v = v >>> 0 & 0xffff;
    if (v < 1 || v > 2) throw new TypeError("The meetOrSlice provided is invalid.");
    parSet(s, parPar(attr(s.el, s.name)).a, v);
  });

  // ------------------------------------------------------- the animated --
  function animated(name, base) {
    var C = iface(name);
    acc(C.prototype, "baseVal", function () { return base(st(this, name), false); },
      base.set ? function (v) { base.set(st(this, name), v); } : undefined);
    acc(C.prototype, "animVal", function () { return base(st(this, name), true); });
    return function (el, attrName, extra) {
      var key = name + " " + attrName + (extra && extra.pair !== undefined ? " " + extra.pair : "");
      return same(el, key, function () { return make(C, Object.assign({ kind: name, el: el, name: attrName }, extra)); });
    };
  }
  function animObj(kind, mk) {
    return function (s, ro) {
      var k = ro ? "a" : "b";
      return s[k] || (s[k] = mk(s, ro));
    };
  }
  var aLength = animated("SVGAnimatedLength", animObj("len", function (s, ro) { return newLength({ el: s.el, name: s.name, axis: s.axis, def: s.def, ro: ro }); }));
  var aAngle = animated("SVGAnimatedAngle", animObj("ang", function (s, ro) { return make(SVGAngle, { kind: "ang", el: s.el, name: s.name, ro: ro }); }));
  var aLengthList = animated("SVGAnimatedLengthList", animObj("ll", function (s, ro) { return LengthList({ el: s.el, name: s.name, axis: s.axis, ro: ro }); }));
  var aNumberList = animated("SVGAnimatedNumberList", animObj("nl", function (s, ro) { return NumberList({ el: s.el, name: s.name, ro: ro }); }));
  var aTransformList = animated("SVGAnimatedTransformList", animObj("tl", function (s, ro) { return TransformList({ el: s.el, name: s.name, ro: ro }); }));
  var aPAR = animated("SVGAnimatedPreserveAspectRatio", animObj("par", function (s, ro) { return make(SVGPreserveAspectRatio, { kind: "par", el: s.el, name: s.name, ro: ro }); }));
  function numGet(s) {
    var raw = attr(s.el, s.name);
    if (s.pair !== undefined) {
      var v = numbers(raw);
      if (v.length < 1 || v.length > 2) return s.def;
      return s.pair === 0 ? v[0] : v.length > 1 ? v[1] : v[0];
    }
    if (s.percent && raw !== null && /%\s*$/.test(raw)) return num(String(raw).trim().slice(0, -1), s.def * 100) / 100;
    var n = num(raw, s.def);
    return s.integer ? Math.trunc(n) : n;
  }
  function numSet(s, v) {
    v = +v;
    if (!isFinite(v)) throw new TypeError("The provided value is non-finite.");
    if (s.integer) v = v | 0;
    if (s.pair !== undefined) {
      var cur = numbers(attr(s.el, s.name)), other = s.pair === 0 ? (cur.length > 1 ? cur[1] : cur.length ? cur[0] : s.def) : (cur.length ? cur[0] : s.def);
      setAttr.call(s.el, s.name, s.pair === 0 ? fmt(v) + " " + fmt(other) : fmt(other) + " " + fmt(v));
      return;
    }
    setAttr.call(s.el, s.name, fmt(v));
  }
  var numBase = function (s) { return numGet(s); };
  numBase.set = numSet;
  var aNumber = animated("SVGAnimatedNumber", numBase);
  var aInteger = animated("SVGAnimatedInteger", numBase);
  var strBase = function (s) { var v = attr(s.el, s.name); return v === null ? (s.def || "") : v; };
  strBase.set = function (s, v) {
    // (an xlink:href set, without href, is the one changed)
    if (s.name === "href" && !hasAttr.call(s.el, "href") && E.hasAttributeNS.call(s.el, XLINK, "href")) E.setAttributeNS.call(s.el, XLINK, "xlink:href", String(v));
    else setAttr.call(s.el, s.name, String(v));
  };
  var aString = animated("SVGAnimatedString", strBase);
  var boolBase = function (s) { return attr(s.el, s.name) === "true"; };
  boolBase.set = function (s, v) { setAttr.call(s.el, s.name, v ? "true" : "false"); };
  var aBoolean = animated("SVGAnimatedBoolean", boolBase);
  var enumBase = function (s) {
    var v = attr(s.el, s.name);
    if (s.orient) return v === null ? 2 : String(v).trim() === "auto" ? 1 : String(v).trim() === "auto-start-reverse" ? 0 : 2;
    if (v === null) return s.def;
    var i = s.values.indexOf(String(v).trim());
    return i > 0 ? i : 0;
  };
  enumBase.set = function (s, v) {
    v = v >>> 0 & 0xffff;
    if (s.orient) {
      if (v !== 1 && v !== 2) throw new TypeError("The enumeration value provided (" + v + ") is not valid.");
      setAttr.call(s.el, s.name, v === 1 ? "auto" : "0");
      return;
    }
    if (v === 0 || v >= s.values.length || !s.values[v]) throw new TypeError("The enumeration value provided (" + v + ") is not valid.");
    setAttr.call(s.el, s.name, s.values[v]);
  };
  var aEnumeration = animated("SVGAnimatedEnumeration", enumBase);
  // viewBox: a DOMRect whose changes are the attribute's (null if none)
  var rectBase = function (s, ro) {
    var v = numbers(attr(s.el, s.name));
    if (v.length !== 4 || v[2] < 0 || v[3] < 0) v = [0, 0, 0, 0];
    var k = ro ? "a" : "b";
    var r = s[k] || (s[k] = new g.DOMRect());
    ["x", "y", "width", "height"].forEach(function (p, i) {
      Object.defineProperty(r, p, { get: function () {
        var w = numbers(attr(s.el, s.name));
        return w.length === 4 ? w[i] : 0;
      }, set: function (val) {
        if (ro) readOnly();
        var w = numbers(attr(s.el, s.name));
        if (w.length !== 4) w = [0, 0, 0, 0];
        w[i] = +val;
        setAttr.call(s.el, s.name, w.map(fmt).join(" "));
      }, enumerable: true, configurable: true });
    });
    return r;
  };
  var aRect = animated("SVGAnimatedRect", rectBase);
  var unitTypes = ["", "userSpaceOnUse", "objectBoundingBox"];
  var SVGUnitTypes = iface("SVGUnitTypes");
  consts(SVGUnitTypes, { SVG_UNIT_TYPE_UNKNOWN: 0, SVG_UNIT_TYPE_USERSPACEONUSE: 1, SVG_UNIT_TYPE_OBJECTBOUNDINGBOX: 2 });

  // --------------------------------------------------- member makers --
  function proto(name) { return g[name] && g[name].prototype; }
  function lengths(P, spec) {
    // spec: name -> [axis, default]
    Object.keys(spec).forEach(function (k) {
      var a = spec[k];
      acc(P, k, function () { return aLength(this, k, { axis: a[0], def: a[1] }); });
    });
  }
  function nums(P, spec, extra) {
    Object.keys(spec).forEach(function (k) {
      var a = spec[k], attrName = typeof a === "object" ? a[0] : k, d = typeof a === "object" ? a[1] : a;
      var x = Object.assign({ def: d }, extra || {});
      if (typeof a === "object" && a.length > 2) x.pair = a[2];
      acc(P, k, function () { return aNumber(this, attrName, x); });
    });
  }
  function ints(P, spec) {
    Object.keys(spec).forEach(function (k) {
      var a = spec[k];
      var x = { def: a[1], integer: true };
      if (a.length > 2) x.pair = a[2];
      acc(P, k, function () { return aInteger(this, a[0], x); });
    });
  }
  function strs(P, spec) {
    Object.keys(spec).forEach(function (k) { acc(P, k, function () { return aString(this, spec[k]); }); });
  }
  function enums(P, k, attrName, values, def, C, prefix) {
    acc(P, k, function () { return aEnumeration(this, attrName, { values: values, def: def }); });
    if (C && prefix) {
      var m = {};
      m[prefix + "UNKNOWN"] = 0;
      values.forEach(function (v, i) { if (i) m[prefix + v.toUpperCase().replace(/-/g, "_")] = i; });
      consts(C, m);
    }
  }
  function viewBoxed(P) {
    acc(P, "viewBox", function () { return aRect(this, "viewBox"); });
    acc(P, "preserveAspectRatio", function () { return aPAR(this, "preserveAspectRatio"); });
  }
  function hrefed(P) { acc(P, "href", function () { return aString(this, "href"); }); }

  // ------------------------------------------------------------ elements --
  var SE = g.SVGElement.prototype;
  acc(SE, "className", function () {
    if (!(this instanceof g.SVGElement)) throw new TypeError("Illegal invocation");
    return aString(this, "class");
  }, function () {}); // (read-only: assigning does nothing)
  acc(SE, "ownerSVGElement", function () {
    for (var p = this.parentNode; p && p.nodeType === 1; p = p.parentNode) if (p instanceof g.SVGSVGElement) return p;
    return null;
  });
  acc(SE, "viewportElement", function () {
    for (var p = this.parentNode; p && p.nodeType === 1; p = p.parentNode) if (p instanceof g.SVGSVGElement) return p;
    return null;
  });

  // SVGTests (requiredExtensions, systemLanguage) and the graphics'
  function tests(P) {
    acc(P, "requiredExtensions", function () { return same(this, "re", function () { return StringList({ el: this, name: "requiredExtensions", sep: " " }); }.bind(this)); });
    acc(P, "systemLanguage", function () { return same(this, "sl", function () { return StringList({ el: this, name: "systemLanguage", sep: "," }); }.bind(this)); });
  }
  function matrixOf(a) { return a ? new g.DOMMatrix(a) : null; }
  var GE = proto("SVGGraphicsElement");
  tests(GE);
  acc(GE, "transform", function () { return aTransformList(this, "transform"); });
  method(GE, "getBBox", function getBBox() {
    if (!(this instanceof g.SVGGraphicsElement)) throw new TypeError("Illegal invocation");
    var b = geom(this, "bbox", 0) || [0, 0, 0, 0];
    return new g.DOMRect(b[0], b[1], b[2], b[3]);
  });
  method(GE, "getCTM", function getCTM() { return this.isConnected ? matrixOf(geom(this, "ctm", 0)) : null; });
  method(GE, "getScreenCTM", function getScreenCTM() { return this.isConnected ? matrixOf(geom(this, "screen", 0)) : null; });
  acc(GE, "nearestViewportElement", function () { return this.viewportElement; });
  acc(GE, "farthestViewportElement", function () {
    var far = null;
    for (var p = this.parentNode; p && p.nodeType === 1; p = p.parentNode) if (p instanceof g.SVGSVGElement) far = p;
    return far;
  });
  var GeoE = proto("SVGGeometryElement");
  nums(GeoE, { pathLength: ["pathLength", 0] });
  method(GeoE, "getTotalLength", function getTotalLength() { return (geom(this, "length", 0) || [0])[0]; });
  method(GeoE, "getPointAtLength", function getPointAtLength(d) {
    d = +d;
    if (!isFinite(d)) throw new TypeError("Failed to execute 'getPointAtLength' on 'SVGGeometryElement': The provided float value is non-finite.");
    var p = geom(this, "point", d) || [0, 0];
    return new g.DOMPoint(p[0], p[1]);
  });

  lengths(proto("SVGRectElement"), { x: ["x"], y: ["y"], width: ["x"], height: ["y"], rx: ["x", "auto"], ry: ["y", "auto"] });
  lengths(proto("SVGCircleElement"), { cx: ["x"], cy: ["y"], r: [""] });
  lengths(proto("SVGEllipseElement"), { cx: ["x"], cy: ["y"], rx: ["x"], ry: ["y"] });
  lengths(proto("SVGLineElement"), { x1: ["x"], y1: ["y"], x2: ["x"], y2: ["y"] });
  ["SVGPolylineElement", "SVGPolygonElement"].forEach(function (n) {
    var P = proto(n);
    acc(P, "points", function () { return same(this, "points", function () { return PointList({ el: this, name: "points" }); }.bind(this)); });
    acc(P, "animatedPoints", function () { return same(this, "apoints", function () { return PointList({ el: this, name: "points", ro: true }); }.bind(this)); });
  });

  var SVG = g.SVGSVGElement, SP = SVG.prototype;
  lengths(SP, { x: ["x"], y: ["y"], width: ["x", "100%"], height: ["y", "100%"] });
  viewBoxed(SP);
  var scale = new WeakMap();
  acc(SP, "currentScale", function () { return scale.has(this) ? scale.get(this) : 1; }, function (v) {
    v = +v;
    if (!isFinite(v)) throw new TypeError("The provided float value is non-finite.");
    scale.set(this, v);
  });
  acc(SP, "currentTranslate", function () { return same(this, "ct", function () { return new g.DOMPoint(0, 0); }); });
  method(SP, "createSVGNumber", function createSVGNumber() { return make(SVGNumber, { kind: "num", own: 0 }); });
  method(SP, "createSVGLength", function createSVGLength() { return newLength({ own: { v: 0, u: 1 } }); });
  method(SP, "createSVGAngle", function createSVGAngle() { return make(SVGAngle, { kind: "ang", own: { v: 0, u: 1 } }); });
  method(SP, "createSVGPoint", function createSVGPoint() { return new g.DOMPoint(); });
  method(SP, "createSVGMatrix", function createSVGMatrix() { return new g.DOMMatrix(); });
  method(SP, "createSVGRect", function createSVGRect() { return new g.DOMRect(); });
  method(SP, "createSVGTransform", function createSVGTransform() { return newTransform(); });
  method(SP, "createSVGTransformFromMatrix", function createSVGTransformFromMatrix(m) { return newTransform({ type: 1, args: matrixArgs(m) }); });
  method(SP, "getElementById", function getElementById(id) {
    id = String(id);
    var all = this.getElementsByTagName("*");
    for (var i = 0; i < all.length; i++) if (all[i].id === id) return all[i];
    return null;
  });
  // (redraws aren't held: the page draws when it's changed)
  method(SP, "suspendRedraw", function suspendRedraw() { return 1; });
  method(SP, "unsuspendRedraw", function unsuspendRedraw() {});
  method(SP, "unsuspendRedrawAll", function unsuspendRedrawAll() {});
  method(SP, "forceRedraw", function forceRedraw() {});
  method(SP, "deselectAll", function deselectAll() { var s = g.getSelection(); if (s) s.removeAllRanges(); });

  ["SVGUseElement", "SVGImageElement", "SVGForeignObjectElement"].forEach(function (n) {
    lengths(proto(n), { x: ["x"], y: ["y"], width: ["x"], height: ["y"] });
  });
  hrefed(proto("SVGUseElement"));
  hrefed(proto("SVGImageElement"));
  acc(proto("SVGImageElement"), "preserveAspectRatio", function () { return aPAR(this, "preserveAspectRatio"); });
  strs(proto("SVGAElement"), { target: "target" });
  hrefed(proto("SVGAElement"));
  viewBoxed(proto("SVGSymbolElement"));
  viewBoxed(proto("SVGViewElement"));
  hrefed(proto("SVGScriptElement"));
  hrefed(proto("SVGMPathElement"));

  var MK = g.SVGMarkerElement, MP = MK.prototype;
  lengths(MP, { refX: ["x"], refY: ["y"], markerWidth: ["x", "3"], markerHeight: ["y", "3"] });
  enums(MP, "markerUnits", "markerUnits", ["", "userSpaceOnUse", "strokeWidth"], 2, MK, "SVG_MARKERUNITS_");
  consts(MK, { SVG_MARKER_ORIENT_UNKNOWN: 0, SVG_MARKER_ORIENT_AUTO: 1, SVG_MARKER_ORIENT_ANGLE: 2 });
  acc(MP, "orientType", function () { return aEnumeration(this, "orient", { values: ["", "auto"], def: 2, orient: true }); });
  acc(MP, "orientAngle", function () { return aAngle(this, "orient"); });
  acc(MP, "orient", function () { var v = getAttr.call(this, "orient"); return v === null ? "0" : v; }, function (v) { setAttr.call(this, "orient", String(v)); });
  method(MP, "setOrientToAuto", function setOrientToAuto() { setAttr.call(this, "orient", "auto"); });
  method(MP, "setOrientToAngle", function setOrientToAngle(a) {
    if (!(a instanceof SVGAngle)) throw new TypeError("Failed to execute 'setOrientToAngle' on 'SVGMarkerElement': parameter 1 is not of type 'SVGAngle'.");
    setAttr.call(this, "orient", a.valueAsString);
  });
  viewBoxed(MP);

  var GR = g.SVGGradientElement, GRP = GR.prototype;
  enums(GRP, "gradientUnits", "gradientUnits", unitTypes, 2);
  enums(GRP, "spreadMethod", "spreadMethod", ["", "pad", "reflect", "repeat"], 1, GR, "SVG_SPREADMETHOD_");
  acc(GRP, "gradientTransform", function () { return aTransformList(this, "gradientTransform"); });
  hrefed(GRP);
  lengths(proto("SVGLinearGradientElement"), { x1: ["x", "0%"], y1: ["y", "0%"], x2: ["x", "100%"], y2: ["y", "0%"] });
  lengths(proto("SVGRadialGradientElement"), { cx: ["x", "50%"], cy: ["y", "50%"], r: ["", "50%"], fx: ["x", "50%"], fy: ["y", "50%"], fr: ["", "0%"] });
  nums(proto("SVGStopElement"), { offset: ["offset", 0] }, { percent: true });

  var PT = proto("SVGPatternElement");
  enums(PT, "patternUnits", "patternUnits", unitTypes, 2);
  enums(PT, "patternContentUnits", "patternContentUnits", unitTypes, 1);
  acc(PT, "patternTransform", function () { return aTransformList(this, "patternTransform"); });
  lengths(PT, { x: ["x"], y: ["y"], width: ["x"], height: ["y"] });
  viewBoxed(PT);
  hrefed(PT);
  tests(PT);
  var CP = proto("SVGClipPathElement");
  enums(CP, "clipPathUnits", "clipPathUnits", unitTypes, 1);
  acc(CP, "transform", function () { return aTransformList(this, "transform"); });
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
  // The text's characters (UTF-16 units, as SVG counts them), placed on
  // a line from its first x and y, each as far on as the shaped text's
  // advances (geom "text": x, y, ascent, descent, then the advances).
  function chars(el) {
    if (!(el instanceof TC)) throw new TypeError("Illegal invocation");
    var t = geom(el, "text", 0) || [0, 0, 0, 0];
    return { x: t[0], y: t[1], ascent: t[2], descent: t[3], adv: t.slice(4) };
  }
  function charAt(name, c, i) {
    i = i >>> 0;
    if (i >= c.adv.length) throw new g.DOMException("Failed to execute '" + name + "' on 'SVGTextContentElement': The charnum provided (" + i + ") is greater than or equal to the maximum bound (" + c.adv.length + ").", "IndexSizeError");
    var x = c.x;
    for (var k = 0; k < i; k++) x += c.adv[k];
    return x;
  }
  method(TCP, "getNumberOfChars", function getNumberOfChars() { return chars(this).adv.length; });
  method(TCP, "getComputedTextLength", function getComputedTextLength() {
    return chars(this).adv.reduce(function (a, b) { return a + b; }, 0);
  });
  method(TCP, "getSubStringLength", function getSubStringLength(charnum, nchars) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'getSubStringLength' on 'SVGTextContentElement': 2 arguments required, but only " + arguments.length + " present.");
    var c = chars(this), i = charnum >>> 0, n = nchars >>> 0;
    if (i >= c.adv.length) throw new g.DOMException("Failed to execute 'getSubStringLength' on 'SVGTextContentElement': The charnum provided (" + i + ") is greater than or equal to the maximum bound (" + c.adv.length + ").", "IndexSizeError");
    var w = 0;
    for (var k = i; k < Math.min(c.adv.length, i + n); k++) w += c.adv[k];
    return w;
  });
  method(TCP, "getStartPositionOfChar", function getStartPositionOfChar(charnum) {
    var c = chars(this);
    return new g.DOMPoint(charAt("getStartPositionOfChar", c, charnum), c.y);
  });
  method(TCP, "getEndPositionOfChar", function getEndPositionOfChar(charnum) {
    var c = chars(this), x = charAt("getEndPositionOfChar", c, charnum);
    return new g.DOMPoint(x + c.adv[charnum >>> 0], c.y);
  });
  method(TCP, "getExtentOfChar", function getExtentOfChar(charnum) {
    var c = chars(this), x = charAt("getExtentOfChar", c, charnum);
    return new g.DOMRect(x, c.y - c.ascent, c.adv[charnum >>> 0], c.ascent + c.descent);
  });
  method(TCP, "getRotationOfChar", function getRotationOfChar(charnum) {
    charAt("getRotationOfChar", chars(this), charnum);
    return 0;
  });
  method(TCP, "getCharNumAtPosition", function getCharNumAtPosition(point) {
    var c = chars(this), px = Number(point && point.x), py = Number(point && point.y), x = c.x;
    for (var k = 0; k < c.adv.length; k++) {
      if (px >= x && px < x + c.adv[k] && py >= c.y - c.ascent && py <= c.y + c.descent) return k;
      x += c.adv[k];
    }
    return -1;
  });
  method(TCP, "selectSubString", function selectSubString(charnum, nchars) { charAt("selectSubString", chars(this), charnum); });
  var TPP = proto("SVGTextPositioningElement");
  ["x", "y", "dx", "dy"].forEach(function (k) {
    acc(TPP, k, function () { return aLengthList(this, k, { axis: k === "x" || k === "dx" ? "x" : "y" }); });
  });
  acc(TPP, "rotate", function () { return aNumberList(this, "rotate"); });
  var TXP = g.SVGTextPathElement;
  lengths(TXP.prototype, { startOffset: ["x"] });
  enums(TXP.prototype, "method", "method", ["", "align", "stretch"], 1, TXP, "TEXTPATH_METHODTYPE_");
  enums(TXP.prototype, "spacing", "spacing", ["", "auto", "exact"], 2, TXP, "TEXTPATH_SPACINGTYPE_");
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
  acc(P, "values", function () { return aNumberList(this, "values"); });
  P = primitive("SVGFEComponentTransferElement"); in1(P);
  var CTF = g.SVGComponentTransferFunctionElement;
  P = CTF.prototype;
  enums(P, "type", "type", ["", "identity", "table", "discrete", "linear", "gamma"], 1, CTF, "SVG_FECOMPONENTTRANSFER_TYPE_");
  acc(P, "tableValues", function () { return aNumberList(this, "tableValues"); });
  nums(P, { slope: 1, intercept: 0, amplitude: 1, exponent: 1, offset: 0 });
  P = primitive("SVGFECompositeElement"); in1(P); strs(P, { in2: "in2" });
  enums(P, "operator", "operator", ["", "over", "in", "out", "atop", "xor", "arithmetic", "lighter"], 1, g.SVGFECompositeElement, "SVG_FECOMPOSITE_OPERATOR_");
  nums(P, { k1: 0, k2: 0, k3: 0, k4: 0 });
  P = primitive("SVGFEConvolveMatrixElement"); in1(P);
  ints(P, { orderX: ["order", 3, 0], orderY: ["order", 3, 1], targetX: ["targetX", 1], targetY: ["targetY", 1] });
  acc(P, "kernelMatrix", function () { return aNumberList(this, "kernelMatrix"); });
  nums(P, { divisor: 1, bias: 0, kernelUnitLengthX: ["kernelUnitLength", 0, 0], kernelUnitLengthY: ["kernelUnitLength", 0, 1] });
  enums(P, "edgeMode", "edgeMode", ["", "duplicate", "wrap", "none"], 1, g.SVGFEConvolveMatrixElement, "SVG_EDGEMODE_");
  acc(P, "preserveAlpha", function () { return aBoolean(this, "preserveAlpha"); });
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
    method(P, "setStdDeviation", function setStdDeviation(x, y) { setAttr.call(this, "stdDeviation", fmt(+x) + " " + fmt(+y)); });
  }
  P = primitive("SVGFEDropShadowElement"); in1(P);
  nums(P, { dx: 2, dy: 2 }); stdDev(P, 2);
  primitive("SVGFEFloodElement");
  P = primitive("SVGFEGaussianBlurElement"); in1(P); stdDev(P, 0);
  enums(P, "edgeMode", "edgeMode", ["", "duplicate", "wrap", "none"], 3, g.SVGFEGaussianBlurElement, "SVG_EDGEMODE_");
  P = primitive("SVGFEImageElement"); hrefed(P);
  acc(P, "preserveAspectRatio", function () { return aPAR(this, "preserveAspectRatio"); });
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
