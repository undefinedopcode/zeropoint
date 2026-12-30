// CSS Typed OM, as Chrome has it: CSSStyleValue and its kinds (numeric
// values and their math, keywords, unparsed values with var(),
// transforms), the CSS.px() family, and element.attributeStyleMap and
// computedStyleMap() over the element's style and its computed style.
// Plain script over the string OM: values are parsed from, and written
// as, CSS text.
(function (g) {
  "use strict";
  var CSS = g.CSS; // (gone, in a worker, once its own scope is made)
  if (!CSS) return;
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
  function syntaxError(msg) { return new g.DOMException(msg, "SyntaxError"); }
  function needArgs(args, n, where) {
    if (args.length < n) throw new TypeError(where + n + " argument" + (n > 1 ? "s" : "") + " required, but only " + args.length + " present.");
  }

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
    return String(+n.toPrecision(6)).replace(/(e[-+])(\d)$/, "$10$2");
  }
  function typeOf(u) {
    var t = {};
    var k = groupOf[u];
    if (k) t[k] = 1;
    return t;
  }
  // A type is its base types' powers, and percentHint: the base type its
  // percentages are of. typeAdd is the type of a sum, typeMul of a
  // product (null: they don't go together).
  var bases = ["length", "angle", "time", "frequency", "resolution", "flex", "percent"];
  function hinted(t, h) {
    var o = Object.assign({}, t);
    if (h) { o[h] = (o[h] || 0) + (o.percent || 0); delete o.percent; o.percentHint = h; }
    return o;
  }
  function hints(a, b) {
    if (a.percentHint && b.percentHint && a.percentHint !== b.percentHint) return null;
    var h = a.percentHint || b.percentHint;
    return [hinted(a, h), hinted(b, h)];
  }
  function typeAdd(a, b) {
    var p = hints(a, b);
    if (!p) return null;
    if (typeEq(p[0], p[1])) return p[0];
    if (!p[0].percent && !p[1].percent) return null;
    for (var i = 0; i < 6; i++) {
      if (!p[0][bases[i]] && !p[1][bases[i]]) continue;
      var x = hinted(p[0], bases[i]);
      if (typeEq(x, hinted(p[1], bases[i]))) return x;
    }
    return null;
  }
  function typeMul(a, b) {
    var p = hints(a, b);
    if (!p) return null;
    bases.forEach(function (k) { if (p[1][k]) p[0][k] = (p[0][k] || 0) + p[1][k]; });
    return p[0];
  }
  function typeEq(a, b) { return bases.every(function (k) { return (a[k] || 0) === (b[k] || 0); }); }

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
  // listed gives a list its iteration, which is Array's.
  function listed(C) {
    ["entries", "keys", "values", "forEach"].forEach(function (k) { def(C.prototype, k, Array.prototype[k]); });
    Object.defineProperty(C.prototype, Symbol.iterator, { value: Array.prototype.values, writable: true, configurable: true, enumerable: false });
  }
  listed(CSSNumericArray);
  function numericArray(items) {
    var a = make(CSSNumericArray, { items: items });
    var px = new Proxy(a, {
      get: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return items[+k]; return Reflect.get(t, k, t); },
      has: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return +k < items.length; return Reflect.has(t, k); },
    });
    priv.set(px, priv.get(a));
    return px;
  }
  // toNumeric is a CSSNumberish: a CSSNumericValue, or a number.
  function toNumeric(x, where) {
    return x instanceof CSSNumericValue ? x : unit(finite(x, where), "number");
  }
  function finite(x, where) {
    var n = Number(x);
    if (!isFinite(n)) throw new TypeError(where + "The provided double value is non-finite.");
    return n;
  }
  function mathCtor(name, op, multi) {
    var where = "Failed to construct '" + name + "': ";
    var C = function () {
      if (!new.target) throw new TypeError(where + "Please use the 'new' operator");
      if (!multi) needArgs(arguments, 1, where);
      var args = Array.prototype.map.call(arguments, function (x) { return toNumeric(x, where); });
      if (!args.length) throw syntaxError(where + "Arguments can't be empty");
      if (!multi) args.length = 1;
      typed(args, op, where);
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
    var where = "Failed to construct 'CSSMathClamp': ";
    needArgs(arguments, 3, where);
    var items = [lower, value, upper].map(function (x) { return toNumeric(x, where); });
    typed(items, "clamp", where);
    priv.set(this, { kind: "math", op: "clamp", items: items });
  }
  iface("CSSMathClamp", CSSMathClamp, CSSMathValue);
  ["lower", "value", "upper"].forEach(function (k, i) { acc(CSSMathClamp.prototype, k, function () { return st(this, CSSMathClamp).items[i]; }); });
  var ctorOf = { sum: CSSMathSum, product: CSSMathProduct, min: CSSMathMin, max: CSSMathMax, negate: CSSMathNegate, invert: CSSMathInvert, clamp: CSSMathClamp };
  function math(op, items) { return make(ctorOf[op], op === "negate" || op === "invert" ? { kind: "math", op: op, item: items[0] } : { kind: "math", op: op, items: items }); }

  // typed is the type of op over xs; where: throw if there's none.
  function typed(xs, op, where) {
    var t = typeOfV(xs[0]), f = op === "product" || op === "mul" || op === "div" ? typeMul : typeAdd;
    for (var i = 1; t && i < xs.length; i++) t = f(t, op === "div" ? inverse(typeOfV(xs[i])) : typeOfV(xs[i]));
    if (!t && where) throw new TypeError(where + "Incompatible types");
    return t;
  }
  function inverse(t) {
    var o = Object.assign({}, t);
    bases.forEach(function (k) { if (o[k]) o[k] = -o[k]; });
    return o;
  }
  function typeOfV(v) {
    var s = st(v);
    if (s.kind === "unit") return typeOf(s.unit);
    if (s.type) return s.type;
    var t = s.op === "negate" ? typeOfV(s.item) : s.op === "invert" ? inverse(typeOfV(s.item)) : typed(s.items, s.op);
    return s.type = t || {};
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
      case "negate": inner = "-" + text(s.item, true); break;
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
      xs.slice(1).forEach(function (x) { var s = st(x); if (s.kind === "unit" && s.unit === "number" && s.value === 0) throw new RangeError("Failed to execute 'div' on 'CSSNumericValue': Can't divide-by-zero"); });
      return ops.mul([xs[0]].concat(xs.slice(1).map(invert)));
    },
    min: function (xs) { xs = opened(xs, "min"); var u = sameUnit(xs); return u ? unit(Math.min.apply(null, xs.map(function (x) { return st(x).value; })), u) : math("min", xs); },
    max: function (xs) { xs = opened(xs, "max"); var u = sameUnit(xs); return u ? unit(Math.max.apply(null, xs.map(function (x) { return st(x).value; })), u) : math("max", xs); },
  };
  // opened is xs with the first, if it's of the same operation, as what
  // it's made of.
  function opened(xs, op) { var s = st(xs[0]); return s.op === op ? s.items.concat(xs.slice(1)) : xs; }
  function negate(x) { var s = st(x); if (s.kind === "unit") return unit(-s.value, s.unit); if (s.op === "negate") return s.item; return math("negate", [x]); }
  function invert(x) { var s = st(x); if (s.kind === "unit" && s.unit === "number") return unit(1 / s.value, "number"); if (s.op === "invert") return s.item; return math("invert", [x]); }
  Object.keys(ops).forEach(function (k) {
    def(CSSNumericValue.prototype, k, ({ [k]: function () {
      var where = "Failed to execute '" + k + "' on 'CSSNumericValue': ";
      st(this, CSSNumericValue);
      var xs = [this].concat(Array.prototype.map.call(arguments, function (x) { return toNumeric(x, where); }));
      typed(xs, k, where);
      return ops[k](xs);
    } })[k]);
  });
  def(CSSNumericValue.prototype, "equals", function equals() {
    var me = this;
    return Array.prototype.every.call(arguments, function (x) { return eq(me, toNumeric(x, "Failed to execute 'equals' on 'CSSNumericValue': ")); });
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
  // terms are what v is the sum of, as CSS Typed OM's "sum value" has it:
  // each a number and its units' powers, in canonical units (null: none).
  function terms(v) {
    var s = st(v), out, parts;
    if (s.kind === "unit") {
      var u = {}, n = s.value, c = s.unit;
      if (c in factor) { n *= factor[c]; c = canon[groupOf[c]]; }
      if (c !== "number") u[c] = 1;
      return [{ n: n, u: u }];
    }
    var same = function (a, b) { var x = Object.keys(a); return x.length === Object.keys(b).length && x.every(function (k) { return a[k] === b[k]; }); };
    if (s.item) {
      out = terms(s.item);
      if (!out || s.op === "negate") return out && out.map(function (t) { return { n: -t.n, u: t.u }; });
      if (out.length !== 1) return null;
      return [{ n: 1 / out[0].n, u: inverseUnits(out[0].u) }];
    }
    parts = s.items.map(terms);
    if (parts.some(function (p) { return !p; })) return null;
    if (s.op === "sum") {
      out = [];
      parts.forEach(function (p) {
        p.forEach(function (t) {
          var at = out.find(function (o) { return same(o.u, t.u); });
          if (at) at.n += t.n; else out.push({ n: t.n, u: t.u });
        });
      });
      return out;
    }
    if (s.op === "product") {
      return parts.reduce(function (all, p) {
        var next = [];
        all.forEach(function (a) {
          p.forEach(function (b) {
            var u = Object.assign({}, a.u);
            for (var k in b.u) if (!(u[k] = (u[k] || 0) + b.u[k])) delete u[k];
            next.push({ n: a.n * b.n, u: u });
          });
        });
        return next;
      }, [{ n: 1, u: {} }]);
    }
    if (parts.some(function (p) { return p.length !== 1 || !same(p[0].u, parts[0][0].u); })) return null;
    var ns = parts.map(function (p) { return p[0].n; });
    return [{ n: s.op === "clamp" ? Math.max(ns[0], Math.min(ns[1], ns[2])) : Math[s.op].apply(null, ns), u: parts[0][0].u }];
  }
  var canon = { length: "px", angle: "deg", time: "ms", frequency: "hz", resolution: "dppx" };
  function inverseUnits(u) { var o = {}; for (var k in u) o[k] = -u[k]; return o; }
  // termIn is a term as a unit value: in unit u, or (none given) its own.
  function termIn(t, u) {
    var ks = Object.keys(t.u);
    if (ks.length > 1 || ks.length && t.u[ks[0]] !== 1) return null;
    var v = unit(t.n, ks[0] || "number");
    if (!u) return v;
    var n = convert(v, u);
    return n == null ? null : unit(n, u);
  }
  function unitFor(u, where) {
    u = String(u).toLowerCase();
    if (u === "%") u = "percent";
    if (!(u in groupOf)) throw syntaxError(where + "Invalid unit for conversion");
    return u;
  }
  def(CSSNumericValue.prototype, "to", function to(to) {
    var where = "Failed to execute 'to' on 'CSSNumericValue': ";
    st(this, CSSNumericValue);
    needArgs(arguments, 1, where);
    var u = unitFor(to, where), ts = terms(this), v = ts && ts.length === 1 && termIn(ts[0], u);
    if (!v) throw new TypeError(where + "Cannot convert to " + to);
    return v;
  });
  def(CSSNumericValue.prototype, "toSum", function toSum() {
    var where = "Failed to execute 'toSum' on 'CSSNumericValue': ";
    st(this, CSSNumericValue);
    var units = Array.prototype.map.call(arguments, function (u) { return unitFor(u, where); });
    var sum = function (items) { return make(CSSMathSum, { kind: "math", op: "sum", items: items }); };
    if (units.length) typed(units.map(function (u) { return unit(0, u); }), "sum", where);
    var parts = terms(this);
    parts = parts && parts.map(function (t) { return termIn(t); });
    if (!parts || parts.some(function (p) { return !p; })) throw new TypeError(where + "Invalid value for conversion");
    if (!units.length) {
      return sum(parts.sort(function (a, b) { var x = st(a).unit, y = st(b).unit; return x < y ? -1 : x > y ? 1 : 0; }));
    }
    var out = units.map(function (u) {
      var n = 0;
      parts = parts.filter(function (p) { var v = convert(p, u); if (v != null) n += v; return v == null; });
      return unit(n, u);
    });
    if (parts.length) throw new TypeError(where + "There were leftover terms that were not converted");
    return sum(out);
  });
  def(CSSNumericValue.prototype, "type", function type() {
    var t = typeOfV(st(this, CSSNumericValue) && this), out = {};
    bases.forEach(function (k) { if (t[k]) out[k] = t[k]; });
    if (t.percentHint) out.percentHint = t.percentHint;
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
    function sound(op, items) { if (!typed(items, op)) throw 0; return math(op, items); }
    function sum() {
      var items = [product()];
      while (peek() && (peek().p === "+" || peek().p === "-")) {
        var op = ts[i++].p, x = product();
        items.push(op === "-" ? math("negate", [x]) : x);
      }
      return items.length === 1 ? items[0] : sound("sum", items);
    }
    function product() {
      var items = [value()];
      while (peek() && (peek().p === "*" || peek().p === "/")) {
        var op = ts[i++].p, x = value();
        items.push(op === "/" ? invert(x) : x);
      }
      return items.length === 1 ? items[0] : sound("product", items);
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
      if (t.f === "min" || t.f === "max") return sound(t.f, args());
      if (t.f === "clamp") { var c = args(); if (c.length !== 3) throw 0; return sound("clamp", c); }
      throw 0;
    }
    try {
      var calc = ts[0].f === "calc";
      var v = value();
      if (i !== ts.length) return null;
      if (calc) {
        // calc()'s sum is simplified: like units added up.
        var parts = sumOf(v), was = st(v).op === "sum" ? st(v).items : [];
        // (what's taken away once stays so)
        parts = parts && parts.map(function (p) {
          var of = was.filter(function (x) { var q = st(x).item || x; return convert(q, st(p).unit) != null; });
          return of.length === 1 && st(of[0]).op === "negate" ? math("negate", [unit(-st(p).value, st(p).unit)]) : p;
        });
        if (parts) return make(CSSMathSum, { kind: "math", op: "sum", items: parts });
        if (st(v).kind === "unit") return make(CSSMathSum, { kind: "math", op: "sum", items: [v] });
      }
      return v;
    } catch (e) { return null; }
  }
  def(CSSNumericValue, "parse", function parse(s) {
    var v = parseNumeric(s);
    if (!v) throw syntaxError("Failed to execute 'parse' on 'CSSNumericValue': Invalid math expression");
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
  def(CSSKeywordValue.prototype, "toString", function toString() { return CSS.escape(st(this, CSSKeywordValue).value); });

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
  listed(CSSUnparsedValue);
  function unparsedText(u) {
    // (a comment between two parts that would be read as one)
    return st(u).items.reduce(function (all, x) {
      var t = typeof x === "string" ? x : varText(x);
      if (!t || !all) return all + t;
      var bare = /\s$|[)\]},;:"']$/.test(all) || /^[\s,;:)\]}"']/.test(t);
      return all + (bare ? "" : "/**/") + t;
    }, "");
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
      // (a comment that only keeps two parts from being read as one isn't said)
      var before = s.slice(start, at).replace(start ? /^\/\*\*\/|\/\*\*\/$/g : /\/\*\*\/$/, "");
      if (before) items.push(before);
      var name = s.slice(at + 4, comma < 0 ? j : comma).trim();
      var fb = comma < 0 ? null : unparsed(s.slice(comma + 1, j));
      var r = Object.create(CSSVariableReferenceValue.prototype);
      priv.set(r, { variable: name, fallback: fb });
      items.push(r);
      i = start = j + 1;
    }
    var rest = s.slice(start).replace(start ? /^\/\*\*\// : /^$/, "");
    if (rest) items.push(rest);
    return unparsedProxy(Object.create(CSSUnparsedValue.prototype), items);
  }

  // -------------------------------------------------------- transforms --
  function CSSTransformComponent() { illegal(); }
  iface("CSSTransformComponent", CSSTransformComponent);
  acc(CSSTransformComponent.prototype, "is2D", function () { return st(this).is2D; }, function (v) { var s = st(this, CSSTransformComponent); if (!s.fixed) s.is2D = !!v; });
  def(CSSTransformComponent.prototype, "toString", function toString() { return compText(this); });
  def(CSSTransformComponent.prototype, "toMatrix", function toMatrix() { return compMatrix(this); });
  // comp makes a kind of component: checks are its fields' (each takes a
  // value and what to say before the error), build its parts from the
  // constructor's arguments.
  function comp(name, least, checks, build) {
    var where = "Failed to construct '" + name + "': ";
    var C = function () {
      if (!new.target) throw new TypeError(where + "Please use the 'new' operator");
      needArgs(arguments, least, where);
      priv.set(this, build.apply(null, [where].concat(Array.prototype.slice.call(arguments))));
    };
    iface(name, C, CSSTransformComponent);
    Object.keys(checks).forEach(function (f) {
      acc(C.prototype, f, function () { return st(this, C)[f]; }, function (v) { st(this, C)[f] = checks[f](v, "Failed to set the '" + f + "' property on '" + name + "': "); });
    });
    return C;
  }
  // is says whether v is of a kind of number: "" a plain one.
  function is(v, kind) {
    var t = typeOfV(v), o = {};
    if (kind === "length-percentage") return is(v, "percent") || typeEq(t, { length: 1 });
    if (kind) o[kind] = 1;
    return typeEq(t, o) && !t.percentHint;
  }
  function numeric(v, i, where) {
    if (!(v instanceof CSSNumericValue)) throw new TypeError(where + (i ? "parameter " + i + " is not of type 'CSSNumericValue'." : "Failed to convert value to 'CSSNumericValue'."));
    return v;
  }
  function need(v, kind, msg) { if (!is(v, kind)) throw new TypeError(msg); return v; }
  function field(kind, msg) { return function (v, where) { return need(numeric(v, 0, where), kind, where + msg); }; }
  function plain(v, where) { return need(toNumeric(v, where), "", where + "Must specify a number unit"); }
  function plains(vs, where) { return vs.map(function (v) { return need(toNumeric(v, where), "", where + "Must specify an number unit"); }); }
  var CSSTranslate = comp("CSSTranslate", 2, {
    x: field("length-percentage", "Must pass length or percentage to X of CSSTranslate"),
    y: field("length-percentage", "Must pass length or percentage to Y of CSSTranslate"),
    z: field("length", "Must pass length to Z of CSSTranslate"),
  }, function (where, x, y, z) {
    var flat = z === undefined, msg = where + "Must pass length or percentage to " + (flat ? "X and Y" : "X, Y and Z") + " of CSSTranslate";
    numeric(x, 1, where); numeric(y, 2, where);
    if (!flat) numeric(z, 3, where);
    need(x, "length-percentage", msg); need(y, "length-percentage", msg);
    return { t: "translate", x: x, y: y, z: flat ? unit(0, "px") : need(z, "length", msg), is2D: flat };
  });
  var angled = "Must pass an angle to CSSRotate";
  var CSSRotate = comp("CSSRotate", 1, { x: plain, y: plain, z: plain, angle: field("angle", angled) }, function (where, a, b, c, d) {
    var n = arguments.length - 1;
    if (n === 1) return { t: "rotate", x: unit(0, "number"), y: unit(0, "number"), z: unit(1, "number"), angle: need(numeric(a, 1, where), "angle", where + angled), is2D: true };
    if (n < 4) throw new TypeError(where + "Overload resolution failed.");
    numeric(d, 4, where);
    var p = plains([a, b, c], where);
    return { t: "rotate", x: p[0], y: p[1], z: p[2], angle: need(d, "angle", where + angled), is2D: false };
  });
  var CSSScale = comp("CSSScale", 2, { x: plain, y: plain, z: plain }, function (where, x, y, z) {
    var p = plains(z === undefined ? [x, y] : [x, y, z], where);
    return { t: "scale", x: p[0], y: p[1], z: p[2] || unit(1, "number"), is2D: z === undefined };
  });
  function skewKind(name, t, fields) {
    var checks = {};
    fields.forEach(function (f) { checks[f] = field("angle", "Must specify an angle unit"); });
    return comp(name, fields.length, checks, function (where) {
      var args = arguments, o = { t: t, is2D: true, fixed: true };
      fields.forEach(function (f, i) { numeric(args[i + 1], i + 1, where); });
      fields.forEach(function (f, i) { o[f] = need(args[i + 1], "angle", where + name + " does not support non-angles"); });
      return o;
    });
  }
  var CSSSkew = skewKind("CSSSkew", "skew", ["ax", "ay"]), CSSSkewX = skewKind("CSSSkewX", "skewX", ["ax"]), CSSSkewY = skewKind("CSSSkewY", "skewY", ["ay"]);
  function distance(v, where) {
    if (v instanceof CSSNumericValue ? is(v, "length") : v instanceof CSSKeywordValue && st(v).value.toLowerCase() === "none") return v;
    if (!(v instanceof CSSStyleValue) && String(v).toLowerCase() === "none") return new CSSKeywordValue(String(v));
    throw new TypeError(where + "Must pass length or none to CSSPerspective");
  }
  var CSSPerspective = comp("CSSPerspective", 1, { length: distance }, function (where, l) { return { t: "perspective", length: distance(l, where), is2D: false, fixed: true }; });
  var CSSMatrixComponent = comp("CSSMatrixComponent", 1, {
    matrix: function (m, where) {
      if (!(m instanceof g.DOMMatrix)) throw new TypeError(where + "Failed to convert value to 'DOMMatrix'.");
      return m;
    },
  }, function (where, m, o) {
    if (!(m instanceof g.DOMMatrixReadOnly)) throw new TypeError(where + "parameter 1 is not of type 'DOMMatrixReadOnly'.");
    return { t: "matrix", matrix: g.DOMMatrix.fromMatrix(m), is2D: o != null && o.is2D !== undefined ? !!o.is2D : m.is2D };
  });
  function compText(c) {
    var s = st(c), t = function (v) { return String(v); };
    switch (s.t) {
      case "translate": return s.is2D ? "translate(" + t(s.x) + ", " + t(s.y) + ")" : "translate3d(" + t(s.x) + ", " + t(s.y) + ", " + t(s.z) + ")";
      case "rotate": return s.is2D ? "rotate(" + t(s.angle) + ")" : "rotate3d(" + [s.x, s.y, s.z, s.angle].map(t).join(", ") + ")";
      case "scale": return s.is2D ? "scale(" + t(s.x) + ", " + t(s.y) + ")" : "scale3d(" + [s.x, s.y, s.z].map(t).join(", ") + ")";
      case "skew": return "skew(" + t(s.ax) + (st(s.ay).value === 0 ? "" : ", " + t(s.ay)) + ")";
      case "skewX": return "skewX(" + t(s.ax) + ")";
      case "skewY": return "skewY(" + t(s.ay) + ")";
      case "perspective": return "perspective(" + (st(s.length).value < 0 ? "calc(" + t(s.length) + ")" : t(s.length)) + ")";
      case "matrix":
        var m = s.matrix;
        return s.is2D ? "matrix(" + [m.a, m.b, m.c, m.d, m.e, m.f].map(num).join(", ") + ")" : "matrix3d(" + Array.from(m.toFloat64Array(), num).join(", ") + ")";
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
      case "skew":
        var k = new M(), rad = Math.PI / 180;
        k.m12 = Math.tan(degOf(s.ay) * rad); k.m21 = Math.tan(degOf(s.ax) * rad);
        return k;
      case "skewX": return new M().skewXSelf(degOf(s.ax));
      case "skewY": return new M().skewYSelf(degOf(s.ay));
      case "perspective": var m = new M(); if (!(s.length instanceof CSSKeywordValue)) m.m34 = -1 / Math.max(1, pxOf(s.length)); return m;
      case "matrix": return s.is2D ? new M([s.matrix.a, s.matrix.b, s.matrix.c, s.matrix.d, s.matrix.e, s.matrix.f]) : M.fromMatrix(s.matrix);
    }
  }
  function CSSTransformValue(items) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSTransformValue': Please use the 'new' operator");
    needArgs(arguments, 1, "Failed to construct 'CSSTransformValue': ");
    items = Array.from(items);
    if (items.some(function (c) { return !(c instanceof CSSTransformComponent); })) throw new TypeError("Failed to construct 'CSSTransformValue': Failed to convert value to 'CSSTransformComponent'.");
    if (!items.length) throw new TypeError("Failed to construct 'CSSTransformValue': CSSTransformValue must have at least one component");
    return transformProxy(this, items);
  }
  iface("CSSTransformValue", CSSTransformValue, CSSStyleValue);
  function transformProxy(o, items) {
    priv.set(o, { kind: "transform", items: items });
    var px = new Proxy(o, {
      get: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return items[+k]; return Reflect.get(t, k, t); },
      set: function (t, k, v) {
        if (typeof k !== "string" || !/^\d+$/.test(k)) return Reflect.set(t, k, v, t);
        if (!(v instanceof CSSTransformComponent)) throw new TypeError("Failed to set an indexed property [" + k + "] on 'CSSTransformValue': Failed to convert value to 'CSSTransformComponent'.");
        if (+k > items.length) throw new RangeError("Failed to set an indexed property [" + k + "] on 'CSSTransformValue': Index is outside the range of CSSTransformValue.");
        items[+k] = v;
        return true;
      },
      has: function (t, k) { if (typeof k === "string" && /^\d+$/.test(k)) return +k < items.length; return Reflect.has(t, k); },
    });
    priv.set(px, priv.get(o));
    return px;
  }
  acc(CSSTransformValue.prototype, "length", function () { return st(this, CSSTransformValue).items.length; });
  acc(CSSTransformValue.prototype, "is2D", function () { return st(this, CSSTransformValue).items.every(function (c) { return c.is2D; }); });
  listed(CSSTransformValue);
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
      var name = m[1].toLowerCase(), a = splitArgs(s.slice(re.lastIndex, j - 1)).map(function (x) { return name === "perspective" && /^none$/i.test(x) ? new CSSKeywordValue("none") : parseNumeric(x); });
      if (a.some(function (x) { return !x; })) return null;
      // (a bare 0 is a length's or an angle's; a scale may be a percentage)
      var bare = /^(translate|perspective)/.test(name) ? "px" : /^(rotate|skew)/.test(name) ? "deg" : "";
      a = a.map(function (x, i) {
        var xs = st(x);
        if (xs.kind !== "unit") return x;
        if (bare && xs.unit === "number" && xs.value === 0 && !(name === "rotate3d" && i < 3)) return unit(0, bare);
        return /^scale/.test(name) && xs.unit === "percent" ? unit(xs.value / 100, "number") : x;
      });
      var c, z0 = function () { return unit(0, "px"); };
      try {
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
      } catch (e) { return null; }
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
    def(CSS, name, ({ [name]: function (v) {
      if (!arguments.length) throw new TypeError("Failed to execute '" + name + "' on 'CSS': 1 argument required, but only 0 present.");
      return unit(finite(v, "Failed to execute '" + name + "' on 'CSS': "), u);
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
    return v[0] && v[1] && v.every(function (x) { return is(x, "length-percentage"); }) ? make(CSSPositionValue, { kind: "position", x: v[0], y: v[1] }) : null;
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
  // kindOf is the kind of number v is; mixed: lengths with percentages
  // are one too (which can be written, but not set).
  function kindOf(v, mixed) {
    var t = typeOfV(v), ks = bases.filter(function (k) { return t[k]; });
    if (t.percentHint) return !mixed || t.percentHint !== "length" || t.length !== 1 ? "" : "m";
    if (!ks.length) return "n";
    return ks.length === 1 && t[ks[0]] === 1 ? { length: "l", percent: "p", time: "t", angle: "a", flex: "f", resolution: "r" }[ks[0]] : "";
  }
  function kindsOf(prop) { return kinds[prop] || kinds[prop.replace(/^-webkit-/, "")] || ""; }
  function takes(prop, v) { var k = kindOf(v); return !!k && kindsOf(prop).indexOf(k) >= 0; }
  function reads(prop, v) { return takes(prop, v) || kindOf(v, true) === "m" && /l.*p/.test(kindsOf(prop)); }
  // named are the properties whose names Chrome gives as text, whatever
  // they are, and textual those it does computed.
  var named = /^((align|justify)-(items|content|self)|list-style-type|font-family|offset|background-(repeat|position(-[xy])?)|(-webkit-)?mask-(repeat|clip|origin|mode|composite|image|size|position)|text-emphasis-style|text-box-edge|timeline-scope|(view|scroll)-timeline-(name|axis)|animation-range-(start|end)|scrollbar-color|ruby-(position|align)|corner-.*-shape|color-scheme|contain-intrinsic-(width|height|inline-size|block-size)|page-break-(before|after|inside)|image-orientation|(-webkit-)?appearance|zoom|aspect-ratio|font-variant|marker)$/;
  // opaque says s, a name, is no keyword as a typed value of prop: a
  // colour, or a property Chrome gives as text but for the wide keywords.
  // (A rule's widths are lists: computed, always text.)
  var ruled = /^(column|row)-rule-(width|style)$/;
  // The shorthands with a value that could be taken for one of the kinds,
  // and the border images', which are text once computed.
  var short = /^(margin|padding|inset|border|outline|overflow|gap|flex|grid|columns|font|all|background|mask|list-style|text-decoration|text-emphasis|transition|animation|place-(items|content|self)|(margin|padding|inset|border|scroll-margin|scroll-padding)-(block|inline)|border-(width|style|color|top|right|bottom|left|radius|image|spacing)|border-(block|inline)(-(start|end|width|style|color))?|scroll-(margin|padding)|grid-(area|row|column|template|gap)|border-image-repeat|overscroll-behavior|contain-intrinsic-size|flex-flow)$/;
  var imaged = /^(-webkit-)?border-image-(width|outset|slice|repeat)$/;
  var wide = /^(initial|inherit|unset|revert|revert-layer|revert-rule)$/i;
  function opaque(prop, s, computed) {
    if (wide.test(s)) return false;
    if (short.test(prop) || computed && imaged.test(prop) || prop === "speak") return true;
    if (named.test(prop) || computed && prop === "scroll-snap-align") return true;
    if (prop === "will-change") return s !== "auto";
    if (prop === "transition-property") return !computed && s !== "none";
    if (prop === "paint-order") return s !== "normal";
    if (prop === "fill" || prop === "stroke") return true;
    if (ruled.test(prop)) return true;
    return /color$/.test(prop) && s !== "currentcolor" && CSS.supports("color", s);
  }
  // refused says prop can't be set to a keyword object saying s: what's
  // only ever text has to be given as text.
  function refused(prop, s) {
    if (wide.test(s) || ruled.test(prop) || prop === "border-image-repeat" || prop === "paint-order") return false;
    return opaque(prop, s) || prop === "position-anchor" && /^--/.test(s) || prop === "position-area" && s !== "none";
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
    if (prop === "position-anchor" && /^--/.test(s)) return make(CSSKeywordValue, { kind: "kw", value: s });
    if (prop === "background-size" && /^[^,]+ auto$/.test(s) && parseNumeric(s.slice(0, -5))) s = s.slice(0, -5);
    if (/^(object|perspective-origin)/.test(prop) && prop !== "object-fit" && !wide.test(s)) {
      var at = position(s);
      if (at) return at;
    }
    if (/^(shape-outside|background-image|mask-image|-webkit-mask-image|list-style-image|border-image-source)$/.test(prop) && /^url\((?:"(?:[^"\\]|\\.)*"|[^"')]*|'(?:[^'\\]|\\.)*')\)$/i.test(s)) {
      return make(CSSImageValue, { text: s, prop: prop });
    }
    if (/^-?[a-zA-Z][\w-]*$/.test(s) && !opaque(prop, s.toLowerCase(), computed)) return make(CSSKeywordValue, { kind: "kw", value: s });
    if (kindsOf(prop) && !ruled.test(prop) && !(computed && imaged.test(prop))) {
      var n = parseNumeric(s);
      if (n && reads(prop, n)) return n;
    }
    return make(CSSStyleValue, { text: s, prop: prop });
  }
  function known(prop) {
    if (/^--/.test(prop)) return true;
    return CSS.supports(prop, "initial");
  }
  // parsed are the values text says of prop.
  function parsed(prop, text, what) {
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute '" + what + "' on 'CSSStyleValue': Invalid property name");
    text = String(text);
    if (/^--/.test(prop) ? !text.trim() : !/var\(/i.test(text) && !CSS.supports(prop, text)) throw new TypeError("Failed to execute '" + what + "' on 'CSSStyleValue': The value provided ('" + text + "') could not be parsed as a '" + prop + "'.");
    return (listValued.test(prop) && !/var\(/i.test(text) ? splitArgs(text) : [text]).map(function (x) { return valueFor(prop, x); });
  }
  def(CSSStyleValue, "parse", ({ parse(prop, text) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'parse' on 'CSSStyleValue': 2 arguments required, but only " + arguments.length + " present.");
    return parsed(prop, text, "parse")[0];
  } }).parse);
  def(CSSStyleValue, "parseAll", ({ parseAll(prop, text) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'parseAll' on 'CSSStyleValue': 2 arguments required, but only " + arguments.length + " present.");
    return parsed(prop, text, "parseAll");
  } }).parseAll);

  // -------------------------------------------------- property maps --
  function StylePropertyMapReadOnly() { illegal(); }
  iface("StylePropertyMapReadOnly", StylePropertyMapReadOnly);
  function StylePropertyMap() { illegal(); }
  iface("StylePropertyMap", StylePropertyMap, StylePropertyMapReadOnly);
  function names(m) {
    var s = st(m), d = s.decl(), out = [];
    for (var i = 0; d && i < d.length; i++) out.push(d[i]);
    // (the vendors' own after the others, the page's own last)
    var rank = function (n) { return /^--/.test(n) ? 2 : n[0] === "-" ? 1 : 0; };
    if (s.computed) out.sort(function (a, b) { return rank(a) - rank(b) || (a < b ? -1 : a > b ? 1 : 0); });
    return out;
  }
  // copy is a value like v (one given out may be changed).
  function copy(v) {
    var s = st(v);
    if (s.kind === "unit") return unit(s.value, s.unit);
    if (s.kind === "kw") return new CSSKeywordValue(s.value);
    if (s.item) return math(s.op, [copy(s.item)]);
    return s.items ? math(s.op, s.items.map(copy)) : v;
  }
  function getAll(m, prop, what) {
    var s = st(m, StylePropertyMapReadOnly), d = s.decl();
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute '" + (what || "get") + "' on 'StylePropertyMapReadOnly': Invalid propertyName: " + prop);
    if (!d) return []; // (an element in no document has no style)
    var v = d.getPropertyValue(prop), was = s.given && s.given[prop];
    if (was && was.text === v) return was.values.map(copy);
    if (v === "") return s.computed && !/^--/.test(prop) ? [make(CSSStyleValue, { text: "" })] : [];
    return (listValued.test(prop) && !/var\(/i.test(v) ? splitArgs(v) : [v]).map(function (x) { return valueFor(prop, x, s.computed && d); });
  }
  def(StylePropertyMapReadOnly.prototype, "get", function get(prop) { return getAll(this, prop)[0]; });
  def(StylePropertyMapReadOnly.prototype, "getAll", ({ getAll(prop) { return getAll(this, prop, "getAll"); } }).getAll);
  def(StylePropertyMapReadOnly.prototype, "has", function has(prop) { return getAll(this, prop, "has").length > 0; });
  acc(StylePropertyMapReadOnly.prototype, "size", function () { return names(this).length; });
  function entries(m) { return names(m).map(function (n) { return [n, getAll(m, n)]; }); }
  def(StylePropertyMapReadOnly.prototype, "entries", ({ entries() { return entries(this)[Symbol.iterator](); } }).entries);
  def(StylePropertyMapReadOnly.prototype, "keys", function keys() { return names(this)[Symbol.iterator](); });
  def(StylePropertyMapReadOnly.prototype, "values", function values() { return entries(this).map(function (e) { return e[1]; })[Symbol.iterator](); });
  def(StylePropertyMapReadOnly.prototype, "forEach", function forEach(f, that) { var self = this; entries(this).forEach(function (e) { f.call(that, e[1], e[0], self); }); });
  Object.defineProperty(StylePropertyMapReadOnly.prototype, Symbol.iterator, { value: StylePropertyMapReadOnly.prototype.entries, writable: true, configurable: true, enumerable: false });
  function textOf(prop, v, what) {
    if (!(v instanceof CSSStyleValue)) return String(v);
    var s = st(v), bad = s.prop && s.prop !== prop || s.kind === "transform" && prop !== "transform";
    if (bad && !/^--/.test(prop)) throw new TypeError("Failed to execute '" + what + "' on 'StylePropertyMap': Invalid type for property");
    if (s.kind === "kw" && !/^--/.test(prop) && refused(prop, s.value.toLowerCase())) throw new TypeError("Failed to execute '" + what + "' on 'StylePropertyMap': Invalid type for property");
    if (!(v instanceof CSSNumericValue) || /^--/.test(prop)) return String(v);
    if (!takes(prop, v)) throw new TypeError("Failed to execute '" + what + "' on 'StylePropertyMap': Invalid type for property");
    // (out of the property's range, it's a calculation: clamped when used)
    var t = String(v), whole = prop === "tab-size" && s.unit === "number" && s.value % 1;
    return v instanceof CSSUnitValue && (whole || !CSS.supports(prop, t)) ? "calc(" + t + ")" : t;
  }
  def(StylePropertyMap.prototype, "set", function set(prop) {
    var s = st(this, StylePropertyMap);
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'set' on 'StylePropertyMap': Invalid propertyName: " + prop);
    var given = Array.prototype.slice.call(arguments, 1), vals = given.map(function (v) { return textOf(prop, v, "set"); });
    if (!vals.length || vals.length > 1 && (!listValued.test(prop) || given.some(function (v, i) { return v instanceof CSSUnparsedValue || /var\(/i.test(vals[i]); }))) {
      throw new TypeError("Failed to execute 'set' on 'StylePropertyMap': Invalid type for property");
    }
    var text = vals.join(", ");
    if (!/^--/.test(prop) && !/var\(/i.test(text) && !CSS.supports(prop, text)) throw new TypeError("Failed to execute 'set' on 'StylePropertyMap': Invalid type for property");
    s.decl().setProperty(prop, text);
    // (numbers read back as they were given, which their text may not say)
    var all = given.every(function (v) { return v instanceof CSSNumericValue || v instanceof CSSKeywordValue; }) && !/^--/.test(prop) && !listValued.test(prop);
    s.given = s.given || {};
    s.given[prop] = all ? { text: s.decl().getPropertyValue(prop), values: given.map(function (v, i) { return st(v).kind === "unit" && /^calc\(/.test(vals[i]) ? math("sum", [copy(v)]) : copy(v); }) } : null;
  });
  // The properties whose values are lists, each value one of its own (as
  // Chrome has it: others' come whole).
  var listValued = /^(background-(image|attachment|origin|clip|blend-mode)|transition-(duration|timing-function|delay|behavior)|animation-(name|duration|timing-function|delay|iteration-count|direction|fill-mode|play-state|composition|timeline))$/;
  def(StylePropertyMap.prototype, "append", function append(prop) {
    var s = st(this, StylePropertyMap), d = s.decl();
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'append' on 'StylePropertyMap': Invalid propertyName: " + prop);
    var no = function (why) { return new TypeError("Failed to execute 'append' on 'StylePropertyMap': " + why); };
    if (/^--/.test(prop)) throw no("Appending to custom properties is not supported");
    if (!listValued.test(prop)) throw no("Property does not support multiple values");
    var vals = Array.prototype.slice.call(arguments, 1).map(function (v) {
      var t = textOf(prop, v, "append");
      if (!CSS.supports(prop, t)) throw no("Invalid type for property");
      if (v instanceof CSSUnparsedValue || /var\(/i.test(t) || wide.test(t.trim())) throw no("Invalid type for property");
      return t;
    });
    if (!vals.length) return;
    var old = d.getPropertyValue(prop);
    if (/var\(/i.test(old)) throw no("Cannot append to a list containing a variable reference");
    // (named, with nothing to say: a shorthand's var() has it)
    if (!old && Array.prototype.indexOf.call(d, prop) >= 0) throw no("Cannot append to a list containing a variable reference");
    if (wide.test(old)) throw no("Cannot append to something that is not a list");
    var text = (old ? old + ", " : "") + vals.join(", ");
    if (!CSS.supports(prop, text)) throw new TypeError("Failed to execute 'append' on 'StylePropertyMap': Invalid type for property");
    d.setProperty(prop, text);
  });
  def(StylePropertyMap.prototype, "delete", ({ delete(prop) {
    prop = String(prop);
    if (!/^--/.test(prop)) prop = prop.toLowerCase();
    if (!known(prop)) throw new TypeError("Failed to execute 'delete' on 'StylePropertyMap': Invalid property name: " + prop);
    st(this, StylePropertyMap).decl().removeProperty(prop);
  } }).delete);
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
  var tagOf = g.Element && Object.getOwnPropertyDescriptor(g.Element.prototype, "tagName").get;
  if (g.Element) def(g.Element.prototype, "computedStyleMap", function computedStyleMap() {
    var el = this;
    tagOf.call(el); // (throws for anything else)
    return make(StylePropertyMapReadOnly, { decl: function () { return el.isConnected ? g.getComputedStyle(el, null, "\u0000typed") : null; }, computed: true });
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
