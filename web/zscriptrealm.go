package web

// Same-origin windows' objects, across runtimes. Each window has its own
// runtime; a browser lets a window reach a same-origin window's globals
// and objects as its own (frame.contentWindow.JSON, a function of the
// frame's called with the page's objects). Here an object of another
// runtime is a Proxy in this one, whose traps do what's asked to the
// object in its own runtime (through that runtime's Reflect), carrying
// what goes across each way: primitives as they are, nodes as each
// runtime's own wrapper of the node, windows as the window proxies, and
// other objects as proxies (one per object, so identity holds; a proxy
// going back to the object's runtime is the object again). Every access
// checks the other window is still of the same origin. All windows run
// on the UI thread: this is calls between runtimes on one thread, never
// across threads (workers have messages only).

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// remote is an object of another runtime.
type remote struct {
	env *scriptEnv
	obj *js.Object
}

// realmLinks are a runtime's proxies of other runtimes' objects.
type realmLinks struct {
	proxies map[*js.Object]*js.Object // another runtime's object → its proxy here
	remotes map[*js.Object]remote     // a proxy here → what it's of
	// winProxies are the window proxies made here (the prelude's), by
	// the window they're of.
	winProxies map[*js.Object]*Zero
	// syms are other runtimes' symbols' stand-ins here, and what each
	// stand-in is of. (Each runtime keys properties by its own symbols;
	// the well-known ones are each runtime's own, matched by name.)
	syms     map[*js.Symbol]*js.Symbol
	symsBack map[*js.Symbol]remoteSym
	reflect  map[string]callable // the runtime's own Reflect's, as it began
	freeze   callable            // and its Object.freeze
	newFn    callable            // a new function: a proxy's target for a function
}

// captureReflect keeps what other runtimes reach this one's objects
// through (before the page's scripts can change Reflect).
func (e *scriptEnv) captureReflect() {
	l := &e.links
	l.proxies, l.remotes, l.winProxies = map[*js.Object]*js.Object{}, map[*js.Object]remote{}, map[*js.Object]*Zero{}
	l.reflect = map[string]callable{}
	if o := e.vm.Global().Get("Object").Object(); o != nil {
		l.freeze, _ = assertFunction(o.Get("freeze"))
	}
	r := e.vm.Global().Get("Reflect").Object()
	if r == nil {
		return
	}
	for _, k := range []string{"get", "set", "has", "deleteProperty", "defineProperty", "getOwnPropertyDescriptor",
		"ownKeys", "getPrototypeOf", "setPrototypeOf", "apply", "construct"} {
		if f, ok := assertFunction(r.Get(k)); ok {
			l.reflect[k] = f
		}
	}
	if v, err := e.vm.RunScript("realm", "(function () { return function () {}; })"); err == nil {
		l.newFn, _ = assertFunction(v)
	}
}

// carry is v, a value of from's runtime, as to's runtime has it.
func carry(from, to *scriptEnv, v js.Value) js.Value {
	if from == to {
		return v
	}
	if from.agent == to.agent {
		// Realms of one engine: its values are each's, but for windows,
		// which are reached through a window's proxy for them (a
		// WindowProxy: the frame's window now, whichever it is).
		o := v.Object()
		if o == nil {
			return v
		}
		if o == from.window {
			return to.winProxyOf(from.z)
		}
		if x := from.links.winProxies[o]; x != nil {
			if x == to.z {
				return to.window.Value()
			}
			return to.winProxyOf(x)
		}
		return v
	}
	if s := v.AsSymbol(); s != nil {
		return to.symbolFrom(from, s).Value()
	}
	o := v.Object()
	if o == nil {
		return v // primitives are any runtime's
	}
	if n := from.nodeOf(o.Value()); n != nil {
		return to.wrap(n)
	}
	if o == from.window {
		return to.winProxyOf(from.z)
	}
	if r, ok := from.links.remotes[o]; ok {
		if r.env == to {
			return r.obj.Value() // to's own object, back
		}
		return carry(r.env, to, r.obj.Value()) // a third runtime's
	}
	if x := from.links.winProxies[o]; x != nil {
		if xe := x.liveScripts(); xe == to {
			return to.window.Value()
		}
		return to.winProxyOf(x)
	}
	return to.proxyOf(from, o).Value()
}

