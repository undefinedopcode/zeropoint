package interp

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// A web API's binding, as Blink's generated ones: its length the IDL
// operation's required arguments, a call with fewer a TypeError, and its
// errors saying what failed ("Failed to execute 'm' on 'I': ").

// binding is a binding running: what its errors start with, and how many
// frames there were when it began (its own errors are made with no more).
type binding struct {
	prefix string
	frames int
}

// idlInfo is a binding's: what its errors start with when it's called
// (method) and constructed (ctor), its required arguments.
type idlInfo struct {
	method, ctor string
	req          int
	recv         Receiver
	noCall       string // the error of a constructor called without new ("": may be)
}

// Receiver is what a binding takes as its this.
type Receiver uint8

const (
	AnyReceiver      Receiver = iota // (it sees to it itself)
	WindowReceiver                   // a window, or nothing (the window it's of)
	PlatformReceiver                 // an object of a web API's interface
	TargetReceiver                   // that, or nothing (EventTarget's: the window)
)

// TakeAnyReceiver is o's, if it's a function.
func TakeAnyReceiver(o *object.Object) {
	if f := fnOf(o); f != nil {
		f.TakeAnyReceiver()
	}
}

// takes says whether a binding for r may be called on this.
func (r Receiver) takes(this value.Value) bool {
	switch r {
	case WindowReceiver:
		return this.IsNullish() || object.IsWindow(this)
	case PlatformReceiver:
		return object.IsPlatform(this)
	case TargetReceiver:
		return this.IsNullish() || object.IsWindow(this) || object.IsPlatform(this)
	}
	return true
}

// check is what a binding's call (with this and n arguments, a new if
// isNew) throws before it runs: a receiver it's not for, or too few
// arguments; nil if neither.
func (b *idlInfo) check(rt *Runtime, this value.Value, n int, isNew bool) *Throw {
	if !isNew && b.noCall != "" && !rt.CalledByBuiltin() {
		// (our own scripts' constructors call others' on their objects)
		return rt.typeError("%s", b.noCall)
	}
	if !isNew && !b.recv.takes(this) {
		return rt.typeError("Illegal invocation")
	}
	if n < b.req {
		p := b.method
		if isNew && b.ctor != "" {
			p = b.ctor
		}
		return rt.typeError("%s", p+arity(b.req, n))
	}
	return nil
}

// SetIDL makes function o (a host's, or one of the builtin scripts') a
// binding: length required, calls with fewer arguments refused (its
// promise rejected, if promise: it returns one); method
// the start of its errors when called ("Failed to execute 'm' on 'I': "),
// ctor when constructed ("Failed to construct 'I': "), "" for neither.
// recv is what it may be called on. False if o isn't a function, or is a binding already.
func (rt *Runtime) SetIDL(o *object.Object, method, ctor string, required int, promise bool, recv Receiver) bool {
	f := fnOf(o)
	if f == nil || (f.alt != nil && (f.alt.idl != nil || f.alt.bound != nil)) {
		return false
	}
	if f.code != nil {
		if f.code.File == nil || !rt.builtinFiles[f.code.File.Name()] {
			return false // (a page's)
		}
		if f.alt == nil {
			f.alt = &fnAlt{}
		}
	} else if f.alt == nil {
		return false
	}
	f.alt.idl = &idlInfo{method, ctor, required, recv, ""}
	b := f.alt.idl
	if f.code != nil && promise {
		// (its errors, too few arguments too, reject its promise: not
		// checked here)
		f.alt.idl.req, f.alt.idl.recv = 0, AnyReceiver
	}
	o.DefineOwnProperty(rt.atoms.length, object.Property{Value: value.Int(int32(required)), Flags: object.Configurable})
	if f.code != nil {
		return true // (enter checks its arguments; HostPrefix finds its frame)
	}
	if n := f.alt.native; n != nil && method != "" {
		f.alt.native = func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			if th := b.check(rt, this, len(args), false); th != nil {
				if promise {
					if !b.recv.takes(this) {
						th = rt.typeError("%s", method+"Illegal invocation")
					}
					return rt.rejected(th), nil
				}
				return value.Undefined, th
			}
			rt.bindings = append(rt.bindings, binding{method, len(rt.frames)})
			v, th := n(rt, this, args)
			rt.bindings = rt.bindings[:len(rt.bindings)-1]
			if promise && th != nil && !th.uncatchable {
				return rt.rejected(th), nil
			}
			return v, th
		}
	}
	if c := f.alt.ctor; c != nil && ctor != "" {
		f.alt.ctor = func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
			if len(args) < required {
				return value.Undefined, rt.typeError("%s", ctor+arity(required, len(args)))
			}
			rt.bindings = append(rt.bindings, binding{ctor, len(rt.frames)})
			v, th := c(rt, args, nt)
			rt.bindings = rt.bindings[:len(rt.bindings)-1]
			return v, th
		}
	}
	return true
}

// OnlyNew has binding o, an interface's constructor, refuse to be called
// without new, saying msg.
func (rt *Runtime) OnlyNew(o *object.Object, msg string) {
	f := fnOf(o)
	if f == nil || f.alt == nil || f.alt.idl == nil {
		return
	}
	b := f.alt.idl
	b.noCall = msg
	if n := f.alt.native; n != nil && f.code == nil {
		f.alt.native = func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			if !rt.CalledByBuiltin() {
				return value.Undefined, rt.typeError("%s", msg)
			}
			return n(rt, this, args)
		}
	}
}

// rejected is a promise th rejects.
func (rt *Runtime) rejected(th *Throw) value.Value {
	o, p := rt.newPromise(rt.promiseProto)
	rt.settle(p, pRejected, th.Value)
	return o.Value()
}

