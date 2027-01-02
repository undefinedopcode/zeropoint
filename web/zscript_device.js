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
      var no = opaque("estimate");
      if (no) return no;
      var q = host.devStorage(), details = {};
      if (q[1] > 0) details.indexedDB = q[1];
      if (q[2] > 0) details.fileSystem = q[2];
      return Promise.resolve({ quota: q[0], usage: q[1] + q[2], usageDetails: details });
    });
    // (Kept as best effort: what's kept may go if the disk fills.)
    function opaque(what) { // (an origin of its own has no storage)
      return host.lockState() === "SecurityError" ? Promise.reject(new TypeError("Failed to execute '" + what + "' on 'StorageManager': The operation is not supported in this context.")) : null;
    }
    def(SP, "persisted", function persisted() { return this !== storage ? Promise.reject(new TypeError("Illegal invocation")) : opaque("persisted") || Promise.resolve(false); });
    if (!host.inWorker) def(SP, "persist", function persist() { return this !== storage ? Promise.reject(new TypeError("Illegal invocation")) : opaque("persist") || Promise.resolve(false); });
    def(g, "StorageManager", StorageManager);
    var storage = Object.create(SP);
    attr("storage", storage);
  }

  // ------------------------------------------------------- Web Locks --
  // navigator.locks: named locks, exclusive or shared, that the origin's
  // windows and workers share; who has which is the engine's to say
  // (zweblocks.go).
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
    var clientId = (g.crypto && g.crypto.randomUUID) ? g.crypto.randomUUID() : String(Math.random()).slice(2);
    function err(what, name, msg) { return new DOMException("Failed to execute '" + what + "' on 'LockManager': " + msg, name); }
    // wrong is why locks can't be used here, as a promise rejected (null: they can).
    function wrong(what) {
      var s = host.lockState();
      if (!s) return null;
      return Promise.reject(s === "SecurityError" ? new DOMException("Access to the Locks API is denied in this context.", s) : err(what, s, "The document is not active."));
    }
    // (a name may be no text, with half a character in it: the engine has
    // those by their units)
    function coded(s) { return s.isWellFormed() ? "s" + s : "u" + Array.from({ length: s.length }, function (_, i) { return s.charCodeAt(i).toString(16); }).join(); }
    function named(s) { return s.charAt(0) === "s" ? s.slice(1) : String.fromCharCode.apply(null, s.slice(1).split(",").map(function (x) { return parseInt(x, 16); })); }
    var asked = new Map(); // id -> {name, mode, cb, resolve, reject, given}
    host.lockTold(function (id, what) {
      var r = asked.get(id);
      if (!r) return;
      if (what === "stolen") {
        asked.delete(id);
        r.reject(new DOMException("Lock broken by another request with the 'steal' option.", "AbortError"));
        return;
      }
      var lock = null, v;
      r.given = true;
      if (what === "given") {
        lock = Object.create(LP);
        lockInfo.set(lock, { name: r.name, mode: r.mode });
      }
      function over(settle) {
        return function (x) {
          if (!asked.delete(id)) return; // (it was stolen)
          if (lock) host.lockDrop(id);
          settle(x);
        };
      }
      try { v = r.cb(lock); } catch (e) { over(r.reject)(e); return; }
      Promise.resolve(v).then(over(r.resolve), over(r.reject));
    });
    def(LMP, "request", function request(name, options, cb) {
      if (this !== locks) return Promise.reject(new TypeError("Illegal invocation"));
      if (arguments.length < 2) return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': 2 arguments required, but only " + arguments.length + " present."));
      if (cb === undefined) { cb = options; options = {}; }
      if (typeof cb !== "function") return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': parameter 3 is not of type 'Function'."));
      options = options == null ? {} : options;
      name = String(name);
      var mode = options.mode === undefined ? "exclusive" : String(options.mode);
      if (mode !== "exclusive" && mode !== "shared") return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': Failed to read the 'mode' property from 'LockOptions': The provided value '" + mode + "' is not a valid enum value of type LockMode."));
      var no = wrong("request");
      if (no) return no;
      var ifAvailable = !!options.ifAvailable, steal = !!options.steal, signal = options.signal;
      if (name.charAt(0) === "-") return Promise.reject(err("request", "NotSupportedError", "Names cannot start with '-'."));
      if (steal && ifAvailable) return Promise.reject(err("request", "NotSupportedError", "The 'steal' and 'ifAvailable' options cannot be used together."));
      if (steal && mode !== "exclusive") return Promise.reject(err("request", "NotSupportedError", "The 'steal' option may only be used with 'exclusive' locks."));
      if (signal != null && (steal || ifAvailable)) return Promise.reject(err("request", "NotSupportedError", "The 'signal' option may not be used with the 'steal' or 'ifAvailable' options."));
      if (signal != null && !host.abort.of(signal)) return Promise.reject(new TypeError("Failed to execute 'request' on 'LockManager': Failed to read the 'signal' property from 'LockOptions': Failed to convert value to 'AbortSignal'."));
      if (signal != null && signal.aborted) return Promise.reject(signal.reason);
      return new Promise(function (resolve, reject) {
        var r = { name: name, mode: mode, cb: cb, resolve: resolve, reject: reject, given: false };
        var id = host.lockAsk(coded(name), mode === "shared", steal ? "steal" : ifAvailable ? "now" : "", clientId);
        asked.set(id, r);
        if (signal != null) host.abort.on(signal, function () {
          if (r.given || !asked.delete(id)) return;
          host.lockDrop(id);
          reject(signal.reason);
        });
      });
    });
    def(LMP, "query", function query() {
      if (this !== locks) return Promise.reject(new TypeError("Illegal invocation"));
      var no = wrong("query");
      if (no) return no;
      return new Promise(function (resolve) {
        function info(l) { return { name: named(l[0]), mode: l[1], clientId: l[2] }; }
        host.lockList(function (held, pending) { resolve({ held: held.map(info), pending: pending.map(info) }); });
      });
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
