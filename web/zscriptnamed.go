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

// formControls are the controls form n has (form.elements).
func formControls(n *dom.Node) []*dom.Node { return formListed(n) }

// formNamed are form n's controls with this id or name (image buttons
// aside), or else its images with it.
func formNamed(n *dom.Node, name string) []*dom.Node {
	if name == "" {
		return nil
	}
	is := func(x *dom.Node) bool { return x.ID() == name || x.Attr("name") == name }
	var out []*dom.Node
	for _, c := range formControls(n) {
		if is(c) && !(c.Is(atom.Input) && inputType(c) == "image") {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		out = descendants(n, func(x *dom.Node) bool { return x.Is(atom.Img) && is(x) })
		for _, x := range n.FormOwns() { // (the parser's doing)
			if x.Is(atom.Img) && is(x) {
				out = append(out, x)
			}
		}
	}
	return out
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

// formProxy is form n's wrapper o with its named and indexed controls.
func (e *scriptEnv) formProxy(o *js.Object, n *dom.Node) *js.Object {
	get := func(_ *js.Object, k string) (js.Value, bool) {
		if i, err := strconv.Atoi(k); err == nil && strconv.Itoa(i) == k {
			if cs := formControls(n); i >= 0 && i < len(cs) {
				return e.wrap(cs[i]), true
			}
			return js.Undefined, false
		}
		v := e.named(formNamed(n, k), "RadioNodeList")
		return v, !v.IsUndefined()
	}
	has := func(_ *js.Object, k string) (bool, bool) {
		if i, err := strconv.Atoi(k); err == nil && strconv.Itoa(i) == k {
			return true, i >= 0 && i < len(formControls(n))
		}
		return true, len(formNamed(n, k)) > 0
	}
	return e.hostProxy(o, get, has)
}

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
		if n.Is(atom.Form) && len(formNamed(n, k)) > 0 {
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