// windowAttrs has the accessors of global object g take a window, or
// nothing, as their receiver. other are functions that are interfaces'
// attributes too.
func (rt *Runtime) windowAttrs(g *object.Object, other map[*Function]string) {
	attrs := map[*Function]bool{}
	for f := range other {
		attrs[f] = true
	}
	for _, k := range g.OwnKeys() {
		p, ok := g.GetOwnProperty(k)
		if !ok || !p.IsAccessor() {
			continue
		}
		if n := rt.Atoms.Name(k); n != nil && !rt.Atoms.IsSymbol(k) && !strings.HasPrefix(n.String(), "_") {
			get, set := rt.nameAttr(p.Getter, "get "+n.String(), other), rt.nameAttr(p.Setter, "set "+n.String(), other)
			if p.Flags&object.Configurable != 0 && (get != p.Getter || set != p.Setter) {
				p.Getter, p.Setter = get, set
				g.DefineOwnProperty(k, p)
			}
		}
		fix := func(v value.Value) value.Value {
			f := fnOfValue(v)
			if f == nil || f.alt != nil && f.alt.anyRecv || !rt.IsBuiltinFunction(v) && (f.alt == nil || !f.alt.api) || f.alt != nil && f.alt.idl != nil {
				return v
			}
			if n := rt.Atoms.Name(k); n != nil && other[f] != "get "+n.String() && other[f] != "set "+n.String() || attrs[f] {
				if p.Flags&object.Configurable == 0 {
					return v
				}
				o := rt.CloneFunction(&f.Object)
				if o == nil {
					return v
				}
				f = fnOf(o)
			}
			if f.alt == nil {
				f.alt = &fnAlt{}
			}
			b := &idlInfo{recv: WindowReceiver}
			f.alt.idl = b
			if n := f.alt.native; n != nil {
				f.alt.native = func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
					if !b.recv.takes(this) {
						return value.Undefined, rt.typeError("Illegal invocation")
					}
					return n(rt, this, args)
				}
			}
			return f.Value()
		}
		if get, set := fix(p.Getter), fix(p.Setter); get != p.Getter || set != p.Setter {
			p.Getter, p.Setter = get, set
			g.DefineOwnProperty(k, p)
		}
	}
}

// FinishScope makes what a worker's scope script put on the global object
// and its prototypes a browser's, as NativizeBuiltins does interfaces'.
func (rt *Runtime) FinishScope() {
	rt.NativizeBuiltins()
	for o := rt.Global.Proto(); o != nil && o != rt.ObjectProto && !o.IsProxy(); o = o.Proto() {
		rt.windowAttrs(o, map[*Function]string{})
	}
	rt.FixGlobalProto()
}

// arity is Blink's message for too few arguments.
func arity(want, got int) string {
	s := "s"
	if want == 1 {
		s = ""
	}
	return itoa(want) + " argument" + s + " required, but only " + itoa(got) + " present."
}

func itoa(n int) string {
	if n >= 0 && n < 10 {
		return string(rune('0' + n))
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// HostPrefix is what an error made now by host code (or the builtin
// scripts) starts with: "Failed to execute 'm' on 'I': " of the binding
// the page called (the outermost of those running above its innermost
// frame: one may call others), if any; else "".
func (rt *Runtime) HostPrefix() string {
	bi, got := len(rt.bindings)-1, ""
	for i := len(rt.frames) - 1; ; i-- {
		// (host bindings called with i+1 frames are above frame i)
		for ; bi >= 0 && rt.bindings[bi].frames > i; bi-- {
			got = rt.bindings[bi].prefix
		}
		if i < 0 {
			return got
		}
		fr := &rt.frames[i]
		if a := fr.fn.alt; a != nil && a.idl != nil {
			if fr.flags&frConstruct != 0 && a.idl.ctor != "" {
				got = a.idl.ctor
			} else if a.idl.method != "" {
				got = a.idl.method
			}
			continue
		}
		if f := fr.f; f.File == nil || !rt.builtinFiles[f.File.Name()] {
			return got // (the page's)
		}
	}
}

// CloneFunction is a new function doing what function o does (a host's
// or a closure: the same code, closing over the same), its name and
// length o's: for a binding two interfaces share, each its own.
func (rt *Runtime) CloneFunction(o *object.Object) *object.Object {
	f := fnOf(o)
	if f == nil || f.alt != nil && (f.alt.bound != nil || f.alt.idl != nil) {
		return nil
	}
	name, length := value.Undefined, value.Int(0)
	if p, ok := o.GetOwnProperty(rt.atoms.name); ok && p.Flags&object.IsAccessor == 0 {
		name = p.Value
	}
	if p, ok := o.GetOwnProperty(rt.atoms.length); ok && p.Flags&object.IsAccessor == 0 {
		length = p.Value
	}
	g := &Function{code: f.code, ctx: f.ctx}
	if f.alt != nil {
		a := *f.alt
		g.alt = &a
	}
	g.InitWithShape(rt.fnShape, []value.Value{length, name})
	g.SetProto(o.Proto())
	if o.IsCallable() {
		g.SetCallable()
	}
	if o.NoConstruct() {
		g.SetNoConstruct()
	}
	if o.Branded() {
		g.SetBranded()
	}
	return &g.Object
}

// WithHostPrefix is msg as an error host code makes now says it: with
// HostPrefix first, unless it says what failed already.
func (rt *Runtime) WithHostPrefix(msg string) string {
	if msg == "Illegal invocation" {
		return msg // (Blink's says no more)
	}
	if p := rt.HostPrefix(); p != "" && !strings.HasPrefix(msg, "Failed to execute ") && !strings.HasPrefix(msg, "Failed to construct ") && !strings.HasPrefix(msg, "Failed to set ") {
		return p + msg
	}
	return msg
}
