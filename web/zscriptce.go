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
// Which registry an element's definition is in: zscriptregistry.go.

// watchElements tells custom elements what happens to them in d: e's
// document, or one no window shows that they (or elements that may be)
// were put in. In e's, it's also where the rest hears of its changes.
func (e *scriptEnv) watchElements(d *dom.Document) {
	if d != e.d.dom {
		if d.Inserted == nil && e.docOwner(d) == nil {
			d.Left = func(n *dom.Node, to *dom.Document) { e.elementsLeft(d, n, to) }
			d.Inserted = func(n *dom.Node) {
				e.elementsInserted(n)
				e.detailsInserted(n)
			}
			d.Removed = e.elementsRemoved
			d.AttrChanged = func(n *dom.Node, name, old string, had bool) {
				if d.AttrForeign {
					e.elementAttr(n, name, old, had)
					return
				}
				if name == "open" && n.Is(atom.Details) && n.Namespace == "" {
					e.detailsToggled(n, had)
				}
				if name == "name" && n.Is(atom.Details) {
					e.detailsInserted(n)
				}
				e.elementAttr(n, name, old, had)
			}
		}
		return
	}
	d.Make = func(_, n *dom.Node) *dom.Node { return e.parserMakes(d, n) }
	d.NoShadow = func(n *dom.Node) bool { def := e.defOf(n); return def != nil && def.noShadow }
	d.Left = func(n *dom.Node, to *dom.Document) {
		e.scriptsLeft(n)
		e.imagesLeft(n)
		e.listenersLeft(n, to)
		e.elementsLeft(d, n, to)
	}
	d.Inserted = func(n *dom.Node) {
		e.stylesIn(n)
		e.sheetsMoved(n)
		e.styleKids(n.Parent)
		e.metaPut(n)
		if n.Is(atom.Link) {
			e.z.iconLinksChanged(e.d)
			if rel := hintOf(dom.Keywords(n.Attr("rel"))); rel != "" && n.Connected() && e.docOf(n) == e.d.dom {
				e.linkHint(n, rel, false) // (at once: before what it's for)
			}
		}
		e.pictureMoved(n, n.Parent)
		if d.Autofocus && !e.autoDone() && n.Type == dom.ElementNode && n.Connected() {
			e.d.autoLook(n)
		}
		e.flowNote(n.Parent, n)
		e.slotWatch(n.Parent)
		if e.agent.ceOn && (e.agent.reacting == nil || d.Placing == n) {
			defer e.react()()
		}
		e.elementsInserted(n)
		e.detailsInserted(n)
		if e.faceOn {
			e.faceNudge(nil)
		}
		for _, m := range mediaInserted(n) {
			e.mediaNudge(m, "insert")
		}
		e.trackMoved(n, nil)
	}
	d.Removing = e.framesLeaving
	d.Removed = func(n, from *dom.Node) {
		if len(e.opaque) > 0 {
			e.opaqueLeft()
		}
		if from.Is(atom.Textarea) && e.textSels[from] != nil {
			e.fieldState(from) // (what's selected in it can't be past its end)
		}
		if m := e.d.motion; m != nil && len(m.els) > 0 && !e.moving && n.Type == dom.ElementNode {
			if m.out == nil {
				m.out = map[*dom.Node]bool{}
			}
			m.out[n] = true
		}
		if !e.moving {
			e.fsRemoved(n)
			e.lockRemoved()
			e.popRemoved(n)
			e.overRemoved(n, from)
			if e.d == e.z.cur {
				e.z.scrollsGone(n)
			}
		}
		if e.interests > 0 {
			e.interested("gone", nil, nil)
		}
		if e.z.focusEl != nil && !e.moving && n.Type == dom.ElementNode && e.d == e.z.cur {
			prev := from.LastChild
			if x := d.RemovedNext; x != nil {
				prev = x.Prev
			}
			e.z.focusRemoved(prev, from)
		}
		if s := e.z.pick.sel; s != nil && !e.moving && !s.Connected() {
			e.z.closeSelect(false)
		}
		if n.Is(atom.Link) {
			e.z.iconLinksChanged(e.d)
		}
		e.sheetsMoved(n)
		if !d.Clearing {
			e.styleKids(from)
		}
		e.linksGone(n)
		for _, m := range mediaIn(n) {
			e.mediaNudge(m, "remove")
		}
		e.pictureMoved(n, from)
		e.trackMoved(n, from)
		e.flowNote(from, n)
		e.slotWatch(from)
		e.elementsRemoved(n, from)
		if e.faceOn && !e.moving {
			e.faceNudge(nil)
		}
	}
	d.AttrChanged = func(n *dom.Node, name, old string, had bool) {
		if d.AttrForeign { // (it means nothing to the element, but by a script's say)
			e.elementAttr(n, name, old, had)
			return
		}
		if strings.HasPrefix(name, "on") {
			e.handlerAttr(n, name[2:], had)
			if len(e.csp) > 0 && handlerAttrs[name] && n.HasAttr(name) {
				e.handlerOK(n, name, n.Attr(name))
			}
		}
		if name == "style" && len(e.csp) > 0 {
			if e.cssom {
				e.styleSet(n, n.Attr("style"))
			} else {
				e.styleAttr(n, old)
			}
		}
		if name == "autofocus" && !had && !e.autoDone() && n.Connected() {
			if e.d.autoNot == nil {
				e.d.autoNot = map[*dom.Node]bool{}
			}
			e.d.autoNot[n] = true // (it counts as it comes to the page)
		}
		if (name == "popovertarget" || name == "commandfor" || name == "interestfor") && e.popSaid != nil {
			e.guard("a button's target", func() error {
				_, err := e.popSaid(js.Undefined, e.wrap(n), js.Str(name))
				return err
			})
		}
		if name == "popover" {
			e.popoverAttrChanged(n, old, had)
		}
		if (name == "marginwidth" || name == "marginheight") && n.IsFrame() {
			if f := e.z.frames[n]; f != nil && f.child != nil && f.child.cur != nil {
				if b := f.child.cur.dom.Body(); b != nil {
					b.MarkStyle(false)
					f.child.restyled()
				}
			}
		}
		if name == "open" && !had && n.Is(atom.Dialog) {
			e.z.shownOver(n)
		}
		if (name == "multiple" || name == "size") && n == e.z.pick.sel {
			e.z.checkPicker()
		}
		if name == "type" && n.Is(atom.Input) {
			e.inputTypeChanged(n, old, had)
		}
		if name == "value" && n.Is(atom.Input) {
			e.defaultChanged(n)
		}
		if e.faceOn && (name == "disabled" || name == "form" || name == "id") {
			e.faceNudge(nil)
		}
		if n.Is(atom.Link) && (name == "href" || name == "rel" || name == "sizes" || name == "type") {
			e.z.iconLinksChanged(e.d)
		}
		if name == "disabled" && had && n.Is(atom.Link) && !n.HasAttr(name) && n.Doc() != nil {
			if n.Doc().LinksOn == nil {
				n.Doc().LinksOn = map[*dom.Node]bool{}
			}
			n.Doc().LinksOn[n] = true
		}
		if n.Is(atom.Link) && (name == "href" || name == "rel" || name == "as" || name == "type" || name == "disabled" ||
			name == "media" || name == "imagesrcset" || name == "imagesizes" || name == "blocking") {
			e.linkSheet(n)
		}
		if name == "type" && n.IsStyle() && n.Connected() && (n.Attr("type") != old || !had) {
			e.styleSheetLoad(n, true)
		}
		if (name == "src" || strings.HasSuffix(name, "href")) && n.IsScript() && givesSrc(n) {
			e.scriptGiven(n)
		}
		if n.IsSVG("image") && (name == "href" || name == "xlink:href" && !n.HasAttr("href")) {
			e.imgLoad(n)
		}
		if n.IsSVG("use") && (name == "href" || name == "xlink:href" && !n.HasAttr("href")) && n.Connected() {
			e.useLoad(n)
		}
		if name == "src" && n.IsFrame() {
			if f := e.z.frames[n]; f != nil {
				f.goes = "" // (by the base as it is now)
			}
		}
		if name == "src" && had && n.IsFrame() && old == n.Attr("src") && !n.HasAttr("srcdoc") {
			if f := e.z.frames[n]; f != nil && f.source != "about:blank" {
				f.source = "" // (set to what it was, it's loaded again)
				e.z.restyled()
			}
		}
		if name == "src" && n.IsFrame() && !n.HasAttr("srcdoc") {
			if f := e.z.frames[n]; f != nil && f.source == "about:blank" {
				if s := strings.TrimSpace(n.Attr("src")); s == "" || e.z.resolve(s) == "about:blank" {
					f.source, f.again = "", true
					e.z.restyled()
				}
			}
		}
		if name == "loading" && n.Is(atom.Iframe) && !layout.Lazy(n) {
			if f := e.z.frames[n]; f != nil {
				f.start()
			}
		}
		if (name == "data" || name == "src" || name == "type" || name == "classid") && n.Namespace == "" && (n.Is(atom.Object) || n.Is(atom.Embed)) {
			e.z.embedAnew(n)
		}
		if dom.Shapes(name) {
			e.flowNote(n, nil)
		}
		if name == "lang" || name == "xml:lang" { // (what's in it can change width)
			e.flowOver = true
		}
		if (name == "src" || name == "srcset" || name == "sizes") && isImg(n) {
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
					k.MarkStyle(false)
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
		if name == "disablepictureinpicture" && e.pip != nil && e.pip.el == n && n.HasAttr(name) {
			e.pipLeave()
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
		if name == "name" && n.Is(atom.Details) {
			e.detailsInserted(n)
		}
		e.elementAttr(n, name, old, had)
	}
}

// elementsLeft tells the custom elements in n, which went from one
// document to another.
func (e *scriptEnv) elementsLeft(from *dom.Document, n *dom.Node, to *dom.Document) {
	if !e.agent.ceOn {
		return
	}
	e.walkShadow(n, func(x *dom.Node) bool {
		if def := ceOf(x); def != nil {
			e.watchElements(to)
			def.call(def.adopted, x, e.wrap(from.Root), e.wrap(to.Root))
		} else if x.Type == dom.ElementNode {
			if r := e.registryOf(x.Registry()); r != nil && r.dom.Scoped {
				e.watchElements(to)
			}
		}
		return true
	})
}

// elementsInserted connects and upgrades the custom elements in n, just
// inserted.
func (e *scriptEnv) elementsInserted(n *dom.Node) {
	if e.agent.ceOn && e.connected(n) {
		e.connectAll(n)
	}
}

// elementsRemoved tells the custom elements in n, taken out of from.
func (e *scriptEnv) elementsRemoved(n, from *dom.Node) {
	if !e.agent.ceOn || !e.connected(from) {
		return
	}
	e.walkShadow(n, func(x *dom.Node) bool {
		if def := ceOf(x); def != nil && (!e.moving || def.moved.IsUndefined()) {
			def.call(def.disconnected, x)
		}
		return true
	})
}

// elementAttr tells custom element n of an attribute that changed.
func (e *scriptEnv) elementAttr(n *dom.Node, name, old string, had bool) {
	def, ns := ceOf(n), n.Doc().AttrNS
	if def == nil || def.attrChanged.IsUndefined() {
		return
	}
	at := dom.Attr{Name: name, NS: ns}
	if !def.observed[at.Local()] {
		return
	}
	vm := def.reg.e.vm
	oldV, newV := js.Null, js.Null
	if had {
		oldV = vm.ToValue(old)
	}
	if i := n.AttrIndexNS(ns, at.Local()); i >= 0 {
		newV = vm.ToValue(n.Attrs[i].Value)
	}
	def.call(def.attrChanged, n, vm.ToValue(at.Local()), oldV, newV, def.reg.e.value(nsValue(ns)))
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

// define is CustomElementRegistry.define, called in e's window.
func (r *ceRegistry) define(e *scriptEnv, name string, ctorV, opts js.Value) {
	vm := e.vm
	ctor := ctorV.Object()
	if ctor == nil || !ctor.IsConstructor() {
		panic(vm.TypeError("parameter 2 is not of type 'Function'."))
	}
	extends := ""
	extended := false
	if o := opts.Object(); o != nil {
		if x := o.Get("extends"); !x.IsUndefined() {
			extends, extended = vm.ToString(x), true
		}
	}
	if !dom.CustomName(name) {
		panic(e.domErr("SyntaxError", "\""+name+"\" is not a valid custom element name"))
	}
	if r.defs[name] != nil {
		panic(e.domErr("NotSupportedError", "the name \""+name+"\" has already been used with this registry"))
	}
	if r.byCtor[ctor] != nil {
		panic(e.domErr("NotSupportedError", "this constructor has already been used with this registry"))
	}
	if extended {
		switch {
		case r.dom.Scoped:
			panic(e.domErr("NotSupportedError", "a scoped registry can't extend a built-in element"))
		case dom.CustomName(extends):
			panic(e.domErr("NotSupportedError", "\""+extends+"\" is a valid custom element name"))
		case unknownTag(extends):
			panic(e.domErr("NotSupportedError", "\""+extends+"\" is the tag name of an unknown element"))
		}
	}
	if r.defining {
		panic(e.domErr("NotSupportedError", "an element definition is already being processed"))
	}
	def := &ceDef{reg: r, name: name, extends: extends, ctor: ctor, observed: map[string]bool{}}
	r.defining = true
	func() {
		defer func() { r.defining = false }()
		def.read(e)
	}()
	r.defs[name] = def
	r.byCtor[ctor] = def
	e.agent.ceOn = true
	// Those in its documents already, in order.
	docs := []*dom.Document{r.e.d.dom}
	if r.dom.Scoped {
		docs = append([]*dom.Document(nil), r.docs...)
	}
	for _, d := range docs {
		var todo []*dom.Node
		e.walkShadow(d.Root, func(x *dom.Node) bool {
			if x.Type == dom.ElementNode && x.CEState() == dom.CEUndefined && x.Registry() == r.dom && e.defOf(x) == def {
				todo = append(todo, x)
			}
			return true
		})
		func() {
			defer e.react()()
			for _, x := range todo {
				e.toUpgrade(x)
			}
		}()
	}
	if w := r.waiting[name]; w != nil {
		delete(r.waiting, name)
		w.resolve(ctor.Value())
	}
}

// read is what def's class says of it.
func (def *ceDef) read(e *scriptEnv) {
	vm := e.vm
	proto := def.ctor.Get("prototype").Object()
	if proto == nil {
		panic(vm.TypeError("constructor prototype is not an object"))
	}
	cb := func(k string) js.Value {
		v := proto.Get(k)
		if v.IsUndefined() {
			return js.Undefined
		}
		if _, ok := assertFunction(v); !ok {
			panic(vm.TypeError("\"" + k + "\" is not a callable object"))
		}
		return v
	}
	list := func(k string) []string {
		v := def.ctor.Get(k)
		if v.IsUndefined() {
			return nil
		}
		var out []string
		for _, x := range vm.IDLSequence(v) {
			out = append(out, vm.ToString(x))
		}
		return out
	}
	def.connected = cb("connectedCallback")
	def.disconnected = cb("disconnectedCallback")
	def.moved = cb("connectedMoveCallback")
	def.adopted = cb("adoptedCallback")
	def.attrChanged = cb("attributeChangedCallback")
	if !def.attrChanged.IsUndefined() {
		for _, s := range list("observedAttributes") {
			def.observed[s] = true
		}
	}
	off := list("disabledFeatures")
	def.noInternals, def.noShadow = slices.Contains(off, "internals"), slices.Contains(off, "shadow")
	if def.formAssoc = def.ctor.Get("formAssociated").Truthy(); def.formAssoc {
		def.form = map[string]js.Value{}
		for _, k := range []string{"formAssociatedCallback", "formResetCallback", "formDisabledCallback", "formStateRestoreCallback"} {
			def.form[k] = cb(k)
		}
	}
}

// building runs f with new ctor() giving elements of registry reg
// (super(), before the element's known).
func (a *agent) building(ctor *js.Object, reg *dom.Registry, f func()) {
	was, had := a.constructing[ctor]
	if a.constructing == nil {
		a.constructing = map[*js.Object]*dom.Registry{}
	}
	if reg == nil {
		delete(a.constructing, ctor)
	} else {
		a.constructing[ctor] = reg
	}
	defer func() {
		if had {
			a.constructing[ctor] = was
		} else {
			delete(a.constructing, ctor)
		}
	}()
	f()
}

// toUpgrade has n upgraded, by the definition it has.
func (e *scriptEnv) toUpgrade(n *dom.Node) {
	if def := e.defOf(n); def != nil {
		e.agent.reaction(n, func() { e.upgrade(n, def) })
	}
}

// upgrade runs def's constructor for n, then its callbacks for the
// attributes it has and being in the document.
func (e *scriptEnv) upgrade(n *dom.Node, def *ceDef) {
	if a := e.agent; a.mutHeld && a.depth == 0 {
		e.notifyMutations() // (the parser's made it: observers are told what's before it first)
	}
	if def == nil || n.CEState() != dom.CEUndefined {
		return
	}
	e = def.reg.e
	n.SetDefinition(dom.CEFailed, def)
	o := e.wrap(n)
	done := e.react() // (what follows is told it once it's constructed)
	defer done()
	if !def.attrChanged.IsUndefined() {
		for _, a := range n.Attrs {
			if def.observed[a.Local()] {
				def.call(def.attrChanged, n, e.vm.ToValue(a.Local()), js.Null, e.vm.ToValue(a.Value), def.reg.e.value(nsValue(a.NS)))
			}
		}
	}
	if e.connected(n) {
		def.call(def.connected, n)
	}
	def.building = append(def.building, &ceBuild{n: n})
	ok := false
	e.agent.building(def.ctor, n.Registry(), func() {
		e.homeOf(def.ctor).guard("<"+def.name+">'s constructor", func() error {
			if def.noShadow && n.Shadow() != nil {
				return e.vm.ExceptionOf(e.domErr("NotSupportedError", "The element already has a ShadowRoot though it is disabled by disabledFeatures static field.").Value())
			}
			n.SetDefinition(dom.CEPrecustomized, def)
			made, err := e.vm.Construct(def.ctor.Value())
			if err == nil && !made.Value().SameValue(o) {
				return e.vm.TypeError("The result must be the element being upgraded: the custom element constructor made another.")
			}
			ok = err == nil
			return err
		})
	})
	def.building = def.building[:len(def.building)-1]
	if !ok {
		n.SetDefinition(n.CEState(), nil)
		n.DropReactions()
		return // failed: stays undefined
	}
	n.SetDefinition(dom.CECustom, def)
	if def.formAssoc {
		n.SetState(dom.FormAssociated, true)
		n.Doc().Names++ // (one of its form's controls now)
		e.faceNudge(n)
	}
}

// connectAll is n, just put in the document, and what's in it: custom
// elements told so, those defined upgraded.
func (e *scriptEnv) connectAll(n *dom.Node) {
	var todo []*dom.Node
	e.walkShadow(n, func(x *dom.Node) bool {
		if x.Type == dom.ElementNode {
			if r := x.Registry(); r != nil && r.Scoped {
				if r := e.registryOf(r); r != nil {
					r.in(e, x.Doc())
				}
			}
			if x.State&dom.Custom != 0 || x.CEState() == dom.CEUndefined && e.defOf(x) != nil {
				todo = append(todo, x)
			}
		}
		return true
	})
	for _, x := range todo {
		def := ceOf(x)
		switch {
		case def == nil:
			e.toUpgrade(x)
		case e.moving && !def.moved.IsUndefined():
			def.call(def.moved, x)
		case e.connected(x):
			def.call(def.connected, x)
		}
	}
}

// upgradeAll upgrades what in x can be: as cloning, which creates
// elements and upgrades them before it returns, so a template's clone
// has them constructed before it's put anywhere (Lit sets their
// properties then), and the parser do. (What's in an inert document, as
// a template's contents are, has no registry.)
func (e *scriptEnv) upgradeAll(x *dom.Node) { e.upgradeIn(x, nil) }

// upgradeIn upgrades what in n can be, of registry reg's (nil: any).
func (e *scriptEnv) upgradeIn(n *dom.Node, reg *dom.Registry) {
	if n == nil || !e.agent.ceOn {
		return
	}
	var todo []*dom.Node
	e.walkShadow(n, func(x *dom.Node) bool {
		if x.Type == dom.ElementNode && x.CEState() == dom.CEUndefined && (reg == nil || x.Registry() == reg) && e.defOf(x) != nil {
			todo = append(todo, x)
		}
		return true
	})
	defer e.react()()
	for _, x := range todo {
		e.toUpgrade(x)
	}
}

// inTemplate reports whether n is in a template's contents.
func (e *scriptEnv) inTemplate(n *dom.Node) bool {
	d := n.Doc()
	return d != nil && d.IsInert()
}

// construct is the constructor of iface, HTMLElement or one of its
// kinds: super() from a definition's, giving the element being upgraded
// or a new one.
func (e *scriptEnv) construct(c js.Call, iface string) *js.Object {
	reg, on := e.agent.constructing[c.NewTarget]
	if !on {
		reg = e.d.dom.Reg
	}
	var def *ceDef
	if r := e.registryOf(reg); r != nil && c.NewTarget != nil {
		def = r.byCtor[c.NewTarget]
	}
	if def == nil {
		panic(e.vm.TypeError("Illegal constructor"))
	}
	tag := def.name
	if def.extends != "" {
		tag = def.extends
	}
	if want := htmlInterface(tag); want != iface {
		panic(e.vm.TypeError("Illegal constructor: a <" + tag + "> is an " + want + ", not an " + iface))
	}
	if k := len(def.building); k > 0 {
		b := def.building[k-1]
		if b.used {
			panic(e.vm.TypeError("This instance is already constructed"))
		}
		o := e.wrap(b.n).Object()
		p := c.NewTarget.Get("prototype").Object()
		if p == nil {
			p = e.protos[iface]
		}
		b.used = true
		o.SetProto(p)
		return o
	}
	// new X(), or createElement: a new element.
	n := e.d.dom.NewElement(tag)
	n.SetRegistry(reg)
	if def.extends != "" {
		n.SetIsValue(def.name)
	}
	o := c.This.Object()
	e.bindNode(o, n)
	e.setWrapper(n, o)
	n.SetDefinition(dom.CECustom, def)
	if def.formAssoc {
		n.SetState(dom.FormAssociated, true)
		n.Doc().Names++ // (one of its form's controls now)
		e.faceNudge(n)
	}
	return o
}

// htmlInterface is the interface of HTML's elements of that name.
func htmlInterface(tag string) string {
	if k, ok := htmlKinds[tag]; ok {
		return k
	}
	return "HTMLElement"
}

// elementOptions is what createElement's options say of the element made
// in d: its registry and its is value.
func (e *scriptEnv) elementOptions(v js.Value, d *dom.Document) (reg *dom.Registry, is *string) {
	reg = d.Reg
	o := v.Object()
	if o == nil {
		return
	}
	r, given := e.registryArg(o, true)
	if x := o.Get("is"); !x.IsUndefined() {
		s := e.vm.ToString(x)
		is = &s
	}
	if given {
		if is != nil {
			panic(e.domErr("NotSupportedError", "is and customElementRegistry can't both be given"))
		}
		reg = r
	}
	e.registryFits(reg, d)
	return
}

// createElement makes an element in d as document.createElement does, of
// registry reg: a defined custom one constructed.
func (e *scriptEnv) createElement(d *dom.Document, ns, prefix, local string, is *string, reg *dom.Registry) *dom.Node {
	plain := func() *dom.Node {
		n := d.NewElementNS(ns, prefix, local)
		n.SetRegistry(reg)
		if is != nil {
			n.SetIsValue(*is)
		}
		n.ForceAsync = n.IsScript()
		return n
	}
	r := e.registryOf(reg)
	if r == nil || ns != dom.NSHTML {
		return plain()
	}
	if r.dom.Scoped {
		e.watchElements(d)
	}
	isv := ""
	if is != nil {
		isv = *is
	}
	def := r.find(local, isv)
	if def == nil {
		return plain()
	}
	if def.extends != "" {
		n := plain()
		e.upgrade(n, def)
		return n
	}
	var made *dom.Node
	x := r.e
	e.agent.building(def.ctor, reg, func() {
		e.homeOf(def.ctor).guard("<"+def.name+">'s constructor", func() error {
			o, err := x.vm.Construct(def.ctor.Value())
			if err != nil {
				return err
			}
			n := x.nodeOf(o.Value())
			if n == nil || n.Type != dom.ElementNode || n.Namespace != "" {
				return x.vm.TypeError("The result must implement HTMLElement interface")
			}
			why := ""
			switch {
			case len(n.Attrs) > 0:
				why = "The result must not have attributes"
			case n.FirstChild != nil:
				why = "The result must not have children"
			case n.Parent != nil:
				why = "The result must not have a parent"
			case n.Doc() != d:
				why = "The result must be in the same document"
			case n.Tag != local:
				why = "The result must have the same localName"
			}
			if why != "" {
				return x.vm.ExceptionOf(x.domErr("NotSupportedError", why).Value())
			}
			made = n
			return nil
		})
	})
	if made == nil {
		n := plain()
		e.wrap(n).Object().SetProto(e.protos["HTMLUnknownElement"])
		n.SetDefinition(dom.CEFailed, nil)
		return n
	}
	made.Prefix = prefix
	made.SetRegistry(reg)
	return made
}

// parserMakes makes the custom element the parser met as n, if it's one:
// constructed with nothing in it, then given its attributes, before it's
// put in the page.
func (e *scriptEnv) parserMakes(d *dom.Document, n *dom.Node) *dom.Node {
	a := e.agent
	if !a.ceOn {
		return nil
	}
	var is *string
	if n.HasAttr("is") {
		s := n.Attr("is")
		is = &s
	}
	reg := n.RegistryIn(d) // (n's in no document yet)
	r := e.registryOf(reg)
	if r == nil || r.find(n.Tag, n.Attr("is")) == nil {
		return nil
	}
	if a.depth == 0 { // (who waits is told what's come so far)
		e.notifyMutations()
		if !e.vm.Running() {
			e.guardFor(e.taskLimit, "a microtask", e.vm.RunJobs)
		}
	}
	d.Making++
	defer func() { d.Making-- }()
	defer e.react()()
	x := e.createElement(d, dom.NSHTML, "", n.Tag, is, reg)
	x.ForceAsync = n.ForceAsync
	for _, at := range n.Attrs {
		x.SetAttr(at.Name, at.Value)
	}
	for k := n.FirstChild; k != nil; k = n.FirstChild { // (a script's text)
		n.RemoveChild(k)
		x.AppendChild(k)
	}
	return x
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
		mode, focus, manual, ser, clon := "", false, false, false, false
		var ref *string
		reg := e.docOf(n).Reg
		if o := c.Arg(0).Object(); o != nil {
			if r, given := e.registryArg(o, true); given {
				reg = r
			}
			ser, clon = o.Get("serializable").Truthy(), o.Get("clonable").Truthy()
			if m := o.Get("mode"); !m.IsUndefined() {
				mode = m.String()
			}
			if f := o.Get("delegatesFocus"); !f.IsUndefined() {
				focus = f.Truthy()
			}
			if t := o.Get("referenceTarget"); !t.IsUndefined() && !t.IsNull() {
				s := vm.ToString(t)
				ref = &s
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
		e.registryFits(reg, e.docOf(n))
		if def := e.defOf(n); def != nil && def.noShadow {
			panic(e.domErr("NotSupportedError", "attachShadow() is disabled by disabledFeatures static field."))
		}
		if r := n.Shadow(); r != nil {
			// (one from markup is given to the first that asks, emptied)
			if si := r.ShadowInfo(); !si.Declarative || si.Mode != mode {
				panic(e.domErr("NotSupportedError", "Failed to execute 'attachShadow' on 'Element': Shadow root cannot be created on a host which already hosts a shadow tree."))
			}
			r.RemoveChildren()
			r.ShadowInfo().Declarative = false
			return r
		}
		r := n.AttachShadow(mode, focus)
		r.SetRefTarget(ref)
		r.SetRegistry(reg)
		si := r.ShadowInfo()
		si.Manual, si.Serializable, si.Clonable = manual, ser, clon
		si.Internals = n.CEState() == dom.CECustom || n.CEState() == dom.CEPrecustomized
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
			for _, s := range append(dom.Assign(n, ns), n) {
				if r := dom.ShadowRootOf(s); r != nil {
					e.slotWatch(r.Host())
				}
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
		if !n.IsHTMLDoc() {
			return n.SerializeXML(false)
		}
		return n.ShadowHTML(ser, roots)
	}
	e.method(el, "getHTML", getHTML)
	e.method(sr, "getHTML", getHTML)
	e.acc(sr, "referenceTarget", func(n *dom.Node) any {
		if t := n.ShadowInfo().RefTarget; t != nil {
			return *t
		}
		return nil
	}, func(n *dom.Node, v js.Value) {
		defer e.react()()
		if v.IsNull() || v.IsUndefined() {
			n.SetRefTarget(nil)
		} else {
			s := vm.ToString(v)
			n.SetRefTarget(&s)
		}
		if e.faceOn {
			e.faceNudge(nil)
		}
	})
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
	e.acc(sr, "innerHTML", func(n *dom.Node) any { return markupOf(n, false) }, func(n *dom.Node, v js.Value) {
		const what = "set the 'innerHTML' property on 'ShadowRoot'"
		f := e.markup(n, n.Host(), e.trustMarkup(n, orEmpty(v), "ShadowRoot innerHTML", what), what)
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
		n.InsertBefore(f, nil)
		e.runPlaced()
	})
	e.method(sr, "getElementById", func(n *dom.Node, c js.Call) any {
		id := c.Arg(0).String()
		if id == "" {
			return nil
		}
		return n.Find(func(x *dom.Node) bool { return x.ID() == id })
	})
	e.method(sr, "elementFromPoint", func(n *dom.Node, c js.Call) any {
		px, py := e.pointArgs(c, "elementFromPoint", "ShadowRoot")
		z := e.z
		z.scriptLayout()
		if !z.pointSeen(px, py) {
			return nil
		}
		hit, _ := z.hitAt(px, py)
		if x := pointElement(hit); x != nil {
			return retarget(x, n) // (its host, or what's outside, too)
		}
		return nil
	})
	e.method(sr, "elementsFromPoint", func(n *dom.Node, c js.Call) any {
		x, y := e.pointArgs(c, "elementsFromPoint", "ShadowRoot")
		z := e.z
		z.scriptLayout()
		var out []*dom.Node
		if z.pointSeen(x, y) {
			// (those round it too, as Chrome has them)
			out = pointElements(z.hitAllAt(x, y), n)
			if r := n.Doc().DocumentElement(); r != nil && len(out) > 0 && !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
		return e.nodeArray(out)
	})
}

// adopt sets a document's or shadow root's adoptedStyleSheets,
// restyling with them.
func (e *scriptEnv) adopt(owner *dom.Node, sheets []dom.AdoptedSheet) {
	switch {
	case owner == nil:
		return
	case owner.Type == dom.DocumentNode:
		e.d.dom.Adopted = sheets
	case owner.IsShadowRoot():
		owner.ShadowInfo().Adopted = sheets
	default:
		return
	}
	e.d.needs.add(dueSheets | dueTree)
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
	e.d.needs.add(dueSheets | dueTree)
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
	if n != nil && e.d.sheets != nil && !n.HasAttr("disabled") && n.CSSType() {
		href = strings.TrimSpace(n.Attr("href"))
	}
	if href == "" {
		return "", sheetNone
	}
	s, ok := e.d.dom.LinkSheet[n]
	if !ok {
		s = e.resolve(href)
	} else if s == "" {
		return "", sheetNone
	}
	src, ok := e.d.sheets.has(s)
	if !ok {
		return "", sheetNone
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", sheetNone
	}
	if u.Scheme != "data" && u.Scheme != "blob" && !n.HasAttr("crossorigin") && (e.d.url == nil || e.d.sheets.opaque(s)) {
		return "", sheetOpaque
	}
	return src, sheetRead
}

// slotDue is a shadow tree whose slots, or their host's children, changed
// (parent's children did) with nobody listening for slotchange yet.
type slotDue struct{ root, parent *dom.Node }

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
	if root == nil {
		return
	}
	if e.types["slotchange"] > 0 || e.guestsWant("slotchange") {
		e.slotSettle()
		e.slotCheck(root, parent, true)
		return
	}
	// (Scripts often listen just after what changes them: who does is asked
	// when it would be told.)
	if d := (slotDue{root, parent}); !slices.Contains(e.slotsDue, d) {
		e.slotsDue = append(e.slotsDue, d)
		e.queueMutations()
	}
}

// slotSettle looks at what slotWatch put off.
func (e *scriptEnv) slotSettle() {
	due := e.slotsDue
	if len(due) == 0 {
		return
	}
	e.slotsDue = nil
	want := e.wants("slotchange")
	for _, d := range due {
		e.slotCheck(d.root, d.parent, want)
	}
}

// slotCheck finds the slots of root's whose assigned nodes changed, as
// parent's children did, and signals them, if signal.
func (e *scriptEnv) slotCheck(root, parent *dom.Node, signal bool) {
	in := root.ShadowInfo()
	check := func(s *dom.Node) {
		now := dom.Assigned(s)
		if sameNodes(now, in.Seen[s]) {
			return
		}
		if len(now) == 0 {
			delete(in.Seen, s)
		} else {
			if in.Seen == nil {
				in.Seen = map[*dom.Node][]*dom.Node{}
			}
			in.Seen[s] = now
		}
		if signal {
			e.signalSlot(s)
		}
	}
	slots := dom.Slots(root)
	// (one taken out, which lost its nodes, first)
	for s := range in.Seen {
		if !slices.Contains(slots, s) {
			if s.RootOf() == root {
				slots = append(slots, s) // (emptied)
				continue
			}
			check(s)
			delete(in.Seen, s) // (another tree's now)
		}
	}
	if len(slots) > 1 { // (in the tree's order)
		at, i := map[*dom.Node]int{}, 0
		root.Walk(func(n *dom.Node) bool {
			if i++; n.Tag == "slot" {
				at[n] = i
			}
			return true
		})
		slices.SortFunc(slots, func(a, b *dom.Node) int { return at[a] - at[b] })
	}
	for _, s := range slots {
		check(s)
	}
	if signal && dom.IsSlot(parent) && len(dom.Assigned(parent)) == 0 {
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

// slotChanges fires slotchange at the signalled slots ss, in order.
func (e *scriptEnv) slotChanges(ss []*dom.Node) {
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
