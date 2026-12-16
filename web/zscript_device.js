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
      return Promise.resolve({ quota: q[0], usage: q[1], usageDetails: details });
    });
    // (Kept as best effort: what's kept may go if the disk fills.)
    def(SP, "persisted", function persisted() { return Promise.resolve(false); });
    if (g.document) def(SP, "persist", function persist() { return Promise.resolve(false); });
    def(g, "StorageManager", StorageManager);
    var storage = Object.create(SP);
    attr("storage", storage);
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
