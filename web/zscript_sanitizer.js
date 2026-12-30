// The Sanitizer API: Sanitizer and its configurations, setHTML and
// setHTMLUnsafe, the methods that put markup in or beside a node
// (appendHTML, beforeHTML…), and Document.parseHTML. What's here is the
// configurations; the engine parses and sanitizes (host.htmlInto,
// host.sanitizeDoc).
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!host || !host.htmlInto || !g.Element || !g.Document) return;
  var HTML = "http://www.w3.org/1999/xhtml", SVG = "http://www.w3.org/2000/svg", MATH = "http://www.w3.org/1998/Math/MathML";
  var XLINK = "http://www.w3.org/1999/xlink";
  var confs = new WeakMap(), Set = g.Set, Map = g.Map, JSON = g.JSON, isArray = Array.isArray;

  // ------------------------------------------------------ what's safe --
  // The default configuration (Chrome's): attributes for every element,
  // then elements, each with its own attributes.
  var attrsKept = "alignment-baseline baseline-shift clip-path clip-rule color color-interpolation cursor dir direction display displaystyle dominant-baseline fill fill-opacity fill-rule font-family font-size font-size-adjust font-stretch font-style font-variant font-weight lang letter-spacing marker-end marker-mid marker-start mathbackground mathcolor mathsize opacity paint-order pointer-events scriptlevel shape-rendering stop-color stop-opacity stroke stroke-dasharray stroke-dashoffset stroke-linecap stroke-linejoin stroke-miterlimit stroke-opacity stroke-width text-anchor text-decoration text-overflow text-rendering title transform transform-origin unicode-bidi vector-effect visibility white-space word-spacing writing-mode";
  var elemsKept = [[HTML, "a:href,hreflang,type abbr address article aside b bdi bdo blockquote:cite body br caption cite code col:span colgroup:span data:value dd del:cite,datetime dfn div dl dt em figcaption figure footer h1 h2 h3 h4 h5 h6 head header hgroup hr html i ins:cite,datetime kbd li:value main mark menu nav ol:reversed,start,type p pre q rp rt ruby s samp search section small span strong sub sup table tbody td:colspan,headers,rowspan tfoot th:abbr,colspan,headers,rowspan,scope thead time:datetime title tr u ul var wbr"],
    [SVG, "a:href,hreflang,type circle:cx,cy,pathLength,r defs desc ellipse:cx,cy,pathLength,rx,ry foreignObject:height,width,x,y g line:pathLength,x1,x2,y1,y2 marker:markerHeight,markerUnits,markerWidth,orient,preserveAspectRatio,refX,refY,viewBox metadata path:d,pathLength polygon:pathLength,points polyline:pathLength,points rect:height,pathLength,rx,ry,width,x,y svg:height,preserveAspectRatio,viewBox,width,x,y text:dx,dy,lengthAdjust,rotate,textLength,x,y textPath:lengthAdjust,method,path,side,spacing,startOffset,textLength title tspan:dx,dy,lengthAdjust,rotate,textLength,x,y"],
    [MATH, "math merror mfrac mi mmultiscripts mn mo:fence,form,largeop,lspace,maxsize,minsize,movablelimits,rspace,separator,stretchy,symmetric mover:accent mpadded:depth,height,lspace,voffset,width mphantom mprescripts mroot mrow ms mspace:depth,height,width msqrt mstyle msub msubsup msup mtable mtd:columnspan,rowspan mtext mtr munder:accentunder munderover:accent,accentunder semantics"]];
  // What removeUnsafe removes: these, and the event handlers.
  var elemsUnsafe = [[HTML, "base embed frame iframe object script"], [SVG, "script use"]];
  var handlers = "abort activate afterprint animationcancel animationend animationiteration animationstart autofill auxclick beforecopy beforecut beforefilter beforeinput beforepaste beforeprint beforetoggle beforeunload begin blur cancel canplay canplaythrough change click close command contentvisibilityautostatechange contextlost contextmenu contextrestored copy cuechange cut dblclick drag dragend dragenter dragleave dragover dragstart drop durationchange emptied end ended error focus focusin focusout formdata gotpointercapture hashchange input installresult invalid keydown keypress keyup languagechange load loadeddata loadedmetadata loadstart location lostpointercapture message messageerror mousedown mouseenter mouseleave mousemove mouseout mouseover mouseup mousewheel move offline online orientationchange pagehide pageshow paste pause play playing pointercancel pointerdown pointerenter pointerleave pointermove pointerout pointerover pointerrawupdate pointerup popstate progress promptaction promptdismiss ratechange repeat reset resize scroll scrollend scrollsnapchange scrollsnapchanging search securitypolicyviolation seeked seeking select selectionchange selectstart show slotchange stalled storage stream submit suspend timeupdate timezonechange toggle touchcancel touchend touchmove touchstart transitionend unload validationstatuschange volumechange waiting webkitanimationend webkitanimationiteration webkitanimationstart webkitfullscreenchange webkitfullscreenerror webkittransitionend wheel";
  function words(s) { return s.split(" "); }
  function key(n) { return (n.namespace === null ? "" : n.namespace) + "|" + n.name; }

  // A configuration, canonical, is kept as {elements, removeElements,
  // replace, attributes, removeAttributes: Maps by name; pis, removePis:
  // Sets; comments, data, js}. An element is {name, namespace,
  // attributes, removeAttributes}, those Maps too.
  function names(l, ns) { var m = new Map(); l.forEach(function (n) { var x = { name: n, namespace: ns }; m.set(key(x), x); }); return m; }
  function defaults() {
    var c = { elements: new Map(), attributes: names(words(attrsKept), null), pis: new Set(), comments: false, data: false, js: false };
    elemsKept.forEach(function (p) {
      words(p[1]).forEach(function (w) {
        var i = w.indexOf(":"), e = { name: i < 0 ? w : w.slice(0, i), namespace: p[0], attributes: names(i < 0 ? [] : w.slice(i + 1).split(","), null) };
        c.elements.set(key(e), e);
      });
    });
    return c;
  }
  function copy(c) {
    var o = Object.assign({}, c);
    ["removeElements", "replace", "attributes", "removeAttributes"].forEach(function (k) { if (c[k]) o[k] = new Map(c[k]); });
    if (c.elements) {
      o.elements = new Map();
      c.elements.forEach(function (e, k) {
        e = Object.assign({}, e);
        if (e.attributes) e.attributes = new Map(e.attributes);
        if (e.removeAttributes) e.removeAttributes = new Map(e.removeAttributes);
        o.elements.set(k, e);
      });
    }
    if (c.pis) o.pis = new Set(c.pis);
    if (c.removePis) o.removePis = new Set(c.removePis);
    return o;
  }

  // -------------------------------------------- from what scripts give --
  function isObj(v) { return v !== null && (typeof v === "object" || typeof v === "function"); }
  function str(v) { if (typeof v === "symbol") throw new TypeError("Cannot convert a Symbol value to a string"); return String(v); }
  // list reads a sequence: what each makes of it.
  function list(v, each, what) {
    if (!isObj(v) || typeof v[Symbol.iterator] !== "function") throw new TypeError(what + "The provided value cannot be converted to a sequence.");
    var out = [];
    for (var x of v) out.push(each(x, what));
    return out;
  }
  function named(v, ns, what, type) {
    var n = v.name;
    if (n === undefined) throw new TypeError(what + "Failed to read the 'name' property from '" + type + "': Required member is undefined.");
    var o = { name: str(n), namespace: ns }, given = v.namespace;
    if (given !== undefined) o.namespace = given === null || str(given) === "" ? null : str(given);
    return o;
  }
  function attr(v, what) { return isObj(v) ? named(v, null, what, "SanitizerAttributeNamespace") : { name: str(v), namespace: null }; }
  function elem(v, what) { return isObj(v) ? named(v, HTML, what, "SanitizerElementNamespace") : { name: str(v), namespace: HTML }; }
  // elemAttrs is elem with the attributes it has of its own (arrays yet).
  function elemAttrs(v, what) {
    var e = elem(v, what);
    if (isObj(v)) {
      var a = v.attributes, r = v.removeAttributes, of = "' property from 'SanitizerElementNamespaceWithAttributes': ";
      if (a !== undefined) e.attributes = list(a, attr, what + "Failed to read the 'attributes" + of);
      if (r !== undefined) e.removeAttributes = list(r, attr, what + "Failed to read the 'removeAttributes" + of);
    }
    if (!e.attributes && !e.removeAttributes) e.removeAttributes = [];
    return e;
  }
  function pi(v, what) {
    if (!isObj(v)) return str(v);
    if (v.target === undefined) throw new TypeError(what + "Failed to read the 'target' property from 'SanitizerProcessingInstruction': Required member is undefined.");
    return str(v.target);
  }
  var bad = {};
  function invalid() { throw bad; }
  // mapOf is a list by name; a name twice is invalid, unless dup.
  function mapOf(l, dup) {
    var m = new Map();
    l.forEach(function (x) { var k = key(x); if (m.has(k)) { if (!dup) invalid(); } else m.set(k, x); });
    return m;
  }
  function setOf(l) { var s = new Set(l); if (s.size !== l.length) invalid(); return s; }
  function meet(a, b) { var hit = false; if (a && b) a.forEach(function (x, k) { if (b.has(k)) hit = true; }); return hit; }
  function isData(a) { return a.namespace === null && a.name.startsWith("data-"); }
  function hasData(m) { var hit = false; if (m) m.forEach(function (a) { if (isData(a)) hit = true; }); return hit; }
  var fixed = [key({ namespace: HTML, name: "html" }), key({ namespace: SVG, name: "svg" }), key({ namespace: MATH, name: "math" })];

  // config reads a SanitizerConfig: open says what it doesn't mention
  // (comments, processing instructions…) is allowed.
  function config(v, open, what) {
    var c = {}, type = "' property from 'SanitizerConfig': ", o = isObj(v) ? v : {};
    function read(k, each) { var x = o[k]; return x === undefined ? undefined : list(x, each, what + "Failed to read the '" + k + type); }
    // (members in order of name, as they're read)
    var as = read("attributes", attr), comments = o.comments, data = o.dataAttributes, es = read("elements", elemAttrs), js = o.javascriptURLs,
      pis = read("processingInstructions", pi), ra = read("removeAttributes", attr), re = read("removeElements", elem),
      rp = read("removeProcessingInstructions", pi), rw = read("replaceWithChildrenElements", elem);
    try {
      if (es && re || pis && rp || as && ra || data !== undefined && !as) invalid();
      if (es) {
        es.forEach(function (e) { if (e.attributes) e.attributes = mapOf(e.attributes); if (e.removeAttributes) e.removeAttributes = mapOf(e.removeAttributes); });
        c.elements = mapOf(es);
      } else c.removeElements = mapOf(re || []);
      if (rw) {
        c.replace = mapOf(rw);
        fixed.forEach(function (k) { if (c.replace.has(k)) invalid(); });
        if (meet(c.replace, c.elements || c.removeElements)) invalid();
      }
      if (pis) c.pis = setOf(pis);
      else if (rp) c.removePis = setOf(rp);
      else if (open) c.removePis = new Set();
      else c.pis = new Set();
      if (as) {
        c.attributes = mapOf(as);
        c.data = data === undefined ? open : !!data;
      } else c.removeAttributes = mapOf(ra || []);
      c.comments = comments === undefined ? open : !!comments;
      c.js = js === undefined ? open : !!js;
      if (c.elements) c.elements.forEach(function (e) {
        if (c.attributes) {
          if (meet(e.attributes, c.attributes) || c.data && hasData(e.attributes)) invalid();
          if (e.removeAttributes) e.removeAttributes.forEach(function (a, k) { if (!c.attributes.has(k)) invalid(); });
        } else if (e.attributes && e.removeAttributes || meet(e.attributes, c.removeAttributes) || meet(e.removeAttributes, c.removeAttributes)) invalid();
      });
      if (c.data && hasData(c.attributes)) invalid();
    } catch (e) {
      if (e === bad) throw new TypeError(what + "Invalid Sanitizer configuration.");
      throw e;
    }
    return c;
  }
  // spec is the configuration of a Sanitizer, a SanitizerConfig or
  // "default".
  function spec(v, open, what) {
    if (isObj(v)) return confs.has(v) ? copy(confs.get(v)) : config(v, open, what);
    if (v === null) return config({}, open, what);
    v = str(v);
    if (v !== "default") throw new TypeError(what + "The provided value '" + v + "' is not a valid enum value of type SanitizerPresets.");
    return defaults();
  }

  // --------------------------------------------------------- Sanitizer --
  function out(m) {
    // sorted: no namespace first, then by namespace and name
    var l = Array.from(m.values());
    return l.sort(function (a, b) {
      if (a.namespace !== b.namespace) return a.namespace === null ? -1 : b.namespace === null ? 1 : a.namespace < b.namespace ? -1 : 1;
      return a.name < b.name ? -1 : a.name > b.name ? 1 : 0;
    }).map(function (x) {
      var o = { name: x.name, namespace: x.namespace };
      if (x.attributes) o.attributes = out(x.attributes);
      if (x.removeAttributes) o.removeAttributes = out(x.removeAttributes);
      return o;
    });
  }
  function outPis(s) { return Array.from(s).sort().map(function (t) { return { target: t }; }); }
  function same(a, b) { if (!a || !b) return !a && !b; if (a.size !== b.size) return false; var ok = true; a.forEach(function (x, k) { if (!b.has(k)) ok = false; }); return ok; }
  function drop(m, f) { m.forEach(function (x, k) { if (f(x, k)) m.delete(k); }); }

  var ops = {
    allowElement: function (c, e) {
      var k = key(e), ea = e.attributes && mapOf(e.attributes, true), er = e.removeAttributes && mapOf(e.removeAttributes, true);
      if (!c.elements) {
        if (ea || er && er.size) return false;
        var had = !!c.replace && c.replace.delete(k);
        return c.removeElements.delete(k) || had;
      }
      var changed = !!c.replace && c.replace.delete(k);
      if (c.attributes) {
        if (ea) drop(ea, function (a, n) { return c.attributes.has(n) || c.data && isData(a); });
        if (er) drop(er, function (a, n) { return !c.attributes.has(n); });
      } else {
        if (ea) { drop(ea, function (a, n) { return er && er.has(n) || c.removeAttributes.has(n); }); er = undefined; }
        if (er) drop(er, function (a, n) { return c.removeAttributes.has(n); });
      }
      var x = { name: e.name, namespace: e.namespace }, old = c.elements.get(k);
      if (ea) x.attributes = ea;
      if (er) x.removeAttributes = er;
      if (old && same(old.attributes, ea) && same(old.removeAttributes, er)) return changed;
      c.elements.set(k, x);
      return true;
    },
    removeElement: function (c, e) {
      var k = key(e), changed = !!c.replace && c.replace.delete(k);
      if (c.elements) return c.elements.delete(k) || changed;
      if (c.removeElements.has(k)) return changed;
      c.removeElements.set(k, e);
      return true;
    },
    replaceElementWithChildren: function (c, e) {
      var k = key(e);
      if (fixed.indexOf(k) >= 0 || c.replace && c.replace.has(k)) return false;
      (c.elements || c.removeElements).delete(k);
      if (!c.replace) c.replace = new Map();
      c.replace.set(k, e);
      return true;
    },
    allowAttribute: function (c, a) {
      var k = key(a);
      if (!c.attributes) return c.removeAttributes.delete(k);
      if (c.data && isData(a) || c.attributes.has(k)) return false;
      if (c.elements) c.elements.forEach(function (e) { if (e.attributes) e.attributes.delete(k); });
      c.attributes.set(k, a);
      return true;
    },
    removeAttribute: function (c, a) {
      var k = key(a), changed = false;
      if (c.attributes) changed = c.attributes.delete(k);
      else if (c.removeAttributes.has(k)) return false;
      if (c.elements) c.elements.forEach(function (e) {
        if (e.attributes && e.attributes.delete(k)) changed = true;
        if (e.removeAttributes) e.removeAttributes.delete(k);
      });
      if (c.attributes) return changed;
      c.removeAttributes.set(k, a);
      return true;
    },
    allowProcessingInstruction: function (c, t) {
      if (!c.pis) return c.removePis.delete(t);
      if (c.pis.has(t)) return false;
      c.pis.add(t);
      return true;
    },
    removeProcessingInstruction: function (c, t) {
      if (c.pis) return c.pis.delete(t);
      if (c.removePis.has(t)) return false;
      c.removePis.add(t);
      return true;
    },
  };
  function flag(k) { return function (c, v) { v = !!v; if (c[k] === v) return false; c[k] = v; return true; }; }
  var setComments = flag("comments"), setJS = flag("js");
  function setData(c, v) {
    v = !!v;
    if (!c.attributes || c.data === v) return false;
    if (v) {
      drop(c.attributes, isData);
      if (c.elements) c.elements.forEach(function (e) {
        if (e.attributes) drop(e.attributes, isData);
        if (e.removeAttributes) drop(e.removeAttributes, isData);
      });
    }
    c.data = v;
    return true;
  }
  function removeUnsafe(c) {
    var changed = false;
    elemsUnsafe.forEach(function (p) { words(p[1]).forEach(function (n) { if (ops.removeElement(c, { name: n, namespace: p[0] })) changed = true; }); });
    words(handlers).forEach(function (n) { if (ops.removeAttribute(c, { name: "on" + n, namespace: null })) changed = true; });
    return setJS(c, false) || changed;
  }

  function Sanitizer(configuration) {
    if (!new.target) throw new TypeError("Failed to construct 'Sanitizer': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    confs.set(this, spec(configuration === undefined ? "default" : configuration, true, "Failed to construct 'Sanitizer': "));
  }
  Object.defineProperty(Sanitizer, "length", { value: 0, configurable: true });
  var SP = Sanitizer.prototype;
  function conf(o) { var c = isObj(o) && confs.get(o); if (!c) throw new TypeError("Illegal invocation"); return c; }
  function method(P, name, n, f) {
    Object.defineProperty(f, "name", { value: name, configurable: true });
    Object.defineProperty(f, "length", { value: n, configurable: true });
    Object.defineProperty(P, name, { value: f, writable: true, enumerable: true, configurable: true });
  }
  function need(got, what) { if (!got) throw new TypeError(what + "1 argument required, but only 0 present."); }
  function op(name, read, run) {
    method(SP, name, 1, function (v) {
      var c = conf(this), what = "Failed to execute '" + name + "' on 'Sanitizer': ";
      need(arguments.length, what);
      return run(c, read ? read(v, what) : v);
    });
  }
  op("allowAttribute", attr, ops.allowAttribute);
  op("allowElement", elemAttrs, ops.allowElement);
  op("allowProcessingInstruction", pi, ops.allowProcessingInstruction);
  method(SP, "get", 0, function get() {
    var c = conf(this), o = {};
    if (c.attributes) o.attributes = out(c.attributes);
    o.comments = c.comments;
    if (c.attributes) o.dataAttributes = c.data;
    if (c.elements) o.elements = out(c.elements);
    o.javascriptURLs = c.js;
    if (c.pis) o.processingInstructions = outPis(c.pis);
    if (c.removeAttributes) o.removeAttributes = out(c.removeAttributes);
    if (c.removeElements) o.removeElements = out(c.removeElements);
    if (c.removePis) o.removeProcessingInstructions = outPis(c.removePis);
    if (c.replace) o.replaceWithChildrenElements = out(c.replace);
    return o;
  });
  op("removeAttribute", attr, ops.removeAttribute);
  op("removeElement", elem, ops.removeElement);
  op("removeProcessingInstruction", pi, ops.removeProcessingInstruction);
  method(SP, "removeUnsafe", 0, function removeUnsafe_() { return removeUnsafe(conf(this)); });
  op("replaceElementWithChildren", elem, ops.replaceElementWithChildren);
  op("setComments", null, setComments);
  op("setDataAttributes", null, setData);
  op("setJavascriptURLs", null, setJS);
  delete SP.constructor;
  Object.defineProperty(SP, "constructor", { value: Sanitizer, writable: true, configurable: true });
  Object.defineProperty(SP, Symbol.toStringTag, { value: "Sanitizer", configurable: true });
  Object.defineProperty(Sanitizer, "prototype", { writable: false });
  Object.defineProperty(g, "Sanitizer", { value: Sanitizer, writable: true, configurable: true });

  // ----------------------------------------------- markup with options --
  function pack(m) { var l = []; if (m) m.forEach(function (x) { l.push([x.namespace === null ? "" : x.namespace, x.name]); }); return l; }
  // told is a configuration as the engine takes it.
  function told(c) {
    var es = [];
    if (c.elements) c.elements.forEach(function (e) {
      es.push({ NS: e.namespace === null ? "" : e.namespace, Name: e.name, Attrs: pack(e.attributes), HasAttrs: !!e.attributes, NoAttrs: pack(e.removeAttributes) });
    });
    return JSON.stringify({
      Elements: es, KeepElements: !!c.elements, Remove: pack(c.removeElements), Unwrap: pack(c.replace),
      Attrs: pack(c.attributes), KeepAttrs: !!c.attributes, RemoveAttrs: pack(c.removeAttributes),
      PIs: c.pis ? Array.from(c.pis) : [], KeepPIs: !!c.pis, RemovePIs: c.removePis ? Array.from(c.removePis) : [],
      Comments: c.comments, Data: !!c.data, JavascriptURL: c.js,
    });
  }
  var safeDefault;
  // options is [the configuration told, run scripts] of a method's.
  // (check, if any, is called before the configuration's looked at)
  function options(v, safe, what, check) {
    var type = safe ? "SetHTMLOptions" : "SetHTMLUnsafeOptions";
    if (v !== undefined && !isObj(v) && v !== null) throw new TypeError(what + "The provided value is not of type '" + type + "'.");
    var run = false, s;
    if (isObj(v)) {
      if (!safe) run = !!v.runScripts;
      s = v.sanitizer;
    }
    if (check) check();
    if (s === undefined) {
      if (!safe) return ["", run];
      if (!safeDefault) { var d = defaults(); removeUnsafe(d); safeDefault = told(d); }
      return [safeDefault, false];
    }
    var c = spec(s, !safe, what + (isObj(s) ? "" : "Failed to read the 'sanitizer' property from '" + type + "': "));
    if (safe) removeUnsafe(c);
    return [told(c), run];
  }
  // ------------------------------------------- trusted parser options --
  // unsafeOptions reads a SetHTMLUnsafeOptions: {run, conf (canonical, if
  // it has any), asks (whether it asks for more than nothing refused)}.
  function unsafeOptions(v, what) {
    if (v !== undefined && !isObj(v) && v !== null) throw new TypeError(what + "The provided value is not of type 'SetHTMLUnsafeOptions'.");
    var o = { run: false, conf: null, asks: false };
    if (!isObj(v)) return o;
    o.run = !!v.runScripts;
    var s = v.sanitizer;
    if (s !== undefined) {
      o.conf = spec(s, true, what + (isObj(s) ? "" : "Failed to read the 'sanitizer' property from 'SetHTMLUnsafeOptions': "));
      o.asks = !isObj(s) || confs.has(s) || configured.some(function (k) { return s[k] !== undefined; });
    }
    return o;
  }
  var configured = ["attributes", "comments", "dataAttributes", "elements", "javascriptURLs", "processingInstructions", "removeAttributes", "removeElements", "removeProcessingInstructions", "replaceWithChildrenElements"];
  // shownTo is o as a page's function gets it.
  function shownTo(o) {
    var r = { runScripts: o.run };
    if (o.conf) { r.sanitizer = Object.create(SP); confs.set(r.sanitizer, copy(o.conf)); }
    return r;
  }
  var vetted = new WeakMap(), THPO = "TrustedHTMLParserOptions";
  function TrustedHTMLParserOptions() { throw new TypeError("Failed to construct '" + THPO + "': Illegal constructor"); }
  var policies = host.parserPolicies && host.parserPolicies(), Policy = g.TrustedTypePolicy;
  if (policies && Policy) {
    Object.defineProperty(TrustedHTMLParserOptions.prototype, Symbol.toStringTag, { value: THPO, configurable: true });
    Object.defineProperty(TrustedHTMLParserOptions, "prototype", { writable: false });
    Object.defineProperty(g, THPO, { value: TrustedHTMLParserOptions, writable: true, configurable: true });
    method(Policy.prototype, "createParserOptions", 0, function (opts) {
      var p = policies(this), f = p.o.createParserOptions, what = "Failed to execute 'createParserOptions' on 'TrustedTypePolicy': ";
      if (!f) throw new TypeError(what + "Policy " + p.name + "'s TrustedTypePolicyOptions did not specify a 'createParserOptions' member.");
      var a = Array.from(arguments);
      a[0] = shownTo(unsafeOptions(opts, what));
      var r = unsafeOptions(f.apply(undefined, a), what), t = Object.create(TrustedHTMLParserOptions.prototype);
      vetted.set(t, r);
      return t;
    });
    host.nativeOptions(function (f, sink, what) {
      var runs = sink === "Range createContextualFragment", r = f.call(undefined, shownTo({ run: runs }), THPO, sink);
      if (r === undefined || r === null) {
        if (!host.optionsMismatch(g.document, sink)) throw new TypeError(what + failed);
        return runs ? "run" : "";
      }
      var o = unsafeOptions(r, what);
      return (o.run ? "run" : "") + "\t" + (o.conf ? told(o.conf) : "");
    });
  }
  var failed = "The " + THPO + " parser options transform failed and the 'default' policy failed to execute.";
  // compliant is [the configuration told, run scripts, the markup] of an
  // unsafe method's options and markup (html: [it], or none for a stream),
  // by what the document asks for. noRun: its scripts can't.
  function compliant(at, v, what, sink, html, noRun, check) {
    var t = isObj(v) && vetted.get(v), f = t ? undefined : host.trustWanted(at), o, markup = html && html[0];
    function out() { return [o.conf ? told(o.conf) : "", o.run, markup]; }
    if (t) {
      o = t;
      if (html) markup = str(markup);
      return out();
    }
    if (f === undefined) {
      if (check) options(undefined, true, what, check);
      o = unsafeOptions(v, what);
      if (html) markup = str(markup);
      return out();
    }
    o = unsafeOptions(v, what);
    if (noRun) o.run = false;
    if (f) {
      var r = f.call(undefined, shownTo(o), THPO, sink);
      if (r !== undefined && r !== null) {
        o = unsafeOptions(r, what);
        if (html) markup = str(markup);
        return out();
      }
      if (!host.optionsMismatch(at, sink)) throw new TypeError(what + failed);
    } else if (!html || o.run || o.asks) {
      if (!host.optionsMismatch(at, sink)) throw new TypeError(what + "This document requires '" + THPO + "' assignment.");
    }
    if (html) markup = host.trustedText("TrustedHTML", markup, sink, what.slice(10, -2));
    return out();
  }
  // sinkOf is what a policy knows a method by.
  function sinkOf(C, where, full) { return (/^(before|after|replace)$/.test(where) ? "Node" : C.name) + " " + full; }
  function into(C, name, where) {
    if (!C) return;
    [true, false].forEach(function (safe) {
      var full = name + (safe ? "" : "Unsafe"), what = "Failed to execute '" + full + "' on '" + C.name + "': ", sink = sinkOf(C, where, full);
      method(C.prototype, full, 1, function (html, opts) {
        if (!(this instanceof C) || !host.isNode(this)) throw new TypeError("Illegal invocation");
        need(arguments.length, what);
        var self = this, check = function () {
          var bad = host.htmlCheck(self, where).split("\t");
          if (bad[0]) throw new DOMException(what + bad[1], bad[0]);
        };
        var o = safe ? options(opts, true, what, check).concat(str(html)) : compliant(this, opts, what, sink, [html], false, check);
        check();
        host.htmlInto(this, where, o[2], o[0], o[1], safe);
      });
    });
  }
  [["setHTML", "set"], ["appendHTML", "append"], ["prependHTML", "prepend"]].forEach(function (m) { into(g.Element, m[0], m[1]); into(g.ShadowRoot, m[0], m[1]); });
  [["afterHTML", "after"], ["beforeHTML", "before"], ["replaceWithHTML", "replace"]].forEach(function (m) { into(g.Element, m[0], m[1]); into(g.CharacterData, m[0], m[1]); });
  // The streams: what's written to one is parsed as it comes.
  var WritableStream = g.WritableStream, DOMException = g.DOMException, Promise = g.Promise;
  function streams(C, name, where) {
    if (!C || !WritableStream || !host.htmlStream) return;
    [true, false].forEach(function (safe) {
      var full = name + (safe ? "" : "Unsafe"), what = "Failed to execute '" + full + "' on '" + C.name + "': ", sink = sinkOf(C, where, full);
      method(C.prototype, full, 0, function (opts) {
        if (!(this instanceof C) || !host.isNode(this)) throw new TypeError("Illegal invocation");
        var self = this, check = function () {
          var bad = host.streamCheck(self, where).split("\t");
          if (bad[0]) throw new DOMException(what + bad[1], bad[0]);
        };
        var o = safe ? options(opts, true, what, check) : compliant(this, opts, what, sink, null, false, check);
        check();
        var h = host.htmlStream(this, where, o[0], o[1]);
        return new WritableStream({
          write: function (x) {
            var s, ok;
            try {
              if (typeof x === "symbol") throw new TypeError("Cannot stream symbols into HTML");
              s = String(x);
              ok = h.write(s);
            } finally {
              if (!ok) h.abort(); // (nothing more comes of what's waiting)
            }
            if (!ok) throw new DOMException("Failed to execute 'write' on 'WritableStreamDefaultWriter': The ref_node is no longer a child of the target.", "HierarchyRequestError");
          },
          close: function () { return new Promise(function (done) { h.close(done); }); },
          abort: function () { h.abort(); },
        });
      });
    });
  }
  [["streamHTML", "set"], ["streamAppendHTML", "append"], ["streamPrependHTML", "prepend"]].forEach(function (m) { streams(g.Element, m[0], m[1]); streams(g.ShadowRoot, m[0], m[1]); });
  [["streamAfterHTML", "after"], ["streamBeforeHTML", "before"], ["streamReplaceWithHTML", "replace"]].forEach(function (m) { streams(g.Element, m[0], m[1]); streams(g.CharacterData, m[0], m[1]); });
  [true, false].forEach(function (safe) {
    var name = safe ? "parseHTML" : "parseHTMLUnsafe", what = "Failed to execute '" + name + "' on 'Document': ";
    method(g.Document, name, 1, function (html, opts) {
      need(arguments.length, what);
      var o = safe ? options(opts, true, what).concat(str(html)) : compliant(g.document, opts, what, "Document parseHTMLUnsafe", [html], true);
      host.trustPass(o[2]);
      try { var d = new DOMParser().parseFromString(o[2], "text/html"); } finally { host.trustPass(); }
      if (!safe || o[0]) host.sanitizeDoc(d, o[0]);
      return d;
    });
  });
  var DOMParser = g.DOMParser;
})(globalThis);
