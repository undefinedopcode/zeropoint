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
// was running.
type pcAt struct {
	f  *compiler.Func
	pc int32
}

// capture is the top max script frames' places, the innermost first.
func (rt *Runtime) capture(max int) []pcAt {
	n := min(len(rt.frames), max)
	if n == 0 {
		return nil
	}
	out := make([]pcAt, 0, n)
	for i := len(rt.frames) - 1; i >= 0 && len(out) < max; i-- {
		fr := &rt.frames[i]
		out = append(out, pcAt{fr.f, fr.pc - 1})
	}
	return out
}

func (p pcAt) frame() StackFrame {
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
	at := rt.capture(max)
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
	o.SetHost(&errorTag{at: rt.capture(stackLimit)})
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
	out := make([]StackFrame, len(t.at))
	for i, p := range t.at {
		out[i] = p.frame()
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
