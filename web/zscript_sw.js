// Service workers and Cache Storage (serviceworker.go, cachestorage.go):
// caches (CacheStorage, Cache) in windows and workers; in a window,
// navigator.serviceWorker (ServiceWorkerContainer) and the registrations
// and workers it hands out; in a service worker, its global scope's
// (clients, registration, skipWaiting, and the events it's sent),
// added once the worker's scope is made (host.swScope). Secure contexts
// only. Run after the prelude.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var kit = host.fetchKit, kind = host.swKind;
  if (!kit || !g.isSecureContext) return;
  var Promise = g.Promise, Request = g.Request, Response = g.Response, ET = g.EventTarget, Event = g.Event,
    DOMException = g.DOMException, MessageEvent = g.MessageEvent;
  var parse = JSON.parse, str = JSON.stringify;
  var priv = host.priv ? host.priv : function (n) { return Symbol(n); };
  var $$ = priv("sw");

  function def(o, name, v) {
    if (typeof v === "function" && !v.name) Object.defineProperty(v, "name", { value: name, configurable: true });
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: true });
  }
  function getters(P, map) {
    Object.keys(map).forEach(function (k) {
      Object.defineProperty(P, k, { get: { ["get " + k]: map[k] }["get " + k], enumerable: true, configurable: true });
    });
  }
  function iface(name, parent) {
    var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
    if (parent) {
      C.prototype = Object.create(parent.prototype, { constructor: { value: C, writable: true, configurable: true } });
      Object.setPrototypeOf(C, parent);
    }
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
    return C;
  }
  function expose(o, C) {
    // (an interface's constructor is its prototype's last)
    delete C.prototype.constructor;
    Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(o, C.name, { value: C, writable: true, configurable: true, enumerable: false });
  }
  // on<type>: as the window's are
  function onattr(P, type) {
    var $$on = priv("on" + type);
    Object.defineProperty(P, "on" + type, { configurable: true, enumerable: true,
      get: { ["get on" + type]: function () { return this[$$on] || null; } }["get on" + type],
      set: { ["set on" + type]: function (f) {
        if (this[$$on]) this.removeEventListener(type, this[$$on]);
        this[$$on] = typeof f === "function" ? f : null;
        if (this[$$on]) this.addEventListener(type, this[$$on]);
      } }["set on" + type] });
  }
  function make(P) {
    var o = new ET();
    Object.setPrototypeOf(o, P);
    return o;
  }
  function failure(name, msg) { return name === "TypeError" ? new TypeError(msg) : new DOMException(msg, name); }
  // op: one of serviceworker.go's operations: [its result, its body].
  function op(name, arg, body) {
    return new Promise(function (resolve, reject) {
      host.swOp(name, str(arg || {}), body || null, function (en, em, j, b) {
        if (en) reject(failure(en, em));
        else resolve([j === undefined ? undefined : parse(j), b]);
      });
    });
  }
  function self(o, C) {
    if (!o || !o[$$] || !(o instanceof C)) throw new TypeError("Illegal invocation");
    return o[$$];
  }

  // ------------------------------------------------------------ caches --
  var CacheStorage = iface("CacheStorage"), Cache = iface("Cache");
  function toRequest(x, what) {
    if (kit.isRequest(x)) return x;
    return new Request(x);
  }
  function need(what, of, n) {
    if (!n) throw new TypeError("Failed to execute '" + what + "' on '" + of + "': 1 argument required, but only 0 present.");
  }
  function query(o) {
    o = o || {};
    return { ignoreSearch: !!o.ignoreSearch, ignoreMethod: !!o.ignoreMethod, ignoreVary: !!o.ignoreVary };
  }
  function respond(meta, buf) { return kit.response(meta, buf); }
  function cacheOf(name) {
    var c = Object.create(Cache.prototype);
    c[$$] = { name: name };
    return c;
  }
  function vary(r) {
    var v = r.headers.get("vary");
    return !!v && v.split(",").some(function (f) { return f.trim() === "*"; });
  }
  // putAll: requests and their responses into the cache, all or none.
  function putAll(name, reqs, resps) {
    return Promise.all(resps.map(function (r) { return kit.take(r); })).then(function (bufs) {
      var lens = [], total = 0;
      bufs.forEach(function (b) { lens.push(b ? b.byteLength : -1); total += b ? b.byteLength : 0; });
      var all = new Uint8Array(total), off = 0;
      bufs.forEach(function (b) { if (b) { all.set(new Uint8Array(b), off); off += b.byteLength; } });
      return op("cache.put", { name: name, requests: reqs.map(kit.requestMeta), responses: resps.map(kit.responseMeta), lengths: lens }, all.buffer);
    }).then(function () {});
  }
  function checkPut(what, q) {
    var u = new URL(q.url);
    if (u.protocol !== "http:" && u.protocol !== "https:") throw new TypeError("Failed to execute '" + what + "' on 'Cache': Request scheme '" + u.protocol.slice(0, -1) + "' is unsupported");
    if (q.method !== "GET") throw new TypeError("Failed to execute '" + what + "' on 'Cache': Request method '" + q.method + "' is unsupported");
  }
  var CP = Cache.prototype;
  def(CP, "match", function match(request, options) {
    var s;
    try { s = self(this, Cache); need("match", "Cache", arguments.length); request = toRequest(request); } catch (e) { return Promise.reject(e); }
    return op("cache.match", { name: s.name, request: kit.requestMeta(request), options: query(options) }).then(function (r) {
      return r[0] ? respond(r[0], r[1]) : undefined;
    });
  });
  def(CP, "matchAll", function matchAll(request, options) {
    var s, q;
    try { s = self(this, Cache); if (request !== undefined) q = kit.requestMeta(toRequest(request)); } catch (e) { return Promise.reject(e); }
    return op("cache.matchAll", { name: s.name, request: q, options: query(options) }).then(function (r) {
      var off = 0, out = [];
      r[0].responses.forEach(function (m, i) {
        var n = r[0].lengths[i], b = null;
        if (n >= 0) { b = r[1].slice(off, off + n); off += n; }
        out.push(respond(m, b));
      });
      return Object.freeze(out);
    });
  });
  def(CP, "add", function add(request) {
    var c = this;
    try { self(this, Cache); request = toRequest(request); } catch (e) { return Promise.reject(e); }
    return CP.addAll.call(c, [request]);
  });
  def(CP, "addAll", function addAll(requests) {
    var s, reqs;
    try {
      s = self(this, Cache);
      reqs = Array.from(requests, function (x) { var q = toRequest(x); checkPut("addAll", q); return q; });
    } catch (e) { return Promise.reject(e); }
    return Promise.all(reqs.map(function (q) { return g.fetch(q); })).then(function (resps) {
      resps.forEach(function (r) {
        if (r.type !== "opaque" && !r.ok) throw new TypeError("Failed to execute 'addAll' on 'Cache': Request failed");
        if (r.status === 206) throw new TypeError("Failed to execute 'addAll' on 'Cache': Partial response (status code 206) is unsupported");
        if (vary(r)) throw new TypeError("Failed to execute 'addAll' on 'Cache': Vary header contains *");
      });
      return putAll(s.name, reqs, resps);
    });
  });
  def(CP, "put", function put(request, response) {
    var s;
    try {
      s = self(this, Cache);
      request = toRequest(request);
      checkPut("put", request);
      if (!kit.isResponse(response)) throw new TypeError("Failed to execute 'put' on 'Cache': parameter 2 is not of type 'Response'.");
      if (response.status === 206) throw new TypeError("Failed to execute 'put' on 'Cache': Partial response (status code 206) is unsupported");
      if (vary(response)) throw new TypeError("Failed to execute 'put' on 'Cache': Vary header contains *");
      if (kit.used(response)) throw new TypeError("Failed to execute 'put' on 'Cache': Response body is already used");
    } catch (e) { return Promise.reject(e); }
    return putAll(s.name, [request], [response]);
  });
  def(CP, "delete", { "delete": function (request, options) {
    var s;
    try { s = self(this, Cache); need("delete", "Cache", arguments.length); request = toRequest(request); } catch (e) { return Promise.reject(e); }
    return op("cache.delete", { name: s.name, request: kit.requestMeta(request), options: query(options) }).then(function (r) { return !!r[0]; });
  } }["delete"]);
  def(CP, "keys", function keys(request, options) {
    var s, q;
    try { s = self(this, Cache); if (request !== undefined) q = kit.requestMeta(toRequest(request)); } catch (e) { return Promise.reject(e); }
    return op("cache.keys", { name: s.name, request: q, options: query(options) }).then(function (r) {
      return Object.freeze(r[0].map(function (m) { return kit.request(m, null); }));
    });
  });

  var SP = CacheStorage.prototype, caches = Object.create(SP);
  caches[$$] = {};
  def(SP, "open", function open(name) {
    try { self(this, CacheStorage); need("open", "CacheStorage", arguments.length); name = String(name); } catch (e) { return Promise.reject(e); }
    return op("cache.open", { name: name }).then(function () { return cacheOf(name); });
  });
  def(SP, "has", function has(name) {
    try { self(this, CacheStorage); need("has", "CacheStorage", arguments.length); } catch (e) { return Promise.reject(e); }
    return op("cache.has", { name: String(name) }).then(function (r) { return !!r[0]; });
  });
  def(SP, "delete", { "delete": function (name) {
    try { self(this, CacheStorage); need("delete", "CacheStorage", arguments.length); } catch (e) { return Promise.reject(e); }
    return op("cache.drop", { name: String(name) }).then(function (r) { return !!r[0]; });
  } }["delete"]);
  def(SP, "keys", function keys() {
    try { self(this, CacheStorage); } catch (e) { return Promise.reject(e); }
    return op("cache.names").then(function (r) { return r[0]; });
  });
  def(SP, "match", function match(request, options) {
    var q;
    try { self(this, CacheStorage); q = kit.requestMeta(toRequest(request)); } catch (e) { return Promise.reject(e); }
    var name = options && options.cacheName !== undefined ? String(options.cacheName) : "";
    if (options && options.cacheName !== undefined) {
      return op("cache.has", { name: name }).then(function (r) {
        if (!r[0]) return undefined;
        return op("cache.match", { name: name, request: q, options: query(options) }).then(function (r) { return r[0] ? respond(r[0], r[1]) : undefined; });
      });
    }
    return op("cache.match", { request: q, options: query(options) }).then(function (r) { return r[0] ? respond(r[0], r[1]) : undefined; });
  });
  expose(g, CacheStorage);
  expose(g, Cache);
  Object.defineProperty(g, "caches", { get: function caches_() { return caches; }, configurable: true, enumerable: true });
  Object.defineProperty(Object.getOwnPropertyDescriptor(g, "caches").get, "name", { value: "get caches" });

  // ------------------------------------- service workers, registrations --
  var ServiceWorker = iface("ServiceWorker", ET), ServiceWorkerRegistration = iface("ServiceWorkerRegistration", ET);
  var workers = new Map(), regs = new Map();
  // worker: this realm's ServiceWorker for desc d (null for none).
  function worker(d) {
    if (!d) return null;
    var w = workers.get(d.id);
    if (!w) {
      w = make(ServiceWorker.prototype);
      w[$$] = { id: d.id, scriptURL: d.scriptURL, state: d.state };
      workers.set(d.id, w);
    }
    return w;
  }
  function registration(d) {
    if (!d) return undefined;
    var r = regs.get(d.id);
    if (!r) {
      r = make(ServiceWorkerRegistration.prototype);
      r[$$] = { id: d.id, scope: d.scope };
      regs.set(d.id, r);
    }
    var s = r[$$];
    s.updateViaCache = d.updateViaCache;
    s.installing = worker(d.installing);
    s.waiting = worker(d.waiting);
    s.active = worker(d.active);
    return r;
  }
  var WP = ServiceWorker.prototype;
  getters(WP, {
    scriptURL: function () { return self(this, ServiceWorker).scriptURL; },
    state: function () { return self(this, ServiceWorker).state; }
  });
  def(WP, "postMessage", function postMessage(message, transfer) {
    var s = self(this, ServiceWorker);
    var m = host.messaging, tl = m.transferList(m.transferArg(transfer), null, m.transferOf(transfer));
    if (host.swGone()) throw new DOMException("Failed to execute 'postMessage' on 'ServiceWorker': Failed to post message to ServiceWorker: the context is detached.", "InvalidStateError");
    host.swPost("worker", String(s.id), message, tl.objs, tl.ids);
    m.transferred(tl);
  });
  onattr(WP, "statechange");
  onattr(WP, "error");
  var RP = ServiceWorkerRegistration.prototype;
  getters(RP, {
    installing: function () { return self(this, ServiceWorkerRegistration).installing; },
    waiting: function () { return self(this, ServiceWorkerRegistration).waiting; },
    active: function () { return self(this, ServiceWorkerRegistration).active; },
    scope: function () { return self(this, ServiceWorkerRegistration).scope; },
    updateViaCache: function () { return self(this, ServiceWorkerRegistration).updateViaCache; }
  });
  // (a removed frame's: what it asks for never comes)
  function never() { return new Promise(function () {}); }
  def(RP, "update", function update() {
    var s;
    try { s = self(this, ServiceWorkerRegistration); } catch (e) { return Promise.reject(e); }
    if (host.swGone()) return never();
    return op("update", { id: s.id }).then(function (r) { return registration(r[0]); });
  });
  def(RP, "unregister", function unregister() {
    var s;
    try { s = self(this, ServiceWorkerRegistration); } catch (e) { return Promise.reject(e); }
    if (host.swGone()) return never();
    return op("unregister", { id: s.id }).then(function (r) { return !!r[0]; });
  });
  onattr(RP, "updatefound");
  // navigationPreload: a NavigationPreloadManager, the registration's
  var NavigationPreloadManager = iface("NavigationPreloadManager"), NP = NavigationPreloadManager.prototype;
  Object.defineProperty(RP, "navigationPreload", { enumerable: true, configurable: true, get: function navigationPreload() {
    var s = self(this, ServiceWorkerRegistration);
    if (!s.preload) { s.preload = Object.create(NP); s.preload[$$] = { id: s.id }; }
    return s.preload;
  } });
  function preloadOp(o, what, value) {
    var s;
    try { s = self(o, NavigationPreloadManager); } catch (e) { return Promise.reject(e); }
    return op("preload", { id: s.id, type: what, url: value });
  }
  def(NP, "enable", function enable() { return preloadOp(this, "enable").then(function () {}); });
  def(NP, "disable", function disable() { return preloadOp(this, "disable").then(function () {}); });
  def(NP, "setHeaderValue", function setHeaderValue(value) {
    if (arguments.length < 1) return Promise.reject(new TypeError("Failed to execute 'setHeaderValue' on 'NavigationPreloadManager': 1 argument required, but only 0 present."));
    value = String(value);
    if (!/^[\t\x20-\x7e\x80-\xff]*$/.test(value) || /^[\t ]|[\t ]$/.test(value)) return Promise.reject(new TypeError("Failed to execute 'setHeaderValue' on 'NavigationPreloadManager': The string provided is not a valid HTTP header field value."));
    return preloadOp(this, "setHeaderValue", value).then(function () {});
  });
  def(NP, "getState", function getState() { return preloadOp(this, "state").then(function (r) { return r[0]; }); });

  // cookies: a CookieStoreManager, the registration's
  var CookieStoreManager = iface("CookieStoreManager"), CM = CookieStoreManager.prototype;
  Object.defineProperty(RP, "cookies", { enumerable: true, configurable: true, get: { "get cookies": function () {
    var s = self(this, ServiceWorkerRegistration);
    if (!s.cookies) { s.cookies = Object.create(CM); s.cookies[$$] = { id: s.id, scope: s.scope }; }
    return s.cookies;
  } }["get cookies"] });
  function cookieOp(o, what, args) {
    var s, subs = [];
    function bad(why) { return Promise.reject(new TypeError("Failed to execute '" + what + "' on 'CookieStoreManager': " + why)); }
    try { s = self(o, CookieStoreManager); } catch (e) { return Promise.reject(e); }
    if (args) {
      if (!args.length) return bad("1 argument required, but only 0 present.");
      var list = args[0];
      if (list === null || typeof list !== "object" || typeof list[Symbol.iterator] !== "function") return bad("The provided value cannot be converted to a sequence.");
      try {
        for (var x of Array.from(list)) {
          if (x !== undefined && x !== null && typeof x !== "object" && typeof x !== "function") return bad("The provided value is not of type 'CookieStoreGetOptions'.");
          var sub = { url: s.scope }, n = x && x.name, u = x && x.url;
          if (n !== undefined && x) sub.name = String(n).toWellFormed();
          if (u !== undefined && x) {
            try { u = new URL(String(u), g.document ? g.document.baseURI : g.location.href); u.hash = ""; u = u.href; } catch (e) { u = ""; }
            if (u.indexOf(s.scope) !== 0) return bad("URL must be within ServiceWorker scope");
            sub.url = u;
          }
          subs.push(sub);
        }
      } catch (e) { return Promise.reject(e); }
    }
    if (host.swGone()) return never();
    return op("cookies", { id: s.id, type: what, subs: subs });
  }
  def(CM, "getSubscriptions", function getSubscriptions() { return cookieOp(this, "list").then(function (r) { return r[0]; }); });
  def(CM, "subscribe", function subscribe(subscriptions) { return cookieOp(this, "subscribe", arguments).then(function () {}); });
  def(CM, "unsubscribe", function unsubscribe(subscriptions) { return cookieOp(this, "unsubscribe", arguments).then(function () {}); });

  // news: what's happened to registrations and workers (every realm).
  var news = {
    changed: function (d) { if (regs.get(d.reg.id)) registration(d.reg); },
    state: function (d) {
      var r = regs.get(d.reg.id);
      if (r) registration(d.reg);
      var w = workers.get(d.ver.id);
      if (w && w[$$].state !== d.ver.state) {
        w[$$].state = d.ver.state;
        w.dispatchEvent(new Event("statechange"));
      }
    },
    updatefound: function (d) {
      var r = regs.get(d.reg.id);
      if (r) {
        registration(d.reg);
        r.dispatchEvent(new Event("updatefound"));
      }
    }
  };
  var events = {}; // (a service worker's: install, activate, fetch, message)
  host.swHooks(function (k, j, body, data, ports) {
    var d = parse(j);
    if (news[k]) news[k](d, body, data, ports);
    else if (events[k]) events[k](d, body, data, ports);
  });

  // ---------------------------------------------- the window's container --
  if (kind === "window" && g.navigator) {
    var ServiceWorkerContainer = iface("ServiceWorkerContainer", ET);
    var CP2 = ServiceWorkerContainer.prototype;
    var init = parse(host.swInit || "null") || {};
    var container = make(CP2);
    var cs = container[$$] = { controller: worker(init.controller), ready: null, queue: [], started: false };
    if (init.reg) registration(init.reg);
    getters(CP2, {
      controller: function () { var s = self(this, ServiceWorkerContainer); return host.swGone() ? null : s.controller; },
      ready: function () {
        var s = self(this, ServiceWorkerContainer);
        if (!s.ready) s.ready = op("ready").then(function (r) { return registration(r[0]); });
        return s.ready;
      }
    });
    def(CP2, "register", function register(scriptURL, options) {
      var o = options || {}, type = o.type === undefined ? "classic" : String(o.type), uvc = o.updateViaCache === undefined ? "imports" : String(o.updateViaCache);
      if (type !== "classic" && type !== "module") return Promise.reject(new TypeError("Failed to execute 'register' on 'ServiceWorkerContainer': Failed to read the 'type' property from 'RegistrationOptions': The provided value '" + type + "' is not a valid enum value of type WorkerType."));
      if (["imports", "all", "none"].indexOf(uvc) < 0) return Promise.reject(new TypeError("Failed to execute 'register' on 'ServiceWorkerContainer': Failed to read the 'updateViaCache' property from 'RegistrationOptions': The provided value '" + uvc + "' is not a valid enum value of type ServiceWorkerUpdateViaCache."));
      try { self(this, ServiceWorkerContainer); } catch (e) { return Promise.reject(e); }
      if (host.swGone()) return Promise.reject(new DOMException("Failed to register a ServiceWorker: The document is in an invalid state.", "InvalidStateError"));
      try { scriptURL = host.trustedText("TrustedScriptURL", scriptURL, "ServiceWorkerContainer register", "execute 'register' on 'ServiceWorkerContainer'"); } catch (e) { return Promise.reject(e); }
      return op("register", { url: scriptURL, scope: o.scope === undefined ? "" : String(o.scope), type: type, updateViaCache: uvc }).then(function (r) { return registration(r[0]); });
    });
    def(CP2, "getRegistration", function getRegistration(clientURL) {
      try { self(this, ServiceWorkerContainer); } catch (e) { return Promise.reject(e); }
      if (host.swGone()) return Promise.reject(new DOMException("Failed to get a ServiceWorkerRegistration: The document is in an invalid state.", "InvalidStateError"));
      return op("getRegistration", { url: clientURL === undefined ? "" : String(clientURL) }).then(function (r) { return registration(r[0]); });
    });
    def(CP2, "getRegistrations", function getRegistrations() {
      try { self(this, ServiceWorkerContainer); } catch (e) { return Promise.reject(e); }
      if (host.swGone()) return Promise.reject(new DOMException("Failed to get ServiceWorkerRegistration objects: The document is in an invalid state.", "InvalidStateError"));
      return op("getRegistrations").then(function (r) { return Object.freeze(r[0].map(registration)); });
    });
    var later = g.setTimeout;
    function flush() {
      cs.started = true;
      var q = cs.queue;
      cs.queue = [];
      q.forEach(function (ev) { container.dispatchEvent(ev); });
    }
    def(CP2, "startMessages", function startMessages() { self(this, ServiceWorkerContainer); if (!cs.started) later(flush, 0); });
    onattr(CP2, "controllerchange");
    onattr(CP2, "messageerror");
    var $$onmessage = priv("onmessage");
    Object.defineProperty(CP2, "onmessage", { configurable: true, enumerable: true,
      get: function onmessage() { return this[$$onmessage] || null; },
      set: function onmessage(f) {
        if (this[$$onmessage]) this.removeEventListener("message", this[$$onmessage]);
        this[$$onmessage] = typeof f === "function" ? f : null;
        if (this[$$onmessage]) this.addEventListener("message", this[$$onmessage]);
        if (this === container && !cs.started) later(flush, 0); // (setting it starts them)
      } });
    news.controller = function (d) {
      if (d.reg) registration(d.reg);
      cs.controller = worker(d.ver);
      container.dispatchEvent(new Event("controllerchange"));
    };
    news.message = function (d, body, data, ports) {
      if (d.reg) registration(d.reg);
      var ev = host.messaging.messageEvent({ data: data, origin: d.origin, source: worker(d.source), ports: Object.freeze(ports || []) });
      if (!cs.started && g.document && g.document.readyState !== "loading") cs.started = true; // (once the document's parsed)
      if (cs.started) container.dispatchEvent(ev);
      else {
        if (!cs.queue.length) g.document.addEventListener("DOMContentLoaded", function () { setTimeout(flush, 0); }, { once: true });
        cs.queue.push(ev);
      }
    };
    news.messageerror = function (d) {
      container.dispatchEvent(new MessageEvent("messageerror", { origin: d.origin, source: worker(d.source) }));
    };
    Object.defineProperty(g.navigator, "serviceWorker", { get: function serviceWorker() {
      if (this !== g.navigator) throw new TypeError("Illegal invocation");
      if (host.swBoxed()) throw new DOMException("Failed to read the 'serviceWorker' property from 'Navigator': Service worker is disabled because the context is sandboxed and lacks the 'allow-same-origin' flag.", "SecurityError");
      return container;
    }, configurable: true, enumerable: true });
    expose(g, ServiceWorkerContainer);
    expose(g, ServiceWorker);
    expose(g, ServiceWorkerRegistration);
    expose(g, NavigationPreloadManager);
    expose(g, CookieStoreManager);
  }
  if (kind !== "service") return;

  // ----------------------------------------- a service worker's scope --
  host.swScope = function (g, SWGS) {
    delete g.URL.createObjectURL; // (windows' and other workers')
    delete g.URL.revokeObjectURL;
    var me = parse(host.swSelf);
    var reg = registration(me.reg), sw = worker(me.ver);
    expose(g, ServiceWorker);
    expose(g, ServiceWorkerRegistration);
    expose(g, CacheStorage);
    expose(g, Cache);
    expose(g, NavigationPreloadManager);
    expose(g, CookieStoreManager);

    // Navigation preload's responses, by navigation (as they come, or what
    // waits for them).
    var preloads = new Map();
    function preloadFor(tok) {
      var p = preloads.get(tok);
      if (!p) {
        p = {};
        p.promise = new Promise(function (res, rej) { p.res = res; p.rej = rej; });
        p.promise.then(null, function () {});
        preloads.set(tok, p);
      }
      return p;
    }
    events.preload = function (d, body) {
      var p = preloadFor(d.nav);
      if (d.err) p.rej(new TypeError("Failed to fetch"));
      else p.res(kit.response(d.meta, body));
      setTimeout(function () { preloads.delete(d.nav); }, 60000);
    };

    // Events: ExtendableEvent (waitUntil), InstallEvent, FetchEvent,
    // ExtendableMessageEvent.
    var $$x = priv("extend");
    function extend(ev) {
      var x = ev[$$x];
      if (!x) throw new TypeError("Illegal invocation");
      return x;
    }
    class ExtendableEvent extends Event {
      constructor(type, init) {
        super(type, init);
        this[$$x] = { dispatching: false, pending: 0, all: [], failed: false };
      }
      waitUntil(p) {
        var x = extend(this);
        if (!x.dispatching && x.pending === 0) throw new DOMException("Failed to execute 'waitUntil' on 'ExtendableEvent': The event handler is already finished and no extend lifetime promises are outstanding.", "InvalidStateError");
        x.pending++;
        function less() { x.pending--; }
        x.all.push(Promise.resolve(p).then(function () { Promise.resolve().then(less); }, function () { x.failed = true; Promise.resolve().then(less); }).then(function () {}));
      }
    }
    // Static routes (InstallEvent.addRoutes): checked here, kept and
    // followed by serviceworker.go (swrouter.go).
    var ROUTE_DEPTH = 10, ROUTE_COUNT = 1024, routeCount = 0;
    var MODES = ["navigate", "same-origin", "no-cors", "cors"];
    var DESTS = ["", "audio", "audioworklet", "document", "embed", "font", "frame", "iframe", "image", "json", "manifest", "object",
      "paintworklet", "report", "script", "serviceworker", "sharedworker", "style", "track", "video", "webidentity", "worker", "xslt"];
    var SOURCES = ["network", "cache", "fetch-event", "race-network-and-fetch-handler"];
    function routeErr(msg) { return new TypeError("Failed to execute 'addRoutes' on 'InstallEvent': " + msg); }
    function routePattern(v) {
      var P = g.URLPattern, base = g.location.href, pat;
      if (v instanceof P) pat = v;
      else if (typeof v === "string") pat = new P(v, base);
      else if (v !== null && typeof v === "object") {
        var init = {};
        ["protocol", "username", "password", "hostname", "port", "pathname", "search", "hash", "baseURL"].forEach(function (k) {
          if (v[k] !== undefined) init[k] = String(v[k]);
        });
        if (init.baseURL === undefined) init.baseURL = base;
        pat = new P(init);
      } else throw routeErr("urlPattern must be a URLPattern, a string or a URLPatternInit.");
      if (pat.hasRegExpGroups) throw routeErr("A urlPattern with regular expression groups is not allowed.");
      return host.urlPatternParts(pat);
    }
    function routeCond(c, depth) {
      if (c === null || typeof c !== "object") throw routeErr("A condition must be an object.");
      if (depth > ROUTE_DEPTH) throw routeErr("Conditions are nested too deeply.");
      if (++routeCount > ROUTE_COUNT) throw routeErr("Too many conditions.");
      var out = {}, n = 0;
      if (c.or !== undefined) {
        if (c.or === null || typeof c.or[Symbol.iterator] !== "function") throw routeErr("'or' must be a sequence of conditions.");
        out.or = Array.from(c.or).map(function (x) { return routeCond(x, depth + 1); });
        n++;
      }
      if (c.not !== undefined) {
        out.not = routeCond(c.not, depth + 1);
        n++;
      }
      var plain = 0;
      if (c.urlPattern !== undefined) { out.urlPattern = routePattern(c.urlPattern); plain++; }
      if (c.requestMethod !== undefined) {
        var m = String(c.requestMethod);
        if (/[^\x00-\xff]/.test(m)) throw routeErr("requestMethod is not a ByteString.");
        if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(m)) throw routeErr("'" + m + "' is not a valid HTTP method.");
        var up = m.toUpperCase();
        if (up === "CONNECT" || up === "TRACE" || up === "TRACK") throw routeErr("'" + m + "' HTTP method is unsupported.");
        if (["DELETE", "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH"].indexOf(up) >= 0) m = up;
        out.requestMethod = m;
        plain++;
      }
      if (c.requestMode !== undefined) {
        var md = String(c.requestMode);
        if (MODES.indexOf(md) < 0) throw routeErr("The provided value '" + md + "' is not a valid enum value of type RequestMode.");
        out.requestMode = md;
        plain++;
      }
      if (c.requestDestination !== undefined) {
        var ds = String(c.requestDestination);
        if (DESTS.indexOf(ds) < 0) throw routeErr("The provided value '" + ds + "' is not a valid enum value of type RequestDestination.");
        out.requestDestination = ds;
        plain++;
      }
      if (c.runningStatus !== undefined) {
        var rs = String(c.runningStatus);
        if (rs !== "running" && rs !== "not-running") throw routeErr("The provided value '" + rs + "' is not a valid enum value of type RunningStatus.");
        out.runningStatus = rs;
        plain++;
      }
      if (n + plain === 0) throw routeErr("A condition can't be empty.");
      if (n > 1 || n === 1 && plain > 0) throw routeErr("'or' and 'not' can't be combined with other conditions.");
      return out;
    }
    function routeRule(r) {
      if (r === null || typeof r !== "object") throw routeErr("A rule must be an object.");
      if (r.condition === undefined) throw routeErr("A rule needs a condition.");
      if (r.source === undefined) throw routeErr("A rule needs a source.");
      var out = { condition: routeCond(r.condition, 1) };
      var src = r.source;
      if (src !== null && typeof src === "object") {
        out.source = "cache";
        if (src.cacheName !== undefined) out.cacheName = String(src.cacheName);
      } else {
        src = String(src);
        if (SOURCES.indexOf(src) < 0) throw routeErr("The provided value '" + src + "' is not a valid enum value of type RouterSourceEnum.");
        out.source = src;
      }
      return out;
    }
    class InstallEvent extends ExtendableEvent {
      addRoutes(rules) {
        var x;
        try { x = extend(this); } catch (e) { return Promise.reject(e); }
        if (!x.dispatching && x.pending === 0) return Promise.reject(new DOMException("Failed to execute 'addRoutes' on 'InstallEvent': The event is not active.", "InvalidStateError"));
        var list, before = routeCount;
        try {
          var seq = rules !== null && typeof rules === "object" && typeof rules[Symbol.iterator] === "function";
          list = (seq ? Array.from(rules) : [rules]).map(routeRule);
        } catch (e) {
          routeCount = before;
          return Promise.reject(e);
        }
        var p = op("addRoutes", { routes: list }).then(function () {});
        this.waitUntil(p);
        return p;
      }
    }
    var $$f = priv("fetch");
    class FetchEvent extends ExtendableEvent {
      constructor(type, init) {
        if (arguments.length < 2) throw new TypeError("Failed to construct 'FetchEvent': 2 arguments required, but only " + arguments.length + " present.");
        if (!init || !kit.isRequest(init.request)) throw new TypeError("Failed to construct 'FetchEvent': Failed to read the 'request' property from 'FetchEventInit': Required member is undefined.");
        super(type, init);
        var done;
        this[$$f] = { request: init.request, clientId: init.clientId === undefined ? "" : String(init.clientId),
          resultingClientId: init.resultingClientId === undefined ? "" : String(init.resultingClientId),
          replacesClientId: init.replacesClientId === undefined ? "" : String(init.replacesClientId),
          preload: init.preloadResponse !== undefined ? init.preloadResponse : Promise.resolve(undefined),
          handled: new Promise(function (res, rej) { done = { res: res, rej: rej }; }), done: done, responded: false, answer: null };
        this[$$f].handled.then(null, function () {});
      }
      get request() { return this[$$f].request; }
      get clientId() { return this[$$f].clientId; }
      get resultingClientId() { return this[$$f].resultingClientId; }
      get replacesClientId() { return this[$$f].replacesClientId; }
      get preloadResponse() { return this[$$f].preload; }
      get handled() { return this[$$f].handled; }
      respondWith(r) {
        var f = this[$$f], x = extend(this);
        if (!x.dispatching) throw new DOMException("Failed to execute 'respondWith' on 'FetchEvent': The event handler is already finished.", "InvalidStateError");
        if (f.responded) throw new DOMException("Failed to execute 'respondWith' on 'FetchEvent': The event has already been responded to.", "InvalidStateError");
        this.waitUntil(r);
        f.responded = true;
        this.stopPropagation();
        this.stopImmediatePropagation();
        f.answer = Promise.resolve(r);
      }
    }
    var $$m = priv("message"), isPort = host.messaging.isPort;
    // (who a message is from: a client, or a service worker)
    function sender(d) { return d.source ? client(d.source) : worker(d.worker); }
    class ExtendableMessageEvent extends ExtendableEvent {
      constructor(type, init) {
        super(type, init);
        init = init || {};
        var $ = { data: init.data === undefined ? null : init.data, lastEventId: init.lastEventId === undefined ? "" : String(init.lastEventId),
          origin: init.origin === undefined ? "" : String(init.origin) };
        function bad(k, why) { return new TypeError("Failed to construct 'ExtendableMessageEvent': Failed to read the '" + k + "' property from 'ExtendableMessageEventInit': " + why); }
        var ps = init.ports, src = init.source;
        if (ps === undefined) ps = [];
        else {
          if (ps === null || typeof ps !== "object" && typeof ps !== "function" || typeof ps[Symbol.iterator] !== "function") throw bad("ports", "The object must have a callable @@iterator property.");
          ps = Array.from(ps);
          if (!ps.every(isPort)) throw bad("ports", "Failed to convert value to 'MessagePort'.");
        }
        if (src === undefined || src === null) src = null;
        else if (!(src instanceof Client || src instanceof ServiceWorker || isPort(src))) throw bad("source", "The provided value is not of type '(Client or MessagePort or ServiceWorker)'.");
        $.ports = Object.freeze(ps);
        $.source = src;
        this[$$m] = $;
      }
      get data() { return this[$$m].data; }
      get origin() { return this[$$m].origin; }
      get lastEventId() { return this[$$m].lastEventId; }
      get source() { return this[$$m].source; }
      get ports() { return this[$$m].ports; }
    }
    var $$c = priv("cookies");
    class ExtendableCookieChangeEvent extends ExtendableEvent {
      constructor(type, init) {
        if (!arguments.length) throw new TypeError("Failed to construct 'ExtendableCookieChangeEvent': 1 argument required, but only 0 present.");
        super(type, init);
        try {
          this[$$c] = { changed: host.cookieItems(init && init.changed, "ExtendableCookieChangeEventInit", "changed"), deleted: host.cookieItems(init && init.deleted, "ExtendableCookieChangeEventInit", "deleted") };
        } catch (e) { throw e instanceof TypeError && e.message.indexOf("Failed to read") === 0 ? new TypeError("Failed to construct 'ExtendableCookieChangeEvent': " + e.message) : e; }
      }
      get changed() { return this[$$c].changed; }
      get deleted() { return this[$$c].deleted; }
    }
    [ExtendableEvent, InstallEvent, FetchEvent, ExtendableMessageEvent, ExtendableCookieChangeEvent].forEach(function (C) {
      Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
      expose(g, C);
    });

    // Clients
    var Clients = iface("Clients"), Client = iface("Client"), WindowClient = iface("WindowClient", Client);
    function client(d) {
      if (!d) return undefined;
      var c = Object.create((d.type === "window" ? WindowClient : Client).prototype);
      c[$$] = d;
      return c;
    }
    getters(Client.prototype, {
      id: function () { return self(this, Client).id; },
      url: function () { return self(this, Client).url; },
      type: function () { return self(this, Client).type; },
      frameType: function () { return self(this, Client).frameType; }
    });
    def(Client.prototype, "postMessage", function postMessage(message, transfer) {
      var s = self(this, Client);
      var m = host.messaging, tl = m.transferList(m.transferArg(transfer), null, m.transferOf(transfer));
      host.swPost("client", s.id, message, tl.objs, tl.ids);
      m.transferred(tl);
    });
    getters(WindowClient.prototype, {
      visibilityState: function () { return self(this, WindowClient).visibilityState; },
      focused: function () { return self(this, WindowClient).focused; },
      ancestorOrigins: function () { self(this, WindowClient); return Object.freeze([]); }
    });
    def(WindowClient.prototype, "focus", function focus() {
      return Promise.reject(new DOMException("Not allowed to focus a window.", "InvalidAccessError"));
    });
    def(WindowClient.prototype, "navigate", function navigate(url) {
      var s;
      try { s = self(this, WindowClient); } catch (e) { return Promise.reject(e); }
      var u;
      try { u = new URL(String(url), g.location.href).href; } catch (e) {
        return Promise.reject(new TypeError("Failed to execute 'navigate' on 'WindowClient': Cannot navigate to URL: " + String(url)));
      }
      return op("navigate", { url: s.id, scope: u }).then(function (r) { return r[0] ? client(r[0]) : null; });
    });
    var CLP = Clients.prototype, clients = Object.create(CLP);
    clients[$$] = {};
    def(CLP, "get", function get(id) {
      try { self(this, Clients); } catch (e) { return Promise.reject(e); }
      return op("getClient", { url: String(id) }).then(function (r) { return client(r[0]); });
    });
    def(CLP, "matchAll", function matchAll(options) {
      try { self(this, Clients); } catch (e) { return Promise.reject(e); }
      var o = options || {}, type = o.type === undefined ? "window" : String(o.type);
      if (["window", "worker", "sharedworker", "all"].indexOf(type) < 0) return Promise.reject(new TypeError("Failed to execute 'matchAll' on 'Clients': The provided value '" + type + "' is not a valid enum value of type ClientType."));
      return op("matchAll", { includeUncontrolled: !!o.includeUncontrolled, type: type }).then(function (r) { return Object.freeze(r[0].map(client)); });
    });
    def(CLP, "claim", function claim() {
      try { self(this, Clients); } catch (e) { return Promise.reject(e); }
      return op("claim").then(function () {});
    });
    def(CLP, "openWindow", function openWindow(url) {
      return Promise.reject(new DOMException("Not allowed to open a window.", "InvalidAccessError"));
    });
    expose(g, Clients);
    expose(g, Client);
    expose(g, WindowClient);

    // The global scope's own.
    var P = SWGS.prototype;
    getters(P, {
      clients: function () { return clients; },
      registration: function () { return reg; },
      serviceWorker: function () { return sw; }
    });
    def(P, "skipWaiting", function skipWaiting() { return op("skipWaiting").then(function () {}); });
    ["install", "activate", "fetch"].forEach(function (t) { onattr(P, t); });
    onattr(g, "cookiechange");
    if (!Object.getOwnPropertyDescriptor(P, "onmessage")) onattr(P, "message");
    if (!Object.getOwnPropertyDescriptor(P, "onmessageerror")) onattr(P, "messageerror");

    // dispatch: ev fired at the scope, then (once its waitUntil promises
    // have settled) done(failed).
    function dispatch(ev, done) {
      var x = ev[$$x];
      x.dispatching = true;
      try { host.fireTrusted(g, ev); } finally { x.dispatching = false; }
      (function settle() {
        if (x.pending === 0) { done(x.failed); return; }
        Promise.all(x.all.slice()).then(function () { Promise.resolve().then(settle); });
      })();
    }
    function finish(id, ok) { host.swOp("done", str({ id: id, ok: ok }), null, function () {}); }
    events.install = function (d) { dispatch(new InstallEvent("install"), function (failed) { finish(d.id, !failed); }); };
    events.activate = function (d) { dispatch(new ExtendableEvent("activate"), function (failed) { finish(d.id, !failed); }); };
    events.cookiechange = function (d) {
      dispatch(new ExtendableCookieChangeEvent("cookiechange", { changed: d.changed, deleted: d.deleted }), function (failed) { finish(d.id, !failed); });
    };
    events.message = function (d, body, data, ports) {
      var ev = new ExtendableMessageEvent("message", { data: data, origin: d.origin, source: sender(d), ports: ports || [] });
      dispatch(ev, function () { finish(d.id, true); });
    };
    events.messageerror = function (d) {
      dispatch(new ExtendableMessageEvent("messageerror", { origin: d.origin, source: sender(d) }), function () { finish(d.id, true); });
    };
    // pump gives the page the stream of an answer's body as it comes.
    var flows = new Map();
    function pump(stream, id) {
      var reader = stream.getReader();
      flows.set(id, reader);
      function end(why) { flows.delete(id); host.streamEnd(id, why); }
      (function next() {
        reader.read().then(function (r) {
          if (r.done) { end(""); return; }
          var v = r.value;
          if (v instanceof ArrayBuffer) v = new Uint8Array(v);
          if (!(v instanceof Uint8Array)) { end("TypeError: a chunk that isn't a Uint8Array"); reader.cancel().catch(function () {}); return; }
          host.streamGive(id, v.slice().buffer, next);
        }, function (e) { end(String(e && e.message || e || "failed")); });
      })();
    }
    events.unwanted = function (d) {
      var r = flows.get(d.stream);
      if (!r) return;
      flows.delete(d.stream);
      r.cancel(new DOMException("The user aborted a request.", "AbortError")).catch(function () {});
      host.streamEnd(d.stream, "");
    };
    events.fetch = function (d, body) {
      var q = kit.request(d.request, body);
      var ev = new FetchEvent("fetch", { request: q, clientId: d.clientId, resultingClientId: d.resultingClientId, cancelable: true,
        preloadResponse: d.preload ? preloadFor(d.request.nav).promise : undefined });
      var f = ev[$$f];
      function answer(a, buf) { host.swOp("respond", str(a), buf || null, function () {}); }
      function fail(why) {
        f.done.rej(new DOMException("The fetch was not handled: " + why, "NetworkError"));
        answer({ id: d.id, err: why });
      }
      var x = ev[$$x];
      x.dispatching = true;
      try { host.fireTrusted(g, ev); } finally { x.dispatching = false; }
      if (!f.responded) {
        if (ev.defaultPrevented) { fail("the fetch event's default was prevented"); return; }
        f.done.res(undefined);
        answer({ id: d.id, ok: false });
        return;
      }
      f.answer.then(function (r) {
        if (!kit.isResponse(r)) throw new TypeError("an object that was not a Response was passed to respondWith()");
        if (kit.used(r)) throw new TypeError("a Response whose \"bodyUsed\" is \"true\" cannot be used to respond to a request");
        var m = kit.responseMeta(r);
        if (m.type === "error") throw new TypeError("a Response whose \"type\" is \"error\" cannot be used to respond to a request");
        if (m.type === "opaque" && d.request.mode !== "no-cors") throw new TypeError("a \"opaque\" type response was used for a request whose type is not no-cors");
        if (m.type === "opaqueredirect" && d.request.redirect !== "manual") throw new TypeError("a response whose \"type\" is \"opaqueredirect\" was used for a request whose redirect mode is not \"manual\"");
        if (m.type === "cors" && d.request.mode === "same-origin") throw new TypeError("a \"cors\" type response was used for a request whose mode is \"same-origin\"");
        if (m.redirected && d.request.redirect !== "follow") throw new TypeError("a redirected response was used for a request whose redirect mode is not \"follow\"");
        var st = kit.flow(r);
        if (st) {
          m.stream = host.streamOpen();
          pump(st, m.stream);
          f.done.res(undefined);
          answer({ id: d.id, ok: true, meta: m });
          return;
        }
        return kit.take(r).then(function (buf) {
          f.done.res(undefined);
          answer({ id: d.id, ok: true, meta: m }, buf);
        });
      }).then(null, function (e) {
        var why = e && e.message ? e.message : String(e);
        g.console && g.console.error && g.console.error("The FetchEvent for \"" + d.request.url + "\" resulted in a network error response: " + why);
        fail(why);
      });
    };
  };
})(globalThis);