// remoteSym is another runtime's symbol.
type remoteSym struct {
	env *scriptEnv
	sym *js.Symbol
}

// wellKnown are the well-known symbols' names.
var wellKnown = []string{"asyncIterator", "hasInstance", "isConcatSpreadable", "iterator", "match", "matchAll",
	"replace", "search", "species", "split", "toPrimitive", "toStringTag", "unscopables"}

// symbolFrom is e's symbol for s, a symbol of from's runtime: its own
// well-known one, the symbol of e's that s stands for, or a stand-in
// (made once).
func (e *scriptEnv) symbolFrom(from *scriptEnv, s *js.Symbol) *js.Symbol {
	for _, n := range wellKnown {
		if from.vm.WellKnownSymbol(n) == s {
			return e.vm.WellKnownSymbol(n)
		}
	}
	if r, ok := from.links.symsBack[s]; ok {
		if r.env == e {
			return r.sym
		}
		return e.symbolFrom(r.env, r.sym)
	}
	if x := e.links.syms[s]; x != nil {
		return x
	}
	x := e.vm.NewSymbol(s.Desc())
	if e.links.syms == nil {
		e.links.syms, e.links.symsBack = map[*js.Symbol]*js.Symbol{}, map[*js.Symbol]remoteSym{}
	}
	e.links.syms[s] = x
	e.links.symsBack[x] = remoteSym{from, s}
	return x
}

// liveScripts is z's document's scripting, while it runs.
func (z *Zero) liveScripts() *scriptEnv {
	if z.js != nil && !z.js.closed {
		return z.js
	}
	return nil
}

// reach is the runtime of the window whose handle h is, if e may reach
// it (the same origin, and another window), else nil.
func (e *scriptEnv) reach(h js.Value) *scriptEnv {
	x := engineOf(uint64(h.ToInteger()))
	if x == nil || !e.sameOrigin(x) {
		return nil
	}
	if xe := x.reached(); xe != nil && xe != e {
		return xe
	}
	return nil
}

// across does Reflect's name in f's runtime with args (f's values),
// within f's time limit; what it throws is thrown in e's.
func (e *scriptEnv) across(f *scriptEnv, name string, args ...js.Value) js.Value {
	if f.closed {
		panic(e.vm.TypeError("The window's document has gone."))
	}
	if !e.sameOrigin(f.z) {
		panic(e.domErr("SecurityError", "Blocked a frame with origin \""+e.z.docOrigin()+"\" from accessing a cross-origin frame."))
	}
	fn := f.links.reflect[name]
	if fn == nil {
		return js.Undefined
	}
	var out js.Value
	var err error
	run := func() error {
		out, err = fn(js.Undefined, args...)
		return err
	}
	if f.depth == 0 {
		if g := f.guardErr(f.taskLimit, run); err == nil {
			err = g
		}
	} else {
		_ = run()
	}
	if err != nil {
		if ex, ok := err.(*js.Exception); ok {
			panic(carry(f, e, ex.Value()))
		}
		panic(err)
	}
	if out.IsUndefined() {
		out = js.Undefined
	}
	return out
}

