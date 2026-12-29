package interp

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// StackFrame is a script frame on the call stack.
type StackFrame struct {
	Func string // as V8 names it ("thrower", "Object.method", "new Klass", "eval"; "" for a script's or module's top level, or an anonymous function)
	File string // its script's name, or for an eval's code where it was made ("eval at f (app.js:1:2), <anonymous>")
	Line int    // from 1 (0: not known)
	Col  int
	// What a CallSite says of it: its function's own name, its
	// receiver's type, whether it's a construction, eval's code, a
	// native's, a function's called with no receiver of its own.
	FuncName, TypeName             string
	IsNew, IsEval, IsNative, IsTop bool
	// ScriptName is its script's name ("" for an eval's).
	ScriptName string
}

// String is the frame as V8 prints it, without the "at ".
func (f StackFrame) String() string {
	loc := f.File
	if f.Line > 0 {
		loc += ":" + strconv.Itoa(f.Line) + ":" + strconv.Itoa(f.Col)
	}
	switch {
	case f.Func == "":
		return loc
	case loc == "":
		return f.Func // ("async Promise.all (index 1)")
	}
	return f.Func + " (" + loc + ")"
}

// stackLimit is how many frames an error keeps (Error.stackTraceLimit's
// default in V8).
const stackLimit = 10

// pcAt is a frame's place: its code and a pc inside the instruction it
// was running, its receiver, whether it's a construction; or (f nil) a
// native's, named as V8 names it ("Array.map", "new Promise").
type pcAt struct {
	f      *compiler.Func
	pc     int32
	native string
	this   value.Value
	fn     *Function
	isNew  bool
	async  bool // an async function's, awaiting (or a combinator's: native "Promise.all (index 1)")
}

// nativeAt is a native call running: the function, its receiver, how
// many script frames there were when it began, and whether it's a new.
type nativeAt struct {
	fn     *Function
	this   value.Value
	frames int32
	isNew  bool
	name   string // what its frame's called, if not by its function's name
}

// inNative is the native fr's in a call to (frInNative), from its call
// instruction: OpCall callee, argBase, argc, the receiver below argBase.
func (rt *Runtime) inNative(fr *frame) (nativeAt, bool) {
	if fr.flags&frInNative == 0 || fr.f == nil {
		return nativeAt{}, false
	}
	pc, code := int(fr.pc)-4, fr.f.Code
	if pc < 0 || pc+3 >= len(code) || compiler.Op(code[pc]&0xff) != compiler.OpCall {
		return nativeAt{}, false
	}
	ci, ri := int(fr.base)+int(code[pc+1]), int(fr.base)+int(code[pc+2])-1
	if ri < 0 || ci >= len(rt.stack) || ri >= len(rt.stack) {
		return nativeAt{}, false
	}
	fn := fnOfValue(rt.stack[ci])
	if fn == nil || fn.alt == nil {
		return nativeAt{}, false
	}
	return nativeAt{fn: fn, this: rt.stack[ri]}, true
}

// popNative ends the innermost native call, letting go of its function
// and receiver (which would otherwise live on in the slice's array).
func (rt *Runtime) popNative() {
	n := len(rt.natives) - 1
	rt.natives[n] = nativeAt{}
	rt.natives = rt.natives[:n]
}

