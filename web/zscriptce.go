//go:build !sobek

package web

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// Custom elements: customElements.define and the rest, upgrades, and the
// lifecycle callbacks. Elements are upgraded when their name is defined
// (those in the document, in order), when they're put in the document
// after, and at once when made by createElement or new. A definition's
// HTMLElement constructor (super()) gives the element being upgraded, or
// a new one. Callbacks run as the spec's reactions do, right after the
// change that causes them; what they throw is logged. Customized built-ins
// (extends, is=) are upgraded too.
//
// Shadow roots: attachShadow makes one scripts can build in and query,
// and what's in it counts as connected when its host is; but it isn't
// shown: the host shows its own children, as if its shadow tree were a
// <slot> (pages' components mostly have their content there too).

type ceDef struct {
	name, extends string
	ctor, proto   *js.Object
	connected     js.Value
	moved         js.Value
	disconnected  js.Value
	adopted       js.Value
	attrChanged   js.Value
	formAssoc     bool // its class's static formAssociated
	observed      map[string]bool
}

type ceRegistry struct {
	defs    map[string]*ceDef
	byCtor  map[*js.Object]*ceDef
	waiting map[string][]func(js.Value) // whenDefined's resolvers
	// building is the elements being upgraded, innermost last; super()
	// takes the last one (once).
	building []*ceBuild
}

type ceBuild struct {
	n    *dom.Node
	def  *ceDef
	used bool
}

// defOf is the definition an element is upgraded by, if any.
func (e *scriptEnv) defOf(n *dom.Node) *ceDef {
	r := e.ce
	if n.Type != dom.ElementNode || n.Namespace != "" || len(r.defs) == 0 {
		return nil
	}
	if d := r.defs[n.Tag]; d != nil && d.extends == "" {
		return d
	}
	if is := n.Attr("is"); is != "" {
		if d := r.defs[is]; d != nil && d.extends == n.Tag {
			return d
		}
	}
	return nil
}

