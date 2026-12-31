package web

// Named access, the DOM's oldest shortcuts:
//   - form.user: a form's controls by name or id (and its images), which
//     come before the form's own members, as in browsers
//     ([LegacyOverrideBuiltIns]: an <input name=action> is form.action);
//   - form[0]: its controls by index;
//   - window.f, or a bare f: elements by id, and embeds, forms, images
//     and objects by name, after everything the window really has (its
//     globals and vars, and Window's members);
//   - document.login: forms, images, embeds, objects and iframes by name,
//     after everything the document really has (so the page can't
//     clobber what the engine's own scripts use).
// Several of a name are a RadioNodeList (a form's) or an HTMLCollection.

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// namedIndex is the window's and the document's named elements, as of
// the document's Shape and Names.
type namedIndex struct {
	at       [2]uint64
	win, doc map[string][]*dom.Node
	// names are doc's, in tree order (an element's id before its name).
	names []string
}

// formControls are the controls form.elements has: all but image buttons
// (a fieldset's elements has those too).
func formControls(n *dom.Node) []*dom.Node {
	all := formListed(n)
	if !n.Is(atom.Form) {
		return all
	}
	return slices.DeleteFunc(all, imageButton)
}

func imageButton(x *dom.Node) bool { return x.Is(atom.Input) && inputType(x) == "image" }

// formIndex is a form's controls and what they, and its images, are
// called, as of its document's Shape and Names.
type formIndex struct {
	at       [2]uint64
	controls []*dom.Node
	byName   map[string][]*dom.Node
	names    []string // in order
	images   map[string][]*dom.Node
	// past are the names something was got by: it's still found by them
	// while it's the form's, whatever it's called now.
	past map[string]*dom.Node
}

// formSym holds a form's index, on its wrapper.
var formSym = js.NewSlotKey("form")

// formIdx is form n's index, made again when it may have changed.
func (e *scriptEnv) formIdx(n *dom.Node) *formIndex {
	o := e.wrap(n).Object()
	x, _ := o.Slot(formSym).(*formIndex)
	if x == nil {
		x = &formIndex{past: map[string]*dom.Node{}}
		o.SetSlot(formSym, x)
	}
	d := n.Doc()
	at := [2]uint64{d.Shape, d.Names}
	if x.byName != nil && x.at == at {
		return x
	}
	x.at, x.controls = at, formControls(n)
	x.byName, x.images, x.names = map[string][]*dom.Node{}, map[string][]*dom.Node{}, nil
	add := func(m map[string][]*dom.Node, c *dom.Node) {
		id, name := c.ID(), c.Attr("name")
		if id == name {
			name = ""
		}
		for _, k := range []string{id, name} {
			if k == "" {
				continue
			}
			if x.byName[k] == nil && x.images[k] == nil {
				x.names = append(x.names, k)
			}
			m[k] = append(m[k], c)
		}
	}
	for _, c := range x.controls {
		add(x.byName, c)
	}
	seen := map[*dom.Node]bool{}
	img := func(c *dom.Node) {
		if c.Is(atom.Img) && !seen[c] && c.FormOwner() == n {
			seen[c] = true
			add(x.images, c)
		}
	}
	n.Walk(func(c *dom.Node) bool { img(c); return true })
	for _, c := range n.FormOwns() { // (the parser's doing)
		img(c)
	}
	for k, c := range x.past {
		if c.FormOwner() != n {
			delete(x.past, k)
		}
	}
	return x
}

// named are the form's controls with this id or name, or else its images
// with it, or else what was once found by it.
func (x *formIndex) named(k string) []*dom.Node {
	if k == "" {
		return nil
	}
	ns := x.byName[k]
	if len(ns) == 0 {
		ns = x.images[k]
	}
	switch len(ns) {
	case 0:
		if c := x.past[k]; c != nil {
			return []*dom.Node{c}
		}
	case 1:
		x.past[k] = ns[0]
	}
	return ns
}

