// The Async Clipboard API: Clipboard (navigator.clipboard) and
// ClipboardItem, as Chrome's are. Writing text is host.clipWrite(text),
// which writes only when the user's just pressed something in the page
// (clipboard.go); reading is refused (clipboard-read is denied). Run
// after the interfaces, in windows; [SecureContext], so only there.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.isSecureContext || !g.EventTarget || !g.Navigator) return;
  var EventTarget = g.EventTarget, DOMException = g.DOMException, Promise = g.Promise, Blob = g.Blob;

  function iface(name, f, parent) {
    Object.defineProperty(f, "name", { value: name, configurable: true });
    if (parent) {
      Object.setPrototypeOf(f.prototype, parent.prototype);
      Object.setPrototypeOf(f, parent);
    }
    Object.defineProperty(f.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(f, "prototype", { writable: false });
    Object.defineProperty(g, name, { value: f, writable: true, configurable: true, enumerable: false });
  }
  function def(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  // need: a promise method's missing arguments (bindings that return
  // promises reject theirs: the method checks)
  function need(n, m, iface) {
    if (n < 1) throw new TypeError("Failed to execute '" + m + "' on '" + iface + "': 1 argument required, but only " + n + " present.");
  }
  function notAllowed(msg) { return new DOMException(host.failMsg(msg), "NotAllowedError"); }

  // ------------------------------------------------------- ClipboardItem --
  var items = new WeakMap(); // ClipboardItem → { types, data: {type: string, Blob or promise} }
  function ClipboardItem(data, options) {
    if (!new.target) throw new TypeError("Failed to construct 'ClipboardItem': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (data === null || typeof data !== "object" && typeof data !== "function") throw new TypeError("Failed to construct 'ClipboardItem': The provided value is not of type '(record<DOMString, (Blob or DOMString or Promise<ClipboardItemData>)>)'.");
    var types = [], map = Object.create(null);
    Object.keys(data).forEach(function (k) {
      var v = data[k];
      types.push(k);
      map[k] = v instanceof Blob || (v !== null && typeof v === "object" && typeof v.then === "function") ? v : String(v);
    });
    if (!types.length) throw new TypeError("Failed to construct 'ClipboardItem': Empty dictionary argument");
    items.set(this, { types: types, data: map });
  }
  iface("ClipboardItem", ClipboardItem);
  function itemOf(o) {
    var s = items.get(o);
    if (!s) throw new TypeError("Illegal invocation");
    return s;
  }
  acc(ClipboardItem.prototype, "types", function () { return Object.freeze(itemOf(this).types.slice()); });
  def(ClipboardItem.prototype, "getType", function getType(type) {
    try {
      var s = itemOf(this);
      need(arguments.length, "getType", "ClipboardItem");
      type = String(type);
      if (!(type in s.data)) throw new DOMException(host.failMsg("The type was not found"), "NotFoundError");
    } catch (e) {
      return Promise.reject(e);
    }
    return Promise.resolve(s.data[type]).then(function (v) {
      return v instanceof Blob ? v : new Blob([String(v)], { type: type });
    });
  });
  // supports: the types Chrome writes (and web custom formats)
  var supported = ["text/plain", "text/html", "image/png", "image/svg+xml"];
  def(ClipboardItem, "supports", function supports(type) {
    type = String(type);
    if (supported.indexOf(type) >= 0) return true;
    return /^web [^\s\/;]+\/[^\s\/;]+$/.test(type);
  });

  // ----------------------------------------------------------- Clipboard --
  function Clipboard() { throw new TypeError("Illegal constructor"); }
  iface("Clipboard", Clipboard, EventTarget);
  var CP = Clipboard.prototype, $clip = host.priv("clipboard");
  var onSlot = host.priv("onclipboardchange");
  acc(CP, "onclipboardchange", function () { return this[onSlot] || null; }, function (f) {
    if (this[onSlot]) this.removeEventListener("clipboardchange", this[onSlot]);
    this[onSlot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
    if (this[onSlot]) this.addEventListener("clipboardchange", this[onSlot]);
  });
  // check: o is the Clipboard (a promise's rejection says which method,
  // unlike a throw's)
  function check(o, m) {
    if (o === null || typeof o !== "object" || !o[$clip]) throw new TypeError("Failed to execute '" + m + "' on 'Clipboard': Illegal invocation");
  }
  // (each settles in a promise: what goes wrong is its rejection)
  def(CP, "read", function read() {
    var self = this;
    return new Promise(function () { check(self, "read"); throw notAllowed("Read permission denied."); });
  });
  def(CP, "readText", function readText() {
    var self = this;
    return new Promise(function () { check(self, "readText"); throw notAllowed("Read permission denied."); });
  });
  def(CP, "write", function write(data) {
    var self = this, n = arguments.length;
    var p = new Promise(function (resolve) {
      check(self, "write");
      need(n, "write", "Clipboard");
      if (data === null || typeof data !== "object" || typeof data[Symbol.iterator] !== "function") throw new TypeError("The provided value cannot be converted to a sequence.");
      var list = Array.from(data);
      list.forEach(function (it) { if (!items.has(it)) throw new TypeError("Failed to convert value to 'ClipboardItem'."); });
      if (list.length > 1) throw notAllowed("Support for multiple ClipboardItems is not implemented.");
      if (!list.length) return resolve(null);
      var s = items.get(list[0]);
      // (what's not text can't be written here: the toolkit's clipboard
      // takes text)
      var bad = s.types.filter(function (t) { return t !== "text/plain"; })[0];
      var denied = notAllowed("Write permission denied."), unsupported = bad && notAllowed("Type " + bad + " not supported on write.");
      if (!host.clipAllowed()) throw denied; // (as Chrome: permission first)
      if (!("text/plain" in s.data)) throw unsupported;
      resolve(list[0].getType("text/plain").then(function (b) { return b.text(); }).then(function (t) {
        if (!host.clipWrite(t)) throw denied;
      }));
    });
    return p.then(function () {});
  });
  def(CP, "writeText", function writeText(data) {
    var self = this, n = arguments.length;
    return new Promise(function (resolve) {
      check(self, "writeText");
      need(n, "writeText", "Clipboard");
      if (!host.clipWrite(String(data))) throw notAllowed("Write permission denied.");
      resolve();
    });
  });

  // (constructor last among the prototypes' keys, as Chrome has them)
  [CP, ClipboardItem.prototype].forEach(function (p) {
    var c = p.constructor;
    delete p.constructor;
    Object.defineProperty(p, "constructor", { value: c, writable: true, configurable: true });
  });

  var clip = Object.create(CP);
  EventTarget.call(clip);
  Object.defineProperty(clip, $clip, { value: true });
  // (on Navigator.prototype if navigator's one, else on navigator)
  var N = g.navigator instanceof g.Navigator ? g.Navigator.prototype : g.navigator;
  acc(N, "clipboard", function () { return clip; });
})(globalThis);
