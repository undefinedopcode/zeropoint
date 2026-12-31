// IndexedDB: its interfaces, requests, transactions and events, over the
// host's databases (host.idb, idbstore.go), which are shared by every
// window and worker of an origin. Keys go to the host as strings that
// sort as the keys do (a type tag, then numbers as their bits, strings
// as their UTF-16 code units in hex, arrays as their keys and an end),
// so it compares them as strings and nothing is lost on the way; values
// go as structured clones. A transaction's requests run in order, each
// in a task of its own once the transaction has started; it's active
// while the task that made it, or fires its events, runs (and its
// promise jobs), and commits when it's inactive with nothing left to do.
// Run after the prelude, in windows and workers.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var $$idb = host.priv("idb"), $$strings = host.priv("strings");
  var DOMException = g.DOMException, DOMStringList = g.DOMStringList, Event = g.Event, Promise = g.Promise;
  var VersionChangeEvent = g.IDBVersionChangeEvent, EventTarget = g.EventTarget;
  var hasOwn = Function.prototype.call.bind(Object.prototype.hasOwnProperty);
  var isArray = Array.isArray;
  var Blob = g.Blob, File = g.File;

  // append adds v to array a as its own (not through setters an array's
  // prototypes may have).
  function append(a, v) { Object.defineProperty(a, a.length, { value: v, writable: true, enumerable: true, configurable: true }); }
  function domErr(name, msg) { return new DOMException(msg, name); }
  function illegal() { return new TypeError("Illegal invocation"); }
  function need(n, want, method, iface) {
    if (n < want) throw new TypeError("Failed to execute '" + method + "' on '" + iface + "': " + want + " argument" + (want > 1 ? "s" : "") + " required, but only " + n + " present.");
  }
  // The object's state, if it's one of kind's (else Illegal invocation).
  function st(o, kind) {
    var s = o != null && (typeof o === "object" || typeof o === "function") ? o[$$idb] : undefined;
    if (!s || s.kind !== kind) throw illegal();
    return s;
  }
  // R is this realm's IndexedDB: an object of another window's (same-
  // origin, the same agent's) is worked on by that window's own methods,
  // whichever window's are called on it, as its state and requests are
  // that window's.
  var R = { impl: {} };
  function make(proto, s) {
    var o = Object.create(proto);
    Object.defineProperty(o, $$idb, { value: s });
    s.obj = o;
    s.R = R;
    return s;
  }
  function own(key, f) {
    R.impl[key] = f;
    var w = function () {
      var s = this !== null && (typeof this === "object" || typeof this === "function") ? this[$$idb] : undefined;
      if (s && s.R && s.R !== R && s.R.impl[key]) return s.R.impl[key].apply(this, arguments);
      return f.apply(this, arguments);
    };
    Object.defineProperty(w, "length", { value: f.length, configurable: true });
    return w;
  }

  // ---------------------------------------------------- WebIDL types --
  function str(v) {
    if (typeof v === "symbol") throw new TypeError("Cannot convert a Symbol value to a string");
    return String(v);
  }
  function enforceRange(v, max, what) {
    var x = +v;
    if (!isFinite(x)) throw new TypeError(what + " is not a finite number.");
    x = Math.trunc(x);
    if (x < 0 || x > max) throw new TypeError(what + " is outside the range [0, " + max + "].");
    return x;
  }
  var directions = ["next", "nextunique", "prev", "prevunique"];
  function direction(v, method, iface) {
    if (v === undefined) return 0;
    var d = directions.indexOf(str(v));
    if (d < 0) throw new TypeError("Failed to execute '" + method + "' on '" + iface + "': The provided value '" + str(v) + "' is not a valid enum value of type IDBCursorDirection.");
    return d;
  }
  // (DOMString or sequence<DOMString>): an iterable object is a sequence.
  function strOrList(v) {
    if (v !== null && (typeof v === "object" || typeof v === "function") && v[Symbol.iterator] !== undefined) {
      var out = [];
      for (var x of v) out.push(str(x));
      return out;
    }
    return str(v);
  }
  function stringList(l) {
    var x = Object.create(DOMStringList.prototype);
    Object.defineProperty(x, $$strings, { value: l });
    l.forEach(function (s, i) { Object.defineProperty(x, i, { value: s, enumerable: true }); });
    return Object.preventExtensions(x);
  }
  function sorted(l) { return l.slice().sort(function (a, b) { return a < b ? -1 : a > b ? 1 : 0; }); }

  // ------------------------------------------------------------ keys --
  var dv = new DataView(new ArrayBuffer(8));
  var dateTime = Date.prototype.getTime;
  var abByteLength = Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "byteLength").get;
  var abDetached = Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "detached");
  abDetached = abDetached && abDetached.get;
  var taBuffer = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype), "buffer").get;
  var dvBuffer = Object.getOwnPropertyDescriptor(DataView.prototype, "buffer").get;
  function hex(n, w) { var s = n.toString(16); while (s.length < w) s = "0" + s; return s; }
  function encNum(n) {
    if (n === 0) n = 0; // (-0 is 0)
    dv.setFloat64(0, n);
    var hi = dv.getUint32(0), lo = dv.getUint32(4);
    if (hi & 0x80000000) { hi = ~hi >>> 0; lo = ~lo >>> 0; } else hi = (hi | 0x80000000) >>> 0;
    return hex(hi, 8) + hex(lo, 8);
  }
  function decNum(s, i) {
    var hi = parseInt(s.substr(i, 8), 16), lo = parseInt(s.substr(i + 8, 8), 16);
    if (hi & 0x80000000) hi = (hi & 0x7fffffff) >>> 0; else { hi = ~hi >>> 0; lo = ~lo >>> 0; }
    dv.setUint32(0, hi);
    dv.setUint32(4, lo);
    return dv.getFloat64(0);
  }
  function isDate(v) { try { dateTime.call(v); return true; } catch (e) { return false; } }
  function isAB(v) { try { abByteLength.call(v); return true; } catch (e) { return false; } }
  // The bytes of a buffer source (null: detached; undefined: not one).
  function bufBytes(v) {
    var buf, off = 0, len;
    if (isAB(v)) {
      if (abDetached ? abDetached.call(v) : false) return null;
      buf = v;
      len = abByteLength.call(v);
    } else if (ArrayBuffer.isView(v)) {
      try { buf = ArrayBuffer.isView(v) && v instanceof DataView ? dvBuffer.call(v) : taBuffer.call(v); } catch (e) { buf = v.buffer; }
      if (abDetached ? abDetached.call(buf) : false) return null;
      try { off = v.byteOffset; len = v.byteLength; } catch (e) { return null; }
      if (len === 0 && abByteLength.call(buf) === 0 && !abDetached) return new Uint8Array(0);
    } else return undefined;
    try { return new Uint8Array(buf, off, len); } catch (e) { return null; }
  }
  // enc is a value as a key's string (convert a value to a key), null if
  // it isn't a valid key; what a getter on the way throws, it throws.
  function enc(v, seen) {
    if (typeof v === "number") return v !== v ? null : "1" + encNum(v);
    if (typeof v === "string") {
      var s = "3";
      for (var i = 0; i < v.length; i++) s += hex(v.charCodeAt(i), 4);
      return s + "!";
    }
    if (v === null || typeof v !== "object") return null;
    seen = seen || [];
    if (seen.indexOf(v) >= 0) return null;
    if (isDate(v)) {
      var t = dateTime.call(v);
      return t !== t ? null : "2" + encNum(t);
    }
    var b = bufBytes(v);
    if (b !== undefined) {
      if (b === null) return null;
      var out = "4";
      for (var j = 0; j < b.length; j++) out += hex(b[j], 2);
      return out + "!";
    }
    if (isArray(v) && host.idbArray(v)) { // (a proxy for one isn't a key)
      seen.push(v);
      var len = v.length, a = "5";
      for (var k = 0; k < len; k++) {
        if (!hasOwn(v, k)) return null;
        var x = enc(v[k], seen);
        if (x === null) return null;
        a += x;
      }
      return a + "0";
    }
    return null;
  }
  // dec makes a key's string a value again (each time a new one).
  function dec(s) {
    if (s === undefined || s === null) return undefined;
    var pos = 0;
    function one() {
      var tag = s[pos++];
      switch (tag) {
        case "1": pos += 16; return decNum(s, pos - 16);
        case "2": pos += 16; return new Date(decNum(s, pos - 16));
        case "3": {
          var out = "", codes = [];
          while (s[pos] !== "!") {
            codes.push(parseInt(s.substr(pos, 4), 16));
            pos += 4;
            if (codes.length === 4096) { out += String.fromCharCode.apply(null, codes); codes = []; }
          }
          pos++;
          return out + String.fromCharCode.apply(null, codes);
        }
        case "4": {
          var start = pos;
          while (s[pos] !== "!") pos += 2;
          var b = new Uint8Array((pos - start) / 2);
          for (var i = 0; i < b.length; i++) b[i] = parseInt(s.substr(start + 2 * i, 2), 16);
          pos++;
          return b.buffer;
        }
        case "5": {
          var arr = [];
          while (s[pos] !== "0") append(arr, one());
          pos++;
          return arr;
        }
      }
      return undefined;
    }
    return one();
  }
  function keyOf(v, what) {
    var k = enc(v, []);
    if (k === null) throw domErr("DataError", what || "The parameter is not a valid key.");
    return k;
  }
  // A value that could be a key by its type alone (a query, not an
  // options dictionary).
  function maybeKey(v) {
    if (typeof v === "number" || typeof v === "string") return true;
    if (v === null || typeof v !== "object") return false;
    return isDate(v) || bufBytes(v) !== undefined || isArray(v) || isRange(v);
  }

  // ------------------------------------------------------- key paths --
  var identRe;
  try { identRe = new RegExp("^[\\p{ID_Start}$_][\\p{ID_Continue}$\\u200C\\u200D]*$", "u"); } catch (e) { identRe = /^[A-Za-z_$ª-￿][\w$ª-￿]*$/; }
  function validPathString(p) {
    if (p === "") return true;
    var ids = p.split(".");
    for (var i = 0; i < ids.length; i++) if (!identRe.test(ids[i])) return false;
    return true;
  }
  function validPath(p) {
    if (typeof p === "string") return validPathString(p);
    if (!isArray(p) || !p.length) return false;
    for (var i = 0; i < p.length; i++) if (!validPathString(p[i])) return false;
    return true;
  }
  var FAIL = {};
  function isBlob(v) { return Blob && v instanceof Blob; }
  // evalPath is a key path's value in v (FAIL: there's none).
  function evalPath(v, p) {
    if (isArray(p)) {
      var out = [];
      for (var i = 0; i < p.length; i++) {
        var r = evalPath(v, p[i]);
        if (r === FAIL) return FAIL;
        append(out, r);
      }
      return out;
    }
    if (p === "") return v;
    var ids = p.split(".");
    for (var j = 0; j < ids.length; j++) {
      var id = ids[j];
      if (typeof v === "string" && id === "length") v = v.length;
      else if (isArray(v) && id === "length") v = Math.min(Math.max(Math.trunc(+v.length) || 0, 0), Number.MAX_SAFE_INTEGER);
      else if (isBlob(v) && (id === "size" || id === "type")) v = v[id];
      else if (File && v instanceof File && (id === "name" || id === "lastModified")) v = v[id];
      else {
        if (v === null || typeof v !== "object" && typeof v !== "function") return FAIL;
        if (!hasOwn(v, id)) return FAIL;
        v = v[id];
      }
    }
    return v;
  }
  // The key a path finds in v: FAIL if none, null if not a valid key.
  function extract(v, p) {
    var r = evalPath(v, p);
    return r === FAIL ? FAIL : enc(r, []);
  }
  function isObj(v) { return v !== null && (typeof v === "object" || typeof v === "function"); }
  function canInject(v, p) {
    var ids = p.split(".");
    ids.pop();
    for (var i = 0; i < ids.length; i++) {
      if (!isObj(v)) return false;
      if (!hasOwn(v, ids[i])) return true;
      v = v[ids[i]];
    }
    return isObj(v);
  }
  function inject(v, p, key) {
    var ids = p.split("."), last = ids.pop();
    for (var i = 0; i < ids.length; i++) {
      if (!hasOwn(v, ids[i])) Object.defineProperty(v, ids[i], { value: {}, writable: true, enumerable: true, configurable: true });
      v = v[ids[i]];
    }
    Object.defineProperty(v, last, { value: key, writable: true, enumerable: true, configurable: true });
  }
  // The keys a record has in an index (none, or a multiEntry array's).
  function indexKeys(im, v) {
    var r = evalPath(v, im.keyPath);
    if (r === FAIL) return [];
    if (im.multiEntry && isArray(r)) {
      var out = [], seen = [r];
      for (var i = 0; i < r.length; i++) {
        if (!hasOwn(r, i)) continue;
        var k = enc(r[i], seen.slice());
        if (k !== null && out.indexOf(k) < 0) out.push(k);
      }
      return out;
    }
    var key = enc(r, []);
    return key === null ? [] : [key];
  }
  function allIndexKeys(sm, v) {
    var out = [];
    // (the indexes as the transaction's requests so far have them: not
    // one whose filling is yet to come, which will give it the record,
    // and still one whose deletion is)
    sm.backend.forEach(function (im) { out.push([im.id, indexKeys(im, v)]); });
    return out;
  }

  // ------------------------------------------------------ interfaces --
  function iface(name, parent) {
    var C = { [name]: function () { throw new TypeError("Illegal constructor"); } }[name];
    Object.defineProperty(C, "prototype", { value: Object.create(parent ? parent.prototype : Object.prototype, { constructor: { value: C, writable: true, configurable: true } }), writable: false });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: name, configurable: true });
    if (parent) Object.setPrototypeOf(C, parent);
    Object.defineProperty(g, name, { value: C, writable: true, configurable: true, enumerable: false });
    return C;
  }
  function methods(o, ms) {
    var ifc = typeof o === "function" ? o.name : o[Symbol.toStringTag];
    Object.keys(ms).forEach(function (k) {
      var f = own(ifc + "." + k, ms[k]);
      Object.defineProperty(f, "name", { value: k, configurable: true });
      Object.defineProperty(o, k, { value: f, writable: true, enumerable: true, configurable: true });
    });
  }
  // attrs: name: getter, or [getter, setter].
  function attrs(C, as) {
    Object.keys(as).forEach(function (k) {
      var a = as[k], get = own(C.name + ".get " + k, isArray(a) ? a[0] : a), set = isArray(a) ? own(C.name + ".set " + k, a[1]) : undefined;
      Object.defineProperty(get, "name", { value: "get " + k, configurable: true });
      if (set) Object.defineProperty(set, "name", { value: "set " + k, configurable: true });
      Object.defineProperty(C.prototype, k, { get: get, set: set, enumerable: true, configurable: true });
    });
  }

  var IDBRequest = iface("IDBRequest", EventTarget);
  var IDBOpenDBRequest = iface("IDBOpenDBRequest", IDBRequest);
  var IDBFactory = iface("IDBFactory");
  var IDBDatabase = iface("IDBDatabase", EventTarget);
  var IDBObjectStore = iface("IDBObjectStore");
  var IDBIndex = iface("IDBIndex");
  var IDBKeyRange = iface("IDBKeyRange");
  var IDBRecord = iface("IDBRecord");
  var IDBCursor = iface("IDBCursor");
  var IDBCursorWithValue = iface("IDBCursorWithValue", IDBCursor);
  var IDBTransaction = iface("IDBTransaction", EventTarget);
  if (VersionChangeEvent) Object.defineProperty(VersionChangeEvent, "length", { value: 1, configurable: true });
  host.handlerProps(IDBRequest.prototype, "success error");
  host.handlerProps(IDBOpenDBRequest.prototype, "blocked upgradeneeded");
  host.handlerProps(IDBDatabase.prototype, "abort close error versionchange");
  host.handlerProps(IDBTransaction.prototype, "abort complete error");
  // (on a thing not of the interface, the handlers throw)
  [[IDBRequest, "success error", "req"], [IDBOpenDBRequest, "blocked upgradeneeded", "req"],
    [IDBDatabase, "abort close error versionchange", "db"], [IDBTransaction, "abort complete error", "tx"]].forEach(function (e) {
    e[1].split(" ").forEach(function (t) {
      var p = e[0].prototype, d = Object.getOwnPropertyDescriptor(p, "on" + t), get = d.get, set = d.set;
      var name = "on" + t;
      Object.defineProperty(p, name, Object.getOwnPropertyDescriptor({
        get [name]() { st(this, e[2]); return get.call(this); },
        set [name](v) { st(this, e[2]); set.call(this, v); },
      }, name));
    });
  });

  // ------------------------------------------------------- events --
  function fire(target, ev, parents) { return host.idbFire(target, ev, parents || []); }
  function plain(type, bubbles) { return new Event(type, { bubbles: bubbles, cancelable: bubbles }); }
  function vce(type, oldV, newV) { return new VersionChangeEvent(type, { oldVersion: oldV, newVersion: newV }); }
  function path(t) { return [t.obj, t.db.obj]; }

  // -------------------------------------------------------- requests --
  function newRequest(source, tx, open) {
    return make(open ? IDBOpenDBRequest.prototype : IDBRequest.prototype,
      { kind: "req", done: false, result: undefined, error: null, source: source, tx: tx });
  }
  attrs(IDBRequest, {
    result: function () {
      var r = st(this, "req");
      if (!r.done) throw domErr("InvalidStateError", "The request has not finished.");
      return r.result;
    },
    error: function () {
      var r = st(this, "req");
      if (!r.done) throw domErr("InvalidStateError", "The request has not finished.");
      return r.error;
    },
    source: function () { var r = st(this, "req"); return r.source ? r.source.obj : null; },
    transaction: function () { var r = st(this, "req"); return r.tx ? r.tx.obj : null; },
    readyState: function () { return st(this, "req").done ? "done" : "pending"; }
  });

  // ---------------------------------------------------- transactions --
  var txs = {}, armed = [], dispatching = null;
  // arm deactivates t once the task (and its promise jobs) is over.
  function arm(t) {
    armed.push(t);
    host.idbArm();
  }
  function cleanup() {
    var l = armed;
    armed = [];
    l.forEach(function (t) {
      if (t === dispatching) { arm(t); return; } // (till its dispatch is over)
      if (t.state === "active") t.state = "inactive";
      pump(t);
    });
  }
  function newTx(db, id, mode, scope, durability) {
    var t = { kind: "tx", id: id, db: db, mode: mode, scope: scope, state: "active", started: false, busy: false,
      pending: [], stores: new Map(), handles: [], error: null, durability: durability || "default" };
    make(IDBTransaction.prototype, t);
    txs[id] = t;
    arm(t);
    return t;
  }
  function needActive(t) {
    if (t.state !== "active") throw domErr("TransactionInactiveError", "The transaction is not active.");
  }
  // request queues run (giving the result, or throwing the error) as a
  // request on t.
  function request(t, source, run, req) {
    if (!req) req = newRequest(source, t);
    t.pending.push({ req: req, run: run });
    pump(t);
    return req.obj;
  }
  function pump(t) {
    if (t.state === "finished" || !t.started || t.busy) return;
    if (t.pending.length) {
      t.busy = true;
      host.idbTask(function () { return step(t); });
      return;
    }
    if (t.state === "inactive" || t.state === "committing") commit(t);
  }
  function step(t) {
    t.busy = false;
    if (t.state === "finished" || !t.pending.length) return;
    var op = t.pending.shift(), ok = true, v;
    try { v = op.run(); } catch (e) { ok = false; v = e; }
    var r = op.req;
    if (!r) { // (filling an index: no events; failing, the transaction aborts)
      if (!ok) abort(t, v);
      pump(t);
      return;
    }
    r.done = true;
    if (ok) { r.result = v; r.error = null; } else { r.result = undefined; r.error = v; }
    if (t.state === "inactive") t.state = "active";
    arm(t);
    // The host dispatches it (active throughout; other transactions made
    // in a listener aren't once it's returned), then after.
    dispatching = t;
    return [r.obj, ok ? plain("success", false) : plain("error", true), path(t), function (res) {
      dispatching = null;
      // A listener's throwing aborts it unless commit() was called; an
      // error not canceled, either way.
      if (res & 2) {
        if (t.state === "active") abort(t, domErr("AbortError", "An event listener threw."));
      } else if (!ok && res & 1) abort(t, r.error);
      pump(t);
    }];
  }
  function commit(t) {
    t.state = "committing";
    t.busy = true;
    host.task(function () {
      t.busy = false;
      if (t.state === "finished") return;
      t.state = "finished";
      delete txs[t.id];
      var db = t.db;
      if (t.mode !== "versionchange") {
        host.idb("txEnd", t.id, true);
        fire(t.obj, plain("complete", false), [db.obj]);
        return;
      }
      db.upgradeTx = null; // (not running one in its complete handlers)
      fire(t.obj, plain("complete", false), [db.obj]);
      var req = t.openReq;
      req.tx = null;
      if (db.closePending) {
        req.result = undefined;
        req.error = domErr("AbortError", "The connection was closed.");
        host.idb("txEnd", t.id, true);
        fire(req.obj, plain("error", true));
      } else {
        fire(req.obj, plain("success", false));
        host.idb("txEnd", t.id, true);
      }
    });
  }
  function abort(t, error) {
    if (t.state === "finished") return;
    t.state = "finished";
    t.error = error;
    delete txs[t.id];
    var db = t.db, upgrade = t.mode === "versionchange";
    if (upgrade) revert(t);
    var l = t.pending;
    t.pending = [];
    l.forEach(function (op) {
      var r = op.req;
      if (!r) return;
      r.done = true;
      r.result = undefined;
      r.error = domErr("AbortError", "The transaction was aborted.");
      host.task(function () { fire(r.obj, plain("error", true), path(t)); });
    });
    host.task(function () {
      if (upgrade) db.upgradeTx = null; // (not running one in its abort handlers)
      fire(t.obj, plain("abort", true), [db.obj]);
      if (upgrade) {
        db.closePending = true;
        var req = t.openReq;
        req.tx = null;
        req.result = undefined;
        req.error = domErr("AbortError", "The upgrade transaction was aborted.");
        host.idb("txEnd", t.id, false);
        fire(req.obj, plain("error", true));
        return;
      }
      host.idb("txEnd", t.id, false);
    });
  }
  function txStarted(id) {
    var t = txs[id];
    if (!t) return;
    t.started = true;
    pump(t);
  }
  attrs(IDBTransaction, {
    objectStoreNames: function () {
      var t = st(this, "tx");
      if (t.mode === "versionchange") return stringList(storeNames(t.db));
      return stringList(t.scope.slice());
    },
    mode: function () { return st(this, "tx").mode; },
    durability: function () { return st(this, "tx").durability; },
    db: function () { return st(this, "tx").db.obj; },
    error: function () { return st(this, "tx").error; }
  });
  methods(IDBTransaction.prototype, {
    objectStore: function (name) {
      var t = st(this, "tx");
      need(arguments.length, 1, "objectStore", "IDBTransaction");
      name = str(name);
      if (t.state === "finished") throw domErr("InvalidStateError", "The transaction has finished.");
      var h = t.stores.get(name);
      if (h) return h.obj;
      var sm = t.mode === "versionchange" || t.scope.indexOf(name) >= 0 ? storeMeta(t.db, name) : null;
      if (!sm) throw domErr("NotFoundError", "The specified object store was not found.");
      return storeHandle(t, sm).obj;
    },
    commit: function () {
      var t = st(this, "tx");
      if (t.state !== "active") throw domErr("InvalidStateError", "The transaction is not active.");
      t.state = "committing";
      pump(t);
    },
    abort: function () {
      var t = st(this, "tx");
      if (t.state === "committing" || t.state === "finished") throw domErr("InvalidStateError", "The transaction has finished.");
      abort(t, null);
    }
  });

  // ------------------------------------------------------- databases --
  var conns = {}, reqs = {}, reqSeq = 0;
  function storeNames(db) {
    var l = [];
    db.meta.forEach(function (sm) { l.push(sm.name); });
    return sorted(l);
  }
  function storeMeta(db, name) {
    var found = null;
    db.meta.forEach(function (sm) { if (sm.name === name) found = sm; });
    return found;
  }
  // meta makes a connection's view of the schema (as the host gave it):
  // store metadata by id, each with its indexes by id, the same objects
  // as before where the ids were known (handles hold them).
  function setMeta(db, schema) {
    var m = new Map();
    JSON.parse(schema).forEach(function (s) {
      var sm = db.metas[s.id] || (db.metas[s.id] = { id: s.id, indexes: new Map() });
      sm.name = s.name;
      sm.keyPath = s.keyPath;
      sm.autoIncrement = s.autoIncrement;
      sm.indexes = new Map();
      s.indexes.forEach(function (x) {
        var im = db.imetas[x.id] || (db.imetas[x.id] = { id: x.id });
        im.name = x.name;
        im.keyPath = x.keyPath;
        im.unique = x.unique;
        im.multiEntry = x.multiEntry;
        sm.indexes.set(x.id, im);
      });
      sm.backend = new Map(sm.indexes);
      m.set(s.id, sm);
    });
    db.meta = m;
  }
  function newDB(id, name, version, schema) {
    var db = { kind: "db", id: id, name: name, version: version, meta: null, metas: {}, imetas: {}, closePending: false, upgradeTx: null };
    setMeta(db, schema);
    make(IDBDatabase.prototype, db);
    conns[id] = db;
    return db;
  }
  // revert puts an aborted upgrade's schema back as it was, and its
  // handles' names (those it made are deleted).
  function revert(t) {
    var db = t.db;
    setMeta(db, t.schemaBefore);
    db.version = t.oldVersion;
    t.handles.forEach(function (h) {
      var sm = db.meta.get(h.m.id);
      h.deleted = !sm;
      if (sm) h.name = sm.name;
      if (sm) h.m = sm;
      else h.m.indexes = h.m.backend = new Map(); // (made in the upgrade: it has none)
      h.indexes.forEach(function (ih) {
        var im = sm && sm.indexes.get(ih.m.id);
        ih.deleted = !im;
        if (im) ih.name = im.name;
      });
      h.allIndexes.forEach(function (ih) {
        var im = sm && sm.indexes.get(ih.m.id);
        ih.deleted = !im;
        if (im) ih.name = im.name;
      });
    });
  }
  function upgradeTxOf(db) {
    var t = db.upgradeTx;
    if (!t) throw domErr("InvalidStateError", "The database is not running a version change transaction.");
    return t;
  }
  attrs(IDBDatabase, {
    name: function () { return st(this, "db").name; },
    version: function () { return st(this, "db").version; },
    objectStoreNames: function () { return stringList(storeNames(st(this, "db"))); }
  });
  var txModes = ["readonly", "readwrite", "versionchange"], durabilities = ["default", "strict", "relaxed"];
  methods(IDBDatabase.prototype, {
    transaction: function (storeNames) {
      var db = st(this, "db");
      need(arguments.length, 1, "transaction", "IDBDatabase");
      var names = strOrList(storeNames);
      var mode = arguments[1] === undefined ? "readonly" : str(arguments[1]);
      if (txModes.indexOf(mode) < 0) throw new TypeError("Failed to execute 'transaction' on 'IDBDatabase': The provided value '" + mode + "' is not a valid enum value of type IDBTransactionMode.");
      var opts = arguments[2], durability = "default";
      if (opts !== undefined && opts !== null) {
        if (typeof opts !== "object" && typeof opts !== "function") throw new TypeError("Failed to execute 'transaction' on 'IDBDatabase': The provided value is not of type 'IDBTransactionOptions'.");
        var d = opts.durability;
        if (d !== undefined) {
          durability = str(d);
          if (durabilities.indexOf(durability) < 0) throw new TypeError("Failed to execute 'transaction' on 'IDBDatabase': The provided value '" + durability + "' is not a valid enum value of type IDBTransactionDurability.");
        }
      }
      if (db.upgradeTx && db.upgradeTx.state !== "finished") throw domErr("InvalidStateError", "A version change transaction is running.");
      if (db.closePending) throw domErr("InvalidStateError", "The database connection is closing.");
      if (typeof names === "string") names = [names];
      var scope = [];
      names.forEach(function (n) { if (scope.indexOf(n) < 0) scope.push(n); });
      scope.forEach(function (n) {
        if (!storeMeta(db, n)) throw domErr("NotFoundError", "One of the specified object stores was not found.");
      });
      if (!scope.length) throw domErr("InvalidAccessError", "The transaction's scope is empty.");
      if (mode !== "readonly" && mode !== "readwrite") throw new TypeError("Failed to execute 'transaction' on 'IDBDatabase': The mode provided ('" + mode + "') is not one of 'readonly' or 'readwrite'.");
      scope = sorted(scope);
      var id = host.idb("txNew", db.id, mode === "readwrite" ? 1 : 0, scope);
      return newTx(db, id, mode, scope, durability).obj;
    },
    close: function () {
      var db = st(this, "db");
      if (db.closePending) return;
      db.closePending = true;
      host.idb("close", db.id);
    },
    createObjectStore: function (name) {
      var db = st(this, "db");
      need(arguments.length, 1, "createObjectStore", "IDBDatabase");
      name = str(name);
      var opts = arguments[1], keyPath = null, autoInc = false;
      if (opts !== undefined && opts !== null) {
        if (typeof opts !== "object" && typeof opts !== "function") throw new TypeError("Failed to execute 'createObjectStore' on 'IDBDatabase': The provided value is not of type 'IDBObjectStoreParameters'.");
        autoInc = !!opts.autoIncrement;
        var kp = opts.keyPath;
        if (kp !== undefined && kp !== null) keyPath = strOrList(kp);
      }
      var t = upgradeTxOf(db);
      needActive(t);
      if (keyPath !== null && !validPath(keyPath)) throw domErr("SyntaxError", "The keyPath option is not a valid key path.");
      if (storeMeta(db, name)) throw domErr("ConstraintError", "An object store with the specified name already exists.");
      if (autoInc && (keyPath === "" || isArray(keyPath))) throw domErr("InvalidAccessError", "The autoIncrement option was set but the keyPath option was empty or an array.");
      var id = host.idb("createStore", t.id, name, JSON.stringify(keyPath), autoInc);
      var sm = db.metas[id] = { id: id, name: name, keyPath: keyPath, autoIncrement: autoInc, indexes: new Map(), backend: new Map() };
      db.meta.set(id, sm);
      return storeHandle(t, sm).obj;
    },
    deleteObjectStore: function (name) {
      var db = st(this, "db");
      need(arguments.length, 1, "deleteObjectStore", "IDBDatabase");
      name = str(name);
      var t = upgradeTxOf(db);
      needActive(t);
      var sm = storeMeta(db, name);
      if (!sm) throw domErr("NotFoundError", "The specified object store was not found.");
      host.idb("deleteStore", t.id, sm.id);
      db.meta.delete(sm.id);
      var h = t.stores.get(name);
      if (h) {
        h.deleted = true;
        h.indexes.forEach(function (ih) { ih.deleted = true; });
        h.m = Object.assign({}, h.m, { indexes: new Map() }); // (it says it has none; a revert finds them)
        t.stores.delete(name);
      }
    }
  });

  // --------------------------------------------------------- factory --
  function onHost(kind, a, b, c, d, e, f) {
    var r, db, t;
    switch (kind) {
      case "txStart": txStarted(a); return;
      case "opened":
        r = reqs[a];
        if (!r) return;
        delete reqs[a];
        db = newDB(b, r.name, c, d);
        r.done = true;
        r.result = db.obj;
        fire(r.obj, plain("success", false));
        return;
      case "openError":
        r = reqs[a];
        if (!r) return;
        delete reqs[a];
        r.done = true;
        r.result = undefined;
        r.error = domErr(b, c);
        fire(r.obj, plain("error", true));
        return;
      case "upgrade": {
        r = reqs[a];
        if (!r) return;
        delete reqs[a];
        // (the schema as it was: the upgrade has changed nothing yet)
        db = newDB(b, r.name, e, f);
        t = newTx(db, c, "versionchange", [], "default");
        t.started = true;
        t.openReq = r;
        t.schemaBefore = f;
        t.oldVersion = d;
        db.upgradeTx = t;
        r.done = true;
        r.result = db.obj;
        r.tx = t;
        var res = fire(r.obj, vce("upgradeneeded", d, e));
        if (res & 2 && t.state === "active") abort(t, domErr("AbortError", "An event listener threw."));
        return;
      }
      case "blocked":
        r = reqs[a];
        if (r) fire(r.obj, vce("blocked", b, c));
        return;
      case "versionchange":
        db = conns[a];
        if (db && !db.closePending) fire(db.obj, vce("versionchange", b, c));
        return;
      case "deleted":
        r = reqs[a];
        if (!r) return;
        delete reqs[a];
        r.done = true;
        r.result = undefined;
        fire(r.obj, vce("success", b, null));
        return;
    }
  }
  host.idbHooks(onHost, cleanup);
  function openReq(name) {
    var r = newRequest(null, null, true);
    r.name = name;
    var id = ++reqSeq;
    reqs[id] = r;
    return [r, id];
  }
  methods(IDBFactory.prototype, {
    open: function (name) {
      st(this, "factory");
      need(arguments.length, 1, "open", "IDBFactory");
      name = str(name);
      var version = 0;
      if (arguments.length > 1 && arguments[1] !== undefined) {
        version = enforceRange(arguments[1], Number.MAX_SAFE_INTEGER, "Value");
        if (version === 0) throw new TypeError("Failed to execute 'open' on 'IDBFactory': The version provided must not be 0.");
      }
      var x = openReq(name);
      try { host.idb("open", name, version, x[1]); } catch (e) { delete reqs[x[1]]; throw e; }
      return x[0].obj;
    },
    deleteDatabase: function (name) {
      st(this, "factory");
      need(arguments.length, 1, "deleteDatabase", "IDBFactory");
      name = str(name);
      var x = openReq(name);
      try { host.idb("delete", name, 0, x[1]); } catch (e) { delete reqs[x[1]]; throw e; }
      return x[0].obj;
    },
    databases: function () {
      try { st(this, "factory"); } catch (e) { return Promise.reject(e); }
      return new Promise(function (resolve, reject) {
        host.task(function () { // (once what's being done with them now is)
          var l;
          try { l = host.idb("databases"); } catch (e) { reject(e); return; }
          resolve((l || []).map(function (x) { return { name: x[0], version: x[1] }; }));
        });
      });
    },
    cmp: function (first, second) {
      st(this, "factory");
      need(arguments.length, 2, "cmp", "IDBFactory");
      var a = keyOf(first), b = keyOf(second);
      return a < b ? -1 : a > b ? 1 : 0;
    }
  });
  var factory = make(IDBFactory.prototype, { kind: "factory" }).obj;
  Object.defineProperty(g, "indexedDB", { get: Object.getOwnPropertyDescriptor({ get indexedDB() {
    if (this != null && this !== g) throw illegal();
    return factory;
  } }, "indexedDB").get, enumerable: true, configurable: true });

  // ------------------------------------------------------- key ranges --
  function isRange(v) {
    try { var s = v[$$idb]; return !!s && s.kind === "range"; } catch (e) { return false; }
  }
  function newRange(lo, hi, loOpen, hiOpen) {
    return make(IDBKeyRange.prototype, { kind: "range", lo: lo, hi: hi, loOpen: loOpen, hiOpen: hiOpen }).obj;
  }
  function inRange(r, k) {
    if (!r) return true;
    if (r.lo !== null && (k < r.lo || r.loOpen && k === r.lo)) return false;
    if (r.hi !== null && (k > r.hi || r.hiOpen && k === r.hi)) return false;
    return true;
  }
  // toRange is a query as a range (null: everything).
  function toRange(v, nullDisallowed) {
    if (isRange(v)) return v[$$idb];
    if (v === undefined || v === null) {
      if (nullDisallowed) throw domErr("DataError", "No key or key range specified.");
      return null;
    }
    var k = keyOf(v);
    return { lo: k, hi: k, loOpen: false, hiOpen: false };
  }
  function rangeArg(r) { return r ? [r.lo === null ? "" : r.lo, r.hi === null ? "" : r.hi, !!r.loOpen, !!r.hiOpen] : null; }
  attrs(IDBKeyRange, {
    lower: function () { return dec(st(this, "range").lo); },
    upper: function () { return dec(st(this, "range").hi); },
    lowerOpen: function () { return st(this, "range").loOpen; },
    upperOpen: function () { return st(this, "range").hiOpen; }
  });
  methods(IDBKeyRange.prototype, {
    includes: function (key) {
      var r = st(this, "range");
      need(arguments.length, 1, "includes", "IDBKeyRange");
      return inRange(r, keyOf(key));
    }
  });
  methods(IDBKeyRange, {
    only: function (value) {
      need(arguments.length, 1, "only", "IDBKeyRange");
      var k = keyOf(value);
      return newRange(k, k, false, false);
    },
    lowerBound: function (lower) {
      need(arguments.length, 1, "lowerBound", "IDBKeyRange");
      var k = keyOf(lower);
      return newRange(k, null, !!arguments[1], true);
    },
    upperBound: function (upper) {
      need(arguments.length, 1, "upperBound", "IDBKeyRange");
      var k = keyOf(upper);
      return newRange(null, k, true, !!arguments[1]);
    },
    bound: function (lower, upper) {
      need(arguments.length, 2, "bound", "IDBKeyRange");
      var lo = keyOf(lower), hi = keyOf(upper), loOpen = !!arguments[2], hiOpen = !!arguments[3];
      if (lo > hi) throw domErr("DataError", "The lower key is greater than the upper key.");
      if (lo === hi && (loOpen || hiOpen)) throw domErr("DataError", "The lower key and upper key are equal and one of the bounds is open.");
      return newRange(lo, hi, loOpen, hiOpen);
    }
  });

  // --------------------------------------------------------- records --
  function newRecord(k, pk, v) { return make(IDBRecord.prototype, { kind: "record", key: k, pk: pk, value: v }); }
  attrs(IDBRecord, {
    key: function () { return st(this, "record").key; },
    primaryKey: function () { return st(this, "record").pk; },
    value: function () { return st(this, "record").value; }
  });

  // ---------------------------------------------------- object stores --
  function storeHandle(t, sm) {
    var h = { kind: "store", tx: t, m: sm, name: sm.name, deleted: false, indexes: new Map(), allIndexes: [], kp: undefined };
    make(IDBObjectStore.prototype, h);
    t.stores.set(sm.name, h);
    t.handles.push(h);
    return h;
  }
  function liveStore(h) {
    if (h.deleted) throw domErr("InvalidStateError", "The object store has been deleted.");
  }
  function keyPathValue(x) {
    if (x.kp === undefined) x.kp = isArray(x.m.keyPath) ? x.m.keyPath.slice() : x.m.keyPath;
    return x.kp;
  }
  // clone is a value's structured clone, the transaction inactive while
  // it's made (what a getter does then can't use it).
  function clone(t, v) {
    var was = t.state;
    t.state = "inactive";
    try { return host.cloneTransfer(v, [], [], true); } finally { t.state = was; }
  }
  // putOp is a put's or an add's work: the record stored, its key given.
  function putOp(t, h, key, value, noOverwrite) {
    return function () {
      var sm = h.m, k = key;
      if (k === null) {
        var n = host.idb("genKey", t.id, sm.id);
        if (n < 0) throw domErr("ConstraintError", "The key generator has reached its maximum.");
        k = "1" + encNum(n);
        if (sm.keyPath !== null) inject(value, sm.keyPath, n);
      }
      var err = host.idb("put", t.id, sm.id, k, allIndexKeys(sm, value), noOverwrite, value);
      if (err && key === null) host.idb("ungenKey", t.id, sm.id, n);
      if (err) throw domErr(err, noOverwrite && err === "ConstraintError" ? "Key already exists in the object store." : "Unable to add the record: a unique index already has its key.");
      return dec(k);
    };
  }
  function addOrPut(self, args, noOverwrite) {
    var method = noOverwrite ? "add" : "put";
    var h = st(self, "store");
    need(args.length, 1, method, "IDBObjectStore");
    var value = args[0], key = args[1], hasKey = args.length > 1 && key !== undefined;
    var t = h.tx;
    liveStore(h);
    needActive(t);
    if (t.mode === "readonly") throw domErr("ReadOnlyError", "The transaction is read-only.");
    var sm = h.m, kp = sm.keyPath;
    if (kp !== null && hasKey) throw domErr("DataError", "The object store uses in-line keys and the key parameter was provided.");
    if (kp === null && !sm.autoIncrement && !hasKey) throw domErr("DataError", "The object store uses out-of-line keys and has no key generator and the key parameter was not provided.");
    var k = null;
    if (hasKey) k = keyOf(key);
    var c = clone(t, value);
    if (kp !== null) {
      var x = extract(c, kp);
      if (x === null) throw domErr("DataError", "Evaluating the object store's key path yielded a value that is not a valid key.");
      if (x !== FAIL) k = x;
      else if (!sm.autoIncrement) throw domErr("DataError", "Evaluating the object store's key path did not yield a value.");
      else if (!canInject(c, kp)) throw domErr("DataError", "A generated key could not be inserted into the value.");
    }
    return request(t, h, putOp(t, h, k, c, noOverwrite));
  }
  // reads is what a store and an index share: their read requests,
  // over source (store or index) x, whose index id is ixName() (0: a
  // store).
  function readMethods(C, kind, iface, live, storeOf, ixName) {
    function begin(self, method, n, want) {
      var x = st(self, kind);
      need(n, want, method, iface);
      live(x);
      needActive(storeOf(x).tx);
      return x;
    }
    function scan(x, r, dir, limit, values) {
      var h = storeOf(x);
      return host.idb("scan", h.tx.id, h.m.id, ixName(x), rangeArg(r), dir, limit, values);
    }
    // getAll(), getAllKeys() and getAllRecords(): a query and a count,
    // or an options dictionary (getAllRecords() only that).
    function options(o, method) {
      if (o !== undefined && o !== null && typeof o !== "object" && typeof o !== "function") throw new TypeError("Failed to execute '" + method + "' on '" + iface + "': The provided value is not of type 'IDBGetAllOptions'.");
      o = o || {};
      var c = o.count, cnt = c === undefined ? 0 : enforceRange(c, 4294967295, "Value"), dir = direction(o.direction, method, iface);
      return [o.query, cnt, dir];
    }
    function getAllish(self, args, method, what, dictOnly) {
      var x = st(self, kind), a, q = args[0];
      var dict = dictOnly ? options(q, method) : null;
      var count = !dictOnly && args.length > 1 && args[1] !== undefined ? enforceRange(args[1], 4294967295, "Value") : 0;
      live(x);
      needActive(storeOf(x).tx);
      if (dict) a = [toRange(dict[0], false), dict[1], dict[2]];
      else if (q === undefined || q === null || maybeKey(q)) a = [toRange(q, false), count, 0];
      else {
        dict = options(q, method);
        a = [toRange(dict[0], false), dict[1], dict[2]];
      }
      var h = storeOf(x);
      return request(h.tx, x, function () {
        var l = scan(x, a[0], a[2], a[1], what !== "keys");
        return l.map(function (e) {
          if (what === "values") return e[2];
          if (what === "keys") return dec(e[1]);
          return newRecord(dec(e[0]), dec(e[1]), e[2]).obj;
        });
      });
    }
    function cursor(self, args, method, withValue) {
      var x = st(self, kind);
      var dir = direction(args[1], method, iface);
      live(x);
      var h = storeOf(x);
      needActive(h.tx);
      var r = toRange(args[0], false);
      var c = newCursor(x, h, dir, r, withValue);
      return request(h.tx, x, iterateOp(c, null, null, 1), c.request);
    }
    methods(C.prototype, {
      get: function (query) {
        var x = begin(this, "get", arguments.length, 1);
        var r = toRange(query, true);
        return request(storeOf(x).tx, x, function () {
          var l = scan(x, r, 0, 1, true);
          return l.length ? l[0][2] : undefined;
        });
      },
      getKey: function (query) {
        var x = begin(this, "getKey", arguments.length, 1);
        var r = toRange(query, true);
        return request(storeOf(x).tx, x, function () {
          var l = scan(x, r, 0, 1, false);
          return l.length ? dec(l[0][1]) : undefined;
        });
      },
      getAll: function () { return getAllish(this, arguments, "getAll", "values", false); },
      getAllKeys: function () { return getAllish(this, arguments, "getAllKeys", "keys", false); },
      getAllRecords: function () { return getAllish(this, arguments, "getAllRecords", "records", true); },
      count: function () {
        var x = begin(this, "count", 0, 0);
        var r = toRange(arguments[0], false), h = storeOf(x);
        return request(h.tx, x, function () { return host.idb("count", h.tx.id, h.m.id, ixName(x), rangeArg(r)); });
      },
      openCursor: function () { return cursor(this, arguments, "openCursor", true); },
      openKeyCursor: function () { return cursor(this, arguments, "openKeyCursor", false); }
    });
  }
  readMethods(IDBObjectStore, "store", "IDBObjectStore", liveStore, function (h) { return h; }, function () { return 0; });
  attrs(IDBObjectStore, {
    name: [function () { return st(this, "store").name; }, function (v) {
      var h = st(this, "store");
      var name = str(v), t = h.tx;
      liveStore(h);
      if (t.mode !== "versionchange") throw domErr("InvalidStateError", "The object store can only be renamed in a version change transaction.");
      needActive(t);
      if (h.name === name) return;
      if (storeMeta(t.db, name)) throw domErr("ConstraintError", "An object store with the specified name already exists.");
      host.idb("renameStore", t.id, h.m.id, name);
      t.stores.delete(h.name);
      h.m.name = h.name = name;
      t.stores.set(name, h);
    }],
    keyPath: function () { return keyPathValue(st(this, "store")); },
    indexNames: function () {
      var h = st(this, "store"), l = [];
      h.m.indexes.forEach(function (im) { l.push(im.name); });
      return stringList(sorted(l));
    },
    transaction: function () { return st(this, "store").tx.obj; },
    autoIncrement: function () { return st(this, "store").m.autoIncrement; }
  });
  function indexMeta(sm, name) {
    var found = null;
    sm.indexes.forEach(function (im) { if (im.name === name) found = im; });
    return found;
  }
  methods(IDBObjectStore.prototype, {
    put: function (value) { return addOrPut(this, arguments, false); },
    add: function (value) { return addOrPut(this, arguments, true); },
    delete: function (query) {
      var h = st(this, "store");
      need(arguments.length, 1, "delete", "IDBObjectStore");
      var t = h.tx;
      liveStore(h);
      needActive(t);
      if (t.mode === "readonly") throw domErr("ReadOnlyError", "The transaction is read-only.");
      var r = toRange(query, true);
      return request(t, h, function () { host.idb("deleteRange", t.id, h.m.id, rangeArg(r)); return undefined; });
    },
    clear: function () {
      var h = st(this, "store"), t = h.tx;
      liveStore(h);
      needActive(t);
      if (t.mode === "readonly") throw domErr("ReadOnlyError", "The transaction is read-only.");
      return request(t, h, function () { host.idb("clear", t.id, h.m.id); return undefined; });
    },
    index: function (name) {
      var h = st(this, "store");
      need(arguments.length, 1, "index", "IDBObjectStore");
      name = str(name);
      liveStore(h);
      if (h.tx.state === "finished") throw domErr("InvalidStateError", "The transaction has finished.");
      var ih = h.indexes.get(name);
      if (ih && !ih.deleted) return ih.obj;
      var im = indexMeta(h.m, name);
      if (!im) throw domErr("NotFoundError", "The specified index was not found.");
      return indexHandle(h, im).obj;
    },
    createIndex: function (name, keyPath) {
      var h = st(this, "store");
      need(arguments.length, 2, "createIndex", "IDBObjectStore");
      name = str(name);
      keyPath = strOrList(keyPath);
      var opts = arguments[2], multi = false, unique = false;
      if (opts !== undefined && opts !== null) {
        if (typeof opts !== "object" && typeof opts !== "function") throw new TypeError("Failed to execute 'createIndex' on 'IDBObjectStore': The provided value is not of type 'IDBIndexParameters'.");
        multi = !!opts.multiEntry;
        unique = !!opts.unique;
      }
      var t = h.tx;
      if (t.mode !== "versionchange") throw domErr("InvalidStateError", "Indexes can only be created in a version change transaction.");
      liveStore(h);
      needActive(t);
      if (indexMeta(h.m, name)) throw domErr("ConstraintError", "An index with the specified name already exists.");
      if (!validPath(keyPath)) throw domErr("SyntaxError", "The keyPath argument is not a valid key path.");
      if (isArray(keyPath) && multi) throw domErr("InvalidAccessError", "The keyPath argument was an array and the multiEntry option is true.");
      var id = host.idb("createIndex", t.id, h.m.id, name, JSON.stringify(keyPath), unique, multi);
      var im = t.db.imetas[id] = { id: id, name: name, keyPath: keyPath, unique: unique, multiEntry: multi };
      h.m.indexes.set(id, im);
      var ih = indexHandle(h, im);
      // Filling it, in its turn among the transaction's requests.
      t.pending.push({ req: null, run: function () {
        // (filled even if it's since been deleted: requests before the
        // deletion put to it)
        h.m.backend.set(im.id, im);
        var l = host.idb("scan", t.id, h.m.id, 0, null, 0, 0, true), keys = [];
        l.forEach(function (e) { keys.push([e[1], indexKeys(im, e[2])]); });
        var err = host.idb("fillIndex", t.id, h.m.id, im.id, keys);
        if (err) throw domErr(err, "Unable to add an index entry: the index is unique and a key is there twice.");
      } });
      pump(t);
      return ih.obj;
    },
    deleteIndex: function (name) {
      var h = st(this, "store");
      need(arguments.length, 1, "deleteIndex", "IDBObjectStore");
      name = str(name);
      var t = h.tx;
      if (t.mode !== "versionchange") throw domErr("InvalidStateError", "Indexes can only be deleted in a version change transaction.");
      liveStore(h);
      needActive(t);
      var im = indexMeta(h.m, name);
      if (!im) throw domErr("NotFoundError", "The specified index was not found.");
      host.idb("deleteIndex", t.id, h.m.id, im.id);
      h.m.indexes.delete(im.id);
      var sm = h.m;
      t.pending.push({ req: null, run: function () { sm.backend.delete(im.id); } });
      pump(t);
      var ih = h.indexes.get(name);
      if (ih) {
        ih.deleted = true;
        h.indexes.delete(name);
      }
    }
  });

  // --------------------------------------------------------- indexes --
  function indexHandle(h, im) {
    var ih = { kind: "index", store: h, m: im, name: im.name, deleted: false, kp: undefined };
    make(IDBIndex.prototype, ih);
    h.indexes.set(im.name, ih);
    h.allIndexes.push(ih);
    return ih;
  }
  function liveIndex(ih) {
    if (ih.deleted || ih.store.deleted) throw domErr("InvalidStateError", "The index or its object store has been deleted.");
  }
  readMethods(IDBIndex, "index", "IDBIndex", liveIndex, function (ih) { return ih.store; }, function (ih) { return ih.m.id; });
  attrs(IDBIndex, {
    name: [function () { return st(this, "index").name; }, function (v) {
      var ih = st(this, "index");
      var name = str(v), h = ih.store, t = h.tx;
      if (t.mode !== "versionchange") throw domErr("InvalidStateError", "The index can only be renamed in a version change transaction.");
      liveIndex(ih);
      needActive(t);
      if (ih.name === name) return;
      if (indexMeta(h.m, name)) throw domErr("ConstraintError", "An index with the specified name already exists.");
      host.idb("renameIndex", t.id, h.m.id, ih.m.id, name);
      h.indexes.delete(ih.name);
      ih.m.name = ih.name = name;
      h.indexes.set(name, ih);
    }],
    objectStore: function () { return st(this, "index").store.obj; },
    keyPath: function () { return keyPathValue(st(this, "index")); },
    multiEntry: function () { return st(this, "index").m.multiEntry; },
    unique: function () { return st(this, "index").m.unique; }
  });

  // --------------------------------------------------------- cursors --
  function newCursor(src, h, dir, range, withValue) {
    var c = { kind: "cursor", src: src, store: h, index: src.kind === "index" ? src : null, tx: h.tx, dir: dir, range: range,
      withValue: withValue, pos: null, osPos: null, key: null, pk: null, value: undefined, gotValue: false, keyCache: undefined, pkCache: undefined };
    make(withValue ? IDBCursorWithValue.prototype : IDBCursor.prototype, c);
    c.request = newRequest(src, h.tx);
    return c;
  }
  function liveCursor(c) {
    if (c.store.deleted || c.index && c.index.deleted) throw domErr("InvalidStateError", "The cursor's source or object store has been deleted.");
  }
  // iterateOp moves c on: to key (and primary key), or count steps.
  function iterateOp(c, key, pk, count) {
    return function () {
      var r = host.idb("iterate", c.tx.id, c.store.m.id, c.index ? c.index.m.id : 0, rangeArg(c.range), c.dir,
        c.pos || "", c.osPos || "", key || "", pk || "", count, c.withValue);
      c.keyCache = c.pkCache = undefined;
      if (!r || !r.length) {
        c.key = c.pk = null;
        c.value = undefined;
        return null;
      }
      var e = r[0];
      c.pos = c.key = e[0];
      c.osPos = c.pk = e[1];
      c.value = e[2];
      c.gotValue = true;
      return c.obj;
    };
  }
  function again(c, op) {
    c.gotValue = false;
    var r = c.request;
    r.done = false;
    request(c.tx, c.src, op, r);
  }
  attrs(IDBCursor, {
    source: function () { return st(this, "cursor").src.obj; },
    direction: function () { return directions[st(this, "cursor").dir]; },
    key: function () {
      var c = st(this, "cursor");
      if (c.keyCache === undefined && c.key !== null) c.keyCache = dec(c.key);
      return c.key === null ? undefined : c.keyCache;
    },
    primaryKey: function () {
      var c = st(this, "cursor");
      if (c.pkCache === undefined && c.pk !== null) c.pkCache = dec(c.pk);
      return c.pk === null ? undefined : c.pkCache;
    },
    request: function () { return st(this, "cursor").request.obj; }
  });
  attrs(IDBCursorWithValue, {
    value: function () {
      var c = st(this, "cursor");
      if (!c.withValue) throw illegal();
      return c.value;
    }
  });
  methods(IDBCursor.prototype, {
    advance: function (count) {
      var c = st(this, "cursor");
      need(arguments.length, 1, "advance", "IDBCursor");
      count = enforceRange(count, 4294967295, "Value");
      if (count === 0) throw new TypeError("Failed to execute 'advance' on 'IDBCursor': A count argument with value 0 (zero) was supplied, must be greater than 0.");
      needActive(c.tx);
      liveCursor(c);
      if (!c.gotValue) throw domErr("InvalidStateError", "The cursor is being iterated or has iterated past its end.");
      again(c, iterateOp(c, null, null, count));
    },
    continue: function () {
      var c = st(this, "cursor");
      needActive(c.tx);
      liveCursor(c);
      if (!c.gotValue) throw domErr("InvalidStateError", "The cursor is being iterated or has iterated past its end.");
      var k = null, key = arguments[0];
      if (key !== undefined) {
        k = keyOf(key);
        var fwd = c.dir < 2;
        if (fwd ? k <= c.pos : k >= c.pos) throw domErr("DataError", "The parameter is less than or equal to this cursor's position.");
      }
      again(c, iterateOp(c, k, null, 1));
    },
    continuePrimaryKey: function (key, primaryKey) {
      var c = st(this, "cursor");
      need(arguments.length, 2, "continuePrimaryKey", "IDBCursor");
      needActive(c.tx);
      liveCursor(c);
      if (!c.index) throw domErr("InvalidAccessError", "The cursor's source is not an index.");
      if (c.dir !== 0 && c.dir !== 2) throw domErr("InvalidAccessError", "The cursor's direction is not 'next' or 'prev'.");
      if (!c.gotValue) throw domErr("InvalidStateError", "The cursor is being iterated or has iterated past its end.");
      var k = keyOf(key), pk = keyOf(primaryKey);
      if (c.dir === 0 ? k < c.pos || k === c.pos && pk <= c.osPos : k > c.pos || k === c.pos && pk >= c.osPos)
        throw domErr("DataError", "The parameters are not beyond this cursor's position.");
      again(c, iterateOp(c, k, pk, 1));
    },
    update: function (value) {
      var c = st(this, "cursor");
      need(arguments.length, 1, "update", "IDBCursor");
      var t = c.tx;
      needActive(t);
      if (t.mode === "readonly") throw domErr("ReadOnlyError", "The transaction is read-only.");
      liveCursor(c);
      if (!c.gotValue) throw domErr("InvalidStateError", "The cursor is being iterated or has iterated past its end.");
      if (!c.withValue) throw domErr("InvalidStateError", "The cursor is a key cursor.");
      var cl = clone(t, value), sm = c.store.m;
      if (sm.keyPath !== null) {
        var x = extract(cl, sm.keyPath);
        if (x === FAIL || x === null || x !== c.pk) throw domErr("DataError", "The effective object store of this cursor uses in-line keys and evaluating the key path of the value parameter results in a different value than the cursor's effective key.");
      }
      var r = newRequest(c, t);
      return request(t, c, putOp(t, c.store, c.pk, cl, false), r);
    },
    delete: function () {
      var c = st(this, "cursor"), t = c.tx;
      needActive(t);
      if (t.mode === "readonly") throw domErr("ReadOnlyError", "The transaction is read-only.");
      liveCursor(c);
      if (!c.gotValue) throw domErr("InvalidStateError", "The cursor is being iterated or has iterated past its end.");
      if (!c.withValue) throw domErr("InvalidStateError", "The cursor is a key cursor.");
      var pk = c.pk, h = c.store;
      return request(t, c, function () { host.idb("deleteRange", t.id, h.m.id, [pk, pk, false, false]); return undefined; }, newRequest(c, t));
    }
  });
})(globalThis);