// capture is the top max frames' places (the script's, and with
// natives the natives' between them), the innermost first.
func (rt *Runtime) capture(max int, natives bool) []pcAt {
	if len(rt.frames) == 0 && (!natives || len(rt.natives) == 0) {
		return nil
	}
	out := make([]pcAt, 0, min(len(rt.frames)+len(rt.natives), max))
	ni := -1
	if natives {
		ni = len(rt.natives) - 1
		// (not the error's constructor's own frame, as V8 leaves it out)
		if ni >= 0 && rt.natives[ni].isNew && int(rt.natives[ni].frames) == len(rt.frames) {
			ni--
		}
	}
	for i := len(rt.frames) - 1; i >= -1 && len(out) < max; i-- {
		// (the natives called from frame i: begun with i+1 frames)
		for ; ni >= 0 && int(rt.natives[ni].frames) > i+1; ni-- {
		}
		for ; ni >= 0 && int(rt.natives[ni].frames) == i+1 && len(out) < max; ni-- {
			if n := &rt.natives[ni]; !n.fn.alt.api && !n.fn.alt.hidden {
				out = append(out, pcAt{native: rt.nativeName(n), fn: n.fn, this: n.this, isNew: n.isNew})
			}
		}
		if i >= 0 && natives && len(out) < max {
			// (the one it called directly, outside those)
			if n, ok := rt.inNative(&rt.frames[i]); ok && !n.fn.alt.api && !n.fn.alt.hidden {
				out = append(out, pcAt{native: rt.nativeName(&n), fn: n.fn, this: n.this})
			}
		}
		if i >= 0 && len(out) < max {
			fr := &rt.frames[i]
			// (with natives, an error's: not the builtin scripts' frames,
			// which are the browser's own, as a web API's natives are)
			if fr.flags&frAsyncInit != 0 {
				// (an async function's call: its body's frame is above)
			} else if !natives || fr.f.File == nil || !rt.builtinFiles[fr.f.File.Name()] {
				out = append(out, pcAt{f: fr.f, pc: fr.pc - 1, this: fr.this, fn: fr.fn, isNew: fr.flags&frConstruct != 0})
			}
		}
	}
	if natives && rt.asyncBottom != nil && len(out) < max {
		out = append(out, rt.asyncFrames(rt.asyncBottom, max-len(out))...)
	}
	return out
}

// nativeName is a native's frame's name, as V8's: its receiver's type
// and its name ("Array.map"), "new" and its name for a construction.
func (rt *Runtime) nativeName(n *nativeAt) string {
	if n.name != "" {
		return n.name
	}
	name := ""
	if p, ok := n.fn.GetOwnProperty(rt.atoms.name); ok && p.Flags&object.IsAccessor == 0 {
		if s := atom.StringOf(p.Value); s != nil {
			name = s.String()
		}
	}
	if n.isNew {
		return "new " + name
	}
	if strings.HasPrefix(name, "get ") || strings.HasPrefix(name, "set ") {
		return name // (an accessor's: V8 names no type)
	}
	if t := rt.receiverName(n.this); t != "" {
		return t + "." + name
	}
	return name
}

// receiverName is a receiver's type, as V8 shows it in a stack: its
// Symbol.toStringTag, else its constructor's name (looked for in data
// properties only, not through proxies), else "Object" ("" for
// undefined and null; "Proxy" for a proxy).
func (rt *Runtime) receiverName(v value.Value) string {
	o := object.Of(v)
	if o == nil {
		switch {
		case v.IsNullish():
			return ""
		case atom.StringOf(v) != nil:
			return "String"
		case v.IsNumber():
			return "Number"
		case v.IsBool():
			return "Boolean"
		}
		return ""
	}
	if o.IsProxy() {
		return "Proxy"
	}
	if fnOf(o) != nil {
		// (a function's its name, as V8 has it: Object.setPrototypeOf,
		// Klass.stat)
		if p, ok := o.GetOwnProperty(rt.atoms.name); ok && p.Flags&object.IsAccessor == 0 {
			if s := atom.StringOf(p.Value); s != nil && s.String() != "" {
				return s.String()
			}
		}
	}
	str := func(k atom.Atom, fn bool) string {
		for p := o; p != nil && !p.IsProxy(); p = p.Proto() {
			prop, ok := p.GetOwnProperty(k)
			if !ok {
				continue
			}
			if prop.Flags&object.IsAccessor != 0 {
				return ""
			}
			if fn {
				f := fnOfValue(prop.Value)
				if f == nil {
					return ""
				}
				if np, ok := f.GetOwnProperty(rt.atoms.name); ok && np.Flags&object.IsAccessor == 0 {
					if s := atom.StringOf(np.Value); s != nil {
						return s.String()
					}
				}
				return ""
			}
			if s := atom.StringOf(prop.Value); s != nil {
				return s.String()
			}
			return ""
		}
		return ""
	}
	if t := str(rt.sym.toStringTag.Atom(), false); t != "" {
		return t
	}
	if t := str(rt.atoms.constructor, true); t != "" {
		return t
	}
	return "Object"
}