// named is what a name gives: the one element (an iframe's window), or
// a list of kind for several.
func (e *scriptEnv) named(ns []*dom.Node, kind string) js.Value {
	switch len(ns) {
	case 0:
		return js.Undefined
	case 1:
		if ns[0].IsFrame() {
			return e.wrap(ns[0]).Object().Get("contentWindow")
		}
		return e.wrap(ns[0])
	}
	return e.listObj(kind, ns).Value()
}

// formObject is form n's wrapper: its controls by index and by name.
func (e *scriptEnv) formObject(n *dom.Node) *js.Object {
	return e.vm.NewIndexedHost(e.protoFor(n), js.Indexed{
		Length: func() int { return len(e.formIdx(n).controls) },
		Item:   func(i int) js.Value { return e.wrap(e.formIdx(n).controls[i]) },
		Named: func(k string) (js.Value, bool) {
			ns := e.formIdx(n).named(k)
			if len(ns) > 1 {
				return e.controlsNamed(n, k), true
			}
			v := e.named(ns, "RadioNodeList")
			return v, !v.IsUndefined()
		},
		Names: func() []string {
			x := e.formIdx(n)
			out := slices.Clone(x.names)
			for _, k := range slices.Sorted(maps.Keys(x.past)) {
				if !slices.Contains(out, k) {
					out = append(out, k)
				}
			}
			return out
		},
		Override: true,
	})
}

// controlsNamed are form n's controls called name, live: the same list
// each time.
func (e *scriptEnv) controlsNamed(n *dom.Node, name string) js.Value {
	return e.live(n, "RadioNodeList", name, false, func(n *dom.Node) []*dom.Node { return e.formIdx(n).named(name) })
}

// selectObject is select n's wrapper: its options by index, settable.
func (e *scriptEnv) selectObject(n *dom.Node) *js.Object {
	l := &liveList{root: n, find: options, tree: true}
	return e.vm.NewIndexedHost(e.protoFor(n), js.Indexed{
		Length: func() int { return len(l.nodes()) },
		Item:   func(i int) js.Value { return e.wrap(l.nodes()[i]) },
		Set:    func(i int, v js.Value) { e.setOption(n, i, v, "HTMLSelectElement") },
	})
}

// setOption makes v select n's option i: in place of the one there, or
// after as many blank ones as it takes (null: it's taken out).
func (e *scriptEnv) setOption(n *dom.Node, i int, v js.Value, iface string) {
	os := options(n)
	if v.IsNullish() {
		if i < len(os) && os[i].Parent != nil {
			os[i].Parent.RemoveChild(os[i])
		}
		return
	}
	o := e.nodeOf(v)
	if o == nil || !o.Is(atom.Option) || o.Namespace != "" {
		panic(e.vm.TypeError("Failed to set an indexed property [" + strconv.Itoa(i) + "] on '" + iface + "': Failed to convert value to 'HTMLOptionElement'."))
	}
	if i < len(os) {
		if old := os[i]; old != o {
			old.Parent.InsertBefore(o, old)
			if old.Parent != nil {
				old.Parent.RemoveChild(old)
			}
		}
		return
	}
	if i >= maxOptions {
		return
	}
	for range i - len(os) {
		n.AppendChild(n.Doc().NewElement("option"))
	}
	n.AppendChild(o)
}

// maxOptions is how many options setting a length or an index gives a
// select at most.
const maxOptions = 100000

