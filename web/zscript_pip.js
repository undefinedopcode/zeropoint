// The Picture-in-Picture API (HTMLVideoElement's requestPictureInPicture,
// Document's pictureInPictureElement and exitPictureInPicture,
// PictureInPictureWindow, PictureInPictureEvent). The work, and host's
// operations, are pictureinpicture.go's. Run after the interfaces, in
// windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.HTMLVideoElement || !g.Document || !g.Event) return;
  var P = g.Promise, DOMException = g.DOMException, Event = g.Event, micro = g.queueMicrotask;
  var VP = g.HTMLVideoElement.prototype, DP = g.Document.prototype, SP = g.ShadowRoot.prototype, EP = g.Element.prototype;
  var getRoot = g.Node.prototype.getRootNode, nodeType = Object.getOwnPropertyDescriptor(g.Node.prototype, "nodeType").get;
  var hostOf = Object.getOwnPropertyDescriptor(SP, "host").get, connected = Object.getOwnPropertyDescriptor(g.Node.prototype, "isConnected").get;
  var dispatch = g.EventTarget.prototype.dispatchEvent, listen = g.EventTarget.prototype.addEventListener;
  var has = EP.hasAttribute, set = EP.setAttribute, rm = EP.removeAttribute, nameOf = Object.getOwnPropertyDescriptor(EP, "localName").get;
  function def(o, name, f, n) { Object.defineProperty(f, "length", { value: n || 0 }); Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function get(o, name, f, s) {
    Object.defineProperty(f, "name", { value: "get " + name });
    if (s) Object.defineProperty(s, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: f, set: s, configurable: true, enumerable: true });
  }
  function kind(x) { try { return host.isNode(x) ? nodeType.call(x) : 0; } catch (e) { return 0; } }
  function isVideo(x) { return kind(x) === 1 && x instanceof g.HTMLVideoElement && nameOf.call(x) === "video"; }
  function fault(s) { var i = s.indexOf("|"); return new DOMException(s.slice(i + 1), s.slice(0, i)); }

  var make = {}, wins = new WeakMap(), cur = null; // cur: { el, win }
  var PictureInPictureWindow = class PictureInPictureWindow extends g.EventTarget {
    constructor(t) {
      if (t !== make) throw new TypeError("Failed to construct 'PictureInPictureWindow': Illegal constructor");
      super();
      wins.set(this, { w: 0, h: 0, on: null, hook: null });
    }
  };
  function of(w) { var x = wins.get(w); if (!x) throw new TypeError("Illegal invocation"); return x; }
  get(PictureInPictureWindow.prototype, "width", function () { return of(this).w; });
  get(PictureInPictureWindow.prototype, "height", function () { return of(this).h; });
  get(PictureInPictureWindow.prototype, "onresize", function () { return of(this).on; }, function (f) {
    var x = of(this), me = this;
    if (!x.hook) listen.call(me, "resize", x.hook = function (ev) { if (typeof x.on === "function") x.on.call(me, ev); });
    x.on = typeof f === "function" || f && typeof f === "object" ? f : null;
  });
  var evs = new WeakMap();
  var PictureInPictureEvent = class PictureInPictureEvent extends Event {
    constructor(type, init) {
      var w = "Failed to construct 'PictureInPictureEvent': ";
      if (arguments.length < 2) throw new TypeError(w + "2 arguments required, but only " + arguments.length + " present.");
      if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError(w + "The provided value is not of type 'PictureInPictureEventInit'.");
      var win = init ? init.pictureInPictureWindow : undefined;
      if (win === undefined) throw new TypeError(w + "Failed to read the 'pictureInPictureWindow' property from 'PictureInPictureEventInit': Required member is undefined.");
      if (!wins.has(win)) throw new TypeError(w + "Failed to read the 'pictureInPictureWindow' property from 'PictureInPictureEventInit': Failed to convert value to 'PictureInPictureWindow'.");
      super(type, init);
      evs.set(this, win);
    }
  };
  get(PictureInPictureEvent.prototype, "pictureInPictureWindow", function () { var w = evs.get(this); if (!w) throw new TypeError("Illegal invocation"); return w; });

  function enter(el) {
    var size = host.pipEnter(el), win = new PictureInPictureWindow(make), x = wins.get(win);
    x.w = size[0];
    x.h = size[1];
    cur = { el: el, win: win };
    dispatch.call(el, new PictureInPictureEvent("enterpictureinpicture", { bubbles: true, pictureInPictureWindow: win }));
    return win;
  }
  host.pipHook(function (what, el, w, h) {
    if (what === "enter") { enter(el); return; }
    if (!cur || cur.el !== el) return;
    var win = cur.win, x = wins.get(win);
    if (what === "resize") {
      x.w = w;
      x.h = h;
      dispatch.call(win, new Event("resize"));
      return;
    }
    cur = null;
    x.w = x.h = 0;
    if (what === "leave") dispatch.call(el, new PictureInPictureEvent("leavepictureinpicture", { bubbles: true, pictureInPictureWindow: win }));
  });

  def(VP, "requestPictureInPicture", { requestPictureInPicture() {
    var el = this;
    if (!isVideo(el)) return P.reject(new TypeError("Failed to execute 'requestPictureInPicture' on 'HTMLVideoElement': Illegal invocation"));
    if (cur && cur.el === el) return P.resolve(cur.win);
    var w = "Failed to execute 'requestPictureInPicture' on 'HTMLVideoElement': ";
    var bad = host.pipCheck(el, true);
    if (bad) return P.reject(fault(bad.replace("|", "|" + w)));
    return new P(function (res, rej) {
      micro(function () {
        if (cur && cur.el === el) return res(cur.win);
        // (the press that let it has been used up)
        var bad = has.call(el, "disablepictureinpicture") ? 'InvalidStateError|"disablePictureInPicture" attribute is present.' : host.pipCheck(el, false);
        if (bad) return rej(fault(bad));
        res(enter(el));
      });
    });
  } }.requestPictureInPicture);
  get(VP, "disablePictureInPicture", function () { if (!isVideo(this)) throw new TypeError("Illegal invocation"); return has.call(this, "disablepictureinpicture"); }, function (v) {
    if (!isVideo(this)) throw new TypeError("Illegal invocation");
    if (v) set.call(this, "disablepictureinpicture", ""); else rm.call(this, "disablepictureinpicture");
  });
  get(DP, "pictureInPictureEnabled", function () { if (kind(this) !== 9) throw new TypeError("Illegal invocation"); return host.pipEnabled(); });
  def(DP, "exitPictureInPicture", { exitPictureInPicture() {
    if (kind(this) !== 9) return P.reject(new TypeError("Failed to execute 'exitPictureInPicture' on 'Document': Illegal invocation"));
    if (host.pipElement(this) === null) return P.reject(new DOMException("Failed to execute 'exitPictureInPicture' on 'Document': There is no Picture-in-Picture element in this document.", "InvalidStateError"));
    return new P(function (res) { micro(function () { host.pipLeave(); res(); }); });
  } }.exitPictureInPicture);
  // (retargeted: a video in a shadow tree is its host's, to those outside)
  get(DP, "pictureInPictureElement", function () {
    if (kind(this) !== 9) throw new TypeError("Illegal invocation");
    for (var el = host.pipElement(this); el;) {
      var r = getRoot.call(el);
      if (kind(r) !== 11 || !(r instanceof g.ShadowRoot)) return el;
      el = hostOf.call(r);
    }
    return null;
  });
  get(SP, "pictureInPictureElement", function () {
    if (kind(this) !== 11) throw new TypeError("Illegal invocation");
    if (!connected.call(hostOf.call(this))) return null;
    for (var el = host.pipElement(this.ownerDocument); el;) {
      var r = getRoot.call(el);
      if (r === this) return el;
      el = kind(r) === 11 && r instanceof g.ShadowRoot ? hostOf.call(r) : null;
    }
    return null;
  });

  [[PictureInPictureWindow, 0], [PictureInPictureEvent, 2]].forEach(function (c) {
    var C = c[0];
    delete C.prototype.constructor; // (WebIDL's comes last)
    Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    Object.defineProperty(C, "length", { value: c[1] });
    Object.defineProperty(g, C.name, { value: C, writable: true, configurable: true });
  });
})(this);
