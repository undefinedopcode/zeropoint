package web

// NodeList and HTMLCollection (and the form and select collections that
// extend it), as browsers make them: objects of those interfaces, their
// items as indexed properties (and, for a collection, its elements' ids
// and names), whose methods are the interfaces'. They're snapshots: a
// list doesn't follow the tree after it's made.

import (
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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
var listSym = sobek.NewPrivateSymbol("list")

type listRef struct{ nodes []*dom.Node }

func listNodes(v sobek.Value) ([]*dom.Node, bool) {
	o, ok := v.(*sobek.Object)
	if !ok {
		return nil, false
	}
	sv := o.GetSymbol(listSym)
	if sv == nil {
		return nil, false
	}
	r, ok := sv.Export().(listRef)
	return r.nodes, ok
}

// setupLists makes the list interfaces.
func (e *scriptEnv) setupLists() {
	vm := e.vm
	arr := vm.Get("Array").(*sobek.Object).Get("prototype").(*sobek.Object)
	this := func(c sobek.FunctionCall) []*dom.Node {
		ns, ok := listNodes(c.This)
		if !ok {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return ns
	}
	length := func(p *sobek.Object) {
		p.DefineAccessorProperty("length", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			return vm.ToValue(len(this(c)))
		}), nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	item := func(p *sobek.Object) {
		p.Set("item", func(c sobek.FunctionCall) sobek.Value {
			ns := this(c)
			if i := c.Argument(0).ToInteger(); i >= 0 && i < int64(len(ns)) {
				return e.wrap(ns[i])
			}
			return sobek.Null()
		})
	}
	iter := sobek.SymIterator
	nl := e.ctor("NodeList", nil)
	length(nl)
	item(nl)
	for _, k := range []string{"forEach", "entries", "keys", "values"} {
		nl.DefineDataProperty(k, arr.Get(k), sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	nl.DefineDataPropertySymbol(iter, arr.Get("values"), sobek.FLAG_TRUE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
	e.ctor("RadioNodeList", nl)

	hc := e.ctor("HTMLCollection", nil)
	length(hc)
	item(hc)
	hc.Set("namedItem", func(c sobek.FunctionCall) sobek.Value {
		if n := namedIn(this(c), c.Argument(0).String()); n != nil {
			return e.wrap(n)
		}
		return sobek.Null()
	})
	hc.DefineDataPropertySymbol(iter, arr.Get("values"), sobek.FLAG_TRUE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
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
func (e *scriptEnv) list(ns []*dom.Node) *sobek.Object { return e.listObj("NodeList", ns) }

// listObj is nodes as a list of kind: indexed, and (for collections)
// named by its elements' ids and names, as browsers' are.
func (e *scriptEnv) listObj(kind string, ns []*dom.Node) *sobek.Object {
	vm := e.vm
	// Its items are wrapped when they're first read (a selector's
	// thousand matches, of which a page reads the length).
	o := vm.NewIndexed(e.protos[kind], len(ns), func(i int) sobek.Value { return e.wrap(ns[i]) })
	o.DefineDataPropertySymbol(listSym, vm.ToValue(listRef{ns}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	if kind != "NodeList" && kind != "RadioNodeList" {
		for _, n := range ns {
			for _, k := range []string{n.ID(), n.Attr("name")} {
				if k == "" || o.Get(k) != nil {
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
						v = e.listObj("RadioNodeList", same)
					}
				}
				o.DefineDataProperty(k, v, sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
			}
		}
	}
	return o
}

// nodeArray is nodes as an Array (what a method returning a sequence
// gives).
func (e *scriptEnv) nodeArray(ns []*dom.Node) *sobek.Object {
	vals := make([]any, len(ns))
	for i, n := range ns {
		vals[i] = e.wrap(n)
	}
	return e.vm.NewArray(vals...)
}
