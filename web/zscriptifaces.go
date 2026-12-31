package web

// More of the platform's interfaces, for objects the DOM hands out:
// NamedNodeMap and Attr (element.attributes), ValidityState, and the
// prototypes of the style declarations, dataset and media query lists.

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// attrSym holds an Attr's *attrState.
var attrSym = js.NewSlotKey("attr")

// attrKey names an element's attribute: its namespace and qualified
// name.
type attrKey struct {
	n        *dom.Node
	ns, name string
}

// attrState is what an Attr object stands for: n's attribute ns/name
// while n is set, or (n nil) an attribute of no element's, its value
// held here (createAttribute's, or one removed from its element).
type attrState struct {
	attrKey
	value string
	node  *dom.Node // it as a node, in the document it was made in
}

// attrStateOf is what the Attr that n (an AttributeNode) is says.
func (e *scriptEnv) attrStateOf(n *dom.Node) *attrState {
	if o, ok := e.wrapperOf(n); ok {
		if a := attrOf(o.Value()); a != nil {
			return a
		}
	}
	return &attrState{node: n}
}

// attrOwner is the element whose attribute n (an AttributeNode) is, or nil.
func (e *scriptEnv) attrOwner(n *dom.Node) *dom.Node {
	if n.Type == dom.AttributeNode {
		if a := e.attrStateOf(n); a.index() >= 0 {
			return a.n
		}
	}
	return nil
}

// inTree is n, or for an Attr the element it's on, if any.
func (e *scriptEnv) inTree(n *dom.Node) *dom.Node {
	if el := e.attrOwner(n); el != nil {
		return el
	}
	return n
}

// newAttr is a new Attr with a's name, on a's element, in d.
func (e *scriptEnv) newAttr(d *dom.Document, a *attrState) *js.Object {
	o := e.vm.NewObjectWithProto(e.protos["Attr"])
	a.node = d.NewAttribute(a.name)
	o.SetSlot(attrSym, a)
	e.bindNode(o, a.node)
	e.setWrapper(a.node, o)
	return o
}

// lone takes a off its element, with what it was there.
func (a *attrState) lone(value string) {
	if d := a.n.Doc(); d != nil && a.node != nil {
		a.node.Adopt(d)
	}
	a.value, a.n = value, nil
}

// attrCopy is a copy of the Attr n for d, on no element.
func (e *scriptEnv) attrCopy(n *dom.Node, d *dom.Document) js.Value {
	a := e.attrStateOf(n)
	return e.newAttr(d, &attrState{attrKey: attrKey{ns: a.ns, name: a.name}, value: a.get()}).Value()
}

// index is the attribute's index in its element's, or -1.
func (a *attrState) index() int {
	if a.n == nil {
		return -1
	}
	for i, x := range a.n.Attrs {
		if x.Name == a.name && x.NS == a.ns {
			return i
		}
	}
	return -1
}

func (a *attrState) local() string { return dom.Attr{Name: a.name, NS: a.ns}.Local() }

func (a *attrState) prefix() string { return dom.Attr{Name: a.name, NS: a.ns}.Prefix() }

func (a *attrState) get() string {
	if i := a.index(); i >= 0 {
		return a.n.Attrs[i].Value
	}
	return a.value
}

// attrObj is the Attr for n's i'th attribute (one object each, so ===
// holds while it's there).
func (e *scriptEnv) attrObj(n *dom.Node, i int) *js.Object {
	k := attrKey{n: n, ns: n.Attrs[i].NS, name: n.Attrs[i].Name}
	if o := e.attrs[k]; o != nil {
		return o
	}
	if e.attrs == nil {
		e.attrs = map[attrKey]*js.Object{}
	}
	o := e.newAttr(e.docOf(n), &attrState{attrKey: k})
	e.attrs[k] = o
	return o
}

// loneAttrObj is a new Attr of d's, of no element's (createAttribute's).
func (e *scriptEnv) loneAttrObj(d *dom.Document, ns, name string) *js.Object {
	return e.newAttr(d, &attrState{attrKey: attrKey{ns: ns, name: name}})
}

func attrOf(v js.Value) *attrState {
	if o := v.Object(); o != nil {
		a, _ := o.Slot(attrSym).(*attrState)
		return a
	}
	return nil
}

