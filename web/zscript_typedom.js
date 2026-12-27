// CSS Typed OM, as Chrome has it: CSSStyleValue and its kinds (numeric
// values and their math, keywords, unparsed values with var(),
// transforms), the CSS.px() family, and element.attributeStyleMap and
// computedStyleMap() over the element's style and its computed style.
// Plain script over the string OM: values are parsed from, and written
// as, CSS text.
(function (g) {
  "use strict";
  if (!g.Element || !g.CSS) return;
  var priv = new WeakMap(), texts = [];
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
  function illegal() { throw new TypeError("Illegal constructor"); }
  function make(C, fields) {
    var o = Object.create(C.prototype);
    priv.set(o, fields);
    return o;
  }
  function st(o, C) {
    var s = priv.get(o);
    if (!s || (C && !(o instanceof C))) throw new TypeError("Illegal invocation");
    return s;
  }
  function syntax(msg) { return new TypeError(msg); }

  // ------------------------------------------------------------ units --
  var groups = {
    length: ["px", "cm", "mm", "q", "in", "pt", "pc", "em", "rem", "ex", "rex", "ch", "rch", "ic", "ric", "cap", "rcap", "lh", "rlh",
      "vw", "vh", "vi", "vb", "vmin", "vmax", "svw", "svh", "svi", "svb", "svmin", "svmax", "lvw", "lvh", "lvi", "lvb", "lvmin", "lvmax",
      "dvw", "dvh", "dvi", "dvb", "dvmin", "dvmax", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax"],
    angle: ["deg", "rad", "grad", "turn"],
    time: ["s", "ms"],
    frequency: ["hz", "khz"],
    resolution: ["dpi", "dpcm", "dppx", "x"],
    flex: ["fr"],
  };
  var groupOf = { number: "", percent: "percent" };
  Object.keys(groups).forEach(function (k) { groups[k].forEach(function (u) { groupOf[u] = k; }); });
  // Each absolute unit in its group's canonical one.
  var factor = {
    px: 1, cm: 96 / 2.54, mm: 96 / 25.4, q: 96 / 101.6, in: 96, pt: 4 / 3, pc: 16,
    deg: 1, rad: 180 / Math.PI, grad: 0.9, turn: 360, s: 1000, ms: 1, hz: 1, khz: 1000,
    dppx: 1, x: 1, dpi: 1 / 96, dpcm: 2.54 / 96,
  };
  function unitName(u) {
    u = String(u).toLowerCase();
    if (u === "%") u = "percent";
    if (!(u in groupOf)) throw syntax("Failed to construct 'CSSUnitValue': Invalid unit: " + u);
    return u;
  }
  function unitText(u) {
    if (u === "number") return "";
    if (u === "percent") return "%";
    if (u === "q") return "Q";
    if (u === "hz") return "Hz";
    if (u === "khz") return "kHz";
    return u;
  }
  function num(n) {
    if (!isFinite(n)) return n > 0 ? "calc(infinity)" : n < 0 ? "calc(-infinity)" : "calc(NaN)";
    var s = String(+n.toPrecision(6));
    return s;
  }
  function typeOf(u) {
    var t = {};
    var k = groupOf[u];
    if (k) t[k] = 1;
    return t;
  }
  function typeAdd(a, b) {
    var out = {};
    [a, b].forEach(function (t) { for (var k in t) out[k] = (out[k] || 0) + t[k]; });
    for (var k in out) if (!out[k]) delete out[k];
    return out;
  }
  function typeEq(a, b) {
    var ka = Object.keys(a).filter(function (k) { return a[k]; }), kb = Object.keys(b).filter(function (k) { return b[k]; });
    return ka.length === kb.length && ka.every(function (k) { return a[k] === b[k]; });
  }

  // ------------------------------------------------------- the values --
  function CSSStyleValue() { illegal(); }
  iface("CSSStyleValue", CSSStyleValue);
  def(CSSStyleValue.prototype, "toString", function toString() { var s = st(this); return s.text != null ? s.text : ""; });

  function CSSNumericValue() { illegal(); }
  iface("CSSNumericValue", CSSNumericValue, CSSStyleValue);

  function CSSUnitValue(value, unit) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSUnitValue': Please use the 'new' operator");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'CSSUnitValue': 2 arguments required, but only " + arguments.length + " present.");
    var v = Number(value);
    if (!isFinite(v)) throw new TypeError("Failed to construct 'CSSUnitValue': The provided double value is non-finite.");
    priv.set(this, { kind: "unit", value: v, unit: unitName(unit) });
  }
  iface("CSSUnitValue", CSSUnitValue, CSSNumericValue);
  acc(CSSUnitValue.prototype, "value", function () { return st(this, CSSUnitValue).value; }, function (v) {
    v = Number(v);
    if (!isFinite(v)) throw new TypeError("Failed to set the 'value' property on 'CSSUnitValue': The provided double value is non-finite.");
    st(this, CSSUnitValue).value = v;
  });
  acc(CSSUnitValue.prototype, "unit", function () { return st(this, CSSUnitValue).unit; });
  function unit(v, u) { return make(CSSUnitValue, { kind: "unit", value: v, unit: u }); }

  function CSSMathValue() { illegal(); }
  iface("CSSMathValue", CSSMathValue, CSSNumericValue);
  acc(CSSMathValue.prototype, "operator", function () { return st(this, CSSMathValue).op; });

  function CSSNumericArray() { illegal(); }
  iface("CSSNumericArray", CSSNumericArray);
  acc(CSSNumericArray.prototype, "length", function () { return st(this).items.length; });
  def(CSSNumericArray.prototype, Symbol.iterator, function () { return st(this).items.slice()[Symbol.iterator](); });
  def(CSSNumericArray.prototype, "forEach", function forEach(f, that) { var self = this; st(this).items.forEach(function (x, i) { f.call(that, x, i, self); }); });
  ["entries", "keys", "values"].forEach(function (k) {
    def(CSSNumericArray.prototype, k, { [k]() { return st(this).items.slice()[k](); } }[k]);
  });
  function numericArray(items) {
    var a = make(CSSNumericArray, { items: items });
    var px = new Proxy(a, {
      get: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return items[+k]; return Reflect.get(t, k, t); },
      has: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return +k < items.length; return Reflect.has(t, k); },
    });
    priv.set(px, priv.get(a));
    return px;
  }
  function toNumeric(x, what) {
    if (x instanceof CSSNumericValue) return x;
    if (typeof x === "number") return unit(x, "number");
    if (typeof x === "string") return CSSNumericValue.parse(x);
    throw new TypeError("Failed to execute '" + what + "' on 'CSSNumericValue': parameter is not of type 'CSSNumericValue'.");
  }
  function mathCtor(name, op, multi) {
    var C = function () {
      if (!new.target) throw new TypeError("Failed to construct '" + name + "': Please use the 'new' operator");
      var args = Array.prototype.map.call(arguments, function (x) { return toNumeric(x, "constructor"); });
      if (multi && !args.length) throw new SyntaxError("Failed to construct '" + name + "': Must specify at least one argument.");
      if (!multi && args.length < 1) throw new TypeError("Failed to construct '" + name + "': 1 argument required, but only 0 present.");
      var t = args.length ? typeOfV(args[0]) : {};
      if (op === "sum" || op === "min" || op === "max") {
        for (var i = 1; i < args.length; i++) if (!compatible(t, typeOfV(args[i]))) throw new TypeError("Failed to construct '" + name + "': Incompatible types");
      }
      priv.set(this, multi ? { kind: "math", op: op, items: args } : { kind: "math", op: op, item: args[0] });
    };
    iface(name, C, CSSMathValue);
    if (multi) acc(C.prototype, "values", function () { var s = st(this, C); return s.arr || (s.arr = numericArray(s.items)); });
    else acc(C.prototype, "value", function () { return st(this, C).item; });
    return C;
  }
  var CSSMathSum = mathCtor("CSSMathSum", "sum", true);
  var CSSMathProduct = mathCtor("CSSMathProduct", "product", true);
  var CSSMathMin = mathCtor("CSSMathMin", "min", true);
  var CSSMathMax = mathCtor("CSSMathMax", "max", true);
  var CSSMathNegate = mathCtor("CSSMathNegate", "negate", false);
  var CSSMathInvert = mathCtor("CSSMathInvert", "invert", false);
  function CSSMathClamp(lower, value, upper) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSMathClamp': Please use the 'new' operator");
    priv.set(this, { kind: "math", op: "clamp", items: [toNumeric(lower), toNumeric(value), toNumeric(upper)] });
  }
  iface("CSSMathClamp", CSSMathClamp, CSSMathValue);
  ["lower", "value", "upper"].forEach(function (k, i) { acc(CSSMathClamp.prototype, k, function () { return st(this, CSSMathClamp).items[i]; }); });
  var ctorOf = { sum: CSSMathSum, product: CSSMathProduct, min: CSSMathMin, max: CSSMathMax, negate: CSSMathNegate, invert: CSSMathInvert, clamp: CSSMathClamp };
  function math(op, items) { return make(ctorOf[op], op === "negate" || op === "invert" ? { kind: "math", op: op, item: items[0] } : { kind: "math", op: op, items: items }); }

  function compatible(a, b) {
    var pa = Object.assign({}, a), pb = Object.assign({}, b);
    if (pa.percent && !pb.percent) { delete pa.percent; pa.length = pa.length || 0; }
    if (pb.percent && !pa.percent) { delete pb.percent; pb.length = pb.length || 0; }
    return typeEq(a, b) || typeEq(pa, pb) || (a.percent && b.length) || (a.length && b.percent);
  }
  function typeOfV(v) {
    var s = st(v);
    if (s.kind === "unit") return typeOf(s.unit);
    switch (s.op) {
      case "negate": return typeOfV(s.item);
      case "invert": var t = typeOfV(s.item), o = {}; for (var k in t) o[k] = -t[k]; return o;
      case "product": return s.items.reduce(function (a, x) { return typeAdd(a, typeOfV(x)); }, {});
      default: return typeOfV(s.items[0]);
    }
  }

  // Writing: calc() around the outermost, nested parts in parentheses.
  function text(v, nested) {
    var s = st(v);
    if (s.kind === "unit") {
      if (nested || isFinite(s.value)) return num(s.value) + unitText(s.unit);
      return num(s.value);
    }
    var inner;
    switch (s.op) {
      case "sum":
        inner = s.items.map(function (x, i) {
          var xs = st(x);
          if (i > 0 && xs.kind === "math" && xs.op === "negate") return " - " + text(xs.item, true);
          if (i > 0 && xs.kind === "unit" && xs.value < 0) return " - " + text(unit(-xs.value, xs.unit), true);
          return (i ? " + " : "") + text(x, true);
        }).join("");
        break;
      case "product":
        inner = s.items.map(function (x, i) {
          var xs = st(x);
          if (i > 0 && xs.kind === "math" && xs.op === "invert") return " / " + text(xs.item, true);
          return (i ? " * " : "") + text(x, true);
        }).join("");
        break;
      case "negate": inner = "-1 * " + text(s.item, true); break;
      case "invert": inner = "1 / " + text(s.item, true); break;
      case "min": case "max": case "clamp":
        var f = s.op + "(" + s.items.map(function (x) { return text(x, false).replace(/^calc\((.*)\)$/, "$1"); }).join(", ") + ")";
        return f;
    }
    return nested ? "(" + inner + ")" : "calc(" + inner + ")";
  }
  def(CSSNumericValue.prototype, "toString", function toString() { return text(this, false); });

  // The operations: unit values of one unit fold; others make math.
  function sameUnit(xs) {
    var u = null;
    for (var i = 0; i < xs.length; i++) {
      var s = st(xs[i]);
      if (s.kind !== "unit" || (u && s.unit !== u)) return null;
      u = s.unit;
    }
    return u;
  }
  function flat(op, self, args) {
    var items = [self].concat(args);
    var out = [];
    items.forEach(function (x) {
      var s = st(x);
      if (s.kind === "math" && s.op === op) out.push.apply(out, s.items); else out.push(x);
    });
    return out;
  }
  var ops = {
    add: function (xs) {
      var items = flat("sum", xs[0], xs.slice(1));
      var u = sameUnit(items);
      if (u) return unit(items.reduce(function (a, x) { return a + st(x).value; }, 0), u);
      return math("sum", items);
    },
    sub: function (xs) { return ops.add([xs[0]].concat(xs.slice(1).map(negate))); },
    mul: function (xs) {
      var items = flat("product", xs[0], xs.slice(1));
      var units = items.filter(function (x) { var s = st(x); return !(s.kind === "unit" && s.unit === "number"); });
      if (items.every(function (x) { return st(x).kind === "unit"; }) && units.length <= 1) {
        var v = items.reduce(function (a, x) { return a * st(x).value; }, 1);
        return unit(v, units.length ? st(units[0]).unit : "number");
      }
      return math("product", items);
    },
    div: function (xs) {
      xs.slice(1).forEach(function (x) { var s = st(x); if (s.kind === "unit" && s.value === 0) throw new RangeError("Failed to execute 'div' on 'CSSNumericValue': Can't divide-by-zero"); });
      return ops.mul([xs[0]].concat(xs.slice(1).map(invert)));
    },
    min: function (xs) { var u = sameUnit(xs); return u ? unit(Math.min.apply(null, xs.map(function (x) { return st(x).value; })), u) : math("min", xs); },
    max: function (xs) { var u = sameUnit(xs); return u ? unit(Math.max.apply(null, xs.map(function (x) { return st(x).value; })), u) : math("max", xs); },
  };
  function negate(x) { var s = st(x); if (s.kind === "unit") return unit(-s.value, s.unit); if (s.op === "negate") return s.item; return math("negate", [x]); }
  function invert(x) { var s = st(x); if (s.kind === "unit" && s.unit === "number") return unit(1 / s.value, "number"); if (s.op === "invert") return s.item; return math("invert", [x]); }
  Object.keys(ops).forEach(function (k) {
    def(CSSNumericValue.prototype, k, ({ [k]: function () {
      var xs = [this].concat(Array.prototype.map.call(arguments, function (x) { return toNumeric(x, k); }));
      if (k === "add" || k === "sub" || k === "min" || k === "max") {
        var t = typeOfV(this);
        for (var i = 1; i < xs.length; i++) if (!compatible(t, typeOfV(xs[i]))) throw new TypeError("Failed to execute '" + k + "' on 'CSSNumericValue': Incompatible types");
      }
      return ops[k](xs);
    } })[k]);
  });
  def(CSSNumericValue.prototype, "equals", function equals() {
    var me = this;
    return Array.prototype.every.call(arguments, function (x) { return eq(me, toNumeric(x, "equals")); });
  });
  function eq(a, b) {
    var x = st(a), y = st(b);
    if (x.kind !== y.kind) return false;
    if (x.kind === "unit") return x.value === y.value && x.unit === y.unit;
    if (x.op !== y.op) return false;
    if (x.item) return eq(x.item, y.item);
    return x.items.length === y.items.length && x.items.every(function (v, i) { return eq(v, y.items[i]); });
  }
  // A unit value's sum in the given unit, if it converts.
  function convert(v, u) {
    var s = st(v);
    if (s.kind !== "unit") return null;
    if (s.unit === u) return s.value;
    if (groupOf[s.unit] !== groupOf[u] || !(s.unit in factor) || !(u in factor)) return null;
    return s.value * factor[s.unit] / factor[u];
  }
  function sumOf(v) {
    // A list of unit values (one per unit) the value is the sum of.
    var s = st(v);
    if (s.kind === "unit") return [unit(s.value, s.unit)];
    if (s.op === "sum") {
      var by = {};
      var order = [];
      s.items.forEach(function (x) {
        var parts = sumOf(x);
        if (!parts) { order = null; return; }
        parts.forEach(function (p) {
          var ps = st(p), key = ps.unit;
          if (!(key in factor)) {
            if (!(key in by)) { by[key] = 0; order && order.push(key); }
            by[key] += ps.value;
            return;
          }
          var canon = Object.keys(factor).find(function (k) { return factor[k] === 1 && groupOf[k] === groupOf[key]; });
          if (!(canon in by)) { by[canon] = 0; order && order.push(canon); }
          by[canon] += ps.value * factor[key];
        });
      });
      if (!order) return null;
      return order.map(function (k) { return unit(by[k], k); });
    }
    if (s.op === "negate") { var n = sumOf(s.item); return n && n.map(function (x) { return unit(-st(x).value, st(x).unit); }); }
    if (s.op === "product") {
      var parts = s.items.map(sumOf);
      if (parts.some(function (p) { return !p || p.length !== 1; })) return null;
      var val = 1, un = "number";
      parts.forEach(function (p) { var ps = st(p[0]); val *= ps.value; if (ps.unit !== "number") { if (un !== "number") un = null; else un = ps.unit; } });
      return un ? [unit(val, un)] : null;
    }
    return null;
  }
  def(CSSNumericValue.prototype, "to", function to(u) {
    u = unitName(u);
    var parts = sumOf(this);
    if (!parts || parts.length !== 1) throw new TypeError("Failed to execute 'to' on 'CSSNumericValue': Cannot convert to " + u);
    var v = convert(parts[0], u);
    if (v == null) throw new TypeError("Failed to execute 'to' on 'CSSNumericValue': Cannot convert to " + u);
    return unit(v, u);
  });
  def(CSSNumericValue.prototype, "toSum", function toSum() {
    var parts = sumOf(this);
    if (!parts) throw new TypeError("Failed to execute 'toSum' on 'CSSNumericValue': Cannot sum");
    var units = Array.prototype.map.call(arguments, unitName);
    for (var i = 1; i < units.length; i++) {
      if (groupOf[units[i]] !== groupOf[units[0]]) throw new TypeError("Failed to execute 'toSum' on 'CSSNumericValue': Units are not compatible");
    }
    if (!units.length) {
      parts.sort(function (a, b) { var x = st(a).unit, y = st(b).unit; return x < y ? -1 : x > y ? 1 : 0; });
      return make(CSSMathSum, { kind: "math", op: "sum", items: parts });
    }
    var out = units.map(function (u) { return unit(0, u); });
    parts.forEach(function (p) {
      for (var i = 0; i < units.length; i++) {
        var v = convert(p, units[i]);
        if (v != null) { st(out[i]).value += v; return; }
      }
      throw new TypeError("Failed to execute 'toSum' on 'CSSNumericValue': Cannot convert");
    });
    return make(CSSMathSum, { kind: "math", op: "sum", items: out });
  });
  def(CSSNumericValue.prototype, "type", function type() {
    var t = typeOfV(this), out = {};
    ["length", "angle", "time", "frequency", "resolution", "flex", "percent"].forEach(function (k) { if (t[k]) out[k] = t[k]; });
    return out;
  });

  // ------------------------------------------------------ parsing math --
  function tokens(s) {
    var out = [], re = /\s*(?:([-+]?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?)(%|[a-zA-Z]+)?|([a-zA-Z-]+)\(|([()+\-*\/,]))/gy, m;
    s = String(s).trim();
    while (re.lastIndex < s.length) {
      var at = re.lastIndex;
      m = re.exec(s);
      if (!m || m.index !== at) return null;
      if (m[1] != null) out.push({ n: +m[1], u: m[2] ? (m[2] === "%" ? "percent" : m[2].toLowerCase()) : "number" });
      else if (m[3]) out.push({ f: m[3].toLowerCase() });
      else out.push({ p: m[4] });
      if (/\s*$/y.test(s.slice(re.lastIndex)) && s.slice(re.lastIndex).trim() === "") break;
    }
    return out;
  }
  function parseNumeric(s) {
    var ts = tokens(s);
    if (!ts || !ts.length) return null;
    var i = 0;
    function peek() { return ts[i]; }
    function sum() {
      var items = [product()];
      while (peek() && (peek().p === "+" || peek().p === "-")) {
        var op = ts[i++].p, x = product();
        items.push(op === "-" ? negate(x) : x);
      }
      return items.length === 1 ? items[0] : math("sum", items);
    }
    function product() {
      var items = [value()];
      while (peek() && (peek().p === "*" || peek().p === "/")) {
        var op = ts[i++].p, x = value();
        items.push(op === "/" ? invert(x) : x);
      }
      return items.length === 1 ? items[0] : math("product", items);
    }
    function args() {
      var out = [sum()];
      while (peek() && peek().p === ",") { i++; out.push(sum()); }
      if (!peek() || peek().p !== ")") throw 0;
      i++;
      return out;
    }
    function value() {
      var t = ts[i++];
      if (!t) throw 0;
      if (t.n != null) { if (!(t.u in groupOf)) throw 0; return unit(t.n, t.u); }
      if (t.p === "(") { var x = sum(); if (!peek() || peek().p !== ")") throw 0; i++; return x; }
      if (t.f === "calc") { var a = args(); if (a.length !== 1) throw 0; return a[0]; }
      if (t.f === "min" || t.f === "max") return math(t.f, args());
      if (t.f === "clamp") { var c = args(); if (c.length !== 3) throw 0; return math("clamp", c); }
      throw 0;
    }
    try {
      var calc = ts[0].f === "calc";
      var v = value();
      if (i !== ts.length) return null;
      if (calc) {
        // calc()'s sum is simplified: like units added up.
        var parts = sumOf(v);
        if (parts) return make(CSSMathSum, { kind: "math", op: "sum", items: parts });
        if (st(v).kind === "unit") return make(CSSMathSum, { kind: "math", op: "sum", items: [v] });
      }
      return v;
    } catch (e) { return null; }
  }
  def(CSSNumericValue, "parse", function parse(s) {
    var v = parseNumeric(s);
    if (!v) throw new SyntaxError("Failed to execute 'parse' on 'CSSNumericValue': Invalid math expression");
    return v;
  });

  // ---------------------------------------------------------- keywords --
  function CSSKeywordValue(v) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSKeywordValue': Please use the 'new' operator");
    v = String(v);
    if (!v) throw new TypeError("Failed to construct 'CSSKeywordValue': CSSKeywordValue does not support empty strings");
    priv.set(this, { kind: "kw", value: v });
  }
  iface("CSSKeywordValue", CSSKeywordValue, CSSStyleValue);
  acc(CSSKeywordValue.prototype, "value", function () { return st(this, CSSKeywordValue).value; }, function (v) {
    v = String(v);
    if (!v) throw new TypeError("Failed to set the 'value' property on 'CSSKeywordValue': CSSKeywordValue does not support empty strings");
    st(this, CSSKeywordValue).value = v;
  });
  def(CSSKeywordValue.prototype, "toString", function toString() { return st(this, CSSKeywordValue).value; });

  // ----------------------------------------------- unparsed and var() --
  function CSSVariableReferenceValue(variable, fallback) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSVariableReferenceValue': Please use the 'new' operator");
    variable = String(variable);
    if (!/^--/.test(variable)) throw new TypeError("Failed to construct 'CSSVariableReferenceValue': Invalid custom property name");
    if (fallback != null && !(fallback instanceof CSSUnparsedValue)) throw new TypeError("Failed to construct 'CSSVariableReferenceValue': parameter 2 is not of type 'CSSUnparsedValue'.");
    priv.set(this, { variable: variable, fallback: fallback == null ? null : fallback });
  }
  iface("CSSVariableReferenceValue", CSSVariableReferenceValue);
  acc(CSSVariableReferenceValue.prototype, "variable", function () { return st(this, CSSVariableReferenceValue).variable; }, function (v) {
    v = String(v);
    if (!/^--/.test(v)) throw new TypeError("Failed to set the 'variable' property on 'CSSVariableReferenceValue': Invalid custom property name");
    st(this, CSSVariableReferenceValue).variable = v;
  });
  acc(CSSVariableReferenceValue.prototype, "fallback", function () { return st(this, CSSVariableReferenceValue).fallback; });
  function varText(r) {
    var s = st(r);
    return "var(" + s.variable + (s.fallback ? "," + unparsedText(s.fallback) : "") + ")";
  }
  function CSSUnparsedValue(members) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSUnparsedValue': Please use the 'new' operator");
    var items = Array.from(members || [], function (x) { return x instanceof CSSVariableReferenceValue ? x : String(x); });
    return unparsedProxy(this, items);
  }
  iface("CSSUnparsedValue", CSSUnparsedValue, CSSStyleValue);
  function unparsedProxy(o, items) {
    priv.set(o, { kind: "unparsed", items: items });
    var px = new Proxy(o, {
      get: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return items[+k]; return Reflect.get(t, k, t); },
      set: function (t, k, v) {
        if (typeof k === "string" && /^\d+$/.test(k)) {
          if (+k > items.length) throw new RangeError("Failed to set an indexed property on 'CSSUnparsedValue': Index out of range");
          items[+k] = v instanceof CSSVariableReferenceValue ? v : String(v);
          return true;
        }
        return Reflect.set(t, k, v, t);
      },
      has: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return +k < items.length; return Reflect.has(t, k); },
    });
    priv.set(px, priv.get(o));
    return px;
  }
  acc(CSSUnparsedValue.prototype, "length", function () { return st(this, CSSUnparsedValue).items.length; });
  def(CSSUnparsedValue.prototype, Symbol.iterator, function () { return st(this, CSSUnparsedValue).items.slice()[Symbol.iterator](); });
  ["entries", "keys", "values", "forEach"].forEach(function (k) {
    def(CSSUnparsedValue.prototype, k, ({ [k]: function () { var a = st(this, CSSUnparsedValue).items.slice(); return a[k].apply(a, arguments); } })[k]);
  });
  function unparsedText(u) {
    return st(u).items.map(function (x) { return typeof x === "string" ? x : varText(x); }).join("");
  }
  def(CSSUnparsedValue.prototype, "toString", function toString() { return unparsedText(this); });
  // Text with var()s as an unparsed value.
  function unparsed(s) {
    var items = [], i = 0, start = 0;
    while (i < s.length) {
      var at = s.slice(i).search(/var\(/i);
      if (at < 0) break;
      at += i;
      // find its closing parenthesis
      var depth = 0, j = at + 3, comma = -1;
      for (; j < s.length; j++) {
        if (s[j] === "(") depth++;
        else if (s[j] === ")") { depth--; if (!depth) break; }
        else if (s[j] === "," && depth === 1 && comma < 0) comma = j;
      }
      if (j >= s.length) break;
      if (at > start) items.push(s.slice(start, at));
      var name = s.slice(at + 4, comma < 0 ? j : comma).trim();
      var fb = comma < 0 ? null : unparsed(s.slice(comma + 1, j));
      var r = Object.create(CSSVariableReferenceValue.prototype);
      priv.set(r, { variable: name, fallback: fb });
      items.push(r);
      i = start = j + 1;
    }
    if (start < s.length) items.push(s.slice(start));
    return unparsedProxy(Object.create(CSSUnparsedValue.prototype), items);
  }

  // -------------------------------------------------------- transforms --
  function CSSTransformComponent() { illegal(); }
  iface("CSSTransformComponent", CSSTransformComponent);
  acc(CSSTransformComponent.prototype, "is2D", function () { return st(this).is2D; }, function (v) { st(this).is2D = !!v; });
  def(CSSTransformComponent.prototype, "toString", function toString() { return compText(this); });
  def(CSSTransformComponent.prototype, "toMatrix", function toMatrix() { return compMatrix(this); });
  function comp(name, fields, build) {
    var C = function () {
      if (!new.target) throw new TypeError("Failed to construct '" + name + "': Please use the 'new' operator");
      priv.set(this, build.apply(null, arguments));
    };
    iface(name, C, CSSTransformComponent);
    fields.forEach(function (f) {
      acc(C.prototype, f, function () { return st(this, C)[f]; }, function (v) { st(this, C)[f] = v; });
    });
    return C;
  }
  var px0 = function () { return unit(0, "px"); };
  var CSSTranslate = comp("CSSTranslate", ["x", "y", "z"], function (x, y, z) { return { t: "translate", x: toNumeric(x), y: toNumeric(y), z: z == null ? px0() : toNumeric(z), is2D: z == null }; });
  var CSSRotate = comp("CSSRotate", ["x", "y", "z", "angle"], function (a, b, c, d) {
    if (arguments.length === 1) return { t: "rotate", x: unit(0, "number"), y: unit(0, "number"), z: unit(1, "number"), angle: toNumeric(a), is2D: true };
    return { t: "rotate", x: toNumeric(a), y: toNumeric(b), z: toNumeric(c), angle: toNumeric(d), is2D: false };
  });
  var CSSScale = comp("CSSScale", ["x", "y", "z"], function (x, y, z) { return { t: "scale", x: toNumeric(x), y: toNumeric(y), z: z == null ? unit(1, "number") : toNumeric(z), is2D: z == null }; });
  var CSSSkew = comp("CSSSkew", ["ax", "ay"], function (ax, ay) { return { t: "skew", ax: toNumeric(ax), ay: toNumeric(ay), is2D: true }; });
  var CSSSkewX = comp("CSSSkewX", ["ax"], function (ax) { return { t: "skewX", ax: toNumeric(ax), is2D: true }; });
  var CSSSkewY = comp("CSSSkewY", ["ay"], function (ay) { return { t: "skewY", ay: toNumeric(ay), is2D: true }; });
  var CSSPerspective = comp("CSSPerspective", ["length"], function (l) { return { t: "perspective", length: typeof l === "string" ? new CSSKeywordValue(l) : toNumeric(l), is2D: false }; });
  var CSSMatrixComponent = comp("CSSMatrixComponent", ["matrix"], function (m) { return { t: "matrix", matrix: m, is2D: m.is2D }; });
  function compText(c) {
    var s = st(c), t = function (v) { return String(v); };
    switch (s.t) {
      case "translate": return s.is2D ? "translate(" + t(s.x) + ", " + t(s.y) + ")" : "translate3d(" + t(s.x) + ", " + t(s.y) + ", " + t(s.z) + ")";
      case "rotate": return s.is2D ? "rotate(" + t(s.angle) + ")" : "rotate3d(" + [s.x, s.y, s.z, s.angle].map(t).join(", ") + ")";
      case "scale": return s.is2D ? "scale(" + t(s.x) + ", " + t(s.y) + ")" : "scale3d(" + [s.x, s.y, s.z].map(t).join(", ") + ")";
      case "skew": return "skew(" + t(s.ax) + ", " + t(s.ay) + ")";
      case "skewX": return "skewX(" + t(s.ax) + ")";
      case "skewY": return "skewY(" + t(s.ay) + ")";
      case "perspective": return "perspective(" + t(s.length) + ")";
      case "matrix": return String(s.matrix);
    }
    return "";
  }
  function pxOf(v) { var p = sumOf(v); if (!p || p.length !== 1) throw new TypeError("Failed to execute 'toMatrix': relative lengths can't be converted"); var r = convert(p[0], "px"); if (r == null) r = convert(p[0], "number"); if (r == null) throw new TypeError("Failed to execute 'toMatrix': relative lengths can't be converted"); return r; }
  function degOf(v) { var p = sumOf(v); var r = p && p.length === 1 ? convert(p[0], "deg") : null; if (r == null) throw new TypeError("Failed to execute 'toMatrix': not an angle"); return r; }
  function compMatrix(c) {
    var s = st(c), M = g.DOMMatrix;
    switch (s.t) {
      case "translate": return s.is2D ? new M().translateSelf(pxOf(s.x), pxOf(s.y)) : new M().translateSelf(pxOf(s.x), pxOf(s.y), pxOf(s.z));
      case "rotate": return s.is2D ? new M().rotateSelf(degOf(s.angle)) : new M().rotateAxisAngleSelf(pxOf(s.x), pxOf(s.y), pxOf(s.z), degOf(s.angle));
      case "scale": return s.is2D ? new M().scaleSelf(pxOf(s.x), pxOf(s.y)) : new M().scaleSelf(pxOf(s.x), pxOf(s.y), pxOf(s.z));
      case "skew": return new M().skewXSelf(degOf(s.ax)).multiplySelf(new M().skewYSelf(degOf(s.ay)));
      case "skewX": return new M().skewXSelf(degOf(s.ax));
      case "skewY": return new M().skewYSelf(degOf(s.ay));
      case "perspective": var m = new M(); var d = s.length instanceof CSSKeywordValue ? 0 : pxOf(s.length); if (d) m.m34 = -1 / d; return m;
      case "matrix": return new M(s.matrix.toString());
    }
  }
  function CSSTransformValue(items) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSTransformValue': Please use the 'new' operator");
    items = Array.from(items || []);
    if (!items.length) throw new TypeError("Failed to construct 'CSSTransformValue': CSSTransformValue must have at least one component");
    return transformProxy(this, items);
  }
  iface("CSSTransformValue", CSSTransformValue, CSSStyleValue);
  function transformProxy(o, items) {
    priv.set(o, { kind: "transform", items: items });
    var px = new Proxy(o, {
      get: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return items[+k]; return Reflect.get(t, k, t); },
      has: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return +k < items.length; return Reflect.has(t, k); },
    });
    priv.set(px, priv.get(o));
    return px;
  }
  acc(CSSTransformValue.prototype, "length", function () { return st(this, CSSTransformValue).items.length; });
  acc(CSSTransformValue.prototype, "is2D", function () { return st(this, CSSTransformValue).items.every(function (c) { return c.is2D; }); });
  def(CSSTransformValue.prototype, Symbol.iterator, function () { return st(this, CSSTransformValue).items.slice()[Symbol.iterator](); });
  ["entries", "keys", "values", "forEach"].forEach(function (k) {
    def(CSSTransformValue.prototype, k, ({ [k]: function () { var a = st(this, CSSTransformValue).items.slice(); return a[k].apply(a, arguments); } })[k]);
  });
  def(CSSTransformValue.prototype, "toMatrix", function toMatrix() {
    var m = new g.DOMMatrix();
    st(this, CSSTransformValue).items.forEach(function (c) { m.multiplySelf(c.toMatrix()); });
    return m;
  });
  def(CSSTransformValue.prototype, "toString", function toString() { return st(this, CSSTransformValue).items.map(String).join(" "); });
  function splitArgs(s) {
    var out = [], depth = 0, start = 0;
    for (var i = 0; i < s.length; i++) {
      if (s[i] === "(") depth++;
      else if (s[i] === ")") depth--;
      else if (s[i] === "," && !depth) { out.push(s.slice(start, i).trim()); start = i + 1; }
    }
    out.push(s.slice(start).trim());
    return out.filter(function (x) { return x !== ""; });
  }
  function parseTransform(s) {
    var re = /\s*([a-zA-Z0-9]+)\(/y, out = [], m;
    s = s.trim();
    var i = 0;
    while (i < s.length) {
      re.lastIndex = i;
      m = re.exec(s);
      if (!m) return null;
      var depth = 1, j = re.lastIndex;
      for (; j < s.length && depth; j++) { if (s[j] === "(") depth++; else if (s[j] === ")") depth--; }
      if (depth) return null;
      var name = m[1].toLowerCase(), a = splitArgs(s.slice(re.lastIndex, j - 1)).map(function (x) { return parseNumeric(x); });
      if (a.some(function (x) { return !x; })) return null;
      var c, z0 = function () { return unit(0, "px"); };
      switch (name) {
        case "translate": c = new CSSTranslate(a[0], a[1] || z0()); break;
        case "translatex": c = new CSSTranslate(a[0], z0()); break;
        case "translatey": c = new CSSTranslate(z0(), a[0]); break;
        case "translatez": c = new CSSTranslate(z0(), z0(), a[0]); break;
        case "translate3d": c = new CSSTranslate(a[0], a[1], a[2]); break;
        case "rotate": case "rotatez": c = new CSSRotate(a[0]); if (name === "rotatez") { c = new CSSRotate(0, 0, 1, a[0]); } break;
        case "rotatex": c = new CSSRotate(1, 0, 0, a[0]); break;
        case "rotatey": c = new CSSRotate(0, 1, 0, a[0]); break;
        case "rotate3d": c = new CSSRotate(a[0], a[1], a[2], a[3]); break;
        case "scale": c = new CSSScale(a[0], a[1] || a[0]); break;
        case "scalex": c = new CSSScale(a[0], 1); break;
        case "scaley": c = new CSSScale(1, a[0]); break;
        case "scalez": c = new CSSScale(1, 1, a[0]); break;
        case "scale3d": c = new CSSScale(a[0], a[1], a[2]); break;
        case "skew": c = new CSSSkew(a[0], a[1] || unit(0, "deg")); break;
        case "skewx": c = new CSSSkewX(a[0]); break;
        case "skewy": c = new CSSSkewY(a[0]); break;
        case "perspective": c = new CSSPerspective(a[0]); break;
        case "matrix": case "matrix3d":
          c = new CSSMatrixComponent(new g.DOMMatrixReadOnly(a.map(function (x) { return st(x).value; })));
          break;
        default: return null;
      }
      out.push(c);
      i = j;
      while (i < s.length && /\s/.test(s[i])) i++;
    }
    return out.length ? transformProxy(Object.create(CSSTransformValue.prototype), out) : null;
  }

  // ------------------------------------------------------- CSS.px() --
  var factories = ["number", "percent"].concat(groups.length, groups.angle, groups.time, ["hz", "khz"], ["dpi", "dpcm", "dppx"], ["fr"]);
  factories.forEach(function (u) {
    var name = { q: "Q", hz: "Hz", khz: "kHz" }[u] || u;
    def(g.CSS, name, ({ [name]: function (v) {
      if (!arguments.length) throw new TypeError("Failed to execute '" + name + "' on 'CSS': 1 argument required, but only 0 present.");
      return unit(Number(v), u);
    } })[name]);
  });

  // ----------------------------------------------- images and positions --
  function CSSImageValue() { illegal(); }
  iface("CSSImageValue", CSSImageValue, CSSStyleValue);
  function CSSPositionValue(x, y) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSPositionValue': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'CSSPositionValue': 2 arguments required, but only " + arguments.length + " present.");
    var what = "Failed to construct 'CSSPositionValue': ";
    priv.set(this, { kind: "position", x: place(x, what, "parameter 1 is", "x"), y: place(y, what, "parameter 2 is", "y") });
  }
  iface("CSSPositionValue", CSSPositionValue, CSSStyleValue);
  function place(v, what, which, axis) {
    if (!(v instanceof CSSNumericValue)) throw new TypeError(what + which + " not of type 'CSSNumericValue'.");
    var t = v.type(), keys = Object.keys(t).filter(function (k) { return k !== "percentHint" && t[k]; });
    if (keys.length !== 1 || t[keys[0]] !== 1 || keys[0] !== "length" && keys[0] !== "percent") throw new TypeError(what + "Must pass length or percentage to " + axis + " in CSSPositionValue");
    return v;
  }
  ["x", "y"].forEach(function (k) {
    acc(CSSPositionValue.prototype, k, function () { return st(this, CSSPositionValue)[k]; }, function (v) {
      st(this, CSSPositionValue)[k] = place(v, "Failed to set the '" + k + "' property on 'CSSPositionValue': ", "The provided value is", k);
    });
  });
  def(CSSStyleValue.prototype, "toString", function toString() {
    var s = st(this);
    for (var i = 0; i < texts.length; i++) if (this instanceof texts[i][0]) return texts[i][1].call(this);
    return s.kind === "position" ? s.x + " " + s.y : s.text != null ? s.text : "";
  });
  // position reads one from a computed or a specified position: two
  // numbers, or a keyword and one in their places.
  function position(s) {
    var w = s.match(/[a-z]+\((?:[^()]|\([^()]*\))*\)|\S+/gi) || [], words = { left: 0, top: 0, center: 50, right: 100, bottom: 100 };
    if (w.length === 4 && /^(left|right)$/i.test(w[0]) && /^(top|bottom)$/i.test(w[2])) {
      w = [w[1], w[3]].map(function (v, i) { return /^(right|bottom)$/i.test(w[2 * i]) ? "calc(100% - " + v + ")" : v; });
    }
    if (w.length === 1) w.push("center");
    if (w.length !== 2) return null;
    if (/^(top|bottom)$/i.test(w[0]) || /^(left|right)$/i.test(w[1])) w.reverse();
    var v = w.map(function (x) { return Object.prototype.hasOwnProperty.call(words, x.toLowerCase()) ? unit(words[x.toLowerCase()], "percent") : parseNumeric(x); });
    return v[0] && v[1] ? make(CSSPositionValue, { kind: "position", x: v[0], y: v[1] }) : null;
  }

  // ------------------------------------------------- parse a property --
  // What kinds of number each property takes as a typed value, as Chrome
  // has them (n a number, l a length, p a percentage, t a time, a an
  // angle, f a flex): fewer than its CSS does.
  var kinds = {};
  (function (by) {
    for (var k in by) by[k].split(" ").forEach(function (p) { kinds[p] = k; });
  })({
    lp: "background-size baseline-shift block-size border-bottom-left-radius border-bottom-right-radius border-end-end-radius border-end-start-radius border-start-end-radius border-start-start-radius border-top-left-radius border-top-right-radius bottom column-gap column-rule-inset-cap-end column-rule-inset-cap-start column-rule-inset-junction-end column-rule-inset-junction-start cx cy flex-basis font-size height inline-size inset-block-end inset-block-start inset-inline-end inset-inline-start left letter-spacing margin-block-end margin-block-start margin-bottom margin-inline-end margin-inline-start margin-left margin-right margin-top max-block-size max-height max-inline-size max-width min-block-size min-height min-inline-size min-width offset-distance padding-block-end padding-block-start padding-bottom padding-inline-end padding-inline-start padding-left padding-right padding-top r right row-gap row-rule-inset-cap-end row-rule-inset-cap-start row-rule-inset-junction-end row-rule-inset-junction-start rx ry scroll-padding-block-end scroll-padding-block-start scroll-padding-bottom scroll-padding-inline-end scroll-padding-inline-start scroll-padding-left scroll-padding-right scroll-padding-top shape-margin stroke-dashoffset stroke-width text-decoration-inset text-decoration-thickness text-indent text-underline-offset top vertical-align width word-spacing x y",
    l: "border-block-end-width border-block-start-width border-bottom-width border-inline-end-width border-inline-start-width border-left-width border-right-width border-top-width column-height column-rule-width column-width contain-intrinsic-block-size contain-intrinsic-inline-size outline-offset outline-width perspective row-rule-width scroll-margin-block-end scroll-margin-block-start scroll-margin-bottom scroll-margin-inline-end scroll-margin-inline-start scroll-margin-left scroll-margin-right scroll-margin-top",
    n: "animation-iteration-count column-count flex-grow flex-line-count flex-shrink font-size-adjust font-weight math-depth order orphans reading-order shape-image-threshold stroke-miterlimit widows z-index",
    np: "border-image-slice fill-opacity flood-opacity opacity stop-opacity stroke-opacity",
    t: "animation-delay animation-duration transition-delay transition-duration",
    nl: "border-image-outset tab-size",
    nlp: "border-image-width line-height",
    p: "font-stretch text-size-adjust",
    lpf: "grid-auto-columns grid-auto-rows",
    a: "offset-rotate",
  });
  function kindOf(v) {
    var t = v.type(), ks = Object.keys(t).filter(function (k) { return k !== "percentHint" && t[k]; });
    if (!ks.length) return "n";
    return ks.length === 1 && t[ks[0]] === 1 ? { length: "l", percent: "p", time: "t", angle: "a", flex: "f", resolution: "r" }[ks[0]] : "";
  }
  function kindsOf(prop) { return kinds[prop] || kinds[prop.replace(/^-webkit-/, "")] || ""; }
  function takes(prop, v) { var k = kindOf(v); return !!k && kindsOf(prop).indexOf(k) >= 0; }
  // opaque says s, a name, is no keyword as a typed value of prop: a
  // colour, or a property Chrome gives as text but for the wide keywords.
  // (A rule's widths are lists: computed, always text.)
  var ruled = /^(column|row)-rule-(width|style)$/;
  function opaque(prop, s, computed) {
    if (/^(initial|inherit|unset|revert|revert-layer)$/.test(s)) return false;
    if (prop === "paint-order") return s !== "normal";
    if (prop === "fill" || prop === "stroke") return true;
    if (ruled.test(prop)) return !!computed || /style$/.test(prop);
    return /color$/.test(prop) && s !== "currentcolor" && g.CSS.supports("color", s);
  }
  function valueFor(prop, s, computed) {
    s = String(s).trim();
    if (/^--/.test(prop)) {
      var syn = computed ? computed.getPropertyValue("\u0000syntax" + prop) : "";
      if (!syn || syn.trim() === "*") return unparsed(s);
      return parseNumeric(s) || (/transform/.test(syn) && parseTransform(s)) || (/^-?[a-zA-Z][\w-]*$/.test(s) ? make(CSSKeywordValue, { kind: "kw", value: s }) : make(CSSStyleValue, { text: s, prop: prop }));
    }
    if (/var\(/i.test(s)) return unparsed(s);
    if (prop === "transform" && s !== "none") {
      var t = parseTransform(s);
      if (t) return t;
    }
    if (prop === "object-position") {
      var at = position(s);
      if (at) return at;
    }
    if (/^(background-image|mask-image|-webkit-mask-image|list-style-image|border-image-source)$/.test(prop) && /^url\((?:"(?:[^"\\]|\\.)*"|[^"')]*|'(?:[^'\\]|\\.)*')\)$/i.test(s)) {
      return make(CSSImageValue, { text: s, prop: prop });
    }
    if (/^-?[a-zA-Z][\w-]*$/.test(s) && !opaque(prop, s.toLowerCase(), computed)) return make(CSSKeywordValue, { kind: "kw", value: s });
    if (kindsOf(prop) && !(computed && ruled.test(prop))) {
      var n = parseNumeric(s);
      if (n && takes(prop, n)) return n;
    }
    return make(CSSStyleValue, { text: s, prop: prop });
  }
  function known(prop) {
    if (/^--/.test(prop)) return true;
    return g.CSS.supports(prop, "initial");
  }
  def(CSSStyleValue, "parse", function parse(prop, text) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'parse' on 'CSSStyleValue': 2 arguments required, but only " + arguments.length + " present.");
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'parse' on 'CSSStyleValue': Invalid property name");
    text = String(text);
    if (!/^--/.test(prop) && !/var\(/i.test(text) && !g.CSS.supports(prop, text)) throw new TypeError("Failed to execute 'parse' on 'CSSStyleValue': The value provided ('" + text + "') could not be parsed as a '" + prop + "'.");
    return valueFor(prop, text);
  });
  def(CSSStyleValue, "parseAll", function parseAll(prop, text) { return [CSSStyleValue.parse(prop, text)]; });

  // -------------------------------------------------- property maps --
  function StylePropertyMapReadOnly() { illegal(); }
  iface("StylePropertyMapReadOnly", StylePropertyMapReadOnly);
  function StylePropertyMap() { illegal(); }
  iface("StylePropertyMap", StylePropertyMap, StylePropertyMapReadOnly);
  function names(m) {
    var s = st(m), d = s.decl(), out = [];
    for (var i = 0; i < d.length; i++) out.push(d[i]);
    if (s.computed) out.sort(function (a, b) { var x = /^--/.test(a), y = /^--/.test(b); return x !== y ? (x ? 1 : -1) : a < b ? -1 : a > b ? 1 : 0; });
    return out;
  }
  function getOne(m, prop) {
    var s = st(m), d = s.decl();
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'get' on 'StylePropertyMapReadOnly': Invalid propertyName: " + prop);
    var v = d.getPropertyValue(prop);
    if (v === "") return s.computed && !/^--/.test(prop) ? make(CSSStyleValue, { text: "" }) : undefined;
    return valueFor(prop, v, s.computed && d);
  }
  def(StylePropertyMapReadOnly.prototype, "get", function get(prop) { return getOne(this, prop); });
  def(StylePropertyMapReadOnly.prototype, "getAll", function getAll(prop) { var v = getOne(this, prop); return v === undefined ? [] : [v]; });
  def(StylePropertyMapReadOnly.prototype, "has", function has(prop) { return getOne(this, prop) !== undefined; });
  acc(StylePropertyMapReadOnly.prototype, "size", function () { return names(this).length; });
  function entries(m) { return names(m).map(function (n) { return [n, [getOne(m, n)]]; }); }
  def(StylePropertyMapReadOnly.prototype, "entries", function entries_() { return entries(this)[Symbol.iterator](); });
  def(StylePropertyMapReadOnly.prototype, "keys", function keys() { return names(this)[Symbol.iterator](); });
  def(StylePropertyMapReadOnly.prototype, "values", function values() { return entries(this).map(function (e) { return e[1]; })[Symbol.iterator](); });
  def(StylePropertyMapReadOnly.prototype, "forEach", function forEach(f, that) { var self = this; entries(this).forEach(function (e) { f.call(that, e[1], e[0], self); }); });
  def(StylePropertyMapReadOnly.prototype, Symbol.iterator, StylePropertyMapReadOnly.prototype.entries);
  function textOf(prop, v, what) {
    if (v instanceof CSSStyleValue) return String(v);
    if (typeof v === "string") return v;
    if (typeof v === "number") return String(v);
    throw new TypeError("Failed to execute '" + what + "' on 'StylePropertyMap': Invalid type for property");
  }
  def(StylePropertyMap.prototype, "set", function set(prop) {
    var s = st(this, StylePropertyMap);
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'set' on 'StylePropertyMap': Invalid propertyName: " + prop);
    var vals = Array.prototype.slice.call(arguments, 1).map(function (v) {
      var t = textOf(prop, v, "set");
      if (/^--/.test(prop) || !(v instanceof CSSNumericValue)) return t;
      if (!takes(prop, v)) throw new TypeError("Failed to execute 'set' on 'StylePropertyMap': Invalid type for property");
      // (out of the property's range, it's a calculation: clamped when used)
      return v instanceof CSSUnitValue && !g.CSS.supports(prop, t) ? "calc(" + t + ")" : t;
    });
    var text = vals.join(", ");
    if (!/^--/.test(prop) && !/var\(/i.test(text) && !g.CSS.supports(prop, text)) throw new TypeError("Failed to execute 'set' on 'StylePropertyMap': Invalid type for property");
    s.decl().setProperty(prop, text);
  });
  // The properties whose values are comma-separated lists.
  var listValued = /^(background-(image|position|position-x|position-y|size|repeat|attachment|origin|clip)|transition(-(property|duration|timing-function|delay|behavior))?|animation(-(name|duration|timing-function|delay|iteration-count|direction|fill-mode|play-state|composition|timeline|range-start|range-end))?|mask-(image|position|size|repeat|origin|clip|composite|mode)|will-change|box-shadow|text-shadow|font-family|scroll-timeline-(name|axis)|view-timeline-(name|axis|inset)|timeline-scope|anchor-name|position-try-fallbacks)$/;
  def(StylePropertyMap.prototype, "append", function append(prop) {
    var s = st(this, StylePropertyMap), d = s.decl();
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'append' on 'StylePropertyMap': Invalid propertyName: " + prop);
    if (!listValued.test(prop)) throw new TypeError("Failed to execute 'append' on 'StylePropertyMap': Property does not support multiple values");
    var vals = Array.prototype.slice.call(arguments, 1).map(function (v) { return textOf(prop, v, "append"); });
    var old = d.getPropertyValue(prop);
    var text = (old ? old + ", " : "") + vals.join(", ");
    if (!g.CSS.supports(prop, text)) throw new TypeError("Failed to execute 'append' on 'StylePropertyMap': Invalid type for property");
    d.setProperty(prop, text);
  });
  def(StylePropertyMap.prototype, "delete", function delete_(prop) {
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'delete' on 'StylePropertyMap': Invalid propertyName: " + prop);
    st(this, StylePropertyMap).decl().removeProperty(prop);
  });
  def(StylePropertyMap.prototype, "clear", function clear() { st(this, StylePropertyMap).decl().cssText = ""; });

  var attrMaps = new WeakMap();
  // (each interface with a style has it, its own)
  ["HTMLElement", "SVGElement", "MathMLElement"].forEach(function (n) { if (g[n]) acc(g[n].prototype, "attributeStyleMap", function () {
    var el = this, m = attrMaps.get(el);
    if (!m) {
      m = make(StylePropertyMap, { decl: function () { return el.style; } });
      attrMaps.set(el, m);
    }
    return m;
  }); });
  def(g.Element.prototype, "computedStyleMap", function computedStyleMap() {
    var el = this;
    return make(StylePropertyMapReadOnly, { decl: function () { return g.getComputedStyle(el, null, "\u0000typed"); }, computed: true });
  });
  if (g.CSSStyleRule) {
    var ruleMaps = new WeakMap();
    acc(g.CSSStyleRule.prototype, "styleMap", function () {
      var r = this, m = ruleMaps.get(r);
      if (!m) {
        m = make(StylePropertyMap, { decl: function () { return r.style; } });
        ruleMaps.set(r, m);
      }
      return m;
    });
  }
  // (the kinds' own texts, told by CSSStyleValue's one toString)
  [CSSKeywordValue, CSSNumericValue, CSSTransformValue, CSSUnparsedValue].forEach(function (C) {
    texts.push([C, C.prototype.toString]);
    delete C.prototype.toString;
  });
})(globalThis);
