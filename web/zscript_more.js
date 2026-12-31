// More of the interfaces and members Chrome has, made of what's here
// already: the battery, touches, pseudo-elements as objects, processing
// instructions' attributes, old WebRTC streams and smaller ones; then
// what of ours differs in kind (read-only or not) from Chrome's.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var gopd = Object.getOwnPropertyDescriptor, own = Object.prototype.hasOwnProperty;
  function proto(n) { return g[n] && g[n].prototype; }
  function illegal() { throw new TypeError("Illegal invocation"); }
  // attrs gives P the accessors and methods of the object src.
  function attrs(P, src) {
    if (P) Object.getOwnPropertyNames(src).forEach(function (k) { Object.defineProperty(P, k, gopd(src, k)); });
  }
  // iface makes interface name: ctor(state, args) fills in what one
  // constructed holds (none: scripts can't); keys are the attributes
  // that are what it holds. It returns what makes one, and the state of
  // one.
  function iface(name, parent, keys, ctor, need) {
    var of = new WeakMap(), C = { [name]: function () {
      if (!ctor) throw new TypeError("Failed to construct '" + name + "': Illegal constructor");
      if (!new.target) throw new TypeError("Failed to construct '" + name + "': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (arguments.length < (need || 0)) throw new TypeError("Failed to construct '" + name + "': " + need + " argument" + (need > 1 ? "s" : "") + " required, but only " + arguments.length + " present.");
      var s = {};
      ctor(s, arguments);
      of.set(this, s);
    } }[name];
    function st(o) { return of.get(o) || illegal(); }
    C.prototype = Object.create(parent ? parent.prototype : Object.prototype);
    if (parent) Object.setPrototypeOf(C, parent);
    keys.forEach(function (k) {
      Object.defineProperty(C.prototype, k, { get: gopd({ get [k]() { return st(this)[k]; } }, k).get, enumerable: true, configurable: true });
    });
    Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(C, "prototype", { writable: false });
    Object.defineProperty(g, name, { value: C, writable: true, configurable: true });
    return { P: C.prototype, st: st, make: function (s, on) {
      var o = on || Object.create(C.prototype);
      if (on) Object.setPrototypeOf(on, C.prototype);
      of.set(o, s);
      return o;
    } };
  }
  function toJSON(I, keys) {
    attrs(I.P, { toJSON() { var s = I.st(this), o = {}; keys.forEach(function (k) { o[k] = s[k]; }); return o; } });
  }
  function dict(v, what) {
    if (v === undefined || v === null) return {};
    if (typeof v !== "object" && typeof v !== "function") throw new TypeError(what + "The provided value is not of type '" + what + "'.");
    return v;
  }

  // ------------------------------------------------------------- battery --
  var NP = proto("Navigator"), nav = g.navigator;
  if (NP && g.isSecureContext && host.battery) (function () {
    var keys = ["charging", "chargingTime", "dischargingTime", "level"], asked = null, manager = null;
    var B = iface("BatteryManager", g.EventTarget, keys);
    host.handlerProps(B.P, "chargingchange chargingtimechange dischargingtimechange levelchange");
    function read(v) { return { charging: v[0], chargingTime: v[1], dischargingTime: v[2], level: v[3] }; }
    host.batteryHook(function (v) {
      if (!manager) return;
      var s = B.st(manager), now = read(v), changed = keys.filter(function (k) { return s[k] !== now[k]; });
      Object.assign(s, now);
      changed.forEach(function (k) { manager.dispatchEvent(new g.Event(k.toLowerCase() + "change")); });
    });
    attrs(NP, { getBattery() {
      if (this !== nav) return Promise.reject(new TypeError("Failed to execute 'getBattery' on 'Navigator': Illegal invocation"));
      if (!asked) asked = new Promise(function (resolve, reject) {
        if (!host.battery(function (v) { manager = B.make(read(v), new g.EventTarget()); resolve(manager); }))
          reject(new g.DOMException("Failed to execute 'getBattery' on 'Navigator': Access to the feature \"battery\" is disallowed by permissions policy.", "NotAllowedError"));
      });
      return asked;
    } });
  })();

  // ------------------------------------------------------------- touches --
  (function () {
    var nums = ["clientX", "clientY", "force", "pageX", "pageY", "radiusX", "radiusY", "rotationAngle", "screenX", "screenY"];
    var no = "Failed to construct 'Touch': ";
    iface("Touch", null, nums.concat("identifier", "target"), function (s, a) {
      var o = a[0];
      if (o === null || typeof o !== "object" && typeof o !== "function") throw new TypeError(no + "The provided value is not of type 'TouchInit'.");
      nums.forEach(function (k) {
        var v = o[k] === undefined ? 0 : Number(o[k]);
        if (!isFinite(v)) throw new TypeError(no + "Failed to read the '" + k + "' property from 'TouchInit': The provided double value is non-finite.");
        s[k] = v;
      });
      if (o.identifier === undefined) throw new TypeError(no + "Failed to read the 'identifier' property from 'TouchInit': Required member is undefined.");
      s.identifier = Number(o.identifier) | 0;
      if (o.target === undefined) throw new TypeError(no + "Failed to read the 'target' property from 'TouchInit': Required member is undefined.");
      if (!(o.target instanceof g.EventTarget)) throw new TypeError(no + "Failed to read the 'target' property from 'TouchInit': Failed to convert value to 'EventTarget'.");
      s.target = o.target;
    }, 1);
    var L = iface("TouchList", null, ["length"]);
    attrs(L.P, { item(index) { var s = L.st(this), i = index >>> 0; return i < s.length ? this[i] : null; } });
    Object.defineProperty(L.P, Symbol.iterator, { value: Array.prototype.values, writable: true, configurable: true });
    function list(items) {
      var l = L.make({ length: items.length });
      items.forEach(function (t, i) { Object.defineProperty(l, i, { value: t, enumerable: true, configurable: true }); });
      return l;
    }
    var TP = proto("TouchEvent"), lists = new WeakMap();
    if (TP) ["touches", "targetTouches", "changedTouches"].forEach(function (k) {
      var was = gopd(TP, k).get;
      Object.defineProperty(TP, k, { get: gopd({ get [k]() {
        var v = was.call(this), m = lists.get(this);
        if (!m) lists.set(this, m = {});
        return m[k] || (m[k] = v instanceof g.TouchList ? v : list(Array.from(v || []).filter(function (t) { return t instanceof g.Touch; })));
      } }, k).get, enumerable: true, configurable: true });
    });
  })();

  // ----------------------------------------------------- small interfaces --
  iface("InputDeviceCapabilities", null, ["firesTouchEvents"], function (s, a) {
    s.firesTouchEvents = !!dict(a[0], "InputDeviceCapabilitiesInit").firesTouchEvents;
  });
  iface("DOMError", null, ["name", "message"], function (s, a) {
    s.name = String(a[0]);
    s.message = a[1] === undefined ? "" : String(a[1]);
  }, 1);
  toJSON(iface("NotRestoredReasonDetails", null, ["reason"]), ["reason"]);
  var why = ["children", "id", "name", "reasons", "src", "url"];
  toJSON(iface("NotRestoredReasons", null, why), why);
  if (nav) (function () {
    var K = iface("Scheduling", null, []), it = K.make({});
    attrs(K.P, { isInputPending() { K.st(this); return host.inputPending ? host.inputPending() : false; } });
    attrs(NP, { get scheduling() { if (this !== nav) illegal(); return it; } });
  })();
  (function () {
    var V = iface("Viewport", null, ["segments"]), it = null;
    Object.defineProperty(V.P, "segments", { get: gopd({ get segments() {
      V.st(this);
      return [new g.DOMRect(0, 0, g.innerWidth, g.innerHeight)]; // (no screen here folds)
    } }, "segments").get, enumerable: true, configurable: true });
    attrs(g, { get viewport() { return it || (it = V.make({})); },
      set viewport(v) { Object.defineProperty(g, "viewport", { value: v, writable: true, enumerable: true, configurable: true }); } });
  })();
  (function (P) {
    if (!P || !nav.storage) return;
    var Q = {};
    attrs(Q, { queryUsageAndQuota(successCallback, errorCallback) {
      if (typeof successCallback !== "function") throw new TypeError("Failed to execute 'queryUsageAndQuota' on 'DeprecatedStorageQuota': parameter 1 is not of type 'Function'.");
      nav.storage.estimate().then(function (e) { successCallback(e.usage, e.quota); }, function (e) { if (typeof errorCallback === "function") errorCallback(e); });
    }, requestQuota(newQuotaInBytes, successCallback, errorCallback) {
      nav.storage.estimate().then(function (e) { if (typeof successCallback === "function") successCallback(Math.min(e.quota, Number(newQuotaInBytes) || 0)); }, function (e) { if (typeof errorCallback === "function") errorCallback(e); });
    } });
    Object.defineProperty(Q, Symbol.toStringTag, { value: "DeprecatedStorageQuota", configurable: true });
    var stores = { webkitTemporaryStorage: Object.create(Q), webkitPersistentStorage: Object.create(Q) };
    Object.keys(stores).forEach(function (k) { attrs(P, { get [k]() { if (this !== nav) illegal(); return stores[k]; } }); });
    var W = g.Window;
    [["TEMPORARY", 0], ["PERSISTENT", 1]].forEach(function (c) {
      [W, W.prototype].forEach(function (o) { Object.defineProperty(o, c[0], { value: c[1], enumerable: true }); });
    });
  })(NP);
  if (NP) attrs(NP, {
    // (a page that isn't an installed app has no badge to set)
    setAppBadge() {
      var v = arguments[0];
      if (v !== undefined && !(Number(v) >= 0 && Number(v) < 18446744073709551616)) return Promise.reject(new TypeError("Failed to execute 'setAppBadge' on 'Navigator': Value is outside the 'unsigned long long' value range."));
      return Promise.resolve();
    },
    clearAppBadge() { return Promise.resolve(); },
    getInstalledRelatedApps() { return Promise.resolve([]); },
  });

  // ------------------------------------------------------ pseudo-elements --
  (function (EP) {
    if (!EP) return;
    var P = iface("CSSPseudoElement", null, ["type", "element", "parent"]), known = new WeakMap();
    var first = ["::before", "::after", "::marker", "::backdrop", "::scroll-marker", "::scroll-marker-group", "::view-transition"];
    function pseudo(o, el, type) {
      var m = /^::?(before|after)$/i.exec(type = String(type));
      type = m ? "::" + m[1].toLowerCase() : type.toLowerCase();
      if (first.indexOf(type) < 0 || o !== el && type !== "::marker") return null;
      var of = known.get(o);
      if (!of) known.set(o, of = {});
      return of[type] || (of[type] = P.make({ type: type, element: el, parent: o }));
    }
    attrs(P.P, { pseudo(type) { return pseudo(this, P.st(this).element, type); } });
    attrs(EP, { pseudo(type) { if (!(this instanceof g.Element)) illegal(); return pseudo(this, this, type); } });
    host.partHook(function (el, type) { return pseudo(el, el, type); });
    // An animation's or a transition's event's: that it says the name of.
    ["AnimationEvent", "TransitionEvent"].forEach(function (n) {
      var EvP = proto(n), was = EvP && gopd(EvP, "pseudoTarget");
      if (was) attrs(EvP, { get pseudoTarget() {
        var v = was.get.call(this);
        if (!v && this.isTrusted && this.pseudoElement && this.target instanceof g.Element) v = pseudo(this.target, this.target, this.pseudoElement);
        return v;
      } });
    });
  })(proto("Element"));

  // ------------------------------------------------------------- the DOM --
  // A processing instruction's attributes: its data, if all of it reads
  // as a tag's.
  (function (P, dataOf) {
    if (!P || !dataOf) return;
    function read(pi) {
      if (!(pi instanceof g.ProcessingInstruction)) illegal();
      var w = written.get(pi), data = dataOf.get.call(pi);
      return w && w.data === data ? w.map : new Map(host.instructionAttrs(pi));
    }
    var written = new WeakMap(); // (what a script set stays so, however its text would be read)
    var docOf = Object.getOwnPropertyDescriptor(g.Node.prototype, "ownerDocument").get;
    function write(pi, map) {
      var html = docOf.call(pi).contentType === "text/html";
      dataOf.set.call(pi, Array.from(map, function (a) {
        var v = a[1].replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
        return a[0] + '="' + (html ? v.replace(/\xa0/g, "&nbsp;") : v.replace(/[\t\n\r]/g, function (c) { return "&#" + c.charCodeAt(0) + ";"; })) + '"';
      }).join(" "));
      written.set(pi, { data: dataOf.get.call(pi), map: map });
    }
    function good(op, name) {
      name = String(name);
      if (!name || /[\s=<>"'\/\0]/.test(name)) throw new g.DOMException("Failed to execute '" + op + "' on 'ProcessingInstruction': Invalid attribute name: " + name, "InvalidCharacterError");
      return name;
    }
    attrs(P, {
      get sheet() { read(this); return null; },
      getAttribute(name) { var v = read(this).get(String(name)); return v === undefined ? null : v; },
      getAttributeNames() { return Array.from(read(this).keys()); },
      hasAttribute(name) { return read(this).has(String(name)); },
      hasAttributes() { return read(this).size > 0; },
      removeAttribute(name) { var m = read(this); if (m.delete(String(name))) write(this, m); },
      setAttribute(name, value) { var m = read(this); m.set(good("setAttribute", name), String(value)); write(this, m); },
      toggleAttribute(name) {
        var m = read(this), force = arguments[1], had = m.has(name = good("toggleAttribute", name)), on = force === undefined ? !had : !!force;
        if (on === had) return;
        if (on) m.set(name, ""); else m.delete(name);
        write(this, m); // (Chrome's returns nothing)
      },
    });
  })(proto("ProcessingInstruction"), proto("CharacterData") && gopd(g.CharacterData.prototype, "data"));

  (function (FP) {
    if (!FP) return;
    attrs(FP, { namedItem(name) {
      if (!(this instanceof g.HTMLFormControlsCollection)) illegal();
      if ((name = String(name)) === "") return null;
      var found = Array.prototype.filter.call(this, function (e) { return e.id === name || e.getAttribute("name") === name; });
      return found.length < 2 ? found[0] || null : this[name];
    } });
  })(proto("HTMLFormControlsCollection"));

  // A table's caption, head and foot, set: the one there replaced.
  (function (T) {
    if (!T) return;
    function part(k, tag, C, put) {
      var d = gopd(T, k), no = "Failed to set the '" + k + "' property on 'HTMLTableElement': ";
      if (!d) return;
      Object.defineProperty(T, k, { get: d.get, set: gopd({ set [k](v) {
        if (!(this instanceof g.HTMLTableElement)) illegal();
        if (v === undefined) v = null;
        if (v !== null && !(v instanceof g[C])) throw new TypeError(no + "Failed to convert value to '" + C + "'.");
        if (v !== null && v.localName !== tag) throw new g.DOMException(no + "Not a " + tag + " element.", "HierarchyRequestError");
        var was = d.get.call(this);
        if (was === v) return;
        if (was) was.remove();
        if (v) put(this, v);
      } }, k).set, enumerable: true, configurable: true });
    }
    part("caption", "caption", "HTMLTableCaptionElement", function (t, v) { t.insertBefore(v, t.firstChild); });
    part("tHead", "thead", "HTMLTableSectionElement", function (t, v) {
      var at = t.firstElementChild;
      while (at && (at.localName === "caption" || at.localName === "colgroup")) at = at.nextElementSibling;
      t.insertBefore(v, at);
    });
    part("tFoot", "tfoot", "HTMLTableSectionElement", function (t, v) { t.appendChild(v); });
  })(proto("HTMLTableElement"));

  // document.domain, set: to a suffix of the host (which changes nothing
  // here, as in Chrome, whose agent clusters are origins' own).
  (function (D) {
    var d = D && gopd(D, "domain"), no = "Failed to set the 'domain' property on 'Document': ";
    if (!d) return;
    Object.defineProperty(D, "domain", { get: d.get, set: gopd({ set domain(v) {
      var at = d.get.call(this);
      v = String(v).toLowerCase();
      if (v === "") throw new g.DOMException(no + "'' is an empty domain.", "SecurityError");
      if (v === at) return;
      if (!at.endsWith("." + v)) throw new g.DOMException(no + "'" + v + "' is not a suffix of '" + at + "'.", "SecurityError");
      if (v.indexOf(".") < 0) throw new g.DOMException(no + "'" + v + "' is a top-level domain.", "SecurityError");
    } }, "domain").set, enumerable: true, configurable: true });
    [[D, ["fullscreen", "fullscreenElement", "fullscreenEnabled"]], [proto("ShadowRoot"), ["fullscreenElement"]]].forEach(function (x) {
      x[1].forEach(function (k) {
        var f = x[0] && gopd(x[0], k);
        if (f && !f.set) { f.set = gopd({ set [k](v) {} }, k).set; Object.defineProperty(x[0], k, f); }
      });
    });
  })(proto("Document"));

  // Range.expand: outwards to whole words, or the document.
  (function (R) {
    if (!R) return;
    attrs(R, { expand() {
      if (!(this instanceof g.Range)) illegal();
      var unit = arguments[0] === undefined ? "" : String(arguments[0]), n = this.startContainer, e = this.endContainer;
      if (unit === "document") { var b = (n.ownerDocument || n).documentElement; if (b) this.selectNodeContents(b); return; }
      if (unit !== "word" && unit !== "sentence" && unit !== "character") return;
      if (n.nodeType !== 3 || e.nodeType !== 3) return;
      var by = new Intl.Segmenter(undefined, { granularity: unit === "character" ? "grapheme" : unit });
      var a = by.segment(n.data).containing(Math.min(this.startOffset, Math.max(0, n.length - 1)));
      var z = by.segment(e.data).containing(this.collapsed ? Math.min(this.endOffset, Math.max(0, e.length - 1)) : Math.max(0, this.endOffset - 1));
      if (z) this.setEnd(e, z.index + z.segment.length);
      if (a) this.setStart(n, a.index);
    } });
    Object.defineProperty(R.expand, "length", { value: 0, configurable: true });
  })(proto("Range"));

  // beforeunload's returnValue is a string of its own.
  (function (P) {
    var said = new WeakMap();
    attrs(P, {
      get returnValue() { if (!(this instanceof g.BeforeUnloadEvent)) illegal(); return said.get(this) || ""; },
      set returnValue(v) { if (!(this instanceof g.BeforeUnloadEvent)) illegal(); said.set(this, String(v)); },
    });
  })(proto("BeforeUnloadEvent"));

  // -------------------------------------------------------------- WebRTC --
  // Streams added and gone, as before tracks were (over tracks).
  (function (P) {
    if (!P || !P.addTrack) return;
    var locals = new WeakMap(), remotes = new WeakMap();
    function of(m, pc) { if (!(pc instanceof g.RTCPeerConnection)) illegal(); if (!m.has(pc)) m.set(pc, []); return m.get(pc); }
    function stream(op, v) { if (!(v instanceof g.MediaStream)) throw new TypeError("Failed to execute '" + op + "' on 'RTCPeerConnection': parameter 1 is not of type 'MediaStream'."); return v; }
    host.handlerProps(P, "addstream removestream");
    var add = P.addTrack, remove = P.removeTrack, senders = P.getSenders, receivers = P.getReceivers;
    attrs(P, {
      addStream(stream_) {
        var l = of(locals, this), pc = this;
        if (l.indexOf(stream("addStream", stream_)) >= 0) return;
        l.push(stream_);
        stream_.getTracks().forEach(function (t) {
          if (!senders.call(pc).some(function (s) { return s.track === t; })) add.call(pc, t, stream_);
        });
      },
      removeStream(stream_) {
        var l = of(locals, this), i = l.indexOf(stream("removeStream", stream_)), pc = this;
        if (i < 0) return;
        l.splice(i, 1);
        var ts = stream_.getTracks();
        senders.call(pc).forEach(function (s) { if (s.track && ts.indexOf(s.track) >= 0) remove.call(pc, s); });
      },
      getLocalStreams() { return of(locals, this).slice(); },
      getRemoteStreams() {
        var live = receivers.call(this).map(function (r) { return r.track; });
        return of(remotes, this).filter(function (m) { return m.getTracks().some(function (t) { return live.indexOf(t) >= 0; }); });
      },
    });
    host.trackHook = function (pc, streams) {
      var l = of(remotes, pc);
      streams.forEach(function (m) {
        if (l.indexOf(m) >= 0) return;
        l.push(m);
        pc.dispatchEvent(new g.MediaStreamEvent("addstream", { stream: m }));
      });
    };
    attrs(proto("RTCRtpTransceiver"), { get stopped() { return this.currentDirection === "stopped"; } });
    attrs(proto("RTCDataChannel"), { get reliable() { return this.ordered && this.maxRetransmits === null && this.maxPacketLifeTime === null; } });
  })(proto("RTCPeerConnection"));

  // ------------------------------------------------- others' own members --
  [["LargestContentfulPaint", "renderTime"], ["PerformancePaintTiming", "startTime"]].forEach(function (x) {
    var P = proto(x[0]);
    if (P) attrs(P, {
      get paintTime() { return this[x[1]]; },
      get presentationTime() { return this[x[1]]; },
    });
  });
  if (proto("Notification")) attrs(g.Notification.prototype, { get vibrate() { if (!(this instanceof g.Notification)) illegal(); return []; } });
  (function (A, S) {
    if (A && S) ["requiredExtensions", "systemLanguage"].forEach(function (k) { var d = gopd(S, k); if (d && !own.call(A, k)) Object.defineProperty(A, k, d); });
  })(proto("SVGAnimationElement"), proto("SVGGraphicsElement"));
  if (g.WebGLRenderingContext) [g.WebGLRenderingContext, g.WebGLRenderingContext.prototype].forEach(function (o) {
    if (!own.call(o, "RGB8")) Object.defineProperty(o, "RGB8", { value: 0x8051, enumerable: true });
  });
  // (a static that takes its this is each class's own)
  [["DOMPoint", "fromPoint"], ["DOMRect", "fromRect"], ["DOMMatrix", "fromMatrix"], ["DOMMatrix", "fromFloat32Array"], ["DOMMatrix", "fromFloat64Array"]].forEach(function (x) {
    var C = g[x[0]], up = C && Object.getPrototypeOf(C), f = up && up[x[1]];
    if (f && !own.call(C, x[1])) Object.defineProperty(C, x[1], { value: { [x[1]]() { return f.apply(C, arguments); } }[x[1]], writable: true, enumerable: true, configurable: true });
  });

  // ------------------------------------------------------ reads, not sets --
  var fixed = {
    Navigator: "appName appVersion cookieEnabled doNotTrack hardwareConcurrency language languages maxTouchPoints mimeTypes onLine pdfViewerEnabled " +
      "platform plugins product productSub userAgent userAgentData vendor vendorSub webdriver",
    NavigatorUAData: "brands mobile platform",
    Performance: "eventCounts navigation timeOrigin timing",
    HTMLFieldSetElement: "type", HTMLOutputElement: "type", HTMLSelectElement: "type", HTMLTextAreaElement: "type",
    HTMLFormElement: "length", HTMLTemplateElement: "content", HTMLTableElement: "rows", HTMLTableSectionElement: "rows", ViewTransition: "types",
  };
  Object.keys(fixed).forEach(function (n) {
    var P = proto(n);
    if (P) fixed[n].split(" ").forEach(function (k) {
      var d = gopd(P, k);
      if (d && d.set) { d.set = undefined; Object.defineProperty(P, k, d); }
    });
  });
  // (made of mixins that Chrome has elsewhere)
  [["HTMLAreaElement", "hreflang type"], ["DocumentFragment", "getElementsByClassName getElementsByTagName getElementsByTagNameNS"],
    ["OffscreenCanvasRenderingContext2D", "commit"]].forEach(function (x) {
    var P = proto(x[0]);
    if (P) x[1].split(" ").forEach(function (k) { delete P[k]; });
  });
  if (g.DOMException) Object.defineProperty(g.DOMException, "length", { value: 0, configurable: true });
  // (interfaces of two names, whose lengths the table can't give)
  [["MutationObserver", 1], ["WebKitMutationObserver", 1], ["PermissionsPolicy", 0], ["FeaturePolicy", 0]].forEach(function (x) {
    if (g[x[0]]) Object.defineProperty(g[x[0]], "length", { value: x[1], configurable: true });
  });
  // Events only the browser makes.
  ["SnapEvent"].forEach(function (n) {
    var P = proto(n), C = { [n]: function () { throw new TypeError("Failed to construct '" + n + "': Illegal constructor"); } }[n];
    if (!P) return;
    C.prototype = P;
    Object.defineProperty(C, "prototype", { writable: false });
    Object.setPrototypeOf(C, g.Event);
    Object.defineProperty(P, "constructor", { value: C, writable: true, configurable: true });
    Object.defineProperty(g, n, { value: C, writable: true, configurable: true });
  });
  ["Document", "HTMLElement", "SVGElement", "MathMLElement"].forEach(function (n) { if (proto(n)) host.handlerProps(proto(n), "contentvisibilityautostatechange"); });
  // An offscreen canvas's context says its settings as a canvas's does.
  (function (P) {
    if (!P || own.call(P, "getContextAttributes")) return;
    var asked = new WeakMap(), O = g.OffscreenCanvas && g.OffscreenCanvas.prototype, get = O && O.getContext;
    if (!get) return;
    Object.defineProperty(O, "getContext", { value: { getContext(contextId) {
      var c = get.apply(this, arguments), o = arguments[1];
      if (c instanceof g.OffscreenCanvasRenderingContext2D && !asked.has(c)) {
        o = o && typeof o === "object" ? o : {};
        asked.set(c, { alpha: o.alpha === undefined || !!o.alpha, colorSpace: o.colorSpace === undefined ? "srgb" : String(o.colorSpace), colorType: o.colorType === undefined ? "unorm8" : String(o.colorType),
          desynchronized: !!o.desynchronized, willReadFrequently: !!o.willReadFrequently });
      }
      return c;
    } }.getContext, writable: true, enumerable: true, configurable: true });
    attrs(P, { getContextAttributes() { return Object.assign({}, asked.get(this) || illegal()); } });
  })(proto("OffscreenCanvasRenderingContext2D"));
})(globalThis);
