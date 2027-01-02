// The Pointer Lock API (Element's requestPointerLock, Document's
// exitPointerLock and pointerLockElement, and ShadowRoot's) and the
// Screen Wake Lock API (navigator.wakeLock). The work is pointerlock.go's:
// host.plRequest(element, raw, done): done(name, message) is told of a
// failure, done() of the lock; host.plExit(document);
// host.plElement(document); host.wakeAllowed() is why the page can't keep
// the screen on, or ""; host.wakeSet(n), how many locks it has.
// Run after the interfaces, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.Element || !g.Document) return;
  var EP = g.Element.prototype, DP = g.Document.prototype, SP = g.ShadowRoot.prototype, P = g.Promise, DOMException = g.DOMException;
  var getRoot = g.Node.prototype.getRootNode, nodeType = Object.getOwnPropertyDescriptor(g.Node.prototype, "nodeType").get;
  function def(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function get(o, name, f, set) {
    Object.defineProperty(f, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: f, set: set, configurable: true, enumerable: true });
  }
  function kind(x) { try { return host.isNode(x) ? nodeType.call(x) : 0; } catch (e) { return 0; } }

  def(EP, "requestPointerLock", { requestPointerLock(options) {
    var el = this;
    if (kind(el) !== 1) return P.reject(new TypeError("Illegal invocation"));
    options = arguments[0];
    if (options !== undefined && options !== null && typeof options !== "object" && typeof options !== "function")
      return P.reject(new TypeError("Failed to execute 'requestPointerLock' on 'Element': The provided value is not of type 'PointerLockOptions'."));
    var raw = !!(options && options.unadjustedMovement);
    return new P(function (res, rej) {
      host.plRequest(el, raw, function (name, m) { if (name) rej(new DOMException(m, name)); else res(); });
    });
  } }.requestPointerLock);
  Object.defineProperty(EP.requestPointerLock, "length", { value: 0 });
  def(DP, "exitPointerLock", { exitPointerLock() {
    if (kind(this) !== 9) throw new TypeError("Illegal invocation");
    host.plExit(this);
  } }.exitPointerLock);
  // (retargeted against o, a document or a shadow root: null unless it's
  // in o's tree)
  function element(o) {
    var k = kind(o), doc = k === 9 ? o : k === 11 ? o.ownerDocument : null;
    if (!doc) throw new TypeError("Illegal invocation");
    var el = host.plElement(doc);
    while (el) {
      var r = getRoot.call(el);
      if (r === o) return el;
      el = kind(r) === 11 ? r.host : null;
    }
    return null;
  }
  get(DP, "pointerLockElement", function () { return element(this); });
  get(SP, "pointerLockElement", function () { return element(this); });

  // ------------------------------------------------ screen wake lock --
  var nav = g.navigator;
  if (!g.isSecureContext || !nav || !g.EventTarget) return;
  var dispatch = g.EventTarget.prototype.dispatchEvent, listen = g.EventTarget.prototype.addEventListener, Event = g.Event, micro = g.queueMicrotask;
  var inactive = "The document is not active";
  var make = {}, st = new WeakMap(), live = new Set();
  var WakeLock = class WakeLock { constructor(t) { if (t !== make) throw new TypeError("Illegal constructor"); } };
  var WakeLockSentinel = class WakeLockSentinel extends g.EventTarget {
    constructor(t) { if (t !== make) throw new TypeError("Illegal constructor"); super(); st.set(this, { released: false, on: null }); }
  };
  function of(s) { var x = st.get(s); if (!x) throw new TypeError("Illegal invocation"); return x; }
  function release(s) {
    var x = of(s);
    if (x.released) return;
    x.released = true;
    live.delete(s);
    host.wakeSet(live.size);
    dispatch.call(s, new Event("release"));
  }
  get(WakeLockSentinel.prototype, "released", function () { return of(this).released; });
  get(WakeLockSentinel.prototype, "type", function () { of(this); return "screen"; });
  get(WakeLockSentinel.prototype, "onrelease", function () { return of(this).on; }, function (f) {
    var x = of(this), me = this;
    if (x.on === null && !x.hook) listen.call(me, "release", x.hook = function (ev) { if (typeof x.on === "function") x.on.call(me, ev); });
    x.on = typeof f === "function" || f && typeof f === "object" ? f : null;
  });
  def(WakeLockSentinel.prototype, "release", { release() {
    if (!st.has(this)) return P.reject(new TypeError("Illegal invocation"));
    release(this);
    return P.resolve();
  } }.release);
  def(WakeLock.prototype, "request", { request(type) {
    if (this !== wl) return P.reject(new TypeError("Illegal invocation"));
    type = arguments[0] === undefined ? "screen" : String(arguments[0]);
    if (type !== "screen") return P.reject(new TypeError("Failed to execute 'request' on 'WakeLock': The provided value '" + type + "' is not a valid enum value of type WakeLockType."));
    var bad = host.wakeAllowed(true);
    if (bad) return P.reject(new DOMException("Failed to execute 'request' on 'WakeLock': " + bad, bad === inactive ? "InvalidStateError" : "NotAllowedError"));
    return new P(function (res, rej) {
      micro(function () {
        var bad = host.wakeAllowed();
        if (bad) return rej(new DOMException(bad, bad === inactive ? "AbortError" : "NotAllowedError"));
        var s = new WakeLockSentinel(make);
        live.add(s);
        host.wakeSet(live.size);
        res(s);
      });
    });
  } }.request);
  Object.defineProperty(WakeLock.prototype.request, "length", { value: 0 });
  [WakeLock, WakeLockSentinel].forEach(function (C) {
    delete C.prototype.constructor; // (WebIDL's comes last)
    Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    Object.defineProperty(C, "length", { value: 0 });
    Object.defineProperty(g, C.name, { value: C, writable: true, configurable: true });
  });
  var wl = new WakeLock(make);
  get(g.Navigator.prototype, "wakeLock", function () { if (this !== nav) throw new TypeError("Illegal invocation"); return wl; });
  // (a page that's hidden loses them)
  g.document.addEventListener("visibilitychange", function () { if (g.document.hidden) Array.from(live).forEach(release); });
})(this);