func (e *scriptEnv) setupCustomElements() {
	vm := e.vm
	r := &ceRegistry{defs: map[string]*ceDef{}, byCtor: map[*js.Object]*ceDef{}, waiting: map[string][]func(js.Value){}}
	e.ce = r
	reg := e.ctor("CustomElementRegistry", nil)
	reg.SetOperation("define", 0, func(c js.Call) js.Value {
		e.define(c.Arg(0).String(), c.Arg(1), c.Arg(2))
		return js.Undefined
	})
	reg.SetOperation("get", 0, func(c js.Call) js.Value {
		if d := r.defs[c.Arg(0).String()]; d != nil {
			return d.ctor.Value()
		}
		return js.Undefined
	})
	reg.SetOperation("getName", 0, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			if d := r.byCtor[o]; d != nil {
				return vm.ToValue(d.name)
			}
		}
		return js.Null
	})
	reg.SetOperation("whenDefined", 0, func(c js.Call) js.Value {
		name := c.Arg(0).String()
		p, resolve, reject := vm.NewPromise()
		switch {
		case !dom.CustomName(name):
			reject(e.domErr("SyntaxError", "'"+name+"' is not a valid custom element name").Value())
		case r.defs[name] != nil:
			resolve(r.defs[name].ctor.Value())
		default:
			r.waiting[name] = append(r.waiting[name], resolve)
		}
		return vm.ToValue(p)
	})
	reg.SetOperation("upgrade", 0, func(c js.Call) js.Value {
		if n := e.nodeOf(c.Arg(0)); n != nil {
			e.upgradeAll(n, false)
		}
		return js.Undefined
	})
	ce := vm.NewObjectWithProto(reg)
	e.window.Set("customElements", ce.Value())
	vm.Global().Set("customElements", ce.Value())

	d := e.d.dom
	d.Left = func(n *dom.Node, to *dom.Document) {
		if len(r.defs) == 0 {
			return
		}
		e.walkShadow(n, func(x *dom.Node) bool {
			if def := e.defOf(x); def != nil && x.State&dom.Custom != 0 {
				if !def.adopted.IsUndefined() {
					e.call(def.adopted, e.wrap(x), e.wrap(d.Root), e.wrap(to.Root))
				}
				if to.Inserted == nil && !def.connected.IsUndefined() && x.Connected() {
					e.call(def.connected, e.wrap(x)) // (a document without a window has no more to tell it)
				}
			}
			return !x.Is(atom.Template)
		})
	}
	d.Inserted = func(n *dom.Node) {
		e.stylesIn(n)
		e.sheetsMoved(n)
		if n.Is(atom.Link) {
			e.z.iconLinksChanged(e.d)
		}
		e.pictureMoved(n, n.Parent)
		e.flowNote(n.Parent, n)
		e.slotWatch(n.Parent)
		if len(r.defs) > 0 && e.connected(n) {
			e.connectAll(n)
		}
		if e.faceOn {
			e.faceNudge(nil)
		}
		for _, m := range mediaInserted(n) {
			e.mediaNudge(m, "insert")
		}
		e.trackMoved(n, nil)
	}
	d.Removed = func(n, from *dom.Node) {
		e.fsRemoved(n)
		e.popRemoved(n)
		if n.Is(atom.Link) {
			e.z.iconLinksChanged(e.d)
		}
		e.sheetsMoved(n)
		e.linksGone(n)
		for _, m := range mediaIn(n) {
			e.mediaNudge(m, "remove")
		}
		e.pictureMoved(n, from)
		e.trackMoved(n, from)
		e.flowNote(from, n)
		e.slotWatch(from)
		if e.faceOn {
			e.faceNudge(nil)
		}
		if len(r.defs) > 0 && e.connected(from) {
			e.walkShadow(n, func(x *dom.Node) bool {
				if x.State&dom.Custom != 0 {
					if def := e.defOf(x); def != nil && !def.disconnected.IsUndefined() && (!e.moving || def.moved.IsUndefined()) {
						e.call(def.disconnected, e.wrap(x))
					}
				}
				return !x.Is(atom.Template)
			})
		}
	}
	d.AttrChanged = func(n *dom.Node, name, old string, had bool) {
		if strings.HasPrefix(name, "on") {
			e.handlerAttr(n, name[2:], had)
		}
		if name == "style" && len(e.csp) > 0 {
			if e.cssom {
				e.styleSet(n, n.Attr("style"))
			} else {
				e.styleAttr(n, old)
			}
		}
		if name == "popover" {
			e.popoverAttrChanged(n, old, had)
		}
		if name == "type" && n.Is(atom.Input) {
			e.inputTypeChanged(n, old, had)
		}
		if e.faceOn && (name == "disabled" || name == "form" || name == "id") {
			e.faceNudge(nil)
		}
		if n.Is(atom.Link) && (name == "href" || name == "rel" || name == "sizes" || name == "type") {
			e.z.iconLinksChanged(e.d)
		}
		if n.Is(atom.Link) && (name == "href" || name == "rel" || name == "as" || name == "type" || name == "disabled" ||
			name == "media" || name == "imagesrcset" || name == "imagesizes") {
			e.linkSheet(n)
		}
		if dom.Shapes(name) {
			e.flowNote(n, nil)
		}
		if (name == "src" || name == "srcset" || name == "sizes") && n.Is(atom.Img) {
			e.imgLoad(n)
		}
		if n.Is(atom.Img) && imgAsks(n) && (name == "crossorigin" && corsState(old, had) != corsState(n.Attr(name), n.HasAttr(name)) ||
			name == "referrerpolicy" && referrerState(old) != referrerState(n.Attr(name))) {
			e.imgLoad(n)
		}
		if name == "loading" && e.lazyStart[n] != nil && !layout.Lazy(n) {
			e.startLazy(n)
		}
		if n.Is(atom.Source) && n.Parent != nil && n.Parent.Is(atom.Picture) && e.docOf(n) == e.d.dom &&
			(name == "srcset" || name == "sizes" || name == "media" || name == "type") {
			for k := n.Next; k != nil; k = k.Next {
				if k.Is(atom.Img) {
					e.imgLoad(k) // (its image may be another now)
				}
			}
		}
		if (name == "width" || name == "height") && n.Is(atom.Canvas) {
			e.canvasResized(n)
		}
		if name == "slot" || name == "name" && n.Tag == "slot" {
			e.slotWatch(n.Parent)
		}
		if name == "muted" && isMediaEl(n) {
			e.mediaNudge(n, "muted")
		}
		if name == "src" && isMediaEl(n) && hasSrc(n) {
			e.mediaNudge(n, "src") // (setting src loads)
		}
		if name == "src" && isTrackEl(n) {
			e.mediaNudge(n, "track-src")
		}
		if name == "open" && n.Is(atom.Details) && n.Namespace == "" {
			e.detailsToggled(n, had)
		}
		if n.State&dom.Custom == 0 {
			return
		}
		def := e.defOf(n)
		if def == nil || def.attrChanged.IsUndefined() || !def.observed[name] {
			return
		}
		oldV, newV := js.Null, js.Null
		if had {
			oldV = vm.ToValue(old)
		}
		if n.HasAttr(name) {
			newV = vm.ToValue(n.Attr(name))
		}
		e.call(def.attrChanged, e.wrap(n), vm.ToValue(name), oldV, newV, js.Null)
	}
}