// frame is a place as V8 shows it: its function's name (an anonymous
// one's inferred), with its receiver's type for a method's ("Object.m",
// "Klass.m"), "new" for a construction's, "eval" for an eval's code;
// where it is (an eval's code's, where the eval was).
func (rt *Runtime) frame(p pcAt) StackFrame {
	if p.f == nil {
		if p.async {
			return StackFrame{Func: "async " + p.native, IsNative: true}
		}
		return StackFrame{Func: p.native, File: "<anonymous>", IsNative: true}
	}
	f := p.f
	var sf StackFrame
	name := ""
	if f.Name != nil {
		name = f.Name.String()
	}
	if name == "" && p.fn != nil {
		// (a computed key's: known when it's made)
		if n, ok := p.fn.GetOwnProperty(rt.atoms.name); ok && n.Flags&object.IsAccessor == 0 && n.Value.Kind() == value.KindString {
			name = atom.StringOf(n.Value).String()
		}
	}
	if name == "" {
		name = f.Inferred
	}
	if f.File != nil {
		sf.File = f.File.Name()
		sf.ScriptName = sf.File
		if o := f.File.Origin(); o != "" {
			// (Function's code is "(function anonymous(…) {…})")
			if f.Script || name == "anonymous" && sf.File == "Function" {
				name = "eval"
			}
			sf.File, sf.ScriptName, sf.IsEval = o+", <anonymous>", "", true
		} else if f.Script || f.Mod != nil {
			name = ""
		}
		if s := f.File.SourceURL(); s != "" {
			sf.File, sf.ScriptName = s, s
		}
	}
	sf.FuncName = name
	o := object.Of(p.this)
	switch {
	case p.isNew:
		sf.IsNew = true
		sf.Func = "new " + cmp.Or(name, "<anonymous>")
	case f.Script || f.Mod != nil || p.this.IsNullish() || o == rt.Global:
		// (an arrow's: the receiver it was called with, as V8's)
		sf.IsTop = true
		sf.Func = name
	default:
		t := rt.receiverName(p.this)
		sf.TypeName = t
		switch {
		case strings.HasPrefix(name, "get ") || strings.HasPrefix(name, "set ") || strings.HasPrefix(name, "["):
			sf.Func = name
		case name == "":
			sf.Func = t + ".<anonymous>"
		case t == "" || strings.HasPrefix(name, t+"."):
			sf.Func = name
		default:
			sf.Func = t + "." + name
		}
	}
	if p.async {
		sf.Func = "async " + sf.Func
	}
	pos := f.Position(int(p.pc))
	sf.Line, sf.Col = pos.Line, pos.Column
	return sf
}