// removeAttr removes n's i'th attribute, its Attr (if one was made)
// keeping the value, and returns that Attr (made now if need be).
func (e *scriptEnv) removeAttr(n *dom.Node, i int) *js.Object {
	o := e.attrObj(n, i)
	a := attrOf(o.Value())
	delete(e.attrs, a.attrKey)
	a.lone(n.Attrs[i].Value)
	n.RemoveAttrAt(i)
	return o
}

// dropAttr removes n's i'th attribute, detaching its Attr if one was
// made.
func (e *scriptEnv) dropAttr(n *dom.Node, i int) {
	k := attrKey{n: n, ns: n.Attrs[i].NS, name: n.Attrs[i].Name}
	if o := e.attrs[k]; o != nil {
		a := attrOf(o.Value())
		a.lone(n.Attrs[i].Value)
		delete(e.attrs, k)
	}
	n.RemoveAttrAt(i)
}

// setupAttrs makes Attr and NamedNodeMap, and element.attributes.
func (e *scriptEnv) setupAttrs(node, el *js.Object) {
	vm := e.vm
	at := e.ctor("Attr", node)
	this := func(c js.Call) *attrState {
		a := attrOf(c.This)
		if a == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		return a
	}
	get := func(name string, f func(a *attrState) any, set func(a *attrState, v js.Value)) {
		var s js.Value
		if set != nil {
			s = vm.ToValue(func(c js.Call) js.Value { set(this(c), c.Arg(0)); return js.Undefined })
		}
		at.DefineAccessor(name, vm.ToValue(func(c js.Call) js.Value { return e.value(f(this(c))) }).Object(), s.Object(), js.Enumerable|js.Configurable)
	}
	value := func(a *attrState) any { return a.get() }
	setValue := func(a *attrState, v js.Value, how string) {
		if a.index() >= 0 {
			s := e.trustAttr(a.n, a.ns, a.local(), v, "set the '"+how+"' property on '"+map[bool]string{true: "Attr", false: "Node"}[how == "value"]+"'")
			if i := a.index(); i >= 0 { // (the default policy may have taken it out)
				a.n.SetAttrAt(i, s)
			} else {
				a.value = s
			}
			return
		}
		a.value = v.String()
	}
	e.setAttrValue = setValue
	get("namespaceURI", func(a *attrState) any { return nsValue(a.ns) }, nil)
	get("prefix", func(a *attrState) any {
		if p := a.prefix(); p != "" {
			return p
		}
		return nil
	}, nil)
	get("localName", func(a *attrState) any { return a.local() }, nil)
	get("name", func(a *attrState) any { return a.name }, nil)
	get("value", value, func(a *attrState, v js.Value) { setValue(a, v, "value") })
	get("ownerElement", func(a *attrState) any {
		if a.index() >= 0 {
			return a.n
		}
		return nil
	}, nil)
	get("specified", func(*attrState) any { return true }, nil)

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
	relFn := func(name string, f func(c js.Call) js.Value) func(c js.Call) js.Value {
		return func(c js.Call) js.Value {
			if v, ok := e.relevant(c, nm, name); ok {
				return v
			}
			return f(c)
		}
	}
	rel := func(name string, f func(c js.Call) js.Value) js.Value { return vm.ToValue(relFn(name, f)) }
	nm.DefineAccessor("length", vm.ToValue(func(c js.Call) js.Value {
		return vm.ToValue(len(mapOf(c).Attrs))
	}).Object(), nil, js.Enumerable|js.Configurable)
	nm.SetOperation("item", 0, relFn("item", func(c js.Call) js.Value {
		n := mapOf(c)
		if i := c.Arg(0).ToInteger(); i >= 0 && i < int64(len(n.Attrs)) {
			return e.attrObj(n, int(i)).Value()
		}
		return js.Null
	}))
	// byName and byNS find an attribute: getAttribute's way (its
	// qualified name) and getAttributeNS's (namespace, local name).
	byName := func(n *dom.Node, q string) int { return n.AttrIndex(n.AttrName(q)) }
	byNS := func(n *dom.Node, c js.Call) int { return n.AttrIndexNS(nsArg(c.Arg(0)), c.Arg(1).String()) }
	orNull := func(n *dom.Node, i int) js.Value {
		if i < 0 {
			return js.Null
		}
		return e.attrObj(n, i).Value()
	}
	nm.Set("getNamedItem", rel("getNamedItem", func(c js.Call) js.Value {
		n := mapOf(c)
		return orNull(n, byName(n, c.Arg(0).String()))
	}))
	nm.Set("getNamedItemNS", rel("getNamedItemNS", func(c js.Call) js.Value {
		n := mapOf(c)
		return orNull(n, byNS(n, c))
	}))
	notFound := func(name string) {
		panic(e.domErr("NotFoundError", "Failed to execute 'removeNamedItem' on 'NamedNodeMap': No item with name '"+name+"' was found."))
	}
	nm.Set("removeNamedItem", rel("removeNamedItem", func(c js.Call) js.Value {
		n := mapOf(c)
		i := byName(n, c.Arg(0).String())
		if i < 0 {
			notFound(c.Arg(0).String())
		}
		return e.removeAttr(n, i).Value()
	}))
	nm.Set("removeNamedItemNS", rel("removeNamedItemNS", func(c js.Call) js.Value {
		n := mapOf(c)
		i := byNS(n, c)
		if i < 0 {
			notFound(c.Arg(1).String())
		}
		return e.removeAttr(n, i).Value()
	}))
	// setNode is setAttributeNode (and setNamedItem): attr made n's,
	// replacing the one of its namespace and local name; that one, or
	// null.
	setNode := func(n *dom.Node, arg js.Value, method string) js.Value {
		a := attrOf(arg)
		if a == nil {
			panic(vm.TypeError("Failed to execute '" + method + "': parameter 1 is not of type 'Attr'."))
		}
		v := a.get()
		if len(e.envOf(n).csp) > 0 {
			v = e.trustAttr(n, a.ns, a.local(), js.Str(v), "execute '"+method+"'")
		}
		if i := a.index(); i >= 0 && a.n != n {
			panic(e.domErr("InUseAttributeError", "Failed to execute '"+method+"': The node provided is an attribute node that is already an attribute of another Element; attribute nodes must be explicitly cloned."))
		}
		if a.n == n && a.index() >= 0 {
			return arg
		}
		old := js.Null
		if i := n.AttrIndexNS(a.ns, a.local()); i >= 0 {
			// replaced in place: the old Attr detached, the new one there
			o := e.attrObj(n, i)
			oa := attrOf(o.Value())
			delete(e.attrs, oa.attrKey)
			oa.lone(n.Attrs[i].Value)
			old = o.Value()
			n.Attrs[i].Name = a.name
			n.SetAttrAt(i, v)
		} else {
			n.SetAttrNS(a.ns, a.prefix(), a.local(), v)
		}
		a.n = n
		if e.attrs == nil {
			e.attrs = map[attrKey]*js.Object{}
		}
		e.attrs[a.attrKey] = arg.Object()
		return old
	}
	nm.Set("setNamedItem", rel("setNamedItem", func(c js.Call) js.Value { return setNode(mapOf(c), c.Arg(0), "setNamedItem' on 'NamedNodeMap") }))
	nm.Set("setNamedItemNS", rel("setNamedItemNS", func(c js.Call) js.Value { return setNode(mapOf(c), c.Arg(0), "setNamedItemNS' on 'NamedNodeMap") }))
	nm.DefineKey(vm.WellKnownSymbol("iterator").Key(), vm.Global().Get("Array").Object().Get("prototype").Object().Get("values"), js.Writable|js.Configurable)

	// attributes: one live map per element, its Attrs by index and name.
	e.acc(el, "attributes", func(n *dom.Node) any {
		w := e.wrap(n).Object()
		m, _ := w.Slot(liveSym).(map[string]*js.Object)
		if o := m["attributes"]; o != nil {
			return o
		}
		o := vm.NewLiveCollection(nm, nil, func() int { return len(n.Attrs) }, func(i int) js.Value {
			if i < len(n.Attrs) {
				return e.attrObj(n, i).Value()
			}
			return js.Undefined
		}, func(name string) (js.Value, bool) {
			if i := byName(n, name); i >= 0 {
				return e.attrObj(n, i).Value(), true
			}
			return js.Undefined, false
		}, func() []string {
			out := make([]string, 0, len(n.Attrs))
			htmlLower := n.Namespace == "" && n.IsHTMLDoc()
			for i, a := range n.Attrs {
				// (an HTML element's names with capitals can't be got by
				// name, so aren't listed; nor are names listed already)
				if htmlLower && asciiLower(a.Name) != a.Name || n.AttrIndex(a.Name) != i {
					continue
				}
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
	e.method(el, "setAttributeNode", func(n *dom.Node, c js.Call) any {
		return setNode(n, c.Arg(0), "setAttributeNode' on 'Element")
	})
	e.method(el, "setAttributeNodeNS", func(n *dom.Node, c js.Call) any {
		return setNode(n, c.Arg(0), "setAttributeNodeNS' on 'Element")
	})
	e.method(el, "getAttributeNode", func(n *dom.Node, c js.Call) any { return orNull(n, byName(n, c.Arg(0).String())) })
	e.method(el, "getAttributeNodeNS", func(n *dom.Node, c js.Call) any { return orNull(n, byNS(n, c)) })
	e.method(el, "removeAttributeNode", func(n *dom.Node, c js.Call) any {
		a := attrOf(c.Arg(0))
		if a == nil {
			panic(vm.TypeError("Failed to execute 'removeAttributeNode' on 'Element': parameter 1 is not of type 'Attr'."))
		}
		i := a.index()
		if i < 0 || a.n != n {
			panic(e.domErr("NotFoundError", "Failed to execute 'removeAttributeNode' on 'Element': The node provided is owned by another element."))
		}
		return e.removeAttr(n, i)
	})
	// The attribute methods by name and namespace.
	e.method(el, "getAttribute", func(n *dom.Node, c js.Call) any {
		if i := byName(n, c.Arg(0).String()); i >= 0 {
			return n.Attrs[i].Value
		}
		return nil
	})
	e.method(el, "getAttributeNS", func(n *dom.Node, c js.Call) any {
		if i := byNS(n, c); i >= 0 {
			return n.Attrs[i].Value
		}
		return nil
	})
	e.method(el, "hasAttribute", func(n *dom.Node, c js.Call) any { return byName(n, c.Arg(0).String()) >= 0 })
	e.method(el, "hasAttributes", func(n *dom.Node, _ js.Call) any { return len(n.Attrs) > 0 })
	e.method(el, "hasAttributeNS", func(n *dom.Node, c js.Call) any { return byNS(n, c) >= 0 })
	e.method(el, "setAttribute", func(n *dom.Node, c js.Call) any {
		name := c.Arg(0).String()
		if !validAttrName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'setAttribute' on 'Element': '"+name+"' is not a valid attribute name."))
		}
		lname := name
		if n.Namespace == "" && n.IsHTMLDoc() {
			lname = asciiLower(name)
		}
		v := e.trustAttr(n, "", lname, c.Arg(1), "execute 'setAttribute' on 'Element'")
		if strings.HasPrefix(asciiLower(name), "on") {
			e.onGen++
		}
		if i := byName(n, name); i >= 0 {
			n.SetAttrAt(i, v) // (of whatever namespace)
		} else {
			n.SetAttr(name, v)
		}
		return js.Undefined
	})
	e.method(el, "setAttributeNS", func(n *dom.Node, c js.Call) any {
		ns, prefix, local := e.validateNS("'setAttributeNS' on 'Element'", nsArg(c.Arg(0)), c.Arg(1).String(), true)
		v := e.trustAttr(n, ns, local, c.Arg(2), "execute 'setAttributeNS' on 'Element'")
		if ns == "" && strings.HasPrefix(asciiLower(local), "on") {
			e.onGen++
		}
		n.SetAttrNS(ns, prefix, local, v)
		return js.Undefined
	})
	e.method(el, "removeAttribute", func(n *dom.Node, c js.Call) any {
		if i := byName(n, c.Arg(0).String()); i >= 0 {
			e.dropAttr(n, i)
		}
		return js.Undefined
	})
	e.method(el, "removeAttributeNS", func(n *dom.Node, c js.Call) any {
		if i := byNS(n, c); i >= 0 {
			e.dropAttr(n, i)
		}
		return js.Undefined
	})
	e.method(el, "toggleAttribute", func(n *dom.Node, c js.Call) any {
		name := c.Arg(0).String()
		if !validAttrName(name) {
			panic(e.domErr("InvalidCharacterError", "Failed to execute 'toggleAttribute' on 'Element': '"+name+"' is not a valid attribute name."))
		}
		i := byName(n, name)
		on := i < 0
		if len(c.Args) > 1 && !c.Arg(1).IsUndefined() {
			on = c.Arg(1).Truthy()
		}
		if on && i < 0 {
			n.SetAttr(name, "")
		} else if !on && i >= 0 {
			e.dropAttr(n, i)
		}
		return on
	})
}

// validitySym holds a ValidityState's element.
var validitySym = js.NewSlotKey("validity")

// setupValidity makes ValidityState, for the constraints formvalid.go
// checks.
func (e *scriptEnv) setupValidity(html *js.Object) {
	vm := e.vm
	p := e.ctor("ValidityState", nil)
	flags := func(c js.Call) validityFlags {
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
		return e.validity(n)
	}
	for _, k := range []string{"valueMissing", "typeMismatch", "patternMismatch", "tooLong", "tooShort", "rangeUnderflow",
		"rangeOverflow", "stepMismatch", "badInput", "customError", "valid"} {
		k := k
		p.DefineAccessor(k, vm.ToValue(func(c js.Call) js.Value {
			return vm.ToValue(flags(c).get(k))
		}).Object(), nil, js.Enumerable|js.Configurable)
	}
	e.validityOf = func(n *dom.Node) *js.Object {
		w := e.wrap(n).Object()
		if o, ok := w.Slot(validitySym).(*js.Object); ok {
			return o
		}
		o := vm.NewObjectWithProto(p)
		o.SetSlot(validitySym, n)
		w.SetSlot(validitySym, o)
		return o
	}
	e.acc(html, "validity", func(n *dom.Node) any { return e.validityOf(n) }, nil)
}

// valueMissing says whether n is required and has no value (a box not
// ticked, a radio group with none chosen; only a field that takes text has
// to be one that can be changed).
func (e *scriptEnv) valueMissing(n *dom.Node) bool {
	if n.Is(atom.Input) && n.Namespace == "" {
		switch t := inputType(n); t {
		case "checkbox":
			return n.HasAttr("required") && !n.IsChecked()
		case "radio":
			group := n.RadioGroup()
			return n.Attr("name") != "" && !n.IsChecked() && !slices.ContainsFunc(group, (*dom.Node).IsChecked) &&
				(n.HasAttr("required") || slices.ContainsFunc(group, func(x *dom.Node) bool { return x.HasAttr("required") }))
		case "file":
			return n.HasAttr("required") && e.fieldValue(n) == ""
		case "hidden", "range", "color", "submit", "image", "reset", "button":
			return false
		}
	}
	if !n.HasAttr("required") {
		return false
	}
	if n.Is(atom.Select) {
		return nothingChosen(n)
	}
	return (n.Is(atom.Input) || n.Is(atom.Textarea)) && !dom.Disabled(n) && !n.HasAttr("readonly") && e.fieldValue(n) == ""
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
	n       int // (which of the window's it is, as they were made)
	matches func() bool
	// watched: it has a change listener, and is checked each frame
	// (mediaChanges); last is whether it matched when last checked.
	watched, last bool
	obj           js.Value
}

// setupMediaQueryList gives MediaQueryList its members: media, matches,
// and the legacy addListener and removeListener (its events are
// EventTarget's; onchange is a handler property).
func (e *scriptEnv) setupMediaQueryList() {
	vm := e.vm
	p := e.protos["MediaQueryList"]
	this := func(c js.Call) *mediaRef {
		if o := c.This.Object(); o != nil {
			if v := o.Slot(mediaSym); v != nil {
				if r, ok := v.(*mediaRef); ok {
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

// validity is n's ValidityState.
func (e *scriptEnv) validity(n *dom.Node) validityFlags {
	if n.State&dom.FormAssociated != 0 {
		return e.faceBad[n]
	}
	var f validityFlags
	f.valueMissing = e.valueMissing(n)
	f.customError = e.custom[n] != ""
	if n.Is(atom.Input) {
		inputConstraints(&f, n, inputType(n), e.wrap(n).Object().Get("value").String(), e.patternMatches)
		f.badInput = e.z.dateBad(n)
	}
	return f
}
