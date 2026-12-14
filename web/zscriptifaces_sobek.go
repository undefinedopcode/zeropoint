//go:build sobek

package web

// More of the platform's interfaces, for objects the DOM hands out:
// NamedNodeMap and Attr (element.attributes), ValidityState, and the
// prototypes of the style declarations, dataset and media query lists.

import (
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
	"golang.org/x/net/html/atom"
)

// attrSym holds an Attr's element and name.
var attrSym = sobek.NewPrivateSymbol("attr")

type attrRef struct {
	n    *dom.Node
	name string
	own  *loneAttr // made by createAttribute
}

// attrObj is the Attr for n's attribute name (one object each, so ===
// holds while it's there).
func (e *scriptEnv) attrObj(n *dom.Node, name string) *sobek.Object {
	k := attrRef{n: n, name: name}
	if o := e.attrs[k]; o != nil {
		return o
	}
	if e.attrs == nil {
		e.attrs = map[attrRef]*sobek.Object{}
	}
	o := e.vm.CreateObject(e.protos["Attr"])
	o.DefineDataPropertySymbol(attrSym, e.vm.ToValue(k), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	e.attrs[k] = o
	return o
}

// loneAttrObj is a new Attr of no element's (createAttribute's).
func (e *scriptEnv) loneAttrObj(name string) *sobek.Object {
	o := e.vm.CreateObject(e.protos["Attr"])
	o.DefineDataPropertySymbol(attrSym, e.vm.ToValue(attrRef{name: name, own: &loneAttr{}}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	return o
}

func attrOf(v sobek.Value) (attrRef, bool) {
	o, ok := v.(*sobek.Object)
	if !ok {
		return attrRef{}, false
	}
	sv := o.GetSymbol(attrSym)
	if sv == nil {
		return attrRef{}, false
	}
	r, ok := sv.Export().(attrRef)
	return r, ok
}

// setupAttrs makes Attr and NamedNodeMap, and element.attributes.
func (e *scriptEnv) setupAttrs(node, el *sobek.Object) {
	vm := e.vm
	at := e.ctor("Attr", node)
	this := func(c sobek.FunctionCall) attrRef {
		r, ok := attrOf(c.This)
		if !ok {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return r
	}
	get := func(name string, f func(r attrRef) any, set func(r attrRef, v sobek.Value)) {
		var s sobek.Value
		if set != nil {
			s = vm.ToValue(func(c sobek.FunctionCall) sobek.Value { set(this(c), c.Argument(0)); return sobek.Undefined() })
		}
		at.DefineAccessorProperty(name, vm.ToValue(func(c sobek.FunctionCall) sobek.Value { return e.value(f(this(c))) }), s,
			sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	value := func(r attrRef) any {
		if r = r.resolve(); r.own != nil {
			return r.own.value
		}
		v, _ := attrValue(r.n, r.name)
		return v
	}
	setValue := func(r attrRef, v sobek.Value) {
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
	mapOf := func(c sobek.FunctionCall) *dom.Node {
		ns, ok := listNodes(c.This)
		if !ok || len(ns) != 1 {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return ns[0]
	}
	nm.DefineAccessorProperty("length", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(len(mapOf(c).Attrs))
	}), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	nm.Set("item", func(c sobek.FunctionCall) sobek.Value {
		n := mapOf(c)
		if i := c.Argument(0).ToInteger(); i >= 0 && i < int64(len(n.Attrs)) {
			return e.attrObj(n, n.Attrs[i].Name)
		}
		return sobek.Null()
	})
	named := func(c sobek.FunctionCall) sobek.Value {
		n := mapOf(c)
		name := n.AttrName(c.Argument(len(c.Arguments) - 1).String())
		if _, ok := attrValue(n, name); ok {
			return e.attrObj(n, name)
		}
		return sobek.Null()
	}
	nm.Set("getNamedItem", named)
	nm.Set("getNamedItemNS", named)
	remove := func(c sobek.FunctionCall) sobek.Value {
		n := mapOf(c)
		name := n.AttrName(c.Argument(len(c.Arguments) - 1).String())
		if _, ok := attrValue(n, name); !ok {
			panic(e.domErr("NotFoundError", "No item with name '"+name+"' was found."))
		}
		a := e.attrObj(n, name)
		n.RemoveAttr(name)
		return a
	}
	nm.Set("removeNamedItem", remove)
	nm.Set("removeNamedItemNS", remove)
	var setNode func(n *dom.Node, arg sobek.Value) sobek.Value
	set := func(c sobek.FunctionCall) sobek.Value { return setNode(mapOf(c), c.Argument(0)) }
	setNode = func(n *dom.Node, arg sobek.Value) sobek.Value {
		r, ok := attrOf(arg)
		if !ok {
			panic(vm.NewTypeError("Failed to execute 'setNamedItem' on 'NamedNodeMap': parameter 1 is not of type 'Attr'."))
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
		var old sobek.Value = sobek.Null()
		if _, had := attrValue(n, r.name); had {
			old = e.attrObj(n, r.name)
		}
		n.SetAttr(r.name, v)
		if r.own != nil {
			r.own.el = n
			if e.attrs == nil {
				e.attrs = map[attrRef]*sobek.Object{}
			}
			e.attrs[attrRef{n: n, name: r.name}] = arg.(*sobek.Object)
		}
		return old
	}
	nm.Set("setNamedItem", set)
	nm.Set("setNamedItemNS", set)
	nm.DefineDataPropertySymbol(sobek.SymIterator, vm.Get("Array").(*sobek.Object).Get("prototype").(*sobek.Object).Get("values"),
		sobek.FLAG_TRUE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)

	e.acc(el, "attributes", func(n *dom.Node) any {
		o := vm.CreateObject(nm)
		o.DefineDataPropertySymbol(listSym, vm.ToValue(listRef{[]*dom.Node{n}}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		for i, a := range n.Attrs {
			o.DefineDataProperty(strconv.Itoa(i), e.attrObj(n, a.Name), sobek.FLAG_FALSE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
		}
		for _, a := range n.Attrs {
			if o.Get(a.Name) == nil {
				o.DefineDataProperty(a.Name, e.attrObj(n, a.Name), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
			}
		}
		return o
	}, nil)
	e.method(el, "setAttributeNode", func(n *dom.Node, c sobek.FunctionCall) any { return setNode(n, c.Argument(0)) })
	e.method(el, "setAttributeNodeNS", func(n *dom.Node, c sobek.FunctionCall) any { return setNode(n, c.Argument(0)) })
	e.method(el, "getAttributeNode", func(n *dom.Node, c sobek.FunctionCall) any {
		name := n.AttrName(c.Argument(0).String())
		if _, ok := attrValue(n, name); ok {
			return e.attrObj(n, name)
		}
		return nil
	})
}

// validitySym holds a ValidityState's element.
var validitySym = sobek.NewPrivateSymbol("validity")

// setupValidity makes ValidityState, for the constraints formvalid.go
// checks.
func (e *scriptEnv) setupValidity(html *sobek.Object) {
	vm := e.vm
	p := e.ctor("ValidityState", nil)
	flags := func(c sobek.FunctionCall) validityFlags {
		o, _ := c.This.(*sobek.Object)
		var n *dom.Node
		if o != nil {
			if v := o.GetSymbol(validitySym); v != nil {
				n, _ = v.Export().(*dom.Node)
			}
		}
		if n == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return e.validity(n)
	}
	for _, k := range []string{"valueMissing", "typeMismatch", "patternMismatch", "tooLong", "tooShort", "rangeUnderflow",
		"rangeOverflow", "stepMismatch", "badInput", "customError", "valid"} {
		k := k
		p.DefineAccessorProperty(k, vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			return vm.ToValue(flags(c).get(k))
		}), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	e.acc(html, "validity", func(n *dom.Node) any {
		o := vm.CreateObject(p)
		o.DefineDataPropertySymbol(validitySym, vm.ToValue(n), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return o
	}, nil)
}

// valueMissing says whether n is required and has no value (a box not
// ticked, a radio group with none chosen).
func (e *scriptEnv) valueMissing(n *dom.Node) bool {
	if !n.HasAttr("required") || !willValidate(n) || !(n.Is(atom.Input) || n.Is(atom.Textarea) || n.Is(atom.Select)) {
		return false
	}
	o := e.wrap(n).(*sobek.Object)
	if n.Is(atom.Input) {
		switch inputType(n) {
		case "checkbox":
			return !o.Get("checked").ToBoolean()
		case "radio":
			name := n.Attr("name")
			root := n
			for root.Parent != nil {
				root = root.Parent
			}
			ticked := root.Find(func(x *dom.Node) bool {
				return x.Is(atom.Input) && inputType(x) == "radio" && (x == n || name != "" && x.Attr("name") == name) &&
					e.wrap(x).(*sobek.Object).Get("checked").ToBoolean()
			})
			return ticked == nil
		}
	}
	return o.Get("value").String() == ""
}

// branded is a host object (a dynamic one, or a plain one) with kind's
// prototype.
func (e *scriptEnv) branded(o *sobek.Object, kind string) *sobek.Object {
	if p := e.protos[kind]; p != nil {
		o.SetPrototype(p)
	}
	return o
}

// mediaSym holds a MediaQueryList's query.
var mediaSym = sobek.NewPrivateSymbol("media")

type mediaRef struct {
	q       string
	matches func() bool
	// watched: it has a change listener, and is checked each frame
	// (mediaChanges); last is whether it matched when last checked.
	watched, last bool
	obj           *sobek.Object
}

// setupMediaQueryList gives MediaQueryList its members: media, matches,
// and the legacy addListener and removeListener (its events are
// EventTarget's; onchange is a handler property).
func (e *scriptEnv) setupMediaQueryList() {
	vm := e.vm
	p := e.protos["MediaQueryList"]
	this := func(c sobek.FunctionCall) *mediaRef {
		if o, ok := c.This.(*sobek.Object); ok {
			if v := o.GetSymbol(mediaSym); v != nil {
				if r, ok := v.Export().(*mediaRef); ok {
					return r
				}
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	p.DefineAccessorProperty("media", vm.ToValue(func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(this(c).q) }), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	p.DefineAccessorProperty("matches", vm.ToValue(func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(this(c).matches()) }), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	call := func(method string) func(c sobek.FunctionCall) sobek.Value {
		return func(c sobek.FunctionCall) sobek.Value {
			this(c)
			if f, ok := sobek.AssertFunction(c.This.ToObject(vm).Get(method)); ok && !sobek.IsNull(c.Argument(0)) {
				f(c.This, vm.ToValue("change"), c.Argument(0))
			}
			return sobek.Undefined()
		}
	}
	p.Set("addListener", call("addEventListener"))
	p.Set("removeListener", call("removeEventListener"))
	e.handlerProps(p, "change")
}

// loneAttr is an Attr made by createAttribute: its value till it's
// set on an element (el), then the element's attribute.
type loneAttr struct {
	value string
	el    *dom.Node
}

// resolve is r as it stands: a created Attr that's been set on an
// element is that element's.
func (r attrRef) resolve() attrRef {
	if r.own != nil && r.own.el != nil {
		return attrRef{n: r.own.el, name: r.name}
	}
	return r
}

// validity is n's ValidityState.
func (e *scriptEnv) validity(n *dom.Node) validityFlags {
	var f validityFlags
	f.valueMissing = e.valueMissing(n)
	f.customError = e.custom[n] != ""
	if n.Is(atom.Input) {
		inputConstraints(&f, n, inputType(n), e.wrap(n).(*sobek.Object).Get("value").String(), e.patternMatches)
	}
	return f
}

// patternMatches says whether all of v matches pattern p (a pattern
// that doesn't compile matches anything). (HTML compiles it with the v
// flag; this engine has u.)
func (e *scriptEnv) patternMatches(p, v string) bool {
	vm := e.vm
	// (the pattern must compile on its own: "a)(b" doesn't escape the group)
	if _, err := vm.New(vm.Get("RegExp"), vm.ToValue(p), vm.ToValue("u")); err != nil {
		return true
	}
	rx, err := vm.New(vm.Get("RegExp"), vm.ToValue("^(?:"+p+")$"), vm.ToValue("u"))
	if err != nil {
		return true
	}
	test, ok := sobek.AssertFunction(rx.Get("test"))
	if !ok {
		return true
	}
	r, err := test(rx, vm.ToValue(v))
	return err != nil || r.ToBoolean()
}