// proxyOf is e's proxy of o, an object of f's runtime (made once).
func (e *scriptEnv) proxyOf(f *scriptEnv, o *js.Object) *js.Object {
	if p := e.links.proxies[o]; p != nil {
		return p
	}
	vm := e.vm
	var target *js.Object
	switch {
	case isCallable(o) && e.links.newFn != nil:
		v, _ := e.links.newFn(js.Undefined)
		target = v.Object()
	case o.IsArray():
		target = vm.NewArray()
	}
	if target == nil {
		target = vm.NewObject()
	}
	fv := f.vm
	to := func(v js.Value) js.Value { return carry(e, f, v) }
	back := func(v js.Value) js.Value { return carry(f, e, v) }
	// desc is descriptor object d (e's) as one of f's.
	desc := func(d js.Value) js.Value {
		x := fv.NewObject()
		if o := d.Object(); o != nil {
			for _, k := range []string{"value", "get", "set"} {
				if o.Has(k) {
					x.Set(k, to(o.Get(k)))
				}
			}
			for _, k := range []string{"writable", "enumerable", "configurable"} {
				if o.Has(k) {
					x.Set(k, js.Bool(o.Get(k).Truthy()))
				}
			}
			if o.Has("configurable") {
				x.Set("configurable", js.True) // (as getOwnPropertyDescriptor says)
			}
		}
		return x.Value()
	}
	argList := func(list js.Value) js.Value {
		var xs []js.Value
		if l := list.Object(); l != nil {
			for i := range l.Len() {
				xs = append(xs, to(l.GetIndex(i)))
			}
		}
		return fv.ToValue(xs)
	}
	h := vm.NewObject()
	trap := func(name string, f func(c js.Call) js.Value) { h.SetMethod(name, 0, f) }
	trap("get", func(c js.Call) js.Value {
		return back(e.across(f, "get", o.Value(), to(c.Arg(1))))
	})
	trap("set", func(c js.Call) js.Value {
		return js.Bool(e.across(f, "set", o.Value(), to(c.Arg(1)), to(c.Arg(2))).Truthy())
	})
	trap("has", func(c js.Call) js.Value {
		return js.Bool(e.across(f, "has", o.Value(), to(c.Arg(1))).Truthy())
	})
	trap("deleteProperty", func(c js.Call) js.Value {
		return js.Bool(e.across(f, "deleteProperty", o.Value(), to(c.Arg(1))).Truthy())
	})
	trap("defineProperty", func(c js.Call) js.Value {
		return js.Bool(e.across(f, "defineProperty", o.Value(), to(c.Arg(1)), desc(c.Arg(2))).Truthy())
	})
	trap("getOwnPropertyDescriptor", func(c js.Call) js.Value {
		d := e.across(f, "getOwnPropertyDescriptor", o.Value(), to(c.Arg(1))).Object()
		if d == nil {
			return js.Undefined
		}
		// (Configurable, always: the proxy's target hasn't the property,
		// and a proxy can't say a property its target lacks isn't.)
		out := vm.NewObject()
		out.Set("enumerable", js.Bool(d.Get("enumerable").Truthy()))
		out.Set("configurable", js.True)
		if g, s := d.Get("get"), d.Get("set"); !g.IsUndefined() || !s.IsUndefined() {
			out.Set("get", back(g))
			out.Set("set", back(s))
		} else {
			out.Set("value", back(d.Get("value")))
			out.Set("writable", js.Bool(d.Get("writable").Truthy()))
		}
		return out.Value()
	})
	trap("ownKeys", func(c js.Call) js.Value {
		ks := e.across(f, "ownKeys", o.Value()).Object()
		var out []js.Value
		if ks != nil {
			for i := range ks.Len() {
				out = append(out, back(ks.GetIndex(i))) // strings and symbols
			}
		}
		return vm.ToValue(out)
	})
	trap("getPrototypeOf", func(c js.Call) js.Value {
		p := back(e.across(f, "getPrototypeOf", o.Value()))
		if p.Object() == nil {
			return js.Null
		}
		return p
	})
	trap("setPrototypeOf", func(c js.Call) js.Value {
		return js.Bool(e.across(f, "setPrototypeOf", o.Value(), to(c.Arg(1))).Truthy())
	})
	// (Extensible, always: a proxy must say what its target is.)
	trap("isExtensible", func(c js.Call) js.Value { return js.True })
	trap("preventExtensions", func(c js.Call) js.Value { return js.False })
	trap("apply", func(c js.Call) js.Value {
		return back(e.across(f, "apply", o.Value(), to(c.Arg(1)), argList(c.Arg(2))))
	})
	trap("construct", func(c js.Call) js.Value {
		ntv := o.Value()
		if nt := c.Arg(2); nt.Object() != nil {
			ntv = to(nt)
		}
		return back(e.across(f, "construct", o.Value(), argList(c.Arg(1)), ntv))
	})
	p := vm.NewProxy(target, h)
	e.links.proxies[o] = p
	e.links.remotes[p] = remote{env: f, obj: o}
	return p
}

// isCallable says whether o is a function.
func isCallable(o *js.Object) bool {
	_, ok := assertFunction(o.Value())
	return ok
}

