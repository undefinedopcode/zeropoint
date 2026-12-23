// The origin private file system: navigator.storage.getDirectory() and
// its handles, writable streams, and (in dedicated workers) access
// handles. A handle is a path here; host.opfs does the work (opfs.go).
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var SM = g.StorageManager;
  if (!host || !host.opfs || !SM || !g.WritableStream || !g.isSecureContext) return;
  var Promise = g.Promise, DOMException = g.DOMException, File = g.File, Blob = g.Blob, U8 = g.Uint8Array;
  var isView = ArrayBuffer.isView, TOKEN = {};
  // WeakMaps: a handle's {kind, path}, a stream's state, an access
  // handle's.
  var handles = new WeakMap(), syncs = new WeakMap();

  // op does one of the host's operations, throwing what it says failed.
  function op() {
    var r = host.opfs.apply(host, arguments);
    if (r && r.failed) throw r.failed === "TypeError" ? new TypeError(r.message) : r.failed === "QuotaExceededError" && g.QuotaExceededError ? new g.QuotaExceededError(r.message) : new DOMException(r.message, r.failed);
    return r;
  }
  // later settles with v in a task of its own: what's asked of the file
  // system is done in order at once, but never answered at once. held are
  // the locks a move or removal has till then.
  var held = [];
  function hold(path) { held.push(op("hold", path)); }
  function later(v) {
    var locks = held;
    held = [];
    return new Promise(function (resolve) {
      host.task(function () { locks.forEach(function (id) { op("close", id); }); resolve(v); });
    });
  }
  function iface(name, parent) {
    var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
    C.prototype = Object.create(parent ? parent.prototype : Object.prototype, {
      constructor: { value: C, writable: true, configurable: true },
      [Symbol.toStringTag]: { value: name, configurable: true },
    });
    Object.defineProperty(C, "prototype", { writable: false });
    if (parent) Object.setPrototypeOf(C, parent);
    Object.defineProperty(g, name, { value: C, writable: true, configurable: true });
    return C;
  }
  function method(C, name, n, f) {
    Object.defineProperty(f, "name", { value: name, configurable: true });
    Object.defineProperty(f, "length", { value: n, configurable: true });
    Object.defineProperty(C.prototype, name, { value: f, writable: true, enumerable: true, configurable: true });
  }
  function getter(C, name, f) {
    Object.defineProperty(f, "name", { value: "get " + name, configurable: true });
    Object.defineProperty(C.prototype, name, { get: f, enumerable: true, configurable: true });
  }
  // async is a method that's given a handle's state and gives a promise.
  function async(C, name, n, f) {
    method(C, name, n, function () {
      try {
        var h = handles.get(this);
        if (!h || !(this instanceof C)) throw new TypeError("Illegal invocation");
        if (arguments.length < n) throw new TypeError("Failed to execute '" + name + "' on '" + C.name + "': " + n + " argument" + (n > 1 ? "s" : "") + " required, but only " + arguments.length + " present.");
        return later(f.apply(h, arguments));
      } catch (e) { return Promise.reject(e); }
    });
  }
  function same(a, b) { return a.length === b.length && a.every(function (x, i) { return x === b[i]; }); }
  function text(v) { return ("" + v).toWellFormed(); }
  function checked(v, what) {
    v = text(v);
    if (v === "" || v === "." || v === ".." || /[\/\\\0]/.test(v)) throw new TypeError(what + "Name is not allowed.");
    return v;
  }
  function mode(o, what) {
    var m = o && o.mode;
    if (m === undefined) return "read";
    if ((m = String(m)) !== "read" && m !== "readwrite") throw new TypeError(what + "Failed to read the 'mode' property from 'FileSystemHandlePermissionDescriptor': The provided value '" + m + "' is not a valid enum value of type FileSystemPermissionMode.");
    return m;
  }

  // ---------------------------------------------------------- handles --
  var Handle = iface("FileSystemHandle"), FH = iface("FileSystemFileHandle", Handle), DH = iface("FileSystemDirectoryHandle", Handle);
  function make(kind, path) {
    var o = Object.create((kind === "file" ? FH : DH).prototype);
    handles.set(o, { kind: kind, path: path });
    return o;
  }
  function state(o) { var h = handles.get(o); if (!h) throw new TypeError("Illegal invocation"); return h; }
  getter(Handle, "kind", function () { return state(this).kind; });
  getter(Handle, "name", function () { var p = state(this).path; return p.length ? p[p.length - 1] : ""; });
  async(Handle, "isSameEntry", 1, function (o) {
    var h = o !== null && typeof o === "object" && handles.get(o);
    if (!h) throw new TypeError("Failed to execute 'isSameEntry' on 'FileSystemHandle': parameter 1 is not of type 'FileSystemHandle'.");
    return h.kind === this.kind && same(h.path, this.path);
  });
  async(Handle, "queryPermission", 0, function (o) { mode(o, "Failed to execute 'queryPermission' on 'FileSystemHandle': "); return "granted"; });
  function remove(path, o) {
    op("remove", path, !!(o && o.recursive));
    hold(path);
  }
  async(Handle, "remove", 0, function (o) { remove(this.path, o); });
  async(Handle, "requestPermission", 0, function (o) { mode(o, "Failed to execute 'requestPermission' on 'FileSystemHandle': "); return "granted"; });

  async(FH, "createWritable", 0, function (o) {
    var m = o && o.mode;
    if (m === undefined) m = "siloed";
    else if ((m = String(m)) !== "exclusive" && m !== "siloed") throw new TypeError("Failed to execute 'createWritable' on 'FileSystemFileHandle': Failed to read the 'mode' property from 'FileSystemCreateWritableOptions': The provided value '" + m + "' is not a valid enum value of type FileSystemWritableFileStreamMode.");
    return new Writable(TOKEN, op("stream", this.path, !!(o && o.keepExistingData), m), m);
  });
  async(FH, "getFile", 0, function () {
    var r = op("read", this.path);
    return new File([r.data], this.path[this.path.length - 1], { type: r.type, lastModified: r.modified });
  });
  async(FH, "move", 1, function (a, b) {
    var what = "Failed to execute 'move' on 'FileSystemFileHandle': ", to, d = a !== null && typeof a === "object" && handles.get(a);
    if (d) {
      if (d.kind !== "directory") throw new TypeError(what + "parameter 1 is not of type 'FileSystemDirectoryHandle'.");
      to = d.path.concat(arguments.length > 1 ? checked(b, what) : this.path[this.path.length - 1]);
    } else to = this.path.slice(0, -1).concat(checked(a, what));
    op("move", this.path, to);
    if (!same(this.path, to)) hold(this.path);
    hold(to);
    this.path = to;
  });

  ["getDirectoryHandle", "getFileHandle"].forEach(function (name) {
    var kind = name === "getFileHandle" ? "file" : "directory";
    async(DH, name, 1, function (n, o) {
      var p = this.path.concat(checked(n, "Failed to execute '" + name + "' on 'FileSystemDirectoryHandle': "));
      op("get", p, kind === "directory", !!(o && o.create));
      return make(kind, p);
    });
  });
  async(DH, "removeEntry", 1, function (n, o) {
    remove(this.path.concat(checked(n, "Failed to execute 'removeEntry' on 'FileSystemDirectoryHandle': ")), o);
  });
  async(DH, "resolve", 1, function (o) {
    var h = o !== null && typeof o === "object" && handles.get(o), n = this.path.length;
    if (!h) throw new TypeError("Failed to execute 'resolve' on 'FileSystemDirectoryHandle': parameter 1 is not of type 'FileSystemHandle'.");
    if (h.path.length < n || !same(h.path.slice(0, n), this.path) || h.path.length === n && h.kind !== "directory") return null;
    return h.path.slice(n);
  });
  // Iterating gives what's there as it's reached: what's added or
  // removed meanwhile is seen, each once.
  var AsyncIter = Object.getPrototypeOf(Object.getPrototypeOf(async function* () {}).prototype);
  var iters = new WeakMap();
  var IP = Object.create(AsyncIter, { [Symbol.toStringTag]: { value: "FileSystemDirectoryHandle AsyncIterator", configurable: true } });
  Object.defineProperty(IP, "next", { enumerable: true, writable: true, configurable: true, value: function next() {
    var it = iters.get(this);
    if (!it) return Promise.reject(new TypeError("Illegal invocation"));
    function step() {
      if (it.done) return { value: undefined, done: true };
      var l;
      try { l = op("list", it.h.path).sort(function (a, b) { return a[0] < b[0] ? -1 : 1; }); } catch (e) { it.done = true; throw e; }
      var e = l.find(function (x) { return it.last === undefined || x[0] > it.last; });
      if (!e) { it.done = true; return { value: undefined, done: true }; }
      it.last = e[0];
      var k = e[0], o = it.what === "keys" ? null : make(e[1] ? "directory" : "file", it.h.path.concat(k));
      return { value: it.what === "keys" ? k : it.what === "values" ? o : [k, o], done: false };
    }
    return it.turn = it.turn.then(step, step);
  } });
  Object.defineProperty(IP, "return", { enumerable: true, writable: true, configurable: true, value: { return: function (v) {
    var it = iters.get(this);
    if (it) it.done = true;
    return Promise.resolve({ value: v, done: true });
  } }.return });
  ["entries", "keys", "values"].forEach(function (what) {
    method(DH, what, 0, function () {
      var h = handles.get(this);
      if (!h || h.kind !== "directory") throw new TypeError("Illegal invocation");
      var o = Object.create(IP);
      iters.set(o, { h: h, what: what, turn: Promise.resolve() });
      return o;
    });
  });
  Object.defineProperty(DH.prototype, Symbol.asyncIterator, { value: DH.prototype.entries, writable: true, configurable: true });

  // ------------------------------------------------- writable streams --
  function bytes(v) {
    if (isView(v)) return new U8(v.buffer, v.byteOffset, v.byteLength).slice().buffer;
    return v.slice(0);
  }
  var isBuffer = function (v) { return v instanceof ArrayBuffer || Object.prototype.toString.call(v) === "[object ArrayBuffer]"; };
  var encoder = new g.TextEncoder(), blobBuffer = Blob.prototype.arrayBuffer;
  function invalid(k, m) { return new DOMException("Failed to execute 'write' on 'UnderlyingSinkBase': Invalid params passed. " + k + " requires a " + m + " argument", "SyntaxError"); }
  function sink(id) {
    var at = 0;
    function put(b, pos) {
      op("write", id, b, pos);
      at = pos + b.byteLength;
    }
    async function take(chunk) {
      var pos = at, data = chunk;
      if (chunk === null || chunk === undefined) throw new TypeError("Failed to execute 'write' on 'UnderlyingSinkBase': The provided value is not of type '(ArrayBuffer or ArrayBufferView or Blob or USVString or WriteParams)'.");
      if (typeof chunk === "object" && !isView(chunk) && !isBuffer(chunk) && !(chunk instanceof Blob)) {
        var d = chunk.data, p = chunk.position, s = chunk.size, t = chunk.type;
        if (t === undefined) throw new TypeError("Failed to execute 'write' on 'UnderlyingSinkBase': Failed to read the 'type' property from 'WriteParams': Required member is undefined.");
        t = String(t);
        if (t === "truncate") {
          if (s === undefined || s === null) throw invalid(t, "size");
          op("truncate", id, +s);
          at = Math.min(at, +s);
          return;
        }
        if (t === "seek") {
          if (p === undefined || p === null) throw invalid(t, "position");
          at = +p;
          return;
        }
        if (t !== "write") throw new TypeError("Failed to execute 'write' on 'UnderlyingSinkBase': Failed to read the 'type' property from 'WriteParams': The provided value '" + t + "' is not a valid enum value of type WriteCommandType.");
        if (d === undefined) throw invalid(t, "data");
        if (d === null) throw new TypeError("Failed to execute 'write' on 'UnderlyingSinkBase': Invalid params passed. write requires a non-null data");
        data = d;
        if (p !== undefined && p !== null) pos = +p;
      }
      if (isView(data) || isBuffer(data)) put(bytes(data), pos);
      else if (data instanceof Blob) put(await blobBuffer.call(data), pos);
      else put(encoder.encode(text(data)).buffer, pos);
    }
    return {
      write: function (chunk) { return take(chunk).catch(function (e) { op("close", id); throw e; }); },
      close: function () { op("commit", id); },
      abort: function () { op("close", id); },
    };
  }
  var modes = new WeakMap();
  var Writable = class FileSystemWritableFileStream extends g.WritableStream {
    constructor(token, id, m) {
      if (token !== TOKEN) throw new TypeError("Illegal constructor");
      super(sink(id));
      modes.set(this, m);
    }
  };
  Object.defineProperty(Writable, "length", { value: 0, configurable: true });
  function once(stream, chunk) {
    try {
      var w = stream.getWriter(), p = w.write(chunk);
      w.releaseLock();
      return p;
    } catch (e) { return Promise.reject(e); }
  }
  method(Writable, "seek", 1, function (p) { return once(this, { type: "seek", position: p }); });
  method(Writable, "truncate", 1, function (s) { return once(this, { type: "truncate", size: s }); });
  method(Writable, "write", 1, function (d) { return once(this, d); });
  getter(Writable, "mode", function () { if (!modes.has(this)) throw new TypeError("Illegal invocation"); return modes.get(this); });
  Object.defineProperty(Writable.prototype, Symbol.toStringTag, { value: "FileSystemWritableFileStream", configurable: true });
  Object.defineProperty(g, "FileSystemWritableFileStream", { value: Writable, writable: true, configurable: true });

  // --------------------------------------------------- access handles --
  if (host.opfsSync) {
    var AH = iface("FileSystemSyncAccessHandle");
    var open = function (o, name) {
      var s = syncs.get(o);
      if (!s) throw new TypeError("Illegal invocation");
      if (s.closed) throw new DOMException("Failed to execute '" + name + "' on 'FileSystemSyncAccessHandle': The access handle was already closed", "InvalidStateError");
      return s;
    };
    var where = function (o, s, name) {
      var at = o && o.at;
      if (at === undefined) return s.at;
      if ((at = +at) < 0) throw new TypeError("Failed to execute '" + name + "' on 'FileSystemSyncAccessHandle': Cannot " + name + " at a negative offset");
      return Math.floor(at) || 0;
    };
    var view = function (b, name) {
      if (isView(b)) return new U8(b.buffer, b.byteOffset, b.byteLength);
      if (isBuffer(b) || g.SharedArrayBuffer && b instanceof g.SharedArrayBuffer) return new U8(b);
      throw new TypeError("Failed to execute '" + name + "' on 'FileSystemSyncAccessHandle': The provided value is not of type '([AllowShared] ArrayBuffer or [AllowShared] ArrayBufferView)'.");
    };
    var writes = function (s, name) {
      if (s.mode === "read-only") throw new DOMException("Failed to execute '" + name + "' on 'FileSystemSyncAccessHandle': Cannot write to access handle in read-only mode", "NoModificationAllowedError");
    };
    method(AH, "close", 0, function () { var s = syncs.get(this); if (!s) throw new TypeError("Illegal invocation"); if (!s.closed) { s.closed = true; op("close", s.id); } });
    method(AH, "flush", 0, function () { var s = open(this, "flush"); writes(s, "flush"); op("flush", s.id); });
    method(AH, "getSize", 0, function () { return op("size", open(this, "getSize").id); });
    getter(AH, "mode", function () { var s = syncs.get(this); if (!s) throw new TypeError("Illegal invocation"); return s.mode; });
    method(AH, "read", 1, function (b, o) {
      var s = open(this, "read"), v = view(b, "read"), at = where(o, s, "read"), got = new U8(op("readAt", s.id, v.length, at));
      v.set(got);
      s.at = at + got.length;
      return got.length;
    });
    method(AH, "truncate", 1, function (n) {
      var s = open(this, "truncate");
      writes(s, "truncate");
      if (!((n = +n) >= 0)) throw new TypeError("Failed to execute 'truncate' on 'FileSystemSyncAccessHandle': Cannot truncate file to a negative length");
      op("truncate", s.id, n);
      s.at = Math.min(s.at, n);
    });
    method(AH, "write", 1, function (b, o) {
      var s = open(this, "write");
      writes(s, "write");
      var v = view(b, "write"), at = where(o, s, "write");
      op("write", s.id, v.slice().buffer, at);
      s.at = at + v.length;
      return v.length;
    });
    async(FH, "createSyncAccessHandle", 0, function (o) {
      var m = o && o.mode;
      if (m === undefined) m = "readwrite";
      else if (["read-only", "readwrite", "readwrite-unsafe"].indexOf(m = String(m)) < 0) throw new TypeError("Failed to execute 'createSyncAccessHandle' on 'FileSystemFileHandle': Failed to read the 'mode' property from 'FileSystemCreateSyncAccessHandleOptions': The provided value '" + m + "' is not a valid enum value of type FileSystemSyncAccessHandleMode.");
      var h = Object.create(AH.prototype);
      syncs.set(h, { id: op("sync", this.path, m), mode: m, at: 0, closed: false });
      return h;
    });
  }

  Object.defineProperty(SM.prototype, "getDirectory", { writable: true, enumerable: true, configurable: true, value: { getDirectory: function () {
    if (!(this instanceof SM)) return Promise.reject(new TypeError("Illegal invocation"));
    try { op("root"); } catch (e) { return Promise.reject(e); }
    return later(make("directory", []));
  } }.getDirectory });
  // (constructor comes last, as with the engine's own interfaces)
  [Handle, FH, DH, Writable, g.FileSystemSyncAccessHandle].forEach(function (C) {
    if (!C) return;
    delete C.prototype.constructor;
    Object.defineProperty(C.prototype, "constructor", { value: C, writable: true, configurable: true });
  });
  // In messages, a handle goes as its kind and path.
  host.opfsClone(function (o) { var h = handles.get(o); return h && [h.kind].concat(h.path); }, make);
})(globalThis);
