//go:build !sobek

package web

// More of the platform's interfaces, for objects the DOM hands out:
// NamedNodeMap and Attr (element.attributes), ValidityState, and the
// prototypes of the style declarations, dataset and media query lists.

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// attrSym holds an Attr's element and name.
var attrSym = js.NewSlotKey("attr")

type attrRef struct {
	n    *dom.Node
	name string
	own  *loneAttr // made by createAttribute
}

// attrObj is the Attr for n's attribute name (one object each, so ===
// holds while it's there).
func (e *scriptEnv) attrObj(n *dom.Node, name string) *js.Object {
	k := attrRef{n: n, name: name}
	if o := e.attrs[k]; o != nil {
		return o
	}
	if e.attrs == nil {
		e.attrs = map[attrRef]*js.Object{}
	}
	o := e.vm.NewObjectWithProto(e.protos["Attr"])
	o.SetSlot(attrSym, k)
	e.attrs[k] = o
	return o
}

// loneAttrObj is a new Attr of no element's (createAttribute's).
func (e *scriptEnv) loneAttrObj(name string) *js.Object {
	o := e.vm.NewObjectWithProto(e.protos["Attr"])
	o.SetSlot(attrSym, attrRef{name: name, own: &loneAttr{}})
	return o
}

func attrOf(v js.Value) (attrRef, bool) {
	o := v.Object()
	ok := o != nil
	if !ok {
		return attrRef{}, false
	}
	sv := o.Slot(attrSym)
	if sv == nil {
		return attrRef{}, false
	}
	r, ok := sv.(attrRef)
	return r, ok
}

