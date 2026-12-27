// Small members of the DOM's interfaces Chrome has, made of what's here
// already (zmembers.go has those that need the engine).
(function (g) {
  "use strict";
  delete g.__host;
  var gopd = Object.getOwnPropertyDescriptor, proto = function (n) { return g[n] && g[n].prototype; };
  function fn(P, f) { if (P) Object.defineProperty(P, f.name, { value: f, writable: true, configurable: true, enumerable: true }); }
  // attrs gives P the accessors of the object src.
  function attrs(P, src) { if (P) Object.getOwnPropertyNames(src).forEach(function (k) { Object.defineProperty(P, k, gopd(src, k)); }); }
  // brand makes sure this is a C.
  function brand(o, C) { if (!(o instanceof C)) throw new TypeError("Illegal invocation"); return o; }
  function reflect(P, C, prop, attr, bool) {
    attrs(P, bool ? {
      get [prop]() { return brand(this, C).hasAttribute(attr); },
      set [prop](v) { brand(this, C).toggleAttribute(attr, !!v); },
    } : {
      get [prop]() { return brand(this, C).getAttribute(attr) || ""; },
      set [prop](v) { brand(this, C).setAttribute(attr, v); },
    });
  }

  // Iterable by index; and the names with() doesn't see.
  var values = Array.prototype.values;
  ["HTMLFormControlsCollection", "HTMLFormElement", "HTMLOptionsCollection", "HTMLSelectElement", "RadioNodeList",
    "SVGLengthList", "SVGNumberList", "SVGPointList", "SVGStringList", "SVGTransformList", "DataTransferItemList", "CSSKeyframesRule"].forEach(function (n) {
    if (g[n]) Object.defineProperty(g[n].prototype, Symbol.iterator, { value: values, writable: true, configurable: true });
  });
  var child = ["after", "before", "remove", "replaceWith"], parent = ["append", "prepend", "replaceChildren"];
  [["Element", child.concat(parent, "slot")], ["CharacterData", child], ["DocumentType", child], ["Document", parent.concat("fullscreen")], ["DocumentFragment", parent]].forEach(function (p) {
    if (!g[p[0]]) return;
    var o = Object.create(null);
    p[1].sort().forEach(function (k) { o[k] = true; });
    Object.defineProperty(g[p[0]].prototype, Symbol.unscopables, { value: o, configurable: true });
  });

  // ------------------------------------------------------------ Document --
  var DP = proto("Document"), D = g.Document;
  if (!DP) return;
  fn(DP, function captureEvents() {});
  fn(DP, function releaseEvents() {});
  fn(DP, function clear() {});
  attrs(DP, {
    get prerendering() { brand(this, D); return false; },
    get wasDiscarded() { brand(this, D); return false; },
    get webkitHidden() { return brand(this, D).hidden; },
    get webkitVisibilityState() { return brand(this, D).visibilityState; },
  });

  // ------------------------------------------------------------ elements --
  var HP = proto("HTMLElement"), H = g.HTMLElement;
  reflect(HP, H, "autofocus", "autofocus", true);
  attrs(HP, {
    get autocapitalize() {
      var v = (brand(this, H).getAttribute("autocapitalize") || "").toLowerCase();
      if (!v && this.form && this.tagName !== "FORM") return this.form.autocapitalize;
      return v === "" ? "" : v === "off" || v === "none" ? "none" : v === "words" || v === "characters" ? v : "sentences";
    },
    set autocapitalize(v) { brand(this, H).setAttribute("autocapitalize", v); },
    get autocorrect() { return (brand(this, H).getAttribute("autocorrect") || "").toLowerCase() !== "off"; },
    set autocorrect(v) { brand(this, H).setAttribute("autocorrect", v ? "on" : "off"); },
    get virtualKeyboardPolicy() { var v = (brand(this, H).getAttribute("virtualkeyboardpolicy") || "").toLowerCase(); return v === "auto" || v === "manual" ? v : ""; },
    set virtualKeyboardPolicy(v) { brand(this, H).setAttribute("virtualkeyboardpolicy", v); },
  });
  ["SVGElement", "MathMLElement"].forEach(function (n) {
    var P = proto(n);
    if (P) ["focus", "blur", "tabIndex", "nonce", "autofocus"].forEach(function (k) { if (!gopd(P, k)) Object.defineProperty(P, k, gopd(HP, k)); });
    if (P) reflect(P, g[n], "autofocus", "autofocus", true);
  });
  var SC = proto("HTMLScriptElement");
  if (SC) [["innerText", HP], ["textContent", proto("Node")]].forEach(function (k) { if (gopd(k[1], k[0])) Object.defineProperty(SC, k[0], gopd(k[1], k[0])); });
  ["HTMLAnchorElement", "HTMLAreaElement"].forEach(function (n) { if (g[n]) fn(g[n].prototype, { toString() { return brand(this, g[n]).href; } }.toString); });
  if (g.HTMLMarqueeElement) (function (M) {
    attrs(M.prototype, {
      get loop() { var v = parseInt(brand(this, M).getAttribute("loop"), 10); return v > 0 ? v : -1; },
      set loop(v) {
        v = Number(v) | 0;
        if (v <= 0 && v !== -1) throw new g.DOMException("Failed to set the 'loop' property on 'HTMLMarqueeElement': The provided value (" + v + ") is neither positive nor -1.", "IndexSizeError");
        brand(this, M).setAttribute("loop", v);
      },
    });
    fn(M.prototype, function start() { brand(this, M); });
    fn(M.prototype, function stop() { brand(this, M); });
  })(g.HTMLMarqueeElement);
  // (nothing's in a frame, an object or an embed but pictures and players)
  ["HTMLFrameElement", "HTMLObjectElement"].forEach(function (n) {
    if (g[n]) attrs(g[n].prototype, { get contentDocument() { brand(this, g[n]); return null; }, get contentWindow() { brand(this, g[n]); return null; } });
  });
  ["HTMLObjectElement", "HTMLEmbedElement"].forEach(function (n) { if (g[n]) fn(g[n].prototype, { getSVGDocument() { brand(this, g[n]); return null; } }.getSVGDocument); });
  ["HTMLObjectElement", "HTMLOutputElement", "HTMLFieldSetElement"].forEach(function (n) {
    if (g[n] && !gopd(g[n].prototype, "validationMessage")) attrs(g[n].prototype, { get validationMessage() { brand(this, g[n]); return ""; } });
  });
  // The media elements' attributes are HTMLMediaElement's.
  var MP = proto("HTMLMediaElement"), AP = proto("HTMLAudioElement"), VP = proto("HTMLVideoElement");
  if (MP && AP && VP) {
    ["src", "crossOrigin", "autoplay", "loop", "controls", "defaultMuted", "controlsList", "disableRemotePlayback", "loading"].forEach(function (k) {
      var d = gopd(AP, k);
      if (!d) return;
      if (!gopd(MP, k)) Object.defineProperty(MP, k, d);
      delete AP[k];
      delete VP[k];
    });
    attrs(VP, {
      get webkitDecodedFrameCount() { brand(this, g.HTMLVideoElement); return 0; },
      get webkitDroppedFrameCount() { brand(this, g.HTMLVideoElement); return 0; },
    });
    attrs(MP, {
      get webkitAudioDecodedByteCount() { brand(this, g.HTMLMediaElement); return 0; },
      get webkitVideoDecodedByteCount() { brand(this, g.HTMLMediaElement); return 0; },
    });
  }

  // -------------------------------------------------------- shadow roots --
  var SR = g.ShadowRoot, SP = SR && SR.prototype;
  if (SR) {
    fn(SP, { getAnimations() {
      var out = [];
      brand(this, SR).querySelectorAll("*").forEach(function (el) { out.push.apply(out, el.getAnimations()); });
      return out;
    } }.getAnimations);
    fn(SP, { getSelection() { brand(this, SR); return g.getSelection(); } }.getSelection);
  }

  // ----------------------------------------------------------- navigator --
  var NP = proto("Navigator"), nav = g.navigator;
  if (NP) {
    fn(NP, { vibrate(pattern) {
      if (this !== nav) throw new TypeError("Illegal invocation");
      if (!arguments.length) throw new TypeError("Failed to execute 'vibrate' on 'Navigator': 1 argument required, but only 0 present.");
      return !!(nav.userActivation && nav.userActivation.hasBeenActive); // (there's nothing to shake)
    } }.vibrate);
    attrs(NP, { get globalPrivacyControl() { if (this !== nav) throw new TypeError("Illegal invocation"); return false; } });
    if (nav.mediaDevices) ["getUserMedia", "webkitGetUserMedia"].forEach(function (k) {
      fn(NP, { [k](constraints, successCallback, errorCallback) {
        if (this !== nav) throw new TypeError("Illegal invocation");
        if (arguments.length < 3) throw new TypeError("Failed to execute '" + k + "' on 'Navigator': 3 arguments required, but only " + arguments.length + " present.");
        nav.mediaDevices.getUserMedia(constraints).then(function (s) { successCallback(s); }, function (e) { errorCallback(e); });
      } }[k]);
    });
  }

  // -------------------------------------------------------------- window --
  // A page can't move or size a window it didn't open.
  fn(g, function captureEvents() {});
  fn(g, function releaseEvents() {});
  fn(g, function moveBy(x, y) {});
  fn(g, function moveTo(x, y) {});
  fn(g, function resizeBy(x, y) {});
  fn(g, function resizeTo(width, height) {});
  var raf = g.requestAnimationFrame, caf = g.cancelAnimationFrame;
  if (raf) fn(g, function webkitRequestAnimationFrame(callback) { return raf.call(g, callback); });
  if (caf) fn(g, function webkitCancelAnimationFrame(id) { caf.call(g, id); });
  attrs(g, { get offscreenBuffering() { return true; }, set offscreenBuffering(v) { Object.defineProperty(g, "offscreenBuffering", { value: v, writable: true, enumerable: true, configurable: true }); } });
  Object.defineProperty(g, "offscreenBuffering", { enumerable: false });
  var status = "";
  attrs(g, { get status() { return status; }, set status(v) { status = String(v); } });
  if (!("originAgentCluster" in g)) attrs(g, { get originAgentCluster() { return !!g.isSecureContext && g.location.protocol === "https:"; } });
  class StyleMedia {
    constructor(token) { if (token !== values) throw new TypeError("Illegal constructor"); }
    get type() { brand(this, StyleMedia); return "screen"; }
    matchMedium(mediaquery) { brand(this, StyleMedia); return g.matchMedia(mediaquery === undefined ? "" : mediaquery).matches; }
  }
  Object.defineProperty(StyleMedia.prototype, Symbol.toStringTag, { value: "StyleMedia", configurable: true });
  ["type", "matchMedium"].forEach(function (k) { Object.defineProperty(StyleMedia.prototype, k, { enumerable: true }); });
  var media = new StyleMedia(values);
  attrs(g, { get styleMedia() { return media; } });
  // find selects the next text (after what's selected) that is string.
  fn(g, { find(string, caseSensitive, backwards, wrap) {
    var want = string === undefined ? "" : String(string), sel = g.getSelection();
    if (!want || !sel || !g.document.body) return false;
    var nodes = [], text = "", n;
    var w = g.document.createTreeWalker(g.document.body, 4, function (t) {
      var p = t.parentElement;
      return p && !/^(SCRIPT|STYLE|NOSCRIPT|TEMPLATE)$/.test(p.tagName) && p.checkVisibility({ visibilityProperty: true }) ? 1 : 2;
    });
    while ((n = w.nextNode())) { nodes.push([n, text.length]); text += n.data; }
    if (!caseSensitive) { // (kept the same length, for the places)
      var low = text.toLowerCase();
      if (low.length === text.length) { text = low; want = want.toLowerCase(); }
    }
    // offsetOf is where a boundary point is in text.
    function offsetOf(node, off) {
      var r = g.document.createRange(), at = 0;
      r.setStart(node, off);
      for (var i = 0; i < nodes.length; i++) {
        if (nodes[i][0] === node) return nodes[i][1] + off;
        if (r.comparePoint(nodes[i][0], 0) >= 0) break;
        at = nodes[i][1] + nodes[i][0].length;
      }
      return at;
    }
    var at = -1;
    if (sel.rangeCount) {
      var r = sel.getRangeAt(0);
      at = backwards ? offsetOf(r.startContainer, r.startOffset) - want.length : offsetOf(r.endContainer, r.endOffset);
    }
    var i = backwards ? (sel.rangeCount && at < 0 ? -1 : text.lastIndexOf(want, sel.rangeCount ? at : Infinity)) : text.indexOf(want, Math.max(0, at));
    if (i < 0 && wrap) i = backwards ? text.lastIndexOf(want) : text.indexOf(want);
    if (i < 0) return false;
    function place(at, end) {
      for (var j = nodes.length - 1; j >= 0; j--) if (nodes[j][1] < at || !end && nodes[j][1] === at && nodes[j][0].length) return [nodes[j][0], at - nodes[j][1]];
      return [nodes[0][0], 0];
    }
    var a = place(i, false), b = place(i + want.length, true);
    sel.setBaseAndExtent(a[0], a[1], b[0], b[1]);
    if (a[0].parentElement) a[0].parentElement.scrollIntoViewIfNeeded();
    return true;
  } }.find);
  Object.defineProperty(g.find, "length", { value: 0, configurable: true });
})(globalThis);