// domErr is a DOMException-like error to throw or reject with.
func (e *scriptEnv) domErr(name, msg string) *js.Object {
	msg = e.vm.WithHostPrefix(msg)    // (a binding's: what failed first)
	if name == "QuotaExceededError" { // (an interface of its own)
		if c := e.vm.Global().Get(name).Object(); c != nil {
			if o, err := e.vm.Construct(c.Value(), e.vm.ToValue(msg)); err == nil {
				return o
			}
		}
	}
	if c := e.vm.Global().Get("DOMException").Object(); c != nil {
		if o, err := e.vm.Construct(c.Value(), e.vm.ToValue(msg), e.vm.ToValue(name)); err == nil {
			return o
		}
	}
	return e.vm.NewError("Error", name+": "+msg)
}

// define is customElements.define.
func (e *scriptEnv) define(name string, ctorV, opts js.Value) {
	vm, r := e.vm, e.ce
	ctor := ctorV.Object()
	if ctor == nil || !ctor.IsConstructor() {
		panic(vm.TypeError("parameter 2 is not of type 'Function'."))
	}
	if !dom.CustomName(name) {
		panic(e.domErr("SyntaxError", "\""+name+"\" is not a valid custom element name"))
	}
	if r.defs[name] != nil {
		panic(e.domErr("NotSupportedError", "'"+name+"' has already been defined"))
	}
	if r.byCtor[ctor] != nil {
		panic(e.domErr("NotSupportedError", "this constructor has already been used with this registry"))
	}
	def := &ceDef{name: name, ctor: ctor, observed: map[string]bool{}}
	if o := opts.Object(); o != nil {
		if x := o.Get("extends"); !x.IsUndefined() {
			def.extends = strings.ToLower(x.String())
			if dom.CustomName(def.extends) {
				panic(e.domErr("NotSupportedError", "a custom element can't extend another"))
			}
		}
	}
	proto := ctor.Get("prototype").Object()
	if proto == nil {
		panic(vm.TypeError("customElements.define: the prototype isn't an object"))
	}
	def.proto = proto
	cb := func(k string) js.Value {
		v := proto.Get(k)
		if v.IsUndefined() {
			return js.Undefined
		}
		if _, ok := assertFunction(v); !ok {
			panic(vm.TypeError("customElements.define: " + k + " isn't a function"))
		}
		return v
	}
	def.connected = cb("connectedCallback")
	def.disconnected = cb("disconnectedCallback")
	def.moved = cb("connectedMoveCallback")
	def.adopted = cb("adoptedCallback")
	def.attrChanged = cb("attributeChangedCallback")
	def.formAssoc = ctor.Get("formAssociated").Truthy()
	if !def.attrChanged.IsUndefined() {
		if oa := ctor.Get("observedAttributes"); !oa.IsUndefined() {
			from, _ := assertFunction(vm.Global().Get("Array").Object().Get("from"))
			arr, err := from(js.Undefined, oa)
			if err != nil {
				panic(err)
			}
			var names []any
			if err := vm.ExportTo(arr, &names); err == nil {
				for _, x := range names {
					if s, ok := x.(string); ok {
						def.observed[s] = true
					}
				}
			}
		}
	}
	r.defs[name] = def
	r.byCtor[ctor] = def
	// Those in the document already, in order.
	var todo []*dom.Node
	e.walkShadow(e.d.dom.Root, func(x *dom.Node) bool {
		if x.Is(atom.Template) {
			return false
		}
		if x.State&dom.Custom == 0 && e.defOf(x) == def {
			todo = append(todo, x)
		}
		return true
	})
	for _, x := range todo {
		e.upgrade(x, def)
	}
	for _, res := range r.waiting[name] {
		res(ctor.Value())
	}
	delete(r.waiting, name)
}

