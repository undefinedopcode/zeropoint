// Smaller web APIs, as Chrome has them, made of what's here already:
// the Cookie Store, Trusted Types, ReportingObserver and
// performance.memory.
(function (g) {
  "use strict";
  var priv = new WeakMap(), making = {};
  function st(o, C) {
    var s = priv.get(o);
    if (!s || !(o instanceof C)) throw new TypeError("Illegal invocation");
    return s;
  }
  function def(name, C) { Object.defineProperty(g, name, { value: C, writable: true, configurable: true, enumerable: false }); }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function shown(C, names) { names.forEach(function (n) { var d = Object.getOwnPropertyDescriptor(C.prototype, n); d.enumerable = true; Object.defineProperty(C.prototype, n, d); }); last(C); }
  // (an interface's constructor is its prototype's last)
  function last(C) { delete C.prototype.constructor; Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true }); }
  function need(n, got, what) { if (got < n) throw new TypeError("Failed to " + what + ": " + n + " argument" + (n > 1 ? "s" : "") + " required, but only " + got + " present."); }

  // -------------------------------------------------------- Cookie Store --
  // Cookies by way of document.cookie: what a cookie's attributes are is
  // known of those set by the page (others' are taken to be the usual).
  var D = g.Document && g.Document.prototype, cd = null;
  for (var p = g.document; p && !cd; p = Object.getPrototypeOf(p)) cd = Object.getOwnPropertyDescriptor(p, "cookie");
  if (g.isSecureContext && D && cd && cd.get && cd.set) (function () {
    var jar = function () { return cd.get.call(g.document); }, attrs = new Map(), store;
    function all() {
      var t = jar();
      return t ? t.split("; ").map(function (c) { var i = c.indexOf("="); return i < 0 ? ["", c] : [c.slice(0, i), c.slice(i + 1)]; }) : [];
    }
    function item(c) {
      var a = attrs.get(c[0]) || {};
      return { domain: a.domain || null, expires: a.expires === undefined ? null : a.expires, name: c[0], partitioned: !!a.partitioned,
        path: a.path || "/", sameSite: a.sameSite || "lax", secure: !!a.secure, value: c[1] };
    }
    // noted runs f, which may change the cookies, telling who listens.
    function noted(f, touched, soon) {
      var was = new Map(all());
      f();
      var now = new Map(all()), changed = [], deleted = [];
      now.forEach(function (v, k) { if (was.get(k) !== v || touched === k) changed.push(item([k, v])); });
      was.forEach(function (v, k) {
        if (now.has(k)) return;
        var d = item([k, v]);
        delete d.value;
        delete d.expires;
        deleted.push(d);
        attrs.delete(k);
      });
      if (!changed.length && !deleted.length) return;
      var tell = function () { store.dispatchEvent(new CookieChangeEvent("change", { changed: changed, deleted: deleted })); };
      if (soon) Promise.resolve().then(tell); else g.setTimeout(tell, 0);
    }
    // remember notes the attributes of a cookie set by its text.
    function remember(text) {
      var parts = String(text).split(";"), nv = parts[0], i = nv.indexOf("="), a = {};
      parts.slice(1).forEach(function (s) {
        var j = s.indexOf("="), k = (j < 0 ? s : s.slice(0, j)).trim().toLowerCase(), v = j < 0 ? "" : s.slice(j + 1).trim();
        if (k === "domain") a.domain = v.replace(/^\./, "").toLowerCase() || null;
        else if (k === "path" && v[0] === "/") a.path = v;
        else if (k === "secure") a.secure = true;
        else if (k === "partitioned") a.partitioned = true;
        else if (k === "samesite" && /^(strict|lax|none)$/i.test(v)) a.sameSite = v.toLowerCase();
        else if (k === "max-age" && /^-?\d+$/.test(v)) a.expires = Date.now() + v * 1000;
        else if (k === "expires" && a.expires === undefined && Date.parse(v) === Date.parse(v)) a.expires = Date.parse(v);
      });
      return function () { attrs.set((i < 0 ? "" : nv.slice(0, i)).trim(), a); };
    }
    Object.defineProperty(D, "cookie", { configurable: true, enumerable: true,
      get: { "get cookie": function () { return cd.get.call(this); } }["get cookie"],
      set: { "set cookie": function (v) {
        if (this !== g.document) { cd.set.call(this, v); return; }
        var note = remember(v);
        noted(function () { cd.set.call(g.document, v); note(); });
      } }["set cookie"] });
    if (Object.prototype.hasOwnProperty.call(g.document, "cookie")) delete g.document.cookie;

    class CookieChangeEvent extends g.Event {
      constructor(type, init) {
        need(1, arguments.length, "construct 'CookieChangeEvent'");
        super(type, init);
        priv.set(this, { changed: Object.freeze(Array.from(init && init.changed || [])), deleted: Object.freeze(Array.from(init && init.deleted || [])) });
      }
      get changed() { return st(this, CookieChangeEvent).changed; }
      get deleted() { return st(this, CookieChangeEvent).deleted; }
    }
    shown(CookieChangeEvent, ["changed", "deleted"]);

    function fail(op, msg) { return new TypeError("Failed to execute '" + op + "' on 'CookieStore': " + msg); }
    // wanted is the name asked for by get's and getAll's argument
    // (undefined: any).
    function wanted(op, args) {
      var a = args[0], name;
      if (args.length && (a === null || typeof a !== "object")) return String(a);
      if (a && a.name !== undefined) name = String(a.name);
      if (a && a.url !== undefined) {
        var u;
        try { u = new URL(String(a.url), g.document.baseURI); } catch (e) { throw fail(op, "Invalid URL"); }
        u.hash = "";
        if (u.href !== g.location.href.split("#")[0]) throw fail(op, "URL must match the document URL");
      } else if (op === "get" && name === undefined) throw fail(op, "CookieStoreGetOptions must not be empty");
      return name;
    }
    function find(op, args) {
      var name = wanted(op, args);
      if (name !== undefined) name = name.replace(/^[\t ]+|[\t ]+$/g, "");
      return all().filter(function (c) { return name === undefined || c[0] === name; }).map(item);
    }
    var strict = { strict: 1, lax: 1, none: 1 };
    function put(op, o) {
      if (o.name === undefined) throw fail(op, "Failed to read the 'name' property from 'CookieInit': Required member is undefined.");
      if (o.value === undefined) throw fail(op, "Failed to read the 'value' property from 'CookieInit': Required member is undefined.");
      var name = String(o.name).replace(/^[\t ]+|[\t ]+$/g, ""), value = String(o.value).replace(/^[\t ]+|[\t ]+$/g, "");
      var site = o.sameSite === undefined ? "strict" : String(o.sameSite);
      if (!strict[site]) throw fail(op, "Failed to read the 'sameSite' property from 'CookieInit': The provided value '" + site + "' is not a valid enum value of type CookieSameSite.");
      if (!name && value.indexOf("=") >= 0) throw fail(op, "Cookie value cannot contain '=' if the name is empty");
      if (!name && !value) throw fail(op, "Cookie name and value both cannot be empty");
      if (/[;=\x00-\x08\x0a-\x1f\x7f]/.test(name) || /[;\x00-\x08\x0a-\x1f\x7f]/.test(value) || unescape(encodeURIComponent(name + value)).length > 4096)
        throw fail(op, "Cookie was malformed and could not be stored, due to problem(s) while parsing.");
      var text = name + "=" + value, host = g.location.hostname, path = o.path === undefined ? "/" : String(o.path);
      if (o.domain !== undefined && o.domain !== null) {
        var dom = String(o.domain).toLowerCase();
        if (dom[0] === ".") throw fail(op, "Cookie domain cannot start with \".\"");
        if (dom !== host && host.slice(-dom.length - 1) !== "." + dom) throw fail(op, "Cookie domain must domain-match current host");
        if (/^__host-/i.test(name)) throw fail(op, "Cookies with \"__Host-\" prefix cannot have a domain");
        text += "; domain=" + dom;
      }
      if (path && path[0] !== "/") throw fail(op, "Cookie path must start with \"/\"");
      if (/^__host-/i.test(name) && path !== "/") throw fail(op, "Cookies with \"__Host-\" prefix cannot have a non-\"/\" path");
      if (/[;\x00-\x1f\x7f]/.test(path) || path.length > 1024) throw fail(op, "Cookie path is malformed");
      text += "; path=" + (path || "/");
      if (o.expires !== undefined && o.expires !== null) text += "; expires=" + new Date(+o.expires).toUTCString();
      text += "; samesite=" + site + (o.partitioned ? "; partitioned" : "");
      // (a cookie set so is always secure; http://localhost can't set one)
      if (g.location.protocol === "https:") text += "; secure";
      var note = remember(text + "; secure");
      noted(function () { cd.set.call(g.document, text); note(); }, op === "delete" ? undefined : name, true);
    }
    class CookieStore extends g.EventTarget {
      constructor(k) { if (k !== making) throw new TypeError("Failed to construct 'CookieStore': Illegal constructor"); super(); priv.set(this, { on: null }); }
      async delete(name) {
        st(this, CookieStore);
        need(1, arguments.length, "execute 'delete' on 'CookieStore'");
        var o = name !== null && typeof name === "object" ? name : { name: name };
        put("delete", { name: o.name, value: o.name === "" ? "deleted" : "", domain: o.domain, path: o.path, partitioned: o.partitioned, expires: 0 });
      }
      async get() { st(this, CookieStore); return find("get", arguments)[0] || null; }
      async getAll() { st(this, CookieStore); return find("getAll", arguments); }
      async set(name, value) {
        st(this, CookieStore);
        need(1, arguments.length, "execute 'set' on 'CookieStore'");
        if (arguments.length > 1 || name === null || typeof name !== "object") {
          need(2, arguments.length, "execute 'set' on 'CookieStore'");
          name = { name: String(name), value: String(value) };
        }
        put("set", name);
      }
      get onchange() { return st(this, CookieStore).on; }
      set onchange(f) {
        var s = st(this, CookieStore);
        if (!s.heard) { s.heard = true; this.addEventListener("change", function (ev) { if (typeof s.on === "function") s.on.call(this, ev); }); }
        s.on = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      }
    }
    shown(CookieStore, ["delete", "get", "getAll", "set", "onchange"]);
    def("CookieStore", CookieStore);
    def("CookieChangeEvent", CookieChangeEvent);
    store = new CookieStore(making);
    acc(g, "cookieStore", function () { return store; }, function (v) { Object.defineProperty(g, "cookieStore", { value: v, writable: true, enumerable: true, configurable: true }); });
  })();

  // ------------------------------------------------------- Trusted Types --
  // (Nothing's enforced: a page's Content-Security-Policy that asks for
  // them isn't. Sinks take them as the strings they are.)
  function trusted(name) {
    var C = { [name]: class { constructor(k, s) { if (k !== making) throw new TypeError("Failed to construct '" + name + "': Illegal constructor"); priv.set(this, s); }
      toJSON() { return text(this); }
      toString() { return text(this); } } }[name];
    function text(o) { if (!(o instanceof C) || !priv.has(o)) throw new TypeError("Illegal invocation"); return priv.get(o); }
    shown(C, ["toJSON", "toString"]);
    def(name, C);
    return C;
  }
  var THTML = trusted("TrustedHTML"), TScript = trusted("TrustedScript"), TURL = trusted("TrustedScriptURL");
  class TrustedTypePolicy {
    constructor(k, name, o) { if (k !== making) throw new TypeError("Failed to construct 'TrustedTypePolicy': Illegal constructor"); priv.set(this, { name: name, o: o }); }
    get name() { return st(this, TrustedTypePolicy).name; }
    createHTML(input) { return makes(this, THTML, "createHTML", arguments); }
    createScript(input) { return makes(this, TScript, "createScript", arguments); }
    createScriptURL(input) { return makes(this, TURL, "createScriptURL", arguments); }
  }
  shown(TrustedTypePolicy, ["name", "createHTML", "createScript", "createScriptURL"]);
  function makes(p, C, k, args) {
    var s = st(p, TrustedTypePolicy), f = s.o[k];
    need(1, args.length, "execute '" + k + "' on 'TrustedTypePolicy'");
    if (!f) throw new TypeError("Failed to execute '" + k + "' on 'TrustedTypePolicy': Policy " + s.name + "'s TrustedTypePolicyOptions did not specify a '" + k + "' member.");
    var a = Array.from(args);
    a[0] = String(a[0]);
    var v = f.apply(undefined, a);
    return new C(making, v === null || v === undefined ? "" : String(v));
  }
  var SVGNS = "http://www.w3.org/2000/svg", HTMLNS = "http://www.w3.org/1999/xhtml";
  class TrustedTypePolicyFactory {
    constructor(k) { if (k !== making) throw new TypeError("Failed to construct 'TrustedTypePolicyFactory': Illegal constructor"); priv.set(this, { html: new THTML(making, ""), script: new TScript(making, ""), fallback: null }); }
    get emptyHTML() { return st(this, TrustedTypePolicyFactory).html; }
    get emptyScript() { return st(this, TrustedTypePolicyFactory).script; }
    get defaultPolicy() { return st(this, TrustedTypePolicyFactory).fallback; }
    createPolicy(name, options) {
      var s = st(this, TrustedTypePolicyFactory), o = {};
      need(1, arguments.length, "execute 'createPolicy' on 'TrustedTypePolicyFactory'");
      name = String(name);
      ["createHTML", "createScript", "createScriptURL"].forEach(function (k) {
        var f = options && options[k];
        if (f === undefined || f === null) return;
        if (typeof f !== "function") throw new TypeError("Failed to execute 'createPolicy' on 'TrustedTypePolicyFactory': Failed to read the '" + k + "' property from 'TrustedTypePolicyOptions': The provided value is not a function.");
        o[k] = f;
      });
      if (name === "default" && s.fallback) throw new TypeError("Failed to execute 'createPolicy' on 'TrustedTypePolicyFactory': Policy with name \"default\" already exists.");
      var p = new TrustedTypePolicy(making, name, o);
      if (name === "default") s.fallback = p;
      return p;
    }
    getAttributeType(tag, attr, elementNs, attrNs) {
      need(2, arguments.length, "execute 'getAttributeType' on 'TrustedTypePolicyFactory'");
      tag = String(tag).toLowerCase(), attr = String(attr).toLowerCase();
      var ns = elementNs || HTMLNS;
      if (!attrNs && /^on[a-z]+$/.test(attr) && ("on" + attr.slice(2) in g || g.HTMLElement && attr in g.HTMLElement.prototype)) return "TrustedScript";
      if (ns === HTMLNS && !attrNs) {
        if (tag === "iframe" && attr === "srcdoc") return "TrustedHTML";
        if (tag === "script" && attr === "src") return "TrustedScriptURL";
      }
      if (ns === SVGNS && tag === "script" && attr === "href" && (!attrNs || attrNs === "http://www.w3.org/1999/xlink")) return "TrustedScriptURL";
      return null;
    }
    getPropertyType(tag, prop, elementNs) {
      need(2, arguments.length, "execute 'getPropertyType' on 'TrustedTypePolicyFactory'");
      tag = String(tag).toLowerCase(), prop = String(prop);
      if (prop === "innerHTML" || prop === "outerHTML" || tag === "iframe" && prop === "srcdoc") return "TrustedHTML";
      if (tag === "script" && prop === "src") return "TrustedScriptURL";
      if (tag === "script" && (prop === "text" || prop === "innerText" || prop === "textContent")) return "TrustedScript";
      return null;
    }
    isHTML(v) { return v instanceof THTML && priv.has(v); }
    isScript(v) { return v instanceof TScript && priv.has(v); }
    isScriptURL(v) { return v instanceof TURL && priv.has(v); }
  }
  shown(TrustedTypePolicyFactory, ["emptyHTML", "emptyScript", "defaultPolicy", "createPolicy", "getAttributeType", "getPropertyType", "isHTML", "isScript", "isScriptURL"]);
  def("TrustedTypePolicy", TrustedTypePolicy);
  def("TrustedTypePolicyFactory", TrustedTypePolicyFactory);
  var factory = new TrustedTypePolicyFactory(making);
  acc(g, "trustedTypes", function () { return factory; });

  // -------------------------------------------------- performance.memory --
  // (coarse, as Chrome's is)
  if (g.performance && g.document && !("memory" in g.performance)) {
    class MemoryInfo {
      get totalJSHeapSize() { return 10000000; }
      get usedJSHeapSize() { return 10000000; }
      get jsHeapSizeLimit() { return 4294967296; }
    }
    shown(MemoryInfo, ["totalJSHeapSize", "usedJSHeapSize", "jsHeapSizeLimit"]);
    Object.defineProperty(MemoryInfo.prototype, Symbol.toStringTag, { value: "MemoryInfo", configurable: true });
    acc(g.Performance ? g.Performance.prototype : g.performance, "memory", function () { return new MemoryInfo(); });
  }

  // --------------------------------------------------- ReportingObserver --
  // (No reports are made here, so there are none to observe.)
  class ReportingObserver {
    constructor(callback, options) {
      need(1, arguments.length, "construct 'ReportingObserver'");
      if (typeof callback !== "function") throw new TypeError("Failed to construct 'ReportingObserver': parameter 1 is not of type 'Function'.");
      if (options && options.types !== undefined) Array.from(options.types, String);
      priv.set(this, {});
    }
    disconnect() { st(this, ReportingObserver); }
    observe() { st(this, ReportingObserver); }
    takeRecords() { st(this, ReportingObserver); return []; }
  }
  shown(ReportingObserver, ["disconnect", "observe", "takeRecords"]);
  def("ReportingObserver", ReportingObserver);
})(globalThis);
