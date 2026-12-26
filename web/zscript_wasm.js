// WebAssembly's JS API (the namespace, Module, Instance, Memory, Global,
// Table and the errors), as Chrome has it, over the engine's operations
// (zscriptwasm.go): modules compile and run on wazero. Run after the
// interfaces, in windows and workers.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  var Promise = g.Promise, TypeError = g.TypeError, RangeError = g.RangeError;

  function def(o, name, v, enumerable) {
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: !!enumerable });
  }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function iface(ns, name, C, length) {
    Object.defineProperty(C, "name", { value: name });
    Object.defineProperty(C, "length", { value: length });
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: "WebAssembly." + name, configurable: true });
    Object.defineProperty(C, "prototype", { writable: false, enumerable: false, configurable: false });
    def(ns, name, C);
  }
  function need(n, want, what) {
    if (n < want) throw new TypeError(what + ": Argument " + (n) + " must be present");
  }
  function isObject(v) { return v !== null && (typeof v === "object" || typeof v === "function"); }
  function enforce(v, what, name) {
    // [EnforceRange] unsigned long
    var n = +v;
    if (!isFinite(n)) throw new TypeError(what + ": " + name + " must be convertible to a valid number");
    n = Math.trunc(n);
    if (n < 0 || n > 0xffffffff) throw new TypeError(what + ": " + name + " must be in the unsigned long range");
    return n;
  }
  // limit is a descriptor's initial (or minimum: not both) size.
  function limit(d, what, upper) {
    var initial = d.initial;
    if (initial !== undefined) initial = enforce(initial, what, "Property 'initial'");
    var minimum = d.minimum;
    if (minimum !== undefined) {
      if (initial !== undefined) throw new TypeError(what + ": The properties 'initial' and 'minimum' are not allowed at the same time");
      initial = enforce(minimum, what, "Property 'minimum'");
    }
    if (initial === undefined) throw new TypeError(what + ": Property 'initial' is required");
    if (initial > upper) throw new RangeError(what + ": Property 'initial': value " + initial + " is above the upper bound " + upper);
    return initial;
  }
  function brand(o, kind, what) {
    if (host.wasmKind(o) !== kind) throw new TypeError(what + ": Receiver is not a WebAssembly." + kind[0].toUpperCase() + kind.slice(1));
  }

  var WA = {};
  Object.defineProperty(WA, Symbol.toStringTag, { value: "WebAssembly", configurable: true });

  // ----------------------------------------------------------- errors --
  function errorClass(name) {
    var C = { [name]: function (message, options) {
      if (!new.target) return new C(message, options);
      var e = Reflect.construct(Error, arguments, new.target);
      return e;
    } }[name];
    Object.setPrototypeOf(C, Error);
    C.prototype = Object.create(Error.prototype, {
      constructor: { value: C, writable: true, configurable: true },
      name: { value: name, writable: true, configurable: true },
      message: { value: "", writable: true, configurable: true }
    });
    Object.defineProperty(C, "prototype", { writable: false });
    def(WA, name, C);
    return C;
  }
  var CompileError = errorClass("CompileError"), LinkError = errorClass("LinkError"), RuntimeError = errorClass("RuntimeError");

  // ----------------------------------------------------------- Module --
  function Module(bytes) {
    if (!new.target) throw new TypeError("WebAssembly.Module must be invoked with 'new'");
    need(arguments.length, 1, "WebAssembly.Module()");
    host.wasmCompile(this, bytes, "WebAssembly.Module()");
  }
  iface(WA, "Module", Module, 1);
  def(Module, "imports", function imports(module) {
    if (host.wasmKind(module) !== "module") throw new TypeError("WebAssembly.Module.imports(): Argument 0 must be a WebAssembly.Module");
    return host.wasmImports(module);
  });
  def(Module, "exports", function exports(module) {
    if (host.wasmKind(module) !== "module") throw new TypeError("WebAssembly.Module.exports(): Argument 0 must be a WebAssembly.Module");
    return host.wasmExports(module);
  });
  def(Module, "customSections", function customSections(module, sectionName) {
    if (host.wasmKind(module) !== "module") throw new TypeError("WebAssembly.Module.customSections(): Argument 0 must be a WebAssembly.Module");
    if (arguments.length < 2) throw new TypeError("WebAssembly.Module.customSections(): Argument 1 is required");
    var name = String(sectionName);
    return host.wasmCustomSections(module).filter(function (s) { return s[0] === name; }).map(function (s) { return s[1]; });
  });

  // --------------------------------------------------------- Instance --
  var $exports = new WeakMap();
  function makeInstance(module, importObject, what, proto) {
    var exports = host.wasmInstantiate(module, importObject, what);
    Object.freeze(exports);
    var inst = Object.create(proto || Instance.prototype);
    $exports.set(inst, exports);
    return inst;
  }
  function Instance(module, importObject) {
    if (!new.target) throw new TypeError("WebAssembly.Instance must be invoked with 'new'");
    if (host.wasmKind(module) !== "module") throw new TypeError("WebAssembly.Instance(): Argument 0 must be a WebAssembly.Module");
    if (importObject !== undefined && !isObject(importObject)) throw new TypeError("WebAssembly.Instance(): Argument 1 must be an object");
    var proto = isObject(new.target.prototype) ? new.target.prototype : Instance.prototype;
    return makeInstance(module, importObject, "WebAssembly.Instance()", proto);
  }
  iface(WA, "Instance", Instance, 1);
  acc(Instance.prototype, "exports", function () {
    var e = $exports.get(this);
    if (!e) throw new TypeError("Receiver is not a WebAssembly.Instance");
    return e;
  });

  // ----------------------------------------------------------- Memory --
  function Memory(descriptor) {
    if (!new.target) throw new TypeError("WebAssembly.Memory must be invoked with 'new'");
    var what = "WebAssembly.Memory()";
    if (!isObject(descriptor)) throw new TypeError(what + ": Argument 0 must be a memory descriptor");
    var initial = limit(descriptor, what, 65536);
    var max = -1, maximum = descriptor.maximum;
    if (maximum !== undefined) {
      max = enforce(maximum, what, "Property 'maximum'");
      if (max > 65536) throw new RangeError(what + ": Property 'maximum': value " + max + " is above the upper bound 65536");
      if (max < initial) throw new RangeError(what + ": Property 'maximum': value " + max + " is below the lower bound " + initial);
    }
    var shared = !!descriptor.shared;
    if (shared && max < 0) throw new TypeError(what + ": If shared is true, maximum property should be defined.");
    host.wasmMemNew(this, initial, max, shared);
    if (new.target !== Memory && isObject(new.target.prototype)) Object.setPrototypeOf(this, new.target.prototype);
  }
  iface(WA, "Memory", Memory, 1);
  def(Memory.prototype, "grow", function grow(delta) {
    brand(this, "memory", "WebAssembly.Memory.grow()");
    need(arguments.length, 1, "WebAssembly.Memory.grow()");
    var d = enforce(delta, "WebAssembly.Memory.grow()", "Argument 0");
    var old = host.wasmMemGrow(this, d);
    if (old < 0) throw new RangeError("WebAssembly.Memory.grow(): Maximum memory size exceeded");
    return old;
  }, true);
  acc(Memory.prototype, "buffer", function () {
    brand(this, "memory", "WebAssembly.Memory.buffer");
    return host.wasmMemBuffer(this);
  });
  def(Memory.prototype, "toFixedLengthBuffer", function toFixedLengthBuffer() {
    brand(this, "memory", "WebAssembly.Memory.toFixedLengthBuffer()");
    host.wasmMemResizable(this, false);
    return host.wasmMemBuffer(this);
  }, true);
  def(Memory.prototype, "toResizableBuffer", function toResizableBuffer() {
    brand(this, "memory", "WebAssembly.Memory.toResizableBuffer()");
    if (host.wasmMemShape(this)[1] < 0) throw new TypeError("WebAssembly.Memory.toResizableBuffer(): Memory must have a maximum");
    host.wasmMemResizable(this, true);
    return host.wasmMemBuffer(this);
  }, true);
  def(Memory.prototype, "type", function type() {
    brand(this, "memory", "WebAssembly.Memory.type()");
    var s = host.wasmMemShape(this), t = { minimum: s[0] };
    if (s[1] >= 0) t.maximum = s[1];
    t.shared = s[2];
    return t;
  }, true);

  // ----------------------------------------------------------- Global --
  var types = ["i32", "i64", "f32", "f64", "v128", "externref", "anyfunc", "funcref"];
  function Global(descriptor, v) {
    if (!new.target) throw new TypeError("WebAssembly.Global must be invoked with 'new'");
    var what = "WebAssembly.Global()";
    if (!isObject(descriptor)) throw new TypeError(what + ": Argument 0 must be a global descriptor");
    var mutable = !!descriptor.mutable;
    var type = String(descriptor.value);
    if (types.indexOf(type) < 0 || type === "v128") throw new TypeError(what + ": Descriptor property 'value' must be a WebAssembly type");
    if (v === undefined && type !== "externref") v = undefined;
    host.wasmGlobalNew(this, type, mutable, v);
    if (new.target !== Global && isObject(new.target.prototype)) Object.setPrototypeOf(this, new.target.prototype);
  }
  iface(WA, "Global", Global, 1);
  def(Global.prototype, "type", function type() {
    brand(this, "global", "WebAssembly.Global.type()");
    var t = host.wasmGlobalType(this);
    return { mutable: host.wasmGlobalMutable(this), value: t === "anyfunc" ? "funcref" : t };
  }, true);
  def(Global.prototype, "valueOf", function valueOf() {
    brand(this, "global", "WebAssembly.Global.valueOf()");
    return host.wasmGlobalGet(this);
  }, true);
  acc(Global.prototype, "value", function () {
    brand(this, "global", "get WebAssembly.Global.value");
    return host.wasmGlobalGet(this);
  }, function (v) {
    brand(this, "global", "set WebAssembly.Global.value");
    host.wasmGlobalSet(this, v, "set WebAssembly.Global.value)"); // (sic: V8's)
  });

  // ------------------------------------------------------------ Table --
  function Table(descriptor, value) {
    if (!new.target) throw new TypeError("WebAssembly.Table must be invoked with 'new'");
    var what = "WebAssembly.Table()";
    if (!isObject(descriptor)) throw new TypeError(what + ": Argument 0 must be a table descriptor");
    var element = String(descriptor.element);
    if (element !== "anyfunc" && element !== "funcref" && element !== "externref") throw new TypeError(what + ": Descriptor property 'element' must be a WebAssembly reference type");
    var initial = limit(descriptor, what, 10000000);
    var max = -1, maximum = descriptor.maximum;
    if (maximum !== undefined) {
      max = enforce(maximum, what, "Property 'maximum'");
      if (max < initial) throw new RangeError(what + ": Property 'maximum': value " + max + " is below the lower bound " + initial);
    }
    host.wasmTableNew(this, element, initial, max);
    if (arguments.length < 2) value = element === "externref" ? undefined : null;
    if (value !== null) {
      for (var i = 0; i < initial; i++) host.wasmTableSet(this, i, value);
    }
    if (new.target !== Table && isObject(new.target.prototype)) Object.setPrototypeOf(this, new.target.prototype);
  }
  iface(WA, "Table", Table, 1);
  acc(Table.prototype, "length", function () {
    brand(this, "table", "WebAssembly.Table.length");
    return host.wasmTableLength(this);
  });
  def(Table.prototype, "get", function get(index) {
    brand(this, "table", "WebAssembly.Table.get()");
    need(arguments.length, 1, "WebAssembly.Table.get()");
    var i = enforce(index, "WebAssembly.Table.get()", "Argument 0");
    if (i >= host.wasmTableLength(this)) throw new RangeError("WebAssembly.Table.get(): invalid address " + i + " in " + host.wasmTableElement(this).replace("anyfunc", "funcref") + " table of size " + host.wasmTableLength(this));
    return host.wasmTableGet(this, i);
  }, true);
  def(Table.prototype, "set", function set(index) {
    var value = arguments[1];
    brand(this, "table", "WebAssembly.Table.set()");
    need(arguments.length, 1, "WebAssembly.Table.set()");
    var i = enforce(index, "WebAssembly.Table.set()", "Argument 0");
    if (arguments.length < 2) value = host.wasmTableElement(this) === "externref" ? undefined : null;
    if (!host.wasmTableSet(this, i, value)) throw new RangeError("WebAssembly.Table.set(): invalid address " + i + " in " + host.wasmTableElement(this).replace("anyfunc", "funcref") + " table of size " + host.wasmTableLength(this));
  }, true);
  def(Table.prototype, "grow", function grow(delta) {
    var value = arguments[1];
    brand(this, "table", "WebAssembly.Table.grow()");
    need(arguments.length, 1, "WebAssembly.Table.grow()");
    var d = enforce(delta, "WebAssembly.Table.grow()", "Argument 0");
    if (arguments.length < 2) value = host.wasmTableElement(this) === "externref" ? undefined : null;
    var old = host.wasmTableGrow(this, d, value);
    if (old < 0) throw new RangeError("WebAssembly.Table.grow(): failed to grow table by " + d);
    return old;
  }, true);
  def(Table.prototype, "type", function type() {
    brand(this, "table", "WebAssembly.Table.type()");
    var s = host.wasmTableShape(this), t = { minimum: s[0] };
    if (s[1] >= 0) t.maximum = s[1];
    t.element = host.wasmTableElement(this).replace("anyfunc", "funcref");
    return t;
  }, true);

  // --------------------------------------------------------------- Tag --
  function Tag(type) {
    if (!new.target) throw new TypeError("WebAssembly.Tag(): WebAssembly.Tag must be invoked with 'new'");
    var what = "WebAssembly.Tag(): Argument 0 ";
    if (!isObject(type)) throw new TypeError(what + "must be a tag type");
    var params = type.parameters;
    if (!isObject(params)) throw new TypeError(what + "must be a tag type with 'parameters'");
    var n = enforce(params.length, "WebAssembly.Tag()", "'parameters' length");
    if (n > 1000) throw new TypeError(what + "contains too many parameters");
    var list = [];
    for (var i = 0; i < n; i++) {
      var t = String(params[i]);
      if (types.indexOf(t) < 0 && t !== "exnref") throw new TypeError(what + "parameter type at index #" + i + " must be a value type");
      list.push(t);
    }
    host.wasmTagNew(this, list);
  }
  iface(WA, "Tag", Tag, 1);

  // --------------------------------------------------------- Exception --
  function Exception(tag, values) {
    var what = "WebAssembly.Exception(): ";
    if (!new.target) throw new TypeError(what + "WebAssembly.Exception must be invoked with 'new'");
    if (host.wasmKind(tag) !== "tag") throw new TypeError(what + "Argument 0 must be a WebAssembly tag");
    if (host.wasmIsJSTag(tag)) throw new TypeError(what + "Argument 0 cannot be WebAssembly.JSTag");
    if (!isObject(values)) throw new TypeError(what + "Exception values must be an iterable object");
    if (enforce(values.length, "WebAssembly.Exception()", "Exception values length") !== host.wasmExcArity(tag)) throw new TypeError(what + "Number of exception values does not match signature length");
    host.wasmExcNew(this, tag, values);
    var options = arguments[2];
    if (options !== undefined) {
      if (!isObject(options)) throw new TypeError(what + "Argument 2 is not an object");
      if (options.traceStack) {
        var stack = new Error().stack;
        Object.defineProperty(this, "stack", { get: function () { return stack; }, set: undefined, enumerable: false, configurable: true });
      }
    }
  }
  iface(WA, "Exception", Exception, 2);
  function exception(o, what) {
    if (host.wasmKind(o) !== "exception") throw new TypeError(what + ": Receiver is not a WebAssembly.Exception");
  }
  function tagArg(tag, what) {
    if (host.wasmKind(tag) !== "tag") throw new TypeError(what + ": Argument 0 must be a WebAssembly.Tag");
  }
  def(Exception.prototype, "getArg", function getArg(tag, index) {
    var what = "WebAssembly.Exception.getArg()";
    exception(this, what);
    tagArg(tag, what);
    var n = +index;
    if (!isFinite(n)) throw new TypeError(what + ": Index must be convertible to a valid number");
    n = Math.trunc(n);
    if (n < 0) throw new TypeError(what + ": Index must be non-negative");
    if (n > 0xffffffff) throw new TypeError(what + ": Index must be in the unsigned long range");
    if (!host.wasmExcIs(this, tag)) throw new TypeError(what + ": First argument does not match the exception tag");
    if (n >= host.wasmExcArity(tag)) throw new RangeError(what + ": Index out of range");
    return host.wasmExcArg(this, tag, n);
  }, true);
  def(Exception.prototype, "is", function is(tag) {
    var what = "WebAssembly.Exception.is()";
    exception(this, what);
    tagArg(tag, what);
    return host.wasmExcIs(this, tag);
  }, true);
  acc(Exception.prototype, "stack", function () { return undefined; });

  host.wasmSetup({ Tag: Tag, Exception: Exception, CompileError: CompileError, LinkError: LinkError, RuntimeError: RuntimeError,
    Module: Module, Memory: Memory, Global: Global, Table: Table });
  Object.defineProperty(WA, "JSTag", { value: host.wasmJSTag(), writable: false, enumerable: false, configurable: true });

  // ------------------------------------------------- the namespace's own --
  def(WA, "validate", function validate(bytes) {
    need(arguments.length, 1, "WebAssembly.validate()");
    return host.wasmValidate(bytes);
  }, true);
  // compileAsync is a promise of a module compiled from bytes.
  function compileAsync(bytes, what) {
    return new Promise(function (resolve, reject) {
      var m = Object.create(Module.prototype);
      host.wasmCompileAsync(m, bytes, what, function (err) {
        if (err) reject(err); else resolve(m);
      });
    });
  }
  def(WA, "compile", function compile(bytes) {
    try {
      need(arguments.length, 1, "WebAssembly.compile()");
      return compileAsync(bytes, "WebAssembly.compile()");
    } catch (e) {
      return Promise.reject(e);
    }
  }, true);
  function instantiateLater(module, importObject, what) {
    return new Promise(function (resolve) {
      // (the instance is made in a task, as the spec has it)
      resolve();
    }).then(function () {
      return makeInstance(module, importObject, what);
    });
  }
  def(WA, "instantiate", function instantiate(source) {
    var importObject = arguments[1];
    var what = "WebAssembly.instantiate()";
    try {
      need(arguments.length, 1, what);
      if (importObject !== undefined && !isObject(importObject)) throw new TypeError(what + ": Argument 1 must be an object");
      if (host.wasmKind(source) === "module") return Promise.resolve(makeInstance(source, importObject, what));
      return compileAsync(source, what).then(function (module) {
        return instantiateLater(module, importObject, what).then(function (instance) {
          return { module: module, instance: instance };
        });
      });
    } catch (e) {
      return Promise.reject(e);
    }
  }, true);
  // bytesOf is a promise of a Response's body, if it's a module's.
  function bytesOf(source, what) {
    return Promise.resolve(source).then(function (r) {
      if (!(r instanceof g.Response)) throw new TypeError(what + ": Argument 0 must be provided and must be a Response");
      var type = (r.headers.get("content-type") || "").split(";")[0].trim().toLowerCase();
      if (type !== "application/wasm") throw new TypeError(what + ": Incorrect response MIME type. Expected 'application/wasm'.");
      if (!r.ok) throw new TypeError(what + ": HTTP status code is not ok");
      if (r.bodyUsed) throw new TypeError(what + ": Response body has already been used");
      return r.arrayBuffer();
    });
  }
  if (typeof g.Response === "function") {
    def(WA, "compileStreaming", function compileStreaming(source) {
      var what = "Failed to execute 'compile' on 'WebAssembly'";
      return bytesOf(source, what).then(function (b) { return compileAsync(b, what); });
    }, true);
    def(WA, "instantiateStreaming", function instantiateStreaming(source, importObject) {
      var what = "Failed to execute 'compile' on 'WebAssembly'";
      try {
        if (importObject !== undefined && !isObject(importObject)) throw new TypeError(what + ": Argument 1 must be an object");
      } catch (e) {
        return Promise.reject(e);
      }
      return bytesOf(source, what).then(function (b) { return compileAsync(b, what); }).then(function (module) {
        return instantiateLater(module, importObject, what).then(function (instance) {
          return { module: module, instance: instance };
        });
      });
    }, true);
  }

  // (in the order Chrome has them)
  ["compile", "validate", "instantiate", "Module", "Instance", "Table", "Memory", "Global", "Tag", "JSTag", "Exception",
    "CompileError", "LinkError", "RuntimeError", "compileStreaming", "instantiateStreaming"].forEach(function (name) {
    var d = Object.getOwnPropertyDescriptor(WA, name);
    if (!d) return;
    delete WA[name];
    Object.defineProperty(WA, name, d);
  });
  def(g, "WebAssembly", WA);
})(globalThis);
