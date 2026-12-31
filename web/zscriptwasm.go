package web

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/tetratelabs/wazero/api"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/wasm"
)

// WebAssembly's JS API: zscript_wasm.js is its interfaces, these its
// operations, on a wasm.Store (wazero) per realm. Modules compile off
// the script's thread for the asynchronous calls; what's compiled is
// cached (wasmCacheDir). A module's memory is an ArrayBuffer over its
// bytes, detached when they move or grow. A call into a module counts
// against the script's time: the realm's interruption stops it.

//go:embed zscript_wasm.js
var scriptWasm string

// wasmState is a realm's WebAssembly.
type wasmState struct {
	s *wasm.Store
	// The interfaces' constructors (the script's), for errors and the
	// objects made here.
	compileErr, linkErr, runtimeErr   js.Value
	memProto, globalProto, tableProto *js.Object
	moduleProto, tagProto, excProto   *js.Object
	funcs                             map[any]*js.Object          // exported functions' objects
	mems                              map[*wasm.Memory]*js.Object // memories' objects
	tags                              map[any]*js.Object          // tags' objects
	jsTag                             *wasm.Tag                   // JSTag, once a script uses it
	refs                              []js.Value                  // externref values (index+1)
	types                             []wasm.FuncType             // every type the realm's modules have (Table.get)
	// tableRet is the stack a table's function's call gave its results
	// on (wasmTableFunc).
	tableRet []uint64
}

var (
	wasmSlot     = js.NewSlotKey("wasm")
	wasmFuncSlot = js.NewSlotKey("wasm function")
	wasmTrapSlot = js.NewSlotKey("wasm trap") // an error for a trap: no module catches it
)

// wasmBuffer is a Memory's ArrayBuffer, while it's current.
type wasmMemObj struct {
	m   *wasm.Memory
	buf *js.Object
	// resizable: buf is a resizable one, which stays as the memory grows.
	resizable bool
}

// moved is told that the memory's bytes moved or grew: they're now b.
func (mo *wasmMemObj) moved(b []byte) {
	switch {
	case mo.buf == nil:
	case mo.resizable:
		mo.buf.SetArrayBufferData(b[:len(b):len(b)])
	default:
		mo.drop()
	}
}

// drop detaches the memory's buffer: it'll have another.
func (mo *wasmMemObj) drop() {
	if mo.buf != nil {
		mo.buf.DetachArrayBuffer()
		mo.buf = nil
	}
}

// resize makes the memory n bytes long, if it can be: it only grows, by
// whole pages.
func (mo *wasmMemObj) resize(n int) bool {
	now := len(mo.m.Bytes())
	if n < now || n%65536 != 0 {
		return false
	}
	_, ok := mo.m.Grow(uint32((n - now) / 65536))
	return ok
}

