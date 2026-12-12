//go:build !jsnew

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
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// remote is an object of another runtime.
type remote struct {
	env *scriptEnv
	obj *sobek.Object
}

// realmLinks are a runtime's proxies of other runtimes' objects.
type realmLinks struct {
	proxies map[*sobek.Object]*sobek.Object // another runtime's object → its proxy here
	remotes map[*sobek.Object]remote        // a proxy here → what it's of
	// winProxies are the window proxies made here (the prelude's), by
	// the window they're of.
	winProxies map[*sobek.Object]*Zero
	reflect    map[string]sobek.Callable // the runtime's own Reflect's, as it began
	newFn      sobek.Callable            // a new function: a proxy's target for a function
}

// captureReflect keeps what other runtimes reach this one's objects
// through (before the page's scripts can change Reflect).
func (e *scriptEnv) captureReflect() {
	l := &e.links
	l.proxies, l.remotes, l.winProxies = map[*sobek.Object]*sobek.Object{}, map[*sobek.Object]remote{}, map[*sobek.Object]*Zero{}
	l.reflect = map[string]sobek.Callable{}
	r, _ := e.vm.Get("Reflect").(*sobek.Object)
	if r == nil {
		return
	}
	for _, k := range []string{"get", "set", "has", "deleteProperty", "defineProperty", "getOwnPropertyDescriptor",
		"ownKeys", "getPrototypeOf", "setPrototypeOf", "apply", "construct"} {
		if f, ok := sobek.AssertFunction(r.Get(k)); ok {
			l.reflect[k] = f
		}
	}
	if v, err := e.vm.RunScript("realm", "(function () { return function () {}; })"); err == nil {
		l.newFn, _ = sobek.AssertFunction(v)
	}
}

