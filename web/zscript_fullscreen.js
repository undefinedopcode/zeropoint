// The Fullscreen API: Element's requestFullscreen, Document's
// exitFullscreen, fullscreenElement (and ShadowRoot's), fullscreenEnabled
// and fullscreen, and their webkit-prefixed names. The
// work is fullscreen.go's: host.fsRequest(element, done) and
// host.fsExit(document, done) return a TypeError's message if they fail at
// once, else call done in a later frame with "" or the message;
// host.fsElement(document), host.fsEnabled(document). Run after the
// interfaces, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.Element || !g.Document) return;
  var EP = g.Element.prototype, DP = g.Document.prototype, SP = g.ShadowRoot && g.ShadowRoot.prototype;
  var getRoot = g.Node.prototype.getRootNode, nodeType = Object.getOwnPropertyDescriptor(g.Node.prototype, "nodeType").get;
  var P = g.Promise;
  function def(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function get(o, name, f) {
    Object.defineProperty(f, "name", { value: "get " + name });
    Object.defineProperty(o, name, { get: f, configurable: true, enumerable: true });
  }
  function kind(x) { try { return host.isNode(x) ? nodeType.call(x) : 0; } catch (e) { return 0; } }
  function settle(res, rej) { return function (m) { if (m) rej(new TypeError(m)); else res(); }; }

  function request(el, options) {
    if (kind(el) !== 1) return P.reject(new TypeError("Illegal invocation"));
    if (options !== undefined && options !== null) {
      if (typeof options !== "object" && typeof options !== "function") return P.reject(new TypeError("Failed to execute 'requestFullscreen' on 'Element': The provided value is not of type 'FullscreenOptions'."));
      var ui = options.navigationUI;
      if (ui !== undefined && (ui = String(ui)) !== "auto" && ui !== "show" && ui !== "hide")
        return P.reject(new TypeError("Failed to execute 'requestFullscreen' on 'Element': Failed to read the 'navigationUI' property from 'FullscreenOptions': The provided value '" + ui + "' is not a valid enum value of type FullscreenNavigationUI."));
    }
    return new P(function (res, rej) {
      var m = host.fsRequest(el, settle(res, rej));
      if (m) rej(new TypeError(m));
    });
  }
  function exit(doc) {
    if (kind(doc) !== 9) return P.reject(new TypeError("Illegal invocation"));
    return new P(function (res, rej) {
      var m = host.fsExit(doc, settle(res, rej));
      if (m) rej(new TypeError(m));
    });
  }
  // fullscreenElement: the document's, retargeted against o (a document
  // or a shadow root): null unless it's in o's tree
  function element(o) {
    var k = kind(o), doc = k === 9 ? o : k === 11 ? o.ownerDocument : null;
    if (!doc) throw new TypeError("Illegal invocation");
    if (k === 11 && !o.host.isConnected) return null;
    var el = host.fsElement(doc);
    while (el) {
      var r = getRoot.call(el);
      if (r === o) return el;
      el = kind(r) === 11 ? r.host : null;
    }
    return null;
  }

  def(EP, "requestFullscreen", { requestFullscreen: function (options) { return request(this, options); } }.requestFullscreen);
  def(DP, "exitFullscreen", { exitFullscreen: function () { return exit(this); } }.exitFullscreen);
  get(DP, "fullscreenElement", function () { return element(this); });
  if (SP) get(SP, "fullscreenElement", function () { return element(this); });
  get(DP, "fullscreenEnabled", function () {
    if (kind(this) !== 9) throw new TypeError("Illegal invocation");
    return host.fsEnabled(this);
  });
  get(DP, "fullscreen", function () { return element(this) !== null; });

  // The old names, which give no promises.
  var quiet = function () {};
  ["webkitRequestFullscreen", "webkitRequestFullScreen"].forEach(function (k) {
    def(EP, k, { [k]() { if (kind(this) !== 1) throw new TypeError("Illegal invocation"); request(this).catch(quiet); } }[k]);
  });
  ["webkitExitFullscreen", "webkitCancelFullScreen"].forEach(function (k) {
    def(DP, k, { [k]() { if (kind(this) !== 9) throw new TypeError("Illegal invocation"); exit(this).catch(quiet); } }[k]);
  });
  get(DP, "webkitFullscreenElement", function () { return element(this); });
  get(DP, "webkitCurrentFullScreenElement", function () { return element(this); });
  get(DP, "webkitIsFullScreen", function () { return element(this) !== null; });
  get(DP, "webkitFullscreenEnabled", function () {
    if (kind(this) !== 9) throw new TypeError("Illegal invocation");
    return host.fsEnabled(this);
  });

})(this);
