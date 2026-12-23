// What navigator says of the device: deviceMemory, navigator.storage
// (StorageManager: the origin's quota and usage) and navigator.connection
// (NetworkInformation: the network's quality, as the engine estimates it
// from what it fetches). Run after the prelude, in windows and workers
// (whose navigator is made from a window's).
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var nav = g.navigator, Promise = g.Promise;
  if (!nav) return;

  function def(o, name, v) {
    if (typeof v === "function" && !v.name) Object.defineProperty(v, "name", { value: name, configurable: true });
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }
  function illegal(name) {
    return { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
  }
  // (A read-only attribute of navigator's: made a getter with the others.)
  function attr(name, v) { Object.defineProperty(nav, name, { value: v, configurable: true, enumerable: true }); }
  function getters(P, map) {
    Object.keys(map).forEach(function (k) {
      Object.defineProperty(P, k, { get: { ["get " + k]: map[k] }["get " + k], enumerable: true, configurable: true });
    });
  }

  attr("appCodeName", "Mozilla");
  var mem = host.devMemory();
  if (mem > 0) attr("deviceMemory", mem);

  // ------------------------------------------------- StorageManager --
  if (g.isSecureContext) {
    var StorageManager = illegal("StorageManager");
    var SP = StorageManager.prototype;
    def(SP, "estimate", function estimate() {
      if (this !== storage) return Promise.reject(new TypeError("Illegal invocation"));
      var q = host.devStorage(), details = {};
      if (q[1] > 0) details.indexedDB = q[1];
      if (q[2] > 0) details.fileSystem = q[2];
      return Promise.resolve({ quota: q[0], usage: q[1] + q[2], usageDetails: details });
    });
    // (Kept as best effort: what's kept may go if the disk fills.)
    def(SP, "persisted", function persisted() { return Promise.resolve(false); });
    if (g.document) def(SP, "persist", function persist() { return Promise.resolve(false); });
    def(g, "StorageManager", StorageManager);
    var storage = Object.create(SP);
    attr("storage", storage);
  }

  // ------------------------------------------------------- Web Locks --
  // navigator.locks: named locks, exclusive or shared, granted in the
  // order asked for, each held until its callback's promise settles.
  // (One manager per agent: same-origin documents and workers don't
  // share them yet.)
  if (g.isSecureContext) {
    var LockManager = illegal("LockManager"), Lock = illegal("Lock");
    var LMP = LockManager.prototype, LP = Lock.prototype;
    var lockInfo = new WeakMap(); // Lock -> {name, mode}
    getters(LP, {
      name: function () { var i = lockInfo.get(this); if (!i) throw new TypeError("Illegal invocation"); return i.name; },
      mode: function () { var i = lockInfo.get(this); if (!i) throw new TypeError("Illegal invocation"); return i.mode; }
    });
    Object.defineProperty(LP, Symbol.toStringTag, { value: "Lock", configurable: true });
    Object.defineProperty(LMP, Symbol.toStringTag, { value: "LockManager", configurable: true });
    var held = [], queue = []; // requests: {name, mode, cb, resolve, reject, lock, released, signal}
    var clientId = (g.crypto && g.crypto.randomUUID) ? g.crypto.randomUUID() : String(Math.random()).slice(2);
    function err(what, name, msg) { return new DOMException("Failed to execute '" + what + "' on 'LockManager': " + msg, name); }
    function grantable(r) {
      for (var i = 0; i < held.length; i++) if (held[i].name === r.name && (r.mode === "exclusive" || held[i].mode === "exclusive")) return false;
      for (var j = 0; j < queue.length && queue[j] !== r; j++) if (queue[j].name === r.name) return false;
      return true;
    }
    function release(r) {
      var i = held.indexOf(r);
      if (i >= 0) held.splice(i, 1);
      process();
    }
    function grant(r) {
      var lock = Object.create(LP);
      lockInfo.set(lock, { name: r.name, mode: r.mode });
      r.lock = lock;
      held.push(r);
      // the callback runs a task later; the lock's held until what it
      // returns settles
      g.setTimeout(function () {
        if (r.stolen) return;
        var v;
        try { v = r.cb(lock); } catch (e) { release(r); r.reject(e); return; }
        Promise.resolve(v).then(function (x) { if (!r.stolen) { release(r); r.resolve(x); } },
          function (e) { if (!r.stolen) { release(r); r.reject(e); } });
      }, 0);
    }
    function process() {
      for (var i = 0; i < queue.length; ) {
        var r = queue[i];
        if (grantable(r)) { queue.splice(i, 1); grant(r); }
        else i++;
      }
    }
    def(LMP, "request", function request(name, options, cb) {
      if (this !== locks) return Promise.reject(new TypeError("Illegal invocation"));
      if (arguments.length < 2) return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': 2 arguments required, but only " + arguments.length + " present."));
      if (cb === undefined) { cb = options; options = {}; }
      if (typeof cb !== "function") return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': parameter 3 is not of type 'Function'."));
      options = options == null ? {} : options;
      name = String(name);
      var mode = options.mode === undefined ? "exclusive" : String(options.mode);
      if (mode !== "exclusive" && mode !== "shared") return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': Failed to read the 'mode' property from 'LockOptions': The provided value '" + mode + "' is not a valid enum value of type LockMode."));
      var ifAvailable = !!options.ifAvailable, steal = !!options.steal, signal = options.signal;
      if (name.charAt(0) === "-") return Promise.reject(err("request", "NotSupportedError", "Names cannot start with '-'."));
      if (steal && ifAvailable) return Promise.reject(err("request", "NotSupportedError", "The 'steal' and 'ifAvailable' options cannot be used together."));
      if (steal && mode !== "exclusive") return Promise.reject(err("request", "NotSupportedError", "The 'steal' option may only be used with 'exclusive' locks."));
      if (signal != null && (steal || ifAvailable)) return Promise.reject(err("request", "NotSupportedError", "The 'signal' option may not be used with the 'steal' or 'ifAvailable' options."));
      if (signal != null && !host.abort.of(signal)) return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': Failed to read the 'signal' property from 'LockOptions': Failed to convert value to 'AbortSignal'."));
      if (signal != null && signal.aborted) return Promise.reject(signal.reason);
      return new Promise(function (resolve, reject) {
        var r = { name: name, mode: mode, cb: cb, resolve: resolve, reject: reject };
        if (steal) {
          held.filter(function (h) { return h.name === name; }).forEach(function (h) {
            h.stolen = true;
            held.splice(held.indexOf(h), 1);
            h.reject(new DOMException("Lock broken by another request with the 'steal' option.", "AbortError"));
          });
          grant(r);
          return;
        }
        queue.push(r);
        if (ifAvailable && !grantable(r)) {
          queue.splice(queue.indexOf(r), 1);
          g.setTimeout(function () {
            var v;
            try { v = cb(null); } catch (e) { reject(e); return; }
            Promise.resolve(v).then(resolve, reject);
          }, 0);
          return;
        }
        if (signal != null) host.abort.on(signal, function () {
          var i = queue.indexOf(r);
          if (i >= 0) { queue.splice(i, 1); reject(signal.reason); }
        });
        process();
      });
    });
    def(LMP, "query", function query() {
      if (this !== locks) return Promise.reject(new TypeError("Illegal invocation"));
      function info(r) { return { name: r.name, mode: r.mode, clientId: clientId }; }
      return Promise.resolve({ held: held.map(info), pending: queue.map(info) });
    });
    def(g, "LockManager", LockManager);
    def(g, "Lock", Lock);
    var locks = Object.create(LMP);
    attr("locks", locks);
  }

  // ---------------------------------------------- NetworkInformation --
  var ET = g.EventTarget;
  if (ET) {
    var NetworkInformation = illegal("NetworkInformation");
    NetworkInformation.prototype = Object.create(ET.prototype, {
      constructor: { value: NetworkInformation, writable: true, configurable: true }
    });
    Object.setPrototypeOf(NetworkInformation, ET);
    var NP = NetworkInformation.prototype;
    function now(self, i) {
      if (self !== conn) throw new TypeError("Illegal invocation");
      return host.devNet()[i];
    }
    getters(NP, {
      effectiveType: function () { return now(this, 2); },
      rtt: function () { return now(this, 0); },
      downlink: function () { return now(this, 1); },
      saveData: function () { now(this, 0); return false; }
    });
    var $$on = host.priv ? host.priv("onchange") : Symbol("onchange");
    Object.defineProperty(NP, "onchange", { configurable: true, enumerable: true,
      get: function onchange() { return this[$$on] || null; },
      set: function onchange(f) {
        if (this[$$on]) this.removeEventListener("change", this[$$on]);
        this[$$on] = typeof f === "function" ? f : null;
        if (this[$$on]) this.addEventListener("change", this[$$on]);
      } });
    def(g, "NetworkInformation", NetworkInformation);
    var conn = new ET();
    Object.setPrototypeOf(conn, NP);
    attr("connection", conn);
  }
})(globalThis);
