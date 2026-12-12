//go:build !sobek

package web

// NodeList and HTMLCollection (and the form and select collections that
// extend it), as browsers make them: objects of those interfaces, their
// items as indexed properties (and, for a collection, its elements' ids
// and names), whose methods are the interfaces'. They're snapshots: a
// list doesn't follow the tree after it's made.

import (
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// htmlColl is nodes for an HTMLCollection (value makes it one); a plain
// []*dom.Node is a NodeList.
type htmlColl []*dom.Node

// listOf is a typed collection: form.elements, select.options.
type listOf struct {
	kind  string
	nodes []*dom.Node
}

// listSym holds a list's nodes.
var listSym = js.NewSlotKey("list")

type listRef struct{ nodes []*dom.Node }

func listNodes(v js.Value) ([]*dom.Node, bool) {
	o := v.Object()
	ok := o != nil
	if !ok {
		return nil, false
	}
	if r, ok := o.Embedded().(listRef); ok {
		return r.nodes, true
	}
	sv := o.Slot(listSym)
	if sv == nil {
		return nil, false
	}
	r, ok := sv.(listRef)
	return r.nodes, ok
}

// setupLists makes the list interfaces.
func (e *scriptEnv) setupLists() {
	vm := e.vm
	arr := vm.Global().Get("Array").Object().Get("prototype").Object()
	this := func(c js.Call) []*dom.Node {
		ns, ok := listNodes(c.This)
		if !ok {
			panic(vm.TypeError("Illegal invocation"))
		}
		return ns
	}
	length := func(p *js.Object) {
		p.DefineAccessor("length", vm.ToValue(func(c js.Call) js.Value {
			return vm.ToValue(len(this(c)))
		}).Object(), nil, js.Enumerable|js.Configurable)
	}
	item := func(p *js.Object) {
		p.SetOperation("item", 0, func(c js.Call) js.Value {
			ns := this(c)
			if i := c.Arg(0).ToInteger(); i >= 0 && i < int64(len(ns)) {
				return e.wrap(ns[i])
			}
			return js.Null
		})
	}
	iter := vm.WellKnownSymbol("iterator")
	nl := e.ctor("NodeList", nil)
	length(nl)
	item(nl)
	for _, k := range []string{"forEach", "entries", "keys", "values"} {
		nl.Define(k, arr.Get(k), js.Default)
	}
	nl.DefineKey(iter.Key(), arr.Get("values"), js.Writable|js.Enumerable)
	e.ctor("RadioNodeList", nl)

	hc := e.ctor("HTMLCollection", nil)
	length(hc)
	item(hc)
	hc.SetOperation("namedItem", 0, func(c js.Call) js.Value {
		if n := namedIn(this(c), c.Arg(0).String()); n != nil {
			return e.wrap(n)
		}
		return js.Null
	})
	hc.DefineKey(iter.Key(), arr.Get("values"), js.Writable|js.Enumerable)
	e.ctor("HTMLFormControlsCollection", hc)
	e.ctor("HTMLOptionsCollection", hc)
}

// namedIn is the first of ns whose id, or name, is name.
func namedIn(ns []*dom.Node, name string) *dom.Node {
	if name == "" {
		return nil
	}
	for _, n := range ns {
		if n.ID() == name {
			return n
		}
	}
	for _, n := range ns {
		if n.Namespace == "" && n.Attr("name") == name {
			return n
		}
	}
	return nil
}

// list is nodes as a NodeList.
func (e *scriptEnv) list(ns []*dom.Node) *js.Object { return e.listObj("NodeList", ns) }

// listObj is nodes as a list of kind: indexed, and (for collections)
// named by its elements' ids and names, as browsers' are.
func (e *scriptEnv) listObj(kind string, ns []*dom.Node) *js.Object {
	vm := e.vm
	// Its items are wrapped when they're first read (a selector's
	// thousand matches, of which a page reads the length).
	o := vm.NewIndexed(e.protos[kind], len(ns), func(i int) js.Value { return e.wrap(ns[i]) })
	o.Embed(listRef{ns})
	if kind != "NodeList" && kind != "RadioNodeList" {
		for _, n := range ns {
			for _, k := range []string{n.ID(), n.Attr("name")} {
				if k == "" || !o.Get(k).IsUndefined() {
					continue
				}
				if _, err := strconv.Atoi(k); err == nil {
					continue
				}
				v := e.wrap(n)
				if kind == "HTMLFormControlsCollection" { // several of a name: a RadioNodeList
					var same []*dom.Node
					for _, m := range ns {
						if m.ID() == k || m.Attr("name") == k {
							same = append(same, m)
						}
					}
					if len(same) > 1 {
						v = e.listObj("RadioNodeList", same).Value()
					}
				}
				o.Define(k, v, js.Enumerable)
			}
		}
	}
	return o
}

// nodeArray is nodes as an Array (what a method returning a sequence
// gives).
func (e *scriptEnv) nodeArray(ns []*dom.Node) *js.Object {
	vals := make([]any, len(ns))
	for i, n := range ns {
		vals[i] = e.wrap(n)
	}
	return e.vm.ToValue(vals).Object()
}
