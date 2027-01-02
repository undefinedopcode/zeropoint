// The parts of a browser's globals made in JS, over the engine's host
// functions (__host): fetch, XMLHttpRequest, URL, TextEncoder and the
// like. Run once per page, before its scripts.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  // The global of o's realm when that's another window's (else
  // undefined): a method called on another window's object runs that
  // window's own, so what it makes is that realm's (the relevant realm).
  function otherRealm(o) { return host.relevantGlobal ? host.relevantGlobal(o) : undefined; }
  // Brand checks that hold for another same-origin window's objects too
  // (instanceof is this window's interfaces only).
  var abByteLength = Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "byteLength").get;
  function isArrayBuffer(x) { try { abByteLength.call(x); return true; } catch (e) { return false; } }
  // An interface's attributes, as accessors on its prototype over the
  // object's private slot (ro read-only, rw read-write), as WebIDL makes
  // them: nothing of the object's own among its keys.
  var $$slot = host.priv("slot");
  function slots(C, ro, rw) {
    function acc(k, w) {
      function st(o, set) { var s = o == null ? undefined : o[$$slot]; if (!s || !set && !(k in s)) throw new TypeError("Illegal invocation"); return s; }
      var d = { get: { ["get " + k]: function () { return st(this)[k]; } }["get " + k], enumerable: true, configurable: true };
      if (w) d.set = { ["set " + k]: function (v) { st(this, true)[k] = v; } }["set " + k];
      Object.defineProperty(C.prototype, k, d);
    }
    ro.forEach(function (k) { acc(k, false); });
    (rw || []).forEach(function (k) { acc(k, true); });
  }
  // The prelude's own state on its objects: private symbols, never
  // among the objects' keys (a page would see "_list" and the like).
  var $$ab = host.priv("abort"), $$ctl = host.priv("controller");
  var mediaSourceURL = null, mediaSourceRevoke = null; // (MediaSource's object URLs)
  var $$apply = host.priv("apply"), $$base = host.priv("base"), $$body = host.priv("body"), $$buf = host.priv("buf"), $$cb = host.priv("cb"), $$changed = host.priv("changed"), $$closed = host.priv("closed"), $$contents = host.priv("contents"), $$disabled = host.priv("disabled"), $$fire = host.priv("fire"), $$flush = host.priv("flush"), $$frames = host.priv("frames"), $$gen = host.priv("gen"), $$h = host.priv("h"), $$headers = host.priv("headers"), $$href = host.priv("href"), $$list = host.priv("list"), $$map = host.priv("map"), $$method = host.priv("method"), $$mime = host.priv("mime"), $$onmessage = host.priv("onmessage"), $$other = host.priv("other"), $$owner = host.priv("owner"), $$query = host.priv("query"), $$queue = host.priv("queue"), $$rej = host.priv("rej"), $$replace = host.priv("replace"), $$reply = host.priv("reply"), $$res = host.priv("res"), $$reset = host.priv("reset"), $$resolve = host.priv("resolve"), $$scheduled = host.priv("scheduled"), $$search = host.priv("search"), $$sent = host.priv("sent"), $$special = host.priv("special"), $$started = host.priv("started"), $$state = host.priv("state"), $$sync = host.priv("sync"), $$take = host.priv("take"), $$targets = host.priv("targets"), $$text = host.priv("text"), $$timing = host.priv("timing"), $$url = host.priv("url"), $$stream = host.priv("stream"), $$used = host.priv("used"), $$none = host.priv("none");

  function def(o, name, v) {
    // A built-in's name is its property's, as for the engine's own.
    if (typeof v === "function" && !v.name && typeof name === "string") Object.defineProperty(v, "name", { value: name, configurable: true });
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }

  // ---------------------------------------------- what the engine lacks --
  if (typeof Array.fromAsync !== "function") {
    def(Array, "fromAsync", async function fromAsync(items, map, self) {
      var out = [], i = 0;
      if (items != null && (items[Symbol.asyncIterator] || items[Symbol.iterator])) {
        for await (var v of items) out.push(map ? await map.call(self, v, i++) : v);
      } else {
        var o = Object(items), n = Math.min(Number(o.length) || 0, Number.MAX_SAFE_INTEGER);
        for (; i < n; i++) { var w = await o[i]; out.push(map ? await map.call(self, w, i) : w); }
      }
      return out;
    });
  }

  // ------------------------------------------------------- microtasks --
  // The interface errors name for what windows and workers both have.
  function scopeName() { return host.inWorker ? "WorkerGlobalScope" : "Window"; }
  var microtask = Promise.prototype.then, settled = Promise.resolve();
  def(g, "queueMicrotask", function queueMicrotask(f) {
    if (typeof f !== "function") throw new TypeError("Failed to execute 'queueMicrotask' on '" + scopeName() + "': parameter 1 is not of type 'Function'.");
    microtask.call(settled, host.callback ? function () { host.callback(f); } : f);
  });
  // (an idle period of 50 ms at most, from when the callback runs)
  function IdleDeadline() { throw new TypeError("Illegal constructor"); }
  var idleOf = new WeakMap(), idleNow = function () { return g.performance ? g.performance.now() : Date.now(); };
  function idle(o) { var x = idleOf.get(o); if (!x) throw new TypeError("Illegal invocation"); return x; }
  def(IdleDeadline.prototype, "constructor", IdleDeadline);
  Object.defineProperty(IdleDeadline.prototype, Symbol.toStringTag, { value: "IdleDeadline", configurable: true });
  Object.defineProperty(IdleDeadline.prototype, "didTimeout", { get: function didTimeout() { return idle(this).out; }, enumerable: true, configurable: true });
  Object.defineProperty(IdleDeadline.prototype, "timeRemaining", { value: function timeRemaining() { return Math.max(0, idle(this).end - idleNow()); }, writable: true, enumerable: true, configurable: true });
  def(g, "IdleDeadline", IdleDeadline);
  def(g, "requestIdleCallback", function requestIdleCallback(f) {
    if (typeof f !== "function") throw new TypeError("Failed to execute 'requestIdleCallback' on 'Window': parameter 1 is not of type 'Function'.");
    return g.setTimeout(function () {
      var d = Object.create(IdleDeadline.prototype);
      idleOf.set(d, { out: false, end: idleNow() + 49.9 });
      f(d);
    }, 1);
  });
  def(g, "cancelIdleCallback", function (id) { g.clearTimeout(id); });
  if (host.errorHook) host.errorHook(function (message, filename, lineno, colno, error) {
    return !host.fireTrusted(g, new g.ErrorEvent("error", { message: message, filename: filename, lineno: lineno, colno: colno, error: error, cancelable: true }));
  });
  if (host.reportException) def(g, "reportError", function reportError(e) {
    if (!arguments.length) throw new TypeError("Failed to execute 'reportError' on '" + scopeName() + "': 1 argument required, but only 0 present.");
    host.reportException(e);
  });
  else def(g, "reportError", function (err) {
    var ev;
    try {
      ev = new g.ErrorEvent("error", { cancelable: true, error: err, message: "Uncaught " + String(err) });
    } catch (e) { ev = null; }
    if (!ev || g.dispatchEvent(ev)) console.error("Uncaught " + (err && err.stack ? err.stack : err));
  });
  // ElementInternals: custom states (:state()), and form-associated
  // custom elements' part in forms: their values (FormData), validity,
  // labels, and the callbacks for their form, a reset and being disabled.
  var faceValues = new WeakMap(), faceElements = new WeakSet(), faceRefs = [], faceState = new WeakMap(), internalsOf = new WeakMap();
  function faceCall(el, name, args) {
    var f = host.ceForm(el, name);
    if (typeof f !== "function") return;
    host.ceCall(el, f, args);
  }
  function isFace(el) { return faceElements.has(el) || !!(el.constructor && el.constructor.formAssociated === true); }
  function faceOwner(el) { return host.formOwner(el); }
  function faceDisabled(el) {
    if (el.hasAttribute("disabled")) return true;
    for (var c = el, p = el.parentElement; p; c = p, p = p.parentElement) {
      if (p.localName === "fieldset" && p.hasAttribute("disabled")) {
        var lg = null;
        for (var k = p.firstElementChild; k; k = k.nextElementSibling) if (k.localName === "legend") { lg = k; break; }
        if (!(lg && lg === c)) return true;
      }
    }
    return false;
  }
  function faceNudge() {
    for (var i = 0; i < faceRefs.length; i++) {
      var el = faceRefs[i].deref();
      if (!el) { faceRefs.splice(i--, 1); continue; }
      var st = faceState.get(el), owner = faceOwner(el), dis = faceDisabled(el);
      if (owner !== st.owner) { st.owner = owner; faceCall(el, "formAssociatedCallback", [owner]); }
      if (dis !== st.disabled) { st.disabled = dis; faceCall(el, "formDisabledCallback", [dis]); }
    }
  }
  if (host.faceHook) host.faceHook(function (el) {
    if (el && !faceElements.has(el)) {
      faceElements.add(el); faceRefs.push(new WeakRef(el)); faceState.set(el, { owner: null, disabled: false });
    }
    faceNudge();
  });
  function CustomStateSet() { throw new TypeError("Illegal constructor"); }
  var statesOf = new WeakMap();
  function stateSet(el) {
    var s = Object.create(CustomStateSet.prototype);
    statesOf.set(s, { el: el, set: new Set() });
    return s;
  }
  function stateData(s) { var d = statesOf.get(s); if (!d) throw new TypeError("Illegal invocation"); return d; }
  CustomStateSet.prototype = {
    constructor: CustomStateSet,
    add: function add(v) { var d = stateData(this); v = String(v); d.set.add(v); host.customState(d.el, v, true); return this; },
    delete: function (v) { var d = stateData(this); v = String(v); var r = d.set.delete(v); if (r) host.customState(d.el, v, false); return r; },
    has: function has(v) { return stateData(this).set.has(String(v)); },
    clear: function clear() { var d = stateData(this); d.set.forEach(function (v) { host.customState(d.el, v, false); }); d.set.clear(); },
    forEach: function forEach(cb, thisArg) { var self = this; stateData(this).set.forEach(function (v) { cb.call(thisArg, v, v, self); }); },
    keys: function keys() { return stateData(this).set.values(); },
    values: function values() { return stateData(this).set.values(); },
    entries: function entries() { return stateData(this).set.entries(); },
    get size() { return stateData(this).set.size; }
  };
  CustomStateSet.prototype[Symbol.iterator] = CustomStateSet.prototype.values;
  def(g, "CustomStateSet", CustomStateSet);
  function ElementInternals() { throw new TypeError("Illegal constructor"); }
  var intData = new WeakMap();
  function idata(i, what, read) {
    var d = intData.get(i);
    if (!d) throw new TypeError("Illegal invocation");
    if (what && !isFace(d.el)) throw new DOMException("Failed to " + (read ? "read the '" + what + "' property from" : "execute '" + what + "' on") + " 'ElementInternals': The target element is not a form-associated custom element.", "NotSupportedError");
    return d;
  }
  var flagNames = ["badInput", "customError", "patternMismatch", "rangeOverflow", "rangeUnderflow", "stepMismatch", "tooLong", "tooShort", "typeMismatch", "valueMissing"];
  function faceWillValidate(el) { return !faceDisabled(el) && !el.hasAttribute("readonly") && !el.closest("datalist"); }
  function faceValid(el) { var d = intData.get(internalsOf.get(el)); return !d || d.valid; }
  function faceCheck(el, report) {
    if (!faceWillValidate(el) || faceValid(el)) return true;
    el.dispatchEvent(new g.Event("invalid", { cancelable: true }));
    return false;
  }
  ElementInternals.prototype = {
    get form() { return faceOwner(idata(this, "form", true).el); },
    get willValidate() { return faceWillValidate(idata(this, "willValidate", true).el); },
    get validity() { return host.faceValidity(idata(this, "validity", true).el); },
    get validationMessage() { return idata(this, "validationMessage", true).message; },
    get labels() { return host.faceLabels(idata(this, "labels", true).el); },
    get states() { return idata(this).states; },
    get shadowRoot() { return host.ceShadow(idata(this).el); },
    setFormValue: function setFormValue(value, state) {
      var d = idata(this, "setFormValue");
      if (value instanceof FormData) { var c = new FormData(); c[$$list] = value[$$list].slice(); value = c; }
      else if (value !== null && value !== undefined && !(isBlob(value))) value = String(value);
      else if (value === undefined) value = null;
      faceValues.set(d.el, value);
    },
    setValidity: function setValidity(flags, message, anchor) {
      var d = idata(this, "setValidity"), on = [], failed = "Failed to execute 'setValidity' on 'ElementInternals': ";
      if (flags !== undefined && flags !== null && typeof flags !== "object" && typeof flags !== "function") throw new TypeError(failed + "The provided value is not of type 'ValidityStateFlags'.");
      if (flags) for (var k of flagNames) if (flags[k]) on.push(k);
      if (message !== undefined) message = String(message);
      if (anchor !== undefined && !(anchor instanceof g.HTMLElement)) throw new TypeError(failed + "parameter 3 is not of type 'HTMLElement'.");
      if (on.length && !message) throw new TypeError(failed + "The second argument should not be empty if one or more flags in the first argument are true.");
      if (anchor && !host.holds(d.el, anchor)) throw new DOMException(failed + "The Element argument should be a shadow-including inclusive descendant of the target element.", "NotFoundError");
      d.valid = !on.length; d.message = on.length ? message.replace(/\r\n?/g, "\n") : "";
      host.ceValid(d.el, on);
    },
    checkValidity: function checkValidity() { return faceCheck(idata(this, "checkValidity").el, false); },
    reportValidity: function reportValidity() { return faceCheck(idata(this, "reportValidity").el, true); },
    constructor: ElementInternals
  };
  def(g, "ElementInternals", ElementInternals);
  def(g.HTMLElement.prototype, "attachInternals", function attachInternals() {
    var why = host.ceInternals(this);
    if (why) throw new DOMException("Failed to execute 'attachInternals' on 'HTMLElement': " + why, "NotSupportedError");
    if (internalsOf.has(this)) throw new DOMException("Failed to execute 'attachInternals' on 'HTMLElement': ElementInternals for the specified element was already attached.", "NotSupportedError");
    var i = Object.create(ElementInternals.prototype);
    intData.set(i, { el: this, states: stateSet(this), valid: true, message: "" });
    internalsOf.set(this, i);
    return i;
  });

  // ------------------------------------------------- XMLSerializer --
  // (dom.SerializeXML does it.)
  function XMLSerializer() {
    if (!(this instanceof XMLSerializer)) throw new TypeError("Failed to construct 'XMLSerializer': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
  }
  XMLSerializer.prototype.serializeToString = function (node) {
    if (!node || typeof node.nodeType !== "number") throw new TypeError("Failed to execute 'serializeToString' on 'XMLSerializer': parameter 1 is not of type 'Node'.");
    return host.xmlOf(node);
  };
  def(g, "XMLSerializer", XMLSerializer);

  // ------------------------------------------- constructable sheets --
  // CSSStyleSheet as scripts make them, for adoptedStyleSheets: their
  // rules kept as text, which documents and shadow roots that adopt them
  // are styled with (sent again whenever a sheet or the list changes).
  // noComments is CSS without its comments.
  function noComments(text) {
    return text.indexOf("/*") < 0 ? text : text.replace(/"(?:[^"\\]|\\[^])*"|'(?:[^'\\]|\\[^])*'|\/\*[^]*?(?:\*\/|$)/g, function (m) { return m[0] === "/" ? " " : m; });
  }
  // sheetRules is a sheet's rules, from its text (an @import after any
  // but @charset and @layer isn't one).
  function sheetRules(text, sh) {
    var started = false, begun = false; // (what can't come before an @import, or a @namespace, has)
    names.delete(sh);
    return splitRules(text).filter(function (r) {
      if (/^@import\b/i.test(r)) return !started;
      if (/^@namespace\b/i.test(r)) { started = true; return !begun; }
      if (!/^@(?:charset\b|layer\b[^{]*$)/i.test(r)) started = begun = true;
      return !/^@charset\b/i.test(r);
    }).map(function (r) {
      var made = makeRule(r, sh);
      if (made instanceof CSSNamespaceRule) named(sh, made);
      return made;
    }).filter(isRule);
  }
  // names are the namespaces sheets with any declare: prefix ("": the
  // default) → URL.
  var names = new WeakMap();
  function named(sh, r) {
    if (!names.has(sh)) names.set(sh, new Map());
    names.get(sh).set(r[$$f].prefix, r[$$f].namespaceURI);
  }
  function renamed(sh, rules) {
    names.delete(sh);
    rules.forEach(function (r) { if (r instanceof CSSNamespaceRule) named(sh, r); });
  }
  // selOK says whether t can be the selector of one of sh's style rules.
  function selOK(t, inRule, sh) {
    var m = sh && names.get(sh);
    return !host.ruleSelector || host.ruleSelector(t, inRule, m ? Array.from(m.keys()).join("|") : "");
  }
  function splitRules(text) {
    text = noComments(text);
    var out = [], depth = 0, start = 0, q = null, open = 0;
    for (var i = 0; i < text.length; i++) {
      var c = text[i];
      if (q) { if (c === "\\") i++; else if (c === q) q = null; continue; }
      if (c === '"' || c === "'") q = c;
      else if (c === "/" && text[i + 1] === "*") { var e = text.indexOf("*/", i + 2); i = e < 0 ? text.length : e + 1; }
      else if (depth === 0 && c === "\\") i++;
      else if (depth === 0 && (c === "(" || c === "[" || c === "{" && open > 0)) open++;
      else if (open > 0) { if (c === ")" || c === "]" || c === "}") open--; }
      else if (c === "{") depth++;
      else if (c === "}" && depth > 0 && --depth === 0) { out.push(text.slice(start, i + 1).trim()); start = i + 1; }
      else if (c === ";" && depth === 0) { var r = text.slice(start, i + 1).trim(); if (r.charAt(0) === "@") out.push(r); start = i + 1; }
    }
    return out.filter(function (r) { return r; });
  }
  // What CSSOM's objects are made of is theirs alone ([$$f]); what
  // scripts read of it is accessors on the interfaces' prototypes.
  var $$f = host.priv("cssom"), $$type = host.priv("type");
  function omClass(name, base) {
    var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
    C.prototype = Object.create(base ? base.prototype : Object.prototype, { constructor: { value: C, writable: true, configurable: true } });
    if (base) Object.setPrototypeOf(C, base);
    def(g, name, C);
    return C;
  }
  // parts is what o, a C, is made of.
  function parts(o, C) {
    var f = o !== null && typeof o === "object" && o instanceof C ? o[$$f] : undefined;
    if (!f) throw new TypeError("Illegal invocation");
    return f;
  }
  // attr gives C attribute k: get(f, o), or its part of that name; set
  // takes (f, value, o).
  function omAttr(C, k, get, set) {
    var d = Object.getOwnPropertyDescriptor(set ? {
      get [k]() { var f = parts(this, C); return get ? get(f, this) : f[k]; },
      set [k](v) { set(parts(this, C), v, this); },
    } : { get [k]() { var f = parts(this, C); return get ? get(f, this) : f[k]; } }, k);
    Object.defineProperty(C.prototype, k, d);
  }
  // promise: it answers with one (what it throws rejects it).
  function omMethod(C, name, length, fn, promise) {
    var m = promise ? { [name]() {
      try {
        var f = parts(this, C);
        if (arguments.length < length) throw new TypeError("Failed to execute '" + name + "' on '" + C.name + "': " + length + " argument" + (length > 1 ? "s" : "") + " required, but only " + arguments.length + " present.");
        return fn.apply(this, [f].concat(Array.prototype.slice.call(arguments)));
      } catch (e) { return Promise.reject(e); }
    } }[name] : { [name]() {
      var f = parts(this, C);
      if (arguments.length < length) throw new TypeError("Failed to execute '" + name + "' on '" + C.name + "': " + length + " argument" + (length > 1 ? "s" : "") + " required, but only " + arguments.length + " present.");
      return fn.apply(this, [f].concat(Array.prototype.slice.call(arguments)));
    } }[name];
    Object.defineProperty(m, "length", { value: length, configurable: true });
    Object.defineProperty(C.prototype, name, { value: m, writable: true, enumerable: true, configurable: true });
  }
  // indexed makes o's indexed properties arr's items, from index from on.
  function indexed(o, arr, from) {
    var had = o[$$f].shown || 0;
    for (var i = from; i < arr.length; i++) Object.defineProperty(o, i, { value: arr[i], enumerable: true, configurable: true });
    for (i = arr.length; i < had; i++) delete o[i];
    o[$$f].shown = arr.length;
  }
  function listClass(name) {
    var C = omClass(name);
    omAttr(C, "length", function (f) { return f.items.length; });
    omMethod(C, "item", 1, function (f, i) { var x = f.items[i >>> 0]; return x === undefined ? null : x; });
    Object.defineProperty(C.prototype, Symbol.iterator, { value: Array.prototype.values, writable: true, configurable: true });
    return C;
  }
  function makeList(C, items) {
    var l = Object.create(C.prototype);
    l[$$f] = { items: items };
    indexed(l, items, 0);
    return l;
  }
  var CSSRuleList = listClass("CSSRuleList"), StyleSheetList = listClass("StyleSheetList"), MediaList = listClass("MediaList");
  // A MediaList: its queries' texts, and what to do when they change.
  function mediaQueries(text) {
    text = String(text).trim();
    if (!text) return [];
    var out = [], depth = 0, start = 0;
    text = noComments(text);
    for (var i = 0; i < text.length; i++) {
      var c = text[i];
      if (c === "(" || c === "[") depth++;
      else if ((c === ")" || c === "]") && depth > 0) depth--;
      else if (c === "," && depth === 0) { out.push(text.slice(start, i)); start = i + 1; }
    }
    out.push(text.slice(start));
    return out.map(function (q) { return host.mediaOK && !host.mediaOK(q) ? "not all" : (norm(q.trim(), "media") || "not all").replace(/^all and /, ""); });
  }
  function mediaList(text, change) {
    var m = makeList(MediaList, mediaQueries(text));
    m[$$f].change = change;
    return m;
  }
  function mediaText(m) { return m[$$f].items.join(", "); }
  function setMedia(m, items) {
    m[$$f].items = items;
    indexed(m, items, 0);
    if (m[$$f].change) m[$$f].change();
  }
  omAttr(MediaList, "mediaText", function (f) { return f.items.join(", "); }, function (f, v, m) { setMedia(m, mediaQueries(v === null ? "" : v)); });
  omMethod(MediaList, "appendMedium", 1, function (f, q) {
    q = mediaQueries(q);
    if (q.length === 1 && f.items.indexOf(q[0]) < 0) setMedia(this, f.items.concat(q));
  });
  omMethod(MediaList, "deleteMedium", 1, function (f, medium) {
    var q = mediaQueries(medium), left = q.length === 1 ? f.items.filter(function (x) { return x !== q[0]; }) : f.items;
    if (q.length !== 1) return;
    if (left.length === f.items.length) throw new DOMException("Failed to execute 'deleteMedium' on 'MediaList': Failed to delete '" + medium + "'.", "NotFoundError");
    setMedia(this, left);
  });
  omMethod(MediaList, "toString", 0, function (f) { return f.items.join(", "); });

  // Rules, of the kinds CSSOM has (scripts test them with instanceof
  // and type): kept as their text, the parts scripts read made from it.
  var CSSRule = omClass("CSSRule");
  var ruleTypes = { STYLE_RULE: 1, CHARSET_RULE: 2, IMPORT_RULE: 3, MEDIA_RULE: 4, FONT_FACE_RULE: 5, PAGE_RULE: 6,
    KEYFRAMES_RULE: 7, KEYFRAME_RULE: 8, MARGIN_RULE: 9, NAMESPACE_RULE: 10, COUNTER_STYLE_RULE: 11, SUPPORTS_RULE: 12, FONT_FEATURE_VALUES_RULE: 14 };
  Object.keys(ruleTypes).forEach(function (k) {
    Object.defineProperty(CSSRule, k, { value: ruleTypes[k], enumerable: true });
    Object.defineProperty(CSSRule.prototype, k, { value: ruleTypes[k], enumerable: true });
  });
  omAttr(CSSRule, "type", function (f, r) { return r[$$type] || 0; });
  omAttr(CSSRule, "cssText", function (f, r) { return cssText(r); }, function () {});
  omAttr(CSSRule, "parentRule");
  omAttr(CSSRule, "parentStyleSheet", function (f, r) { return sheetOfRule(r); });
  // (a rule's sheet is its outermost rule's)
  function sheetOfRule(r) {
    var f = r[$$f];
    while (f.parentRule) f = f.parentRule[$$f];
    return f.sheet;
  }
  function ruleKind(name, type, base) {
    var C = omClass(name, base || CSSRule);
    if (type) C.prototype[$$type] = type;
    return C;
  }
  var CSSStyleRule = ruleKind("CSSStyleRule", 1), CSSGroupingRule = ruleKind("CSSGroupingRule", 0),
    CSSConditionRule = ruleKind("CSSConditionRule", 0, CSSGroupingRule),
    CSSMediaRule = ruleKind("CSSMediaRule", 4, CSSConditionRule), CSSSupportsRule = ruleKind("CSSSupportsRule", 12, CSSConditionRule),
    CSSImportRule = ruleKind("CSSImportRule", 3), CSSFontFaceRule = ruleKind("CSSFontFaceRule", 5), CSSPageRule = ruleKind("CSSPageRule", 6, CSSGroupingRule), CSSMarginRule = ruleKind("CSSMarginRule", 9),
    CSSKeyframesRule = ruleKind("CSSKeyframesRule", 7), CSSKeyframeRule = ruleKind("CSSKeyframeRule", 8),
    CSSNamespaceRule = ruleKind("CSSNamespaceRule", 10), CSSLayerBlockRule = ruleKind("CSSLayerBlockRule", 0, CSSGroupingRule),
    CSSLayerStatementRule = ruleKind("CSSLayerStatementRule", 0), CSSContainerRule = ruleKind("CSSContainerRule", 0, CSSConditionRule),
    CSSNestedDeclarations = ruleKind("CSSNestedDeclarations", 0),
    CSSViewTransitionRule = ruleKind("CSSViewTransitionRule", 0), CSSPositionTryRule = ruleKind("CSSPositionTryRule", 0),
    CSSFontPaletteValuesRule = ruleKind("CSSFontPaletteValuesRule", 0), CSSFontFeatureValuesRule = ruleKind("CSSFontFeatureValuesRule", 14), CSSCounterStyleRule = ruleKind("CSSCounterStyleRule", 11),
    CSSFunctionRule = ruleKind("CSSFunctionRule", 0, CSSGroupingRule), CSSFunctionDeclarations = ruleKind("CSSFunctionDeclarations", 0),
    CSSScopeRule = ruleKind("CSSScopeRule", 0, CSSGroupingRule), CSSPropertyRule = ruleKind("CSSPropertyRule", 0), CSSStartingStyleRule = ruleKind("CSSStartingStyleRule", 0, CSSGroupingRule);
  // descriptors is an at-rule's body's descriptors, by name, their values
  // with whitespace collapsed.
  function descriptors(body) {
    var d = {};
    body.split(";").forEach(function (part) {
      var i = part.indexOf(":");
      if (i < 0) return;
      var k = part.slice(0, i).trim().toLowerCase(), v = part.slice(i + 1).trim().replace(/\s+/g, " ");
      if (k && v) d[k] = v;
    });
    return d;
  }
  var $$src = host.priv("src"), $$cache = host.priv("cache"), $$shown = host.priv("shown"), $$head = host.priv("head");
  // (CSSStyleDeclaration's indexed getter makes it iterable, as WebIDL has it)
  if (g.CSSStyleDeclaration && !g.CSSStyleDeclaration.prototype[Symbol.iterator])
    Object.defineProperty(g.CSSStyleDeclaration.prototype, Symbol.iterator, { value: Array.prototype.values, writable: true, configurable: true });
  // ruleStyle is a rule's declarations as a CSSStyleDeclaration (the
  // engine's declaration block): changes to it change the rule, which
  // restyles the page. check: leave out values the styler rejects (not
  // for descriptors).
  // CSSPositionTryDescriptors: an @position-try rule's declarations (the
  // properties it takes).
  var CSSPositionTryDescriptors = function () { throw new TypeError("Illegal constructor"); };
  Object.defineProperty(CSSPositionTryDescriptors, "name", { value: "CSSPositionTryDescriptors" });
  CSSPositionTryDescriptors.prototype = Object.create(g.CSSStyleDeclaration.prototype, { constructor: { value: CSSPositionTryDescriptors, writable: true, configurable: true } });
  Object.defineProperty(g, "CSSPositionTryDescriptors", { value: CSSPositionTryDescriptors, writable: true, configurable: true });
  // CSSFunctionDescriptors: an @function's local variables and result.
  var CSSFunctionDescriptors = function () { throw new TypeError("Illegal constructor"); };
  Object.defineProperty(CSSFunctionDescriptors, "name", { value: "CSSFunctionDescriptors" });
  CSSFunctionDescriptors.prototype = Object.create(g.CSSStyleDeclaration.prototype, { constructor: { value: CSSFunctionDescriptors, writable: true, configurable: true } });
  Object.defineProperty(CSSFunctionDescriptors.prototype, "result", { configurable: true, enumerable: true,
    get: { result() { return this.getPropertyValue("result"); } }.result, set: { result(v) { this.setProperty("result", v); } }.result });
  Object.defineProperty(g, "CSSFunctionDescriptors", { value: CSSFunctionDescriptors, writable: true, configurable: true });
  function ruleStyle(body, r, check) {
    return host.styleDecl(body, typeof check === "string" ? check : check !== false, function () { ruleChanged(r); }, r);
  }
  // splitBody: a nested context's block (a style rule's, or a group
  // rule's within one) in order: runs of declarations ({decls}) and
  // rules ({rule}).
  function splitBody(body) {
    var out = [], depth = 0, start = 0, q = null;
    function decl(t) {
      t = t.trim(); if (!t) return;
      var last = out[out.length - 1];
      if (last && last.decls !== undefined) last.decls += " " + t; else out.push({ decls: t });
    }
    for (var i = 0, open = 0; i < body.length; i++) {
      var c = body[i];
      if (q) { if (c === "\\") i++; else if (c === q) q = null; continue; }
      if (c === '"' || c === "'") q = c;
      // (a {} in parentheses, or a custom property's value, isn't a rule)
      else if (depth === 0 && (c === "(" || c === "[" || c === "{" && (open > 0 || /^\s*--[-\w]*\s*:/.test(body.slice(start, i))))) open++;
      else if (open > 0) { if (c === ")" || c === "]" || c === "}") open--; }
      else if (c === "/" && body[i + 1] === "*") { var e = body.indexOf("*/", i + 2); i = e < 0 ? body.length : e + 1; }
      else if (c === "{") depth++;
      else if (c === "}" && depth > 0 && --depth === 0) { out.push({ rule: body.slice(start, i + 1).trim() }); start = i + 1; }
      else if (c === ";" && depth === 0) { var t = body.slice(start, i + 1).trim(); if (t.charAt(0) === "@") out.push({ rule: t }); else decl(t); start = i + 1; }
    }
    decl(body.slice(start));
    return out;
  }
  // nestSel: a nested rule's selector list, each relative one made
  // absolute with "& " (as CSSOM gives them).
  function nestSel(sel) {
    var parts = [], depth = 0, start = 0;
    for (var i = 0; i < sel.length; i++) {
      var c = sel[i];
      if (c === "(" || c === "[") depth++;
      else if ((c === ")" || c === "]") && depth > 0) depth--;
      else if (c === "," && depth === 0) { parts.push(sel.slice(start, i)); start = i + 1; }
    }
    parts.push(sel.slice(start));
    return parts.map(function (p) { p = p.trim(); return p.indexOf("&") >= 0 ? p : "& " + p; }).join(", ");
  }
  // A rule's cssText: its source until it has rules of its own or
  // changes, then serialized from its parts (which the engine is sent).
  // cssText is of its parts always, but for the kinds without any read.
  function block(t) { return "{ " + (t ? t + " " : "") + "}"; }
  function cssText(r) {
    var f = r[$$f];
    if (r instanceof CSSNestedDeclarations || r instanceof CSSFunctionDeclarations) return f.style.cssText;
    if (r instanceof CSSKeyframesRule) return (f.webkit ? "@-webkit-keyframes " : "@keyframes ") + host.keyframesName(f.name, false) + " { \n" + f.rules.map(function (k) { return "  " + cssText(k) + "\n"; }).join("") + "}";
    if (r instanceof CSSKeyframeRule) return f.keyText + " " + block(f.style.cssText);
    if (r instanceof CSSPageRule) return "@page " + (f.selectorText ? f.selectorText + " " : "") + block([f.style.cssText].concat(f.rules.map(cssText)).filter(Boolean).join(" "));
    if (r instanceof CSSMarginRule) return "@" + f.name + " " + block(f.style.cssText);
    if (r instanceof CSSFontFaceRule) return "@font-face " + block(f.style.cssText);
    if (r instanceof CSSFontPaletteValuesRule) return "@font-palette-values " + g.CSS.escape(f.name) + " " + block([["font-family", f.fontFamily], ["base-palette", f.basePalette], ["override-colors", f.overrideColors]].map(function (d) { return d[1] && d[0] + ": " + d[1] + ";"; }).filter(Boolean).join(" "));
    if (r instanceof CSSCounterStyleRule) return counterText(f);
    if (r instanceof CSSFontFeatureValuesRule) return featuresText(f);
    if (r instanceof CSSImportRule) return importText(f);
    if (r instanceof CSSFunctionRule) return ruleText0(r, true);
    if (r instanceof CSSGroupingRule) {
      if (r[$$shown] === undefined) r[$$shown] = ruleText0(r, true);
      return r[$$shown];
    }
    return ruleText(r);
  }
  function ruleText(r) {
    if (r instanceof CSSNestedDeclarations || r instanceof CSSFunctionDeclarations) return r[$$f].style.cssText;
    if (r[$$src] !== null) return r[$$src];
    if (r[$$cache] === undefined) r[$$cache] = ruleText0(r);
    return r[$$cache];
  }
  function ruleText0(r, shown) {
    if (!shown && r[$$src] !== null) return r[$$src];
    var f = r[$$f], lines = [], decls = f.style ? f.style.cssText : "";
    var style = r instanceof CSSStyleRule, head = style ? f.selectorText : r instanceof CSSMediaRule ? "@media " + mediaText(f.media) : r[$$head];
    if (r instanceof CSSFunctionRule) return head + " { " + f.rules.map(function (k) { return (shown ? cssText(k) : ruleText(k)) + " "; }).join("") + "}";
    if (r instanceof CSSPositionTryRule) return "@position-try " + f.name + " " + block(decls);
    if (r instanceof CSSKeyframesRule || r instanceof CSSPageRule || r instanceof CSSFontFaceRule || r instanceof CSSCounterStyleRule || r instanceof CSSFontFeatureValuesRule || r instanceof CSSFontPaletteValuesRule || r instanceof CSSImportRule) return cssText(r);
    if (!(f.rules && f.rules.length)) return style ? head + " " + block(decls) : head + " {\n}";
    if (decls) lines.push(decls);
    f.rules.forEach(function (k) { lines.push(shown ? cssText(k) : ruleText(k)); });
    // (each on a line of its own, indented; a child's own lines aren't)
    return head + " {\n" + lines.map(function (l) { return "  " + l; }).join("\n") + "\n}";
  }
  function ruleChanged(r) {
    for (var a = r; a; a = a[$$f].parentRule) { a[$$src] = null; a[$$cache] = a[$$shown] = undefined; }
    var sh = sheetOfRule(r);
    if (sh) changed(sh);
  }
  // checkSelector throws if style rule t (a rule put in a sheet, or in
  // another rule) has a selector that isn't one.
  function checkSelector(t, inRule, sh) {
    t = t.replace(/\/\*[\s\S]*?\*\//g, "").trim();
    var open = t.indexOf("{"), head = t.slice(0, open);
    if (t.charAt(0) === "@" || open < 0 || !host.ruleSelector || head.split('"').length % 2 === 0 || head.split("'").length % 2 === 0) return;
    if (!selOK(head, inRule, sh)) throw new DOMException("Failed to execute 'insertRule' on '" + (inRule ? "CSSGroupingRule': the rule '" + t + "' is invalid and cannot be parsed." : "CSSStyleSheet': Failed to parse the rule '" + t + "'."), "SyntaxError");
  }
  // oneRule says t is no more than a rule.
  function oneRule(t) {
    var rs = splitRules(t);
    return !rs.length || rs.length === 1 && rs[0] === noComments(t).trim();
  }
  // A rule's child rules (cssRules, insertRule, deleteRule): in a
  // nested context, declarations among them are CSSNestedDeclarations.
  function childRules(rule, body, sheet, nest, skipFirstDecls) {
    body = noComments(body);
    var ps = nest ? splitBody(body) : splitRules(body).map(function (t) { return { rule: t }; });
    if (skipFirstDecls && ps.length && ps[0].decls !== undefined) ps.shift();
    rule[$$f].nested = nest;
    rule[$$f].rules = ps.map(function (p) { return p.rule !== undefined ? makeRule(p.rule, sheet, rule) : nestedDecls(p.decls, sheet, rule); }).filter(isRule);
  }
  function nestedDecls(text, sheet, parent) {
    var fn = parent && parent[$$f].fn, r = Object.create((fn ? CSSFunctionDeclarations : CSSNestedDeclarations).prototype);
    r[$$f] = { parentRule: parent || null, sheet: sheet, style: ruleStyle(text, r, fn ? "function" : undefined) };
    if (fn) Object.setPrototypeOf(r[$$f].style, CSSFunctionDescriptors.prototype);
    return r;
  }
  // norm is a selector's, or (kind "media", "query") a condition's text
  // as CSSOM has it.
  // sh: its sheet.
  function norm(t, kind, sh) {
    if (!host.selectorText || !t) return t;
    if (kind) return host.queryText(t, kind === "media");
    var m = sh && names.get(sh), all = m && m.has(""), same = [];
    if (all) m.forEach(function (u, p) { if (p && u === m.get("")) same.push(p); });
    return host.selectorText(t, !!all, same.length ? same.join("|") : undefined);
  }
  // blockAt is where a rule's block starts (not a { in a string), or -1.
  function blockAt(text) {
    for (var i = 0, q = null, open = 0; i < text.length; i++) {
      var c = text[i];
      if (c === "\\") i++;
      else if (q) { if (c === q) q = null; }
      else if (c === '"' || c === "'") q = c;
      else if (c === "(" || c === "[" || c === "{" && open > 0) open++;
      else if (open > 0) { if (c === ")" || c === "]" || c === "}") open--; }
      else if (c === "{") return i;
    }
    return -1;
  }
  // importCond says whether a supports() condition in an @import is one a
  // browser reads (display: foo is; foo: bar, a declaration of nothing
  // known, isn't).
  function importCond(s) { return /^(?:not\b|\(|[-\w]+\()/i.test(s) || host.cssSupports("(" + s + ")"); }
  // A rule's declarations, which assigning text to sets.
  function styleAttr(C, fixed) { omAttr(C, "style", null, fixed ? undefined : function (f, v) { f.style.cssText = v; }); }
  [CSSStyleRule, CSSPageRule, CSSKeyframeRule, CSSMarginRule, CSSNestedDeclarations, CSSPositionTryRule, CSSFunctionDeclarations].forEach(function (C) { styleAttr(C); });
  styleAttr(CSSFontFaceRule, true);
  [[CSSMarginRule, "name"], [CSSLayerBlockRule, "name"], [CSSLayerStatementRule, "nameList"], [CSSScopeRule, "start end"], [CSSContainerRule, "containerName containerQuery conditions"],
    [CSSPropertyRule, "name syntax inherits initialValue"], [CSSViewTransitionRule, "navigation types"], [CSSFunctionRule, "name returnType"],
    [CSSPositionTryRule, "name"], [CSSFontPaletteValuesRule, "name fontFamily basePalette overrideColors"], [CSSNamespaceRule, "namespaceURI prefix"],
    [CSSImportRule, "href layerName styleSheet supportsText"]].forEach(function (c) { c[1].split(" ").forEach(function (k) { omAttr(c[0], k); }); });
  omAttr(CSSConditionRule, "conditionText", function (f) { return f.media ? mediaText(f.media) : f.conditionText; });
  [CSSMediaRule, CSSImportRule].forEach(function (C) { omAttr(C, "media", null, function (f, v) { setMedia(f.media, mediaQueries(v)); }); });
  omMethod(CSSFunctionRule, "getParameters", 0, function (f) {
    return f.params.map(function (p) { var o = { name: p[0], type: p[1] }; if (p[2] !== null) o.defaultValue = p[2]; return o; });
  });
  omAttr(CSSPageRule, "selectorText", null, function (f, v, r) {
    v = String(v).trim();
    if (v && !/^(?:[-\w]*(?::(?:first|left|right|blank))*)(?:\s*,\s*[-\w]*(?::(?:first|left|right|blank))*)*$/i.test(v)) return;
    f.selectorText = pageSel(v);
    ruleChanged(r);
  });
  function pageSel(t) { return t.replace(/:[-\w]+/g, function (p) { return p.toLowerCase(); }); }
  omAttr(CSSStyleRule, "selectorText", null, function (f, v, r) {
    v = String(v).trim();
    var sh = sheetOfRule(r);
    if (!v || !selOK(v, f.nest || !!f.parentRule, sh)) return; // (kept as it is)
    v = norm(v, null, sh);
    f.selectorText = f.nest ? nestSel(v) : v;
    ruleChanged(r);
  });

  // The rules of a sheet or rule (f.rules): cssRules is a list that's
  // always the same one, made when a script first asks.
  function rulesOf(f, o) {
    if (f.load) { // (a sheet's, made when first asked for)
      var got = f.load(o);
      if (!got) return f.rules; // (an imported one still to come)
      f.load = null;
      if (f.list) { Array.prototype.push.apply(f.rules, got); indexed(f.list, f.rules, 0); } else f.rules = got;
    }
    return f.rules;
  }
  function listOf(f, o) { rulesOf(f, o); return f.list || (f.list = makeList(CSSRuleList, f.rules)); }
  // splice puts rules put in place of f's n at at.
  function splice(f, at, n, put) {
    var gone = f.rules.splice.apply(f.rules, [at, n].concat(put));
    gone.forEach(function (r) {
      var rf = r[$$f];
      rf.parentRule = rf.sheet = null;
      if (rf.styleSheet) rf.styleSheet[$$f].parentStyleSheet = null;
    });
    if (f.list) indexed(f.list, f.rules, at);
  }
  function whereRule(what, C, i, max) {
    i = Number(i) >>> 0;
    if (i > max) throw new DOMException("Failed to execute '" + what + "' on '" + C + "': The index provided (" + i + ") is larger than the maximum index (" + max + ").", "IndexSizeError");
    return i;
  }
  [CSSGroupingRule, CSSStyleRule].forEach(function (C) {
    omAttr(C, "cssRules", listOf);
    omMethod(C, "insertRule", 1, function (f, t, i) {
      var rule = this, sheet = sheetOfRule(rule), bad = "Failed to execute 'insertRule' on '" + C.name + "': the rule '" + t + "' is invalid and cannot be parsed.";
      i = whereRule("insertRule", C.name, i === undefined ? 0 : i, f.rules.length);
      t = String(t).trim();
      if (f.nested && t.indexOf("{") < 0 && t.charAt(0) !== "@") {
        var bare = nestedDecls(t, sheet, rule);
        if (bare.style.length) { splice(f, i, 0, [bare]); ruleChanged(rule); return i; }
      }
      if (t.indexOf("{") < 0 && !/^@(import|namespace|layer)\b/i.test(t)) throw new DOMException(bad, "SyntaxError");
      if (/^@(import|namespace)\b/i.test(t)) throw new DOMException("Failed to execute 'insertRule' on '" + C.name + "': '" + /^@\w+/.exec(t)[0] + "' rules cannot be inserted inside a group rule.", "HierarchyRequestError");
      if (!oneRule(t)) throw new DOMException(bad, "SyntaxError");
      checkSelector(t, true, sheet);
      var made = makeRule(t, sheet, rule);
      if (!made) throw new DOMException(bad, "SyntaxError");
      splice(f, i, 0, [made]);
      ruleChanged(rule);
      return i;
    });
    omMethod(C, "deleteRule", 1, function (f, i) {
      i = whereRule("deleteRule", C.name, i, f.rules.length - 1);
      splice(f, i, 1, []);
      ruleChanged(this);
    });
  });

  // @keyframes: its keyframes, by index too.
  omAttr(CSSKeyframesRule, "name", null, function (f, v, r) { f.name = String(v); ruleChanged(r); });
  omAttr(CSSKeyframesRule, "cssRules", listOf);
  omAttr(CSSKeyframesRule, "length", function (f) { return f.rules.length; });
  function frameRule(t, r) {
    var o = t.indexOf("{"), key = o < 0 ? null : keyText(t.slice(0, o)), k = Object.create(CSSKeyframeRule.prototype);
    if (key === null) return null;
    k[$$f] = { parentRule: r, sheet: null, keyText: key };
    k[$$f].style = ruleStyle(t.slice(o + 1, t.lastIndexOf("}")), k, "keyframe");
    return k;
  }
  function frameAt(f, key) {
    key = keyText(String(key));
    for (var i = f.rules.length - 1; i >= 0; i--) if (key !== null && f.rules[i][$$f].keyText === key) return i;
    return -1;
  }
  omMethod(CSSKeyframesRule, "appendRule", 1, function (f, rule) {
    rule = noComments(String(rule)).trim();
    var k = oneRule(rule) ? frameRule(rule, this) : null;
    if (!k) return;
    splice(f, f.rules.length, 0, [k]);
    indexed(this, f.rules, f.rules.length - 1);
    ruleChanged(this);
  });
  omMethod(CSSKeyframesRule, "deleteRule", 1, function (f, select) {
    var i = frameAt(f, select);
    if (i < 0) return;
    splice(f, i, 1, []);
    indexed(this, f.rules, i);
    ruleChanged(this);
  });
  omMethod(CSSKeyframesRule, "findRule", 1, function (f, select) { var i = frameAt(f, select); return i < 0 ? null : f.rules[i]; });
  omAttr(CSSKeyframeRule, "keyText", null, function (f, v, r) {
    var key = keyText(String(v));
    if (key === null) throw new DOMException("Failed to set the 'keyText' property on 'CSSKeyframeRule': The key '" + v + "' is invalid and cannot be parsed", "SyntaxError");
    f.keyText = key;
    ruleChanged(r);
  });
  // keyText is a keyframe's selector: percentages (null: it isn't one).
  function keyText(t) {
    var ok = true, out = t.split(",").map(function (s) {
      s = s.trim().toLowerCase();
      if (s === "from") return "0%";
      if (s === "to") return "100%";
      var m = /^(?:[-\w]+\s+)?([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)%$/.exec(s);
      if (!m || !(Number(m[1]) >= 0 && Number(m[1]) <= 100)) ok = false;
      return m && m[0].indexOf(" ") < 0 ? Number(m[1]) + "%" : s;
    });
    return ok ? out.join(", ") : null;
  }

  // @counter-style's descriptors: what each takes, as it's written out,
  // or null.
  var counterKeys = ["system", "symbols", "additive-symbols", "negative", "prefix", "suffix", "range", "pad", "speak-as", "fallback"];
  // (names that can't be, and the predefined ones, whose case doesn't matter)
  var noNames = /^(none|initial|inherit|unset|revert|revert-layer|default)$/i, fixedNames = /^(decimal|disc|square|circle|disclosure-open|disclosure-closed)$/i;
  var knownNames = new Set(("decimal decimal-leading-zero arabic-indic armenian upper-armenian lower-armenian bengali cambodian khmer cjk-decimal devanagari georgian gujarati " +
    "gurmukhi hebrew kannada lao malayalam mongolian myanmar oriya persian lower-roman upper-roman tamil telugu thai tibetan lower-alpha lower-latin upper-alpha upper-latin " +
    "lower-greek hiragana hiragana-iroha katakana katakana-iroha disc circle square disclosure-open disclosure-closed cjk-earthly-branch cjk-heavenly-stem japanese-informal " +
    "japanese-formal korean-hangul-formal korean-hanja-informal korean-hanja-formal simp-chinese-informal simp-chinese-formal trad-chinese-informal trad-chinese-formal " +
    "cjk-ideographic ethiopic-numeric japanese korean-hangul korean-hanja simp-chinese trad-chinese nko-ordinal hausa").split(" "));
  function counterName(t) { var l = t.toLowerCase(); return knownNames.has(l) ? l : t; }
  function cssUnescape(t) {
    return t.replace(/\\(?:([\da-f]{1,6})\s?|\n|([^]))/gi, function (_, hex, c) { var n = parseInt(hex, 16); return hex ? String.fromCodePoint(n > 0 && n < 0x110000 ? n : 0xfffd) : c || ""; });
  }
  // cssString is a string token written with double quotes.
  function cssString(t) {
    return '"' + cssUnescape(t.slice(1, -1)).replace(/["\\]/g, "\\$&") + '"';
  }
  function counterValue(k, v) {
    var ts = [], re = /\s*(?:("(?:[^"\\]|\\[^])*"|'(?:[^'\\]|\\[^])*')|(url\(\s*(?:"[^"]*"|'[^']*'|[^)]*)\s*\)|(?:repeating-)?(?:linear|radial|conic)-gradient\((?:[^()]|\([^()]*\))*\))|([+-]?\d+(?![-\w.%]))|(-?(?:[a-z_\u0080-\uffff]|\\[\da-f]{1,6}\s?|\\.|--)(?:[-\w\u0080-\uffff]|\\[\da-f]{1,6}\s?|\\.)*)|(,))\s*/iy, m;
    v = noComments(String(v)).trim();
    while (re.lastIndex < v.length) {
      m = re.exec(v);
      if (!m) return null;
      ts.push(m[1] ? { sym: cssString(m[1]) } : m[2] ? { sym: m[2].replace(/^url\(\s*(["']?)([^]*?)\1\s*\)$/i, function (_, q, u) { return "url(" + JSON.stringify(u) + ")"; }) } : m[3] ? { num: Number(m[3]) }
        : m[4] ? { sym: m[4], id: m[4].toLowerCase() } : { comma: true });
      if (m[4] && noNames.test(m[4])) return null;
    }
    var n = ts.length, list = [[]], sym = function (t) { return t && t.sym !== undefined; }, num = function (t) { return t && t.num !== undefined; };
    ts.forEach(function (t) { if (t.comma) list.push([]); else list[list.length - 1].push(t); });
    var flat = list.length === 1;
    switch (k) {
      case "system":
        if (!flat || !n || !ts[0].id) return null;
        if (n === 1 && /^(cyclic|numeric|alphabetic|symbolic|additive|fixed)$/.test(ts[0].id)) return ts[0].id;
        if (n === 2 && ts[0].id === "fixed" && num(ts[1])) return ts[1].num === 1 ? "fixed" : "fixed " + ts[1].num;
        return n === 2 && ts[0].id === "extends" && ts[1].id && ts[1].id !== "none" ? "extends " + counterName(ts[1].sym) : null;
      case "symbols": return flat && n && ts.every(sym) ? ts.map(function (t) { return t.sym; }).join(" ") : null;
      case "prefix": case "suffix": return n === 1 && sym(ts[0]) ? ts[0].sym : null;
      case "negative": return flat && (n === 1 || n === 2) && ts.every(sym) ? ts.map(function (t) { return t.sym; }).join(" ") : null;
      case "fallback": return n === 1 && ts[0].id && ts[0].id !== "none" ? counterName(ts[0].sym) : null;
      case "speak-as": return n === 1 && ts[0].id && ts[0].id !== "none" ? (/^(auto|bullets|numbers|words|spell-out)$/.test(ts[0].id) ? ts[0].id : counterName(ts[0].sym)) : null;
      case "pad": case "additive-symbols":
        var last = Infinity, ok = n > 0 && (k !== "pad" || flat), out = list.map(function (p) {
          var a = p.find(num), b = p.find(sym);
          if (p.length !== 2 || !a || !b || a.num < 0 || a.num >= last) { ok = false; return ""; }
          last = a.num;
          return a.num + " " + b.sym;
        });
        return ok ? out.join(", ") : null;
      case "range":
        if (n === 1 && ts[0].id === "auto") return "auto";
        var fine = n > 0, rs = list.map(function (p) {
          var a = p[0], b = p[1], end = function (t) { return num(t) || t && t.id === "infinite"; };
          if (p.length !== 2 || !end(a) || !end(b) || num(a) && num(b) && a.num > b.num) { fine = false; return ""; }
          return (num(a) ? a.num : "infinite") + " " + (num(b) ? b.num : "infinite");
        });
        return fine ? rs.join(", ") : null;
    }
    return null;
  }
  // @font-feature-values: a map from names to numbers for each kind.
  var featureKinds = ["annotation", "ornaments", "stylistic", "swash", "character-variant", "styleset"], featuresOf = new WeakMap();
  function featuresText(f) {
    return "@font-feature-values " + f.fontFamily + " { " + featureKinds.map(function (k) {
      var m = featuresOf.get(f.maps[k]).m, t = "";
      m.forEach(function (v, n) { t += host.keyframesName(n, false) + ": " + v.join(" ") + "; "; });
      return t && "@" + k + " { " + t + "} ";
    }).join("") + "}";
  }
  function featureState(o) {
    var s = featuresOf.get(o);
    if (!s) throw new TypeError("Illegal invocation");
    return s;
  }
  var FeatureMap = {
    get size() { return featureState(this).m.size; },
    entries() { return featureState(this).m.entries(); },
    forEach(callback) {
      var self = this, m = featureState(this).m;
      if (typeof callback !== "function") throw new TypeError("Failed to execute 'forEach' on 'CSSFontFeatureValuesMap': parameter 1 is not of type 'Function'.");
      m.forEach(function (v, k) { callback.call(this, v, k, self); }, arguments[1]);
    },
    get(key) { return featureState(this).m.get(String(key)); },
    has(key) { return featureState(this).m.has(String(key)); },
    keys() { return featureState(this).m.keys(); },
    values() { return featureState(this).m.values(); },
    clear() { var s = featureState(this); s.m.clear(); ruleChanged(s.r); },
    delete(key) { var s = featureState(this), had = s.m.delete(String(key)); if (had) ruleChanged(s.r); return had; },
    set(name, values) {
      var s = featureState(this);
      if (arguments.length < 2) throw new TypeError("Failed to execute 'set' on 'CSSFontFeatureValuesMap': 2 arguments required, but only " + arguments.length + " present.");
      s.m.set(String(name), (values !== null && typeof values === "object" && values[Symbol.iterator] ? Array.from(values) : [values]).map(function (v) { return v >>> 0; }));
      ruleChanged(s.r);
    }
  };
  Object.defineProperty(FeatureMap, Symbol.iterator, { value: FeatureMap.entries, writable: true, configurable: true });
  Object.defineProperty(FeatureMap, Symbol.toStringTag, { value: "CSSFontFeatureValuesMap", configurable: true });
  function featureMap(r, list) {
    var o = Object.create(FeatureMap);
    featuresOf.set(o, { r: r, m: new Map(list) });
    return o;
  }
  omAttr(CSSFontFeatureValuesRule, "fontFamily", null, function (f, v, r) {
    f.fontFamily = host.featureFamilies(String(v).split(",").map(function (s) { return s.trim(); }).filter(Boolean));
    ruleChanged(r);
  });
  featureKinds.forEach(function (k) {
    omAttr(CSSFontFeatureValuesRule, k.replace(/-(\w)/g, function (_, c) { return c.toUpperCase(); }), function (f) { return f.maps[k]; });
  });
  counterKeys.forEach(function (k) {
    omAttr(CSSCounterStyleRule, k.replace(/-(\w)/g, function (_, c) { return c.toUpperCase(); }), function (f) { return f.desc.get(k) || ""; }, function (f, v, r) {
      v = counterValue(k, v);
      if (v === null) return;
      // (a system can't become another, nor symbols be too few for theirs)
      var system = f.desc.get("system") || "symbolic", alg = function (s) { return s.split(" ")[0]; };
      if (k === "system" && alg(v) !== alg(system)) return;
      if (/^extends/.test(system) && (k === "symbols" || k === "additive-symbols")) return;
      if (k === "symbols" && /^(alphabetic|numeric)/.test(system) && !/\s/.test(v.replace(/"(?:[^"\\]|\\[^])*"/g, '""'))) return;
      f.desc.set(k, v);
      ruleChanged(r);
    });
  });
  omAttr(CSSCounterStyleRule, "name", null, function (f, v, r) {
    v = String(v).trim();
    if (!counterNameOK(v)) return;
    f.name = counterName(v);
    ruleChanged(r);
  });
  function counterNameOK(v) {
    return /^-?(?:[a-z_\u0080-\uffff]|\\[\da-f]{1,6}\s?|\\.|--)(?:[-\w\u0080-\uffff]|\\[\da-f]{1,6}\s?|\\.)*$/i.test(v) && !noNames.test(v) && !fixedNames.test(v);
  }
  function counterText(f) {
    var t = "@counter-style " + f.name + " { ";
    f.desc.forEach(function (v, k) { t += k + ": " + v + "; "; });
    return t + "}";
  }
  function importText(f) {
    var m = mediaText(f.media);
    return "@import url(" + JSON.stringify(f.href) + ")" + (f.layerName === null ? "" : f.layerName ? " layer(" + f.layerName + ")" : " layer") +
      (f.supportsText === null ? "" : " supports(" + f.supportsText + ")") + (m ? " " + m : "") + ";";
  }
  // CSSPositionTryDescriptors' properties, both ways of writing them.
  "align-self block-size bottom height inline-size inset inset-block inset-block-end inset-block-start inset-inline inset-inline-end inset-inline-start justify-self left margin margin-block margin-block-end margin-block-start margin-bottom margin-inline margin-inline-end margin-inline-start margin-left margin-right margin-top max-block-size max-height max-inline-size max-width min-block-size min-height min-inline-size min-width place-self position-anchor position-area right top width".split(" ").forEach(function (p) {
    var camel = p.replace(/-(\w)/g, function (_, c) { return c.toUpperCase(); });
    (camel === p ? [p] : [p, camel]).forEach(function (k) {
      Object.defineProperty(CSSPositionTryDescriptors.prototype, k, Object.getOwnPropertyDescriptor({
        get [k]() { return this.getPropertyValue(p); }, set [k](v) { this.setProperty(p, v); } }, k));
    });
  });
  // importedSheet is an @import's sheet.
  function importedSheet(rule, parent, im) {
    var sh = newSheet({ ownerRule: rule, parentStyleSheet: parent, href: im[5], media: rule[$$f].media });
    sh[$$f].load = function () {
      var t = im[4] !== null ? im[4] : host.importedText(im[5]);
      return t === null ? null : sheetRules(t, sh);
    };
    return sh;
  }
  function inScope(r) {
    while (r && r instanceof CSSGroupingRule && !(r instanceof CSSScopeRule)) r = r[$$f].parentRule;
    return !!r && r instanceof CSSScopeRule;
  }
  function makeRule(text, sheet, parent) {
    text = noComments(text).trim();
    var at = /^@([-\w]+)\s*/.exec(text), open = at && at[1].toLowerCase() === "import" ? -1 : blockAt(text), r, f = { parentRule: parent || null, sheet: sheet };
    var head = (open < 0 ? text : text.slice(0, open)).trim(), body = open < 0 ? "" : text.slice(open + 1, text.lastIndexOf("}"));
    var name = at ? at[1].toLowerCase().replace(/^-\w+-(?=keyframes$)/, "") : "";
    var prelude = at ? head.slice(at[0].length).replace(/;$/, "").trim() : head;
    var up = parent ? parent[$$f] : null, nest = !!up && (parent instanceof CSSStyleRule || !!up.nest);
    var inDecls = nest || !!up && !!up.decls;
    var ok = function (kind, a, b) { return !host.ruleOK || host.ruleOK(kind, prelude, a, b); };
    if (parent instanceof CSSPageRule) {
      if (!at || open < 0 || !marginNames.test(at[1]) || prelude) return null;
      r = Object.create(CSSMarginRule.prototype); r[$$f] = f;
      f.name = at[1].toLowerCase(); f.style = ruleStyle(body, r); r[$$src] = null; r[$$head] = "@" + f.name;
      return r;
    }
    var make = function (C) { r = Object.create(C.prototype); r[$$f] = f; };
    var nested = function (decls) { f.nest = decls ? false : nest; f.decls = decls || inDecls; if (up && up.fn) f.fn = true; childRules(r, body, sheet, decls || inDecls, false); };
    switch (name) {
      case "": {
        if (!selOK(prelude, nest || inScope(parent), sheet)) return null;
        make(CSSStyleRule); prelude = norm(prelude, null, sheet); f.selectorText = nest ? nestSel(prelude) : prelude; f.nest = nest;
        var ps = splitBody(body);
        f.style = ruleStyle(ps.length && ps[0].decls !== undefined ? ps[0].decls : "", r);
        childRules(r, body, sheet, true, true);
        break;
      }
      case "media": make(CSSMediaRule); f.media = mediaList(prelude, function () { ruleChanged(r); }); nested(); break;
      case "supports": if (!host.supportsOK(prelude)) return null; make(CSSSupportsRule); f.conditionText = prelude; nested(); break;
      case "container": {
        var cq = host.containerText(prelude), cs = [];
        if (!cq || open < 0) return null;
        make(CSSContainerRule);
        for (var ci = 0; ci < cq.length; ci += 2) cs.push({ name: cq[ci], query: cq[ci + 1] });
        prelude = cs.map(function (q) { return q.name && q.query ? q.name + " " + q.query : q.name || q.query; }).join(", ");
        head = "@container " + prelude;
        f.containerName = cs.length === 1 ? cs[0].name : ""; f.containerQuery = cs.length === 1 ? cs[0].query : "";
        f.conditions = Object.freeze(cs);
        f.conditionText = prelude; nested(); break;
      }
      case "layer":
        if (!ok(open < 0 ? "layer" : "layer-block")) return null;
        make(open < 0 ? CSSLayerStatementRule : CSSLayerBlockRule);
        if (open < 0) f.nameList = Object.freeze(prelude.split(",").map(function (s) { return s.trim(); }));
        else { f.name = prelude; nested(); }
        break;
      case "scope": {
        if (!ok("scope") || open < 0) return null;
        make(CSSScopeRule);
        // [(start)] [to (end)]
        var sm = /^(?:\(([^]*?)\)\s*)?(?:to\s*\(([^]*)\))?$/i.exec(prelude) || [];
        f.start = sm[1] ? norm(sm[1].trim(), null, sheet) : null; f.end = sm[2] ? norm(sm[2].trim(), null, sheet) : null;
        head = "@scope" + (f.start !== null ? " (" + f.start + ")" : "") + (f.end !== null ? " to (" + f.end + ")" : "");
        nested(true); break;
      }
      case "starting-style": make(CSSStartingStyleRule); nested(); break;
      case "property": {
        var pr = descriptors(body), sy = /^(["'])([^]*)\1$/.exec(pr.syntax || "");
        if (!/^--./.test(prelude) || !sy || !/^(true|false)$/i.test(pr.inherits || "") || sy[2].trim() !== "*" && !pr["initial-value"] || !ok("property", sy[2], pr["initial-value"] === undefined ? null : pr["initial-value"])) return null;
        make(CSSPropertyRule); f.name = prelude; f.syntax = sy[2]; f.inherits = pr.inherits.toLowerCase() === "true";
        f.initialValue = pr["initial-value"] === undefined ? null : pr["initial-value"];
        text = "@property " + prelude + " { syntax: " + JSON.stringify(f.syntax) + "; inherits: " + f.inherits + "; " + (f.initialValue !== null ? "initial-value: " + f.initialValue + "; " : "") + "}";
        break;
      }
      case "import": {
        if (parent) return null;
        var im = host.importParts ? host.importParts(prelude, sheet && sheet[$$f].href || "") : [(/^(?:url\()?\s*["']?([^"')\s]*)/.exec(prelude) || [])[1] || "", null, null, "", null, ""];
        if (!im || im[2] !== null && !importCond(im[2])) return null;
        make(CSSImportRule); f.href = im[0]; f.layerName = im[1]; f.supportsText = im[2];
        f.media = mediaList(im[3], function () { ruleChanged(r); });
        text = importText(f);
        f.styleSheet = im[5] ? importedSheet(r, sheet, im) : null;
        break;
      }
      case "font-face": make(CSSFontFaceRule); f.style = ruleStyle(body, r, "font-face"); break;
      case "page": make(CSSPageRule); f.selectorText = pageSel(prelude);
        var pp = splitBody(body);
        f.style = ruleStyle(pp.map(function (p) { return p.decls || ""; }).join(" "), r, "page");
        f.rules = pp.filter(function (p) { return p.rule !== undefined; }).map(function (p) { return makeRule(p.rule, sheet, r); }).filter(isRule);
        break;
      case "keyframes":
        var kn = host.keyframesName(prelude, true);
        if (kn === null || open < 0) return null;
        make(CSSKeyframesRule); f.name = kn; f.webkit = /^@-webkit-/i.test(text);
        f.rules = splitRules(body).map(function (t) { return frameRule(t, r); }).filter(isRule);
        indexed(r, f.rules, 0);
        break;
      case "view-transition": {
        make(CSSViewTransitionRule);
        var vd = descriptors(body);
        f.navigation = vd.navigation || "";
        f.types = Object.freeze(vd.types && vd.types !== "none" ? vd.types.split(" ") : []);
        break;
      }
      case "function": {
        var fh = host.functionHead && open >= 0 && !(parent && !(parent instanceof CSSGroupingRule)) ? host.functionHead(prelude) : null;
        if (!fh) return null;
        make(CSSFunctionRule); f.fn = true;
        f.name = fh[0]; f.params = fh[1]; f.returnType = fh[2]; head = "@function " + fh[3];
        nested(true);
        break;
      }
      case "position-try":
        make(CSSPositionTryRule); f.name = prelude;
        f.style = ruleStyle(body, r, "position-try");
        Object.setPrototypeOf(f.style, CSSPositionTryDescriptors.prototype);
        break;
      case "font-palette-values": {
        make(CSSFontPaletteValuesRule); f.name = prelude;
        if (!/^--\S*$/.test(prelude) || open < 0) return null;
        f.name = cssUnescape(prelude);
        var pv = function (n) { // (the last that's one)
          var got = "";
          body.split(";").forEach(function (d) {
            var i = d.indexOf(":");
            if (i > 0 && d.slice(0, i).trim().toLowerCase() === n) got = host.paletteDescriptor(n, d.slice(i + 1)) || got;
          });
          return got;
        };
        f.fontFamily = pv("font-family"); f.basePalette = pv("base-palette"); f.overrideColors = pv("override-colors");
        break;
      }
      case "font-feature-values": {
        var fv = open < 0 || !host.featureValues ? null : host.featureValues(text);
        if (!fv) return null;
        make(CSSFontFeatureValuesRule); f.fontFamily = fv[0]; f.maps = {};
        featureKinds.forEach(function (k, i) { f.maps[k] = featureMap(r, fv[1][i]); });
        break;
      }
      case "counter-style": {
        if (!counterNameOK(prelude)) return null;
        make(CSSCounterStyleRule); f.name = counterName(prelude); f.desc = new Map();
        var cd = descriptors(body);
        Object.keys(cd).forEach(function (k) { var v = counterKeys.indexOf(k) < 0 ? null : counterValue(k, cd[k]); if (v !== null) f.desc.set(k, v); });
        break;
      }
      case "namespace": {
        // ([prefix] and a string or url())
        var np = /^(?:((?:[-\w\u0080-\uffff]|\\[^])+)\s*)?(?:url\(\s*(?:"((?:[^"\\]|\\[^])*)"|'((?:[^'\\]|\\[^])*)'|((?:[^"'()\s\\]|\\[^])*))\s*\)|"((?:[^"\\]|\\[^])*)"|'((?:[^'\\]|\\[^])*)')$/i.exec(prelude);
        if (!np || parent) return null;
        make(CSSNamespaceRule);
        f.prefix = cssUnescape(np[1] || ""); f.namespaceURI = cssUnescape(np[2] || np[3] || np[4] || np[5] || np[6] || "");
        text = "@namespace " + (f.prefix ? f.prefix + " " : "") + "url(" + JSON.stringify(f.namespaceURI) + ");";
        break;
      }
      default: return null; // (one that isn't known isn't there)
    }
    r[$$src] = nest && f.rules || r instanceof CSSStyleRule || r instanceof CSSPositionTryRule ? null : text;
    r[$$head] = head;
    return r;
  }
  var marginNames = /^(?:(?:top|bottom)-(?:left-corner|left|center|right|right-corner)|(?:left|right)-(?:top|middle|bottom))$/i;
  function isRule(r) { return r !== null; }
  var owners = new WeakMap(); // sheet → Set of owners (document, shadow roots)
  var adoptedOf = new WeakMap(); // owner → its adoptedStyleSheets (a Proxy)
  function inMedia(sh, t) { var m = mediaText(sh[$$f].media); return m ? "@media " + m + " {\n" + t + "\n}" : t; }
  // rulesText is sh's rules' text; added, if given, is the rule just put
  // after the others, whose text is kept (a script adding its rules one by
  // one would have them all written each time).
  function rulesText(sh, added) {
    var f = sh[$$f], rules = rulesOf(f, sh), t;
    if (added && f.joinedOf === rules && f.joinedN === rules.length - 1 && f.joinedN > 0) t = f.joined + "\n" + ruleText(added);
    else if (rules.some(function (r) { return r instanceof CSSImportRule && edited(r[$$f].styleSheet); })) t = rules.map(putIn).join("\n");
    else t = rules.map(ruleText).join("\n");
    f.joinedOf = rules; f.joinedN = rules.length;
    return f.joined = t;
  }
  // An imported sheet a script has changed is styled with as the rules it
  // has now, in the @import's place (as its fellow imports then must be,
  // which can come after no rule).
  function edited(sh) {
    return !!sh && (!!sh[$$f].edited || !sh[$$f].load && sh[$$f].rules.some(function (r) { return r instanceof CSSImportRule && edited(r[$$f].styleSheet); }));
  }
  function putIn(r) {
    var f = r[$$f];
    if (!(r instanceof CSSImportRule)) return ruleText(r);
    if (!f.styleSheet) return "";
    var t = inBase(rulesOf(f.styleSheet[$$f], f.styleSheet).map(putIn).join("\n"), f.styleSheet[$$f].href), m = mediaText(f.media);
    if (f.layerName !== null) t = "@layer " + f.layerName + " {\n" + t + "\n}";
    if (f.supportsText !== null) t = "@supports " + (/^(?:not\b|\(|[-\w]+\()/i.test(f.supportsText) ? f.supportsText : "(" + f.supportsText + ")") + " {\n" + t + "\n}";
    return m ? "@media " + m + " {\n" + t + "\n}" : t;
  }
  // inBase is a sheet's text with its url()s in full.
  function inBase(t, base) {
    return t.replace(/\burl\(\s*(?:"((?:[^"\\]|\\[^])*)"|'((?:[^'\\]|\\[^])*)'|((?:[^"'()\s\\]|\\[^])*))\s*\)/gi, function (all, a, b, c) {
      var u = cssUnescape(a || b || c || "");
      if (!u || u[0] === "#" || !base) return all;
      try { return "url(" + JSON.stringify(new g.URL(u, base).href) + ")"; } catch (e) { return all; }
    });
  }
  function sync(owner) {
    var list = adoptedOf.get(owner) || [];
    host.adopt(owner, list.filter(function (s) { return s && !s[$$f].disabled; }).map(function (s) { var f = s[$$f]; return inMedia(s, f.joinedOf === rulesOf(f, s) && f.joinedN === f.rules.length ? f.joined : rulesText(s)); }), list.map(function (s) { return s && !s[$$f].disabled ? s[$$f].base || "" : null; }).filter(function (b) { return b !== null; }));
  }
  function changed(sh, added) {
    var f = sh[$$f];
    if (f.opaque) return;
    var text = rulesText(sh, added);
    if (f.ownerRule) { // (an imported one)
      f.edited = true;
      if (f.parentStyleSheet) changed(f.parentStyleSheet);
      return;
    }
    if (f.owner) { // a <style>'s (whose media attribute is the engine's to see to)
      host.styleSheet(f.owner, f.base, f.disabled ? "" : f.mediaSet ? inMedia(sh, text) : text);
      return;
    }
    var os = owners.get(sh);
    if (os) os.forEach(sync);
  }

  // Style sheets.
  var StyleSheet = omClass("StyleSheet");
  omAttr(StyleSheet, "type", function () { return "text/css"; });
  omAttr(StyleSheet, "href", function (f) { return f.href; });
  omAttr(StyleSheet, "ownerNode", function (f, sh) { return f.ownerNode && f.ownerNode.isConnected && sheetOf(f.ownerNode) === sh ? f.ownerNode : null; });
  omAttr(StyleSheet, "parentStyleSheet", function (f) { return f.parentStyleSheet; });
  omAttr(StyleSheet, "title", function (f) { return f.ownerNode ? f.ownerNode.getAttribute("title") || null : f.title; });
  omAttr(StyleSheet, "media", function (f) {
    var a = f.ownerNode ? f.ownerNode.getAttribute("media") || "" : f.mediaAttr;
    if (a !== f.mediaAttr && !f.mediaSet) { // (the attribute has changed)
      f.mediaAttr = a;
      f.media[$$f].items = mediaQueries(a);
      indexed(f.media, f.media[$$f].items, 0);
    }
    return f.media;
  }, function (f, v) { setMedia(f.media, mediaQueries(v)); });
  omAttr(StyleSheet, "disabled", function (f) { return !!f.disabled; }, function (f, v, sh) { f.disabled = !!v; changed(sh); });
  function CSSStyleSheet(options) {
    if (!new.target) throw new TypeError("Failed to construct 'CSSStyleSheet': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    var o = options === undefined || options === null ? {} : options, m = o.media;
    var sh = newSheet({ media: m instanceof MediaList ? mediaText(m) : m === undefined ? "" : String(m), disabled: !!o.disabled, made: true, doc: g.document });
    if (new.target !== CSSStyleSheet) Object.setPrototypeOf(sh, new.target.prototype);
    return sh;
  }
  // (a CSS module's sheet: its addresses are relative to it)
  host.sheetBase = function (sh, base) { sh[$$f].base = base; };
  Object.defineProperty(CSSStyleSheet, "length", { value: 0, configurable: true });
  CSSStyleSheet.prototype = Object.create(StyleSheet.prototype, { constructor: { value: CSSStyleSheet, writable: true, configurable: true } });
  Object.setPrototypeOf(CSSStyleSheet, StyleSheet);
  def(g, "CSSStyleSheet", CSSStyleSheet);
  // newSheet makes a sheet of f, what it's made of.
  function newSheet(f) {
    var sh = Object.create(CSSStyleSheet.prototype);
    ["href", "ownerNode", "parentStyleSheet", "title", "ownerRule", "owner", "load"].forEach(function (k) { if (f[k] === undefined) f[k] = null; });
    f.rules = [];
    if (typeof f.media === "string") {
      f.mediaAttr = f.media;
      f.media = mediaList(f.media, function () { f.mediaSet = true; changed(sh); });
    }
    sh[$$f] = f;
    return sh;
  }
  omAttr(CSSStyleSheet, "ownerRule");
  omAttr(CSSStyleSheet, "cssRules", listOf);
  omAttr(CSSStyleSheet, "rules", listOf);
  function insertRule(sh, f, rule, index, what) {
    var rules = rulesOf(f, sh), n = rules.length, bad = "Failed to execute '" + (what || "insertRule") + "' on 'CSSStyleSheet': ";
    if (index > n) throw new DOMException(bad + "The index provided (" + index + ") is larger than the maximum index (" + n + ").", "IndexSizeError");
    rule = String(rule).trim();
    if (!oneRule(rule)) throw new DOMException(bad + "Failed to parse the rule '" + rule + "'.", "SyntaxError");
    checkSelector(rule, false, sh);
    var made = makeRule(rule, sh);
    if (!made) throw new DOMException(bad + "Failed to parse the rule '" + rule + "'.", "SyntaxError");
    // (@imports are first, then @namespaces; an @layer may be among them)
    var imp = made instanceof CSSImportRule, ns = made instanceof CSSNamespaceRule, lay = made instanceof CSSLayerStatementRule;
    if (imp && f.made) throw new DOMException(bad + "Can't insert @import rules into a constructed stylesheet.", "SyntaxError");
    var lead = 0, late = false; // (how many such rules are first; whether one is from index on)
    for (; lead < n; lead++) {
      var r = rules[lead], ri = r instanceof CSSImportRule, rn = r instanceof CSSNamespaceRule;
      if (!ri && !rn && !(r instanceof CSSLayerStatementRule)) break;
      if (lead < index ? imp && rn : ri && !imp && !lay || rn && !imp && !ns && !lay) late = true;
    }
    if (ns && lead < n) throw new DOMException(bad + "Failed to insert the rule", "InvalidStateError");
    if (late || imp && index > lead) throw new DOMException(bad + "Failed to insert the rule.", "HierarchyRequestError");
    splice(f, index, 0, [made]);
    if (ns) renamed(sh, f.rules);
    changed(sh, index === n ? made : undefined);
    return index;
  }
  omMethod(CSSStyleSheet, "insertRule", 1, function (f, rule, index) { return insertRule(this, f, rule, index === undefined ? 0 : Number(index) >>> 0); });
  function deleteRule(sh, f, what, i) {
    var n = rulesOf(f, sh).length;
    if (i >= n) throw new DOMException("Failed to execute '" + what + "' on 'CSSStyleSheet': The index provided (" + i + ") is larger than the maximum index (" + (n - 1) + ").", "IndexSizeError");
    var ns = f.rules[i] instanceof CSSNamespaceRule;
    if (ns && f.rules.some(function (r) { return !(r instanceof CSSNamespaceRule || r instanceof CSSImportRule || r instanceof CSSLayerStatementRule); }))
      throw new DOMException("Failed to execute '" + what + "' on 'CSSStyleSheet': Failed to delete rule", "InvalidStateError");
    splice(f, i, 1, []);
    if (ns) renamed(sh, f.rules);
    changed(sh);
  }
  omMethod(CSSStyleSheet, "deleteRule", 1, function (f, index) { deleteRule(this, f, "deleteRule", Number(index) >>> 0); });
  omMethod(CSSStyleSheet, "addRule", 0, function (f, selector, style, index) {
    insertRule(this, f, (selector === undefined ? "undefined" : selector) + " { " + (style === undefined ? "undefined" : style) + " }", index === undefined ? rulesOf(f, this).length : Number(index) >>> 0, "addRule");
    return -1;
  });
  omMethod(CSSStyleSheet, "removeRule", 0, function (f, index) { deleteRule(this, f, "removeRule", index === undefined ? 0 : Number(index) >>> 0); });
  function replaceRules(sh, f, text) {
    var rules = sheetRules(String(text), sh).filter(function (r) { return !(r instanceof CSSImportRule); });
    splice(f, 0, rulesOf(f, sh).length, rules);
    changed(sh);
  }
  omMethod(CSSStyleSheet, "replaceSync", 1, function (f, text) {
    if (!f.made) throw new DOMException("Failed to execute 'replaceSync' on 'CSSStyleSheet': Can't call replaceSync on non-constructed CSSStyleSheets.", "NotAllowedError");
    replaceRules(this, f, text);
  });
  omMethod(CSSStyleSheet, "replace", 1, function (f, text) {
    if (!f.made) throw new DOMException("Failed to execute 'replace' on 'CSSStyleSheet': Can't call replace on non-constructed CSSStyleSheets.", "NotAllowedError");
    replaceRules(this, f, text);
    return Promise.resolve(this);
  }, true);
  // adoptedStyleSheets: an array that tells the engine when it changes
  // (assigned anew, or pushed to as ObservableArray allows).
  var adoptedSet = new WeakMap(), adoptedIn = new WeakMap(); // (a list → what sets it; an owner → the document it was in)
  function adoptedList(owner) {
    var list = adoptedOf.get(owner);
    if (list && owner.nodeType !== 9 && adoptedIn.get(owner) !== owner.ownerDocument) {
      // (moved to another document, its sheets stay behind)
      var was = adoptedIn.get(owner);
      adoptedIn.set(owner, owner.ownerDocument);
      if (!host.templatesOf(was, owner.ownerDocument)) adoptedSet.get(list)([]);
    }
    if (list) return list;
    adoptedIn.set(owner, owner.ownerDocument);
    var arr = [];
    function fit(s) {
      var f = s !== null && typeof s === "object" ? s[$$f] : undefined, doc = owner.nodeType === 9 ? owner : owner.ownerDocument;
      if (!f || !f.media || !f.rules) throw new TypeError("Failed to convert value to 'CSSStyleSheet'.");
      if (!f.made) throw new DOMException("Can't adopt non-constructed stylesheets.", "NotAllowedError");
      if (f.doc !== doc && !host.templatesOf(f.doc, doc)) throw new DOMException("Sharing constructed stylesheets in multiple documents is not allowed", "NotAllowedError");
      return s;
    }
    function track(old) {
      old.forEach(function (s) { var o = owners.get(s); if (o) o.delete(owner); });
      arr.forEach(function (s) { var o = owners.get(s); if (!o) owners.set(s, o = new Set()); o.add(owner); });
      sync(owner);
    }
    function put(i, s) { Object.defineProperty(arr, i, { value: s, writable: true, enumerable: true, configurable: true }); }
    // (an observable array's own ways: WebIDL's)
    function index(k) { return typeof k === "string" && /^(?:0|[1-9]\d{0,9})$/.test(k) && Number(k) < 4294967295 ? Number(k) : -1; }
    function setAt(i, v) {
      if (i > arr.length) return false;
      fit(v);
      var old = arr.slice();
      put(i, v); track(old);
      return true;
    }
    function setLength(v) {
      var n = v >>> 0, old = arr.slice();
      if (n !== Number(v)) throw new RangeError("Invalid array length");
      if (n > arr.length) return false;
      if (n < arr.length) { arr.length = n; track(old); }
      return true;
    }
    list = new Proxy(arr, {
      set: function (t, k, v) { var i = index(k); return k === "length" ? setLength(v) : i >= 0 ? setAt(i, v) : Reflect.set(t, k, v); },
      defineProperty: function (t, k, d) {
        var i = index(k), at = k === "length";
        if (!at && i < 0) return Reflect.defineProperty(t, k, d);
        var own = function (x) { return Object.prototype.hasOwnProperty.call(d, x); };
        if (own("get") || own("set") || d.configurable === at || d.enumerable === at || d.writable === false) return false;
        return own("value") ? at ? setLength(d.value) : setAt(i, d.value) : true;
      },
      deleteProperty: function (t, k) {
        var i = index(k);
        if (k === "length") return false;
        if (i < 0) return Reflect.deleteProperty(t, k);
        if (i !== arr.length - 1) return i >= arr.length;
        return setLength(i);
      },
    });
    adoptedSet.set(list, function (v) {
      var all = Array.from(v), old = arr.slice();
      all.forEach(fit);
      arr.length = 0; all.forEach(function (s, i) { put(i, s); });
      track(old);
    });
    adoptedOf.set(owner, list);
    return list;
  }
  var adoptedProp = {
    configurable: true, enumerable: true,
    get: function () { return adoptedList(this); },
    set: function (v) { adoptedSet.get(adoptedList(this))(v); },
  };
  if (g.ShadowRoot && g.ShadowRoot.prototype) Object.defineProperty(g.ShadowRoot.prototype, "adoptedStyleSheets", adoptedProp);
  // On Document.prototype, where feature checks look (Lit's).
  if (g.Document && g.Document.prototype) Object.defineProperty(g.Document.prototype, "adoptedStyleSheets", adoptedProp);
  else if (g.document) Object.defineProperty(g.document, "adoptedStyleSheets", adoptedProp);

  // <style> and <link rel=stylesheet>'s sheets, and document.styleSheets.
  // A <style>'s rules are its text's, until a script changes them
  // (CSS-in-JS libraries insertRule each rule): the engine then styles
  // with the sheet's, while the element's text stays as it was.
  var elSheets = new WeakMap(); // element → its sheet
  // ownSheet is el's sheet, its rules made when first asked for: pages go
  // through all their sheets (document.styleSheets) for other things, and
  // a big page's hundreds of sheets made into rules each time one comes
  // took seconds.
  function ownSheet(el, base, rules) {
    return newSheet({ ownerNode: el, media: el.getAttribute("media") || "", title: el.getAttribute("title") || null, owner: el, base: base, load: rules });
  }
  // link.disabled: the attribute (a link with it isn't loaded, or no
  // longer styles).
  if (g.HTMLLinkElement) Object.defineProperty(g.HTMLLinkElement.prototype, "disabled", {
    configurable: true, enumerable: true,
    get: function () { return this.hasAttribute("disabled"); },
    set: function (v) { if (v) this.setAttribute("disabled", ""); else this.removeAttribute("disabled"); }
  });
  function sheetOf(el) {
    if (!el.isConnected || host.sheetRefused && host.sheetRefused(el)) return null;
    var c = elSheets.get(el), id = host.sheetID(el);
    if (c && id && c[$$f].id === id) return c;
    if (el.localName === "style") {
      var text = host.sheetText(el);
      if (c && !id && c[$$f].base === text) return c;
      c = ownSheet(el, text, function (sh) {
        return sheetRules(text, sh);
      });
    } else {
      var rel = " " + (el.getAttribute("rel") || "").toLowerCase() + " ";
      if (rel.indexOf(" stylesheet ") < 0) return null;
      // (none till it has come; one that couldn't be loaded has no rules;
      // another origin's aren't for the page to see)
      var src = host.sheetSrc ? host.sheetSrc(el) : "", href = host.sheetURL(el);
      if (src === null) return null;
      if (c && !id && c[$$f].href === href) return c;
      c = ownSheet(el, src === false ? null : src, function (sh) {
        if (src === false) throw new DOMException("Failed to read the 'cssRules' property from 'CSSStyleSheet': Cannot access rules", "SecurityError");
        return sheetRules(src, sh);
      });
      if (src === false || !host.sheetSrc) c[$$f].owner = null;
      c[$$f].opaque = src === false;
      c[$$f].href = href;
    }
    c[$$f].id = id;
    elSheets.set(el, c);
    return c;
  }
  var sheetProp = { configurable: true, enumerable: true, get: function () { return sheetOf(this); } };
  if (g.HTMLStyleElement) Object.defineProperty(g.HTMLStyleElement.prototype, "sheet", sheetProp);
  // style.disabled: its sheet's (none: false, and nothing's set).
  if (g.HTMLStyleElement) Object.defineProperty(g.HTMLStyleElement.prototype, "disabled", {
    enumerable: true, configurable: true,
    get: function () { var s = this.sheet; return s ? s.disabled : false; },
    set: function (v) { var s = this.sheet; if (s) s.disabled = v; }
  });
  if (g.SVGStyleElement) ["sheet", "disabled"].forEach(function (k) {
    Object.defineProperty(g.SVGStyleElement.prototype, k, Object.getOwnPropertyDescriptor(g.HTMLStyleElement.prototype, k));
  });
  if (g.HTMLLinkElement) Object.defineProperty(g.HTMLLinkElement.prototype, "sheet", sheetProp);
  var sheetLists = new WeakMap(); // document or shadow root → its styleSheets
  function freshList(list) {
    var f = list[$$f], out = [];
    if (!f.of) return;
    Array.prototype.forEach.call(f.of.querySelectorAll("style, link"), function (el) {
      var sh = sheetOf(el);
      if (sh) out.push(sh);
    });
    if (out.length !== f.items.length || out.some(function (x, i) { return x !== f.items[i]; })) {
      f.items = out;
      indexed(list, out, 0);
    }
  }
  omAttr(StyleSheetList, "length", function (f, l) { freshList(l); return f.items.length; });
  omMethod(StyleSheetList, "item", 1, function (f, i) { freshList(this); var x = f.items[i >>> 0]; return x === undefined ? null : x; });
  var styleSheetsProp = {
    configurable: true, enumerable: true,
    get: function () {
      // (always the same list, brought up to date)
      var list = sheetLists.get(this);
      if (!list) {
        sheetLists.set(this, list = makeList(StyleSheetList, []));
        list[$$f].of = this;
      }
      freshList(list);
      return list;
    },
  };
  if (g.Document && g.Document.prototype) Object.defineProperty(g.Document.prototype, "styleSheets", styleSheetsProp);
  else if (g.document) Object.defineProperty(g.document, "styleSheets", styleSheetsProp);
  if (g.ShadowRoot && g.ShadowRoot.prototype) Object.defineProperty(g.ShadowRoot.prototype, "styleSheets", styleSheetsProp);

  // ------------------------------------- interfaces' own properties --
  // Form and media properties are on the shared HTMLElement prototype;
  // the interfaces that have them by the spec get them as their own too,
  // where libraries look for the native setter (Radix and React read
  // Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value")).
  var ownProps = {
    HTMLInputElement: "value defaultValue checked defaultChecked indeterminate type name disabled required readOnly placeholder " +
      "min max step multiple files form labels selectionStart selectionEnd selectionDirection valueAsNumber valueAsDate " +
      "validity validationMessage willValidate select setSelectionRange setRangeText checkValidity reportValidity " +
      "setCustomValidity src alt accept autocomplete maxLength minLength pattern size width height list",
    HTMLSelectElement: "value type name disabled required multiple size length options selectedOptions selectedIndex form " +
      "labels add remove item namedItem validity validationMessage willValidate checkValidity reportValidity setCustomValidity",
    HTMLTextAreaElement: "value defaultValue type name disabled required readOnly placeholder rows cols wrap maxLength minLength " +
      "form labels selectionStart selectionEnd selectionDirection select setSelectionRange setRangeText textLength validity " +
      "validationMessage willValidate checkValidity reportValidity setCustomValidity",
    HTMLOptionElement: "value text label selected defaultSelected disabled index form",
    HTMLButtonElement: "value type name disabled form labels validity validationMessage willValidate checkValidity reportValidity setCustomValidity",
    HTMLFormElement: "elements length acceptCharset action method enctype target name noValidate submit requestSubmit reset checkValidity reportValidity",
    HTMLImageElement: "src srcset sizes alt width height naturalWidth naturalHeight complete currentSrc decoding loading crossOrigin useMap isMap",
    HTMLAnchorElement: "href target download rel hreflang type text protocol host hostname port pathname search hash origin username password",
    HTMLTableElement: "rows tBodies tHead tFoot caption",
    HTMLTableSectionElement: "rows",
    HTMLTableRowElement: "cells rowIndex sectionRowIndex",
    HTMLTableCellElement: "cellIndex colSpan rowSpan",
  };
  Object.keys(ownProps).forEach(function (iface) {
    var C = g[iface];
    if (!C || !C.prototype) return;
    ownProps[iface].split(" ").forEach(function (k) {
      if (Object.prototype.hasOwnProperty.call(C.prototype, k)) return;
      for (var p = Object.getPrototypeOf(C.prototype); p; p = Object.getPrototypeOf(p)) {
        var d = Object.getOwnPropertyDescriptor(p, k);
        if (d) { Object.defineProperty(C.prototype, k, d); return; }
      }
    });
  });

  // ---------------------------------------------------------- tables --
  // Adding and taking away rows, cells and sections (the collections
  // themselves are the engine's: zscripttable.go).
  (function () {
    function outOfRange(i) {
      return new DOMException("The index provided (" + i + ") is outside the range.", "IndexSizeError");
    }
    function index(i) { return i === undefined ? -1 : Math.trunc(Number(i)) || 0; }
    function insertRow(i) {
      i = index(i);
      var last = i === -1 && host.lastRow(this);
      if (last) { // (no looking through them all)
        var add = this.ownerDocument.createElement("tr");
        (this.localName !== "table" ? this : last.parentNode).appendChild(add);
        return add;
      }
      var rows = this.rows, n = rows.length;
      if (i < -1 || i > n) throw outOfRange(i);
      var tr = this.ownerDocument.createElement("tr");
      if (this.localName !== "table") {
        this.insertBefore(tr, i === -1 || i === n ? null : rows[i]);
      } else if (n === 0) {
        var bodies = this.tBodies;
        (bodies.length ? bodies[bodies.length - 1] : this.appendChild(this.ownerDocument.createElement("tbody"))).appendChild(tr);
      } else if (i === -1 || i === n) {
        rows[n - 1].parentNode.appendChild(tr);
      } else {
        rows[i].parentNode.insertBefore(tr, rows[i]);
      }
      return tr;
    }
    function deleteRow(i) {
      i = index(i);
      if (i === -1) {
        var last = host.lastRow(this);
        if (last) last.remove();
        return;
      }
      var rows = this.rows, n = rows.length;
      if (i < 0 || i >= n) throw outOfRange(i);
      rows[i].remove();
    }
    var T = g.HTMLTableElement && g.HTMLTableElement.prototype;
    var S = g.HTMLTableSectionElement && g.HTMLTableSectionElement.prototype;
    var R = g.HTMLTableRowElement && g.HTMLTableRowElement.prototype;
    if (T) {
      def(T, "insertRow", insertRow);
      def(T, "deleteRow", deleteRow);
      def(T, "createTBody", function createTBody() {
        var b = this.ownerDocument.createElement("tbody"), bodies = this.tBodies, last = bodies[bodies.length - 1];
        this.insertBefore(b, last ? last.nextSibling : null);
        return b;
      });
      [["tHead", "thead", "createTHead", "deleteTHead"], ["tFoot", "tfoot", "createTFoot", "deleteTFoot"],
        ["caption", "caption", "createCaption", "deleteCaption"]].forEach(function (s) {
        def(T, s[2], function () {
          var x = this[s[0]];
          if (x) return x;
          x = this.ownerDocument.createElement(s[1]);
          // A caption first, a thead after any caption and colgroups, a
          // tfoot last.
          var before = null;
          if (s[1] === "caption") before = this.firstChild;
          else if (s[1] === "thead") {
            for (before = this.firstElementChild; before && (before.localName === "caption" || before.localName === "colgroup");) before = before.nextElementSibling;
          }
          this.insertBefore(x, before);
          return x;
        });
        def(T, s[3], function () { var x = this[s[0]]; if (x) x.remove(); });
      });
    }
    if (S) {
      def(S, "insertRow", insertRow);
      def(S, "deleteRow", deleteRow);
    }
    if (R) {
      def(R, "insertCell", function insertCell(i) {
        i = index(i);
        var cells = this.cells, n = cells.length;
        if (i < -1 || i > n) throw outOfRange(i);
        var td = this.ownerDocument.createElement("td");
        this.insertBefore(td, i === -1 || i === n ? null : cells[i]);
        return td;
      });
      def(R, "deleteCell", function deleteCell(i) {
        i = index(i);
        var cells = this.cells, n = cells.length;
        if (i === -1) { if (n) cells[n - 1].remove(); return; }
        if (i < 0 || i >= n) throw outOfRange(i);
        cells[i].remove();
      });
    }
  })();

  // ------------------------------------------ Image, Audio, Option --
  // Named constructors that make elements.
  function Image(width, height) {
    var i = g.document.createElement("img");
    if (width !== undefined) i.setAttribute("width", String(width >>> 0));
    if (height !== undefined) i.setAttribute("height", String(height >>> 0));
    return i;
  }
  function Audio(src) {
    var a = g.document.createElement("audio");
    a.setAttribute("preload", "auto");
    if (src !== undefined) a.setAttribute("src", String(src));
    return a;
  }
  function Option(text, value, defaultSelected, selected) {
    var o = g.document.createElement("option");
    if (text !== undefined) o.textContent = String(text);
    if (value !== undefined) o.setAttribute("value", String(value));
    if (defaultSelected) o.setAttribute("selected", "");
    host.optionOn(o, !!selected);
    return o;
  }
  [[Image, "HTMLImageElement"], [Audio, "HTMLAudioElement"], [Option, "HTMLOptionElement"]].forEach(function (p) {
    if (g[p[1]]) Object.defineProperty(p[0], "prototype", { value: g[p[1]].prototype, writable: false });
    def(g, p[0].name, p[0]);
  });
  // select.add(option, before) and select.remove(index) (remove() with
  // no index is the element's).
  if (g.HTMLSelectElement) {
    var selAdd = function add(el, before) {
      if (!(el instanceof HTMLOptionElement || el instanceof HTMLOptGroupElement)) throw new TypeError("The provided value is not of type '(HTMLOptGroupElement or HTMLOptionElement)'.");
      if (before === null || before === undefined) { this.appendChild(el); return; }
      if (!(before instanceof HTMLElement)) before = this.options[before | 0];
      else if (!this.contains(before)) throw new DOMException("The node before which the new node is to be inserted is not a child of this node.", "NotFoundError");
      if (!before) { this.appendChild(el); return; }
      before.parentNode.insertBefore(el, before);
    };
    def(g.HTMLSelectElement.prototype, "add", selAdd);
    def(g.HTMLSelectElement.prototype, "item", function item(i) { return this.options.item(i); });
    def(g.HTMLSelectElement.prototype, "namedItem", function namedItem(name) { return this.options.namedItem(name); });
    var elRemove = g.Element.prototype.remove;
    def(g.HTMLSelectElement.prototype, "remove", function remove(i) {
      if (arguments.length === 0) return elRemove.call(this);
      var o = this.options[i | 0];
      if (o) o.remove();
    });
  }
  // decode: once it's loaded.
  if (g.HTMLImageElement) def(g.HTMLImageElement.prototype, "decode", function decode() {
    var img = this;
    return new Promise(function (resolve, reject) {
      host.imgDecode(img, function (ok) {
        if (ok) resolve();
        else reject(new DOMException("The source image cannot be decoded.", "EncodingError"));
      });
    });
  });

  // document.body's setter: the body (or frameset) replaced, or put in
  // the document element.
  (function () {
    var D = g.Document && g.Document.prototype, d = D && Object.getOwnPropertyDescriptor(D, "body");
    if (!d || !d.get) return;
    Object.defineProperty(D, "body", {
      configurable: true, enumerable: true, get: d.get,
      set: function body(v) {
        if (v !== null && v !== undefined && !(v instanceof g.HTMLElement)) throw new TypeError("Failed to set the 'body' property on 'Document': Failed to convert value to 'HTMLElement'.");
        var name = v && v.namespaceURI === "http://www.w3.org/1999/xhtml" ? v.localName : "";
        if (name !== "body" && name !== "frameset") throw new DOMException("Failed to set the 'body' property on 'Document': The new body element is of type '" + (v && v.localName || typeof v) + "'. It must be either a 'BODY' or 'FRAMESET' element.", "HierarchyRequestError");
        var old = d.get.call(this);
        if (old === v) return;
        if (old) { old.parentNode.replaceChild(v, old); return; }
        var root = this.documentElement;
        if (!root) throw new DOMException("Failed to set the 'body' property on 'Document': No document element exists.", "HierarchyRequestError");
        root.appendChild(v);
      },
    });
  })();

  // ------------------------------------------------- HTMLMediaElement --
  // <audio> and <video>: HTML's media elements, playing what the engine
  // decodes (mediaplayer.go); a <video> plays only what has no pictures
  // yet.
  (function () {
    var V = g.HTMLVideoElement, A = g.HTMLAudioElement;
    if (!V || !A) return;
    function TimeRanges() { throw new TypeError("Illegal constructor"); }
    var rangesOf = new WeakMap();
    function rangeAt(t, i, end) {
      var r = rangesOf.get(t);
      if (!r) throw new TypeError("Illegal invocation");
      i = i >>> 0;
      if (i >= r.length) throw new DOMException("The index provided (" + i + ") is greater than or equal to the maximum bound (" + r.length + ").", "IndexSizeError");
      return r[i][end ? 1 : 0];
    }
    def(TimeRanges.prototype, "start", function start(i) { return rangeAt(this, i, false); });
    def(TimeRanges.prototype, "end", function end(i) { return rangeAt(this, i, true); });
    Object.defineProperty(TimeRanges.prototype, "length", { get: function () { var r = rangesOf.get(this); if (!r) throw new TypeError("Illegal invocation"); return r.length; }, configurable: true, enumerable: true });
    function ranges(list) { var o = Object.create(TimeRanges.prototype); rangesOf.set(o, list); return o; }
    function noRanges() { return ranges([]); }
    def(g, "TimeRanges", TimeRanges);
    var mediaErrors = { MEDIA_ERR_ABORTED: 1, MEDIA_ERR_NETWORK: 2, MEDIA_ERR_DECODE: 3, MEDIA_ERR_SRC_NOT_SUPPORTED: 4 };
    function MediaError() { throw new TypeError("Illegal constructor"); }
    Object.keys(mediaErrors).forEach(function (k) {
      Object.defineProperty(MediaError, k, { value: mediaErrors[k], enumerable: true });
      Object.defineProperty(MediaError.prototype, k, { value: mediaErrors[k], enumerable: true });
    });
    var errorsOf = new WeakMap();
    ["code", "message"].forEach(function (k, i) {
      Object.defineProperty(MediaError.prototype, k, { get: Object.getOwnPropertyDescriptor({ get [k]() {
        var x = errorsOf.get(this);
        if (!x) throw new TypeError("Illegal invocation");
        return x[i];
      } }, k).get, enumerable: true, configurable: true });
    });
    function mediaError(code, msg) {
      var e = Object.create(MediaError.prototype);
      errorsOf.set(e, [code, msg]);
      return e;
    }
    def(g, "MediaError", MediaError);
    // Track lists: always empty.
    function trackList() {
      var l = new EventTarget();
      Object.defineProperty(l, "length", { value: 0 });
      def(l, "getTrackById", function () { return null; });
      l.onchange = l.onaddtrack = l.onremovetrack = null;
      return l;
    }

    // -------------------------------------------- AudioTrack, VideoTrack --
    // A resource's sound and video tracks: the engine's (mediaTracks, at
    // its metadata), or a MediaSource's (each SourceBuffer's
    // initialization segment's, sbTracks), in the element's
    // AudioTrackList and VideoTrackList (and its SourceBuffer's). The
    // enabled sound track and the selected video track are what the
    // player plays (mediaChoose): none enabled, silence; none selected,
    // no pictures.
    var avToken = {}, avOf = new WeakMap(), avLists = new WeakMap();
    function avState(o) { var t = avOf.get(o); if (!t) throw new TypeError("Illegal invocation"); return t; }
    function avNamed(f, n) { Object.defineProperty(f, "name", { value: n, configurable: true }); return f; }
    function avGet(P, n, f) { Object.defineProperty(P, n, { get: avNamed(f, "get " + n), configurable: true, enumerable: true }); }
    function avTrackClass(name, flag) {
      var C = function () { throw new TypeError("Illegal constructor"); };
      Object.defineProperty(C, "name", { value: name });
      var P = C.prototype;
      ["id", "kind", "label", "language"].forEach(function (n) { avGet(P, n, function () { return avState(this)[n]; }); });
      Object.defineProperty(P, flag, {
        get: avNamed(function () { return avState(this).on; }, "get " + flag),
        set: avNamed(function (v) { avSet(this, avState(this), !!v); }, "set " + flag),
        configurable: true, enumerable: true,
      });
      avGet(P, "sourceBuffer", function () { return avState(this).sb; });
      Object.defineProperty(P, Symbol.toStringTag, { value: name, configurable: true });
      def(g, name, C);
      return C;
    }
    var AudioTrack = avTrackClass("AudioTrack", "enabled"), VideoTrack = avTrackClass("VideoTrack", "selected");
    function avListClass(name, video) {
      var C = function () { throw new TypeError("Illegal constructor"); };
      Object.defineProperty(C, "name", { value: name });
      C.prototype = Object.create(EventTarget.prototype, { constructor: { value: C, writable: true, configurable: true } });
      Object.setPrototypeOf(C, EventTarget);
      var P = C.prototype;
      function items(l) { var x = avLists.get(l); if (!x) throw new TypeError("Illegal invocation"); return x.items; }
      avGet(P, "length", function () { return items(this).length; });
      def(P, "getTrackById", function getTrackById(id) {
        if (arguments.length < 1) throw new TypeError("Failed to execute 'getTrackById' on '" + name + "': 1 argument required, but only 0 present.");
        id = String(id);
        var ts = items(this);
        for (var i = 0; i < ts.length; i++) if (avOf.get(ts[i]).id === id) return ts[i];
        return null;
      });
      if (video) avGet(P, "selectedIndex", function () {
        var ts = items(this);
        for (var i = 0; i < ts.length; i++) if (avOf.get(ts[i]).on) return i;
        return -1;
      });
      handlers(P, ["change", "addtrack", "removetrack"]);
      Object.defineProperty(P, Symbol.iterator, { value: Array.prototype[Symbol.iterator], writable: true, configurable: true });
      Object.defineProperty(P, Symbol.toStringTag, { value: name, configurable: true });
      def(g, name, C);
      return C;
    }
    var AudioTrackList = avListClass("AudioTrackList", false), VideoTrackList = avListClass("VideoTrackList", true);
    function avList(video) {
      var l = new EventTarget();
      Object.setPrototypeOf(l, (video ? VideoTrackList : AudioTrackList).prototype);
      avLists.set(l, { items: [], video: video });
      return l;
    }
    function avReindex(l, items) {
      var x = avLists.get(l), old = x.items.length;
      for (var i = items.length; i < old; i++) delete l[i];
      x.items = items;
      items.forEach(function (t, i) { Object.defineProperty(l, i, { value: t, configurable: true, enumerable: true }); });
    }
    function avQueue(l, type, t) {
      g.setTimeout(function () { l.dispatchEvent(t ? new g.TrackEvent(type, { track: t }) : new Event(type)); }, 0);
    }
    function avAdd(l, t) {
      avReindex(l, avLists.get(l).items.concat([t]));
      avOf.get(t).lists.push(l);
      avQueue(l, "addtrack", t);
    }
    function avRemove(l, t) {
      var items = avLists.get(l).items;
      if (items.indexOf(t) < 0) return;
      avReindex(l, items.filter(function (x) { return x !== t; }));
      var a = avOf.get(t);
      a.lists = a.lists.filter(function (x) { return x !== l; });
      avQueue(l, "removetrack", t);
    }
    // avNew is a new track (host's: video, its id, language, label).
    function avNew(video, srcId, lang, label, kind, sbId, sb, el) {
      var o = Object.create((video ? VideoTrack : AudioTrack).prototype);
      avOf.set(o, { id: srcId, srcId: srcId, kind: kind, label: label, language: lang, on: false, video: video,
        lists: [], sb: sb || null, sbId: sbId || 0, el: el });
      return o;
    }
    // avUnique gives t an id no other of the element's tracks has (a
    // MediaSource's SourceBuffers may have the same).
    function avUnique(s, a) {
      var taken = function (id) {
        return [s.audio, s.video].some(function (l) { return l && avLists.get(l).items.some(function (x) { return avOf.get(x).id === id; }); });
      };
      if (!taken(a.id)) return;
      for (var n = 2; taken(a.srcId + "-" + n); n++);
      a.id = a.srcId + "-" + n;
    }
    function avLists2(el) { var s = st(el); return [s.audio || (s.audio = avList(false)), s.video || (s.video = avList(true))]; }
    // avSet sets an AudioTrack's enabled, or a VideoTrack's selected (a
    // video track selected unselects the others in its lists).
    function avSet(o, a, v) {
      var changed = [];
      if (a.video && v) {
        a.lists.forEach(function (l) {
          avLists.get(l).items.forEach(function (x) {
            var b = avOf.get(x);
            if (x !== o && b.on) { b.on = false; if (changed.indexOf(l) < 0) changed.push(l); }
          });
        });
      }
      if (a.on !== v) {
        a.on = v;
        a.lists.forEach(function (l) { if (changed.indexOf(l) < 0) changed.push(l); });
      }
      changed.forEach(function (l) { avQueue(l, "change"); });
      if (changed.length) avTouched(a);
    }
    // avTouched: a track's state changed: the player plays what's chosen,
    // and its MediaSource's active SourceBuffers follow.
    function avTouched(a) {
      if (a.el) avChoose(a.el);
      if (a.sb) { var b = sbOf.get(a.sb); if (b && !b.removed) syncActive(b.ms); }
    }
    function avChoose(el) {
      var s = st(el);
      if (!s.id || s.live) return;
      var pick = function (l) {
        var ts = l ? avLists.get(l).items : [];
        for (var i = 0; i < ts.length; i++) if (avOf.get(ts[i]).on) return avOf.get(ts[i]);
        return null;
      };
      var a = pick(s.audio), v = pick(s.video);
      host.mediaChoose(s.id, !!a, a ? a.sbId : 0, a ? a.srcId : "", !!v, v ? v.sbId : 0, v ? v.srcId : "");
    }
    // avTake: the element's resource's tracks (at its metadata): the
    // first of each kind enabled (selected).
    function avTake(el, s, flat, sb, sbId) {
      var lists = avLists2(el), made = [], firstA = true, firstV = true;
      for (var i = 0; i + 3 < flat.length; i += 4) {
        var video = !!flat[i], first = video ? firstV : firstA;
        if (video) firstV = false; else firstA = false;
        var o = avNew(video, String(flat[i + 1]), String(flat[i + 2]), String(flat[i + 3]), first ? "main" : "alternative", sbId, sb, el);
        var a = avOf.get(o), l = lists[video ? 1 : 0];
        avUnique(s, a);
        // (the first enabled, the first selected: if the element has none)
        if (!avLists.get(l).items.some(function (x) { return avOf.get(x).on; })) a.on = true;
        made.push(o);
        if (sb) avAdd(video ? sb.videoTracks : sb.audioTracks, o);
        avAdd(l, o);
      }
      if (made.length) avChoose(el);
      return made;
    }
    // avDrop takes tracks out of their lists (their resource's gone): a
    // change event, for a list whose enabled (selected) track went.
    function avDrop(ts) {
      var changed = [];
      ts.forEach(function (o) {
        var a = avOf.get(o);
        a.lists.slice().forEach(function (l) {
          if (a.on && avLists.get(l).items.indexOf(o) >= 0 && changed.indexOf(l) < 0) changed.push(l);
          avRemove(l, o);
        });
        a.sb = null;
        a.el = null;
      });
      changed.forEach(function (l) { avQueue(l, "change"); });
    }
    // avForget: the element's tracks go (it loads again).
    function avForget(s) {
      var ts = [];
      [s.audio, s.video].forEach(function (l) { if (l) ts = ts.concat(avLists.get(l).items); });
      if (!ts.length) return;
      // (the resource's own: no change event, as HTML has it)
      ts.forEach(function (o) { avOf.get(o).on = false; });
      avDrop(ts);
    }

    function HTMLMediaElement() { throw new TypeError("Illegal constructor"); }
    HTMLMediaElement.prototype = Object.create(Object.getPrototypeOf(V.prototype), { constructor: { value: HTMLMediaElement, writable: true, configurable: true } });
    Object.setPrototypeOf(V.prototype, HTMLMediaElement.prototype);
    Object.setPrototypeOf(A.prototype, HTMLMediaElement.prototype);
    def(g, "HTMLMediaElement", HTMLMediaElement);
    var M = HTMLMediaElement.prototype;
    // Text tracks (zscript_tracks.js) are told what moves the time.
    var textHooks = { time: null, track: null, wait: null, emptyList: null };
    Object.defineProperty(HTMLMediaElement, host.priv("textHooks"), { value: textHooks });
    // streamHooks (zscript_capture.js's): is(object), whether it's a
    // MediaStream; play(el, object, video), a player of one (srcObject),
    // its id; stop(el, object), the element's done with it
    var streamHooks = { is: null, play: null, stop: null };
    function isStream(s) { return !!s.srcObject && !!streamHooks.is && streamHooks.is(s.srcObject); }
    Object.defineProperty(HTMLMediaElement, host.priv("streamHooks"), { value: streamHooks });
    function textTime(el, why) { if (textHooks.time) textHooks.time(el, why); }
    var consts = { NETWORK_EMPTY: 0, NETWORK_IDLE: 1, NETWORK_LOADING: 2, NETWORK_NO_SOURCE: 3,
      HAVE_NOTHING: 0, HAVE_METADATA: 1, HAVE_CURRENT_DATA: 2, HAVE_FUTURE_DATA: 3, HAVE_ENOUGH_DATA: 4 };
    Object.keys(consts).forEach(function (k) {
      Object.defineProperty(HTMLMediaElement, k, { value: consts[k], enumerable: true });
      Object.defineProperty(M, k, { value: consts[k], enumerable: true });
    });

    // Each element's state, kept off the element. Its player (host's,
    // by id) loads, decodes and plays its resource; the element follows
    // HTML's media element model: the resource selection (src, else its
    // <source> children in turn), readyState and its events, play() and
    // its promises, seeking, the end. (Video isn't decoded yet: a <video>
    // plays only what has no pictures.)
    var states = new WeakMap(), byId = new Map();
    function st(el) {
      var s = states.get(el);
      if (!s) {
        s = { network: 0, ready: 0, error: null, muted: false, mutedSet: false, volume: 1, rate: 1, defaultRate: 1,
          time: 0, duration: NaN, paused: true, ended: false, seeking: false, srcObject: null, gen: 0, id: 0, src: "",
          plays: [], timer: 0, autoplaying: true, source: null, deferred: null, text: null, audio: null, video: null };
        states.set(el, s);
        // (What :playing, :seeking and the like go by.)
        ["paused", "seeking", "ready", "network", "muted", "mutedSet"].forEach(function (k) {
          var v = s[k];
          Object.defineProperty(s, k, { get: function () { return v; }, set: function (x) { if (v !== x) { v = x; states4(el, s); } } });
        });
        states4(el, s);
      }
      return s;
    }
    // away: it's in a window of its own (Picture-in-Picture).
    function away(el) { return !!host.pipIs && host.pipIs(el); }
    function isSource(k) { return k.localName === "source" && k.namespaceURI === "http://www.w3.org/1999/xhtml"; }
    function fire(el, type) {
      el.dispatchEvent(new Event(type));
      if (el instanceof HTMLMediaElement) show(el);
    }
    // show tells the engine what the element's controls show.
    function show(el) {
      var s = st(el);
      host.mediaShow(el, s.paused, isMuted(el, s), el.currentTime, s.duration, s.rate, s.ready, s.id);
    }
    // later(el, f): f as a media element task, if the element hasn't
    // loaded again since.
    function later(el, f) {
      var s = st(el), gen = s.gen;
      g.setTimeout(function () { if (st(el).gen === gen) f(); }, 0);
    }
    function settle(s, ok, err) {
      var ps = s.plays;
      s.plays = [];
      ps.forEach(function (p) { if (ok) p[0](); else p[1](err); });
    }
    function ro(name, get) { Object.defineProperty(M, name, { get: get, configurable: true, enumerable: true }); }
    function rw(name, get, set) { Object.defineProperty(M, name, { get: get, set: set, configurable: true, enumerable: true }); }
    // muted follows the muted attribute until it's set (then it's what
    // was set).
    function states4(el, s) {
      host.mediaState(el, 1 | (s.paused ? 0 : 2) | (s.seeking ? 4 : 0) | (!s.paused && s.network === 2 && s.ready < 3 ? 8 : 0) | (isMuted(el, s) ? 16 : 0));
    }
    function isMuted(el, s) { return s.mutedSet ? s.muted : el.hasAttribute("muted"); }
    function level(el, s) { return isMuted(el, s) ? 0 : s.volume; }

    // The player tells the element what happened.
    host.mediaHook(onMedia);
    // (a stream's ended: its element hears as from its player)
    streamHooks.ended = function (id) { onMedia(id, "ended", 0); };
    function onMedia(id, ev, v, node) {
      if (id === 0) {
        // (from the document: the element, or a <source> of it, was
        // inserted, or its src set)
        if (ev === "track" || ev === "track-src") {
          // (a <track> was put in or taken out of an element, or its src
          // changed)
          if (textHooks.track) textHooks.track(node, ev);
          return;
        }
        var ns = st(node);
        if (ev === "src") node.load();
        else if (ev === "ui-toggle") {
          // (the controls: as the page's own buttons would)
          if (ns.paused || ns.ended) node.play().catch(function () {}); else node.pause();
          show(node);
        } else if (ev === "ui-seek") {
          if (ns.duration > 0 && ns.duration < Infinity) node.currentTime = v * ns.duration;
          show(node);
        } else if (ev === "ui-time") {
          if (ns.duration > 0) node.currentTime = Math.max(0, ns.duration < Infinity ? Math.min(v, ns.duration) : v);
          show(node);
        } else if (ev === "ui-mute") { node.muted = !node.muted; show(node); }
        else if (ev === "muted") {
          // (its muted attribute changed: what it plays at, while it
          // follows it)
          if (ns.id) host.mediaVolume(ns.id, level(node, ns));
          show(node);
        }
        else if (ev === "remove") {
          // (taken out of the document: paused, once it's settled, if
          // it's not been put back)
          Promise.resolve().then(function () { if (!node.isConnected && !away(node)) node.pause(); });
        }
        else if (ev === "insert" && ns.network === 0) select(node, ns);
        else if (ev === "insert" && ns.network === 3 && ns.source && ns.source.waiting) {
          // (a <source> came while the selection waited for one: it
          // carries on from after the last it tried)
          var c = ns.source, kids = Array.prototype.filter.call(node.children, isSource);
          var at = c.last ? kids.indexOf(c.last) : -1;
          c.list = kids.slice(at + 1);
          c.i = 0;
          c.waiting = false;
          nextSource(node, ns);
        }
        return;
      }
      var el = byId.get(id);
      if (!el) return;
      var s = st(el);
      if (s.id !== id) return;
      switch (ev) {
        case "meta":
          if (s.ms) break; // (a MediaSource's: msInit)
          if (s.live) { liveMeta(el, s, id); break; }
          s.duration = v;
          s.ready = 1;
          fire(el, "durationchange");
          if (s.id !== id) return;
          if (el instanceof V) {
            var size = host.mediaVideoSize(id); // (w × 65536 + h)
            s.vw = Math.floor(size / 65536);
            s.vh = size % 65536;
            if (s.vw) fire(el, "resize");
          }
          if (s.id !== id) return;
          avTake(el, s, host.mediaTracks(id));
          fire(el, "loadedmetadata");
          if (s.id !== id) return;
          if (s.time > 0) seek(el, s, s.time); // (a time set before)
          // (not past HAVE_METADATA while its text tracks load)
          if (textHooks.wait && textHooks.wait(el, function () { if (s.id === id && s.ready < 2) enough(el, s, id); })) break;
          enough(el, s, id);
          break;
        case "resize":
          // (its pictures are another size now)
          if (el instanceof V) {
            s.vw = Math.floor(v / 65536);
            s.vh = v % 65536;
            fire(el, "resize");
          }
          break;
        case "ready":
          // (a MediaSource's player has run out, or has more again)
          msReady(el, s);
          break;
        case "duration":
          if (s.duration !== v) { s.duration = v; fire(el, "durationchange"); }
          break;
        case "progress":
          fire(el, "progress");
          break;
        case "loaded":
          s.network = 1;
          fire(el, "progress");
          fire(el, "suspend");
          break;
        case "error":
          failed(el, s, v);
          break;
        case "seeked":
          s.seeking = false;
          msReady(el, s);
          textTime(el, "seeked");
          fire(el, "timeupdate");
          fire(el, "seeked");
          break;
        case "ended":
          if (s.live && s.ended) break; // (it's heard already)
          if (s.live && s.duration === Infinity) {
            // (a stream's ended: its duration's how long it played)
            s.duration = host.mediaTime(id);
            fire(el, "durationchange");
            if (s.id !== id) return;
          }
          if (el.hasAttribute("loop") && !s.live) { seek(el, s, 0); host.mediaPlay(id); return; }
          s.ended = true;
          ticking(el, s, false);
          textTime(el, "ended");
          var wasPlaying = !s.paused;
          s.paused = true;
          var tell = function () {
            if (s.id !== id) return;
            fire(el, "timeupdate");
            if (wasPlaying) fire(el, "pause");
            fire(el, "ended");
          };
          // (after the cues' exits that queued; a stream's, now: it's
          // already a task of its own)
          if (s.live) tell(); else host.task(tell);
          break;
      }
    }

    // liveMeta: a stream's metadata, and its first picture, each event a
    // task of its own (as browsers have them: pages wait for each).
    function liveMeta(el, s, id) {
      var steps = [
        function () { s.duration = Infinity; s.ready = 1; fire(el, "durationchange"); },
        function () {
          if (!(el instanceof V)) return;
          var size = host.mediaVideoSize(id);
          s.vw = Math.floor(size / 65536);
          s.vh = size % 65536;
          if (s.vw) fire(el, "resize");
        },
        function () { fire(el, "loadedmetadata"); },
        function () { s.ready = 4; s.hadData = true; textTime(el, "ready"); fire(el, "loadeddata"); },
        function () {
          fire(el, "canplay");
          if (s.id !== id) return;
          if (!s.paused) { host.mediaPlay(id); ticking(el, s, true); fire(el, "playing"); settle(s, true); }
          else if (s.autoplaying && el.hasAttribute("autoplay") && mayPlay(el, s)) {
            s.paused = false;
            s.autoplaying = false;
            host.mediaPlay(id);
            ticking(el, s, true);
            fire(el, "play");
            fire(el, "playing");
          }
        },
        function () { fire(el, "canplaythrough"); }
      ];
      var i = 0;
      (function next() {
        if (s.id !== id) return;
        steps[i++]();
        if (i < steps.length) g.setTimeout(next, 0);
      })();
    }

    // enough: there's enough to play: HAVE_ENOUGH_DATA, and it plays if
    // it's been told to.
    function enough(el, s, id) {
      var first = !s.hadData;
      s.ready = 4;
      s.hadData = true;
      textTime(el, "ready");
      if (first) fire(el, "loadeddata");
      if (s.id !== id) return;
      fire(el, "canplay");
      if (s.id !== id) return;
      if (!s.paused) { host.mediaPlay(id); ticking(el, s, true); fire(el, "playing"); settle(s, true); }
      else if (s.autoplaying && el.hasAttribute("autoplay") && mayPlay(el, s)) {
        s.paused = false;
        s.autoplaying = false;
        host.mediaPlay(id);
        ticking(el, s, true);
        fire(el, "play");
        fire(el, "playing");
      }
      fire(el, "canplaythrough");
    }

    // Sound may start once the user's interacted with the page, or
    // without them if there's none to hear (the browser's policy decides:
    // host.mediaMayPlay).
    function mayPlay(el, s) { return host.mediaMayPlay(isMuted(el, s) || s.volume === 0); }

    // timeupdate four times a second while playing. (One that's never been in
    // the document plays too: new Audio(url).play(). Taken out of it, it's
    // paused: "remove".)
    function ticking(el, s, on) {
      if (s.timer) { g.clearInterval(s.timer); s.timer = 0; }
      textTime(el, on ? "play" : "pause");
      if (!on) return;
      s.timer = g.setInterval(function () {
        msReady(el, s);
        textTime(el, "tick");
        fire(el, "timeupdate");
      }, 250);
    }

    // The load algorithm's reset, then the resource selection.
    function stop(el, s) {
      if (s.live && streamHooks.stop) streamHooks.stop(el, s.srcObject);
      if (s.id) { host.mediaClose(s.id); byId.delete(s.id); s.id = 0; }
      detach(s);
      avForget(s);
      ticking(el, s, false);
    }
    def(M, "load", function load() {
      var el = this, s = st(el);
      stop(el, s);
      s.gen++;
      settle(s, false, new DOMException("The play() request was interrupted by a new load request.", "AbortError"));
      if (s.network === 1 || s.network === 2) fire(el, "abort");
      if (s.network !== 0) {
        s.network = 0;
        s.ready = 0;
        s.paused = true;
        s.seeking = false;
        s.time = 0;
        fire(el, "emptied");
        if (!isNaN(s.duration)) { s.duration = NaN; fire(el, "durationchange"); }
      }
      if (s.rate !== s.defaultRate) {
        // (playbackRate is set to defaultPlaybackRate: a change, as any)
        s.rate = s.defaultRate;
        g.setTimeout(function () { fire(el, "ratechange"); }, 0);
      }
      s.live = false;
      s.vw = s.vh = 0;
      s.hadData = false;
      s.error = null;
      s.ended = false;
      s.autoplaying = true;
      s.deferred = null;
      textTime(el, "load");
      select(el, s, true);
    });
    function select(el, s, asked) {
      // (a MediaSource's object URL is the MediaSource's when the load
      // starts, even if it's revoked before the selection gets to it)
      s.msAtLoad = el.src && msURLs.get(el.src) ? [el.src, msURLs.get(el.src)] : null;
      var sources = Array.prototype.filter.call(el.children, isSource);
      if (!asked && el.getAttributeNS(null, "src") === null && !s.srcObject && !sources.length) return;
      s.network = 3;
      var gen = ++s.gen;
      Promise.resolve().then(function () {
        if (s.gen !== gen) return;
        sources = Array.prototype.filter.call(el.children, isSource);
        if (el.getAttributeNS(null, "src") === null && !s.srcObject && !sources.length) { s.network = 0; return; }
        s.network = 2;
        later(el, function () { fire(el, "loadstart"); });
        if (s.srcObject) {
          // (a MediaStream: live, as long as it is; nothing's fetched,
          // nor sought)
          var lid = streamHooks.play ? streamHooks.play(el, s.srcObject, el instanceof V) : 0;
          if (!lid) { later(el, function () { failed(el, s, 4); }); return; }
          s.src = "";
          s.live = true;
          s.id = lid;
          byId.set(lid, el);
          host.mediaVolume(lid, level(el, s));
          return;
        }
        if (el.getAttributeNS(null, "src") !== null) {
          s.source = null;
          var src = el.getAttributeNS(null, "src");
          var url = null;
          try { url = new URL(src, el.baseURI).href; } catch (e) {}
          if (src === "" || url === null) { failNow(el, s); return; }
          start(el, s, el.src); // (parsed in the document's encoding)
          return;
        }
        s.source = { list: sources, i: 0 };
        nextSource(el, s);
      });
    }
    // The next <source> it may play (one whose type it can't is passed).
    function nextSource(el, s) {
      var c = s.source;
      while (c.i < c.list.length) {
        var src = c.list[c.i++];
        if (src.parentNode !== el) continue;
        c.last = src;
        var type = src.getAttribute("type");
        if (!src.hasAttribute("src") || src.getAttribute("src") === "" || type !== null && type !== "" && M.canPlayType.call(el, type) === "") {
          later(el, function () { fire(src, "error"); });
          continue;
        }
        start(el, s, src.src);
        return;
      }
      s.network = 3; // (waiting for another <source>)
      c.waiting = true;
    }
    function start(el, s, url) {
      s.src = url;
      var ms = msURLs.get(url) || s.msAtLoad && s.msAtLoad[0] === url && s.msAtLoad[1];
      s.msAtLoad = null;
      if (ms) { attach(el, s, ms); return; }
      if (el.preload === "none" && !el.hasAttribute("autoplay") && s.paused && !/^blob:/.test(url)) {
        // (preload=none: nothing's fetched until it's played)
        s.deferred = url;
        later(el, function () { s.network = 1; fire(el, "suspend"); });
        return;
      }
      open(el, s, url);
    }
    function open(el, s, url) {
      s.deferred = null;
      var id = host.mediaOpen(url, el instanceof V, el.crossOrigin);
      if (!id) { later(el, function () { failed(el, s, 4); }); return; }
      s.id = id;
      byId.set(id, el);
      host.mediaVolume(id, level(el, s));
      host.mediaRate(id, s.rate);
    }
    // failNow: a src that can't be fetched at all (empty, or not a URL):
    // the error's there at once, its event a task later (as browsers
    // have it).
    function failNow(el, s) {
      s.error = mediaError(4, "MEDIA_ELEMENT_ERROR: Empty src attribute");
      s.network = 3;
      later(el, function () {
        fire(el, "error");
        settle(s, false, new DOMException("Failed to load because no supported source was found.", "NotSupportedError"));
      });
    }
    // failed: the resource can't be played (code 2: it didn't come; 4:
    // it's not something this plays).
    function failed(el, s, code) {
      var src = s.source && s.source.list[s.source.i - 1];
      stop(el, s);
      if (s.source && src) {
        fire(src, "error");
        nextSource(el, s);
        return;
      }
      s.error = mediaError(Math.abs(code), code === 2 ? "MEDIA_ELEMENT_ERROR: Network error" : code < 0 ? "MEDIA_ELEMENT_ERROR: Media load rejected by URL safety check" : "MEDIA_ELEMENT_ERROR: Format error");
      s.network = code === 2 ? 1 : 3;
      fire(el, "error");
      settle(s, false, new DOMException("Failed to load because no supported source was found.", "NotSupportedError"));
    }

    function seek(el, s, t) {
      t = +t;
      if (!(t === t)) t = 0;
      if (s.live || isStream(s)) return; // (a stream's live: there's nowhere to go)
      if (s.ready < 1 || !s.id) { s.time = Math.max(0, t); textTime(el, "seek"); return; }
      if (s.duration < Infinity) t = Math.min(t, s.duration);
      t = Math.max(0, t);
      s.time = t;
      s.seeking = true;
      s.ended = false;
      var wait = false;
      if (s.ms && msAhead(s.ms, t) < 0) {
        // (nothing's there yet: it waits for it)
        wait = !s.paused && s.ready >= 3;
        s.ready = Math.min(s.ready, 1);
      }
      host.mediaSeek(s.id, t);
      textTime(el, "seek");
      later(el, function () { fire(el, "seeking"); if (wait) fire(el, "waiting"); });
    }

    ro("networkState", function () { return st(this).network; });
    ro("readyState", function () { return st(this).ready; });
    ro("error", function () { return st(this).error; });
    ro("currentSrc", function () { return st(this).src; });
    ro("duration", function () { return st(this).duration; });
    ro("paused", function () { return st(this).paused; });
    ro("ended", function () { var s = st(this); return s.ended && (s.live || !this.hasAttribute("loop")); });
    ro("seeking", function () { return st(this).seeking; });
    ro("buffered", function () {
      var s = st(this);
      if (s.ms) return ranges(pairs(host.msBuffered(s.ms.id)));
      if (s.live) return ranges([]);
      var end = s.id && s.ready >= 1 ? host.mediaBuffered(s.id) : 0;
      return ranges(end > 0 ? [[0, end]] : []);
    });
    ro("played", function () {
      // (a stream's: from the start to now)
      var s = st(this);
      if (!s.live) return noRanges.call(this);
      var t = this.currentTime;
      return ranges(t > 0 ? [[0, t]] : []);
    });
    ro("seekable", function () {
      var s = st(this);
      if (s.ms && host.msDuration(s.ms.id) === Infinity) {
        var b = pairs(host.msBuffered(s.ms.id)), live = s.ms.live;
        if (live) return ranges(b.length ? [[Math.min(live[0], b[0][0]), Math.max(live[1], b[b.length - 1][1])]] : [live]);
        return ranges(b.length ? [[0, b[b.length - 1][1]]] : []);
      }
      return ranges(s.ready >= 1 && s.duration > 0 && s.duration < Infinity ? [[0, s.duration]] : []);
    });
    ro("audioTracks", function () { return avLists2(this)[0]; });
    ro("videoTracks", function () { return avLists2(this)[1]; });
    ro("sinkId", function () { return ""; });
    rw("currentTime", function () {
      var s = st(this);
      if (!s.id || s.ready < 1 || s.seeking) return s.time;
      return s.ended && s.duration < Infinity ? s.duration : host.mediaTime(s.id);
    }, function (v) {
      v = +v;
      if (!isFinite(v)) throw new TypeError("Failed to set the 'currentTime' property on 'HTMLMediaElement': The provided double value is non-finite.");
      seek(this, st(this), v);
    });
    rw("volume", function () { return st(this).volume; }, function (v) {
      v = +v;
      if (!isFinite(v)) throw new TypeError("Failed to set the 'volume' property on 'HTMLMediaElement': The provided double value is non-finite.");
      if (!(v >= 0 && v <= 1)) throw new DOMException("The volume provided (" + v + ") is outside the range [0, 1].", "IndexSizeError");
      var s = st(this);
      if (s.volume !== v) {
        s.volume = v;
        if (s.id) host.mediaVolume(s.id, level(this, s));
        var el = this;
        later(el, function () { fire(el, "volumechange"); });
      }
    });
    rw("muted", function () { return isMuted(this, st(this)); }, function (v) {
      var s = st(this), was = isMuted(this, s);
      s.muted = !!v;
      s.mutedSet = true;
      if (was !== !!v) {
        if (s.id) host.mediaVolume(s.id, level(this, s));
        var el = this;
        later(el, function () { fire(el, "volumechange"); });
      }
    });
    rw("defaultMuted", function () { return this.hasAttribute("muted"); }, function (v) {
      if (v) this.setAttribute("muted", ""); else this.removeAttribute("muted");
    });
    rw("playbackRate", function () { var s = st(this); return isStream(s) ? 1 : s.rate; }, function (v) {
      v = +v;
      if (!isFinite(v)) throw new TypeError("Failed to set the 'playbackRate' property on 'HTMLMediaElement': The provided double value is non-finite.");
      if (v !== 0 && (v < 0.0625 || v > 16)) throw new DOMException("The provided playback rate (" + v + ") is not in the supported playback range.", "NotSupportedError");
      var s = st(this);
      if (isStream(s)) return; // (a stream's is always 1)
      if (s.rate !== v) {
        s.rate = v;
        if (s.id) host.mediaRate(s.id, v);
        var el = this;
        later(el, function () { fire(el, "ratechange"); });
      }
    });
    rw("defaultPlaybackRate", function () { var s = st(this); return isStream(s) ? 1 : s.defaultRate; }, function (v) {
      var s = st(this);
      if (isStream(s)) return;
      if (s.defaultRate !== +v) { s.defaultRate = +v; var el = this; later(el, function () { fire(el, "ratechange"); }); }
    });
    rw("preservesPitch", function () { return true; }, function () {});
    rw("srcObject", function () { return st(this).srcObject; }, function (v) { st(this).srcObject = v; this.load(); });
    rw("preload", function () {
      if (isStream(st(this))) return "none"; // (a stream can't be loaded ahead)
      var v = (this.getAttribute("preload") || "").toLowerCase();
      return v === "none" || v === "metadata" || v === "auto" ? v : v === "" && this.hasAttribute("preload") ? "auto" : "metadata";
    }, function (v) { if (!isStream(st(this))) this.setAttribute("preload", String(v)); });
    rw("crossOrigin", function () {
      var v = this.getAttribute("crossorigin");
      return v === null ? null : v.toLowerCase() === "use-credentials" ? "use-credentials" : "anonymous";
    }, function (v) { if (v === null || v === undefined) this.removeAttribute("crossorigin"); else this.setAttribute("crossorigin", String(v)); });

    def(M, "play", function play() {
      if (!(this instanceof g.HTMLMediaElement)) return Promise.reject(new TypeError("Failed to execute 'play' on 'HTMLMediaElement': Illegal invocation"));
      var el = this, s = st(el);
      if (s.error && s.error.code === 4) {
        return Promise.reject(new DOMException("The element has no supported sources.", "NotSupportedError"));
      }
      if (!mayPlay(el, s)) {
        return Promise.reject(new DOMException("play() failed because the user didn't interact with the document first.", "NotAllowedError"));
      }
      if (s.network === 0) el.load();
      var p = new Promise(function (res, rej) { s.plays.push([res, rej]); });
      if (s.deferred) open(el, s, s.deferred);
      if (s.ended) seek(el, s, 0);
      s.autoplaying = false;
      if (s.paused) {
        s.paused = false;
        later(el, function () { fire(el, "play"); });
        if (s.ready >= 3) {
          host.mediaPlay(s.id);
          ticking(el, s, true);
          later(el, function () { fire(el, "playing"); settle(s, true); });
        } else {
          later(el, function () { fire(el, "waiting"); });
        }
      } else if (s.ready >= 3) {
        later(el, function () { settle(s, true); });
      }
      return p;
    });
    def(M, "pause", function pause() {
      var el = this, s = st(el);
      if (s.network === 0) el.load();
      s.autoplaying = false;
      if (!s.paused) {
        s.paused = true;
        if (s.id) host.mediaPause(s.id);
        ticking(el, s, false);
        later(el, function () {
          fire(el, "timeupdate");
          fire(el, "pause");
        });
        settle(s, false, new DOMException("The play() request was interrupted by a call to pause().", "AbortError"));
      }
    });
    def(M, "canPlayType", function canPlayType(type) {
      return host.mediaCanPlay(String(type));
    });
    def(M, "setSinkId", function setSinkId() { return Promise.reject(new DOMException("Audio output devices are not supported", "NotSupportedError")); });
    def(M, "setMediaKeys", function setMediaKeys() { return Promise.reject(new DOMException("Encrypted media is not supported", "NotSupportedError")); });
    ro("mediaKeys", function () { return null; });
    def(M, "captureStream", function captureStream() { throw new DOMException("Media capture is not supported", "NotSupportedError"); });
    ["abort", "canplay", "canplaythrough", "durationchange", "emptied", "ended", "loadeddata", "loadedmetadata",
      "loadstart", "pause", "play", "playing", "progress", "ratechange", "seeked", "seeking", "stalled", "suspend",
      "timeupdate", "volumechange", "waiting", "encrypted", "waitingforkey"].forEach(function (t) {
      var key = "on" + t, slot = "__on" + t;
      if (key in M) return;
      Object.defineProperty(M, key, {
        configurable: true, enumerable: true,
        get: function () { return this[slot] || null; },
        set: function (f) {
          if (this[slot]) this.removeEventListener(t, this[slot]);
          this[slot] = typeof f === "function" ? f : null;
          if (this[slot]) this.addEventListener(t, this[slot]);
        },
      });
    });
    // (Setting src, the property or the attribute, loads: the document
    // tells the element, mediaHook's "src".)

    // --------------------------------------------- Media Source Extensions --
    // MediaSource and SourceBuffer: what script appends (WebM) is parsed
    // and buffered by the engine (media.Source), and a media element whose
    // src is a MediaSource's object URL plays it.
    var msOf = new WeakMap(), sbOf = new WeakMap(), msURLs = new Map(), token = {};
    function msState(o) { var m = msOf.get(o); if (!m) throw new TypeError("Illegal invocation"); return m; }
    function sbState(o) { var b = sbOf.get(o); if (!b) throw new TypeError("Illegal invocation"); return b; }
    function invalid(what, why) { return new DOMException("Failed to execute '" + what + "': " + why, "InvalidStateError"); }
    function handlers(proto, names) {
      names.forEach(function (t) {
        var slot = "__on" + t;
        Object.defineProperty(proto, "on" + t, {
          configurable: true, enumerable: true,
          get: function () { return this[slot] || null; },
          set: function (f) {
            if (this[slot]) this.removeEventListener(t, this[slot]);
            this[slot] = typeof f === "function" ? f : null;
            if (this[slot]) this.addEventListener(t, this[slot]);
          },
        });
      });
    }
    function task(f) { g.setTimeout(f, 0); }
    function simple(target, type) { target.dispatchEvent(new Event(type)); }
    function pairs(flat) { var out = []; for (var i = 0; i + 1 < flat.length; i += 2) out.push([flat[i], flat[i + 1]]); return out; }

    class SourceBufferList extends EventTarget {
      constructor(t) { if (t !== token) throw new TypeError("Illegal constructor"); super(); this.__list = []; }
      get length() { return this.__list.length; }
    }
    handlers(SourceBufferList.prototype, ["addsourcebuffer", "removesourcebuffer"]);
    Object.defineProperty(SourceBufferList.prototype, Symbol.iterator, { value: Array.prototype.values, writable: true, configurable: true });
    function listSet(l, list) {
      for (var i = list.length; i < l.__list.length; i++) delete l[i];
      l.__list = list;
      list.forEach(function (b, i) { Object.defineProperty(l, i, { value: b, configurable: true, enumerable: true }); });
    }
    function listAdd(l, b) { if (l.__list.indexOf(b) < 0) { listSet(l, l.__list.concat([b])); task(function () { simple(l, "addsourcebuffer"); }); } }
    function listRemove(l, b) {
      var i = l.__list.indexOf(b);
      if (i < 0) return false;
      listSet(l, l.__list.filter(function (x) { return x !== b; }));
      task(function () { simple(l, "removesourcebuffer"); });
      return true;
    }

    class MediaSource extends EventTarget {
      constructor() {
        super();
        msOf.set(this, { id: host.msNew(), state: "closed", el: null, bufs: new SourceBufferList(token), active: new SourceBufferList(token), live: null, self: this });
      }
      get sourceBuffers() { return msState(this).bufs; }
      get activeSourceBuffers() { return msState(this).active; }
      get readyState() { return msState(this).state; }
      get duration() { var m = msState(this); return m.state === "closed" ? NaN : host.msDuration(m.id); }
      set duration(v) {
        var m = msState(this);
        v = +v;
        if (v < 0 || v !== v) throw new TypeError("Failed to set the 'duration' property on 'MediaSource': The value provided (" + v + ") is negative or NaN.");
        if (m.state !== "open") throw invalid("duration", "The MediaSource's readyState is not 'open'.");
        if (anyUpdating(m)) throw invalid("duration", "The 'updating' attribute is true on one or more of this MediaSource's SourceBuffers.");
        if (v < host.msHighest(m.id, true)) throw invalid("duration", "Setting duration below highest presentation timestamp of any buffered coded frames is disallowed. Instead, first do asynchronous remove(newDuration, oldDuration) on all sourceBuffers, where newDuration < oldDuration.");
        durationChange(m, v);
      }
      addSourceBuffer(type) {
        var m = msState(this);
        if (arguments.length < 1) throw new TypeError("Failed to execute 'addSourceBuffer' on 'MediaSource': 1 argument required, but only 0 present.");
        type = String(type);
        if (type === "") throw new TypeError("Failed to execute 'addSourceBuffer' on 'MediaSource': The type provided is empty.");
        if (!host.msSupports(type)) throw new DOMException("Failed to execute 'addSourceBuffer' on 'MediaSource': The type provided ('" + type + "') is unsupported.", "NotSupportedError");
        if (m.state !== "open") throw invalid("addSourceBuffer", "The MediaSource's readyState is not 'open'.");
        var id = host.msAdd(m.id, type);
        if (!id) throw new DOMException("Failed to execute 'addSourceBuffer' on 'MediaSource': The type provided ('" + type + "') is unsupported.", "NotSupportedError");
        var sb = new SourceBuffer(token);
        sbOf.set(sb, { id: id, ms: m, updating: false, removed: false, gen: 0, mode: "segments", offset: 0, winStart: 0, winEnd: Infinity, inited: false });
        listAdd(m.bufs, sb);
        return sb;
      }
      removeSourceBuffer(sb) {
        var m = msState(this);
        if (!(sb instanceof SourceBuffer)) throw new TypeError("Failed to execute 'removeSourceBuffer' on 'MediaSource': parameter 1 is not of type 'SourceBuffer'.");
        var b = sbOf.get(sb);
        if (!b || m.bufs.__list.indexOf(sb) < 0) throw new DOMException("Failed to execute 'removeSourceBuffer' on 'MediaSource': The SourceBuffer provided is not contained in this MediaSource.", "NotFoundError");
        dropBuffer(m, sb, b);
      }
      endOfStream(error) {
        var m = msState(this);
        if (error !== undefined && error !== "network" && error !== "decode") throw new TypeError("Failed to execute 'endOfStream' on 'MediaSource': The provided value '" + error + "' is not a valid enum value of type EndOfStreamError.");
        if (m.state !== "open") throw invalid("endOfStream", "The MediaSource's readyState is not 'open'.");
        if (anyUpdating(m)) throw invalid("endOfStream", "The 'updating' attribute is true on one or more of this MediaSource's SourceBuffers.");
        endOfStream(m, error);
      }
      setLiveSeekableRange(start, end) {
        var m = msState(this);
        if (m.state !== "open") throw invalid("setLiveSeekableRange", "The MediaSource's readyState is not 'open'.");
        start = +start; end = +end;
        if (start < 0 || start > end) throw new TypeError("Failed to execute 'setLiveSeekableRange' on 'MediaSource': The start provided (" + start + ") is outside the range (0, " + end + ").");
        m.live = [start, end];
      }
      clearLiveSeekableRange() {
        var m = msState(this);
        if (m.state !== "open") throw invalid("clearLiveSeekableRange", "The MediaSource's readyState is not 'open'.");
        m.live = null;
      }
      static isTypeSupported(type) {
        if (arguments.length < 1) throw new TypeError("Failed to execute 'isTypeSupported' on 'MediaSource': 1 argument required, but only 0 present.");
        return host.msSupports(String(type));
      }
      static get canConstructInDedicatedWorker() { return false; }
    }
    handlers(MediaSource.prototype, ["sourceopen", "sourceended", "sourceclose"]);
    function anyUpdating(m) { return m.bufs.__list.some(function (sb) { return sbOf.get(sb).updating; }); }
    function setState(m, state) {
      if (m.state === state) return;
      m.state = state;
      var ev = state === "open" ? "sourceopen" : state === "ended" ? "sourceended" : "sourceclose";
      task(function () { simple(m.self, ev); });
    }
    // (appending, removing or setting things on a stream that's ended
    // opens it again)
    function reopen(m) {
      if (m.state === "ended") { host.msEnded(m.id, false); setState(m, "open"); }
    }
    function durationChange(m, d) {
      var old = host.msDuration(m.id);
      if (old === d) return;
      var high = 0;
      m.bufs.__list.forEach(function (sb) {
        var r = pairs(host.sbBuffered(sbOf.get(sb).id));
        if (r.length) high = Math.max(high, r[r.length - 1][1]);
      });
      if (d < high) d = high;
      host.msSetDuration(m.id, d);
      if (m.el) {
        var el = m.el, s = st(el);
        if (s.ready >= 1 && s.duration !== d) {
          var cur = el.currentTime;
          s.duration = d;
          later(el, function () { fire(el, "durationchange"); });
          if (cur > d) seek(el, s, d); // (the time's past the end now)
        }
      }
    }
    function endOfStream(m, error) {
      setState(m, "ended");
      if (error === undefined) {
        durationChange(m, host.msHighest(m.id, false));
        host.msEnded(m.id, true);
        if (m.el) msReady(m.el, st(m.el));
        return;
      }
      if (!m.el) return;
      var el = m.el, s = st(el);
      if (s.ready === 0) failed(el, s, 4);
      else if (error === "decode") corrupt(el, s);
      else { s.error = mediaError(2, "MEDIA_ELEMENT_ERROR: Network error"); s.network = 1; fire(el, "error"); }
    }
    // corrupt: the media can't be decoded (once it's had its metadata).
    function corrupt(el, s) {
      s.error = mediaError(3, "MEDIA_ELEMENT_ERROR: Decode error");
      s.network = 1;
      fire(el, "error");
    }
    // msInit: each SourceBuffer's had its initialization segment: the
    // element has its metadata.
    function msInit(m) {
      var el = m.el;
      if (!el) return;
      var s = st(el);
      if (s.ready >= 1 || !m.bufs.__list.length || !m.bufs.__list.every(function (sb) { return sbOf.get(sb).inited; })) return;
      s.duration = host.msDuration(m.id);
      s.ready = 1;
      fire(el, "durationchange");
      if (el instanceof V) {
        var size = host.msVideoSize(m.id); // (w × 65536 + h)
        s.vw = Math.floor(size / 65536);
        s.vh = size % 65536;
        if (s.vw) fire(el, "resize");
      }
      fire(el, "loadedmetadata");
      if (s.time > 0) seek(el, s, s.time); // (a time set before)
    }
    // msAhead is how much is buffered from t on (-1: t isn't buffered).
    function msAhead(m, t) {
      var r = pairs(host.msBuffered(m.id));
      for (var i = 0; i < r.length; i++) {
        if (t >= r[i][0] - 0.25 && t < r[i][1]) return r[i][1] - t;
      }
      return -1;
    }
    // msReady: the element's readyState, from what's buffered at the
    // time (and its events, as it goes up or down).
    function msReady(el, s, noUp) {
      var m = s.ms;
      if (!m || s.ready < 1 || s.error) return;
      var t = el.currentTime, ahead = msAhead(m, t), want = 1;
      if (ahead >= 0) want = ahead >= 0.1 || m.state === "ended" ? 4 : 2;
      else if (m.state === "ended" && t >= host.msHighest(m.id, false) - 0.05) want = 4; // (at the end)
      if (s.seeking) want = Math.min(want, 2); // (no further till it's sought)
      var was = s.ready;
      if (want === was) return;
      if (want < was) {
        s.ready = want;
        if (want < 3 && was >= 3 && !s.paused) fire(el, "waiting");
        return;
      }
      // (HAVE_CURRENT_DATA at once; more a task later, as browsers
      // have it: after the append's updateend)
      if (was < 2) {
        s.ready = 2;
        if (!s.hadData) { s.hadData = true; fire(el, "loadeddata"); }
      }
      if (want >= 3 && !s.msUp && !noUp) {
        s.msUp = true;
        later(el, function () {
          s.msUp = false;
          if (s.ms !== m || s.ready < 2 || s.ready >= 3 || s.seeking) return;
          var t = el.currentTime, ahead = msAhead(m, t);
          if (ahead >= 0.1 || ahead >= 0 && m.state === "ended" || m.state === "ended" && t >= host.msHighest(m.id, false) - 0.05) enough(el, s, s.id);
        });
      }
    }
    function dropBuffer(m, sb, b) {
      if (b.updating) {
        b.gen++;
        b.updating = false;
        task(function () { simple(sb, "abort"); simple(sb, "updateend"); });
      }
      listRemove(m.active, sb);
      listRemove(m.bufs, sb);
      b.removed = true;
      // (its tracks go, from its lists and the element's)
      if (b.tracks) { avDrop(b.tracks); b.tracks = null; }
      host.msRemove(m.id, b.id);
    }
    // syncActive: the active SourceBuffers are those with an enabled
    // sound track or a selected video track, in sourceBuffers's order.
    function syncActive(m) {
      var want = m.bufs.__list.filter(function (sb) {
        var b = sbOf.get(sb);
        return b.tracks && b.tracks.some(function (o) { return avOf.get(o).on; });
      });
      var had = m.active.__list;
      listSet(m.active, want);
      had.forEach(function (sb) { if (want.indexOf(sb) < 0) task(function () { simple(m.active, "removesourcebuffer"); }); });
      want.forEach(function (sb) { if (had.indexOf(sb) < 0) task(function () { simple(m.active, "addsourcebuffer"); }); });
    }
    // attach: a media element plays the MediaSource (its src is its URL).
    function attach(el, s, m) {
      if (m.state !== "closed") { later(el, function () { failed(el, s, 4); }); return; }
      m.el = el;
      s.ms = m;
      var id = host.msOpen(m.id, el instanceof V);
      s.id = id;
      byId.set(id, el);
      host.mediaVolume(id, level(el, s));
      host.mediaRate(id, s.rate);
      setState(m, "open");
    }
    // detach: it doesn't any more (it loads something else, or failed).
    function detach(s) {
      var m = s.ms;
      s.ms = null;
      if (!m) return;
      m.el = null;
      host.msSetDuration(m.id, NaN);
      host.msEnded(m.id, false);
      m.live = null;
      m.active.__list.slice().forEach(function (sb) { listRemove(m.active, sb); });
      m.bufs.__list.slice().forEach(function (sb) { dropBuffer(m, sb, sbOf.get(sb)); });
      setState(m, "closed");
    }
    mediaSourceURL = function (o) {
      var m = msOf.get(o);
      if (!m) return null;
      var u = host.blobURL(new ArrayBuffer(0), "");
      host.blobRevoke(u); // (the URL's the MediaSource's, not a Blob's)
      msURLs.set(u, m);
      return u;
    };
    mediaSourceRevoke = function (u) { msURLs.delete(u); };

    class SourceBuffer extends EventTarget {
      constructor(t) { if (t !== token) throw new TypeError("Illegal constructor"); super(); }
      get mode() { return sbState(this).mode; }
      set mode(v) {
        var b = sbState(this);
        v = String(v);
        if (v !== "segments" && v !== "sequence") return;
        if (b.removed) throw invalid("mode", "This SourceBuffer has been removed from the parent media source.");
        if (b.updating) throw invalid("mode", "This SourceBuffer is still processing an 'appendBuffer' or 'remove' operation.");
        if (v === "segments" && b.generates) throw new TypeError("Failed to set the 'mode' property on 'SourceBuffer': The mode value provided (segments) is invalid for a byte stream format that uses generated timestamps.");
        reopen(b.ms);
        if (host.sbParsing(b.id)) throw invalid("mode", "The mode attribute cannot be changed while the SourceBuffer is parsing a media segment.");
        b.mode = v;
        host.sbSequence(b.id, v === "sequence");
      }
      get updating() { return sbState(this).updating; }
      get buffered() {
        var b = sbState(this);
        if (b.removed) throw invalid("buffered", "This SourceBuffer has been removed from the parent media source.");
        // (the same object while what's buffered is the same)
        var flat = host.sbBuffered(b.id), key = flat.join();
        if (!b.ranges || b.rangesKey !== key) { b.ranges = ranges(pairs(flat)); b.rangesKey = key; }
        return b.ranges;
      }
      get timestampOffset() { var b = sbState(this); return b.removed ? b.offset : (b.offset = host.sbOffset(b.id)); }
      set timestampOffset(v) {
        var b = sbState(this);
        v = +v;
        if (!isFinite(v)) throw new TypeError("Failed to set the 'timestampOffset' property on 'SourceBuffer': The provided double value is non-finite.");
        if (b.removed) throw invalid("timestampOffset", "This SourceBuffer has been removed from the parent media source.");
        if (b.updating) throw invalid("timestampOffset", "This SourceBuffer is still processing an 'appendBuffer' or 'remove' operation.");
        reopen(b.ms);
        if (host.sbParsing(b.id)) throw invalid("timestampOffset", "The timestamp offset cannot be changed while the SourceBuffer is parsing a media segment.");
        b.offset = v;
        sbSet(b);
      }
      get appendWindowStart() { return sbState(this).winStart; }
      set appendWindowStart(v) {
        var b = sbState(this);
        v = +v;
        if (!isFinite(v)) throw new TypeError("Failed to set the 'appendWindowStart' property on 'SourceBuffer': The provided double value is non-finite.");
        if (b.removed) throw invalid("appendWindowStart", "This SourceBuffer has been removed from the parent media source.");
        if (b.updating) throw invalid("appendWindowStart", "This SourceBuffer is still processing an 'appendBuffer' or 'remove' operation.");
        if (v < 0 || v >= b.winEnd) throw new TypeError("Failed to set the 'appendWindowStart' property on 'SourceBuffer': The value provided (" + v + ") is outside the range [0, " + b.winEnd + ").");
        b.winStart = v;
        sbSet(b);
      }
      get appendWindowEnd() { return sbState(this).winEnd; }
      set appendWindowEnd(v) {
        var b = sbState(this);
        v = +v;
        if (v !== v) throw new TypeError("Failed to set the 'appendWindowEnd' property on 'SourceBuffer': The value provided is NaN.");
        if (b.removed) throw invalid("appendWindowEnd", "This SourceBuffer has been removed from the parent media source.");
        if (b.updating) throw invalid("appendWindowEnd", "This SourceBuffer is still processing an 'appendBuffer' or 'remove' operation.");
        if (v <= b.winStart) throw new TypeError("Failed to set the 'appendWindowEnd' property on 'SourceBuffer': The value provided (" + v + ") is less than or equal to the minimum value (" + b.winStart + ").");
        b.winEnd = v;
        sbSet(b);
      }
      get audioTracks() { var b = sbState(this); return b.audio || (b.audio = avList(false)); }
      get videoTracks() { var b = sbState(this); return b.video || (b.video = avList(true)); }
      get textTracks() { var b = sbState(this); return b.text || (b.text = textHooks.emptyList ? textHooks.emptyList() : trackList()); }
      appendBuffer(data) {
        var b = sbState(this), sb = this;
        if (arguments.length < 1) throw new TypeError("Failed to execute 'appendBuffer' on 'SourceBuffer': 1 argument required, but only 0 present.");
        var bytes;
        // (a copy: what's appended is what it was now; a detached
        // buffer's is nothing)
        if (data instanceof ArrayBuffer || typeof SharedArrayBuffer !== "undefined" && data instanceof SharedArrayBuffer) {
          try { bytes = new Uint8Array(data.slice(0)); } catch (e) { bytes = new Uint8Array(0); }
        } else if (ArrayBuffer.isView(data)) {
          try { bytes = new Uint8Array(data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength)); } catch (e) { bytes = new Uint8Array(0); }
        } else throw new TypeError("Failed to execute 'appendBuffer' on 'SourceBuffer': The provided value is not of type '(ArrayBuffer or ArrayBufferView)'.");
        if (b.removed) throw invalid("appendBuffer", "This SourceBuffer has been removed from the parent media source.");
        if (b.updating) throw invalid("appendBuffer", "This SourceBuffer is still processing an 'appendBuffer' or 'remove' operation.");
        var m = b.ms;
        if (m.el && st(m.el).error) throw invalid("appendBuffer", "The HTMLMediaElement.error attribute is not null.");
        reopen(m);
        b.updating = true;
        var gen = ++b.gen;
        task(function () {
          if (b.gen !== gen) { simple(sb, "updatestart"); return; }
          simple(sb, "updatestart");
          if (b.gen !== gen) return;
          var r = host.sbAppend(b.id, bytes.buffer);
          if (r < 0) {
            // The append error algorithm.
            host.sbAbort(b.id);
            b.updating = false;
            simple(sb, "error");
            simple(sb, "updateend");
            if (m.state === "open" && !anyUpdating(m)) endOfStream(m, "decode");
            return;
          }
          if (r === 3) {
            b.inited = true;
            // (its tracks: the element's too)
            if (m.el) b.tracks = avTake(m.el, st(m.el), host.sbTracks(b.id), sb, b.id);
            syncActive(m);
          }
          b.offset = host.sbOffset(b.id);
          if (r > 0) msInit(m);
          if (m.el) {
            var es = st(m.el), d = host.msDuration(m.id);
            if (es.ready >= 1 && es.duration !== d) {
              // (what was appended goes past the duration)
              es.duration = d;
              var el = m.el;
              later(el, function () { fire(el, "durationchange"); });
            }
            msReady(m.el, es, true);
          }
          task(function () {
            if (b.gen !== gen) return;
            b.updating = false;
            simple(sb, "update");
            simple(sb, "updateend");
            if (m.el) msReady(m.el, st(m.el)); // (canplay, a task after)
          });
        });
      }
      abort() {
        var b = sbState(this), sb = this;
        if (b.removed) throw invalid("abort", "This SourceBuffer has been removed from the parent media source.");
        if (b.ms.state !== "open") throw invalid("abort", "The parent media source's readyState is not 'open'.");
        if (b.removing) throw invalid("abort", "Aborting asynchronous remove() operation is disallowed.");
        if (b.updating) {
          b.gen++;
          b.updating = false;
          task(function () { simple(sb, "abort"); simple(sb, "updateend"); });
        }
        host.sbAbort(b.id);
        b.winStart = 0;
        b.winEnd = Infinity;
        sbSet(b);
      }
      remove(start, end) {
        var b = sbState(this), sb = this;
        if (arguments.length < 2) throw new TypeError("Failed to execute 'remove' on 'SourceBuffer': 2 arguments required, but only " + arguments.length + " present.");
        start = +start; end = +end;
        if (!isFinite(start)) throw new TypeError("Failed to execute 'remove' on 'SourceBuffer': The provided double value is non-finite.");
        if (b.removed) throw invalid("remove", "This SourceBuffer has been removed from the parent media source.");
        if (b.updating) throw invalid("remove", "This SourceBuffer is still processing an 'appendBuffer' or 'remove' operation.");
        var dur = host.msDuration(b.ms.id);
        if (dur !== dur || start < 0 || start > dur) throw new TypeError("Failed to execute 'remove' on 'SourceBuffer': The start provided (" + start + ") is outside the range (0, " + dur + ").");
        if (end !== end || end <= start) throw new TypeError("Failed to execute 'remove' on 'SourceBuffer': The end value provided (" + end + ") must be greater than the start value provided (" + start + ").");
        reopen(b.ms);
        b.updating = true;
        b.removing = true;
        var gen = ++b.gen;
        task(function () {
          simple(sb, "updatestart");
          if (b.gen !== gen) return;
          host.sbRemove(b.id, start, end);
          if (b.ms.el) msReady(b.ms.el, st(b.ms.el));
          task(function () {
            b.removing = false;
            if (b.gen !== gen) return;
            b.updating = false;
            simple(sb, "update");
            simple(sb, "updateend");
          });
        });
      }
      changeType(type) {
        var b = sbState(this);
        if (arguments.length < 1) throw new TypeError("Failed to execute 'changeType' on 'SourceBuffer': 1 argument required, but only 0 present.");
        type = String(type);
        if (type === "") throw new TypeError("Failed to execute 'changeType' on 'SourceBuffer': The type provided is empty.");
        if (b.removed) throw invalid("changeType", "This SourceBuffer has been removed from the parent media source.");
        if (b.updating) throw invalid("changeType", "This SourceBuffer is still processing an 'appendBuffer' or 'remove' operation.");
        if (!host.msSupports(type)) throw new DOMException("Failed to execute 'changeType' on 'SourceBuffer': The type provided ('" + type + "') is not supported.", "NotSupportedError");
        reopen(b.ms);
        host.sbChangeType(b.id, type);
      }
    }
    handlers(SourceBuffer.prototype, ["updatestart", "update", "updateend", "error", "abort"]);
    function sbSet(b) { host.sbSet(b.id, b.offset, b.winStart, b.winEnd); }
    [MediaSource, SourceBuffer, SourceBufferList].forEach(function (c) {
      Object.defineProperty(c.prototype, Symbol.toStringTag, { value: c.name, configurable: true });
      // (WebIDL's attributes and operations are enumerable)
      Object.getOwnPropertyNames(c.prototype).forEach(function (n) {
        if (n === "constructor") return;
        var d = Object.getOwnPropertyDescriptor(c.prototype, n);
        if (d.configurable && !d.enumerable) { d.enumerable = true; Object.defineProperty(c.prototype, n, d); }
      });
      def(g, c.name, c);
    });

    var VP = V.prototype;
    Object.defineProperty(VP, "videoWidth", { get: function () { return st(this).vw || 0; }, configurable: true, enumerable: true });
    Object.defineProperty(VP, "videoHeight", { get: function () { return st(this).vh || 0; }, configurable: true, enumerable: true });
    Object.defineProperty(VP, "playsInline", {
      configurable: true, enumerable: true,
      get: function () { return this.hasAttribute("playsinline"); },
      set: function (v) { if (v) this.setAttribute("playsinline", ""); else this.removeAttribute("playsinline"); },
    });
    def(VP, "getVideoPlaybackQuality", function getVideoPlaybackQuality() {
      st(this);
      var q = Object.create(VideoPlaybackQuality.prototype);
      qualities.set(q, { creationTime: performance.now(), totalVideoFrames: 0, droppedVideoFrames: 0, corruptedVideoFrames: 0 });
      return q;
    });
    var qualities = new WeakMap();
    function VideoPlaybackQuality() { throw new TypeError("Illegal constructor"); }
    ["creationTime", "totalVideoFrames", "droppedVideoFrames", "corruptedVideoFrames"].forEach(function (k) {
      Object.defineProperty(VideoPlaybackQuality.prototype, k, { get: Object.getOwnPropertyDescriptor({ get [k]() {
        var q = qualities.get(this);
        if (!q) throw new TypeError("Illegal invocation");
        return q[k];
      } }, k).get, enumerable: true, configurable: true });
    });
    def(g, "VideoPlaybackQuality", VideoPlaybackQuality);
    var frameCallbacks = 0;
    def(VP, "requestVideoFrameCallback", function requestVideoFrameCallback() { return ++frameCallbacks; }); // no frames come
    def(VP, "cancelVideoFrameCallback", function cancelVideoFrameCallback() {});
  })();

  // ------------------------------------------------------- Font Loading --
  // A FontFace stands for a face in the engine (host.font…, by number),
  // which fetches those the page's text takes, and says when one's state
  // changes. document.fonts is the sheets' faces, then those added.
  if (host.fontNew) (function () {
    var ffOf = new WeakMap(), byId = new Map(), added = new Set(), states = ["unloaded", "loading", "loaded", "error"];
    var made = {}; // (the constructors' key for the prelude's own)
    var attrs = { family: "font-family", style: "font-style", weight: "font-weight", width: "font-stretch", stretch: "font-stretch",
      unicodeRange: "unicode-range", variant: "font-variant", featureSettings: "font-feature-settings", display: "font-display",
      ascentOverride: "ascent-override", descentOverride: "descent-override", lineGapOverride: "line-gap-override",
      sizeAdjust: "size-adjust", variationSettings: "font-variation-settings" };
    function st(f) { var s = ffOf.get(f); if (!s) throw new TypeError("Illegal invocation"); return s; }
    function init(f, id, rule) {
      var s = { id: id, rule: rule, status: states[host.fontState(id)] };
      s.loaded = new Promise(function (res, rej) { s.res = res; s.rej = rej; });
      s.loaded.catch(function () {}); // (a font not loading isn't an unhandled rejection)
      ffOf.set(f, s);
      byId.set(id, f);
      if (s.status === "loaded") s.res(f);
      return s;
    }
    function fail(s, why) { s.status = "error"; s.rej(why || exception("A network error occurred.", "NetworkError")); }
    class FontFace {
      constructor(family, source, descriptors) {
        if (family === made) { init(this, source, true); return; }
        if (arguments.length < 2) throw new TypeError("Failed to construct 'FontFace': 2 arguments required, but only " + arguments.length + " present.");
        var data = null;
        if (source instanceof ArrayBuffer) data = source.slice(0);
        else if (ArrayBuffer.isView(source)) data = source.buffer.slice(source.byteOffset, source.byteOffset + source.byteLength);
        else source = String(source);
        if (descriptors !== undefined && descriptors !== null && typeof descriptors !== "object" && typeof descriptors !== "function")
          throw new TypeError("Failed to construct 'FontFace': The provided value is not of type 'FontFaceDescriptors'.");
        var r = host.fontNew(String(family), source, data), s = init(this, r[0], false), bad = null;
        for (var k in attrs) {
          if (k === "family" || !descriptors) continue;
          var v = descriptors[k];
          if (k === "stretch" && descriptors.width !== undefined) continue;
          if (v !== undefined && !host.fontDescribe(s.id, attrs[k], v = String(v)) && !bad)
            bad = exception("Failed to set '" + v + "' as a property value.", "SyntaxError");
        }
        if (!r[1] && !bad) bad = exception(data ? "Invalid font data in ArrayBuffer." : "The source provided ('" + source + "') could not be parsed as a value list.", "SyntaxError");
        if (bad) { host.fontFail(s.id); fail(s, bad); }
      }
      get status() { sync(); return st(this).status; }
      get loaded() { return st(this).loaded; }
      load() {
        var s;
        try { s = st(this); } catch (e) { return Promise.reject(e); }
        sync();
        if (s.status === "unloaded") { host.fontLoad(s.id); sync(); }
        return s.loaded;
      }
    }
    Object.keys(attrs).forEach(function (k) {
      Object.defineProperty(FontFace.prototype, k, { enumerable: true, configurable: true,
        get: function () { return host.fontDesc(st(this).id, attrs[k]); },
        set: function (v) {
          var s = st(this);
          if (!host.fontDescribe(s.id, attrs[k], v = String(v)))
            throw new DOMException("Failed to set the '" + k + "' property on 'FontFace': Failed to set '" + v + "' as a property value.", "SyntaxError");
        } });
    });
    ["status", "loaded", "load"].forEach(function (k) { Object.defineProperty(FontFace.prototype, k, { enumerable: true }); });
    def(g, "FontFace", FontFace);

    class FontFaceSetLoadEvent extends Event {
      constructor(type, init) {
        if (arguments.length < 1) throw new TypeError("Failed to construct 'FontFaceSetLoadEvent': 1 argument required, but only 0 present.");
        super(type, init);
        ffOf.set(this, Object.freeze(init && init.fontfaces !== undefined ? Array.from(init.fontfaces) : []));
      }
      get fontfaces() { return st(this); }
    }
    Object.defineProperty(FontFaceSetLoadEvent.prototype, "fontfaces", { enumerable: true });
    def(g, "FontFaceSetLoadEvent", FontFaceSetLoadEvent);

    // The faces of the page's rules, as FontFaces.
    function ofId(id) {
      var f = byId.get(id);
      if (!f) { f = new FontFace(made, id); ffOf.get(f).status = "unloaded"; } // (sync sees to what it's come to)
      return f;
    }
    function rules() { var l = host.fontRules(); sync(); return l.map(ofId); }
    function list() { var l = rules(); added.forEach(function (f) { l.push(f); }); return l; }

    // loading: a face of the set has been, and what comes after (loadingdone,
    // ready) hasn't. done and failed: those that have come since.
    var fonts, loading = false, told = false, done = [], failed = [], ready, isReady = true, readyRes, waiting = false;
    function newReady() { if (isReady) { isReady = false; ready = new Promise(function (r) { readyRes = r; }); } }
    function task(f, ms) { g.setTimeout(f, ms || 0); }
    function start() {
      if (loading) return;
      loading = true;
      told = false;
      newReady();
      task(tell);
      settle();
    }
    function tell() { if (loading && !told) { told = true; fonts.dispatchEvent(new FontFaceSetLoadEvent("loading")); } }
    function sync() {
      host.fontNews().forEach(function (id) {
        var f = ofId(id), s = ffOf.get(f), now = states[host.fontState(id)], mine = s.rule || added.has(f);
        if (now === s.status && now !== "loading") return;
        if (mine) start();
        if (now === "loading") { s.status = now; return; }
        if (now === "loaded") { s.status = now; s.res(f); if (mine) done.push(f); }
        if (now === "error") { fail(s); if (mine) failed.push(f); }
      });
    }
    // settle ends loading once the page is laid out with nothing more to
    // come: told of by news, unless the page itself is still coming.
    function settle(ms) {
      if (waiting) return;
      waiting = true;
      task(function () {
        waiting = false;
        var n = host.fontsSettled();
        sync();
        if (n < 0) return settle(20);
        if (n === 0 || isReady && !loading) return;
        tell();
        var ok = done, bad = failed, was = loading;
        done = []; failed = []; loading = false; isReady = true;
        if (was) fonts.dispatchEvent(new FontFaceSetLoadEvent("loadingdone", { fontfaces: ok }));
        if (bad.length) fonts.dispatchEvent(new FontFaceSetLoadEvent("loadingerror", { fontfaces: bad }));
        readyRes(fonts);
      }, ms);
    }
    host.fontNews(function () { sync(); if (loading || !isReady) settle(); });

    function find(what, font, text) {
      var ids = host.fontFind(String(font), text === undefined ? " " : String(text));
      if (!ids) throw new DOMException(what + "Could not resolve '" + font + "' as a font.", "SyntaxError");
      return ids.map(ofId);
    }
    function needFace(f, m) {
      if (!(f instanceof FontFace)) throw new TypeError("Failed to execute '" + m + "' on 'FontFaceSet': parameter 1 is not of type 'FontFace'.");
    }
    class FontFaceSet extends EventTarget {
      constructor(t) { if (t !== made) throw new TypeError("Failed to construct 'FontFaceSet': Illegal constructor"); super(); }
      get status() { sync(); return loading ? "loading" : "loaded"; }
      get ready() { if (isReady) host.fontsSettled(); sync(); return ready; } // (laid out first: what changed may take more faces)
      get size() { return host.fontRules().length + added.size; }
      add(f) {
        needFace(f, "add");
        var s = ffOf.get(f);
        if (s.rule) {
          if (rules().indexOf(f) < 0) throw new DOMException("Failed to execute 'add' on 'FontFaceSet': Cannot add a CSS-connected FontFace.", "InvalidModificationError");
          return this;
        }
        if (added.has(f)) return this;
        sync();
        added.add(f);
        host.fontPut(s.id, true);
        if (s.status === "loading") start();
        return this;
      }
      delete(f) {
        needFace(f, "delete");
        if (!added.delete(f)) return false;
        host.fontPut(ffOf.get(f).id, false);
        return true;
      }
      clear() { var self = this; Array.from(added).forEach(function (f) { self.delete(f); }); }
      has(f) { needFace(f, "has"); return added.has(f) || rules().indexOf(f) >= 0; }
      check(font, text) {
        if (arguments.length < 1) throw new TypeError("Failed to execute 'check' on 'FontFaceSet': 1 argument required, but only 0 present.");
        sync();
        return find("Failed to execute 'check' on 'FontFaceSet': ", font, text).every(function (f) { return ffOf.get(f).status === "loaded"; });
      }
      load(font, text) {
        if (arguments.length < 1) return Promise.reject(new TypeError("Failed to execute 'load' on 'FontFaceSet': 1 argument required, but only 0 present."));
        try { return Promise.all(find("", font, text).map(function (f) { return f.load(); })); } catch (e) { return Promise.reject(e); }
      }
      forEach(cb, self) { var s = this; list().forEach(function (f) { cb.call(self, f, f, s); }); }
      entries() { return new Set(list()).entries(); }
      keys() { return new Set(list()).values(); }
      values() { return new Set(list()).values(); }
    }
    var FP = FontFaceSet.prototype;
    Object.defineProperty(FP, Symbol.iterator, { value: FP.values, writable: true, configurable: true });
    ["status", "ready", "size", "add", "delete", "clear", "has", "check", "load", "forEach", "entries", "keys", "values"].forEach(function (k) { Object.defineProperty(FP, k, { enumerable: true }); });
    ["loading", "loadingdone", "loadingerror"].forEach(function (t) {
      var on = new WeakMap();
      Object.defineProperty(FP, "on" + t, { enumerable: true, configurable: true,
        get: function () { return on.get(this) || null; },
        set: function (f) {
          if (on.get(this)) this.removeEventListener(t, on.get(this));
          f = typeof f === "function" ? f : null;
          on.set(this, f);
          if (f) this.addEventListener(t, f);
        } });
    });
    [[FontFace, "FontFace"], [FontFaceSet, "FontFaceSet"], [FontFaceSetLoadEvent, "FontFaceSetLoadEvent"]].forEach(function (c) {
      Object.defineProperty(c[0].prototype, Symbol.toStringTag, { value: c[1], configurable: true });
    });
    def(g, "FontFaceSet", FontFaceSet);
    fonts = new FontFaceSet(made);
    newReady();
    // (Till a script asks, nothing waits to be ready.)
    var asked = false;
    Object.defineProperty(g.Document && g.document instanceof g.Document ? g.Document.prototype : g.document, "fonts", Object.getOwnPropertyDescriptor({ get fonts() {
      if (g.Document && !(this instanceof g.Document)) throw new TypeError("Illegal invocation");
      if (!asked) { asked = true; settle(); }
      return fonts;
    } }, "fonts"));
  })();
  // (The old engine's: what scripts ask for is ready at once, and a
  // FontFace a script makes isn't used for drawing.)
  if (!host.fontNew) (function () {
    function FontFace(family, source, descriptors) {
      if (!(this instanceof FontFace)) throw new TypeError("Failed to construct 'FontFace': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      var d = descriptors || {}, self = this;
      this.family = String(family);
      ["style", "weight", "stretch", "unicodeRange", "featureSettings", "variationSettings", "display", "ascentOverride",
        "descentOverride", "lineGapOverride"].forEach(function (k) {
        self[k] = d[k] !== undefined ? String(d[k]) : { unicodeRange: "U+0-10FFFF", display: "auto" }[k] || "normal";
      });
      this.status = "unloaded";
      var res;
      this.loaded = new Promise(function (r) { res = r; });
      this[$$resolve] = function () { self.status = "loaded"; res(self); return self.loaded; };
      if (typeof source !== "string") this[$$resolve](); // binary data: loaded at once
    }
    def(FontFace.prototype, "load", function load() { return this.status === "loaded" ? this.loaded : this[$$resolve](); });
    def(g, "FontFace", FontFace);

    var faces = new Set();
    var fonts = new EventTarget();
    def(fonts, "status", "loaded");
    def(fonts, "ready", Promise.resolve(fonts));
    Object.defineProperty(fonts, "size", { get: function () { return faces.size; } });
    def(fonts, "add", function add(f) { faces.add(f); return fonts; });
    def(fonts, "delete", function (f) { return faces.delete(f); });
    def(fonts, "has", function has(f) { return faces.has(f); });
    def(fonts, "clear", function clear() { faces.clear(); });
    def(fonts, "forEach", function forEach(cb, self) { faces.forEach(function (f) { cb.call(self, f, f, fonts); }); });
    def(fonts, "values", function values() { return faces.values(); });
    def(fonts, "keys", function keys() { return faces.values(); });
    def(fonts, "entries", function entries() { return faces.entries(); });
    fonts[Symbol.iterator] = function () { return faces.values(); };
    function matching(font) {
      var fam = String(font).replace(/^.*?\d[\w.%]*(\/[\w.%]+)?\s+/, "").split(",").map(function (x) { return x.trim().replace(/^["']|["']$/g, ""); });
      var out = [];
      faces.forEach(function (f) { if (fam.indexOf(f.family) >= 0) out.push(f); });
      return out;
    }
    def(fonts, "load", function load(font) {
      if (arguments.length < 1) return Promise.reject(new TypeError("Failed to execute 'load' on 'FontFaceSet': 1 argument required, but only 0 present."));
      return Promise.all(matching(font).map(function (f) { return f.load(); }));
    });
    def(fonts, "check", function check() { return true; });
    fonts.onloading = fonts.onloadingdone = fonts.onloadingerror = null;
    Object.defineProperty(g.document, "fonts", { value: fonts, configurable: true, enumerable: true });
  })();

  // Layout hooks: what wants to know the page was laid out (for the
  // screen): ResizeObservers, and paint timing. host.onLayout takes one.
  // It's called again (depth: how deep the last told of were) till the
  // ResizeObservers have no more to tell: what checkResizes gives.
  var layoutHooks = new Set(), checkSizes = null;
  function runLayoutHooks(depth) {
    if (!depth) layoutHooks.forEach(function (f) { if (f !== checkSizes) f(); });
    return checkSizes && layoutHooks.has(checkSizes) ? checkSizes(depth) : -1;
  }
  function layoutHook(f, on, due) {
    if (on) layoutHooks.add(f); else layoutHooks.delete(f);
    if (host.onLayout) host.onLayout(layoutHooks.size ? runLayoutHooks : null, due);
  }

  // ------------------------------------------------------ User Timing --
  // performance.mark and measure keep their entries (Next.js times its
  // hydration so, and reads them back); getEntries* and clear* see them.
  (function (perf) {
    var entries = [];
    function PerformanceEntry() { throw new TypeError("Illegal constructor"); }
    // (which navigation of the page they're of: it has one)
    var navId = 100 + Math.floor(Math.random() * 9900);
    PerformanceEntry.prototype.toJSON = function toJSON() {
      return { name: this.name, entryType: this.entryType, startTime: this.startTime, duration: this.duration, navigationId: this.navigationId };
    };
    function entry(proto, name, type, start, dur, detail) {
      var o = Object.create(proto);
      o[$$slot] = { name: String(name), entryType: type, startTime: start, duration: dur, detail: detail === undefined ? null : detail };
      return o;
    }
    function PerformanceMark(name, opts) {
      if (!(this instanceof PerformanceMark)) throw new TypeError("Failed to construct 'PerformanceMark': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (opts !== undefined && opts !== null && typeof opts !== "object" && typeof opts !== "function") throw new TypeError("Failed to construct 'PerformanceMark': The provided value is not of type 'PerformanceMarkOptions'.");
      if (legacy && !host.inWorker && Object.prototype.hasOwnProperty.call(legacy, String(name))) throw new DOMException("Failed to construct 'PerformanceMark': '" + name + "' is part of the PerformanceTiming interface, and cannot be used as a mark name.", "SyntaxError");
      var start = opts && opts.startTime !== undefined ? Number(opts.startTime) : perf.now();
      if (!isFinite(start)) throw new TypeError("Failed to construct 'PerformanceMark': Failed to read the 'startTime' property from 'PerformanceMarkOptions': The provided double value is non-finite.");
      if (start < 0) throw new TypeError("Failed to construct 'PerformanceMark': '" + start + "' cannot have a negative start time.");
      return entry(PerformanceMark.prototype, name, "mark", start, 0, copied(opts && opts.detail));
    }
    // (an entry's detail is its own copy)
    function copied(d) { return d === undefined || d === null ? null : typeof d === "object" || typeof d === "symbol" || typeof d === "function" ? g.structuredClone(d) : d; }
    PerformanceMark.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: PerformanceMark, writable: true, configurable: true } });
    function PerformanceMeasure() { throw new TypeError("Illegal constructor"); }
    PerformanceMeasure.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: PerformanceMeasure, writable: true, configurable: true } });
    slots(PerformanceEntry, ["name", "entryType", "startTime", "duration"]);
    Object.defineProperty(PerformanceEntry.prototype, "navigationId", { enumerable: true, configurable: true,
      get: { "get navigationId": function () { if (!(this instanceof PerformanceEntry) || !this[$$slot]) throw new TypeError("Illegal invocation"); return host.inWorker ? 0 : navId; } }["get navigationId"] });
    slots(PerformanceMark, ["detail"]);
    slots(PerformanceMeasure, ["detail"]);
    def(g, "PerformanceEntry", PerformanceEntry);
    def(g, "PerformanceMark", PerformanceMark);
    def(g, "PerformanceMeasure", PerformanceMeasure);

    // A time a measure is given: a mark's name (its latest) or a number.
    function timeOf(v, what) {
      if (typeof v === "number") {
        if (v < 0) throw new TypeError("Failed to execute 'measure' on 'Performance': '" + what + "' cannot be negative.");
        return v;
      }
      var name = String(v);
      for (var i = entries.length - 1; i >= 0; i--) {
        if (entries[i].entryType === "mark" && entries[i].name === name) return entries[i].startTime;
      }
      if (Object.prototype.hasOwnProperty.call(legacy, name)) {
        if (host.inWorker) throw new TypeError("Failed to execute 'measure' on 'Performance': When converting '" + name + "' to a timestamp, the global object has to be the window object.");
        if (name === "navigationStart") return 0;
        var at = perf.timing[name];
        if (!at) throw new DOMException("Failed to execute 'measure' on 'Performance': '" + name + "' is empty: either the event hasn't happened yet, or it would provide cross-origin timing information.", "InvalidAccessError");
        return at - perf.timing.navigationStart;
      }
      throw new DOMException("Failed to execute 'measure' on 'Performance': The mark '" + name + "' does not exist.", "SyntaxError");
    }
    def(perf, "mark", function mark(name, opts) {
      if (arguments.length < 1) throw new TypeError("Failed to execute 'mark' on 'Performance': 1 argument required, but only 0 present.");
      var m = new PerformanceMark(name, opts);
      add(m);
      return m;
    });
    def(perf, "measure", function measure(name, start, end) {
      if (arguments.length < 1) throw new TypeError("Failed to execute 'measure' on 'Performance': 1 argument required, but only 0 present.");
      var s = 0, e = perf.now(), detail = null;
      var o = start !== null && typeof start === "object" && ["start", "end", "duration", "detail"].some(function (k) { return start[k] !== undefined; }) ? start : null;
      if (o) {
        if (end !== undefined) throw new TypeError("Failed to execute 'measure' on 'Performance': If a non-empty PerformanceMeasureOptions object was passed, |end_mark| must not be passed.");
        if (o.start !== undefined && o.duration !== undefined && o.end !== undefined) throw new TypeError("Failed to execute 'measure' on 'Performance': If a non-empty PerformanceMeasureOptions object was passed, it must not have all of its 'start', 'duration', and 'end' properties defined");
        if (o.start === undefined && o.end === undefined) throw new TypeError("Failed to execute 'measure' on 'Performance': If a non-empty PerformanceMeasureOptions object was passed, at least one of its 'start' or 'end' properties must be present.");
        detail = copied(o.detail);
        if (o.end !== undefined) e = timeOf(o.end, "end");
        else if (o.start !== undefined && o.duration !== undefined) e = timeOf(o.start, "start") + Number(o.duration);
        if (o.start !== undefined) s = timeOf(o.start, "start");
        else if (o.duration !== undefined && o.end !== undefined) s = e - Number(o.duration);
      } else {
        if (end !== undefined) e = timeOf(String(end), "end");
        if (start !== undefined && start !== null && typeof start !== "object") s = timeOf(String(start), "start");
      }
      var m = entry(PerformanceMeasure.prototype, name, "measure", s, e - s, detail);
      add(m);
      return m;
    });
    function clear(type) {
      return function (name) {
        entries = entries.filter(function (x) { return x.entryType !== type || (name !== undefined && x.name !== String(name)); });
      };
    }
    def(perf, "clearMarks", clear("mark"));
    def(perf, "clearMeasures", clear("measure"));
    // Resource Timing: the engine's fetches, taken as they're asked for
    // (or, watched by an observer or with the buffer full, as they come).
    var resMax = 250, resCount = 0, resDropped = 0, resOver = [], resFull = false;
    function room(e) {
      if (resCount >= resMax) return false;
      entries.push(e);
      resCount++;
      return true;
    }
    function pump() {
      if (!host.resources) return;
      host.resources().forEach(function (f) {
        var e = resourceEntry(f);
        if (resFull || !room(e)) {
          resOver.push(e);
          if (!resFull) { resFull = true; host.task(bufferFull); }
        }
        tell(e);
      });
      watchResources();
    }
    function bufferFull() {
      while (resOver.length) {
        var before = resOver.length;
        if (resCount >= resMax) perf.dispatchEvent(new Event("resourcetimingbufferfull"));
        while (resOver.length && room(resOver[0])) resOver.shift();
        if (resOver.length >= before) { resDropped += resOver.length; resOver = []; }
      }
      resFull = false;
      watchResources();
    }
    if (host.resources) host.handlerProps(perf, "resourcetimingbufferfull");
    var watching = -1;
    function watchResources() {
      var n = Math.max(0, resMax - resCount);
      observers.forEach(function (o) { if (o[$$slot].types.has("resource")) n = 0; });
      if (host.resourceWatch && n !== watching) { watching = n; host.resourceWatch(n, pump); }
    }
    def(perf, "clearResourceTimings", function clearResourceTimings() {
      pump();
      entries = entries.filter(function (x) { return x.entryType !== "resource"; });
      resCount = 0;
      watchResources();
    });
    def(perf, "setResourceTimingBufferSize", function setResourceTimingBufferSize(n) {
      if (!arguments.length) throw new TypeError("Failed to execute 'setResourceTimingBufferSize' on 'Performance': 1 argument required, but only 0 present.");
      pump();
      resMax = n >>> 0;
      watchResources();
    });
    function sorted(list) { return list.slice().sort(function (a, b) { return a.startTime - b.startTime; }); }
    def(perf, "getEntries", function getEntries() { pump(); return sorted(entries); });
    def(perf, "getEntriesByType", function getEntriesByType(type) {
      pump();
      return sorted(entries.filter(function (x) { return x.entryType === String(type); }));
    });
    def(perf, "getEntriesByName", function getEntriesByName(name, type) {
      pump();
      return sorted(entries.filter(function (x) { return x.name === String(name) && (type === undefined || x.entryType === String(type)); }));
    });

    // PerformanceObserver: the entries of the types it observes, as
    // they're added, in a task; with buffered, those there already.
    var observers = new Set();
    // (a worker's timeline has no navigation, paints or LCP)
    var supported = Object.freeze(g.document && !host.inWorker ? host.resources ? ["event", "first-input", "largest-contentful-paint", "layout-shift", "long-animation-frame", "longtask", "mark", "measure", "navigation", "paint", "resource", "visibility-state"]
      : ["largest-contentful-paint", "mark", "measure", "navigation", "paint"] : host.resources ? ["mark", "measure", "resource"] : ["mark", "measure"]);
    function add(e) {
      if (e.entryType !== "largest-contentful-paint") entries.push(e); // (only observers see those)
      tell(e);
    }
    function tell(e) {
      observers.forEach(function (o) { var s = o[$$slot]; if (s.types.has(e.entryType) && (e.entryType !== "event" || e.duration >= s.least)) { s.buf.push(e); deliver(o); } });
    }
    if (host.resources) watchResources();
    // What only observers are told of, kept for those with buffered.
    var watched = { event: [], "first-input": [], longtask: [], "long-animation-frame": [], "layout-shift": [] };
    function watch(e, most) {
      if (watched[e.entryType].length < most) {
        watched[e.entryType].push(e);
        // (these are in the timeline too)
        if (e.entryType === "first-input" || e.entryType === "long-animation-frame") entries.push(e);
      }
      tell(e);
    }
    function deliver(o) {
      var s = o[$$slot];
      if (s.due) return;
      s.due = true;
      g.setTimeout(function () {
        s.due = false;
        if (!s.buf.length || !observers.has(o)) return;
        var list = Object.create(PerformanceObserverEntryList.prototype);
        list[$$slot] = s.buf;
        s.buf = [];
        // (how many there was no room for: said once an observe())
        var opts = {};
        if (s.fresh) opts.droppedEntriesCount = s.types.has("resource") ? resDropped : 0;
        s.fresh = false;
        try { s.cb.call(o, list, o, opts); } catch (err) { g.reportError(err); }
      }, 0);
    }
    function PerformanceObserverEntryList() { throw new TypeError("Illegal constructor"); }
    function listOf(x) { var l = x && x[$$slot]; if (!Array.isArray(l)) throw new TypeError("Illegal invocation"); return l; }
    def(PerformanceObserverEntryList.prototype, "getEntries", function getEntries() { return sorted(listOf(this)); });
    def(PerformanceObserverEntryList.prototype, "getEntriesByType", function getEntriesByType(type) {
      return sorted(listOf(this).filter(function (x) { return x.entryType === String(type); }));
    });
    def(PerformanceObserverEntryList.prototype, "getEntriesByName", function getEntriesByName(name, type) {
      return sorted(listOf(this).filter(function (x) { return x.name === String(name) && (type === undefined || x.entryType === String(type)); }));
    });
    def(g, "PerformanceObserverEntryList", PerformanceObserverEntryList);
    function PerformanceObserver(cb) {
      if (!(this instanceof PerformanceObserver)) throw new TypeError("Failed to construct 'PerformanceObserver': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (typeof cb !== "function") throw new TypeError("Failed to construct 'PerformanceObserver': parameter 1 is not of type 'Function'.");
      this[$$slot] = { cb: cb, types: new Set(), buf: [], mode: "", due: false, fresh: true, least: 104 };
    }
    function obsOf(x) { var s = x && x[$$slot]; if (!s || !s.types) throw new TypeError("Illegal invocation"); return s; }
    def(PerformanceObserver.prototype, "observe", function observe(opts) {
      var s = obsOf(this);
      opts = opts || {};
      var many = opts.entryTypes !== undefined, one = opts.type !== undefined;
      var fail = "Failed to execute 'observe' on 'PerformanceObserver': ";
      if (!many && !one) throw new TypeError(fail + "An observe() call must include either entryTypes or type arguments.");
      if (many && one) throw new TypeError(fail + "An observe() call must not include both entryTypes and type arguments.");
      if (many && opts.buffered !== undefined) g.console.warn("PerformanceObserver.observe(): buffered is ignored with entryTypes.");
      if (s.mode === "multiple" && one) throw new DOMException(fail + "This observer has already been registered with entryTypes.", "InvalidModificationError");
      if (s.mode === "single" && many) throw new DOMException(fail + "This observer has already been registered with type.", "InvalidModificationError");
      if (many) {
        var list = opts.entryTypes;
        if (list === null || typeof list !== "object" && typeof list !== "function" || typeof list[Symbol.iterator] !== "function") throw new TypeError(fail + "Failed to read the 'entryTypes' property from 'PerformanceObserverInit': The provided value cannot be converted to a sequence.");
        var types = Array.from(list, String).filter(function (t) { return supported.indexOf(t) >= 0; });
        if (!types.length) { g.console.warn("The entry types given to PerformanceObserver.observe() are all unsupported: ignored."); return; }
        s.mode = "multiple";
        s.types = new Set(types);
      } else {
        var type = String(opts.type);
        if (supported.indexOf(type) < 0) { g.console.warn("The entry type '" + type + "' isn't supported: ignored."); return; }
        s.mode = "single";
        s.types.add(type);
        if (type === "event") s.least = Math.max(16, opts.durationThreshold === undefined ? 104 : Number(opts.durationThreshold) || 0);
        if (opts.buffered) {
          if (type === "resource") pump();
          var had = type === "largest-contentful-paint" ? lcpEntries : watched[type] ? watched[type].filter(function (x) { return type !== "event" || x.duration >= s.least; }) : entries.filter(function (x) { return x.entryType === type; });
          if (had.length) { s.buf = s.buf.concat(had); deliver(this); }
        }
      }
      if (s.types.has("resource")) pump(); // (what's here already isn't new)
      observers.add(this);
      s.fresh = true;
      watchResources();
    });
    def(PerformanceObserver.prototype, "disconnect", function disconnect() {
      var s = obsOf(this);
      observers.delete(this);
      s.buf = []; s.types = new Set(); s.mode = "";
      watchResources();
    });
    def(PerformanceObserver.prototype, "takeRecords", function takeRecords() {
      if (obsOf(this).types.has("resource")) pump();
      var s = obsOf(this), b = s.buf;
      s.buf = [];
      return b;
    });
    Object.defineProperty(PerformanceObserver, "supportedEntryTypes", { get: function supportedEntryTypes() { return supported; }, configurable: true, enumerable: true });
    def(g, "PerformanceObserver", PerformanceObserver);

    // Paint Timing and Largest Contentful Paint, as the engine tells of them.
    function PerformancePaintTiming() { throw new TypeError("Illegal constructor"); }
    PerformancePaintTiming.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: PerformancePaintTiming, writable: true, configurable: true } });
    slots(PerformancePaintTiming, ["paintTime", "presentationTime"]);
    PerformancePaintTiming.prototype.toJSON = function toJSON() {
      return { name: this.name, entryType: this.entryType, startTime: this.startTime, duration: this.duration, paintTime: this.paintTime, presentationTime: this.presentationTime };
    };
    def(g, "PerformancePaintTiming", PerformancePaintTiming);
    function LargestContentfulPaint() { throw new TypeError("Illegal constructor"); }
    LargestContentfulPaint.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: LargestContentfulPaint, writable: true, configurable: true } });
    slots(LargestContentfulPaint, ["paintTime", "presentationTime", "renderTime", "loadTime", "size", "id", "url"]);
    // (an element that's gone, or in a shadow tree, isn't told of)
    Object.defineProperty(LargestContentfulPaint.prototype, "element", { get: {get element() {
      if (!this || !this[$$slot]) throw new TypeError("Illegal invocation");
      var n = this[$$slot].element;
      return n && n.isConnected && n.getRootNode() === g.document && !g.closed ? n : null;
    }}.__lookupGetter__("element"), configurable: true, enumerable: true });
    LargestContentfulPaint.prototype.toJSON = function toJSON() {
      return { name: this.name, entryType: this.entryType, startTime: this.startTime, duration: this.duration, paintTime: this.paintTime, presentationTime: this.presentationTime,
        renderTime: this.renderTime, loadTime: this.loadTime, size: this.size, id: this.id, url: this.url };
    };
    def(g, "LargestContentfulPaint", LargestContentfulPaint);
    var lcpEntries = [];
    if (host.paints) host.paints(function (type, t, size, url, loaded, el) {
      // (it's seen just after it's painted)
      var shown = Math.round(t * 10 + 1) / 10;
      if (type !== "largest-contentful-paint") {
        var p = entry(PerformancePaintTiming.prototype, type, "paint", shown, 0);
        p[$$slot].paintTime = t; p[$$slot].presentationTime = shown;
        add(p);
        return;
      }
      var e = Object.create(LargestContentfulPaint.prototype);
      e[$$slot] = { name: "", entryType: type, startTime: shown, duration: 0, paintTime: t, presentationTime: shown, renderTime: shown, loadTime: loaded,
        size: size, id: el.id || "", url: url, element: el, detail: null };
      if (lcpEntries.length < 150) lcpEntries.push(e);
      add(e);
    });
    // Navigation Timing: the document's own entry, and the legacy
    // performance.timing and performance.navigation, all read live from
    // when its fetch and loading happened (0 for what hasn't yet).
    function sub(C, P, name) {
      C.prototype = Object.create(P.prototype, { constructor: { value: C, writable: true, configurable: true } });
      Object.setPrototypeOf(C, P);
      def(g, name, C);
    }
    function PerformanceResourceTiming() { throw new TypeError("Illegal constructor"); }
    function PerformanceNavigationTiming() { throw new TypeError("Illegal constructor"); }
    sub(PerformanceResourceTiming, PerformanceEntry, "PerformanceResourceTiming");
    sub(PerformanceNavigationTiming, PerformanceResourceTiming, "PerformanceNavigationTiming");
    var resFields = ["initiatorType", "deliveryType", "nextHopProtocol", "renderBlockingStatus", "contentType", "contentEncoding",
      "workerStart", "workerRouterEvaluationStart", "workerCacheLookupStart", "workerMatchedRouterSource", "workerFinalRouterSource",
      "workerMatchedSourceType", "workerFinalSourceType", "redirectStart",
      "redirectEnd", "fetchStart", "domainLookupStart", "domainLookupEnd", "connectStart", "secureConnectionStart", "connectEnd",
      "requestStart", "responseStart", "firstInterimResponseStart", "finalResponseHeadersStart", "responseEnd", "transferSize", "encodedBodySize", "decodedBodySize", "responseStatus", "serverTiming"];
    var navFields = ["unloadEventStart", "unloadEventEnd", "domInteractive", "domContentLoadedEventStart", "domContentLoadedEventEnd",
      "domComplete", "loadEventStart", "loadEventEnd", "type", "redirectCount", "activationStart", "criticalCHRestart", "notRestoredReasons", "confidence"];
    slots(PerformanceResourceTiming, resFields);
    slots(PerformanceNavigationTiming, navFields);
    PerformanceResourceTiming.prototype.toJSON = function toJSON() {
      var o = PerformanceEntry.prototype.toJSON.call(this), self = this;
      resFields.forEach(function (k) { o[k] = self[k]; });
      return o;
    };
    PerformanceNavigationTiming.prototype.toJSON = function toJSON() {
      var o = PerformanceResourceTiming.prototype.toJSON.call(this), self = this;
      navFields.forEach(function (k) { o[k] = self[k]; });
      return o;
    };
    // PerformanceServerTiming: a Server-Timing header's metrics.
    function PerformanceServerTiming() { throw new TypeError("Illegal constructor"); }
    slots(PerformanceServerTiming, ["name", "duration", "description"]);
    PerformanceServerTiming.prototype.toJSON = function toJSON() { return { name: this.name, duration: this.duration, description: this.description }; };
    if (host.resources) def(g, "PerformanceServerTiming", PerformanceServerTiming);
    var texts = new Set(["initiatorType", "deliveryType", "nextHopProtocol", "contentType", "contentEncoding", "workerMatchedRouterSource",
      "workerFinalRouterSource", "workerMatchedSourceType", "workerFinalSourceType"]);
    function serverEntries(list) {
      return Object.freeze((list || []).map(function (m) {
        var t = Object.create(PerformanceServerTiming.prototype);
        t[$$slot] = { name: m[0], duration: m[1], description: m[2] };
        return t;
      }));
    }
    function resourceEntry(f) {
      var e = Object.create(PerformanceResourceTiming.prototype), s = { name: f.name, entryType: "resource", startTime: f.startTime, duration: f.duration };
      resFields.forEach(function (k) { s[k] = f[k] !== undefined ? f[k] : texts.has(k) ? "" : 0; });
      s.serverTiming = serverEntries(f.serverTiming);
      e[$$slot] = s;
      return e;
    }
    // VisibilityStateEntry: when the page was shown and hidden.
    if (host.resources && !host.inWorker) (function () {
      function VisibilityStateEntry() { throw new TypeError("Illegal constructor"); }
      sub(VisibilityStateEntry, PerformanceEntry, "VisibilityStateEntry");
      Object.defineProperty(VisibilityStateEntry.prototype, Symbol.toStringTag, { value: "VisibilityStateEntry", configurable: true });
      function note(at) { add(entry(VisibilityStateEntry.prototype, g.document.visibilityState, "visibility-state", at, 0)); }
      note(0);
      g.document.addEventListener("visibilitychange", function (ev) { if (ev.isTrusted) note(perf.now()); }, true);
    })();
    function nav() { return host.navTiming(); }
    function at(k) { return nav()[k] || 0; }
    // PerformanceTimingConfidence: how far the times are the page's doing,
    // not the browser's just starting.
    function PerformanceTimingConfidence() { throw new TypeError("Illegal constructor"); }
    slots(PerformanceTimingConfidence, ["randomizedTriggerRate", "value"]);
    Object.defineProperty(PerformanceTimingConfidence.prototype, Symbol.toStringTag, { value: "PerformanceTimingConfidence", configurable: true });
    PerformanceTimingConfidence.prototype.toJSON = function toJSON() { return { randomizedTriggerRate: this.randomizedTriggerRate, value: this.value }; };
    if (host.resources) def(g, "PerformanceTimingConfidence", PerformanceTimingConfidence);
    var confidence = Object.create(PerformanceTimingConfidence.prototype);
    confidence[$$slot] = { randomizedTriggerRate: 0.4994798, value: "high" };
    var navSlot = {}, navServer = null;
    var fixed = { initiatorType: "navigation", renderBlockingStatus: "non-blocking",
      activationStart: 0, workerRouterEvaluationStart: 0, workerCacheLookupStart: 0, workerMatchedRouterSource: "",
      workerFinalRouterSource: "", workerMatchedSourceType: "", workerFinalSourceType: "",
      criticalCHRestart: 0, notRestoredReasons: null, confidence: confidence, entryType: "navigation", startTime: 0 };
    var live = {
      name: function () { return g.document.URL; },
      duration: function () { return at("loadEventEnd"); },
      contentType: function () { return nav().contentType || ""; },
      nextHopProtocol: function () { return nav().nextHopProtocol || ""; },
      type: function () { return nav().type; },
      transferSize: function () { return at("transferSize"); },
      deliveryType: function () { return nav().deliveryType || ""; },
      contentEncoding: function () { return nav().contentEncoding || ""; },
      responseStatus: function () { return at("responseStatus"); },
      serverTiming: function () { return navServer || (navServer = serverEntries(nav().serverTiming)); },
    };
    resFields.concat(navFields, ["name", "entryType", "startTime", "duration"]).forEach(function (k) {
      var f = live[k] || (k in fixed ? function () { return fixed[k]; } : function () { return at(k); });
      Object.defineProperty(navSlot, k, { get: f, enumerable: true });
    });
    var navEntry = Object.create(PerformanceNavigationTiming.prototype);
    navEntry[$$slot] = navSlot;
    if (!host.inWorker) {
      entries.unshift(navEntry);
      if (host.resources) g.addEventListener("load", function () { g.setTimeout(function () { tell(navEntry); }, 0); });
    }

    function PerformanceTiming() { throw new TypeError("Illegal constructor"); }
    function PerformanceNavigation() { throw new TypeError("Illegal constructor"); }
    def(g, "PerformanceTiming", PerformanceTiming);
    def(g, "PerformanceNavigation", PerformanceNavigation);
    var legacy = { navigationStart: "", unloadEventStart: "unloadEventStart", unloadEventEnd: "unloadEventEnd", redirectStart: "redirectStart",
      redirectEnd: "redirectEnd", fetchStart: "fetchStart", domainLookupStart: "domainLookupStart", domainLookupEnd: "domainLookupEnd",
      connectStart: "connectStart", connectEnd: "connectEnd", secureConnectionStart: "secureConnectionStart", requestStart: "requestStart", responseStart: "responseStart", responseEnd: "responseEnd", domLoading: "responseEnd",
      domInteractive: "domInteractive", domContentLoadedEventStart: "domContentLoadedEventStart",
      domContentLoadedEventEnd: "domContentLoadedEventEnd", domComplete: "domComplete", loadEventStart: "loadEventStart",
      loadEventEnd: "loadEventEnd" };
    Object.keys(legacy).forEach(function (k) {
      var src = legacy[k];
      Object.defineProperty(PerformanceTiming.prototype, k, { enumerable: true, configurable: true, get: { ["get " + k]: function () {
        if (this !== timing) throw new TypeError("Illegal invocation");
        if (src === null) return 0;
        var v = src === "" ? 0 : at(src);
        return src !== "" && !v && !/^(fetch|domainLookup|connect|request)/.test(k) ? 0 : Math.round(perf.timeOrigin + v);
      } }["get " + k] });
    });
    PerformanceTiming.prototype.toJSON = function toJSON() { var o = {}; for (var k in legacy) o[k] = this[k]; return o; };
    var timing = Object.create(PerformanceTiming.prototype);
    var navTypes = { navigate: 0, reload: 1, back_forward: 2 };
    [["TYPE_NAVIGATE", 0], ["TYPE_RELOAD", 1], ["TYPE_BACK_FORWARD", 2], ["TYPE_RESERVED", 255]].forEach(function (c) {
      Object.defineProperty(PerformanceNavigation, c[0], { value: c[1], enumerable: true });
      Object.defineProperty(PerformanceNavigation.prototype, c[0], { value: c[1], enumerable: true });
    });
    var navigation = Object.create(PerformanceNavigation.prototype);
    Object.defineProperties(PerformanceNavigation.prototype, {
      type: { enumerable: true, configurable: true, get: function type() { if (this !== navigation) throw new TypeError("Illegal invocation"); return navTypes[nav().type] || 0; } },
      redirectCount: { enumerable: true, configurable: true, get: function redirectCount() { if (this !== navigation) throw new TypeError("Illegal invocation"); return at("redirectCount"); } },
    });
    PerformanceNavigation.prototype.toJSON = function toJSON() { return { type: this.type, redirectCount: this.redirectCount }; };
    def(perf, "timing", timing);
    def(perf, "navigation", navigation);
    if (!host.eventTimings) def(perf, "eventCounts", new Map());
    else if (!host.inWorker) (function () {
      function tag(C) { Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true }); }
      // Event Timing.
      function PerformanceEventTiming() { throw new TypeError("Illegal constructor"); }
      sub(PerformanceEventTiming, PerformanceEntry, "PerformanceEventTiming");
      slots(PerformanceEventTiming, ["processingStart", "processingEnd", "cancelable", "target", "interactionId"]);
      tag(PerformanceEventTiming);
      PerformanceEventTiming.prototype.toJSON = function toJSON() {
        var o = PerformanceEntry.prototype.toJSON.call(this), self = this;
        ["processingStart", "processingEnd", "cancelable", "interactionId"].forEach(function (k) { o[k] = self[k]; });
        return o;
      };
      function timed(n, type) {
        var e = Object.create(PerformanceEventTiming.prototype), dur = Math.round((n[7] - n[1]) / 8) * 8;
        e[$$slot] = { name: n[0], entryType: type, startTime: n[1], duration: dur, processingStart: n[2], processingEnd: n[3], cancelable: n[4],
          get target() { return n[5] && n[5].isConnected ? n[5] : null; }, interactionId: n[6] };
        return e;
      }
      var first = false, press = null;
      host.eventTimings(function (notes) {
        notes.forEach(function (n) {
          if (!first) {
            var f = null;
            if (n[0] === "pointerdown") press = n;
            else if (n[0] === "pointercancel") press = null;
            else if (n[0] === "pointerup") f = press;
            else if (n[0] === "click" || n[0] === "keydown") f = n;
            if (f) { first = true; watch(timed(f, "first-input"), 1); }
          }
          var e = timed(n, "event");
          if (e.duration >= 104) watch(e, 150); else if (e.duration >= 16) tell(e);
        });
      });
      // How many of each there have been: a read-only map.
      function EventCounts() { throw new TypeError("Illegal constructor"); }
      var EC = EventCounts.prototype, types = host.timedEvents, counts = Object.create(EC);
      function own(o) { if (o !== counts) throw new TypeError("Illegal invocation"); }
      function asMap() { return new Map(types.map(function (t) { return [t, host.eventCount(t)]; })); }
      Object.defineProperty(EC, "size", { get: { "get size": function () { own(this); return types.length; } }["get size"], enumerable: true, configurable: true });
      // (each count is what it is when it's come to)
      var IT = Object.getPrototypeOf(new Map().entries());
      function live(kind) {
        var ks = types.values(), it = Object.create(Object.getPrototypeOf(IT));
        var kn = ks.next;
        Object.defineProperty(it, "next", { value: function next() {
          var k = kn.call(ks);
          return k.done ? { value: undefined, done: true } : { value: kind ? host.eventCount(k.value) : [k.value, host.eventCount(k.value)], done: false };
        }, writable: true, configurable: true });
        return it;
      }
      var ops = { entries() { own(this); return live(false); }, forEach(callback) { own(this); var self = this, to = arguments[1]; asMap().forEach(function (v, k) { callback.call(to, v, k, self); }); },
        get(key) { own(this); return types.indexOf(String(key)) < 0 ? undefined : host.eventCount(String(key)); }, has(key) { own(this); return types.indexOf(String(key)) >= 0; },
        keys() { own(this); return asMap().keys(); }, values() { own(this); return live(true); } };
      Object.keys(ops).forEach(function (k) { Object.defineProperty(EC, k, { value: ops[k], writable: true, enumerable: true, configurable: true }); });
      Object.defineProperty(EC, Symbol.iterator, { value: EC.entries, writable: true, configurable: true });
      tag(EventCounts);
      def(g, "EventCounts", EventCounts);
      def(perf, "eventCounts", counts);
      Object.defineProperty(perf, "interactionCount", { get: { "get interactionCount": function () { return host.interactionCount(); } }["get interactionCount"], enumerable: true, configurable: true });
      // Long Tasks.
      function PerformanceLongTaskTiming() { throw new TypeError("Illegal constructor"); }
      function TaskAttributionTiming() { throw new TypeError("Illegal constructor"); }
      sub(PerformanceLongTaskTiming, PerformanceEntry, "PerformanceLongTaskTiming");
      sub(TaskAttributionTiming, PerformanceEntry, "TaskAttributionTiming");
      slots(PerformanceLongTaskTiming, ["attribution"]);
      slots(TaskAttributionTiming, ["containerType", "containerSrc", "containerId", "containerName"]);
      tag(PerformanceLongTaskTiming); tag(TaskAttributionTiming);
      PerformanceLongTaskTiming.prototype.toJSON = function toJSON() { var o = PerformanceEntry.prototype.toJSON.call(this); o.attribution = this.attribution; return o; };
      TaskAttributionTiming.prototype.toJSON = function toJSON() {
        var o = PerformanceEntry.prototype.toJSON.call(this), self = this;
        ["containerType", "containerSrc", "containerId", "containerName"].forEach(function (k) { o[k] = self[k]; });
        return o;
      };
      host.longTasks(function (start, dur, whose, type, src, id, name) {
        var a = Object.create(TaskAttributionTiming.prototype), e = Object.create(PerformanceLongTaskTiming.prototype);
        a[$$slot] = { name: "unknown", entryType: "taskattribution", startTime: 0, duration: 0, containerType: type, containerSrc: src, containerId: id, containerName: name };
        e[$$slot] = { name: whose, entryType: "longtask", startTime: start, duration: dur, attribution: Object.freeze([a]) };
        watch(e, 200);
      });
      // Layout shifts: what moved by itself between two frames.
      function LayoutShift() { throw new TypeError("Illegal constructor"); }
      function LayoutShiftAttribution() { throw new TypeError("Illegal constructor"); }
      sub(LayoutShift, PerformanceEntry, "LayoutShift");
      def(g, "LayoutShiftAttribution", LayoutShiftAttribution);
      slots(LayoutShift, ["value", "hadRecentInput", "lastInputTime", "sources"]);
      slots(LayoutShiftAttribution, ["previousRect", "currentRect"]);
      // (a node that's gone, or in a shadow tree, isn't told of)
      Object.defineProperty(LayoutShiftAttribution.prototype, "node", { get: {get node() {
        if (!this || !this[$$slot]) throw new TypeError("Illegal invocation");
        var n = this[$$slot].node;
        return n && n.isConnected && n.getRootNode() === n.ownerDocument ? n : null;
      }}.__lookupGetter__("node"), configurable: true, enumerable: true });
      tag(LayoutShift); tag(LayoutShiftAttribution);
      LayoutShift.prototype.toJSON = function toJSON() {
        var o = PerformanceEntry.prototype.toJSON.call(this), self = this;
        ["value", "hadRecentInput", "lastInputTime"].forEach(function (k) { o[k] = self[k]; });
        o.sources = this.sources.map(function (s) { return s.toJSON(); });
        return o;
      };
      LayoutShiftAttribution.prototype.toJSON = function toJSON() { return { previousRect: this.previousRect, currentRect: this.currentRect }; };
      var ShiftRect = null;
      host.layoutShifts(function (t, value, recent, input, sources) {
        ShiftRect = ShiftRect || g.DOMRectReadOnly;
        var e = Object.create(LayoutShift.prototype);
        e[$$slot] = { name: "", entryType: "layout-shift", startTime: t, duration: 0, value: value, hadRecentInput: recent, lastInputTime: input,
          sources: Object.freeze(sources.map(function (s) {
            var a = Object.create(LayoutShiftAttribution.prototype);
            a[$$slot] = { node: s[0], previousRect: new ShiftRect(s[1], s[2], s[3], s[4]), currentRect: new ShiftRect(s[5], s[6], s[7], s[8]) };
            return a;
          })) };
        watch(e, 150);
      });
      // Long animation frames, and the scripts that took their time.
      function PerformanceLongAnimationFrameTiming() { throw new TypeError("Illegal constructor"); }
      function PerformanceScriptTiming() { throw new TypeError("Illegal constructor"); }
      sub(PerformanceLongAnimationFrameTiming, PerformanceEntry, "PerformanceLongAnimationFrameTiming");
      sub(PerformanceScriptTiming, PerformanceEntry, "PerformanceScriptTiming");
      var LF = PerformanceLongAnimationFrameTiming.prototype, ST = PerformanceScriptTiming.prototype;
      slots(PerformanceLongAnimationFrameTiming, ["renderStart", "styleAndLayoutStart", "firstUIEventTimestamp", "blockingDuration", "scripts", "styleDuration", "layoutDuration", "paintTime", "presentationTime"]);
      slots(PerformanceScriptTiming, ["invokerType", "invoker", "executionStart", "forcedStyleAndLayoutDuration", "pauseDuration", "sourceURL", "sourceFunctionName", "sourceCharPosition", "forcedStyleDuration", "forcedLayoutDuration", "windowAttribution", "window"]);
      tag(PerformanceLongAnimationFrameTiming); tag(PerformanceScriptTiming);
      LF.toJSON = function toJSON() {
        var o = PerformanceEntry.prototype.toJSON.call(this), self = this;
        // (with nothing painted there's no time it was)
        if (this.renderStart) { o.paintTime = this.paintTime; o.presentationTime = this.presentationTime; }
        ["renderStart", "styleAndLayoutStart", "firstUIEventTimestamp", "blockingDuration", "styleDuration", "layoutDuration"].forEach(function (k) { o[k] = self[k]; });
        o.scripts = this.scripts.map(function (s) { return s.toJSON(); });
        return o;
      };
      ST.toJSON = function toJSON() {
        var o = PerformanceEntry.prototype.toJSON.call(this), self = this;
        ["invoker", "invokerType", "windowAttribution", "executionStart", "forcedStyleAndLayoutDuration", "forcedStyleDuration", "forcedLayoutDuration",
          "pauseDuration", "sourceURL", "sourceFunctionName", "sourceCharPosition"].forEach(function (k) { o[k] = self[k]; });
        return o;
      };
      host.longFrames(function (f) {
        var e = Object.create(LF);
        e[$$slot] = { name: "long-animation-frame", entryType: "long-animation-frame", startTime: f[0], duration: f[1], renderStart: f[2], styleAndLayoutStart: f[3],
          firstUIEventTimestamp: f[4], blockingDuration: f[5], paintTime: f[6] && f[0] + f[1], presentationTime: f[6] && f[0] + f[1] + 0.1, styleDuration: 0, layoutDuration: 0,
          scripts: Object.freeze((f[7] || []).map(function (s) {
            var x = Object.create(ST);
            x[$$slot] = { name: "script", entryType: "script", startTime: s[0], duration: s[1], invokerType: s[2], invoker: s[3], executionStart: s[0],
              forcedStyleAndLayoutDuration: s[4], forcedStyleDuration: 0, forcedLayoutDuration: s[4], pauseDuration: 0, sourceURL: s[5], sourceFunctionName: s[6],
              sourceCharPosition: s[7], windowAttribution: "self", window: g };
            return x;
          })) };
        watch(e, 200);
      });
    })();
    def(perf, "toJSON", function toJSON() { return host.inWorker ? { timeOrigin: perf.timeOrigin } : { timeOrigin: perf.timeOrigin, timing: timing, navigation: perf.navigation }; });
    // (Performance's, not to be called on anything else.)
    ["mark", "measure", "clearMarks", "clearMeasures", "clearResourceTimings", "setResourceTimingBufferSize", "getEntries", "getEntriesByType",
      "getEntriesByName", "toJSON"].forEach(function (k) {
      var f = perf[k];
      var w = { [k]() { if (this !== perf) throw new TypeError("Illegal invocation"); return f.apply(perf, arguments); } }[k];
      Object.defineProperty(w, "length", { value: f.length, configurable: true });
      def(perf, k, w);
    });
  })(g.performance);

  // ----------------------------------------------------------- canvas --
  // The element's size, getContext (2D only: no WebGL), toDataURL and
  // toBlob are the engine's (zcanvas.go); what's left isn't supported.
  if (g.HTMLCanvasElement) (function (P) {
    def(P, "transferControlToOffscreen", function transferControlToOffscreen() { throw new DOMException("OffscreenCanvas is not supported", "InvalidStateError"); });
  })(g.HTMLCanvasElement.prototype);

  // -------------------------------------- TreeWalker and NodeIterator --
  // (a callback interface's object: a function that isn't a constructor)
  var NodeFilter = { NodeFilter() { throw new TypeError("Illegal constructor"); } }.NodeFilter, filters = {
    FILTER_ACCEPT: 1, FILTER_REJECT: 2, FILTER_SKIP: 3,
    SHOW_ALL: 0xFFFFFFFF, SHOW_ELEMENT: 0x1, SHOW_ATTRIBUTE: 0x2, SHOW_TEXT: 0x4, SHOW_CDATA_SECTION: 0x8,
    SHOW_ENTITY_REFERENCE: 0x10, SHOW_ENTITY: 0x20, SHOW_PROCESSING_INSTRUCTION: 0x40, SHOW_COMMENT: 0x80,
    SHOW_DOCUMENT: 0x100, SHOW_DOCUMENT_TYPE: 0x200, SHOW_DOCUMENT_FRAGMENT: 0x400, SHOW_NOTATION: 0x800,
  };
  Object.keys(filters).forEach(function (k) { Object.defineProperty(NodeFilter, k, { value: filters[k], enumerable: true }); });
  def(g, "NodeFilter", NodeFilter);
  var $$wRoot = host.priv("walkerRoot"), $$wShow = host.priv("walkerShow"), $$wFilter = host.priv("walkerFilter"), $$wAt = host.priv("walkerAt");
  function acceptNode(w, n) {
    if (!((1 << (n.nodeType - 1)) & w[$$wShow])) return 3;
    var f = w[$$wFilter];
    if (!f) return 1;
    runnable(f);
    var r = typeof f === "function" ? f.call(undefined, n) : f.acceptNode(n);
    return Number(r) || 3;
  }
  function TreeWalker(root, what, filter) {
    this[$$wRoot] = root; this[$$wShow] = what >>> 0; this[$$wFilter] = filter || null; this[$$wAt] = root;
  }
  TreeWalker.prototype.parentNode = function () {
    var n = this[$$wAt];
    while (n && n !== this[$$wRoot]) {
      n = n.parentNode;
      if (n && acceptNode(this, n) === 1) { this[$$wAt] = n; return n; }
    }
    return null;
  };
  function walkChild(w, first) {
    var n = first ? w[$$wAt].firstChild : w[$$wAt].lastChild;
    while (n) {
      var r = acceptNode(w, n);
      if (r === 1) { w[$$wAt] = n; return n; }
      if (r === 3) { var c = first ? n.firstChild : n.lastChild; if (c) { n = c; continue; } }
      while (n) {
        var s = first ? n.nextSibling : n.previousSibling;
        if (s) { n = s; break; }
        var p = n.parentNode;
        if (!p || p === w[$$wRoot] || p === w[$$wAt]) return null;
        n = p;
      }
    }
    return null;
  }
  TreeWalker.prototype.firstChild = function () { return walkChild(this, true); };
  TreeWalker.prototype.lastChild = function () { return walkChild(this, false); };
  function walkSibling(w, next) {
    var n = w[$$wAt];
    if (n === w[$$wRoot]) return null;
    for (;;) {
      var s = next ? n.nextSibling : n.previousSibling;
      while (s) {
        n = s;
        var r = acceptNode(w, n);
        if (r === 1) { w[$$wAt] = n; return n; }
        s = next ? n.firstChild : n.lastChild;
        if (r === 2 || !s) s = next ? n.nextSibling : n.previousSibling;
      }
      n = n.parentNode;
      if (!n || n === w[$$wRoot]) return null;
      if (acceptNode(w, n) === 1) return null;
    }
  }
  TreeWalker.prototype.nextSibling = function () { return walkSibling(this, true); };
  TreeWalker.prototype.previousSibling = function () { return walkSibling(this, false); };
  TreeWalker.prototype.nextNode = function () {
    var n = this[$$wAt], r = 1;
    for (;;) {
      while (r !== 2 && n.firstChild) {
        n = n.firstChild;
        r = acceptNode(this, n);
        if (r === 1) { this[$$wAt] = n; return n; }
      }
      var s = null, t = n;
      while (t) {
        if (t === this[$$wRoot]) return null;
        s = t.nextSibling;
        if (s) break;
        t = t.parentNode;
      }
      if (!s) return null;
      n = s;
      r = acceptNode(this, n);
      if (r === 1) { this[$$wAt] = n; return n; }
    }
  };
  TreeWalker.prototype.previousNode = function () {
    var n = this[$$wAt];
    while (n !== this[$$wRoot]) {
      var s = n.previousSibling;
      while (s) {
        n = s;
        var r = acceptNode(this, n);
        while (r !== 2 && n.lastChild) { n = n.lastChild; r = acceptNode(this, n); }
        if (r === 1) { this[$$wAt] = n; return n; }
        s = n.previousSibling;
      }
      if (n === this[$$wRoot] || !n.parentNode) return null;
      n = n.parentNode;
      if (acceptNode(this, n) === 1) { this[$$wAt] = n; return n; }
    }
    return null;
  };
  // (its position lives in the DOM, which moves it off nodes being
  // removed: the DOM's NodeIterator pre-removing steps)
  function NodeIterator(root, what, filter) {
    this[$$wRoot] = root; this[$$wShow] = what >>> 0; this[$$wFilter] = filter || null;
    host.iterNew(this, root);
  }
  Object.defineProperty(NodeIterator.prototype, "referenceNode", { configurable: true, enumerable: true, get: { "get referenceNode": function () { return host.iterAt(this, 0); } }["get referenceNode"] });
  Object.defineProperty(NodeIterator.prototype, "pointerBeforeReferenceNode", { configurable: true, enumerable: true, get: { "get pointerBeforeReferenceNode": function () { return host.iterAt(this, 1); } }["get pointerBeforeReferenceNode"] });
  function following(n, root) {
    if (n.firstChild) return n.firstChild;
    for (; n && n !== root; n = n.parentNode) if (n.nextSibling) return n.nextSibling;
    return null;
  }
  function preceding(n, root) {
    if (n === root) return null;
    var s = n.previousSibling;
    if (!s) return n.parentNode;
    while (s.lastChild) s = s.lastChild;
    return s;
  }
  // The DOM's traverse: the filter may change the tree (moving the
  // reference), so the position is set before each call to it.
  function iterTraverse(it, next) {
    var n = host.iterAt(it, 0), before = host.iterAt(it, 1);
    for (;;) {
      if (next) { if (!before) { n = following(n, it[$$wRoot]); if (!n) return null; } before = false; }
      else { if (before) { n = preceding(n, it[$$wRoot]); if (!n) return null; } before = true; }
      if (acceptNode(it, n) === 1) { host.iterSet(it, n, before); return n; }
    }
  }
  NodeIterator.prototype.nextNode = function () { return iterTraverse(this, true); };
  NodeIterator.prototype.previousNode = function () { return iterTraverse(this, false); };
  NodeIterator.prototype.detach = function () {};
  // slotAcc gives P an attribute that's what slot of its objects holds.
  function slotAcc(P, k, slot, set) {
    var get = { get [k]() { var v = this[slot]; if (v === undefined) throw new TypeError("Illegal invocation"); return v; } };
    Object.defineProperty(P, k, { get: Object.getOwnPropertyDescriptor(get, k).get, set: set && Object.getOwnPropertyDescriptor({ set [k](v) { set.call(this, v); } }, k).set, enumerable: true, configurable: true });
  }
  [TreeWalker, NodeIterator].forEach(function (C) {
    slotAcc(C.prototype, "root", $$wRoot);
    slotAcc(C.prototype, "whatToShow", $$wShow);
    slotAcc(C.prototype, "filter", $$wFilter);
  });
  slotAcc(TreeWalker.prototype, "currentNode", $$wAt, function (v) {
    if (this[$$wAt] === undefined) throw new TypeError("Illegal invocation");
    if (!v || typeof v.nodeType !== "number") throw new TypeError("Failed to set the 'currentNode' property on 'TreeWalker': Failed to convert value to 'Node'.");
    this[$$wAt] = v;
  });
  def(g, "TreeWalker", TreeWalker);
  def(g, "NodeIterator", NodeIterator);
  if (g.Document && g.Document.prototype) {
    def(g.Document.prototype, "createTreeWalker", function (root, what, filter) {
      var G = otherRealm(this);
      if (G) return G.Document.prototype.createTreeWalker.apply(this, arguments);
      if (!root || typeof root.nodeType !== "number") throw new TypeError("Failed to execute 'createTreeWalker' on 'Document': parameter 1 is not of type 'Node'.");
      return new TreeWalker(root, what === undefined ? 0xFFFFFFFF : what, filter);
    });
    def(g.Document.prototype, "createNodeIterator", function (root, what, filter) {
      var G = otherRealm(this);
      if (G) return G.Document.prototype.createNodeIterator.apply(this, arguments);
      if (!root || typeof root.nodeType !== "number") throw new TypeError("Failed to execute 'createNodeIterator' on 'Document': parameter 1 is not of type 'Node'.");
      return new NodeIterator(root, what === undefined ? 0xFFFFFFFF : what, filter);
    });
  }

  // Document.parseHTMLUnsafe(html): a document of that markup, its
  // declarative shadow roots attached and its scripts inert.
  if (g.Document) def(g.Document, "parseHTMLUnsafe", function parseHTMLUnsafe(h) {
    if (!arguments.length) throw new TypeError("Failed to execute 'parseHTMLUnsafe' on 'Document': 1 argument required, but only 0 present.");
    return host.parseUnsafe(host.trustedText("TrustedHTML", h, "Document parseHTMLUnsafe", "execute 'parseHTMLUnsafe' on 'Document'"));
  });

  // --------------------------------------------------- Navigation API --
  // window.navigation: the session history entries of the document's
  // origin around it (NavigationHistoryEntry), navigate events for the
  // navigations the page and its user start (navigation.go's hook asks:
  // go ahead, cancel, or intercept), currententrychange as the entry
  // changes in the document, interception's handlers run after the
  // commit (navigatesuccess, navigateerror), and navigate, reload,
  // traverseTo, back, forward, updateCurrentEntry.
  (function () {
    if (!host.navHook || !g.document || !g.EventTarget) return;
    var slot = new WeakMap();
    function S(o) { var x = slot.get(o); if (!x) throw new TypeError("Illegal invocation"); return x; }
    function iface(name, parent, ctor) {
      var C = ctor || { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
      C.prototype = Object.create(parent.prototype, { constructor: { value: C, writable: true, configurable: true } });
      if (parent !== Object) Object.setPrototypeOf(C, parent);
      Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
      def(g, name, C);
      return C;
    }
    function getters(P, names) {
      names.forEach(function (k) {
        Object.defineProperty(P, k, { configurable: true, enumerable: true, get: { ["get " + k]: function () { return S(this)[k]; } }["get " + k] });
      });
    }
    function make(C, fields) { var o = new g.EventTarget(); Object.setPrototypeOf(o, C.prototype); slot.set(o, fields); return o; }
    function clone(v) { return v === undefined ? undefined : g.structuredClone(v); }
    function abortErr(m) { return exception(m || "Navigation was aborted", "AbortError"); }

    var Navigation = iface("Navigation", g.EventTarget);
    var NHE = iface("NavigationHistoryEntry", g.EventTarget);
    var NavigationTransition = iface("NavigationTransition", Object);
    var NavigationDestination = iface("NavigationDestination", Object);
    var NavigationActivation = iface("NavigationActivation", Object);
    var NavigationPrecommitController = iface("NavigationPrecommitController", Object);
    host.handlerProps(Navigation.prototype, "navigate navigatesuccess navigateerror currententrychange");
    host.handlerProps(NHE.prototype, "dispose");
    // (those of a window that's gone say nothing)
    function away(P, k, none) {
      Object.defineProperty(P, k, { configurable: true, enumerable: true, get: { ["get " + k]: function () { var x = S(this); return host.gone() ? none : x[k]; } }["get " + k] });
    }
    away(NHE.prototype, "key", ""); away(NHE.prototype, "id", ""); away(NHE.prototype, "url", ""); away(NHE.prototype, "sameDocument", false);
    Object.defineProperty(NHE.prototype, "index", { configurable: true, enumerable: true, get: { "get index": function () { var x = S(this); if (host.gone()) return -1; if (x.index >= 0 && !x.coming) refresh(); return x.index; } }["get index"] });
    def(NHE.prototype, "getState", function getState() { var x = S(this); return host.gone() ? undefined : clone(x.index >= 0 ? host.navState(x.id) : x.state); });
    getters(NavigationTransition.prototype, ["navigationType", "from", "to", "committed", "finished"]);
    getters(NavigationDestination.prototype, ["url", "sameDocument"]);
    // (a traversal's is that of the entry it's to, as it's now)
    [["key", ""], ["id", ""], ["index", -1]].forEach(function (p) {
      var k = p[0];
      Object.defineProperty(NavigationDestination.prototype, k, { configurable: true, enumerable: true, get: { ["get " + k]: function () { var x = S(this); return x.entry ? x.entry[k] : p[1]; } }["get " + k] });
    });
    def(NavigationDestination.prototype, "getState", function getState() { return clone(S(this).state); });
    getters(NavigationActivation.prototype, ["from", "entry", "navigationType"]);

    function NavigateEvent(type, init) {
      if (!new.target) throw new TypeError("Failed to construct 'NavigateEvent': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (arguments.length < 2) throw new TypeError("Failed to construct 'NavigateEvent': 2 arguments required, but only " + arguments.length + " present.");
      if (!init || init.destination === undefined) throw new TypeError("Failed to construct 'NavigateEvent': Failed to read the 'destination' property from 'NavigateEventInit': Required member is undefined.");
      if (init.signal === undefined) throw new TypeError("Failed to construct 'NavigateEvent': Failed to read the 'signal' property from 'NavigateEventInit': Required member is undefined.");
      var e = new g.Event(type, init);
      Object.setPrototypeOf(e, new.target.prototype);
      slot.set(e, { navigationType: init.navigationType || "push", destination: init.destination, canIntercept: !!init.canIntercept,
        userInitiated: !!init.userInitiated, hashChange: !!init.hashChange, signal: init.signal, formData: init.formData || null,
        downloadRequest: init.downloadRequest == null ? null : String(init.downloadRequest), info: init.info,
        hasUAVisualTransition: !!init.hasUAVisualTransition, sourceElement: init.sourceElement || null, handlers: [], pre: [], dispatching: false });
      return e;
    }
    iface("NavigateEvent", g.Event, NavigateEvent);
    getters(NavigateEvent.prototype, ["navigationType", "destination", "canIntercept", "userInitiated", "hashChange", "signal", "formData", "downloadRequest", "info", "hasUAVisualTransition", "sourceElement"]);
    def(NavigateEvent.prototype, "intercept", function intercept(opts) {
      var x = S(this), handler = option(opts, "handler"), pre = option(opts, "precommitHandler");
      if (!x.kind) throw new DOMException("Failed to execute 'intercept' on 'NavigateEvent': intercept() may only be called on a trusted event.", "SecurityError");
      if (!x.dispatching) throw new DOMException("Failed to execute 'intercept' on 'NavigateEvent': intercept() may only be called while the navigate event is being dispatched.", "InvalidStateError");
      if (!x.canIntercept) throw new DOMException("Failed to execute 'intercept' on 'NavigateEvent': A navigation with URL '" + x.destination.url + "' cannot be intercepted by in a window with origin '" + location.origin + "' and URL '" + location.href + "'.", "SecurityError");
      if (host.gone()) throw new DOMException("Failed to execute 'intercept' on 'NavigateEvent': intercept() may not be called in a detached window.", "InvalidStateError");
      if (this.defaultPrevented) throw new DOMException("Failed to execute 'intercept' on 'NavigateEvent': intercept() may not be called if the event has been canceled.", "InvalidStateError");
      if (pre && !this.cancelable) throw new DOMException("Failed to execute 'intercept' on 'NavigateEvent': intercept() may only be called with a precommitHandler when thenavigate event is cancelable.", "InvalidStateError");
      x.intercepted = true;
      if (pre) x.pre.push(pre);
      if (handler) x.handlers.push(handler);
      if (opts && opts.focusReset !== undefined) x.focusReset = String(opts.focusReset);
      if (opts && opts.scroll !== undefined) x.scroll = String(opts.scroll);
    });
    def(NavigateEvent.prototype, "scroll", function scroll() {
      var x = S(this);
      if (!x.kind) throw new DOMException("Failed to execute 'scroll' on 'NavigateEvent': scroll() may only be called on a trusted event.", "SecurityError");
      var no = this.defaultPrevented ? "scroll() may not be called if the event has been canceled." : !x.intercepted ? "intercept() must be called before scroll()" :
        !x.committed ? "scroll() may not be called before commit." : x.over ? "scroll() may not be called after transition completes" : x.scrolled ? "scroll() already called" : "";
      if (no) throw new DOMException("Failed to execute 'scroll' on 'NavigateEvent': " + no, "InvalidStateError");
      doScroll(x);
    });
    function option(opts, name) {
      var h = opts == null ? undefined : opts[name];
      if (h !== undefined && typeof h !== "function") throw new TypeError("Failed to execute 'intercept' on 'NavigateEvent': Failed to read the '" + name + "' property from 'NavigationInterceptOptions': The given value is not a function.");
      return h;
    }
    // What a precommit handler's given: where the navigation goes can
    // still be changed, and what's run once it's there added to. (One
    // that failed says nothing, as in Chrome.)
    function uncommitted(st, what) {
      var no = !g.document.defaultView || host.gone() ? what + "() may not be called in a detached window." : st.committed ? "navigation has already committed." : "";
      if (no) throw new DOMException("Failed to execute '" + what + "' on 'NavigationPrecommitController': " + no, "InvalidStateError");
    }
    def(NavigationPrecommitController.prototype, "addHandler", function addHandler(handler) {
      var st = S(this);
      if (!arguments.length) throw new TypeError("Failed to execute 'addHandler' on 'NavigationPrecommitController': 1 argument required, but only 0 present.");
      if (typeof handler !== "function") throw new TypeError("Failed to execute 'addHandler' on 'NavigationPrecommitController': parameter 1 is not of type 'Function'.");
      uncommitted(st, "addHandler");
      st.ev.handlers.push(handler);
    });
    def(NavigationPrecommitController.prototype, "redirect", function redirect(url, opts) {
      var st = S(this), x = st.ev, pre = "Failed to execute 'redirect' on 'NavigationPrecommitController': ";
      if (!arguments.length) throw new TypeError(pre + "1 argument required, but only 0 present.");
      url = String(url);
      var info = opts == null ? undefined : opts.info, state = opts == null ? undefined : opts.state, how = opts == null || opts.history === undefined ? "auto" : String(opts.history);
      if (how !== "auto" && how !== "push" && how !== "replace") throw new TypeError(pre + "Failed to read the 'history' property from 'NavigationNavigateOptions': The provided value '" + how + "' is not a valid enum value of type NavigationHistoryBehavior.");
      uncommitted(st, "redirect");
      if (st.kind !== "push" && st.kind !== "replace") throw new DOMException(pre + "redirect() may only be used on push and replace navigations.", "InvalidStateError");
      var dest;
      try { dest = new URL(url, g.document.baseURI); } catch (e) { throw new DOMException(pre + "Invalid URL '" + url + "'.", "SyntaxError"); }
      if (!rewritable(new URL(location.href), dest)) throw new DOMException(pre + "Cannot redirect to '" + dest.href + "' in a document with origin '" + g.origin + "' and URL '" + location.href + "'.", "SecurityError");
      if (state !== undefined) {
        state = host.navClone(state, "redirect");
        S(x.destination).state = st.state = state;
        st.hasState = true;
      }
      if (how !== "auto") x.navigationType = how;
      if (info !== undefined) x.info = info;
      S(x.destination).url = dest.href;
    });
    function NavigationCurrentEntryChangeEvent(type, init) {
      if (!new.target) throw new TypeError("Illegal constructor");
      if (!init || init.from === undefined) throw new TypeError("Failed to construct 'NavigationCurrentEntryChangeEvent': Failed to read the 'from' property from 'NavigationCurrentEntryChangeEventInit': Required member is undefined.");
      var e = new g.Event(type, init);
      Object.setPrototypeOf(e, new.target.prototype);
      slot.set(e, { navigationType: init.navigationType == null ? null : init.navigationType, from: init.from });
      return e;
    }
    iface("NavigationCurrentEntryChangeEvent", g.Event, NavigationCurrentEntryChangeEvent);
    getters(NavigationCurrentEntryChangeEvent.prototype, ["navigationType", "from"]);

    var nav = make(Navigation, {});
    var coming = new Map(); // (traversals the API asked for, by key)
    var entries = [], current = -1, byID = new Map(), lastCurrent = null, ongoing = null, transition = null, leaving = null, activation;
    // (crypto.randomUUID is for secure pages only)
    function newID() {
      return "10000000-1000-4000-8000-100000000000".replace(/[018]/g, function (c) { return (c ^ Math.random() * 16 >> c / 4).toString(16); });
    }
    // refresh: the entries as the session history has them now; those
    // gone are disposed.
    var disposing = null; // those to be told, once the page's heard of the current one's change
    function refresh() {
      var r = host.navInfo(), seen = new Set();
      entries = (r[0] || []).map(function (h, i) {
        var e = byID.get(h[2]);
        if (!e) { e = make(NHE, { url: h[0], key: h[1], id: h[2], index: i, sameDocument: h[3] }); byID.set(h[2], e); }
        var x = slot.get(e);
        x.url = h[0]; x.index = i; x.sameDocument = h[3]; x.state = h[4];
        seen.add(h[2]);
        return e;
      });
      current = r[1];
      if (current < 0) return; // (it's off here, or the window's gone)
      var was = ongoing, gone = false;
      byID.forEach(function (e, id) {
        if (seen.has(id)) return;
        byID.delete(id);
        slot.get(e).index = -1;
        if (was && was.dest === e) gone = true;
        if (disposing) disposing.push(e); else e.dispatchEvent(new g.Event("dispose"));
      });
      if (gone && ongoing === was && !was.committed) abortOngoing(abortErr()); // (where it was going is no more)
    }
    function cur() { refresh(); return current >= 0 ? entries[current] : null; }
    lastCurrent = cur();
    // How the document was come to. (The entry it was from may be one of
    // those there still.)
    (function () {
      var came = lastCurrent && host.navCame(), from = null;
      if (!came) return;
      if (came[1]) from = byID.get(came[1][2]) || make(NHE, { url: came[1][0], key: came[1][1], id: came[1][2], index: -1, sameDocument: false });
      activation = make(NavigationActivation, { from: from, entry: lastCurrent, navigationType: came[0] });
    })();
    Object.defineProperty(Navigation.prototype, "currentEntry", { configurable: true, enumerable: true, get: function currentEntry() { S(this); return cur(); } });
    Object.defineProperty(Navigation.prototype, "transition", { configurable: true, enumerable: true, get: function transition_() { S(this); return host.gone() ? null : transition; } });
    Object.defineProperty(Navigation.prototype, "canGoBack", { configurable: true, enumerable: true, get: function canGoBack() { S(this); refresh(); return current > 0; } });
    Object.defineProperty(Navigation.prototype, "canGoForward", { configurable: true, enumerable: true, get: function canGoForward() { S(this); refresh(); return current >= 0 && current < entries.length - 1; } });
    Object.defineProperty(Navigation.prototype, "activation", { configurable: true, enumerable: true, get: function activation_() {
      S(this);
      if (host.gone()) return null;
      if (!activation && cur()) activation = make(NavigationActivation, { from: null, entry: cur(), navigationType: "replace" }); // (written in the blank it began with)
      return activation || null;
    } });
    def(Navigation.prototype, "entries", function entries_() { S(this); refresh(); return entries.slice(); });
    def(Navigation.prototype, "updateCurrentEntry", function updateCurrentEntry(opts) {
      S(this);
      if (!opts || !("state" in Object(opts))) throw new TypeError("Failed to execute 'updateCurrentEntry' on 'Navigation': Failed to read the 'state' property from 'NavigationUpdateCurrentEntryOptions': Required member is undefined.");
      var at = cur();
      if (!at) throw new DOMException("updateCurrent() cannot be called when navigation.current is null.", "InvalidStateError");
      host.navSetState(opts.state, S(at).id); // (the one that was current: what's read of the state may go elsewhere)
      lastCurrent = cur();
      nav.dispatchEvent(new NavigationCurrentEntryChangeEvent("currententrychange", { navigationType: null, from: lastCurrent }));
    });

    function tracker(info, state, hasState) {
      var t = { info: info, state: state, hasState: hasState };
      t.committed = new Promise(function (res, rej) { t.commit = res; t.rejectC = rej; });
      t.finished = new Promise(function (res, rej) { t.finish = res; t.rejectF = rej; });
      t.finished.catch(function () {}); // (marked handled, as the spec has it)
      return t;
    }
    function early(err) {
      return { committed: Promise.reject(err), finished: Promise.reject(err) };
    }
    function fail(t, err) { if (t) { t.rejectC(err); t.rejectF(err); } }
    // abort the navigation in progress (its handlers', or one that's to
    // commit): navigateerror, and its promises rejected. (The transition's
    // there while the page is told.)
    function abortOngoing(err) { if (ongoing) failed(ongoing, err, true); }
    function failed(o, err, ours) {
      if (ongoing !== o) return;
      ongoing = null;
      if (o.ev.dispatching) o.event.preventDefault();
      if (!ours && o.committed) resetFocus(o);
      o.ctrl.abort(err);
      var at = host.errorSpot(ours ? undefined : err, !!ours);
      nav.dispatchEvent(new g.ErrorEvent("navigateerror", { error: err, message: "Uncaught " + (err instanceof DOMException ? "" : err), filename: at[0], lineno: at[1], colno: at[2] }));
      if (transition && o.transition === transition) transition = null;
      fail(o.tracker, err);
      if (o.rejectT) { o.rejectTC(err); o.rejectT(err); }
    }
    // resetFocus takes the focus from where it was once a navigation the
    // page took is over, unless something had it since: to what has
    // autofocus, or nothing.
    function resetFocus(st) {
      var x = st.ev;
      if (!x.intercepted || x.focusReset === "manual" || host.focusMoves() !== st.focusMoves || host.autofocusNow()) return;
      var ae = g.document.activeElement;
      if (ae && ae !== g.document.body && typeof ae.blur === "function") ae.blur();
    }
    // the promises of handlers fs, called with arg: done once they all are,
    // no with the first that fails
    function waitAll(fs, arg, done, no) {
      var n = fs.length;
      if (!n) { g.queueMicrotask(done); return; }
      fs.map(function (f) {
        if (host.lapsed(f)) return Promise.reject(host.lapsedError());
        try { return Promise.resolve(arg ? f(arg) : f()); } catch (e) { return Promise.reject(e); }
      }).forEach(function (p) { p.then(function () { if (!--n) done(); }, no); });
    }
    function rewritable(here, dest) {
      return dest.protocol === here.protocol && dest.host === here.host && dest.username === here.username && dest.password === here.password &&
        (/^https?:$/.test(dest.protocol) || dest.pathname === here.pathname && dest.search === here.search);
    }
    function equalExceptFragment(a, b) { return a.href.split("#")[0] === b.href.split("#")[0]; }
    function doScroll(x) {
      x.scrolled = true;
      if (x.kind === "traverse") { host.navDo("scroll", "", false, undefined, false); return; }
      var el = host.navDo("target", new URL(location.href).hash.slice(1), false, undefined, false); // (:target now)
      if (el) el.scrollIntoView(); else g.scrollTo(0, 0);
    }
    // the navigate event for a navigation about to happen (o: kind, url,
    // user, source, sameDoc, key, id, form; info, state, hasState and
    // tracker for the API's own). Its answer: "", "cancel", "intercept",
    // or "defer" (the page took it, and it's to commit once its precommit
    // handlers are done).
    function fireNavigate(o) {
      if (host.navOff()) return "";
      refresh();
      var here = new URL(location.href), dest;
      try { dest = new URL(o.url, here); } catch (e) { return ""; }
      var trav = o.kind === "traverse", destEntry = null;
      if (trav) {
        entries.forEach(function (e) { if (slot.get(e).key === o.key && slot.get(e).id === o.id) destEntry = e; });
        var asked = coming.get(o.key);
        if (asked) { coming.delete(o.key); o.info = asked.info; o.tracker = asked; }
      }
      var frag = !trav && o.kind !== "reload" && !o.pushState && o.download == null && !o.data && equalExceptFragment(here, dest) && dest.href.indexOf("#") >= 0;
      var sameDoc = trav ? !!o.sameDoc : !!(o.sameDoc || frag);
      var sameOrigin = dest.protocol === here.protocol && dest.host === here.host && (dest.protocol !== "file:" || dest.pathname === here.pathname);
      var canIntercept = sameOrigin && (!trav || sameDoc) && /^(https?|file):$/.test(dest.protocol);
      // (a frame's can't be stopped, nor Back before the page's been used)
      var cancelable = !trav || sameDoc && g.top === g && (!o.user || host.userActive(false));
      while (ongoing) abortOngoing(abortErr()); // (what hears of one going may begin another)
      if (host.gone()) return "cancel";
      var ctrl = new AbortController();
      var destination = make(NavigationDestination, { url: dest.href, entry: destEntry, sameDocument: sameDoc,
        state: destEntry ? host.navState(slot.get(destEntry).id) : o.kind === "reload" && !o.hasState && lastCurrent ? host.navState(S(lastCurrent).id) : o.state });
      var ev = new NavigateEvent("navigate", { cancelable: cancelable, navigationType: o.kind, destination: destination, canIntercept: canIntercept,
        userInitiated: !!o.user, hashChange: (frag || trav && sameDoc && equalExceptFragment(here, dest)) && here.hash !== dest.hash, signal: ctrl.signal,
        formData: o.data, downloadRequest: sameOrigin || !/^https?:$/.test(dest.protocol) ? o.download : null, info: o.info, sourceElement: o.source || null });
      var x = slot.get(ev);
      x.dispatching = true;
      x.kind = o.kind;
      var ok, st = { ev: x, event: ev, ctrl: ctrl, tracker: o.tracker, kind: o.kind, from: lastCurrent, focusMoves: host.focusMoves(), hasState: o.hasState, state: o.state, dest: destEntry, push: !!o.pushState, frag: frag };
      ongoing = st;
      try { ok = nav.dispatchEvent(ev); } finally { x.dispatching = false; }
      if (ongoing !== st) return "cancel"; // (a listener went elsewhere, or stopped it)
      if (!ok && cancelable) { abortOngoing(abortErr()); return "cancel"; }
      if (x.intercepted) {
        var over = new Promise(function (res, rej) { st.resolveT = res; st.rejectT = rej; });
        var there = new Promise(function (res, rej) { st.resolveTC = res; st.rejectTC = rej; });
        over.catch(function () {}); there.catch(function () {});
        st.transition = transition = make(NavigationTransition, { navigationType: st.kind, from: st.from, to: destination, committed: there, finished: over });
        if (x.pre.length) {
          waitAll(x.pre, make(NavigationPrecommitController, st), function () { if (ongoing === st) commitNow(st); }, function (err) { failed(st, err); });
          return "defer";
        }
        if (frag) { commitNow(st); return "intercept"; }
      }
      if (x.intercepted && !sameDoc) {
        commitNow(st);
        return "intercept";
      }
      if (!sameDoc) {
        if (o.download != null) ongoing = null; else st.going = true; // (the page goes)
        leaving = !sameOrigin ? null : { url: dest.href, kind: o.kind, entry: o.kind === "reload" ? cur() : destEntry ||
          make(NHE, { url: dest.href, key: o.kind === "replace" && cur() ? slot.get(cur()).key : newID(), id: newID(), index: current + (o.kind === "replace" ? 0 : 1), sameDocument: false }) };
      }
      return "";
    }
    // commitNow has the page take st, which it said it'd handle: the
    // address changes in this document, whichever it was of
    function commitNow(st) {
      var x = st.ev, to = S(x.destination).url;
      if (st.kind === "traverse") {
        refresh();
        var at = st.dest ? slot.get(st.dest).index : -1;
        if (at < 0) { abortOngoing(abortErr()); return; }
        host.navDo("traverse", at - current, false, undefined, false);
        return;
      }
      if (st.kind === "reload") { host.navDo("reloaded", "", false, undefined, false); onCommit("reload"); return; }
      host.navDo(st.push ? "state" : "same", to, x.navigationType === "replace", st.state, !!(st.tracker && st.hasState));
      if (st.frag && !st.tracker) host.navDo("pop", "", false, undefined, false);
    }
    // a commit in the document: the entry changed (kind: how)
    function onCommit(kind) {
      var st = ongoing;
      if (st && st.tracker && st.kind !== "traverse" && kind !== "traverse" && (st.hasState || kind !== "reload")) host.navSetState(st.state);
      var from = lastCurrent, over = disposing || (disposing = []);
      lastCurrent = cur();
      if (disposing === over) disposing = null;
      if (st) {
        st.committed = st.ev.committed = true;
        if (st.tracker) st.tracker.commit(lastCurrent);
      }
      if (from !== lastCurrent || kind === "reload") nav.dispatchEvent(new NavigationCurrentEntryChangeEvent("currententrychange", { navigationType: kind, from: from }));
      over.forEach(function (e) { e.dispatchEvent(new g.Event("dispose")); });
      if (st && ongoing === st) runAfterCommit(st);
    }
    function runAfterCommit(st) {
      var x = st.ev;
      if (st.resolveTC) st.resolveTC();
      waitAll(x.handlers, null, function () {
        if (ongoing !== st) return;
        ongoing = null;
        resetFocus(st);
        if (x.intercepted && !x.scrolled && x.scroll !== "manual") doScroll(x);
        x.over = true;
        nav.dispatchEvent(new g.Event("navigatesuccess"));
        if (st.tracker) st.tracker.finish(cur());
        if (transition === st.transition) transition = null;
        if (st.resolveT) st.resolveT();
      }, function (err) { failed(st, err); });
    }
    host.navHook(function (phase, info) {
      if (phase === "commit") {
        var st = ongoing, by = st && st.ev.intercepted;
        onCommit(info.kind);
        return by ? "intercept" : "";
      }
      if (phase === "abort") { abortOngoing(abortErr()); return ""; }
      if (phase === "gone") { // (left for what it was going to: nothing's told)
        if (ongoing && ongoing.going) { ongoing = null; return ""; }
        abortOngoing(abortErr());
        coming.forEach(function (t) { fail(t, abortErr()); }); // (a removed frame's: asked for, and not begun)
        coming.clear();
        return "";
      }
      if (phase === "pruned") { refresh(); return ""; }
      if (phase === "stayed") { // (a traversal asked for didn't happen)
        var no = coming.get(info.key);
        if (no) { coming.delete(info.key); fail(no, info.kind ? exception("The window isn't allowed to navigate those around it", info.kind) : abortErr()); }
        return "";
      }
      if (phase === "swap") {
        // (where it's going is for its own origin to know)
        var to = new URL(info.url, location.href).origin !== location.origin ? null : leaving ||
          { kind: "push", entry: make(NHE, { url: info.url, key: newID(), id: newID(), index: current + 1, sameDocument: false }) };
        g.dispatchEvent(new g.PageSwapEvent("pageswap", { activation: to && make(NavigationActivation, { from: cur(), entry: to.entry, navigationType: to.kind }), viewTransition: null }));
        return "";
      }
      return fireNavigate({ kind: info.kind, url: info.url, user: info.user, source: info.source, sameDoc: info.sameDoc,
        pushState: info.sameDoc && info.kind !== "traverse", key: info.key, id: info.id, data: info.data || null, download: info.download });
    });

    def(Navigation.prototype, "navigate", function navigate(url, opts) {
      S(this);
      opts = opts || {};
      var dest;
      url = String(url);
      try { dest = new URL(url, host.gone() ? "http://gone/" : g.document.baseURI); } catch (e) { return early(exception("Invalid URL '" + url + "'.", "SyntaxError")); }
      var hasState = "state" in Object(opts) && opts.state !== undefined, state = opts.state;
      if (dest.protocol === "javascript:") return early(exception("The javascript: protocol is not supported", "NotSupportedError"));
      if (hasState) { try { state = host.navClone(state, "navigate"); } catch (e) { return early(e); } }
      var how = opts.history === undefined ? "auto" : String(opts.history);
      if (how !== "auto" && how !== "push" && how !== "replace") throw new TypeError("Failed to execute 'navigate' on 'Navigation': Failed to read the 'history' property from 'NavigationNavigateOptions': The provided value '" + how + "' is not a valid enum value of type NavigationHistoryBehavior.");
      var not = refused("navigate");
      if (not) return early(not);
      if (how === "push" && host.navFirst()) return early(exception("A \"push\" navigation was explicitly requested, but only a \"replace\" navigation is possible while on the initial about:blank document.", "NotSupportedError"));
      var kind = how === "replace" || how === "auto" && (dest.href === location.href || host.navLoading()) ? "replace" : "push";
      var t = tracker(opts.info, state, hasState);
      var r = fireNavigate({ kind: kind, url: dest.href, info: opts.info, state: state, hasState: hasState, tracker: t }), st = ongoing;
      if (r === "" && !host.navDo(kind, dest.href, kind === "replace", undefined, false) && st && st.going && ongoing === st) { ongoing = null; return early(abortErr()); } // (it wasn't to be)
      return { committed: t.committed, finished: t.finished };
    });
    def(Navigation.prototype, "reload", function reload(opts) {
      S(this);
      opts = opts || {};
      var hasState = "state" in Object(opts) && opts.state !== undefined;
      var state = opts.state;
      if (hasState) { try { state = host.navClone(state, "reload"); } catch (e) { return early(e); } }
      var not = refused("reload");
      if (not) return early(not);
      var t = tracker(opts.info, state, hasState);
      var r = fireNavigate({ kind: "reload", url: location.href, info: opts.info, state: state, hasState: hasState, tracker: t });
      if (r === "") host.navDo("reload", "", false, undefined, false);
      return { committed: t.committed, finished: t.finished };
    });
    // refused is why the API can't go anywhere now
    function refused(what) {
      return host.gone() ? exception(what + "() cannot be called when the Window is detached.", "InvalidStateError") :
        host.unloading() ? exception(what + "() cannot be called during unload or beforeunload.", "InvalidStateError") : null;
    }
    function traverse(key, opts) {
      if (host.gone()) return early(refused("traverseTo()/back()/forward"));
      refresh();
      var to = -1;
      entries.forEach(function (e, i) { if (slot.get(e).key === key) to = i; });
      if (to < 0) return early(exception("Invalid key", "InvalidStateError"));
      var not = refused("traverseTo()/back()/forward");
      if (not) return early(not);
      if (to === current) { var c = entries[current]; return { committed: Promise.resolve(c), finished: Promise.resolve(c) }; }
      // (it's told of it as it's to go: a task from now; asked for again
      // till then, it's the same one)
      var t = coming.get(key);
      if (!t) {
        coming.set(key, t = tracker(opts && opts.info, undefined, false));
        host.navDo("ask", to - current, false, key, false);
      }
      return { committed: t.committed, finished: t.finished };
    }
    def(Navigation.prototype, "traverseTo", function traverseTo(key, opts) { S(this); return traverse(String(key), opts); });
    def(Navigation.prototype, "back", function back(opts) {
      S(this); refresh();
      if (current <= 0) return early(exception("Cannot go back", "InvalidStateError"));
      return traverse(slot.get(entries[current - 1]).key, opts);
    });
    def(Navigation.prototype, "forward", function forward(opts) {
      S(this); refresh();
      if (current < 0 || current >= entries.length - 1) return early(exception("Cannot go forward", "InvalidStateError"));
      return traverse(slot.get(entries[current + 1]).key, opts);
    });
    def(g, "navigation", nav);
  })();

  // ---------------------------------------------------------- Popovers --
  // The popover attribute's API: showPopover, hidePopover, togglePopover,
  // beforetoggle (sync) and toggle (a task later, coalesced) events,
  // auto popovers' stack (showing one hides those it isn't nested in),
  // hint popovers', light dismiss (a press outside, Escape), and
  // invokers (popovertarget buttons: host.popHook). Their showing state
  // and top layer place are host.popSet's (:popover-open).
  (function () {
    var HE = g.HTMLElement && g.HTMLElement.prototype;
    if (!HE || !host.popSet) return;
    var autos = [], hints = [], pendingToggle = new WeakMap(), invokers = new WeakMap(), explicitTarget = new WeakMap(), hiding = new WeakSet();
    function popType(el) {
      var a = el.getAttribute("popover");
      if (a === null) return null;
      a = a.toLowerCase();
      return a === "" || a === "auto" ? "auto" : a === "hint" ? "hint" : "manual";
    }
    function showing(el) { return host.popShowing(el); }
    function live(list) { for (var i = list.length - 1; i >= 0; i--) if (!showing(list[i])) list.splice(i, 1); return list; }
    function fail(what, name, msg) { throw new DOMException("Failed to execute '" + what + "' on 'HTMLElement': " + msg, name); }
    // check popover validity: false if it's already in the state asked
    // for; throws if it can't be a popover now (after: a handler has run
    // since it could).
    var handled = " This might have been the result of the \"beforetoggle\" event handler changing the state of this popover.";
    function valid(el, wantShowing, what, doc) {
      var after = doc || wantShowing ? handled : "";
      if (popType(el) === null) fail(what, "NotSupportedError", "Not supported on elements that are not popovers." + after);
      if (showing(el) !== wantShowing) return false;
      if (!el.isConnected) fail(what, "InvalidStateError", "Invalid on disconnected popover elements." + after);
      if (!wantShowing && !el.ownerDocument.defaultView) fail(what, "InvalidStateError", "Invalid for popovers within documents that are not fully active." + after);
      if (doc && el.ownerDocument !== doc) fail(what, "InvalidStateError", "Invalid when the document changes while showing or hiding a popover element." + after);
      if (el.localName === "dialog" && host.isModal(el)) fail(what, "InvalidStateError", "The dialog is already open as a dialog, and therefore cannot be opened as a popover." + after);
      if (g.document.fullscreenElement === el) fail(what, "InvalidStateError", "This element is already in fullscreen mode, and therefore cannot be opened as a popover." + after);
      return true;
    }
    function toggleEvent(type, oldS, newS, cancelable, source) {
      return new g.ToggleEvent(type, { oldState: oldS, newState: newS, cancelable: cancelable, composed: !!source, source: source || null });
    }
    function aim(t) { return t && host.refTarget(t); } // what t stands for, referred to
    // the toggle event: one a task later, with the state before the
    // first of the changes it reports
    // (a dialog's toggles are coalesced apart from its popover's: m)
    function queueToggle(el, oldS, newS, source, m) {
      m = m || pendingToggle;
      var p = m.get(el);
      if (p) { p.newS = newS; p.source = source; return; }
      p = { oldS: oldS, newS: newS, source: source };
      m.set(el, p);
      g.setTimeout(function () {
        if (m.get(el) === p) m.delete(el);
        el.dispatchEvent(toggleEvent("toggle", p.oldS, p.newS, false, p.source));
      }, 0);
    }
    // the nearest showing popover of the type at or above el in the flat
    // tree (an invoker's popover too: a popover it's in is its parent).
    function popAncestor(el, list) {
      for (var n = el; n; ) {
        if (n.nodeType === 1 && list.indexOf(n) >= 0) return n;
        var p = n.assignedSlot || n.parentNode;
        if (p && p.nodeType === 11 && p.host) p = p.host;
        n = p;
      }
      return null;
    }
    function topmostAncestor(el, source, list) {
      var best = -1, cand = [el.parentNode && popAncestorUp(el, list), source && popAncestor(source, list)];
      var inv = invokers.get(el);
      if (inv) cand.push(popAncestor(inv, list));
      cand.forEach(function (c) { var i = c ? list.indexOf(c) : -1; if (i > best) best = i; });
      return best < 0 ? null : list[best];
    }
    function popAncestorUp(el, list) {
      var p = el.assignedSlot || el.parentNode;
      if (p && p.nodeType === 11 && p.host) p = p.host;
      return p ? popAncestor(p, list) : null;
    }
    // hide the popovers in list above (not) endpoint, the last first
    function hideUntil(list, endpoint, fire) {
      live(list);
      while (list.length && list[list.length - 1] !== endpoint) {
        if (endpoint && list.indexOf(endpoint) < 0) return; // (a handler hid it)
        var top = list[list.length - 1];
        hide(top, false, fire, null);
        if (list[list.length - 1] === top) list.pop(); // (being hidden already)
      }
    }
    // under is the auto popover the hints showing are over (the first's
    // ancestor), which takes them with it.
    var under = null;
    function closeHints(fire) { hideUntil(hints, null, fire); under = null; }
    // makeWay hides what isn't el's ancestor (as a dialog opens, or a press
    // lands: at, the popovers it's in).
    function makeWay(hintAnc, autoAnc) {
      if (hintAnc) hideUntil(hints, hintAnc, true); else closeHints(true);
      hideUntil(autos, hintAnc ? under : autoAnc, true);
    }
    function over(n, el) { // (el is n, or n is in it as it's shown)
      for (; n; ) {
        if (n === el) return true;
        var p = n.assignedSlot || n.parentNode;
        n = p && p.nodeType === 11 && p.host ? p.host : p;
      }
      return false;
    }
    function focused() {
      var a = g.document.activeElement;
      while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
      return a;
    }
    // ---- close watchers: what Escape closes, the last opened first. What's
    // opened without the user doing anything since the last goes with it.
    var groups = [], allowed = 1, mayGrow = true, acts = 0;
    function noteActs() {
      var a = host.activations();
      if (a !== acts) { acts = a; if (mayGrow) { allowed++; mayGrow = false; } }
    }
    function cwLive() { groups.forEach(function (gr) { for (var i = gr.length - 1; i >= 0; i--) if (!gr[i].live()) gr.splice(i, 1); }); groups = groups.filter(function (gr) { return gr.length; }); }
    function cwAdd(w) {
      noteActs(); cwLive();
      if (groups.length < allowed) groups.push([w]); else groups[groups.length - 1].push(w);
      mayGrow = true;
      return w;
    }
    function cwDrop(w) { groups.forEach(function (gr) { var i = gr.indexOf(w); if (i >= 0) gr.splice(i, 1); }); groups = groups.filter(function (gr) { return gr.length; }); }
    host.closeHook(function () {
      if (having.length) { having.slice().reverse().forEach(function (a) { loseInterest(a, false); }); return true; }
      noteActs(); cwLive();
      var did = false;
      if (!groups.length) { // (a dialog whose open attribute was just said)
        var d = topOpen();
        if (d && closedBy(d) !== "none") { did = true; requestClose(d); }
      } else {
        var gr = groups[groups.length - 1].slice();
        for (var i = gr.length - 1; i >= 0; i--) {
          if (!gr[i].enabled()) continue;
          did = true;
          var act = g.navigator.userActivation;
          if (!gr[i].request(allowed > groups.length && !!(act && act.hasBeenActive))) break;
        }
      }
      if (allowed > 1) allowed--;
      return did;
    });
    var popWatch = new WeakMap();
    function unwatch(el) { var w = popWatch.get(el); if (w) { popWatch.delete(el); cwDrop(w); } }
    var busy = 0, before = new WeakMap(); // (before: what had the focus)
    function show(el, source, what) {
      if (!valid(el, false, what)) return;
      if (busy) fail(what, "InvalidStateError", "Invalid to show a popover during another show operation");
      var doc = el.ownerDocument, had = null;
      busy++;
      try {
        if (!el.dispatchEvent(toggleEvent("beforetoggle", "closed", "open", true, source))) return;
        if (!valid(el, false, what, doc)) return;
        var type = popType(el), list = null;
        if (type !== "manual") {
          var anc = topmostAncestor(el, source, live(hints));
          if (anc) { // (an auto one in a hint goes with it)
            hideUntil(hints, anc, true);
            list = hints;
          } else {
            var a = topmostAncestor(el, source, live(autos));
            closeHints(true);
            if (type === "auto") { hideUntil(autos, a, true); list = autos; }
            else { under = a; list = hints; }
          }
          if (popType(el) !== type) fail(what, "InvalidStateError", "The popover attribute changed while hiding other popovers.");
          if (!valid(el, false, what, doc)) return;
          if (!autos.length && !hints.length) had = focused();
          list.push(el);
        }
        if (source) invokers.set(el, source); else invokers.delete(el);
        host.popSet(el, true, source || null);
        if (isDialog(el)) dialogFocus(el);
        else {
          var af = el.hasAttribute("autofocus") ? el : host.focusIn(el, true);
          if (af && typeof af.focus === "function") af.focus();
        }
        if (list && showing(el)) popWatch.set(el, cwAdd({
          live: function () { return showing(el); }, enabled: function () { return true; },
          request: function () { hide(el, true, true, null); return true; } }));
        if (had && popType(el) !== null) before.set(el, had);
        queueToggle(el, "closed", "open", source);
      } finally { busy--; }
    }
    // hide hides el, for source (a button, or null); typed: its popover
    // attribute changed (it may have none now).
    function hide(el, focusPrev, fire, source, typed) {
      if (typed ? !showing(el) : !valid(el, true, "hidePopover")) return;
      if (hiding.has(el)) return;
      busy++;
      try {
        if (el === under) closeHints(fire);
        [hints, autos].forEach(function (l) {
          var i = l.indexOf(el);
          if (i < 0) return;
          if (l === autos && under && l.indexOf(under) > i) closeHints(fire);
          hideUntil(l, el, fire);
        });
        if (!showing(el)) return;
        var type = popType(el);
        hiding.add(el);
        try {
          if (fire) el.dispatchEvent(toggleEvent("beforetoggle", "open", "closed", false, source));
        } finally { hiding.delete(el); }
        if (!showing(el)) return;
        var it = having.find(function (a) { return a.target === el; });
        if (it) {
          forget(it);
          if (fire && popType(el) === type && interestIn(it.inv) === el) interestEvent("loseinterest", it, false);
          if (!showing(el)) return;
        }
        drop(el);
        unwatch(el);
        var had = before.get(el);
        before.delete(el);
        invokers.delete(el);
        host.popSet(el, false);
        if (fire) queueToggle(el, "open", "closed", source);
        if (popType(el) === null) pendingToggle.delete(el); // (the next isn't one with it)
        if (focusPrev && had && over(focused(), el) && typeof had.focus === "function") {
          quiet++; // (it doesn't show what it's interested in again)
          try { if (had === g.document.body) focused().blur(); else had.focus({ preventScroll: true }); } finally { quiet--; }
        }
      } finally { busy--; }
    }
    function drop(el) { [autos, hints].forEach(function (l) { var j = l.indexOf(el); if (j >= 0) l.splice(j, 1); }); }
    host.popGone(function (el) {
      unwatch(el);
      if (el === under) closeHints(false);
      [hints, autos].forEach(function (l) {
        var i = l.indexOf(el);
        if (i < 0) return;
        var up = l.splice(i);
        for (var k = up.length - 1; k > 0; k--) {
          if (up[k] === under) closeHints(false);
          if (showing(up[k])) { unwatch(up[k]); invokers.delete(up[k]); before.delete(up[k]); host.popSet(up[k], false); }
        }
      });
    });
    function sourceOf(opts, what) {
      if (opts === undefined || opts === null) return null;
      if (typeof opts !== "object" && typeof opts !== "function") throw new TypeError("Failed to execute '" + what + "' on 'HTMLElement': The provided value is not of type 'ShowPopoverOptions'.");
      var s = opts.source;
      if (s === undefined) return null;
      if (!(s instanceof g.HTMLElement)) throw new TypeError("Failed to execute '" + what + "' on 'HTMLElement': Failed to read the 'source' property from 'ShowPopoverOptions': Failed to convert value to 'HTMLElement'.");
      return s;
    }
    def(HE, "showPopover", function showPopover(opts) { show(this, sourceOf(opts, "showPopover"), "showPopover"); });
    def(HE, "hidePopover", function hidePopover() { hide(this, true, true, null); });
    def(HE, "togglePopover", function togglePopover(opts) {
      var force, source = null;
      if (typeof opts === "boolean") force = opts;
      else if (opts !== undefined && opts !== null && typeof opts === "object") { if (opts.force !== undefined) force = !!opts.force; source = sourceOf(opts, "togglePopover"); }
      var on = showing(this);
      if (on && force !== true) hide(this, true, true, null);
      else if (!on && force !== false) show(this, source, "togglePopover");
      else valid(this, on, "togglePopover");
      return showing(this);
    });
    Object.defineProperty(HE, "popover", { configurable: true, enumerable: true,
      get: function () { return popType(this); },
      set: function (v) { if (v === null || v === undefined) this.removeAttribute("popover"); else this.setAttribute("popover", String(v)); } });
    // an element a script gave as target of another's attribute: one in
    // that one's tree, or a tree that's in (null: neither); undefined if
    // none was given
    // (saying the attribute again takes it back)
    host.popSaid(function (b, name) {
      (name === "commandfor" ? explicitCmdFor : name === "interestfor" ? explicitInterest : explicitTarget).delete(b);
      if (name === "interestfor") uninterest(function (a) { return a.inv === b; });
    });
    function givenTarget(b, m, attr) {
      var t = m.get(b);
      if (!t) return undefined;
      if (b.getAttribute(attr) !== "") { m.delete(b); return undefined; }
      var tw = t.deref();
      for (var r = b.getRootNode(); tw; r = r.host.getRootNode()) {
        if (tw.getRootNode() === r) return tw;
        if (!r.host) return null;
      }
      return undefined;
    }
    // invokers: <button> and <input type=button...>'s popovertarget
    function targetOf(b) {
      var t = givenTarget(b, explicitTarget, "popovertarget");
      if (t !== undefined) return t;
      if (!b.hasAttribute("popovertarget")) return null;
      var r = b.getRootNode(), id = b.getAttribute("popovertarget");
      return r && typeof r.getElementById === "function" ? r.getElementById(id) : null;
    }
    function actionOf(b) {
      var a = (b.getAttribute("popovertargetaction") || "").toLowerCase();
      return a === "show" || a === "hide" ? a : "toggle";
    }
    [g.HTMLButtonElement, g.HTMLInputElement].forEach(function (C) {
      if (!C) return;
      Object.defineProperty(C.prototype, "popoverTargetElement", { configurable: true, enumerable: true,
        get: function () { return targetOf(this); },
        set: function (v) {
          if (v === null || v === undefined) { explicitTarget.delete(this); this.removeAttribute("popovertarget"); return; }
          if (!(v instanceof g.Element)) throw new TypeError("Failed to set the 'popoverTargetElement' property on '" + C.name + "': Failed to convert value to 'Element'.");
          this.setAttribute("popovertarget", ""); explicitTarget.set(this, new WeakRef(v));
        } });
      Object.defineProperty(C.prototype, "popoverTargetAction", { configurable: true, enumerable: true,
        get: function () { return actionOf(this); },
        set: function (v) { this.setAttribute("popovertargetaction", String(v)); } });
    });
    // ---- <dialog>: show, showModal (the top layer, :modal, the rest
    // inert), close and requestClose, returnValue, closedBy, cancel and
    // close events, Escape, <form method=dialog>.
    var DP = g.HTMLDialogElement && g.HTMLDialogElement.prototype, dlgs = new WeakMap(), modals = [], dlgToggle = new WeakMap(), opened = 0;
    function dlg(el) { var x = dlgs.get(el); if (!x) { x = { returnValue: "" }; dlgs.set(el, x); } return x; }
    function isDialog(el) { return el instanceof g.HTMLDialogElement; }
    function dfail(what, msg) { throw new DOMException("Failed to execute '" + what + "' on 'HTMLDialogElement': " + msg, "InvalidStateError"); }
    function dialogFocus(d) {
      var c = d.hasAttribute("autofocus") ? d : host.focusIn(d, true) || host.focusIn(d, false) || d;
      if (typeof c.focus === "function") c.focus();
      var a = focused();
      if (a && a !== g.document.body && a !== c && !over(a, c) && !(d.closest("[inert]") && !host.isModal(d))) a.blur();
    }
    function openDialog(d, modal, what, source) {
      if (d.hasAttribute("open")) {
        if (host.isModal(d) === modal) return;
        dfail(what, modal ? "The dialog is already open as a non-modal dialog, and therefore cannot be opened as a modal dialog." : "The dialog is already open as a modal dialog, and therefore cannot be opened as a non-modal dialog.");
      }
      if (modal && !d.isConnected) dfail(what, "The element is not in a Document.");
      if (modal && !d.ownerDocument.defaultView) dfail(what, "Invalid for dialogs within documents that are not fully active.");
      if (modal && showing(d)) dfail(what, "The dialog is already open as a Popover, and therefore cannot be opened as a modal dialog.");
      if (!d.dispatchEvent(toggleEvent("beforetoggle", "closed", "open", true, source))) return;
      if (d.hasAttribute("open") || modal && (!d.isConnected || showing(d))) return;
      var x = dlg(d);
      d.setAttribute("open", "");
      x.prev = focused();
      x.n = ++opened;
      makeWay(topmostAncestor(d, null, live(hints)), topmostAncestor(d, null, live(autos)));
      if (modal) {
        host.modalSet(d, true);
        modals.push(d);
      }
      if (x.w) cwDrop(x.w);
      if (d.isConnected) x.w = cwAdd({
        live: function () { return d.isConnected && d.hasAttribute("open"); }, enabled: function () { return closedBy(d) !== "none"; },
        request: function (may) { return requestClose(d, undefined, null, may); } });
      queueToggle(d, "closed", "open", source, dlgToggle);
      if (d.isConnected) dialogFocus(d);
    }
    function closeDialog(d, result, source) {
      if (!d.hasAttribute("open")) return;
      d.dispatchEvent(toggleEvent("beforetoggle", "open", "closed", false, source));
      if (!d.hasAttribute("open")) return;
      var x = dlg(d), wasModal = host.isModal(d), ae = focused();
      d.removeAttribute("open");
      if (wasModal) host.modalSet(d, false);
      var i = modals.indexOf(d);
      if (i >= 0) modals.splice(i, 1);
      if (x.w) { cwDrop(x.w); x.w = null; }
      if (result !== undefined) x.returnValue = String(result);
      if (x.prev && (wasModal || over(ae, d)) && x.prev.isConnected && typeof x.prev.focus === "function") { if (x.prev === g.document.body) { if (ae && ae !== x.prev) ae.blur(); } else x.prev.focus({ preventScroll: true }); }
      x.prev = null;
      queueToggle(d, "open", "closed", source, dlgToggle);
      g.setTimeout(function () { d.dispatchEvent(new g.Event("close")); }, 0);
    }
    // (false: a handler wouldn't have it, as it may unless may is false)
    function requestClose(d, result, source, may) {
      var x = dlg(d);
      if (!d.hasAttribute("open") || !d.isConnected || !d.ownerDocument.defaultView || x.asking) return true;
      x.asking = true;
      try { if (!d.dispatchEvent(new g.Event("cancel", { cancelable: may !== false }))) return false; } finally { x.asking = false; }
      closeDialog(d, result, source);
      return true;
    }
    // the last opened of the dialogs open
    function topOpen() {
      var d = null;
      g.document.querySelectorAll("dialog[open]").forEach(function (o) { if (!d || (dlg(o).n || 0) >= (dlg(d).n || 0)) d = o; });
      return d;
    }
    function closedBy(d) {
      var a = (d.getAttribute("closedby") || "").toLowerCase();
      if (a === "any" || a === "closerequest" || a === "none") return a;
      return host.isModal(d) ? "closerequest" : "none";
    }
    if (DP) {
      def(DP, "show", function show() { openDialog(this, false, "show", null); });
      def(DP, "showModal", function showModal() { openDialog(this, true, "showModal", null); });
      def(DP, "close", function close(result) { closeDialog(this, result, null); });
      def(DP, "requestClose", function requestClose_(result) { requestClose(this, result, null); });
      Object.defineProperty(DP, "open", { configurable: true, enumerable: true,
        get: function () { return this.hasAttribute("open"); },
        set: function (v) { if (v) this.setAttribute("open", ""); else this.removeAttribute("open"); } });
      Object.defineProperty(DP, "returnValue", { configurable: true, enumerable: true,
        get: function () { return dlg(this).returnValue; }, set: function (v) { dlg(this).returnValue = String(v); } });
      Object.defineProperty(DP, "closedBy", { configurable: true, enumerable: true,
        get: function () { return closedBy(this); }, set: function (v) { this.setAttribute("closedby", String(v)); } });
    }
    // ---- CloseWatcher
    var watching = new WeakMap();
    function cw(o) { var s = watching.get(o); if (!s) throw new TypeError("Illegal invocation"); return s; }
    function cwOut(s) { s.live = false; cwDrop(s.w); }
    function cwClose(s) { if (!s.live) return; cwOut(s); s.o.dispatchEvent(new Event("close")); }
    function cwRequest(s, may) {
      if (!s.live || s.asking) return true;
      s.asking = true;
      var go;
      try { go = s.o.dispatchEvent(new Event("cancel", { cancelable: may })); } finally { s.asking = false; }
      if (go) cwClose(s);
      return go;
    }
    class CloseWatcher extends g.EventTarget {
      constructor(options) {
        super();
        var s = { o: this, live: true, asking: false }, sig = options && options.signal;
        if (sig !== undefined && !signalOf(sig)) throw new TypeError("Failed to construct 'CloseWatcher': Failed to read the 'signal' property from 'CloseWatcherOptions': Failed to convert value to 'AbortSignal'.");
        watching.set(this, s);
        if (sig && sig.aborted) { s.live = false; return; }
        if (sig) onAbort(sig, function () { cwOut(s); });
        s.w = cwAdd({ live: function () { return s.live; }, enabled: function () { return true; }, request: function (may) { return cwRequest(s, may); } });
      }
      requestClose() { cwRequest(cw(this), true); }
      close() { cwClose(cw(this)); }
      destroy() { cwOut(cw(this)); }
    }
    host.handlerProps(CloseWatcher.prototype, "cancel");
    host.handlerProps(CloseWatcher.prototype, "close");
    def(g, "CloseWatcher", CloseWatcher);

    // ---- invoker commands: commandfor and command on buttons
    var builtins = ["show-modal", "close", "request-close", "toggle-popover", "show-popover", "hide-popover"];
    var explicitCmdFor = new WeakMap();
    function commandOf(b) {
      var a = b.getAttribute("command");
      if (a === null) return "";
      if (a.slice(0, 2) === "--") return a;
      a = a.toLowerCase();
      return builtins.indexOf(a) >= 0 ? a : "";
    }
    function commandForOf(b) {
      var t = givenTarget(b, explicitCmdFor, "commandfor");
      if (t !== undefined) return t;
      if (!b.hasAttribute("commandfor")) return null;
      var r = b.getRootNode(), id = b.getAttribute("commandfor");
      return r && typeof r.getElementById === "function" ? r.getElementById(id) : null;
    }
    if (g.HTMLButtonElement) {
      var BP = g.HTMLButtonElement.prototype;
      Object.defineProperty(BP, "command", { configurable: true, enumerable: true,
        get: function () { return commandOf(this); }, set: function (v) { this.setAttribute("command", String(v)); } });
      Object.defineProperty(BP, "commandForElement", { configurable: true, enumerable: true,
        get: function () { return commandForOf(this); },
        set: function (v) {
          if (v === null || v === undefined) { explicitCmdFor.delete(this); this.removeAttribute("commandfor"); return; }
          if (!(v instanceof g.Element)) throw new TypeError("Failed to set the 'commandForElement' property on 'HTMLButtonElement': Failed to convert value to 'Element'.");
          this.setAttribute("commandfor", ""); explicitCmdFor.set(this, new WeakRef(v));
        } });
    }
    function said(b) { return b.hasAttribute("value") ? b.value : undefined; }
    function runCommand(b) {
      var t = aim(commandForOf(b)), cmd = commandOf(b);
      if (!t || !cmd) return false;
      if (!b.isConnected) return true;
      if (cmd.slice(0, 2) !== "--") {
        // (a dialog's command to anything else does nothing)
        var pop = cmd.indexOf("popover") > 0;
        if (!pop && !isDialog(t) || !(t instanceof g.HTMLElement)) return true;
      }
      if (!t.dispatchEvent(new g.CommandEvent("command", { composed: true, cancelable: true, command: cmd, source: b }))) return true;
      if (pop && (popType(t) === null || cmd === "show-popover" && showing(t) || cmd === "hide-popover" && !showing(t))) return true;
      if (cmd === "show-modal" && (t.hasAttribute("open") || showing(t))) return true;
      switch (cmd) {
        case "show-modal": openDialog(t, true, "showModal", b); break;
        case "close": closeDialog(t, said(b), b); break;
        case "request-close": requestClose(t, said(b), b); break;
        case "toggle-popover": if (showing(t)) hide(t, true, true, b); else show(t, b, "showPopover"); break;
        case "show-popover": show(t, b, "showPopover"); break;
        case "hide-popover": hide(t, true, true, b); break;
      }
      return true;
    }

    host.popTyped(function (el) { hide(el, true, true, null, true); });
    host.popHook(function (b, kind, submitter) {
      if (kind === "dialog") {
        var d = b.closest("dialog");
        if (d && d.hasAttribute("open")) closeDialog(d, submitter ? said(submitter) : undefined);
        return true;
      }
      if (b.matches(":disabled")) return false;
      if (b.localName === "button" && (b.hasAttribute("commandfor") || explicitCmdFor.has(b))) {
        // (a button that submits or resets its form does that instead;
        // one of a form that doesn't say what it does, nothing)
        if (b.form && (b.getAttribute("type") || "").toLowerCase() !== "button") return false;
        return runCommand(b);
      }
      if (b.localName === "input" && b.type !== "button" && b.form) return false;
      var t = aim(targetOf(b));
      if (!t || popType(t) === null) return false;
      var on = showing(t), a = actionOf(b);
      if (on && a !== "show") hide(t, true, true, b);
      else if (!on && a !== "hide" && t.isConnected) show(t, b, "showPopover");
      return true;
    });
    // ---- interestfor: what the pointer or the focus is on for a while
    // (interest-delay) has interest in its target, till both have been left
    // for a while. A popover's shown for as long.
    var explicitInterest = new WeakMap(), having = [], coming = [], quiet = 0;
    function mayInterest(b) { // a button, or a link
      if (b.nodeType !== 1 || !b.hasAttribute("interestfor")) return false;
      if (b instanceof g.HTMLButtonElement) return !b.matches(":disabled");
      return b.matches(":any-link") && (b instanceof g.HTMLAnchorElement || b instanceof g.HTMLAreaElement || b instanceof g.SVGAElement);
    }
    function interestForOf(b) {
      var t = givenTarget(b, explicitInterest, "interestfor");
      if (t !== undefined) return t;
      if (!b.hasAttribute("interestfor")) return null;
      var r = b.getRootNode(), id = b.getAttribute("interestfor");
      return r && typeof r.getElementById === "function" ? r.getElementById(id) : null;
    }
    // interestIn is what b can have interest in now.
    function interestIn(b) { var t = mayInterest(b) && b.isConnected ? aim(interestForOf(b)) : null; return t && t.isConnected ? t : null; }
    ["HTMLButtonElement", "HTMLAnchorElement", "HTMLAreaElement", "SVGAElement"].forEach(function (c) {
      if (!g[c]) return;
      Object.defineProperty(g[c].prototype, "interestForElement", { configurable: true, enumerable: true,
        get: function () { return interestForOf(this); },
        set: function (v) {
          if (v === null || v === undefined) { explicitInterest.delete(this); this.removeAttribute("interestfor"); return; }
          if (!(v instanceof g.Element)) throw new TypeError("Failed to set the 'interestForElement' property on '" + c + "': Failed to convert value to 'Element'.");
          this.setAttribute("interestfor", ""); explicitInterest.set(this, new WeakRef(v));
        } });
    });
    function interestDelay(b, end) { // in ms
      var v = g.getComputedStyle(b).getPropertyValue(end ? "interest-delay-end" : "interest-delay-start"), n = parseFloat(v);
      return n >= 0 ? n * 1000 : end ? 150 : 250;
    }
    function after(ms, f) { if (ms > 0) return g.setTimeout(f, ms); f(); return 0; }
    function interestEvent(type, a, may) {
      return host.fireTrusted(a.target, new g.InterestEvent(type, { source: a.inv, cancelable: may, composed: true }));
    }
    function forget(a) {
      g.clearTimeout(a.t);
      var i = having.indexOf(a);
      if (i >= 0) { having.splice(i, 1); host.interestSet(a.inv, a.target, false); }
    }
    // uninterest forgets those that are which, telling nobody.
    function uninterest(which) {
      having.filter(which).forEach(forget);
      coming = coming.filter(function (a) { if (which(a)) { g.clearTimeout(a.t); return false; } return true; });
    }
    function gainInterest(a) {
      coming = coming.filter(function (b) { return b !== a; });
      if (interestIn(a.inv) !== a.target) return;
      having.filter(function (b) { return b.target === a.target; }).forEach(function (b) { loseInterest(b, true); forget(b); });
      if (!interestEvent("interest", a, true) || interestIn(a.inv) !== a.target) return;
      if (having.some(function (b) { return b.target === a.target; })) return; // (a handler's doing)
      having.push(a);
      host.interestSet(a.inv, a.target, true);
      if (popType(a.target) !== null && !showing(a.target)) {
        try { show(a.target, a.inv, "showPopover"); } catch (e) { }
        a.shown = showing(a.target);
      }
    }
    // loseInterest: may says whether a handler can have it stay.
    function loseInterest(a, may) {
      g.clearTimeout(a.t);
      a.t = 0;
      if (having.indexOf(a) < 0) return;
      if (interestIn(a.inv) !== a.target) { forget(a); return; }
      if (!interestEvent("loseinterest", a, may) && may || having.indexOf(a) < 0) return;
      forget(a);
      if (a.shown && showing(a.target)) hide(a.target, true, true, a.inv);
    }
    // around is el and what it's in, and what shows what that's in.
    function around(el) {
      for (var out = [], n = el; n; ) {
        if (n.nodeType === 1 && out.indexOf(n) < 0) {
          out.push(n);
          having.forEach(function (a) { if (a.target === n && out.indexOf(a.inv) < 0) out = out.concat(around(a.inv)); });
        }
        var p = n.assignedSlot || n.parentNode;
        n = p && p.nodeType === 11 && p.host ? p.host : p;
      }
      return out;
    }
    host.interestHook(function (kind, old, el) {
      if (kind === "gone") { uninterest(function (a) { return !a.inv.isConnected || !a.target.isConnected; }); return; }
      var to = around(el), was = having.length ? around(old) : [];
      coming = coming.filter(function (a) {
        if (a.kind !== kind || to.indexOf(a.inv) >= 0) return true;
        g.clearTimeout(a.t);
        return false;
      });
      having.slice().reverse().forEach(function (a) {
        if (to.indexOf(a.inv) >= 0 || to.indexOf(a.target) >= 0) { g.clearTimeout(a.t); a.t = 0; }
        else if (!a.t && (was.indexOf(a.inv) >= 0 || was.indexOf(a.target) >= 0)) a.t = after(interestDelay(a.inv, true), function () { loseInterest(a, true); });
      });
      if (quiet) return;
      for (var n = el; n && !mayInterest(n); ) {
        var p = n.assignedSlot || n.parentNode;
        n = p && p.nodeType === 11 && p.host ? p.host : p;
      }
      var t = n && interestIn(n);
      if (!t || having.concat(coming).some(function (a) { return a.inv === n; })) return;
      var a = { inv: n, target: t, kind: kind, t: 0, shown: false };
      coming.push(a);
      a.t = after(interestDelay(n, false), function () { a.t = 0; gainInterest(a); });
    });
    // light dismiss: a click (pressed and let go in the same one, or none)
    // hides the popovers over the one it's in, or whose invoker it's on,
    // and closes the last dialog opened, if it isn't in it and that says so.
    function popButton(b) { // the popover it shows or hides, if it does
      if (b.matches(":disabled") || b.form && b.type !== "button") return null;
      if (b.localName === "button" && b.hasAttribute("commandfor") && b.form && (b.getAttribute("type") || "").toLowerCase() !== "button") return null;
      if (b.localName === "button" && b.hasAttribute("commandfor")) return /popover$/.test(commandOf(b)) ? aim(commandForOf(b)) : null;
      return b.localName === "button" || /^(button|submit|reset|image)$/.test(b.type) ? aim(targetOf(b)) : null;
    }
    function clickedPopover(t) {
      var all = live(autos).concat(live(hints)), a = popAncestor(t, all), best = a ? all.indexOf(a) : -1;
      for (var n = t; n; ) {
        if (n.nodeType === 1 && (n.localName === "button" || n.localName === "input")) {
          var to = popButton(n);
          if (to) { best = Math.max(best, all.indexOf(to)); break; }
        }
        var p = n.assignedSlot || n.parentNode;
        n = p && p.nodeType === 11 && p.host ? p.host : p;
      }
      return best < 0 ? null : all[best];
    }
    function clickedDialog(ev, t) {
      if (isDialog(t) && t.hasAttribute("open") && host.isModal(t)) {
        var r = t.getBoundingClientRect(); // (outside it: its backdrop)
        if (ev.clientX < r.left || ev.clientX > r.right || ev.clientY < r.top || ev.clientY > r.bottom) return null;
      }
      for (var n = t; n; ) {
        if (isDialog(n) && n.hasAttribute("open")) return n;
        var p = n.assignedSlot || n.parentNode;
        n = p && p.nodeType === 11 && p.host ? p.host : p;
      }
      return null;
    }
    var pressed = null;
    g.addEventListener("pointerdown", function (ev) {
      if (!ev.isTrusted) return;
      var t = ev.composedPath ? ev.composedPath()[0] : ev.target;
      pressed = { pop: clickedPopover(t), dlg: clickedDialog(ev, t), on: t };
    }, true);
    // (a context menu's press isn't one, nor is one on what it removed)
    g.addEventListener("contextmenu", function (ev) { if (ev.isTrusted) pressed = null; }, true);
    g.addEventListener("pointerup", function (ev) {
      var was = pressed;
      if (!ev.isTrusted || !was) return;
      pressed = null;
      if (!was.on.isConnected) return;
      var t = ev.composedPath ? ev.composedPath()[0] : ev.target, d = clickedDialog(ev, t);
      if (autos.length || hints.length) {
        var p = clickedPopover(t);
        if (p === was.pop) makeWay(p && hints.indexOf(p) >= 0 ? p : null, p);
      }
      if (d !== was.dlg) return;
      var top = topOpen();
      if (top && top !== d && closedBy(top) === "any") requestClose(top);
    }, true);
  })();

  // ------------------------------------------------- checkVisibility --
  // Element.checkVisibility(): false without a box (display: none here
  // or above, display: contents), under content-visibility: hidden (or
  // auto, skipped, if asked), and if asked, at opacity 0 here or above or
  // not visibility: visible.
  function offscreen(el) { // (content-visibility: auto skips its content then)
    var r = el.getBoundingClientRect();
    return r.bottom < 0 || r.right < 0 || r.top > g.innerHeight || r.left > g.innerWidth;
  }
  if (g.Element && g.Element.prototype) def(g.Element.prototype, "checkVisibility", function checkVisibility(opts) {
    opts = opts || {};
    if (!this.isConnected) return false;
    var cs = getComputedStyle(this);
    if (cs.display === "none" || cs.display === "contents" || host.unslotted(this)) return false;
    var op = opts.opacityProperty || opts.checkOpacity, vis = opts.visibilityProperty || opts.checkVisibilityCSS;
    for (var n = this, first = true; n && n.nodeType === 1; first = false) {
      var s = first ? cs : getComputedStyle(n);
      if (!first && s.display === "none") return false;
      var cv = s.contentVisibility;
      if (!first && (cv === "hidden" || opts.contentVisibilityAuto && cv === "auto" && offscreen(n))) return false;
      if (op && s.opacity === "0") return false;
      var p = n.parentNode;
      // (a details' content, all but its summary, is in its
      // ::details-content: hidden while it's closed)
      if (p && p.localName === "details" && p.namespaceURI === "http://www.w3.org/1999/xhtml" && !(n.localName === "summary" && p.querySelector(":scope > summary") === n)) {
        var dc = getComputedStyle(p, "::details-content");
        if (dc.display === "none" || dc.contentVisibility === "hidden" || op && dc.opacity === "0") return false;
      }
      // (a drop-down's options are in its picker)
      if (p && p.localName === "select" && p.namespaceURI === "http://www.w3.org/1999/xhtml" && p.type === "select-one" && !(p.size > 1) &&
        !(n.localName === "button" && p.firstElementChild === n) && getComputedStyle(p, "::picker(select)").display === "none") return false;
      n = p && p.nodeType === 11 && p.host ? p.host : n.assignedSlot || p;
    }
    if (vis && cs.visibility !== "visible") return false;
    return true;
  });

  // ------------------------------------------ document.all, lastModified --
  var documentMade = null;
  // document.all: every element, by index or id/name, callable, and
  // [[IsHTMLDDA]] (typeof "undefined", falsy, == null) as browsers have
  // it, so old "if (document.all)" checks take the standard path.
  function HTMLAllCollection() { throw new TypeError("Illegal constructor"); }
  (function () {
    var P = HTMLAllCollection.prototype, alls = new WeakMap();
    var named = { a: 1, button: 1, embed: 1, form: 1, frame: 1, frameset: 1, iframe: 1, img: 1, input: 1, map: 1, meta: 1, object: 1, select: 1, textarea: 1 };
    function list(c) { return c[$$list]; }
    function byName(els, k) {
      var out = [];
      if (k === "") return out;
      for (var i = 0; i < els.length; i++) {
        var e = els[i];
        if (e.id === k || named[e.localName] && e.getAttribute("name") === k) out.push(e);
      }
      return out;
    }
    function find(c, k) {
      if (k === undefined) return null;
      k = String(k);
      var els = list(c);
      if (/^(0|[1-9][0-9]*)$/.test(k) && Number(k) < 4294967295) return els[k] || null;
      var m = byName(els, k);
      return m.length === 0 ? null : m.length === 1 ? m[0] : m;
    }
    Object.defineProperty(P, "length", { configurable: true, enumerable: true, get: function () { return list(this).length; } });
    P.item = function item() { return arguments.length ? find(this, arguments[0]) : null; };
    P.namedItem = function namedItem(k) {
      if (!arguments.length) throw new TypeError("1 argument required, but only 0 present.");
      var m = byName(list(this), String(k));
      return m.length === 0 ? null : m.length === 1 ? m[0] : m;
    };
    P[Symbol.iterator] = Array.prototype.values;
    Object.defineProperty(P, Symbol.toStringTag, { value: "HTMLAllCollection", configurable: true });
    def(g, "HTMLAllCollection", HTMLAllCollection);
    function allOf(doc) {
      var c = alls.get(doc);
      if (c) return c;
      var target = (...a) => find(c, a[0]); // (not a constructor: new document.all() throws)
      Object.setPrototypeOf(target, P);
      delete target.length; delete target.name; // (the collection's, not a function's)
      target[$$list] = doc.getElementsByTagName("*");
      c = new Proxy(target, {
        get: function (t, k, r) {
          if (typeof k === "string" && !(k in P) && !(k in Object.prototype)) { var v = find(t, k); if (v !== null || /^(0|[1-9][0-9]*)$/.test(k)) return v === null ? undefined : v; }
          return Reflect.get(t, k, r);
        },
        has: function (t, k) { return typeof k === "string" && find(t, k) !== null || Reflect.has(t, k); },
      });
      host.markDDA(c);
      alls.set(doc, c);
      return c;
    }
    if (g.Document && g.Document.prototype) Object.defineProperty(g.Document.prototype, "all", { configurable: true, enumerable: true, get: function () { return allOf(this); } });
    // lastModified: the Last-Modified header's, or now, as browsers give
    // it (MM/DD/YYYY hh:mm:ss, local time).
    var made = documentMade = new WeakMap();
    function two(n) { return (n < 10 ? "0" : "") + n; }
    if (g.Document && g.Document.prototype) Object.defineProperty(g.Document.prototype, "lastModified", { configurable: true, enumerable: true, get: function () {
      var d = made.get(this), said = d ? "" : this === g.document && host.lastModified();
      if (!d) d = said && Date.parse(said) ? new Date(said) : new Date();
      return two(d.getMonth() + 1) + "/" + two(d.getDate()) + "/" + d.getFullYear() + " " + two(d.getHours()) + ":" + two(d.getMinutes()) + ":" + two(d.getSeconds());
    } });
  })();

  // ------------------------------------------------------------ XPath --
  // document.evaluate and XPathEvaluator: the expression compiled and
  // run by the host (internal/xpath), its namespace prefixes resolved
  // when it's made (as Blink's are), its result an XPathResult.
  if (host.xpathCompile && g.Document && g.Document.prototype) {
    var $$xexpr = host.priv("xexpr"), $$xns = host.priv("xns"), $$xres = host.priv("xres");
    var xpathTypes = ["ANY_TYPE", "NUMBER_TYPE", "STRING_TYPE", "BOOLEAN_TYPE", "UNORDERED_NODE_ITERATOR_TYPE", "ORDERED_NODE_ITERATOR_TYPE",
      "UNORDERED_NODE_SNAPSHOT_TYPE", "ORDERED_NODE_SNAPSHOT_TYPE", "ANY_UNORDERED_NODE_TYPE", "FIRST_ORDERED_NODE_TYPE"];
    var xpathKey = {};
    function isNodeLike(n) { return n !== null && typeof n === "object" && typeof n.nodeType === "number"; }
    // compileXPath is an XPathExpression of s, its prefixes resolved by
    // resolver (a function, or an object with lookupNamespaceURI)
    function compileXPath(s, resolver) {
      if (resolver !== undefined && resolver !== null && typeof resolver !== "object" && typeof resolver !== "function")
        throw new TypeError("parameter 3 is not of type 'Object'.");
      var c = host.xpathCompile(String(s)), ns = Object.create(null), prefixes = c[1];
      for (var i = 0; i < prefixes.length; i++) {
        var uri = null;
        if (resolver !== undefined && resolver !== null) {
          // (a callback interface: what goes wrong is reported, and the
          // prefix is unresolved)
          try {
            var f = typeof resolver === "function" ? resolver : resolver.lookupNamespaceURI;
            if (typeof f !== "function") throw new TypeError("Failed to execute 'lookupNamespaceURI' on 'XPathNSResolver': The provided callback is not callable.");
            uri = f.call(typeof resolver === "function" ? undefined : resolver, prefixes[i]);
            if (uri !== null && uri !== undefined) uri = `${uri}`;
          } catch (e) { uri = null; g.reportError(e); }
        }
        if (uri === null || uri === undefined) throw new DOMException(host.failMsg("The string '" + String(s) + "' contains unresolvable namespaces."), "NamespaceError");
        ns[prefixes[i]] = uri;
      }
      var x = Object.create(XPathExpression.prototype);
      x[$$xexpr] = c[0];
      x[$$xns] = ns;
      return x;
    }
    function runXPath(x, node, type) {
      if (!isNodeLike(node)) throw new TypeError("parameter 1 is not of type 'Node'.");
      type = (Number(type) >>> 0) & 0xffff;
      if (type > 9) type = 0;
      var r = host.xpathRun(x[$$xexpr], node, x[$$xns]), kind = r[0], as = r[1], nodes = r[2];
      if (type === 0) type = kind === "number" ? 1 : kind === "string" ? 2 : kind === "boolean" ? 3 : 4;
      if (type >= 4 && kind !== "nodes") throw new TypeError("The result is not a node set, and therefore cannot be converted to the desired type.");
      var res = Object.create(XPathResult.prototype);
      res[$$xres] = { type: type, str: as[0], num: as[1], bool: as[2], nodes: type >= 4 ? Array.prototype.slice.call(nodes) : [], i: 0,
        node: node, version: type === 4 || type === 5 ? host.xpathVersion(node) : 0 };
      return res;
    }
    function XPathResult() { throw new TypeError("Illegal constructor"); }
    function XPathExpression() { throw new TypeError("Illegal constructor"); }
    function XPathEvaluator() {
      if (!new.target) throw new TypeError("Failed to construct 'XPathEvaluator': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    }
    xpathTypes.forEach(function (k, i) {
      Object.defineProperty(XPathResult, k, { value: i, enumerable: true });
    });
    function resOf(r, what) {
      var st = r && r[$$xres];
      if (!st) throw new TypeError("Illegal invocation");
      return st;
    }
    function resGetter(name, f) {
      Object.defineProperty(XPathResult.prototype, name, { get: { ["get " + name]: function () { return f(resOf(this), name); } }["get " + name], enumerable: true, configurable: true });
    }
    function notType(name, what) { return new TypeError("Failed to read the '" + name + "' property from 'XPathResult': The result type is not " + what + "."); }
    resGetter("resultType", function (st) { return st.type; });
    resGetter("numberValue", function (st, n) { if (st.type !== 1) throw notType(n, "a number"); return st.num; });
    resGetter("stringValue", function (st, n) { if (st.type !== 2) throw notType(n, "a string"); return st.str; });
    resGetter("booleanValue", function (st, n) { if (st.type !== 3) throw notType(n, "a boolean"); return st.bool; });
    resGetter("singleNodeValue", function (st, n) { if (st.type !== 8 && st.type !== 9) throw notType(n, "a single node"); return st.nodes.length ? st.nodes[0] : null; });
    resGetter("invalidIteratorState", function (st) { return (st.type === 4 || st.type === 5) && host.xpathVersion(st.node) !== st.version; });
    resGetter("snapshotLength", function (st, n) { if (st.type !== 6 && st.type !== 7) throw notType(n, "a snapshot"); return st.nodes.length; });
    xpathTypes.forEach(function (k, i) {
      Object.defineProperty(XPathResult.prototype, k, { value: i, enumerable: true });
    });
    def(XPathResult.prototype, "iterateNext", function iterateNext() {
      var st = resOf(this);
      if (st.type !== 4 && st.type !== 5) throw new TypeError("The result type is not an iterator.");
      if (host.xpathVersion(st.node) !== st.version) throw new DOMException(host.failMsg("The document has mutated since the result was returned."), "InvalidStateError");
      return st.i < st.nodes.length ? st.nodes[st.i++] : null;
    });
    def(XPathResult.prototype, "snapshotItem", function snapshotItem(i) {
      var st = resOf(this);
      if (st.type !== 6 && st.type !== 7) throw new TypeError("The result type is not a snapshot.");
      i = Number(i) >>> 0;
      return i < st.nodes.length ? st.nodes[i] : null;
    });
    Object.defineProperty(XPathResult.prototype, Symbol.toStringTag, { value: "XPathResult", configurable: true });
    def(XPathExpression.prototype, "evaluate", function evaluate(contextNode, type, result) {
      if (!this || !this[$$xexpr]) throw new TypeError("Illegal invocation");
      return runXPath(this, contextNode, type);
    });
    Object.defineProperty(XPathExpression.prototype, Symbol.toStringTag, { value: "XPathExpression", configurable: true });
    // (Document's and XPathEvaluator's, the XPathEvaluatorBase mixin)
    function evaluatorBase(proto, own) {
      def(proto, "createExpression", function createExpression(expression, resolver) {
        if (own) { var G = otherRealm(this); if (G) return G.Document.prototype.createExpression.apply(this, arguments); }
        return compileXPath(expression, resolver);
      });
      def(proto, "createNSResolver", function createNSResolver(nodeResolver) { return nodeResolver; });
      def(proto, "evaluate", function evaluate(expression, contextNode, resolver, type, result) {
        if (own) { var G = otherRealm(this); if (G) return G.Document.prototype.evaluate.apply(this, arguments); }
        var x = compileXPath(expression, resolver);
        if (!isNodeLike(contextNode)) throw new TypeError("parameter 2 is not of type 'Node'.");
        return runXPath(x, contextNode, type);
      });
    }
    evaluatorBase(XPathEvaluator.prototype, false);
    evaluatorBase(g.Document.prototype, true);
    Object.defineProperty(XPathEvaluator.prototype, Symbol.toStringTag, { value: "XPathEvaluator", configurable: true });
    [XPathResult, XPathExpression, XPathEvaluator].forEach(function (C) {
      delete C.prototype.constructor; // (its own keys in Blink's order: constructor last)
      def(C.prototype, "constructor", C);
      def(g, C.name, C);
    });
  }

  // ------------------------------------------------------ DOMException --
  // Its name, message and code are its interface's (with the legacy
  // codes as constants); its stack is its own, as V8 gives one.
  var excs = new WeakMap();
  var excCodes = { IndexSizeError: 1, DOMStringSizeError: 2, HierarchyRequestError: 3, WrongDocumentError: 4,
    InvalidCharacterError: 5, NoDataAllowedError: 6, NoModificationAllowedError: 7, NotFoundError: 8, NotSupportedError: 9,
    InUseAttributeError: 10, InvalidStateError: 11, SyntaxError: 12, InvalidModificationError: 13, NamespaceError: 14,
    InvalidAccessError: 15, ValidationError: 16, TypeMismatchError: 17, SecurityError: 18, NetworkError: 19, AbortError: 20,
    URLMismatchError: 21, QuotaExceededError: 22, TimeoutError: 23, InvalidNodeTypeError: 24, DataCloneError: 25 };
  function DOMException(message, name) {
    if (!new.target) throw new TypeError("Failed to construct 'DOMException': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    excInit(this, message, name);
  }
  function excInit(o, message, name) {
    var x = { message: message === undefined ? "" : host.failMsg(String(message)), name: name === undefined ? "Error" : String(name) };
    excs.set(o, x);
    if (host.markError) host.markError(o);
    var st = new Error(x.message).stack;
    if (typeof st === "string") {
      var nl = st.indexOf("\n");
      Object.defineProperty(o, "stack", { value: x.name + (x.message ? ": " + x.message : "") + (nl < 0 ? "" : st.slice(nl)), writable: true, configurable: true });
    }
  }
  // exception: a DOMException with a message as it is (new DOMException in
  // a binding gets what failed before it).
  // runnable throws, as browsers do, if f is a callback of a window that's
  // gone. (The error says which operation of the page's was to run it.)
  function runnable(f) {
    if (host.lapsed && host.lapsed(f)) throw new Error("The provided callback is no longer runnable.");
  }
  function exception(message, name, stack) {
    var o = Object.create(DOMException.prototype);
    excs.set(o, { message: message, name: name });
    if (host.markError) host.markError(o);
    Object.defineProperty(o, "stack", { value: stack === undefined ? name + ": " + message : stack, writable: true, configurable: true });
    return o;
  }
  if (host.excMaker) host.excMaker(exception, DOMException);
  host.bareException = exception;
  function excOf(o) { var x = excs.get(o); if (!x) throw new TypeError("Illegal invocation"); return x; }
  DOMException.prototype = Object.create(Error.prototype, { constructor: { value: DOMException, writable: true, configurable: true } });
  Object.defineProperty(DOMException.prototype, "name", { get: function name() { return excOf(this).name; }, enumerable: true, configurable: true });
  Object.defineProperty(DOMException.prototype, "message", { get: function message() { return excOf(this).message; }, enumerable: true, configurable: true });
  Object.defineProperty(DOMException.prototype, "code", { get: function code() { return excCodes[excOf(this).name] || 0; }, enumerable: true, configurable: true });
  ["INDEX_SIZE_ERR", "DOMSTRING_SIZE_ERR", "HIERARCHY_REQUEST_ERR", "WRONG_DOCUMENT_ERR", "INVALID_CHARACTER_ERR",
   "NO_DATA_ALLOWED_ERR", "NO_MODIFICATION_ALLOWED_ERR", "NOT_FOUND_ERR", "NOT_SUPPORTED_ERR", "INUSE_ATTRIBUTE_ERR",
   "INVALID_STATE_ERR", "SYNTAX_ERR", "INVALID_MODIFICATION_ERR", "NAMESPACE_ERR", "INVALID_ACCESS_ERR", "VALIDATION_ERR",
   "TYPE_MISMATCH_ERR", "SECURITY_ERR", "NETWORK_ERR", "ABORT_ERR", "URL_MISMATCH_ERR", "QUOTA_EXCEEDED_ERR",
   "TIMEOUT_ERR", "INVALID_NODE_TYPE_ERR", "DATA_CLONE_ERR"].forEach(function (k, i) {
    Object.defineProperty(DOMException, k, { value: i + 1, enumerable: true });
    Object.defineProperty(DOMException.prototype, k, { value: i + 1, enumerable: true });
  });
  def(g, "DOMException", DOMException);
  // QuotaExceededError is a DOMException of its own, with what was asked
  // for and what there is, where that's known.
  function QuotaExceededError(message, options) {
    if (!new.target) throw new TypeError("Failed to construct 'QuotaExceededError': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (options !== undefined && options !== null && typeof options !== "object" && typeof options !== "function") throw new TypeError("Failed to construct 'QuotaExceededError': The provided value is not of type 'QuotaExceededErrorOptions'.");
    function num(k) {
      var v = options === undefined || options === null ? undefined : options[k];
      if (v === undefined) return null;
      v = Number(v);
      if (!isFinite(v)) throw new TypeError("Failed to construct 'QuotaExceededError': Failed to read the '" + k + "' property from 'QuotaExceededErrorOptions': The provided double value is non-finite.");
      return v;
    }
    var quota = num("quota"), requested = num("requested");
    excInit(this, message, "QuotaExceededError");
    var x = excs.get(this);
    x.quota = quota;
    x.requested = requested;
  }
  Object.setPrototypeOf(QuotaExceededError, DOMException);
  QuotaExceededError.prototype = Object.create(DOMException.prototype);
  ["quota", "requested"].forEach(function (k) {
    var get = { get [k]() { var x = excs.get(this); if (!x || !("quota" in x)) throw new TypeError("Illegal invocation"); return x[k]; } };
    Object.defineProperty(QuotaExceededError.prototype, k, { get: Object.getOwnPropertyDescriptor(get, k).get, enumerable: true, configurable: true });
  });
  Object.defineProperty(QuotaExceededError.prototype, "constructor", { value: QuotaExceededError, writable: true, configurable: true });
  Object.defineProperty(QuotaExceededError.prototype, Symbol.toStringTag, { value: "QuotaExceededError", configurable: true });
  Object.defineProperty(QuotaExceededError, "prototype", { writable: false });
  Object.defineProperty(QuotaExceededError, "length", { value: 0, configurable: true });
  def(g, "QuotaExceededError", QuotaExceededError);
  // (what's isolated from other origins may share memory: nothing is, here)
  Object.defineProperty(g, "crossOriginIsolated", { get: Object.getOwnPropertyDescriptor({ get crossOriginIsolated() { return false; } }, "crossOriginIsolated").get, enumerable: true, configurable: true });
  if (host.cloneKit) host.cloneKit("QuotaExceededError", QuotaExceededError, function (o) {
    var x = excs.get(o);
    return x && [x.message, x.quota, x.requested, o.stack];
  }, function (message, quota, requested, stack) {
    var o = Object.create(QuotaExceededError.prototype);
    excs.set(o, { message: message, name: "QuotaExceededError", quota: quota, requested: requested });
    host.markError(o);
    Object.defineProperty(o, "stack", { value: stack, writable: true, configurable: true });
    return o;
  });

  // ---------------------------------------------------------- encoders --
  // (The classes as WebIDL makes interfaces: attributes are getters on
  // the prototype, checking what they're called on; operations' lengths
  // count their required arguments.)
  var $$tenc = host.priv("tenc"), $$tdec = host.priv("tdec");
  function illegal() { return new TypeError("Illegal invocation"); }
  // Promise rejections nothing caught (and ones caught later): told of
  // at the global as PromiseRejectionEvents.
  if (host.rejectionHook && g.PromiseRejectionEvent) host.rejectionHook(function (p, reason, type) {
    if (!g.PromiseRejectionEvent) return true; // (a worklet's scope hears of none)
    return g.dispatchEvent(new g.PromiseRejectionEvent(type, { promise: p, reason: reason, cancelable: type === "unhandledrejection" }));
  });
  // View transitions: startViewTransition (on documents, and scoped to an
  // element), ViewTransition and its promises, its types (a setlike),
  // document.activeViewTransition. The old state is the frame painted at
  // the next rendering opportunity (host.vtCapture); it's shown while the
  // update runs, then its named elements move and fade into the new
  // state's (host.vtAnimate).
  (function () {
    var Doc = g.Document && g.Document.prototype, El = g.Element && g.Element.prototype;
    if (!Doc || !host.vtCapture) return;
    var illegal = function () { throw new TypeError("Illegal constructor"); };
    var active = null, priv = new WeakMap();
    // attr defines an attribute as WebIDL names its functions; one that's
    // a promise rejects, called on something else.
    function attr(P, name, get, set, promise) {
      var g1 = promise ? function () { try { return get.call(this); } catch (e) { return Promise.reject(e); } } : get;
      Object.defineProperty(g1, "name", { value: "get " + name, configurable: true });
      if (set) Object.defineProperty(set, "name", { value: "set " + name, configurable: true });
      Object.defineProperty(P, name, { configurable: true, enumerable: true, get: g1, set: set });
    }
    function settle() {
      var r = {}; r.promise = new Promise(function (res, rej) { r.resolve = res; r.reject = rej; }); return r;
    }
    // ViewTransitionTypeSet: a setlike of strings.
    function ViewTransitionTypeSet() { illegal(); }
    def(g, "ViewTransitionTypeSet", ViewTransitionTypeSet);
    var typesOf = new WeakMap();
    function typeSet(vt, list) {
      var t = Object.create(ViewTransitionTypeSet.prototype), set = new Set();
      (list || []).forEach(function (x) { set.add(String(x)); });
      typesOf.set(t, { set: set, vt: vt });
      return t;
    }
    function tset(t) { var d = typesOf.get(t); if (!d) throw new TypeError("Illegal invocation"); return d; }
    function typesChanged(d) { var st = priv.get(d.vt); if (st && active === d.vt) host.vtSet(st.root, true, Array.from(d.set).join("\n")); }
    var TP = ViewTransitionTypeSet.prototype;
    Object.defineProperty(ViewTransitionTypeSet, "prototype", { writable: false });
    attr(TP, "size", function () { return tset(this).set.size; });
    def(TP, "has", function has(v) { return tset(this).set.has(String(v)); });
    def(TP, "add", function add(v) { var d = tset(this); d.set.add(String(v)); typesChanged(d); return this; });
    def(TP, "delete", function (v) { var d = tset(this), r = d.set.delete(String(v)); typesChanged(d); return r; });
    def(TP, "clear", function clear() { var d = tset(this); d.set.clear(); typesChanged(d); });
    def(TP, "forEach", function forEach(cb, self) { var t = this; tset(t).set.forEach(function (v) { cb.call(self, v, v, t); }); });
    def(TP, "values", function values() { return tset(this).set.values(); });
    def(TP, "keys", function keys() { return tset(this).set.values(); });
    def(TP, "entries", function entries() { return tset(this).set.entries(); });
    def(TP, Symbol.iterator, TP.values);
    Object.defineProperty(TP, Symbol.toStringTag, { configurable: true, value: "ViewTransitionTypeSet" });

    function ViewTransition() { illegal(); }
    def(g, "ViewTransition", ViewTransition);
    Object.defineProperty(ViewTransition, "prototype", { writable: false });
    var VP = ViewTransition.prototype;
    function st(vt) { var s = priv.get(vt); if (!s) throw new TypeError("Illegal invocation"); return s; }
    ["updateCallbackDone", "ready", "finished"].forEach(function (k) {
      attr(VP, k, function () { return st(this)[k].promise; }, undefined, true);
    });
    attr(VP, "types", function () { return st(this).types; },
      function (v) { var s = st(this), d = typesOf.get(s.types); d.set = new Set(Array.from(v || [], String)); typesChanged(d); });
    attr(VP, "transitionRoot", function () { return st(this).root; });
    def(VP, "skipTransition", function skipTransition() {
      var s = st(this);
      if (s.phase !== "done") skip(this, new DOMException("Transition was skipped", "AbortError"));
    });
    def(VP, "waitUntil", function waitUntil(p) {
      var s = st(this);
      if (!arguments.length) throw new TypeError("Failed to execute 'waitUntil' on 'ViewTransition': 1 argument required, but only 0 present.");
      s.waits.push(Promise.resolve(p).then(function () {}, function () {}));
    });
    Object.defineProperty(VP, Symbol.toStringTag, { configurable: true, value: "ViewTransition" });

    // clear ends vt's being the active transition.
    function clear(vt) {
      var s = priv.get(vt);
      if (active === vt) { active = null; host.vtSet(s.root, false, ""); }
      host.vtEnd();
    }
    // callUpdate calls vt's update callback (once).
    function callUpdate(vt) {
      var s = priv.get(vt);
      if (s.called) return;
      s.called = true;
      if (s.phase !== "done") s.phase = "updating";
      var p;
      try { p = Promise.resolve(s.update ? s.update.call(undefined) : undefined); } catch (e) { p = Promise.reject(e); }
      var timer = setTimeout(function () { if (s.phase === "updating") skip(vt, new DOMException("Transition was aborted because of timeout in DOM update", "TimeoutError")); }, 4000);
      p.then(function () {
        clearTimeout(timer);
        s.updateCallbackDone.resolve();
        if (s.phase === "done") return;
        // The new state: the old one's elements become it.
        if (host.vtDuplicate(s.root)) { skip(vt, new DOMException("Transition was aborted because of invalid state", "InvalidStateError")); return; }
        if (s.size !== g.innerWidth + "x" + g.innerHeight) { skip(vt, new DOMException("Transition was aborted because of invalid state", "InvalidStateError")); return; }
        s.phase = "animating";
        host.vtAnimate();
        s.ready.resolve();
        // Each frame, till nothing in it animates.
        requestAnimationFrame(function frame() {
          if (s.phase !== "animating") return;
          if (s.size !== g.innerWidth + "x" + g.innerHeight || host.vtGone()) { skip(vt, new DOMException("Transition was aborted because of invalid state", "InvalidStateError")); return; }
          if (host.vtActive()) { requestAnimationFrame(frame); return; }
          Promise.all(s.waits).then(function () {
            if (s.phase !== "animating") return;
            s.phase = "done";
            clear(vt);
            s.finished.resolve();
          });
        });
      }, function (e) {
        clearTimeout(timer);
        s.updateCallbackDone.reject(e);
        if (s.phase !== "done") skip(vt, e);
      });
    }
    // skip skips vt (reason: why).
    function skip(vt, reason) {
      var s = priv.get(vt);
      var wasActive = s.phase !== "done";
      if (!s.called) setTimeout(function () { callUpdate(vt); }, 0);
      s.phase = "done";
      if (wasActive) clear(vt);
      s.ready.reject(reason);
      s.updateCallbackDone.promise.then(function () { s.finished.resolve(); }, function (e) { s.finished.reject(e); });
    }
    function start(root, arg, what) {
      var update = null, types = [];
      if (typeof arg === "function") update = arg;
      else if (arg !== undefined && arg !== null) {
        if (typeof arg !== "object") throw new TypeError("Failed to execute '" + what + "': parameter 1 is not of type 'ViewTransitionUpdateCallback'.");
        if (arg.update !== undefined && arg.update !== null) {
          if (typeof arg.update !== "function") throw new TypeError("Failed to execute '" + what + "': The provided callback is not a function.");
          update = arg.update;
        }
        if (arg.types !== undefined && arg.types !== null) types = Array.from(arg.types, String);
        if (arg.shadowRoots !== undefined) {
          var sr = arg.shadowRoots;
          if (sr === null || typeof sr !== "object" || typeof sr[Symbol.iterator] !== "function") throw new TypeError("Failed to execute '" + what + "': The provided value cannot be converted to a sequence.");
          Array.from(sr).forEach(function (x) { if (!(g.ShadowRoot && x instanceof g.ShadowRoot)) throw new TypeError("Failed to execute '" + what + "': Failed to read the 'shadowRoots' property: parameter 1 is not of type 'ShadowRoot'."); });
        }
      }
      var vt = Object.create(VP);
      var s = { phase: "pending", update: update, root: root, called: false, waits: [],
        updateCallbackDone: settle(), ready: settle(), finished: settle() };
      s.finished.promise.catch(function () {}); // (as Chrome has it: ready's and updateCallbackDone's rejections go unhandled, finished's not)
      priv.set(vt, s);
      s.types = typeSet(vt, types);
      var doc = root.ownerDocument || root;
      if (doc.visibilityState === "hidden") {
        skip(vt, new DOMException("View transition was skipped because document visibility state is hidden.", "InvalidStateError"));
        return vt;
      }
      if (active) skip(active, new DOMException("Transition was aborted because of invalid state", "AbortError"));
      active = vt;
      host.vtSet(root, true, types.join("\n"));
      // The old state: at the next rendering opportunity; the update in
      // the task after (once that frame is painted).
      requestAnimationFrame(function () {
        if (s.phase !== "pending") return;
        if (host.vtDuplicate(s.root)) { skip(vt, new DOMException("Transition was aborted because of invalid state", "InvalidStateError")); return; }
        s.phase = "capturing";
        s.size = g.innerWidth + "x" + g.innerHeight;
        host.vtCapture(s.root);
        // The update once that frame is painted (or, nothing painting,
        // after a few frames).
        var frames = 0;
        var wait = function () {
          if (s.phase !== "capturing") return;
          if (host.vtCaptured() || ++frames > 3) { s.phase = "captured"; callUpdate(vt); return; }
          requestAnimationFrame(wait);
        };
        requestAnimationFrame(wait);
      });
      return vt;
    }
    def(Doc, "startViewTransition", function startViewTransition() {
      if (!(this instanceof g.Document)) throw new TypeError("Illegal invocation");
      var arg = arguments[0];
      return start(this.documentElement || this, arg, "startViewTransition' on 'Document");
    });
    if (El) def(El, "startViewTransition", function startViewTransition() {
      if (!(this instanceof g.Element)) throw new TypeError("Illegal invocation");
      var arg = arguments[0];
      return start(this, arg, "startViewTransition' on 'Element");
    });
    attr(Doc, "activeViewTransition", function () {
      if (this === Doc || !(this instanceof g.Document)) throw new TypeError("Illegal invocation");
      return active && priv.get(active).root === this.documentElement ? active : null;
    });
    if (El) attr(El, "activeViewTransition", function () {
      if (this === El || !(this instanceof g.Element)) throw new TypeError("Illegal invocation");
      return active && priv.get(active).root === this ? active : null;
    });
  })();
  class TextEncoder {
    constructor() { this[$$tenc] = true; }
    get encoding() { if (!this || this[$$tenc] !== true) throw illegal(); return "utf-8"; }
    encode() {
      if (!this || this[$$tenc] !== true) throw illegal();
      var s = arguments[0];
      return new Uint8Array(host.encode(String(s === undefined ? "" : s)));
    }
  }
  def(TextEncoder.prototype, "encodeInto", function encodeInto(src, dest) {
    if (!this || this[$$tenc] !== true) throw illegal();
    if (!(dest instanceof Uint8Array)) throw new TypeError("Failed to execute 'encodeInto' on 'TextEncoder': parameter 2 is not of type 'Uint8Array'.");
    src = String(src);
    var read = 0, written = 0, n = dest.length;
    while (read < src.length) {
      var c = src.codePointAt(read), units = c > 0xffff ? 2 : 1;
      if (c >= 0xd800 && c <= 0xdfff) c = 0xfffd; // (a lone surrogate)
      var len = c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4;
      if (written + len > n) break;
      if (len === 1) dest[written] = c;
      else if (len === 2) { dest[written] = 0xc0 | c >> 6; dest[written + 1] = 0x80 | c & 63; }
      else if (len === 3) { dest[written] = 0xe0 | c >> 12; dest[written + 1] = 0x80 | c >> 6 & 63; dest[written + 2] = 0x80 | c & 63; }
      else { dest[written] = 0xf0 | c >> 18; dest[written + 1] = 0x80 | c >> 12 & 63; dest[written + 2] = 0x80 | c >> 6 & 63; dest[written + 3] = 0x80 | c & 63; }
      written += len;
      read += units;
    }
    return { read: read, written: written };
  });
  // TextDecoder decodes the Encoding Standard's encodings, by their
  // labels (the host's decoders); with {stream: true}, a character split
  // between calls waits for its end.
  var $$dstate = host.priv("dstate"); // (the decoder's state between a stream's chunks: ISO-2022-JP's)
  class TextDecoder {
    constructor() {
      var label = arguments[0], opts = arguments[1];
      var name = host.encodingName(label === undefined ? "utf-8" : String(label));
      if (!name)
        throw new RangeError("Failed to construct 'TextDecoder': The encoding label provided ('" + label + "') is invalid.");
      this[$$tdec] = { encoding: name, fatal: !!(opts && opts.fatal), ignoreBOM: !!(opts && opts.ignoreBOM) };
      this[$$buf] = null;
      this[$$started] = false;
    }
    get encoding() { return decoderOf(this).encoding; }
    get fatal() { return decoderOf(this).fatal; }
    get ignoreBOM() { return decoderOf(this).ignoreBOM; }
  }
  function decoderOf(d) {
    var st = d && d[$$tdec];
    if (!st) throw illegal();
    return st;
  }
  def(TextDecoder.prototype, "decode", function decode() {
    decoderOf(this);
    var b = arguments[0], opts = arguments[1];
    var stream = !!(opts && opts.stream);
    var bytes;
    if (b === undefined || b === null) bytes = new Uint8Array(0);
    else if (isArrayBuffer(b) || (typeof SharedArrayBuffer === "function" && b instanceof SharedArrayBuffer)) bytes = b.byteLength ? new Uint8Array(b) : new Uint8Array(0);
    else if (ArrayBuffer.isView(b)) bytes = b.byteLength ? new Uint8Array(b.buffer, b.byteOffset, b.byteLength) : new Uint8Array(0); // (its buffer may be detached)
    else throw new TypeError("Failed to execute 'decode' on 'TextDecoder': parameter 1 is not of type 'ArrayBuffer'.");
    var pend = this[$$buf];
    if (pend && pend.length) {
      var all = new Uint8Array(pend.length + bytes.length);
      all.set(pend);
      all.set(bytes, pend.length);
      bytes = all;
    }
    this[$$buf] = null;
    var copy = new Uint8Array(bytes.length);
    copy.set(bytes);
    var r = host.decodeText(this.encoding, copy.buffer, stream, this[$$dstate] || 0);
    var s = r[0];
    if (r[1]) this[$$buf] = bytes.slice(bytes.length - r[1]);
    this[$$dstate] = stream ? r[3] : 0;
    if (this.fatal && r[2]) {
      this[$$buf] = null;
      this[$$dstate] = 0;
      this[$$started] = false;
      throw new TypeError("Failed to execute 'decode' on 'TextDecoder': The encoded data was not valid.");
    }
    var some = s.length > 0; // (a mark's been read, too)
    if (!this[$$started] && !this.ignoreBOM && s.charCodeAt(0) === 0xfeff &&
        (this.encoding === "utf-8" || this.encoding === "utf-16le" || this.encoding === "utf-16be")) s = s.slice(1);
    this[$$started] = stream && (this[$$started] || some);
    return s;
  });
  [TextEncoder, TextDecoder].forEach(function (C) {
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    idlMembers(C);
    def(g, C.name, C);
  });
  // idlMembers makes a class's prototype's members enumerable, as an
  // interface's attributes and operations are.
  function idlMembers(C) {
    Object.getOwnPropertyNames(C.prototype).forEach(function (k) {
      if (k === "constructor") return;
      var d = Object.getOwnPropertyDescriptor(C.prototype, k);
      d.enumerable = true;
      Object.defineProperty(C.prototype, k, d);
    });
  }

  // ------------------------------------------------- URLSearchParams --
  // Its list's parsing and serializing are application/x-www-form-
  // urlencoded's (the host's); a URL's search params update its query.
  function formList(s) {
    var out = [], l = host.formParse(s) || [];
    for (var i = 0; i < l.length; i++) out.push([l[i][0], l[i][1]]);
    return out;
  }
  function needArgs(n, want, method) {
    if (n < want) throw new TypeError("Failed to execute '" + method + "' on 'URLSearchParams': " + want + " argument" + (want > 1 ? "s" : "") + " required, but only " + n + " present.");
  }
  function URLSearchParams(init) {
    if (!new.target) throw new TypeError("Failed to construct 'URLSearchParams': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$list] = [];
    this[$$url] = null;
    if (init === undefined || init === null) {
      if (init === null) this[$$list] = formList("null");
      return;
    }
    if (typeof init === "object" || typeof init === "function") {
      var it = init[Symbol.iterator];
      if (it !== undefined && it !== null) {
        if (typeof it !== "function") throw new TypeError("Failed to construct 'URLSearchParams': The provided value cannot be converted to a sequence.");
        var iter = it.call(init); // (@@iterator got once)
        for (var p of { [Symbol.iterator]: function () { return iter; } }) {
          if (p === null || typeof p !== "object" && typeof p !== "function" || typeof p[Symbol.iterator] !== "function")
            throw new TypeError("Failed to construct 'URLSearchParams': The provided value cannot be converted to a sequence.");
          var pair = Array.from(p);
          if (pair.length !== 2) throw new TypeError("Failed to construct 'URLSearchParams': Sequence initializer must only contain pair elements");
          this[$$list].push([String(pair[0]), String(pair[1])]);
        }
      } else {
        for (var k of Reflect.ownKeys(init)) {
          var d = Object.getOwnPropertyDescriptor(init, k);
          if (!d || !d.enumerable) continue;
          if (typeof k === "symbol") throw new TypeError("Failed to construct 'URLSearchParams': Cannot convert a Symbol value to a string");
          var v = init[k];
          var found = false;
          for (var q of this[$$list]) if (q[0] === k) { q[1] = String(v); found = true; break; }
          if (!found) this[$$list].push([k, String(v)]);
        }
      }
      return;
    }
    var s = String(init);
    if (s.charAt(0) === "?") s = s.slice(1);
    this[$$list] = formList(s);
  }
  URLSearchParams.prototype = {
    [$$changed]: function () { var u = this[$$url]; if (u) u[$$query](this.toString()); },
    append: function append(k, v) { needArgs(arguments.length, 2, "append"); this[$$list].push([String(k), String(v)]); this[$$changed](); },
    delete: function (k) {
      needArgs(arguments.length, 1, "delete");
      var v = arguments[1];
      k = String(k);
      var hasV = v !== undefined;
      if (hasV) v = String(v);
      this[$$list] = this[$$list].filter(function (p) { return !(p[0] === k && (!hasV || p[1] === v)); });
      this[$$changed]();
    },
    get: function get(k) { needArgs(arguments.length, 1, "get"); k = String(k); for (var p of this[$$list]) if (p[0] === k) return p[1]; return null; },
    getAll: function getAll(k) { needArgs(arguments.length, 1, "getAll"); k = String(k); return this[$$list].filter(function (p) { return p[0] === k; }).map(function (p) { return p[1]; }); },
    has: function has(k) {
      needArgs(arguments.length, 1, "has");
      var v = arguments[1];
      k = String(k);
      var hasV = v !== undefined;
      if (hasV) v = String(v);
      for (var p of this[$$list]) if (p[0] === k && (!hasV || p[1] === v)) return true;
      return false;
    },
    set: function set(k, v) {
      needArgs(arguments.length, 2, "set");
      k = String(k); v = String(v);
      var found = false, out = [];
      for (var p of this[$$list]) {
        if (p[0] === k) { if (!found) { out.push([k, v]); found = true; } }
        else out.push(p);
      }
      if (!found) out.push([k, v]);
      this[$$list] = out;
      this[$$changed]();
    },
    sort: function sort() {
      // stable, by the names' UTF-16 code units
      var l = this[$$list].map(function (p, i) { return [p, i]; });
      l.sort(function (a, b) { return a[0][0] < b[0][0] ? -1 : a[0][0] > b[0][0] ? 1 : a[1] - b[1]; });
      this[$$list] = l.map(function (x) { return x[0]; });
      this[$$changed]();
    },
    forEach: function forEach(f, t) {
      if (typeof f !== "function") throw new TypeError("Failed to execute 'forEach' on 'URLSearchParams': The callback provided as parameter 1 is not a function.");
      for (var i = 0; i < this[$$list].length; i++) { var p = this[$$list][i]; runnable(f); f.call(t, p[1], p[0], this); }
    },
    keys: function keys() { return listIter(this, function (p) { return p[0]; }); },
    values: function values() { return listIter(this, function (p) { return p[1]; }); },
    entries: function entries() { return listIter(this, function (p) { return [p[0], p[1]]; }); },
    toString: function toString() { return this[$$list].map(function (p) { return host.formEncode(p[0]) + "=" + host.formEncode(p[1]); }).join("&"); },
    get size() { return this[$$list].length; }
  };
  // listIter iterates a URLSearchParams' list live (entries added or
  // removed while iterating are seen).
  var paramsIterProto = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())), {
    [Symbol.toStringTag]: { value: "URLSearchParams Iterator", configurable: true }
  });
  def(paramsIterProto, "next", function next() {
    var st = this[$$state];
    if (!st) throw new TypeError("Illegal invocation");
    var l = st.o[$$list];
    if (st.i >= l.length) return { value: undefined, done: true };
    return { value: st.f(l[st.i++]), done: false };
  });
  function listIter(o, f) {
    var it = Object.create(paramsIterProto);
    it[$$state] = { o: o, f: f, i: 0 };
    return it;
  }
  URLSearchParams.prototype[Symbol.iterator] = URLSearchParams.prototype.entries;
  Object.defineProperty(URLSearchParams.prototype, Symbol.toStringTag, { value: "URLSearchParams", configurable: true });
  def(g, "URLSearchParams", URLSearchParams);

  // --------------------------------------------------------------- URL --
  // A URL's record is the host's (the URL Standard's parser): the object
  // keeps its parts, and each setter has the host apply it to the href.
  var urlIdx = { href: 0, origin: 1, protocol: 2, username: 3, password: 4, host: 5, hostname: 6, port: 7, pathname: 8, search: 9, hash: 10 };
  function URL(u, base) {
    if (!new.target) throw new TypeError("Failed to construct 'URL': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'URL': 1 argument required, but only 0 present.");
    var s = String(u);
    var p = host.urlParse(s, base === undefined ? undefined : String(base));
    if (!p) throw new TypeError("Failed to construct 'URL': " + (base !== undefined && !host.urlParse(String(base)) ? "Invalid base URL" : "Invalid URL"));
    this[$$parts] = Array.prototype.slice.call(p);
    var sp = new URLSearchParams();
    sp[$$list] = formList(this[$$parts][9].slice(1));
    sp[$$url] = this;
    this[$$slot] = { searchParams: sp };
  }
  var $$parts = host.priv("parts");
  function urlOf(o) { var p = o == null ? undefined : o[$$parts]; if (!p) throw new TypeError("Illegal invocation"); return p; }
  URL.prototype = {
    [$$query]: function (q) { var p = host.urlSet(this[$$parts][0], "query", q); if (p) this[$$parts] = Array.prototype.slice.call(p); },
    toString: function toString() { return urlOf(this)[0]; },
    toJSON: function toJSON() { return urlOf(this)[0]; }
  };
  Object.keys(urlIdx).forEach(function (k) {
    var i = urlIdx[k];
    var d = { get: { ["get " + k]: function () { return urlOf(this)[i]; } }["get " + k], enumerable: true, configurable: true };
    if (k !== "origin") d.set = { ["set " + k]: function (v) {
      var parts = urlOf(this);
      v = String(v);
      var p = host.urlSet(parts[0], k, v);
      if (!p) {
        if (k === "href") throw new TypeError("Failed to set the 'href' property on 'URL': Invalid URL '" + v + "'");
        return;
      }
      this[$$parts] = Array.prototype.slice.call(p);
      if (k === "href" || k === "search") this.searchParams[$$list] = formList(this[$$parts][9].slice(1));
    } }["set " + k];
    Object.defineProperty(URL.prototype, k, d);
  });
  Object.defineProperty(URL.prototype, Symbol.toStringTag, { value: "URL", configurable: true });
  // A Blob's URL: its contents, which fetch, scripts and workers load
  // (the engine's, for the page's life or until revoked).
  URL.createObjectURL = function createObjectURL(b) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'createObjectURL' on 'URL': 1 argument required, but only 0 present.");
    var ms = mediaSourceURL && mediaSourceURL(b);
    if (ms) return ms;
    if (!isBlob(b)) throw new TypeError("Failed to execute 'createObjectURL' on 'URL': Overload resolution failed.");
    return host.blobURL(blobBuffer(b), b.type);
  };
  URL.revokeObjectURL = function revokeObjectURL(u) {
    if (mediaSourceRevoke) mediaSourceRevoke(String(u));
    host.blobRevoke(String(u));
  };
  URL.parse = function parse(u, b) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'parse' on 'URL': 1 argument required, but only 0 present.");
    try { return new URL(u, b); } catch (e) { return null; }
  };
  URL.canParse = function canParse(u, b) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'canParse' on 'URL': 1 argument required, but only 0 present.");
    return !!host.urlParse(String(u), b === undefined ? undefined : String(b));
  };
  slots(URL, ["searchParams"]);
  // WebIDL's lengths (the required arguments) and prototypes.
  [[URL, 1], [URL.parse, 1], [URL.canParse, 1], [URLSearchParams, 0], [URLSearchParams.prototype.forEach, 1]].forEach(function (x) {
    Object.defineProperty(x[0], "length", { value: x[1], configurable: true });
  });
  Object.defineProperty(URL, "prototype", { writable: false });
  Object.defineProperty(URLSearchParams, "prototype", { writable: false });
  def(g, "URL", URL);
  def(g, "webkitURL", URL);

  // ----------------------------------------------------------- Origin --
  // HTML's Origin: a tuple (scheme, host, port) or an opaque origin (one
  // only same-origin with itself), from a URL, a hyperlink, a window or
  // worker scope, or a message's sender. isSameSite compares schemes and
  // registrable domains (host.site).
  var $$origin = host.priv("origin");
  var $$msgOrigin = host.priv("msgOrigin");
  function makeOrigin(o) { var x = Object.create(Origin.prototype); x[$$origin] = o; return x; }
  function opaqueOrigin() { return { opaque: true }; }
  function tupleOf(serialized) {
    if (serialized === "null") return opaqueOrigin();
    var u = new URL(serialized);
    return { opaque: false, scheme: u.protocol.slice(0, -1), host: u.hostname, port: u.port };
  }
  function Origin() {
    if (!new.target) throw new TypeError("Failed to construct 'Origin': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$origin] = opaqueOrigin();
  }
  function originOf(x) { var o = x && x[$$origin]; if (!o) throw new TypeError("Illegal invocation"); return o; }
  var selfOrigin = null; // this global's (its opaque one stays the same)
  function globalOrigin() {
    if (!selfOrigin) selfOrigin = tupleOf(g.location ? String(g.location.origin) : String(g.origin));
    return selfOrigin;
  }
  function urlOrigin(href, base) {
    var u;
    try { u = base === undefined ? new URL(href) : new URL(href, base); } catch (e) { throw new TypeError("Failed to execute 'from' on 'Origin': '" + href + "' isn't a valid URL."); }
    return tupleOf(u.origin);
  }
  var noOrigin = function () { return new TypeError("Failed to execute 'from' on 'Origin': The value has no origin this realm can read."); };
  Object.defineProperty(Origin, "from", { value: function from(v) {
    if (typeof v === "string") return makeOrigin(urlOrigin(v));
    if (v === null || (typeof v !== "object" && typeof v !== "function")) throw noOrigin();
    try { v[$$origin]; } catch (e) { throw noOrigin(); } // (another origin's Location or window)
    if (v[$$origin]) return makeOrigin(v[$$origin]);
    if (v === g) return makeOrigin(globalOrigin());
    if (v instanceof URL) return makeOrigin(tupleOf(v.origin));
    if (v[$$msgOrigin]) return makeOrigin(v[$$msgOrigin]);
    if (g.Element && v instanceof g.Element) {
      var ns = v.namespaceURI, ln = v.localName, href = null;
      if (ns === "http://www.w3.org/1999/xhtml" && (ln === "a" || ln === "area")) href = v.getAttribute("href");
      else if (ns === "http://www.w3.org/2000/svg" && ln === "a") {
        href = v.getAttribute("href");
        if (href === null) href = v.getAttributeNS("http://www.w3.org/1999/xlink", "href");
      } else if (ns === "http://www.w3.org/1998/Math/MathML" && ln === "a") href = typeof v.href === "string" ? v.href : v.getAttribute("href");
      else throw noOrigin();
      if (href === null) throw noOrigin();
      return makeOrigin(urlOrigin(href, v.baseURI));
    }
    // Another window: same-origin, and not opaque, or it's not readable.
    var win = false;
    try { win = v.window === v; } catch (e) { throw noOrigin(); }
    if (win) {
      var o;
      try { o = v.location.origin; } catch (e) { throw noOrigin(); }
      if (typeof o !== "string" || o === "null" || o !== String(g.location ? g.location.origin : g.origin)) throw noOrigin();
      return makeOrigin(tupleOf(o));
    }
    throw noOrigin();
  }, writable: true, configurable: true });
  Object.defineProperty(Origin.prototype, "opaque", { get: function opaque() { return originOf(this).opaque; }, enumerable: true, configurable: true });
  def(Origin.prototype, "isSameOrigin", function isSameOrigin(other) {
    var a = originOf(this), b = originOf(other);
    if (a.opaque || b.opaque) return a === b;
    return a.scheme === b.scheme && a.host === b.host && a.port === b.port;
  });
  def(Origin.prototype, "isSameSite", function isSameSite(other) {
    var a = originOf(this), b = originOf(other);
    if (a.opaque || b.opaque) return a === b;
    return a.scheme === b.scheme && host.site(a.host) === host.site(b.host);
  });
  Object.defineProperty(Origin.prototype, Symbol.toStringTag, { value: "Origin", configurable: true });
  idlMembers(Origin);
  def(g, "Origin", Origin);

  // ------------------------------------------------------------- Blob --
  // A Blob holds bytes (a Uint8Array no one else has), or, a file of the
  // user's (or a piece of one), where they are: its slot's local, the
  // file's number, and at.
  var $$bytes = host.priv("bytes");
  function Blob(parts, opts) {
    if (!(this instanceof Blob)) throw new TypeError("Failed to construct 'Blob': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$slot] = {};
    fillBlob(this, "Blob", parts === undefined ? [] : blobParts("Blob", parts), opts, "BlobPropertyBag");
  }
  var nativeDetached = Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "detached").get;
  function blobText(iface, v, dict) {
    if (typeof v === "symbol") throw new TypeError("Failed to construct '" + iface + "': " + (dict ? "Failed to read the '" + dict + "' property from 'BlobPropertyBag': " : "") + "Cannot convert a Symbol value to a string");
    return `${v}`;
  }
  // blobParts is the parts a Blob or File is made of: bytes, and strings
  // (whose line ends are still to be seen to).
  function blobParts(iface, parts) {
    var no = "Failed to construct '" + iface + "': ";
    if (parts === null || typeof parts !== "object" && typeof parts !== "function") throw new TypeError(no + "The provided value cannot be converted to a sequence.");
    var it = parts[Symbol.iterator];
    if (typeof it !== "function") throw new TypeError(no + "The object must have a callable @@iterator property.");
    var out = [];
    for (var p of { [Symbol.iterator]: function () { return Reflect.apply(it, parts, []); } }) {
      var view = ArrayBuffer.isView(p), buf = view ? p.buffer : isArrayBuffer(p) ? p : null;
      if (isBlob(p)) out.push(bytesOf(p));
      else if (buf) {
        if (buf.resizable) throw new TypeError(no + "The provided " + (view ? "ArrayBufferView" : "ArrayBuffer") + " value must not be resizable.");
        if (Reflect.apply(nativeDetached, buf, [])) continue; // (nothing in it)
        out.push(view ? new Uint8Array(buf, p.byteOffset, p.byteLength) : new Uint8Array(buf)); // (fillBlob copies them)
      } else out.push(blobText(iface, p));
    }
    return out;
  }
  // fillBlob gives b its bytes, and its type by opts (which it returns,
  // as an object).
  function fillBlob(b, iface, parts, opts, bag) {
    if (opts === undefined || opts === null) opts = {};
    else if (typeof opts !== "object" && typeof opts !== "function") throw new TypeError("Failed to construct '" + iface + "': The provided value is not of type '" + bag + "'.");
    var ends = opts.endings;
    if (ends !== undefined && (ends = blobText(iface, ends, "endings")) !== "transparent" && ends !== "native")
      throw new TypeError("Failed to construct '" + iface + "': Failed to read the 'endings' property from 'BlobPropertyBag': The provided value '" + ends + "' is not a valid enum value of type EndingType.");
    var t = opts.type;
    t = t === undefined ? "" : blobText(iface, t, "type");
    var n = 0, chunks = parts.map(function (c) {
      if (typeof c === "string") c = new Uint8Array(host.encode(ends === "native" ? c.replace(/\r\n?/g, "\n") : c));
      n += c.length;
      return c;
    });
    var all = new Uint8Array(n), at = 0;
    chunks.forEach(function (c) { all.set(c, at); at += c.length; });
    b[$$bytes] = all;
    b[$$slot].type = /^[\x20-\x7e]*$/.test(t) ? t.toLowerCase() : "";
    b[$$slot].size = n;
    return opts;
  }
  // blobBuffer is a copy of a Blob's bytes, as an ArrayBuffer.
  // What an object is by its slots, not its realm: another window's Blob,
  // form or parameters are as good as this one's.
  function isBlob(x) { return x instanceof Blob || slotted(x, $$bytes); }
  function isParams(x) { return x instanceof URLSearchParams || slotted(x, $$list) && slotted(x, $$url); }
  function isForm(x) { return x instanceof FormData || slotted(x, $$list) && !slotted(x, $$url); }
  function slotted(x, k) { return x !== null && typeof x === "object" && Object.prototype.hasOwnProperty.call(x, k); }
  function bytesOf(b) {
    var u = b[$$bytes], l = b[$$slot];
    return u || new Uint8Array(host.fileBytes(l.local, l.at, l.size));
  }
  function blobBuffer(b) { return b[$$bytes] ? b[$$bytes].slice().buffer : bytesOf(b).buffer; }
  Blob.prototype.textStream = function textStream() { return this.stream().pipeThrough(new g.TextDecoderStream()); };
  Blob.prototype.text = function text() { var b = this; return new Promise(function (ok) { ok(new TextDecoder().decode(bytesOf(b))); }); };
  Blob.prototype.arrayBuffer = function arrayBuffer() { var b = this; return new Promise(function (ok) { ok(blobBuffer(b)); }); };
  // slice is by bytes; negative positions are from the end.
  Blob.prototype.slice = function slice(start, end, type) {
    var n = this[$$slot].size;
    function at(v, d) {
      if (v === undefined) return d;
      if (typeof v === "symbol") throw new TypeError("Failed to execute 'slice' on 'Blob': Cannot convert a Symbol value to a number");
      v = Number(v) || 0;
      if (v % 1) { // (to the nearest, an even one from halfway)
        var f = Math.floor(v);
        v = v - f === 0.5 ? f + Math.abs(f % 2) : Math.round(v);
      }
      return v < 0 ? Math.max(n + v, 0) : Math.min(v, n);
    }
    var a = at(start, 0), z = at(end, n);
    var out = new Blob([], { type: type === undefined ? "" : type });
    if (this[$$bytes]) {
      out[$$bytes] = this[$$bytes].slice(a, Math.max(a, z));
      out[$$slot].size = out[$$bytes].length;
    } else if (z > a) {
      out[$$bytes] = null;
      out[$$slot].local = this[$$slot].local;
      out[$$slot].at = this[$$slot].at + a;
      out[$$slot].size = z - a;
    }
    return out;
  };
  slots(Blob, ["size", "type"]);
  def(g, "Blob", Blob);
  function File(parts, name, opts) {
    if (!(this instanceof File)) throw new TypeError("Failed to construct 'File': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$slot] = {};
    parts = blobParts("File", parts);
    name = wellFormed(blobText("File", name));
    opts = fillBlob(this, "File", parts, opts, "FilePropertyBag");
    var at = opts.lastModified, s = this[$$slot];
    if (at === undefined) at = Date.now();
    else {
      at = Math.trunc(Number(at)) || 0;
      if (!Number.isFinite(at)) at = 0;
      else if (Math.abs(at) > Number.MAX_SAFE_INTEGER) at = Number(BigInt.asIntN(64, BigInt(at)));
    }
    s.name = name;
    s.lastModified = at;
    s.webkitRelativePath = "";
  }
  File.prototype = Object.create(Blob.prototype);
  slots(File, ["name", "lastModified", "webkitRelativePath"]);
  Object.defineProperty(File.prototype, "lastModifiedDate", { get: function lastModifiedDate() { return new Date(this.lastModified); }, enumerable: true, configurable: true });
  def(g, "File", File);
  // userFile is a file of the user's: e is [number, name, size, type,
  // modified, path in the folder chosen].
  function userFile(e) {
    var f = new File([], e[1], { type: e[3], lastModified: e[4] }), s = f[$$slot];
    if (e[2] > 0) { f[$$bytes] = null; s.local = e[0]; s.at = 0; s.size = e[2]; }
    s.webkitRelativePath = e[5];
    return f;
  }
  host.userFile = userFile;

  // ------------------------------------------------------- FileReader --
  // readBlob is a Blob read as FileReader reads it: an ArrayBuffer, a
  // binary string, text (decoded as said, UTF-8 by default and by a BOM)
  // or a data: URL.
  function readBlob(b, kind, enc) {
    var u = bytesOf(b);
    function binary() {
      var out = "";
      for (var i = 0; i < u.length; i += 8192) out += String.fromCharCode.apply(null, u.subarray(i, i + 8192));
      return out;
    }
    switch (kind) {
      case "ArrayBuffer": return blobBuffer(b);
      case "BinaryString": return binary();
      case "DataURL": return "data:" + (b.type || "application/octet-stream") + ";base64," + btoa(binary());
    }
    var dec;
    if (u.length >= 3 && u[0] === 0xef && u[1] === 0xbb && u[2] === 0xbf) dec = new TextDecoder();
    else if (u.length >= 2 && (u[0] === 0xff && u[1] === 0xfe || u[0] === 0xfe && u[1] === 0xff)) dec = new TextDecoder(u[0] === 0xff ? "utf-16le" : "utf-16be");
    else try { dec = new TextDecoder(enc === undefined ? "utf-8" : String(enc)); } catch (e) { dec = new TextDecoder(); }
    if (dec.encoding.slice(0, 6) === "utf-16" && u.length % 2) u = u.subarray(0, u.length - 1);
    return dec.decode(u);
  }
  function blobArg(b, what, iface) {
    if (!(isBlob(b))) throw new TypeError("Failed to execute '" + what + "' on '" + iface + "': parameter 1 is not of type 'Blob'.");
  }
  var $$fr = host.priv("fr"), $$progress = host.priv("progress");
  class FileReader extends EventTarget {
    constructor() { super(); this[$$fr] = { readyState: 0, result: null, error: null, gen: 0 }; }
    get readyState() { return this[$$fr].readyState; }
    get result() { return this[$$fr].result; }
    get error() { return this[$$fr].error; }
    readAsArrayBuffer(b) { this[$$fire]("readAsArrayBuffer", b, "ArrayBuffer"); }
    readAsBinaryString(b) { this[$$fire]("readAsBinaryString", b, "BinaryString"); }
    readAsText(b, enc) { this[$$fire]("readAsText", b, "Text", enc); }
    readAsDataURL(b) { this[$$fire]("readAsDataURL", b, "DataURL"); }
    abort() {
      var st = this[$$fr];
      if (st.readyState !== 1) return;
      st.readyState = 2; st.result = null; st.gen++;
      st.error = exception("An ongoing operation was aborted, typically with a call to abort().", "AbortError");
      this[$$progress]("abort", 0, 0, true);
      if (st.readyState !== 1) this[$$progress]("loadend", 0, 0, true);
    }
    // fire: a read, its events each a task (loadstart, progress, load,
    // loadend), as browsers fire them.
    [$$fire](what, b, kind, enc) {
      blobArg(b, what, "FileReader");
      var st = this[$$fr], self = this;
      if (st.readyState === 1) throw new DOMException("Failed to execute '" + what + "' on 'FileReader': The object is already busy reading Blobs.", "InvalidStateError");
      st.readyState = 1; st.result = null; st.error = null;
      var gen = ++st.gen, n = b.size;
      host.task(function () {
        if (gen !== st.gen) return;
        self[$$progress]("loadstart", 0, n);
        host.task(function () {
          if (gen !== st.gen) return;
          var r;
          try { r = readBlob(b, kind, enc); } catch (e) {
            st.readyState = 2; st.error = new DOMException("A requested file or directory could not be found at the time an operation was processed.", "NotReadableError");
            self[$$progress]("error", 0, n);
            if (st.readyState !== 1) self[$$progress]("loadend", 0, n);
            return;
          }
          if (n > 0) self[$$progress]("progress", n, n);
          if (gen !== st.gen) return;
          st.readyState = 2; st.result = r;
          self[$$progress]("load", n, n);
          if (st.readyState !== 1) self[$$progress]("loadend", n, n);
        });
      });
    }
    [$$progress](type, loaded, total, unknown) {
      this.dispatchEvent(new ProgressEvent(type, { lengthComputable: !unknown, loaded: loaded, total: total }));
    }
  }
  ["EMPTY", "LOADING", "DONE"].forEach(function (k, i) {
    Object.defineProperty(FileReader, k, { value: i, enumerable: true });
    Object.defineProperty(FileReader.prototype, k, { value: i, enumerable: true });
  });
  host.handlerProps(FileReader.prototype, "loadstart progress load abort error loadend");
  def(g, "FileReader", FileReader);
  // FileReaderSync is a worker's (zscript_worker.js puts it there).
  class FileReaderSync {
    readAsArrayBuffer(b) { blobArg(b, "readAsArrayBuffer", "FileReaderSync"); return readBlob(b, "ArrayBuffer"); }
    readAsBinaryString(b) { blobArg(b, "readAsBinaryString", "FileReaderSync"); return readBlob(b, "BinaryString"); }
    readAsText(b) { blobArg(b, "readAsText", "FileReaderSync"); return readBlob(b, "Text", arguments[1]); }
    readAsDataURL(b) { blobArg(b, "readAsDataURL", "FileReaderSync"); return readBlob(b, "DataURL"); }
  }
  host.FileReaderSync = FileReaderSync;
  // FileList: a file input's files (other inputs have none, null), or a
  // DataTransfer's.
  function FileList() { throw new TypeError("Illegal constructor"); }
  function filesOf(l) { return (l && l[$$slot]) || []; }
  function fileList(files) {
    var l = Object.create(FileList.prototype);
    l[$$slot] = files;
    files.forEach(function (f, i) { Object.defineProperty(l, i, { value: f, enumerable: true, configurable: true }); });
    return l;
  }
  FileList.prototype.item = function item(i) { return filesOf(this)[i >>> 0] || null; };
  Object.defineProperty(FileList.prototype, "length", { get: function length() { return filesOf(this).length; }, enumerable: true, configurable: true });
  FileList.prototype[Symbol.iterator] = Array.prototype.values;
  def(g, "FileList", FileList);
  host.blobHook(function (b) { return blobBuffer(b); }, Blob, File, FileList.prototype, filesOf, fileList);

  // DataTransfer: what's dragged, pasted or copied, as pages make one
  // (new DataTransfer()) or are given one: its strings by type, and files.
  // Its mode is what may be done with it: a page's own (and dragstart's)
  // may be changed; a drag's over an element says only what types it has; a
  // drop's may be read; and once its event's done, there's nothing in it.
  var OPEN = 0, HIDDEN = 1, READ = 2, GONE = 3;
  function normType(t) {
    t = String(t).trim().toLowerCase();
    return t === "text" || t.startsWith("text/plain;") ? "text/plain" : t === "url" || t.startsWith("text/uri-list;") ? "text/uri-list" : t;
  }
  // unlist takes items out of dt: there's nothing more to be had of them.
  function unlist(dt, items) {
    items.forEach(function (it) { it.dt = { mode: GONE }; dt.types = null; });
    dt.items = dt.items.filter(function (it) { return it.dt === dt; });
    syncIndices(dt.list, dt);
  }
  function DataTransferItem() { throw new TypeError("Illegal constructor"); }
  function itemOf(x) { var it = x && x[$$slot]; if (!it || !it.kind) throw new TypeError("Illegal invocation"); return it; }
  Object.defineProperties(DataTransferItem.prototype, {
    kind: { get: function kind() { var it = itemOf(this); return it.dt.mode === GONE ? "" : it.kind; }, enumerable: true, configurable: true },
    type: { get: function type() { var it = itemOf(this); return it.dt.mode === GONE ? "" : it.type; }, enumerable: true, configurable: true },
  });
  DataTransferItem.prototype.getAsString = function getAsString(cb) {
    var it = itemOf(this);
    if (typeof cb !== "function" || it.kind !== "string" || shut(it.dt)) return;
    g.setTimeout(function () { cb(it.data); }, 0);
  };
  DataTransferItem.prototype.getAsFile = function getAsFile() { var it = itemOf(this); return it.kind === "file" && !shut(it.dt) ? it.data : null; };
  DataTransferItem.prototype.webkitGetAsEntry = function webkitGetAsEntry() {
    var it = itemOf(this);
    return it.kind === "file" && !shut(it.dt) ? entriesOf(it.dt.items)[it.dt.items.filter(function (x) { return x.kind === "file"; }).indexOf(it)] || null : null;
  };
  function shut(dt) { return dt.mode === HIDDEN || dt.mode === GONE; }
  def(g, "DataTransferItem", DataTransferItem);
  function DataTransferItemList() { throw new TypeError("Illegal constructor"); }
  function listItems(x) { var dt = x && x[$$slot]; if (!dt || !dt.items) throw new TypeError("Illegal invocation"); return dt; }
  function syncIndices(l, dt) {
    for (var i = 0; l.hasOwnProperty(i); i++) delete l[i];
    dt.items.forEach(function (it, i) { Object.defineProperty(l, i, { value: it.obj, enumerable: true, configurable: true }); });
    if (dt.files) { // (the list of files given out is kept up, as it's the one)
      var fs = filesOf(dt.files), now = dt.items.filter(function (it) { return it.kind === "file"; }).map(function (it) { return it.data; });
      fs.forEach(function (_, i) { delete dt.files[i]; });
      fs.length = 0;
      now.forEach(function (f, i) { fs.push(f); Object.defineProperty(dt.files, i, { value: f, enumerable: true, configurable: true }); });
    }
  }
  Object.defineProperty(DataTransferItemList.prototype, "length", { get: function length() { return listItems(this).items.length; }, enumerable: true, configurable: true });
  DataTransferItemList.prototype.add = function add(data, type) {
    var dt = listItems(this), it;
    if (dt.mode !== OPEN) return null;
    if (g.File && data instanceof g.File) it = { kind: "file", type: data.type, data: data };
    else {
      if (arguments.length < 2) throw new TypeError("Failed to execute 'add' on 'DataTransferItemList': parameter 1 is not of type 'File'.");
      var t = normType(type);
      if (dt.items.some(function (x) { return x.kind === "string" && x.type === t; }))
        throw new DOMException("Failed to execute 'add' on 'DataTransferItemList': An item already exists for type '" + t + "'.", "NotSupportedError");
      it = { kind: "string", type: t, data: String(data) };
    }
    putItem(dt, it);
    return it.obj;
  };
  function putItem(dt, it) {
    it.dt = dt;
    it.obj = Object.create(DataTransferItem.prototype);
    it.obj[$$slot] = it;
    dt.items.push(it);
    dt.types = null;
    syncIndices(dt.list, dt);
  }
  var gettingURL = /^\s*url\s*$/i;
  DataTransferItemList.prototype.remove = function remove(i) {
    var dt = listItems(this);
    if (dt.mode !== OPEN) throw new DOMException("Failed to execute 'remove' on 'DataTransferItemList': The list is not writable.", "InvalidStateError");
    i = Number(i);
    if (i >= 0 && i < dt.items.length) unlist(dt, [dt.items[i]]);
  };
  DataTransferItemList.prototype.clear = function clear() { var dt = listItems(this); if (dt.mode === OPEN) unlist(dt, dt.items); };
  def(g, "DataTransferItemList", DataTransferItemList);
  var dropEffects = ["none", "copy", "link", "move"];
  var allowedEffects = ["none", "copy", "copyLink", "copyMove", "link", "linkMove", "move", "all", "uninitialized"];
  function DataTransfer() {
    if (!(this instanceof DataTransfer)) throw new TypeError("Failed to construct 'DataTransfer': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    var dt = { items: [], drop: "none", allowed: "none", mode: OPEN };
    dt.list = Object.create(DataTransferItemList.prototype);
    dt.list[$$slot] = dt;
    this[$$slot] = dt;
  }
  function dtOf(x) { var dt = x && x[$$slot]; if (!dt || !dt.list) throw new TypeError("Illegal invocation"); return dt; }
  Object.defineProperties(DataTransfer.prototype, {
    dropEffect: { get: function dropEffect() { return dtOf(this).drop; }, set: function dropEffect(v) { v = String(v); if (dropEffects.indexOf(v) >= 0) dtOf(this).drop = v; }, enumerable: true, configurable: true },
    effectAllowed: { get: function effectAllowed() { return dtOf(this).allowed; }, set: function effectAllowed(v) { v = String(v); if (allowedEffects.indexOf(v) >= 0 && dtOf(this).mode === OPEN) dtOf(this).allowed = v; }, enumerable: true, configurable: true },
    items: { get: function items() { return dtOf(this).list; }, enumerable: true, configurable: true },
    types: { get: function types() {
      var dt = dtOf(this), out = [];
      dt.items.forEach(function (it) { if (it.kind === "string") out.push(it.type); });
      if (dt.items.some(function (it) { return it.kind === "file"; })) out.push("Files");
      var was = dt.types; // (the same array, till they change)
      return was && was.length === out.length && out.every(function (x, i) { return x === was[i]; }) ? was : dt.types = Object.freeze(out);
    }, enumerable: true, configurable: true },
    files: { get: function files() {
      var dt = dtOf(this);
      var out = shut(dt) ? [] : dt.items.filter(function (it) { return it.kind === "file"; }).map(function (it) { return it.data; });
      var was = dt.files && filesOf(dt.files); // (the same list, till they change)
      return was && was.length === out.length && out.every(function (x, i) { return x === was[i]; }) ? dt.files : dt.files = fileList(out);
    }, enumerable: true, configurable: true },
  });
  DataTransfer.prototype.getData = function getData(format) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'getData' on 'DataTransfer': 1 argument required, but only 0 present.");
    var t = normType(format = String(format));
    var dt = dtOf(this), it = shut(dt) ? null : dt.items.find(function (x) { return x.kind === "string" && x.type === t; });
    if (!it) return "";
    if (gettingURL.test(format)) { // the first URL of the list
      var urls = it.data.split(/\r?\n/).filter(function (l) { return l.trim() && l[0] !== "#"; });
      return urls[0] || "";
    }
    return it.data;
  };
  DataTransfer.prototype.setData = function setData(format, data) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'setData' on 'DataTransfer': 2 arguments required, but only " + arguments.length + " present.");
    var dt = dtOf(this), t = normType(format);
    if (dt.mode !== OPEN) return;
    unlist(dt, dt.items.filter(function (x) { return x.kind === "string" && x.type === t; }));
    dt.list.add(String(data), t);
  };
  DataTransfer.prototype.clearData = function clearData(format) {
    var dt = dtOf(this), t = format === undefined ? null : normType(format);
    if (dt.mode !== OPEN) return;
    unlist(dt, dt.items.filter(function (x) { return x.kind === "string" && (t === null || x.type === t); }));
  };
  DataTransfer.prototype.setDragImage = function setDragImage(image, x, y) {
    if (arguments.length < 3) throw new TypeError("Failed to execute 'setDragImage' on 'DataTransfer': 3 arguments required, but only " + arguments.length + " present.");
    if (!(image instanceof g.Element)) throw new TypeError("Failed to execute 'setDragImage' on 'DataTransfer': parameter 1 is not of type 'Element'.");
    var dt = dtOf(this);
    if (dt.mode === OPEN) dt.image = [image, x | 0, y | 0];
  };
  def(g, "DataTransfer", DataTransfer);

  // The File and Directory Entries API: what's dropped (or put in a
  // DataTransfer) as a file system, with the folders among it. A node is
  // {name, dir, file, id}: a page's File, or the user's file or folder.
  class FileSystem {
    constructor() { throw new TypeError("Illegal constructor"); }
    get name() { return fsOf(this).name; }
    get root() { var fs = fsOf(this); return entry(fs, []); }
  }
  class FileSystemEntry {
    constructor() { throw new TypeError("Illegal constructor"); }
    get isFile() { return !entryOf(this).node.dir; }
    get isDirectory() { return entryOf(this).node.dir; }
    get name() { return entryOf(this).node.name; }
    get fullPath() { return "/" + entryOf(this).path.map(function (n) { return n.name; }).join("/"); }
    get filesystem() { return entryOf(this).fs.obj; }
    getParent() {
      var e = entryOf(this), success = arguments[0], error = arguments[1];
      callbacks("getParent", "FileSystemEntry", [success, error], 1);
      answer(success, function () { return entry(e.fs, e.path.slice(0, -1)); }, error);
    }
  }
  class FileSystemFileEntry extends FileSystemEntry {
    constructor() { throw new TypeError("Illegal constructor"); }
    file(success) {
      var e = entryOf(this), error = arguments[1];
      if (arguments.length < 1) throw new TypeError("Failed to execute 'file' on 'FileSystemFileEntry': 1 argument required, but only 0 present.");
      callbacks("file", "FileSystemFileEntry", [success, error], 1, true);
      answer(success, function () { return e.node.file || userFile(e.node.e); }, error);
    }
  }
  class FileSystemDirectoryEntry extends FileSystemEntry {
    constructor() { throw new TypeError("Illegal constructor"); }
    createReader() {
      var r = Object.create(FileSystemDirectoryReader.prototype);
      r[$$slot] = { of: entryOf(this), at: 0, list: null, busy: false };
      return r;
    }
    getFile() { find(this, "getFile", arguments, false); }
    getDirectory() { find(this, "getDirectory", arguments, true); }
  }
  class FileSystemDirectoryReader {
    constructor() { throw new TypeError("Illegal constructor"); }
    readEntries(success) {
      var r = this && this[$$slot], error = arguments[1];
      if (!r || !r.of) throw new TypeError("Illegal invocation");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'readEntries' on 'FileSystemDirectoryReader': 1 argument required, but only 0 present.");
      callbacks("readEntries", "FileSystemDirectoryReader", [success, error], 1, true);
      if (r.busy) {
        answer(success, function () { throw new DOMException("An operation that depends on state cached in an interface object was made but the state had changed since it was read from disk.", "InvalidStateError"); }, error);
        return;
      }
      r.busy = true;
      answer(success, function () {
        r.busy = false;
        if (!r.list) r.list = kids(r.of);
        var some = r.list.slice(r.at, r.at + 100); // (a hundred at a time, as browsers have it)
        r.at += some.length;
        return some.map(function (n) { return entry(r.of.fs, r.of.path.concat(n)); });
      }, error);
    }
  }
  function fsOf(x) { var s = x && x[$$slot]; if (!s || !s.nodes) throw new TypeError("Illegal invocation"); return s; }
  function entryOf(x) { var s = x && x[$$slot]; if (!s || !s.fs) throw new TypeError("Illegal invocation"); return s; }
  var rootNode = { name: "", dir: true };
  function entry(fs, path) {
    var node = path.length ? path[path.length - 1] : rootNode;
    var e = Object.create((node.dir ? FileSystemDirectoryEntry : FileSystemFileEntry).prototype);
    e[$$slot] = { fs: fs, path: path, node: node };
    return e;
  }
  // entriesOf are the file items' entries, the roots of one file system.
  function entriesOf(items) {
    var fs = { name: "", nodes: [], obj: Object.create(FileSystem.prototype) };
    for (fs.name = "file__0:Isolated_"; fs.name.length < 49;) fs.name += "0123456789ABCDEF"[Math.random() * 16 | 0];
    fs.obj[$$slot] = fs;
    items.forEach(function (it) { if (it.kind === "file") fs.nodes.push(it.e ? localNode(it.e) : { name: it.data.name, dir: false, file: it.data }); });
    return fs.nodes.map(function (n) { return entry(fs, [n]); });
  }
  function localNode(e) { return { name: e[1], dir: !!e[6], e: e }; }
  // kids are what's in a folder.
  function kids(e) {
    if (!e.path.length) return e.fs.nodes;
    var l = host.folderList(e.node.e[0]);
    if (!l) throw new DOMException("A requested file or directory could not be found at the time an operation was processed.", "NotFoundError");
    return l.map(localNode);
  }
  function callbacks(what, I, fns, first, must) {
    fns.forEach(function (f, i) {
      if (typeof f !== "function" && (f !== undefined && f !== null || must && i === 0))
        throw new TypeError("Failed to execute '" + what + "' on '" + I + "': parameter " + (first + i) + " is not of type 'Function'.");
    });
  }
  // answer calls back, later, with what f gives, or what it throws.
  function answer(success, f, error) {
    host.task(function () {
      var v;
      try { v = f(); } catch (e) { if (error) error(e); return; }
      if (success) success(v);
    });
  }
  function find(dir, what, args, wantDir) {
    var e = entryOf(dir), path = args[0] === undefined || args[0] === null ? "" : String(args[0]).toWellFormed(), o = args[1], success = args[2], error = args[3];
    if (o !== undefined && o !== null && typeof o !== "object" && typeof o !== "function") throw new TypeError("Failed to execute '" + what + "' on 'FileSystemDirectoryEntry': The provided value is not of type 'FileSystemFlags'.");
    var create = !!(o && o.create);
    callbacks(what, "FileSystemDirectoryEntry", [success, error], 3);
    answer(success, function () {
      if (/[\0\\]/.test(path)) throw new DOMException("The path supplied exists, but was not an entry of requested type.", "TypeMismatchError");
      if (create) throw new DOMException("It was determined that certain files are unsafe for access within a Web application, or that too many calls are being made on file resources.", "SecurityError");
      var at = path[0] === "/" ? [] : e.path.slice();
      path.split("/").forEach(function (name) {
        if (name === "" || name === ".") return;
        if (name === "..") { at.pop(); return; }
        var here = at.length ? at[at.length - 1] : rootNode;
        var n = here.dir && kids({ fs: e.fs, path: at, node: here }).find(function (x) { return x.name === name; });
        if (!n) throw new DOMException("A requested file or directory could not be found at the time an operation was processed.", "NotFoundError");
        at.push(n);
      });
      if ((at.length ? at[at.length - 1] : rootNode).dir !== wantDir) throw new DOMException("The path supplied exists, but was not an entry of requested type.", "TypeMismatchError");
      return entry(e.fs, at);
    }, error);
  }
  [["FileSystem", FileSystem], ["FileSystemEntry", FileSystemEntry], ["FileSystemFileEntry", FileSystemFileEntry],
    ["FileSystemDirectoryEntry", FileSystemDirectoryEntry], ["FileSystemDirectoryReader", FileSystemDirectoryReader]].forEach(function (p) { def(g, p[0], p[1]); });

  // The user's drags (drag.go). A store is what one carries: [kind, type,
  // the string or the file's entry (nothing, if it isn't to be had yet)]
  // each. transfer is a DataTransfer of it for an event, and transferred
  // says what the page made of that, and empties it.
  var dragHooks = {
    picture: function (buf) { return new File([buf], "image.png", { type: "image/png" }); }, // (one pasted)
    transfer: function (store, mode, allowed, drop) {
      var t = new DataTransfer(), dt = t[$$slot];
      store.forEach(function (s) {
        putItem(dt, { kind: s[0], type: s[1], data: s[0] === "string" ? s[2] : !s[2] ? null : isBlob(s[2]) ? s[2] : userFile(s[2]), e: s[0] === "file" && !isBlob(s[2]) ? s[2] : null });
      });
      dt.mode = mode; dt.allowed = allowed; dt.drop = drop;
      return t;
    },
    // taken is what the page put in t, dragstart's: what it allows, the
    // strings and the files, and the picture it's to have. It's as any
    // drag's from then on.
    taken: function (t) {
      var dt = t[$$slot];
      dt.mode = HIDDEN;
      function of(kind) { return dt.items.filter(function (it) { return it.kind === kind; }).map(function (it) { return [it.type, it.data]; }); }
      return [dt.allowed, of("string"), of("file"), dt.image || null];
    },
    effect: function (t, set) { var dt = t[$$slot], was = dt.drop; if (set) dt.drop = set; return was; },
    transferred: function (t) {
      var dt = t[$$slot];
      dt.mode = GONE; dt.items = [];
      syncIndices(dt.list, dt);
      return dt.drop;
    },
  };
  host.dropItem = function (item) { // what getAsFileSystemHandle is of: an entry, or nothing
    var it = itemOf(item);
    return it.kind === "file" && !shut(it.dt) && it.e || null;
  };
  if (g.HTMLInputElement) {
    var fileLists = new WeakMap();
    var setFiles = function (el, l) {
      fileLists.set(el, l);
      host.filesSet(el, filesOf(l).map(function (f) { return f.name; }));
    };
    Object.defineProperty(g.HTMLInputElement.prototype, "files", { enumerable: true, configurable: true,
      get: function files() {
        if (String(this.type) !== "file") return null;
        var l = fileLists.get(this);
        if (!l) { l = fileList([]); fileLists.set(this, l); }
        return l;
      },
      set: function files(v) {
        if (v === null || String(this.type) !== "file") return;
        if (!(v instanceof FileList)) throw new TypeError("Failed to set the 'files' property on 'HTMLInputElement': The provided value is not of type 'FileList'.");
        setFiles(this, v);
      } });
    // a file input's value: the fake path and its first file's name
    var inValue = (function () {
      for (var p = g.HTMLInputElement.prototype; p; p = Object.getPrototypeOf(p)) {
        var d = Object.getOwnPropertyDescriptor(p, "value");
        if (d) return d;
      }
    })();
    if (inValue) Object.defineProperty(g.HTMLInputElement.prototype, "value", { enumerable: true, configurable: true,
      get: function value() {
        if (String(this.type) === "file") { var l = fileLists.get(this); return l && l.length ? "C:\\fakepath\\" + l[0].name : ""; }
        return inValue.get.call(this);
      },
      set: function value(v) {
        if (String(this.type) === "file") {
          if (v !== null && String(v) !== "") throw new DOMException("Failed to set the 'value' property on 'HTMLInputElement': This input element accepts a filename, which may only be programmatically set to the empty string.", "InvalidStateError");
          setFiles(this, fileList([])); return;
        }
        inValue.set.call(this, v);
      } });
    var inputEntries = new WeakMap(), noEntries = Object.freeze([]);
    Object.defineProperty(g.HTMLInputElement.prototype, "webkitEntries", { enumerable: true, configurable: true,
      get: function webkitEntries() { return String(this.type) === "file" && inputEntries.get(this) || noEntries; } });
    host.fileHooks({
      transfer: dragHooks.transfer, picture: dragHooks.picture, effect: dragHooks.effect, taken: dragHooks.taken, transferred: dragHooks.transferred,
      isTransfer: function (v) { return Object.prototype.toString.call(v) === "[object DataTransfer]"; }, // (a frame's too)
      // what was dropped on el, a file input, as entries
      dropped: function (el, entries) { inputEntries.set(el, Object.freeze(entriesOf(entries.map(function (e) { return { kind: "file", e: e }; })))); },
      // the user chose files for el, or its form was reset (its list's
      // emptied, whoever else has it)
      choose: function (el, entries) { fileLists.set(el, fileList(entries.map(userFile))); },
      clear: function (el) {
        var l = fileLists.get(el);
        if (l) { for (var i = 0; i < l[$$slot].length; i++) delete l[i]; l[$$slot] = []; }
      },
      // a form's data, submitted: [name, value], or a file's [name, its
      // name, type, bytes (if wanted)]; null in the midst of making it.
      entries: function (form, submitter, bodies) {
        if (buildingEntries.has(form)) return null;
        var sent = new FormData(form, submitter);
        host.formSent(sent); // (the navigate event says it)
        return sent[$$list].map(function (p) {
          var v = p[1];
          return isBlob(v) ? [p[0], v.name, v.type, bodies ? blobBuffer(v) : null] : [p[0], String(v)];
        });
      },
    });
    // showPicker opens a date's or a colour's, or has the user choose
    // files; the rest have none a script can show here, and just check
    // what browsers check.
    var picker = function (I) {
      return function showPicker() {
        if (host.framedElsewhere() && (I !== "HTMLInputElement" || this.type !== "file" && this.type !== "color"))
          throw new DOMException("Failed to execute 'showPicker' on '" + I + "': " + I + "::showPicker() called from cross-origin iframe.", "SecurityError");
        if (this.disabled || this.readOnly && I === "HTMLInputElement")
          throw new DOMException("Failed to execute 'showPicker' on '" + I + "': HTMLInputElement::showPicker() cannot be used on immutable controls.", "InvalidStateError");
        if (!host.userActive(true))
          throw new DOMException("Failed to execute 'showPicker' on '" + I + "': " + I + "::showPicker() requires user activation.", "NotAllowedError");
        host.showPicker(this);
      };
    };
    def(g.HTMLInputElement.prototype, "showPicker", picker("HTMLInputElement"));
    if (g.HTMLSelectElement) def(g.HTMLSelectElement.prototype, "showPicker", picker("HTMLSelectElement"));
  }
  // The classes with labels but no more of a control's: labels are the
  // <label>s for them.
  ["HTMLMeterElement", "HTMLProgressElement", "HTMLOutputElement"].forEach(function (k) {
    var from = g.HTMLInputElement && Object.getOwnPropertyDescriptor(g.HTMLInputElement.prototype, "labels");
    if (g[k] && from && !Object.getOwnPropertyDescriptor(g[k].prototype, "labels")) Object.defineProperty(g[k].prototype, "labels", from);
  });
  ["HTMLOutputElement", "HTMLFieldSetElement", "HTMLObjectElement"].forEach(function (k) {
    if (g[k] && !("willValidate" in g[k].prototype)) Object.defineProperty(g[k].prototype, "willValidate", { get: function willValidate() { return false; }, enumerable: true, configurable: true });
  });
  if (g.HTMLProgressElement) Object.defineProperty(g.HTMLProgressElement.prototype, "position", { enumerable: true, configurable: true,
    get: function position() { return this.hasAttribute("value") ? this.value / this.max : -1; } });
  if (g.HTMLElement && !("writingSuggestions" in g.HTMLElement.prototype)) Object.defineProperty(g.HTMLElement.prototype, "writingSuggestions", { enumerable: true, configurable: true,
    get: function writingSuggestions() {
      for (var el = this; el; el = el.parentElement) {
        var v = el.getAttribute("writingsuggestions");
        if (v !== null) return v.toLowerCase() === "false" ? "false" : "true";
      }
      return "true";
    },
    set: function writingSuggestions(v) { this.setAttribute("writingsuggestions", v); } });
  if (g.HTMLIFrameElement && !("credentialless" in g.HTMLIFrameElement.prototype)) {
    Object.defineProperty(g.HTMLIFrameElement.prototype, "credentialless", { enumerable: true, configurable: true,
      get: function credentialless() { return this.hasAttribute("credentialless"); },
      set: function credentialless(v) { if (v) this.setAttribute("credentialless", ""); else this.removeAttribute("credentialless"); } });
  }
  if (g.HTMLScriptElement) {
    Object.defineProperty(g.HTMLScriptElement, "supports", { writable: true, enumerable: true, configurable: true, value: function supports(type) {
      if (!arguments.length) throw new TypeError("Failed to execute 'supports' on 'HTMLScriptElement': 1 argument required, but only 0 present.");
      return ["classic", "module", "importmap"].indexOf(String(type)) >= 0;
    } });
  }
  // The attributes that name elements by id, as elements: one set so is
  // kept as such (its attribute left empty) while it's in a tree the
  // element can see, until the attribute's set again.
  if (g.Element) (function () {
    var given = new WeakMap();
    function sees(el, x) {
      for (var r = el.getRootNode(); ; r = r.host.getRootNode()) {
        if (x.getRootNode() === r) return true;
        if (!r.host) return false;
      }
    }
    function find(el, id) { 
      var r = el.getRootNode();
      if (!id || r.getElementById) return id ? r.getElementById(id) : null;
      return r.id === id ? r : r.querySelector("[id=" + JSON.stringify(id).replace(/\\n/g, "\\a ") + "]"); // (a tree out of the document)
    }
    function reflect(name, attr, many) {
      function mine(el) {
        var m = given.get(el), x = m && m[attr];
        return x && el.getAttribute(attr) === "" ? x : null;
      }
      Object.defineProperty(g.Element.prototype, name, { enumerable: true, configurable: true,
        get: { ["get " + name]: function () {
          var el = this, x = mine(el);
          if (!many) return x ? (sees(el, x[0]) ? x[0] : null) : find(el, el.getAttribute(attr));
          if (!x && !el.hasAttribute(attr)) return null;
          var out = x ? x.filter(function (y) { return sees(el, y); }) :
            el.getAttribute(attr).split(/[ \t\n\f\r]+/).map(function (id) { return find(el, id); }).filter(Boolean);
          var m = given.get(el) || {}, was = m["=" + attr];
          if (was && was.length === out.length && was.every(function (y, i) { return y === out[i]; })) return was; // (the same array while it's the same)
          m["=" + attr] = Object.freeze(out); given.set(el, m);
          return m["=" + attr];
        } }["get " + name],
        set: { ["set " + name]: function (v) {
          var m = given.get(this) || {};
          if (v === null || v === undefined) { delete m[attr]; host.ariaElements(this, attr.slice(5), null); this.removeAttribute(attr); return; }
          var xs = many ? Array.from(v) : [v];
          if (!xs.every(function (x) { return x instanceof g.Element; })) throw new TypeError("Failed to set the '" + name + "' property on 'Element': Failed to convert value to 'Element'.");
          this.setAttribute(attr, "");
          m[attr] = xs; given.set(this, m); host.ariaElements(this, attr.slice(5), xs);
        } }["set " + name] });
    }
    reflect("ariaActiveDescendantElement", "aria-activedescendant", false);
    ["Actions", "Controls", "DescribedBy", "Details", "ErrorMessage", "FlowTo", "LabelledBy", "Owns"].forEach(function (k) {
      reflect("aria" + k + "Elements", "aria-" + k.toLowerCase(), true);
    });
    // ElementInternals have them too, kept apart from the attributes: the
    // element's defaults.
    function own(name, get, set) {
      Object.defineProperty(ElementInternals.prototype, name, { enumerable: true, configurable: true,
        get: { ["get " + name]: function () { return get(idata(this)); } }["get " + name],
        set: { ["set " + name]: function (v) { set(idata(this), v); } }["set " + name] });
    }
    "role ariaAtomic ariaAutoComplete ariaBrailleLabel ariaBrailleRoleDescription ariaBusy ariaChecked ariaColCount ariaColIndex ariaColIndexText ariaColSpan ariaCurrent ariaDescription ariaDisabled ariaExpanded ariaHasPopup ariaHidden ariaInvalid ariaKeyShortcuts ariaLabel ariaLevel ariaLive ariaModal ariaMultiLine ariaMultiSelectable ariaOrientation ariaPlaceholder ariaPosInSet ariaPressed ariaReadOnly ariaRelevant ariaRequired ariaRoleDescription ariaRowCount ariaRowIndex ariaRowIndexText ariaRowSpan ariaSelected ariaSetSize ariaSort ariaValueMax ariaValueMin ariaValueNow ariaValueText".split(" ").forEach(function (name) {
      own(name, function (d) { var v = d.aria && d.aria[name]; return v === undefined ? null : v; },
        function (d, v) { (d.aria = d.aria || {})[name] = v === null || v === undefined ? null : String(v); host.ariaDefault(d.el, name === "role" ? name : name.slice(4).toLowerCase(), d.aria[name] || ""); });
    });
    function near(el, x) { return x.getRootNode({ composed: true }) === el.getRootNode({ composed: true }); }
    function el1(name, x) {
      if (!(x instanceof g.Element)) throw new TypeError("Failed to set the '" + name + "' property on 'ElementInternals': Failed to convert value to 'Element'.");
      return x;
    }
    own("ariaActiveDescendantElement", function (d) { var x = d.aria && d.aria.active; return x && near(d.el, x) ? x : null; },
      function (d, v) { (d.aria = d.aria || {}).active = v === null || v === undefined ? null : el1("ariaActiveDescendantElement", v); });
    ["Actions", "Controls", "DescribedBy", "Details", "ErrorMessage", "FlowTo", "LabelledBy", "Owns"].forEach(function (k) {
      var name = "aria" + k + "Elements";
      own(name, function (d) {
        var xs = d.aria && d.aria[name];
        if (!xs) return null;
        var out = xs.filter(function (y) { return near(d.el, y); }), was = d.aria["=" + name];
        if (was && was.length === out.length && was.every(function (y, i) { return y === out[i]; })) return was;
        return d.aria["=" + name] = Object.freeze(out);
      }, function (d, v) {
        (d.aria = d.aria || {})[name] = v === null || v === undefined ? null : Array.from(v).map(function (x) { return el1(name, x); });
        host.ariaElements(d.el, "=" + k.toLowerCase(), d.aria[name]);
      });
    });
  })();
  if (g.navigator && host.userActive) {
    var UserActivation = function UserActivation() { throw new TypeError("Illegal constructor"); };
    Object.defineProperty(UserActivation.prototype, Symbol.toStringTag, { value: "UserActivation", configurable: true });
    ["hasBeenActive", "isActive"].forEach(function (k, i) {
      Object.defineProperty(UserActivation.prototype, k, { get: { ["get " + k]: function () { return host.userActive(i === 1); } }["get " + k], enumerable: true, configurable: true });
    });
    def(g, "UserActivation", UserActivation);
    var activation = Object.create(UserActivation.prototype);
    Object.defineProperty(g.navigator, "userActivation", { get: function userActivation() { if (this !== g.navigator) throw new TypeError("Illegal invocation"); return activation; }, enumerable: true, configurable: true });
  }
  // <output>: its value is its text; its default value what it had before
  // a script set one (what reset gives back).
  if (g.HTMLOutputElement) {
    Object.defineProperty(g.HTMLOutputElement.prototype, "value", { enumerable: true, configurable: true,
      get: function value() { return this.textContent; },
      set: function value(v) { v = String(v); if (host.outputDefault(this) === undefined) host.outputDefault(this, this.textContent); this.textContent = v; } });
    Object.defineProperty(g.HTMLOutputElement.prototype, "defaultValue", { enumerable: true, configurable: true,
      get: function defaultValue() { var d = host.outputDefault(this); return d === undefined ? this.textContent : d; },
      set: function defaultValue(v) { v = String(v); if (host.outputDefault(this) !== undefined) host.outputDefault(this, v); else this.textContent = v; } });
  }

  // --------------------------------------------------------- FormData --
  // A form's own elements, even with a control named "elements".
  var formElements = (function () {
    for (var p = g.HTMLFormElement.prototype; p; p = Object.getPrototypeOf(p)) {
      var d = Object.getOwnPropertyDescriptor(p, "elements");
      if (d) return d.get;
    }
  })();
  var buildingEntries = new WeakSet();
  var dirNamed = new Set(["hidden", "text", "search", "tel", "url", "email", "password", "submit"]); // (the types dirname's for)
  var toWell = String.prototype.toWellFormed;
  function wellFormed(s) { return toWell.call(s); }
  function FormData(form, submitter) {
    this[$$list] = [];
    var F = g.HTMLFormElement; // (none in a worker)
    if (form === undefined) return;
    if (!F || !(form instanceof F) && !(host.isNode(form) && form.localName === "form")) throw new TypeError("Failed to construct 'FormData': parameter 1 is not of type 'HTMLFormElement'.");
    if (submitter !== undefined && submitter !== null) {
      var st = submitter.localName === "button" ? (submitter.getAttribute("type") || "submit").toLowerCase() : submitter.localName === "input" ? submitter.type : "";
      if (!(submitter instanceof g.HTMLElement) || !(st === "submit" || st === "image" || submitter.localName === "button" && st !== "reset" && st !== "button"))
        throw new TypeError("Failed to construct 'FormData': The specified element is not a submit button.");
      if (submitter.form !== form) throw new DOMException("Failed to construct 'FormData': The specified element is not owned by this form element.", "NotFoundError");
    } else submitter = null;
    if (buildingEntries.has(form)) throw new DOMException("Failed to construct 'FormData': The form is constructing its entry list.", "InvalidStateError");
    // (its controls' names and values, whole characters)
    var list = this[$$list], add = function (k, v) { list.push([wellFormed(k), typeof v === "string" ? wellFormed(v) : v]); };
    var els = host.formControls(form);
    for (var i = 0; i < els.length; i++) {
      var el = els[i];
      if (el.closest("datalist") || (faceElements.has(el) ? faceDisabled(el) : el.matches(":disabled"))) continue;
      var t = el.localName === "input" ? String(el.type).toLowerCase() : el.localName === "button" ? String(el.type).toLowerCase() : "";
      if (faceValues.has(el)) {
        var fv = faceValues.get(el);
        if (fv instanceof FormData) { var fl = fv[$$list]; for (var j = 0; j < fl.length; j++) list.push([fl[j][0], fl[j][1]]); }
        else if (fv !== null && el.getAttribute("name")) add(el.getAttribute("name"), fv);
        continue;
      }
      var name = el.name;
      if (el.localName === "button" || t === "submit" || t === "button" || t === "reset" || t === "image") {
        if (el !== submitter) continue;
        if (t === "image") { var pre = name ? name + "." : ""; add(pre + "x", "0"); add(pre + "y", "0"); continue; }
      }
      if (!name || el.localName === "fieldset" || el.localName === "output" || el.localName === "object") continue;
      if ((t === "checkbox" || t === "radio") && !el.checked) continue;
      if (el.localName === "select") {
        var so = el.selectedOptions;
        for (var k = 0; k < so.length; k++) if (!so[k].disabled) add(name, so[k].value);
        continue;
      }
      if (t === "file") {
        var fs = el.files;
        if (!fs || !fs.length) add(name, new File([], "", { type: "application/octet-stream" }));
        else for (var m = 0; m < fs.length; m++) add(name, fs[m]);
        continue;
      }
      if (t === "hidden" && name.toLowerCase() === "_charset_") { add(name, "UTF-8"); continue; }
      var ta = el.localName === "textarea";
      add(name, ta ? host.wrappedValue(el) : String(el.value));
      var dn = ta || el.localName === "input" && dirNamed.has(t) ? el.getAttribute("dirname") : null;
      if (dn) add(dn, el.matches(":dir(rtl)") ? "rtl" : "ltr");
    }
    buildingEntries.add(form);
    var told = Object.create(FormData.prototype); // (another object, of the same entries)
    told[$$list] = list;
    try { form.dispatchEvent(new g.FormDataEvent("formdata", { bubbles: true, formData: told })); }
    finally { buildingEntries.delete(form); }
    this[$$list] = told[$$list].slice();
  }
  FormData.prototype = {
    append: function (k, v, name) { formFile("append", arguments); this[$$list].push([String(k), formValue(v, name)]); },
    set: function (k, v, name) {
      // (in the first entry's place of that name, the others gone)
      formFile("set", arguments);
      k = String(k); v = formValue(v, name);
      var l = this[$$list], i = l.findIndex(function (p) { return p[0] === k; });
      if (i < 0) { l.push([k, v]); return; }
      l[i] = [k, v];
      for (var j = l.length - 1; j > i; j--) if (l[j][0] === k) l.splice(j, 1);
    },
    [$$changed]: function () {}
  };
  // (the rest as URLSearchParams has them, but functions of its own)
  ["delete", "get", "getAll", "has", "forEach", "keys", "values", "entries"].forEach(function (k) {
    var f = URLSearchParams.prototype[k];
    FormData.prototype[k] = { [k]() { return f.apply(this, arguments); } }[k];
  });
  def(FormData.prototype, Symbol.iterator, FormData.prototype.entries);
  function formFile(what, args) { // (with a file's name, it's to be a Blob)
    if (args.length > 2 && !isBlob(args[1])) throw new TypeError("Failed to execute '" + what + "' on 'FormData': parameter 2 is not of type 'Blob'.");
  }
  // formValue is an entry's value: a string, or a File (a Blob that isn't
  // one becomes one, named "blob" or as given).
  function formValue(v, name) {
    if (!(isBlob(v))) return String(v);
    var file = v instanceof File || "name" in v[$$slot]; // (another window's too)
    if (file && name === undefined) return v;
    return new File([v], name === undefined ? "blob" : String(name), { type: v.type, lastModified: file ? v.lastModified : undefined });
  }
  def(g, "FormData", FormData);

  // A body as the host takes it, and the content type it implies.
  function bodyOf(b) {
    if (b === undefined || b === null) return { body: "", type: null };
    if (typeof b === "string") return { body: b, type: "text/plain;charset=UTF-8" };
    if (isParams(b)) return { body: b.toString(), type: "application/x-www-form-urlencoded;charset=UTF-8" };
    if (isForm(b)) {
      // multipart/form-data, files' bytes as they are.
      var bd = "----zeropoint" + Math.random().toString(36).slice(2);
      var esc = function (x) { return String(x).replace(/"/g, "%22").replace(/\r/g, "%0D").replace(/\n/g, "%0A"); };
      var parts = [];
      b[$$list].forEach(function (p) {
        var head = "--" + bd + "\r\nContent-Disposition: form-data; name=\"" + esc(String(p[0]).replace(/\r?\n|\r/g, "\r\n")) + "\"";
        if (isBlob(p[1])) {
          parts.push(head + "; filename=\"" + esc(p[1].name === undefined ? "blob" : p[1].name) + "\"\r\nContent-Type: " + (p[1].type || "application/octet-stream") + "\r\n\r\n", p[1], "\r\n");
        } else parts.push(head + "\r\n\r\n" + String(p[1]).replace(/\r?\n|\r/g, "\r\n") + "\r\n");
      });
      parts.push("--" + bd + "--\r\n");
      return { body: blobBuffer(new Blob(parts)), type: "multipart/form-data; boundary=" + bd };
    }
    if (isBlob(b)) return { body: blobBuffer(b), type: b.type || null };
    if (isArrayBuffer(b)) return { body: b, type: null };
    if (ArrayBuffer.isView(b)) return { body: b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength), type: null };
    return { body: String(b), type: "text/plain;charset=UTF-8" };
  }

  if (host.beaconHook) host.beaconHook(function (b) {
    if (b instanceof g.ReadableStream) throw new TypeError("Failed to execute 'sendBeacon' on 'Navigator': sendBeacon cannot have a ReadableStream body.");
    var x = bodyOf(b);
    return [x.body, x.type];
  });

  // ---------------------------------------------------------- Headers --
  // The Fetch standard's Headers: names and values checked, values
  // normalized, a guard saying what may change (request headers drop
  // what scripts may not set; immutable ones throw), iterated sorted and
  // combined. [$$map] is the header list: [lowercased name, value] pairs.
  var $$guard = host.priv("headersGuard");
  function byteString(v, what) {
    v = String(v);
    for (var i = 0; i < v.length; i++) if (v.charCodeAt(i) > 255)
      throw new TypeError("String contains non ISO-8859-1 code point.");
    return v;
  }
  var tokenRe = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;
  function headerName(k, what) {
    k = byteString(k, what);
    if (!tokenRe.test(k)) throw new TypeError("Invalid name");
    return k;
  }
  function headerValue(v, what) {
    v = byteString(v, what).replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, "");
    if (/[\0\r\n]/.test(v)) throw new TypeError("Invalid value");
    return v;
  }
  // splitValues is the Fetch standard's "get, decode, and split".
  function splitValues(v) {
    var out = [], cur = "", i = 0;
    while (i < v.length) {
      var c = v[i];
      if (c === '"') {
        var j = i + 1;
        while (j < v.length && v[j] !== '"') j += v[j] === "\\" ? 2 : 1;
        cur += v.slice(i, j + 1); i = j + 1;
      } else if (c === ",") { out.push(cur.replace(/^[\t ]+|[\t ]+$/g, "")); cur = ""; i++; }
      else { cur += c; i++; }
    }
    out.push(cur.replace(/^[\t ]+|[\t ]+$/g, ""));
    return out;
  }
  var forbiddenNames = new Set(["accept-charset", "accept-encoding", "access-control-request-headers", "access-control-request-method",
    "connection", "content-length", "cookie", "cookie2", "date", "dnt", "expect", "host", "keep-alive", "origin", "referer",
    "set-cookie", "te", "trailer", "transfer-encoding", "upgrade", "via", "available-dictionary", "dictionary-id"]);
  function forbiddenRequestHeader(k, v) {
    k = k.toLowerCase();
    if (forbiddenNames.has(k) || k.indexOf("proxy-") === 0 || k.indexOf("sec-") === 0) return true;
    if (k === "x-http-method" || k === "x-http-method-override" || k === "x-method-override")
      return splitValues(v).some(function (m) { m = m.toUpperCase(); return m === "CONNECT" || m === "TRACE" || m === "TRACK"; });
    return false;
  }
  function forbiddenResponseName(k) { k = k.toLowerCase(); return k === "set-cookie" || k === "set-cookie2"; }
  function unsafeByte(v) { return /[\x00-\x08\x0a-\x1f"():<>?@\[\\\]{}\x7f]/.test(v); }
  function corsSafelisted(k, v) {
    if (v.length > 128) return false;
    switch (k.toLowerCase()) {
    case "accept": return !unsafeByte(v);
    case "accept-language": case "content-language": return /^[0-9A-Za-z *,\-.;=]*$/.test(v);
    case "content-type":
      if (unsafeByte(v)) return false;
      var mt = v.split(";")[0].replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, "").toLowerCase();
      return mt === "application/x-www-form-urlencoded" || mt === "multipart/form-data" || mt === "text/plain";
    }
    return false;
  }
  function noCorsName(k) { k = k.toLowerCase(); return k === "accept" || k === "accept-language" || k === "content-language" || k === "content-type"; }
  function listGet(list, k) {
    var out = null;
    for (var i = 0; i < list.length; i++) if (list[i][0] === k) out = out === null ? list[i][1] : out + ", " + list[i][1];
    return out;
  }
  function headersOf(h, what) {
    if (!h || !Array.isArray(h[$$map])) throw new TypeError("Failed to execute '" + what + "' on 'Headers': Illegal invocation");
    return h;
  }
  function checkMutable(h, what) {
    if (h[$$guard] === "immutable") throw new TypeError("Failed to execute '" + what + "' on 'Headers': Headers are immutable");
  }
  // appendHeader is "append" for a Headers object (checked).
  function appendHeader(h, k, v, what) {
    k = headerName(k, what); v = headerValue(v, what);
    checkMutable(h, what);
    var g = h[$$guard], lk = k.toLowerCase();
    if (g === "request" && forbiddenRequestHeader(k, v)) return;
    if (g === "request-no-cors") {
      var cur = listGet(h[$$map], lk);
      if (!noCorsName(k) || !corsSafelisted(k, cur === null ? v : cur + ", " + v)) return;
    }
    if (g === "response" && forbiddenResponseName(k)) return;
    h[$$map].push([lk, v, k]);
  }
  function fillHeaders(h, init, what) {
    if (init === undefined) return;
    if (init === null || (typeof init !== "object" && typeof init !== "function"))
      throw new TypeError("Failed to construct 'Headers': The provided value is not of type '(record<ByteString, ByteString> or sequence<sequence<ByteString>>)'.");
    var it = init[Symbol.iterator];
    if (it !== undefined && it !== null) {
      if (typeof it !== "function") throw new TypeError("Failed to construct 'Headers': The object must have a callable @@iterator property.");
      var pairs = [];
      for (var p of init) {
        if (p === null || typeof p !== "object" && typeof p !== "function") throw new TypeError("Failed to construct 'Headers': The provided value cannot be converted to a sequence.");
        var arr = Array.from(p);
        if (arr.length !== 2) throw new TypeError("Failed to construct 'Headers': Invalid value");
        pairs.push(arr);
      }
      pairs.forEach(function (q) { appendHeader(h, q[0], q[1], what); });
      return;
    }
    var keys = Reflect.ownKeys(init), recs = [];
    for (var i = 0; i < keys.length; i++) {
      var key = keys[i];
      var d = Reflect.getOwnPropertyDescriptor(init, key);
      if (d && d.enumerable && typeof key === "symbol") throw new TypeError("Cannot convert a Symbol value to a string");
      if (d && d.enumerable) recs.push([byteString(key, what), byteString(init[key], what)]);
    }
    recs.forEach(function (q) { appendHeader(h, q[0], q[1], what); });
  }
  function makeHeaders(guard, init) {
    var h = Object.create(Headers.prototype);
    h[$$map] = [];
    h[$$guard] = "none";
    fillHeaders(h, init, "Headers");
    h[$$guard] = guard;
    return h;
  }
  // sortCombine: the pairs to iterate.
  function sortCombine(list) {
    var names = [], seen = {};
    list.forEach(function (p) { if (!seen[p[0]]) { seen[p[0]] = true; names.push(p[0]); } });
    names.sort(function (a, b) { return a < b ? -1 : a > b ? 1 : 0; });
    var out = [];
    names.forEach(function (n) {
      if (n === "set-cookie") list.forEach(function (p) { if (p[0] === n) out.push([n, p[1]]); });
      else out.push([n, listGet(list, n)]);
    });
    return out;
  }
  function Headers(init) {
    if (!(this instanceof Headers) || new.target === undefined) throw new TypeError("Failed to construct 'Headers': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$map] = [];
    this[$$guard] = "none";
    fillHeaders(this, init, "Headers");
  }
  var HeadersIteratorProto = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())));
  Object.defineProperty(HeadersIteratorProto, "next", { writable: true, configurable: true, enumerable: true, value: function next() {
    var st = this && this[$$slot];
    if (!st || !st.headers) throw new TypeError("Illegal invocation");
    var pairs = sortCombine(st.headers[$$map]);
    if (st.i >= pairs.length) return { value: undefined, done: true };
    var p = pairs[st.i++];
    return { value: st.kind === "key" ? p[0] : st.kind === "value" ? p[1] : [p[0], p[1]], done: false };
  } });
  Object.defineProperty(HeadersIteratorProto, Symbol.toStringTag, { value: "Headers Iterator", configurable: true });
  function headersIterator(h, kind, what) {
    headersOf(h, what);
    var it = Object.create(HeadersIteratorProto);
    it[$$slot] = { headers: h, kind: kind, i: 0 };
    return it;
  }
  var headerMethods = {
    append: function append(k, v) {
      headersOf(this, "append");
      if (arguments.length < 2) throw new TypeError("Failed to execute 'append' on 'Headers': 2 arguments required, but only " + arguments.length + " present.");
      appendHeader(this, k, v, "append");
    },
    delete: function (k) {
      headersOf(this, "delete");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'delete' on 'Headers': 1 argument required, but only 0 present.");
      k = headerName(k, "delete");
      checkMutable(this, "delete");
      var g = this[$$guard], lk = k.toLowerCase();
      if (g === "request" && forbiddenRequestHeader(k, "")) return;
      if (g === "request-no-cors" && !noCorsName(k)) return;
      if (g === "response" && forbiddenResponseName(k)) return;
      this[$$map] = this[$$map].filter(function (p) { return p[0] !== lk; });
    },
    get: function get(k) {
      headersOf(this, "get");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'get' on 'Headers': 1 argument required, but only 0 present.");
      return listGet(this[$$map], headerName(k, "get").toLowerCase());
    },
    getSetCookie: function getSetCookie() {
      headersOf(this, "getSetCookie");
      return this[$$map].filter(function (p) { return p[0] === "set-cookie"; }).map(function (p) { return p[1]; });
    },
    has: function has(k) {
      headersOf(this, "has");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'has' on 'Headers': 1 argument required, but only 0 present.");
      return listGet(this[$$map], headerName(k, "has").toLowerCase()) !== null;
    },
    set: function set(k, v) {
      headersOf(this, "set");
      if (arguments.length < 2) throw new TypeError("Failed to execute 'set' on 'Headers': 2 arguments required, but only " + arguments.length + " present.");
      k = headerName(k, "set"); v = headerValue(v, "set");
      checkMutable(this, "set");
      var g = this[$$guard], lk = k.toLowerCase();
      if (g === "request" && forbiddenRequestHeader(k, v)) return;
      if (g === "request-no-cors" && (!noCorsName(k) || !corsSafelisted(k, v))) return;
      if (g === "response" && forbiddenResponseName(k)) return;
      var list = this[$$map], done = false;
      this[$$map] = list.filter(function (p) {
        if (p[0] !== lk) return true;
        if (done) return false;
        done = true; p[1] = v; return true;
      });
      if (!done) this[$$map].push([lk, v]);
    },
    forEach: function forEach(f, t) {
      headersOf(this, "forEach");
      if (typeof f !== "function") throw new TypeError("Failed to execute 'forEach' on 'Headers': The callback provided as parameter 1 is not a function.");
      for (var i = 0; ; i++) {
        var pairs = sortCombine(this[$$map]);
        if (i >= pairs.length) break;
        runnable(f);
        f.call(t, pairs[i][1], pairs[i][0], this);
      }
    },
    keys: function keys() { return headersIterator(this, "key", "keys"); },
    values: function values() { return headersIterator(this, "value", "values"); },
    entries: function entries() { return headersIterator(this, "key+value", "entries"); },
  };
  Object.keys(headerMethods).forEach(function (k) {
    Object.defineProperty(Headers.prototype, k, { value: headerMethods[k], writable: true, enumerable: true, configurable: true });
  });
  Object.defineProperty(Headers.prototype, Symbol.iterator, { value: headerMethods.entries, writable: true, configurable: true });
  Object.defineProperty(Headers.prototype, Symbol.toStringTag, { value: "Headers", configurable: true });
  def(g, "Headers", Headers);

  // ---------------------------------------------------------- streams --
  // The Streams standard, its algorithms as it has them: readable streams
  // (default and byte streams, with their readers, BYOB requests, teeing,
  // piping and async iteration), writable and transform streams, and the
  // queuing strategies. fetch's Response.body is a byte stream, filled as
  // the network gives the body. A stream's internal record is at $$sst
  // (Request and Response look at its disturbed).
  var $$sst = host.priv("streamState");
  function noop() {}
  function handled(p) { p.catch(noop); return p; }
  function deferred() {
    var d = {};
    d.promise = new Promise(function (res, rej) { d.resolve = res; d.reject = rej; });
    return d;
  }
  function illegal() { throw new TypeError("Illegal constructor"); }
  function iterResult(value, done) { return { done: done, value: value }; } // (in the order Chrome has them)
  var SX = (function () {
    // The intrinsics, as they were (pages may patch the globals).
    var P = Promise, pThen = Promise.prototype.then, rApply = Reflect.apply;
    var isView = ArrayBuffer.isView, abSlice = ArrayBuffer.prototype.slice, abTransfer = ArrayBuffer.prototype.transfer;
    var abDetached = (Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "detached") || {}).get;
    var TA = Object.getPrototypeOf(Uint8Array.prototype);
    var taTag = Object.getOwnPropertyDescriptor(TA, Symbol.toStringTag).get;
    var taBuffer = Object.getOwnPropertyDescriptor(TA, "buffer").get, taOffset = Object.getOwnPropertyDescriptor(TA, "byteOffset").get;
    var taLength = Object.getOwnPropertyDescriptor(TA, "byteLength").get, taCount = Object.getOwnPropertyDescriptor(TA, "length").get;
    var dvBuffer = Object.getOwnPropertyDescriptor(DataView.prototype, "buffer").get, dvOffset = Object.getOwnPropertyDescriptor(DataView.prototype, "byteOffset").get;
    var dvLength = Object.getOwnPropertyDescriptor(DataView.prototype, "byteLength").get;
    var U8 = Uint8Array, DV = DataView, AB = ArrayBuffer;
    var ctors = {};
    ["Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "Float16Array",
      "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array"].forEach(function (n) { if (typeof g[n] === "function") ctors[n] = g[n]; });
    var qmt = typeof g.queueMicrotask === "function" ? g.queueMicrotask.bind(g) : function (f) { pThen.call(P.resolve(), f); };

    function newPromise() {
      var d = { state: "pending" }, res, rej;
      d.promise = new P(function (a, b) { res = a; rej = b; });
      d.resolve = function (v) { if (d.state === "pending") d.state = "resolved"; res(v); };
      d.reject = function (e) { if (d.state === "pending") d.state = "rejected"; rej(e); };
      return d;
    }
    // (WebIDL's: a new promise, even of a promise, which takes it ticks)
    function resolvedWith(v) { return new P(function (res) { res(v); }); }
    function rejectedWith(e) { return new P(function (res, rej) { rej(e); }); }
    // upon reacts to p; what it isn't told to react to is nobody's to hear of.
    function upon(p, f, r) { pThen.call(p, f, r || noop); }
    function setHandled(p) { pThen.call(p, undefined, noop); }
    function transformP(p, f, r) { return pThen.call(p, f, r); }
    // A promise of calling f (an exception a rejection).
    function promiseCall(f, self, args) {
      try { return resolvedWith(rApply(f, self, args)); } catch (e) { return rejectedWith(e); }
    }

    // ArrayBuffers and views.
    function detached(b) { return abDetached ? abDetached.call(b) : false; }
    function transfer(b) { return abTransfer.call(b); }
    function taName(v) { return taTag.call(v); }
    function viewBuffer(v) { return taName(v) !== undefined ? taBuffer.call(v) : dvBuffer.call(v); }
    function viewOffset(v) { return taName(v) !== undefined ? taOffset.call(v) : dvOffset.call(v); }
    function viewLength(v) { return taName(v) !== undefined ? taLength.call(v) : dvLength.call(v); }
    function abLength(b) { return abByteLength.call(b); }
    function copyBytes(to, toAt, from, fromAt, n) { new U8(to, toAt, n).set(new U8(from, fromAt, n)); }
    function cloneAsUint8Array(v) { return new U8(abSlice.call(viewBuffer(v), viewOffset(v), viewOffset(v) + viewLength(v))); }

    // WebIDL's conversions.
    function dict(v, what) {
      if (v === undefined || v === null) return null;
      if (typeof v !== "object" && typeof v !== "function") throw new TypeError(what + " is not an object.");
      return v;
    }
    function member(d, k) { return d === null ? undefined : d[k]; }
    function callback(f, what) {
      if (f === undefined) return undefined;
      if (typeof f !== "function") throw new TypeError(what + " is not a function.");
      return f;
    }
    function enforceRange(v, what) {
      var x = Number(v);
      if (x !== x || x === Infinity || x === -Infinity) throw new TypeError(what + " is not a finite number.");
      x = Math.trunc(x);
      if (x < 0 || x > 9007199254740991) throw new TypeError(what + " is outside the range of an unsigned long long.");
      return x;
    }
    // A QueuingStrategy: {highWaterMark, size}, read as a dictionary is.
    function strategyDict(v) {
      var d = dict(v, "The strategy");
      var hwm = member(d, "highWaterMark");
      if (hwm !== undefined) hwm = Number(hwm);
      var size = callback(member(d, "size"), "The strategy's size");
      return { highWaterMark: hwm, size: size };
    }
    function extractHWM(st, dflt) {
      if (st.highWaterMark === undefined) return dflt;
      var h = st.highWaterMark;
      if (h !== h || h < 0) throw new RangeError("The highWaterMark is invalid.");
      return h;
    }
    function extractSize(st) {
      var size = st.size;
      if (size === undefined) return function () { return 1; };
      return function (chunk) { return size(chunk); }; // (called with this undefined)
    }

    // Queues with sizes.
    function resetQueue(c) { c.queue = []; c.queueTotalSize = 0; }
    function enqueueValueWithSize(c, v, size) {
      size = Number(size);
      if (!(size >= 0) || size === Infinity) throw new RangeError("The chunk's size is not a finite, non-negative number.");
      c.queue.push({ value: v, size: size });
      c.queueTotalSize += size;
    }
    function dequeueValue(c) {
      var p = c.queue.shift();
      c.queueTotalSize -= p.size;
      if (c.queueTotalSize < 0) c.queueTotalSize = 0;
      return p.value;
    }

    // Brand checks.
    function rec(o, kind) {
      var r = o !== null && (typeof o === "object" || typeof o === "function") ? o[$$sst] : undefined;
      return r && r.kind === kind ? r : null;
    }
    function need(o, kind, what) {
      var r = rec(o, kind);
      if (!r) throw new TypeError("Illegal invocation" + (what ? ": not a " + what : ""));
      return r;
    }
    function make(C, r) {
      var o = Object.create(C.prototype);
      o[$$sst] = r;
      r.obj = o;
      return o;
    }

    // ============================================== readable streams
    function initRS(s) { s.state = "readable"; s.reader = undefined; s.storedError = undefined; s.disturbed = false; }
    function isLocked(s) { return s.reader !== undefined; }
    function rsCancel(s, reason) {
      s.disturbed = true;
      if (s.state === "closed") return resolvedWith(undefined);
      if (s.state === "errored") return rejectedWith(s.storedError);
      rsClose(s);
      var r = s.reader;
      if (r && r.kind === "rsbr") {
        var reqs = r.readIntoRequests;
        r.readIntoRequests = [];
        reqs.forEach(function (q) { q.close(undefined); });
      }
      var p = s.controller.cancelSteps(reason);
      return transformP(p, noop);
    }
    function rsClose(s) {
      s.state = "closed";
      var r = s.reader;
      if (!r) return;
      r.closed.resolve(undefined);
      if (r.kind === "rsdr") {
        var reqs = r.readRequests;
        r.readRequests = [];
        reqs.forEach(function (q) { q.close(); });
      }
    }
    function rsError(s, e) {
      s.state = "errored";
      s.storedError = e;
      var r = s.reader;
      if (!r) return;
      r.closed.reject(e);
      setHandled(r.closed.promise);
      if (r.kind === "rsdr") errorReadRequests(r, e);
      else errorReadIntoRequests(r, e);
    }
    function errorReadRequests(r, e) {
      var reqs = r.readRequests;
      r.readRequests = [];
      reqs.forEach(function (q) { q.error(e); });
    }
    function errorReadIntoRequests(r, e) {
      var reqs = r.readIntoRequests;
      r.readIntoRequests = [];
      reqs.forEach(function (q) { q.error(e); });
    }
    function fulfillReadRequest(s, chunk, done) {
      var q = s.reader.readRequests.shift();
      if (done) q.close(); else q.chunk(chunk);
    }
    function fulfillReadIntoRequest(s, chunk, done) {
      var q = s.reader.readIntoRequests.shift();
      if (done) q.close(chunk); else q.chunk(chunk);
    }
    function numReadRequests(s) { return s.reader.readRequests.length; }
    function numReadIntoRequests(s) { return s.reader.readIntoRequests.length; }
    function hasDefaultReader(s) { return !!s.reader && s.reader.kind === "rsdr"; }
    function hasBYOBReader(s) { return !!s.reader && s.reader.kind === "rsbr"; }

    // Readers.
    function readerInit(r, s) {
      r.stream = s;
      s.reader = r;
      r.closed = newPromise();
      if (s.state === "closed") r.closed.resolve(undefined);
      else if (s.state === "errored") { r.closed.reject(s.storedError); setHandled(r.closed.promise); }
    }
    function readerGenericRelease(r) {
      var s = r.stream;
      var e = new TypeError("The reader was released.");
      if (s.state === "readable") r.closed.reject(e);
      else { r.closed = newPromise(); r.closed.reject(e); }
      setHandled(r.closed.promise);
      s.controller.releaseSteps();
      s.reader = undefined;
      r.stream = undefined;
    }
    function defaultReaderRelease(r) { readerGenericRelease(r); errorReadRequests(r, new TypeError("The reader was released.")); }
    function byobReaderRelease(r) { readerGenericRelease(r); errorReadIntoRequests(r, new TypeError("The reader was released.")); }
    function acquireDefaultReader(s) {
      var r = { kind: "rsdr", readRequests: [] };
      make(ReadableStreamDefaultReader, r);
      setUpDefaultReader(r, s);
      return r;
    }
    function setUpDefaultReader(r, s) {
      if (isLocked(s)) throw new TypeError("The stream is locked to a reader.");
      readerInit(r, s);
      r.readRequests = [];
    }
    function acquireBYOBReader(s) {
      var r = { kind: "rsbr", readIntoRequests: [] };
      make(ReadableStreamBYOBReader, r);
      setUpBYOBReader(r, s);
      return r;
    }
    function setUpBYOBReader(r, s) {
      if (isLocked(s)) throw new TypeError("The stream is locked to a reader.");
      if (s.controller.kind !== "rbsc") throw new TypeError("A BYOB reader needs a byte stream.");
      readerInit(r, s);
      r.readIntoRequests = [];
    }
    function defaultReaderRead(r, q) {
      var s = r.stream;
      s.disturbed = true;
      if (s.state === "closed") q.close();
      else if (s.state === "errored") q.error(s.storedError);
      else s.controller.pullSteps(q);
    }
    function byobReaderRead(r, view, min, q) {
      var s = r.stream;
      s.disturbed = true;
      if (s.state === "errored") q.error(s.storedError);
      else byteControllerPullInto(s.controller, view, min, q);
    }

    // The default controller.
    function dcCallPullIfNeeded(c) {
      if (!dcShouldCallPull(c)) return;
      if (c.pulling) { c.pullAgain = true; return; }
      c.pulling = true;
      upon(c.pullAlgorithm(), function () {
        c.pulling = false;
        if (c.pullAgain) { c.pullAgain = false; dcCallPullIfNeeded(c); }
      }, function (e) { dcError(c, e); });
    }
    function dcShouldCallPull(c) {
      var s = c.stream;
      if (!dcCanCloseOrEnqueue(c) || !c.started) return false;
      if (isLocked(s) && hasDefaultReader(s) && numReadRequests(s) > 0) return true;
      return dcDesiredSize(c) > 0;
    }
    function dcClearAlgorithms(c) { c.pullAlgorithm = undefined; c.cancelAlgorithm = undefined; c.sizeAlgorithm = undefined; }
    function dcClose(c) {
      if (!dcCanCloseOrEnqueue(c)) return;
      c.closeRequested = true;
      if (!c.queue.length) { dcClearAlgorithms(c); rsClose(c.stream); }
    }
    function dcEnqueue(c, chunk) {
      if (!dcCanCloseOrEnqueue(c)) return;
      var s = c.stream;
      if (isLocked(s) && numReadRequests(s) > 0) fulfillReadRequest(s, chunk, false);
      else {
        var size;
        try { size = c.sizeAlgorithm(chunk); } catch (e) { dcError(c, e); throw e; }
        try { enqueueValueWithSize(c, chunk, size); } catch (e) { dcError(c, e); throw e; }
      }
      dcCallPullIfNeeded(c);
    }
    function dcError(c, e) {
      if (c.stream.state !== "readable") return;
      resetQueue(c);
      dcClearAlgorithms(c);
      rsError(c.stream, e);
    }
    function dcDesiredSize(c) {
      var st = c.stream.state;
      if (st === "errored") return null;
      if (st === "closed") return 0;
      return c.strategyHWM - c.queueTotalSize;
    }
    function dcHasBackpressure(c) { return !dcShouldCallPull(c); }
    function dcCanCloseOrEnqueue(c) { return !c.closeRequested && c.stream.state === "readable"; }
    function setUpDefaultController(s, c, start, pull, cancel, hwm, size) {
      c.stream = s;
      resetQueue(c);
      c.started = c.closeRequested = c.pullAgain = c.pulling = false;
      c.sizeAlgorithm = size;
      c.strategyHWM = hwm;
      c.pullAlgorithm = pull;
      c.cancelAlgorithm = cancel;
      c.cancelSteps = function (reason) { resetQueue(c); var r = c.cancelAlgorithm(reason); dcClearAlgorithms(c); return r; };
      c.pullSteps = function (q) {
        if (c.queue.length) {
          var chunk = dequeueValue(c);
          if (c.closeRequested && !c.queue.length) { dcClearAlgorithms(c); rsClose(s); }
          else dcCallPullIfNeeded(c);
          q.chunk(chunk);
        } else {
          s.reader.readRequests.push(q);
          dcCallPullIfNeeded(c);
        }
      };
      c.releaseSteps = noop;
      s.controller = c;
      var startResult = start();
      upon(resolvedWith(startResult), function () { c.started = true; dcCallPullIfNeeded(c); }, function (r) { dcError(c, r); });
    }

    // The byte stream controller.
    function bcCallPullIfNeeded(c) {
      if (!bcShouldCallPull(c)) return;
      if (c.pulling) { c.pullAgain = true; return; }
      c.pulling = true;
      upon(c.pullAlgorithm(), function () {
        c.pulling = false;
        if (c.pullAgain) { c.pullAgain = false; bcCallPullIfNeeded(c); }
      }, function (e) { bcError(c, e); });
    }
    function bcShouldCallPull(c) {
      var s = c.stream;
      if (s.state !== "readable" || c.closeRequested || !c.started) return false;
      if (hasDefaultReader(s) && numReadRequests(s) > 0) return true;
      if (hasBYOBReader(s) && numReadIntoRequests(s) > 0) return true;
      return bcDesiredSize(c) > 0;
    }
    function bcDesiredSize(c) {
      var st = c.stream.state;
      if (st === "errored") return null;
      if (st === "closed") return 0;
      return c.strategyHWM - c.queueTotalSize;
    }
    function bcClearAlgorithms(c) { c.pullAlgorithm = undefined; c.cancelAlgorithm = undefined; }
    function bcClearPendingPullIntos(c) { bcInvalidateBYOBRequest(c); c.pendingPullIntos = []; }
    function bcClose(c) {
      var s = c.stream;
      if (c.closeRequested || s.state !== "readable") return;
      if (c.queueTotalSize > 0) { c.closeRequested = true; return; }
      if (c.pendingPullIntos.length) {
        var first = c.pendingPullIntos[0];
        if (first.bytesFilled % first.elementSize !== 0) {
          var e = new TypeError("The stream was closed with a partial element filled.");
          bcError(c, e);
          throw e;
        }
      }
      bcClearAlgorithms(c);
      rsClose(s);
    }
    function bcCommitPullIntoDescriptor(s, d) {
      var done = false;
      if (s.state === "closed") done = true;
      var filled = bcConvertPullIntoDescriptor(d);
      if (d.readerType === "default") fulfillReadRequest(s, filled, done);
      else fulfillReadIntoRequest(s, filled, done);
    }
    function bcConvertPullIntoDescriptor(d) {
      var buffer = transfer(d.buffer);
      return new d.viewConstructor(buffer, d.byteOffset, d.bytesFilled / d.elementSize);
    }
    function bcEnqueue(c, chunk) {
      var s = c.stream;
      if (c.closeRequested || s.state !== "readable") return;
      var buffer = viewBuffer(chunk), byteOffset = viewOffset(chunk), byteLength = viewLength(chunk);
      if (detached(buffer)) throw new TypeError("The chunk's buffer is detached.");
      var transferred = transfer(buffer);
      if (c.pendingPullIntos.length) {
        var first = c.pendingPullIntos[0];
        if (detached(first.buffer)) throw new TypeError("The BYOB request's buffer is detached.");
        bcInvalidateBYOBRequest(c);
        first.buffer = transfer(first.buffer);
        if (first.readerType === "none") bcEnqueueDetachedPullIntoToQueue(c, first);
      }
      if (hasDefaultReader(s)) {
        bcProcessReadRequestsUsingQueue(c);
        if (numReadRequests(s) === 0) bcEnqueueChunkToQueue(c, transferred, byteOffset, byteLength);
        else {
          if (c.pendingPullIntos.length) bcShiftPendingPullInto(c);
          fulfillReadRequest(s, new U8(transferred, byteOffset, byteLength), false);
        }
      } else if (hasBYOBReader(s)) {
        bcEnqueueChunkToQueue(c, transferred, byteOffset, byteLength);
        bcProcessPullIntoDescriptorsUsingQueue(c).forEach(function (d) { bcCommitPullIntoDescriptor(s, d); });
      } else bcEnqueueChunkToQueue(c, transferred, byteOffset, byteLength);
      bcCallPullIfNeeded(c);
    }
    function bcEnqueueChunkToQueue(c, buffer, byteOffset, byteLength) {
      c.queue.push({ buffer: buffer, byteOffset: byteOffset, byteLength: byteLength });
      c.queueTotalSize += byteLength;
    }
    function bcEnqueueClonedChunkToQueue(c, buffer, byteOffset, byteLength) {
      var clone;
      try { clone = abSlice.call(buffer, byteOffset, byteOffset + byteLength); } catch (e) { bcError(c, e); throw e; }
      bcEnqueueChunkToQueue(c, clone, 0, byteLength);
    }
    function bcEnqueueDetachedPullIntoToQueue(c, d) {
      if (d.bytesFilled > 0) bcEnqueueClonedChunkToQueue(c, d.buffer, d.byteOffset, d.bytesFilled);
      bcShiftPendingPullInto(c);
    }
    function bcError(c, e) {
      var s = c.stream;
      if (s.state !== "readable") return;
      bcClearPendingPullIntos(c);
      resetQueue(c);
      bcClearAlgorithms(c);
      rsError(s, e);
    }
    function bcFillHeadPullIntoDescriptor(c, size, d) { d.bytesFilled += size; }
    function bcFillPullIntoDescriptorFromQueue(c, d) {
      var maxBytesToCopy = Math.min(c.queueTotalSize, d.byteLength - d.bytesFilled);
      var maxBytesFilled = d.bytesFilled + maxBytesToCopy;
      var remaining = maxBytesToCopy, ready = false;
      var maxAlignedBytes = maxBytesFilled - maxBytesFilled % d.elementSize;
      if (maxAlignedBytes >= d.minimumFill) { remaining = maxAlignedBytes - d.bytesFilled; ready = true; }
      while (remaining > 0) {
        var head = c.queue[0];
        var n = Math.min(remaining, head.byteLength);
        copyBytes(d.buffer, d.byteOffset + d.bytesFilled, head.buffer, head.byteOffset, n);
        if (head.byteLength === n) c.queue.shift();
        else { head.byteOffset += n; head.byteLength -= n; }
        c.queueTotalSize -= n;
        bcFillHeadPullIntoDescriptor(c, n, d);
        remaining -= n;
      }
      return ready;
    }
    function bcFillReadRequestFromQueue(c, q) {
      var e = c.queue.shift();
      c.queueTotalSize -= e.byteLength;
      bcHandleQueueDrain(c);
      q.chunk(new U8(e.buffer, e.byteOffset, e.byteLength));
    }
    function bcGetBYOBRequest(c) {
      if (c.byobRequest === null && c.pendingPullIntos.length) {
        var first = c.pendingPullIntos[0];
        var view = new U8(first.buffer, first.byteOffset + first.bytesFilled, first.byteLength - first.bytesFilled);
        var r = { kind: "byobreq", controller: c, view: view };
        make(ReadableStreamBYOBRequest, r);
        c.byobRequest = r;
      }
      return c.byobRequest;
    }
    function bcHandleQueueDrain(c) {
      if (c.queueTotalSize === 0 && c.closeRequested) { bcClearAlgorithms(c); rsClose(c.stream); }
      else bcCallPullIfNeeded(c);
    }
    function bcInvalidateBYOBRequest(c) {
      if (c.byobRequest === null) return;
      c.byobRequest.controller = undefined;
      c.byobRequest.view = null;
      c.byobRequest = null;
    }
    function bcProcessPullIntoDescriptorsUsingQueue(c) {
      var filled = [];
      while (c.pendingPullIntos.length) {
        if (c.queueTotalSize === 0) break;
        var d = c.pendingPullIntos[0];
        if (bcFillPullIntoDescriptorFromQueue(c, d)) { bcShiftPendingPullInto(c); filled.push(d); }
      }
      return filled;
    }
    function bcProcessReadRequestsUsingQueue(c) {
      var r = c.stream.reader;
      while (r.readRequests.length) {
        if (c.queueTotalSize === 0) return;
        bcFillReadRequestFromQueue(c, r.readRequests.shift());
      }
    }
    function byteControllerPullInto(c, view, min, q) {
      var s = c.stream, elementSize = 1, ctor = DV, name = taName(view);
      if (name !== undefined) { ctor = ctors[name]; elementSize = ctor.BYTES_PER_ELEMENT; }
      var minimumFill = min * elementSize;
      var byteOffset = viewOffset(view), byteLength = viewLength(view), buffer;
      try { buffer = transfer(viewBuffer(view)); } catch (e) { q.error(e); return; }
      var d = { buffer: buffer, bufferByteLength: abLength(buffer), byteOffset: byteOffset, byteLength: byteLength, bytesFilled: 0,
        minimumFill: minimumFill, elementSize: elementSize, viewConstructor: ctor, readerType: "byob" };
      if (c.pendingPullIntos.length) {
        c.pendingPullIntos.push(d);
        s.reader.readIntoRequests.push(q);
        return;
      }
      if (s.state === "closed") { q.close(new ctor(d.buffer, d.byteOffset, 0)); return; }
      if (c.queueTotalSize > 0) {
        if (bcFillPullIntoDescriptorFromQueue(c, d)) {
          var filled = bcConvertPullIntoDescriptor(d);
          bcHandleQueueDrain(c);
          q.chunk(filled);
          return;
        }
        if (c.closeRequested) {
          var e = new TypeError("The stream is closing: the read can't be filled.");
          bcError(c, e);
          q.error(e);
          return;
        }
      }
      c.pendingPullIntos.push(d);
      s.reader.readIntoRequests.push(q);
      bcCallPullIfNeeded(c);
    }
    function bcRespond(c, bytesWritten) {
      var first = c.pendingPullIntos[0], st = c.stream.state;
      if (st === "closed") {
        if (bytesWritten !== 0) throw new TypeError("bytesWritten must be 0 when the stream is closed.");
      } else {
        if (bytesWritten === 0) throw new TypeError("bytesWritten must be more than 0 while the stream is readable.");
        if (first.bytesFilled + bytesWritten > first.byteLength) throw new RangeError("bytesWritten is out of range.");
      }
      first.buffer = transfer(first.buffer);
      bcRespondInternal(c, bytesWritten);
    }
    function bcRespondInClosedState(c, first) {
      if (first.readerType === "none") bcShiftPendingPullInto(c);
      var s = c.stream;
      if (hasBYOBReader(s)) {
        var filled = [];
        while (filled.length < numReadIntoRequests(s)) filled.push(bcShiftPendingPullInto(c));
        filled.forEach(function (d) { bcCommitPullIntoDescriptor(s, d); });
      }
    }
    function bcRespondInReadableState(c, bytesWritten, d) {
      bcFillHeadPullIntoDescriptor(c, bytesWritten, d);
      var s = c.stream;
      if (d.readerType === "none") {
        bcEnqueueDetachedPullIntoToQueue(c, d);
        bcProcessPullIntoDescriptorsUsingQueue(c).forEach(function (x) { bcCommitPullIntoDescriptor(s, x); });
        return;
      }
      if (d.bytesFilled < d.minimumFill) return;
      bcShiftPendingPullInto(c);
      var rem = d.bytesFilled % d.elementSize;
      if (rem > 0) bcEnqueueClonedChunkToQueue(c, d.buffer, d.byteOffset + d.bytesFilled - rem, rem);
      d.bytesFilled -= rem;
      var filled = bcProcessPullIntoDescriptorsUsingQueue(c);
      bcCommitPullIntoDescriptor(s, d);
      filled.forEach(function (x) { bcCommitPullIntoDescriptor(s, x); });
    }
    function bcRespondInternal(c, bytesWritten) {
      var first = c.pendingPullIntos[0];
      bcInvalidateBYOBRequest(c);
      if (c.stream.state === "closed") bcRespondInClosedState(c, first);
      else bcRespondInReadableState(c, bytesWritten, first);
      bcCallPullIfNeeded(c);
    }
    function bcRespondWithNewView(c, view) {
      var first = c.pendingPullIntos[0], st = c.stream.state;
      var vlen = viewLength(view), voff = viewOffset(view), vbuf = viewBuffer(view);
      if (st === "closed") {
        if (vlen !== 0) throw new TypeError("The view's length must be 0 when the stream is closed.");
      } else if (vlen === 0) throw new TypeError("The view's length must be more than 0 while the stream is readable.");
      if (first.byteOffset + first.bytesFilled !== voff) throw new RangeError("The view's offset doesn't match the request's.");
      if (first.bufferByteLength !== abLength(vbuf)) throw new RangeError("The view's buffer isn't the request's size.");
      if (first.bytesFilled + vlen > first.byteLength) throw new RangeError("The view is too long.");
      first.buffer = transfer(vbuf);
      bcRespondInternal(c, vlen);
    }
    function bcShiftPendingPullInto(c) { return c.pendingPullIntos.shift(); }
    function setUpByteController(s, c, start, pull, cancel, hwm, autoAllocateChunkSize) {
      c.stream = s;
      c.pullAgain = c.pulling = false;
      c.byobRequest = null;
      resetQueue(c);
      c.closeRequested = c.started = false;
      c.strategyHWM = hwm;
      c.pullAlgorithm = pull;
      c.cancelAlgorithm = cancel;
      c.autoAllocateChunkSize = autoAllocateChunkSize;
      c.pendingPullIntos = [];
      c.cancelSteps = function (reason) {
        bcClearPendingPullIntos(c);
        resetQueue(c);
        var r = c.cancelAlgorithm(reason);
        bcClearAlgorithms(c);
        return r;
      };
      c.pullSteps = function (q) {
        if (c.queueTotalSize > 0) { bcFillReadRequestFromQueue(c, q); return; }
        var size = c.autoAllocateChunkSize;
        if (size !== undefined) {
          var buffer;
          try { buffer = new AB(size); } catch (e) { q.error(e); return; }
          c.pendingPullIntos.push({ buffer: buffer, bufferByteLength: size, byteOffset: 0, byteLength: size, bytesFilled: 0,
            minimumFill: 1, elementSize: 1, viewConstructor: U8, readerType: "default" });
        }
        s.reader.readRequests.push(q);
        bcCallPullIfNeeded(c);
      };
      c.releaseSteps = function () {
        if (c.pendingPullIntos.length) {
          var first = c.pendingPullIntos[0];
          first.readerType = "none";
          c.pendingPullIntos = [first];
        }
      };
      s.controller = c;
      var startResult = start();
      upon(resolvedWith(startResult), function () { c.started = true; bcCallPullIfNeeded(c); }, function (r) { bcError(c, r); });
    }

    function createReadableStream(start, pull, cancel, hwm, size) {
      var s = { kind: "rs" };
      make(ReadableStream, s);
      initRS(s);
      var c = { kind: "rsdc" };
      make(ReadableStreamDefaultController, c);
      setUpDefaultController(s, c, start, pull, cancel, hwm === undefined ? 1 : hwm, size || function () { return 1; });
      return s;
    }
    function createReadableByteStream(start, pull, cancel) {
      var s = { kind: "rs" };
      make(ReadableStream, s);
      initRS(s);
      var c = { kind: "rbsc" };
      make(ReadableByteStreamController, c);
      setUpByteController(s, c, start, pull, cancel, 0, undefined);
      return s;
    }

    // Teeing.
    function rsTee(s, cloneForBranch2) {
      return s.controller.kind === "rbsc" ? byteTee(s) : defaultTee(s, cloneForBranch2);
    }
    function defaultTee(s, cloneForBranch2) {
      var reader = acquireDefaultReader(s), reading = false, readAgain = false, canceled1 = false, canceled2 = false;
      var reason1, reason2, branch1, branch2, cancelP = newPromise();
      function pull() {
        if (reading) { readAgain = true; return resolvedWith(undefined); }
        reading = true;
        defaultReaderRead(reader, {
          chunk: function (chunk) {
            qmt(function () {
              readAgain = false;
              var chunk2 = chunk;
              if (cloneForBranch2 && !canceled2) {
                try { chunk2 = g.structuredClone(chunk); } catch (e) {
                  dcError(branch1.controller, e);
                  dcError(branch2.controller, e);
                  cancelP.resolve(rsCancel(s, e));
                  return;
                }
              }
              if (!canceled1) dcEnqueue(branch1.controller, chunk);
              if (!canceled2) dcEnqueue(branch2.controller, chunk2);
              reading = false;
              if (readAgain) pull();
            });
          },
          close: function () {
            reading = false;
            if (!canceled1) dcClose(branch1.controller);
            if (!canceled2) dcClose(branch2.controller);
            if (!canceled1 || !canceled2) cancelP.resolve(undefined);
          },
          error: function () { reading = false; }
        });
        return resolvedWith(undefined);
      }
      function cancel1(reason) {
        canceled1 = true; reason1 = reason;
        if (canceled2) cancelP.resolve(rsCancel(s, [reason1, reason2]));
        return cancelP.promise;
      }
      function cancel2(reason) {
        canceled2 = true; reason2 = reason;
        if (canceled1) cancelP.resolve(rsCancel(s, [reason1, reason2]));
        return cancelP.promise;
      }
      branch1 = createReadableStream(noop, pull, cancel1);
      branch2 = createReadableStream(noop, pull, cancel2);
      upon(reader.closed.promise, undefined, function (r) {
        dcError(branch1.controller, r);
        dcError(branch2.controller, r);
        if (!canceled1 || !canceled2) cancelP.resolve(undefined);
      });
      return [branch1, branch2];
    }
    function byteTee(s) {
      var reader = acquireDefaultReader(s), reading = false, again1 = false, again2 = false, canceled1 = false, canceled2 = false;
      var reason1, reason2, branch1, branch2, cancelP = newPromise();
      function forwardReaderError(thisReader) {
        upon(thisReader.closed.promise, undefined, function (r) {
          if (thisReader !== reader) return;
          bcError(branch1.controller, r);
          bcError(branch2.controller, r);
          if (!canceled1 || !canceled2) cancelP.resolve(undefined);
        });
      }
      function pullWithDefaultReader() {
        if (reader.kind === "rsbr") {
          byobReaderRelease(reader);
          reader = acquireDefaultReader(s);
          forwardReaderError(reader);
        }
        defaultReaderRead(reader, {
          chunk: function (chunk) {
            qmt(function () {
              again1 = again2 = false;
              var chunk1 = chunk, chunk2 = chunk;
              if (!canceled1 && !canceled2) {
                try { chunk2 = cloneAsUint8Array(chunk); } catch (e) {
                  bcError(branch1.controller, e);
                  bcError(branch2.controller, e);
                  cancelP.resolve(rsCancel(s, e));
                  return;
                }
              }
              if (!canceled1) bcEnqueue(branch1.controller, chunk1);
              if (!canceled2) bcEnqueue(branch2.controller, chunk2);
              reading = false;
              if (again1) pull1(); else if (again2) pull2();
            });
          },
          close: function () {
            reading = false;
            if (!canceled1) bcClose(branch1.controller);
            if (!canceled2) bcClose(branch2.controller);
            if (branch1.controller.pendingPullIntos.length) bcRespond(branch1.controller, 0);
            if (branch2.controller.pendingPullIntos.length) bcRespond(branch2.controller, 0);
            if (!canceled1 || !canceled2) cancelP.resolve(undefined);
          },
          error: function () { reading = false; }
        });
      }
      function pullWithBYOBReader(view, forBranch2) {
        if (reader.kind === "rsdr") {
          defaultReaderRelease(reader);
          reader = acquireBYOBReader(s);
          forwardReaderError(reader);
        }
        var byobBranch = forBranch2 ? branch2 : branch1, otherBranch = forBranch2 ? branch1 : branch2;
        byobReaderRead(reader, view, 1, {
          chunk: function (chunk) {
            qmt(function () {
              again1 = again2 = false;
              var byobCanceled = forBranch2 ? canceled2 : canceled1, otherCanceled = forBranch2 ? canceled1 : canceled2;
              if (!otherCanceled) {
                var cloned;
                try { cloned = cloneAsUint8Array(chunk); } catch (e) {
                  bcError(byobBranch.controller, e);
                  bcError(otherBranch.controller, e);
                  cancelP.resolve(rsCancel(s, e));
                  return;
                }
                if (!byobCanceled) bcRespondWithNewView(byobBranch.controller, chunk);
                bcEnqueue(otherBranch.controller, cloned);
              } else if (!byobCanceled) bcRespondWithNewView(byobBranch.controller, chunk);
              reading = false;
              if (again1) pull1(); else if (again2) pull2();
            });
          },
          close: function (chunk) {
            reading = false;
            var byobCanceled = forBranch2 ? canceled2 : canceled1, otherCanceled = forBranch2 ? canceled1 : canceled2;
            if (!byobCanceled) bcClose(byobBranch.controller);
            if (!otherCanceled) bcClose(otherBranch.controller);
            if (chunk !== undefined) {
              if (!byobCanceled) bcRespondWithNewView(byobBranch.controller, chunk);
              if (!otherCanceled && otherBranch.controller.pendingPullIntos.length) bcRespond(otherBranch.controller, 0);
            }
            if (!byobCanceled || !otherCanceled) cancelP.resolve(undefined);
          },
          error: function () { reading = false; }
        });
      }
      function pull1() {
        if (reading) { again1 = true; return resolvedWith(undefined); }
        reading = true;
        var req = bcGetBYOBRequest(branch1.controller);
        if (req === null) pullWithDefaultReader(); else pullWithBYOBReader(req.view, false);
        return resolvedWith(undefined);
      }
      function pull2() {
        if (reading) { again2 = true; return resolvedWith(undefined); }
        reading = true;
        var req = bcGetBYOBRequest(branch2.controller);
        if (req === null) pullWithDefaultReader(); else pullWithBYOBReader(req.view, true);
        return resolvedWith(undefined);
      }
      function cancel1(reason) {
        canceled1 = true; reason1 = reason;
        if (canceled2) cancelP.resolve(rsCancel(s, [reason1, reason2]));
        return cancelP.promise;
      }
      function cancel2(reason) {
        canceled2 = true; reason2 = reason;
        if (canceled1) cancelP.resolve(rsCancel(s, [reason1, reason2]));
        return cancelP.promise;
      }
      branch1 = createReadableByteStream(noop, pull1, cancel1);
      branch2 = createReadableByteStream(noop, pull2, cancel2);
      forwardReaderError(reader);
      return [branch1, branch2];
    }

    // Piping.
    function pipeTo(source, dest, preventClose, preventAbort, preventCancel, signal) {
      var reader = acquireDefaultReader(source), writer = acquireWriter(dest);
      source.disturbed = true;
      var shuttingDown = false, currentWrite = resolvedWith(undefined), result = newPromise(), abortAlgorithm, offAbort = null;
      if (signal !== undefined) {
        abortAlgorithm = function () {
          var error = signal.reason, actions = [];
          if (!preventAbort) actions.push(function () { return dest.state === "writable" ? wsAbort(dest, error) : resolvedWith(undefined); });
          if (!preventCancel) actions.push(function () { return source.state === "readable" ? rsCancel(source, error) : resolvedWith(undefined); });
          shutdownWithAction(function () { return P.all(actions.map(function (a) { return a(); })); }, true, error);
        };
        if (signal.aborted) { abortAlgorithm(); return result.promise; }
        offAbort = onAbort(signal, abortAlgorithm);
      }
      function pipeStep() {
        if (shuttingDown) return resolvedWith(true);
        // (with room there now the read's made now, as Chrome does)
        return dest.state === "writable" && writerDesiredSize(writer) > 0 ? step() : transformP(writer.ready.promise, step);
        function step() {
          if (shuttingDown) return resolvedWith(true); // (since it waited)
          return new P(function (resolveRead, rejectRead) {
            defaultReaderRead(reader, {
              chunk: function (chunk) {
                // (not within enqueue: the sink's write is a microtask on)
                qmt(function () {
                  if (!writer.stream) { resolveRead(true); return; } // (the pipe ended meanwhile)
                  currentWrite = transformP(writerWrite(writer, chunk), undefined, noop);
                  resolveRead(false);
                });
              },
              close: function () { resolveRead(true); },
              error: rejectRead
            });
          });
        }
      }
      function pipeLoop() {
        return new P(function (resolveLoop, rejectLoop) {
          function next(done) { if (done) resolveLoop(); else upon(pipeStep(), next, rejectLoop); }
          next(false);
        });
      }
      function isOrBecomesErrored(stream, promise, action) {
        if (stream.state === "errored") action(stream.storedError);
        else upon(promise, undefined, action);
      }
      function isOrBecomesClosed(stream, promise, action) {
        if (stream.state === "closed") action();
        else upon(promise, action);
      }
      isOrBecomesErrored(source, reader.closed.promise, function (e) {
        if (!preventAbort) shutdownWithAction(function () { return wsAbort(dest, e); }, true, e);
        else shutdown(true, e);
      });
      isOrBecomesErrored(dest, writer.closed.promise, function (e) {
        if (!preventCancel) shutdownWithAction(function () { return rsCancel(source, e); }, true, e);
        else shutdown(true, e);
      });
      isOrBecomesClosed(source, reader.closed.promise, function () {
        if (!preventClose) shutdownWithAction(function () { return writerCloseWithErrorPropagation(writer); });
        else shutdown();
      });
      if (wsCloseQueuedOrInFlight(dest) || dest.state === "closed") {
        var destClosed = new TypeError("The destination writable stream closed before all the data could be piped to it.");
        if (!preventCancel) shutdownWithAction(function () { return rsCancel(source, destClosed); }, true, destClosed);
        else shutdown(true, destClosed);
      }
      setHandled(pipeLoop());
      function waitForWritesToFinish() {
        var old = currentWrite;
        return transformP(currentWrite, function () { return old !== currentWrite ? waitForWritesToFinish() : undefined; });
      }
      function shutdownWithAction(action, originalIsError, originalError) {
        if (shuttingDown) return;
        shuttingDown = true;
        function doTheRest() {
          upon(action(), function () { finalize(originalIsError, originalError); }, function (e) { finalize(true, e); });
        }
        if (dest.state === "writable" && !wsCloseQueuedOrInFlight(dest)) upon(waitForWritesToFinish(), doTheRest);
        else doTheRest();
      }
      function shutdown(isError, error) {
        if (shuttingDown) return;
        shuttingDown = true;
        if (dest.state === "writable" && !wsCloseQueuedOrInFlight(dest)) upon(waitForWritesToFinish(), function () { finalize(isError, error); });
        else finalize(isError, error);
      }
      function finalize(isError, error) {
        writerRelease(writer);
        defaultReaderRelease(reader);
        if (offAbort) offAbort();
        if (isError) result.reject(error); else result.resolve(undefined);
      }
      return result.promise;
    }

    // From an iterable.
    function getIterator(obj) {
      if (obj === null || typeof obj !== "object" && typeof obj !== "function") throw new TypeError("The value is not an async iterable.");
      var method = obj == null ? undefined : obj[Symbol.asyncIterator];
      if (method === undefined || method === null) {
        var syncMethod = obj == null ? undefined : obj[Symbol.iterator];
        if (syncMethod === undefined || syncMethod === null) throw new TypeError("The value is not iterable.");
        if (typeof syncMethod !== "function") throw new TypeError("The value's @@iterator is not a function.");
        var syncIt = rApply(syncMethod, obj, []);
        if (syncIt === null || typeof syncIt !== "object" && typeof syncIt !== "function") throw new TypeError("The iterator is not an object.");
        return asyncFromSync({ iterator: syncIt, next: syncIt.next });
      }
      if (typeof method !== "function") throw new TypeError("The value's @@asyncIterator is not a function.");
      var it = rApply(method, obj, []);
      if (it === null || typeof it !== "object" && typeof it !== "function") throw new TypeError("The iterator is not an object.");
      return { iterator: it, next: it.next };
    }
    function asyncFromSync(rec) {
      function continuation(result, closeOnRejection) {
        var done = !!result.done, value = result.value, wrapper;
        try { wrapper = resolvedWith(value); } catch (e) {
          if (!done && closeOnRejection) closeSync();
          return rejectedWith(e);
        }
        return pThen.call(wrapper, function (v) { return iterResult(v, done); }, function (e) {
          if (!done && closeOnRejection) closeSync();
          throw e;
        });
      }
      function closeSync() {
        try { var r = rec.iterator["return"]; if (r !== undefined && r !== null) rApply(r, rec.iterator, []); } catch (e) {}
      }
      var it = {
        next: function (v) {
          var result;
          try {
            result = rApply(rec.next, rec.iterator, arguments.length ? [v] : []);
            if (result === null || typeof result !== "object" && typeof result !== "function") throw new TypeError("The iterator's result is not an object.");
          } catch (e) { return rejectedWith(e); }
          return continuation(result, true);
        },
        "return": function (v) {
          var result, ret;
          try {
            ret = rec.iterator["return"];
            if (ret === undefined || ret === null) return resolvedWith(iterResult(v, true));
            result = rApply(ret, rec.iterator, arguments.length ? [v] : []);
            if (result === null || typeof result !== "object" && typeof result !== "function") throw new TypeError("The iterator's result is not an object.");
          } catch (e) { return rejectedWith(e); }
          return continuation(result, false);
        }
      };
      return { iterator: it, next: it.next };
    }
    function fromIterable(obj) {
      var rec = getIterator(obj), s;
      function pull() {
        var result;
        try { result = rApply(rec.next, rec.iterator, []); } catch (e) { return rejectedWith(e); }
        return transformP(resolvedWith(result), function (r) {
          if (r === null || typeof r !== "object" && typeof r !== "function") throw new TypeError("The iterator's result is not an object.");
          if (r.done) dcClose(s.controller);
          else dcEnqueue(s.controller, r.value);
        });
      }
      function cancel(reason) {
        var it = rec.iterator, ret;
        try { ret = it["return"]; } catch (e) { return rejectedWith(e); }
        if (ret === undefined || ret === null) return resolvedWith(undefined);
        var result;
        try {
          if (typeof ret !== "function") throw new TypeError("The iterator's return is not a function.");
          result = rApply(ret, it, [reason]);
        } catch (e) { return rejectedWith(e); }
        return transformP(resolvedWith(result), function (r) {
          if (r === null || typeof r !== "object" && typeof r !== "function") throw new TypeError("The iterator's return result is not an object.");
        });
      }
      s = createReadableStream(noop, pull, cancel, 0);
      return s;
    }

    // ============================================== the readable classes
    class ReadableStream {
      constructor(underlyingSource = undefined, strategy = undefined) {
        if (underlyingSource === null) throw new TypeError("Failed to construct 'ReadableStream': The underlying source is null.");
        if (underlyingSource !== undefined && typeof underlyingSource !== "object" && typeof underlyingSource !== "function")
          throw new TypeError("Failed to construct 'ReadableStream': The underlying source is not an object.");
        var st = strategyDict(strategy);
        var src = underlyingSource === undefined ? null : underlyingSource;
        var aacs = member(src, "autoAllocateChunkSize");
        if (aacs !== undefined) aacs = enforceRange(aacs, "autoAllocateChunkSize");
        var cancel = callback(member(src, "cancel"), "cancel"), pull = callback(member(src, "pull"), "pull");
        var start = callback(member(src, "start"), "start"), type = member(src, "type");
        if (type !== undefined) {
          type = String(type);
          if (type !== "bytes") throw new TypeError("Failed to construct 'ReadableStream': The provided value '" + type + "' is not a valid enum value of type ReadableStreamType.");
        }
        var s = { kind: "rs" };
        this[$$sst] = s;
        s.obj = this;
        initRS(s);
        var startA = start ? function () { return rApply(start, src, [c.obj]); } : noop;
        var pullA = pull ? function () { return promiseCall(pull, src, [c.obj]); } : function () { return resolvedWith(undefined); };
        var cancelA = cancel ? function (r) { return promiseCall(cancel, src, [r]); } : function () { return resolvedWith(undefined); };
        var c;
        if (type === "bytes") {
          if (st.size !== undefined) throw new RangeError("Failed to construct 'ReadableStream': A byte stream's strategy can't have a size.");
          var hwm = extractHWM(st, 0);
          if (aacs === 0) throw new TypeError("Failed to construct 'ReadableStream': autoAllocateChunkSize must be more than 0.");
          c = { kind: "rbsc" };
          make(ReadableByteStreamController, c);
          setUpByteController(s, c, startA, pullA, cancelA, hwm, aacs);
        } else {
          var size = extractSize(st), hwm2 = extractHWM(st, 1);
          c = { kind: "rsdc" };
          make(ReadableStreamDefaultController, c);
          setUpDefaultController(s, c, startA, pullA, cancelA, hwm2, size);
        }
      }
      static from(asyncIterable) { return fromIterable(asyncIterable).obj; }
      get locked() { return isLocked(need(this, "rs", "ReadableStream")); }
      cancel(reason = undefined) {
        var s = rec(this, "rs");
        if (!s) return rejectedWith(new TypeError("Illegal invocation"));
        if (isLocked(s)) return rejectedWith(new TypeError("Cannot cancel a stream that's locked to a reader."));
        return rsCancel(s, reason);
      }
      getReader(options = undefined) {
        var s = need(this, "rs", "ReadableStream");
        var d = dict(options, "The options"), mode = member(d, "mode");
        if (mode === undefined) return acquireDefaultReader(s).obj;
        mode = String(mode);
        if (mode !== "byob") throw new TypeError("Failed to execute 'getReader' on 'ReadableStream': The provided value '" + mode + "' is not a valid enum value of type ReadableStreamReaderMode.");
        return acquireBYOBReader(s).obj;
      }
      pipeThrough(transform, options = undefined) {
        var s = need(this, "rs", "ReadableStream");
        var t = dict(transform, "The transform");
        if (t === null) throw new TypeError("Failed to execute 'pipeThrough' on 'ReadableStream': The transform is not an object.");
        var readable = t.readable, rr = rec(readable, "rs");
        if (!rr) throw new TypeError("Failed to execute 'pipeThrough' on 'ReadableStream': readable is not a ReadableStream.");
        var writable = t.writable, wr = rec(writable, "ws");
        if (!wr) throw new TypeError("Failed to execute 'pipeThrough' on 'ReadableStream': writable is not a WritableStream.");
        var o = pipeOptions(options);
        if (isLocked(s)) throw new TypeError("Failed to execute 'pipeThrough' on 'ReadableStream': The stream is locked.");
        if (wsLocked(wr)) throw new TypeError("Failed to execute 'pipeThrough' on 'ReadableStream': The writable stream is locked.");
        setHandled(pipeTo(s, wr, o.preventClose, o.preventAbort, o.preventCancel, o.signal));
        return readable;
      }
      pipeTo(destination, options = undefined) {
        var s = rec(this, "rs");
        if (!s) return rejectedWith(new TypeError("Illegal invocation"));
        var wr = rec(destination, "ws");
        if (!wr) return rejectedWith(new TypeError("Failed to execute 'pipeTo' on 'ReadableStream': The destination is not a WritableStream."));
        var o;
        try { o = pipeOptions(options); } catch (e) { return rejectedWith(e); }
        if (isLocked(s)) return rejectedWith(new TypeError("Failed to execute 'pipeTo' on 'ReadableStream': The stream is locked."));
        if (wsLocked(wr)) return rejectedWith(new TypeError("Failed to execute 'pipeTo' on 'ReadableStream': The destination is locked."));
        return pipeTo(s, wr, o.preventClose, o.preventAbort, o.preventCancel, o.signal);
      }
      tee() {
        var s = need(this, "rs", "ReadableStream");
        return rsTee(s, false).map(function (b) { return b.obj; });
      }
      values(options = undefined) {
        var s = need(this, "rs", "ReadableStream");
        var d = dict(options, "The options"), preventCancel = !!member(d, "preventCancel");
        var reader = acquireDefaultReader(s);
        var it = { kind: "rsai", reader: reader, preventCancel: preventCancel, ongoing: null, finished: false };
        return make(ReadableStreamAsyncIterator, it);
      }
    }
    function pipeOptions(options) {
      var d = dict(options, "The options");
      var preventAbort = !!member(d, "preventAbort"), preventCancel = !!member(d, "preventCancel"), preventClose = !!member(d, "preventClose");
      var signal = member(d, "signal");
      if (signal !== undefined && !signalOf(signal)) throw new TypeError("The options' signal is not an AbortSignal.");
      return { preventAbort: preventAbort, preventCancel: preventCancel, preventClose: preventClose, signal: signal };
    }

    // The async iterator (WebIDL's, over the stream's reader).
    var AsyncIteratorPrototype;
    try { AsyncIteratorPrototype = Object.getPrototypeOf(Object.getPrototypeOf(async function* () {}).prototype); } catch (e) {}
    if (!AsyncIteratorPrototype) {
      AsyncIteratorPrototype = {};
      Object.defineProperty(AsyncIteratorPrototype, Symbol.asyncIterator, { value: function () { return this; }, writable: true, configurable: true });
    }
    function ReadableStreamAsyncIterator() { illegal(); }
    ReadableStreamAsyncIterator.prototype = Object.create(AsyncIteratorPrototype);
    function aiNextResult(it) {
      var reader = it.reader, d = newPromise();
      defaultReaderRead(reader, {
        chunk: function (chunk) { d.resolve({ chunk: chunk }); },
        close: function () { defaultReaderRelease(reader); d.resolve(null); },
        error: function (e) { defaultReaderRelease(reader); d.reject(e); }
      });
      return d.promise;
    }
    function aiReturn(it, arg) {
      var reader = it.reader;
      if (!it.preventCancel) {
        var result = rsCancel(reader.stream, arg);
        defaultReaderRelease(reader);
        return result;
      }
      defaultReaderRelease(reader);
      return resolvedWith(undefined);
    }
    var aiMethods = {
      next: function next() {
        var it = rec(this, "rsai");
        if (!it) return rejectedWith(new TypeError("Illegal invocation"));
        function nextSteps() {
          if (it.finished) return resolvedWith(iterResult(undefined, true));
          return pThen.call(aiNextResult(it), function (r) {
            it.ongoing = null;
            if (r === null) { it.finished = true; return iterResult(undefined, true); }
            return iterResult(r.chunk, false);
          }, function (e) { it.ongoing = null; it.finished = true; throw e; });
        }
        it.ongoing = it.ongoing ? pThen.call(it.ongoing, nextSteps, nextSteps) : nextSteps();
        return it.ongoing;
      },
      "return": function (value) {
        var it = rec(this, "rsai");
        if (!it) return rejectedWith(new TypeError("Illegal invocation"));
        function returnSteps() {
          if (it.finished) return resolvedWith(iterResult(value, true));
          it.finished = true;
          return aiReturn(it, value);
        }
        it.ongoing = it.ongoing ? pThen.call(it.ongoing, returnSteps, returnSteps) : returnSteps();
        return pThen.call(it.ongoing, function () { return iterResult(value, true); });
      }
    };
    ["next", "return"].forEach(function (k) {
      Object.defineProperty(ReadableStreamAsyncIterator.prototype, k, { value: aiMethods[k], writable: true, enumerable: true, configurable: true });
    });
    Object.defineProperty(ReadableStreamAsyncIterator.prototype, Symbol.toStringTag, { value: "ReadableStream AsyncIterator", configurable: true });
    Object.defineProperty(ReadableStream.prototype, Symbol.asyncIterator, { value: ReadableStream.prototype.values, writable: true, configurable: true });

    class ReadableStreamDefaultReader {
      constructor(stream) {
        var s = need(stream, "rs", "ReadableStream");
        var r = { kind: "rsdr", readRequests: [] };
        this[$$sst] = r;
        r.obj = this;
        setUpDefaultReader(r, s);
      }
      get closed() {
        var r = rec(this, "rsdr");
        return r ? r.closed.promise : rejectedWith(new TypeError("Illegal invocation"));
      }
      cancel(reason = undefined) {
        var r = rec(this, "rsdr");
        if (!r) return rejectedWith(new TypeError("Illegal invocation"));
        if (r.stream === undefined) return rejectedWith(new TypeError("The reader was released."));
        return rsCancel(r.stream, reason);
      }
      read() {
        var r = rec(this, "rsdr");
        if (!r) return rejectedWith(new TypeError("Illegal invocation"));
        if (r.stream === undefined) return rejectedWith(new TypeError("The reader was released."));
        var d = newPromise();
        defaultReaderRead(r, {
          chunk: function (c) { d.resolve(iterResult(c, false)); },
          close: function () { d.resolve(iterResult(undefined, true)); },
          error: function (e) { d.reject(e); }
        });
        return d.promise;
      }
      releaseLock() {
        var r = need(this, "rsdr", "ReadableStreamDefaultReader");
        if (r.stream === undefined) return;
        defaultReaderRelease(r);
      }
    }
    class ReadableStreamBYOBReader {
      constructor(stream) {
        var s = need(stream, "rs", "ReadableStream");
        var r = { kind: "rsbr", readIntoRequests: [] };
        this[$$sst] = r;
        r.obj = this;
        setUpBYOBReader(r, s);
      }
      get closed() {
        var r = rec(this, "rsbr");
        return r ? r.closed.promise : rejectedWith(new TypeError("Illegal invocation"));
      }
      cancel(reason = undefined) {
        var r = rec(this, "rsbr");
        if (!r) return rejectedWith(new TypeError("Illegal invocation"));
        if (r.stream === undefined) return rejectedWith(new TypeError("The reader was released."));
        return rsCancel(r.stream, reason);
      }
      read(view, options = undefined) {
        var r = rec(this, "rsbr");
        if (!r) return rejectedWith(new TypeError("Illegal invocation"));
        if (!isView(view)) return rejectedWith(new TypeError("Failed to execute 'read' on 'ReadableStreamBYOBReader': The view is not an ArrayBufferView."));
        var min;
        try {
          var d = dict(options, "The options");
          min = member(d, "min");
          min = min === undefined ? 1 : enforceRange(min, "min");
        } catch (e) { return rejectedWith(e); }
        if (viewLength(view) === 0) return rejectedWith(new TypeError("The view's length is 0."));
        var buf = viewBuffer(view);
        if (abLength(buf) === 0) return rejectedWith(new TypeError("The view's buffer is empty."));
        if (detached(buf)) return rejectedWith(new TypeError("The view's buffer is detached."));
        if (min === 0) return rejectedWith(new TypeError("min must be more than 0."));
        if (taName(view) !== undefined) { if (min > taCount.call(view)) return rejectedWith(new RangeError("min is more than the view's length.")); }
        else if (min > viewLength(view)) return rejectedWith(new RangeError("min is more than the view's byteLength."));
        if (r.stream === undefined) return rejectedWith(new TypeError("The reader was released."));
        var p = newPromise();
        byobReaderRead(r, view, min, {
          chunk: function (c) { p.resolve(iterResult(c, false)); },
          close: function (c) { p.resolve(iterResult(c, true)); },
          error: function (e) { p.reject(e); }
        });
        return p.promise;
      }
      releaseLock() {
        var r = need(this, "rsbr", "ReadableStreamBYOBReader");
        if (r.stream === undefined) return;
        byobReaderRelease(r);
      }
    }
    class ReadableStreamDefaultController {
      constructor() { illegal(); }
      get desiredSize() { return dcDesiredSize(need(this, "rsdc", "ReadableStreamDefaultController")); }
      close() {
        var c = need(this, "rsdc", "ReadableStreamDefaultController");
        if (!dcCanCloseOrEnqueue(c)) throw new TypeError("The stream is closed or closing: it can't be closed.");
        dcClose(c);
      }
      enqueue(chunk = undefined) {
        var c = need(this, "rsdc", "ReadableStreamDefaultController");
        if (!dcCanCloseOrEnqueue(c)) throw new TypeError("The stream is closed or closing: it can't be enqueued into.");
        dcEnqueue(c, chunk);
      }
      error(e = undefined) { dcError(need(this, "rsdc", "ReadableStreamDefaultController"), e); }
    }
    class ReadableByteStreamController {
      constructor() { illegal(); }
      get byobRequest() {
        var r = bcGetBYOBRequest(need(this, "rbsc", "ReadableByteStreamController"));
        return r === null ? null : r.obj;
      }
      get desiredSize() { return bcDesiredSize(need(this, "rbsc", "ReadableByteStreamController")); }
      close() {
        var c = need(this, "rbsc", "ReadableByteStreamController");
        if (c.closeRequested) throw new TypeError("The stream is already closing.");
        if (c.stream.state !== "readable") throw new TypeError("The stream is not readable.");
        bcClose(c);
      }
      enqueue(chunk) {
        var c = need(this, "rbsc", "ReadableByteStreamController");
        if (!isView(chunk)) throw new TypeError("Failed to execute 'enqueue' on 'ReadableByteStreamController': The chunk is not an ArrayBufferView.");
        if (viewLength(chunk) === 0) throw new TypeError("The chunk's length is 0.");
        if (abLength(viewBuffer(chunk)) === 0) throw new TypeError("The chunk's buffer is empty or detached.");
        if (c.closeRequested) throw new TypeError("The stream is closing.");
        if (c.stream.state !== "readable") throw new TypeError("The stream is not readable.");
        bcEnqueue(c, chunk);
      }
      error(e = undefined) { bcError(need(this, "rbsc", "ReadableByteStreamController"), e); }
    }
    class ReadableStreamBYOBRequest {
      constructor() { illegal(); }
      get view() { return need(this, "byobreq", "ReadableStreamBYOBRequest").view; }
      respond(bytesWritten) {
        var r = need(this, "byobreq", "ReadableStreamBYOBRequest");
        bytesWritten = enforceRange(bytesWritten, "bytesWritten");
        if (r.controller === undefined) throw new TypeError("This BYOB request has been invalidated.");
        if (detached(viewBuffer(r.view))) throw new TypeError("The view's buffer is detached.");
        bcRespond(r.controller, bytesWritten);
      }
      respondWithNewView(view) {
        var r = need(this, "byobreq", "ReadableStreamBYOBRequest");
        if (!isView(view)) throw new TypeError("Failed to execute 'respondWithNewView': The view is not an ArrayBufferView.");
        if (r.controller === undefined) throw new TypeError("This BYOB request has been invalidated.");
        if (detached(viewBuffer(view))) throw new TypeError("The view's buffer is detached.");
        bcRespondWithNewView(r.controller, view);
      }
    }

    // ============================================== writable streams
    function wsLocked(s) { return s.writer !== undefined; }
    function initWS(s) {
      s.state = "writable";
      s.storedError = s.writer = s.controller = s.inFlightWriteRequest = s.closeRequest = s.inFlightCloseRequest = s.pendingAbortRequest = undefined;
      s.writeRequests = [];
      s.backpressure = false;
    }
    function wsAbort(s, reason) {
      if (s.state === "closed" || s.state === "errored") return resolvedWith(undefined);
      s.controller.abortController.abort(reason);
      var state = s.state;
      if (state === "closed" || state === "errored") return resolvedWith(undefined);
      if (s.pendingAbortRequest !== undefined) return s.pendingAbortRequest.d.promise;
      var wasAlreadyErroring = false;
      if (state === "erroring") { wasAlreadyErroring = true; reason = undefined; }
      var d = newPromise();
      s.pendingAbortRequest = { d: d, reason: reason, wasAlreadyErroring: wasAlreadyErroring };
      if (!wasAlreadyErroring) wsStartErroring(s, reason);
      return d.promise;
    }
    // cannot is what's wrong with doing that to a stream in its state (what
    // isn't said of the method: a binding's name goes before what it says as
    // it's made).
    function cannot(what, state) {
      var e = new TypeError("");
      Object.defineProperty(e, "message", { value: "Cannot " + what + " a " + state + " writable stream", writable: true, configurable: true });
      return e;
    }
    var released = "This writable stream writer has been released and cannot be ";
    function wsClose(s) {
      var state = s.state;
      if (state === "closed" || state === "errored") return rejectedWith(cannot("close", state.toUpperCase()));
      var d = newPromise();
      s.closeRequest = d;
      var w = s.writer;
      if (w !== undefined && s.backpressure && state === "writable") w.ready.resolve(undefined);
      wcClose(s.controller);
      return d.promise;
    }
    function wsAddWriteRequest(s) { var d = newPromise(); s.writeRequests.push(d); return d.promise; }
    function wsCloseQueuedOrInFlight(s) { return s.closeRequest !== undefined || s.inFlightCloseRequest !== undefined; }
    function wsDealWithRejection(s, e) {
      if (s.state === "writable") { wsStartErroring(s, e); return; }
      wsFinishErroring(s);
    }
    function wsFinishErroring(s) {
      s.state = "errored";
      s.controller.errorSteps();
      var e = s.storedError;
      s.writeRequests.splice(0).forEach(function (d) { d.reject(e); });
      if (s.pendingAbortRequest === undefined) { wsRejectCloseAndClosedPromiseIfNeeded(s); return; }
      var ar = s.pendingAbortRequest;
      s.pendingAbortRequest = undefined;
      if (ar.wasAlreadyErroring) { ar.d.reject(e); wsRejectCloseAndClosedPromiseIfNeeded(s); return; }
      upon(s.controller.abortSteps(ar.reason), function () {
        ar.d.resolve(undefined);
        wsRejectCloseAndClosedPromiseIfNeeded(s);
      }, function (r) {
        ar.d.reject(r);
        wsRejectCloseAndClosedPromiseIfNeeded(s);
      });
    }
    function wsFinishInFlightClose(s) {
      s.inFlightCloseRequest.resolve(undefined);
      s.inFlightCloseRequest = undefined;
      if (s.state === "erroring") {
        s.storedError = undefined;
        if (s.pendingAbortRequest !== undefined) { s.pendingAbortRequest.d.resolve(undefined); s.pendingAbortRequest = undefined; }
      }
      s.state = "closed";
      if (s.writer !== undefined) s.writer.closed.resolve(undefined);
    }
    function wsFinishInFlightCloseWithError(s, e) {
      s.inFlightCloseRequest.reject(e);
      s.inFlightCloseRequest = undefined;
      if (s.pendingAbortRequest !== undefined) { s.pendingAbortRequest.d.reject(e); s.pendingAbortRequest = undefined; }
      wsDealWithRejection(s, e);
    }
    function wsFinishInFlightWrite(s) { s.inFlightWriteRequest.resolve(undefined); s.inFlightWriteRequest = undefined; }
    function wsFinishInFlightWriteWithError(s, e) {
      s.inFlightWriteRequest.reject(e);
      s.inFlightWriteRequest = undefined;
      wsDealWithRejection(s, e);
    }
    function wsHasOperationMarkedInFlight(s) { return s.inFlightWriteRequest !== undefined || s.inFlightCloseRequest !== undefined; }
    function wsMarkCloseRequestInFlight(s) { s.inFlightCloseRequest = s.closeRequest; s.closeRequest = undefined; }
    function wsMarkFirstWriteRequestInFlight(s) { s.inFlightWriteRequest = s.writeRequests.shift(); }
    function wsRejectCloseAndClosedPromiseIfNeeded(s) {
      if (s.closeRequest !== undefined) { s.closeRequest.reject(s.storedError); s.closeRequest = undefined; }
      var w = s.writer;
      if (w !== undefined) { w.closed.reject(s.storedError); setHandled(w.closed.promise); }
    }
    function wsStartErroring(s, reason) {
      var c = s.controller;
      s.state = "erroring";
      s.storedError = reason;
      var w = s.writer;
      if (w !== undefined) writerEnsureReadyPromiseRejected(w, reason);
      if (!wsHasOperationMarkedInFlight(s) && c.started) wsFinishErroring(s);
    }
    function wsUpdateBackpressure(s, bp) {
      var w = s.writer;
      if (w !== undefined && bp !== s.backpressure) {
        if (bp) w.ready = newPromise();
        else w.ready.resolve(undefined);
      }
      s.backpressure = bp;
    }

    // Writers.
    function acquireWriter(s) {
      var w = { kind: "wsdw" };
      make(WritableStreamDefaultWriter, w);
      setUpWriter(w, s);
      return w;
    }
    function settled(v, isError) {
      var d = newPromise();
      if (isError) { d.reject(v); setHandled(d.promise); } else d.resolve(v);
      return d;
    }
    function setUpWriter(w, s) {
      if (wsLocked(s)) throw new TypeError("Cannot create writer when WritableStream is locked");
      w.stream = s;
      s.writer = w;
      var state = s.state;
      if (state === "writable") {
        w.ready = !wsCloseQueuedOrInFlight(s) && s.backpressure ? newPromise() : settled(undefined);
        w.closed = newPromise();
      } else if (state === "erroring") {
        w.ready = settled(s.storedError, true);
        w.closed = newPromise();
      } else if (state === "closed") {
        w.ready = settled(undefined);
        w.closed = settled(undefined);
      } else {
        w.ready = settled(s.storedError, true);
        w.closed = settled(s.storedError, true);
      }
    }
    function writerCloseWithErrorPropagation(w) {
      var s = w.stream, state = s.state;
      if (wsCloseQueuedOrInFlight(s) || state === "closed") return resolvedWith(undefined);
      if (state === "errored") return rejectedWith(s.storedError);
      return wsClose(s);
    }
    function rejectOrReplace(w, key, e) {
      if (w[key].state === "pending") w[key].reject(e);
      else w[key] = settled(e, true);
      setHandled(w[key].promise);
    }
    function writerEnsureClosedPromiseRejected(w, e) { rejectOrReplace(w, "closed", e); }
    function writerEnsureReadyPromiseRejected(w, e) { rejectOrReplace(w, "ready", e); }
    function writerDesiredSize(w) {
      var s = w.stream, state = s.state;
      if (state === "errored" || state === "erroring") return null;
      if (state === "closed") return 0;
      return wcDesiredSize(s.controller);
    }
    function writerRelease(w) {
      var s = w.stream, e = new TypeError("");
      Object.defineProperty(e, "message", { value: released + "used to monitor the stream's state", writable: true, configurable: true });
      writerEnsureReadyPromiseRejected(w, e);
      writerEnsureClosedPromiseRejected(w, e);
      s.writer = undefined;
      w.stream = undefined;
    }
    function writerWrite(w, chunk) {
      var s = w.stream, c = s.controller;
      var size = wcGetChunkSize(c, chunk);
      if (s !== w.stream) return rejectedWith(new TypeError(released + "written to"));
      var state = s.state;
      if (state === "errored") return rejectedWith(s.storedError);
      if (wsCloseQueuedOrInFlight(s) || state === "closed") return rejectedWith(cannot("write to", state === "closed" ? "CLOSED" : "closing"));
      if (state === "erroring") return rejectedWith(s.storedError);
      var p = wsAddWriteRequest(s);
      wcWrite(c, chunk, size);
      return p;
    }

    // The writable controller.
    var closeSentinel = {};
    function setUpWritableController(s, c, start, write, close, abort, hwm, size) {
      c.stream = s;
      s.controller = c;
      resetQueue(c);
      c.abortController = new AbortController();
      c.started = false;
      c.sizeAlgorithm = size;
      c.strategyHWM = hwm;
      c.writeAlgorithm = write;
      c.closeAlgorithm = close;
      c.abortAlgorithm = abort;
      c.abortSteps = function (reason) { var r = c.abortAlgorithm(reason); wcClearAlgorithms(c); return r; };
      c.errorSteps = function () { resetQueue(c); };
      wsUpdateBackpressure(s, wcGetBackpressure(c));
      var startResult = start();
      upon(resolvedWith(startResult), function () {
        c.started = true;
        wcAdvanceQueueIfNeeded(c);
      }, function (r) {
        c.started = true;
        wsDealWithRejection(s, r);
      });
    }
    function wcAdvanceQueueIfNeeded(c) {
      var s = c.stream;
      if (!c.started || s.inFlightWriteRequest !== undefined) return;
      if (s.state === "erroring") { wsFinishErroring(s); return; }
      if (!c.queue.length) return;
      var v = c.queue[0].value;
      if (v === closeSentinel) wcProcessClose(c); else wcProcessWrite(c, v);
    }
    function wcClearAlgorithms(c) { c.writeAlgorithm = c.closeAlgorithm = c.abortAlgorithm = c.sizeAlgorithm = undefined; }
    function wcClose(c) { enqueueValueWithSize(c, closeSentinel, 0); wcAdvanceQueueIfNeeded(c); }
    function wcError(c, e) { wcClearAlgorithms(c); wsStartErroring(c.stream, e); }
    function wcErrorIfNeeded(c, e) { if (c.stream.state === "writable") wcError(c, e); }
    function wcGetBackpressure(c) { return wcDesiredSize(c) <= 0; }
    function wcGetChunkSize(c, chunk) {
      if (c.sizeAlgorithm === undefined) return 1;
      try { return c.sizeAlgorithm(chunk); } catch (e) { wcErrorIfNeeded(c, e); return 1; }
    }
    function wcDesiredSize(c) { return c.strategyHWM - c.queueTotalSize; }
    function wcProcessClose(c) {
      var s = c.stream;
      wsMarkCloseRequestInFlight(s);
      dequeueValue(c);
      var p = c.closeAlgorithm();
      wcClearAlgorithms(c);
      upon(p, function () { wsFinishInFlightClose(s); }, function (r) { wsFinishInFlightCloseWithError(s, r); });
    }
    function wcProcessWrite(c, chunk) {
      var s = c.stream;
      wsMarkFirstWriteRequestInFlight(s);
      upon(c.writeAlgorithm(chunk), function () {
        wsFinishInFlightWrite(s);
        dequeueValue(c);
        if (!wsCloseQueuedOrInFlight(s) && s.state === "writable") wsUpdateBackpressure(s, wcGetBackpressure(c));
        wcAdvanceQueueIfNeeded(c);
      }, function (r) {
        if (s.state === "writable") wcClearAlgorithms(c);
        wsFinishInFlightWriteWithError(s, r);
      });
    }
    function wcWrite(c, chunk, size) {
      try { enqueueValueWithSize(c, chunk, size); } catch (e) { wcErrorIfNeeded(c, e); return; }
      var s = c.stream;
      if (!wsCloseQueuedOrInFlight(s) && s.state === "writable") wsUpdateBackpressure(s, wcGetBackpressure(c));
      wcAdvanceQueueIfNeeded(c);
    }
    function createWritableStream(start, write, close, abort, hwm, size) {
      var s = { kind: "ws" };
      make(WritableStream, s);
      initWS(s);
      var c = { kind: "wsdc" };
      make(WritableStreamDefaultController, c);
      setUpWritableController(s, c, start, write, close, abort, hwm === undefined ? 1 : hwm, size || function () { return 1; });
      return s;
    }

    class WritableStream {
      constructor(underlyingSink = undefined, strategy = undefined) {
        if (underlyingSink === null) throw new TypeError("Failed to construct 'WritableStream': The underlying sink is null.");
        if (underlyingSink !== undefined && typeof underlyingSink !== "object" && typeof underlyingSink !== "function")
          throw new TypeError("Failed to construct 'WritableStream': The underlying sink is not an object.");
        var st = strategyDict(strategy);
        var sink = underlyingSink === undefined ? null : underlyingSink;
        var abort = callback(member(sink, "abort"), "abort"), close = callback(member(sink, "close"), "close");
        var start = callback(member(sink, "start"), "start"), type = member(sink, "type"), write = callback(member(sink, "write"), "write");
        if (type !== undefined) throw new RangeError("Failed to construct 'WritableStream': Invalid type is specified.");
        var s = { kind: "ws" };
        this[$$sst] = s;
        s.obj = this;
        initWS(s);
        var size = extractSize(st), hwm = extractHWM(st, 1);
        var c = { kind: "wsdc" };
        make(WritableStreamDefaultController, c);
        setUpWritableController(s, c,
          start ? function () { return rApply(start, sink, [c.obj]); } : noop,
          write ? function (chunk) { return promiseCall(write, sink, [chunk, c.obj]); } : function () { return resolvedWith(undefined); },
          close ? function () { return promiseCall(close, sink, []); } : function () { return resolvedWith(undefined); },
          abort ? function (r) { return promiseCall(abort, sink, [r]); } : function () { return resolvedWith(undefined); },
          hwm, size);
      }
      get locked() { return wsLocked(need(this, "ws", "WritableStream")); }
      abort(reason = undefined) {
        var s = rec(this, "ws");
        if (!s) return rejectedWith(new TypeError("Illegal invocation"));
        if (wsLocked(s)) return rejectedWith(new TypeError("Cannot abort a locked stream"));
        return wsAbort(s, reason);
      }
      close() {
        var s = rec(this, "ws");
        if (!s) return rejectedWith(new TypeError("Illegal invocation"));
        if (wsLocked(s)) return rejectedWith(new TypeError("Cannot close a locked stream"));
        if (wsCloseQueuedOrInFlight(s)) return rejectedWith(new TypeError("Cannot close a writable stream that has already been requested to be closed"));
        return wsClose(s);
      }
      getWriter() { return acquireWriter(need(this, "ws", "WritableStream")).obj; }
    }
    class WritableStreamDefaultWriter {
      constructor(stream) {
        var s = need(stream, "ws", "WritableStream");
        var w = { kind: "wsdw" };
        this[$$sst] = w;
        w.obj = this;
        setUpWriter(w, s);
      }
      get closed() {
        var w = rec(this, "wsdw");
        return w ? w.closed.promise : rejectedWith(new TypeError("Illegal invocation"));
      }
      get desiredSize() {
        var w = need(this, "wsdw", "WritableStreamDefaultWriter");
        if (w.stream === undefined) throw new TypeError("Failed to read the 'desiredSize' property from 'WritableStreamDefaultWriter': " + released + "used to get the desiredSize");
        return writerDesiredSize(w);
      }
      get ready() {
        var w = rec(this, "wsdw");
        return w ? w.ready.promise : rejectedWith(new TypeError("Illegal invocation"));
      }
      abort(reason = undefined) {
        var w = rec(this, "wsdw");
        if (!w) return rejectedWith(new TypeError("Illegal invocation"));
        if (w.stream === undefined) return rejectedWith(new TypeError(released + "aborted"));
        return wsAbort(w.stream, reason);
      }
      close() {
        var w = rec(this, "wsdw");
        if (!w) return rejectedWith(new TypeError("Illegal invocation"));
        var s = w.stream;
        if (s === undefined) return rejectedWith(new TypeError(released + "closed"));
        if (wsCloseQueuedOrInFlight(s)) return rejectedWith(new TypeError("Cannot close a writable stream that has already been requested to be closed"));
        return wsClose(s);
      }
      releaseLock() {
        var w = need(this, "wsdw", "WritableStreamDefaultWriter");
        if (w.stream === undefined) return;
        writerRelease(w);
      }
      write(chunk = undefined) {
        var w = rec(this, "wsdw");
        if (!w) return rejectedWith(new TypeError("Illegal invocation"));
        if (w.stream === undefined) return rejectedWith(new TypeError(released + "written to"));
        return writerWrite(w, chunk);
      }
    }
    class WritableStreamDefaultController {
      constructor() { illegal(); }
      get signal() { return need(this, "wsdc", "WritableStreamDefaultController").abortController.signal; }
      error(e = undefined) {
        var c = need(this, "wsdc", "WritableStreamDefaultController");
        if (c.stream.state !== "writable") return;
        wcError(c, e);
      }
    }

    // ============================================== transform streams
    function tsError(t, e) { dcError(t.readable.controller, e); tsErrorWritableAndUnblockWrite(t, e); }
    function tsErrorWritableAndUnblockWrite(t, e) {
      tcClearAlgorithms(t.controller);
      wcErrorIfNeeded(t.writable.controller, e);
      tsUnblockWrite(t);
    }
    function tsUnblockWrite(t) { if (t.backpressure) tsSetBackpressure(t, false); }
    function tsSetBackpressure(t, bp) {
      if (t.backpressureChange !== undefined) t.backpressureChange.resolve(undefined);
      t.backpressureChange = newPromise();
      t.backpressure = bp;
    }
    function tcClearAlgorithms(c) { c.transformAlgorithm = c.flushAlgorithm = c.cancelAlgorithm = undefined; }
    function tcEnqueue(c, chunk) {
      var t = c.stream, rc = t.readable.controller;
      if (!dcCanCloseOrEnqueue(rc)) throw new TypeError("The readable side is closed or closing: it can't be enqueued into.");
      try { dcEnqueue(rc, chunk); } catch (e) { tsErrorWritableAndUnblockWrite(t, e); throw t.readable.storedError; }
      var bp = dcHasBackpressure(rc);
      if (bp !== t.backpressure) tsSetBackpressure(t, true);
    }
    function tcPerformTransform(c, chunk) {
      return transformP(c.transformAlgorithm(chunk), undefined, function (r) { tsError(c.stream, r); throw r; });
    }
    function tcTerminate(c) {
      var t = c.stream;
      dcClose(t.readable.controller);
      tsErrorWritableAndUnblockWrite(t, new TypeError("The transform stream was terminated."));
    }
    function tsSinkWrite(t, chunk) {
      var c = t.controller;
      if (t.backpressure) {
        return transformP(t.backpressureChange.promise, function () {
          var w = t.writable;
          if (w.state === "erroring") throw w.storedError;
          return tcPerformTransform(c, chunk);
        });
      }
      return tcPerformTransform(c, chunk);
    }
    function tsSinkAbort(t, reason) {
      var c = t.controller;
      if (c.finish !== undefined) return c.finish.promise;
      var readable = t.readable;
      c.finish = newPromise();
      var p = c.cancelAlgorithm(reason);
      tcClearAlgorithms(c);
      upon(p, function () {
        if (readable.state === "errored") c.finish.reject(readable.storedError);
        else { dcError(readable.controller, reason); c.finish.resolve(undefined); }
      }, function (r) { dcError(readable.controller, r); c.finish.reject(r); });
      return c.finish.promise;
    }
    function tsSinkClose(t) {
      var c = t.controller;
      if (c.finish !== undefined) return c.finish.promise;
      var readable = t.readable;
      c.finish = newPromise();
      var p = c.flushAlgorithm();
      tcClearAlgorithms(c);
      upon(p, function () {
        if (readable.state === "errored") c.finish.reject(readable.storedError);
        else { dcClose(readable.controller); c.finish.resolve(undefined); }
      }, function (r) { dcError(readable.controller, r); c.finish.reject(r); });
      return c.finish.promise;
    }
    function tsSourceCancel(t, reason) {
      var c = t.controller;
      if (c.finish !== undefined) return c.finish.promise;
      var writable = t.writable;
      c.finish = newPromise();
      var p = c.cancelAlgorithm(reason);
      tcClearAlgorithms(c);
      upon(p, function () {
        if (writable.state === "errored") c.finish.reject(writable.storedError);
        else { wcErrorIfNeeded(writable.controller, reason); tsUnblockWrite(t); c.finish.resolve(undefined); }
      }, function (r) { wcErrorIfNeeded(writable.controller, r); tsUnblockWrite(t); c.finish.reject(r); });
      return c.finish.promise;
    }
    function tsSourcePull(t) { tsSetBackpressure(t, false); return t.backpressureChange.promise; }

    class TransformStream {
      constructor(transformer = undefined, writableStrategy = undefined, readableStrategy = undefined) {
        if (transformer === null) throw new TypeError("Failed to construct 'TransformStream': The transformer is null.");
        if (transformer !== undefined && typeof transformer !== "object" && typeof transformer !== "function")
          throw new TypeError("Failed to construct 'TransformStream': The transformer is not an object.");
        var ws = strategyDict(writableStrategy), rs = strategyDict(readableStrategy);
        var tr = transformer === undefined ? null : transformer;
        var cancel = callback(member(tr, "cancel"), "cancel"), flush = callback(member(tr, "flush"), "flush");
        var readableType = member(tr, "readableType"), start = callback(member(tr, "start"), "start");
        var transform = callback(member(tr, "transform"), "transform"), writableType = member(tr, "writableType");
        if (readableType !== undefined) throw new RangeError("Failed to construct 'TransformStream': Invalid readableType is specified.");
        if (writableType !== undefined) throw new RangeError("Failed to construct 'TransformStream': Invalid writableType is specified.");
        var rHWM = extractHWM(rs, 0), rSize = extractSize(rs), wHWM = extractHWM(ws, 1), wSize = extractSize(ws);
        var t = { kind: "ts" };
        this[$$sst] = t;
        t.obj = this;
        var startD = newPromise();
        function startA() { return startD.promise; }
        t.writable = createWritableStream(startA, function (chunk) { return tsSinkWrite(t, chunk); },
          function () { return tsSinkClose(t); }, function (r) { return tsSinkAbort(t, r); }, wHWM, wSize);
        t.readable = createReadableStream(startA, function () { return tsSourcePull(t); },
          function (r) { return tsSourceCancel(t, r); }, rHWM, rSize);
        t.backpressure = undefined;
        t.backpressureChange = undefined;
        tsSetBackpressure(t, true);
        var c = { kind: "tsdc", stream: t, finish: undefined };
        make(TransformStreamDefaultController, c);
        t.controller = c;
        c.transformAlgorithm = transform ? function (chunk) { return promiseCall(transform, tr, [chunk, c.obj]); }
          : function (chunk) { try { tcEnqueue(c, chunk); return resolvedWith(undefined); } catch (e) { return rejectedWith(e); } };
        c.flushAlgorithm = flush ? function () { return promiseCall(flush, tr, [c.obj]); } : function () { return resolvedWith(undefined); };
        c.cancelAlgorithm = cancel ? function (r) { return promiseCall(cancel, tr, [r]); } : function () { return resolvedWith(undefined); };
        if (start) startD.resolve(rApply(start, tr, [c.obj]));
        else startD.resolve(undefined);
      }
      get readable() { return need(this, "ts", "TransformStream").readable.obj; }
      get writable() { return need(this, "ts", "TransformStream").writable.obj; }
    }
    class TransformStreamDefaultController {
      constructor() { illegal(); }
      get desiredSize() { return dcDesiredSize(need(this, "tsdc", "TransformStreamDefaultController").stream.readable.controller); }
      enqueue(chunk = undefined) { tcEnqueue(need(this, "tsdc", "TransformStreamDefaultController"), chunk); }
      error(reason = undefined) { tsError(need(this, "tsdc", "TransformStreamDefaultController").stream, reason); }
      terminate() { tcTerminate(need(this, "tsdc", "TransformStreamDefaultController")); }
    }

    // ============================================== queuing strategies
    var byteSize = ({ size(chunk) { return chunk.byteLength; } }).size;
    var countSize = ({ size() { return 1; } }).size;
    function strategyInit(init, what) {
      var d = dict(init, "The init");
      var h = member(d, "highWaterMark");
      if (h === undefined) throw new TypeError("Failed to construct '" + what + "': Failed to read the 'highWaterMark' property from 'QueuingStrategyInit': Required member is undefined.");
      return Number(h);
    }
    class ByteLengthQueuingStrategy {
      constructor(init) { this[$$sst] = { kind: "blqs", hwm: strategyInit(init, "ByteLengthQueuingStrategy") }; }
      get highWaterMark() { return need(this, "blqs", "ByteLengthQueuingStrategy").hwm; }
      get size() { need(this, "blqs", "ByteLengthQueuingStrategy"); return byteSize; }
    }
    class CountQueuingStrategy {
      constructor(init) { this[$$sst] = { kind: "cqs", hwm: strategyInit(init, "CountQueuingStrategy") }; }
      get highWaterMark() { return need(this, "cqs", "CountQueuingStrategy").hwm; }
      get size() { need(this, "cqs", "CountQueuingStrategy"); return countSize; }
    }

    [ReadableStream, ReadableStreamDefaultReader, ReadableStreamBYOBReader, ReadableStreamDefaultController, ReadableByteStreamController,
      ReadableStreamBYOBRequest, WritableStream, WritableStreamDefaultWriter, WritableStreamDefaultController, TransformStream,
      TransformStreamDefaultController, ByteLengthQueuingStrategy, CountQueuingStrategy].forEach(function (C) { idlMembers(C); });
    Object.defineProperty(ReadableStream, "from", { enumerable: true });
    def(g, "ReadableStreamBYOBRequest", ReadableStreamBYOBRequest);
    Object.defineProperty(ReadableStreamBYOBRequest.prototype, Symbol.toStringTag, { value: "ReadableStreamBYOBRequest", configurable: true });
    return {
      ReadableStream: ReadableStream, ReadableStreamDefaultReader: ReadableStreamDefaultReader, ReadableStreamBYOBReader: ReadableStreamBYOBReader,
      ReadableStreamDefaultController: ReadableStreamDefaultController, ReadableByteStreamController: ReadableByteStreamController,
      WritableStream: WritableStream, WritableStreamDefaultWriter: WritableStreamDefaultWriter, WritableStreamDefaultController: WritableStreamDefaultController,
      TransformStream: TransformStream, TransformStreamDefaultController: TransformStreamDefaultController,
      ByteLengthQueuingStrategy: ByteLengthQueuingStrategy, CountQueuingStrategy: CountQueuingStrategy,
      // A body's stream teed for its clone, which has its chunks copied.
      teeBody: function (s) { return rsTee(need(s, "rs"), true).map(function (b) { return b.obj; }); },
      // A TransformStream of these two sides (one that came in a message).
      transformFrom: function (r, w) { return make(TransformStream, { kind: "ts", readable: need(r, "rs"), writable: need(w, "ws") }); }
    };
  })();
  var ReadableStream = SX.ReadableStream, ReadableStreamDefaultReader = SX.ReadableStreamDefaultReader, ReadableStreamBYOBReader = SX.ReadableStreamBYOBReader;
  var ReadableStreamDefaultController = SX.ReadableStreamDefaultController, ReadableByteStreamController = SX.ReadableByteStreamController;
  var WritableStream = SX.WritableStream, WritableStreamDefaultWriter = SX.WritableStreamDefaultWriter, WritableStreamDefaultController = SX.WritableStreamDefaultController;
  var TransformStream = SX.TransformStream, TransformStreamDefaultController = SX.TransformStreamDefaultController;
  var ByteLengthQueuingStrategy = SX.ByteLengthQueuingStrategy, CountQueuingStrategy = SX.CountQueuingStrategy;
  // A stream of bytes already in hand (a body that isn't the network's):
  // a copy, as enqueuing gives a byte stream the buffer.
  function bytesStream(buf) {
    return new ReadableStream({
      type: "bytes",
      start: function (c) {
        if (buf && buf.byteLength) c.enqueue(new Uint8Array(buf.slice(0)));
        c.close();
      }
    });
  }
  // readAll: all of a stream's bytes, in one ArrayBuffer.
  function readAll(stream) {
    var reader = stream.getReader(), parts = [], n = 0;
    function step() {
      return reader.read().then(function (r) {
        if (r.done) {
          var out = new Uint8Array(n), at = 0;
          parts.forEach(function (p) { out.set(p, at); at += p.byteLength; });
          return out.buffer;
        }
        var v = r.value;
        if (isArrayBuffer(v)) v = new Uint8Array(v);
        else if (ArrayBuffer.isView(v)) v = new Uint8Array(v.buffer, v.byteOffset, v.byteLength);
        else return Promise.reject(new TypeError("The body's stream gave a chunk that isn't bytes"));
        parts.push(v);
        n += v.byteLength;
        return step();
      });
    }
    return step();
  }


  // --------------------------------------------- the text codecs' streams
  class TextDecoderStream {
    constructor() {
      var dec = new TextDecoder(arguments[0], arguments[1]);
      var ts = new TransformStream({
        transform: function (chunk, c) {
          if (!(isArrayBuffer(chunk)) && !ArrayBuffer.isView(chunk)) throw new TypeError("TextDecoderStream needs bytes");
          var s = dec.decode(chunk, { stream: true });
          if (s) c.enqueue(s);
        },
        flush: function (c) { var s = dec.decode(); if (s) c.enqueue(s); }
      });
      this[$$sst] = { dec: dec, ts: ts };
    }
    get encoding() { return streamOf(this).dec.encoding; }
    get fatal() { return streamOf(this).dec.fatal; }
    get ignoreBOM() { return streamOf(this).dec.ignoreBOM; }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  function streamOf(x) {
    var st = x && x[$$sst];
    if (!st) throw illegal();
    return st;
  }
  class TextEncoderStream {
    constructor() {
      var enc = new TextEncoder(), high = "";
      var ts = new TransformStream({
        transform: function (chunk, c) {
          var s = high + String(chunk);
          high = "";
          // A lone high surrogate at the end waits for its pair.
          var last = s.charCodeAt(s.length - 1);
          if (last >= 0xd800 && last <= 0xdbff) { high = s.slice(-1); s = s.slice(0, -1); }
          if (s) c.enqueue(enc.encode(s));
        },
        flush: function (c) { if (high) c.enqueue(enc.encode("�")); }
      });
      this[$$sst] = { ts: ts };
    }
    get encoding() { streamOf(this); return "utf-8"; }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  idlMembers(TextDecoderStream);
  idlMembers(TextEncoderStream);
  // CompressionStream and DecompressionStream: the bytes through Go's
  // gzip, zlib, flate and brotli (host.codec).
  function codecStream(self, args, compress, what) {
    if (args.length < 1) throw new TypeError("Failed to construct '" + what + "': 1 argument required, but only 0 present.");
    var format = String(args[0]);
    var id = host.codec("new", format, compress);
    if (id < 0) throw new TypeError("Failed to construct '" + what + "': The provided value '" + format + "' is not a valid enum value of type CompressionFormat.");
    function answer(r, c) {
      if (r[0] && r[0].byteLength) c.enqueue(new Uint8Array(r[0]));
      if (r[1] !== null && r[1] !== undefined) throw new TypeError(r[1]);
    }
    var ts = new TransformStream({
      transform: function (chunk, c) {
        var bytes;
        if (isArrayBuffer(chunk)) bytes = new Uint8Array(chunk);
        else if (ArrayBuffer.isView(chunk) && isArrayBuffer(chunk.buffer)) bytes = new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength);
        else { host.codec("stop", id); throw new TypeError("The chunk is not a BufferSource."); }
        answer(host.codec("push", id, bytes.slice().buffer), c);
      },
      flush: function (c) {
        answer(host.codec("end", id), c);
      },
      cancel: function () { host.codec("stop", id); }
    });
    self[$$sst] = { ts: ts };
  }
  class CompressionStream {
    constructor(format) { codecStream(this, arguments, true, "CompressionStream"); }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  class DecompressionStream {
    constructor(format) { codecStream(this, arguments, false, "DecompressionStream"); }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  idlMembers(CompressionStream);
  idlMembers(DecompressionStream);

  [ReadableStream, ReadableStreamDefaultReader, ReadableStreamBYOBReader, ReadableStreamDefaultController,
    ReadableByteStreamController, WritableStream, WritableStreamDefaultWriter, WritableStreamDefaultController,
    TransformStream, TransformStreamDefaultController, CountQueuingStrategy, ByteLengthQueuingStrategy,
    TextDecoderStream, TextEncoderStream, CompressionStream, DecompressionStream].forEach(function (C) {
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    def(g, C.name, C);
  });
  Blob.prototype.stream = function stream() {
    var b = this, at = 0;
    if (!isBlob(b)) throw new TypeError("Illegal invocation");
    if (b[$$bytes]) return bytesStream(blobBuffer(b));
    // (a file of the user's: a piece at a time)
    return new ReadableStream({
      type: "bytes",
      pull: function (c) {
        var end = Math.min(at + 262144, b.size);
        c.enqueue(new Uint8Array(blobBuffer(b.slice(at, end))));
        at = end;
        if (at >= b.size) c.close();
      }
    });
  };

  // -------------------------------------------------- Request, Response --
  function fetchURL(s, what) {
    var base = g.document ? g.document.baseURI : g.location && g.location.href;
    try { return new URL(String(s), base); } catch (e) { throw new TypeError("Failed to construct '" + what + "': Failed to parse URL from " + s); }
  }
  function enumIn(v, list, what, name) {
    v = String(v);
    if (list.indexOf(v) < 0) throw new TypeError("Failed to construct '" + what + "': The provided value '" + v + "' is not a valid enum value of type " + name + ".");
    return v;
  }
  var policies = ["", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"];
  function followSignal(from) { return from ? dependentSignal([from]) : newSignal(); }
  // (a Request of any realm's: its state is the agent's private slot,
  // a request's, not a response's)
  function isRequestObj(x) {
    return x !== null && typeof x === "object" && !!x[$$slot] && typeof x[$$slot].method === "string" && x[$$slot].status === undefined;
  }
  function isResponseObj(x) {
    return x !== null && typeof x === "object" && !!x[$$slot] && typeof x[$$slot].status === "number" && x[$$slot].method === undefined;
  }
  // A blob: URL is what it was when the request was made: one revoked
  // since is still fetched, and one revoked before isn't.
  function blobGone(u) { return u.slice(0, 5) === "blob:" && !host.blobLive(u); }
  function Request(input, init) {
    if (!(this instanceof Request) || new.target === undefined) throw new TypeError("Failed to construct 'Request': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'Request': 1 argument required, but only 0 present.");
    if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError("Failed to construct 'Request': The provided value is not of type 'RequestInit'.");
    init = init || {};
    var W = "Request", st = {}, from = isRequestObj(input) ? input : null, fs = from ? from[$$slot] : null;
    if (from) {
      st.url = fs.url; st.method = fs.method; st.mode = fs.mode; st.credentials = fs.credentials; st.cache = fs.cache;
      st.redirect = fs.redirect; st.referrer = fs.referrer; st.referrerPolicy = fs.referrerPolicy; st.integrity = fs.integrity;
      st.keepalive = fs.keepalive; st.priority = fs.priority; st.nav = fs.nav; st.gone = fs.gone;
    } else {
      var u = fetchURL(input, W);
      if (u.username || u.password) throw new TypeError("Failed to construct 'Request': Request cannot be constructed from a URL that includes credentials: " + input);
      st.url = u.href; st.method = "GET"; st.mode = "cors"; st.credentials = "same-origin"; st.cache = "default"; st.redirect = "follow";
      st.referrer = "about:client"; st.referrerPolicy = ""; st.integrity = ""; st.keepalive = false; st.priority = "auto";
      st.gone = blobGone(st.url);
    }
    if (init.window !== undefined && init.window !== null) throw new TypeError("Failed to construct 'Request': 'window' can only be null.");
    var given = Object.keys(init).length > 0 || ["method", "headers", "body", "referrer", "referrerPolicy", "mode", "credentials", "cache", "redirect", "integrity", "keepalive", "signal", "priority", "duplex", "window"].some(function (k) { return init[k] !== undefined; });
    if (given) {
      if (st.mode === "navigate") st.mode = "same-origin";
      st.referrer = "about:client"; st.referrerPolicy = "";
    }
    if (init.referrer !== undefined) {
      var rf = String(init.referrer);
      if (rf === "") st.referrer = "";
      else {
        var ru = fetchURL(rf, W);
        var here = g.location ? g.location.origin : "null";
        st.referrer = ru.href === "about:client" || ru.origin !== here ? "about:client" : ru.href;
      }
    }
    if (init.referrerPolicy !== undefined) st.referrerPolicy = enumIn(init.referrerPolicy, policies, W, "ReferrerPolicy");
    if (init.mode !== undefined) {
      var md = enumIn(init.mode, ["navigate", "same-origin", "no-cors", "cors"], W, "RequestMode");
      if (md === "navigate") throw new TypeError("Failed to construct 'Request': Cannot construct a Request with a RequestInit whose mode member is set as 'navigate'.");
      st.mode = md;
    }
    if (init.credentials !== undefined) st.credentials = enumIn(init.credentials, ["omit", "same-origin", "include"], W, "RequestCredentials");
    if (init.cache !== undefined) st.cache = enumIn(init.cache, ["default", "no-store", "reload", "no-cache", "force-cache", "only-if-cached"], W, "RequestCache");
    if (st.cache === "only-if-cached" && st.mode !== "same-origin") throw new TypeError("Failed to construct 'Request': 'only-if-cached' can be set only with 'same-origin' mode");
    if (init.redirect !== undefined) st.redirect = enumIn(init.redirect, ["follow", "error", "manual"], W, "RequestRedirect");
    if (init.integrity !== undefined) st.integrity = String(init.integrity);
    if (init.keepalive !== undefined) st.keepalive = !!init.keepalive;
    if (init.duplex !== undefined) enumIn(init.duplex, ["half"], W, "RequestDuplex");
    if (init.priority !== undefined) st.priority = enumIn(init.priority, ["high", "low", "auto"], W, "RequestPriority");
    if (init.method !== undefined) {
      var m = byteString(init.method, "Request");
      if (!tokenRe.test(m)) throw new TypeError("Failed to construct 'Request': '" + m + "' is not a valid HTTP method.");
      var um = m.toUpperCase();
      if (um === "CONNECT" || um === "TRACE" || um === "TRACK") throw new TypeError("Failed to construct 'Request': '" + m + "' HTTP method is unsupported.");
      st.method = ["DELETE", "GET", "HEAD", "OPTIONS", "POST", "PUT"].indexOf(um) >= 0 ? um : m;
    }
    var sig = from ? fs.signal : null;
    if (init.signal !== undefined) {
      // (an AbortSignal of this realm or another's: a frame's fetch may
      // follow its parent's)
      var sg = init.signal;
      if (sg !== null && !signalOf(sg))
        throw new TypeError("Failed to construct 'Request': member signal is not of type AbortSignal.");
      sig = init.signal;
    }
    st.signal = followSignal(sig);
    // Headers: the request's guard (no-cors: only what's safelisted).
    if (st.mode === "no-cors" && ["GET", "HEAD", "POST"].indexOf(st.method) < 0)
      throw new TypeError("Failed to construct 'Request': '" + st.method + "' is unsupported in no-cors mode.");
    var guard = st.mode === "no-cors" ? "request-no-cors" : "request";
    st.headers = makeHeaders(guard);
    if (init.headers !== undefined) fillHeaders(st.headers, init.headers, "Request");
    else if (from) fs.headers[$$map].forEach(function (p) { appendHeader(st.headers, p[2] || p[0], p[1], "Request"); }); // (as its mode lets them)
    this[$$slot] = st;
    // The body: init's, or the input's (taken over: the input's used).
    var hasInit = init.body !== undefined && init.body !== null;
    var inBody = !!from && (from[$$buf] !== null && from[$$buf] !== undefined || !!from[$$stream]);
    if ((hasInit || inBody) && (st.method === "GET" || st.method === "HEAD"))
      throw new TypeError("Failed to construct 'Request': Request with GET/HEAD method cannot have body.");
    if (hasInit) {
      this[$$body] = init.body;
      if (init.body instanceof ReadableStream) {
        if (init.body.locked || init.body[$$sst].disturbed) throw new TypeError("Failed to construct 'Request': The body's stream is locked or used.");
        if (st.keepalive) throw new TypeError("Failed to construct 'Request': keepalive cannot be set with a ReadableStream body.");
        if (init.duplex !== "half") throw new TypeError("Failed to construct 'Request': The duplex member must be specified for a request with a streaming body");
        this[$$stream] = init.body;
        this[$$buf] = null;
      } else {
        var bd = bodyOf(init.body);
        if (bd.type && !st.headers.has("content-type")) st.headers[$$map].push(["content-type", bd.type]);
        this[$$buf] = typeof bd.body === "string" ? host.encode(bd.body) : bd.body;
      }
    } else if (inBody) {
      if (from.bodyUsed || from[$$stream] && from[$$stream].locked)
        throw new TypeError("Failed to construct 'Request': Cannot construct a Request with a Request object that has already been used.");
      this[$$body] = from[$$body];
      this[$$buf] = from[$$buf];
      if (from[$$stream]) {
        // (the input's stream, passed through: the input's is used)
        var ts = new TransformStream();
        from[$$stream].pipeTo(ts.writable).catch(function () {});
        this[$$stream] = ts.readable;
      } else from[$$used] = true;
    } else {
      this[$$body] = null;
      this[$$buf] = null;
    }
    if (this[$$buf] === undefined) this[$$buf] = null;
    st.destination = "";
    st.isHistoryNavigation = false;
    st.duplex = "half";
    st.targetAddressSpace = "unknown";
    st.isReloadNavigation = false;
  }
  Request.prototype.clone = function clone() {
    if (!(this instanceof Request) || !this[$$slot] || !this[$$slot].headers) throw new TypeError("Illegal invocation");
    if (this.bodyUsed || this[$$stream] && this[$$stream].locked) throw new TypeError("Failed to execute 'clone' on 'Request': Request body is already used");
    var r = Object.create(Request.prototype), st = Object.assign({}, this[$$slot]);
    st.headers = makeHeaders(this[$$slot].headers[$$guard]);
    st.headers[$$map] = this[$$slot].headers[$$map].map(function (p) { return p.slice(); });
    st.signal = followSignal(this[$$slot].signal);
    r[$$slot] = st;
    r[$$body] = this[$$body];
    r[$$buf] = this[$$buf];
    if (this[$$stream]) {
      var t = SX.teeBody(this[$$stream]);
      this[$$stream] = t[0];
      r[$$stream] = t[1];
    }
    return r;
  };
  slots(Request, ["url", "method", "headers", "mode", "credentials", "signal", "cache", "redirect", "referrer",
    "keepalive", "integrity", "referrerPolicy", "destination", "isHistoryNavigation", "duplex", "targetAddressSpace", "isReloadNavigation"]);
  Object.defineProperty(Request.prototype, "referrer", { enumerable: true, configurable: true, get: function referrer() {
    var st = this && this[$$slot];
    if (!st || !st.headers) throw new TypeError("Illegal invocation");
    return st.referrer === "" ? "" : st.referrer === "about:client" ? "about:client" : st.referrer;
  } });
  def(g, "Request", Request);

  var nullBodyStatus = [101, 103, 204, 205, 304];
  function initResponse(r, init, body, W) {
    if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError("Failed to construct '" + W + "': The provided value is not of type 'ResponseInit'.");
    init = init || {};
    var status = init.status === undefined ? 200 : Number(init.status) & 0xffff;
    if (init.status !== undefined && (Number(init.status) !== Number(init.status) || !isFinite(Number(init.status)))) status = 0;
    if (status < 200 || status > 599) throw new RangeError("Failed to construct '" + W + "': The status provided (" + status + ") is outside the range [200, 599].");
    var text = init.statusText === undefined ? "" : byteString(init.statusText, W);
    if (!/^[\t\x20-\x7e\x80-\xff]*$/.test(text)) throw new TypeError("Failed to construct '" + W + "': Invalid statusText");
    var st = { status: status, statusText: text, ok: status >= 200 && status < 300, url: "", type: "default", redirected: false };
    st.headers = makeHeaders("response");
    if (init.headers !== undefined) fillHeaders(st.headers, init.headers, W);
    r[$$slot] = st;
    if (body !== null && nullBodyStatus.indexOf(status) >= 0) throw new TypeError("Failed to construct '" + W + "': Response with null body status cannot have body");
  }
  function Response(body, init) {
    if (!(this instanceof Response) || new.target === undefined) throw new TypeError("Failed to construct 'Response': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (body === undefined) body = null;
    var b = { body: "", type: null };
    initResponse(this, init, body, "Response");
    if (body instanceof ReadableStream) {
      if (body.locked || body[$$sst].disturbed) throw new TypeError("Failed to construct 'Response': Response body object should not be disturbed or locked");
      this[$$stream] = body;
      this[$$buf] = null;
    } else {
      b = bodyOf(body);
      this[$$buf] = typeof b.body === "string" ? host.encode(b.body) : b.body;
      this[$$none] = body === null;
    }
    if (b.type && !this[$$slot].headers.has("content-type")) this[$$slot].headers[$$map].push(["content-type", b.type]);
  }
  // multipart puts what multipart/form-data u says into f; false: it's
  // malformed.
  function multipart(u, boundary, f) {
    var s = "", i, ch = 8192;
    for (i = 0; i < u.length; i += ch) s += String.fromCharCode.apply(null, u.subarray(i, i + ch)); // (a byte a unit)
    var utf8 = function (t) { var a = new Uint8Array(t.length); for (var j = 0; j < t.length; j++) a[j] = t.charCodeAt(j); return host.utf8(a.buffer); };
    var name = function (t) { return utf8(t).replace(/%0A/gi, "\n").replace(/%0D/gi, "\r").replace(/%22/g, "\""); };
    var mark = "--" + utf8bytes(boundary), at = s.indexOf(mark);
    if (at < 0) return false;
    for (at += mark.length; ; ) {
      if (s.substr(at, 2) === "--") return /^--[ \t]*(\r\n|$)/.test(s.substr(at, 80));
      while (s[at] === " " || s[at] === "\t") at++; // (padding)
      if (s.substr(at, 2) !== "\r\n") return false;
      var end = s.indexOf("\r\n\r\n", at), next;
      if (end < 0) return false;
      var n = null, file = null, type = "text/plain";
      if (!s.slice(at + 2, end).split("\r\n").every(function (h) {
        var c = h.indexOf(":"), k = h.slice(0, c).trim().toLowerCase(), v = h.slice(c + 1).trim(), q;
        if (c < 0) return false;
        if (k === "content-type") type = v;
        if (k !== "content-disposition") return true;
        if (!/^form-data\s*;/i.test(v) || !(q = /;\s*name=(?:"([^"]*)"|([^\s";]+))/i.exec(v))) return false;
        n = name(q[1] === undefined ? q[2] : q[1]);
        if ((q = /;\s*filename=(?:"([^"]*)"|([^\s";]+))/i.exec(v))) file = name(q[1] === undefined ? q[2] : q[1]);
        return true;
      }) || n === null) return false;
      if ((next = s.indexOf("\r\n" + mark, end + 2)) < 0) return false;
      if (file === null) f.append(n, utf8(s.slice(end + 4, next)));
      else f.append(n, new File([u.slice(end + 4, next)], file, { type: type }));
      at = next + 2 + mark.length;
    }
  }
  // bodyText is a body as text: in UTF-8, a byte order mark no part of it.
  function bodyText(b) { var s = host.utf8(b); return s.charCodeAt(0) === 0xfeff ? s.slice(1) : s; }
  function bodyType(x) { return listGet(x[$$slot].headers[$$map], "content-type") || ""; }
  function utf8bytes(t) { return unescape(encodeURIComponent(t)); }
  Response.prototype = {
    // take: the whole body, once (from its stream, if it has one).
    [$$take]: function () {
      if (this.bodyUsed) return Promise.reject(new TypeError("Failed to execute on '" + (this instanceof Request ? "Request" : "Response") + "': body stream already read"));
      var st = this[$$stream];
      if (!st && (this[$$none] || this[$$buf] === null || this[$$buf] === undefined)) return Promise.resolve(new ArrayBuffer(0)); // (there's none to use)
      if (st) {
        if (st.locked) return Promise.reject(new TypeError("body stream is locked"));
        return readAll(st);
      }
      this[$$used] = true;
      return Promise.resolve(this[$$buf] || new ArrayBuffer(0));
    },
    arrayBuffer: function () { return this[$$take](); },
    text: function () { return this[$$take]().then(bodyText); },
    json: function () { return this[$$take]().then(function (b) { return jsonParse(bodyText(b)); }); },
    blob: function () { var t = bodyType(this); return this[$$take]().then(function (b) { return new Blob([b], { type: t }); }); },
    formData: function () {
      var t = bodyType(this);
      return this[$$take]().then(function (b) {
        var f = new FormData(), kind = (host.mimeOf(t) || [""])[0], m = host.mimeParam(t, "boundary");
        if (kind === "application/x-www-form-urlencoded") { new URLSearchParams(host.utf8(b)).forEach(function (v, k) { f.append(k, v); }); return f; }
        if (kind !== "multipart/form-data" || !m || !multipart(new Uint8Array(b), m, f)) throw new TypeError("Failed to fetch");
        return f;
      });
    },
    clone: function () {
      if (this.bodyUsed || this[$$stream] && this[$$stream].locked) throw new TypeError("Failed to execute 'clone' on 'Response': Response body is already used");
      var r = Object.create(Response.prototype);
      r[$$slot] = Object.assign({}, this[$$slot]);
      r[$$buf] = this[$$buf];
      r[$$none] = this[$$none];
      if (this[$$stream]) {
        var t = SX.teeBody(this[$$stream]);
        this[$$stream] = t[0];
        r[$$stream] = t[1];
      }
      r[$$slot].headers = makeHeaders(this[$$slot].headers[$$guard]);
      r[$$slot].headers[$$map] = this[$$slot].headers[$$map].map(function (p) { return p.slice(); });
      return r;
    }
  };
  // body is the body's stream (made when it's first asked for, from the
  // bytes in hand), or null for none; bodyUsed says whether it was read.
  [Request, Response].forEach(function (C) {
    Object.defineProperty(C.prototype, "body", { enumerable: true, configurable: true, get: function body() {
      if (!this[$$stream]) {
        if (this[$$buf] === null || this[$$buf] === undefined || this[$$none]) return null;
        this[$$stream] = bytesStream(this[$$used] ? null : this[$$buf]);
        if (this[$$used]) { this[$$stream].getReader(); this[$$stream][$$sst].disturbed = true; } // (its reader keeps it)
      }
      return this[$$stream];
    } });
    Object.defineProperty(C.prototype, "bodyUsed", { enumerable: true, configurable: true, get: function bodyUsed() {
      var st = this[$$stream];
      return !!(this[$$used] || st && st[$$sst].disturbed);
    } });
  });
  function bareResponse(status, guard) {
    var r = Object.create(Response.prototype);
    r[$$slot] = { status: status, statusText: "", ok: status >= 200 && status < 300, url: "", type: "default", redirected: false, headers: makeHeaders(guard) };
    r[$$buf] = null; r[$$none] = true;
    return r;
  }
  Response.error = function error() { var r = bareResponse(0, "immutable"); r[$$slot].type = "error"; return r; };
  Response.json = function json(d, init = undefined) {
    if (!arguments.length) throw new TypeError("Failed to execute 'json' on 'Response': 1 argument required, but only 0 present.");
    var text = JSON.stringify(d);
    if (text === undefined) throw new TypeError("Failed to execute 'json' on 'Response': The data is not JSON serializable");
    var r = Object.create(Response.prototype);
    initResponse(r, init, text, "Response");
    r[$$buf] = host.encode(text); r[$$none] = false;
    if (!r[$$slot].headers.has("content-type")) r[$$slot].headers[$$map].push(["content-type", "application/json"]);
    return r;
  };
  Response.redirect = function redirect(u, status = undefined) {
    if (!arguments.length) throw new TypeError("Failed to execute 'redirect' on 'Response': 1 argument required, but only 0 present.");
    var url = fetchURL(u, "Response");
    status = status === undefined ? 302 : Number(status) & 0xffff;
    if ([301, 302, 303, 307, 308].indexOf(status) < 0) throw new RangeError("Failed to execute 'redirect' on 'Response': Invalid status code");
    var r = bareResponse(status, "immutable");
    r[$$slot].headers[$$map].push(["location", url.href]);
    return r;
  };
  slots(Response, ["status", "statusText", "headers", "ok", "url", "type", "redirected"]);
  def(g, "Response", Response);

  // host.fetchKit: what Cache Storage and service workers need of Request
  // and Response that scripts can't do (a navigate request, a response
  // with a URL and type): made from plain data and the body's bytes, and
  // read back to them.
  function pairs(h) { return h[$$map].map(function (p) { return [p[0], p[1]]; }); }
  host.fetchKit = {
    isRequest: isRequestObj,
    isResponse: isResponseObj,
    request: function (m, buf) {
      var r = Object.create(Request.prototype);
      var st = { url: m.url, method: m.method || "GET", mode: m.mode || "cors", credentials: m.credentials || "same-origin",
        cache: m.cache || "default", redirect: m.redirect || "follow", referrer: m.referrer === undefined ? "about:client" : m.referrer,
        referrerPolicy: m.referrerPolicy || "", integrity: m.integrity || "", keepalive: !!m.keepalive, priority: "auto",
        destination: m.destination || "", isHistoryNavigation: !!m.history, duplex: "half", targetAddressSpace: "unknown",
        isReloadNavigation: !!m.reload, nav: m.nav || "" };
      st.headers = makeHeaders("immutable");
      st.headers[$$map] = (m.headers || []).map(function (p) { return [String(p[0]).toLowerCase(), String(p[1])]; });
      st.signal = newSignal();
      r[$$slot] = st;
      r[$$body] = null;
      r[$$buf] = buf && buf.byteLength ? buf : null;
      return r;
    },
    response: function (m, buf) {
      var r = bareResponse(m.status, "immutable");
      var s = r[$$slot];
      s.statusText = m.statusText || "";
      s.headers[$$map] = (m.headers || []).map(function (p) { return [String(p[0]).toLowerCase(), String(p[1])]; });
      s.url = m.url || ""; s.type = m.type || "default"; s.redirected = !!m.redirected;
      if (s.type === "opaqueredirect") { s.location = m.location || ""; s.redirectStatus = m.redirectStatus || 0; s.redirectPolicy = m.redirectPolicy || ""; }
      if ((s.type === "opaque" || s.type === "opaqueredirect") && m.hidden && host.hiddenHold) s.hidden = host.hiddenHold(String(m.hidden));
      r[$$none] = buf === null || buf === undefined || s.type === "opaque" || s.type === "opaqueredirect";
      r[$$buf] = r[$$none] ? null : buf;
      return r;
    },
    requestMeta: function (q) {
      var s = q[$$slot];
      return { url: s.url, method: s.method, headers: pairs(s.headers), mode: s.mode, credentials: s.credentials, cache: s.cache,
        redirect: s.redirect, referrer: s.referrer, referrerPolicy: s.referrerPolicy, destination: s.destination,
        integrity: s.integrity, keepalive: s.keepalive, reload: s.isReloadNavigation, history: s.isHistoryNavigation };
    },
    responseMeta: function (r) {
      var s = r[$$slot];
      return { status: s.status, statusText: s.statusText, headers: pairs(s.headers), url: s.url, type: s.type, redirected: s.redirected,
        location: s.location || "", redirectStatus: s.redirectStatus || 0, redirectPolicy: s.redirectPolicy || "", hidden: s.hidden ? s.hidden.id : undefined };
    },
    // used: whether its body's been read (or is being); take: all of it
    // (null for none, or one scripts can't see: an opaque response's).
    // flow: its body's stream, if it has one (not its bytes).
    flow: function (x) { return x[$$none] ? null : x[$$stream] || null; },
    used: function (x) { return x.bodyUsed || !!(x[$$stream] && x[$$stream].locked); },
    take: function (x) {
      if (x[$$none] || (x[$$buf] === null || x[$$buf] === undefined) && !x[$$stream]) { x[$$used] = true; return Promise.resolve(null); }
      return x[$$take]();
    }
  };
  // Request reads its body as Response does (Body); both have bytes().
  Blob.prototype.bytes = function bytes() { if (this === null || this === undefined || typeof this.arrayBuffer !== "function") return Promise.reject(new TypeError("Illegal invocation")); return this.arrayBuffer().then(function (b) { return new Uint8Array(b); }); };
  // (their members in the order browsers list them)
  [[Blob, "size type arrayBuffer slice stream text textStream bytes constructor"],
    [File, "name lastModified lastModifiedDate webkitRelativePath constructor"],
    [FileReader, "readyState result error onloadstart onprogress onload onabort onerror onloadend EMPTY LOADING DONE abort readAsArrayBuffer readAsBinaryString readAsDataURL readAsText constructor"]].forEach(function (x) {
    x[1].split(" ").forEach(function (k) {
      var d = Object.getOwnPropertyDescriptor(x[0].prototype, k);
      if (d && d.configurable && delete x[0].prototype[k]) Object.defineProperty(x[0].prototype, k, d);
    });
  });
  Response.prototype.bytes = function bytes() { return this[$$take]().then(function (b) { return new Uint8Array(b); }); };
  [["Request", Request], ["Response", Response]].forEach(function (x) {
    x[1].prototype.textStream = { textStream() {
      if (!(x[1] === Request ? isRequestObj : isResponseObj)(this)) throw new TypeError("Illegal invocation");
      if (this.bodyUsed || this.body && this.body.locked) throw new TypeError("Failed to execute 'textStream' on '" + x[0] + "': body stream already read");
      return (this.body || new ReadableStream({ start: function (c) { c.close(); } })).pipeThrough(new g.TextDecoderStream());
    } }.textStream;
  });
  Request.prototype[$$take] = Response.prototype[$$take];
  ["arrayBuffer", "text", "json", "blob", "formData", "bytes"].forEach(function (k) {
    var read = Response.prototype[k];
    [[Request, isRequestObj, "Request"], [Response, isResponseObj, "Response"]].forEach(function (x) {
      x[0].prototype[k] = { [k]() {
        if (!x[1](this)) return Promise.reject(new TypeError("Failed to execute '" + k + "' on '" + x[2] + "': Illegal invocation"));
        // (one that's failed already fails at once)
        var st = this[$$stream], ss = st && st[$$sst];
        if (ss && ss.state === "errored" && !st.locked) { ss.disturbed = true; return Promise.reject(ss.storedError); }
        return read.call(this);
      } }[k];
    });
  });

  function abortError() { return new DOMException("signal is aborted without reason", "AbortError"); }

  // ------------------------------------------------------------ fetch --
  def(g, "fetch", function (input, init) {
    if (this !== undefined && this !== null && this !== g && !host.isWindow(this))
      return Promise.reject(new TypeError("Failed to execute 'fetch' on '" + (g.document ? "Window" : "WorkerGlobalScope") + "': Illegal invocation"));
    if (!arguments.length) return Promise.reject(new TypeError("Failed to execute 'fetch' on '" + (g.document ? "Window" : "WorkerGlobalScope") + "': 1 argument required, but only 0 present."));
    var req;
    try { req = new Request(input, init); } catch (e) { return Promise.reject(e); }
    // The body to send: what it is, or all its stream gives.
    // (The Request made it, and its content type, once: a form's boundary
    // is in both.)
    if (req.signal && req.signal.aborted) {
      var why = req.signal.reason === undefined ? abortError() : req.signal.reason;
      if (req[$$stream] && !req[$$stream].locked) req[$$stream].cancel(why).catch(function () {});
      return Promise.reject(why);
    }
    var send = function (body) { return new Promise(function (resolve, reject) {
      if (req.signal && req.signal.aborted) { reject(req.signal.reason === undefined ? abortError() : req.signal.reason); return; }
      // It resolves with the headers; the body's stream fills as the
      // network gives it.
      var state = "waiting", ctrl = null, held = null, id;
      function fail(e) {
        if (state === "waiting" || held && state === "body") reject(e);
        else if (state === "body" && ctrl) { try { ctrl.error(e); } catch (x) {} }
        state = "done";
      }
      if (req.signal) onAbort(req.signal, function () {
        if (state === "done") return;
        host.fetchCancel(id);
        fail(req.signal.reason === undefined ? abortError() : req.signal.reason);
      });
      id = host.fetch({ method: req.method, url: req[$$slot].gone ? "blob:null/gone" : req.url, headers: req.headers[$$map], mode: req.mode, referrer: req[$$slot].referrer === "" ? "no-referrer" : req[$$slot].referrer, keepalive: req[$$slot].keepalive, referrerPolicy: req.referrerPolicy, credentials: req.credentials, redirect: req.redirect, cache: req.cache, integrity: req.integrity, nav: req.mode === "navigate" && req[$$slot].nav || "" }, body,
        function (kind, a, hidden) {
          if (state === "done") return;
          switch (kind) {
          case "head":
            var r = bareResponse(a.status, "immutable");
            r[$$slot].statusText = a.statusText || "";
            r[$$slot].headers[$$map] = (a.headers || []).map(function (p) { return [String(p[0]).toLowerCase(), String(p[1])]; });
            r[$$none] = false;
            r[$$buf] = null;
            r[$$stream] = new ReadableStream({ type: "bytes", start: function (c) { ctrl = c; }, cancel: function () { state = "done"; host.fetchCancel(id); } });
            r[$$slot].ok = a.status >= 200 && a.status < 300;
            r[$$slot].url = String(a.url || "").replace(/#[^]*$/, "");
            r[$$slot].type = a.type;
            r[$$slot].redirected = a.redirected;
            if (a.type === "opaqueredirect") { r[$$slot].location = a.location || ""; r[$$slot].redirectStatus = a.redirectStatus || 0; r[$$slot].redirectPolicy = a.redirectPolicy || ""; }
            if (a.type === "opaque" || a.type === "opaqueredirect") {
              // (no body to scripts, not even an empty one)
              r[$$none] = true; r[$$stream] = null; ctrl = null;
              r[$$slot].hidden = hidden;
            }
            if (req.method === "HEAD" || nullBodyStatus.indexOf(a.status) >= 0) { r[$$none] = true; r[$$stream] = null; ctrl = null; }
            state = "body";
            if (req.integrity && host.sriAsks && host.sriAsks(req.integrity)) {
              held = { r: r, parts: [], size: 0 }; // (till it's known to be what it should)
              return;
            }
            resolve(r);
            return;
          case "data":
            if (held) { held.parts.push(new Uint8Array(a)); held.size += a.byteLength; return; }
            if (ctrl) try { ctrl.enqueue(new Uint8Array(a)); } catch (x) {}
            return;
          case "end":
            if (held) {
              var all = new Uint8Array(held.size), at = 0;
              held.parts.forEach(function (p) { all.set(p, at); at += p.length; });
              if (held.r.type === "opaque" || !host.sriOK(req.integrity, all.buffer)) {
                state = "done";
                reject(new TypeError("Failed to fetch"));
                return;
              }
              if (all.length && ctrl) ctrl.enqueue(all);
              resolve(held.r);
            }
            // A BYOB read waiting as the body ends is answered with no bytes
            // (closing doesn't settle it: the source must respond).
            if (ctrl) try { ctrl.close(); if (ctrl.byobRequest) ctrl.byobRequest.respond(0); } catch (x) {}
            state = "done";
            return;
          case "error":
            fail(new TypeError("Failed to fetch")); // (why is the console's to say: another site's business)
          }
        });
    }); };
    return req[$$stream] ? readAll(req[$$stream]).then(send) : send(req[$$buf] || "");
  });
  Object.defineProperty(g, "fetch", { enumerable: true });
  // fetchLater: a request sent when its page goes, or the time it's given
  // is up. (Secure pages' only.)
  if (host.later) (function () {
    var W = "Failed to execute 'fetchLater' on 'Window': ";
    function FetchLaterResult() { throw new TypeError("Failed to construct 'FetchLaterResult': Illegal constructor"); }
    Object.defineProperty(FetchLaterResult.prototype, "activated", { get: { get activated() {
      var st = this === null || this === undefined ? null : this[$$late];
      if (!st) throw new TypeError("Illegal invocation");
      return st.sent;
    } }.__lookupGetter__("activated"), enumerable: true, configurable: true });
    Object.defineProperty(FetchLaterResult.prototype, Symbol.toStringTag, { value: "FetchLaterResult", configurable: true });
    Object.defineProperty(FetchLaterResult, "prototype", { writable: false });
    var $$late = host.priv("late");
    def(g, "FetchLaterResult", FetchLaterResult);
    def(g, "fetchLater", function (input, init = undefined) {
      if (!arguments.length) throw new TypeError(W + "1 argument required, but only 0 present.");
      var req, after = -1;
      if (init !== undefined && init !== null && typeof init === "object" && init.activateAfter !== undefined) {
        after = Number(init.activateAfter);
        if (!isFinite(after)) throw new TypeError(W + "Failed to read the 'activateAfter' property from 'DeferredRequestInit': The provided double value is non-finite.");
        if (after < 0) after = NaN; // (refused below)
      }
      try { req = new Request(input, init); } catch (e) {
        if (e instanceof TypeError) e.message = String(e.message).replace(/^Failed to construct 'Request': /, W);
        throw e;
      }
      if (req.signal.aborted) throw new DOMException(W + "The user aborted a fetchLater request.", "AbortError");
      if (after !== after) throw new RangeError(W + "fetchLater's activateAfter cannot be negative.");
      var u = new URL(req.url), h = u.hostname;
      if (u.protocol !== "http:" && u.protocol !== "https:") throw new TypeError(W + "fetchLater is only supported over HTTP(S).");
      if (u.protocol === "http:" && h !== "localhost" && !/\.localhost$/.test(h) && h !== "[::1]" && !/^127\.\d+\.\d+\.\d+$/.test(h))
        throw new DOMException(W + "fetchLater was passed an insecure URL.", "SecurityError");
      if (req[$$stream]) throw new TypeError(W + "fetchLater doesn't support body with unknown length.");
      var st = req[$$slot], buf = req[$$buf], n = st.url.replace(/#[^]*$/, "").length + st.referrer.length;
      if (typeof buf === "string") buf = host.encode(buf);
      if (buf) n += buf.byteLength;
      st.headers[$$map].forEach(function (p) { n += p[0].length + p[1].length; });
      var s = { sent: false }, off = null;
      var id = host.later({ method: st.method, url: st.url, headers: st.headers[$$map], mode: st.mode, referrer: st.referrer === "" ? "no-referrer" : st.referrer,
        referrerPolicy: st.referrerPolicy, credentials: st.credentials, redirect: st.redirect, cache: st.cache }, buf || "", n, after, function () { s.sent = true; if (off) off(); });
      if (typeof id === "object") throw new QuotaExceededError(W + "fetchLater exceeds its quota for the origin: got " + n + " bytes, expected less than " + id.left + " bytes.");
      off = onAbort(req.signal, function () { host.laterCancel(id); });
      var r = Object.create(FetchLaterResult.prototype);
      r[$$late] = s;
      return r;
    });
    Object.defineProperty(g, "fetchLater", { enumerable: true });
  })();

  // ---------------------------------------------- AbortController etc. --
  // A signal's state, in a private slot (any realm's of the agent): whether
  // it's aborted, and why; its abort algorithms (what the browser does then,
  // before its abort event); the signals it depends on (AbortSignal.any's),
  // and those that depend on it (which are never each other's sources).
  function AbortSignal() { throw new TypeError("Illegal constructor"); }
  AbortSignal.prototype = Object.create(EventTarget.prototype, { constructor: { value: AbortSignal, writable: true, configurable: true } });
  Object.setPrototypeOf(AbortSignal, EventTarget);
  host.handlerProps(AbortSignal.prototype, "abort");
  function signalOf(x) { return x !== null && typeof x === "object" ? x[$$ab] : undefined; }
  function newSignal(proto) {
    var s = Object.create(proto || AbortSignal.prototype);
    s[$$ab] = { sig: s, aborted: false, reason: undefined, algos: [], sources: null, deps: [] };
    return s;
  }
  function abortedSignal(r) {
    var s = newSignal();
    s[$$ab].aborted = true;
    s[$$ab].reason = r;
    return s;
  }
  // onAbort has f run when signal x aborts (which it hasn't yet); what it
  // returns takes it back.
  function onAbort(x, f) {
    var st = signalOf(x);
    st.algos.push(f);
    return function () { var i = st.algos.indexOf(f); if (i >= 0) st.algos.splice(i, 1); };
  }
  // dependentSignal is a signal that aborts with the first of list.
  function dependentSignal(list, proto) {
    var r = newSignal(proto), st = r[$$ab], i;
    for (i = 0; i < list.length; i++) {
      var x = signalOf(list[i]);
      if (x.aborted) { st.aborted = true; st.reason = x.reason; return r; }
    }
    st.sources = [];
    list.forEach(function (y) {
      (signalOf(y).sources || [signalOf(y)]).forEach(function (src) {
        if (st.sources.indexOf(src) >= 0) return;
        st.sources.push(src);
        src.deps.push(st);
      });
    });
    return r;
  }
  // signalAbort: the signal and its dependents aborted, then what each does
  // and its abort event, the signal's first.
  function signalAbort(sig, r) {
    var st = signalOf(sig);
    if (st.aborted) return;
    st.aborted = true;
    st.reason = r === undefined ? abortError() : r;
    var all = [st];
    st.deps.forEach(function (d) { if (!d.aborted) { d.aborted = true; d.reason = st.reason; all.push(d); } });
    st.deps = [];
    var threw = null;
    all.forEach(function (d) {
      var algos = d.algos;
      d.algos = [];
      algos.forEach(function (f) { try { f(); } catch (e) { threw = threw || { e: e }; } });
      var ev = new Event("abort");
      if (host.fireTrusted) host.fireTrusted(d.sig, ev); else EventTarget.prototype.dispatchEvent.call(d.sig, ev);
    });
    if (threw) throw threw.e; // (an iterator's return(), an Observable's source)
  }
  // dropSignal has a dependent signal follow its sources no more.
  function dropSignal(sig) {
    var st = signalOf(sig);
    (st.sources || []).forEach(function (src) { var i = src.deps.indexOf(st); if (i >= 0) src.deps.splice(i, 1); });
  }
  // host.abort: the same, for the scripts after this.
  host.abort = { of: signalOf, make: newSignal, on: onAbort, any: dependentSignal, signal: signalAbort, drop: dropSignal };
  if (host.abortHook) host.abortHook(onAbort);
  function signalAcc(k) {
    Object.defineProperty(AbortSignal.prototype, k, { get: { ["get " + k]: function () {
      var st = signalOf(this);
      if (!st) throw new TypeError("Illegal invocation");
      return st[k];
    } }["get " + k], enumerable: true, configurable: true });
  }
  signalAcc("aborted");
  signalAcc("reason");
  AbortSignal.prototype.throwIfAborted = function throwIfAborted() {
    var st = signalOf(this);
    if (!st) throw new TypeError("Illegal invocation");
    if (st.aborted) throw st.reason;
  };
  AbortSignal.abort = { abort(reason) { return abortedSignal(reason === undefined ? abortError() : reason); } }.abort;
  Object.defineProperty(AbortSignal.abort, "length", { value: 0, configurable: true });
  AbortSignal.timeout = { timeout(milliseconds) {
    if (!arguments.length) throw new TypeError("Failed to execute 'timeout' on 'AbortSignal': 1 argument required, but only 0 present.");
    var ms = Math.trunc(Number(milliseconds));
    if (ms !== ms || ms < 0 || ms > 9007199254740991) throw new TypeError("Failed to execute 'timeout' on 'AbortSignal': Value is outside the 'unsigned long long' value range.");
    var s = newSignal();
    g.setTimeout(function () { signalAbort(s, new DOMException("signal timed out", "TimeoutError")); }, ms);
    return s;
  } }.timeout;
  // signalList is AbortSignal.any's and TaskSignal.any's argument.
  function signalList(signals, what) {
    if (signals === null || typeof signals !== "object" && typeof signals !== "function" || typeof signals[Symbol.iterator] !== "function")
      throw new TypeError("Failed to execute 'any' on '" + what + "': The provided value cannot be converted to a sequence.");
    var list = Array.from(signals);
    list.forEach(function (x) { if (!signalOf(x)) throw new TypeError("Failed to execute 'any' on '" + what + "': Failed to convert value to 'AbortSignal'."); });
    return list;
  }
  AbortSignal.any = { any(signals) { return dependentSignal(signalList(signals, "AbortSignal")); } }.any;
  function AbortController() {
    if (new.target === undefined) throw new TypeError("Failed to construct 'AbortController': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$ctl] = newSignal();
  }
  function controlled(c) {
    var s = c !== null && typeof c === "object" ? c[$$ctl] : undefined;
    if (!s) throw new TypeError("Illegal invocation");
    return s;
  }
  Object.defineProperty(AbortController.prototype, "signal", { get: { ["get signal"]: function () { return controlled(this); } }["get signal"], enumerable: true, configurable: true });
  AbortController.prototype.abort = { abort(reason) { signalAbort(controlled(this), reason); } }.abort;
  Object.defineProperty(AbortController.prototype.abort, "length", { value: 0, configurable: true });
  [AbortSignal, AbortController].forEach(function (C) {
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
  });
  def(g, "AbortSignal", AbortSignal);
  def(g, "AbortController", AbortController);

  // ------------------------------------------ Prioritized Task Scheduling --
  // scheduler.postTask and scheduler.yield: tasks run one a task, the
  // highest priority first (a yield's continuation ahead of tasks of its
  // priority); TaskController's signal carries a priority it can change.
  var taskPriorities = ["user-blocking", "user-visible", "background"];
  function checkPriority(p, what) {
    if (taskPriorities.indexOf(p) < 0) throw new TypeError("Failed to execute '" + what + "': The provided value '" + p + "' is not a valid enum value of type TaskPriority.");
    return p;
  }
  function TaskSignal() { throw new TypeError("Illegal constructor"); }
  TaskSignal.prototype = Object.create(AbortSignal.prototype, { constructor: { value: TaskSignal, writable: true, configurable: true } });
  Object.setPrototypeOf(TaskSignal, AbortSignal);
  host.handlerProps(TaskSignal.prototype, "prioritychange");
  Object.defineProperty(TaskSignal.prototype, "priority", { get: function () { return this[$$slot].priority; }, configurable: true, enumerable: true });
  // A task signal's own state: its priority, whether it's changing, what's
  // done when it does (algos), the signal it takes it from (source) and
  // those that take it from it (deps).
  TaskSignal.any = { any(signals, init) {
    var list = signalList(signals, "TaskSignal"), p = init === undefined || init === null ? undefined : init.priority;
    var from = p !== null && typeof p === "object" && p[$$slot] && p[$$slot].taskSignal ? p[$$slot] : null;
    if (!from && p !== undefined) p = checkPriority(String(p), "any");
    var s = taskState(dependentSignal(list, TaskSignal.prototype), from ? from.priority : p === undefined ? "user-visible" : p);
    if (from && (from = from.source || from)) {
      s[$$slot].source = from;
      if (!from.fixed) from.deps.push(s[$$slot]);
    } else s[$$slot].fixed = true;
    return s;
  } }.any;
  Object.defineProperty(TaskSignal.any, "length", { value: 1, configurable: true });
  function taskState(sig, priority) {
    sig[$$slot] = { taskSignal: sig, priority: priority, changing: false, fixed: false, source: null, deps: [], algos: [] };
    return sig;
  }
  function newTaskSignal(priority) { return taskState(newSignal(TaskSignal.prototype), priority); }
  function priorityChange(sl, p) {
    if (sl.changing) throw new DOMException("Failed to execute 'setPriority': The priority is already being changed.", "NotAllowedError");
    if (sl.priority === p) return;
    var was = sl.priority;
    sl.changing = true;
    sl.priority = p;
    try {
      sl.algos.slice().forEach(function (f) { f(); });
      var ev = new TaskPriorityChangeEvent("prioritychange", { previousPriority: was });
      if (host.fireTrusted) host.fireTrusted(sl.taskSignal, ev); else sl.taskSignal.dispatchEvent(ev);
    } finally { sl.changing = false; }
    sl.deps.forEach(function (d) { priorityChange(d, p); });
  }
  function TaskPriorityChangeEvent(type, init) {
    var e = new Event(type, init);
    Object.setPrototypeOf(e, TaskPriorityChangeEvent.prototype);
    if (!init || init.previousPriority === undefined) throw new TypeError("Failed to construct 'TaskPriorityChangeEvent': required member previousPriority is undefined.");
    wasPriority.set(e, checkPriority(String(init.previousPriority), "TaskPriorityChangeEvent"));
    return e;
  }
  TaskPriorityChangeEvent.prototype = Object.create(Event.prototype, { constructor: { value: TaskPriorityChangeEvent, writable: true, configurable: true } });
  var wasPriority = new WeakMap();
  Object.defineProperty(TaskPriorityChangeEvent.prototype, "previousPriority", { get: Object.getOwnPropertyDescriptor({ get previousPriority() {
    if (!wasPriority.has(this)) throw new TypeError("Illegal invocation");
    return wasPriority.get(this);
  } }, "previousPriority").get, enumerable: true, configurable: true });
  function TaskController(init) {
    var p = init && init.priority !== undefined ? checkPriority(String(init.priority), "TaskController") : "user-visible";
    this[$$ctl] = newTaskSignal(p);
  }
  TaskController.prototype = Object.create(AbortController.prototype, { constructor: { value: TaskController, writable: true, configurable: true } });
  Object.setPrototypeOf(TaskController, AbortController);
  TaskController.prototype.setPriority = function (p) {
    p = checkPriority(String(p), "setPriority");
    priorityChange(controlled(this)[$$slot], p);
  };
  var taskQueues = { "user-blocking": [[], []], "user-visible": [[], []], "background": [[], []] };
  function taskPick() {
    for (var i = 0; i < 3; i++) {
      var qs = taskQueues[taskPriorities[i]];
      for (var j = 0; j < 2; j++) if (qs[j].length) return qs[j].shift();
    }
    return null;
  }
  function taskMove(t) { // its signal's priority changed
    for (var i = 0; i < 3; i++) {
      var qs = taskQueues[taskPriorities[i]];
      for (var j = 0; j < 2; j++) {
        var k = qs[j].indexOf(t);
        if (k >= 0) { qs[j].splice(k, 1); taskQueues[t.priority()][t.cont ? 0 : 1].push(t); taskKick(t); return; }
      }
    }
  }
  // (a task's turn, which the best waiting then takes: what's
  // user-blocking, and what yielded, goes before other tasks; what's in
  // the background after them)
  function taskKick(t) {
    var p = t.priority();
    function turn() { var x = taskPick(); if (x) x.run(); }
    if (p === "background") host.task(turn, -1);
    else if (t.cont || p === "user-blocking") host.task(turn, 1);
    else host.task(turn);
  }
  function taskPost(run, opts, cont, what, callback) {
    return new Promise(function (resolve, reject) {
      var sig = opts && opts.signal, fixed = opts && opts.priority !== undefined ? checkPriority(String(opts.priority), what) : null;
      if (sig != null && !signalOf(sig)) throw new TypeError("Failed to execute '" + what + "' on 'Scheduler': member signal is not of type AbortSignal.");
      if (sig && sig.aborted) { reject(sig.reason); return; }
      var tsig = sig && sig[$$slot] && sig[$$slot].taskSignal ? sig[$$slot] : null;
      var delay = opts && opts.delay !== undefined ? Math.max(0, Number(opts.delay) || 0) : 0;
      var t = { cont: cont, done: false, queued: false };
      t.priority = function () { return fixed || (tsig ? tsig.priority : "user-visible"); };
      function unqueue() {
        var qs = taskQueues[t.priority()];
        for (var j = 0; j < 2; j++) { var k = qs[j].indexOf(t); if (k >= 0) qs[j].splice(k, 1); }
      }
      t.run = function () {
        if (t.done) return;
        t.done = true;
        if (callback && host.lapsed && host.lapsed(callback)) return; // (nor is it told of)
        try { resolve(run()); } catch (e) { reject(e); }
      };
      if (sig) {
        onAbort(sig, function () { if (t.done) return; t.done = true; unqueue(); reject(signalOf(sig).reason); });
        if (tsig && !fixed) tsig.algos.push(function () { if (!t.done && t.queued) taskMove(t); });
      }
      function enqueue() {
        if (t.done) return;
        t.queued = true;
        taskQueues[t.priority()][cont ? 0 : 1].push(t);
        taskKick(t);
      }
      if (delay > 0) g.setTimeout(enqueue, delay); else enqueue();
    });
  }
  function Scheduler() { throw new TypeError("Illegal constructor"); }
  Scheduler.prototype.postTask = function postTask(callback, options) {
    if (typeof callback !== "function") return Promise.reject(new TypeError("Failed to execute 'postTask' on 'Scheduler': parameter 1 is not of type 'SchedulerPostTaskCallback'."));
    try { return taskPost(function () { return callback(); }, options || {}, false, "postTask", callback); } catch (e) { return Promise.reject(e); }
  };
  Scheduler.prototype.yield = function yield_() {
    return taskPost(function () { return undefined; }, {}, true, "yield");
  };
  Object.defineProperty(Scheduler.prototype, "yield", { value: Scheduler.prototype.yield, writable: true, configurable: true });
  Object.defineProperty(Scheduler.prototype.yield, "name", { value: "yield" });
  [Scheduler, TaskController, TaskSignal, TaskPriorityChangeEvent].forEach(function (c) {
    Object.defineProperty(c.prototype, Symbol.toStringTag, { value: c.name, configurable: true });
  });
  def(g, "Scheduler", Scheduler);
  def(g, "TaskController", TaskController);
  def(g, "TaskSignal", TaskSignal);
  def(g, "TaskPriorityChangeEvent", TaskPriorityChangeEvent);
  var theScheduler = Object.create(Scheduler.prototype);
  Object.defineProperty(g, "scheduler", { get: function () { return theScheduler; }, configurable: true, enumerable: true });

  // --------------------------------------------------- XMLHttpRequest --
  // By its standard, and as Chrome where that leaves room (which events a
  // synchronous one fires, how often progress is told). Its state is in
  // its slot, x: what came is kept in parts, and made the text, buffer or
  // document asked for when the page asks for it.
  function XMLHttpRequest() {
    if (!new.target) throw new TypeError("Failed to construct 'XMLHttpRequest': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$slot] = {
      xhr: true, self: this, state: 0, sending: false, sync: false, failed: false, gone: false,
      method: "", url: "", headers: [], mime: null, type: "", timeout: 0, creds: false,
      upload: null, uploading: false, // uploading: its upload's events are to be fired
      told: false, // its body's gone (or it has none)
      size: 0, reply: null, total: 0, parts: [], got: 0, read: 0, text: "", dec: null, ended: false, value: undefined, doc: undefined,
      id: 0, gen: 0, timer: 0, began: 0, tick: 0, held: false, said: false
    };
  }
  // XMLHttpRequestEventTarget: what a request and its upload fire.
  function XMLHttpRequestEventTarget() { throw new TypeError("Illegal constructor"); }
  XMLHttpRequestEventTarget.prototype = Object.create(EventTarget.prototype, { constructor: { value: XMLHttpRequestEventTarget, writable: true, configurable: true } });
  Object.setPrototypeOf(XMLHttpRequestEventTarget, EventTarget);
  host.handlerProps(XMLHttpRequestEventTarget.prototype, "loadstart progress abort error load timeout loadend");
  def(g, "XMLHttpRequestEventTarget", XMLHttpRequestEventTarget);
  function XMLHttpRequestUpload() { throw new TypeError("Illegal constructor"); }
  XMLHttpRequestUpload.prototype = Object.create(XMLHttpRequestEventTarget.prototype, { constructor: { value: XMLHttpRequestUpload, writable: true, configurable: true } });
  Object.setPrototypeOf(XMLHttpRequestUpload, XMLHttpRequestEventTarget);
  def(g, "XMLHttpRequestUpload", XMLHttpRequestUpload);
  XMLHttpRequest.prototype = Object.create(XMLHttpRequestEventTarget.prototype, { constructor: { value: XMLHttpRequest, writable: true, configurable: true } });
  Object.setPrototypeOf(XMLHttpRequest, XMLHttpRequestEventTarget);
  host.handlerProps(XMLHttpRequest.prototype, "readystatechange");
  var xp = XMLHttpRequest.prototype;
  ["UNSENT", "OPENED", "HEADERS_RECEIVED", "LOADING", "DONE"].forEach(function (k, i) {
    Object.defineProperty(XMLHttpRequest, k, { value: i, enumerable: true });
    Object.defineProperty(xp, k, { value: i, enumerable: true });
  });
  var xhrLater = g.setTimeout, xhrUnlater = g.clearTimeout, jsonParse = JSON.parse, xhrClock = Date.now;
  var sharedLength = typeof SharedArrayBuffer === "function" ? Object.getOwnPropertyDescriptor(SharedArrayBuffer.prototype, "byteLength").get : null;
  function isShared(b) {
    if (!sharedLength || b === null || typeof b !== "object") return false;
    try { sharedLength.call(ArrayBuffer.isView(b) ? b.buffer : b); return true; } catch (e) { return false; }
  }
  function xhrOf(o) {
    var x = o === null || o === undefined ? undefined : o[$$slot];
    if (!x || x.xhr !== true) throw new TypeError("Illegal invocation");
    return x;
  }
  function xhrError(what, name, msg) { return new DOMException("Failed to " + what + " 'XMLHttpRequest': " + msg, name); }

  function xhrFire(x, type) { host.fireTrusted(x.self, new Event(type)); }
  function xhrProgress(target, type, loaded, total) {
    var known = total > 0 && loaded <= total;
    host.fireTrusted(target, new ProgressEvent(type, { lengthComputable: known, loaded: loaded, total: known ? total : 0 }));
  }
  function xhrTurn(x, state) {
    if (x.state === state) return;
    x.state = state;
    if (!x.sync || state < 2 || state === 4) xhrFire(x, "readystatechange");
    if (x.state !== 4 || x.failed) return;
    var got = x.got, total = x.total;
    xhrProgress(x.self, "load", got, total);
    xhrProgress(x.self, "loadend", got, total);
  }
  // xhrTell tells of what's come: at once, then not more often than each
  // 50 ms (as Chrome).
  function xhrTell(x) {
    if (x.tick) { x.held = true; return; }
    x.tick = xhrLater.call(g, function tick() {
      x.tick = 0;
      if (!x.held) return;
      x.held = false;
      x.tick = xhrLater.call(g, tick, 50);
      xhrSay(x);
    }, 50);
    xhrSay(x);
  }
  function xhrSay(x) {
    var gen = x.gen;
    if (x.said) xhrFire(x, "readystatechange");
    x.said = true;
    if (gen === x.gen && x.state === 3) xhrProgress(x.self, "progress", x.got, x.total);
  }
  function xhrIdle(x) { // no more of its timers
    if (x.timer) { xhrUnlater.call(g, x.timer); x.timer = 0; }
    if (x.tick) { xhrUnlater.call(g, x.tick); x.tick = 0; }
  }
  // xhrStop ends what it's doing, and forgets what came.
  function xhrStop(x) {
    x.gen++;
    if (x.id) { host.fetchCancel(x.id); x.id = 0; }
    xhrIdle(x);
    x.sending = x.held = x.said = x.ended = false;
    x.reply = x.dec = null;
    x.parts = [];
    x.total = x.got = x.read = 0;
    x.text = "";
    x.value = x.doc = undefined;
  }
  function xhrFail(x, type) {
    xhrStop(x);
    x.failed = true;
    x.state = 4;
    xhrFire(x, "readystatechange");
    if (!x.told) {
      x.told = true;
      if (x.uploading) {
        xhrProgress(x.upload, type, 0, 0);
        xhrProgress(x.upload, "loadend", 0, 0);
      }
    }
    xhrProgress(x.self, type, 0, 0);
    xhrProgress(x.self, "loadend", 0, 0);
  }
  function xhrArm(x) { // its timeout, from when it was sent
    if (x.timer) { xhrUnlater.call(g, x.timer); x.timer = 0; }
    if (x.timeout > 0) x.timer = xhrLater.call(g, function () { x.timer = 0; xhrFail(x, "timeout"); }, Math.max(0, x.timeout - (xhrClock() - x.began)));
  }
  // xhrSent: n of its body's bytes have gone.
  function xhrSent(x, n) {
    if (x.told) return;
    var gen = x.gen;
    if (n >= x.size) x.told = true;
    if (!x.uploading) return;
    xhrProgress(x.upload, "progress", n, x.size);
    if (n < x.size) return;
    if (gen === x.gen) xhrProgress(x.upload, "load", n, x.size);
    if (gen === x.gen) xhrProgress(x.upload, "loadend", n, x.size);
  }

  // xhrType is the type of what came: [essence, charset, all of it].
  function xhrType(x) {
    var given = x.reply ? host.mimeOf(xhrHeader(x, "content-type") || "") : null;
    if (!x.mime) return given || ["text/xml", "", "text/xml"];
    var said = host.mimeOf(x.mime);
    return [said[0], said[1] || given && given[1] || "", said[2]];
  }
  function xhrHeader(x, name) {
    var out = null, hs = x.reply ? x.reply.headers || [] : [];
    for (var i = 0; i < hs.length; i++) if (hs[i][0] === name) out = out === null ? hs[i][1] : out + ", " + hs[i][1];
    return out;
  }
  function xmlType(t) { return t === "text/xml" || t === "application/xml" || t.slice(-4) === "+xml"; }
  function xhrBytes(x) { // all that came
    var all = new Uint8Array(x.got), at = 0;
    for (var i = 0; i < x.parts.length; i++) { all.set(x.parts[i], at); at += x.parts[i].byteLength; }
    return all;
  }
  // xhrDecoder is what reads its text, given all that's come so far:
  // null when that's too little to say.
  function xhrDecoder(x) {
    if (x.type === "json") return new TextDecoder(); // (JSON is in UTF-8, whatever is said)
    var b = x.parts.length === 1 ? x.parts[0] : xhrBytes(x), n = b.length, name = "";
    if (n < 3 && x.state !== 4 && (n === 0 || b[0] === 0xef || b[0] === 0xfe || b[0] === 0xff)) return null;
    if (b[0] === 0xef && b[1] === 0xbb && b[2] === 0xbf) name = "utf-8";
    else if (b[0] === 0xfe && b[1] === 0xff) name = "utf-16be";
    else if (b[0] === 0xff && b[1] === 0xfe) name = "utf-16le";
    else {
      var t = xhrType(x);
      if (t[1]) {
        name = host.encodingName(t[1]);
        if (!name && host.replacementLabel(t[1])) return { decode: function (u, o) { return o || u === undefined ? "" : "\ufffd"; }, bad: true };
      }
      if (!name && (xmlType(t[0]) && x.type !== "text" || t[0] === "text/html" && x.type === "document")) name = host.markupEncoding(b.buffer.slice(b.byteOffset, b.byteOffset + Math.min(n, 1024)), t[0] !== "text/html");
    }
    return new TextDecoder(name || "utf-8");
  }
  function xhrText(x) {
    if (!x.dec && !(x.dec = xhrDecoder(x))) return "";
    if (x.dec.bad) return x.got ? "\ufffd" : "";
    for (; x.read < x.parts.length; x.read++) x.text += x.dec.decode(x.parts[x.read], { stream: true });
    if (x.state === 4 && !x.ended) { x.ended = true; x.text += x.dec.decode(); }
    return x.text;
  }
  function xhrDocument(x) {
    if (x.doc !== undefined) return x.doc;
    var t = xhrType(x)[0];
    x.doc = null;
    if (host.parseDocument && x.got > 0 && (xmlType(t) || t === "text/html" && x.type === "document")) {
      x.doc = host.parseDocument(xhrText(x), t, x.reply.url);
      var lm = xhrHeader(x, "last-modified");
      if (x.doc && lm && documentMade && Date.parse(lm)) documentMade.set(x.doc, new Date(lm));
    }
    return x.doc;
  }

  // xhrBody is a body as it's sent: {body, type, text (it's a string, in
  // UTF-8 whatever its type says)}, or null.
  function xhrBody(b) {
    if (b === null || b === undefined) return null;
    var r;
    if (typeof b === "object" && b.nodeType === 9 && typeof b.contentType === "string") {
      var html = !xmlType(b.contentType), out = "";
      if (html) {
        for (var n = b.firstChild; n; n = n.nextSibling) out += n.nodeType === 1 ? n.outerHTML : new XMLSerializer().serializeToString(n);
      } else out = new XMLSerializer().serializeToString(b);
      return { body: out, type: (html ? "text/html" : "application/xml") + ";charset=UTF-8", text: true };
    }
    if (isShared(b)) throw new TypeError("Failed to execute 'send' on 'XMLHttpRequest': The provided " + (ArrayBuffer.isView(b) ? "ArrayBufferView" : "ArrayBuffer") + " value must not be shared.");
    if (typeof b === "object" && (isParams(b) || isForm(b) || isBlob(b) || isArrayBuffer(b) || ArrayBuffer.isView(b))) {
      r = bodyOf(b);
      return { body: r.body, type: r.type, text: isParams(b) };
    }
    return { body: String(b), type: "text/plain;charset=UTF-8", text: true };
  }

  Object.defineProperties(xp, Object.getOwnPropertyDescriptors({
    get readyState() { return xhrOf(this).state; },
    get timeout() { return xhrOf(this).timeout; },
    set timeout(v) {
      var x = xhrOf(this);
      v = v >>> 0;
      if (x.sync && !host.inWorker) throw xhrError("set the 'timeout' property on", "InvalidAccessError", "Timeouts cannot be set for synchronous requests made from a document.");
      x.timeout = v;
      if (x.sending && !x.sync) xhrArm(x);
    },
    get withCredentials() { return xhrOf(this).creds; },
    set withCredentials(v) {
      var x = xhrOf(this);
      if (x.state > 1 || x.sending) throw xhrError("set the 'withCredentials' property on", "InvalidStateError", "The value may only be set if the object's state is UNSENT or OPENED.");
      x.creds = !!v;
    },
    get upload() {
      var x = xhrOf(this);
      if (!x.upload) x.upload = Object.create(XMLHttpRequestUpload.prototype);
      return x.upload;
    },
    get responseURL() { var r = xhrOf(this).reply; return r ? String(r.url || "").replace(/#.*$/, "") : ""; },
    get status() { var r = xhrOf(this).reply; return r ? r.status : 0; },
    get statusText() { var r = xhrOf(this).reply; return r ? r.statusText : ""; },
    get responseType() { return xhrOf(this).type; },
    set responseType(v) {
      var x = xhrOf(this);
      v = String(v);
      if (["", "arraybuffer", "blob", "document", "json", "text"].indexOf(v) < 0 || v === "document" && host.inWorker) return;
      if (x.state > 2) throw xhrError("set the 'responseType' property on", "InvalidStateError", "The response type cannot be set if the object's state is LOADING or DONE.");
      if (x.sync && !host.inWorker) throw xhrError("set the 'responseType' property on", "InvalidAccessError", "The response type cannot be changed for synchronous requests made from a document.");
      x.type = v;
    },
    get response() {
      var x = xhrOf(this);
      if (x.type === "" || x.type === "text") return x.state > 2 ? xhrText(x) : "";
      if (x.state !== 4 || x.failed) return null;
      if (x.type === "document") return xhrDocument(x);
      if (x.value !== undefined) return x.value;
      if (x.type === "json") {
        x.value = null;
        try { x.value = jsonParse(xhrText(x)); } catch (e) {}
      } else {
        var b = xhrBytes(x).buffer;
        x.value = x.type === "blob" ? new Blob([b], { type: xhrType(x)[2] }) : b;
      }
      x.parts = [];
      return x.value;
    },
    get responseText() {
      var x = xhrOf(this);
      if (x.type !== "" && x.type !== "text") throw xhrError("read the 'responseText' property from", "InvalidStateError", "The value is only accessible if the object's 'responseType' is '' or 'text' (was '" + x.type + "').");
      return x.state > 2 ? xhrText(x) : "";
    },
    get responseXML() {
      var x = xhrOf(this);
      if (x.type !== "" && x.type !== "document") throw xhrError("read the 'responseXML' property from", "InvalidStateError", "The value is only accessible if the object's 'responseType' is '' or 'document' (was '" + x.type + "').");
      return x.state === 4 && !x.failed ? xhrDocument(x) : null;
    },
    open(method, url) {
      var x = xhrOf(this), sync = false, user = null, pass = null, m = byteString(method);
      url = String(url);
      if (arguments.length > 2) {
        sync = !arguments[2];
        if (arguments[3] !== undefined && arguments[3] !== null) user = String(arguments[3]);
        if (arguments[4] !== undefined && arguments[4] !== null) pass = String(arguments[4]);
      }
      if (!tokenRe.test(m)) throw xhrError("execute 'open' on", "SyntaxError", "'" + m + "' is not a valid HTTP method.");
      var um = m.toUpperCase();
      if (um === "CONNECT" || um === "TRACE" || um === "TRACK") throw xhrError("execute 'open' on", "SecurityError", "'" + m + "' HTTP method is unsupported.");
      if (!host.parses(url)) throw xhrError("execute 'open' on", "SyntaxError", "Invalid URL");
      if (sync && !host.inWorker) {
        if (x.timeout > 0) throw xhrError("execute 'open' on", "InvalidAccessError", "Synchronous requests must not set a timeout.");
        if (x.type !== "") throw xhrError("execute 'open' on", "InvalidAccessError", "Synchronous requests from a document must not set a response type.");
      }
      url = host.resolve(url);
      if (user !== null || pass !== null) {
        var u = new URL(url);
        if (user !== null) u.username = user;
        if (pass !== null) u.password = pass;
        url = u.href;
      }
      xhrStop(x);
      x.method = ["DELETE", "GET", "HEAD", "OPTIONS", "POST", "PUT"].indexOf(um) >= 0 ? um : m;
      x.url = url;
      x.gone = blobGone(url);
      x.headers = [];
      x.sync = sync;
      x.failed = x.told = x.uploading = false;
      xhrTurn(x, 1);
    },
    setRequestHeader(name, value) {
      var x = xhrOf(this), n = byteString(name), v = byteString(value);
      if (x.state !== 1 || x.sending) throw xhrError("execute 'setRequestHeader' on", "InvalidStateError", "The object's state must be OPENED.");
      if (!tokenRe.test(n)) throw xhrError("execute 'setRequestHeader' on", "SyntaxError", "'" + n + "' is not a valid HTTP header field name.");
      try { v = headerValue(v); } catch (e) { throw xhrError("execute 'setRequestHeader' on", "SyntaxError", "'" + v + "' is not a valid HTTP header field value."); }
      if (forbiddenRequestHeader(n, v)) return;
      var ln = n.toLowerCase();
      for (var i = 0; i < x.headers.length; i++) if (x.headers[i][0] === ln) { x.headers[i][1] += ", " + v; return; }
      x.headers.push([ln, v, n]);
    },
    overrideMimeType(mime) {
      var x = xhrOf(this);
      mime = String(mime);
      if (x.state > 2) throw xhrError("execute 'overrideMimeType' on", "InvalidStateError", "MimeType cannot be overridden when the state is LOADING or DONE.");
      x.mime = host.mimeOf(mime) ? mime : "application/octet-stream";
    },
    getResponseHeader(name) {
      var x = xhrOf(this);
      return xhrHeader(x, byteString(name).toLowerCase());
    },
    getAllResponseHeaders() {
      var x = xhrOf(this), out = "", last = null, hs = x.reply ? (x.reply.headers || []).slice() : [];
      hs.sort(function (a, b) { a = a[0].toUpperCase(); b = b[0].toUpperCase(); return a < b ? -1 : a > b ? 1 : 0; }); // (by their names in capitals)
      for (var i = 0; i < hs.length; i++) {
        if (hs[i][0] === last) out += ", " + hs[i][1];
        else out += (last === null ? "" : "\r\n") + (last = hs[i][0]) + ": " + hs[i][1];
      }
      return last === null ? "" : out + "\r\n";
    },
    abort() {
      var x = xhrOf(this), going = x.state === 1 && x.sending || x.state === 2 || x.state === 3;
      xhrStop(x);
      if (going) xhrFail(x, "abort");
      if (x.state === 4) x.state = 0;
    },
    send() {
      var x = xhrOf(this), b = xhrBody(arguments[0]);
      if (x.state !== 1 || x.sending) throw xhrError("execute 'send' on", "InvalidStateError", "The object's state must be OPENED.");
      if (x.method === "GET" || x.method === "HEAD") b = null;
      if (b) {
        var ct = null;
        x.headers.forEach(function (h) { if (h[0] === "content-type") ct = h; });
        if (!ct && b.type) x.headers.push(["content-type", b.type, "Content-Type"]);
        else if (ct && b.text) ct[1] = host.mimeUTF8(ct[1]);
      }
      x.failed = false;
      x.told = !b;
      x.sending = true;
      var req = { via: "xhr", by: "xmlhttprequest", method: x.method, url: x.gone ? "blob:null/gone" : x.url, headers: x.headers, mode: "cors", referrerPolicy: "", credentials: x.creds ? "include" : "same-origin", redirect: "follow", nav: "" };
      var body = b ? b.body : "";
      if (x.sync) {
        x.told = true;
        var r = host.useFeature("sync-xhr", true) ? host.requestSync(req, body, x.timeout) : { error: "not allowed" };
        x.sending = false;
        if (r.error) {
          xhrStop(x);
          x.failed = true;
          x.state = 4;
          throw xhrError("execute 'send' on", r.late ? "TimeoutError" : "NetworkError", "Failed to load '" + req.url + "'" + (r.late ? ": The request timed out." : "."));
        }
        x.reply = r.reply;
        x.parts = [new Uint8Array(r.buf)];
        x.got = r.buf.byteLength;
        x.total = xhrTotal(x);
        xhrTurn(x, 4);
        return;
      }
      var gen = x.gen;
      if (b && x.upload && host.listens(x.upload)) {
        x.uploading = req.progress = true;
        if (typeof body === "string") body = host.encode(body);
        x.size = body.byteLength;
      } else x.size = 0;
      xhrProgress(x.self, "loadstart", 0, 0);
      if (!x.sending || gen !== x.gen) return;
      if (x.uploading) {
        xhrProgress(x.upload, "loadstart", 0, x.size);
        if (!x.sending || gen !== x.gen) return;
      }
      x.began = xhrClock();
      xhrArm(x);
      // The body comes as it arrives: pages that read a reply bit by bit
      // look at responseText as progress is told.
      x.id = host.fetch(req, body, function (kind, a, stopped) {
        if (gen !== x.gen) return; // aborted, or opened again
        switch (kind) {
        case "sent":
          xhrSent(x, a);
          return;
        case "head":
          xhrSent(x, x.size);
          if (gen !== x.gen) return;
          x.reply = a;
          x.total = xhrTotal(x);
          xhrTurn(x, 2);
          return;
        case "data":
          x.parts.push(new Uint8Array(a));
          x.got += a.byteLength;
          xhrTurn(x, 3);
          if (gen === x.gen) xhrTell(x);
          return;
        case "end":
          if (x.held) { x.held = false; xhrSay(x); }
          if (gen !== x.gen) return;
          xhrIdle(x);
          x.id = 0;
          x.sending = false;
          xhrTurn(x, 4);
          return;
        case "error":
          x.id = 0;
          xhrFail(x, stopped ? "abort" : "error"); // (the page's been stopped)
        }
      });
    }
  }));
  // xhrTotal is how much is to come, 0 when that's not known (a coded
  // body's length isn't its own).
  function xhrTotal(x) { return xhrHeader(x, "content-encoding") ? 0 : +(xhrHeader(x, "content-length") || 0) || 0; }
  Object.defineProperty(xp, Symbol.toStringTag, { value: "XMLHttpRequest", configurable: true });
  if (host.inWorker) delete xp.responseXML;
  def(g, "XMLHttpRequest", XMLHttpRequest);

  // ------------------------------------------------------------ Range --
  // The DOM's live ranges: their boundary points are the engine's
  // (dom.Range), moved as the tree changes; the algorithms here are the
  // DOM standard's.
  function Range() {
    if (!new.target) throw new TypeError("Failed to construct 'Range': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    host.rangeNew(this, document);
  }
  var rp = Range.prototype;
  function nodeLength(n) {
    var t = n.nodeType;
    return t === 10 ? 0 : t === 3 || t === 8 || t === 7 || t === 4 ? n.data.length : n.childNodes.length;
  }
  function isText(n) { return n.nodeType === 3 || n.nodeType === 4; }
  function isChars(n) { var t = n.nodeType; return t === 3 || t === 8 || t === 7 || t === 4; }
  function indexOf(n) { var i = 0; while ((n = n.previousSibling)) i++; return i; }
  function rootOf(n) { while (n.parentNode) n = n.parentNode; return n; }
  function isInclusiveAncestor(a, b) { while (b && b !== a) b = b.parentNode; return b === a; }
  // The position of (a, ao) against (b, bo): -1 before, 0 equal, 1 after
  // (the same root).
  function comparePoints(a, ao, b, bo) {
    if (a === b) return ao === bo ? 0 : ao < bo ? -1 : 1;
    var pos = a.compareDocumentPosition(b);
    if (pos & 2) return -comparePoints(b, bo, a, ao); // a follows b
    if (pos & 16) { // a is an ancestor of b
      var c = b; while (c.parentNode !== a) c = c.parentNode;
      if (indexOf(c) < ao) return 1;
    }
    return -1;
  }
  function bound(r, i) { return host.rangeBound(r, i); }
  // end: which was asked for, 1 its start, 2 its end (else both).
  function setBounds(r, sc, so, ec, eo, end) { host.rangeSet(r, sc, so, ec, eo, end | 0); }
  function domErr(name, msg) { return new DOMException(msg, name); }
  function needNode(n, what, i) {
    if (!host.isNode(n)) throw new TypeError("Failed to execute '" + what + "' on 'Range': parameter " + (i || 1) + " is not of type 'Node'.");
  }
  function checkPoint(n, o, what) {
    if (n.nodeType === 10) throw domErr("InvalidNodeTypeError", "Failed to execute '" + what + "' on 'Range': The node provided is of type 'DocumentType'.");
    if (o > nodeLength(n)) throw domErr("IndexSizeError", "Failed to execute '" + what + "' on 'Range': " + (n.nodeType === 1 || n.nodeType === 9 || n.nodeType === 11 ? "There is no child at offset " + o + "." : "The offset " + o + " is larger than the node's length (" + nodeLength(n) + ")."));
  }
  function getter(name, f) { Object.defineProperty(rp, name, { get: { ["get " + name]: f }["get " + name], enumerable: true, configurable: true }); }
  getter("startContainer", function () { return bound(this, 0); });
  getter("startOffset", function () { return bound(this, 1); });
  getter("endContainer", function () { return bound(this, 2); });
  getter("endOffset", function () { return bound(this, 3); });
  getter("collapsed", function () { return bound(this, 0) === bound(this, 2) && bound(this, 1) === bound(this, 3); });
  getter("commonAncestorContainer", function () {
    var a = bound(this, 0), e = bound(this, 2);
    while (!isInclusiveAncestor(a, e)) a = a.parentNode;
    return a;
  });
  function setBoundary(r, n, o, start, what) {
    checkPoint(n, o, what);
    var sc = bound(r, 0), so = bound(r, 1), ec = bound(r, 2), eo = bound(r, 3);
    var other = rootOf(n) !== rootOf(start ? ec : sc);
    if (start) {
      if (other || comparePoints(n, o, ec, eo) > 0) setBounds(r, n, o, n, o, 1);
      else setBounds(r, n, o, ec, eo, 1);
    } else {
      if (other || comparePoints(n, o, sc, so) < 0) setBounds(r, n, o, n, o, 2);
      else setBounds(r, sc, so, n, o, 2);
    }
  }
  function method(name, n, f) {
    var w = { [name]: function () {
      if (!host.isRange(this)) throw new TypeError("Illegal invocation");
      if (arguments.length < n) throw new TypeError("Failed to execute '" + name + "' on 'Range': " + n + " argument" + (n > 1 ? "s" : "") + " required, but only " + arguments.length + " present.");
      return f.apply(this, arguments);
    } }[name];
    Object.defineProperty(rp, name, { value: w, writable: true, enumerable: true, configurable: true });
  }
  function offsetArg(o) { return o >>> 0; }
  method("setStart", 2, function (n, o) { needNode(n, "setStart"); setBoundary(this, n, offsetArg(o), true, "setStart"); });
  method("setEnd", 2, function (n, o) { needNode(n, "setEnd"); setBoundary(this, n, offsetArg(o), false, "setEnd"); });
  function parentOf(n, what) {
    needNode(n, what);
    var p = n.parentNode;
    if (!p) throw domErr("InvalidNodeTypeError", "Failed to execute '" + what + "' on 'Range': the given Node has no parent.");
    return p;
  }
  method("setStartBefore", 1, function (n) { var p = parentOf(n, "setStartBefore"); setBoundary(this, p, indexOf(n), true, "setStartBefore"); });
  method("setStartAfter", 1, function (n) { var p = parentOf(n, "setStartAfter"); setBoundary(this, p, indexOf(n) + 1, true, "setStartAfter"); });
  method("setEndBefore", 1, function (n) { var p = parentOf(n, "setEndBefore"); setBoundary(this, p, indexOf(n), false, "setEndBefore"); });
  method("setEndAfter", 1, function (n) { var p = parentOf(n, "setEndAfter"); setBoundary(this, p, indexOf(n) + 1, false, "setEndAfter"); });
  method("collapse", 0, function (toStart) {
    if (toStart) setBounds(this, bound(this, 0), bound(this, 1), bound(this, 0), bound(this, 1));
    else setBounds(this, bound(this, 2), bound(this, 3), bound(this, 2), bound(this, 3));
  });
  method("selectNode", 1, function (n) {
    var p = parentOf(n, "selectNode"), i = indexOf(n);
    setBounds(this, p, i, p, i + 1);
  });
  method("selectNodeContents", 1, function (n) {
    needNode(n, "selectNodeContents");
    if (n.nodeType === 10) throw domErr("InvalidNodeTypeError", "Failed to execute 'selectNodeContents' on 'Range': The node provided is of type 'DocumentType'.");
    setBounds(this, n, 0, n, nodeLength(n));
  });
  method("compareBoundaryPoints", 2, function (how, src) {
    how = how & 0xffff;
    if (how > 3) throw domErr("NotSupportedError", "Failed to execute 'compareBoundaryPoints' on 'Range': The comparison method provided must be one of 'START_TO_START', 'START_TO_END', 'END_TO_END', or 'END_TO_START'.");
    if (!host.isRange(src)) throw new TypeError("Failed to execute 'compareBoundaryPoints' on 'Range': parameter 2 is not of type 'Range'.");
    if (rootOf(bound(this, 0)) !== rootOf(bound(src, 0))) throw domErr("WrongDocumentError", "Failed to execute 'compareBoundaryPoints' on 'Range': The source range is in a different document than this range.");
    // (this's point "how" names against the source's)
    var ta = how === 1 || how === 2 ? 2 : 0, sa = how >= 2 ? 2 : 0;
    return comparePoints(bound(this, ta), bound(this, ta + 1), bound(src, sa), bound(src, sa + 1));
  });
  method("comparePoint", 2, function (n, o) {
    needNode(n, "comparePoint"); o = offsetArg(o);
    if (rootOf(n) !== rootOf(bound(this, 0))) throw domErr("WrongDocumentError", "Failed to execute 'comparePoint' on 'Range': The node provided and the Range are not in the same tree.");
    checkPoint(n, o, "comparePoint");
    if (comparePoints(n, o, bound(this, 0), bound(this, 1)) < 0) return -1;
    return comparePoints(n, o, bound(this, 2), bound(this, 3)) > 0 ? 1 : 0;
  });
  method("isPointInRange", 2, function (n, o) {
    needNode(n, "isPointInRange"); o = offsetArg(o);
    if (rootOf(n) !== rootOf(bound(this, 0))) return false;
    checkPoint(n, o, "isPointInRange");
    return comparePoints(n, o, bound(this, 0), bound(this, 1)) >= 0 && comparePoints(n, o, bound(this, 2), bound(this, 3)) <= 0;
  });
  method("intersectsNode", 1, function (n) {
    needNode(n, "intersectsNode");
    if (rootOf(n) !== rootOf(bound(this, 0))) return false;
    var p = n.parentNode;
    if (!p) return true;
    var i = indexOf(n);
    return comparePoints(p, i, bound(this, 2), bound(this, 3)) < 0 && comparePoints(p, i + 1, bound(this, 0), bound(this, 1)) > 0;
  });
  method("cloneRange", 0, function () {
    var G = otherRealm(this);
    if (G && G.Range !== Range) return G.Range.prototype.cloneRange.call(this);
    var r = new Range();
    setBounds(r, bound(this, 0), bound(this, 1), bound(this, 2), bound(this, 3));
    return r;
  });
  method("detach", 0, function () {});
  // contained: n (in the range's tree) lies wholly between its points.
  function contained(r, n) {
    if (rootOf(n) !== rootOf(bound(r, 0))) return false;
    return comparePoints(n, 0, bound(r, 0), bound(r, 1)) > 0 && comparePoints(n, nodeLength(n), bound(r, 2), bound(r, 3)) < 0;
  }
  function partlyContained(r, n) {
    var a = isInclusiveAncestor(n, bound(r, 0)), b = isInclusiveAncestor(n, bound(r, 2));
    return a !== b;
  }
  function docOf(n) { return n.nodeType === 9 ? n : n.ownerDocument; }
  // extract and clone (the standard's): cut when cut.
  function contents(r, cut) {
    var sc = bound(r, 0), so = bound(r, 1), ec = bound(r, 2), eo = bound(r, 3);
    var frag = docOf(sc).createDocumentFragment();
    if (sc === ec && so === eo) return frag;
    if (sc === ec && isChars(sc)) {
      var c = sc.cloneNode(false);
      c.data = sc.substringData(so, eo - so);
      frag.appendChild(c);
      if (cut) sc.replaceData(so, eo - so, "");
      return frag;
    }
    var common = sc;
    while (!isInclusiveAncestor(common, ec)) common = common.parentNode;
    var first = null, last = null, kids = [];
    if (!isInclusiveAncestor(sc, ec)) for (var k = common.firstChild; k; k = k.nextSibling) if (partlyContained(r, k)) { first = k; break; }
    if (!isInclusiveAncestor(ec, sc)) for (k = common.lastChild; k; k = k.previousSibling) if (partlyContained(r, k)) { last = k; break; }
    for (k = common.firstChild; k; k = k.nextSibling) if (contained(r, k)) kids.push(k);
    for (var i = 0; i < kids.length; i++) if (kids[i].nodeType === 10) throw domErr("HierarchyRequestError", "Failed to execute '" + (cut ? "extractContents" : "cloneContents") + "' on 'Range': The Range contains a doctype node.");
    var newNode, newOffset;
    if (cut) {
      if (isInclusiveAncestor(sc, ec)) { newNode = sc; newOffset = so; }
      else {
        var ref = sc;
        while (!isInclusiveAncestor(ref.parentNode, ec)) ref = ref.parentNode;
        newNode = ref.parentNode; newOffset = 1 + indexOf(ref);
      }
    }
    if (first && isChars(first)) {
      c = sc.cloneNode(false);
      c.data = sc.substringData(so, nodeLength(sc) - so);
      frag.appendChild(c);
      if (cut) sc.replaceData(so, nodeLength(sc) - so, "");
    } else if (first) {
      c = first.cloneNode(false);
      frag.appendChild(c);
      var sub = new Range();
      setBounds(sub, sc, so, first, nodeLength(first));
      c.appendChild(contents(sub, cut));
    }
    for (i = 0; i < kids.length; i++) frag.appendChild(cut ? kids[i] : kids[i].cloneNode(true));
    if (last && isChars(last)) {
      c = ec.cloneNode(false);
      c.data = ec.substringData(0, eo);
      frag.appendChild(c);
      if (cut) ec.replaceData(0, eo, "");
    } else if (last) {
      c = last.cloneNode(false);
      frag.appendChild(c);
      sub = new Range();
      setBounds(sub, last, 0, ec, eo);
      c.appendChild(contents(sub, cut));
    }
    if (cut) setBounds(r, newNode, newOffset, newNode, newOffset);
    return frag;
  }
  method("cloneContents", 0, function () { return contents(this, false); });
  method("extractContents", 0, function () { return contents(this, true); });
  method("deleteContents", 0, function () {
    var sc = bound(this, 0), so = bound(this, 1), ec = bound(this, 2), eo = bound(this, 3);
    if (sc === ec && so === eo) return;
    if (sc === ec && isChars(sc)) { sc.replaceData(so, eo - so, ""); return; }
    var r = this, remove = [];
    (function walk(n) {
      for (var k = n.firstChild; k; k = k.nextSibling) {
        if (contained(r, k)) remove.push(k);
        else if (isInclusiveAncestor(k, sc) || isInclusiveAncestor(k, ec)) walk(k);
      }
    })(rootOf(sc));
    var newNode, newOffset;
    if (isInclusiveAncestor(sc, ec)) { newNode = sc; newOffset = so; }
    else {
      var ref = sc;
      while (!isInclusiveAncestor(ref.parentNode, ec)) ref = ref.parentNode;
      newNode = ref.parentNode; newOffset = indexOf(ref) + 1;
    }
    if (isChars(sc)) sc.replaceData(so, nodeLength(sc) - so, "");
    for (var i = 0; i < remove.length; i++) if (remove[i].parentNode) remove[i].parentNode.removeChild(remove[i]);
    if (isChars(ec)) ec.replaceData(0, eo, "");
    setBounds(this, newNode, newOffset, newNode, newOffset);
  });
  function insertInto(r, n, what) {
    var sc = bound(r, 0), so = bound(r, 1);
    var t = sc.nodeType === 4 ? 3 : sc.nodeType; // (a CDATA section is Text)
    if (t === 7 || t === 8 || t === 3 && !sc.parentNode || sc === n) throw domErr("HierarchyRequestError", "Failed to execute '" + what + "' on 'Range': The range's start is in a node that can't have children inserted there.");
    var ref = t === 3 ? sc : sc.childNodes[so] || null;
    var parent = ref ? ref.parentNode : sc;
    host.preInsert(parent, n, ref, what);
    if (t === 3) ref = sc.splitText(so);
    if (n === ref) ref = ref.nextSibling;
    if (n.parentNode) n.parentNode.removeChild(n);
    var newOffset = ref ? indexOf(ref) : nodeLength(parent);
    newOffset += n.nodeType === 11 ? nodeLength(n) : 1;
    parent.insertBefore(n, ref);
    if (bound(r, 0) === bound(r, 2) && bound(r, 1) === bound(r, 3)) setBounds(r, bound(r, 0), bound(r, 1), parent, newOffset);
  }
  method("insertNode", 1, function (n) { needNode(n, "insertNode"); insertInto(this, n, "insertNode"); });
  method("surroundContents", 1, function (n) {
    needNode(n, "surroundContents");
    var sc = bound(this, 0), ec = bound(this, 2), common = this.commonAncestorContainer, r = this, bad = false;
    (function walk(x) {
      for (var k = x.firstChild; k && !bad; k = k.nextSibling) {
        if (!isText(k) && partlyContained(r, k)) bad = true;
        else if (isInclusiveAncestor(k, sc) || isInclusiveAncestor(k, ec)) walk(k);
      }
    })(common);
    if (bad) throw domErr("InvalidStateError", "Failed to execute 'surroundContents' on 'Range': The Range has partially selected a non-Text node.");
    var t = n.nodeType;
    if (t === 9 || t === 10 || t === 11) throw domErr("InvalidNodeTypeError", "Failed to execute 'surroundContents' on 'Range': The node provided is of a type that may not be used to surround a Range.");
    var frag = contents(this, true);
    while (n.firstChild) n.removeChild(n.firstChild);
    insertInto(this, n, "surroundContents");
    n.appendChild(frag);
    var p = n.parentNode, i = indexOf(n);
    setBounds(this, p, i, p, i + 1);
  });
  method("createContextualFragment", 1, function (html) {
    html = host.trustedText("TrustedHTML", html, "Range createContextualFragment", "execute 'createContextualFragment' on 'Range'", bound(this, 0));
    var sc = bound(this, 0), el = sc.nodeType === 1 ? sc : sc.parentElement;
    var doc = docOf(sc);
    if (!el || el.localName === "html" && el.namespaceURI === "http://www.w3.org/1999/xhtml") el = doc.createElementNS("http://www.w3.org/1999/xhtml", "body");
    return host.contextFragment(el, html);
  });
  method("toString", 0, function () {
    var sc = bound(this, 0), so = bound(this, 1), ec = bound(this, 2), eo = bound(this, 3);
    if (sc === ec && isText(sc)) return sc.data.slice(so, eo);
    var s = "", r = this;
    if (isText(sc)) s += sc.data.slice(so);
    (function walk(n) {
      for (var k = n.firstChild; k; k = k.nextSibling) {
        if (isText(k)) { if (contained(r, k)) s += k.data; }
        else if (contained(r, k) || isInclusiveAncestor(k, sc) || isInclusiveAncestor(k, ec)) walk(k);
      }
    })(this.commonAncestorContainer);
    if (isText(ec)) s += ec.data.slice(0, eo);
    return s;
  });
  method("getClientRects", 0, function () { return host.rangeRects(this); });
  method("getBoundingClientRect", 0, function () {
    var rs = Array.prototype.slice.call(host.rangeRects(this));
    if (!rs.length) return new DOMRect(0, 0, 0, 0);
    // (those with no size count only if none has any)
    var sized = rs.filter(function (x) { return x.width || x.height; });
    if (sized.length) rs = sized; else rs.length = 1;
    var l = Infinity, t = Infinity, rr = -Infinity, b = -Infinity;
    rs.forEach(function (x) { l = Math.min(l, x.left); t = Math.min(t, x.top); rr = Math.max(rr, x.right); b = Math.max(b, x.bottom); });
    return new DOMRect(l, t, rr - l, b - t);
  });
  Object.defineProperty(rp, Symbol.toStringTag, { value: "Range", configurable: true });
  ["START_TO_START", "START_TO_END", "END_TO_END", "END_TO_START"].forEach(function (k, i) {
    Object.defineProperty(Range, k, { value: i, enumerable: true });
    Object.defineProperty(rp, k, { value: i, enumerable: true });
  });
  def(g, "Range", Range);
  // A range at the start of this document, in its realm.
  var createRange = function createRange() {
    var G = otherRealm(this);
    if (G && G.Range !== Range) return G.Document.prototype.createRange.call(this);
    var r = Object.create(rp);
    host.rangeNew(r, this && this.nodeType === 9 ? this : document);
    return r;
  };
  if (g.Document && g.Document.prototype) def(g.Document.prototype, "createRange", createRange);
  // The caret's place at a point of the view.
  (function () {
    if (!host.caretAt || !g.Document) return;
    var made = {}, places = new WeakMap();
    function CaretPosition(token, node, offset) {
      if (token !== made) throw new TypeError("Illegal constructor");
      places.set(this, { node: node, offset: offset });
    }
    function placeOf(o) { var p = places.get(o); if (!p) throw new TypeError("Illegal invocation"); return p; }
    Object.defineProperties(CaretPosition.prototype, {
      offsetNode: { get: Object.getOwnPropertyDescriptor({ get offsetNode() { return placeOf(this).node; } }, "offsetNode").get, enumerable: true, configurable: true },
      offset: { get: Object.getOwnPropertyDescriptor({ get offset() { return placeOf(this).offset; } }, "offset").get, enumerable: true, configurable: true },
      getClientRect: { value: { getClientRect() {
        var p = placeOf(this), r = rangeAt(p.node, p.offset);
        return r.getClientRects()[0] || (p.node.nodeType === 1 ? p.node.getBoundingClientRect() : null);
      } }.getClientRect, writable: true, enumerable: true, configurable: true },
    });
    Object.defineProperty(CaretPosition.prototype, Symbol.toStringTag, { value: "CaretPosition", configurable: true });
    Object.defineProperty(CaretPosition, "length", { value: 0, configurable: true });
    def(g, "CaretPosition", CaretPosition);
    function rangeAt(node, offset) {
      var r = document.createRange();
      r.setStart(node, offset);
      return r;
    }
    // place is the point's, said from outside the shadow trees that aren't
    // among roots.
    function place(name, args, roots) {
      if (args.length < 2) throw new TypeError("Failed to execute '" + name + "' on 'Document': 2 arguments required, but only " + args.length + " present.");
      var xy = [0, 1].map(function (i) {
        var v = Number(args[i]);
        if (!isFinite(v)) throw new TypeError("Failed to execute '" + name + "' on 'Document': The provided double value is non-finite.");
        return v;
      });
      var at = host.caretAt(this, xy[0], xy[1]);
      if (!at) return null;
      for (;;) {
        var root = at[0].getRootNode();
        if (!(g.ShadowRoot && root instanceof g.ShadowRoot) || roots.indexOf(root) >= 0) return at;
        var h = root.host;
        at = [h.parentNode, Array.prototype.indexOf.call(h.parentNode.childNodes, h)];
      }
    }
    def(g.Document.prototype, "caretPositionFromPoint", { caretPositionFromPoint(x, y) {
      var o = arguments[2], said = "Failed to execute 'caretPositionFromPoint' on 'Document': ";
      if (o !== undefined && o !== null && typeof o !== "object" && typeof o !== "function")
        throw new TypeError(said + "The provided value is not of type 'CaretPositionFromPointOptions'.");
      var roots = o && o.shadowRoots !== undefined ? Array.from(o.shadowRoots) : [];
      roots.forEach(function (s) {
        if (!(s instanceof g.ShadowRoot)) throw new TypeError(said + "Failed to read the 'shadowRoots' property from 'CaretPositionFromPointOptions': Failed to convert value to 'ShadowRoot'.");
      });
      var at = place.call(this, "caretPositionFromPoint", arguments, roots);
      return at && new CaretPosition(made, at[0], at[1]);
    } }.caretPositionFromPoint);
    def(g.Document.prototype, "caretRangeFromPoint", { caretRangeFromPoint() {
      var at = place.call(this, "caretRangeFromPoint", arguments.length ? arguments : [0, 0], []);
      return at && rangeAt(at[0], at[1]);
    } }.caretRangeFromPoint);
  })();

  // -------------------------------------- messages: postMessage, channels --
  // Ports are the engine's (web/zscriptports.go): a port can go to
  // another window in a message's transfer list, and is a new object
  // there (this one is then dead). A port's messages come as tasks; it
  // delivers once started (onmessage starts it, as in browsers).
  var $$pid = host.priv("pid"), $$dead = host.priv("dead"), $$make = {};
  function dataCloneError(m) { return new DOMException(m, "DataCloneError"); }
  function isPort(x) { return x !== null && typeof x === "object" && x[$$pid] !== undefined; }
  // Streams in a transfer list (the Streams standard's transfer steps):
  // each goes as a port of a new channel, piped across it, and is a
  // stream again where it arrives (streamIn), its chunks coming as
  // messages: {type: "chunk" | "pull" | "close" | "error", value}.
  function isStream(x) { return x instanceof ReadableStream || x instanceof WritableStream || x instanceof TransformStream; }
  function streamLocked(x) {
    return x instanceof TransformStream ? x.readable.locked || x.writable.locked : x.locked;
  }
  function crossPost(port, type, value) { port.postMessage({ type: type, value: value }); }
  // (an error posting is sent as the error, and given back)
  function crossPostOrError(port, type, value) {
    try { crossPost(port, type, value); return null; } catch (e) {
      try { crossPost(port, "error", e); } catch (e2) {}
      return { e: e };
    }
  }
  function crossBroken(port, onError) {
    port.addEventListener("messageerror", function () {
      var err = new DOMException("The message couldn't be deserialized.", "DataCloneError");
      try { crossPost(port, "error", err); } catch (e) {}
      onError(err);
      port.close();
    });
  }
  function crossReadable(port) {
    var ctrl;
    var rs = new ReadableStream({
      start: function (c) { ctrl = c; },
      pull: function () { crossPost(port, "pull", undefined); },
      cancel: function (reason) {
        var r = crossPostOrError(port, "error", reason);
        port.close();
        if (r) return Promise.reject(r.e);
      }
    }, { highWaterMark: 0, size: function () { return 1; } });
    port.addEventListener("message", function (ev) {
      var d = ev.data;
      if (!d || typeof d !== "object") return;
      try {
        if (d.type === "chunk") ctrl.enqueue(d.value);
        else if (d.type === "close") { ctrl.close(); port.close(); }
        else if (d.type === "error") { ctrl.error(d.value); port.close(); }
      } catch (e) {}
    });
    crossBroken(port, function (err) { try { ctrl.error(err); } catch (e) {} });
    port.start();
    return rs;
  }
  function crossWritable(port) {
    var ctrl, bp, release = null;
    function waitForPull() { bp = new Promise(function (r) { release = r; }); }
    function pulled() { if (release) { var r = release; release = null; bp = undefined; r(); } else bp = undefined; }
    waitForPull();
    var ws = new WritableStream({
      start: function (c) { ctrl = c; },
      write: function (chunk) {
        if (bp === undefined) bp = Promise.resolve();
        return bp.then(function () {
          waitForPull();
          var r = crossPostOrError(port, "chunk", chunk);
          if (r) { port.close(); throw r.e; }
        });
      },
      close: function () { crossPost(port, "close", undefined); port.close(); },
      abort: function (reason) {
        var r = crossPostOrError(port, "error", reason);
        port.close();
        if (r) return Promise.reject(r.e);
      }
    }, { highWaterMark: 1, size: function () { return 1; } });
    port.addEventListener("message", function (ev) {
      var d = ev.data;
      if (!d || typeof d !== "object") return;
      if (d.type === "pull") pulled();
      else if (d.type === "error") { ctrl.error(d.value); pulled(); }
    });
    crossBroken(port, function (err) { ctrl.error(err); });
    port.start();
    return ws;
  }
  // streamOut: the stream's kind and the port it goes as (two for a
  // TransformStream), the stream piped to (or from) the port kept here.
  function streamOut(x) {
    if (x instanceof TransformStream) {
      var a = streamOut(x.readable), b = streamOut(x.writable);
      return ["t", a[1], b[1]];
    }
    var ch = new MessageChannel();
    if (x instanceof ReadableStream) x.pipeTo(crossWritable(ch.port1)).catch(function () {});
    else crossReadable(ch.port1).pipeTo(x).catch(function () {});
    return [x instanceof ReadableStream ? "r" : "w", ch.port2];
  }
  host.streamHooks(function streamIn(kind, p1, p2) {
    if (kind === "r") return crossReadable(p1);
    if (kind === "w") return crossWritable(p1);
    return SX.transformFrom(crossReadable(p1), crossWritable(p2));
  });
  // messageEvent is a message's event: undefined, if that's what came
  // (a dictionary's undefined is its default, null).
  // (failed: it couldn't be read here)
  function messageEvent(init, failed) {
    if (failed) { init.data = null; init.ports = []; }
    var ev = new MessageEvent(failed ? "messageerror" : "message", init);
    if (init.data === undefined) host.eventSaid(ev, "data", undefined);
    return ev;
  }
  // transferList is a transfer list (t; self is the port it's posted at),
  // its objects known for what they are. How each goes (ids) is found once
  // the message's data has been read, whose getters may have done
  // anything: a port as its number, a stream as [kind, ports' numbers], a
  // canvas as ["c", link, width, height], a buffer or what a kit has go
  // as something else.
  function transferList(t, self, of) {
    var out = { objs: [], kinds: [], streamPorts: [], ids: function (x) { return x === undefined ? transferIDs(out) : isStream(x) && streamLocked(x) ? "A " + out.kinds[out.objs.indexOf(x)] : undefined; } };
    if (t === undefined) return out;
    of = of ? "Failed to read the 'transfer' property from '" + of + "': " : "";
    if (typeof t !== "object" && typeof t !== "function") throw new TypeError(of + "The provided value cannot be converted to a sequence.");
    if (typeof t[Symbol.iterator] !== "function") throw new TypeError(of + "The object must have a callable @@iterator property.");
    for (var x of t) {
      if (x === null || typeof x !== "object" && typeof x !== "function") throw new TypeError(of + "Failed to convert value to 'object'.");
      out.objs.push(x);
    }
    var seen = new Set();
    out.objs.forEach(function (x, i) {
      var k = isPort(x) ? "Message port" : host.bufferState(x) ? "ArrayBuffer" : host.bitmapState(x) ? "ImageBitmap" :
        isStream(x) ? (x instanceof TransformStream ? "TransformStream" : x instanceof WritableStream ? "WritableStream" : "ReadableStream") :
        host.transferExtra ? host.transferExtra(x) : "";
      if (!k) throw dataCloneError("Value at index " + i + " does not have a transferable type.");
      if (seen.has(x)) throw dataCloneError(k + " at index " + i + " is a duplicate of an earlier " + (k === "Message port" ? "port" : k) + ".");
      if (x === self) throw dataCloneError("Port at index " + i + " contains the source port.");
      seen.add(x);
      out.kinds.push(k);
    });
    return out;
  }
  function transferIDs(tl) {
    tl.objs.forEach(function (x, i) {
      var k = tl.kinds[i], gone = false;
      if (k === "Message port") {
        if (x[$$dead]) throw dataCloneError("Port at index " + i + " is already neutered.");
      } else if (k === "ArrayBuffer") {
        var s = host.bufferState(x);
        gone = s === 2;
        if (s === 3) throw dataCloneError("ArrayBuffer is not detachable and could not be cloned.");
      } else if (k === "ImageBitmap") gone = host.bitmapState(x) === 2;
      else if (isStream(x)) {
        if (streamLocked(x)) throw new TypeError("Cannot transfer a locked stream");
      } else gone = host.transferExtraGone(x);
      if (gone) throw dataCloneError(k + " at index " + i + " is already detached.");
    });
    return tl.objs.map(function (x, i) {
      var k = tl.kinds[i];
      if (k === "Message port") return x[$$pid];
      if (k === "ArrayBuffer") return 0;
      if (k === "ImageBitmap") return ["k"];
      if (!isStream(x)) return host.transferExtraID(x);
      // (one sent before may have locked this: a transform stream's side)
      if (streamLocked(x)) throw dataCloneError("A stream in the transfer list is locked.");
      var r = streamOut(x);
      tl.streamPorts.push(r[1]);
      if (r[2]) tl.streamPorts.push(r[2]);
      return [r[0], r[1][$$pid], r[2] ? r[2][$$pid] : 0];
    });
  }
  // After a message went: what it transferred is gone from here.
  function transferred(tl) {
    tl.streamPorts.forEach(function (p) { p[$$dead] = true; p[$$queue] = []; });
    tl.objs.forEach(function (x, i) {
      var k = tl.kinds[i];
      if (k === "Message port") { x[$$dead] = true; x[$$queue] = []; }
      else if (k === "ArrayBuffer") host.bufferDetach(x); // (one that wasn't in the data)
      else if (k === "ImageBitmap") host.bitmapClose(x);
      else if (!isStream(x)) host.transferExtraDone(x);
    });
  }
  // postMessage's arguments: (data, transfer) or (data, {transfer}).
  function transferArg(a) {
    if (a === null) return undefined;
    if (a && typeof a === "object" && typeof a[Symbol.iterator] !== "function") return a.transfer;
    return a;
  }
  // (what an error in it says it's of)
  function transferOf(a) { return a && typeof a === "object" && typeof a[Symbol.iterator] !== "function" ? "StructuredSerializeOptions" : ""; }
  class MessagePort extends EventTarget {
    constructor(token) {
      if (token !== $$make) throw new TypeError("Illegal constructor");
      super();
      this[$$pid] = 0; this[$$queue] = []; this[$$started] = false; this[$$closed] = false; this[$$dead] = false;
    }
    postMessage(data, t) {
      var tl = transferList(transferArg(t), this, transferOf(t));
      if (this[$$dead]) return;
      host.portPost(this[$$pid], data, tl.objs, tl.ids);
      transferred(tl);
    }
    start() { if (this[$$dead]) return; this[$$started] = true; this[$$flush](); }
    close() {
      if (this[$$closed] || this[$$dead]) return;
      this[$$closed] = true;
      host.portClose(this[$$pid]);
    }
    // Each message is a task of its own (a scheduler posting itself a
    // message to yield gives the page its frame in between), queued in
    // turn: one task waits at a time.
    [$$flush]() {
      if (!this[$$started] || this[$$scheduled] || !this[$$queue].length) return;
      var self = this;
      this[$$scheduled] = true;
      host.task(function () {
        self[$$scheduled] = false;
        var m = self[$$queue].shift();
        if (m && !self[$$closed] && !self[$$dead]) self.dispatchEvent(messageEvent({ data: m[0], ports: Object.freeze(m[1] || []) }, m[2]));
        self[$$flush]();
      });
    }
  }
  host.handlerProps(MessagePort.prototype, "message messageerror");
  (function (P, start) { // (a handler for messages starts it)
    var d = Object.getOwnPropertyDescriptor(P, "onmessage"), set = d.set;
    d.set = { set onmessage(f) { set.call(this, f); start.call(this); } };
    d.set = Object.getOwnPropertyDescriptor(d.set, "onmessage").set;
    Object.defineProperty(P, "onmessage", d);
  })(MessagePort.prototype, MessagePort.prototype.start);
  def(g, "MessagePort", MessagePort);
  host.portHooks(
    function (port, data, ports, failed) { port[$$queue].push([data, ports, failed]); port[$$flush](); },
    function (id, waiting) {
      var p = new MessagePort($$make);
      p[$$pid] = id;
      if (Array.isArray(waiting)) p[$$queue] = waiting;
      return p;
    },
    function (port) { var q = port[$$queue]; port[$$queue] = []; return q; });
  function MessageChannel() {
    if (!new.target) throw new TypeError("Failed to construct 'MessageChannel': Please use the 'new' operator.");
    var a = new MessagePort($$make), b = new MessagePort($$make), ids = host.portPair(a, b);
    a[$$pid] = ids[0]; b[$$pid] = ids[1];
    channelPorts.set(this, [a, b]);
  }
  var channelPorts = new WeakMap();
  function portOf(c, i) { var p = channelPorts.get(c); if (!p) throw new TypeError("Illegal invocation"); return p[i]; }
  Object.defineProperty(MessageChannel.prototype, "port1", Object.assign(Object.getOwnPropertyDescriptor({ get port1() { return portOf(this, 0); } }, "port1")));
  Object.defineProperty(MessageChannel.prototype, "port2", Object.assign(Object.getOwnPropertyDescriptor({ get port2() { return portOf(this, 1); } }, "port2")));
  def(g, "MessageChannel", MessageChannel);
  // What a worker's global scope's postMessage needs (zscript_worker.js).
  host.messaging = { isPort: isPort, messageEvent: messageEvent, transferList: transferList, transferArg: transferArg, transferOf: transferOf, transferred: transferred };
  // structuredClone(value, {transfer}): with a transfer list, as a
  // message to here (ports and streams moved, buffers detached).
  var cloneCopy = g.structuredClone;
  if (typeof cloneCopy === "function") def(g, "structuredClone", function structuredClone(value) {
    if (arguments.length < 1) return cloneCopy();
    var opts = arguments[1];
    if (opts !== undefined && opts !== null && typeof opts !== "object" && typeof opts !== "function")
      throw new TypeError("Failed to execute 'structuredClone' on '" + scopeName() + "': The provided value is not of type 'StructuredSerializeOptions'.");
    var t = opts === undefined || opts === null ? undefined : opts.transfer;
    if (t === undefined) return cloneCopy(value);
    var tl = transferList(t, null, "StructuredSerializeOptions");
    if (!tl.objs.length) return cloneCopy(value);
    var out = host.cloneTransfer(value, tl.objs, tl.ids);
    transferred(tl);
    return out;
  });

  // ----------------------------------------------------------- Worker --
  // A dedicated worker (web/zscriptworker.go): its own runtime, on its
  // own thread; messages to it and from it are cloned across.
  var $$wid = host.priv("wid");
  // credentialsOf is a worker's option.
  function credentialsOf(opts, of) {
    var c = opts && typeof opts === "object" && opts.credentials !== undefined ? String(opts.credentials) : "same-origin";
    if (c !== "omit" && c !== "same-origin" && c !== "include") throw new TypeError("Failed to construct '" + of + "': Failed to read the 'credentials' property from 'WorkerOptions': The provided value '" + c + "' is not a valid enum value of type RequestCredentials.");
    return c;
  }
  class Worker extends EventTarget {
    constructor(url, opts) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'Worker': 1 argument required, but only 0 present.");
      if (opts !== undefined && opts !== null && typeof opts !== "object") throw new TypeError("Failed to construct 'Worker': The provided value is not of type 'WorkerOptions'.");
      url = host.trustedText("TrustedScriptURL", url, "Worker constructor", "construct 'Worker'");
      var creds = credentialsOf(opts, "Worker");
      var type = opts && opts.type !== undefined ? String(opts.type) : "classic";
      if (type !== "classic" && type !== "module") throw new TypeError("Failed to construct 'Worker': The provided value '" + type + "' is not a valid enum value of type WorkerType.");
      this[$$wid] = host.workerNew(this, url, type, opts && opts.name !== undefined ? String(opts.name) : "", creds);
    }
    postMessage(data, t) {
      var tl = transferList(transferArg(t), null, transferOf(t));
      host.workerPostTo(this[$$wid], data, tl.objs, tl.ids);
      transferred(tl);
    }
    terminate() { host.workerTerminate(this[$$wid]); }
  }
  host.handlerProps(Worker.prototype, "message messageerror error");
  def(g, "Worker", Worker);

  // A shared worker (web/zsharedworker.go): one for its origin, script
  // and name, whoever asks; this is a port to it.
  var $$swport = host.priv("swport");
  class SharedWorker extends EventTarget {
    constructor(url, opts) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'SharedWorker': 1 argument required, but only 0 present.");
      url = host.trustedText("TrustedScriptURL", url, "SharedWorker constructor", "construct 'SharedWorker'");
      var name = "", type = "classic", creds = credentialsOf(opts, "SharedWorker");
      if (opts !== undefined && opts !== null && typeof opts === "object") {
        if (opts.name !== undefined) name = String(opts.name);
        if (opts.type !== undefined) type = String(opts.type);
        if (type !== "classic" && type !== "module") throw new TypeError("Failed to construct 'SharedWorker': The provided value '" + type + "' is not a valid enum value of type WorkerType.");
      } else if (opts !== undefined && opts !== null) {
        name = String(opts);
      }
      var ch = new MessageChannel();
      this[$$swport] = ch.port1;
      var tl = transferList([ch.port2], null);
      host.sharedWorkerNew(this, url, type, name, tl.objs, tl.ids, creds + (opts && opts.extendedLifetime ? " extended" : ""));
      transferred(tl);
    }
    get port() { return this[$$swport]; }
  }
  host.handlerProps(SharedWorker.prototype, "error");
  if (typeof g.document !== "undefined") def(g, "SharedWorker", SharedWorker);

  // -------------------------------------------------------- WebSocket --
  // A WebSocket (web/zscriptsocket.go): the connection's the host's; what
  // happens on it comes back as tasks.
  var $$ws = host.priv("ws");
  function utf8Length(s) { return new TextEncoder().encode(s).length; }
  class WebSocket extends EventTarget {
    constructor(url, protocols) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'WebSocket': 1 argument required, but only 0 present.");
      var ps = protocols === undefined ? [] : typeof protocols === "string" ? [protocols] :
        typeof protocols === "object" && protocols !== null && typeof protocols[Symbol.iterator] === "function" ? Array.from(protocols, String) : [String(protocols)];
      var st = { url: "", origin: "", readyState: 0, buffered: 0, protocol: "", extensions: "", binaryType: "blob", id: 0 };
      this[$$ws] = st;
      var self = this;
      var r = host.wsOpen(String(url), ps, function (kind, a, b, c) {
        switch (kind) {
          case "open":
            if (st.readyState !== 0) return;
            st.readyState = 1; st.protocol = a; st.extensions = b;
            self.dispatchEvent(new Event("open"));
            return;
          case "message":
            if (st.readyState !== 1) return; // closing: what comes is dropped
            var data = a;
            if (typeof a !== "string" && st.binaryType === "blob") data = new g.Blob([a]);
            self.dispatchEvent(new MessageEvent("message", { data: data, origin: st.origin }));
            return;
          case "sent":
            st.buffered = Math.max(0, st.buffered - a);
            return;
          case "error":
            st.readyState = 3;
            self.dispatchEvent(new Event("error"));
            return;
          case "close":
            st.readyState = 3;
            self.dispatchEvent(new CloseEvent("close", { wasClean: !!c, code: a, reason: b }));
            return;
        }
      });
      if (r[0] !== "ok") throw new DOMException(r[1], r[0]);
      st.url = r[1]; st.origin = r[2]; st.id = r[3];
    }
    get url() { return this[$$ws].url; }
    get readyState() { return this[$$ws].readyState; }
    get bufferedAmount() { return this[$$ws].buffered; }
    get protocol() { return this[$$ws].protocol; }
    get extensions() { return this[$$ws].extensions; }
    get binaryType() { return this[$$ws].binaryType; }
    set binaryType(v) {
      v = String(v);
      if (v === "blob" || v === "arraybuffer") this[$$ws].binaryType = v; // others ignored, as in Chrome
    }
    send(data) {
      var st = this[$$ws];
      if (arguments.length < 1) throw new TypeError("Failed to execute 'send' on 'WebSocket': 1 argument required, but only 0 present.");
      if (st.readyState === 0) throw new DOMException("Failed to execute 'send' on 'WebSocket': Still in CONNECTING state.", "InvalidStateError");
      var payload, n;
      if (isArrayBuffer(data)) { payload = data.slice(0); n = data.byteLength; }
      else if (ArrayBuffer.isView(data)) { payload = data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength); n = data.byteLength; }
      else if (data instanceof g.Blob) { payload = blobBuffer(data); n = payload.byteLength; }
      else { payload = String(data); n = utf8Length(payload); }
      st.buffered += n; // counted even once closing (and never sent then)
      if (st.readyState !== 1) return;
      host.wsSend(st.id, payload);
    }
    close(code, reason) {
      var st = this[$$ws];
      if (code !== undefined) {
        code = Number(code);
        code = isNaN(code) ? 0 : Math.max(0, Math.min(65535, Math.round(code)));
        if (code !== 1000 && (code < 3000 || code > 4999)) throw new DOMException("Failed to execute 'close' on 'WebSocket': The close code must be either 1000, or between 3000 and 4999. " + code + " is neither.", "InvalidAccessError");
      }
      reason = reason === undefined ? "" : String(reason);
      if (utf8Length(reason) > 123) throw new DOMException("Failed to execute 'close' on 'WebSocket': The message must not be greater than 123 bytes.", "SyntaxError");
      if (st.readyState >= 2) return;
      st.readyState = 2;
      host.wsClose(st.id, code === undefined ? (reason ? 1000 : 0) : code, reason);
    }
  }
  ["CONNECTING", "OPEN", "CLOSING", "CLOSED"].forEach(function (k, i) {
    Object.defineProperty(WebSocket, k, { value: i, enumerable: true });
    Object.defineProperty(WebSocket.prototype, k, { value: i, enumerable: true });
  });
  host.handlerProps(WebSocket.prototype, "open message error close");
  def(g, "WebSocket", WebSocket);

  // WebSocketError is the DOMException a WebSocketStream's streams end with,
  // or are ended with, to say the close's code and reason.
  // closeInfo is a WebSocketCloseInfo, checked: [code (null: none), reason].
  function closeInfo(fail, init) {
    if (init === undefined || init === null) return [null, ""];
    if (typeof init !== "object" && typeof init !== "function") throw new TypeError(fail + "The provided value is not of type 'WebSocketCloseInfo'.");
    var code = init.closeCode, reason = init.reason;
    if (code === undefined) code = null;
    else { code = Number(code); code = isNaN(code) ? 0 : Math.max(0, Math.min(65535, Math.round(code))); }
    reason = reason === undefined ? "" : String(reason);
    if (utf8Length(reason) > 123) throw exception(fail + "The close reason must not be greater than 123 UTF-8 bytes.", "SyntaxError");
    if (code === null && reason !== "") code = 1000;
    if (code !== null && code !== 1000 && (code < 3000 || code > 4999)) throw exception(fail + "The close code must be either 1000, or between 3000 and 4999. " + code + " is neither.", "InvalidAccessError");
    return [code, reason];
  }
  function WebSocketError(message, init) {
    var fail = "Failed to construct 'WebSocketError': ";
    if (!new.target) throw new TypeError(fail + "Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    message = message === undefined ? "" : String(message);
    var i = closeInfo(fail, init);
    excInit(this, message, "WebSocketError");
    var x = excs.get(this);
    x.closeCode = i[0];
    x.reason = i[1];
  }
  Object.setPrototypeOf(WebSocketError, DOMException);
  WebSocketError.prototype = Object.create(DOMException.prototype);
  ["closeCode", "reason"].forEach(function (k) {
    var get = { get [k]() { var x = excs.get(this); if (!x || !("closeCode" in x)) throw new TypeError("Illegal invocation"); return x[k]; } };
    Object.defineProperty(WebSocketError.prototype, k, { get: Object.getOwnPropertyDescriptor(get, k).get, enumerable: true, configurable: true });
  });
  Object.defineProperty(WebSocketError.prototype, "constructor", { value: WebSocketError, writable: true, configurable: true });
  Object.defineProperty(WebSocketError.prototype, Symbol.toStringTag, { value: "WebSocketError", configurable: true });
  def(g, "WebSocketError", WebSocketError);
  function socketError(message, code, reason) {
    var o = exception(message, "WebSocketError"), x = excs.get(o);
    Object.setPrototypeOf(o, WebSocketError.prototype);
    x.closeCode = code;
    x.reason = reason;
    return o;
  }

  // A WebSocketStream is a WebSocket read and written as streams: a message
  // is read from the connection when it's wanted, and a write is done when
  // it's sent.
  var $$wss = host.priv("wss");
  class WebSocketStream {
    constructor(url, options) {
      var fail = "Failed to construct 'WebSocketStream': ";
      if (arguments.length < 1) throw new TypeError(fail + "1 argument required, but only 0 present.");
      url = String(url);
      var ps = [], sig;
      if (options !== undefined && options !== null) {
        if (typeof options !== "object" && typeof options !== "function") throw new TypeError(fail + "The provided value is not of type 'WebSocketStreamOptions'.");
        var list = options.protocols;
        if (list !== undefined) {
          if (list === null || typeof list !== "object" && typeof list !== "function" || typeof list[Symbol.iterator] !== "function") throw new TypeError(fail + "Failed to read the 'protocols' property from 'WebSocketStreamOptions': The provided value cannot be converted to a sequence.");
          ps = Array.from(list, String);
        }
        sig = options.signal;
        if (sig !== undefined && !signalOf(sig)) throw new TypeError(fail + "Failed to read the 'signal' property from 'WebSocketStreamOptions': Failed to convert value to 'AbortSignal'.");
      }
      var st = { url: "", id: 0, state: 0, rc: null, wc: null, writes: [] };
      st.opened = new Promise(function (y, n) { st.open = y; st.noOpen = n; });
      st.closed = new Promise(function (y, n) { st.close = y; st.noClose = n; });
      st.opened.catch(function () {}); // (marked handled, as the spec has it)
      st.closed.catch(function () {});
      this[$$wss] = st;
      var r = host.wsOpen(url, ps, function (kind, a, b, c) { streamTold(st, kind, a, b, c); }, true);
      if (r[0] !== "ok") throw exception(r[1], r[0]);
      st.url = r[1]; st.id = r[3];
      if (sig) {
        var stop = function () {
          if (st.state !== 0) return;
          st.state = 3;
          var x = exception("WebSocket handshake was aborted", "AbortError");
          st.noOpen(x);
          st.noClose(x);
          host.wsClose(st.id, 0, "");
        };
        if (sig.aborted) stop(); else onAbort(sig, stop);
      }
    }
    get url() { return this[$$wss].url; }
    get opened() { return streamState(this, "opened").opened; }
    get closed() { return streamState(this, "closed").closed; }
    close(closeInfo_) {
      var st = this[$$wss], i = closeInfo("Failed to execute 'close' on 'WebSocketStream': ", closeInfo_);
      streamClose(st, i[0], i[1]);
    }
  }
  function streamState(o, what) {
    var st = o === undefined || o === null ? undefined : o[$$wss];
    return st || { [what]: Promise.reject(new TypeError("Failed to read the '" + what + "' property from 'WebSocketStream': Illegal invocation")) };
  }
  function streamClose(st, code, reason) {
    if (st.state >= 2) return;
    st.state = 2;
    host.wsClose(st.id, code === null ? 0 : code, reason);
  }
  // streamEnded closes st as its streams were: a WebSocketError's code and
  // reason are the close's.
  function streamEnded(st, why) {
    var x = why !== null && typeof why === "object" ? excs.get(why) : undefined;
    if (x && "closeCode" in x) streamClose(st, x.closeCode, x.reason); else streamClose(st, null, "");
  }
  function streamTold(st, kind, a, b, clean) {
    if (st.state === 3) return;
    switch (kind) {
      case "open":
        if (st.state !== 0) return;
        st.state = 1;
        var rs = new ReadableStream({
          start: function (c) { st.rc = c; },
          pull: function () { return new Promise(function (y) { st.pulled = y; host.wsPull(st.id); }); },
          cancel: function (why) { st.rc = null; streamEnded(st, why); }
        });
        var ws = new WritableStream({
          start: function (c) { st.wc = c; },
          write: function (chunk) {
            var no = "Failed to execute 'write' on 'WritableStreamDefaultWriter': ", data;
            var view = ArrayBuffer.isView(chunk), buf = view ? chunk.buffer : isArrayBuffer(chunk) ? chunk : null;
            if (buf) {
              if (buf.resizable) throw new TypeError(no + "The provided " + (view ? "ArrayBufferView" : "ArrayBuffer") + " value must not be resizable.");
              data = view ? buf.slice(chunk.byteOffset, chunk.byteOffset + chunk.byteLength) : buf.slice(0);
            } else {
              if (typeof chunk === "symbol") throw new TypeError(no + "Cannot convert a Symbol value to a string");
              data = String(chunk);
            }
            if (st.state !== 1) return; // (closing: it goes nowhere)
            return new Promise(function (y, n) { st.writes.push([y, n]); host.wsSend(st.id, data); });
          },
          close: function () { streamClose(st, null, ""); return st.closed.then(function () {}); },
          abort: function (why) { st.wc = null; streamEnded(st, why); }
        });
        st.open({ extensions: b, protocol: a, readable: rs, writable: ws });
        return;
      case "message":
        if (st.rc && st.state === 1) st.rc.enqueue(typeof a === "string" ? a : new Uint8Array(a));
        if (st.pulled) { st.pulled(); st.pulled = null; }
        return;
      case "sent":
        var w = st.writes.shift();
        if (w) w[0]();
        return;
      case "close":
        var x = clean && !st.writes.length ? null : socketError("WebSocket was not cleanly closed.", a, b);
        st.state = 3;
        if (!st.rc && !st.wc) st.noOpen(socketError("WebSocket closed before handshake complete.", null, ""));
        // (what wasn't sent, the connection ended properly or not)
        var late = a === 1006 ? x : exception("Cannot write to a closed WebSocketStream.", "InvalidStateError");
        st.writes.splice(0).forEach(function (w) { w[1](late); });
        if (st.wc) st.wc.error(late);
        if (st.rc) { try { if (x) st.rc.error(x); else st.rc.close(); } catch (e) {} }
        if (st.pulled) { st.pulled(); st.pulled = null; }
        if (x) st.noClose(x); else st.close({ closeCode: a, reason: b });
        return;
    }
  }
  def(g, "WebSocketStream", WebSocketStream);

  // ------------------------------------------------------ EventSource --
  // Server-sent events (HTML's EventSource): a fetch of text/event-stream
  // read as it comes, its events dispatched; when the response ends (or
  // the network fails) it connects again after the reconnection time,
  // saying the last event ID it had.
  var $$es = host.priv("es");
  function esFire(t, ev) { return host.fireTrusted(t, ev); }
  function esOrigin(u) { try { return new g.URL(u).origin; } catch (e) { return ""; } }
  class EventSource extends EventTarget {
    constructor(url, init) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'EventSource': 1 argument required, but only 0 present.");
      if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function")
        throw new TypeError("Failed to construct 'EventSource': The provided value is not of type 'EventSourceInit'.");
      url = String(url);
      if (!host.parses(url)) throw new DOMException("Failed to construct 'EventSource': Cannot open an EventSource to '" + url + "'. The URL is invalid.", "SyntaxError");
      var st = { url: host.resolve(url), creds: !!(init && init.withCredentials), readyState: 0, id: 0, retry: 3000, last: "", timer: 0, origin: "" };
      this[$$es] = st;
      var sch = st.url.slice(0, st.url.indexOf(":")).toLowerCase();
      if (sch !== "http" && sch !== "https") {
        // (nothing to fetch it with: the connection fails, as a task)
        var self = this;
        g.setTimeout(function () {
          if (st.readyState === 2) return;
          st.readyState = 2;
          esFire(self, new Event("error"));
        }, 0);
        return;
      }
      esLive.add(this);
      esConnect(this);
    }
    get url() { return this[$$es].url; }
    get withCredentials() { return this[$$es].creds; }
    get readyState() { return this[$$es].readyState; }
    close() {
      var st = this[$$es];
      if (st.readyState === 2) return;
      st.readyState = 2;
      esLive.delete(this);
      if (st.timer) { g.clearTimeout(st.timer); st.timer = 0; }
      if (st.id) { host.fetchCancel(st.id); st.id = 0; }
    }
  }
  ["CONNECTING", "OPEN", "CLOSED"].forEach(function (k, i) {
    Object.defineProperty(EventSource, k, { value: i, enumerable: true });
    Object.defineProperty(EventSource.prototype, k, { value: i, enumerable: true });
  });
  host.handlerProps(EventSource.prototype, "open message error");
  def(g, "EventSource", EventSource);
  // window.stop() ends the page's connections as it does its loading.
  var esLive = new Set();
  if (typeof g.stop === "function" && typeof g.document !== "undefined") {
    var stopLoading = g.stop, stopDesc = Object.getOwnPropertyDescriptor(g, "stop");
    stopDesc.value = function stop() {
      stopLoading.call(this);
      esLive.forEach(function (es) {
        var st = es[$$es];
        if (st.readyState === 2) return;
        es.close();
        esFire(es, new Event("error"));
      });
    };
    Object.defineProperty(g, "stop", stopDesc);
  }

  function esConnect(es) {
    var st = es[$$es];
    var headers = [["accept", "text/event-stream"]];
    // (this connection's parse state)
    var dec = new TextDecoder(), buf = "", cr = false, data = "", type = "", idBuf = st.last, live = true;
    function fail() {
      live = false;
      if (st.readyState === 2) return;
      st.readyState = 2;
      esLive.delete(es);
      st.id = 0;
      esFire(es, new Event("error"));
    }
    function again() {
      live = false;
      st.id = 0;
      if (st.readyState === 2) return;
      st.readyState = 0;
      esFire(es, new Event("error"));
      if (st.readyState !== 0) return;
      st.timer = g.setTimeout(function () {
        st.timer = 0;
        if (st.readyState === 0) esConnect(es);
      }, st.retry);
    }
    function dispatch() {
      var t = type || "message", d = data;
      st.last = idBuf;
      data = ""; type = "";
      if (d === "") return;
      if (d.charCodeAt(d.length - 1) === 10) d = d.slice(0, -1);
      if (st.readyState === 2) return;
      esFire(es, new MessageEvent(t, { data: d, origin: st.origin, lastEventId: st.last }));
    }
    function line(l) {
      if (l === "") { dispatch(); return; }
      if (l.charCodeAt(0) === 58) return; // ":" a comment
      var i = l.indexOf(":"), f = l, v = "";
      if (i >= 0) {
        f = l.slice(0, i);
        v = l.slice(i + 1);
        if (v.charCodeAt(0) === 32) v = v.slice(1);
      }
      switch (f) {
        case "event": type = v; break;
        case "data": data += v + "\n"; break;
        case "id": if (v.indexOf("\0") < 0) idBuf = v; break;
        case "retry": if (/^[0-9]+$/.test(v)) st.retry = parseInt(v, 10); break;
      }
    }
    function feed(text) {
      var i = 0;
      if (cr && text.charCodeAt(0) === 10) i = 1; // (CRLF split across chunks)
      cr = false;
      for (var j = i; j < text.length; j++) {
        var c = text.charCodeAt(j);
        if (c !== 10 && c !== 13) continue;
        line(buf + text.slice(i, j));
        buf = "";
        if (st.readyState === 2 || !live) return;
        if (c === 13) {
          if (j + 1 === text.length) cr = true;
          else if (text.charCodeAt(j + 1) === 10) j++;
        }
        i = j + 1;
      }
      buf += text.slice(i);
    }
    st.id = host.fetch({ by: "other", method: "GET", url: st.url, headers: headers, mode: "cors", referrerPolicy: "", credentials: st.creds ? "include" : "same-origin", redirect: "follow", cache: "no-store", lastEventID: st.last }, "",
      function (kind, a) {
        if (!live || st.readyState === 2) return;
        switch (kind) {
          case "head":
            var ct = "";
            (a.headers || []).forEach(function (p) { if (String(p[0]).toLowerCase() === "content-type") ct = String(p[1]); });
            var essence = ct.split(";")[0].trim().toLowerCase();
            if (a.status !== 200 || essence !== "text/event-stream" || a.type === "opaque" || a.type === "opaqueredirect") {
              host.fetchCancel(st.id);
              fail();
              return;
            }
            st.origin = esOrigin(a.url || st.url);
            st.readyState = 1;
            esFire(es, new Event("open"));
            return;
          case "data":
            if (st.readyState !== 1) return;
            feed(dec.decode(new Uint8Array(a), { stream: true }));
            return;
          case "end":
            if (st.readyState === 1) feed(dec.decode());
            again();
            return;
          case "error":
            // (refused by policy, not the network: trying again can't help)
            if (/CORS|blocked port|can only fetch|same-origin mode|Content Security Policy/.test(String(a))) fail();
            else again();
        }
      });
  }
  host.workerHooks(
    function (w, data, ports, failed) { w.dispatchEvent(messageEvent({ data: data, ports: Object.freeze(ports || []) }, failed)); },
    function (w, message, filename, lineno, colno) {
      // message null: its script didn't load (a plain error event).
      var ev = message === null ? new Event("error", { cancelable: true }) :
        new ErrorEvent("error", { message: message, filename: filename, lineno: lineno, colno: colno, error: null, cancelable: true });
      w.dispatchEvent(ev);
      return ev.defaultPrevented;
    });
  // targetOrigin, from postMessage's second argument.
  function targetOrigin(o) {
    if (o && typeof o === "object") o = o.targetOrigin;
    return o === undefined ? "/" : String(o);
  }
  var winSelf = host.winSelf();
  // window.postMessage: to this window, through the engine as to any
  // other (origin checked, data cloned, ports moved).
  def(g, "postMessage", function postMessage(data, a, b) {
    var tl = transferList(a && typeof a === "object" ? a.transfer : b, null, a && typeof a === "object" ? "WindowPostMessageOptions" : "");
    host.winPost(winSelf, data, targetOrigin(a), tl.objs, tl.ids);
    transferred(tl);
  });

  ["postMessage", "queueMicrotask"].forEach(function (k) { Object.defineProperty(g, k, { enumerable: true }); });

  // ----------------------------------------------- other windows --
  // Frames and the windows they're in, by handle: one proxy each (so
  // e.source === iframe.contentWindow), with what the HTML spec lets a
  // script do to another window across origins: postMessage, location
  // (to navigate), closed, length, frames by index and name, parent, top.
  var winProxies = new Map();
  // What tells a proxy its window has gone, by handle.
  var winEnds = new Map();
  host.onWinGone(function (h, last) { var f = winEnds.get(h); winEnds.delete(h); winProxies.delete(h); if (f) f(last); });
  // What another origin's window shows of itself, in Chrome's order, and
  // what reading the rest of it (or its Location) throws.
  var crossNames = ["window", "self", "location", "closed", "frames", "length", "top", "opener", "parent", "blur", "close", "focus", "postMessage", "then"];
  var crossSyms = [Symbol.toStringTag, Symbol.hasInstance, Symbol.isConcatSpreadable];
  function isIndex(k) { return typeof k === "string" && /^(0|[1-9]\d*)$/.test(k); }
  function denied(op, k, iface) {
    var m = "Blocked a frame with origin \"" + host.winOrigin() + "\" from accessing a cross-origin frame.";
    if (op) {
      var what = isIndex(k) ? "an indexed property [" + k + "]" : "a named property" +
        (k === Symbol.toPrimitive ? "" : " '" + (typeof k === "symbol" ? "[" + k.description + "]" : k) + "'");
      m = "Failed to " + op + " " + what + (op === "set" ? " on '" : " from '") + iface + "': " + m;
    }
    return new DOMException(m, "SecurityError");
  }
  function winProxy(h) {
    if (!h) return null;
    if (h === winSelf) return g;
    // An ancestor of this engine (same origin) is itself: its global.
    var w = host.winSame ? host.winSame(h) : undefined;
    if (w) return w;
    var p = winProxies.get(h);
    if (p) return p;
    // Another window's Location, as a cross-origin one is: its href may
    // be set and replace called; the rest is only for the same origin
    // (host.winHref throws a SecurityError otherwise). Its prototype is
    // null, and stays so.
    var locFns = {
      assign: function assign(u) { host.winNavigate(h, String(u), false); },
      replace: function replace(u) { host.winNavigate(h, String(u), true); },
      reload: function reload() { host.winNavigate(h, host.winHref(h), true); },
      toString: function toString() { return host.winHref(h); }
    };
    var locParts = { href: 1, origin: 1, protocol: 1, host: 1, hostname: 1, port: 1, pathname: 1, search: 1, hash: 1 };
    var hrefSet = { "set href": function (v) { host.winNavigate(h, String(v), false); } }["set href"];
    function locDenied(op, k) { return denied(op, k, "Location"); }
    var loc = new Proxy(Object.create(null), {
      get: function (t, k) {
        if (k === "then" || k === Symbol.toStringTag || k === Symbol.hasInstance || k === Symbol.isConcatSpreadable) return undefined;
        if (k === "replace") return locFns.replace;
        if (host.winCross(h)) throw locDenied("read", k);
        var href = host.winHref(h);
        if (k === "href") return href;
        if (locParts[k]) return new URL(href)[k];
        if (Object.prototype.hasOwnProperty.call(locFns, k)) return locFns[k];
        return undefined;
      },
      set: function (t, k, v) {
        if (k === "href") { host.winNavigate(h, String(v), false); return true; }
        if (!locParts[k] || k === "origin" || host.winCross(h)) throw locDenied("set", k);
        var u = new URL(host.winHref(h));
        u[k] = v;
        host.winNavigate(h, u.href, false);
        return true;
      },
      setPrototypeOf: function (t, v) { return v === null; },
      preventExtensions: function () { throw locDenied(); },
      defineProperty: function () { throw locDenied(); },
      deleteProperty: function () { throw locDenied(); },
      getOwnPropertyDescriptor: function (t, k) {
        if (k === "href") return { get: undefined, set: hrefSet, enumerable: false, configurable: true };
        if (k === "replace") return { value: locFns.replace, writable: false, enumerable: false, configurable: true };
        if (k === "then" || k === Symbol.toStringTag || k === Symbol.hasInstance || k === Symbol.isConcatSpreadable) return { value: undefined, writable: false, enumerable: false, configurable: true };
        throw locDenied("read", k);
      },
      has: function (t, k) {
        if (k === "href" || k === "replace") return true;
        if (k === "then" || k === Symbol.toStringTag || k === Symbol.hasInstance || k === Symbol.isConcatSpreadable) return false;
        throw locDenied();
      },
      ownKeys: function () { return ["href", "replace", "then", Symbol.toStringTag, Symbol.hasInstance, Symbol.isConcatSpreadable]; }
    });
    var t = {
      postMessage: function postMessage(data) {
        if (!arguments.length) throw new TypeError("Failed to execute 'postMessage' on 'Window': 1 argument required, but only 0 present.");
        var a = arguments[1], b = arguments[2], tl = transferList(a && typeof a === "object" ? a.transfer : b, null, a && typeof a === "object" ? "WindowPostMessageOptions" : "");
        host.winPost(h, data, targetOrigin(a), tl.objs, tl.ids);
        transferred(tl);
      },
      close: function close() { host.winClose(h); }, focus: function focus() { host.winFocus(h); }, blur: function blur() {}
    };
    // (configurable: a proxy's traps may then answer for them)
    Object.defineProperties(t, {
      closed: { get: function () { return host.winClosed(h); }, configurable: true },
      length: { get: function () { return host.winFrames(h).length; }, configurable: true },
      parent: { get: function () { return winProxy(host.winParentOf(h)) || p; }, configurable: true },
      top: { get: function () { return winProxy(host.winTopOf(h)); }, configurable: true },
      self: { get: function () { return p; }, configurable: true }, window: { get: function () { return p; }, configurable: true }, frames: { get: function () { return p; }, configurable: true },
      opener: { get: function () { return winProxy(host.winOpener(h)) || null; }, configurable: true },
      // (a same-origin window's own Location; else one that only navigates)
      location: { get: function () { return host.winSame && host.winHas(h, "location") ? host.winGet(h, "location") : loc; }, configurable: true },
      // same-origin only (else a SecurityError, as browsers give)
      document: { get: function () { return host.winDoc(h); }, configurable: true },
      frameElement: { get: function () { return host.winFrameElement(h); }, configurable: true }
    });
    // A same-origin window's own globals are reached through it too
    // (host.winGet and the rest: the engine carries what goes across).
    function blocked(op, k) { return denied(op, k, "Window"); }
    // Once it's gone, last is its global (undefined: another origin's):
    // what it had, but for the windows around it.
    var gone = false, last;
    winEnds.set(h, function (l) { gone = true; last = l; });
    function fix(v) { return v === last ? p : v; }
    function lastGet(k) {
      if (k === "self" || k === "window" || k === "frames" || k === "globalThis") return p;
      if (k === "closed") return true;
      if (k === "length") return 0;
      if (k === "parent" || k === "top" || k === "opener" || k === "frameElement") return null;
      if (isIndex(k)) return undefined;
      return last === undefined ? t[k] : fix(last[k]);
    }
    function crossDesc(k) {
      var n;
      if (isIndex(k)) {
        var hs = host.winFrames(h);
        if (+k >= hs.length) throw blocked("read", k);
        return { value: winProxy(hs[+k]), writable: false, enumerable: true, configurable: true };
      }
      if (k === "then" && (n = host.winNamed(h, k))) return { value: winProxy(n), writable: false, enumerable: false, configurable: true };
      if (k === "then" || crossSyms.indexOf(k) >= 0) return { value: undefined, writable: false, enumerable: false, configurable: true };
      if (crossNames.indexOf(k) >= 0) return cross[k];
      if (typeof k === "string" && (n = host.winNamed(h, k))) return { value: winProxy(n), writable: false, enumerable: false, configurable: true };
      return undefined;
    }
    var cross = {};
    crossNames.forEach(function (k) {
      if (k === "then") return;
      var own = Object.getOwnPropertyDescriptor(t, k); // (its getters aren't run)
      if (own.value) { cross[k] = { value: own.value, writable: false, enumerable: false, configurable: true }; return; }
      cross[k] = { get: { ["get " + k]: function () { return t[k]; } }["get " + k], set: undefined, enumerable: false, configurable: true };
    });
    cross.location.set = { "set location": function (v) { hrefSet(v); } }["set location"];
    p = new Proxy(t, {
      get: function (t, k) {
        if (gone) return lastGet(k);
        if (host.winCross(h)) {
          var d = crossDesc(k);
          if (!d) throw blocked("read", k);
          return d.get ? t[k] : d.value;
        }
        if (typeof k === "string" && /^(0|[1-9]\d*)$/.test(k)) { var hs = host.winFrames(h); return +k < hs.length ? winProxy(hs[+k]) : undefined; }
        // The window itself and the windows around it are the proxies;
        // the rest, if it's reachable in this engine (same origin), is its
        // own (its postMessage, its errors). (With a runtime per window,
        // the proxy's own act for it.)
        if (k === "self" || k === "window" || k === "frames" || k === "parent" || k === "top") return t[k];
        if (k === Symbol.toStringTag) return "Window";
        if (host.winSame && host.winHas(h, k)) return host.winGet(h, k);
        if (k in t) return t[k];
        if (host.winHas(h, k)) return host.winGet(h, k);
        if (typeof k === "string") { var n = host.winNamed(h, k); if (n) return winProxy(n); }
        return undefined;
      },
      set: function (t, k, v) {
        if (gone) { if (last !== undefined && k !== "location") last[k] = v; return true; }
        if (k === "location" && !host.winSame) { host.winNavigate(h, String(v), false); return true; }
        if (host.winSet(h, k, v)) return true;
        if (k === "location") { host.winNavigate(h, String(v), false); return true; }
        throw blocked("set", k);
      },
      has: function (t, k) {
        if (gone) return k in t || last !== undefined && k in last;
        if (host.winCross(h)) { if (isIndex(k) && +k >= host.winFrames(h).length || !crossDesc(k)) throw blocked(); return true; }
        return k in t || host.winHas(h, k);
      },
      getOwnPropertyDescriptor: function (t, k) {
        if (gone) {
          var ld = Reflect.getOwnPropertyDescriptor(last === undefined ? t : last, k);
          if (ld) { ld.configurable = true; if ("value" in ld) ld.value = fix(ld.value); }
          return ld;
        }
        if (!host.winCross(h)) return host.winDesc(h, k) || Reflect.getOwnPropertyDescriptor(t, k);
        var d = crossDesc(k);
        if (!d) throw blocked("read", k);
        return d;
      },
      ownKeys: function (t) {
        if (gone) return Reflect.ownKeys(last === undefined ? t : last);
        if (!host.winCross(h)) return host.winKeys(h) || Reflect.ownKeys(t);
        return host.winFrames(h).map(function (x, i) { return String(i); }).concat(crossNames, crossSyms);
      },
      defineProperty: function (t, k, d) { if (gone) return last !== undefined && Reflect.defineProperty(last, k, d); if (host.winDefine(h, k, d)) return true; throw blocked(); },
      deleteProperty: function (t, k) { if (gone) return last === undefined || Reflect.deleteProperty(last, k); if (host.winCross(h)) throw blocked(); return host.winDelete(h, k); },
      getPrototypeOf: function () { return gone ? last === undefined ? null : Reflect.getPrototypeOf(last) : host.winCross(h) ? null : host.winProto(h); },
      // (a WindowProxy's prototype can't be changed, nor it made
      // non-extensible)
      // (Chrome throws a SecurityError for both across origins; the
      // spec, and we, don't)
      setPrototypeOf: function (t, v) { return v === (gone || host.winCross(h) ? null : host.winProto(h)); },
      preventExtensions: function () { return false; }
    });
    winProxies.set(h, p);
    host.winProxyMade(p, h);
    return p;
  }
  host.winProxyHook(winProxy);
  Object.defineProperty(g, "parent", { get: function () { return winProxy(host.winParentOf(winSelf)) || (host.winLeft(winSelf) ? null : g); }, configurable: true, enumerable: true });
  Object.defineProperty(g, "top", { get: function () { return winProxy(host.winTopOf(winSelf)) || (host.winLeft(winSelf) ? null : g); }, configurable: !!g.__forWorker, enumerable: true });
  Object.defineProperty(g, "closed", { get: { "get closed": function () { return host.winClosed(winSelf); } }["get closed"], set: undefined, enumerable: true, configurable: true });
  Object.defineProperty(g, "length", {
    get: function length() { return host.winFrames(winSelf).length; },
    set: function length(v) { Object.defineProperty(g, "length", { value: v, writable: true, enumerable: true, configurable: true }); },
    configurable: true, enumerable: true
  });
  // window.name is its browsing context's: it stays as the window
  // navigates, and window.open and link targets find the window by it.
  Object.defineProperty(g, "name", {
    get: { "get name": function () { return host.winName(); } }["get name"],
    set: { "set name": function (v) { host.winSetName(String(v)); } }["set name"],
    enumerable: true, configurable: true
  });
  // The window that opened this one (a popup's): opener = null disowns
  // it; another value is the script's own.
  Object.defineProperty(g, "opener", {
    get: { "get opener": function () { return winProxy(host.winOpener(this === undefined || this === g ? winSelf : host.winOf(this))) || null; } }["get opener"],
    set: { "set opener": function (v) {
      if (v === null) host.winDisown(winSelf);
      else Object.defineProperty(g, "opener", { value: v, writable: true, enumerable: true, configurable: true });
    } }["set opener"],
    enumerable: true, configurable: true
  });
  def(g, "close", function close() { host.winClose(winSelf); });
  Object.defineProperty(g, "close", { enumerable: true });
  // DOMStringList, and location.ancestorOrigins in one: the origins of
  // the windows this one's in (the same list while they're the same).
  var $$strings = host.priv("strings");
  var DOMStringList = { DOMStringList: function () { throw new TypeError("Illegal constructor"); } }.DOMStringList;
  function strings(x) { var l = x && x[$$strings]; if (!l) throw new TypeError("Illegal invocation"); return l; }
  Object.defineProperty(DOMStringList.prototype, "length", { get: function length() { return strings(this).length; }, enumerable: true, configurable: true });
  def(DOMStringList.prototype, "item", function item(i) { var l = strings(this); i = i >>> 0; return i < l.length ? l[i] : null; });
  def(DOMStringList.prototype, "contains", function contains(s) { return strings(this).indexOf(String(s)) >= 0; });
  def(DOMStringList.prototype, Symbol.iterator, Array.prototype.values);
  Object.defineProperty(DOMStringList.prototype, Symbol.toStringTag, { value: "DOMStringList", configurable: true });
  def(g, "DOMStringList", DOMStringList);
  function stringList(l) {
    var x = Object.create(DOMStringList.prototype);
    Object.defineProperty(x, $$strings, { value: l });
    l.forEach(function (s, i) { Object.defineProperty(x, i, { value: s, enumerable: true }); });
    return Object.preventExtensions(x);
  }
  if (g.location) {
    var ancestors = null;
    Object.defineProperty(g.location, "ancestorOrigins", { get: function ancestorOrigins() {
      var l = host.ancestorOrigins();
      if (!ancestors || ancestors[$$strings].join("\n") !== l.join("\n")) ancestors = stringList(l);
      return ancestors;
    }, enumerable: true, configurable: true });
  }
  // The window's bars (BarProp): one object each, visible while the
  // window's browsing context is (not once it's closed or its iframe's
  // gone).
  var BarProp = { BarProp: function () { throw new TypeError("Illegal constructor"); } }.BarProp;
  Object.defineProperty(BarProp.prototype, "visible", { get: function visible() {
    if (!(this instanceof BarProp)) throw new TypeError("Illegal invocation");
    return host.winBars(winSelf);
  }, enumerable: true, configurable: true });
  Object.defineProperty(BarProp.prototype, Symbol.toStringTag, { value: "BarProp", configurable: true });
  def(g, "BarProp", BarProp);
  ["locationbar", "menubar", "personalbar", "scrollbars", "statusbar", "toolbar"].forEach(function (k) {
    var bar = Object.create(BarProp.prototype);
    Object.defineProperty(g, k, { get: { [k]: function () { return bar; } }[k], set: function (v) { Object.defineProperty(g, k, { value: v, writable: true, enumerable: true, configurable: true }); }, enumerable: true, configurable: true });
  });
  // window[i] and window[name], as the frames come and go.
  var frameProps = [];
  host.onFrames(function (n, names) {
    frameProps.forEach(function (k) { delete g[k]; });
    frameProps = [];
    // (their names: the window's named properties, zscriptnamed.go)
    host.winFrames(winSelf).slice(0, n).forEach(function (h, i) {
      if (Object.prototype.hasOwnProperty.call(g, i)) return;
      Object.defineProperty(g, i, { value: winProxy(h), writable: false, enumerable: true, configurable: true });
      frameProps.push(String(i));
    });
  });
  // window.open's target: _self, _parent, _top, or a browsing context
  // by its name (in this window's tree, then its group's) is navigated
  // (its WindowProxy given back, unless noopener); otherwise ("_blank",
  // a name no window has) a new window is made, named the target, and
  // given back (null with noopener).
  if (typeof g.open === "function") (function (appOpen) {
    // The window features, tokenized as HTML has it (separators are ASCII
    // whitespace, "=" and ","), each a boolean: "", yes and true, or an
    // integer that isn't 0.
    function features(s) {
      s = String(s);
      var f = {}, i = 0, n = s.length;
      function sep(c) { return c === " " || c === "\t" || c === "\n" || c === "\f" || c === "\r" || c === "=" || c === ","; }
      function ws(c) { return c === " " || c === "\t" || c === "\n" || c === "\f" || c === "\r"; }
      while (i < n) {
        var name = "", value = "";
        while (i < n && sep(s[i])) i++;
        while (i < n && !sep(s[i])) name += s[i++];
        name = name.replace(/[A-Z]+/g, function (x) { return x.toLowerCase(); });
        while (i < n && ws(s[i])) i++;
        if (s[i] === "=") {
          i++;
          while (i < n && sep(s[i])) i++;
          while (i < n && !sep(s[i])) value += s[i++];
        }
        if (name !== "") f[name] = value;
      }
      var out = { raw: f };
      Object.keys(f).forEach(function (k) {
        var v = f[k].replace(/[A-Z]+/g, function (x) { return x.toLowerCase(); });
        if (v === "" || v === "yes" || v === "true") out[k] = true;
        else {
          var m = /^[ \t\n\f\r]*([+-]?\d+)/.exec(v);
          out[k] = !!m && parseInt(m[1], 10) !== 0;
        }
      });
      return out;
    }
    // Whether they ask for a pop-up window: what "popup" says, or any
    // feature without all of a browser's bars.
    function wantsPopup(f) {
      var n = 0;
      for (var k in f.raw) if (k !== "noopener" && k !== "noreferrer") n++;
      if (!n) return false;
      if ("popup" in f.raw) return f.popup;
      return !(f.location || f.toolbar) || !f.menubar || "resizable" in f.raw && !f.resizable || !f.scrollbars || !f.status;
    }
    // A size asked for (0: none; what's too small, the least).
    function size(f, a, b) {
      var s = f.raw[a] === undefined ? f.raw[b] : f.raw[a], m = /^[ \t\n\f\r]*([+-]?\d+)/.exec(s || "");
      return m && +m[1] ? Math.max(1, Math.min(parseInt(m[1], 10), 1e6)) : 0;
    }
    def(g, "open", function open(url, target, feats) {
      url = url === undefined ? "" : String(url);
      target = target === undefined ? "" : String(target);
      var f = features(feats === undefined ? "" : feats), noopener = !!(f.noopener || f.noreferrer);
      var t = target.toLowerCase(), w = null, back = true;
      if (t === "_self") w = g;
      else if (t === "_parent") w = g.parent;
      else if (t === "_top") w = g.top;
      else if (t !== "_blank" && t !== "") {
        if (target === g.name) w = g;
        else {
          var h = host.winFind(target);
          if (h) {
            if (!noopener) host.winAdopt(h);
            w = winProxy(h);
            back = !noopener;
          }
        }
      }
      if (!w) {
        var made = host.winOpen(url, t === "_blank" ? "" : target, noopener, !!f.noreferrer, wantsPopup(f), size(f, "width", "innerwidth"), size(f, "height", "innerheight"));
        return noopener || !made ? null : winProxy(made);
      }
      if (url !== "") {
        var to = host.winOf(w);
        host.winPush(to, true);
        try { w.location.href = url; } catch (e) {
          if (e instanceof DOMException && e.name === "SecurityError") return null; // (it mayn't send it there)
          throw e;
        } finally { host.winPush(to, false); }
      }
      return back ? w : null;
    });
    Object.defineProperty(g, "open", { enumerable: true });
  })(g.open);
  // A message from another window.
  // Its sender's Origin (Origin.from(event)): an opaque sender's the same
  // one for each of its messages.
  var senderOrigins = new Map();
  host.onWinMessage(function (data, origin, src, ports, failed) {
    var ev = messageEvent({ data: data, origin: origin, source: winProxy(src), ports: Object.freeze(ports || []) }, failed);
    var o;
    if (origin === "null") { o = senderOrigins.get(src); if (!o) { o = opaqueOrigin(); senderOrigins.set(src, o); } }
    else o = tupleOf(origin);
    Object.defineProperty(ev, $$msgOrigin, { value: o });
    g.dispatchEvent(ev);
  });
  if (g.HTMLIFrameElement) [g.HTMLIFrameElement, g.HTMLFrameElement].forEach(function (IF) {
    Object.defineProperties(IF.prototype, {
      contentWindow: { get: Object.getOwnPropertyDescriptor({ get contentWindow() {
        if (!(this instanceof IF)) throw new TypeError("Illegal invocation");
        return winProxy(host.frameOf(this));
      } }, "contentWindow").get, configurable: true, enumerable: true },
      contentDocument: { get: Object.getOwnPropertyDescriptor({ get contentDocument() {
        if (!(this instanceof IF)) throw new TypeError("Illegal invocation");
        return host.frameDoc(this);
      } }, "contentDocument").get, configurable: true, enumerable: true },
    });
  });
  if (g.HTMLIFrameElement) {
    var IF = g.HTMLIFrameElement;
    // An <object>'s, or an <embed>'s, is for a page, an SVG file…
    var OB = g.HTMLObjectElement;
    ["contentWindow", "contentDocument"].forEach(function (k) {
      var get = Object.getOwnPropertyDescriptor(k === "contentWindow" ? { get contentWindow() {
        if (!(this instanceof OB)) throw new TypeError("Illegal invocation");
        var f = host.frameOf(this);
        return f ? winProxy(f) : null;
      } } : { get contentDocument() {
        if (!(this instanceof OB)) throw new TypeError("Illegal invocation");
        return host.frameDoc(this);
      } }, k).get;
      Object.defineProperty(OB.prototype, k, { get: get, configurable: true, enumerable: true });
    });
    [IF, OB, g.HTMLEmbedElement].forEach(function (C) {
      Object.defineProperty(C.prototype, "getSVGDocument", { value: { getSVGDocument() {
        if (!(this instanceof C)) throw new TypeError("Illegal invocation");
        var d = host.frameDoc(this);
        return d && d.documentElement && d.documentElement.localName === "svg" ? d : null;
      } }.getSVGDocument, configurable: true, enumerable: true, writable: true });
    });
  }

  // ------------------------------------- permissions and geolocation --
  // The engine can't tell pages where the user is (and without the
  // embedder's say can't show notifications or use cameras): it says so,
  // as a browser whose user blocked them does,
  // so pages don't offer what can't work ("Use precise location").
  var permissionStates = {
    "geolocation": "denied", "notifications": "denied", "push": "denied", "camera": "denied",
    "microphone": "denied", "midi": "denied", "background-sync": "granted", "persistent-storage": "prompt",
    "clipboard-read": "denied", "clipboard-write": "granted", "screen-wake-lock": "granted",
    "accelerometer": "denied", "gyroscope": "denied", "magnetometer": "denied", "local-fonts": "denied",
    "storage-access": "granted", "window-management": "denied", "payment-handler": "denied"
  };
  var $$pName = host.priv("permissionName"), $$pState = host.priv("permissionState"), $$gCode = host.priv("errorCode"), $$gText = host.priv("errorText");
  class PermissionStatus extends EventTarget {
    constructor(token) { if (token !== $$make) throw new TypeError("Illegal constructor"); super(); this[$$onmessage] = null; }
    get onchange() { return this[$$onmessage]; }
    set onchange(f) {
      if (this[$$onmessage]) this.removeEventListener("change", this[$$onmessage]);
      this[$$onmessage] = typeof f === "function" ? f : null;
      if (this[$$onmessage]) this.addEventListener("change", this[$$onmessage]);
    }
  }
  class Permissions {
    constructor(token) { if (token !== $$make) throw new TypeError("Illegal constructor"); }
    query(desc) {
      return new Promise(function (resolve, reject) {
        if (!desc || typeof desc !== "object" || !("name" in desc)) {
          reject(new TypeError("Failed to execute 'query' on 'Permissions': Failed to read the 'name' property from 'PermissionDescriptor': Required member is undefined."));
          return;
        }
        var name = String(desc.name);
        if (!Object.prototype.hasOwnProperty.call(permissionStates, name)) {
          reject(new TypeError("Failed to execute 'query' on 'Permissions': The provided value '" + name + "' is not a valid enum value of type PermissionName."));
          return;
        }
        var st = new PermissionStatus($$make);
        // (cameras and microphones: as the embedder says)
        var state = (name === "camera" || name === "microphone") && host.capture ? host.capture("state", name) : permissionStates[name];
        // (notifications: as Notification.permission, "default" asking)
        if (name === "notifications" && host.notePermission) state = host.notePermission().replace("default", "prompt");
        if (name === "screen-wake-lock" && host.wakeState) state = host.wakeState();
        if (name === "clipboard-read" && host.clipReadState) state = host.clipReadState();
        st[$$pName] = name;
        st[$$pState] = state;
        resolve(st);
      });
    }
  }
  slotAcc(PermissionStatus.prototype, "name", $$pName);
  slotAcc(PermissionStatus.prototype, "state", $$pState);
  def(g, "PermissionStatus", PermissionStatus);
  def(g, "Permissions", Permissions);
  class GeolocationPositionError {
    constructor(token, code, message) {
      if (token !== $$make) throw new TypeError("Illegal constructor");
      this[$$gCode] = code;
      this[$$gText] = message;
    }
  }
  [["PERMISSION_DENIED", 1], ["POSITION_UNAVAILABLE", 2], ["TIMEOUT", 3]].forEach(function (c) {
    Object.defineProperty(GeolocationPositionError, c[0], { value: c[1], enumerable: true });
    Object.defineProperty(GeolocationPositionError.prototype, c[0], { value: c[1], enumerable: true });
  });
  slotAcc(GeolocationPositionError.prototype, "code", $$gCode);
  slotAcc(GeolocationPositionError.prototype, "message", $$gText);
  def(g, "GeolocationPositionError", GeolocationPositionError);
  class Geolocation {
    constructor(token) { if (token !== $$make) throw new TypeError("Illegal constructor"); this[$$gen] = 0; }
    getCurrentPosition(success, error) {
      if (typeof success !== "function") throw new TypeError("Failed to execute 'getCurrentPosition' on 'Geolocation': parameter 1 is not of type 'Function'.");
      var may = host.useFeature("geolocation", false);
      if (typeof error === "function") host.task(function () { error(new GeolocationPositionError($$make, 1, may ? "User denied Geolocation" : "Geolocation has been disabled in this document by permissions policy.")); });
    }
    watchPosition(success, error) {
      if (typeof success !== "function") throw new TypeError("Failed to execute 'watchPosition' on 'Geolocation': parameter 1 is not of type 'Function'.");
      this.getCurrentPosition(success, error);
      return ++this[$$gen];
    }
    clearWatch() {}
  }
  def(g, "Geolocation", Geolocation);
  // (a position is never given: their interfaces, for what's asked of them)
  [["GeolocationCoordinates", "latitude longitude altitude accuracy altitudeAccuracy heading speed"], ["GeolocationPosition", "coords timestamp"]].forEach(function (d) {
    var C = { [d[0]]: class { constructor() { throw new TypeError("Illegal constructor"); } } }[d[0]];
    d[1].split(" ").forEach(function (k) {
      Object.defineProperty(C.prototype, k, { get: Object.getOwnPropertyDescriptor({ get [k]() { throw new TypeError("Illegal invocation"); } }, k).get, enumerable: true, configurable: true });
    });
    Object.defineProperty(C.prototype, "toJSON", { value: { toJSON() { throw new TypeError("Illegal invocation"); } }.toJSON, writable: true, enumerable: true, configurable: true });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: d[0], configurable: true });
    def(g, d[0], C);
  });
  (function () {
    var perms = new Permissions($$make), geo = new Geolocation($$make);
    Object.defineProperty(g.navigator, "permissions", { get: function () { return perms; }, configurable: true, enumerable: true });
    Object.defineProperty(g.navigator, "geolocation", { get: function () { return geo; }, configurable: true, enumerable: true });
  })();

  // navigator.mediaCapabilities: what's played (and sent) as the media
  // elements, MediaSource and WebRTC say. Nothing's decoded in hardware.
  (function () {
    if (!g.document) return;
    class MediaCapabilities { constructor() { throw new TypeError("Illegal constructor"); } }
    var MC = MediaCapabilities.prototype, doc = g.document, theMC = Object.create(MC);
    var ENUMS = { colorGamut: ["ColorGamut", ["srgb", "p3", "rec2020"]], hdrMetadataType: ["HdrMetadataType", ["smpteSt2086", "smpteSt2094-10", "smpteSt2094-40"]],
      scalabilityMode: ["", null], transferFunction: ["TransferFunction", ["srgb", "pq", "hlg"]] };
    // mime: a type's one a configuration may have (WebRTC's parameters are its codec's own)
    function mime(type, k, rtc) {
      var m = /^(audio|video|application)\/[^\s;]+\s*(?:;(.*))?$/.exec(type);
      if (!m || m[1] !== k && m[1] !== "application") return false;
      return rtc || m[2] === undefined || /^\s*codecs=(?:"[^"]*"|[^\s;"]+)\s*$/.test(m[2]);
    }
    function read(cfg, dict, enumName, types) {
      function member(o, k, of) {
        if (o[k] === undefined) throw new TypeError("Failed to read the '" + k + "' property from '" + of + "': Required member is undefined.");
        return o[k];
      }
      if (cfg === null || cfg === undefined || typeof cfg !== "object" && typeof cfg !== "function") throw new TypeError("parameter 1 is not of type '" + dict + "'.");
      var out = {};
      [["audio", "AudioConfiguration", []], ["video", "VideoConfiguration", ["bitrate", "framerate", "height", "width"]]].forEach(function (d) {
        var c = cfg[d[0]];
        if (c === undefined) return;
        try {
          out[d[0]] = { type: String(member(c, "contentType", d[1])) };
          if (d[0] === "video") Object.keys(ENUMS).sort().forEach(function (k) {
            if (c[k] === undefined) return;
            var v = String(c[k]);
            if (ENUMS[k][1] && ENUMS[k][1].indexOf(v) < 0) throw new TypeError("Failed to read the '" + k + "' property from 'VideoConfiguration': The provided value '" + v + "' is not a valid enum value of type " + ENUMS[k][0] + ".");
            out.video[k] = v;
          });
          d[2].forEach(function (k) { out[d[0]][k] = Number(member(c, k, d[1])); });
        } catch (e) { throw new TypeError("Failed to read the '" + d[0] + "' property from 'MediaConfiguration': " + e.message); }
      });
      var type = String(member(cfg, "type", dict));
      if (types.indexOf(type) < 0) throw new TypeError("The provided value '" + type + "' is not a valid enum value of type " + enumName + ".");
      if (!out.audio && !out.video) throw new TypeError("The configuration dictionary has neither |video| nor |audio| specified and needs at least one of them.");
      ["audio", "video"].forEach(function (k) {
        var c = out[k];
        if (!c) return;
        var video = k === "video", rtc = type === "webrtc";
        if (!mime(c.type, k, rtc) || video && (!(c.framerate > 0 && isFinite(c.framerate)) ||
          c.scalabilityMode !== undefined && enumName !== "MediaEncodingType" || rtc && (c.colorGamut || c.transferFunction || c.hdrMetadataType))) throw new TypeError("The " + k + " configuration dictionary is not valid.");
      });
      out.kind = type;
      return out;
    }
    function rtc(C, k, type) {
      var caps = C && C.getCapabilities(k), mime = type.split(";")[0].trim().toLowerCase();
      return Boolean(caps && caps.codecs.some(function (c) { return c.mimeType.toLowerCase() === mime; }));
    }
    function plays(kind, k, type) {
      if (kind === "webrtc") return rtc(g.RTCRtpReceiver, k, type);
      // (it must say one codec, of its own kind, and which: "vp9" hasn't a
      // profile. Some containers have only one)
      var m = /;\s*codecs="?([^"]*)"?/.exec(type);
      if (m ? !/^[^,\s]+$/.test(m[1]) || m[1] === "vp9" || /^(opus|vorbis|flac|mp3|mp4a\..*|ac-3|ec-3|pcm|1)$/i.test(m[1]) !== (k === "audio")
        : !/^audio\/(mpeg|mp3|x-mp3|flac|aac)$/.test(type)) return false;
      if (kind === "media-source") return Boolean(g.MediaSource && g.MediaSource.isTypeSupported(type));
      return doc.createElement(k).canPlayType(type) === "probably";
    }
    function info(name, ok, more) {
      var out = { powerEfficient: false, smooth: ok, supported: ok };
      return more ? Object.assign(out, more) : out;
    }
    function method(name, dict, enumName, types, can, more) {
      var f = { [name](configuration) {
        try {
          if (this !== theMC) throw new TypeError("Illegal invocation");
          if (!arguments.length) throw new TypeError("1 argument required, but only 0 present.");
          var c = read(configuration, dict, enumName, types);
          return Promise.resolve(info(name, ["audio", "video"].every(function (k) {
            var x = c[k];
            // (HDR isn't shown as such; layers are only ever in time)
            return !x || !x.hdrMetadataType && (x.scalabilityMode === undefined || /^L1T[123]$/.test(x.scalabilityMode)) && can(c.kind, k, x.type);
          }), more));
        } catch (e) {
          return Promise.reject(new TypeError(e.message === "Illegal invocation" ? e.message : "Failed to execute '" + name + "' on 'MediaCapabilities': " + e.message));
        }
      } }[name];
      Object.defineProperty(MC, name, { value: f, writable: true, enumerable: true, configurable: true });
    }
    method("decodingInfo", "MediaDecodingConfiguration", "MediaDecodingType", ["file", "media-source", "webrtc"], plays, { keySystemAccess: null });
    method("encodingInfo", "MediaEncodingConfiguration", "MediaEncodingType", ["webrtc"], function (kind, k, type) { return rtc(g.RTCRtpSender, k, type); }); // (as Chrome: not "record")
    Object.defineProperty(MC, Symbol.toStringTag, { value: "MediaCapabilities", configurable: true });
    def(g, "MediaCapabilities", MediaCapabilities);
    Object.defineProperty(g.navigator, "mediaCapabilities", { get: function () { return theMC; }, configurable: true, enumerable: true });
  })();

  // --------------------------------------------- the rest, simply stood --
  // window.external, as Chrome has it (scripts test for IE's members in
  // it: "msTrackingProtectionEnabled" in window.external).
  if (!("external" in g)) {
    var making = true;
    function External() { if (!making) throw new TypeError("Illegal constructor"); }
    External.prototype.AddSearchProvider = function () {};
    External.prototype.IsSearchProviderInstalled = function () { return 0; };
    Object.defineProperty(g, "External", { configurable: true, writable: true, value: External });
    Object.defineProperty(g, "external", { configurable: true, enumerable: true, value: new External() });
    making = false;
  }
  // Intersection Observer: once a frame, after layout, each target's
  // intersection with its observer's root is worked out (host.seen), and
  // an entry queued if it crossed a threshold since the last; the
  // callbacks run in a task after.
  (function () {
    var io = new WeakMap(); // an observer's state
    var live = new Set(); // the states that have targets
    var delivering = false;
    function marginOf(v, name) {
      var parts = String(v).trim().split(/[\t\n\f\r ]+/), out = [], text = [];
      if (parts[0] === "") parts = ["0px"];
      var bad = parts.length > 4;
      parts.forEach(function (p) {
        var m = /^([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)(px|%|cm|mm|q|in|pt|pc)$/i.exec(p);
        if (!m) { bad = true; return; }
        // (whole pixels, as Chrome has them)
        var u = m[2].toLowerCase(), n = Number(m[1]);
        if (u !== "%") { n = Math.trunc(n * { px: 1, cm: 96 / 2.54, mm: 96 / 25.4, q: 96 / 101.6, "in": 96, pt: 96 / 72, pc: 16 }[u]); u = "px"; }
        out.push([n, u === "%" ? 1 : 0]);
        text.push(n + u);
      });
      if (bad) throw new DOMException("Failed to construct 'IntersectionObserver': " + name + " must be specified in pixels or percent.", "SyntaxError");
      function side(a) { return [a[0], a.length > 1 ? a[1] : a[0], a.length > 2 ? a[2] : a[0], a.length > 3 ? a[3] : a.length > 1 ? a[1] : a[0]]; }
      return { nums: side(out).flat(), text: side(text).join(" ") };
    }
    function stateOf(o) {
      var st = io.get(o);
      if (!st) throw new TypeError("Illegal invocation");
      return st;
    }
    class IntersectionObserver {
      constructor(callback, options) {
        if (arguments.length < 1) throw new TypeError("Failed to construct 'IntersectionObserver': 1 argument required, but only 0 present.");
        if (typeof callback !== "function") throw new TypeError("Failed to construct 'IntersectionObserver': parameter 1 is not of type 'Function'.");
        if (options !== undefined && options !== null && typeof options !== "object" && typeof options !== "function")
          throw new TypeError("Failed to construct 'IntersectionObserver': The provided value is not of type 'IntersectionObserverInit'.");
        var opts = options || {};
        var root = opts.root === undefined ? null : opts.root;
        if (root !== null && !(typeof root === "object" && (root.nodeType === 1 || root.nodeType === 9)))
          throw new TypeError("Failed to construct 'IntersectionObserver': Failed to read the 'root' property from 'IntersectionObserverInit': The provided value is not of type '(Document or Element)'.");
        var th = opts.threshold === undefined ? [0] : typeof opts.threshold === "object" && opts.threshold !== null && opts.threshold[Symbol.iterator] ? Array.from(opts.threshold) : [opts.threshold];
        th = th.map(function (t) {
          t = Number(t);
          if (!isFinite(t)) throw new TypeError("Failed to construct 'IntersectionObserver': Failed to read the 'threshold' property from 'IntersectionObserverInit': The provided double value is non-finite.");
          return t;
        });
        th.forEach(function (t) { if (t < 0 || t > 1) throw new RangeError("Failed to construct 'IntersectionObserver': Threshold values must be numbers between 0 and 1"); });
        th.sort(function (a, b) { return a - b; });
        if (!th.length) th = [0];
        var rm = marginOf(opts.rootMargin === undefined ? "0px" : opts.rootMargin, "rootMargin");
        var sm = marginOf(opts.scrollMargin === undefined ? "0px" : opts.scrollMargin, "scrollMargin");
        var delay = Number(opts.delay) | 0, track = Boolean(opts.trackVisibility);
        if (track && delay < 100)
          throw new DOMException("Failed to construct 'IntersectionObserver': To enable the 'trackVisibility' option, you must also use a 'delay' option with a value of at least 100. Visibility is more expensive to compute than the basic intersection; enabling this option may negatively affect your page's performance. Please make sure you *really* need visibility tracking before enabling the 'trackVisibility' option.", "NotSupportedError");
        io.set(this, { o: this, cb: callback, root: root, th: Object.freeze(th), rm: rm, sm: sm, nums: rm.nums.concat(sm.nums), delay: Math.max(0, delay), track: track, targets: new Map(), queue: [] });
      }
      get root() { return stateOf(this).root; }
      get rootMargin() { return stateOf(this).rm.text; }
      get scrollMargin() { return stateOf(this).sm.text; }
      get thresholds() { return stateOf(this).th; }
      get delay() { return stateOf(this).delay; }
      get trackVisibility() { return stateOf(this).track; }
      observe(target) {
        var st = stateOf(this);
        if (arguments.length < 1) throw new TypeError("Failed to execute 'observe' on 'IntersectionObserver': 1 argument required, but only 0 present.");
        if (!target || typeof target !== "object" || target.nodeType !== 1) throw new TypeError("Failed to execute 'observe' on 'IntersectionObserver': parameter 1 is not of type 'Element'.");
        if (st.targets.has(target)) return;
        st.targets.set(target, { last: -1, visible: false, at: -Infinity });
        live.add(st);
        host.onSeen(check);
      }
      unobserve(target) {
        var st = stateOf(this);
        if (arguments.length < 1) throw new TypeError("Failed to execute 'unobserve' on 'IntersectionObserver': 1 argument required, but only 0 present.");
        if (!target || typeof target !== "object" || target.nodeType !== 1) throw new TypeError("Failed to execute 'unobserve' on 'IntersectionObserver': parameter 1 is not of type 'Element'.");
        st.targets.delete(target);
        st.queue = st.queue.filter(function (en) { return en.target !== target; });
        idle(st);
      }
      disconnect() {
        var st = stateOf(this);
        st.targets.clear();
        st.queue = [];
        idle(st);
      }
      takeRecords() {
        var st = stateOf(this), q = st.queue;
        st.queue = [];
        return q;
      }
    }
    function idle(st) {
      if (st.targets.size) return;
      live.delete(st);
      if (!live.size) host.onSeen(null);
    }
    var fields = ["time", "rootBounds", "boundingClientRect", "intersectionRect", "isIntersecting", "isVisible", "intersectionRatio", "target"];
    var entries = new WeakMap();
    class IntersectionObserverEntry {
      constructor(init) {
        if (arguments.length < 1) throw new TypeError("Failed to construct 'IntersectionObserverEntry': 1 argument required, but only 0 present.");
        if (init === $$make) return;
        var v = {};
        fields.forEach(function (k) {
          if (!init || init[k] === undefined) throw new TypeError("Failed to construct 'IntersectionObserverEntry': Failed to read the '" + k + "' property from 'IntersectionObserverEntryInit': Required member is undefined.");
          v[k] = init[k];
          if (/Rect|Bounds/.test(k) && v[k] !== null) v[k] = g.DOMRectReadOnly.fromRect(v[k]);
        });
        entries.set(this, v);
      }
    }
    fields.forEach(function (k) {
      var get = function () {
        var v = entries.get(this);
        if (!v) throw new TypeError("Illegal invocation");
        return v[k];
      };
      Object.defineProperty(get, "name", { value: "get " + k, configurable: true });
      Object.defineProperty(IntersectionObserverEntry.prototype, k, { configurable: true, enumerable: true, get: get });
    });
    // visible says whether what shows of el is surely seen: not see-through,
    // nor covered (trackVisibility).
    function visible(el, r) {
      if (!el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) return false;
      for (var p = el; p; p = p.parentElement) {
        var cs = g.getComputedStyle(p);
        if (Number(cs.opacity) < 1 || cs.filter !== "none") return false;
      }
      var d = el.ownerDocument, x0 = r[5], y0 = r[6], w = r[7], h = r[8];
      return [[0.5, 0.5], [0.02, 0.02], [0.98, 0.02], [0.02, 0.98], [0.98, 0.98]].every(function (q) {
        var at = d.elementFromPoint(x0 + w * q[0], y0 + h * q[1]);
        return at && el.contains(at);
      });
    }
    function check() {
      var now = g.performance.now(), any = false;
      live.forEach(function (st) {
        st.targets.forEach(function (t, el) {
          if (st.delay && now - t.at < st.delay) { again(st.delay - (now - t.at)); return; }
          t.at = now;
          var r = host.seen.apply(null, [el, st.root].concat(st.nums));
          if (!r) return;
          var isect = r[0] === 1, area = r[3] * r[4];
          var ratio = !isect ? 0 : area > 0 ? r[7] * r[8] / area : 1;
          if (ratio > 0.99999) ratio = 1; // (all of it, but for rounding)
          var at = 0;
          if (isect) while (at < st.th.length && st.th[at] <= ratio) at++;
          var vis = st.track && at > 0 && visible(el, r);
          if (at === t.last && vis === t.visible) return;
          t.last = at;
          t.visible = vis;
          var R = g.DOMRectReadOnly, en = new IntersectionObserverEntry($$make);
          entries.set(en, {
            time: now, target: el, isIntersecting: at > 0, isVisible: vis, intersectionRatio: ratio,
            boundingClientRect: new R(r[1], r[2], r[3], r[4]), intersectionRect: new R(r[5], r[6], r[7], r[8]),
            rootBounds: r[13] ? new R(r[9], r[10], r[11], r[12]) : null,
          });
          st.queue.push(en);
          any = true;
        });
      });
      if (!any || delivering) return;
      delivering = true;
      host.task(function () {
        delivering = false;
        Array.from(live).forEach(function (st) {
          if (!st.queue.length) return;
          var q = st.queue;
          st.queue = [];
          try { st.cb.call(st.o, q, st.o); } catch (err) { g.reportError(err); }
          host.checkpoint();
        });
      });
    }
    var waiting = false;
    function again(ms) { // (a delay's not over: look again when it is)
      if (waiting) return;
      waiting = true;
      g.setTimeout(function () { waiting = false; if (live.size) host.onSeen(check); }, Math.max(1, ms));
    }
    def(g, "IntersectionObserver", IntersectionObserver);
    def(g, "IntersectionObserverEntry", IntersectionObserverEntry);
  })();
  // ResizeObserver: each target's size checked after each layout (and
  // once it's observed), its callback told of those that changed.
  var resizeObservers = new Set();
  var sizesOf = new WeakMap();
  function sizeIface(name, keys) {
    var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
    keys.forEach(function (k) {
      Object.defineProperty(C.prototype, k, { get: Object.getOwnPropertyDescriptor({ get [k]() {
        var x = sizesOf.get(this);
        if (!x || !(k in x)) throw new TypeError("Illegal invocation");
        return x[k];
      } }, k).get, enumerable: true, configurable: true });
    });
    def(g, name, C);
    return function (x) { var o = Object.create(C.prototype); sizesOf.set(o, x); return o; };
  }
  var newSize = sizeIface("ResizeObserverSize", ["inlineSize", "blockSize"]);
  var newEntry = sizeIface("ResizeObserverEntry", ["target", "contentRect", "borderBoxSize", "contentBoxSize", "devicePixelContentBoxSize"]);
  function sizeEntry(el, s) {
    var cw = s[0], ch = s[1], dpr = (g.devicePixelRatio || 1) * (s[6] || 1);
    function size(w, h) { return Object.freeze([newSize({ inlineSize: w, blockSize: h })]); }
    return newEntry({
      target: el, contentRect: new g.DOMRectReadOnly(s[4], s[5], cw, ch),
      contentBoxSize: size(cw, ch), borderBoxSize: size(s[2], s[3]),
      devicePixelContentBoxSize: size(Math.round(cw * dpr), Math.round(ch * dpr)),
    });
  }
  function depthOf(n) {
    for (var d = 0; n; d++) n = n.assignedSlot || n.parentNode || n.host;
    return d;
  }
  // checkResizes tells of the targets deeper than depth whose size has
  // changed: all are found first, then each observer's told of its own. It
  // gives how deep the shallowest of them is; -1 if there were none, -2 if
  // there are others, not so deep.
  function checkResizes(depth) {
    var told = [], least = -1, left = false;
    resizeObservers.forEach(function (ro) {
      var active = [];
      ro[$$targets].forEach(function (t, el) {
        var s = host.boxSizes(el) || [0, 0, 0, 0, 0, 0];
        var w = t.box === "border-box" ? s[2] : s[0], h = t.box === "border-box" ? s[3] : s[1];
        if (w === t.last[0] && h === t.last[1]) return;
        var d = depthOf(el);
        if (d <= depth) { left = true; return; }
        if (least < 0 || d < least) least = d;
        active.push([el, t, s, w, h]);
      });
      if (active.length) told.push([ro, active]);
    });
    if (!told.length) return left ? -2 : -1;
    told.forEach(function (x) {
      var ro = x[0];
      var entries = x[1].map(function (a) { a[1].last = [a[3], a[4]]; return sizeEntry(a[0], a[2]); });
      try { ro[$$cb].call(ro, entries, ro); } catch (err) { g.reportError(err); }
      host.checkpoint();
    });
    return least;
  }
  checkSizes = checkResizes;
  function watchResizes(due) { layoutHook(checkResizes, resizeObservers.size > 0, due); }
  function ResizeObserver(cb) {
    if (!(this instanceof ResizeObserver)) throw new TypeError("Failed to construct 'ResizeObserver': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (typeof cb !== "function") throw new TypeError("Failed to construct 'ResizeObserver': parameter 1 is not of type 'Function'.");
    this[$$cb] = cb;
    this[$$targets] = new Map();
  }
  ResizeObserver.prototype.observe = function (el, opts) {
    if (!(el instanceof Element)) throw new TypeError("Failed to execute 'observe' on 'ResizeObserver': parameter 1 is not of type 'Element'.");
    var box = opts === undefined || opts === null || opts.box === undefined ? "content-box" : String(opts.box);
    if (box !== "content-box" && box !== "border-box" && box !== "device-pixel-content-box") {
      throw new TypeError("Failed to execute 'observe' on 'ResizeObserver': Failed to read the 'box' property from 'ResizeObserverOptions': The provided value '" + box + "' is not a valid enum value of type ResizeObserverBoxOptions.");
    }
    this[$$targets].set(el, { box: box, last: [-1, -1] }); // as the spec has it: the first size is reported, 0x0 too
    resizeObservers.add(this);
    watchResizes(true);
  };
  ResizeObserver.prototype.unobserve = function (el) {
    this[$$targets].delete(el);
    if (!this[$$targets].size) { resizeObservers.delete(this); watchResizes(); }
  };
  ResizeObserver.prototype.disconnect = function () {
    this[$$targets].clear();
    resizeObservers.delete(this);
    watchResizes();
  };
  def(g, "ResizeObserver", ResizeObserver);

  def(g, "CSS", { supports: function supports(a, b) {
    if (!arguments.length) throw new TypeError("Failed to execute 'supports' on 'CSS': 1 argument required, but only 0 present.");
    return arguments.length > 1 ? host.cssSupports(String(a), String(b)) : host.cssSupports(String(a)); }, escape: function escape(s) {
    if (!arguments.length) throw new TypeError("Failed to execute 'escape' on 'CSS': 1 argument required, but only 0 present.");
    s = String(s);
    return s.replace(/[^]/g, function (c, i) {
      var u = c.charCodeAt(0);
      if (u === 0) return "\uFFFD";
      if (u < 32 || u === 127 || u >= 48 && u <= 57 && (i === 0 || i === 1 && s[0] === "-")) return "\\" + u.toString(16) + " ";
      return u >= 128 || /[-\w]/.test(c) && !(c === "-" && s.length === 1) ? c : "\\" + c;
    });
  }, registerProperty: function registerProperty(definition) {
    var bad = "Failed to execute 'registerProperty' on 'CSS': ";
    if (!arguments.length) throw new TypeError(bad + "1 argument required, but only 0 present.");
    if (definition === null || typeof definition !== "object" && typeof definition !== "function") throw new TypeError(bad + "The provided value is not of type 'PropertyDefinition'.");
    var inh = definition.inherits, init = definition.initialValue, name = definition.name, syntax = definition.syntax;
    ["inherits", "name"].forEach(function (k) { if ((k === "name" ? name : inh) === undefined) throw new TypeError(bad + "Failed to read the '" + k + "' property from 'PropertyDefinition': Required member is undefined."); });
    name = String(name); syntax = syntax === undefined ? "*" : String(syntax);
    var no = host.registerProperty ? host.registerProperty(name, syntax, !!inh, init === undefined ? null : String(init)) : "";
    if (no === "registered") throw new DOMException(bad + "The name provided has already been registered.", "InvalidModificationError");
    if (no) throw new DOMException(bad + (no === "name" ? "Custom property names must start with '--'." : no === "syntax" ? "The syntax provided is not a valid custom property syntax." : no === "missing" ? "An initial value must be provided if the syntax is not '*'" : "The initial value provided does not parse for the given syntax."), "SyntaxError");
  } });

  // ------------------------------------------------------ Web Crypto --
  // Random values from the system's generator. (crypto.subtle is
  // zscript_crypto.js's.)
  function getRandomValues(a) {
    if (this !== cryptoObj) throw new TypeError("Illegal invocation");
    if (!ArrayBuffer.isView(a)) throw new TypeError("parameter 1 is not of type 'ArrayBufferView'.");
    var kind = a instanceof DataView ? "DataView" : Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype), Symbol.toStringTag).get.call(a).replace("Array", "");
    if (/^(Float|Data)/.test(kind))
      throw new DOMException("The provided ArrayBufferView is of type '" + kind + "', which is not an integer array type.", "TypeMismatchError");
    if (a.byteLength > 65536) {
      var over = "The ArrayBufferView's byte length (" + a.byteLength + ") exceeds the number of bytes of entropy available via this API (65536).";
      throw new QuotaExceededError(over);
    }
    new Uint8Array(a.buffer, a.byteOffset, a.byteLength).set(new Uint8Array(host.random(a.byteLength)));
    return a;
  }
  function randomUUID() {
    if (this !== cryptoObj) throw new TypeError("Illegal invocation");
    var b = new Uint8Array(host.random(16));
    b[6] = (b[6] & 0x0f) | 0x40; b[8] = (b[8] & 0x3f) | 0x80;
    var h = Array.prototype.map.call(b, function (x) { return (x + 0x100).toString(16).slice(1); }).join("");
    return h.slice(0, 8) + "-" + h.slice(8, 12) + "-" + h.slice(12, 16) + "-" + h.slice(16, 20) + "-" + h.slice(20);
  }
  function Crypto() { throw new TypeError("Illegal constructor"); }
  var cryptoObj = Object.create(Crypto.prototype);
  def(Crypto.prototype, "getRandomValues", getRandomValues);
  def(Crypto.prototype, "randomUUID", randomUUID);
  def(g, "Crypto", Crypto);
  def(g, "crypto", cryptoObj);

  // ------------------------------------------------ BroadcastChannel --
  // To the others of its name in every window of this origin (the
  // engine's, web/zscriptports.go).
  var $$bName = host.priv("channelName");
  class BroadcastChannel extends EventTarget {
    constructor(name) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'BroadcastChannel': 1 argument required, but only 0 present.");
      this[$$bName] = String(name);
      this[$$closed] = false;
      host.bcOpen(this, this[$$bName]);
    }
    postMessage(data) {
      if (this[$$closed]) throw new DOMException("Failed to execute 'postMessage' on 'BroadcastChannel': Channel is closed", "InvalidStateError");
      host.bcPost(this, this[$$bName], data);
    }
    close() {
      if (this[$$closed]) return;
      this[$$closed] = true;
      host.bcClose(this);
    }
  }
  host.bcHook(function (c, data, origin) {
    if (!c[$$closed]) c.dispatchEvent(messageEvent({ data: data, origin: origin }));
  });
  slotAcc(BroadcastChannel.prototype, "name", $$bName);
  host.handlerProps(BroadcastChannel.prototype, "message messageerror");
  def(g, "BroadcastChannel", BroadcastChannel);

  // ------------------------------------- screen.orientation, visualViewport --
  // ScreenOrientation (a desktop screen's: landscape unless it's taller
  // than wide; it can't be locked) and the VisualViewport (no pinch zoom
  // here: the layout viewport, scrolled with it). Their events come from
  // the engine (host.onScreen): screen's and orientation's change, the
  // viewport's resize.
  if (g.screen && g.EventTarget && g.document) (function () {
    var scr = g.screen;
    function illegal(name) {
      var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
      Object.setPrototypeOf(C, EventTarget);
      C.prototype = Object.create(EventTarget.prototype);
      Object.defineProperty(C, "prototype", { writable: false });
      return C;
    }
    function acc(o, name, get, set) {
      Object.defineProperty(get, "name", { value: "get " + name });
      if (set) Object.defineProperty(set, "name", { value: "set " + name });
      Object.defineProperty(o, name, { get: get, set: set, enumerable: true, configurable: true });
    }
    function handler(o, type) {
      var slot = host.priv("on" + type);
      acc(o, "on" + type, function () { return this[slot] || null; }, function (f) {
        if (this[slot]) this.removeEventListener(type, this[slot]);
        this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
        if (this[slot]) this.addEventListener(type, this[slot]);
      });
    }
    function finish(C, name) {
      var P = C.prototype;
      Object.defineProperty(P, "constructor", { value: C, writable: true, configurable: true });
      Object.defineProperty(P, Symbol.toStringTag, { value: name, configurable: true });
      def(g, name, C);
    }
    var $brand = host.priv("screenBrand");
    function own(o) { if (o === null || typeof o !== "object" || !o[$brand]) throw new TypeError("Illegal invocation"); }

    var orientType = function () { return scr.height > scr.width ? "portrait-primary" : "landscape-primary"; };
    var ScreenOrientation = illegal("ScreenOrientation"), SOP = ScreenOrientation.prototype;
    acc(SOP, "angle", function () { own(this); return 0; });
    acc(SOP, "type", function () { own(this); return orientType(); });
    handler(SOP, "change");
    var lockTypes = ["any", "natural", "landscape", "portrait", "portrait-primary", "portrait-secondary", "landscape-primary", "landscape-secondary"];
    def(SOP, "lock", function lock(orientation) {
      var self = this, n = arguments.length;
      return new Promise(function () {
        own(self);
        if (n < 1) throw new TypeError("Failed to execute 'lock' on 'ScreenOrientation': 1 argument required, but only 0 present.");
        var t = String(orientation);
        if (lockTypes.indexOf(t) < 0) throw new TypeError("Failed to execute 'lock' on 'ScreenOrientation': The provided value '" + t + "' is not a valid enum value of type OrientationLockType.");
        throw new DOMException("screen.orientation.lock() is not available on this device.", "NotSupportedError");
      });
    });
    def(SOP, "unlock", function unlock() { own(this); });
    finish(ScreenOrientation, "ScreenOrientation");
    var orientation = Object.create(SOP);
    EventTarget.call(orientation);
    Object.defineProperty(orientation, $brand, { value: true });

    var VisualViewport = illegal("VisualViewport"), VVP = VisualViewport.prototype;
    function root() { var de = g.document.documentElement; return de || null; }
    acc(VVP, "offsetLeft", function () { own(this); return 0; });
    acc(VVP, "offsetTop", function () { own(this); return 0; });
    acc(VVP, "pageLeft", function () { own(this); return g.scrollX; });
    acc(VVP, "pageTop", function () { own(this); return g.scrollY; });
    acc(VVP, "width", function () { own(this); var r = root(); return r ? r.clientWidth : g.innerWidth; });
    acc(VVP, "height", function () { own(this); var r = root(); return r ? r.clientHeight : g.innerHeight; });
    acc(VVP, "scale", function () { own(this); return 1; });
    handler(VVP, "resize");
    handler(VVP, "scroll");
    handler(VVP, "scrollend");
    finish(VisualViewport, "VisualViewport");
    var viewport = Object.create(VVP);
    EventTarget.call(viewport);
    Object.defineProperty(viewport, $brand, { value: true });
    // (made a [Replaceable] attribute with screen by the interfaces' script)
    Object.defineProperty(g, "visualViewport", { value: viewport, writable: true, enumerable: true, configurable: true });

    // screen's own: moved to Screen.prototype with the rest by the
    // interfaces' script
    EventTarget.call(scr);
    var isExt = Object.getOwnPropertyDescriptor(scr, "isExtended");
    delete scr.isExtended;
    acc(scr, "orientation", function () { return orientation; });
    handler(scr, "change");
    if (isExt) Object.defineProperty(scr, "isExtended", isExt);

    var lastType = orientType();
    if (host.onScreen) host.onScreen(function (screenChanged, viewResized) {
      if (screenChanged) {
        scr.dispatchEvent(new Event("change"));
        var t = orientType();
        if (t !== lastType) {
          lastType = t;
          orientation.dispatchEvent(new Event("change"));
        }
      }
      if (viewResized) viewport.dispatchEvent(new Event("resize"));
    });
  })();
})(this);
