package interp

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// V8's stack trace API: Error.stackTraceLimit, Error.captureStackTrace,
// and Error.prepareStackTrace, which is given the frames as CallSites.

// traceLimit is Error.stackTraceLimit as a count of frames (-1: it's not
// a number, and errors made have no stack).
func (rt *Runtime) traceLimit() int {
	if rt.errCtor == nil {
		return stackLimit
	}
	p, ok := rt.errCtor.GetOwnProperty(rt.atoms.stackTraceLimit)
	if !ok || p.Flags&object.IsAccessor != 0 || !p.Value.IsNumber() {
		return -1
	}
	f := p.Value.Float64()
	switch {
	case math.IsNaN(f) || f <= 0:
		return 0
	case f > 1000:
		return 1000
	}
	return int(f)
}

// setupCaptureStack defines Error.stackTraceLimit and
// Error.captureStackTrace on the Error constructor.
func (rt *Runtime) setupCaptureStack(errCtor *Function) {
	errCtor.DefineOwnProperty(rt.atoms.stackTraceLimit, object.Property{Value: value.Int(stackLimit), Flags: object.Writable | object.Enumerable | object.Configurable})
	var self *Function
	self = rt.method(&errCtor.Object, "captureStackTrace", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o := object.Of(arg(args, 0))
		if o == nil {
			return value.Undefined, rt.typeError("Invalid argument")
		}
		n := rt.traceLimit()
		if n < 0 {
			return value.Undefined, nil
		}
		at := rt.capture(len(rt.frames)+len(rt.natives)+1, true)
		// (not its own frame; none above the last call of the function
		// it's given, nor that, if it's on the stack: none if it isn't)
		if len(at) > 0 && at[0].fn == self {
			at = at[1:]
		}
		if fn := fnOfValue(arg(args, 1)); fn != nil {
			i := 0
			for i < len(at) && at[i].fn != fn {
				i++
			}
			at = at[min(i+1, len(at)):]
		}
		at = at[:min(n, len(at))]
		v, th := rt.stackValue(o, at)
		if th != nil {
			return value.Undefined, th
		}
		o.DefineOwnProperty(rt.atoms.stack, object.Property{Value: v, Flags: object.Writable | object.Configurable})
		return value.Undefined, nil
	})
}

// stackValue is an error's stack: Error.prepareStackTrace's result for
// it and its frames' CallSites, if that's a function (and not running
// already), else the text V8 makes.
func (rt *Runtime) stackValue(o *object.Object, at []pcAt) (value.Value, *Throw) {
	if rt.errCtor != nil && !rt.preparing {
		if p, ok := rt.errCtor.GetOwnProperty(rt.atoms.prepareStackTrace); ok && p.Flags&object.IsAccessor == 0 && fnOfValue(p.Value) != nil {
			sites := make([]value.Value, len(at))
			for i, a := range at {
				sites[i] = rt.callSite(a).Value()
			}
			rt.preparing = true
			defer func() { rt.preparing = false }()
			return rt.Call(p.Value, rt.errCtor.Value(), []value.Value{o.Value(), rt.NewArray(sites).Value()})
		}
	}
	return atom.New(rt.stackText(o, at)).Value(), nil
}

// callSiteHost is a CallSite's frame.
type callSiteHost struct {
	sf     StackFrame
	this   value.Value
	fn     *Function
	strict bool
}

// callSite is a CallSite for a frame.
func (rt *Runtime) callSite(a pcAt) *object.Object {
	if rt.callSiteProto == nil {
		rt.callSiteProto = rt.makeCallSiteProto()
	}
	o := object.New(rt.Realm, rt.callSiteProto)
	h := &callSiteHost{sf: rt.frame(a), this: a.this, fn: a.fn}
	if a.f != nil {
		h.strict = a.f.Strict
	}
	o.SetHost(h)
	return o
}

