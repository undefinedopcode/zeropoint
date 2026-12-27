// Web Audio (https://webaudio.github.io/web-audio-api/): AudioContext
// and OfflineAudioContext, the nodes, AudioParam, AudioBuffer,
// PeriodicWave and AudioListener. The graphs are the engine's
// (web/internal/webaudio), reached through audio(op, ...args); what
// happens in them (a source ended, a render done, a file decoded) comes
// back through audioHook. Run after the prelude, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.document || !host.audio) return;
  var call = host.audio;
  var EventTarget = g.EventTarget, Event = g.Event, DOMException = g.DOMException, Promise = g.Promise;
  var F32 = g.Float32Array, U8 = g.Uint8Array, ArrayBuffer_ = g.ArrayBuffer;
  var $ = host.priv("webaudio");
  var dispatch = EventTarget.prototype.dispatchEvent;

  // ------------------------------------------------------------ helpers --
  function iface(name, f, parent) {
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
  function ro(o, name, get) { acc(o, name, get); }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || kind && !s[kind]) throw new TypeError("Illegal invocation");
    return s;
  }
  function noCtor() { throw new TypeError("Illegal constructor"); }
  function needNew(nt, name) { if (!nt) throw new TypeError("Failed to construct '" + name + "': Please use the 'new' operator, this DOM object constructor cannot be called as a function."); }
  function err(name, msg) { return new DOMException(msg, name); }
  function fire(t, ev) { dispatch.call(t, ev); }
  function later(f) { g.setTimeout(f, 0); }
  function handler(proto, name) {
    var slot = host.priv("on" + name);
    acc(proto, "on" + name, function () { return this[slot] || null; }, function (f) {
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  }
  // (WebIDL conversions)
  function float(v, what) {
    v = Math.fround(+v);
    if (!isFinite(v)) throw new TypeError("Failed to set '" + what + "': The provided float value is non-finite.");
    return Math.fround(v);
  }
  function double(v, what) {
    v = +v;
    if (!isFinite(v)) throw new TypeError("The provided double value for '" + what + "' is non-finite.");
    return v;
  }
  function ulong(v) { v = +v; if (!isFinite(v)) return 0; v = Math.trunc(v) % 4294967296; return v < 0 ? v + 4294967296 : v; }
  function enforced(v) { return ulong(v); }
  function dict(o, name) {
    if (o === undefined || o === null) return {};
    if (typeof o !== "object" && typeof o !== "function") throw new TypeError("Failed to construct '" + name + "': The provided value is not of type '" + name + "Options'.");
    return o;
  }
  function oneOf(v, values, what) {
    v = String(v);
    if (values.indexOf(v) < 0) throw new TypeError("The provided value '" + v + "' is not a valid enum value of type " + what + ".");
    return v;
  }
  function f32Arg(a, what) {
    if (!(a instanceof F32)) throw new TypeError("Failed to execute '" + what + "': parameter is not of type 'Float32Array'.");
    return a;
  }
  function bytesOf(f32) { return new F32(f32).buffer; }
  function bytes64(a) { return new g.Float64Array(a).buffer; }
  function fromBytes(buf) { return new F32(buf); }
  var Quantum = 128;

  // ---------------------------------------------------------- contexts --
  var contexts = new Map(); // (by id, while they may hear from the engine)
  var pending = new Map(); // (decodes, by request id)

  function BaseAudioContext() { noCtor(); }
  iface("BaseAudioContext", BaseAudioContext, EventTarget);
  var BC = BaseAudioContext.prototype;

  function initContext(self, rate, channels, offline, length) {
    var r = call("new", rate, channels, offline, length || 0);
    var c = { id: r[0], rate: r[2], destId: r[3], offline: offline, state: "suspended", nodes: new Map(), length: length || 0, self: self,
      rendering: false, ops: [], suspends: new Map(), started: false, resumes: [], closing: null,
      processors: new Map(), worklet: null };
    self[$] = c;
    contexts.set(c.id, c);
    c.destination = makeNode(AudioDestinationNode, c, 0, { inputs: 1, outputs: offline ? 1 : 1, cc: channels, ccm: "explicit", cci: "speakers" });
    c.destination[$].maxChannels = offline ? channels : 2;
    if (offline) c.destination[$].rules = { offlineDest: true };
    var L = Object.create(AudioListener.prototype);
    L[$] = { ctx: c, id: r[1], listener: true, params: {} };
    ["positionX", "positionY", "positionZ", "forwardX", "forwardY", "forwardZ", "upX", "upY", "upZ"].forEach(function (k) {
      var d = k === "forwardZ" ? -1 : k === "upY" ? 1 : 0;
      L[$].params[k] = makeParam(c, r[1], k, d, -3.4028234663852886e38, 3.4028234663852886e38, "a-rate", false);
    });
    c.listener = L;
    return c;
  }
  ro(BC, "destination", function () { return st(this).destination; });
  ro(BC, "sampleRate", function () { return st(this).rate; });
  ro(BC, "currentTime", function () { var c = st(this); return c.closedAt !== undefined ? c.closedAt : call("time", c.id); });
  ro(BC, "listener", function () { return st(this).listener; });
  // (its quantum's always 128 frames, whatever size a page hints at)
  ro(BC, "renderQuantumSize", function () { st(this); return Quantum; });
  ro(BC, "state", function () { return st(this).state; });
  handler(BC, "statechange");
  function setState(c, s) {
    if (c.state === s) return;
    c.state = s;
    later(function () { fire(c.self, new Event("statechange")); });
  }

  def(BC, "createBuffer", function createBuffer(channels, length, rate) {
    st(this);
    if (arguments.length < 3) throw new TypeError("Failed to execute 'createBuffer' on 'BaseAudioContext': 3 arguments required.");
    return new AudioBuffer({ numberOfChannels: enforced(channels, "numberOfChannels"), length: enforced(length, "length"), sampleRate: float(rate, "sampleRate") });
  });
  def(BC, "decodeAudioData", function decodeAudioData(data, success, error) {
    var c = st(this);
    var self = this;
    return new Promise(function (resolve, reject) {
      if (!(data instanceof ArrayBuffer_)) {
        var e1 = new TypeError("Failed to execute 'decodeAudioData': parameter 1 is not of type 'ArrayBuffer'.");
        if (typeof error === "function") later(function () { error(e1); });
        reject(e1);
        return;
      }
      var copy;
      try { copy = data.slice(0); } catch (x) { copy = null; }
      if (copy === null || data.byteLength === 0 && isDetached(data)) {
        var e2 = err("DataCloneError", "The ArrayBuffer is detached.");
        if (typeof error === "function") later(function () { error(e2); });
        reject(e2);
        return;
      }
      detach(data);
      var id = call("decode", c.rate, copy);
      pending.set(id, { resolve: resolve, reject: reject, success: success, error: error, ctx: c, self: self });
    });
  });
  function isDetached(b) { try { b.slice(0); return false; } catch (x) { return true; } }
  function detach(b) {
    try {
      if (typeof b.transfer === "function") b.transfer();
      else if (g.structuredClone) g.structuredClone(b, { transfer: [b] });
    } catch (x) {}
  }
  // acquire is "acquire the content" of an AudioBuffer: what a node's
  // taken can't change after, so the buffer holds copies of its arrays
  // (the ones scripts have still work, apart from it, as browsers have
  // them).
  function acquire(b) {
    var s = st(b, "buffer");
    s.chans = s.chans.map(function (c) {
      // (a detached one's silence)
      try { return new F32(c); } catch (x) { return new F32(s.length); }
    });
  }
  var makers = {
    createGain: function () { return new GainNode(this); },
    createDelay: function (max) { return new DelayNode(this, max === undefined ? {} : { maxDelayTime: max }); },
    createOscillator: function () { return new OscillatorNode(this); },
    createBufferSource: function () { return new AudioBufferSourceNode(this); },
    createConstantSource: function () { return new ConstantSourceNode(this); },
    createBiquadFilter: function () { return new BiquadFilterNode(this); },
    createIIRFilter: function (ff, fb) { return new IIRFilterNode(this, { feedforward: ff, feedback: fb }); },
    createWaveShaper: function () { return new WaveShaperNode(this); },
    createStereoPanner: function () { return new StereoPannerNode(this); },
    createPanner: function () { return new PannerNode(this); },
    createAnalyser: function () { return new AnalyserNode(this); },
    createConvolver: function () { return new ConvolverNode(this); },
    createDynamicsCompressor: function () { return new DynamicsCompressorNode(this); },
    createScriptProcessor: function (size, ins, outs) {
      size = size === undefined ? 0 : enforced(size);
      ins = ins === undefined ? 2 : enforced(ins);
      outs = outs === undefined ? 2 : enforced(outs);
      var bad = function (why) { return err("IndexSizeError", "Failed to execute 'createScriptProcessor' on 'BaseAudioContext': " + why); };
      if (ins === 0 && outs === 0) throw bad("number of input channels and output channels cannot both be zero.");
      if (ins > 32) throw bad("number of input channels (" + ins + ") exceeds maximum (32).");
      if (outs > 32) throw bad("number of output channels (" + outs + ") exceeds maximum (32).");
      if (size !== 0 && (size < 256 || size > 16384 || size & size - 1)) throw bad("buffer size (" + size + ") must be 0 or a power of two between 256 and 16384.");
      var c = st(this);
      if (!size) size = c.offline ? 256 : 2048;
      var self = makeNode(ScriptProcessorNode, c, "script", layout({ cc: ins, ccm: "explicit", rules: { fixedCount: "NotSupportedError", fixedMode: "NotSupportedError" } }), [ins, outs, size]);
      var s = self[$];
      s.size = size;
      s.ins = ins;
      s.outs = outs;
      c.nodes.set(s.id, self); // (its handler's called as long as it plays)
      return self;
    },
    createChannelSplitter: function (n) { return new ChannelSplitterNode(this, n === undefined ? {} : { numberOfOutputs: n }); },
    createChannelMerger: function (n) { return new ChannelMergerNode(this, n === undefined ? {} : { numberOfInputs: n }); },
    createPeriodicWave: function (real, imag, constraints) {
      if (arguments.length < 2) throw new TypeError("Failed to execute 'createPeriodicWave': 2 arguments required.");
      var o = dict(constraints, "PeriodicWaveConstraints");
      return new PeriodicWave(this, { real: real, imag: imag, disableNormalization: !!o.disableNormalization });
    }
  };
  Object.keys(makers).forEach(function (k) {
    var f = makers[k];
    def(BC, k, { [k]: function () { st(this); return f.apply(this, arguments); } }[k]);
  });

  // AudioContext: one that plays.
  function AudioContext(options) {
    needNew(new.target, "AudioContext");
    var o = dict(options, "AudioContext");
    if (o.latencyHint !== undefined && typeof o.latencyHint !== "number") oneOf(o.latencyHint, ["balanced", "interactive", "playback"], "AudioContextLatencyCategory");
    var rate = 0;
    if (o.sampleRate !== undefined) {
      rate = float(o.sampleRate, "sampleRate");
      if (rate < 3000 || rate > 768000) throw err("NotSupportedError", "Failed to construct 'AudioContext': The hardware sample rate provided (" + rate + ") is outside the range [3000, 768000].");
    }
    var c = initContext(this, rate, 2, false);
    if (o.sinkId !== undefined) {
      var to = sinkOf(o.sinkId, "Failed to construct 'AudioContext': ");
      if (to === null) sink(c, null); // (one that isn't there: the default)
    }
    c.latency = typeof o.latencyHint === "number" ? Math.max(0, o.latencyHint) : o.latencyHint === "playback" ? 0.2 : o.latencyHint === "balanced" ? 0.1 : 0.01;
    // It starts if it may (sound's allowed: the user's interacted, or the
    // page may play anyway).
    c.autostart = true;
    if (call("mayPlay")) enqueue(c, function (res) { if (c.autostart) start(c); res(); });
  }
  // (EventTarget's constructor isn't callable on another object: the
  // context's an EventTarget by its prototype)
  iface("AudioContext", AudioContext, BaseAudioContext);
  var AC = AudioContext.prototype;
  // A context's control messages (resume, suspend, close, and starting
  // on its own) run in order, each in a task of its own: its state
  // changes as they run, its promises resolve then, its statechange
  // events come after.
  function enqueue(c, f) {
    return new Promise(function (res, rej) {
      c.ops.push(function () { f(res, rej); });
      if (c.ops.length === 1) later(runOps);
    });
    function runOps() {
      var op = c.ops[0];
      op();
      c.ops.shift();
      if (c.ops.length) later(runOps);
    }
  }
  function start(c) {
    if (c.state === "closed") return;
    call("run", c.id, true);
    setState(c, "running");
    var rs = c.resumes;
    c.resumes = [];
    rs.forEach(function (f) { f(); });
  }
  // (a resume sound isn't allowed for yet waits for the user)
  function waitToStart(c) {
    if (c.waiting) return;
    c.waiting = true;
    (function tryStart() {
      if (c.state === "closed" || c.state === "running" || !c.resumes.length) { c.waiting = false; return; }
      if (call("mayPlay")) { c.waiting = false; start(c); }
      else g.setTimeout(tryStart, 200);
    })();
  }
  // Where it plays: the system's output ("", the only one there's to
  // choose), or nowhere ({ type: "none" }), its time going on.
  function AudioSinkInfo() { throw new TypeError("Failed to construct 'AudioSinkInfo': Illegal constructor"); }
  iface("AudioSinkInfo", AudioSinkInfo);
  var silent = new WeakSet();
  ro(AudioSinkInfo.prototype, "type", function () { if (!silent.has(this)) throw new TypeError("Illegal invocation"); return "none"; });
  function sinkOf(v, what) {
    if (v === null || typeof v !== "object") return String(v);
    if (v.type === undefined) throw new TypeError(what + "Failed to read the 'type' property from 'AudioSinkOptions': Required member is undefined.");
    oneOf(v.type, ["none"], "AudioSinkType");
    return null;
  }
  function sink(c, id) {
    if (id === null) { silent.add(c.sink = Object.create(AudioSinkInfo.prototype)); } else c.sink = "";
    call("mute", c.id, id === null);
  }
  ro(AC, "sinkId", function () { var s = st(this).sink; return s === undefined ? "" : s; });
  def(AC, "setSinkId", function setSinkId(sinkId) {
    var c = st(this), id, self = this;
    try { id = sinkOf(sinkId, "Failed to execute 'setSinkId' on 'AudioContext': "); } catch (e) { return Promise.reject(e); }
    if (c.state === "closed") return Promise.reject(err("InvalidStateError", "Failed to execute 'setSinkId' on 'AudioContext': Cannot proceed setSinkId on a closed AudioContext."));
    if (id === "default") id = "";
    if (id) return Promise.reject(err("NotFoundError", "AudioContext.setSinkId(): failed: the device " + id + " is not found."));
    var was = c.sink || "";
    if (id === "" ? was === "" : was !== "") return Promise.resolve();
    return enqueue(c, function (res) {
      sink(c, id);
      later(function () { self.dispatchEvent(new g.Event("sinkchange")); });
      res();
    });
  });
  handler(AC, "sinkchange");
  handler(AC, "error");
  ro(AC, "baseLatency", function () { st(this); return Quantum / st(this).rate; });
  ro(AC, "outputLatency", function () { var c = st(this); return c.state === "running" ? 0.02 : 0; });
  def(AC, "getOutputTimestamp", function getOutputTimestamp() {
    var c = st(this);
    if (c.state !== "running") return { contextTime: 0, performanceTime: 0 };
    return { contextTime: call("time", c.id), performanceTime: g.performance.now() };
  });
  def(AC, "resume", function resume() {
    var c = st(this);
    if (c.state === "closed") return Promise.reject(err("InvalidStateError", "The context is closed."));
    return enqueue(c, function (res, rej) {
      if (c.state === "closed") { rej(err("InvalidStateError", "The context is closed.")); return; }
      if (c.state === "running") { res(); return; }
      if (call("mayPlay")) { start(c); res(); return; }
      c.resumes.push(res);
      waitToStart(c);
    });
  });
  def(AC, "suspend", function suspend() {
    var c = st(this);
    if (c.state === "closed") return Promise.reject(err("InvalidStateError", "The context is closed."));
    c.autostart = false;
    return enqueue(c, function (res, rej) {
      if (c.state === "closed") { rej(err("InvalidStateError", "The context is closed.")); return; }
      call("run", c.id, false);
      setState(c, "suspended");
      res();
    });
  });
  def(AC, "close", function close() {
    var c = st(this);
    if (c.state === "closed" || c.closing) return Promise.reject(err("InvalidStateError", "The context is already closed."));
    c.closing = true;
    c.autostart = false;
    return enqueue(c, function (res) {
      c.closedAt = call("time", c.id);
      call("close", c.id);
      contexts.delete(c.id);
      setState(c, "closed");
      res();
    });
  });
  def(AC, "createMediaElementSource", function createMediaElementSource(el) {
    st(this);
    return new MediaElementAudioSourceNode(this, { mediaElement: el });
  });
  if (g.MediaStream) {
    def(AC, "createMediaStreamSource", function createMediaStreamSource(stream) {
      st(this);
      return new MediaStreamAudioSourceNode(this, { mediaStream: stream });
    });
    def(AC, "createMediaStreamDestination", function createMediaStreamDestination(options) {
      st(this);
      return new MediaStreamAudioDestinationNode(this, options);
    });
  }

  // OfflineAudioContext: one that renders, as fast as it can.
  function OfflineAudioContext(a, b, c3) {
    needNew(new.target, "OfflineAudioContext");
    var o;
    if (arguments.length === 1 && a !== null && typeof a === "object") o = a;
    else {
      if (arguments.length < 3) throw new TypeError("Failed to construct 'OfflineAudioContext': 3 arguments required, but only " + arguments.length + " present.");
      o = { numberOfChannels: a, length: b, sampleRate: c3 };
    }
    if (o.length === undefined) throw new TypeError("Failed to construct 'OfflineAudioContext': required member length is undefined.");
    if (o.sampleRate === undefined) throw new TypeError("Failed to construct 'OfflineAudioContext': required member sampleRate is undefined.");
    var ch = o.numberOfChannels === undefined ? 1 : enforced(o.numberOfChannels, "numberOfChannels");
    var len = enforced(o.length, "length"), rate = float(o.sampleRate, "sampleRate");
    if (ch < 1 || ch > 32) throw err("NotSupportedError", "Failed to construct 'OfflineAudioContext': The number of channels provided (" + ch + ") is outside the range [1, 32].");
    if (len < 1) throw err("NotSupportedError", "Failed to construct 'OfflineAudioContext': The number of frames provided (" + len + ") is less than the minimum bound (1).");
    if (rate < 3000 || rate > 768000) throw err("NotSupportedError", "Failed to construct 'OfflineAudioContext': The sampleRate provided (" + rate + ") is outside the range [3000, 768000].");
    var c = initContext(this, rate, ch, true, len);
    c.channels = ch;
  }
  iface("OfflineAudioContext", OfflineAudioContext, BaseAudioContext);
  var OC = OfflineAudioContext.prototype;
  ro(OC, "length", function () { return st(this).length; });
  handler(OC, "complete");
  def(OC, "startRendering", function startRendering() {
    var c = st(this);
    if (c.started) return Promise.reject(err("InvalidStateError", "Failed to execute 'startRendering': cannot call startRendering more than once"));
    if (c.state === "closed") return Promise.reject(err("InvalidStateError", "The context is closed."));
    c.started = true;
    return new Promise(function (res, rej) {
      c.done = { resolve: res, reject: rej };
      c.rendering = true;
      setState(c, "running");
      call.apply(null, ["render", c.id].concat(Array.from(c.suspends.keys())));
    });
  });
  def(OC, "suspend", function suspend(when) {
    var c = st(this);
    if (arguments.length < 1) return Promise.reject(new TypeError("Failed to execute 'suspend': 1 argument required."));
    var t;
    try { t = double(when, "suspendTime"); } catch (x) { return Promise.reject(x); }
    if (t < 0) return Promise.reject(err("InvalidStateError", "negative suspend time (" + t + ") is not allowed"));
    var frame = Math.floor(t * c.rate / Quantum) * Quantum;
    if (frame >= c.length) return Promise.reject(err("InvalidStateError", "cannot schedule a suspend at frame " + frame + " (" + t + " seconds) because it is greater than or equal to the total render duration of " + c.length + " frames"));
    var now = call("time", c.id) * c.rate;
    if (c.started && frame <= now) return Promise.reject(err("InvalidStateError", "cannot schedule a suspend at frame " + frame + " (" + t + " seconds) because it is earlier than the current frame of " + now));
    if (c.suspends.has(frame)) return Promise.reject(err("InvalidStateError", "cannot schedule more than one suspend at frame " + frame + " (" + t + " seconds)"));
    return new Promise(function (res) {
      c.suspends.set(frame, res);
      if (c.started) call("render", c.id, frame); // (another stop, as it renders)
    });
  });
  def(OC, "resume", function resume() {
    var c = st(this);
    if (c.state === "closed") return Promise.reject(err("InvalidStateError", "Cannot resume a closed context."));
    if (!c.started) return Promise.reject(err("InvalidStateError", "Cannot resume a context that has not started."));
    return new Promise(function (res) {
      if (c.state === "suspended" && c.atSuspend) {
        c.atSuspend = false;
        setState(c, "running");
        call("resumeRender", c.id);
      }
      res();
    });
  });

  // OfflineAudioCompletionEvent.
  function OfflineAudioCompletionEvent(type, init) {
    needNew(new.target, "OfflineAudioCompletionEvent");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'OfflineAudioCompletionEvent': 2 arguments required.");
    if (!init || !(init.renderedBuffer instanceof AudioBuffer)) throw new TypeError("Failed to construct 'OfflineAudioCompletionEvent': required member renderedBuffer is not an AudioBuffer.");
    var e = Reflect.construct(Event, [type, init], new.target);
    e[$] = { buffer: init.renderedBuffer };
    return e;
  }
  iface("OfflineAudioCompletionEvent", OfflineAudioCompletionEvent, Event);
  ro(OfflineAudioCompletionEvent.prototype, "renderedBuffer", function () { return st(this).buffer; });

  // ------------------------------------------------------- the engine's --
  host.audioHook(function (ctxId, nodeId, kind, data) {
    if (kind === "decoded" || kind === "decodeError") {
      var p = pending.get(nodeId);
      if (!p) return;
      pending.delete(nodeId);
      if (kind === "decodeError") {
        var e = err("EncodingError", "Unable to decode audio data");
        if (typeof p.error === "function") p.error(e);
        p.reject(e);
        return;
      }
      var b = bufferOf(data[0], data.slice(1).map(fromBytes));
      if (typeof p.success === "function") p.success(b);
      p.resolve(b);
      return;
    }
    if (kind === "module") {
      var add = pending.get("module " + nodeId);
      pending.delete("module " + nodeId);
      if (add) {
        if (data[0] === "") add.resolve();
        else add.reject(data[0] === "SyntaxError" ? new SyntaxError(data[1].replace(/^.*?Line \d+:\d+ /, "")) : err(data[0], data[1]));
      }
      return;
    }
    var c = contexts.get(ctxId);
    if (!c) return;
    if (kind === "registered") {
      c.processors.set(data[0], data[1]);
    } else if (kind === "processorerror") {
      var wn = c.nodes.get(nodeId);
      if (wn) fire(wn, new g.ErrorEvent("processorerror", { message: data[0], filename: data[1], lineno: data[2], colno: data[3] }));
    } else if (kind === "process") {
      var sp = c.nodes.get(nodeId), made = [];
      try {
        if (sp) made = process(sp, data[0], data.slice(1).map(fromBytes));
      } finally {
        call.apply(null, ["processed", c.id, nodeId].concat(made));
      }
    } else if (kind === "ended") {
      var n = c.nodes.get(nodeId);
      if (n) {
        c.nodes.delete(nodeId);
        n[$].ended = true;
        fire(n, new Event("ended"));
      }
    } else if (kind === "suspended") {
      var f = c.suspends.get(data);
      c.suspends.delete(data);
      c.atSuspend = true;
      c.state = "suspended";
      fire(c.self, new Event("statechange"));
      if (f) f();
    } else if (kind === "complete") {
      var buf = bufferOf(c.rate, data.map(fromBytes));
      c.rendering = false;
      c.closedAt = Math.ceil(c.length / Quantum) * Quantum / c.rate;
      contexts.delete(c.id);
      // Closed as the promise resolves; the events after.
      c.state = "closed";
      c.done.resolve(buf);
      later(function () {
        fire(c.self, new OfflineAudioCompletionEvent("complete", { renderedBuffer: buf }));
        fire(c.self, new Event("statechange"));
      });
    }
  });

  // ------------------------------------------------------------ AudioNode --
  var modes = ["max", "clamped-max", "explicit"], interps = ["speakers", "discrete"];
  var collector = g.FinalizationRegistry ? new g.FinalizationRegistry(function (h) { if (contexts.has(h[0])) call("release", h[0], h[1]); }) : null;

  function AudioNode() { noCtor(); }
  iface("AudioNode", AudioNode, EventTarget);
  var AN = AudioNode.prototype;
  // makeNode makes a node object of ctor's for context c, engine node id
  // (0: the destination), with layout l: inputs, outputs, cc, ccm, cci
  // and the rules its channel settings keep.
  function makeNode(ctor, c, kind, l, args) {
    var self = Object.create(ctor.prototype);
    var id = kind === 0 ? c.destId : call.apply(null, ["create", c.id, kind].concat(args || []));
    self[$] = { ctx: c, id: id, inputs: l.inputs, outputs: l.outputs, cc: l.cc, ccm: l.ccm, cci: l.cci, rules: l.rules || {}, params: {} };
    pushChannels(self[$]);
    if (collector && kind !== 0) collector.register(self, [c.id, id]);
    return self;
  }
  // (the base of a node subclass's constructor: options checked and set)
  function construct(nt, name, ctx, opts, kind, layout, args) {
    needNew(nt, name);
    if (!(ctx instanceof BaseAudioContext)) throw new TypeError("Failed to construct '" + name + "': parameter 1 is not of type 'BaseAudioContext'.");
    var o = dict(opts, name);
    var s = layout;
    s.rules = s.rules || {};
    // Channel options first (they throw before anything's made).
    var cc = s.cc, ccm = s.ccm, cci = s.cci;
    if (o.channelCount !== undefined) cc = checkCount(s.rules, enforced(o.channelCount, "channelCount"), cc);
    if (o.channelCountMode !== undefined) ccm = checkMode(s.rules, oneOf(o.channelCountMode, modes, "ChannelCountMode"), ccm);
    if (o.channelInterpretation !== undefined) cci = checkInterp(s.rules, oneOf(o.channelInterpretation, interps, "ChannelInterpretation"), cci);
    var c = st(ctx);
    var self = makeNode(nt, c, kind, { inputs: s.inputs, outputs: s.outputs, cc: cc, ccm: ccm, cci: cci, rules: s.rules }, args);
    return self;
  }
  function checkCount(rules, v, was) {
    if (rules.fixedCount) { if (v !== was) throw err(rules.fixedCount, "Failed to set the 'channelCount' property on 'AudioNode': channelCount cannot be changed from " + was + " to " + v); return v; }
    if (v === 0 || v > (rules.maxCount || 32)) throw err(rules.countErr || "NotSupportedError", "The channelCount provided (" + v + ") is outside the range [1, " + (rules.maxCount || 32) + "].");
    return v;
  }
  function checkMode(rules, v, was) {
    if (rules.fixedMode) { if (v !== was) throw err(rules.fixedMode, "Failed to set the 'channelCountMode' property on 'AudioNode': channelCountMode cannot be changed from '" + was + "' to '" + v + "'"); return v; }
    if (rules.noMax && v === "max") throw err("NotSupportedError", "The channelCountMode can't be 'max'.");
    return v;
  }
  function checkInterp(rules, v, was) {
    if (rules.fixedInterp) { if (v !== was) throw err(rules.fixedInterp, "The channelInterpretation can't be changed from '" + was + "'."); return v; }
    return v;
  }
  function pushChannels(s) {
    call("channels", s.ctx.id, s.id, s.cc, modes.indexOf(s.ccm), interps.indexOf(s.cci));
  }
  ro(AN, "context", function () { return st(this, "ctx").ctx.self; });
  ro(AN, "numberOfInputs", function () { return st(this, "ctx").inputs; });
  ro(AN, "numberOfOutputs", function () { return st(this, "ctx").outputs; });
  acc(AN, "channelCount", function () { return st(this, "ctx").cc; }, function (v) {
    var s = st(this, "ctx");
    v = enforced(v, "channelCount");
    if (s.rules.offlineDest && v !== s.cc) throw err("InvalidStateError", "The channelCount of an OfflineAudioContext's destination can't change.");
    if (s.maxChannels !== undefined && v === 0) throw err("NotSupportedError", "The channelCount can't be 0.");
    if (s.maxChannels !== undefined && v > s.maxChannels) throw err("IndexSizeError", "The channelCount provided (" + v + ") is outside the range [1, " + s.maxChannels + "].");
    s.cc = checkCount(s.rules, v, s.cc);
    pushChannels(s);
  });
  acc(AN, "channelCountMode", function () { return st(this, "ctx").ccm; }, function (v) {
    var s = st(this, "ctx");
    v = String(v);
    if (modes.indexOf(v) < 0) return;
    s.ccm = checkMode(s.rules, v, s.ccm);
    pushChannels(s);
  });
  acc(AN, "channelInterpretation", function () { return st(this, "ctx").cci; }, function (v) {
    var s = st(this, "ctx");
    v = String(v);
    if (interps.indexOf(v) < 0) return;
    s.cci = checkInterp(s.rules, v, s.cci);
    pushChannels(s);
  });
  def(AN, "connect", function connect(dest, output, input) {
    var s = st(this, "ctx");
    output = output === undefined ? 0 : enforced(output, "output");
    if (dest instanceof AudioParam) {
      var p = st(dest, "param");
      if (p.ctx !== s.ctx) throw err("InvalidAccessError", "Failed to execute 'connect' on 'AudioNode': cannot connect to an AudioParam belonging to a different audio context.");
      if (output >= s.outputs) throw err("IndexSizeError", "Failed to execute 'connect' on 'AudioNode': output index (" + output + ") exceeds number of outputs (" + s.outputs + ").");
      call("connect", s.ctx.id, s.id, output, p.node, 0, p.name);
      return undefined;
    }
    if (!(dest instanceof AudioNode)) throw new TypeError("Failed to execute 'connect' on 'AudioNode': parameter 1 is not of type 'AudioNode'.");
    var d = st(dest, "ctx");
    input = input === undefined ? 0 : enforced(input, "input");
    if (d.ctx !== s.ctx) throw err("InvalidAccessError", "Failed to execute 'connect' on 'AudioNode': cannot connect to an AudioNode belonging to a different audio context.");
    if (output >= s.outputs) throw err("IndexSizeError", "Failed to execute 'connect' on 'AudioNode': output index (" + output + ") exceeds number of outputs (" + s.outputs + ").");
    if (input >= d.inputs) throw err("IndexSizeError", "Failed to execute 'connect' on 'AudioNode': input index (" + input + ") exceeds number of inputs (" + d.inputs + ").");
    if (s.size && !s.outs) throw err("InvalidAccessError", "Failed to execute 'connect' on 'AudioNode': cannot connect a ScriptProcessorNode with 0 output channels to any destination node.");
    call("connect", s.ctx.id, s.id, output, d.id, input, "");
    return dest;
  });
  def(AN, "disconnect", function disconnect(a, b, c3) {
    var s = st(this, "ctx");
    var n = arguments.length;
    if (n === 0) { call("disconnect", s.ctx.id, s.id, -1, 0, -1, ""); return; }
    if (typeof a === "number" || !(a instanceof AudioNode || a instanceof AudioParam)) {
      if (a !== null && typeof a === "object") throw new TypeError("Failed to execute 'disconnect' on 'AudioNode': parameter 1 is not of type 'AudioNode'.");
      var out = enforced(a, "output");
      if (out >= s.outputs) throw err("IndexSizeError", "Failed to execute 'disconnect' on 'AudioNode': The output index provided (" + out + ") is outside the range [0, " + (s.outputs - 1) + "].");
      call("disconnect", s.ctx.id, s.id, out, 0, -1, "");
      return;
    }
    var o = n > 1 ? enforced(b, "output") : -1;
    if (o >= s.outputs) throw err("IndexSizeError", "Failed to execute 'disconnect' on 'AudioNode': The output index provided (" + o + ") is outside the range [0, " + (s.outputs - 1) + "].");
    var found;
    if (a instanceof AudioParam) {
      var p = st(a, "param");
      found = call("disconnect", s.ctx.id, s.id, o, p.node, -1, p.name);
    } else {
      var d = st(a, "ctx");
      var i = n > 2 ? enforced(c3, "input") : -1;
      if (i >= d.inputs) throw err("IndexSizeError", "Failed to execute 'disconnect' on 'AudioNode': The input index provided (" + i + ") is outside the range [0, " + (d.inputs - 1) + "].");
      found = d.ctx === s.ctx && call("disconnect", s.ctx.id, s.id, o, d.id, i, "");
    }
    if (!found) throw err("InvalidAccessError", "Failed to execute 'disconnect' on 'AudioNode': the given destination is not connected.");
  });

  function AudioDestinationNode() { noCtor(); }
  iface("AudioDestinationNode", AudioDestinationNode, AudioNode);
  ro(AudioDestinationNode.prototype, "maxChannelCount", function () { return st(this, "ctx").maxChannels; });

  // ----------------------------------------------------------- AudioParam --
  var FLT = 3.4028234663852886e38;
  function makeParam(c, node, name, def_, min, max, rate, fixed) {
    var p = Object.create(AudioParam.prototype);
    p[$] = { param: true, ctx: c, node: node, name: name, def: Math.fround(def_), min: Math.fround(min), max: Math.fround(max), rate: rate, fixed: fixed };
    if (rate === "k-rate") call("param", c.id, node, name, "rate", false);
    return p;
  }
  function AudioParam() { noCtor(); }
  iface("AudioParam", AudioParam);
  var AP = AudioParam.prototype;
  function pcall(p, op) { return call.apply(null, ["param", p.ctx.id, p.node, p.name, op].concat(Array.prototype.slice.call(arguments, 2))); }
  function when(p, t) { return Math.max(t, 0); }
  acc(AP, "value", function () { return pcall(st(this, "param"), "get"); }, function (v) {
    var p = st(this, "param");
    pcall(p, "set", float(v, "value"));
  });
  ro(AP, "defaultValue", function () { return st(this, "param").def; });
  ro(AP, "minValue", function () { return st(this, "param").min; });
  ro(AP, "maxValue", function () { return st(this, "param").max; });
  acc(AP, "automationRate", function () { return st(this, "param").rate; }, function (v) {
    var p = st(this, "param");
    v = String(v);
    if (v !== "a-rate" && v !== "k-rate") return;
    if (p.fixed && v !== p.rate) throw err("InvalidStateError", "Failed to set the 'automationRate' property on 'AudioParam': automationRate cannot be changed from \"" + p.rate + "\" for this param.");
    p.rate = v;
    pcall(p, "rate", v === "a-rate");
  });
  function time(v, what) {
    v = double(v, what);
    if (v < 0) throw new RangeError("Failed to execute on 'AudioParam': The " + what + " provided (" + v + ") is less than the minimum bound (0).");
    return v;
  }
  def(AP, "setValueAtTime", function setValueAtTime(value, startTime) {
    var p = st(this, "param");
    var v = float(value, "value"), t = time(startTime, "startTime");
    pcall(p, "setAt", v, t);
    return this;
  });
  def(AP, "linearRampToValueAtTime", function linearRampToValueAtTime(value, endTime) {
    var p = st(this, "param");
    var v = float(value, "value"), t = time(endTime, "endTime");
    pcall(p, "linear", v, t);
    return this;
  });
  def(AP, "exponentialRampToValueAtTime", function exponentialRampToValueAtTime(value, endTime) {
    var p = st(this, "param");
    var v = float(value, "value"), t = time(endTime, "endTime");
    if (v === 0) throw new RangeError("Failed to execute 'exponentialRampToValueAtTime' on 'AudioParam': The float target value provided (0) should not be in the range (-1.40130e-45, 1.40130e-45).");
    pcall(p, "exp", v, t);
    return this;
  });
  def(AP, "setTargetAtTime", function setTargetAtTime(target, startTime, timeConstant) {
    var p = st(this, "param");
    var v = float(target, "target"), t = time(startTime, "startTime"), tc = double(timeConstant, "timeConstant");
    if (tc < 0) throw new RangeError("Failed to execute 'setTargetAtTime' on 'AudioParam': Time constant must be non-negative.");
    pcall(p, "target", v, t, tc);
    return this;
  });
  def(AP, "setValueCurveAtTime", function setValueCurveAtTime(values, startTime, duration) {
    var p = st(this, "param");
    if (values === null || typeof values !== "object" || typeof values[Symbol.iterator] !== "function") throw new TypeError("Failed to execute 'setValueCurveAtTime' on 'AudioParam': The provided value cannot be converted to a sequence.");
    var arr = Array.from(values, function (x) { return float(x, "values"); });
    var t = time(startTime, "startTime"), d = double(duration, "duration");
    if (d <= 0) throw new RangeError("Failed to execute 'setValueCurveAtTime' on 'AudioParam': The duration provided (" + d + ") is less than or equal to the minimum bound (0).");
    if (arr.length < 2) throw err("InvalidStateError", "Failed to execute 'setValueCurveAtTime' on 'AudioParam': The curve length provided (" + arr.length + ") is less than the minimum bound (2).");
    pcall(p, "curve", bytesOf(arr), t, d);
    return this;
  });
  def(AP, "cancelScheduledValues", function cancelScheduledValues(cancelTime) {
    var p = st(this, "param");
    pcall(p, "cancel", time(cancelTime, "cancelTime"));
    return this;
  });
  def(AP, "cancelAndHoldAtTime", function cancelAndHoldAtTime(cancelTime) {
    var p = st(this, "param");
    pcall(p, "hold", time(cancelTime, "cancelTime"));
    return this;
  });

  // (a node's params: given in its constructor's options, or their
  // defaults; each a read-only attribute)
  function params(self, o, list) {
    var s = self[$];
    list.forEach(function (d) {
      var p = makeParam(s.ctx, s.id, d[0], d[1], d[2], d[3], d[4] || "a-rate", !!d[5]);
      s.params[d[0]] = p;
      var v = o[d[0]];
      if (v !== undefined) {
        v = float(v, d[0]);
        if (v !== Math.fround(d[1])) call("param", s.ctx.id, s.id, d[0], "set", v);
      }
    });
  }
  function paramAttrs(proto, names) {
    names.forEach(function (k) { ro(proto, k, function () { return st(this, "ctx").params[k]; }); });
  }

  // --------------------------------------------------------- AudioBuffer --
  function AudioBuffer(options) {
    needNew(new.target, "AudioBuffer");
    if (options === null || typeof options !== "object") throw new TypeError("Failed to construct 'AudioBuffer': 1 argument required, but only 0 present.");
    if (options.length === undefined) throw new TypeError("Failed to construct 'AudioBuffer': required member length is undefined.");
    if (options.sampleRate === undefined) throw new TypeError("Failed to construct 'AudioBuffer': required member sampleRate is undefined.");
    var ch = options.numberOfChannels === undefined ? 1 : enforced(options.numberOfChannels, "numberOfChannels");
    var len = enforced(options.length, "length"), rate = float(options.sampleRate, "sampleRate");
    if (ch < 1 || ch > 32) throw err("NotSupportedError", "Failed to construct 'AudioBuffer': The number of channels provided (" + ch + ") is outside the range [1, 32].");
    if (len < 1) throw err("NotSupportedError", "Failed to construct 'AudioBuffer': The number of frames provided (" + len + ") is less than or equal to the minimum bound (0).");
    if (rate < 3000 || rate > 768000) throw err("NotSupportedError", "Failed to construct 'AudioBuffer': The sample rate provided (" + rate + ") is outside the range [3000, 768000].");
    var chans = [];
    for (var i = 0; i < ch; i++) chans.push(new F32(len));
    this[$] = { buffer: true, rate: rate, length: len, chans: chans };
  }
  iface("AudioBuffer", AudioBuffer);
  var AB = AudioBuffer.prototype;
  function bufferOf(rate, chans) {
    var b = Object.create(AB);
    b[$] = { buffer: true, rate: rate, length: chans.length ? chans[0].length : 0, chans: chans };
    return b;
  }
  ro(AB, "sampleRate", function () { return st(this, "buffer").rate; });
  ro(AB, "length", function () { return st(this, "buffer").length; });
  ro(AB, "duration", function () { var b = st(this, "buffer"); return b.length / b.rate; });
  ro(AB, "numberOfChannels", function () { return st(this, "buffer").chans.length; });
  def(AB, "getChannelData", function getChannelData(ch) {
    var b = st(this, "buffer");
    ch = enforced(ch, "channel");
    if (ch >= b.chans.length) throw err("IndexSizeError", "Failed to execute 'getChannelData' on 'AudioBuffer': channel index (" + ch + ") exceeds number of channels (" + b.chans.length + ")");
    return b.chans[ch];
  });
  def(AB, "copyFromChannel", function copyFromChannel(dest, ch, start) {
    var b = st(this, "buffer");
    f32Arg(dest, "copyFromChannel");
    ch = enforced(ch, "channelNumber");
    start = start === undefined ? 0 : enforced(start, "bufferOffset");
    if (ch >= b.chans.length) throw err("IndexSizeError", "Failed to execute 'copyFromChannel' on 'AudioBuffer': The channelNumber provided (" + ch + ") is outside the range [0, " + (b.chans.length - 1) + "].");
    if (start >= b.length) return;
    var src = b.chans[ch].subarray(start, start + dest.length);
    dest.set(src);
  });
  def(AB, "copyToChannel", function copyToChannel(src, ch, start) {
    var b = st(this, "buffer");
    f32Arg(src, "copyToChannel");
    ch = enforced(ch, "channelNumber");
    start = start === undefined ? 0 : enforced(start, "bufferOffset");
    if (ch >= b.chans.length) throw err("IndexSizeError", "Failed to execute 'copyToChannel' on 'AudioBuffer': The channelNumber provided (" + ch + ") is outside the range [0, " + (b.chans.length - 1) + "].");
    if (start >= b.length) return;
    b.chans[ch].set(src.subarray(0, Math.min(src.length, b.length - start)), start);
  });
  // (what a node takes of a buffer: its rate, then each channel's bytes)
  function bufferArgs(b) {
    var s = st(b, "buffer");
    return [s.rate].concat(s.chans.map(function (c) { return bytesOf(c); }));
  }

  // -------------------------------------------------------- PeriodicWave --
  function PeriodicWave(ctx, options) {
    needNew(new.target, "PeriodicWave");
    if (!(ctx instanceof BaseAudioContext)) throw new TypeError("Failed to construct 'PeriodicWave': parameter 1 is not of type 'BaseAudioContext'.");
    var o = dict(options, "PeriodicWave");
    var real = o.real === undefined ? null : Array.from(o.real, function (x) { return float(x, "real"); });
    var imag = o.imag === undefined ? null : Array.from(o.imag, function (x) { return float(x, "imag"); });
    if (real && imag && real.length !== imag.length) throw err("IndexSizeError", "Failed to construct 'PeriodicWave': length of real array (" + real.length + ") and length of imaginary array (" + imag.length + ") must match.");
    if (real && real.length < 2 || imag && imag.length < 2) throw err("IndexSizeError", "Failed to construct 'PeriodicWave': The length of the array must be at least 2.");
    if (!real && !imag) { real = [0, 0]; imag = [0, 1]; }
    if (!real) real = imag.map(function () { return 0; });
    if (!imag) imag = real.map(function () { return 0; });
    var c = st(ctx);
    this[$] = { wave: true, id: call("wave", c.id, bytesOf(real), bytesOf(imag), !o.disableNormalization), ctx: c };
  }
  iface("PeriodicWave", PeriodicWave);

  // -------------------------------------------------------- AudioListener --
  function AudioListener() { noCtor(); }
  iface("AudioListener", AudioListener);
  var AL = AudioListener.prototype;
  ["positionX", "positionY", "positionZ", "forwardX", "forwardY", "forwardZ", "upX", "upY", "upZ"].forEach(function (k) {
    ro(AL, k, function () { return st(this, "listener").params[k]; });
  });
  def(AL, "setPosition", function setPosition(x, y, z) {
    var p = st(this, "listener").params;
    x = float(x, "x"); y = float(y, "y"); z = float(z, "z");
    p.positionX.value = x; p.positionY.value = y; p.positionZ.value = z;
  });
  def(AL, "setOrientation", function setOrientation(x, y, z, ux, uy, uz) {
    var p = st(this, "listener").params;
    x = float(x, "x"); y = float(y, "y"); z = float(z, "z");
    ux = float(ux, "xUp"); uy = float(uy, "yUp"); uz = float(uz, "zUp");
    p.forwardX.value = x; p.forwardY.value = y; p.forwardZ.value = z;
    p.upX.value = ux; p.upY.value = uy; p.upZ.value = uz;
  });

  // -------------------------------------------------------------- nodes --
  var std = { inputs: 1, outputs: 1, cc: 2, ccm: "max", cci: "speakers" };
  function layout(o) { return Object.assign({}, std, o); }
  var stereoOnly = { maxCount: 2, countErr: "NotSupportedError", noMax: true };

  function GainNode(ctx, options) {
    var self = construct(new.target, "GainNode", ctx, options, "gain", layout());
    params(self, dict(options, "GainNode"), [["gain", 1, -FLT, FLT]]);
    return self;
  }
  iface("GainNode", GainNode, AudioNode);
  paramAttrs(GainNode.prototype, ["gain"]);

  function DelayNode(ctx, options) {
    var o = dict(options, "DelayNode");
    var max = o.maxDelayTime === undefined ? 1 : double(o.maxDelayTime, "maxDelayTime");
    if (max <= 0 || max >= 180) throw err("NotSupportedError", "Failed to construct 'DelayNode': The max delay time provided (" + max + ") is outside the range (0, 180).");
    var self = construct(new.target, "DelayNode", ctx, options, "delay", layout(), [max]);
    params(self, o, [["delayTime", 0, 0, max]]);
    return self;
  }
  iface("DelayNode", DelayNode, AudioNode);
  paramAttrs(DelayNode.prototype, ["delayTime"]);

  // (scheduled sources: start, stop, onended)
  function AudioScheduledSourceNode() { noCtor(); }
  iface("AudioScheduledSourceNode", AudioScheduledSourceNode, AudioNode);
  var SS = AudioScheduledSourceNode.prototype;
  handler(SS, "ended");
  def(SS, "start", function start(when) {
    var s = st(this, "ctx");
    if (s.startedAt !== undefined) throw err("InvalidStateError", "Failed to execute 'start' on 'AudioScheduledSourceNode': cannot call start more than once.");
    var t = when === undefined ? 0 : double(when, "when");
    if (t < 0) throw new RangeError("Failed to execute 'start' on 'AudioScheduledSourceNode': The start time provided (" + t + ") is less than the minimum bound (0).");
    s.startedAt = t;
    s.ctx.nodes.set(s.id, this);
    call("start", s.ctx.id, s.id, t);
  });
  def(SS, "stop", function stop(when) {
    var s = st(this, "ctx");
    if (s.startedAt === undefined) throw err("InvalidStateError", "Failed to execute 'stop' on 'AudioScheduledSourceNode': cannot call stop without calling start first.");
    var t = when === undefined ? 0 : double(when, "when");
    if (t < 0) throw new RangeError("Failed to execute 'stop' on 'AudioScheduledSourceNode': The stop time provided (" + t + ") is less than the minimum bound (0).");
    call("stop", s.ctx.id, s.id, t);
  });

  function ConstantSourceNode(ctx, options) {
    var self = construct(new.target, "ConstantSourceNode", ctx, options, "constant", layout({ inputs: 0 }));
    params(self, dict(options, "ConstantSourceNode"), [["offset", 1, -FLT, FLT]]);
    return self;
  }
  iface("ConstantSourceNode", ConstantSourceNode, AudioScheduledSourceNode);
  paramAttrs(ConstantSourceNode.prototype, ["offset"]);

  var oscTypes = ["sine", "square", "sawtooth", "triangle", "custom"];
  function OscillatorNode(ctx, options) {
    var o = dict(options, "OscillatorNode");
    var type = o.type === undefined ? "sine" : oneOf(o.type, oscTypes, "OscillatorType");
    if (type === "custom" && !o.periodicWave) throw err("InvalidStateError", "Failed to construct 'OscillatorNode': A PeriodicWave must be specified if the type is set to \"custom\"");
    if (o.periodicWave !== undefined && !(o.periodicWave instanceof PeriodicWave)) throw new TypeError("Failed to construct 'OscillatorNode': member periodicWave is not of type PeriodicWave.");
    var self = construct(new.target, "OscillatorNode", ctx, options, "oscillator", layout({ inputs: 0 }));
    var nyq = st(ctx).rate / 2;
    params(self, o, [["frequency", 440, -nyq, nyq], ["detune", 0, -153600, 153600]]);
    var s = self[$];
    s.type = "sine";
    if (o.periodicWave) setWave(self, o.periodicWave);
    else if (type !== "sine") setType(s, type);
    return self;
  }
  iface("OscillatorNode", OscillatorNode, AudioScheduledSourceNode);
  var ON = OscillatorNode.prototype;
  paramAttrs(ON, ["frequency", "detune"]);
  function setType(s, type) { s.type = type; call("setWave", s.ctx.id, s.id, call("wave", s.ctx.id, type)); }
  function setWave(self, w) {
    var s = self[$], ws = st(w, "wave");
    s.type = "custom";
    call("setWave", s.ctx.id, s.id, ws.id);
  }
  acc(ON, "type", function () { return st(this, "ctx").type; }, function (v) {
    var s = st(this, "ctx");
    v = String(v);
    if (oscTypes.indexOf(v) < 0) return;
    if (v === "custom") throw err("InvalidStateError", "Failed to set the 'type' property on 'OscillatorNode': 'type' cannot be set directly to 'custom'.  Use setPeriodicWave() to create a custom Oscillator type.");
    setType(s, v);
  });
  def(ON, "setPeriodicWave", function setPeriodicWave(w) {
    st(this, "ctx");
    if (!(w instanceof PeriodicWave)) throw new TypeError("Failed to execute 'setPeriodicWave' on 'OscillatorNode': parameter 1 is not of type 'PeriodicWave'.");
    setWave(this, w);
  });

  function AudioBufferSourceNode(ctx, options) {
    var o = dict(options, "AudioBufferSourceNode");
    if (o.buffer !== undefined && o.buffer !== null && !(o.buffer instanceof AudioBuffer)) throw new TypeError("Failed to construct 'AudioBufferSourceNode': member buffer is not of type AudioBuffer.");
    var self = construct(new.target, "AudioBufferSourceNode", ctx, options, "buffersource", layout({ inputs: 0 }));
    params(self, o, [["playbackRate", 1, -FLT, FLT, "k-rate", true], ["detune", 0, -FLT, FLT, "k-rate", true]]);
    var s = self[$];
    s.buffer = null;
    s.loop = !!o.loop;
    s.loopStart = o.loopStart === undefined ? 0 : double(o.loopStart, "loopStart");
    s.loopEnd = o.loopEnd === undefined ? 0 : double(o.loopEnd, "loopEnd");
    pushLoop(s);
    if (o.buffer) self.buffer = o.buffer;
    return self;
  }
  iface("AudioBufferSourceNode", AudioBufferSourceNode, AudioScheduledSourceNode);
  var BS = AudioBufferSourceNode.prototype;
  paramAttrs(BS, ["playbackRate", "detune"]);
  function pushLoop(s) { call("loop", s.ctx.id, s.id, s.loop, s.loopStart, s.loopEnd); }
  acc(BS, "buffer", function () { return st(this, "ctx").buffer; }, function (b) {
    var s = st(this, "ctx");
    if (b !== null && !(b instanceof AudioBuffer)) throw new TypeError("Failed to set the 'buffer' property on 'AudioBufferSourceNode': The provided value is not of type 'AudioBuffer'.");
    if (b !== null && s.bufferSet) throw err("InvalidStateError", "Failed to set the 'buffer' property on 'AudioBufferSourceNode': Cannot set buffer to non-null after it has been already been set to a non-null buffer");
    s.buffer = b;
    if (b) s.bufferSet = true;
    if (b && s.startedAt !== undefined) acquire(b);
    call.apply(null, ["buffer", s.ctx.id, s.id].concat(b ? bufferArgs(b) : []));
  });
  acc(BS, "loop", function () { return st(this, "ctx").loop; }, function (v) { var s = st(this, "ctx"); s.loop = !!v; pushLoop(s); });
  acc(BS, "loopStart", function () { return st(this, "ctx").loopStart; }, function (v) { var s = st(this, "ctx"); s.loopStart = double(v, "loopStart"); pushLoop(s); });
  acc(BS, "loopEnd", function () { return st(this, "ctx").loopEnd; }, function (v) { var s = st(this, "ctx"); s.loopEnd = double(v, "loopEnd"); pushLoop(s); });
  def(BS, "start", function start(when, offset, duration) {
    var s = st(this, "ctx");
    if (s.startedAt !== undefined) throw err("InvalidStateError", "Failed to execute 'start' on 'AudioBufferSourceNode': cannot call start more than once.");
    var t = when === undefined ? 0 : double(when, "when");
    var off = offset === undefined ? 0 : double(offset, "offset");
    var dur = duration === undefined ? Infinity : double(duration, "duration");
    if (t < 0) throw new RangeError("Failed to execute 'start' on 'AudioBufferSourceNode': The start time provided (" + t + ") is less than the minimum bound (0).");
    if (off < 0) throw new RangeError("Failed to execute 'start' on 'AudioBufferSourceNode': The offset provided (" + off + ") is less than the minimum bound (0).");
    if (dur < 0) throw new RangeError("Failed to execute 'start' on 'AudioBufferSourceNode': The duration provided (" + dur + ") is less than the minimum bound (0).");
    s.startedAt = t;
    s.ctx.nodes.set(s.id, this);
    // (the buffer's contents as they are now are what plays)
    if (s.buffer) {
      acquire(s.buffer);
      call.apply(null, ["buffer", s.ctx.id, s.id].concat(bufferArgs(s.buffer)));
    }
    call("start", s.ctx.id, s.id, t, off, dur);
  });

  var biquadTypes = ["lowpass", "highpass", "bandpass", "lowshelf", "highshelf", "peaking", "notch", "allpass"];
  function BiquadFilterNode(ctx, options) {
    var o = dict(options, "BiquadFilterNode");
    var type = o.type === undefined ? "lowpass" : oneOf(o.type, biquadTypes, "BiquadFilterType");
    var self = construct(new.target, "BiquadFilterNode", ctx, options, "biquad", layout());
    var nyq = st(ctx).rate / 2;
    params(self, o, [["frequency", 350, 0, nyq], ["detune", 0, -1200 * Math.log2(FLT), 1200 * Math.log2(FLT)], ["Q", 1, -FLT, FLT], ["gain", 0, -FLT, 40 * Math.log10(FLT)]]);
    self[$].type = type;
    if (type !== "lowpass") call("biquadType", self[$].ctx.id, self[$].id, type);
    return self;
  }
  iface("BiquadFilterNode", BiquadFilterNode, AudioNode);
  var BQ = BiquadFilterNode.prototype;
  paramAttrs(BQ, ["frequency", "detune", "Q", "gain"]);
  acc(BQ, "type", function () { return st(this, "ctx").type; }, function (v) {
    var s = st(this, "ctx");
    v = String(v);
    if (biquadTypes.indexOf(v) < 0) return;
    s.type = v;
    call("biquadType", s.ctx.id, s.id, v);
  });
  function responseOf(self, kind, f, mag, ph) {
    var s = st(self, "ctx");
    f32Arg(f, "getFrequencyResponse"); f32Arg(mag, "getFrequencyResponse"); f32Arg(ph, "getFrequencyResponse");
    if (mag.length !== f.length || ph.length !== f.length) throw err("InvalidAccessError", "Failed to execute 'getFrequencyResponse': The arrays must be the same length.");
    var r = call("response", s.ctx.id, s.id, bytesOf(f), kind);
    mag.set(fromBytes(r[0]));
    ph.set(fromBytes(r[1]));
  }
  def(BQ, "getFrequencyResponse", function getFrequencyResponse(f, mag, ph) { responseOf(this, "biquad", f, mag, ph); });

  function IIRFilterNode(ctx, options) {
    needNew(new.target, "IIRFilterNode");
    var o = dict(options, "IIRFilterNode");
    if (o.feedforward === undefined) throw new TypeError("Failed to construct 'IIRFilterNode': required member feedforward is undefined.");
    if (o.feedback === undefined) throw new TypeError("Failed to construct 'IIRFilterNode': required member feedback is undefined.");
    var ff = Array.from(o.feedforward, function (x) { return double(x, "feedforward"); });
    var fb = Array.from(o.feedback, function (x) { return double(x, "feedback"); });
    if (ff.length === 0 || ff.length > 20) throw err("NotSupportedError", "Failed to construct 'IIRFilterNode': The number of feedforward coefficients provided (" + ff.length + ") is outside the range [1, 20].");
    if (fb.length === 0 || fb.length > 20) throw err("NotSupportedError", "Failed to construct 'IIRFilterNode': The number of feedback coefficients provided (" + fb.length + ") is outside the range [1, 20].");
    if (ff.every(function (x) { return x === 0; })) throw err("InvalidStateError", "Failed to construct 'IIRFilterNode': At least one feedforward coefficient must be non-zero.");
    if (fb[0] === 0) throw err("InvalidStateError", "Failed to construct 'IIRFilterNode': First feedback coefficient cannot be zero.");
    // (the coefficients go as doubles: two floats' bytes would lose them)
    return construct(new.target, "IIRFilterNode", ctx, options, "iir", layout(), [bytes64(ff), bytes64(fb)]);
  }
  iface("IIRFilterNode", IIRFilterNode, AudioNode);
  def(IIRFilterNode.prototype, "getFrequencyResponse", function getFrequencyResponse(f, mag, ph) { responseOf(this, "iir", f, mag, ph); });

  var oversamples = ["none", "2x", "4x"];
  function WaveShaperNode(ctx, options) {
    var o = dict(options, "WaveShaperNode");
    var os = o.oversample === undefined ? "none" : oneOf(o.oversample, oversamples, "OverSampleType");
    var curve = null;
    if (o.curve !== undefined && o.curve !== null) {
      curve = new F32(Array.from(o.curve, function (x) { return float(x, "curve"); }));
      if (curve.length < 2) throw err("InvalidStateError", "Failed to construct 'WaveShaperNode': The curve length provided (" + curve.length + ") is less than the minimum bound (2).");
    }
    var self = construct(new.target, "WaveShaperNode", ctx, options, "waveshaper", layout());
    var s = self[$];
    s.curve = curve;
    s.oversample = os;
    pushCurve(s);
    return self;
  }
  iface("WaveShaperNode", WaveShaperNode, AudioNode);
  var WS = WaveShaperNode.prototype;
  function pushCurve(s) { call("curve", s.ctx.id, s.id, s.curve ? bytesOf(s.curve) : null, s.oversample); }
  acc(WS, "curve", function () { return st(this, "ctx").curve; }, function (v) {
    var s = st(this, "ctx");
    if (v !== null && !(v instanceof F32)) throw new TypeError("Failed to set the 'curve' property on 'WaveShaperNode': The provided value is not of type 'Float32Array'.");
    if (v !== null && s.curveSet) throw err("InvalidStateError", "Failed to set the 'curve' property on 'WaveShaperNode': A curve has already been set.");
    if (v !== null && v.length < 2) throw err("InvalidStateError", "Failed to set the 'curve' property on 'WaveShaperNode': The curve length provided (" + v.length + ") is less than the minimum bound (2).");
    s.curve = v === null ? null : new F32(v);
    if (v !== null) s.curveSet = true;
    pushCurve(s);
  });
  acc(WS, "oversample", function () { return st(this, "ctx").oversample; }, function (v) {
    var s = st(this, "ctx");
    v = String(v);
    if (oversamples.indexOf(v) < 0) return;
    s.oversample = v;
    pushCurve(s);
  });

  function StereoPannerNode(ctx, options) {
    var self = construct(new.target, "StereoPannerNode", ctx, options, "stereopanner", layout({ ccm: "clamped-max", rules: stereoOnly }));
    params(self, dict(options, "StereoPannerNode"), [["pan", 0, -1, 1]]);
    return self;
  }
  iface("StereoPannerNode", StereoPannerNode, AudioNode);
  paramAttrs(StereoPannerNode.prototype, ["pan"]);

  var panModels = ["equalpower", "HRTF"], distModels = ["linear", "inverse", "exponential"];
  function PannerNode(ctx, options) {
    var o = dict(options, "PannerNode");
    var self = construct(new.target, "PannerNode", ctx, options, "panner", layout({ ccm: "clamped-max", rules: stereoOnly }));
    params(self, o, [["positionX", 0, -FLT, FLT], ["positionY", 0, -FLT, FLT], ["positionZ", 0, -FLT, FLT],
      ["orientationX", 1, -FLT, FLT], ["orientationY", 0, -FLT, FLT], ["orientationZ", 0, -FLT, FLT]]);
    var s = self[$];
    s.model = "equalpower"; s.distance = "inverse"; s.ref = 1; s.maxD = 10000; s.rolloff = 1; s.inner = 360; s.outer = 360; s.outerGain = 0;
    if (o.panningModel !== undefined) s.model = oneOf(o.panningModel, panModels, "PanningModelType");
    if (o.distanceModel !== undefined) s.distance = oneOf(o.distanceModel, distModels, "DistanceModelType");
    if (o.refDistance !== undefined) self.refDistance = o.refDistance;
    if (o.maxDistance !== undefined) self.maxDistance = o.maxDistance;
    if (o.rolloffFactor !== undefined) self.rolloffFactor = o.rolloffFactor;
    if (o.coneInnerAngle !== undefined) s.inner = double(o.coneInnerAngle, "coneInnerAngle");
    if (o.coneOuterAngle !== undefined) s.outer = double(o.coneOuterAngle, "coneOuterAngle");
    if (o.coneOuterGain !== undefined) self.coneOuterGain = o.coneOuterGain;
    pushPanner(s);
    return self;
  }
  iface("PannerNode", PannerNode, AudioNode);
  var PN = PannerNode.prototype;
  paramAttrs(PN, ["positionX", "positionY", "positionZ", "orientationX", "orientationY", "orientationZ"]);
  function pushPanner(s) { call("panner", s.ctx.id, s.id, s.model, s.distance, s.ref, s.maxD, s.rolloff, s.inner, s.outer, s.outerGain); }
  function pannerAttr(name, key, check, values) {
    acc(PN, name, function () { return st(this, "ctx")[key]; }, function (v) {
      var s = st(this, "ctx");
      if (values) { v = String(v); if (values.indexOf(v) < 0) return; }
      else { v = double(v, name); if (check) check(v); }
      s[key] = v;
      pushPanner(s);
    });
  }
  pannerAttr("panningModel", "model", null, panModels);
  pannerAttr("distanceModel", "distance", null, distModels);
  pannerAttr("refDistance", "ref", function (v) { if (v < 0) throw new RangeError("The refDistance provided (" + v + ") is less than the minimum bound (0)."); });
  pannerAttr("maxDistance", "maxD", function (v) { if (v <= 0) throw new RangeError("The maxDistance provided (" + v + ") is less than or equal to the minimum bound (0)."); });
  pannerAttr("rolloffFactor", "rolloff", function (v) { if (v < 0) throw new RangeError("The rolloffFactor provided (" + v + ") is less than the minimum bound (0)."); });
  pannerAttr("coneInnerAngle", "inner");
  pannerAttr("coneOuterAngle", "outer");
  pannerAttr("coneOuterGain", "outerGain", function (v) { if (v < 0 || v > 1) throw err("InvalidStateError", "The coneOuterGain provided (" + v + ") is outside the range [0, 1]."); });
  // (all three converted, then set)
  def(PN, "setPosition", function setPosition(x, y, z) {
    var p = st(this, "ctx").params;
    x = float(x, "x"); y = float(y, "y"); z = float(z, "z");
    p.positionX.value = x; p.positionY.value = y; p.positionZ.value = z;
  });
  def(PN, "setOrientation", function setOrientation(x, y, z) {
    var p = st(this, "ctx").params;
    x = float(x, "x"); y = float(y, "y"); z = float(z, "z");
    p.orientationX.value = x; p.orientationY.value = y; p.orientationZ.value = z;
  });

  function AnalyserNode(ctx, options) {
    var o = dict(options, "AnalyserNode");
    var self = construct(new.target, "AnalyserNode", ctx, options, "analyser", layout());
    var s = self[$];
    s.fft = 2048; s.minDB = -100; s.maxDB = -30; s.smoothing = 0.8;
    if (o.fftSize !== undefined) self.fftSize = o.fftSize;
    var mn = o.minDecibels === undefined ? -100 : double(o.minDecibels, "minDecibels");
    var mx = o.maxDecibels === undefined ? -30 : double(o.maxDecibels, "maxDecibels");
    if (mn >= mx) throw err("IndexSizeError", "Failed to construct 'AnalyserNode': minDecibels (" + mn + ") must be less than maxDecibels (" + mx + ").");
    s.minDB = mn; s.maxDB = mx;
    if (o.smoothingTimeConstant !== undefined) self.smoothingTimeConstant = o.smoothingTimeConstant;
    pushAnalyser(s);
    return self;
  }
  iface("AnalyserNode", AnalyserNode, AudioNode);
  var AZ = AnalyserNode.prototype;
  function pushAnalyser(s) { call("analyser", s.ctx.id, s.id, s.fft, s.minDB, s.maxDB, s.smoothing); }
  acc(AZ, "fftSize", function () { return st(this, "ctx").fft; }, function (v) {
    var s = st(this, "ctx");
    v = enforced(v, "fftSize");
    if (v < 32 || v > 32768 || (v & (v - 1))) throw err("IndexSizeError", "Failed to set the 'fftSize' property on 'AnalyserNode': The value provided (" + v + ") is not a power of two in the range [32, 32768].");
    s.fft = v;
    pushAnalyser(s);
  });
  ro(AZ, "frequencyBinCount", function () { return st(this, "ctx").fft / 2; });
  acc(AZ, "minDecibels", function () { return st(this, "ctx").minDB; }, function (v) {
    var s = st(this, "ctx");
    v = double(v, "minDecibels");
    if (v >= s.maxDB) throw err("IndexSizeError", "Failed to set the 'minDecibels' property on 'AnalyserNode': The minDecibels provided (" + v + ") is greater than or equal to the maxDecibels (" + s.maxDB + ").");
    s.minDB = v;
    pushAnalyser(s);
  });
  acc(AZ, "maxDecibels", function () { return st(this, "ctx").maxDB; }, function (v) {
    var s = st(this, "ctx");
    v = double(v, "maxDecibels");
    if (v <= s.minDB) throw err("IndexSizeError", "Failed to set the 'maxDecibels' property on 'AnalyserNode': The maxDecibels provided (" + v + ") is less than or equal to the minDecibels (" + s.minDB + ").");
    s.maxDB = v;
    pushAnalyser(s);
  });
  acc(AZ, "smoothingTimeConstant", function () { return st(this, "ctx").smoothing; }, function (v) {
    var s = st(this, "ctx");
    v = double(v, "smoothingTimeConstant");
    if (v < 0 || v > 1) throw err("IndexSizeError", "Failed to set the 'smoothingTimeConstant' property on 'AnalyserNode': The smoothing value provided (" + v + ") is outside the range [0, 1].");
    s.smoothing = v;
    pushAnalyser(s);
  });
  function typed(a, T, what) {
    if (!(a instanceof T)) throw new TypeError("Failed to execute '" + what + "' on 'AnalyserNode': parameter 1 is not of type '" + T.name + "'.");
    return a;
  }
  def(AZ, "getFloatFrequencyData", function getFloatFrequencyData(a) {
    var s = st(this, "ctx");
    typed(a, F32, "getFloatFrequencyData");
    var db = fromBytes(call("analyse", s.ctx.id, s.id, "freq"));
    a.set(db.subarray(0, Math.min(a.length, db.length)));
  });
  def(AZ, "getByteFrequencyData", function getByteFrequencyData(a) {
    var s = st(this, "ctx");
    typed(a, U8, "getByteFrequencyData");
    var db = fromBytes(call("analyse", s.ctx.id, s.id, "freq"));
    var k = 255 / (s.maxDB - s.minDB);
    for (var i = 0; i < Math.min(a.length, db.length); i++) {
      var v = Math.floor(k * (db[i] - s.minDB));
      a[i] = v < 0 ? 0 : v > 255 ? 255 : v;
    }
  });
  def(AZ, "getFloatTimeDomainData", function getFloatTimeDomainData(a) {
    var s = st(this, "ctx");
    typed(a, F32, "getFloatTimeDomainData");
    a.set(fromBytes(call("analyse", s.ctx.id, s.id, "time", Math.min(a.length, s.fft))));
  });
  def(AZ, "getByteTimeDomainData", function getByteTimeDomainData(a) {
    var s = st(this, "ctx");
    typed(a, U8, "getByteTimeDomainData");
    var t = fromBytes(call("analyse", s.ctx.id, s.id, "time", Math.min(a.length, s.fft)));
    for (var i = 0; i < t.length; i++) {
      var v = Math.floor(128 * (t[i] + 1));
      a[i] = v < 0 ? 0 : v > 255 ? 255 : v;
    }
  });

  function ChannelSplitterNode(ctx, options) {
    var o = dict(options, "ChannelSplitterNode");
    var n = o.numberOfOutputs === undefined ? 6 : enforced(o.numberOfOutputs, "numberOfOutputs");
    if (n < 1 || n > 32) throw err("IndexSizeError", "Failed to construct 'ChannelSplitterNode': The number of outputs provided (" + n + ") is outside the range [1, 32].");
    return construct(new.target, "ChannelSplitterNode", ctx, options, "splitter",
      layout({ outputs: n, cc: n, ccm: "explicit", cci: "discrete", rules: { fixedCount: "InvalidStateError", fixedMode: "InvalidStateError", fixedInterp: "InvalidStateError" } }), [n]);
  }
  iface("ChannelSplitterNode", ChannelSplitterNode, AudioNode);

  function ChannelMergerNode(ctx, options) {
    var o = dict(options, "ChannelMergerNode");
    var n = o.numberOfInputs === undefined ? 6 : enforced(o.numberOfInputs, "numberOfInputs");
    if (n < 1 || n > 32) throw err("IndexSizeError", "Failed to construct 'ChannelMergerNode': The number of inputs provided (" + n + ") is outside the range [1, 32].");
    return construct(new.target, "ChannelMergerNode", ctx, options, "merger",
      layout({ inputs: n, cc: 1, ccm: "explicit", rules: { fixedCount: "InvalidStateError", fixedMode: "InvalidStateError" } }), [n]);
  }
  iface("ChannelMergerNode", ChannelMergerNode, AudioNode);

  // AudioParamMap: a worklet node's params, by name.
  function AudioParamMap() { noCtor(); }
  iface("AudioParamMap", AudioParamMap);
  var PM = AudioParamMap.prototype;
  ro(PM, "size", function () { return st(this, "map").map.size; });
  def(PM, "entries", function entries() { return st(this, "map").map.entries(); });
  def(PM, "forEach", function forEach(f) {
    var self = this, m = st(this, "map").map, that = arguments[1];
    if (typeof f !== "function") throw new TypeError("Failed to execute 'forEach' on 'AudioParamMap': parameter 1 is not of type 'Function'.");
    m.forEach(function (v, k) { f.call(that, v, k, self); });
  });
  def(PM, "get", function get(name) { return st(this, "map").map.get(String(name)); });
  def(PM, "has", function has(name) { return st(this, "map").map.has(String(name)); });
  def(PM, "keys", function keys() { return st(this, "map").map.keys(); });
  def(PM, "values", function values() { return st(this, "map").map.values(); });
  Object.defineProperty(PM, Symbol.iterator, { value: PM.entries, writable: true, configurable: true, enumerable: false });

  // AudioWorklet: processors of the page's own, run where the sound's made
  // (web/audioworklet.go).
  if (g.isSecureContext) {
    var Worklet = function Worklet() { noCtor(); };
    iface("Worklet", Worklet);
    var modules = 0;
    def(Worklet.prototype, "addModule", function addModule(url, options) {
      try {
        var c = st(this, "worklet").ctx;
        if (arguments.length < 1) throw new TypeError("Failed to execute 'addModule' on 'Worklet': 1 argument required, but only 0 present.");
        url = String(url);
        var cred = dict(options, "Worklet").credentials;
        cred = cred === undefined ? "same-origin" : oneOf(cred, ["omit", "same-origin", "include"], "RequestCredentials");
        var u;
        try { u = new URL_(url, g.document.baseURI).href; } catch (x) { throw err("SyntaxError", "'" + url + "' is not a valid URL."); }
        if (c.state === "closed") throw err("InvalidStateError", "The context is closed.");
      } catch (x) { return Promise.reject(x); }
      return new Promise(function (resolve, reject) {
        var id = ++modules;
        pending.set("module " + id, { resolve: function () { c.scope = true; resolve(); }, reject: reject });
        call("addModule", c.id, id, u, cred === "include");
      });
    });
    var URL_ = g.URL;
    var AudioWorklet = function AudioWorklet() { noCtor(); };
    iface("AudioWorklet", AudioWorklet, Worklet);
    ro(BC, "audioWorklet", function () {
      var c = st(this);
      if (!c.worklet) {
        c.worklet = Object.create(AudioWorklet.prototype);
        c.worklet[$] = { worklet: true, ctx: c };
      }
      return c.worklet;
    });

    var AudioWorkletNode = function AudioWorkletNode(ctx, name, options) {
      needNew(new.target, "AudioWorkletNode");
      var why = "Failed to construct 'AudioWorkletNode': ", cant = why + "AudioWorkletNode cannot be created: ";
      if (arguments.length < 2) throw new TypeError(why + "2 arguments required, but only " + arguments.length + " present.");
      if (!(ctx instanceof BaseAudioContext)) throw new TypeError(why + "parameter 1 is not of type 'BaseAudioContext'.");
      name = String(name);
      var o = dict(options, "AudioWorkletNode"), c = st(ctx), opts = {};
      ["channelCount", "channelCountMode", "channelInterpretation"].forEach(function (k) { if (o[k] !== undefined) opts[k] = o[k]; });
      var ins = opts.numberOfInputs = o.numberOfInputs === undefined ? 1 : enforced(o.numberOfInputs);
      var outs = opts.numberOfOutputs = o.numberOfOutputs === undefined ? 1 : enforced(o.numberOfOutputs);
      var chans = null, data = null;
      if (o.outputChannelCount !== undefined) {
        if (o.outputChannelCount === null || typeof o.outputChannelCount !== "object" || typeof o.outputChannelCount[Symbol.iterator] !== "function") throw new TypeError(why + "Failed to read the 'outputChannelCount' property from 'AudioWorkletNodeOptions': The provided value cannot be converted to a sequence.");
        chans = opts.outputChannelCount = Array.from(o.outputChannelCount, function (x) { return enforced(x); });
      }
      if (o.parameterData !== undefined) {
        if (o.parameterData === null || typeof o.parameterData !== "object" && typeof o.parameterData !== "function") throw new TypeError(why + "Failed to read the 'parameterData' property from 'AudioWorkletNodeOptions': Only objects can be converted to record<K,V> types");
        data = opts.parameterData = {};
        Object.keys(o.parameterData).forEach(function (k) { data[k] = double(o.parameterData[k], k); });
      }
      if (o.processorOptions !== undefined) opts.processorOptions = o.processorOptions;
      if (ins === 0 && outs === 0) throw err("NotSupportedError", cant + "Number of inputs and number of outputs cannot be both zero.");
      if (chans) {
        if (chans.length !== outs) throw err("IndexSizeError", cant + "Length of specified 'outputChannelCount' (" + chans.length + ") does not match the given number of outputs (" + outs + ").");
        chans.forEach(function (n) { if (n < 1 || n > 32) throw err("NotSupportedError", why + "The channel count provided (" + n + ") is outside the range [1, 32]."); });
      }
      if (!c.scope && !c.processors.size) throw err("InvalidStateError", cant + "AudioWorklet does not have a valid AudioWorkletGlobalScope. Load a script via audioWorklet.addModule() first.");
      var ds = c.processors.get(name);
      if (!ds) throw err("InvalidStateError", cant + "The node name '" + name + "' is not defined in AudioWorkletGlobalScope.");
      if (c.state === "closed") throw err("InvalidStateError", cant + "The context is closed.");
      var flat = [];
      ds.forEach(function (d) { flat.push(d[0], d[1], d[2], d[3], d[4] === "a-rate"); });
      var self = construct(new.target, "AudioWorkletNode", ctx, o, "worklet", layout({ inputs: ins, outputs: outs }), [ins, outs, chans, flat]);
      var s = self[$], m = new Map();
      ds.forEach(function (d) {
        m.set(d[0], s.params[d[0]] = makeParam(c, s.id, d[0], d[1], d[2], d[3], d[4]));
        if (data && Object.prototype.hasOwnProperty.call(data, d[0])) call("param", c.id, s.id, d[0], "set", Math.fround(data[d[0]]));
      });
      s.map = Object.create(PM);
      s.map[$] = { map: m };
      var ch = new MessageChannel_();
      s.port = ch.port1;
      var tl = host.messaging.transferList([ch.port2], null, "AudioWorkletNode");
      host.workerPostTo(call("worklet", c.id), { id: s.id, name: name, options: opts, frame: Math.round(call("time", c.id) * c.rate) }, tl.objs, tl.ids);
      host.messaging.transferred(tl);
      c.nodes.set(s.id, self); // (its processor may have something to say)
      return self;
    };
    var MessageChannel_ = g.MessageChannel;
    iface("AudioWorkletNode", AudioWorkletNode, AudioNode);
    var WN = AudioWorkletNode.prototype;
    ro(WN, "parameters", function () { return st(this, "port").map; });
    ro(WN, "port", function () { return st(this, "port").port; });
    handler(WN, "processorerror");
  }

  // ScriptProcessorNode: the page's handler makes its sound, a buffer at a
  // time (old, and still what many programs play by).
  function ScriptProcessorNode() { noCtor(); }
  iface("ScriptProcessorNode", ScriptProcessorNode, AudioNode);
  handler(ScriptProcessorNode.prototype, "audioprocess");
  ro(ScriptProcessorNode.prototype, "bufferSize", function () { return st(this, "size").size; });
  function AudioProcessingEvent(type, init) {
    needNew(new.target, "AudioProcessingEvent");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'AudioProcessingEvent': 2 arguments required, but only " + arguments.length + " present.");
    var o = dict(init, "AudioProcessingEvent");
    ["inputBuffer", "outputBuffer", "playbackTime"].forEach(function (k) {
      var why = "Failed to construct 'AudioProcessingEvent': Failed to read the '" + k + "' property from 'AudioProcessingEventInit': ";
      if (o[k] === undefined) throw new TypeError(why + "Required member is undefined.");
      if (k !== "playbackTime" && !(o[k] instanceof AudioBuffer)) throw new TypeError(why + "Failed to convert value to 'AudioBuffer'.");
    });
    var e = Reflect.construct(Event, [type, init], new.target);
    e[$] = { input: o.inputBuffer, output: o.outputBuffer, time: double(o.playbackTime, "playbackTime") };
    return e;
  }
  iface("AudioProcessingEvent", AudioProcessingEvent, Event);
  ro(AudioProcessingEvent.prototype, "playbackTime", function () { return st(this).time; });
  ro(AudioProcessingEvent.prototype, "inputBuffer", function () { return st(this).input; });
  ro(AudioProcessingEvent.prototype, "outputBuffer", function () { return st(this).output; });
  // process has a node's handler make its next buffer: what it made. (The
  // buffers it's given are the same ones each time.)
  function process(self, time, input) {
    var s = self[$];
    function filled(b, n, from) {
      if (!n) return null;
      if (!b) b = new AudioBuffer({ numberOfChannels: n, length: s.size, sampleRate: s.ctx.rate });
      var chans = b[$].chans;
      for (var i = 0; i < n; i++) {
        if (chans[i].length !== s.size) chans[i] = new F32(s.size); // (detached)
        if (from) chans[i].set(from[i]); else chans[i].fill(0);
      }
      return b;
    }
    s.input = filled(s.input, s.ins, input);
    s.output = filled(s.output, s.outs, null);
    var ev = new Event("audioprocess", { bubbles: true });
    Object.setPrototypeOf(ev, AudioProcessingEvent.prototype);
    ev[$] = { input: s.input, output: s.output, time: time };
    fire(self, ev);
    return s.output ? s.output[$].chans.map(bytesOf) : [];
  }

  function ConvolverNode(ctx, options) {
    var o = dict(options, "ConvolverNode");
    if (o.buffer !== undefined && o.buffer !== null && !(o.buffer instanceof AudioBuffer)) throw new TypeError("Failed to construct 'ConvolverNode': member buffer is not of type AudioBuffer.");
    var self = construct(new.target, "ConvolverNode", ctx, options, "convolver", layout({ ccm: "clamped-max", rules: stereoOnly }));
    var s = self[$];
    s.normalize = !o.disableNormalization;
    s.buffer = null;
    if (o.buffer) self.buffer = o.buffer;
    return self;
  }
  iface("ConvolverNode", ConvolverNode, AudioNode);
  var CV = ConvolverNode.prototype;
  acc(CV, "buffer", function () { return st(this, "ctx").buffer; }, function (b) {
    var s = st(this, "ctx");
    if (b !== null && !(b instanceof AudioBuffer)) throw new TypeError("Failed to set the 'buffer' property on 'ConvolverNode': The provided value is not of type 'AudioBuffer'.");
    if (b) {
      var bs = st(b, "buffer");
      var n = bs.chans.length;
      if (n !== 1 && n !== 2 && n !== 4) throw err("NotSupportedError", "Failed to set the 'buffer' property on 'ConvolverNode': The buffer must have 1, 2, or 4 channels, not " + n);
      if (bs.rate !== s.ctx.rate) throw err("NotSupportedError", "Failed to set the 'buffer' property on 'ConvolverNode': The buffer sample rate " + bs.rate + " does not match the context rate " + s.ctx.rate);
    }
    s.buffer = b;
    if (b) acquire(b);
    call.apply(null, ["response-buffer", s.ctx.id, s.id, s.normalize].concat(b ? bufferArgs(b) : []));
  });
  acc(CV, "normalize", function () { return st(this, "ctx").normalize; }, function (v) { st(this, "ctx").normalize = !!v; });

  function DynamicsCompressorNode(ctx, options) {
    var self = construct(new.target, "DynamicsCompressorNode", ctx, options, "compressor", layout({ ccm: "clamped-max", rules: stereoOnly }));
    params(self, dict(options, "DynamicsCompressorNode"), [["threshold", -24, -100, 0, "k-rate", true], ["knee", 30, 0, 40, "k-rate", true],
      ["ratio", 12, 1, 20, "k-rate", true], ["attack", 0.003, 0, 1, "k-rate", true], ["release", 0.25, 0, 1, "k-rate", true]]);
    return self;
  }
  iface("DynamicsCompressorNode", DynamicsCompressorNode, AudioNode);
  paramAttrs(DynamicsCompressorNode.prototype, ["threshold", "knee", "ratio", "attack", "release"]);
  ro(DynamicsCompressorNode.prototype, "reduction", function () { var s = st(this, "ctx"); return call("reduction", s.ctx.id, s.id); });

  var tapped = new WeakMap();
  function MediaElementAudioSourceNode(ctx, options) {
    needNew(new.target, "MediaElementAudioSourceNode");
    if (!(ctx instanceof AudioContext)) throw new TypeError("Failed to construct 'MediaElementAudioSourceNode': parameter 1 is not of type 'AudioContext'.");
    var o = dict(options, "MediaElementAudioSourceNode");
    if (!(o.mediaElement instanceof g.HTMLMediaElement)) throw new TypeError("Failed to construct 'MediaElementAudioSourceNode': member mediaElement is not of type HTMLMediaElement.");
    if (tapped.has(o.mediaElement)) throw err("InvalidStateError", "Failed to construct 'MediaElementAudioSourceNode': HTMLMediaElement already connected previously to a different MediaElementSourceNode.");
    var self = construct(new.target, "MediaElementAudioSourceNode", ctx, {}, "mediaelement", layout({ inputs: 0 }), [o.mediaElement]);
    tapped.set(o.mediaElement, self);
    self[$].el = o.mediaElement;
    return self;
  }
  iface("MediaElementAudioSourceNode", MediaElementAudioSourceNode, AudioNode);
  ro(MediaElementAudioSourceNode.prototype, "mediaElement", function () { return st(this, "ctx").el; });

  // MediaStream's nodes (windows: where there are streams). A stream's
  // tracks are zscript_capture.js's, which comes after: what's needed of
  // them is reached when a node's made.
  if (g.MediaStream) {
    var capSlot = host.priv("capture");
    var MediaStream = g.MediaStream;
    var MediaStreamAudioSourceNode = function (ctx, options) {
      needNew(new.target, "MediaStreamAudioSourceNode");
      if (!(ctx instanceof AudioContext)) throw new TypeError("Failed to construct 'MediaStreamAudioSourceNode': parameter 1 is not of type 'AudioContext'.");
      var o = dict(options, "MediaStreamAudioSourceNode");
      if (!(o.mediaStream instanceof MediaStream)) throw new TypeError("Failed to construct 'MediaStreamAudioSourceNode': Failed to read the 'mediaStream' property from 'MediaStreamAudioSourceOptions': Failed to convert value to 'MediaStream'.");
      var ts = o.mediaStream.getAudioTracks();
      if (!ts.length) throw err("InvalidStateError", "Failed to construct 'MediaStreamAudioSourceNode': MediaStream has no audio track");
      // (the track whose id is first, as strings sort)
      var t = ts.slice().sort(function (a, b) { return a.id < b.id ? -1 : a.id > b.id ? 1 : 0; })[0];
      var self = construct(new.target, "MediaStreamAudioSourceNode", ctx, {}, "streamsource", layout({ inputs: 0 }), [t[capSlot].id]);
      self[$].stream = o.mediaStream;
      return self;
    };
    iface("MediaStreamAudioSourceNode", MediaStreamAudioSourceNode, AudioNode);
    ro(MediaStreamAudioSourceNode.prototype, "mediaStream", function () { return st(this, "ctx").stream; });
    var MediaStreamAudioDestinationNode = function (ctx, options) {
      needNew(new.target, "MediaStreamAudioDestinationNode");
      if (!(ctx instanceof AudioContext)) throw new TypeError("Failed to construct 'MediaStreamAudioDestinationNode': parameter 1 is not of type 'AudioContext'.");
      var self = construct(new.target, "MediaStreamAudioDestinationNode", ctx, options, "streamdest", layout({ outputs: 0, cc: 2, ccm: "explicit" }));
      var c = st(ctx);
      var id = call("streamtrack", c.id, self[$].id);
      self[$].stream = MediaStream[host.priv("captureHooks")].graphStream(id, c.rate);
      return self;
    };
    iface("MediaStreamAudioDestinationNode", MediaStreamAudioDestinationNode, AudioNode);
    ro(MediaStreamAudioDestinationNode.prototype, "stream", function () { return st(this, "ctx").stream; });
  }

})(globalThis);
