// A dedicated worker's global scope, made from a window's: run in the
// worker's runtime after the prelude. What workers don't have (the DOM,
// the window and what's the page's) goes; the global becomes a
// DedicatedWorkerGlobalScope, with self, location, name, postMessage,
// close and importScripts.
(function (g) {
  "use strict";
  var host = g.__host, info = g.__worker;
  delete g.__host;
  delete g.__worker;

  // What a worker has of a window's: the language's own globals, and
  // these.
  var keep = new Set(info.lang.concat([
    "AbortController", "AbortSignal", "Observable", "Subscriber", "Blob", "BroadcastChannel", "ByteLengthQueuingStrategy", "CloseEvent",
    "CookieStore", "cookieStore", "CountQueuingStrategy", "Crypto", "QuotaExceededError", "CryptoKey", "CustomEvent", "DOMException", "DOMMatrix", "DOMMatrixReadOnly", "DOMPoint",
    "DOMPointReadOnly", "DOMQuad", "DOMRect", "DOMRectReadOnly", "DOMStringList",
    "IDBCursor", "IDBCursorWithValue", "IDBDatabase", "IDBFactory", "IDBIndex", "IDBKeyRange", "IDBObjectStore",
    "IDBOpenDBRequest", "IDBRecord", "IDBRequest", "IDBTransaction", "IDBVersionChangeEvent", "indexedDB",
    "ErrorEvent", "Event", "EventTarget", "File", "FileList", "FileReader", "FormData", "Headers", "ImageData", "Intl",
    "MessageChannel", "MessageEvent", "MessagePort", "Origin", "Performance", "PerformanceEntry", "PerformanceMark",
    "PerformanceMeasure", "PerformanceObserver", "PerformanceResourceTiming", "PerformanceServerTiming", "PermissionStatus", "Permissions",
    "MediaCapabilities", "Scheduler", "scheduler", "TaskController", "TaskPriorityChangeEvent", "TaskSignal",
    "ProgressEvent", "PromiseRejectionEvent", "ReadableByteStreamController", "ReadableStream",
    "ReadableStreamBYOBReader", "ReadableStreamBYOBRequest", "ReadableStreamDefaultController", "ReadableStreamDefaultReader", "Request",
    "CompressionStream", "DecompressionStream", "Response", "SubtleCrypto", "TextDecoder", "TextDecoderStream", "TextEncoder", "TextEncoderStream",
    "TransformStream", "TransformStreamDefaultController", "URL", "URLPattern", "URLSearchParams", "WebSocket", "WebSocketStream", "WebSocketError", "EventSource", "Worker", "WritableStream",
    "WritableStreamDefaultController", "WritableStreamDefaultWriter", "XMLHttpRequest", "XMLHttpRequestEventTarget",
    "XMLHttpRequestUpload",
    "AudioData", "AudioDecoder", "AudioEncoder", "OffscreenCanvas", "OffscreenCanvasRenderingContext2D", "EncodedAudioChunk", "EncodedVideoChunk", "VideoColorSpace", "VideoDecoder", "VideoEncoder", "VideoFrame",
    "ImageDecoder", "ImageTrack", "ImageTrackList",
    "ImageBitmap", "createImageBitmap", "FontFace", "FontFaceSet", "FontFaceSetLoadEvent", "Notification", "StorageManager", "FileSystemHandle", "FileSystemFileHandle", "FileSystemDirectoryHandle", "FileSystemWritableFileStream", "FileSystemSyncAccessHandle", "LockManager", "Lock", "NetworkInformation", "caches", "CacheStorage", "Cache",
    "NavigatorUAData", "PerformanceObserverEntryList", "TextMetrics", "CanvasGradient", "CanvasPattern", "ImageBitmapRenderingContext", "Path2D",
    "SecurityPolicyViolationEvent", "ReportingObserver", "TrustedHTML", "TrustedScript", "TrustedScriptURL", "TrustedTypePolicy",
    "TrustedTypePolicyFactory", "trustedTypes", "CSSKeywordValue", "CSSMathClamp", "CSSMathInvert", "CSSMathMax", "CSSMathMin",
    "CSSMathNegate", "CSSMathProduct", "CSSMathSum", "CSSMathValue", "CSSNumericArray", "CSSNumericValue", "CSSSkewX", "CSSSkewY",
    "CSSStyleValue", "CSSUnitValue", "CSSUnparsedValue", "WebGL2RenderingContext", "WebGLActiveInfo", "WebGLBuffer", "WebGLContextEvent",
    "WebGLFramebuffer", "WebGLObject", "WebGLProgram", "WebGLQuery", "WebGLRenderbuffer", "WebGLRenderingContext", "WebGLSampler",
    "WebGLShader", "WebGLShaderPrecisionFormat", "WebGLSync", "WebGLTexture", "WebGLTransformFeedback", "WebGLUniformLocation", "WebGLVertexArrayObject",
    "WebAssembly", "atob", "btoa", "clearInterval", "clearTimeout", "console", "crypto", "fetch", "isSecureContext", "navigator",
    "origin", "crossOriginIsolated", "performance", "queueMicrotask", "reportError", "setInterval", "setTimeout", "structuredClone"
  ]));
  // (a page's loading isn't a worker's)
  ["timing", "navigation"].forEach(function (k) { delete g.Performance.prototype[k]; delete g.performance[k]; });
  // (WebCodecs is a window's and its dedicated workers')
  if (info.shared || info.service) ["AudioData", "AudioDecoder", "AudioEncoder", "EncodedAudioChunk", "EncodedVideoChunk", "VideoColorSpace",
    "VideoDecoder", "VideoEncoder", "VideoFrame", "ImageDecoder", "ImageTrack", "ImageTrackList"].forEach(function (k) { keep.delete(k); });
  var Navigator = g.Navigator;
  var fonts = g.document && g.document.fonts;
  var winProto = Object.getPrototypeOf(g);
  var handlers = {};
  ["onerror", "onlanguagechange", "onoffline", "ononline", "onrejectionhandled", "onunhandledrejection", "onmessage", "onmessageerror"].forEach(function (k) {
    handlers[k] = Object.getOwnPropertyDescriptor(g, k) || Object.getOwnPropertyDescriptor(winProto, k);
  });
  function handler(k) { return handlers[k]; }
  Object.getOwnPropertyNames(g).forEach(function (k) {
    if (!keep.has(k)) { try { delete g[k]; } catch (e) { host.workerStuck(k); } }
  });

  function def(o, name, v) {
    if (typeof v === "function" && !v.name) Object.defineProperty(v, "name", { value: name, configurable: true });
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }
  function iface(name, parent) {
    var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
    C.prototype = Object.create(parent.prototype, { constructor: { value: C, writable: true, configurable: true } });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.setPrototypeOf(C, parent);
    def(g, name, C);
    return C;
  }

  // ------------------------------------------- the global's interfaces --
  var WGS = iface("WorkerGlobalScope", g.EventTarget);
  var DWGS = info.service ? iface("ServiceWorkerGlobalScope", WGS) : info.shared ? iface("SharedWorkerGlobalScope", WGS) : iface("DedicatedWorkerGlobalScope", WGS);
  ["onerror", "onlanguagechange", "onrejectionhandled", "onunhandledrejection"].forEach(function (k) {
    var d = handler(k);
    if (d) Object.defineProperty(WGS.prototype, k, d);
  });
  // (WindowOrWorkerGlobalScope's indexedDB is the interface's)
  var idb = Object.getOwnPropertyDescriptor(g, "indexedDB");
  if (idb) {
    delete g.indexedDB;
    Object.defineProperty(WGS.prototype, "indexedDB", idb);
  }
  if (info.shared) {
    // (onconnect: as the window's on<type>s are)
    var $$onconnect = Symbol("onconnect");
    Object.defineProperty(DWGS.prototype, "onconnect", { configurable: true, enumerable: true,
      get: function onconnect() { return this[$$onconnect] || null; },
      set: function onconnect(f) {
        if (this[$$onconnect]) this.removeEventListener("connect", this[$$onconnect]);
        this[$$onconnect] = typeof f === "function" ? f : null;
        if (this[$$onconnect]) this.addEventListener("connect", this[$$onconnect]);
      } });
  } else {
    ["onmessage", "onmessageerror"].forEach(function (k) {
      var d = handler(k);
      if (d) Object.defineProperty(DWGS.prototype, k, d);
    });
  }
  Object.setPrototypeOf(g, DWGS.prototype);

  // An attribute that's replaced by what it's set to ([Replaceable]).
  function replaceable(o, k, get) {
    Object.defineProperty(o, k, { configurable: true, enumerable: true, get: get, set: { [k]: function (v) {
      Object.defineProperty(g, k, { value: v, writable: true, configurable: true, enumerable: true });
    } }[k] });
  }
  Object.defineProperty(g, "self", { get: function self() { return g; }, configurable: true, enumerable: true });
  replaceable(DWGS.prototype, "name", function name() { return info.name; });
  Object.defineProperty(g, "origin", { value: info.origin, writable: true, configurable: true, enumerable: true });

  if (info.service) {
    // (what a service worker hasn't: XMLHttpRequest, workers, sync reads)
    ["XMLHttpRequest", "XMLHttpRequestEventTarget", "XMLHttpRequestUpload", "Worker"].forEach(function (k) { delete g[k]; });
  } else def(g, "FileReaderSync", host.FileReaderSync);

  // ---------------------------------------------------------- location --
  var WorkerLocation = { WorkerLocation: function () { throw new TypeError("Illegal constructor"); } }.WorkerLocation;
  var here = new URL(info.href);
  info.move = function (href) { here = new URL(href); };
  ["href", "origin", "protocol", "host", "hostname", "port", "pathname", "search", "hash"].forEach(function (k) {
    Object.defineProperty(WorkerLocation.prototype, k, { get: { [k]: function () {
      if (this !== loc) throw new TypeError("Illegal invocation");
      return here[k];
    } }[k], enumerable: true, configurable: true });
  });
  def(WorkerLocation.prototype, "toString", function toString() {
    if (this !== loc) throw new TypeError("Illegal invocation");
    return here.href;
  });
  Object.defineProperty(WorkerLocation.prototype, Symbol.toStringTag, { value: "WorkerLocation", configurable: true });
  def(g, "WorkerLocation", WorkerLocation);
  var loc = Object.create(WorkerLocation.prototype);
  Object.defineProperty(g, "location", { get: function location() { return loc; }, configurable: true, enumerable: true });
  if (Navigator) {
    // A WorkerNavigator has what a worker's navigator does (Chrome's
    // members), not a window's (plugins, geolocation, cookieEnabled, ...).
    var workerNav = new Set(["hardwareConcurrency", "appCodeName", "appName", "appVersion", "platform", "product",
      "userAgent", "language", "languages", "onLine", "connection", "hid", "mediaCapabilities", "permissions", "serial",
      "usb", "deviceMemory", "userAgentData", "locks", "storage", "gpu", "storageBuckets", "serviceWorker", "ml",
      "constructor"]);
    workerNav.delete("serviceWorker"); // (a window's, here)
    [Navigator.prototype, g.navigator].forEach(function (o) {
      if (o) Object.getOwnPropertyNames(o).forEach(function (k) { if (!workerNav.has(k)) delete o[k]; });
    });
    Object.getOwnPropertyNames(Navigator.prototype).forEach(function (k) {
      var d = Object.getOwnPropertyDescriptor(Navigator.prototype, k);
      if (d.set) Object.defineProperty(Navigator.prototype, k, { get: d.get, set: undefined });
    });
    Object.defineProperty(Navigator, "name", { value: "WorkerNavigator", configurable: true });
    Object.defineProperty(Navigator.prototype, Symbol.toStringTag, { value: "WorkerNavigator", configurable: true });
    def(g, "WorkerNavigator", Navigator);
  }
  // (Asking for permission is a window's: [Exposed=Window].)
  if (g.Notification) delete g.Notification.requestPermission;
  // (WorkerGlobalScope's fonts: the FontFaceSet, as a document's is)
  if (fonts) Object.defineProperty(WGS.prototype, "fonts", { get: { "get fonts": function () { return fonts; } }["get fonts"], enumerable: true, configurable: true });

  // ---------------------------------------------------------- messages --
  var m = host.messaging, ConnectEvent = g.MessageEvent;
  if (!info.shared && !info.service) def(g, "postMessage", function postMessage(data, t) {
    var tl = m.transferList(m.transferArg(t), null, m.transferOf(t));
    host.selfPost(data, tl.objs, tl.ids);
    m.transferred(tl);
  });
  if (!info.service) def(g, "close", function close() { host.selfClose(); });
  def(g, "importScripts", function importScripts() {
    if (info.module) throw new TypeError("Failed to execute 'importScripts' on 'WorkerGlobalScope': Module scripts don't support importScripts().");
    // (all looked up before the first is run)
    var all = Array.prototype.map.call(arguments, function (a) { return host.trustedText("TrustedScriptURL", a, "WorkerGlobalScope importScripts", "execute 'importScripts' on 'WorkerGlobalScope'"); });
    var at = all.map(function (a) { return host.importCheck(a); });
    for (var i = 0; i < all.length; i++) host.importScript(at[i] || all[i], !at[i]);
  });
  host.selfHooks(
    function (data, ports, failed) {
      if (info.shared) g.dispatchEvent(new ConnectEvent("connect", { data: "", source: ports[0], ports: Object.freeze(ports || []) }));
      else g.dispatchEvent(m.messageEvent({ data: data, ports: Object.freeze(ports || []) }, failed));
    },
    function (message, filename, lineno, colno, error) {
      var ev = new ErrorEvent("error", { message: message, filename: filename, lineno: lineno, colno: colno, error: error, cancelable: true });
      g.dispatchEvent(ev);
      return ev.defaultPrevented;
    },
    function (init) { g.dispatchEvent(new SecurityPolicyViolationEvent("securitypolicyviolation", init)); });
  if (info.service && host.swScope) host.swScope(g, DWGS);

  // Animation frames, at a screen's rate, while the page is seen.
  if (!info.shared && !info.service) {
    var frames = new Map(), frameID = 0, timing = false, later = g.setTimeout, tick = 1000 / 60, perf = g.performance, now = perf.now;
    var frame = function () {
      timing = false;
      if (!host.workerSeen()) return ask(250);
      var due = frames, t = now.call(perf);
      frames = new Map();
      running = due;
      due.forEach(function (f, id) {
        due.delete(id);
        try { f(t); } catch (e) { g.reportError(e); }
      });
      running = null;
    };
    var running = null;
    var ask = function (ms) {
      if (timing) return;
      timing = true;
      later(frame, ms === undefined ? tick - now.call(perf) % tick : ms);
    };
    def(g, "requestAnimationFrame", function requestAnimationFrame(f) {
      if (typeof f !== "function") throw new TypeError("Failed to execute 'requestAnimationFrame' on 'DedicatedWorkerGlobalScope': parameter 1 is not of type 'Function'.");
      frames.set(++frameID, f);
      ask();
      return frameID;
    });
    def(g, "cancelAnimationFrame", function cancelAnimationFrame(id) {
      id = id >>> 0;
      frames.delete(id);
      if (running) running.delete(id);
    });
  }
  // What a kind of worker's global has is its own, not its prototype's
  // ([Global]).
  Object.getOwnPropertyNames(DWGS.prototype).forEach(function (k) {
    if (k === "constructor") return;
    var d = Object.getOwnPropertyDescriptor(DWGS.prototype, k);
    if (!Object.getOwnPropertyDescriptor(g, k) && delete DWGS.prototype[k]) Object.defineProperty(g, k, d);
  });
  ["name", "close", "postMessage", "requestAnimationFrame", "cancelAnimationFrame"].forEach(function (k) {
    var d = Object.getOwnPropertyDescriptor(g, k);
    if (d) { d.enumerable = true; Object.defineProperty(g, k, d); }
  });
  // (what every worker's global has is its prototype's, as WebIDL has it)
  var readOnly = new Set(["caches", "crossOriginIsolated", "crypto", "indexedDB", "isSecureContext", "location", "navigator", "self", "trustedTypes"]);
  ["atob", "btoa", "caches", "clearInterval", "clearTimeout", "createImageBitmap", "crossOriginIsolated", "crypto", "fetch", "importScripts",
    "isSecureContext", "location", "navigator", "origin", "performance", "queueMicrotask", "reportError", "scheduler", "self", "setInterval",
    "setTimeout", "structuredClone", "trustedTypes"].forEach(function (k) {
    var d = Object.getOwnPropertyDescriptor(g, k);
    if (!d || !d.configurable || !delete g[k]) return;
    if (readOnly.has(k) || k === "origin" || k === "performance" || k === "scheduler") {
      var v = d.value, get = d.get || { [k]: function () { return v; } }[k];
      if (!readOnly.has(k)) return replaceable(WGS.prototype, k, get);
      d = { get: get, set: undefined, configurable: true };
    }
    d.enumerable = true;
    Object.defineProperty(WGS.prototype, k, d);
  });
  var idbd = Object.getOwnPropertyDescriptor(WGS.prototype, "indexedDB");
  if (idbd && !idbd.get) {
    var theIDB = idbd.value;
    Object.defineProperty(WGS.prototype, "indexedDB", { get: function indexedDB() { return theIDB; }, configurable: true, enumerable: true });
  }
  Object.defineProperty(g, "console", { enumerable: false });
})(globalThis);