// upgrade runs def's constructor for n, then its callbacks for the
// attributes it has and being in the document.
func (e *scriptEnv) upgrade(n *dom.Node, def *ceDef) {
	if n.State&dom.Custom != 0 {
		return
	}
	o := e.wrap(n).Object()
	o.SetProto(def.proto)
	r := e.ce
	r.building = append(r.building, &ceBuild{n: n, def: def})
	ok := true
	e.guard("<"+def.name+">'s constructor", func() error {
		_, err := e.vm.Construct(def.ctor.Value())
		if err != nil {
			ok = false
		}
		return err
	})
	r.building = r.building[:len(r.building)-1]
	if !ok {
		return // failed: stays undefined
	}
	n.SetState(dom.Custom, true)
	if def.formAssoc {
		n.SetState(dom.FormAssociated, true)
		e.faceNudge(n)
	}
	if !def.attrChanged.IsUndefined() {
		for _, a := range append([]dom.Attr(nil), n.Attrs...) {
			if def.observed[a.Name] {
				e.call(def.attrChanged, o.Value(), e.vm.ToValue(a.Name), js.Null, e.vm.ToValue(a.Value), js.Null)
			}
		}
	}
	if !def.connected.IsUndefined() && e.connected(n) {
		e.call(def.connected, o.Value())
	}
}

// connectAll is n, just put in the document, and what's in it: custom
// elements told so, those defined upgraded.
func (e *scriptEnv) connectAll(n *dom.Node) {
	var todo []*dom.Node
	e.walkShadow(n, func(x *dom.Node) bool {
		if x.Is(atom.Template) {
			return false
		}
		if x.Type == dom.ElementNode {
			todo = append(todo, x)
		}
		return true
	})
	for _, x := range todo {
		def := e.defOf(x)
		if def == nil {
			continue
		}
		if x.State&dom.Custom == 0 {
			e.upgrade(x, def)
		} else if e.moving && !def.moved.IsUndefined() {
			e.call(def.moved, e.wrap(x))
		} else if !def.connected.IsUndefined() && e.connected(x) {
			e.call(def.connected, e.wrap(x))
		}
	}
}

// upgradeCloned upgrades the custom elements in x, just cloned, if it's
// in the page's document: cloning creates them (as a document with a
// browsing context does) and upgrades them before the call returns, so
// a template's clone has them constructed before it's put anywhere (Lit
// sets their properties then). A clone in an inert document (a
// template's) waits till it's adopted and connected.
func (e *scriptEnv) upgradeCloned(x *dom.Node) {
	if e.ce != nil && len(e.ce.defs) > 0 && x != nil && x.Doc() == e.d.dom {
		e.upgradeAll(x, false)
	}
}

// inTemplate reports whether n is in a template's contents.
func (e *scriptEnv) inTemplate(n *dom.Node) bool {
	if len(e.templates) == 0 {
		return false
	}
	for n.Parent != nil {
		n = n.Parent
	}
	if n.Type != dom.FragmentNode {
		return false
	}
	for _, f := range e.templates {
		if f == n {
			return true
		}
	}
	return false
}

