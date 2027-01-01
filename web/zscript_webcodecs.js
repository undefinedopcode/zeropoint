// WebCodecs (https://w3c.github.io/webcodecs/): the decoders and
// encoders, ImageDecoder, VideoFrame and AudioData, the encoded chunks and
// VideoColorSpace; and OffscreenCanvas, which is drawn to make frames. A VideoFrame's pixels are the engine's (web/
// webcodecs.go), reached through webcodec(op, ...args): this side has its
// metadata. Decoders decode on the engine's side; what they give comes
// back through codecHook. Run after the prelude, in windows and workers.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!host.webcodec) return;
  var call = host.webcodec;
  var EventTarget = g.EventTarget, Event = g.Event, DOMException = g.DOMException, Promise = g.Promise;
  var U8 = g.Uint8Array, F32 = g.Float32Array, AB = g.ArrayBuffer;
  var $ = host.priv("webcodecs");
  var dispatch = EventTarget.prototype.dispatchEvent;

  // ------------------------------------------------------------ helpers --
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
  function ro(o, name, get) { acc(o, name, get); }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || kind && !s[kind]) throw new TypeError("Illegal invocation");
    return s;
  }
  function needNew(nt, name) { if (!nt) throw new TypeError("Failed to construct '" + name + "': Please use the 'new' operator, this DOM object constructor cannot be called as a function."); }
  function err(name, msg) { return new DOMException(msg, name); }
  function later(f) { g.setTimeout(f, 0); }
  function micro(f) { Promise.resolve().then(f); }
  function handler(proto, name) {
    var slot = host.priv("on" + name);
    acc(proto, "on" + name, function () { return this[slot] || null; }, function (f) {
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  }
  function dict(o, what) {
    if (o === undefined || o === null) return {};
    if (typeof o !== "object" && typeof o !== "function") throw new TypeError("The provided value is not of type '" + what + "'.");
    return o;
  }
  function oneOf(v, values, what) {
    v = String(v);
    if (values.indexOf(v) < 0) throw new TypeError("The provided value '" + v + "' is not a valid enum value of type " + what + ".");
    return v;
  }
  // ([EnforceRange] integers)
  function enforce(v, lo, hi, what) {
    v = +v;
    if (!isFinite(v)) throw new TypeError("Value for '" + what + "' is not a finite number.");
    v = Math.trunc(v);
    if (v < lo || v > hi) throw new TypeError("Value for '" + what + "' is outside the range.");
    return v + 0;
  }
  var MAXSAFE = 9007199254740991;
  function longlong(v, what) { return enforce(v, -MAXSAFE, MAXSAFE, what); }
  function ulonglong(v, what) { return enforce(v, 0, MAXSAFE, what); }
  function ulong(v, what) { return enforce(v, 0, 4294967295, what); }
  function plainUlong(v) { v = +v; if (!isFinite(v)) return 0; v = Math.trunc(v) % 4294967296; return v < 0 ? v + 4294967296 : v; }
  function isDetached(b) {
    if (b instanceof AB) {
      if (typeof b.detached === "boolean") return b.detached;
      try { b.slice(0, 0); return false; } catch (x) { return true; }
    }
    return false;
  }
  // bytes is a BufferSource's bytes (a view of them, not a copy).
  function bytes(x, what) {
    if (x instanceof AB || g.SharedArrayBuffer && x instanceof g.SharedArrayBuffer) return new U8(x);
    if (AB.isView(x)) return new U8(x.buffer, x.byteOffset, x.byteLength);
    throw new TypeError("Failed to read the '" + what + "' property: The provided value is not of type '(ArrayBuffer or ArrayBufferView)'.");
  }
  function bufferOf(u8) { return u8.slice().buffer; }
  function detach(b) {
    try {
      if (typeof b.transfer === "function") b.transfer();
      else if (g.structuredClone) g.structuredClone(b, { transfer: [b] });
    } catch (x) {}
  }
  // (an init's transfer list: checked, and its buffers detached once
  // what's needed of them's copied)
  function transferList(init) {
    if (init.transfer === undefined) return [];
    var list = Array.from(init.transfer);
    list.forEach(function (b, i) {
      if (!(b instanceof AB)) throw new TypeError("Failed to read the 'transfer' property: not an ArrayBuffer.");
      if (list.indexOf(b) !== i) throw err("DataCloneError", "An ArrayBuffer is duplicated in the transfer list.");
      if (isDetached(b)) throw err("DataCloneError", "An ArrayBuffer is detached and could not be cloned.");
    });
    return list;
  }

  // --------------------------------------------------- encoded chunks --
  var chunkTypes = ["key", "delta"];
  function chunkClass(name) {
    function Chunk(init) {
      needNew(new.target, name);
      if (arguments.length < 1) throw new TypeError("Failed to construct '" + name + "': 1 argument required, but only 0 present.");
      var o = dict(init, name + "Init");
      if (o.type === undefined) throw new TypeError("Failed to construct '" + name + "': required member type is undefined.");
      var type = oneOf(o.type, chunkTypes, name + "Type");
      if (o.timestamp === undefined) throw new TypeError("Failed to construct '" + name + "': required member timestamp is undefined.");
      var ts = longlong(o.timestamp, "timestamp");
      var dur = o.duration === undefined ? null : ulonglong(o.duration, "duration");
      if (o.data === undefined) throw new TypeError("Failed to construct '" + name + "': required member data is undefined.");
      var b = bytes(o.data, "data");
      var list = transferList(o);
      this[$] = { chunk: true, type: type, timestamp: ts, duration: dur, data: b.slice() };
      list.forEach(detach);
    }
    iface(name, Chunk);
    var P = Chunk.prototype;
    ro(P, "type", function () { return st(this, "chunk").type; });
    ro(P, "timestamp", function () { return st(this, "chunk").timestamp; });
    ro(P, "duration", function () { return st(this, "chunk").duration; });
    ro(P, "byteLength", function () { return st(this, "chunk").data.length; });
    def(P, "copyTo", function copyTo(dest) {
      var s = st(this, "chunk");
      var d = bytes(dest, "destination");
      if (d.length < s.data.length) throw new TypeError("Failed to execute 'copyTo' on '" + name + "': The provided buffer is too small.");
      d.set(s.data);
    });
    return Chunk;
  }
  var EncodedVideoChunk = chunkClass("EncodedVideoChunk");
  var EncodedAudioChunk = chunkClass("EncodedAudioChunk");
  [["EncodedVideoChunk", EncodedVideoChunk], ["EncodedAudioChunk", EncodedAudioChunk]].forEach(function (c) {
    host.cloneKit(c[0], c[1], function (x) {
      var s = st(x, "chunk");
      return [s.type, s.timestamp, s.duration, bufferOf(s.data)];
    }, function (type, ts, dur, data) {
      var o = Object.create(c[1].prototype);
      o[$] = { chunk: true, type: type, timestamp: ts, duration: dur, data: new U8(data) };
      return o;
    });
  });

  // ------------------------------------------------- VideoColorSpace --
  var primariesE = ["bt709", "bt470bg", "smpte170m", "bt2020", "smpte432"];
  var transferE = ["bt709", "smpte170m", "iec61966-2-1", "linear", "pq", "hlg"];
  var matrixE = ["rgb", "bt709", "bt470bg", "smpte170m", "bt2020-ncl"];
  function VideoColorSpace() {
    needNew(new.target, "VideoColorSpace");
    var o = dict(arguments[0], "VideoColorSpaceInit");
    var s = { cs: true, primaries: null, transfer: null, matrix: null, fullRange: null };
    if (o.primaries !== undefined && o.primaries !== null) s.primaries = oneOf(o.primaries, primariesE, "VideoColorPrimaries");
    if (o.transfer !== undefined && o.transfer !== null) s.transfer = oneOf(o.transfer, transferE, "VideoTransferCharacteristics");
    if (o.matrix !== undefined && o.matrix !== null) s.matrix = oneOf(o.matrix, matrixE, "VideoMatrixCoefficients");
    if (o.fullRange !== undefined && o.fullRange !== null) s.fullRange = !!o.fullRange;
    this[$] = s;
  }
  iface("VideoColorSpace", VideoColorSpace);
  var CS = VideoColorSpace.prototype;
  ["primaries", "transfer", "matrix", "fullRange"].forEach(function (k) {
    ro(CS, k, function () { return st(this, "cs")[k]; });
  });
  def(CS, "toJSON", function toJSON() {
    var s = st(this, "cs");
    return { fullRange: s.fullRange, matrix: s.matrix, primaries: s.primaries, transfer: s.transfer };
  });
  function colorSpace(o) { return new VideoColorSpace(o || {}); }
  var srgb = { primaries: "bt709", transfer: "iec61966-2-1", matrix: "rgb", fullRange: true };
  var rec709 = { primaries: "bt709", transfer: "bt709", matrix: "bt709", fullRange: false };

  // ------------------------------------------------------- VideoFrame --
  var formats = ["I420", "I420P10", "I420P12", "I420A", "I420AP10", "I420AP12", "I422", "I422P10", "I422P12",
    "I422A", "I422AP10", "I422AP12", "I444", "I444P10", "I444P12", "I444A", "I444AP10", "I444AP12",
    "NV12", "RGBA", "RGBX", "BGRA", "BGRX"];
  // planes is a format's planes: [x subsampling, y subsampling, bytes a
  // sample (a pixel's, in the plane)]
  function planes(format) {
    var b = /P1[02]$/.test(format) ? 2 : 1;
    var f = format.replace(/P1[02]$/, "");
    var y = [1, 1, b];
    switch (f) {
      case "I420": return [y, [2, 2, b], [2, 2, b]];
      case "I420A": return [y, [2, 2, b], [2, 2, b], y];
      case "I422": return [y, [2, 1, b], [2, 1, b]];
      case "I422A": return [y, [2, 1, b], [2, 1, b], y];
      case "I444": return [y, y, y];
      case "I444A": return [y, y, y, y];
      case "NV12": return [y, [2, 2, 2]];
    }
    return [[1, 1, 4]];
  }
  function isRGB(f) { return /^(RGB|BGR)/.test(f); }
  function hasAlpha(f) { return f === "RGBA" || f === "BGRA" || /^I4..A/.test(f); }
  function rectOf(o, what) {
    if (o === null || typeof o !== "object") throw new TypeError("The provided value for '" + what + "' is not an object.");
    var x = o.x === undefined ? 0 : +o.x, y = o.y === undefined ? 0 : +o.y;
    var w = o.width === undefined ? 0 : +o.width, h = o.height === undefined ? 0 : +o.height;
    if (![x, y, w, h].every(isFinite)) throw new TypeError("The " + what + " isn't finite.");
    return { x: x, y: y, width: w, height: h };
  }
  // (a rectangle checked against a coded size, and for alignment to a
  // format's subsampling)
  function checkRect(r, cw, ch, format, what) {
    if (r.width <= 0 || r.height <= 0) throw new TypeError("The " + what + " is empty.");
    if (r.x < 0 || r.y < 0 || r.x + r.width > cw || r.y + r.height > ch) throw new TypeError("The " + what + " is outside the coded size.");
    if ([r.x, r.y, r.width, r.height].some(function (v) { return v !== Math.floor(v); })) throw new TypeError("The " + what + " isn't whole samples.");
    planes(format).forEach(function (p) {
      if (r.x % p[0] || r.y % p[1]) throw new TypeError("The " + what + " isn't aligned to the format's subsampling.");
    });
  }
  // layout computes where a rectangle's planes go in a buffer (layout
  // given, or packed): [{offset, stride, rows, rowBytes}], and the size.
  function layout(format, r, given) {
    var ps = planes(format);
    if (given !== undefined && given !== null) {
      given = Array.from(given);
      if (given.length !== ps.length) throw new TypeError("The layout has " + given.length + " planes, not " + ps.length + ".");
    }
    var out = [], end = 0, size = 0;
    ps.forEach(function (p, i) {
      var rows = Math.ceil(r.height / p[1]), rowBytes = Math.ceil(r.width / p[0]) * p[2];
      var offset = end, stride = rowBytes;
      if (given) {
        var gl = dict(given[i], "PlaneLayout");
        if (gl.offset === undefined || gl.stride === undefined) throw new TypeError("A plane's layout needs its offset and stride.");
        offset = plainUlong(gl.offset);
        stride = plainUlong(gl.stride);
        if (stride < rowBytes) throw new TypeError("A plane's stride (" + stride + ") is less than its rows' bytes (" + rowBytes + ").");
      }
      var planeEnd = offset + stride * rows;
      if (planeEnd > 4294967295) throw new TypeError("The layout's too big.");
      out.push({ offset: offset, stride: stride, rows: rows, rowBytes: rowBytes, end: planeEnd });
      end = planeEnd;
      size = Math.max(size, planeEnd);
    });
    // (planes mustn't overlap)
    for (var i = 0; i < out.length; i++) for (var j = i + 1; j < out.length; j++) {
      if (out[i].offset < out[j].end && out[j].offset < out[i].end) throw new TypeError("The layout's planes overlap.");
    }
    return { planes: out, size: size };
  }
  function rotationOf(v) {
    v = +v;
    if (!isFinite(v)) throw new TypeError("The rotation isn't finite.");
    var r = v % 360;
    if (r < 0) r += 360;
    return Math.round(r / 90) * 90 % 360 + 0;
  }

  function VideoFrame(source, init) {
    needNew(new.target, "VideoFrame");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'VideoFrame': 1 argument required, but only 0 present.");
    var bufferSource = source instanceof AB || AB.isView(source) || g.SharedArrayBuffer && source instanceof g.SharedArrayBuffer;
    if (bufferSource) return fromBuffer(this, source, init);
    return fromImage(this, source, init);
  }
  iface("VideoFrame", VideoFrame);
  var VF = VideoFrame.prototype;

  // (the display size defaults to the visible size, rotated)
  function display(o, vw, vh, rotation, what) {
    var dw = o.displayWidth, dh = o.displayHeight;
    if ((dw === undefined) !== (dh === undefined)) throw new TypeError("Failed to construct 'VideoFrame': displayWidth and displayHeight go together.");
    if (dw !== undefined) {
      dw = ulong(dw, "displayWidth"); dh = ulong(dh, "displayHeight");
      if (dw === 0 || dh === 0) throw new TypeError("Failed to construct 'VideoFrame': the display size is 0.");
      return [dw, dh];
    }
    return rotation % 180 ? [vh, vw] : [vw, vh];
  }

  function fromBuffer(self, data, init) {
    if (init === undefined || init === null || typeof init !== "object") throw new TypeError("Failed to construct 'VideoFrame': 2 arguments required.");
    var o = init;
    ["format", "codedWidth", "codedHeight", "timestamp"].forEach(function (k) {
      if (o[k] === undefined) throw new TypeError("Failed to construct 'VideoFrame': required member " + k + " is undefined.");
    });
    var format = oneOf(o.format, formats, "VideoPixelFormat");
    var cw = ulong(o.codedWidth, "codedWidth"), ch = ulong(o.codedHeight, "codedHeight");
    var ts = longlong(o.timestamp, "timestamp");
    var dur = o.duration === undefined || o.duration === null ? null : ulonglong(o.duration, "duration");
    if (cw === 0 || ch === 0) throw new TypeError("Failed to construct 'VideoFrame': the coded size is 0.");
    var vr = { x: 0, y: 0, width: cw, height: ch };
    if (o.visibleRect !== undefined) vr = rectOf(o.visibleRect, "visibleRect");
    checkRect(vr, cw, ch, format, "visibleRect");
    var rotation = o.rotation === undefined ? 0 : rotationOf(o.rotation), flip = !!o.flip;
    var ds = display(o, vr.width, vr.height, rotation);
    var lay = layout(format, { x: 0, y: 0, width: cw, height: ch }, o.layout);
    var src = bytes(data, "data");
    if (src.length < lay.size) throw new TypeError("Failed to construct 'VideoFrame': data is not large enough.");
    var list = transferList(o);
    var cs = o.colorSpace !== undefined ? colorSpace(o.colorSpace) : colorSpace(isRGB(format) ? srgb : rec709);
    var csj = cs.toJSON();
    // (each plane, tightly packed)
    var args = ["fnew", format, cw, ch, csj.matrix || "bt709", !!csj.fullRange];
    lay.planes.forEach(function (p) {
      var out = new U8(p.rowBytes * p.rows);
      for (var r = 0; r < p.rows; r++) out.set(src.subarray(p.offset + r * p.stride, p.offset + r * p.stride + p.rowBytes), r * p.rowBytes);
      args.push(out.buffer);
    });
    var id = call.apply(null, args);
    list.forEach(detach);
    return bind(self, id, { format: format, cw: cw, ch: ch, vr: vr, dw: ds[0], dh: ds[1], rotation: rotation, flip: flip,
      timestamp: ts, duration: dur, cs: csj, metadata: metadataOf(o) });
  }

  function fromImage(self, source, init) {
    var o = dict(init, "VideoFrameInit");
    var base = null, id, cw, ch, format;
    if (source instanceof VideoFrame) {
      base = st(source, "frame");
      if (base.closed) throw err("InvalidStateError", "Failed to construct 'VideoFrame': The VideoFrame has been closed.");
      format = base.format;
      cw = base.cw; ch = base.ch;
    } else if (g.HTMLImageElement && source instanceof g.HTMLImageElement || g.HTMLCanvasElement && source instanceof g.HTMLCanvasElement ||
        g.HTMLVideoElement && source instanceof g.HTMLVideoElement || g.ImageBitmap && source instanceof g.ImageBitmap ||
        g.OffscreenCanvas && source instanceof g.OffscreenCanvas || g.SVGImageElement && source instanceof g.SVGImageElement) {
      if (g.HTMLImageElement && source instanceof g.HTMLImageElement && !source.complete) throw err("InvalidStateError", "Failed to construct 'VideoFrame': The image is still loading.");
      if (g.HTMLImageElement && source instanceof g.HTMLImageElement && source.naturalWidth === 0) throw err("InvalidStateError", "Failed to construct 'VideoFrame': The image is broken.");
      if (g.ImageBitmap && source instanceof g.ImageBitmap && source.width === 0) throw err("InvalidStateError", "Failed to construct 'VideoFrame': The ImageBitmap is closed.");
      if (g.HTMLVideoElement && source instanceof g.HTMLVideoElement && source.readyState < 2) throw err("InvalidStateError", "Failed to construct 'VideoFrame': The video has no frame yet.");
      if (o.timestamp === undefined && !(g.HTMLVideoElement && source instanceof g.HTMLVideoElement)) throw new TypeError("Failed to construct 'VideoFrame': required member timestamp is undefined.");
      var r = host.frameImage(offscreenElement(source) || source);
      id = r[0]; cw = r[1]; ch = r[2]; format = "RGBA";
    } else {
      throw new TypeError("Failed to construct 'VideoFrame': The provided value is not of type '(CSSImageValue or HTMLCanvasElement or HTMLImageElement or HTMLVideoElement or ImageBitmap or OffscreenCanvas or SVGImageElement or VideoFrame)'.");
    }
    var ts = o.timestamp !== undefined ? longlong(o.timestamp, "timestamp") : base ? base.timestamp :
      Math.round((source.currentTime || 0) * 1e6);
    var dur = o.duration !== undefined ? ulonglong(o.duration, "duration") : base ? base.duration : null;
    var vr = base ? base.vr : { x: 0, y: 0, width: cw, height: ch };
    if (o.visibleRect !== undefined) {
      vr = rectOf(o.visibleRect, "visibleRect");
      checkRect(vr, cw, ch, format, "visibleRect");
    }
    // Rotations add (a flipped frame's the other way); flips toggle.
    var rotation = o.rotation === undefined ? 0 : rotationOf(o.rotation), flip = !!o.flip;
    if (base) {
      rotation = (base.flip ? base.rotation - rotation : base.rotation + rotation) % 360;
      if (rotation < 0) rotation += 360;
      flip = base.flip !== flip;
    }
    var ds;
    if (o.displayWidth !== undefined || o.displayHeight !== undefined) ds = display(o, vr.width, vr.height, rotation);
    else if (base) {
      // (scaled from the visible rectangle as the base's display size is,
      // unrotated)
      var bw = base.rotation % 180 ? base.dh : base.dw, bh = base.rotation % 180 ? base.dw : base.dh;
      var w = Math.round(vr.width * bw / base.vr.width), h = Math.round(vr.height * bh / base.vr.height);
      ds = rotation % 180 ? [h, w] : [w, h];
    } else ds = display({}, vr.width, vr.height, rotation);
    var alpha = o.alpha === undefined ? "keep" : oneOf(o.alpha, ["keep", "discard"], "AlphaOption");
    var cs = base ? base.cs : srgb;
    if (base) id = call("fclone", source);
    if (alpha === "discard" && hasAlpha(format)) {
      var dropped = format === "RGBA" ? "RGBX" : format === "BGRA" ? "BGRX" : format.replace("A", "");
      var tmp = {};
      bind(tmp, id, { format: format, cw: cw, ch: ch, vr: vr, dw: 1, dh: 1, rotation: 0, flip: false, timestamp: 0, duration: null, cs: cs });
      id = call("fderive", tmp, dropped);
      call("fclose", tmp);
      format = dropped;
    }
    return bind(self, id, { format: format, cw: cw, ch: ch, vr: vr, dw: ds[0], dh: ds[1], rotation: rotation, flip: flip,
      timestamp: ts, duration: dur, cs: cs, metadata: o.metadata !== undefined ? metadataOf(o) : base ? base.metadata : {} });
  }
  function metadataOf(o) {
    if (o.metadata === undefined || o.metadata === null) return {};
    try { return g.structuredClone ? g.structuredClone(o.metadata) : Object.assign({}, o.metadata); }
    catch (x) { throw err("DataCloneError", "The metadata can't be cloned."); }
  }
  // bind makes self a frame: the engine's pixels (kept as id), and m.
  function bind(self, id, m) {
    m.frame = true;
    m.closed = false;
    self[$] = m;
    host.frameBind(self, id, m.vr.x, m.vr.y, m.vr.width, m.vr.height, m.dw, m.dh, m.rotation, m.flip);
    return self;
  }
  function frameState(f) { return st(f, "frame"); }
  function open(f, what) {
    var s = frameState(f);
    if (s.closed) throw err("InvalidStateError", "Failed to execute '" + what + "' on 'VideoFrame': VideoFrame is closed.");
    return s;
  }
  ro(VF, "format", function () { var s = frameState(this); return s.closed ? null : s.format; });
  ro(VF, "codedWidth", function () { var s = frameState(this); return s.closed ? 0 : s.cw; });
  ro(VF, "codedHeight", function () { var s = frameState(this); return s.closed ? 0 : s.ch; });
  ro(VF, "codedRect", function () { var s = frameState(this); return s.closed ? null : new g.DOMRectReadOnly(0, 0, s.cw, s.ch); });
  ro(VF, "visibleRect", function () { var s = frameState(this); return s.closed ? null : new g.DOMRectReadOnly(s.vr.x, s.vr.y, s.vr.width, s.vr.height); });
  ro(VF, "rotation", function () { return frameState(this).rotation; });
  ro(VF, "flip", function () { return frameState(this).flip; });
  ro(VF, "displayWidth", function () { var s = frameState(this); return s.closed ? 0 : s.dw; });
  ro(VF, "displayHeight", function () { var s = frameState(this); return s.closed ? 0 : s.dh; });
  ro(VF, "duration", function () { return frameState(this).duration; });
  ro(VF, "timestamp", function () { return frameState(this).timestamp; });
  ro(VF, "colorSpace", function () { return colorSpace(frameState(this).cs); });
  def(VF, "metadata", function metadata() {
    var s = open(this, "metadata");
    return g.structuredClone ? g.structuredClone(s.metadata) : Object.assign({}, s.metadata);
  });
  // (copyTo's and allocationSize's options: the rectangle, the format
  // to, and where its planes go)
  function copyPlan(s, options) {
    var o = dict(options, "VideoFrameCopyToOptions");
    var to = s.format;
    if (o.format !== undefined) {
      to = oneOf(o.format, formats, "VideoPixelFormat");
      if (to !== s.format && !isRGB(to)) throw err("NotSupportedError", "Failed to execute 'copyTo' on 'VideoFrame': Conversion to " + to + " isn't supported.");
    }
    var p3 = o.colorSpace !== undefined && oneOf(o.colorSpace, ["srgb", "display-p3"], "PredefinedColorSpace") === "display-p3" && isRGB(to);
    var r = s.vr;
    if (o.rect !== undefined) r = rectOf(o.rect, "rect");
    checkRect(r, s.cw, s.ch, s.format, "rect");
    return { to: to, p3: p3, rect: r, layout: layout(to, r, o.layout) };
  }
  def(VF, "allocationSize", function allocationSize() {
    var s = open(this, "allocationSize");
    return copyPlan(s, arguments[0]).layout.size;
  });
  def(VF, "copyTo", function copyTo(destination, options) {
    var self = this;
    try {
      var s = frameState(self);
      if (s.closed) throw err("InvalidStateError", "Failed to execute 'copyTo' on 'VideoFrame': VideoFrame is closed.");
      var d = bytes(destination, "destination");
      var plan = copyPlan(s, options);
      if (d.length < plan.layout.size) throw new TypeError("Failed to execute 'copyTo' on 'VideoFrame': The destination buffer is not large enough.");
      var r = plan.rect;
      var data = call("fcopy", self, r.x, r.y, r.width, r.height, plan.to === s.format && !plan.p3 ? "" : plan.to, plan.p3);
      plan.layout.planes.forEach(function (p, i) {
        var src = new U8(data[i]);
        for (var y = 0; y < p.rows; y++) d.set(src.subarray(y * p.rowBytes, (y + 1) * p.rowBytes), p.offset + y * p.stride);
      });
      return Promise.resolve(plan.layout.planes.map(function (p) { return { offset: p.offset, stride: p.stride }; }));
    } catch (x) {
      return Promise.reject(x);
    }
  });
  def(VF, "clone", function clone() {
    var s = open(this, "clone");
    var m = Object.assign({}, s);
    return bind(Object.create(VF), call("fclone", this), m);
  });
  def(VF, "close", function close() {
    var s = frameState(this);
    if (s.closed) return;
    s.closed = true;
    call("fclose", this);
  });

  // What's transferable of what's here: each kind's name, whether an
  // object is one, whether it's gone already, how it goes, and what's done
  // once it has.
  var movable = [
    { name: "VideoFrame", is: function (s) { return s.frame; }, gone: function () { return false; }, id: function () { return ["k"]; },
      done: function (s, x) { if (!s.closed) { s.closed = true; call("fclose", x); } } },
    { name: "AudioData", is: function (s) { return s.audio; }, gone: function () { return false; }, id: function () { return ["k"]; },
      done: function (s) { s.closed = true; s.data = new U8(0); } }
  ];
  function moves(x) {
    var s = x[$];
    return s ? movable.find(function (m) { return m.is(s, x); }) : undefined;
  }
  host.transferExtra = function (x) { var m = moves(x); return m ? m.name : ""; };
  host.transferExtraGone = function (x) { return moves(x).gone(x[$]); };
  host.transferExtraID = function (x) { return moves(x).id(x[$]); };
  host.transferExtraDone = function (x) { moves(x).done(x[$], x); };
  // (a frame goes as its pixels, which nothing changes, and what's said
  // of it)
  host.cloneKit("VideoFrame", VideoFrame, function (f, moving) {
    var s = frameState(f);
    if (s.closed && !moving) throw err("DataCloneError", "A VideoFrame could not be cloned because it was closed.");
    var m = Object.assign({}, s, { cs: s.cs.toJSON ? s.cs.toJSON() : s.cs });
    return [s.closed ? null : host.frameOut(f), JSON.stringify(m)];
  }, function (pix, m) {
    m = JSON.parse(m);
    var f = Object.create(VF);
    if (pix) return bind(f, host.frameIn(pix), m);
    f[$] = m;
    return f;
  });
  host.cloneKit("AudioData", AudioData, function (a, moving) {
    var s = audioState(a);
    if (s.closed && !moving) throw err("DataCloneError", "AudioData could not be cloned because it was closed.");
    return [bufferOf(s.data), JSON.stringify(Object.assign({}, s, { data: null }))];
  }, function (data, m) {
    var a = Object.create(AD);
    a[$] = Object.assign(JSON.parse(m), { data: new U8(data) });
    return a;
  });

  // -------------------------------------------------------- AudioData --
  var sampleFormats = ["u8", "s16", "s32", "f32", "u8-planar", "s16-planar", "s32-planar", "f32-planar"];
  function sampleBytes(f) { return f.indexOf("u8") === 0 ? 1 : f.indexOf("s16") === 0 ? 2 : 4; }
  function isPlanar(f) { return f.indexOf("-planar") > 0; }
  // (a sample, as a float: read and written)
  // (an integer's scaled by its range's end: the most for one above
  // zero, the least below)
  function readSample(dv, f, i) {
    var x;
    switch (f.replace("-planar", "")) {
      case "u8": x = dv.getUint8(i) - 128; return x < 0 ? x / 128 : x / 127;
      case "s16": x = dv.getInt16(i * 2, true); return x < 0 ? x / 32768 : x / 32767;
      case "s32": x = dv.getInt32(i * 4, true); return x < 0 ? x / 2147483648 : x / 2147483647;
    }
    return dv.getFloat32(i * 4, true);
  }
  function writeSample(dv, f, i, v) {
    var c = v < -1 ? -1 : v > 1 ? 1 : v;
    switch (f.replace("-planar", "")) {
      case "u8": dv.setUint8(i, 128 + Math.trunc(c < 0 ? c * 128 : c * 127)); return;
      case "s16": dv.setInt16(i * 2, Math.trunc(c < 0 ? c * 32768 : c * 32767), true); return;
      case "s32": dv.setInt32(i * 4, Math.trunc(c < 0 ? c * 2147483648 : c * 2147483647), true); return;
    }
    dv.setFloat32(i * 4, v, true);
  }
  function AudioData(init) {
    needNew(new.target, "AudioData");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'AudioData': 1 argument required, but only 0 present.");
    var o = dict(init, "AudioDataInit");
    ["format", "sampleRate", "numberOfFrames", "numberOfChannels", "timestamp", "data"].forEach(function (k) {
      if (o[k] === undefined) throw new TypeError("Failed to construct 'AudioData': required member " + k + " is undefined.");
    });
    var format = oneOf(o.format, sampleFormats, "AudioSampleFormat");
    var rate = +o.sampleRate;
    if (!isFinite(rate)) throw new TypeError("Failed to construct 'AudioData': sampleRate is not finite.");
    var frames = ulong(o.numberOfFrames, "numberOfFrames"), ch = ulong(o.numberOfChannels, "numberOfChannels");
    var ts = longlong(o.timestamp, "timestamp");
    if (rate <= 0) throw new TypeError("Failed to construct 'AudioData': sampleRate must be positive.");
    if (frames === 0) throw new TypeError("Failed to construct 'AudioData': numberOfFrames is 0.");
    if (ch === 0) throw new TypeError("Failed to construct 'AudioData': numberOfChannels is 0.");
    var src = bytes(o.data, "data");
    var need = frames * ch * sampleBytes(format);
    if (src.length < need) throw new TypeError("Failed to construct 'AudioData': data is too small (" + src.length + " < " + need + ").");
    var list = transferList(o);
    this[$] = { audio: true, format: format, rate: Math.fround(rate), frames: frames, ch: ch, timestamp: ts, data: src.slice(0, need), closed: false };
    list.forEach(detach);
  }
  iface("AudioData", AudioData);
  var AD = AudioData.prototype;
  function audioState(a) { return st(a, "audio"); }
  ro(AD, "format", function () { var s = audioState(this); return s.closed ? null : s.format; });
  ro(AD, "sampleRate", function () { var s = audioState(this); return s.closed ? 0 : s.rate; });
  ro(AD, "numberOfFrames", function () { var s = audioState(this); return s.closed ? 0 : s.frames; });
  ro(AD, "numberOfChannels", function () { var s = audioState(this); return s.closed ? 0 : s.ch; });
  ro(AD, "duration", function () { var s = audioState(this); return s.closed ? 0 : Math.trunc(s.frames / s.rate * 1e6); });
  ro(AD, "timestamp", function () { return audioState(this).timestamp; });
  // (what a copy takes: its format, plane, offset and count)
  function audioPlan(s, options) {
    if (options === undefined || options === null || typeof options !== "object") throw new TypeError("Failed to execute on 'AudioData': 1 argument required.");
    if (options.planeIndex === undefined) throw new TypeError("Failed to execute on 'AudioData': required member planeIndex is undefined.");
    var to = options.format === undefined ? s.format : oneOf(options.format, sampleFormats, "AudioSampleFormat");
    var plane = ulong(options.planeIndex, "planeIndex");
    if (isPlanar(to) ? plane >= s.ch : plane > 0) throw new RangeError("Failed to execute on 'AudioData': The planeIndex (" + plane + ") is out of range.");
    var off = options.frameOffset === undefined ? 0 : ulong(options.frameOffset, "frameOffset");
    if (off >= s.frames) throw new RangeError("Failed to execute on 'AudioData': The frameOffset (" + off + ") is out of range.");
    var count = options.frameCount === undefined ? s.frames - off : ulong(options.frameCount, "frameCount");
    if (count > s.frames - off) throw new RangeError("Failed to execute on 'AudioData': The frameCount (" + count + ") is too large.");
    var elements = isPlanar(to) ? count : count * s.ch;
    return { to: to, plane: plane, off: off, count: count, size: elements * sampleBytes(to) };
  }
  def(AD, "allocationSize", function allocationSize(options) {
    var s = audioState(this);
    if (s.closed) throw err("InvalidStateError", "Failed to execute 'allocationSize' on 'AudioData': AudioData is closed.");
    return audioPlan(s, options).size;
  });
  def(AD, "copyTo", function copyTo(destination, options) {
    var s = audioState(this);
    if (s.closed) throw err("InvalidStateError", "Failed to execute 'copyTo' on 'AudioData': AudioData is closed.");
    var p = audioPlan(s, options);
    var d = bytes(destination, "destination");
    if (d.length < p.size) throw new RangeError("Failed to execute 'copyTo' on 'AudioData': The destination is too small.");
    var sv = new DataView(s.data.buffer, s.data.byteOffset, s.data.byteLength);
    var dv = new DataView(d.buffer, d.byteOffset, d.byteLength);
    var fromPlanar = isPlanar(s.format), toPlanar = isPlanar(p.to);
    // (the same layout: the bytes as they are)
    if (p.to === s.format) {
      var bpsS = sampleBytes(s.format);
      var start = fromPlanar ? (p.plane * s.frames + p.off) * bpsS : p.off * s.ch * bpsS;
      d.set(s.data.subarray(start, start + p.size));
      return;
    }
    var n = toPlanar ? p.count : p.count * s.ch;
    for (var k = 0; k < n; k++) {
      var frame = p.off + (toPlanar ? k : Math.floor(k / s.ch));
      var chn = toPlanar ? p.plane : k % s.ch;
      var si = fromPlanar ? chn * s.frames + frame : frame * s.ch + chn;
      writeSample(dv, p.to, k, readSample(sv, s.format, si));
    }
  });
  def(AD, "clone", function clone() {
    var s = audioState(this);
    if (s.closed) throw err("InvalidStateError", "Failed to execute 'clone' on 'AudioData': AudioData is closed.");
    var a = Object.create(AD);
    a[$] = Object.assign({}, s);
    return a;
  });
  def(AD, "close", function close() {
    var s = audioState(this);
    s.closed = true;
    s.data = new U8(0);
  });
  function audioDataOf(rate, ts, chans) {
    var frames = chans[0].length, ch = chans.length;
    var data = new F32(frames * ch);
    for (var c = 0; c < ch; c++) {
      var src = chans[c];
      for (var i = 0; i < frames; i++) data[i * ch + c] = src[i];
    }
    var a = Object.create(AD);
    a[$] = { audio: true, format: "f32", rate: rate, frames: frames, ch: ch, timestamp: ts, data: new U8(data.buffer), closed: false };
    return a;
  }
  // planarOf is an AudioData's sound, a Float32Array a channel.
  function planarOf(a) {
    var dv = new DataView(a.data.buffer, a.data.byteOffset, a.data.byteLength), planar = /-planar$/.test(a.format);
    var out = [];
    for (var c = 0; c < a.ch; c++) {
      var p = new F32(a.frames);
      for (var i = 0; i < a.frames; i++) p[i] = readSample(dv, a.format, planar ? c * a.frames + i : i * a.ch + c);
      out.push(p);
    }
    return out;
  }


  // ---------------------------------------- ImageBitmapRenderingContext --
  // A canvas's "bitmaprenderer" context: it shows an ImageBitmap, handed
  // over (host.bitmapTransfer detaches it). One context an element (its
  // canvas the element, or the OffscreenCanvas it's for).
  var bitmapRenderer = function () { return null; };
  if (g.HTMLCanvasElement) (function () {
    var CP = g.HTMLCanvasElement.prototype, getCtx = CP.getContext;
    function IBRC() { throw new TypeError("Illegal constructor"); }
    iface("ImageBitmapRenderingContext", IBRC);
    var R = IBRC.prototype;
    var ctxs = new WeakMap();
    bitmapRenderer = function (el, canvas, opts) {
      var alpha = true;
      if (opts !== undefined && opts !== null) {
        if (typeof opts !== "object" && typeof opts !== "function") throw new TypeError("Failed to execute 'getContext': The provided value is not of type 'ImageBitmapRenderingContextSettings'.");
        if (opts.alpha !== undefined) alpha = !!opts.alpha;
      }
      if (!host.bitmapRenderer(el, alpha)) return null;
      var c = ctxs.get(el);
      if (!c) { c = Object.create(R); c[$] = { ibrc: true, el: el, canvas: canvas }; ctxs.set(el, c); }
      return c;
    };
    ro(R, "canvas", function () { return st(this, "ibrc").canvas; });
    def(R, "transferFromImageBitmap", function transferFromImageBitmap(bitmap) {
      var s = st(this, "ibrc");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'transferFromImageBitmap' on 'ImageBitmapRenderingContext': 1 argument required, but only 0 present.");
      host.bitmapTransfer(s.el, bitmap);
    });
    def(CP, "getContext", { getContext: function (contextId) {
      if (arguments.length >= 1 && String(contextId) === "bitmaprenderer") return bitmapRenderer(this, this, arguments[1]);
      return getCtx.apply(this, arguments);
    } }.getContext);
  })();

  // ---------------------------------------------------- OffscreenCanvas --
  // An OffscreenCanvas is a canvas element of its own, never in a
  // document: its bitmap and contexts are that element's.
  var doc = g.document, makeElement = g.Document && g.Document.prototype.createElement;
  var offscreenElement = function () { return null; };
  if (doc && makeElement && g.CanvasRenderingContext2D) (function () {
    var C2D = g.CanvasRenderingContext2D.prototype;
    var elToBlob = g.HTMLCanvasElement.prototype.toBlob, elGetContext = g.HTMLCanvasElement.prototype.getContext;
    var widthOf = Object.getOwnPropertyDescriptor(g.HTMLCanvasElement.prototype, "width");
    var heightOf = Object.getOwnPropertyDescriptor(g.HTMLCanvasElement.prototype, "height");
    function oc(o) { return st(o, "offscreen"); }
    var settings = ["alpha", "antialias", "colorSpace", "colorType", "depth", "desynchronized", "failIfMajorPerformanceCaveat", "powerPreference",
      "premultipliedAlpha", "preserveDrawingBuffer", "stencil", "willReadFrequently", "xrCompatible"];
    offscreenElement = function (x) {
      var s = x !== null && typeof x === "object" ? x[$] : undefined;
      return s && s.offscreen ? s.el : null;
    };
    function unwrapped(f) {
      var w = function () {
        var a = Array.prototype.slice.call(arguments);
        if (a.length) a[0] = offscreenElement(a[0]) || a[0];
        return f.apply(this, a);
      };
      Object.defineProperty(w, "name", { value: f.name });
      Object.defineProperty(w, "length", { value: f.length });
      return w;
    }
    // (what takes an image takes an OffscreenCanvas as its element)
    ["drawImage", "createPattern"].forEach(function (k) { if (C2D[k]) C2D[k] = unwrapped(C2D[k]); });
    if (g.createImageBitmap) g.createImageBitmap = unwrapped(g.createImageBitmap);
    [g.WebGLRenderingContext, g.WebGL2RenderingContext].forEach(function (G) {
      if (!G) return;
      ["texImage2D", "texSubImage2D"].forEach(function (k) {
        var f = G.prototype[k];
        if (!f) return;
        var w = function () {
          var a = Array.prototype.slice.call(arguments);
          for (var i = 0; i < a.length; i++) a[i] = offscreenElement(a[i]) || a[i];
          return f.apply(this, a);
        };
        Object.defineProperty(w, "name", { value: f.name });
        Object.defineProperty(w, "length", { value: f.length });
        G.prototype[k] = w;
      });
    });

    function OffscreenCanvas(width, height) {
      needNew(new.target, "OffscreenCanvas");
      if (arguments.length < 2) throw new TypeError("Failed to construct 'OffscreenCanvas': 2 arguments required, but only " + arguments.length + " present.");
      var w = ulonglong(width, "width"), h = ulonglong(height, "height");
      var el = makeElement.call(doc, "canvas");
      widthOf.set.call(el, w);
      heightOf.set.call(el, h);
      this[$] = { offscreen: true, el: el, kind: null, ctx: null, self: this };
    }
    iface("OffscreenCanvas", OffscreenCanvas, EventTarget);
    var P = OffscreenCanvas.prototype;
    acc(P, "width", function () { var s = oc(this); return s.detached ? 0 : widthOf.get.call(s.el); }, function (v) {
      var s = oc(this);
      v = ulonglong(v, "width");
      if (s.detached) throw err("InvalidStateError", "Failed to set the 'width' property on 'OffscreenCanvas': Cannot resize a detached OffscreenCanvas.");
      widthOf.set.call(s.el, v);
    });
    acc(P, "height", function () { var s = oc(this); return s.detached ? 0 : heightOf.get.call(s.el); }, function (v) {
      var s = oc(this);
      v = ulonglong(v, "height");
      if (s.detached) throw err("InvalidStateError", "Failed to set the 'height' property on 'OffscreenCanvas': Cannot resize a detached OffscreenCanvas.");
      heightOf.set.call(s.el, v);
    });
    handler(P, "contextlost");
    handler(P, "contextrestored");
    def(P, "getContext", function getContext(contextId) {
      var s = oc(this);
      if (arguments.length < 1) throw new TypeError("Failed to execute 'getContext' on 'OffscreenCanvas': 1 argument required, but only 0 present.");
      var id = oneOf(contextId, ["2d", "bitmaprenderer", "webgl", "webgl2", "webgpu"], "OffscreenRenderingContextId");
      if (s.detached) throw err("InvalidStateError", "Failed to execute 'getContext' on 'OffscreenCanvas': The canvas has been transferred.");
      // (the settings are read once, before anything's looked at: a getter
      // may have made a context, or transferred the canvas)
      var opts = arguments[1], given = opts;
      if (opts !== null && (typeof opts === "object" || typeof opts === "function")) {
        given = {};
        settings.forEach(function (k) {
          var v = opts[k];
          if (v !== undefined) given[k] = k === "colorSpace" || k === "colorType" || k === "powerPreference" ? String(v) : !!v;
        });
        if (s.detached) throw err("InvalidStateError", "Failed to execute 'getContext' on 'OffscreenCanvas': The canvas has been transferred.");
      }
      if (s.kind !== null) return s.kind === id ? s.ctx : null;
      if (id === "webgpu") return null;
      if (id === "bitmaprenderer") {
        var b = bitmapRenderer(s.el, this, given);
        if (b) { s.kind = id; s.ctx = b; }
        return b;
      }
      var real = elGetContext.call(s.el, id, given);
      if (!real) return null;
      s.kind = id;
      if (id !== "2d") {
        // (its canvas is this, not the element under it)
        var self = this;
        Object.defineProperty(real, "canvas", { get: function () { return self; }, configurable: true });
      }
      if (id === "2d") {
        var c = Object.create(OC2D.prototype);
        c[$] = { offctx: true, real: real, canvas: this };
        s.ctx = c;
      } else s.ctx = real;
      return s.ctx;
    });
    // made is an OffscreenCanvas of w × h, drawing for a placeholder's
    // link (0: none).
    function made(w, h, link) {
      var o = Object.create(P);
      var el = makeElement.call(doc, "canvas");
      widthOf.set.call(el, w);
      heightOf.set.call(el, h);
      o[$] = { offscreen: true, el: el, kind: null, ctx: null, self: o, link: link };
      if (link && host.canvasAttach) host.canvasAttach(el, link);
      return o;
    }
    if (host.canvasHooks) {
      host.canvasHooks(made);
      // An OffscreenCanvas is transferable (without a context): it goes
      // as its link and size.
      movable.push({ name: "OffscreenCanvas", is: function (s, x) { return s.offscreen && s.self === x; },
        gone: function (s) {
          if (!s.detached && s.kind !== null) throw err("InvalidStateError", "An OffscreenCanvas could not be transferred because it had a rendering context.");
          return !!s.detached;
        },
        id: function (s) { return ["c", s.link || 0, widthOf.get.call(s.el), heightOf.get.call(s.el)]; },
        done: function (s) { s.detached = true; s.link = 0; } });
      if (g.HTMLCanvasElement) (function () {
        var CP = g.HTMLCanvasElement.prototype;
        var placeholders = new WeakSet(), withContext = new WeakSet();
        var get = CP.getContext;
        def(CP, "getContext", { getContext: function (contextId) {
          if (placeholders.has(this)) throw err("InvalidStateError", "Failed to execute 'getContext' on 'HTMLCanvasElement': Cannot get context from a canvas that has transferred its control to offscreen.");
          var c = get.apply(this, arguments);
          if (c) withContext.add(this);
          return c;
        } }.getContext);
        def(CP, "transferControlToOffscreen", { transferControlToOffscreen: function () {
          var w = widthOf.get.call(this), h = heightOf.get.call(this);
          if (withContext.has(this)) throw err("InvalidStateError", "Failed to execute 'transferControlToOffscreen' on 'HTMLCanvasElement': Cannot transfer control from a canvas that has a rendering context.");
          if (placeholders.has(this)) throw err("InvalidStateError", "Failed to execute 'transferControlToOffscreen' on 'HTMLCanvasElement': Cannot transfer control from a canvas for more than one time.");
          placeholders.add(this);
          return made(w, h, host.canvasPlaceholder(this));
        } }.transferControlToOffscreen);
        ["width", "height"].forEach(function (k) {
          var d = Object.getOwnPropertyDescriptor(CP, k);
          var set = { set: function (v) {
            if (placeholders.has(this)) throw err("InvalidStateError", "Failed to set the '" + k + "' property on 'HTMLCanvasElement': Cannot resize canvas after call to transferControlToOffscreen().");
            return d.set.call(this, v);
          } }.set;
          Object.defineProperty(set, "name", { value: "set " + k });
          Object.defineProperty(CP, k, { get: d.get, set: set, configurable: true, enumerable: d.enumerable });
        });
      })();
    }
    def(P, "transferToImageBitmap", function transferToImageBitmap() {
      var s = oc(this);
      if (s.detached || s.kind === null) throw err("InvalidStateError", "Failed to execute 'transferToImageBitmap' on 'OffscreenCanvas': The canvas has no context.");
      var b = host.canvasBitmap(s.el, s.kind === "2d");
      // (and a new, clear bitmap the same size: a 2D context's state stays)
      if (s.kind !== "2d") widthOf.set.call(s.el, widthOf.get.call(s.el));
      return b;
    });
    def(P, "convertToBlob", function convertToBlob(options) {
      var s;
      try { s = oc(this); } catch (x) { return Promise.reject(x); }
      var o;
      try { o = dict(options, "ImageEncodeOptions"); } catch (x) { return Promise.reject(x); }
      if (s.detached) return Promise.reject(err("InvalidStateError", "Failed to execute 'convertToBlob' on 'OffscreenCanvas': The canvas has been transferred."));
      if (widthOf.get.call(s.el) === 0 || heightOf.get.call(s.el) === 0) return Promise.reject(err("IndexSizeError", "Failed to execute 'convertToBlob' on 'OffscreenCanvas': The canvas has no pixels."));
      var type = o.type === undefined ? "image/png" : String(o.type);
      var quality = o.quality === undefined ? undefined : +o.quality;
      return new Promise(function (res, rej) {
        try {
          elToBlob.call(s.el, function (b) {
            if (b) res(b);
            else rej(err("EncodingError", "Failed to execute 'convertToBlob' on 'OffscreenCanvas': Encoding failed."));
          }, type, quality);
        } catch (x) { rej(x); }
      });
    });

    // Its 2D context: CanvasRenderingContext2D's members, on the
    // element's context.
    function OC2D() { throw new TypeError("Illegal constructor"); }
    iface("OffscreenCanvasRenderingContext2D", OC2D);
    var Q = OC2D.prototype;
    function realOf(o) { return st(o, "offctx").real; }
    var skip = { constructor: 1, canvas: 1, drawFocusIfNeeded: 1, scrollPathIntoView: 1 };
    Object.getOwnPropertyNames(C2D).forEach(function (k) {
      if (skip[k]) return;
      var d = Object.getOwnPropertyDescriptor(C2D, k);
      if (typeof d.value === "function") {
        var f = d.value;
        var w = function () {
          var a = Array.prototype.slice.call(arguments);
          if (a.length) a[0] = offscreenElement(a[0]) || a[0];
          return f.apply(realOf(this), a);
        };
        Object.defineProperty(w, "name", { value: f.name });
        Object.defineProperty(w, "length", { value: f.length });
        def(Q, k, w);
      } else if (d.get) {
        acc(Q, k, function () { return d.get.call(realOf(this)); }, d.set && function (v) { d.set.call(realOf(this), v); });
      }
    });
    ro(Q, "canvas", function () { return st(this, "offctx").canvas; });
    def(Q, "commit", function commit() { st(this, "offctx"); });
  })();

  // --------------------------------------------------------- decoders --
  var decoders = new Map(); // (the engine's ids: their decoder's state)
  var flushes = 0;

  // A decoder's engine side is a generation, one a configure(): what's
  // decoded goes to the newest. A new one starts once the one before
  // has decoded what was given it (flushed, then closed); reset() and
  // close() drop them all.
  function generation(s, codecConfig, before) {
    var gen = { id: 0, waiting: [], dead: false };
    function start() {
      if (gen.dead) return;
      try {
        gen.id = s.open(codecConfig, gen);
      } catch (x) {
        closeWith(s, err("NotSupportedError", "Failed to execute 'configure' on '" + s.name + "': Unsupported configuration."));
        return;
      }
      decoders.set(gen.id, s);
      var w = gen.waiting;
      gen.waiting = null;
      w.forEach(function (f) { f(gen.id); });
    }
    if (before) retire(s, before, start);
    else later(start);
    return gen;
  }
  // (a generation's work goes once it's made)
  function send(gen, f) {
    if (gen.dead) return;
    if (gen.id) f(gen.id);
    else gen.waiting.push(f);
  }
  function retire(s, gen, then) {
    var id = ++flushes;
    s.retiring.set(id, { gen: gen, then: then });
    send(gen, function (eid) { call(s.kind + "flush", eid, id); });
  }

  // decoderClass makes VideoDecoder or AudioDecoder: kind "v" or "a".
  function decoderClass(name, kind) {
    function Decoder(init) {
      needNew(new.target, name);
      if (arguments.length < 1) throw new TypeError("Failed to construct '" + name + "': 1 argument required, but only 0 present.");
      var o = dict(init, name + "Init");
      if (typeof o.output !== "function") throw new TypeError("Failed to construct '" + name + "': required member output is not a function.");
      if (typeof o.error !== "function") throw new TypeError("Failed to construct '" + name + "': required member error is not a function.");
      this[$] = { dec: true, kind: kind, name: name, self: this, output: o.output, error: o.error, state: "unconfigured", queue: 0,
        gen: null, gens: [], config: null, needKey: true, flushes: new Map(), retiring: new Map(), tags: new Map(), tagSeq: 0, dequeueing: false,
        open: function (c) {
          var d = c.description ? bufferOf(c.description) : null;
          return kind === "v" ? call("vconfigure", c.codec, d) : call("aconfigure", c.codec, c.sampleRate, c.numberOfChannels, d);
        } };
    }
    iface(name, Decoder, EventTarget);
    var P = Decoder.prototype;
    ro(P, "state", function () { return st(this, "dec").state; });
    ro(P, "decodeQueueSize", function () { return st(this, "dec").queue; });
    handler(P, "dequeue");
    def(P, "configure", function configure(config) {
      var s = st(this, "dec");
      var c = kind === "v" ? videoConfig(config) : audioConfig(config);
      if (s.state === "closed") throw err("InvalidStateError", "Failed to execute 'configure' on '" + name + "': Cannot call 'configure' on a closed codec.");
      s.state = "configured";
      s.needKey = true;
      s.config = c;
      s.gen = generation(s, c, s.gen);
      s.gens.push(s.gen);
    });
    def(P, "decode", function decode(chunk) {
      var s = st(this, "dec");
      var Chunk = kind === "v" ? EncodedVideoChunk : EncodedAudioChunk;
      if (!(chunk instanceof Chunk)) throw new TypeError("Failed to execute 'decode' on '" + name + "': parameter 1 is not of type '" + Chunk.name + "'.");
      if (s.state !== "configured") throw err("InvalidStateError", "Failed to execute 'decode' on '" + name + "': Cannot call 'decode' on an " + s.state + " codec.");
      var c = st(chunk, "chunk");
      if (s.needKey) {
        if (c.type !== "key") throw err("DataError", "Failed to execute 'decode' on '" + name + "': A key frame is required after configure() or flush().");
        s.needKey = false;
      }
      s.queue++;
      var tag = ++s.tagSeq;
      // (each output has its chunk's times, and the configuration then)
      s.tags.set(tag, { timestamp: c.timestamp, duration: c.duration, config: s.config });
      var data = bufferOf(c.data), key = c.type === "key";
      send(s.gen, function (id) {
        if (kind === "v") call("vdecode", id, tag, key, data);
        else call("adecode", id, tag, data);
      });
    });
    def(P, "flush", function flush() {
      var s;
      try { s = st(this, "dec"); } catch (x) { return Promise.reject(x); }
      if (s.state !== "configured") return Promise.reject(err("InvalidStateError", "Failed to execute 'flush' on '" + name + "': Cannot call 'flush' on an " + s.state + " codec."));
      s.needKey = true;
      var id = ++flushes;
      return new Promise(function (res, rej) {
        s.flushes.set(id, { resolve: res, reject: rej });
        send(s.gen, function (eid) { call(kind + "flush", eid, id); });
      });
    });
    def(P, "reset", function reset() {
      var s = st(this, "dec");
      if (s.state === "closed") throw err("InvalidStateError", "Failed to execute 'reset' on '" + name + "': Cannot call 'reset' on a closed codec.");
      resetWith(s, err("AbortError", "Aborted due to reset."));
    });
    def(P, "close", function close() {
      var s = st(this, "dec");
      if (s.state === "closed") throw err("InvalidStateError", "Failed to execute 'close' on '" + name + "': Cannot call 'close' on a closed codec.");
      closeWith(s, err("AbortError", "Aborted due to close."));
    });
    def(Decoder, "isConfigSupported", function isConfigSupported(config) {
      var c;
      try { c = kind === "v" ? videoConfig(config) : audioConfig(config); }
      catch (x) { return Promise.reject(x); }
      var v = call(kind === "v" ? "videoCodec" : "audioCodec", c.codec);
      var out = Object.assign({}, c);
      if (c.description) out.description = c.description.slice().buffer;
      if (out.colorSpace) out.colorSpace = Object.assign({}, out.colorSpace);
      var supported = v === "ok";
      if (supported && kind === "a" && (c.codec === "vorbis" || c.codec === "flac") && !c.description) supported = false;
      if (supported && kind === "a" && c.codec === "opus" && c.numberOfChannels > 2 && !c.description) supported = false;
      return Promise.resolve({ supported: supported, config: out });
    });
    return Decoder;
  }
  function resetWith(s, e) {
    s.gens.forEach(function (gen) {
      gen.dead = true;
      if (gen.id) { call(s.kind + "close", gen.id); decoders.delete(gen.id); }
    });
    s.gens = [];
    s.gen = null;
    s.retiring.clear();
    s.state = "unconfigured";
    s.config = null;
    s.tags.clear();
    s.flushes.forEach(function (f) { f.reject(e); });
    s.flushes.clear();
    if (s.queue > 0) { s.queue = 0; dequeued(s); }
  }
  function closeWith(s, e) {
    resetWith(s, e);
    s.state = "closed";
    if (e.name !== "AbortError") s.error.call(undefined, e);
  }
  function dequeued(s) {
    if (s.dequeueing) return;
    s.dequeueing = true;
    later(function () {
      s.dequeueing = false;
      dispatch.call(s.self, new Event("dequeue"));
    });
  }

  function videoConfig(config) {
    if (config === undefined || config === null || typeof config !== "object") throw new TypeError("Failed to execute: 1 argument required: the VideoDecoderConfig.");
    if (config.codec === undefined) throw new TypeError("Failed to execute: required member codec is undefined.");
    var c = { codec: String(config.codec) };
    if (c.codec.trim() === "") throw new TypeError("Failed to execute: Invalid codec; codec is required.");
    if (config.description !== undefined) {
      var d = bytes(config.description, "description");
      if (isDetached(config.description.buffer || config.description)) throw new TypeError("Failed to execute: The description is detached.");
      c.description = d.slice();
    }
    if ((config.codedWidth === undefined) !== (config.codedHeight === undefined)) throw new TypeError("Failed to execute: codedWidth and codedHeight go together.");
    if (config.codedWidth !== undefined) {
      c.codedWidth = ulong(config.codedWidth, "codedWidth"); c.codedHeight = ulong(config.codedHeight, "codedHeight");
      if (c.codedWidth === 0 || c.codedHeight === 0) throw new TypeError("Failed to execute: Invalid coded size.");
    }
    if ((config.displayAspectWidth === undefined) !== (config.displayAspectHeight === undefined)) throw new TypeError("Failed to execute: displayAspectWidth and displayAspectHeight go together.");
    if (config.displayAspectWidth !== undefined) {
      c.displayAspectWidth = ulong(config.displayAspectWidth, "displayAspectWidth"); c.displayAspectHeight = ulong(config.displayAspectHeight, "displayAspectHeight");
      if (c.displayAspectWidth === 0 || c.displayAspectHeight === 0) throw new TypeError("Failed to execute: Invalid display aspect.");
    }
    if (config.colorSpace !== undefined) c.colorSpace = colorSpace(config.colorSpace).toJSON();
    if (config.hardwareAcceleration !== undefined) c.hardwareAcceleration = oneOf(config.hardwareAcceleration, ["no-preference", "prefer-hardware", "prefer-software"], "HardwareAcceleration");
    if (config.optimizeForLatency !== undefined) c.optimizeForLatency = !!config.optimizeForLatency;
    if (config.rotation !== undefined) c.rotation = rotationOf(config.rotation);
    if (config.flip !== undefined) c.flip = !!config.flip;
    return c;
  }
  function audioConfig(config) {
    if (config === undefined || config === null || typeof config !== "object") throw new TypeError("Failed to execute: 1 argument required: the AudioDecoderConfig.");
    ["codec", "sampleRate", "numberOfChannels"].forEach(function (k) {
      if (config[k] === undefined) throw new TypeError("Failed to execute: required member " + k + " is undefined.");
    });
    var c = { codec: String(config.codec), sampleRate: ulong(config.sampleRate, "sampleRate"), numberOfChannels: ulong(config.numberOfChannels, "numberOfChannels") };
    if (c.codec.trim() === "") throw new TypeError("Failed to execute: Invalid codec; codec is required.");
    if (c.sampleRate === 0) throw new TypeError("Failed to execute: Invalid sample rate.");
    if (c.numberOfChannels === 0) throw new TypeError("Failed to execute: Invalid channel count.");
    if (config.description !== undefined) {
      var d = bytes(config.description, "description");
      if (isDetached(config.description.buffer || config.description)) throw new TypeError("Failed to execute: The description is detached.");
      c.description = d.slice();
    }
    return c;
  }
  function flushed(s, data) {
    var rt = s.retiring.get(data);
    if (rt) {
      // (a generation done with: closed, and the next one started)
      s.retiring.delete(data);
      call(s.kind + "close", rt.gen.id);
      decoders.delete(rt.gen.id);
      rt.gen.dead = true;
      s.gens = s.gens.filter(function (x) { return x !== rt.gen; });
      rt.then();
      return;
    }
    var fl = s.flushes.get(data);
    s.flushes.delete(data);
    if (fl) fl.resolve();
  }
  function chunkOf(Chunk, type, ts, dur, buf) {
    var k = Object.create(Chunk.prototype);
    k[$] = { chunk: true, type: type, timestamp: ts, duration: dur, data: new U8(buf) };
    return k;
  }

  // --------------------------------------------------------- encoders --
  // encoderClass makes VideoEncoder ("ve") or AudioEncoder ("ae"); their
  // engine sides are generations as a decoder's are.
  function encoderClass(name, kind) {
    var video = kind === "ve";
    function Encoder(init) {
      needNew(new.target, name);
      if (arguments.length < 1) throw new TypeError("Failed to construct '" + name + "': 1 argument required, but only 0 present.");
      var o = dict(init, name + "Init");
      if (typeof o.output !== "function") throw new TypeError("Failed to construct '" + name + "': required member output is not a function.");
      if (typeof o.error !== "function") throw new TypeError("Failed to construct '" + name + "': required member error is not a function.");
      this[$] = { enc: true, kind: kind, name: name, self: this, output: o.output, error: o.error, state: "unconfigured", queue: 0,
        gen: null, gens: [], config: null, flushes: new Map(), retiring: new Map(), tags: new Map(), tagSeq: 0, dequeueing: false,
        open: function (c, gen) {
          if (!encoderSupported(kind, c)) throw new TypeError("unsupported");
          if (video) {
            return call("venc", c.codec, c.width, c.height, c.bitrate || 0, c.framerate || 0, c.bitrateMode === "constant",
              c.latencyMode === "realtime", gen.layers);
          }
          var op = c.opus || {};
          var r = call("aenc", c.sampleRate, c.numberOfChannels, c.bitrate || 0, c.bitrateMode === "constant",
            op.frameDuration || 20000, op.complexity || 0, !!op.usedtx);
          gen.description = r[1];
          return r[0];
        } };
    }
    iface(name, Encoder, EventTarget);
    var P = Encoder.prototype;
    ro(P, "state", function () { return st(this, "enc").state; });
    ro(P, "encodeQueueSize", function () { return st(this, "enc").queue; });
    handler(P, "dequeue");
    def(P, "configure", function configure(config) {
      var s = st(this, "enc");
      var c = video ? videoEncoderConfig(config) : audioEncoderConfig(config);
      if (s.state === "closed") throw err("InvalidStateError", "Failed to execute 'configure' on '" + name + "': Cannot call 'configure' on a closed codec.");
      s.state = "configured";
      s.config = c;
      var gen = generation(s, c, s.gen);
      gen.config = c;
      gen.layers = c.scalabilityMode ? +c.scalabilityMode.slice(3) || 1 : 1;
      s.gen = gen;
      s.gens.push(gen);
    });
    def(P, "encode", function encode(input) {
      var options = arguments[1];
      var s = st(this, "enc");
      var tag = ++s.tagSeq, gen = s.gen;
      if (video) {
        if (!(input instanceof VideoFrame)) throw new TypeError("Failed to execute 'encode' on '" + name + "': parameter 1 is not of type 'VideoFrame'.");
        var o = dict(options, "VideoEncoderEncodeOptions");
        var key = !!o.keyFrame;
        if (input.format === null) throw new TypeError("Failed to execute 'encode' on '" + name + "': The frame has been closed.");
        if (s.state !== "configured") throw err("InvalidStateError", "Failed to execute 'encode' on '" + name + "': Cannot call 'encode' on an " + s.state + " codec.");
        // (a configuration's frames are all turned as its first is)
        var rot = input.rotation, flip = input.flip;
        if (!gen.orient) gen.orient = { rotation: rot, flip: flip };
        else if (gen.orient.rotation !== rot || gen.orient.flip !== flip) throw err("DataError", "Failed to execute 'encode' on '" + name + "': The frame's orientation differs from the first frame's.");
        var snap = call("vesnap", input);
        s.tags.set(tag, { timestamp: input.timestamp, duration: input.duration, gen: gen });
        s.queue++;
        send(gen, function (id) { call("vencode", id, tag, snap, key); });
        return;
      }
      if (!(input instanceof AudioData)) throw new TypeError("Failed to execute 'encode' on '" + name + "': parameter 1 is not of type 'AudioData'.");
      var a = audioState(input);
      if (a.closed) throw new TypeError("Failed to execute 'encode' on '" + name + "': The AudioData has been closed.");
      if (s.state !== "configured") throw err("InvalidStateError", "Failed to execute 'encode' on '" + name + "': Cannot call 'encode' on an " + s.state + " codec.");
      var chans = planarOf(a).map(function (p) { return p.buffer; });
      var ts = a.timestamp, rate = a.rate;
      s.queue++;
      send(gen, function (id) { call.apply(undefined, ["aencode", id, ts, rate].concat(chans)); });
    });
    def(P, "flush", function flush() {
      var s;
      try { s = st(this, "enc"); } catch (x) { return Promise.reject(x); }
      if (s.state !== "configured") return Promise.reject(err("InvalidStateError", "Failed to execute 'flush' on '" + name + "': Cannot call 'flush' on an " + s.state + " codec."));
      var id = ++flushes;
      return new Promise(function (res, rej) {
        s.flushes.set(id, { resolve: res, reject: rej });
        send(s.gen, function (eid) { call(kind + "flush", eid, id); });
      });
    });
    def(P, "reset", function reset() {
      var s = st(this, "enc");
      if (s.state === "closed") throw err("InvalidStateError", "Failed to execute 'reset' on '" + name + "': Cannot call 'reset' on a closed codec.");
      resetWith(s, err("AbortError", "Aborted due to reset."));
    });
    def(P, "close", function close() {
      var s = st(this, "enc");
      if (s.state === "closed") throw err("InvalidStateError", "Failed to execute 'close' on '" + name + "': Cannot call 'close' on a closed codec.");
      closeWith(s, err("AbortError", "Aborted due to close."));
    });
    def(Encoder, "isConfigSupported", function isConfigSupported(config) {
      var c;
      try { c = video ? videoEncoderConfig(config) : audioEncoderConfig(config); }
      catch (x) { return Promise.reject(x); }
      var out = JSON.parse(JSON.stringify(c));
      if (!video && c.codec === "opus") {
        var op = c.opus || {};
        out.opus = { format: op.format || "opus", signal: op.signal || "auto", application: op.application || "audio",
          frameDuration: op.frameDuration || 20000, complexity: op.complexity || 9, packetlossperc: op.packetlossperc || 0,
          useinbandfec: !!op.useinbandfec, usedtx: !!op.usedtx };
        if (!c.opus) delete out.opus;
      }
      return Promise.resolve({ supported: encoderSupported(kind, c), config: out });
    });
    return Encoder;
  }
  // (what the engine can encode)
  function encoderSupported(kind, c) {
    if (kind === "ve") {
      if (call("vencCodec", c.codec) !== "ok") return false;
      if (c.width > 16383 || c.height > 16383) return false;
      if (c.hardwareAcceleration === "prefer-hardware") return false;
      if (c.alpha === "keep" || c.bitrateMode === "quantizer") return false;
      if (c.scalabilityMode !== undefined && !/^L1T[123]$/.test(c.scalabilityMode)) return false;
      return true;
    }
    if (c.codec !== "opus") return false;
    if (c.sampleRate < 3000 || c.sampleRate > 384000 || c.numberOfChannels > 2) return false;
    if (c.opus && c.opus.format === "ogg") return false;
    return true;
  }
  function videoEncoderConfig(config) {
    if (config === undefined || config === null || typeof config !== "object") throw new TypeError("Failed to execute: 1 argument required: the VideoEncoderConfig.");
    ["codec", "width", "height"].forEach(function (k) {
      if (config[k] === undefined) throw new TypeError("Failed to execute: required member " + k + " is undefined.");
    });
    var c = { codec: String(config.codec), width: ulong(config.width, "width"), height: ulong(config.height, "height") };
    if (c.codec.trim() === "") throw new TypeError("Failed to execute: Invalid codec; codec is required.");
    if (c.width === 0 || c.height === 0) throw new TypeError("Failed to execute: Invalid size.");
    if (config.displayWidth !== undefined) {
      c.displayWidth = ulong(config.displayWidth, "displayWidth");
      if (c.displayWidth === 0) throw new TypeError("Failed to execute: Invalid display width.");
    }
    if (config.displayHeight !== undefined) {
      c.displayHeight = ulong(config.displayHeight, "displayHeight");
      if (c.displayHeight === 0) throw new TypeError("Failed to execute: Invalid display height.");
    }
    if (config.bitrate !== undefined) {
      c.bitrate = ulonglong(config.bitrate, "bitrate");
      if (c.bitrate === 0) throw new TypeError("Failed to execute: Invalid bitrate.");
    }
    if (config.framerate !== undefined) {
      c.framerate = +config.framerate;
      if (!isFinite(c.framerate) || c.framerate <= 0) throw new TypeError("Failed to execute: Invalid framerate.");
    }
    if (config.hardwareAcceleration !== undefined) c.hardwareAcceleration = oneOf(config.hardwareAcceleration, ["no-preference", "prefer-hardware", "prefer-software"], "HardwareAcceleration");
    if (config.alpha !== undefined) c.alpha = oneOf(config.alpha, ["keep", "discard"], "AlphaOption");
    if (config.scalabilityMode !== undefined) c.scalabilityMode = String(config.scalabilityMode);
    if (config.bitrateMode !== undefined) c.bitrateMode = oneOf(config.bitrateMode, ["constant", "variable", "quantizer"], "VideoEncoderBitrateMode");
    if (config.latencyMode !== undefined) c.latencyMode = oneOf(config.latencyMode, ["quality", "realtime"], "LatencyMode");
    if (config.contentHint !== undefined) c.contentHint = String(config.contentHint);
    if (config.avc !== undefined) {
      var avc = dict(config.avc, "AvcEncoderConfig");
      c.avc = { format: avc.format === undefined ? "avc" : oneOf(avc.format, ["annexb", "avc"], "AvcBitstreamFormat") };
    }
    return c;
  }
  function audioEncoderConfig(config) {
    if (config === undefined || config === null || typeof config !== "object") throw new TypeError("Failed to execute: 1 argument required: the AudioEncoderConfig.");
    ["codec", "sampleRate", "numberOfChannels"].forEach(function (k) {
      if (config[k] === undefined) throw new TypeError("Failed to execute: required member " + k + " is undefined.");
    });
    var c = { codec: String(config.codec), sampleRate: ulong(config.sampleRate, "sampleRate"), numberOfChannels: ulong(config.numberOfChannels, "numberOfChannels") };
    if (c.codec.trim() === "") throw new TypeError("Failed to execute: Invalid codec; codec is required.");
    if (c.sampleRate === 0) throw new TypeError("Failed to execute: Invalid sample rate.");
    if (c.numberOfChannels === 0) throw new TypeError("Failed to execute: Invalid channel count.");
    if (config.bitrate !== undefined) {
      c.bitrate = ulonglong(config.bitrate, "bitrate");
      if (c.bitrate === 0 || c.bitrate > 4294967295) throw new TypeError("Failed to execute: Invalid bitrate.");
      if (c.codec === "opus" && (c.bitrate < 6000 || c.bitrate > 510000 * c.numberOfChannels)) throw new TypeError("Failed to execute: The bitrate is out of Opus's range.");
    }
    if (config.bitrateMode !== undefined) c.bitrateMode = oneOf(config.bitrateMode, ["constant", "variable"], "BitrateMode");
    if (config.opus !== undefined) {
      var o = dict(config.opus, "OpusEncoderConfig"), op = {};
      if (o.format !== undefined) op.format = oneOf(o.format, ["opus", "ogg"], "OpusBitstreamFormat");
      if (o.signal !== undefined) op.signal = oneOf(o.signal, ["auto", "music", "voice"], "OpusSignal");
      if (o.application !== undefined) op.application = oneOf(o.application, ["voip", "audio", "lowdelay"], "OpusApplication");
      if (o.frameDuration !== undefined) {
        op.frameDuration = ulonglong(o.frameDuration, "frameDuration");
        if (op.frameDuration < 2500 || op.frameDuration > 120000 || op.frameDuration % 2500) throw new TypeError("Failed to execute: Invalid Opus frame duration.");
      }
      if (o.complexity !== undefined) {
        op.complexity = ulong(o.complexity, "complexity");
        if (op.complexity > 10) throw new TypeError("Failed to execute: Invalid Opus complexity.");
      }
      if (o.packetlossperc !== undefined) {
        op.packetlossperc = ulong(o.packetlossperc, "packetlossperc");
        if (op.packetlossperc > 100) throw new TypeError("Failed to execute: Invalid Opus packet loss.");
      }
      if (o.useinbandfec !== undefined) op.useinbandfec = !!o.useinbandfec;
      if (o.usedtx !== undefined) op.usedtx = !!o.usedtx;
      c.opus = op;
    }
    if (config.aac !== undefined) {
      var aac = dict(config.aac, "AacEncoderConfig");
      c.aac = { format: aac.format === undefined ? "aac" : oneOf(aac.format, ["aac", "adts"], "AacBitstreamFormat") };
    }
    return c;
  }
  var VideoEncoder = encoderClass("VideoEncoder", "ve");
  var AudioEncoder = encoderClass("AudioEncoder", "ae");

  var VideoDecoder = decoderClass("VideoDecoder", "v");
  var AudioDecoder = decoderClass("AudioDecoder", "a");

  // ----------------------------------------------------- ImageDecoder --
  // The engine's side reads the file as it comes ("imeta" tells its
  // tracks) and decodes a frame at a time ("iframe"): decodes are done in
  // the order they're asked for, each once its frame's come.
  var RS = g.ReadableStream, imageDecoders = new Map(), imageReq = 0;
  var streamLocked = RS && Object.getOwnPropertyDescriptor(RS.prototype, "locked").get;
  var getReader = RS && RS.prototype.getReader;
  var readerRead = RS && g.ReadableStreamDefaultReader.prototype.read;
  var readerCancel = RS && g.ReadableStreamDefaultReader.prototype.cancel;
  var then = Promise.prototype.then;
  // (their messages say what's wrong, not what failed)
  function bare(name, msg) { return host.bareException(msg, name); }
  function bareRange(msg) {
    var x = new RangeError(msg);
    var was = x.message;
    x.message = msg;
    if (typeof x.stack === "string") x.stack = x.stack.replace(was, function () { return msg; });
    return x;
  }
  function illegal(name) { return function () { throw new TypeError("Failed to construct '" + name + "': Illegal constructor"); }; }
  // (a promise whose rejection's no error of the page's)
  function deferred() {
    var d = {};
    d.promise = new Promise(function (a, b) { d.resolve = a; d.reject = b; });
    then.call(d.promise, undefined, function () {});
    return d;
  }
  var ImageTrack = illegal("ImageTrack"), ImageTrackList = illegal("ImageTrackList");

  function ImageDecoder(init) {
    needNew(new.target, "ImageDecoder");
    var fail = "Failed to construct 'ImageDecoder': ";
    if (arguments.length < 1) throw new TypeError(fail + "1 argument required, but only 0 present.");
    if (init !== null && init !== undefined && typeof init !== "object" && typeof init !== "function") throw new TypeError(fail + "The provided value is not of type 'ImageDecoderInit'.");
    var o = init || {};
    function member(k) { return fail + "Failed to read the '" + k + "' property from 'ImageDecoderInit': "; }
    var csc = o.colorSpaceConversion;
    if (csc !== undefined && (csc = String(csc)) !== "none" && csc !== "default") throw new TypeError(member("colorSpaceConversion") + "The provided value '" + csc + "' is not a valid enum value of type ColorSpaceConversion.");
    var data = o.data;
    if (data === undefined) throw new TypeError(member("data") + "Required member is undefined.");
    var stream = RS && data instanceof RS;
    var buffer = data instanceof AB || g.SharedArrayBuffer && data instanceof g.SharedArrayBuffer || AB.isView(data);
    if (!stream && !buffer) throw new TypeError(member("data") + "The provided value is not of type '(ReadableStream or [AllowShared] ArrayBuffer or [AllowShared] ArrayBufferView)'.");
    var dw = o.desiredWidth === undefined ? undefined : ulong(o.desiredWidth, "desiredWidth");
    var dh = o.desiredHeight === undefined ? undefined : ulong(o.desiredHeight, "desiredHeight");
    var prefer = o.preferAnimation === undefined ? "" : o.preferAnimation ? "yes" : "no";
    var list = transferList(o);
    if (o.type === undefined) throw new TypeError(member("type") + "Required member is undefined.");
    var type = String(o.type).toLowerCase();
    var b = buffer ? isDetached(AB.isView(data) ? data.buffer : data) ? new U8(0) : bytes(data, "data") : null;
    if (stream && streamLocked.call(data)) throw new TypeError(fail + "ImageDecoder can only accept readable streams that are not yet locked to a reader");
    if (b && b.length === 0) throw new TypeError(fail + "No image data provided");

    var tracks = Object.create(ImageTrackList.prototype);
    var s = this[$] = { imgdec: true, self: this, type: type, complete: false, closed: false, failed: null, id: 0, reader: null,
      done: false, known: false, more: false, busy: null, pending: [], ready: deferred(), completed: deferred(), tracks: tracks };
    tracks[$] = { imgtracks: true, dec: s, list: [], selected: -1 };
    if (!call("isupports", type)) {
      list.forEach(detach);
      s.failed = bare("NotSupportedError", "The provided image type (" + type + ") is not supported");
      s.ready.reject(s.failed);
      return;
    }
    s.id = call("iopen", type, !stream, csc === "none", dw && dh ? dw : 0, dw && dh ? dh : 0, prefer);
    imageDecoders.set(s.id, s);
    if (b) {
      s.complete = true;
      s.completed.resolve(undefined);
      call("idata", s.id, b.slice().buffer, true);
      list.forEach(detach);
      return;
    }
    list.forEach(detach);
    s.reader = getReader.call(data);
    pull(s);
  }
  iface("ImageDecoder", ImageDecoder);
  iface("ImageTrackList", ImageTrackList);
  iface("ImageTrack", ImageTrack);
  var ID = ImageDecoder.prototype, TL = ImageTrackList.prototype, IT = ImageTrack.prototype;

  function pull(s) {
    then.call(readerRead.call(s.reader), function (r) {
      if (s.closed) return;
      if (r.done) {
        call("idata", s.id, new AB(0), true);
        return;
      }
      var v = r.value, b;
      if (v instanceof AB || AB.isView(v)) b = bytes(v, "data").slice().buffer;
      else {
        var reader = s.reader;
        broken(s);
        then.call(readerCancel.call(reader), undefined, function () {});
        return;
      }
      if (b.byteLength) call("idata", s.id, b, false);
      pull(s);
    }, function () { if (!s.closed) broken(s); });
  }

  // shut has s let go of all it has.
  function shut(s) {
    s.closed = true;
    s.type = "";
    s.busy = null;
    var t = s.tracks[$];
    for (var i = 0; i < t.list.length; i++) delete s.tracks[i];
    t.list.forEach(function (x) { x[$].list = null; });
    t.list = [];
    t.selected = -1;
    if (s.id) { imageDecoders.delete(s.id); call("iclose", s.id); s.id = 0; }
  }
  // broken ends s: its file can't be read, or a frame of it decoded.
  function broken(s) {
    var p = s.pending;
    s.pending = [];
    s.complete = true;
    s.completed.resolve(undefined);
    if (!s.known) s.ready.reject(bare("InvalidStateError", "Failed to retrieve track metadata."));
    shut(s);
    p.forEach(function (r) { r.reject(bare("EncodingError", "Failed to decode frame at index " + r.index)); });
  }
  function abortAll(s, why) {
    var p = s.pending;
    s.pending = [];
    s.busy = null;
    p.forEach(function (r) { r.reject(bare("AbortError", why)); });
  }

  // next has the first decode that's waiting done.
  function next(s) {
    if (s.closed || !s.known || s.busy) return;
    while (s.pending.length) {
      var r = s.pending[0], t = s.tracks[$];
      if (t.selected < 0) {
        s.pending.shift();
        r.reject(bare("InvalidStateError", "No selected track."));
        continue;
      }
      var tr = t.list[t.selected][$];
      if (r.index >= tr.count) {
        if (!s.done) return; // (it may come)
        s.pending.shift();
        r.reject(bareRange("The frame index provided (" + r.index + ") is outside the range [0, " + tr.count + ")."));
        continue;
      }
      s.busy = r;
      s.more = false;
      call("iframe", s.id, r.id, t.selected, r.index, !r.whole);
      return;
    }
  }

  function imageMeta(s, m) {
    var done = m[1];
    s.more = true;
    if (m[0] === "bad") { broken(s); return; }
    if (done) { s.done = s.complete = true; s.completed.resolve(undefined); }
    if (m[0] !== "ok") return;
    var t = s.tracks[$];
    for (var i = 0, k = 3; k < m.length; i++, k += 3) {
      var x = t.list[i];
      if (!x) {
        x = Object.create(IT);
        x[$] = { imgtrack: true, list: t, index: i, seen: i === m[2] };
        t.list.push(x);
        Object.defineProperty(s.tracks, i, { value: x, writable: false, enumerable: true, configurable: true });
      }
      var y = x[$];
      y.animated = m[k]; y.count = m[k + 1]; y.repeat = m[k + 2];
    }
    if (!s.known) {
      s.known = true;
      t.selected = m[2];
      s.ready.resolve(undefined);
    }
    next(s);
  }

  function imageFrame(s, m) {
    var r = s && s.busy;
    if (!r || r.id !== m[0]) { // (it's no longer wanted)
      if (m[1] === "ok") call("fdrop", m[2]);
      if (s) next(s);
      return;
    }
    s.busy = null;
    switch (m[1]) {
      case "more":
        if (s.more) next(s); // (some came meanwhile)
        return;
      case "bad":
        broken(s);
        return;
      case "end":
        s.pending.shift();
        r.reject(bareRange("Unexpected end of image. Request for frame index " + r.index + " can't be satisfied."));
        break;
      case "ok": {
        s.pending.shift();
        var t = s.tracks[$];
        if (t.selected >= 0) t.list[t.selected][$].seen = true;
        var w = m[4], h = m[5], rot = m[13];
        var f = bind(Object.create(VF), m[2], { format: m[3], cw: w, ch: h, vr: { x: 0, y: 0, width: w, height: h },
          dw: rot % 180 ? h : w, dh: rot % 180 ? w : h, rotation: rot, flip: m[14], timestamp: m[7], duration: m[8] === undefined ? null : m[8],
          cs: { primaries: m[9] || null, transfer: m[10] || null, matrix: m[11] || null, fullRange: m[9] || m[10] || m[11] ? m[12] : null }, metadata: {} });
        r.resolve({ complete: m[6], image: f });
      }
    }
    next(s);
  }

  ro(ID, "type", function () { return st(this, "imgdec").type; });
  ro(ID, "complete", function () { return st(this, "imgdec").complete; });
  ro(ID, "completed", function () { return st(this, "imgdec").completed.promise; });
  ro(ID, "tracks", function () { return st(this, "imgdec").tracks; });
  def(ID, "close", function close() {
    var s = st(this, "imgdec");
    if (s.closed) return;
    var reader = s.reader;
    var streaming = reader && !s.done;
    abortAll(s, "Aborted by failure.");
    s.ready.reject(bare("AbortError", "Aborted by failure."));
    s.completed.reject(bare("AbortError", "Aborted by failure."));
    s.complete = true;
    shut(s);
    if (streaming) then.call(readerCancel.call(reader), undefined, function () {});
  });
  def(ID, "decode", function decode(options) {
    var s;
    try {
      s = st(this, "imgdec");
      var fail = "Failed to execute 'decode' on 'ImageDecoder': ";
      if (options !== undefined && options !== null && typeof options !== "object" && typeof options !== "function") throw new TypeError(fail + "The provided value is not of type 'ImageDecodeOptions'.");
      var o = options || {};
      var whole = o.completeFramesOnly === undefined ? true : !!o.completeFramesOnly;
      var index = o.frameIndex === undefined ? 0 : +o.frameIndex;
      if (!isFinite(index)) throw new TypeError(fail + "Failed to read the 'frameIndex' property from 'ImageDecodeOptions': Value is " + (index !== index ? "not a finite number." : "infinite."));
      index = Math.trunc(index) + 0;
      if (index < 0 || index > 4294967295) throw new TypeError(fail + "Failed to read the 'frameIndex' property from 'ImageDecodeOptions': Value is outside the 'unsigned long' value range.");
      if (s.closed) throw bare("InvalidStateError", "The decoder has been closed.");
      if (s.failed) throw s.failed;
      if (s.known && s.tracks[$].selected < 0) throw bare("InvalidStateError", "No selected track.");
    } catch (x) {
      return Promise.reject(x);
    }
    return new Promise(function (resolve, reject) {
      s.pending.push({ id: ++imageReq, index: index, whole: whole, resolve: resolve, reject: reject });
      next(s);
    });
  });
  def(ID, "reset", function reset() {
    var s = st(this, "imgdec");
    if (!s.closed) abortAll(s, "Aborted by reset.");
  });
  def(ImageDecoder, "isTypeSupported", function isTypeSupported(type) {
    if (arguments.length < 1) return Promise.reject(new TypeError("Failed to execute 'isTypeSupported' on 'ImageDecoder': 1 argument required, but only 0 present."));
    try { return Promise.resolve(call("isupports", String(type).toLowerCase())); } catch (x) { return Promise.reject(x); }
  });

  ro(TL, "length", function () { return st(this, "imgtracks").list.length; });
  ro(TL, "selectedIndex", function () { return st(this, "imgtracks").selected; });
  ro(TL, "selectedTrack", function () { var t = st(this, "imgtracks"); return t.selected < 0 ? null : t.list[t.selected]; });
  ro(TL, "ready", function () { return st(this, "imgtracks").dec.ready.promise; });
  Object.defineProperty(TL, Symbol.iterator, { value: Array.prototype[Symbol.iterator], writable: true, configurable: true, enumerable: false });

  // (a track not shown yet has only been counted if it's a still)
  ro(IT, "frameCount", function () { var t = st(this, "imgtrack"); return t.seen || !t.animated ? t.count : 0; });
  ro(IT, "animated", function () { return st(this, "imgtrack").animated; });
  ro(IT, "repetitionCount", function () { var t = st(this, "imgtrack"); return t.seen || !t.animated ? t.repeat : 0; });
  acc(IT, "selected", function () { var t = st(this, "imgtrack"); return !!t.list && t.list.selected === t.index; }, function (v) {
    var t = st(this, "imgtrack");
    v = !!v;
    if (!t.list || v === (t.list.selected === t.index)) return;
    t.list.selected = v ? t.index : -1;
    abortAll(t.list.dec, "Aborted by track change");
  });

  [ID, TL, IT].forEach(function (p) { // (after its members, as Chrome's)
    var c = p.constructor;
    delete p.constructor;
    Object.defineProperty(p, "constructor", { value: c, writable: true, configurable: true, enumerable: false });
  });

  // What the engine's decoders give.
  host.codecHook(function (what, id, data) {
    if (what === "imeta" || what === "iframe") {
      var im = imageDecoders.get(id);
      if (what === "iframe") imageFrame(im, data);
      else if (im) imageMeta(im, data);
      return;
    }
    var s = decoders.get(id);
    if (!s) {
      // (a frame for a decoder that's gone: let go of it)
      if (what === "vframe") {
        var tmp = {};
        bind(tmp, data[0], { format: "I420", cw: data[2], ch: data[3], vr: { x: 0, y: 0, width: data[2], height: data[3] }, dw: 1, dh: 1, rotation: 0, flip: false, timestamp: 0, duration: null, cs: rec709 });
        call("fclose", tmp);
      }
      return;
    }
    switch (what) {
      case "vframe": {
        var t = s.tags.get(data[1]) || { timestamp: 0, duration: null, config: s.config };
        s.tags.delete(data[1]);
        var w = data[2], h = data[3], c = t.config || {};
        var dw = w, dh = h;
        if (c.displayAspectWidth) {
          dw = Math.round(h * c.displayAspectWidth / c.displayAspectHeight);
        }
        var rotation = c.rotation || 0;
        if (rotation % 180) { var x = dw; dw = dh; dh = x; }
        var given = c.colorSpace && (c.colorSpace.primaries || c.colorSpace.transfer || c.colorSpace.matrix || c.colorSpace.fullRange != null);
        var cs = given ? c.colorSpace : { primaries: data[4] === "bt709" ? "bt709" : "smpte170m", transfer: data[4] === "bt709" ? "bt709" : "smpte170m", matrix: data[4], fullRange: !!data[5] };
        var f = bind(Object.create(VF), data[0], { format: "I420", cw: w, ch: h, vr: { x: 0, y: 0, width: w, height: h }, dw: dw, dh: dh,
          rotation: rotation, flip: !!c.flip, timestamp: t.timestamp, duration: t.duration, cs: cs, metadata: {} });
        s.output.call(undefined, f);
        return;
      }
      case "adata": {
        var at = s.tags.get(data[0]) || { timestamp: 0 };
        s.tags.delete(data[0]);
        var chans = data.slice(2).map(function (b) { return new F32(b); });
        s.output.call(undefined, audioDataOf(data[1], at.timestamp, chans));
        return;
      }
      case "vtaken":
      case "ataken":
        if (s.queue > 0) { s.queue--; dispatch.call(s.self, new Event("dequeue")); }
        return;
      case "vflushed":
      case "aflushed":
        flushed(s, data);
        return;
      case "verror":
      case "aerror":
        closeWith(s, err("EncodingError", "Decoding error: " + data));
        return;
      case "vechunk": {
        var vt = s.tags.get(data[0]) || { timestamp: 0, duration: null, gen: null };
        s.tags.delete(data[0]);
        var vk = chunkOf(EncodedVideoChunk, data[1] ? "key" : "delta", vt.timestamp, vt.duration, data[3]);
        var vm = {};
        var g = vt.gen;
        if (g && !g.announced) {
          g.announced = true;
          var vc = g.config;
          vm.decoderConfig = { codec: vc.codec, codedWidth: vc.width, codedHeight: vc.height,
            displayAspectWidth: vc.displayWidth || vc.width, displayAspectHeight: vc.displayHeight || vc.height,
            colorSpace: { primaries: data[4] === "bt709" ? "bt709" : "smpte170m", transfer: data[4] === "bt709" ? "bt709" : "smpte170m", matrix: data[4], fullRange: !!data[5] },
            rotation: g.orient ? g.orient.rotation : 0, flip: g.orient ? g.orient.flip : false };
        }
        if (g && g.layers > 1) vm.svc = { temporalLayerId: data[2] };
        s.output.call(undefined, vk, vm);
        return;
      }
      case "aechunk": {
        var ak = chunkOf(EncodedAudioChunk, "key", data[0], data[1], data[2]);
        var am = {};
        var ag = s.gens.find(function (x) { return x.id === id; });
        if (ag && !ag.announced) {
          ag.announced = true;
          am.decoderConfig = { codec: ag.config.codec, sampleRate: ag.config.sampleRate, numberOfChannels: ag.config.numberOfChannels, description: ag.description.slice(0) };
        }
        s.output.call(undefined, ak, am);
        return;
      }
      case "vetaken":
      case "aetaken":
        if (s.queue > 0) { s.queue--; dispatch.call(s.self, new Event("dequeue")); }
        return;
      case "veflushed":
      case "aeflushed":
        flushed(s, data);
        return;
      case "veerror":
      case "aeerror":
        closeWith(s, err("EncodingError", "Encoding error: " + data));
        return;
    }
  });
})(globalThis);