// setupAttrs makes Attr and NamedNodeMap, and element.attributes.
func (e *scriptEnv) setupAttrs(node, el *js.Object) {
	vm := e.vm
	at := e.ctor("Attr", node)
	this := func(c js.Call) attrRef {
		r, ok := attrOf(c.This)
		if !ok {
			panic(vm.TypeError("Illegal invocation"))
		}
		return r
	}
	get := func(name string, f func(r attrRef) any, set func(r attrRef, v js.Value)) {
		var s js.Value
		if set != nil {
			s = vm.ToValue(func(c js.Call) js.Value { set(this(c), c.Arg(0)); return js.Undefined })
		}
		at.DefineAccessor(name, vm.ToValue(func(c js.Call) js.Value { return e.value(f(this(c))) }).Object(), s.Object(), js.Enumerable|js.Configurable)
	}
	value := func(r attrRef) any {
		if r = r.resolve(); r.own != nil {
			return r.own.value
		}
		v, _ := attrValue(r.n, r.name)
		return v
	}
	setValue := func(r attrRef, v js.Value) {
		if r = r.resolve(); r.own != nil {
			r.own.value = v.String()
			return
		}
		r.n.SetAttr(r.name, v.String())
	}
	for _, k := range []string{"name", "localName", "nodeName"} {
		get(k, func(r attrRef) any { return r.name }, nil)
	}
	for _, k := range []string{"value", "nodeValue", "textContent"} {
		get(k, value, setValue)
	}
	get("nodeType", func(attrRef) any { return 2 }, nil)
	get("namespaceURI", func(attrRef) any { return nil }, nil)
	get("prefix", func(attrRef) any { return nil }, nil)
	get("ownerElement", func(r attrRef) any {
		if r = r.resolve(); r.own != nil {
			return nil
		}
		if _, ok := attrValue(r.n, r.name); ok {
			return r.n
		}
		return nil
	}, nil)
	get("specified", func(attrRef) any { return true }, nil)

	nm := e.ctor("NamedNodeMap", nil)
	mapOf := func(c js.Call) *dom.Node {
		ns, ok := listNodes(c.This)
		if !ok || len(ns) != 1 {
			panic(vm.TypeError("Illegal invocation"))
		}
		return ns[0]
	}
	// rel: a method called on another window's map runs that window's
	// (its Attrs are its own objects).
	rel := func(name string, f func(c js.Call) js.Value) func(c js.Call) js.Value {
		return func(c js.Call) js.Value {
			if v, ok := e.relevant(c, nm, name); ok {
				return v
			}
			return f(c)
		}
	}
	nm.DefineAccessor("length", vm.ToValue(func(c js.Call) js.Value {
		return vm.ToValue(len(mapOf(c).Attrs))
	}).Object(), nil, js.Enumerable|js.Configurable)
	nm.SetOperation("item", 0, rel("item", func(c js.Call) js.Value {
		n := mapOf(c)
		if i := c.Arg(0).ToInteger(); i >= 0 && i < int64(len(n.Attrs)) {
			return e.attrObj(n, n.Attrs[i].Name).Value()
		}
		return js.Null
	}))
	named := func(c js.Call) js.Value {
		n := mapOf(c)
		name := n.AttrName(c.Arg(len(c.Args) - 1).String())
		if _, ok := attrValue(n, name); ok {
			return e.attrObj(n, name).Value()
		}
		return js.Null
	}
	nm.Set("getNamedItem", vm.ToValue(rel("getNamedItem", named)))
	nm.Set("getNamedItemNS", vm.ToValue(rel("getNamedItemNS", named)))
	remove := func(c js.Call) js.Value {
		n := mapOf(c)
		name := n.AttrName(c.Arg(len(c.Args) - 1).String())
		if _, ok := attrValue(n, name); !ok {
			panic(e.domErr("NotFoundError", "No item with name '"+name+"' was found."))
		}
		a := e.attrObj(n, name)
		n.RemoveAttr(name)
		return a.Value()
	}
	nm.Set("removeNamedItem", vm.ToValue(rel("removeNamedItem", remove)))
	nm.Set("removeNamedItemNS", vm.ToValue(rel("removeNamedItemNS", remove)))
	var setNode func(n *dom.Node, arg js.Value) js.Value
	set := func(c js.Call) js.Value { return setNode(mapOf(c), c.Arg(0)) }
	setNode = func(n *dom.Node, arg js.Value) js.Value {
		r, ok := attrOf(arg)
		if !ok {
			panic(vm.TypeError("Failed to execute 'setNamedItem' on 'NamedNodeMap': parameter 1 is not of type 'Attr'."))
		}
		r = r.resolve()
		if r.n != nil && r.n != n {
			panic(e.domErr("InUseAttributeError", "The node provided is an attribute node that is already an attribute of another Element; attribute nodes must be explicitly cloned."))
		}
		var v string
		if r.own != nil {
			v = r.own.value
		} else {
			v, _ = attrValue(r.n, r.name)
		}
		var old js.Value = js.Null
		if _, had := attrValue(n, r.name); had {
			old = e.attrObj(n, r.name).Value()
		}
		n.SetAttr(r.name, v)
		if r.own != nil {
			r.own.el = n
			if e.attrs == nil {
				e.attrs = map[attrRef]*js.Object{}
			}
			e.attrs[attrRef{n: n, name: r.name}] = arg.Object()
		}
		return old
	}
	nm.Set("setNamedItem", vm.ToValue(rel("setNamedItem", set)))
	nm.Set("setNamedItemNS", vm.ToValue(rel("setNamedItemNS", set)))
	nm.DefineKey(vm.WellKnownSymbol("iterator").Key(), vm.Global().Get("Array").Object().Get("prototype").Object().Get("values"), js.Writable|js.Enumerable)

	// attributes: one live map per element, its Attrs by index and name.
	e.acc(el, "attributes", func(n *dom.Node) any {
		w := e.wrap(n).Object()
		m, _ := w.Slot(liveSym).(map[string]*js.Object)
		if o := m["attributes"]; o != nil {
			return o
		}
		o := vm.NewLiveCollection(nm, nil, func() int { return len(n.Attrs) }, func(i int) js.Value {
			if i < len(n.Attrs) {
				return e.attrObj(n, n.Attrs[i].Name).Value()
			}
			return js.Undefined
		}, func(name string) (js.Value, bool) {
			if _, ok := attrValue(n, name); ok {
				return e.attrObj(n, name).Value(), true
			}
			return js.Undefined, false
		}, func() []string {
			out := make([]string, 0, len(n.Attrs))
			for _, a := range n.Attrs {
				out = append(out, a.Name)
			}
			return out
		})
		o.SetSlot(listSym, listRef{nodes: []*dom.Node{n}})
		if m == nil {
			m = map[string]*js.Object{}
			w.SetSlot(liveSym, m)
		}
		m["attributes"] = o
		return o
	}, nil)
	e.method(el, "setAttributeNode", func(n *dom.Node, c js.Call) any { return setNode(n, c.Arg(0)) })
	e.method(el, "setAttributeNodeNS", func(n *dom.Node, c js.Call) any { return setNode(n, c.Arg(0)) })
	e.method(el, "getAttributeNode", func(n *dom.Node, c js.Call) any {
		name := n.AttrName(c.Arg(0).String())
		if _, ok := attrValue(n, name); ok {
			return e.attrObj(n, name)
		}
		return nil
	})
}

