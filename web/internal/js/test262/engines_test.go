package test262

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// newEngine is zeropoint's engine.
type newEngine struct{}

func (newEngine) Name() string  { return "zeropoint" }
func (newEngine) New() Instance { return &newInst{rt: interp.New()} }

type newInst struct {
	rt   *interp.Runtime
	base string
	mods map[string]*interp.Module
}

func (n *newInst) SetBase(dir string) {
	n.base = dir
	n.rt.SetModuleResolver(func(ref *interp.Module, spec string) (*interp.Module, error) {
		dir := n.base
		if ref != nil {
			dir = filepath.Dir(ref.Name)
		}
		return n.load(filepath.Join(dir, spec), "")
	})
}

func (n *newInst) load(path, src string) (*interp.Module, error) {
	if m := n.mods[path]; m != nil {
		return m, nil
	}
	if src == "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		src = string(b)
	}
	m, err := n.rt.CompileModule(path, src)
	if err != nil {
		return nil, err
	}
	if n.mods == nil {
		n.mods = map[string]*interp.Module{}
	}
	n.mods[path] = m
	return m, nil
}

func (n *newInst) RunModule(path, src string) error {
	m, err := n.load(path, src)
	if err != nil {
		return compileErr(err)
	}
	if err := n.rt.LinkModule(m); err != nil {
		t := n.thrown(err)
		var th *Thrown
		if errors.As(t, &th) {
			return &ParseError{Name: th.Name, Msg: th.Msg}
		}
		return t
	}
	p, err := n.rt.EvaluateModule(m)
	if err != nil {
		return n.thrown(err)
	}
	if st, v := n.rt.PromiseState(p); st == "rejected" {
		return n.thrown(&interp.Error{Value: v})
	}
	return nil
}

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
	// IsHTMLDDA: an object like document.all, which called with no
	// argument or "" gives null.
	dda := rt.NewNative("IsHTMLDDA", 0, func(rt *interp.Runtime, _ value.Value, args []value.Value) (value.Value, *interp.Throw) {
		if len(args) == 0 {
			return value.Null, nil
		}
		if s := atom.StringOf(args[0]); s != nil && s.Len() == 0 {
			return value.Null, nil
		}
		return value.Undefined, nil
	})
	dda.SetHTMLDDA()
	h.DefineOwnProperty(rt.Atoms.InternString("IsHTMLDDA"), object.Property{Value: dda.Value(), Flags: object.Writable | object.Configurable})
	h.DefineOwnProperty(rt.Atoms.InternString("global"), object.Property{Value: rt.Global.Value(), Flags: object.Writable | object.Configurable})
	rt.Global.DefineOwnProperty(rt.Atoms.InternString("$262"), object.Property{Value: h.Value(), Flags: object.Writable | object.Configurable})
	return h
}

func (n *newInst) Run(name, src string) error {
	f, err := n.rt.Compile(name, src)
	if err != nil {
		return compileErr(err)
	}
	_, err = n.rt.Run(f)
	return n.thrown(err)
}

// compileErr is a compile error as the runner's.
func compileErr(err error) error {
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

// thrown is a run's error as the runner's.
func (n *newInst) thrown(err error) error {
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