// upgradeAll upgrades what in n can be (customElements.upgrade).
func (e *scriptEnv) upgradeAll(n *dom.Node, _ bool) {
	var todo []*dom.Node
	e.walkShadow(n, func(x *dom.Node) bool {
		if x.Type == dom.ElementNode && x.State&dom.Custom == 0 && e.defOf(x) != nil {
			todo = append(todo, x)
		}
		return !x.Is(atom.Template)
	})
	for _, x := range todo {
		e.upgrade(x, e.defOf(x))
	}
}

// construct is HTMLElement's constructor (and its kinds'): super() from a
// definition's, giving the element being upgraded or a new one.
func (e *scriptEnv) construct(c js.Call) *js.Object {
	r := e.ce
	var def *ceDef
	if r != nil && c.NewTarget != nil {
		def = r.byCtor[c.NewTarget]
	}
	if def == nil {
		panic(e.vm.TypeError("Illegal constructor"))
	}
	if k := len(r.building); k > 0 && r.building[k-1].def == def && !r.building[k-1].used {
		b := r.building[k-1]
		b.used = true
		o := e.wrap(b.n).Object()
		if p := c.NewTarget.Get("prototype").Object(); p != nil {
			o.SetProto(p)
		}
		return o
	}
	// new X(), or createElement: a new element.
	tag := def.name
	if def.extends != "" {
		tag = def.extends
	}
	n := e.d.dom.NewElement(tag)
	if def.extends != "" {
		n.Attrs = append(n.Attrs, dom.Attr{Name: "is", Value: def.name})
	}
	o := c.This.Object()
	e.bindNode(o, n)
	e.setWrapper(n, o)
	n.SetState(dom.Custom, true)
	return o
}

// createElement makes an element as document.createElement does: a
// defined custom one constructed.
// It's made in d (nil: e's): another window's document's are that
// window's to make (its registry); a document no window shows has no
// custom elements.
func (e *scriptEnv) createElement(d *dom.Document, tag string, is string) *dom.Node {
	if d == nil {
		d = e.d.dom
	}
	if d != e.d.dom {
		if o := e.docOwner(d); o != nil && o != e && o.agent == e.agent {
			return o.createElement(d, tag, is)
		}
	}
	if d.IsXML {
		ns := ""
		if d.ContentType == "application/xhtml+xml" {
			ns = dom.NSHTML
		}
		return d.NewElementNS(ns, "", tag)
	}
	tag = asciiLower(tag)
	if e.ce != nil && d == e.d.dom {
		name := tag
		if is != "" {
			name = is
		}
		if def := e.ce.defs[name]; def != nil && (def.extends == "" && name == tag || def.extends == tag) {
			var made *dom.Node
			e.guard("<"+def.name+">'s constructor", func() error {
				o, err := e.vm.Construct(def.ctor.Value())
				if err == nil {
					made = e.nodeOf(o.Value())
				}
				return err
			})
			if made != nil {
				return made
			}
		}
	}
	n := d.NewElementNS(dom.NSHTML, "", tag)
	n.ForceAsync = tag == "script"
	if is != "" {
		n.Attrs = append(n.Attrs, dom.Attr{Name: "is", Value: is})
	}
	return n
}

// connected says whether n is in the document, through shadow roots'
// hosts.
func (e *scriptEnv) connected(n *dom.Node) bool { return n.Connected() }

// walkShadow walks n and what's in it, into shadow roots, as f does
// (false: not into x).
func (e *scriptEnv) walkShadow(n *dom.Node, f func(x *dom.Node) bool) { n.WalkShadow(f) }