// validitySym holds a ValidityState's element.
var validitySym = js.NewSlotKey("validity")

// setupValidity makes ValidityState: a field is valid unless it's
// required and empty (the other constraints aren't checked yet).
func (e *scriptEnv) setupValidity(html *js.Object) {
	vm := e.vm
	p := e.ctor("ValidityState", nil)
	missing := func(c js.Call) bool {
		o := c.This.Object()
		var n *dom.Node
		if o != nil {
			if v := o.Slot(validitySym); v != nil {
				n, _ = v.(*dom.Node)
			}
		}
		if n == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		return e.valueMissing(n)
	}
	for _, k := range []string{"valueMissing", "typeMismatch", "patternMismatch", "tooLong", "tooShort", "rangeUnderflow",
		"rangeOverflow", "stepMismatch", "badInput", "customError", "valid"} {
		k := k
		p.DefineAccessor(k, vm.ToValue(func(c js.Call) js.Value {
			m := missing(c)
			switch k {
			case "valueMissing":
				return vm.ToValue(m)
			case "valid":
				return vm.ToValue(!m)
			}
			return vm.ToValue(false)
		}).Object(), nil, js.Enumerable|js.Configurable)
	}
	e.acc(html, "validity", func(n *dom.Node) any {
		o := vm.NewObjectWithProto(p)
		o.SetSlot(validitySym, n)
		return o
	}, nil)
}

// valueMissing says whether n is required and has no value (a box not
// ticked, a radio group with none chosen).
func (e *scriptEnv) valueMissing(n *dom.Node) bool {
	if !n.HasAttr("required") || !willValidate(n) || !(n.Is(atom.Input) || n.Is(atom.Textarea) || n.Is(atom.Select)) {
		return false
	}
	o := e.wrap(n).Object()
	if n.Is(atom.Input) {
		switch inputType(n) {
		case "checkbox":
			return !o.Get("checked").Truthy()
		case "radio":
			name := n.Attr("name")
			root := n
			for root.Parent != nil {
				root = root.Parent
			}
			ticked := root.Find(func(x *dom.Node) bool {
				return x.Is(atom.Input) && inputType(x) == "radio" && (x == n || name != "" && x.Attr("name") == name) &&
					e.wrap(x).Object().Get("checked").Truthy()
			})
			return ticked == nil
		}
	}
	return o.Get("value").String() == ""
}

// branded is a host object (a dynamic one, or a plain one) with kind's
// prototype.
func (e *scriptEnv) branded(o *js.Object, kind string) *js.Object {
	if p := e.protos[kind]; p != nil {
		o.SetProto(p)
	}
	return o
}

// mediaSym holds a MediaQueryList's query.
var mediaSym = js.NewSlotKey("media")

type mediaRef struct {
	q       string
	matches func() bool
}

// setupMediaQueryList gives MediaQueryList its members: media, matches,
// and the legacy addListener and removeListener (its events are
// EventTarget's; onchange is a handler property).
func (e *scriptEnv) setupMediaQueryList() {
	vm := e.vm
	p := e.protos["MediaQueryList"]
	this := func(c js.Call) mediaRef {
		if o := c.This.Object(); o != nil {
			if v := o.Slot(mediaSym); v != nil {
				if r, ok := v.(mediaRef); ok {
					return r
				}
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	p.DefineAccessor("media", vm.ToValue(func(c js.Call) js.Value { return vm.ToValue(this(c).q) }).Object(), nil, js.Enumerable|js.Configurable)
	p.DefineAccessor("matches", vm.ToValue(func(c js.Call) js.Value { return vm.ToValue(this(c).matches()) }).Object(), nil, js.Enumerable|js.Configurable)
	call := func(method string) func(c js.Call) js.Value {
		return func(c js.Call) js.Value {
			this(c)
			if f, ok := assertFunction(vm.ToObject(c.This).Get(method)); ok && !c.Arg(0).IsNull() {
				f(c.This, vm.ToValue("change"), c.Arg(0))
			}
			return js.Undefined
		}
	}
	p.Set("addListener", vm.ToValue(call("addEventListener")))
	p.Set("removeListener", vm.ToValue(call("removeEventListener")))
	e.handlerProps(p, "change")
}
