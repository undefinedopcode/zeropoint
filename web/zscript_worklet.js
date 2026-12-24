// An AudioWorkletGlobalScope, made from a window's: run in the worklet's
// runtime (web/audioworklet.go) after the prelude. All it has is the
// language's own globals, streams, message ports, and what processors
// need.
(function (g) {
  "use strict";
  var host = g.__host, info = g.__worklet;
  delete g.__host;
  delete g.__worklet;
  var F32 = Float32Array, DOMException = g.DOMException;
  var keep = new Set(info.lang.concat(["Intl", "console", "QuotaExceededError", "WritableStreamDefaultWriter", "WritableStreamDefaultController", "WritableStream",
    "TransformStreamDefaultController", "TransformStream", "ReadableStreamDefaultReader", "ReadableStreamDefaultController",
    "ReadableStreamBYOBRequest", "ReadableStreamBYOBReader", "ReadableStream", "ReadableByteStreamController", "MessagePort", "MessageEvent",
    "EventTarget", "Event", "CountQueuingStrategy", "ByteLengthQueuingStrategy", "WebAssembly"]));
  Object.getOwnPropertyNames(g).forEach(function (k) {
    if (!keep.has(k)) { try { delete g[k]; } catch (e) { host.workerStuck(k); } }
  });
  function iface(name, C, parent) {
    if (parent) {
      C.prototype = Object.create(parent.prototype, { constructor: { value: C, writable: true, configurable: true } });
      Object.setPrototypeOf(C, parent);
    }
    Object.defineProperty(C, "prototype", { writable: false });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(g, name, { value: C, writable: true, configurable: true, enumerable: false });
    return C;
  }
  function def(name, v) { Object.defineProperty(g, name, { value: v, writable: true, configurable: true, enumerable: true }); }
  function ro(o, name, get) {
    Object.defineProperty(get, "name", { value: "get " + name });
    Object.defineProperty(o, name, { get: get, configurable: true, enumerable: true });
  }
  var WGS = iface("WorkletGlobalScope", function WorkletGlobalScope() { throw new TypeError("Illegal constructor"); });
  var AWGS = iface("AudioWorkletGlobalScope", function AudioWorkletGlobalScope() { throw new TypeError("Illegal constructor"); }, WGS);
  Object.setPrototypeOf(g, AWGS.prototype);

  var Quantum = 128, frame = 0;
  ro(g, "currentFrame", function () { return frame; });
  ro(g, "currentTime", function () { return frame / info.rate; });
  ro(g, "sampleRate", function () { return info.rate; });
  ro(g, "renderQuantumSize", function () { return Quantum; });

  // --------------------------------------------------------- processors --
  var ports = new WeakMap(), making = null; // (the port of the one being made)
  function AudioWorkletProcessor() {
    if (!new.target) throw new TypeError("Failed to construct 'AudioWorkletProcessor': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    var port = making;
    if (!port) throw new TypeError("Failed to construct 'AudioWorkletProcessor': Illegal invocation of AudioWorkletProcessor constructor.");
    making = null;
    ports.set(this, port);
  }
  iface("AudioWorkletProcessor", AudioWorkletProcessor);
  ro(AudioWorkletProcessor.prototype, "port", function () {
    if (!ports.has(this)) throw new TypeError("Illegal invocation");
    return ports.get(this);
  });

  var defs = new Map(), nodes = new Map(), FLT = 3.4028234663852886e38;
  var failed = "Failed to execute 'registerProcessor' on 'AudioWorkletGlobalScope': ";
  function isCtor(f) {
    if (typeof f !== "function") return false;
    try { Reflect.construct(Object, [], f); return true; } catch (e) { return false; }
  }
  function float(v, what) {
    v = Math.fround(+v);
    if (!isFinite(v)) throw new TypeError(failed + "Failed to read the '" + what + "' property from 'AudioParamDescriptor': The provided float value is non-finite.");
    return v;
  }
  def("registerProcessor", function registerProcessor(name, ctor) {
    if (arguments.length < 2) throw new TypeError(failed + "2 arguments required, but only " + arguments.length + " present.");
    name = String(name);
    if (typeof ctor !== "function") throw new TypeError(failed + "parameter 2 is not of type 'Function'.");
    if (name === "") throw new DOMException(failed + "The processor name cannot be empty.", "NotSupportedError");
    if (defs.has(name)) throw new DOMException(failed + "An AudioWorkletProcessor with name:\"" + name + "\" is already registered.", "NotSupportedError");
    if (!isCtor(ctor)) throw new TypeError(failed + "The provided class definition of \"" + name + "\" AudioWorkletProcessor is not a constructor.");
    var proto = ctor.prototype;
    if (proto === null || typeof proto !== "object" && typeof proto !== "function") throw new TypeError(failed + "The \"prototype\" property of \"" + name + "\" is not an object.");
    var list = ctor.parameterDescriptors, params = [], seen = new Set();
    if (list !== undefined) {
      if (list === null || typeof list !== "object" || typeof list[Symbol.iterator] !== "function") throw new TypeError(failed + "The provided value cannot be converted to a sequence.");
      Array.from(list).forEach(function (d) {
        if (d === null || typeof d !== "object" && typeof d !== "function") throw new TypeError(failed + "The provided value is not of type 'AudioParamDescriptor'.");
        var rate = d.automationRate, dv = d.defaultValue, max = d.maxValue, min = d.minValue, pn = d.name;
        rate = rate === undefined ? "a-rate" : String(rate);
        if (rate !== "a-rate" && rate !== "k-rate") throw new TypeError(failed + "Failed to read the 'automationRate' property from 'AudioParamDescriptor': The provided value '" + rate + "' is not a valid enum value of type AutomationRate.");
        dv = dv === undefined ? 0 : float(dv, "defaultValue");
        max = max === undefined ? FLT : float(max, "maxValue");
        min = min === undefined ? -FLT : float(min, "minValue");
        if (pn === undefined) throw new TypeError(failed + "Failed to read the 'name' property from 'AudioParamDescriptor': Required member is undefined.");
        pn = String(pn);
        if (seen.has(pn)) throw new DOMException(failed + "Found a duplicate name \"" + pn + "\" in parameterDescriptors() from the AudioWorkletProcessor definition of \"" + name + "\".", "NotSupportedError");
        seen.add(pn);
        if (dv < min || dv > max) throw new DOMException(failed + "The default value, " + dv + ", in \"" + pn + "\" parameterDescriptors() from the AudioWorkletProcessor is out of the range [" + min + ", " + max + "].", "InvalidStateError");
        params.push([pn, dv, min, max, rate]);
      });
    }
    defs.set(name, { ctor: ctor, params: params.map(function (p) { return p[0]; }) });
    host.selfPost([name, params], [], []);
  });

  // (from the page: a node to make the processor of, its port with it)
  host.selfHooks(function (m, ps) {
    var d = defs.get(m.name), n = { ins: m.options.numberOfInputs, params: d.params, inputs: null, outputs: null, values: null, named: null };
    frame = m.frame;
    var made = host.workletMake(m.id, function () {
      making = ps[0];
      try { n.proc = Reflect.construct(d.ctor, [m.options]); } finally { making = null; }
    });
    nodes.set(m.id, made ? n : null);
  }, undefined);

  // shaped is was if its arrays are counts' (channels each of Quantum
  // samples), or new ones: they're the same from call to call, as long as
  // they fit.
  function shaped(was, counts) {
    if (was && was.every(function (b, i) { return b.length === counts[i] && b.every(function (c) { return c.length === Quantum; }); })) return was;
    return Object.freeze(counts.map(function (n) {
      return Object.freeze(Array.from({ length: n }, function () { return new F32(Quantum); }));
    }));
  }
  var ON = 1, OFF = 0, WAIT = 2, DEAD = 3;
  // (see NewWorklet, web/internal/webaudio/worklet.go, for what's in m)
  host.workletProcess(function (id, at, m) {
    frame = at;
    var n = nodes.get(id);
    if (n === undefined) return [WAIT];
    if (n === null) return [DEAD];
    var i = 0, counts = [], from = [], k, c;
    for (k = 0; k < n.ins; k++) {
      c = m[i++];
      counts.push(c);
      from.push(i);
      i += c * Quantum;
    }
    n.inputs = shaped(n.inputs, counts);
    for (k = 0; k < n.ins; k++) for (c = 0; c < counts[k]; c++) n.inputs[k][c].set(m.subarray(from[k] + c * Quantum, from[k] + (c + 1) * Quantum));
    var same = n.values !== null, lens = [];
    from = [];
    for (k = 0; k < n.params.length; k++) {
      c = m[i++];
      lens.push(c);
      from.push(i);
      i += c;
      if (same && n.values[k].length !== c) same = false;
    }
    if (!same) {
      n.values = lens.map(function (l) { return new F32(l); });
      n.named = {};
      n.params.forEach(function (p, j) { n.named[p] = n.values[j]; });
      Object.freeze(n.named);
    }
    for (k = 0; k < lens.length; k++) n.values[k].set(m.subarray(from[k], from[k] + lens[k]));
    counts = [];
    var total = 0;
    for (; i < m.length; i++) { counts.push(m[i]); total += m[i] * Quantum; }
    n.outputs = shaped(n.outputs, counts);
    var chans = [];
    n.outputs.forEach(function (b) { b.forEach(function (x) { x.fill(0); chans.push(x); }); });
    var on = n.proc.process(n.inputs, n.outputs, n.named);
    var out = new F32(total);
    chans.forEach(function (x, j) { if (x.length === Quantum) out.set(x, j * Quantum); });
    return [on ? ON : OFF, out];
  });
})(globalThis);