// shadowHosts are the elements that may have a shadow root (beside
// custom elements).
func (e *scriptEnv) setupShadow(el *js.Object) {
	vm := e.vm
	e.method(el, "attachShadow", func(n *dom.Node, c js.Call) any {
		if !dom.ShadowHostOK(n) {
			panic(e.domErr("NotSupportedError", "This element does not support attachShadow"))
		}
		if n.Shadow() != nil {
			panic(e.domErr("NotSupportedError", "the element already has a shadow root"))
		}
		mode, focus, manual, ser, clon := "", false, false, false, false
		if o := c.Arg(0).Object(); o != nil {
			ser, clon = o.Get("serializable").Truthy(), o.Get("clonable").Truthy()
			if m := o.Get("mode"); !m.IsUndefined() {
				mode = m.String()
			}
			if f := o.Get("delegatesFocus"); !f.IsUndefined() {
				focus = f.Truthy()
			}
			if a := o.Get("slotAssignment"); !a.IsUndefined() {
				switch vm.ToString(a) {
				case "manual":
					manual = true
				case "named":
				default:
					panic(vm.TypeError("attachShadow: slotAssignment must be \"named\" or \"manual\""))
				}
			}
		}
		if mode != "open" && mode != "closed" {
			panic(vm.TypeError("Failed to read the 'mode' property from 'ShadowRootInit': The provided value '" + mode + "' is not a valid enum value of type ShadowRootMode."))
		}
		r := n.AttachShadow(mode, focus)
		si := r.ShadowInfo()
		si.Manual, si.Serializable, si.Clonable = manual, ser, clon
		return r
	})
	e.acc(el, "shadowRoot", func(n *dom.Node) any {
		if r := n.Shadow(); r != nil && r.ShadowInfo().Mode == "open" {
			return r
		}
		return nil
	}, nil)
	e.acc(el, "assignedSlot", func(n *dom.Node) any {
		if s := dom.AssignedSlot(n); s != nil && dom.ShadowRootOf(s).ShadowInfo().Mode == "open" {
			return s
		}
		return nil
	}, nil)
	e.acc(el, "slot", func(n *dom.Node) any { return n.Attr("slot") }, func(n *dom.Node, v js.Value) {
		n.SetAttr("slot", v.String())
	})
	if t := e.protos["Text"]; t != nil {
		e.acc(t, "assignedSlot", func(n *dom.Node) any {
			if s := dom.AssignedSlot(n); s != nil && dom.ShadowRootOf(s).ShadowInfo().Mode == "open" {
				return s
			}
			return nil
		}, nil)
	}
	// Slots.
	flatten := func(c js.Call) bool {
		if o := c.Arg(0).Object(); o != nil {
			if f := o.Get("flatten"); !f.IsUndefined() {
				return f.Truthy()
			}
		}
		return false
	}
	assigned := func(n *dom.Node, c js.Call) []*dom.Node {
		if !dom.IsSlot(n) {
			return nil
		}
		if flatten(c) {
			return dom.AssignedFlat(n)
		}
		return dom.Assigned(n)
	}
	e.method(el, "assignedNodes", func(n *dom.Node, c js.Call) any {
		var out []any
		for _, x := range assigned(n, c) {
			out = append(out, e.wrap(x))
		}
		return vm.ToValue(out)
	})
	// assign(...nodes): a manual slot's.
	if p := e.protos["HTMLSlotElement"]; p != nil {
		e.method(p, "assign", func(n *dom.Node, c js.Call) any {
			var ns []*dom.Node
			for i := range c.Args {
				x := e.nodeOf(c.Arg(i))
				if x == nil || x.Type != dom.ElementNode && x.Type != dom.TextNode {
					panic(vm.TypeError("Failed to execute 'assign' on 'HTMLSlotElement': parameter " + strconv.Itoa(i+1) + " is not of type 'Element' or 'Text'."))
				}
				if !slices.Contains(ns, x) {
					ns = append(ns, x)
				}
			}
			dom.Assign(n, ns)
			if r := dom.ShadowRootOf(n); r != nil {
				e.slotWatch(r.Host())
			}
			return js.Undefined
		})
	}
	e.method(el, "assignedElements", func(n *dom.Node, c js.Call) any {
		var out []any
		for _, x := range assigned(n, c) {
			if x.Type == dom.ElementNode {
				out = append(out, e.wrap(x))
			}
		}
		return vm.ToValue(out)
	})
	sr := e.protos["ShadowRoot"]
	e.acc(sr, "host", func(n *dom.Node) any { return n.Host() }, nil)
	e.acc(sr, "mode", func(n *dom.Node) any { return n.ShadowInfo().Mode }, nil)
	e.acc(sr, "delegatesFocus", func(n *dom.Node) any { return n.ShadowInfo().DelegatesFocus }, nil)
	e.acc(sr, "serializable", func(n *dom.Node) any { return n.ShadowInfo().Serializable }, nil)
	e.acc(sr, "clonable", func(n *dom.Node) any { return n.ShadowInfo().Clonable }, nil)
	// getHTML({serializableShadowRoots, shadowRoots}): the markup with
	// those shadow roots as declarative ones.
	getHTML := func(n *dom.Node, c js.Call) any {
		ser, roots := false, []*dom.Node(nil)
		if o := c.Arg(0).Object(); o != nil {
			ser = o.Get("serializableShadowRoots").Truthy()
			if l := o.Get("shadowRoots").Object(); l != nil {
				for i, k := 0, int(l.Get("length").ToInteger()); i < k; i++ {
					x := e.nodeOf(l.Get(strconv.Itoa(i)))
					if x == nil || !x.IsShadowRoot() {
						panic(vm.TypeError("Failed to execute 'getHTML': Failed to read the 'shadowRoots' property from 'GetHTMLOptions': Failed to convert value to 'ShadowRoot'."))
					}
					roots = append(roots, x)
				}
			}
		}
		if n.Is(atom.Template) {
			n = e.templateContent(n)
		}
		return n.ShadowHTML(ser, roots)
	}
	e.method(el, "getHTML", getHTML)
	e.method(sr, "getHTML", getHTML)
	e.acc(sr, "slotAssignment", func(n *dom.Node) any {
		if n.ShadowInfo().Manual {
			return "manual"
		}
		return "named"
	}, nil)
	e.acc(sr, "activeElement", func(n *dom.Node) any {
		f := e.z.focusEl
		if f == nil {
			return nil
		}
		// The focused element, retargeted into this tree.
		for x := f; x != nil; {
			if dom.ShadowRootOf(x) == n {
				return x
			}
			r := x.RootOf()
			if !r.IsShadowRoot() {
				return nil
			}
			x = r.Host()
		}
		return nil
	}, nil)
	e.acc(sr, "innerHTML", func(n *dom.Node) any { return n.HTML(false) }, func(n *dom.Node, v js.Value) {
		f := e.markup(n, n.Host(), v.String())
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
		n.InsertBefore(f, nil)
	})
	e.method(sr, "setHTMLUnsafe", func(n *dom.Node, c js.Call) any {
		d := e.docOf(n)
		f := e.markup(n, n.Host(), c.Arg(0).String())
		d.Declarative(f, nil)
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
		n.InsertBefore(f, nil)
		return js.Undefined
	})
	e.method(sr, "getElementById", func(n *dom.Node, c js.Call) any {
		id := c.Arg(0).String()
		return n.Find(func(x *dom.Node) bool { return x.ID() == id })
	})
	e.method(sr, "elementFromPoint", func(n *dom.Node, c js.Call) any {
		z := e.z
		z.scriptLayout()
		if z.page == nil {
			return nil
		}
		hit, _ := z.hitAt(float32(c.Arg(0).ToNumber()), float32(c.Arg(1).ToNumber()))
		x := element(hit)
		if x == nil {
			return nil
		}
		t := retarget(x, n)
		if dom.ShadowRootOf(t) != n {
			return nil
		}
		return t
	})
}