// lastNamed is a proxy for o that, for a name o doesn't have, gives what
// look finds (the document's named elements, after its own members).
// names, if it isn't nil, are those names, among the proxy's own.
func (e *scriptEnv) lastNamed(o *js.Object, look func(string) js.Value, names func() []string) *js.Object {
	get := func(t *js.Object, k string) (js.Value, bool) {
		if t.Has(k) {
			return js.Undefined, false
		}
		v := look(k)
		return v, !v.IsUndefined()
	}
	has := func(t *js.Object, k string) (bool, bool) {
		return true, !look(k).IsUndefined()
	}
	h := e.vm.NewObject()
	h.SetMethod("getOwnPropertyDescriptor", 2, func(c js.Call) js.Value {
		t, k := c.Arg(0).Object(), c.Arg(1)
		if k.IsString() {
			if v, ok := get(t, k.String()); ok { // (each is a property of its own)
				d := e.vm.NewObject()
				d.Set("value", v)
				d.Set("writable", js.True)
				d.Set("enumerable", js.False)
				d.Set("configurable", js.True)
				return d.Value()
			}
		}
		v, err := e.links.reflect["getOwnPropertyDescriptor"](js.Undefined, t.Value(), k)
		if err != nil {
			return js.Undefined
		}
		return v
	})
	if names != nil {
		h.SetMethod("ownKeys", 1, func(c js.Call) js.Value {
			t := c.Arg(0).Object()
			var out []js.Value
			for _, k := range names() {
				if !t.Has(k) {
					out = append(out, js.Str(k))
				}
			}
			if ks, err := e.links.reflect["ownKeys"](js.Undefined, t.Value()); err == nil {
				for i := range ks.Object().Len() {
					out = append(out, ks.Object().GetIndex(i))
				}
			}
			return e.vm.ToValue(out)
		})
	}
	return e.hostProxyWith(h, o, get, has)
}

// documentNamed is document[k], x's: the one element k names (an iframe's
// window), or the collection of them, the same each time.
func (e *scriptEnv) documentNamed(x *scriptEnv, k string) js.Value {
	ns := x.namedIdx().doc[k]
	if len(ns) < 2 || x != e {
		return e.named(ns, "HTMLCollection")
	}
	return e.live(e.d.dom.Root, "HTMLCollection", "d:"+k, false, func(*dom.Node) []*dom.Node { return e.namedIdx().doc[k] })
}

// htmlElementOwn are HTMLElement's own members by the spec. The engine
// puts other interfaces' members on its prototype too (value, open,
// submit…), which an element's handler's scope shouldn't see.
var htmlElementOwn = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`title lang translate dir hidden inert accessKey accessKeyLabel draggable spellcheck
		writingSuggestions autocapitalize autocorrect innerText outerText popover click attachInternals showPopover
		hidePopover togglePopover contentEditable enterKeyHint isContentEditable inputMode dataset nonce autofocus
		tabIndex focus blur offsetParent offsetTop offsetLeft offsetWidth offsetHeight style constructor`) {
		htmlElementOwn[k] = true
	}
}

// elementScope is element n as its on<type> attributes' scope: what its
// interface has (not the rest of the shared HTMLElement prototype, so a
// button's onclick="close()" is the window's).
func (e *scriptEnv) elementScope(n *dom.Node) js.Value {
	o := e.wrap(n).Object()
	shared := e.protos["HTMLElement"]
	has := func(t *js.Object, k string) bool {
		if n.Is(atom.Form) && len(e.formIdx(n).named(k)) > 0 {
			return true
		}
		for p := t; p != nil; p = p.Proto() {
			if !p.HasOwn(k) {
				continue
			}
			return p != shared || htmlElementOwn[k] || strings.HasPrefix(k, "on")
		}
		return false
	}
	return e.hostProxy(o, nil, func(t *js.Object, k string) (bool, bool) { return has(t, k), true }).Value()
}

