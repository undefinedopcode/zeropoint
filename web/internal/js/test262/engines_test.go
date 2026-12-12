package test262

import (
	"errors"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// forkEngine is web/internal/sobek.
type forkEngine struct{}

func (forkEngine) Name() string  { return "fork" }
func (forkEngine) New() Instance { return &forkInst{vm: sobek.New()} }

type forkInst struct{ vm *sobek.Runtime }

func (f *forkInst) Interrupt() { f.vm.Interrupt("timeout") }

func (f *forkInst) SetPrint(p func(string)) {
	f.vm.Set("print", func(c sobek.FunctionCall) sobek.Value {
		p(c.Argument(0).String())
		return sobek.Undefined()
	})
	// $262.detachArrayBuffer, which typed array tests need
	h := f.vm.NewObject()
	h.Set("detachArrayBuffer", func(c sobek.FunctionCall) sobek.Value {
		if b, ok := c.Argument(0).Export().(sobek.ArrayBuffer); ok {
			b.Detach()
			return sobek.Undefined()
		}
		panic(f.vm.NewTypeError("detachArrayBuffer() is called with incompatible argument"))
	})
	f.vm.Set("$262", h)
}

func (f *forkInst) Run(name, src string) error {
	prg, err := sobek.Compile(name, src, false)
	if err != nil {
		var re *sobek.CompilerReferenceError
		if errors.As(err, &re) {
			return &ParseError{Name: "ReferenceError", Msg: err.Error()}
		}
		return &ParseError{Name: "SyntaxError", Msg: err.Error()}
	}
	_, err = f.vm.RunProgram(prg)
	if err == nil {
		return nil
	}
	var se *sobek.CompilerSyntaxError
	var re *sobek.CompilerReferenceError
	var ex *sobek.Exception
	switch {
	case errors.As(err, &se):
		return &ParseError{Name: "SyntaxError", Msg: se.Error()}
	case errors.As(err, &re):
		return &ParseError{Name: "ReferenceError", Msg: re.Error()}
	case errors.As(err, &ex):
		name := ""
		if o, ok := ex.Value().(*sobek.Object); ok {
			if c, ok := o.Get("constructor").(*sobek.Object); ok && c != nil {
				name = c.Get("name").String()
			}
		}
		return &Thrown{Name: name, Msg: ex.Error()}
	}
	return err
}

// newEngine is the new engine.
type newEngine struct{}

func (newEngine) Name() string  { return "new" }
func (newEngine) New() Instance { return &newInst{rt: interp.New()} }

type newInst struct{ rt *interp.Runtime }

func (n *newInst) Interrupt() { n.rt.Interrupt() }

func (n *newInst) SetPrint(p func(string)) {
	f := n.rt.NewNative("print", 1, func(rt *interp.Runtime, _ value.Value, args []value.Value) (value.Value, *interp.Throw) {
		s := "undefined"
		if len(args) > 0 {
			if v, th := rt.ToString(args[0]); th == nil {
				s = v.String()
			}
		}
		p(s)
		return value.Undefined, nil
	})
	n.rt.Global.DefineOwnProperty(n.rt.Atoms.InternString("print"), object.Property{Value: f.Value(), Flags: object.Writable | object.Configurable})
	newHost(n.rt)
}

// newHost defines $262 in rt's current realm (detachArrayBuffer,
// evalScript, global, createRealm), returning it.
func newHost(rt *interp.Runtime) *object.Object {
	h := rt.NewObject()
	def := func(name string, length int, fn interp.Native) {
		f := rt.NewNative(name, length, fn)
		h.DefineOwnProperty(rt.Atoms.InternString(name), object.Property{Value: f.Value(), Flags: object.Writable | object.Configurable})
	}
	def("detachArrayBuffer", 1, func(rt *interp.Runtime, _ value.Value, args []value.Value) (value.Value, *interp.Throw) {
		if len(args) == 0 || !rt.DetachArrayBuffer(args[0]) {
			return value.Undefined, rt.TypeError("detachArrayBuffer() is called with incompatible argument")
		}
		return value.Undefined, nil
	})
	def("evalScript", 1, func(rt *interp.Runtime, _ value.Value, args []value.Value) (value.Value, *interp.Throw) {
		var src string
		if len(args) > 0 {
			if s := atom.StringOf(args[0]); s != nil {
				src = s.String()
			}
		}
		return rt.EvalScript("evalScript", src)
	})
	def("createRealm", 0, func(rt *interp.Runtime, _ value.Value, _ []value.Value) (value.Value, *interp.Throw) {
		var h *object.Object
		rt.WithRealm(rt.NewRealm(), func() {
			h = newHost(rt)
		})
		return h.Value(), nil
	})
	h.DefineOwnProperty(rt.Atoms.InternString("global"), object.Property{Value: rt.Global.Value(), Flags: object.Writable | object.Configurable})
	rt.Global.DefineOwnProperty(rt.Atoms.InternString("$262"), object.Property{Value: h.Value(), Flags: object.Writable | object.Configurable})
	return h
}

func (n *newInst) Run(name, src string) error {
	f, err := n.rt.Compile(name, src)
	if err != nil {
		var u *compiler.Unsupported
		var se *compiler.SyntaxError
		var pl parser.ErrorList
		var pe *parser.Error
		switch {
		case errors.As(err, &u):
			return &Unsupported{What: u.What}
		case errors.As(err, &se):
			return &ParseError{Name: "SyntaxError", Msg: se.Msg}
		case errors.As(err, &pl), errors.As(err, &pe):
			return &ParseError{Name: "SyntaxError", Msg: err.Error()}
		}
		if strings.HasPrefix(err.Error(), "SyntaxError") {
			return &ParseError{Name: "SyntaxError", Msg: err.Error()}
		}
		return err
	}
	_, err = n.rt.Run(f)
	var e *interp.Error
	if errors.As(err, &e) {
		name := ""
		if o := object.Of(e.Value); o != nil {
			c, _ := n.rt.Get(e.Value, n.rt.Atoms.InternString("constructor"))
			if nv, _ := n.rt.Get(c, n.rt.Atoms.InternString("name")); atom.StringOf(nv) != nil {
				name = atom.StringOf(nv).String()
			}
		}
		_ = value.Undefined
		if i := strings.Index(e.Error(), "unsupported: "); i >= 0 {
			return &Unsupported{What: e.Error()[i+13:]}
		}
		return &Thrown{Name: name, Msg: e.Error()}
	}
	return err
}