// adopt sets a document's or shadow root's adoptedStyleSheets (their
// texts), restyling with them.
func (e *scriptEnv) adopt(owner *dom.Node, texts []string) {
	switch {
	case owner == nil:
		return
	case owner.Type == dom.DocumentNode:
		e.d.dom.Adopted = texts
	case owner.IsShadowRoot():
		owner.ShadowInfo().Adopted = texts
	default:
		return
	}
	e.sheetsDirty, e.domDirty = true, true
}

// styleSheet takes in a <style>'s sheet as a script changed it, made
// when the element's text was base.
func (e *scriptEnv) styleSheet(n *dom.Node, base, text string) {
	if n == nil || !n.IsElement() {
		return
	}
	d := e.d.dom
	if d.CSSOM == nil {
		d.CSSOM = map[*dom.Node][2]string{}
	}
	d.CSSOM[n] = [2]string{base, text}
	e.sheetsDirty, e.domDirty = true, true
	e.z.restyled()
}

// What a link has of a style sheet, for scripts.
const (
	sheetNone   = iota // none (yet)
	sheetOpaque        // one the page can't read
	sheetRead          // one it can
)

// linkSource is the text of the sheet link n has loaded.
func (e *scriptEnv) linkSource(n *dom.Node) (string, int) {
	href := ""
	if n != nil && e.d.sheets != nil && !n.HasAttr("disabled") {
		href = strings.TrimSpace(n.Attr("href"))
	}
	if href == "" {
		return "", sheetNone
	}
	s := e.resolve(href)
	src, ok := e.d.sheets.has(s)
	if !ok {
		return "", sheetNone
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", sheetNone
	}
	if u.Scheme != "data" && u.Scheme != "blob" && !n.HasAttr("crossorigin") && (e.d.url == nil || !sameOrigin(u, e.d.url)) {
		return "", sheetOpaque
	}
	return src, sheetRead
}