// asyncFrames are the places of what awaits async function g, as V8
// adds them to a stack (at most max): each async function awaiting the
// last's promise, each combinator (Promise.all) it's an element of, in
// turn, while each promise has that one reaction alone.
func (rt *Runtime) asyncFrames(g *generator, max int) []pcAt {
	var out []pcAt
	if g.promise == nil {
		return nil
	}
	p, hops := g.promise.p, 0
	for len(out) < max && p != nil && len(p.reactions) == 1 {
		r := p.reactions[0]
		if w := r.awaiter; w != nil && w.fn != nil && w.fn.code != nil && w.promise != nil {
			out = append(out, pcAt{f: w.fn.code, pc: w.pc - 1, this: w.this, fn: w.fn, async: true})
			p = w.promise.p
			continue
		}
		var e *combiElem
		for _, h := range [2]value.Value{r.onF, r.onR} {
			if fn := fnOfValue(h); fn != nil && fn.alt != nil && fn.alt.elem != nil {
				e = fn.alt.elem
			}
		}
		if e == nil {
			// (a then's: its promise is what's awaited, if anything is)
			if r.cap == nil || r.cap.p == nil || hops > 100 {
				break
			}
			p, hops = r.cap.p, hops+1
			continue
		}
		out = append(out, pcAt{native: "Promise." + e.kind + " (index " + strconv.Itoa(e.index) + ")", async: true})
		p = e.cap.p
	}
	return out
}

// evalOrigin is where an eval or Function called now is made, as V8
// says it: "eval at" its caller's name (or "<anonymous>") and where
// in its script it is (not shifted as the script's place in its page
// shifts its positions).
func (rt *Runtime) evalOrigin() string {
	if len(rt.frames) == 0 {
		return ""
	}
	fr := &rt.frames[len(rt.frames)-1]
	f := fr.f
	sf := rt.frame(pcAt{f: f, pc: fr.pc - 1, this: fr.this, fn: fr.fn})
	loc := sf.File
	if f.File != nil && f.File.Origin() != "" && f.File.SourceURL() != "" {
		return "eval at <anonymous> (" + loc + ")"
	}
	if f.File != nil && f.File.Origin() == "" {
		pos := f.File.Unshifted(f.Position(int(fr.pc - 1)))
		loc += ":" + strconv.Itoa(pos.Line) + ":" + strconv.Itoa(pos.Column)
	} else if sf.Line > 0 {
		loc += ":" + strconv.Itoa(sf.Line) + ":" + strconv.Itoa(sf.Col)
	}
	return "eval at " + cmp.Or(sf.FuncName, "<anonymous>") + " (" + loc + ")"
}

// CaptureStack is the script frames on the call stack (at most max: all
// if max <= 0), the innermost first.
func (rt *Runtime) CaptureStack(max int) []StackFrame {
	if max <= 0 {
		max = len(rt.frames)
	}
	at := rt.capture(max, false)
	out := make([]StackFrame, len(at))
	for i, p := range at {
		out[i] = rt.frame(p)
	}
	return out
}

// errorTag is an error object's host value (marking it one, for its
// class name and Error.isError): where it was made, for its stack.
type errorTag struct {
	at   []pcAt
	text value.Value // its stack, once made (or as set)
	made bool
}

// newErrorTag marks o an error made here.
// (Error.stackTraceLimit says how many frames it keeps: with none, if
// it's not a number, it has no stack.)
func (rt *Runtime) newErrorTag(o *object.Object) {
	n := rt.traceLimit()
	if n < 0 {
		o.SetHost(&errorTag{})
		return
	}
	o.SetHost(&errorTag{at: rt.capture(n, true)})
	o.DefineOwnProperty(rt.atoms.stack, object.Property{Getter: rt.stackGet.Value(), Setter: rt.stackSet.Value(), Flags: object.IsAccessor | object.Configurable})
}

// setupStack makes the stack property's accessors (one pair for all
// the realms: they run in their caller's).
func (rt *Runtime) setupStack() {
	if rt.stackGet != nil {
		return
	}
	rt.stackGet = rt.NewNative("", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o := object.Of(this)
		if o == nil {
			return value.Undefined, nil
		}
		t, ok := o.Host().(*errorTag)
		if !ok {
			return value.Undefined, nil
		}
		if !t.made {
			v, th := rt.stackValue(o, t.at)
			if th != nil {
				return value.Undefined, th
			}
			t.text, t.made = v, true
			t.at = nil
		}
		return t.text, nil
	})
	rt.stackSet = rt.NewNative("", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if o := object.Of(this); o != nil {
			if t, ok := o.Host().(*errorTag); ok {
				t.text, t.made, t.at = arg(args, 0), true, nil
			}
		}
		return value.Undefined, nil
	})
	rt.stackGet.alt.realm, rt.stackSet.alt.realm = anyRealm, anyRealm
}

