package web

// NodeList and HTMLCollection (and the form and select collections that
// extend it), as browsers make them: objects of those interfaces, their
// items as indexed properties (and, for a collection, its elements' ids
// and names), whose methods are the interfaces'. A live one (childNodes,
// children, getElementsByTagName, document.forms) follows the tree: its
// nodes are worked out again when it's read after its document changed.
// Others (querySelectorAll's) are snapshots.

import (
	"strconv"
	"strings"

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

type listRef struct {
	nodes []*dom.Node
	live  *liveList // (then nodes is unused)
}

// liveList is a live list's nodes: find(root), again whenever root's
// document has changed since in a way that may change them.
type liveList struct {
	root  *dom.Node
	find  func(root *dom.Node) []*dom.Node
	tree  bool // only the tree decides (not attributes or states)
	doc   *dom.Document
	at    uint64
	ns    []*dom.Node
	valid bool
}

// stamp counts the changes to d that may change l's nodes: for a list
// only the tree decides, its Shape (nodes in and out, not classes and
// the like, so setting every element's class in a loop over
// getElementsByTagName("*") doesn't walk the document each time).
func (l *liveList) stamp(d *dom.Document) uint64 {
	if l.tree {
		return d.Shape
	}
	return d.Version
}

func (l *liveList) nodes() []*dom.Node {
	d := l.root.Doc()
	if !l.valid || d == nil || d != l.doc || l.stamp(d) != l.at {
		l.ns = l.find(l.root)
		l.doc, l.valid = d, d != nil
		if d != nil {
			l.at = l.stamp(d)
		}
	}
	return l.ns
}

// liveSym holds a node's live lists, by kind and key: one object each,
// as [SameObject] attributes and browsers' caches give.
var liveSym = js.NewSlotKey("live")

// live is root's live list of kind (NodeList, HTMLCollection, or one
// that extends it) whose nodes find gives; key names it among root's.
// tree says only the tree decides its nodes (not attributes).
func (e *scriptEnv) live(root *dom.Node, kind, key string, tree bool, find func(*dom.Node) []*dom.Node) js.Value {
	w := e.wrap(root).Object()
	var m map[string]*js.Object
	if w != nil {
		m, _ = w.Slot(liveSym).(map[string]*js.Object)
		if o := m[kind+"\x00"+key]; o != nil {
			return o.Value()
		}
	}
	l := &liveList{root: root, find: find, tree: tree}
	item := func(i int) js.Value {
		if ns := l.nodes(); i < len(ns) {
			return e.wrap(ns[i])
		}
		return js.Undefined
	}
	length := func() int { return len(l.nodes()) }
	var o *js.Object
	if kind == "NodeList" || kind == "RadioNodeList" {
		o = e.vm.NewLiveIndexed(e.protos[kind], listRef{live: l}, length, item)
	} else {
		named := func(name string) (js.Value, bool) {
			ns := l.nodes()
			if kind == "HTMLFormControlsCollection" {
				var same []*dom.Node
				for _, m := range ns {
					if name != "" && (m.ID() == name || m.Attr("name") == name) {
						same = append(same, m)
					}
				}
				if len(same) > 1 {
					return e.controlsNamed(root, name), true
				}
			}
			if n := namedIn(ns, name); n != nil {
				return e.wrap(n), true
			}
			return js.Undefined, false
		}
		names := func() []string {
			var out []string
			seen := map[string]bool{}
			for _, n := range l.nodes() {
				for _, k := range []string{n.ID(), nameOf(n)} {
					if k != "" && !seen[k] {
						seen[k] = true
						out = append(out, k)
					}
				}
			}
			return out
		}
		var set func(i int, v js.Value)
		if kind == "HTMLOptionsCollection" {
			set = func(i int, v js.Value) { e.setOption(root, i, v, kind) }
		}
		o = e.vm.NewSettableCollection(e.protos[kind], listRef{live: l}, length, item, named, names, set)
	}
	if w != nil {
		if m == nil {
			m = map[string]*js.Object{}
			w.SetSlot(liveSym, m)
		}
		if len(m) >= maxLive {
			// Browsers keep a method's lists weakly; past this many a
			// node's are let go (its attributes' kept: [SameObject]).
			for k := range m {
				if i := strings.IndexByte(k, 0); i >= 0 && strings.Contains(k[i+1:], ":") {
					delete(m, k)
				}
			}
		}
		m[kind+"\x00"+key] = o
	}
	return o.Value()
}

// maxLive is how many live lists a node keeps.
const maxLive = 64

// nameOf is an HTML element's name attribute (what names it in a
// collection; "" for others).
func nameOf(n *dom.Node) string {
	if n.Namespace != "" {
		return ""
	}
	return n.Attr("name")
}

func listNodes(v js.Value) ([]*dom.Node, bool) {
	o := v.Object()
	ok := o != nil
	if !ok {
		return nil, false
	}
	if r, ok := o.Embedded().(listRef); ok {
		if r.live != nil {
			return r.live.nodes(), true
		}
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
	nl.DefineKey(iter.Key(), arr.Get("values"), js.Writable|js.Configurable)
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
	hc.DefineKey(iter.Key(), arr.Get("values"), js.Writable|js.Configurable)
	e.ctor("HTMLFormControlsCollection", hc)
	oc := e.ctor("HTMLOptionsCollection", hc)
	// Its select's: length (settable), add, remove, selectedIndex.
	sel := func(c js.Call) *js.Object {
		if o := c.This.Object(); o != nil {
			if r, ok := o.Embedded().(listRef); ok && r.live != nil {
				return e.wrap(r.live.root).Object()
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	call := func(name string) func(c js.Call) js.Value {
		return func(c js.Call) js.Value {
			s := sel(c)
			f, _ := assertFunction(s.Get(name))
			if f == nil {
				return js.Undefined
			}
			v, err := f(s.Value(), c.Args...)
			if err != nil {
				panic(err)
			}
			return v
		}
	}
	for _, k := range []string{"length", "selectedIndex"} {
		k := k
		oc.DefineAccessor(k, vm.ToValue(func(c js.Call) js.Value { return sel(c).Get(k) }).Object(),
			vm.ToValue(func(c js.Call) js.Value { sel(c).Set(k, c.Arg(0)); return js.Undefined }).Object(), js.Enumerable|js.Configurable)
	}
	oc.SetOperation("add", 1, call("add"))
	oc.SetOperation("remove", 1, call("remove"))
}

// namedIn is the first of ns whose id, or name, is name.
func namedIn(ns []*dom.Node, name string) *dom.Node {
	if name == "" {
		return nil
	}
	for _, n := range ns {
		if n.ID() == name || nameOf(n) == name {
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
	o.Embed(listRef{nodes: ns})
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