type slotSeen struct {
	root  *dom.Node
	nodes []*dom.Node
}

// slotWatch is called as parent's children (or a slot or slottable's
// name) change: the slots whose assigned nodes changed by it are
// signalled, to get slotchange once the mutation observers have run.
// (A slot without assigned nodes whose own children change is
// signalled too: its fallback content.)
func (e *scriptEnv) slotWatch(parent *dom.Node) {
	if parent == nil {
		return
	}
	root := parent.Shadow() // a host's child
	if root == nil {
		root = dom.ShadowRootOf(parent) // slots, in a shadow tree
	}
	// (Only then whether anyone listens: that can mean looking through the
	// page for on<type> attributes, every time its shape changes.)
	if root == nil || !e.wants("slotchange") {
		return
	}
	if e.slotSeen == nil {
		e.slotSeen = map[*dom.Node]slotSeen{}
	}
	check := func(s *dom.Node) {
		now := dom.Assigned(s)
		was := e.slotSeen[s]
		if sameNodes(now, was.nodes) {
			return
		}
		if len(now) == 0 {
			delete(e.slotSeen, s)
		} else {
			e.slotSeen[s] = slotSeen{root, now}
		}
		e.signalSlot(s)
	}
	// (those that had nodes first: a removed slot, say, lost them)
	for s, was := range e.slotSeen {
		if was.root == root {
			check(s)
		}
	}
	slots := dom.Slots(root)
	for s := range root.ShadowInfo().Given {
		if !slices.Contains(slots, s) {
			slots = append(slots, s)
		}
	}
	for _, s := range slots {
		if _, had := e.slotSeen[s]; !had {
			check(s)
		}
	}
	if dom.IsSlot(parent) && len(dom.Assigned(parent)) == 0 {
		e.signalSlot(parent)
	}
}

// signalSlot is "signal a slot change": s gets slotchange (once) at the
// next mutation observer delivery.
func (e *scriptEnv) signalSlot(s *dom.Node) {
	if slices.Contains(e.slotSignals, s) {
		return
	}
	e.slotSignals = append(e.slotSignals, s)
	e.queueMutations()
}

// slotChanges fires slotchange at the signalled slots, in order.
func (e *scriptEnv) slotChanges() {
	ss := e.slotSignals
	e.slotSignals = nil
	for _, s := range ss {
		e.fire(s, newEvent("slotchange", true, false))
	}
}

func sameNodes(a, b []*dom.Node) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
