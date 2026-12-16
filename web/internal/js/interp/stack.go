package interp

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// StackFrame is a script frame on the call stack.
type StackFrame struct {
	Func string // its function's name ("" for a script's or module's top level, or an anonymous function)
	File string
	Line int // from 1 (0: not known)
	Col  int
}

// String is the frame as V8 prints it, without the "at ".
func (f StackFrame) String() string {
	loc := f.File
	if f.Line > 0 {
		loc += ":" + strconv.Itoa(f.Line) + ":" + strconv.Itoa(f.Col)
	}
	if f.Func == "" {
		return loc
	}
	return f.Func + " (" + loc + ")"
}

// stackLimit is how many frames an error keeps (Error.stackTraceLimit's
// default in V8).
const stackLimit = 10

// pcAt is a frame's place: its code and a pc inside the instruction it
// was running; or (f nil) a native's, named as V8 names it
// ("Array.map", "new Promise").
type pcAt struct {
	f      *compiler.Func
	pc     int32
	native string
}

// nativeAt is a native call running: the function, its receiver, how
// many script frames there were when it began, and whether it's a new.
type nativeAt struct {
	fn     *Function
	this   value.Value
	frames int32
	isNew  bool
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
			if n := &rt.natives[ni]; !n.fn.alt.api {
				out = append(out, pcAt{native: rt.nativeName(n)})
			}
		}
		if i >= 0 && natives && len(out) < max {
			// (the one it called directly, outside those)
			if n, ok := rt.inNative(&rt.frames[i]); ok && !n.fn.alt.api {
				out = append(out, pcAt{native: rt.nativeName(&n)})
			}
		}
		if i >= 0 && len(out) < max {
			fr := &rt.frames[i]
			// (with natives, an error's: not the builtin scripts' frames,
			// which are the browser's own, as a web API's natives are)
			if !natives || fr.f.File == nil || !rt.builtinFiles[fr.f.File.Name()] {
				out = append(out, pcAt{f: fr.f, pc: fr.pc - 1})
			}
		}
	}
	return out
}

// nativeName is a native's frame's name, as V8's: its receiver's type
// and its name ("Array.map"), "new" and its name for a construction.
func (rt *Runtime) nativeName(n *nativeAt) string {
	name := ""
	if p, ok := n.fn.GetOwnProperty(rt.atoms.name); ok && p.Flags&object.IsAccessor == 0 {
		if s := atom.StringOf(p.Value); s != nil {
			name = s.String()
		}
	}
	if n.isNew {
		return "new " + name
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

func (p pcAt) frame() StackFrame {
	if p.f == nil {
		return StackFrame{Func: p.native, File: "<anonymous>"}
	}
	var sf StackFrame
	if p.f.Name != nil && !p.f.Script && p.f.Mod == nil {
		sf.Func = p.f.Name.String()
	}
	if p.f.File != nil {
		sf.File = p.f.File.Name()
	}
	pos := p.f.Position(int(p.pc))
	sf.Line, sf.Col = pos.Line, pos.Column
	return sf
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
		out[i] = p.frame()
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
func (rt *Runtime) newErrorTag(o *object.Object) {
	o.SetHost(&errorTag{at: rt.capture(stackLimit, true)})
	o.DefineOwnProperty(rt.atoms.stack, object.Property{Getter: rt.stackGet.Value(), Setter: rt.stackSet.Value(), Flags: object.IsAccessor | object.Configurable})
}

// setupStack makes the stack property's accessors (one pair for all
// the realms: they run in their caller's).
func (rt *Runtime) setupStack() {
	if rt.stackGet != nil {
		return
	}
	rt.stackGet = rt.NewNative("stack", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o := object.Of(this)
		if o == nil {
			return value.Undefined, nil
		}
		t, ok := o.Host().(*errorTag)
		if !ok {
			return value.Undefined, nil
		}
		if !t.made {
			t.text, t.made = atom.New(rt.stackText(o, t.at)).Value(), true
			t.at = nil
		}
		return t.text, nil
	})
	rt.stackSet = rt.NewNative("stack", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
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
		b.WriteString(p.frame().String())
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
			out = append(out, p.frame())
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