func (rt *Runtime) makeCallSiteProto() *object.Object {
	p := object.New(rt.Realm, rt.ObjectProto)
	str := func(s string) value.Value {
		if s == "" {
			return value.Null
		}
		return atom.New(s).Value()
	}
	num := func(n int) value.Value {
		if n <= 0 {
			return value.Null
		}
		return value.Int(int32(n))
	}
	def := func(name string, get func(h *callSiteHost) value.Value) {
		rt.method(p, name, 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
			o := object.Of(this)
			h, ok := o.Host().(*callSiteHost)
			if o == nil || !ok {
				return value.Undefined, rt.typeError("CallSite method %s expects CallSite as receiver", name)
			}
			return get(h), nil
		})
	}
	def("getThis", func(h *callSiteHost) value.Value {
		if h.strict {
			return value.Undefined
		}
		return h.this
	})
	def("getFunction", func(h *callSiteHost) value.Value {
		if h.strict || h.fn == nil {
			return value.Undefined
		}
		return h.fn.Value()
	})
	def("getTypeName", func(h *callSiteHost) value.Value {
		if h.sf.IsTop {
			return value.Null
		}
		return str(h.sf.TypeName)
	})
	def("getFunctionName", func(h *callSiteHost) value.Value {
		if h.sf.IsNative {
			return str(h.fnName())
		}
		return str(h.sf.FuncName)
	})
	def("getMethodName", func(h *callSiteHost) value.Value { return str(rt.methodName(h)) })
	def("getFileName", func(h *callSiteHost) value.Value {
		if h.sf.IsNative || h.sf.IsEval {
			return value.Undefined
		}
		return str(h.sf.ScriptName)
	})
	def("getScriptNameOrSourceURL", func(h *callSiteHost) value.Value { return str(h.sf.ScriptName) })
	def("getLineNumber", func(h *callSiteHost) value.Value { return num(h.sf.Line) })
	def("getColumnNumber", func(h *callSiteHost) value.Value { return num(h.sf.Col) })
	def("getEvalOrigin", func(h *callSiteHost) value.Value {
		if !h.sf.IsEval {
			return value.Undefined
		}
		return atom.New(h.sf.File[:len(h.sf.File)-len(", <anonymous>")]).Value()
	})
	def("isToplevel", func(h *callSiteHost) value.Value { return value.Bool(h.sf.IsTop) })
	def("isEval", func(h *callSiteHost) value.Value { return value.Bool(h.sf.IsEval) })
	def("isNative", func(h *callSiteHost) value.Value { return value.False })
	def("isConstructor", func(h *callSiteHost) value.Value { return value.Bool(h.sf.IsNew) })
	def("isAsync", func(h *callSiteHost) value.Value { return value.False })
	def("isPromiseAll", func(h *callSiteHost) value.Value { return value.False })
	def("getPromiseIndex", func(h *callSiteHost) value.Value { return value.Null })
	def("toString", func(h *callSiteHost) value.Value { return atom.New(h.sf.String()).Value() })
	return p
}

// fnName is a native frame's function's name ("map" for Array.map).
func (h *callSiteHost) fnName() string {
	s := h.sf.Func
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' || s[i] == ' ' {
			return s[i+1:]
		}
	}
	return s
}

// methodName is the name of the receiver's property (its own or
// inherited, a data property) that holds the frame's function, as V8
// finds it: the function's own name first.
func (rt *Runtime) methodName(h *callSiteHost) string {
	o := object.Of(h.this)
	if o == nil || h.fn == nil {
		return ""
	}
	fv := h.fn.Value()
	name := h.sf.FuncName
	if h.sf.IsNative {
		name = h.fnName()
	}
	if name != "" {
		if p, ok := o.GetOwnProperty(rt.key(name)); ok && p.Flags&object.IsAccessor == 0 && p.Value == fv {
			return name
		}
	}
	for q, depth := o, 0; q != nil && !q.IsProxy() && depth < 32; q, depth = q.Proto(), depth+1 {
		for _, k := range q.OwnKeys() {
			if s := rt.Atoms.Name(k); s != nil && !rt.Atoms.IsSymbol(k) {
				if p, ok := q.GetOwnProperty(k); ok && p.Flags&object.IsAccessor == 0 && p.Value == fv {
					return s.String()
				}
			}
		}
	}
	return ""
}
