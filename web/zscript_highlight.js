// Custom highlights: Highlight (a set of ranges, with a priority and a
// type) and CSS.highlights, the document's HighlightRegistry of them by
// name. The engine's told of what's registered (host.hlSet), once a
// turn it changed in; live ranges it follows itself.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!host || !host.hlSet || !g.AbstractRange || !g.CSS) return;
  var AR = g.AbstractRange, $ = host.priv("highlight"); // (what each has: one key for all this engine's windows)
  // Set's and Map's own methods, whatever pages do to them.
  var call = Function.prototype.call, bind = Function.prototype.bind;
  function un(f) { return bind.call(call, f); }
  function own(P) {
    var o = { size: un(Object.getOwnPropertyDescriptor(P, "size").get) };
    ["add", "set", "get", "has", "delete", "clear", "forEach", "entries", "keys", "values"].forEach(function (k) { if (P[k]) o[k] = un(P[k]); });
    return o;
  }
  var setOf = own(Set.prototype), mapOf = own(Map.prototype), Set0 = Set, Map0 = Map;
  var define = Object.defineProperty;
  function pSet(o, s) { define(o, $, { value: s }); }
  var push = un(Array.prototype.push), sort = un(Array.prototype.sort);
  function st(o, C) {
    var s = o !== null && typeof o === "object" ? o[$] : null;
    if (!s || s.C !== (C === Highlight ? "Highlight" : C)) throw new TypeError("Illegal invocation");
    return s;
  }
  var ends = ["startContainer", "startOffset", "endContainer", "endOffset"].map(function (k) { return un((Object.getOwnPropertyDescriptor(AR.prototype, k) || Object.getOwnPropertyDescriptor(g.NodeRange.prototype, k)).get); });
  var isRange = un(Object.prototype.isPrototypeOf);
  function range(v, what) {
    var ok = v !== null && typeof v === "object" && isRange(AR.prototype, v);
    if (ok && !host.opaqueOf(v)) try { ends[0](v); } catch (e) { ok = false; }
    ok = ok || host.isRange(v); // (another window's)
    if (!ok) throw new TypeError(what + " is not of type 'AbstractRange'.");
    return v;
  }
  function need(n, got, what) { if (got < n) throw new TypeError(what + ": " + n + " argument" + (n > 1 ? "s" : "") + " required, but only " + got + " present."); }
  var queued = false, regs = new Map(), queue = g.queueMicrotask;
  // changed: h has (each window that has it registered is told), or the
  // registry.
  function changed(h) {
    if (h) { setOf.forEach(h.told, function (f) { f(); }); return; }
    if (queued) return;
    queued = true;
    queue(tell);
  }
  function retell() { changed(); }
  function tell() {
    queued = false;
    var list = [];
    mapOf.forEach(regs, function (h, name) {
      var s = h[$], rs = [];
      setOf.forEach(s.set, function (r) { if (!host.opaqueOf(r)) push(rs, // (a field's control draws its text: not highlighted yet)
        host.isRange(r) ? r : [ends[0](r), ends[1](r), ends[2](r), ends[3](r)]); });
      push(list, [name, s.priority, rs]);
    });
    host.hlSet(list);
  }

  // ----------------------------------------------------------- Highlight --
  var types = { "highlight": 1, "spelling-error": 1, "grammar-error": 1 };
  function Highlight() {
    if (!new.target) throw new TypeError("Failed to construct 'Highlight': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    var set = new Set0();
    for (var i = 0; i < arguments.length; i++) setOf.add(set, range(arguments[i], "Failed to construct 'Highlight': parameter " + (i + 1)));
    pSet(this, { C: "Highlight", set: set, priority: 0, type: "highlight", told: new Set0() });
  }
  function acc(P, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name, configurable: true });
    if (set) Object.defineProperty(set, "name", { value: "set " + name, configurable: true });
    Object.defineProperty(P, name, { get: get, set: set, enumerable: true, configurable: true });
  }
  function method(P, name, f, n) {
    Object.defineProperty(f, "name", { value: name, configurable: true });
    if (n !== undefined) Object.defineProperty(f, "length", { value: n, configurable: true });
    Object.defineProperty(P, name, { value: f, writable: true, enumerable: true, configurable: true });
  }
  function done(name, C, iter) {
    var P = C.prototype;
    Object.defineProperty(P, Symbol.iterator, { value: P[iter], writable: true, enumerable: false, configurable: true });
    delete P.constructor;
    Object.defineProperty(P, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(P, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(C, "prototype", { writable: false });
    Object.defineProperty(g, name, { value: C, writable: true, configurable: true });
  }
  var H = Highlight.prototype;
  acc(H, "priority", function () { return st(this, Highlight).priority; }, function (v) { var s = st(this, Highlight); s.priority = v | 0; changed(s); });
  acc(H, "type", function () { return st(this, Highlight).type; }, function (v) { var s = st(this, Highlight); v = String(v); if (Object.hasOwn(types, v)) s.type = v; });
  acc(H, "size", function () { return setOf.size(st(this, Highlight).set); });
  method(H, "add", function (r) {
    var s = st(this, Highlight);
    need(1, arguments.length, "Failed to execute 'add' on 'Highlight'");
    setOf.add(s.set, range(r, "Failed to execute 'add' on 'Highlight': parameter 1"));
    changed(s);
    return this;
  });
  method(H, "clear", function () { var s = st(this, Highlight); setOf.clear(s.set); changed(s); });
  method(H, "delete", function (r) {
    var s = st(this, Highlight);
    need(1, arguments.length, "Failed to execute 'delete' on 'Highlight'");
    var had = setOf.delete(s.set, range(r, "Failed to execute 'delete' on 'Highlight': parameter 1"));
    if (had) changed(s);
    return had;
  });
  method(H, "entries", function () { return setOf.entries(st(this, Highlight).set); });
  method(H, "forEach", function (f, self) {
    var s = st(this, Highlight), me = this;
    need(1, arguments.length, "Failed to execute 'forEach' on 'Highlight'");
    if (typeof f !== "function") throw new TypeError("Failed to execute 'forEach' on 'Highlight': parameter 1 is not of type 'Function'.");
    setOf.forEach(s.set, function (v) { call.call(f, self, v, v, me); });
  }, 1);
  method(H, "has", function (r) {
    var s = st(this, Highlight);
    need(1, arguments.length, "Failed to execute 'has' on 'Highlight'");
    return setOf.has(s.set, range(r, "Failed to execute 'has' on 'Highlight': parameter 1"));
  });
  method(H, "keys", function () { return setOf.keys(st(this, Highlight).set); });
  method(H, "values", function () { return setOf.values(st(this, Highlight).set); });
  done("Highlight", Highlight, "values");

  // --------------------------------------------------- HighlightRegistry --
  function HighlightRegistry() { throw new TypeError("Failed to construct 'HighlightRegistry': Illegal constructor"); }
  var R = HighlightRegistry.prototype;
  function reg(o) { st(o, HighlightRegistry); return regs; }
  acc(R, "size", function () { return mapOf.size(reg(this)); });
  method(R, "clear", function () { var m = reg(this); mapOf.clear(m); changed(); });
  method(R, "delete", function (k) {
    var m = reg(this);
    need(1, arguments.length, "Failed to execute 'delete' on 'HighlightRegistry'");
    k = String(k);
    var h = mapOf.get(m, k);
    if (!h) return false;
    changed();
    return mapOf.delete(m, k);
  });
  method(R, "entries", function () { return mapOf.entries(reg(this)); });
  method(R, "forEach", function (f, self) {
    var m = reg(this), me = this;
    need(1, arguments.length, "Failed to execute 'forEach' on 'HighlightRegistry'");
    if (typeof f !== "function") throw new TypeError("Failed to execute 'forEach' on 'HighlightRegistry': parameter 1 is not of type 'Function'.");
    mapOf.forEach(m, function (v, k) { call.call(f, self, v, k, me); });
  }, 1);
  method(R, "get", function (k) { var m = reg(this); need(1, arguments.length, "Failed to execute 'get' on 'HighlightRegistry'"); return mapOf.get(m, String(k)); });
  method(R, "has", function (k) { var m = reg(this); need(1, arguments.length, "Failed to execute 'has' on 'HighlightRegistry'"); return mapOf.has(m, String(k)); });
  method(R, "keys", function () { return mapOf.keys(reg(this)); });
  method(R, "set", function (k, h) {
    var m = reg(this);
    need(2, arguments.length, "Failed to execute 'set' on 'HighlightRegistry'");
    k = String(k);
    var s = h !== null && typeof h === "object" && h[$] ? h[$] : null;
    if (!s || s.C !== "Highlight") throw new TypeError("Failed to execute 'set' on 'HighlightRegistry': parameter 2 is not of type 'Highlight'.");
    setOf.add(s.told, retell);
    mapOf.set(m, k, h);
    changed();
    return this;
  });
  method(R, "values", function () { return mapOf.values(reg(this)); });
  // highlightsFromPoint(x, y, {shadowRoots}): what's highlighted there,
  // the topmost first, each with its ranges.
  method(R, "highlightsFromPoint", function (x, y, opts) {
    var m = reg(this);
    need(2, arguments.length, "Failed to execute 'highlightsFromPoint' on 'HighlightRegistry'");
    x = +x; y = +y;
    if (!isFinite(x) || !isFinite(y)) throw new TypeError("Failed to execute 'highlightsFromPoint' on 'HighlightRegistry': The provided double value is non-finite.");
    if (opts !== undefined && opts !== null && typeof opts !== "object" && typeof opts !== "function")
      throw new TypeError("Failed to execute 'highlightsFromPoint' on 'HighlightRegistry': The provided value is not of type 'HighlightsFromPointOptions'.");
    var doc = g.document, at = doc.elementFromPoint(x, y), out = [], i = 0;
    if (!at) return out;
    var roots = opts && opts.shadowRoots ? Array.from(opts.shadowRoots) : [];
    roots.forEach(function (s) {
      if (!(s instanceof g.ShadowRoot)) throw new TypeError("Failed to execute 'highlightsFromPoint' on 'HighlightRegistry': Failed to read the 'shadowRoots' property from 'HighlightsFromPointOptions': Failed to convert value to 'ShadowRoot'.");
    });
    while (at.shadowRoot && roots.indexOf(at.shadowRoot) >= 0) {
      var inner = at.shadowRoot.elementFromPoint(x, y);
      if (!inner || inner === at) break;
      at = inner;
    }
    function within(rs) {
      for (var k = 0; k < rs.length; k++) if (x >= rs[k].left && x < rs[k].right && y >= rs[k].top && y < rs[k].bottom) return true;
      return false;
    }
    mapOf.forEach(m, function (h) {
      var s = h[$], hit = [];
      setOf.forEach(s.set, function (r) {
        if (host.opaqueOf(r)) {
          if (host.opaqueField(r) === at && within(host.opaqueRects(r, true))) push(hit, r);
          return;
        }
        var a = ends[0](r), b = ends[2](r), t = r;
        if (a === b && ends[1](r) === ends[3](r)) return;
        if (a.getRootNode() !== at.getRootNode() || b.getRootNode() !== at.getRootNode()) return;
        try {
          if (!host.isRange(r)) { t = doc.createRange(); t.setStart(a, ends[1](r)); t.setEnd(b, ends[3](r)); }
          if (!t.intersectsNode(at)) return;
          var rs = t.getClientRects();
        } catch (e) { return; }
        if (within(rs)) push(hit, r);
      });
      if (hit.length) push(out, { h: h, p: s.priority, i: i, r: hit });
      i++;
    });
    sort(out, function (a, b) { return b.p - a.p || b.i - a.i; });
    return out.map(function (o) { return { highlight: o.h, ranges: o.r }; });
  }, 2);
  done("HighlightRegistry", HighlightRegistry, "entries");
  var registry = Object.create(R);
  pSet(registry, { C: HighlightRegistry });
  Object.defineProperty(g.CSS, "highlights", { get: { ["get highlights"]: function () { return registry; } }["get highlights"], enumerable: true, configurable: true });
})(globalThis);
