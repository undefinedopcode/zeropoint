// Smaller web APIs, as Chrome has them, made of what's here already:
// the Cookie Store, Trusted Types, ReportingObserver and
// performance.memory.
(function (g) {
  "use strict";
  var priv = new WeakMap(), making = {}, engine = g.__host;
  delete g.__host;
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
  // (cookiestore.go: the jar's cookies, and news of changes to them.)
  var D = g.Document && g.Document.prototype;
  // A dictionary's member, as its type has it.
  function member(o, dict, name, to) {
    var v = o[name];
    return v === undefined ? undefined : to(v, dict, name);
  }
  function badMember(dict, name, why) { return new TypeError("Failed to read the '" + name + "' property from '" + dict + "': " + why); }
  function usv(v) { return String(v).toWellFormed(); }
  function dbl(v, dict, name) {
    v = +v;
    if (v !== v || v === Infinity || v === -Infinity) throw badMember(dict, name, "The provided double value is non-finite.");
    return v;
  }
  function site(v, dict, name) {
    v = String(v);
    if (v !== "strict" && v !== "lax" && v !== "none") throw badMember(dict, name, "The provided value '" + v + "' is not a valid enum value of type CookieSameSite.");
    return v;
  }
  function longlong(v) { v = Math.trunc(+v); return v === v && v !== Infinity && v !== -Infinity ? Number(BigInt.asIntN(64, BigInt(v))) : 0; }
  function isDict(v) { return v === undefined || v === null || typeof v === "object" || typeof v === "function"; }
  // cookieItems is a list of CookieListItems of v, an event's member.
  engine.cookieItems = function (v, dict, name) {
    if (v === undefined) return Object.freeze([]);
    if (v === null || typeof v !== "object" || typeof v[Symbol.iterator] !== "function") throw badMember(dict, name, "The provided value cannot be converted to a sequence.");
    return Object.freeze(Array.from(v).map(function (x) {
      if (!isDict(x)) throw badMember(dict, name, "The provided value is not of type 'CookieListItem'.");
      var out = {}, how = { domain: function (d) { return d === null ? null : usv(d); }, expires: function (d, a, b) { return d === null ? null : dbl(d, a, b); }, name: usv, partitioned: Boolean, path: usv, sameSite: site, secure: Boolean, value: usv };
      if (x) Object.keys(how).forEach(function (k) { var m = member(x, "CookieListItem", k, how[k]); if (m !== undefined) out[k] = m; });
      return out;
    }));
  };
  if (g.isSecureContext && engine.cookieStoreOK) (function () {
    var store, watching = false, worker = engine.cookieWorker;
    function CookieInitError(op, e) { return e instanceof TypeError && e.message.indexOf("Failed to read") === 0 ? fail(op, e.message) : e; }
    function fail(op, msg) { return new TypeError("Failed to execute '" + op + "' on 'CookieStore': " + msg); }
    function denied(op) {
      if (g.origin === "null") throw new g.DOMException("Failed to execute '" + op + "' on 'CookieStore': Access to the CookieStore API is denied in this context.", "SecurityError");
    }
    function trim(s) { return s.replace(/^[\t ]+|[\t ]+$/g, ""); }
    // wanted is the name asked for by get's and getAll's argument
    // (undefined: any).
    function wanted(op, args) {
      var a = args[0], name, u;
      if (args.length && !isDict(a)) return usv(a);
      if (a) {
        name = member(a, "CookieStoreGetOptions", "name", usv);
        u = member(a, "CookieStoreGetOptions", "url", usv);
      }
      if (u !== undefined) {
        try { u = new URL(u, worker ? g.location.href : g.document.baseURI); } catch (e) { u = null; }
        if (worker) {
          if (!u || u.href.indexOf(g.location.href) !== 0) throw fail(op, "URL must be within Service Worker scope");
        } else {
          if (u) u.hash = "";
          if (!u || u.href !== g.location.href.split("#")[0]) throw fail(op, "URL must match the document URL");
        }
      } else if (op === "get" && name === undefined) throw fail(op, "CookieStoreGetOptions must not be empty");
      return name;
    }
    function find(op, args) {
      denied(op);
      var name = wanted(op, args);
      if (name !== undefined) name = trim(name);
      return JSON.parse(engine.cookieList()).filter(function (c) { return name === undefined || c.name === name; });
    }
    function put(op, o, expires) {
      denied(op);
      var name = trim(o.name), value = trim(o.value), host = g.location.hostname, dom = "", path = o.path;
      if (!name) {
        if (value.indexOf("=") >= 0) throw fail(op, "Cookie value cannot contain '=' if the name is empty");
        if (!value && op === "set") throw fail(op, "Cookie name and value both cannot be empty");
      }
      if (name.indexOf("=") >= 0) throw fail(op, "Cookie name cannot contain '='");
      var pre = /^__(host-)?http-/i.exec(name);
      if (pre) throw fail(op, "Cookies with \"" + (pre[1] ? "__Host-Http-" : "__Http-") + "\" prefix cannot be set using the CookieStore API.");
      if (o.domain !== undefined && o.domain !== null) {
        dom = o.domain.toLowerCase();
        if (dom[0] === ".") throw fail(op, "Cookie domain cannot start with \".\"");
        if (dom !== host && (!dom || host.slice(-dom.length - 1) !== "." + dom)) throw fail(op, "Cookie domain must domain-match current host");
        if (/^__host-/i.test(name)) throw fail(op, "Cookies with \"__Host-\" prefix cannot have a domain");
      }
      if (path && path[0] !== "/") throw fail(op, "Cookie path must start with \"/\"");
      if (/^__host-/i.test(name) && path !== "/") throw fail(op, "Cookies with \"__Host-\" prefix cannot have a non-\"/\" path");
      var bad = /[;\x00-\x1f\x7f]/;
      if (bad.test(name) || bad.test(value) || bad.test(path) || path.length > 1024 || new TextEncoder().encode(name + value).length > 4096) throw fail(op, malformed);
      if (path[path.length - 1] !== "/") path += "/";
      if (op === "delete" && !name) value = "deleted";
      if (!engine.cookieSet(JSON.stringify({ name: name, value: value, domain: dom, path: path, sameSite: o.sameSite, partitioned: o.partitioned, expires: expires })))
        throw fail(op, malformed);
    }
    var malformed = "Cookie was malformed and could not be stored, due to problem(s) while parsing.";
    function read(o, dict, names) {
      var how = { domain: function (v) { return v === null ? null : usv(v); }, expires: function (v, d, n) { return v === null ? null : dbl(v, d, n); }, maxAge: function (v) { return v === null ? null : longlong(v); },
        name: usv, partitioned: Boolean, path: usv, sameSite: site, value: usv }, out = {};
      names.forEach(function (k) {
        out[k] = member(o, dict, k, how[k]);
        if (out[k] === undefined && (k === "name" || k === "value")) throw badMember(dict, k, "Required member is undefined.");
      });
      if (out.path === undefined) out.path = "/";
      if (out.sameSite === undefined) out.sameSite = "strict";
      out.partitioned = !!out.partitioned;
      return out;
    }
    class CookieStore extends g.EventTarget {
      constructor(k) { if (k !== making) throw new TypeError("Failed to construct 'CookieStore': Illegal constructor"); super(); priv.set(this, { on: null }); }
      async delete(name) {
        st(this, CookieStore);
        need(1, arguments.length, "execute 'delete' on 'CookieStore'");
        var o;
        if (isDict(name)) {
          try { o = read(name || {}, "CookieStoreDeleteOptions", ["domain", "name", "partitioned", "path"]); } catch (e) { throw CookieInitError("delete", e); }
        } else o = { name: usv(name), path: "/", sameSite: "strict", partitioned: false };
        o.value = "";
        put("delete", o, 0);
      }
      async get() { st(this, CookieStore); return find("get", arguments)[0] || null; }
      async getAll() { st(this, CookieStore); return find("getAll", arguments); }
      async set(name, value) {
        st(this, CookieStore);
        need(1, arguments.length, "execute 'set' on 'CookieStore'");
        if (arguments.length > 1) { put("set", { name: usv(name), value: usv(value), path: "/", sameSite: "strict", partitioned: false }, null); return; }
        if (name === null || name === undefined || !isDict(name)) throw fail("set", "The provided value is not of type 'CookieInit'.");
        var o, expires = null;
        try { o = read(name, "CookieInit", ["domain", "expires", "maxAge", "name", "partitioned", "path", "sameSite", "value"]); } catch (e) { throw CookieInitError("set", e); }
        if (o.expires !== undefined && o.expires !== null) {
          if (o.maxAge !== undefined && o.maxAge !== null) throw fail("set", "Cookie expires and maxAge cannot both be specified");
          expires = o.expires;
        } else if (o.maxAge !== undefined && o.maxAge !== null) expires = o.maxAge <= 0 ? 0 : Date.now() + o.maxAge * 1000;
        put("set", o, expires);
      }
    }
    shown(CookieStore, ["delete", "get", "getAll", "set"]);
    if (!worker) {
      acc(CookieStore.prototype, "onchange", function () { return st(this, CookieStore).on; }, function (f) {
        var s = st(this, CookieStore);
        if (!s.heard) { s.heard = true; this.addEventListener("change", function (ev) { if (typeof s.on === "function") s.on.call(this, ev); }); }
        s.on = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      });
      last(CookieStore);
      class CookieChangeEvent extends g.Event {
        constructor(type, init) {
          need(1, arguments.length, "construct 'CookieChangeEvent'");
          super(type, init);
          try { priv.set(this, { changed: engine.cookieItems(init && init.changed, "CookieChangeEventInit", "changed"), deleted: engine.cookieItems(init && init.deleted, "CookieChangeEventInit", "deleted") }); }
          catch (e) { throw e instanceof TypeError && e.message.indexOf("Failed to read") === 0 ? new TypeError("Failed to construct 'CookieChangeEvent': " + e.message) : e; }
        }
        get changed() { return st(this, CookieChangeEvent).changed; }
        get deleted() { return st(this, CookieChangeEvent).deleted; }
      }
      shown(CookieChangeEvent, ["changed", "deleted"]);
      def("CookieChangeEvent", CookieChangeEvent);
    }
    def("CookieStore", CookieStore);
    acc(g, "cookieStore", function () {
      if (!store) store = new CookieStore(making);
      if (!watching && !worker) {
        watching = true;
        engine.cookieWatch(function (j) { engine.fireTrusted(store, new g.CookieChangeEvent("change", JSON.parse(j))); });
      }
      return store;
    });
  })();

  // ------------------------------------------------------- Trusted Types --
  // (Sinks that take strings where the page's policy asks for these are
  // refused in Go: trustedtypes.go.)
  function trusted(name) {
    var C = { [name]: class { constructor(k, s) { if (k !== making) throw new TypeError("Failed to construct '" + name + "': Illegal constructor"); priv.set(this, s); engine.trustedValue(this, name, s); }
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
  // (zscript_sanitizer.js makes createParserOptions, of a policy's own)
  engine.shareParserOptions(function (p) { return st(p, TrustedTypePolicy); });
  var SVGNS = "http://www.w3.org/2000/svg", HTMLNS = "http://www.w3.org/1999/xhtml";
  class TrustedTypePolicyFactory {
    constructor(k) { if (k !== making) throw new TypeError("Failed to construct 'TrustedTypePolicyFactory': Illegal constructor"); priv.set(this, { html: new THTML(making, ""), script: new TScript(making, ""), fallback: null, names: new Set() }); }
    get emptyHTML() { return st(this, TrustedTypePolicyFactory).html; }
    get emptyScript() { return st(this, TrustedTypePolicyFactory).script; }
    get defaultPolicy() { return st(this, TrustedTypePolicyFactory).fallback; }
    createPolicy(name, options) {
      var s = st(this, TrustedTypePolicyFactory), o = {};
      need(1, arguments.length, "execute 'createPolicy' on 'TrustedTypePolicyFactory'");
      name = String(name);
      ["createHTML", "createParserOptions", "createScript", "createScriptURL"].forEach(function (k) {
        var f = options && options[k];
        if (f === undefined || f === null) return;
        if (typeof f !== "function") throw new TypeError("Failed to execute 'createPolicy' on 'TrustedTypePolicyFactory': Failed to read the '" + k + "' property from 'TrustedTypePolicyOptions': The provided value is not a function.");
        o[k] = f;
      });
      var made = s.names.has(name);
      if (!engine.trustPolicy(name, made) || made && name === "default") throw new TypeError("Failed to execute 'createPolicy' on 'TrustedTypePolicyFactory': " + (made ? "Policy with name \"" + name + "\" already exists." : "Policy \"" + name + "\" disallowed."));
      s.names.add(name);
      var p = new TrustedTypePolicy(making, name, o);
      if (o.createParserOptions && name === "default") engine.trustParserOptions(o.createParserOptions);
      if (name === "default") {
        s.fallback = p;
        engine.trustDefault(function (kind, v, sink) {
          var f = o["create" + kind.slice(7)], r = f ? f(v, kind, sink) : null;
          return r === null || r === undefined ? null : String(r);
        });
      }
      return p;
    }
    getAttributeType(tag, attr, elementNs, attrNs) {
      need(2, arguments.length, "execute 'getAttributeType' on 'TrustedTypePolicyFactory'");
      tag = String(tag).toLowerCase(), attr = String(attr).toLowerCase();
      var ns = elementNs || HTMLNS;
      if (!attrNs && (ns === HTMLNS || ns === SVGNS || ns === "http://www.w3.org/1998/Math/MathML") && engine.isHandlerAttr(attr)) return "TrustedScript";
      if (ns === HTMLNS && !attrNs) {
        if (tag === "iframe" && attr === "srcdoc") return "TrustedHTML";
        if (tag === "script" && attr === "src" || tag === "embed" && attr === "src" || tag === "object" && (attr === "data" || attr === "codebase")) return "TrustedScriptURL";
      }
      if (ns === SVGNS && tag === "script" && attr === "href" && (!attrNs || attrNs === "http://www.w3.org/1999/xlink")) return "TrustedScriptURL";
      return null;
    }
    getPropertyType(tag, prop, elementNs) {
      need(2, arguments.length, "execute 'getPropertyType' on 'TrustedTypePolicyFactory'");
      tag = String(tag).toLowerCase(), prop = String(prop);
      if (prop === "innerHTML" || prop === "outerHTML") return "TrustedHTML";
      if (elementNs && elementNs !== HTMLNS) return null;
      if (tag === "iframe" && prop === "srcdoc") return "TrustedHTML";
      if (tag === "script" && prop === "src" || tag === "embed" && prop === "src" || tag === "object" && (prop === "data" || prop === "codeBase")) return "TrustedScriptURL";
      if (tag === "script" && (prop === "text" || prop === "innerText" || prop === "textContent")) return "TrustedScript";
      return null;
    }
    isHTML(v) { st(this, TrustedTypePolicyFactory); need(1, arguments.length, "execute 'isHTML' on 'TrustedTypePolicyFactory'"); return v instanceof THTML && priv.has(v); }
    isScript(v) { st(this, TrustedTypePolicyFactory); need(1, arguments.length, "execute 'isScript' on 'TrustedTypePolicyFactory'"); return v instanceof TScript && priv.has(v); }
    isScriptURL(v) { st(this, TrustedTypePolicyFactory); need(1, arguments.length, "execute 'isScriptURL' on 'TrustedTypePolicyFactory'"); return v instanceof TURL && priv.has(v); }
  }
  shown(TrustedTypePolicyFactory, ["emptyHTML", "emptyScript", "defaultPolicy", "createPolicy", "getAttributeType", "getPropertyType", "isHTML", "isScript", "isScriptURL"]);
  def("TrustedTypePolicy", TrustedTypePolicy);
  def("TrustedTypePolicyFactory", TrustedTypePolicyFactory);
  var factory = new TrustedTypePolicyFactory(making);
  acc(g, "trustedTypes", function () { return factory; });
  // The properties that take them: a script's own innerText and
  // textContent stand before every element's.
  if (g.document) [["HTMLIFrameElement", "srcdoc", "TrustedHTML"], ["HTMLScriptElement", "src", "TrustedScriptURL"], ["HTMLScriptElement", "text", "TrustedScript"],
    ["HTMLScriptElement", "innerText", "TrustedScript"], ["HTMLScriptElement", "textContent", "TrustedScript"],
    ["HTMLEmbedElement", "src", "TrustedScriptURL"], ["HTMLObjectElement", "data", "TrustedScriptURL"], ["HTMLObjectElement", "codeBase", "TrustedScriptURL"]].forEach(function (x) {
    var C = g[x[0]], d;
    for (var p = C && C.prototype; p && !d; p = Object.getPrototypeOf(p)) d = Object.getOwnPropertyDescriptor(p, x[1]);
    if (d && d.set) engine.trustGate(C.prototype, x[0], x[1], x[2], d.get, d.set);
  });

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
    var conMemory = new MemoryInfo();
    if (g.console) Object.defineProperty(g.console, "memory", { get: function () { return conMemory; }, set: function (v) { }, enumerable: true, configurable: true });
  }

  // --------------------------------------------------- ReportingObserver --
  // Of what the page's content security policy refused.
  var watching = new Set(), kept = [];
  function reportClass(name, up, keys) {
    var C = { [name]: function (k) { if (k !== making) throw new TypeError("Failed to construct '" + name + "': Illegal constructor"); } }[name];
    if (up) { Object.setPrototypeOf(C.prototype, up.prototype); Object.setPrototypeOf(C, up); }
    keys.forEach(function (k) { acc(C.prototype, k, function () { return st(this, C)[k]; }); });
    Object.defineProperty(C.prototype, "toJSON", { value: { toJSON() { var s = st(this, C), o = {}; keys.forEach(function (k) { o[k] = s[k]; }); return o; } }.toJSON, writable: true, enumerable: true, configurable: true });
    last(C);
    def(name, C);
    return C;
  }
  var ReportBody = reportClass("ReportBody", null, []);
  var CSPViolationReportBody = reportClass("CSPViolationReportBody", ReportBody, ["documentURL", "referrer", "blockedURL", "effectiveDirective", "originalPolicy",
    "sourceFile", "sample", "disposition", "statusCode", "lineNumber", "columnNumber"]);
  // (an interface not there to be seen)
  var PolicyBody = reportClass("PermissionsPolicyViolationReportBody", ReportBody, ["featureId", "sourceFile", "lineNumber", "columnNumber", "disposition", "message", "allowAttribute", "srcAttribute"]);
  delete g.PermissionsPolicyViolationReportBody;
  reportClass("IntegrityViolationReportBody", ReportBody, ["documentURL", "blockedURL", "destination", "reportOnly"]);
  // Report: an interface whose name isn't there to be seen, as in Chrome.
  function reportKind() { }
  var Report = reportKind.prototype;
  delete Report.constructor;
  ["type", "url", "body"].forEach(function (k) { acc(Report, k, function () { return st(this, reportKind)[k]; }); });
  Object.defineProperty(Report, "toJSON", { value: { toJSON() { var s = st(this, reportKind); return { type: s.type, url: s.url, body: jsonOf(s.body) }; } }.toJSON, writable: true, enumerable: true, configurable: true });
  Object.defineProperty(Report, Symbol.toStringTag, { value: "Report", configurable: true });
  // (a report's JSON has where it's from first)
  function jsonOf(body) {
    var b = body.toJSON();
    return Object.assign({ sourceFile: b.sourceFile, lineNumber: b.lineNumber, columnNumber: b.columnNumber }, b);
  }
  function violated(ev) {
    if (!ev.isTrusted) return;
    var body = new CSPViolationReportBody(making);
    priv.set(body, { documentURL: ev.documentURI, referrer: ev.referrer, blockedURL: ev.blockedURI, effectiveDirective: ev.effectiveDirective, originalPolicy: ev.originalPolicy,
      sourceFile: ev.sourceFile || null, sample: ev.sample, disposition: ev.disposition, statusCode: ev.statusCode, lineNumber: ev.lineNumber || null, columnNumber: ev.columnNumber || null });
    told("csp-violation", body);
  }
  function told(type, body) {
    var r = Object.create(Report);
    priv.set(r, { type: type, url: g.document.URL.split("#")[0], body: body });
    if (kept.length < 100) kept.push(r);
    watching.forEach(function (s) { deliver(s, r); });
  }
  function deliver(s, r) {
    if (s.types && s.types.indexOf(priv.get(r).type) < 0) return;
    s.queue.push(r);
    if (s.queue.length > 1) return;
    g.setTimeout(function () {
      var q = s.queue;
      s.queue = [];
      if (q.length) s.callback.call(s.self, q, s.self);
    }, 0);
  }
  if (g.document) g.document.addEventListener("securitypolicyviolation", violated, true);
  if (g.document && engine.featureTold) engine.featureTold(function (v) {
    var body = new PolicyBody(making);
    priv.set(body, v);
    told("permissions-policy-violation", body);
  });
  class ReportingObserver {
    constructor(callback, options) {
      need(1, arguments.length, "construct 'ReportingObserver'");
      if (typeof callback !== "function") throw new TypeError("Failed to construct 'ReportingObserver': parameter 1 is not of type 'Function'.");
      priv.set(this, { self: this, callback: callback, queue: [], types: options && options.types !== undefined ? Array.from(options.types, String) : null, buffered: !!(options && options.buffered) });
    }
    disconnect() { watching.delete(st(this, ReportingObserver)); } // (it still hears of what came before)
    observe() {
      var s = st(this, ReportingObserver);
      watching.add(s);
      if (s.buffered) { s.buffered = false; kept.forEach(function (r) { deliver(s, r); }); }
    }
    takeRecords() { var s = st(this, ReportingObserver), q = s.queue; s.queue = []; return q; }
  }
  shown(ReportingObserver, ["disconnect", "observe", "takeRecords"]);
  def("ReportingObserver", ReportingObserver);

  // ------------------------------------------------- Permissions Policy --
  // document.featurePolicy and an iframe's: Chrome's features, those that
  // frames of any origin have unless told otherwise marked *.
  if (D && g.HTMLIFrameElement) (function () {
    var star = {}, names = ("geolocation ch-ua-full-version-list cross-origin-isolated screen-wake-lock on-device-speech-recognition translator " +
      "publickey-credentials-get ch-ua-arch compute-pressure focus-without-user-activation* ch-prefers-reduced-transparency deferred-fetch " +
      "web-app-installation usb ch-save-data* publickey-credentials-create deferred-fetch-minimal* ch-downlink ch-ua-form-factors " +
      "otp-credentials payment ch-ua* ch-ua-model ch-ect autoplay camera language-detector private-state-token-issuance* " +
      "digital-credentials-get accelerometer ch-ua-platform-version idle-detection language-model speaker-selection ch-viewport-height " +
      "captured-surface-control local-fonts ch-ua-platform* midi ch-ua-full-version xr-spatial-tracking clipboard-read gamepad* " +
      "display-capture keyboard-map aria-notify* local-network ch-ua-high-entropy-values* ch-width ch-prefers-reduced-motion encrypted-media " +
      "local-network-access gyroscope serial ch-rtt ch-ua-mobile* window-management unload- ch-dpr ch-prefers-color-scheme ch-ua-wow64 fullscreen " +
      "identity-credentials-get private-state-token-redemption* hid summarizer ch-ua-bitness digital-credentials-create storage-access* sync-xhr* " +
      "ch-device-memory ch-viewport-width picture-in-picture* loopback-network magnetometer clipboard-write media-playback-while-not-visible* microphone").split(" ").map(function (n) {
      var m = /^(.*?)([*-]?)$/.exec(n);
      star[m[1]] = m[2];
      return m[1];
    });
    function may(p, f) { var s = st(p, PermissionsPolicy); return f in star && star[f] !== "-" && engine.feature(f, star[f] === "*", s.el); }
    class PermissionsPolicy {
      constructor(k, el) { if (k !== making) throw new TypeError("Failed to construct 'PermissionsPolicy': Illegal constructor"); priv.set(this, { el: el }); }
      allowedFeatures() { var p = this; st(p, PermissionsPolicy); return names.filter(function (f) { return may(p, f); }); }
      allowsFeature(feature) {
        st(this, PermissionsPolicy);
        need(1, arguments.length, "execute 'allowsFeature' on 'PermissionsPolicy'");
        var ok = may(this, String(feature)), o = arguments[1];
        if (!ok || o === undefined) return ok;
        var l = this.getAllowlistForFeature(feature);
        try { o = new URL(o).origin; } catch (e) { return false; }
        return l.indexOf("*") >= 0 || l.indexOf(o) >= 0;
      }
      features() { st(this, PermissionsPolicy); return names.slice(); }
      getAllowlistForFeature(feature) {
        st(this, PermissionsPolicy);
        need(1, arguments.length, "execute 'getAllowlistForFeature' on 'PermissionsPolicy'");
        feature = String(feature);
        if (!may(this, feature)) return [];
        var l = engine.featureList(feature);
        if (l === undefined) return [star[feature] === "*" ? "*" : g.origin];
        return l.split(" ").filter(Boolean).map(function (o) { return o === "self" ? g.origin : o; });
      }
    }
    shown(PermissionsPolicy, ["allowedFeatures", "allowsFeature", "features", "getAllowlistForFeature"]);
    Object.defineProperty(PermissionsPolicy.prototype, "constructor", { value: PermissionsPolicy, writable: true, configurable: true });
    // The browser's part of an address's fragment (:~:text=…) can be told
    // of as known here, not read.
    var FragmentDirective = function FragmentDirective() { throw new TypeError("Illegal constructor"); };
    Object.defineProperty(FragmentDirective.prototype, Symbol.toStringTag, { value: "FragmentDirective", configurable: true });
    delete FragmentDirective.prototype.constructor;
    var dirs = new WeakMap();
    acc(D, "fragmentDirective", function () {
      if (!(this instanceof g.Document)) throw new TypeError("Illegal invocation");
      if (!dirs.has(this)) dirs.set(this, Object.create(FragmentDirective.prototype));
      return dirs.get(this);
    });
    def("PermissionsPolicy", PermissionsPolicy);
    def("FeaturePolicy", PermissionsPolicy);
    var ofs = new WeakMap();
    function policy(o, el) { if (!ofs.has(o)) ofs.set(o, new PermissionsPolicy(making, el)); return ofs.get(o); }
    acc(D, "featurePolicy", function () { if (!(this instanceof g.Document)) throw new TypeError("Illegal invocation"); return policy(this, null); });
    acc(g.HTMLIFrameElement.prototype, "featurePolicy", function () { if (!(this instanceof g.HTMLIFrameElement)) throw new TypeError("Illegal invocation"); return policy(this, this); });

    // ------------------------------------------------- Storage Access --
    // A frame has its cookies whatever page it's in: only a document of an
    // opaque origin has none to ask for.
    var has = function () { return g.origin !== "null"; };
    function op(name, f) { Object.defineProperty(D, name, { value: f, writable: true, configurable: true, enumerable: true }); }
    op("hasStorageAccess", { hasStorageAccess() { return Promise.resolve(has()); } }.hasStorageAccess);
    op("hasUnpartitionedCookieAccess", { hasUnpartitionedCookieAccess() { return Promise.resolve(has()); } }.hasUnpartitionedCookieAccess);
    op("requestStorageAccess", { requestStorageAccess() {
      return has() ? Promise.resolve() : Promise.reject(new DOMException("requestStorageAccess not allowed", "NotAllowedError"));
    } }.requestStorageAccess);
  })();
})(globalThis);