// setupRealms gives the prelude's window proxies a same-origin window's
// own globals: winGet(h, key), winSet(h, key, v), winHas(h, key),
// winDefine(h, key, desc), winDelete(h, key) (undefined or false when
// it's not to be reached), and winProxyMade(proxy, h).
func (e *scriptEnv) setupRealms(host *js.Object) {
	// winSame(h): the window's global, if it's e's or an ancestor's of
	// e's engine (same origin): one that can't navigate while e's alive
	// is itself, so parent === window. Other windows (frames, which may
	// navigate) are reached through their proxies, which follow.
	host.SetOperation("winSame", 0, func(c js.Call) js.Value {
		x := engineOf(uint64(c.Arg(0).ToInteger()))
		if x == nil {
			return js.Undefined
		}
		xe := x.liveScripts()
		if xe == nil || xe.agent != e.agent || xe.window == nil || !e.sameOrigin(x) {
			return js.Undefined
		}
		for a := e.z; a != nil; a = a.parentEngine() {
			if a == x {
				return xe.window.Value()
			}
		}
		return js.Undefined
	})
	host.SetOperation("isWindow", 0, func(c js.Call) js.Value { return js.Bool(js.IsWindow(c.Arg(0))) })
	host.SetOperation("winProxyMade", 0, func(c js.Call) js.Value {
		if p := c.Arg(0).Object(); p != nil {
			p.SetWindow()
			if x := engineOf(uint64(c.Arg(1).ToInteger())); x != nil {
				e.links.winProxies[p] = x
				p.SetTwin(x.winHandle())
			}
		}
		return js.Undefined
	})
	keyIn := func(f *scriptEnv, k js.Value) js.Value {
		if k.IsSymbol() {
			return carry(e, f, k)
		}
		return js.Str(k.String())
	}
	host.SetOperation("winGet", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return js.Undefined
		}
		return carry(f, e, e.across(f, "get", f.window.Value(), keyIn(f, c.Arg(1))))
	})
	host.SetOperation("winHas", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		return e.vm.ToValue(e.across(f, "has", f.window.Value(), keyIn(f, c.Arg(1))).Truthy())
	})
	// winDesc(h, key) and winKeys(h): its own property's descriptor, and
	// its own properties' keys; winProto(h): its prototype.
	host.SetOperation("winDesc", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return js.Undefined
		}
		d := e.across(f, "getOwnPropertyDescriptor", f.window.Value(), keyIn(f, c.Arg(1))).Object()
		if d == nil {
			return js.Undefined
		}
		out := e.vm.NewObject()
		for _, k := range []string{"value", "get", "set", "writable", "enumerable"} {
			if d.Has(k) {
				out.Set(k, carry(f, e, d.Get(k)))
			}
		}
		out.Set("configurable", js.True) // (a proxy can't say otherwise of what its target hasn't)
		return out.Value()
	})
	host.SetOperation("winKeys", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return js.Undefined
		}
		return carry(f, e, e.across(f, "ownKeys", f.window.Value()))
	})
	host.SetOperation("winProto", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return js.Null
		}
		return carry(f, e, e.across(f, "getPrototypeOf", f.window.Value()))
	})
	host.SetOperation("winSet", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		if k := c.Arg(1); k.IsString() && k.String() == "location" && f.agent == e.agent {
			a, by, in := e.agent, e.agent.sentBy, e.agent.sentIn
			a.sentBy, a.sentIn = e.caller(), e.entered()
			defer func() { a.sentBy, a.sentIn = by, in }()
		}
		e.across(f, "set", f.window.Value(), keyIn(f, c.Arg(1)), carry(e, f, c.Arg(2)))
		return e.vm.ToValue(true)
	})
	host.SetOperation("winDelete", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		return e.vm.ToValue(e.across(f, "deleteProperty", f.window.Value(), keyIn(f, c.Arg(1))).Truthy())
	})
	host.SetOperation("winDefine", 0, func(c js.Call) js.Value {
		f := e.reach(c.Arg(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		d := c.Arg(2).Object()
		if d == nil {
			return e.vm.ToValue(false)
		}
		fd := f.vm.NewObject()
		for _, k := range []string{"value", "get", "set", "writable", "enumerable", "configurable"} {
			if v := d.Get(k); !v.IsUndefined() {
				fd.Set(k, carry(e, f, v))
			}
		}
		return e.vm.ToValue(e.across(f, "defineProperty", f.window.Value(), keyIn(f, c.Arg(1)), fd.Value()).Truthy())
	})
}