// carry is v, a value of from's runtime, as to's runtime has it.
func carry(from, to *scriptEnv, v sobek.Value) sobek.Value {
	o, ok := v.(*sobek.Object)
	if !ok || from == to {
		return v // primitives and symbols are any runtime's
	}
	if n := from.nodeOf(o); n != nil {
		return to.wrap(n)
	}
	if o == from.window {
		return to.winProxyOf(from.z)
	}
	if r, ok := from.links.remotes[o]; ok {
		if r.env == to {
			return r.obj // to's own object, back
		}
		return carry(r.env, to, r.obj) // a third runtime's
	}
	if x := from.links.winProxies[o]; x != nil {
		if xe := x.liveScripts(); xe == to {
			return to.window
		}
		return to.winProxyOf(x)
	}
	return to.proxyOf(from, o)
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
func (e *scriptEnv) reach(h sobek.Value) *scriptEnv {
	x := engineOf(uint64(h.ToInteger()))
	if x == nil || !e.sameOrigin(x) {
		return nil
	}
	if xe := x.liveScripts(); xe != nil && xe != e {
		return xe
	}
	return nil
}

// across does Reflect's name in f's runtime with args (f's values),
// within f's time limit; what it throws is thrown in e's.
func (e *scriptEnv) across(f *scriptEnv, name string, args ...sobek.Value) sobek.Value {
	if f.closed {
		panic(e.vm.NewTypeError("The window's document has gone."))
	}
	if !e.sameOrigin(f.z) {
		panic(e.domErr("SecurityError", "Blocked a frame with origin \""+e.z.docOrigin()+"\" from accessing a cross-origin frame."))
	}
	fn := f.links.reflect[name]
	if fn == nil {
		return sobek.Undefined()
	}
	var out sobek.Value
	var err error
	run := func() error {
		out, err = fn(sobek.Undefined(), args...)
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
		if ex, ok := err.(*sobek.Exception); ok {
			panic(carry(f, e, ex.Value()))
		}
		panic(e.vm.NewGoError(err))
	}
	if out == nil {
		out = sobek.Undefined()
	}
	return out
}

// proxyOf is e's proxy of o, an object of f's runtime (made once).
func (e *scriptEnv) proxyOf(f *scriptEnv, o *sobek.Object) *sobek.Object {
	if p := e.links.proxies[o]; p != nil {
		return p
	}
	vm := e.vm
	var target *sobek.Object
	switch {
	case isCallable(o) && e.links.newFn != nil:
		v, _ := e.links.newFn(sobek.Undefined())
		target, _ = v.(*sobek.Object)
	case o.ClassName() == "Array":
		target = vm.NewArray()
	}
	if target == nil {
		target = vm.NewObject()
	}
	fv := f.vm
	to := func(v sobek.Value) sobek.Value { return carry(e, f, v) }
	back := func(v sobek.Value) sobek.Value { return carry(f, e, v) }
	key := func(k string) sobek.Value { return fv.ToValue(k) }
	desc := func(d sobek.PropertyDescriptor) sobek.Value {
		x := fv.NewObject()
		if d.Value != nil {
			x.Set("value", to(d.Value))
		}
		if d.Getter != nil {
			x.Set("get", to(d.Getter))
		}
		if d.Setter != nil {
			x.Set("set", to(d.Setter))
		}
		for k, fl := range map[string]sobek.Flag{"writable": d.Writable, "enumerable": d.Enumerable, "configurable": d.Configurable} {
			if fl != sobek.FLAG_NOT_SET {
				x.Set(k, fl == sobek.FLAG_TRUE)
			}
		}
		return x
	}
	getDesc := func(k sobek.Value) sobek.PropertyDescriptor {
		d, _ := e.across(f, "getOwnPropertyDescriptor", o, k).(*sobek.Object)
		if d == nil {
			return sobek.PropertyDescriptor{}
		}
		flag := func(k string) sobek.Flag {
			if d.Get(k).ToBoolean() {
				return sobek.FLAG_TRUE
			}
			return sobek.FLAG_FALSE
		}
		// (Configurable, always: the proxy's target hasn't the property,
		// and a proxy can't say a property its target lacks isn't.)
		out := sobek.PropertyDescriptor{Enumerable: flag("enumerable"), Configurable: sobek.FLAG_TRUE}
		if g, s := d.Get("get"), d.Get("set"); g != nil && !sobek.IsUndefined(g) || s != nil && !sobek.IsUndefined(s) {
			out.Getter, out.Setter = back(g), back(s)
		} else {
			out.Value, out.Writable = back(d.Get("value")), flag("writable")
		}
		return out
	}
	args := func(list []sobek.Value) sobek.Value {
		xs := make([]any, len(list))
		for i, a := range list {
			xs[i] = to(a)
		}
		return fv.NewArray(xs...)
	}
	trap := &sobek.ProxyTrapConfig{
		Get: func(_ *sobek.Object, k string, _ sobek.Value) sobek.Value {
			return back(e.across(f, "get", o, key(k)))
		},
		GetSym: func(_ *sobek.Object, k *sobek.Symbol, _ sobek.Value) sobek.Value {
			return back(e.across(f, "get", o, k))
		},
		Set: func(_ *sobek.Object, k string, v, _ sobek.Value) bool {
			return e.across(f, "set", o, key(k), to(v)).ToBoolean()
		},
		SetSym: func(_ *sobek.Object, k *sobek.Symbol, v, _ sobek.Value) bool {
			return e.across(f, "set", o, k, to(v)).ToBoolean()
		},
		Has: func(_ *sobek.Object, k string) bool {
			return e.across(f, "has", o, key(k)).ToBoolean()
		},
		HasSym: func(_ *sobek.Object, k *sobek.Symbol) bool {
			return e.across(f, "has", o, k).ToBoolean()
		},
		DeleteProperty: func(_ *sobek.Object, k string) bool {
			return e.across(f, "deleteProperty", o, key(k)).ToBoolean()
		},
		DeletePropertySym: func(_ *sobek.Object, k *sobek.Symbol) bool {
			return e.across(f, "deleteProperty", o, k).ToBoolean()
		},
		DefineProperty: func(t *sobek.Object, k string, d sobek.PropertyDescriptor) bool {
			if d.Configurable == sobek.FLAG_FALSE {
				d.Configurable = sobek.FLAG_TRUE // (as getDesc says)
			}
			return e.across(f, "defineProperty", o, key(k), desc(d)).ToBoolean()
		},
		DefinePropertySym: func(t *sobek.Object, k *sobek.Symbol, d sobek.PropertyDescriptor) bool {
			if d.Configurable == sobek.FLAG_FALSE {
				d.Configurable = sobek.FLAG_TRUE
			}
			return e.across(f, "defineProperty", o, k, desc(d)).ToBoolean()
		},
		GetOwnPropertyDescriptor: func(_ *sobek.Object, k string) sobek.PropertyDescriptor {
			return getDesc(key(k))
		},
		GetOwnPropertyDescriptorSym: func(_ *sobek.Object, k *sobek.Symbol) sobek.PropertyDescriptor {
			return getDesc(k)
		},
		OwnKeys: func(*sobek.Object) *sobek.Object {
			ks, _ := e.across(f, "ownKeys", o).(*sobek.Object)
			var out []any
			if ks != nil {
				for i := range int(ks.Get("length").ToInteger()) {
					out = append(out, ks.Get(itoa(i))) // strings and symbols
				}
			}
			return vm.NewArray(out...)
		},
		GetPrototypeOf: func(*sobek.Object) *sobek.Object {
			p, _ := back(e.across(f, "getPrototypeOf", o)).(*sobek.Object)
			return p
		},
		SetPrototypeOf: func(_ *sobek.Object, p *sobek.Object) bool {
			var pv sobek.Value = sobek.Null()
			if p != nil {
				pv = to(p)
			}
			return e.across(f, "setPrototypeOf", o, pv).ToBoolean()
		},
		// (Extensible, always: a proxy must say what its target is.)
		IsExtensible:      func(*sobek.Object) bool { return true },
		PreventExtensions: func(*sobek.Object) bool { return false },
		Apply: func(_ *sobek.Object, this sobek.Value, list []sobek.Value) sobek.Value {
			return back(e.across(f, "apply", o, to(this), args(list)))
		},
		Construct: func(_ *sobek.Object, list []sobek.Value, nt *sobek.Object) *sobek.Object {
			var ntv sobek.Value = o
			if nt != nil {
				ntv = to(nt)
			}
			r, _ := back(e.across(f, "construct", o, args(list), ntv)).(*sobek.Object)
			return r
		},
	}
	p := vm.ToValue(vm.NewProxy(target, trap)).(*sobek.Object)
	e.links.proxies[o] = p
	e.links.remotes[p] = remote{env: f, obj: o}
	return p
}

// isCallable says whether o is a function.
func isCallable(o *sobek.Object) bool {
	_, ok := sobek.AssertFunction(o)
	return ok
}

// setupRealms gives the prelude's window proxies a same-origin window's
// own globals: winGet(h, key), winSet(h, key, v), winHas(h, key),
// winDefine(h, key, desc), winDelete(h, key) (undefined or false when
// it's not to be reached), and winProxyMade(proxy, h).
func (e *scriptEnv) setupRealms(host *sobek.Object) {
	host.Set("winProxyMade", func(c sobek.FunctionCall) sobek.Value {
		if p, ok := c.Argument(0).(*sobek.Object); ok {
			if x := engineOf(uint64(c.Argument(1).ToInteger())); x != nil {
				e.links.winProxies[p] = x
			}
		}
		return sobek.Undefined()
	})
	keyIn := func(f *scriptEnv, k sobek.Value) sobek.Value {
		if _, ok := k.(*sobek.Symbol); ok {
			return k
		}
		return f.vm.ToValue(k.String())
	}
	host.Set("winGet", func(c sobek.FunctionCall) sobek.Value {
		f := e.reach(c.Argument(0))
		if f == nil {
			return sobek.Undefined()
		}
		return carry(f, e, e.across(f, "get", f.window, keyIn(f, c.Argument(1))))
	})
	host.Set("winHas", func(c sobek.FunctionCall) sobek.Value {
		f := e.reach(c.Argument(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		return e.vm.ToValue(e.across(f, "has", f.window, keyIn(f, c.Argument(1))).ToBoolean())
	})
	host.Set("winSet", func(c sobek.FunctionCall) sobek.Value {
		f := e.reach(c.Argument(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		e.across(f, "set", f.window, keyIn(f, c.Argument(1)), carry(e, f, c.Argument(2)))
		return e.vm.ToValue(true)
	})
	host.Set("winDelete", func(c sobek.FunctionCall) sobek.Value {
		f := e.reach(c.Argument(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		return e.vm.ToValue(e.across(f, "deleteProperty", f.window, keyIn(f, c.Argument(1))).ToBoolean())
	})
	host.Set("winDefine", func(c sobek.FunctionCall) sobek.Value {
		f := e.reach(c.Argument(0))
		if f == nil {
			return e.vm.ToValue(false)
		}
		d, _ := c.Argument(2).(*sobek.Object)
		if d == nil {
			return e.vm.ToValue(false)
		}
		fd := f.vm.NewObject()
		for _, k := range []string{"value", "get", "set", "writable", "enumerable", "configurable"} {
			if v := d.Get(k); v != nil && !sobek.IsUndefined(v) {
				fd.Set(k, carry(e, f, v))
			}
		}
		return e.vm.ToValue(e.across(f, "defineProperty", f.window, keyIn(f, c.Argument(1)), fd).ToBoolean())
	})
}
