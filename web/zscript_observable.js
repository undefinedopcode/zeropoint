// Observable (WICG's Observable): what's subscribed to, its operators,
// and EventTarget's when(). In windows and workers alike.
(function () {
  "use strict";
  var g = globalThis, host = g.__host, abort = host.abort, P = Promise;
  var $$ob = host.priv("observable"), $$sb = host.priv("subscriber"), $$make = host.priv("observable realm");
  var reportError = g.reportError, listen = g.EventTarget.prototype.addEventListener;

  // gone: this window's document isn't there to act for any more.
  function gone() { return host.swGone(); }
  function report(e) { if (!gone()) reportError.call(g, e); }
  function invoke(f, args) { try { f.apply(undefined, args); } catch (e) { report(e); } }

  // ------------------------------------------------------- subscriptions --
  // A subscription (the Subscriber's state): who's told (observers, each
  // {next, error, complete}, which don't throw), what's done at its end,
  // and the signal that then aborts.
  function next(st, v) {
    if (!st.active || gone()) return;
    st.observers.slice().forEach(function (o) { o.next(v); });
  }
  function error(st, e) {
    if (!st.active) { report(e); return; }
    if (gone()) return;
    close(st, e);
    st.observers.slice().forEach(function (o) { o.error(e); });
  }
  function complete(st) {
    if (!st.active || gone()) return;
    close(st);
    st.observers.slice().forEach(function (o) { o.complete(); });
  }
  function teardown(st, f) {
    if (gone()) return;
    if (st.active) st.teardowns.push(f);
    else invoke(f, []);
  }
  function close(st, reason) {
    if (!st.active) return;
    st.active = false;
    st.offs.forEach(function (off) { off(); });
    st.offs = [];
    abort.signal(st.sig, reason);
    while (st.teardowns.length) {
      if (gone()) return;
      invoke(st.teardowns.pop(), []);
    }
  }
  function reasonOf(sig) { return abort.of(sig).reason; }
  function aborted(sig) { return abort.of(sig).aborted; }

  // subscribe has observer o told of what ob emits, till signal sig (if
  // there's one) aborts.
  function subscribe(ob, o, sig) {
    if (gone()) return;
    function without() { var i = st.observers.indexOf(o); if (i >= 0) st.observers.splice(i, 1); }
    function follow() {
      st.offs.push(abort.on(sig, function () {
        if (!st.active) return;
        without();
        if (!st.observers.length) close(st, reasonOf(sig));
      }));
    }
    var st = ob.sub;
    if (st && st.active) {
      st.observers.push(o);
      if (sig) { if (aborted(sig)) without(); else follow(); }
      return;
    }
    st = { active: true, observers: [o], teardowns: [], offs: [], sig: abort.make() };
    ob.sub = st;
    if (sig) { if (aborted(sig)) close(st, reasonOf(sig)); else follow(); }
    if (ob.native) { ob.native(st); return; }
    var s = Object.create(Subscriber.prototype);
    s[$$sb] = st;
    try { ob.callback.call(undefined, s); } catch (e) { error(st, e); }
  }
  function make(native) {
    var o = Object.create(Observable.prototype);
    o[$$ob] = { native: native, callback: null, sub: null };
    return o;
  }
  g[$$make] = make;

  // ---------------------------------------------------------- arguments --
  function fail(C, m, why) { return new TypeError("Failed to execute '" + m + "' on '" + C + "': " + why); }
  function need(args, n, C, m) {
    if (args.length < n) throw fail(C, m, n + " argument" + (n > 1 ? "s" : "") + " required, but only " + args.length + " present.");
  }
  function self(o) {
    var st = o !== null && typeof o === "object" ? o[$$ob] : undefined;
    if (!st) throw new TypeError("Illegal invocation");
    return st;
  }
  function sub(o) {
    var st = o !== null && typeof o === "object" ? o[$$sb] : undefined;
    if (!st) throw new TypeError("Illegal invocation");
    return st;
  }
  function func(f, C, m) {
    if (typeof f !== "function") throw fail(C, m, "parameter 1 is not of type 'Function'.");
    return f;
  }
  // signalIn is SubscribeOptions' signal (null: none).
  function signalIn(o, m) {
    if (o === undefined || o === null) return null;
    if (typeof o !== "object" && typeof o !== "function") throw fail("Observable", m, "The provided value is not of type 'SubscribeOptions'.");
    var s = o.signal;
    if (s === undefined) return null;
    if (!abort.of(s)) throw fail("Observable", m, "Failed to read the 'signal' property from 'SubscribeOptions': Failed to convert value to 'AbortSignal'.");
    return s;
  }
  // callbacks is a function (next's), or a dictionary of functions.
  function callbacks(o, names, W, m) {
    var out = {};
    if (typeof o === "function") { out.next = o; return out; }
    if (o === undefined || o === null) return out;
    if (typeof o !== "object") throw fail("Observable", m, "The provided value is not of type '(ObservableSubscriptionCallback or " + W + ")'.");
    names.forEach(function (k) {
      var f = o[k];
      if (f === undefined) return;
      if (typeof f !== "function") throw fail("Observable", m, "Failed to read the '" + k + "' property from '" + W + "': The provided value is not a function.");
      out[k] = f;
    });
    return out;
  }
  function count(v) { // an unsigned long long
    v = Math.trunc(Number(v));
    if (v !== v || v === Infinity || v === -Infinity) return 0;
    var m = v % 18446744073709551616;
    return m < 0 ? m + 18446744073709551616 : m + 0;
  }

  // --------------------------------------------------------- conversions --
  function method(v, k) {
    var f = v[k];
    if (f === undefined || f === null) return undefined;
    if (typeof f !== "function") throw new TypeError("Failed to convert value to 'Observable': its iterator method is not a function.");
    return f;
  }
  function isObject(v) { return v !== null && typeof v === "object" || typeof v === "function"; }
  function iterator(f, v, late) {
    if (typeof f !== "function") throw new TypeError("The value is not iterable.");
    var it = f.call(v);
    if (!isObject(it)) throw new TypeError("The iterator is not an object.");
    // (an async one's next failing to be had is its first step's failure)
    try { return { it: it, next: it.next, done: false }; } catch (e) {
      if (!late) throw e;
      return { it: it, next: function () { throw e; }, done: false };
    }
  }
  // from is value as an Observable; it throws if it can't be one.
  function from(value) {
    if (!isObject(value)) throw new TypeError("Failed to execute 'from' on 'Observable': Cannot convert value to an Observable.");
    if (value[$$ob]) return value;
    if (method(value, Symbol.asyncIterator)) return make(function (st) { fromAsync(st, value); });
    if (method(value, Symbol.iterator)) return make(function (st) { fromSync(st, value); });
    if (isPromise(value)) return make(function (st) {
      pThen.call(value, function (v) { next(st, v); complete(st); }, function (e) { error(st, e); });
    });
    throw new TypeError("Failed to execute 'from' on 'Observable': Cannot convert value to an Observable.");
  }
  var pThen = P.prototype.then, pResolve = P.resolve;
  function isPromise(v) { return host.isPromise(v); }
  function fromSync(st, value) {
    if (!st.active) return;
    var r;
    try { r = iterator(value[Symbol.iterator], value); } catch (e) { error(st, e); return; }
    if (!st.active) return;
    abort.on(st.sig, function () {
      if (r.done) return;
      r.done = true;
      // (what return() throws is whoever aborted's)
      var f = method(r.it, "return");
      if (f && !isObject(f.call(r.it))) throw new TypeError("The iterator's return() result is not an Object.");
    });
    while (st.active) {
      var v;
      try {
        var x = r.next.call(r.it);
        if (!isObject(x)) throw new TypeError("The iterator's result is not an object.");
        if (x.done) r.done = true;
        else v = x.value;
      } catch (e) { r.done = true; error(st, e); return; }
      if (r.done) { complete(st); return; }
      next(st, v);
    }
  }
  function fromAsync(st, value) {
    if (!st.active) return;
    var r;
    try {
      var f = method(value, Symbol.asyncIterator);
      r = iterator(f || value[Symbol.iterator], value, true);
    } catch (e) { error(st, e); return; }
    if (!st.active) return;
    abort.on(st.sig, function () {
      if (r.done) return;
      r.done = true;
      // (a promise of its own: what return() throws is an unhandled rejection)
      new P(function (res) {
        var f = method(r.it, "return");
        res(f ? f.call(r.it, reasonOf(st.sig)) : {});
      }).then(function (x) {
        if (!isObject(x)) throw new TypeError("The iterator's return() result is not an Object.");
      });
    });
    (function step() {
      if (!st.active) return;
      var p;
      try { p = pResolve.call(P, r.next.call(r.it)); } catch (e) { r.done = true; p = P.reject(e); }
      pThen.call(p, function (x) {
        if (!isObject(x)) { r.done = true; error(st, new TypeError("The iterator's result is not an object.")); return; }
        var v;
        try {
          if (x.done) r.done = true;
          else v = x.value;
        } catch (e) { r.done = true; error(st, e); return; }
        if (r.done) { complete(st); return; }
        next(st, v);
        step();
      }, function (e) { r.done = true; error(st, e); });
    })();
  }

  // ---------------------------------------------------------- interfaces --
  function Subscriber() { throw new TypeError("Illegal constructor"); }
  function Observable(callback) {
    if (new.target === undefined) throw new TypeError("Failed to construct 'Observable': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (!arguments.length) throw new TypeError("Failed to construct 'Observable': 1 argument required, but only 0 present.");
    if (typeof callback !== "function") throw new TypeError("Failed to construct 'Observable': parameter 1 is not of type 'Function'.");
    this[$$ob] = { native: null, callback: callback, sub: null };
  }
  function methods(o, ms) {
    Object.keys(ms).forEach(function (k) { Object.defineProperty(o, k, { value: ms[k], writable: true, enumerable: true, configurable: true }); });
  }
  methods(Subscriber.prototype, {
    next(value) { var st = sub(this); need(arguments, 1, "Subscriber", "next"); next(st, value); },
    error(error_) { var st = sub(this); need(arguments, 1, "Subscriber", "error"); error(st, error_); },
    complete() { complete(sub(this)); },
    addTeardown(teardown_) { var st = sub(this); need(arguments, 1, "Subscriber", "addTeardown"); teardown(st, func(teardown_, "Subscriber", "addTeardown")); },
  });
  Object.defineProperty(Subscriber.prototype, "active", { get: { ["get active"]: function () { return sub(this).active; } }["get active"], enumerable: true, configurable: true });
  Object.defineProperty(Subscriber.prototype, "signal", { get: { ["get signal"]: function () { return sub(this).sig; } }["get signal"], enumerable: true, configurable: true });

  function nothing() {}
  // pass is an observer that tells st all it's told, but for what's in o.
  function pass(st, o) {
    return {
      next: o && o.next || function (v) { next(st, v); },
      error: o && o.error || function (e) { error(st, e); },
      complete: o && o.complete || function () { complete(st); },
    };
  }
  // guard is f, whose throwing is st's error.
  function guard(st, f) { return function (v) { try { f(v); } catch (e) { error(st, e); } }; }

  function flat(what, start) {
    return { [what](mapper) {
      var ob = self(this);
      need(arguments, 1, "Observable", what);
      func(mapper, "Observable", what);
      return make(function (st) { start(ob, st, mapper); });
    } }[what];
  }
  methods(Observable.prototype, {
    subscribe(observer, options) {
      var ob = self(this), c = callbacks(observer, ["complete", "error", "next"], "SubscriptionObserver", "subscribe"), sig = signalIn(options, "subscribe");
      subscribe(ob, {
        next: c.next ? function (v) { invoke(c.next, [v]); } : nothing,
        error: c.error ? function (e) { invoke(c.error, [e]); } : report,
        complete: c.complete ? function () { invoke(c.complete, []); } : nothing,
      }, sig);
    },
    takeUntil(value) {
      var ob = self(this);
      need(arguments, 1, "Observable", "takeUntil");
      var notifier = self(from(value));
      return make(function (st) {
        function end() { complete(st); }
        subscribe(notifier, { next: end, error: end, complete: nothing }, st.sig);
        if (st.active) subscribe(ob, pass(st), st.sig);
      });
    },
    map: flat("map", function (ob, st, f) {
      var i = 0;
      subscribe(ob, pass(st, { next: function (v) {
        if (gone()) return;
        try { v = f.call(undefined, v, i); } catch (e) { error(st, e); return; }
        i++;
        next(st, v);
      } }), st.sig);
    }),
    filter: flat("filter", function (ob, st, f) {
      var i = 0;
      subscribe(ob, pass(st, { next: function (v) {
        var ok;
        if (gone()) return;
        try { ok = f.call(undefined, v, i); } catch (e) { error(st, e); return; }
        i++;
        if (ok) next(st, v);
      } }), st.sig);
    }),
    take(amount) {
      var ob = self(this);
      need(arguments, 1, "Observable", "take");
      amount = count(amount);
      return make(function (st) {
        var left = amount;
        if (left === 0) { complete(st); return; }
        subscribe(ob, pass(st, { next: function (v) {
          next(st, v);
          if (--left === 0) complete(st);
        } }), st.sig);
      });
    },
    drop(amount) {
      var ob = self(this);
      need(arguments, 1, "Observable", "drop");
      amount = count(amount);
      return make(function (st) {
        var left = amount;
        subscribe(ob, pass(st, { next: function (v) { if (left > 0) left--; else next(st, v); } }), st.sig);
      });
    },
    flatMap: flat("flatMap", function (ob, st, f) {
      var i = 0, ended = false, queue = [], busy = false;
      var one = guard(st, function (v) {
        var inner = self(from(f.call(undefined, v, i++)));
        subscribe(inner, pass(st, { complete: function () {
          if (queue.length) { one(queue.shift()); return; }
          busy = false;
          if (ended) complete(st);
        } }), st.sig);
      });
      subscribe(ob, pass(st, {
        next: function (v) { if (busy) queue.push(v); else { busy = true; one(v); } },
        complete: function () { ended = true; if (!busy && !queue.length) complete(st); },
      }), st.sig);
    }),
    switchMap: flat("switchMap", function (ob, st, f) {
      var i = 0, ended = false, active = null;
      var one = guard(st, function (v) {
        var mine = active, inner = self(from(f.call(undefined, v, i++)));
        subscribe(inner, pass(st, { complete: function () {
          if (ended) complete(st);
          else active = null;
        } }), abort.any([mine, st.sig]));
      });
      subscribe(ob, pass(st, {
        next: function (v) {
          if (active) abort.signal(active);
          active = abort.make();
          one(v);
        },
        complete: function () { ended = true; if (!active) complete(st); },
      }), st.sig);
    }),
    inspect(inspectorUnion) {
      var ob = self(this), c = callbacks(inspectorUnion, ["abort", "complete", "error", "next", "subscribe"], "ObservableInspector", "inspect");
      return make(function (st) {
        if (c.subscribe) try { c.subscribe.call(undefined); } catch (e) { error(st, e); return; }
        var off = c.abort ? abort.on(st.sig, function () { invoke(c.abort, [reasonOf(st.sig)]); }) : nothing;
        // tell calls one of them, then st's own f.
        function tell(cb, args, f) {
          if (cb) try { cb.apply(undefined, args); } catch (e) { off(); error(st, e); return; }
          f(st, args[0]);
        }
        subscribe(ob, {
          next: function (v) { tell(c.next, [v], next); },
          error: function (e) { off(); tell(c.error, [e], error); },
          complete: function () { off(); tell(c.complete, [], complete); },
        }, st.sig);
      });
    },
    catch: flat("catch", function (ob, st, f) {
      subscribe(ob, pass(st, { error: guard(st, function (e) {
        subscribe(self(from(f.call(undefined, e))), pass(st), st.sig);
      }) }), st.sig);
    }),
    finally(callback) {
      var ob = self(this);
      need(arguments, 1, "Observable", "finally");
      func(callback, "Observable", "finally");
      return make(function (st) {
        teardown(st, callback);
        subscribe(ob, pass(st), st.sig);
      });
    },
  });

  // promised is an operator whose answer's a promise: start(ob, sig, res,
  // rej, stop, ...) with the signal it's to subscribe with; res and rej
  // settle it, and stop unsubscribes. fn says its first argument's a
  // function; at is where its options are.
  // direct: it never stops by itself, so it subscribes with the signal it's
  // given.
  function promised(what, fn, at, length, start, direct) {
    var f = { [what](...args) {
      try {
        var ob = self(this);
        if (fn) { need(args, 1, "Observable", what); func(args[0], "Observable", what); }
        var given = signalIn(args[at], what);
      } catch (e) { return P.reject(e); }
      return new P(function (resolve, reject) {
        var own = abort.make(), sig = given ? direct ? given : abort.any([own, given]) : own;
        if (aborted(sig)) { reject(reasonOf(sig)); return; }
        abort.on(sig, function () { reject(reasonOf(sig)); });
        function end(settle) { return function (v) { settle(v); if (given && !direct) abort.drop(sig); }; }
        start(ob, sig, end(resolve), end(reject), function (why) { abort.signal(own, why); }, args);
      });
    } }[what];
    Object.defineProperty(f, "length", { value: length, configurable: true });
    return f;
  }
  // each is an observer whose values go to f(value, index); its throwing
  // ends it all.
  function each(f, rej, stop, step, done) {
    var i = 0;
    return {
      next: function (v) {
        var r;
        try { r = f.call(undefined, v, i); } catch (e) { rej(e); stop(e); return; }
        i++;
        step(r, v);
      },
      error: rej,
      complete: done,
    };
  }
  methods(Observable.prototype, {
    toArray: promised("toArray", false, 0, 0, function (ob, sig, res, rej) {
      var out = [];
      subscribe(ob, { next: function (v) { out.push(v); }, error: rej, complete: function () { res(out); } }, sig);
    }, true),
    forEach: promised("forEach", true, 1, 1, function (ob, sig, res, rej, stop, args) {
      subscribe(ob, each(args[0], rej, stop, nothing, function () { res(undefined); }), sig);
    }),
    every: promised("every", true, 1, 1, function (ob, sig, res, rej, stop, args) {
      subscribe(ob, each(args[0], rej, stop, function (ok) { if (!ok) { res(false); stop(); } }, function () { res(true); }), sig);
    }),
    first: promised("first", false, 0, 0, function (ob, sig, res, rej, stop) {
      subscribe(ob, { next: function (v) { res(v); stop(); }, error: rej, complete: function () { rej(new RangeError("No values in Observable")); } }, sig);
    }),
    last: promised("last", false, 0, 0, function (ob, sig, res, rej) {
      var has = false, last;
      subscribe(ob, { next: function (v) { has = true; last = v; }, error: rej,
        complete: function () { if (has) res(last); else rej(new RangeError("No values in Observable")); } }, sig);
    }, true),
    find: promised("find", true, 1, 1, function (ob, sig, res, rej, stop, args) {
      subscribe(ob, each(args[0], rej, stop, function (ok, v) { if (ok) { res(v); stop(); } }, function () { res(undefined); }), sig);
    }),
    some: promised("some", true, 1, 1, function (ob, sig, res, rej, stop, args) {
      subscribe(ob, each(args[0], rej, stop, function (ok) { if (ok) { res(true); stop(); } }, function () { res(false); }), sig);
    }),
    reduce: promised("reduce", true, 2, 1, function (ob, sig, res, rej, stop, args) {
      var has = args.length > 1, acc = args[1], i = 0;
      subscribe(ob, { next: function (v) {
        if (!has) { has = true; acc = v; i++; return; }
        try { acc = args[0].call(undefined, acc, v, i); } catch (e) { rej(e); stop(e); return; }
        i++;
      }, error: rej, complete: function () {
        if (has) res(acc); else rej(new TypeError("Reduce of empty Observable with no initial value"));
      } }, sig);
    }),
  });
  ["subscribe", "inspect"].forEach(function (k) { Object.defineProperty(Observable.prototype[k], "length", { value: 0, configurable: true }); });
  methods(Observable, { from(value) {
    need(arguments, 1, "Observable", "from");
    return from(value);
  } });

  // when: the events of a type at a target, in the target's own realm.
  methods(g.EventTarget.prototype, { when(type, options) {
    var t = this === undefined || this === null ? g : this;
    if (!(t instanceof g.EventTarget) && !host.isTarget(t)) throw new TypeError("Illegal invocation");
    need(arguments, 1, "EventTarget", "when");
    var mk = make;
    try { mk = t[$$make] || t.ownerDocument && t.ownerDocument.defaultView && t.ownerDocument.defaultView[$$make] || make; } catch (e) {}
    type = String(type);
    var o = {};
    if (options !== undefined && options !== null) {
      if (!isObject(options)) throw fail("EventTarget", "when", "The provided value is not of type 'ObservableEventListenerOptions'.");
      o.capture = !!options.capture;
      var passive = options.passive;
      if (passive !== undefined) o.passive = !!passive;
    }
    return mk(function (st) {
      if (!st.active) return;
      o.signal = st.sig;
      listen.call(t, type, function (ev) { next(st, ev); }, o);
    });
  } });

  [Subscriber, Observable].forEach(function (C) {
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    Object.defineProperty(C, "prototype", { writable: false });
    Object.defineProperty(g, C.name, { value: C, writable: true, configurable: true, enumerable: false });
  });
})();
