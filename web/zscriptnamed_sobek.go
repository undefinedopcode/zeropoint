//go:build sobek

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
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
	"golang.org/x/net/html/atom"
)

// namedIndex is the window's and the document's named elements, as of
// the document's Shape and Names.
type namedIndex struct {
	at       [2]uint64
	win, doc map[string][]*dom.Node
}

// formControls are the controls form n has (form.elements).
func formControls(n *dom.Node) []*dom.Node {
	return descendants(n, func(x *dom.Node) bool {
		return x.Is(atom.Input) || x.Is(atom.Select) || x.Is(atom.Textarea) || x.Is(atom.Button) || x.Is(atom.Fieldset) ||
			x.Is(atom.Output) || x.Is(atom.Object)
	})
}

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
	}
	return out
}

// named is what a name gives: the one element (an iframe's window), or
// a list of kind for several.
func (e *scriptEnv) named(ns []*dom.Node, kind string) sobek.Value {
	switch len(ns) {
	case 0:
		return nil
	case 1:
		if ns[0].Is(atom.Iframe) {
			return e.wrap(ns[0]).(*sobek.Object).Get("contentWindow")
		}
		return e.wrap(ns[0])
	}
	return e.listObj(kind, ns)
}

// formProxy is form n's wrapper o with its named and indexed controls.
func (e *scriptEnv) formProxy(o *sobek.Object, n *dom.Node) *sobek.Object {
	p := e.vm.NewProxy(o, &sobek.ProxyTrapConfig{
		Get: func(_ *sobek.Object, k string, _ sobek.Value) sobek.Value {
			return e.named(formNamed(n, k), "RadioNodeList")
		},
		GetIdx: func(_ *sobek.Object, i int, _ sobek.Value) sobek.Value {
			if cs := formControls(n); i >= 0 && i < len(cs) {
				return e.wrap(cs[i])
			}
			return nil
		},
		Has: func(t *sobek.Object, k string) bool { return len(formNamed(n, k)) > 0 || t.Has(k) },
		HasIdx: func(t *sobek.Object, i int) bool {
			return (i >= 0 && i < len(formControls(n))) || t.Has(strconv.Itoa(i))
		},
	})
	return e.vm.ToValue(p).(*sobek.Object)
}

// lastNamed is a proxy for o that, for a name o doesn't have, gives what
// look finds (the document's named elements, after its own members).
func (e *scriptEnv) lastNamed(o *sobek.Object, look func(string) sobek.Value) *sobek.Object {
	p := e.vm.NewProxy(o, &sobek.ProxyTrapConfig{
		Get: func(t *sobek.Object, k string, _ sobek.Value) sobek.Value {
			if t.Has(k) {
				return nil
			}
			return look(k)
		},
		Has: func(t *sobek.Object, k string) bool { return t.Has(k) || look(k) != nil },
	})
	return e.vm.ToValue(p).(*sobek.Object)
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
func (e *scriptEnv) elementScope(n *dom.Node) sobek.Value {
	o := e.wrap(n).(*sobek.Object)
	shared := e.protos["HTMLElement"]
	has := func(t *sobek.Object, k string) bool {
		if n.Is(atom.Form) && len(formNamed(n, k)) > 0 {
			return true
		}
		for p := t; p != nil; p = p.Prototype() {
			if !p.HasOwn(k) {
				continue
			}
			return p != shared || htmlElementOwn[k] || strings.HasPrefix(k, "on")
		}
		return false
	}
	return e.vm.ToValue(e.vm.NewProxy(o, &sobek.ProxyTrapConfig{Has: has}))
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
		if name != "" && name != id && (byName || n.Is(atom.Iframe)) {
			x.win[name] = append(x.win[name], n)
		}
		if name != "" && (byName || n.Is(atom.Iframe)) {
			x.doc[name] = append(x.doc[name], n)
		}
		if id != "" && id != name && (n.Is(atom.Object) || (n.Is(atom.Img) && name != "")) {
			x.doc[id] = append(x.doc[id], n)
		}
		return true
	})
	e.namedAt = x
	return x
}

// setupNamed puts the window's named elements behind its prototype
// (after its globals and Window's members), and gives RadioNodeList its
// value.
func (e *scriptEnv) setupNamed(wproto *sobek.Object) {
	vm := e.vm
	t := vm.NewObject()
	t.SetPrototype(wproto.Prototype())
	wproto.SetPrototype(e.lastNamed(t, func(k string) sobek.Value {
		return e.windowNamed(k)
	}))

	rnl := e.protos["RadioNodeList"]
	if rnl == nil {
		return
	}
	radios := func(c sobek.FunctionCall) []*dom.Node {
		ns, _ := listNodes(c.This)
		var out []*dom.Node
		for _, n := range ns {
			if n.Is(atom.Input) && inputType(n) == "radio" {
				out = append(out, n)
			}
		}
		return out
	}
	rnl.DefineAccessorProperty("value", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		for _, n := range radios(c) {
			if o := e.wrap(n).(*sobek.Object); o.Get("checked").ToBoolean() {
				return o.Get("value")
			}
		}
		return vm.ToValue("")
	}), vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		v := c.Argument(0).String()
		for _, n := range radios(c) {
			if o := e.wrap(n).(*sobek.Object); o.Get("value").String() == v {
				o.Set("checked", true)
				break
			}
		}
		return sobek.Undefined()
	}), sobek.FLAG_TRUE, sobek.FLAG_TRUE)
}

// windowNamed is window[k]: the window of the first iframe named k (its
// child browsing context's name), else the elements k names (an iframe
// by its id is the element).
func (e *scriptEnv) windowNamed(k string) sobek.Value {
	ns := e.namedIdx().win[k]
	for _, n := range ns {
		if n.Is(atom.Iframe) && n.Namespace == "" && n.Attr("name") == k {
			return e.wrap(n).(*sobek.Object).Get("contentWindow")
		}
	}
	if len(ns) == 1 {
		return e.wrap(ns[0])
	}
	return e.named(ns, "HTMLCollection")
}
