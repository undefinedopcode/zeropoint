package bench

import (
	"fmt"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// New is the new engine (web/internal/js).
type New struct{}

func (New) Name() string { return "new" }

func (New) Load(name, src string, doc *Node) (Run, error) {
	rt := interp.New()
	key := rt.Atoms.InternString
	rt.Global.DefineOwnProperty(key("document"), object.Property{Value: newDoc(rt, doc).Value(), Flags: object.Default})
	if _, err := rt.RunScript(name+".js", src); err != nil {
		return nil, err
	}
	fn, _ := rt.Global.Get(key("run"))
	if fn.IsUndefined() {
		return nil, fmt.Errorf("%s defines no run function", name)
	}
	return func(n int) (string, error) {
		v, err := rt.CallErr(fn, value.Undefined, value.Int(int32(n)))
		if err != nil {
			return "", err
		}
		s, th := rt.ToString(v)
		if th != nil {
			return "", fmt.Errorf("result not a string")
		}
		return s.String(), nil
	}, nil
}

// newDoc binds doc as the fork's binding does: one wrapper per node,
// with its host value, accessors on a shared prototype.
func newDoc(rt *interp.Runtime, doc *Node) *object.Object {
	key := rt.Atoms.InternString
	proto := rt.NewObject()
	wrappers := map[*Node]*object.Object{}
	wrap := func(n *Node) value.Value {
		if n == nil {
			return value.Null
		}
		if o, ok := wrappers[n]; ok {
			return o.Value()
		}
		o := object.New(rt.Realm, proto)
		o.SetHost(n)
		wrappers[n] = o
		return o.Value()
	}
	this := func(v value.Value) (*Node, *interp.Throw) {
		if o := object.Of(v); o != nil {
			if n, ok := o.Host().(*Node); ok {
				return n, nil
			}
		}
		return nil, rt.TypeError("Illegal invocation")
	}
	get := func(name string, f func(n *Node) value.Value) {
		g := rt.NewNative(name, 0, func(rt *interp.Runtime, t value.Value, _ []value.Value) (value.Value, *interp.Throw) {
			n, th := this(t)
			if th != nil {
				return value.Undefined, th
			}
			return f(n), nil
		})
		proto.DefineOwnProperty(key(name), object.Property{Getter: g.Value(), Setter: value.Undefined, Flags: object.IsAccessor | object.Enumerable | object.Configurable})
	}
	str := func(s string) value.Value { return atom.New(s).Value() }
	get("firstChild", func(n *Node) value.Value { return wrap(n.First) })
	get("nextSibling", func(n *Node) value.Value { return wrap(n.Next) })
	get("tagName", func(n *Node) value.Value { return str(n.Tag) })
	method := func(name string, f interp.Native) {
		m := rt.NewNative(name, 1, f)
		proto.DefineOwnProperty(key(name), object.Property{Value: m.Value(), Flags: object.Default})
	}
	argStr := func(args []value.Value, i int) (string, *interp.Throw) {
		v := value.Undefined
		if i < len(args) {
			v = args[i]
		}
		s, th := rt.ToString(v)
		if th != nil {
			return "", th
		}
		return s.String(), nil
	}
	method("getAttribute", func(rt *interp.Runtime, t value.Value, args []value.Value) (value.Value, *interp.Throw) {
		n, th := this(t)
		if th != nil {
			return value.Undefined, th
		}
		k, th := argStr(args, 0)
		if th != nil {
			return value.Undefined, th
		}
		v, ok := n.Attrs[k]
		if !ok {
			return value.Null, nil
		}
		return str(v), nil
	})
	method("setAttribute", func(rt *interp.Runtime, t value.Value, args []value.Value) (value.Value, *interp.Throw) {
		n, th := this(t)
		if th != nil {
			return value.Undefined, th
		}
		k, th := argStr(args, 0)
		if th != nil {
			return value.Undefined, th
		}
		v, th := argStr(args, 1)
		if th != nil {
			return value.Undefined, th
		}
		if n.Attrs == nil {
			n.Attrs = map[string]string{}
		}
		n.Attrs[k] = v
		return value.Undefined, nil
	})
	d := rt.NewObject()
	d.DefineOwnProperty(key("root"), object.Property{Value: wrap(doc), Flags: object.Default})
	return d
}