// namedIdx is the named elements' index, made again when the tree's
// shape or its ids and names changed.
func (e *scriptEnv) namedIdx() *namedIndex {
	d := e.d.dom
	at := [2]uint64{d.Shape, d.Names}
	if x := e.namedAt; x != nil && x.at == at {
		return x
	}
	x := &namedIndex{at: at, win: map[string][]*dom.Node{}, doc: map[string][]*dom.Node{}}
	d.Root.Walk(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode {
			return true
		}
		id, name := n.ID(), n.Attr("name")
		if n.Namespace != "" {
			name = ""
		}
		if id != "" {
			x.win[id] = append(x.win[id], n)
		}
		byName := n.Is(atom.Embed) || n.Is(atom.Form) || n.Is(atom.Img) || n.Is(atom.Object)
		if name != "" && name != id && (byName || n.IsFrame()) {
			x.win[name] = append(x.win[name], n)
		}
		add := func(k string) {
			if x.doc[k] == nil {
				x.names = append(x.names, k)
			}
			x.doc[k] = append(x.doc[k], n)
		}
		if id != "" && id != name && (n.Is(atom.Object) || (n.Is(atom.Img) && name != "")) {
			add(id)
		}
		if name != "" && (byName || n.IsFrame()) {
			add(name)
		}
		return !n.Is(atom.Template) // (what's in one isn't in the document)
	})
	e.namedAt = x
	return x
}

// setupNamed puts the window's named elements behind its prototype
// (after its globals and Window's members), and gives RadioNodeList its
// value.
func (e *scriptEnv) setupNamed(wproto *js.Object) {
	vm := e.vm
	t := vm.NewObject()
	t.SetProto(wproto.Proto())
	t.DefineKey(vm.WellKnownSymbol("toStringTag").Key(), js.Str("WindowProperties"), js.Configurable)
	named := e.lastNamed(t, func(k string) js.Value {
		return e.windowNamed(k)
	}, nil)
	wproto.SetProto(named)
	named.FixProto()
	t.Proto().FixProto() // (EventTarget's)

	rnl := e.protos["RadioNodeList"]
	if rnl == nil {
		return
	}
	radios := func(c js.Call) []*dom.Node {
		if !js.IsPlatform(c.This) {
			panic(vm.TypeError("Illegal invocation"))
		}
		ns, _ := listNodes(c.This)
		var out []*dom.Node
		for _, n := range ns {
			if n.Is(atom.Input) && inputType(n) == "radio" {
				out = append(out, n)
			}
		}
		return out
	}
	rnl.DefineAccessor("value", vm.ToValue(func(c js.Call) js.Value {
		for _, n := range radios(c) {
			if o := e.wrap(n).Object(); o.Get("checked").Truthy() {
				return o.Get("value")
			}
		}
		return vm.ToValue("")
	}).Object(), vm.ToValue(func(c js.Call) js.Value {
		v := c.Arg(0).String()
		for _, n := range radios(c) {
			if o := e.wrap(n).Object(); o.Get("value").String() == v {
				o.Set("checked", js.Bool(true))
				break
			}
		}
		return js.Undefined
	}).Object(), js.Enumerable|js.Configurable)
}

// windowNamed is window[k]: the window of the first iframe named k (its
// child browsing context's name), else the elements k names (an iframe
// by its id is the element).
func (e *scriptEnv) windowNamed(k string) js.Value {
	ns := e.namedIdx().win[k]
	if k != "" && len(e.z.frames) > 0 && !e.z.windowLeft() {
		for _, f := range e.z.treeFrames() {
			// (another origin's isn't found by a name it gave itself)
			if f.child.winName() == k && (f.el.Attr("name") == k || e.sameOrigin(f.child)) {
				return e.winProxyOf(f.child)
			}
		}
	}
	// (a frame by its name attribute alone has another now)
	ns = slices.DeleteFunc(slices.Clone(ns), func(n *dom.Node) bool { return n.IsFrame() && n.ID() != k })
	switch len(ns) {
	case 0:
		return js.Undefined
	case 1:
		return e.wrap(ns[0])
	}
	return e.live(e.d.dom.Root, "HTMLCollection", "w:"+k, false, func(*dom.Node) []*dom.Node { return e.namedIdx().win[k] })
}
