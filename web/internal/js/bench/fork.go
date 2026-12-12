package bench

import (
	"fmt"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// Fork is the engine zeropoint uses today, web/internal/sobek.
type Fork struct{}

func (Fork) Name() string { return "fork" }

func (Fork) Load(name, src string, doc *Node) (Run, error) {
	vm := sobek.New()
	vm.Set("document", forkDoc(vm, doc))
	if _, err := vm.RunScript(name+".js", src); err != nil {
		return nil, err
	}
	fn, ok := sobek.AssertFunction(vm.Get("run"))
	if !ok {
		return nil, fmt.Errorf("%s defines no run function", name)
	}
	return func(n int) (string, error) {
		v, err := fn(sobek.Undefined(), vm.ToValue(n))
		if err != nil {
			return "", err
		}
		return v.String(), nil
	}, nil
}

// forkDoc binds doc as the web layer binds nodes (web/zscriptdom.go).
func forkDoc(vm *sobek.Runtime, doc *Node) *sobek.Object {
	proto := vm.NewObject()
	wrappers := map[*Node]*sobek.Object{}
	var wrap func(n *Node) sobek.Value
	wrap = func(n *Node) sobek.Value {
		if n == nil {
			return sobek.Null()
		}
		if o, ok := wrappers[n]; ok {
			return o
		}
		o := vm.CreateObject(proto)
		if !o.SetHost(n) {
			panic("bench: the fork's objects take no host value")
		}
		wrappers[n] = o
		return o
	}
	this := func(c sobek.FunctionCall) *Node {
		if o, ok := c.This.(*sobek.Object); ok {
			if n, ok := o.Host().(*Node); ok {
				return n
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	get := func(name string, f func(n *Node) sobek.Value) {
		proto.DefineAccessorProperty(name, vm.ToValue(func(c sobek.FunctionCall) sobek.Value { return f(this(c)) }),
			nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	get("firstChild", func(n *Node) sobek.Value { return wrap(n.First) })
	get("nextSibling", func(n *Node) sobek.Value { return wrap(n.Next) })
	get("tagName", func(n *Node) sobek.Value { return vm.ToValue(n.Tag) })
	proto.Set("getAttribute", func(c sobek.FunctionCall) sobek.Value {
		v, ok := this(c).Attrs[c.Argument(0).String()]
		if !ok {
			return sobek.Null()
		}
		return vm.ToValue(v)
	})
	proto.Set("setAttribute", func(c sobek.FunctionCall) sobek.Value {
		n := this(c)
		if n.Attrs == nil {
			n.Attrs = map[string]string{}
		}
		n.Attrs[c.Argument(0).String()] = c.Argument(1).String()
		return sobek.Undefined()
	})
	d := vm.NewObject()
	d.Set("root", wrap(doc))
	return d
}