// setupWasm runs zscript_wasm.js with its operations.
func (e *scriptEnv) setupWasm() {
	if e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	w := &wasmState{funcs: map[any]*js.Object{}, mems: map[*wasm.Memory]*js.Object{}, tags: map[any]*js.Object{}}
	store := func() *wasm.Store {
		if w.s == nil {
			w.s = wasm.NewStore(e.wasmCacheDir())
			vm.AddInterruptHook(w.s.Interrupt)
		}
		return w.s
	}
	e.wasm = w
	bytesOf := func(v js.Value, what string) []byte {
		o := v.Object()
		if o != nil {
			if b, ok := o.BufferSource(); ok {
				return append([]byte(nil), b...)
			}
		}
		panic(vm.TypeError("%s: Argument 0 must be a buffer source", what))
	}
	throwErr := func(ctor js.Value, msg string) {
		o, err := vm.Construct(ctor, js.Str(msg))
		if err != nil {
			panic(err)
		}
		panic(o)
	}
	// wasmSetup(classes): the interfaces' constructors.
	host.SetOperation("wasmSetup", 1, func(c js.Call) js.Value {
		o := c.Arg(0).Object()
		w.compileErr, w.linkErr, w.runtimeErr = o.Get("CompileError"), o.Get("LinkError"), o.Get("RuntimeError")
		w.memProto = o.Get("Memory").Object().Get("prototype").Object()
		w.globalProto = o.Get("Global").Object().Get("prototype").Object()
		w.tableProto = o.Get("Table").Object().Get("prototype").Object()
		w.moduleProto = o.Get("Module").Object().Get("prototype").Object()
		w.tagProto = o.Get("Tag").Object().Get("prototype").Object()
		w.excProto = o.Get("Exception").Object().Get("prototype").Object()
		return js.Undefined
	})
	// wasmKind(x): "module", "memory", "global", "table", "tag",
	// "exception", "function" or "".
	host.SetOperation("wasmKind", 1, func(c js.Call) js.Value {
		o := c.Arg(0).Object()
		if o == nil {
			return js.Str("")
		}
		if o.Slot(wasmFuncSlot) != nil {
			return js.Str("function")
		}
		switch o.Slot(wasmSlot).(type) {
		case *wasm.Module:
			return js.Str("module")
		case *wasmMemObj:
			return js.Str("memory")
		case *wasm.Global:
			return js.Str("global")
		case *wasm.Table:
			return js.Str("table")
		case *wasm.Tag, jsTagSlot:
			return js.Str("tag")
		case *wasm.Exception:
			return js.Str("exception")
		}
		return js.Str("")
	})
	// wasmValidate(bytes) → whether they're a module.
	host.SetOperation("wasmValidate", 1, func(c js.Call) js.Value {
		return js.Bool(store().Validate(bytesOf(c.Arg(0), "WebAssembly.validate()")) == nil)
	})
	adopt := func(o *js.Object, m *wasm.Module) {
		o.SetSlot(wasmSlot, m)
		w.types = append(w.types, m.Info.Types...)
	}
	e.wasmIn = func(m *wasm.Module) (js.Value, error) {
		m, err := store().Compile(m.Source)
		if err != nil {
			return js.Undefined, err
		}
		o := vm.NewObjectWithProto(w.moduleProto)
		adopt(o, m)
		return o.Value(), nil
	}
	// wasmCompile(obj, bytes, what): compiles into obj (a Module), or
	// throws a CompileError.
	host.SetOperation("wasmCompile", 3, func(c js.Call) js.Value {
		b := bytesOf(c.Arg(1), c.Arg(2).String())
		err := e.cspWasm()
		var m *wasm.Module
		if err == nil {
			m, err = store().Compile(b)
		}
		if err != nil {
			throwErr(w.compileErr, c.Arg(2).String()+": "+err.Error())
		}
		adopt(c.Arg(0).Object(), m)
		return js.Undefined
	})
	// wasmCompileAsync(obj, bytes, what, done): compiles off the thread;
	// done(null) once obj is the module, done(error) if it isn't one.
	host.SetOperation("wasmCompileAsync", 4, func(c js.Call) js.Value {
		obj, what, done := c.Arg(0).Object(), c.Arg(2).String(), c.Arg(3)
		b := bytesOf(c.Arg(1), what)
		s, no := store(), e.cspWasm()
		go func() {
			var m *wasm.Module
			err := no
			if err == nil {
				m, err = s.Compile(b)
			}
			e.post(func() {
				if err != nil {
					o, cerr := vm.Construct(w.compileErr, js.Str(what+": "+err.Error()))
					if cerr != nil {
						return
					}
					e.call(done, js.Undefined, o.Value())
					return
				}
				adopt(obj, m)
				e.call(done, js.Undefined, js.Null)
			})
		}()
		return js.Undefined
	})
	moduleOf := func(v js.Value, what string) *wasm.Module {
		if o := v.Object(); o != nil {
			if m, ok := o.Slot(wasmSlot).(*wasm.Module); ok {
				return m
			}
		}
		panic(vm.TypeError("%s: Argument 0 must be a WebAssembly.Module", what))
	}
	// wasmImports(m), wasmExports(m): Module.imports and exports.
	host.SetOperation("wasmImports", 1, func(c js.Call) js.Value {
		m := moduleOf(c.Arg(0), "WebAssembly.Module.imports()")
		var out []js.Value
		for _, im := range m.Info.Imports {
			o := vm.NewObject()
			o.Set("module", js.Str(im.Module))
			o.Set("name", js.Str(im.Name))
			o.Set("kind", js.Str(im.Kind.String()))
			out = append(out, o.Value())
		}
		return vm.NewArray(out...).Value()
	})
	host.SetOperation("wasmExports", 1, func(c js.Call) js.Value {
		m := moduleOf(c.Arg(0), "WebAssembly.Module.exports()")
		var out []js.Value
		for _, x := range m.Info.Exports {
			o := vm.NewObject()
			o.Set("name", js.Str(x.Name))
			o.Set("kind", js.Str(x.Kind.String()))
			out = append(out, o.Value())
		}
		return vm.NewArray(out...).Value()
	})
	// wasmCustomSections(m) → [name, bytes] for each (the script picks
	// those of a name: names are compared as its strings).
	host.SetOperation("wasmCustomSections", 1, func(c js.Call) js.Value {
		m := moduleOf(c.Arg(0), "WebAssembly.Module.customSections()")
		var out []js.Value
		for _, s := range m.Info.Customs {
			out = append(out, vm.NewArray(js.Str(s.Name), vm.NewArrayBuffer(append([]byte(nil), s.Data...)).Value()).Value())
		}
		return vm.NewArray(out...).Value()
	})
	// wasmInstantiate(module, imports, what) → the instance's exports (an
	// object, with no prototype).
	host.SetOperation("wasmInstantiate", 3, func(c js.Call) js.Value {
		what := c.Arg(2).String()
		m := moduleOf(c.Arg(0), what)
		exts, objs := e.wasmImports(w, m.Info, c.Arg(1), what, throwErr)
		// imported is the object imported as the export x, if it was
		// one of the interfaces' (which is exported as itself).
		imported := func(x wasm.Export) *js.Object {
			if k := objs[x.Kind]; int(x.Index) < len(k) && k[x.Index] != nil {
				o := k[x.Index]
				if x.Kind != wasm.KindFunc || o.Slot(wasmFuncSlot) != nil {
					return o
				}
			}
			return nil
		}
		inst, err := store().Instantiate(m, exts)
		if err != nil {
			e.wasmThrow(w, err, what, throwErr)
		}
		exports := vm.NewObjectWithProto(nil)
		for _, x := range m.Info.Exports {
			var v js.Value
			if o := imported(x); o != nil {
				exports.Set(x.Name, o.Value())
				continue
			}
			switch x.Kind {
			case wasm.KindFunc:
				v = e.wasmFunc(w, inst.Mod, x.Name, inst.Func(x.Name)).Value()
			case wasm.KindMemory:
				v = e.wasmMemory(w, inst.Memory(x.Name)).Value()
			case wasm.KindGlobal:
				gt := m.Info.Globals[x.Index]
				g := inst.Global(x.Name, gt)
				o := vm.NewObjectWithProto(w.globalProto)
				o.SetSlot(wasmSlot, g)
				v = o.Value()
			case wasm.KindTable:
				o := vm.NewObjectWithProto(w.tableProto)
				o.SetSlot(wasmSlot, inst.Table(x.Name, tableType(m.Info, x.Index)))
				v = o.Value()
			case wasm.KindTag:
				v = e.wasmTag(w, inst.Tag(x.Name, m.Info.Tags[x.Index])).Value()
			default:
				continue
			}
			exports.Set(x.Name, v)
		}
		return exports.Value()
	})

	// ------------------------------------------------ Tag and Exception --
	tagOf := func(v js.Value) *wasm.Tag { return e.wasmTagOf(w, v.Object()) }
	excOf := func(v js.Value) *wasm.Exception { return v.Object().Slot(wasmSlot).(*wasm.Exception) }
	// wasmTagNew(obj, types)
	host.SetOperation("wasmTagNew", 2, func(c js.Call) js.Value {
		var t wasm.FuncType
		for _, p := range vm.IDLSequence(c.Arg(1)) {
			t.Params = append(t.Params, valType(p.String()))
		}
		tag, err := store().NewTag(t)
		if err != nil {
			panic(vm.TypeError("WebAssembly.Tag(): %s", err.Error()))
		}
		o := c.Arg(0).Object()
		o.SetSlot(wasmSlot, tag)
		w.tags[tag.T] = o
		return js.Undefined
	})
	// wasmJSTag() → JSTag, the tag of what scripts throw. wasmIsJSTag(tag)
	host.SetOperation("wasmJSTag", 0, func(c js.Call) js.Value {
		o := vm.NewObjectWithProto(w.tagProto)
		o.SetSlot(wasmSlot, jsTagSlot{store})
		return o.Value()
	})
	host.SetOperation("wasmIsJSTag", 1, func(c js.Call) js.Value {
		_, unused := c.Arg(0).Object().Slot(wasmSlot).(jsTagSlot)
		return js.Bool(unused || tagOf(c.Arg(0)) == w.jsTag)
	})
	// wasmExcArity(tag) is how many values a tag's exceptions have;
	// wasmExcNew(obj, tag, values) makes obj one.
	host.SetOperation("wasmExcArity", 1, func(c js.Call) js.Value {
		return js.Int(len(tagOf(c.Arg(0)).Type.Params))
	})
	host.SetOperation("wasmExcNew", 3, func(c js.Call) js.Value {
		o, tag := c.Arg(0).Object(), tagOf(c.Arg(1))
		vals := c.Arg(2).Object()
		var params []uint64
		for i, p := range tag.Type.Params {
			if p == wasm.V128 || p == wasm.ExnRef {
				panic(vm.TypeError("WebAssembly.Exception(): Invalid type %s", valTypeName(p)))
			}
			params = append(params, e.wasmToValue(w, vals.Get(strconv.Itoa(i)), p))
		}
		o.SetSlot(wasmSlot, wasm.NewException(tag.T, params, o))
		return js.Undefined
	})
	host.SetOperation("wasmExcIs", 2, func(c js.Call) js.Value {
		return js.Bool(excOf(c.Arg(0)).Tag == tagOf(c.Arg(1)).T)
	})
	host.SetOperation("wasmExcArg", 3, func(c js.Call) js.Value {
		x, t, i := excOf(c.Arg(0)), tagOf(c.Arg(1)).Type, int(c.Arg(2).ToNumber())
		return e.wasmFromValue(w, x.Params[t.ParamAt(i)], t.Params[i])
	})

	// ----------------------------------------------------------- Memory --
	memOf := func(v js.Value) *wasmMemObj {
		if o := v.Object(); o != nil {
			if m, ok := o.Slot(wasmSlot).(*wasmMemObj); ok {
				return m
			}
		}
		panic(vm.TypeError("Receiver is not a WebAssembly.Memory"))
	}
	// wasmMemNew(obj, initial, maximum (-1: none), shared)
	host.SetOperation("wasmMemNew", 4, func(c js.Call) js.Value {
		l := wasm.Limits{Min: uint64(c.Arg(1).ToNumber()), Shared: c.Arg(3).Truthy()}
		if mx := c.Arg(2).ToNumber(); mx >= 0 {
			l.Max, l.HasMax = uint64(mx), true
		}
		m, err := store().NewMemory(l)
		if err != nil {
			panic(vm.RangeError("WebAssembly.Memory(): could not allocate memory"))
		}
		e.wasmAdoptMemory(w, c.Arg(0).Object(), m)
		return js.Undefined
	})
	host.SetOperation("wasmMemBuffer", 1, func(c js.Call) js.Value {
		mo := memOf(c.Arg(0))
		if mo.buf == nil {
			b := mo.m.Bytes()
			mo.buf = vm.NewArrayBuffer(b[:len(b):len(b)])
			if mo.m.Limits.Shared {
				mo.buf.ShareArrayBuffer()
			}
			if mo.resizable {
				mo.buf.HoldArrayBuffer(int(mo.m.Limits.Max)*65536, mo.resize)
			} else {
				mo.buf.HoldArrayBuffer(0, nil)
			}
		}
		return mo.buf.Value()
	})
	// wasmMemResizable(obj, whether): its buffer is a resizable one, or
	// not, from now on.
	host.SetOperation("wasmMemResizable", 2, func(c js.Call) js.Value {
		if mo, to := memOf(c.Arg(0)), c.Arg(1).Truthy(); mo.resizable != to {
			mo.drop()
			mo.resizable = to
		}
		return js.Undefined
	})
	// wasmMemGrow(obj, delta) → the pages it had (-1: it can't grow so).
	host.SetOperation("wasmMemGrow", 2, func(c js.Call) js.Value {
		mo := memOf(c.Arg(0))
		d := c.Arg(1).ToNumber()
		if d > math.MaxUint32 {
			return js.Int(-1)
		}
		old, ok := mo.m.Grow(uint32(d))
		if !ok {
			return js.Int(-1)
		}
		if d == 0 && !mo.resizable { // (grow(0) gives a new buffer too)
			mo.drop()
		}
		return js.Int(int(old))
	})

	// ----------------------------------------------------------- Global --
	globalOf := func(v js.Value) *wasm.Global {
		if o := v.Object(); o != nil {
			if g, ok := o.Slot(wasmSlot).(*wasm.Global); ok {
				return g
			}
		}
		panic(vm.TypeError("Receiver is not a WebAssembly.Global"))
	}
	// wasmGlobalNew(obj, type, mutable, value)
	host.SetOperation("wasmGlobalNew", 4, func(c js.Call) js.Value {
		t := valType(c.Arg(1).String())
		gt := wasm.GlobalType{Type: t, Mutable: c.Arg(2).Truthy()}
		var bits uint64
		if !c.Arg(3).IsUndefined() || t == wasm.ExternRef {
			bits = e.wasmToValue(w, c.Arg(3), t)
		}
		g, err := store().NewGlobal(gt, bits)
		if err != nil {
			panic(vm.TypeError("WebAssembly.Global(): %s", err.Error()))
		}
		c.Arg(0).Object().SetSlot(wasmSlot, g)
		return js.Undefined
	})
	host.SetOperation("wasmGlobalGet", 1, func(c js.Call) js.Value {
		g := globalOf(c.Arg(0))
		return e.wasmFromValue(w, g.Get(), g.Type.Type)
	})
	// wasmGlobalSet(obj, value, what)
	host.SetOperation("wasmGlobalSet", 3, func(c js.Call) js.Value {
		g := globalOf(c.Arg(0))
		if !g.Type.Mutable {
			panic(vm.TypeError("%s: Can't set the value of an immutable global.", c.Arg(2).String()))
		}
		g.Set(e.wasmToValue(w, c.Arg(1), g.Type.Type))
		return js.Undefined
	})
	host.SetOperation("wasmGlobalType", 1, func(c js.Call) js.Value {
		g := globalOf(c.Arg(0))
		return js.Str(valTypeName(g.Type.Type))
	})

	// ------------------------------------------------------------ Table --
	tableOf := func(v js.Value) *wasm.Table {
		if o := v.Object(); o != nil {
			if t, ok := o.Slot(wasmSlot).(*wasm.Table); ok {
				return t
			}
		}
		panic(vm.TypeError("Receiver is not a WebAssembly.Table"))
	}
	// wasmTableNew(obj, element, initial, maximum (-1: none))
	host.SetOperation("wasmTableNew", 4, func(c js.Call) js.Value {
		tt := wasm.TableType{Elem: valType(c.Arg(1).String()), Limits: wasm.Limits{Min: uint64(c.Arg(2).ToNumber())}}
		if mx := c.Arg(3).ToNumber(); mx >= 0 {
			tt.Limits.Max, tt.Limits.HasMax = uint64(mx), true
		}
		t, err := store().NewTable(tt)
		if err != nil {
			panic(vm.RangeError("WebAssembly.Table(): %s", err.Error()))
		}
		c.Arg(0).Object().SetSlot(wasmSlot, t)
		return js.Undefined
	})
	host.SetOperation("wasmTableLength", 1, func(c js.Call) js.Value {
		n, err := tableOf(c.Arg(0)).Len()
		if err != nil {
			panic(vm.TypeError("WebAssembly.Table.length: %s", err.Error()))
		}
		return js.Float(float64(n))
	})
	// wasmTableGet(obj, index) → its element (undefined: out of bounds).
	host.SetOperation("wasmTableGet", 2, func(c js.Call) js.Value {
		t := tableOf(c.Arg(0))
		i := uint32(c.Arg(1).ToNumber())
		if t.Elem == wasm.ExternRef {
			if n, err := t.Len(); err != nil || i >= n {
				return js.Undefined
			}
			r, err := t.Ref(i)
			if err != nil {
				panic(vm.TypeError("WebAssembly.Table.get(): %s", err.Error()))
			}
			return e.wasmFromValue(w, r, wasm.ExternRef)
		}
		ft, ok, in, err := t.Func(i, w.types)
		if err != nil {
			panic(vm.TypeError("WebAssembly.Table.get(): %s", err.Error()))
		}
		if !in {
			return js.Undefined
		}
		if !ok {
			return js.Null
		}
		return e.wasmTableFunc(w, t, i, ft).Value()
	})
	// wasmTableSet(obj, index, value): false if index is out of bounds.
	host.SetOperation("wasmTableSet", 3, func(c js.Call) js.Value {
		t := tableOf(c.Arg(0))
		i := uint32(c.Arg(1).ToNumber())
		if n, err := t.Len(); err != nil || i >= n {
			return js.False
		}
		e.wasmTableSet(w, t, i, c.Arg(2), "WebAssembly.Table.set()")
		return js.True
	})
	// wasmTableGrow(obj, delta, value) → the length it had (-1: it can't
	// grow so).
	host.SetOperation("wasmTableGrow", 3, func(c js.Call) js.Value {
		t := tableOf(c.Arg(0))
		d := uint32(c.Arg(1).ToNumber())
		e.wasmTableCheck(t, c.Arg(2), "WebAssembly.Table.grow()")
		old, ok, err := t.Grow(d)
		if err != nil {
			panic(vm.RangeError("WebAssembly.Table.grow(): %s", err.Error()))
		}
		if !ok {
			return js.Int(-1)
		}
		if !c.Arg(2).IsNull() {
			for k := uint32(0); k < d; k++ {
				e.wasmTableSet(w, t, old+k, c.Arg(2), "WebAssembly.Table.grow()")
			}
		}
		return js.Float(float64(old))
	})
	// wasmTableElement(obj) → its element type's name.
	host.SetOperation("wasmTableElement", 1, func(c js.Call) js.Value {
		if tableOf(c.Arg(0)).Elem == wasm.ExternRef {
			return js.Str("externref")
		}
		return js.Str("anyfunc")
	})
	// wasmMemShape(obj) → [minimum pages now, maximum (-1: none), shared].
	host.SetOperation("wasmMemShape", 1, func(c js.Call) js.Value {
		mo := memOf(c.Arg(0))
		mx := -1.0
		if mo.m.Limits.HasMax {
			mx = float64(mo.m.Limits.Max)
		}
		return vm.NewArray(js.Float(float64(len(mo.m.Bytes())/65536)), js.Float(mx), js.Bool(mo.m.Limits.Shared)).Value()
	})
	// wasmTableShape(obj) → [length now, maximum (-1: none)].
	host.SetOperation("wasmTableShape", 1, func(c js.Call) js.Value {
		t := tableOf(c.Arg(0))
		n, _ := t.Len()
		mx := -1.0
		if t.Limits.HasMax {
			mx = float64(t.Limits.Max)
		}
		return vm.NewArray(js.Float(float64(n)), js.Float(mx)).Value()
	})
	host.SetOperation("wasmGlobalMutable", 1, func(c js.Call) js.Value {
		return js.Bool(globalOf(c.Arg(0)).Type.Mutable)
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("wasm")
	e.builtin("wasm", scriptWasm)
}

// wasmCacheDir is where compiled modules are kept between runs: beside
// the engine's HTTP cache, if it has one ("": in memory only).
func (e *scriptEnv) wasmCacheDir() string {
	z := e.z
	if z == nil {
		return ""
	}
	if nf := z.fsTop().netFetcher(); nf != nil && nf.Cache != nil && nf.Cache.dir != "" {
		dir := nf.Cache.wasmDir()
		pruneWasm(dir, nf.Cache.limit())
		return dir
	}
	return ""
}

// wasmClose frees the realm's WebAssembly.
func (e *scriptEnv) wasmClose() {
	if w := e.wasm; w != nil && w.s != nil {
		w.s.Close()
		w.s = nil
	}
}

func (e *scriptEnv) wasmAdoptMemory(w *wasmState, o *js.Object, m *wasm.Memory) {
	mo := &wasmMemObj{m: m}
	m.Moved = mo.moved
	o.SetSlot(wasmSlot, mo)
	w.mems[m] = o
}

// wasmMemory is m's Memory object (made the first time).
func (e *scriptEnv) wasmMemory(w *wasmState, m *wasm.Memory) *js.Object {
	if o, ok := w.mems[m]; ok {
		return o
	}
	o := e.vm.NewObjectWithProto(w.memProto)
	e.wasmAdoptMemory(w, o, m)
	return o
}

func tableType(in *wasm.Info, idx uint32) wasm.TableType {
	n := uint32(0)
	for _, im := range in.Imports {
		if im.Kind == wasm.KindTable {
			if n == idx {
				return wasm.TableType{Elem: im.Elem, Limits: im.Limits}
			}
			n++
		}
	}
	if i := int(idx - n); i >= 0 && i < len(in.Tables) {
		return in.Tables[i]
	}
	return wasm.TableType{Elem: wasm.FuncRef}
}

func valType(s string) wasm.ValType {
	switch s {
	case "i32":
		return wasm.I32
	case "i64":
		return wasm.I64
	case "f32":
		return wasm.F32
	case "f64":
		return wasm.F64
	case "v128":
		return wasm.V128
	case "exnref":
		return wasm.ExnRef
	case "externref":
		return wasm.ExternRef
	case "anyfunc", "funcref":
		return wasm.FuncRef
	}
	return 0
}

func valTypeName(t wasm.ValType) string {
	switch t {
	case wasm.I32:
		return "i32"
	case wasm.I64:
		return "i64"
	case wasm.F32:
		return "f32"
	case wasm.F64:
		return "f64"
	case wasm.V128:
		return "v128"
	case wasm.ExternRef:
		return "externref"
	case wasm.ExnRef:
		return "exnref"
	}
	return "anyfunc"
}

// wasmToValue is ToWebAssemblyValue(v, t), as wazero keeps it.
func (e *scriptEnv) wasmToValue(w *wasmState, v js.Value, t wasm.ValType) uint64 {
	vm := e.vm
	switch t {
	case wasm.I32:
		return uint64(uint32(int32(vm.IDLInt(v, 32, true, js.IntWrap))))
	case wasm.I64:
		return uint64(vm.ToBigInt64(v))
	case wasm.F32:
		return wasm.F32Bits(vm.ToNumber(v))
	case wasm.F64:
		return wasm.F64Bits(vm.ToNumber(v))
	case wasm.ExternRef:
		if v.IsNull() {
			return 0
		}
		w.refs = append(w.refs, v)
		return uint64(len(w.refs))
	case wasm.FuncRef:
		if v.IsNull() {
			return 0
		}
		panic(vm.TypeError("type incompatibility when transforming from/to JS"))
	}
	panic(vm.TypeError("type incompatibility when transforming from/to JS"))
}

// wasmFromValue is ToJSValue(bits of type t).
func (e *scriptEnv) wasmFromValue(w *wasmState, bits uint64, t wasm.ValType) js.Value {
	switch t {
	case wasm.I32:
		return js.Int(int(int32(uint32(bits))))
	case wasm.I64:
		return js.BigInt(int64(bits))
	case wasm.F32:
		return js.Float(float64(math.Float32frombits(uint32(bits))))
	case wasm.F64:
		return js.Float(math.Float64frombits(bits))
	case wasm.ExternRef:
		if bits == 0 || bits > uint64(len(w.refs)) {
			return js.Null
		}
		return w.refs[bits-1]
	case wasm.FuncRef:
		return js.Null // (a function's reference can't be had as a function here)
	}
	panic(e.vm.TypeError("type incompatibility when transforming from/to JS"))
}

// jsTagSlot is JSTag's before it's used: till then no module can have it,
// and what scripts throw needn't be kept for one.
type jsTagSlot struct{ store func() *wasm.Store }

// wasmTagOf is the tag that's o (nil: it isn't one).
func (e *scriptEnv) wasmTagOf(w *wasmState, o *js.Object) *wasm.Tag {
	if o == nil {
		return nil
	}
	switch t := o.Slot(wasmSlot).(type) {
	case *wasm.Tag:
		return t
	case jsTagSlot:
		tag, err := t.store().NewTag(wasm.FuncType{Params: []wasm.ValType{wasm.ExternRef}})
		if err != nil {
			panic(e.vm.TypeError("%s", err.Error()))
		}
		o.SetSlot(wasmSlot, tag)
		w.tags[tag.T], w.jsTag = o, tag
		return tag
	}
	return nil
}

// wasmTag is a tag's object: one, whichever module it's had from.
func (e *scriptEnv) wasmTag(w *wasmState, t *wasm.Tag) *js.Object {
	o := w.tags[t.T]
	if o == nil {
		o = e.vm.NewObjectWithProto(w.tagProto)
		o.SetSlot(wasmSlot, t)
		w.tags[t.T] = o
	}
	return o
}

// wasmFunc is f's object (Exported Function), which mod exports as
// name: called with the arguments made the function's, giving its
// results.
func (e *scriptEnv) wasmFunc(w *wasmState, mod api.Module, name string, f api.Function) *js.Object {
	key := wasm.FuncKey(mod, f)
	if o, ok := w.funcs[key]; ok {
		return o
	}
	t := wasm.FuncTypeOf(f)
	fn := wasm.NewFunc(mod, name)
	o := e.wasmFuncObj(w, strconv.Itoa(int(f.Definition().Index())), t, func(stack []uint64) error { return w.s.CallFunc(fn, stack) })
	o.SetSlot(wasmFuncSlot, &wasmExported{fn: fn, t: t, mod: mod, name: name})
	w.funcs[key] = o
	return o
}

// wasmTableFunc is the function at i in t, of type ft, as an object:
// what it is when called (not when the object's made).
func (e *scriptEnv) wasmTableFunc(w *wasmState, t *wasm.Table, i uint32, ft wasm.FuncType) *js.Object {
	call, err := t.Caller(ft)
	if err != nil {
		panic(e.vm.TypeError("WebAssembly.Table.get(): %s", err.Error()))
	}
	n := len(ft.Params)
	o := e.wasmFuncObj(w, strconv.Itoa(int(i)), ft, func(stack []uint64) error {
		stack = append(stack[:n:n], uint64(i))
		if len(stack) < len(ft.Results) {
			stack = append(stack, make([]uint64, len(ft.Results)-len(stack))...)
		}
		err := w.s.CallFunc(call, stack)
		w.tableRet = stack
		return err
	})
	o.SetSlot(wasmFuncSlot, &wasmExported{fn: call, t: ft, tab: t, idx: i})
	return o
}

// wasmFuncObj is a function calling a module's with the stack of its
// arguments (results in place, or in w.tableRet).
func (e *scriptEnv) wasmFuncObj(w *wasmState, name string, t wasm.FuncType, call func([]uint64) error) *js.Object {
	vm := e.vm
	vec, size := hasVector(t), max(len(t.Params), len(t.Results))
	kept := make([]uint64, size) // the stack, between calls (nil in one)
	return vm.NewFunction(name, len(t.Params), func(c js.Call) js.Value {
		if vec {
			panic(vm.TypeError("type incompatibility when transforming from/to JS"))
		}
		stack := kept
		if kept = nil; stack == nil { // (it's called from within itself)
			stack = make([]uint64, size)
		}
		clear(stack)
		mine := stack
		defer func() { kept = mine }()
		for i, p := range t.Params {
			stack[i] = e.wasmToValue(w, c.Arg(i), p)
		}
		w.tableRet = nil
		if err := call(stack); err != nil {
			e.wasmThrow(w, err, "", nil)
		}
		if w.tableRet != nil {
			stack, w.tableRet = w.tableRet, nil
		}
		switch len(t.Results) {
		case 0:
			return js.Undefined
		case 1:
			return e.wasmFromValue(w, stack[0], t.Results[0])
		}
		vals := make([]js.Value, len(t.Results))
		for i, r := range t.Results {
			vals[i] = e.wasmFromValue(w, stack[i], r)
		}
		return vm.NewArray(vals...).Value()
	})
}

// hasVector says whether t takes or gives a v128 or an exnref, which no
// script can.
func hasVector(t wasm.FuncType) bool {
	no := func(v wasm.ValType) bool { return v == wasm.V128 || v == wasm.ExnRef }
	return slices.ContainsFunc(t.Params, no) || slices.ContainsFunc(t.Results, no)
}

// wasmExported is an Exported Function's module function: one mod
// exports as name, or the one at idx in tab (called through f).
type wasmExported struct {
	fn   *wasm.Func
	t    wasm.FuncType
	mod  api.Module
	name string
	tab  *wasm.Table
	idx  uint32
}

// wasmTableCheck throws if v can't be one of t's elements.
func (e *scriptEnv) wasmTableCheck(t *wasm.Table, v js.Value, what string) {
	if t.Elem == wasm.ExternRef || v.IsNull() {
		return
	}
	if o := v.Object(); o != nil {
		if _, ok := o.Slot(wasmFuncSlot).(*wasmExported); ok {
			return
		}
	}
	panic(e.vm.TypeError("%s: Argument 1 is invalid for table: function-typed object expected", what))
}

// wasmTableSet sets element i of t (in bounds) to v.
func (e *scriptEnv) wasmTableSet(w *wasmState, t *wasm.Table, i uint32, v js.Value, what string) {
	vm := e.vm
	if t.Elem == wasm.ExternRef {
		if err := t.SetRef(i, e.wasmToValue(w, v, wasm.ExternRef)); err != nil {
			panic(vm.TypeError("%s: %s", what, err.Error()))
		}
		return
	}
	e.wasmTableCheck(t, v, what)
	if v.IsNull() {
		if err := t.SetNull(i); err != nil {
			panic(vm.TypeError("%s: %s", what, err.Error()))
		}
		return
	}
	x := v.Object().Slot(wasmFuncSlot).(*wasmExported)
	if x.mod == nil {
		panic(vm.TypeError("%s: a table's function can't be put in a table here", what))
	}
	if err := t.SetFunc(i, x.mod, x.name, x.t); err != nil {
		panic(vm.TypeError("%s: %s", what, err.Error()))
	}
}

// wasmThrow throws what a call into a module (or an instantiation) went
// wrong with: a script's exception again, a RuntimeError for a trap (a
// RangeError when the stack overflowed), a LinkError or CompileError.
func (e *scriptEnv) wasmThrow(w *wasmState, err error, what string, throwErr func(js.Value, string)) {
	vm := e.vm
	var th *wasm.Thrown
	if errors.As(err, &th) {
		panic(th.V)
	}
	var x *wasm.Exception
	if errors.As(err, &x) {
		e.wasmRaise(w, x)
	}
	prefix := ""
	if what != "" {
		prefix = what + ": "
	}
	var trap *wasm.Trap
	if errors.As(err, &trap) {
		if trap.Overflow {
			ex := vm.Try(func() { panic(vm.RangeError("%s", trap.Msg)) })
			if o := ex.Value().Object(); o != nil {
				o.SetSlot(wasmTrapSlot, true)
			}
			panic(ex)
		}
		o, cerr := vm.Construct(w.runtimeErr, js.Str(trap.Msg))
		if cerr != nil {
			panic(cerr)
		}
		o.SetSlot(wasmTrapSlot, true)
		panic(o)
	}
	var le *wasm.LinkError
	if errors.As(err, &le) {
		o, cerr := vm.Construct(w.linkErr, js.Str(prefix+le.Msg))
		if cerr != nil {
			panic(cerr)
		}
		panic(o)
	}
	o, cerr := vm.Construct(w.runtimeErr, js.Str(prefix+err.Error()))
	if cerr != nil {
		panic(cerr)
	}
	panic(o)
}

// wasmRaise throws in the script an exception no module caught: what a
// script threw, again; or the exception's object, always the same one.
func (e *scriptEnv) wasmRaise(w *wasmState, x *wasm.Exception) {
	switch h := x.Host.(type) {
	case *js.Exception:
		panic(h)
	case *js.Object:
		panic(h)
	}
	if w.jsTag != nil && x.Tag == w.jsTag.T {
		panic(e.wasmFromValue(w, x.Params[0], wasm.ExternRef))
	}
	o := e.vm.NewObjectWithProto(w.excProto)
	o.SetSlot(wasmSlot, x)
	x.Host = o
	panic(o)
}

// scriptTag is what scripts throw's tag while none has asked for JSTag:
// only a catch_all takes it.
var scriptTag = wasm.NewTagType()

// wasmThrown throws ex, a script's, into the module that called it. A
// module can't catch a trap, a stack overflow or the realm's interruption.
func (e *scriptEnv) wasmThrown(w *wasmState, ex *js.Exception) {
	if ex.Interrupted() || ex.StackOverflow() {
		wasm.Throw(ex)
	}
	if o := ex.Value().Object(); o != nil {
		if o.Slot(wasmTrapSlot) != nil {
			wasm.Throw(ex)
		}
		if x, ok := o.Slot(wasmSlot).(*wasm.Exception); ok && x.Host == any(o) { // (not a proxy of one)
			panic(x)
		}
	}
	if w.jsTag == nil {
		panic(wasm.NewException(scriptTag, nil, ex))
	}
	panic(wasm.NewException(w.jsTag.T, []uint64{e.wasmToValue(w, ex.Value(), wasm.ExternRef)}, ex))
}

// wasmImports is what the module in is given for its imports, from
// the imports object (as Instantiate the Module reads it).
func (e *scriptEnv) wasmImports(w *wasmState, in *wasm.Info, importObj js.Value, what string, throwErr func(js.Value, string)) ([]wasm.Extern, map[wasm.Kind][]*js.Object) {
	vm := e.vm
	if len(in.Imports) > 0 && importObj.IsUndefined() {
		panic(vm.TypeError("%s: Imports argument must be present and must be an object", what))
	}
	if !importObj.IsUndefined() && importObj.Object() == nil {
		panic(vm.TypeError("%s: Argument 1 must be an object", what))
	}
	out := make([]wasm.Extern, len(in.Imports))
	objs := map[wasm.Kind][]*js.Object{} // what's imported, by kind and index
	for i, im := range in.Imports {
		where := fmt.Sprintf("%s: Import #%d %q", what, i, im.Module)
		mv := importObj.Object().Get(im.Module)
		mo := mv.Object()
		if mo == nil {
			panic(vm.TypeError("%s: module is not an object or function", where))
		}
		where += fmt.Sprintf(" %q", im.Name)
		v := mo.Get(im.Name)
		switch im.Kind {
		case wasm.KindFunc:
			fo := v.Object()
			if fo == nil || !fo.IsFunction() {
				throwErr(w.linkErr, where+": function import requires a callable")
			}
			objs[wasm.KindFunc] = append(objs[wasm.KindFunc], fo)
			if x, ok := fo.Slot(wasmFuncSlot).(*wasmExported); ok {
				if !sameType(x.t, im.Func) {
					throwErr(w.linkErr, where+": imported function does not match the expected type")
				}
				fn, n, tab, idx := x.fn, len(x.t.Params), x.tab, x.idx
				out[i] = wasm.HostFunc(func(ctx context.Context, stack []uint64) {
					st := stack
					if tab != nil { // (a table's: called with its index)
						st = append(append(make([]uint64, 0, len(stack)+1), stack[:n]...), uint64(idx))
						for len(st) < len(stack) {
							st = append(st, 0)
						}
					}
					if err := fn.CallWithStack(ctx, st); err != nil {
						panic(err)
					}
					copy(stack, st)
				})
				continue
			}
			out[i] = e.wasmHostFunc(w, fo, im.Func)
		case wasm.KindMemory:
			o := v.Object()
			var mo *wasmMemObj
			if o != nil {
				mo, _ = o.Slot(wasmSlot).(*wasmMemObj)
			}
			if mo == nil {
				throwErr(w.linkErr, where+": memory import must be a WebAssembly.Memory object")
			}
			objs[wasm.KindMemory] = append(objs[wasm.KindMemory], o)
			out[i] = mo.m
		case wasm.KindTable:
			o := v.Object()
			var t *wasm.Table
			if o != nil {
				t, _ = o.Slot(wasmSlot).(*wasm.Table)
			}
			if t == nil {
				throwErr(w.linkErr, where+": table import requires a WebAssembly.Table")
			}
			objs[wasm.KindTable] = append(objs[wasm.KindTable], o)
			out[i] = t
		case wasm.KindGlobal:
			if o := v.Object(); o != nil {
				if g, ok := o.Slot(wasmSlot).(*wasm.Global); ok {
					if g.Type.Type != im.Global {
						throwErr(w.linkErr, where+": imported global does not match the expected type")
					}
					if g.Type.Mutable != im.Mutable {
						throwErr(w.linkErr, where+": imported global does not match the expected mutability")
					}
					out[i] = g
					objs[wasm.KindGlobal] = append(objs[wasm.KindGlobal], o)
					continue
				}
			}
			ok := im.Global == wasm.I64 && v.IsBigInt() || im.Global != wasm.I64 && im.Global != wasm.V128 && v.IsNumber() ||
				im.Global == wasm.ExternRef || im.Global == wasm.FuncRef && v.IsNull()
			if !ok {
				throwErr(w.linkErr, where+": global import must be a number, valid Wasm reference, or WebAssembly.Global object")
			}
			if im.Mutable {
				throwErr(w.linkErr, where+": imported mutable global must be a WebAssembly.Global object")
			}
			objs[wasm.KindGlobal] = append(objs[wasm.KindGlobal], nil)
			g, err := w.s.NewGlobal(wasm.GlobalType{Type: im.Global}, e.wasmToValue(w, v, im.Global))
			if err != nil {
				throwErr(w.linkErr, where+": "+err.Error())
			}
			out[i] = g
		case wasm.KindTag:
			o := v.Object()
			t := e.wasmTagOf(w, o)
			if t == nil {
				throwErr(w.linkErr, where+": tag import requires a WebAssembly.Tag")
			}
			if !sameType(t.Type, im.Func) {
				throwErr(w.linkErr, where+": imported tag does not match the expected type")
			}
			objs[wasm.KindTag] = append(objs[wasm.KindTag], o)
			out[i] = t
		}
	}
	return out, objs
}

func sameType(a, b wasm.FuncType) bool {
	if len(a.Params) != len(b.Params) || len(a.Results) != len(b.Results) {
		return false
	}
	for i := range a.Params {
		if a.Params[i] != b.Params[i] {
			return false
		}
	}
	for i := range a.Results {
		if a.Results[i] != b.Results[i] {
			return false
		}
	}
	return true
}

// wasmHostFunc is a script's function, imported by a module as type t.
func (e *scriptEnv) wasmHostFunc(w *wasmState, fn *js.Object, t wasm.FuncType) wasm.HostFunc {
	vm := e.vm
	vec := hasVector(t)
	return func(ctx context.Context, stack []uint64) {
		ex := vm.Try(func() {
			if vec {
				panic(vm.TypeError("type incompatibility when transforming from/to JS"))
			}
			args := make([]js.Value, len(t.Params))
			for i, p := range t.Params {
				args[i] = e.wasmFromValue(w, stack[i], p)
			}
			r, err := fn.Call(js.Undefined, args...)
			if err != nil {
				panic(err)
			}
			switch len(t.Results) {
			case 0:
			case 1:
				stack[0] = e.wasmToValue(w, r, t.Results[0])
			default:
				vals := vm.IDLSequence(r)
				if len(vals) != len(t.Results) {
					panic(vm.TypeError("multi-return length mismatch"))
				}
				for i, rt := range t.Results {
					stack[i] = e.wasmToValue(w, vals[i], rt)
				}
			}
		})
		if ex != nil {
			e.wasmThrown(w, ex)
		}
	}
}

// moduleIn is a module that's come from another realm, compiled for this
// one (from the cache, as a rule).
func (e *scriptEnv) moduleIn(m *wasm.Module) (js.Value, error) {
	if e.wasmIn == nil {
		e.vm.Global().Get("WebAssembly") // (made when it's first asked for)
	}
	if e.wasmIn == nil {
		return js.Undefined, &js.CloneError{What: "A WebAssembly.Module"}
	}
	return e.wasmIn(m)
}