// stackText is an error's stack: "Name: message" and a line a frame.
func (rt *Runtime) stackText(o *object.Object, at []pcAt) string {
	var b strings.Builder
	b.WriteString(rt.errorHeader(o))
	for _, p := range at {
		b.WriteString("\n    at ")
		b.WriteString(rt.frame(p).String())
	}
	return b.String()
}

// errorHeader is "Name: message" for an error, from data properties
// only (it runs no script code).
func (rt *Runtime) errorHeader(o *object.Object) string {
	str := func(k atom.Atom, def string) string {
		for p := o; p != nil; p = p.Proto() {
			if p.IsProxy() {
				return def
			}
			if prop, ok := p.GetOwnProperty(k); ok {
				if prop.Flags&object.IsAccessor != 0 || prop.Value.IsUndefined() {
					return def
				}
				if s := atom.StringOf(prop.Value); s != nil {
					return s.String()
				}
				return rt.describe(prop.Value)
			}
		}
		return def
	}
	name, msg := str(rt.atoms.name, "Error"), str(rt.atoms.message, "")
	switch {
	case name == "":
		return msg
	case msg == "":
		return name
	}
	return name + ": " + msg
}

// ErrorFrames are the frames an error was made in, the innermost first
// (nil if v isn't an error this runtime made).
func (rt *Runtime) ErrorFrames(v value.Value) []StackFrame {
	o := object.Of(v)
	if o == nil {
		return nil
	}
	t, ok := o.Host().(*errorTag)
	if !ok {
		return nil
	}
	out := make([]StackFrame, 0, len(t.at))
	for _, p := range t.at {
		if p.f != nil { // (the script's frames)
			out = append(out, rt.frame(p))
		}
	}
	return out
}

// Stack is an error's stack text ("" if v isn't an error this runtime
// made, or its stack was set to something else).
func (rt *Runtime) Stack(v value.Value) string {
	o := object.Of(v)
	if o == nil {
		return ""
	}
	t, ok := o.Host().(*errorTag)
	if !ok {
		return ""
	}
	if !t.made {
		t.text, t.made = atom.New(rt.stackText(o, t.at)).Value(), true
	}
	if s := atom.StringOf(t.text); s != nil {
		return s.String()
	}
	return ""
}

// nativeFnName is the name of the native function running now (the
// innermost), "" if none is (or it can't be told).
func (rt *Runtime) nativeFnName() string {
	var fn *Function
	if n := len(rt.natives); n > 0 && int(rt.natives[n-1].frames) == len(rt.frames) {
		fn = rt.natives[n-1].fn
	} else if len(rt.frames) > 0 {
		if at, ok := rt.inNative(&rt.frames[len(rt.frames)-1]); ok {
			fn = at.fn
		}
	}
	if fn == nil {
		return ""
	}
	if p, ok := fn.GetOwnProperty(rt.atoms.name); ok && p.Flags&object.IsAccessor == 0 {
		if s := atom.StringOf(p.Value); s != nil {
			return s.String()
		}
	}
	return ""
}

// IsBuiltin says whether name is a script MarkBuiltin marked.
func (rt *Runtime) IsBuiltin(name string) bool { return rt.builtinFiles[name] }

// CalledByBuiltin says whether what called the native function running is
// a built-in script's code (not a page's, nor the host).
func (rt *Runtime) CalledByBuiltin() bool {
	if len(rt.frames) == 0 {
		return false
	}
	f := rt.frames[len(rt.frames)-1].f
	return f != nil && f.File != nil && rt.builtinFiles[f.File.Name()]
}
