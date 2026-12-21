//go:build sobek

package web

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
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
	ctor, proto   *sobek.Object
	connected     sobek.Value
	disconnected  sobek.Value
	adopted       sobek.Value
	attrChanged   sobek.Value
	formAssoc     bool
	observed      map[string]bool
}

type ceRegistry struct {
	defs    map[string]*ceDef
	byCtor  map[*sobek.Object]*ceDef
	waiting map[string][]func(any) error // whenDefined's resolvers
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
	r := &ceRegistry{defs: map[string]*ceDef{}, byCtor: map[*sobek.Object]*ceDef{}, waiting: map[string][]func(any) error{}}
	e.ce = r
	reg := e.ctor("CustomElementRegistry", nil)
	reg.Set("define", func(c sobek.FunctionCall) sobek.Value {
		e.define(c.Argument(0).String(), c.Argument(1), c.Argument(2))
		return sobek.Undefined()
	})
	reg.Set("get", func(c sobek.FunctionCall) sobek.Value {
		if d := r.defs[c.Argument(0).String()]; d != nil {
			return d.ctor
		}
		return sobek.Undefined()
	})
	reg.Set("getName", func(c sobek.FunctionCall) sobek.Value {
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			if d := r.byCtor[o]; d != nil {
				return vm.ToValue(d.name)
			}
		}
		return sobek.Null()
	})
	reg.Set("whenDefined", func(c sobek.FunctionCall) sobek.Value {
		name := c.Argument(0).String()
		p, resolve, reject := vm.NewPromise()
		switch {
		case !dom.CustomName(name):
			reject(e.domErr("SyntaxError", "'"+name+"' is not a valid custom element name"))
		case r.defs[name] != nil:
			resolve(r.defs[name].ctor)
		default:
			r.waiting[name] = append(r.waiting[name], resolve)
		}
		return vm.ToValue(p)
	})
	reg.Set("upgrade", func(c sobek.FunctionCall) sobek.Value {
		if n := e.nodeOf(c.Argument(0)); n != nil {
			e.upgradeAll(n, false)
		}
		return sobek.Undefined()
	})
	ce := vm.CreateObject(reg)
	e.window.Set("customElements", ce)
	vm.GlobalObject().Set("customElements", ce)

	d := e.d.dom
	d.Inserted = func(n *dom.Node) {
		e.sheetsMoved(n)
		if n.Is(atom.Link) {
			e.z.iconLinksChanged(e.d)
		}
		e.flowNote(n.Parent, n)
		e.slotWatch(n.Parent)
		if len(r.defs) > 0 && e.connected(n) {
			e.connectAll(n)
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
		for _, m := range mediaIn(n) {
			e.mediaNudge(m, "remove")
		}
		e.trackMoved(n, from)
		e.flowNote(from, n)
		e.slotWatch(from)
		if len(r.defs) > 0 && e.connected(from) {
			e.walkShadow(n, func(x *dom.Node) bool {
				if x.State&dom.Custom != 0 {
					if def := e.defOf(x); def != nil && def.disconnected != nil {
						e.call(def.disconnected, e.wrap(x))
					}
				}
				return !x.Is(atom.Template)
			})
		}
	}
	d.AttrChanged = func(n *dom.Node, name, old string, had bool) {
		if name == "popover" {
			e.popoverAttrChanged(n, old, had)
		}
		if name == "type" && n.Is(atom.Input) {
			e.inputTypeChanged(n, old, had)
		}
		if n.Is(atom.Link) && (name == "href" || name == "rel" || name == "sizes" || name == "type") {
			e.z.iconLinksChanged(e.d)
		}
		if dom.Shapes(name) {
			e.flowNote(n, nil)
		}
		if (name == "src" || name == "srcset" || name == "sizes") && n.Is(atom.Img) {
			e.imgLoad(n)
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
		if def == nil || def.attrChanged == nil || !def.observed[name] {
			return
		}
		oldV, newV := sobek.Null(), sobek.Null()
		if had {
			oldV = vm.ToValue(old)
		}
		if n.HasAttr(name) {
			newV = vm.ToValue(n.Attr(name))
		}
		e.call(def.attrChanged, e.wrap(n), vm.ToValue(name), oldV, newV, sobek.Null())
	}
}

// domErr is a DOMException-like error to throw or reject with.
func (e *scriptEnv) domErr(name, msg string) *sobek.Object {
	if c, ok := e.vm.Get("DOMException").(*sobek.Object); ok {
		if o, err := e.vm.New(c, e.vm.ToValue(msg), e.vm.ToValue(name)); err == nil {
			return o
		}
	}
	return e.vm.NewGoError(&domError{name, msg})
}

// define is customElements.define.
func (e *scriptEnv) define(name string, ctorV, opts sobek.Value) {
	vm, r := e.vm, e.ce
	ctor, ok := ctorV.(*sobek.Object)
	if _, isFn := sobek.AssertConstructor(ctorV); !ok || !isFn {
		panic(vm.NewTypeError("customElements.define: the constructor isn't a constructor"))
	}
	if !dom.CustomName(name) {
		panic(e.domErr("SyntaxError", "'"+name+"' is not a valid custom element name"))
	}
	if r.defs[name] != nil {
		panic(e.domErr("NotSupportedError", "'"+name+"' has already been defined"))
	}
	if r.byCtor[ctor] != nil {
		panic(e.domErr("NotSupportedError", "this constructor has already been used with this registry"))
	}
	def := &ceDef{name: name, ctor: ctor, observed: map[string]bool{}}
	if o, ok := opts.(*sobek.Object); ok {
		if x := o.Get("extends"); x != nil && !sobek.IsUndefined(x) {
			def.extends = strings.ToLower(x.String())
			if dom.CustomName(def.extends) {
				panic(e.domErr("NotSupportedError", "a custom element can't extend another"))
			}
		}
	}
	proto, ok := ctor.Get("prototype").(*sobek.Object)
	if !ok {
		panic(vm.NewTypeError("customElements.define: the prototype isn't an object"))
	}
	def.proto = proto
	cb := func(k string) sobek.Value {
		v := proto.Get(k)
		if v == nil || sobek.IsUndefined(v) {
			return nil
		}
		if _, ok := sobek.AssertFunction(v); !ok {
			panic(vm.NewTypeError("customElements.define: " + k + " isn't a function"))
		}
		return v
	}
	def.connected = cb("connectedCallback")
	def.disconnected = cb("disconnectedCallback")
	def.adopted = cb("adoptedCallback")
	def.attrChanged = cb("attributeChangedCallback")
	if def.attrChanged != nil {
		if oa := ctor.Get("observedAttributes"); oa != nil && !sobek.IsUndefined(oa) {
			from, _ := sobek.AssertFunction(vm.Get("Array").(*sobek.Object).Get("from"))
			arr, err := from(sobek.Undefined(), oa)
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
		res(ctor)
	}
	delete(r.waiting, name)
}

// upgrade runs def's constructor for n, then its callbacks for the
// attributes it has and being in the document.
func (e *scriptEnv) upgrade(n *dom.Node, def *ceDef) {
	if n.State&dom.Custom != 0 {
		return
	}
	o := e.wrap(n).(*sobek.Object)
	o.SetPrototype(def.proto)
	r := e.ce
	r.building = append(r.building, &ceBuild{n: n, def: def})
	ok := true
	e.guard("<"+def.name+">'s constructor", func() error {
		_, err := e.vm.New(def.ctor)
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
	if def.attrChanged != nil {
		for _, a := range append([]dom.Attr(nil), n.Attrs...) {
			if def.observed[a.Name] {
				e.call(def.attrChanged, o, e.vm.ToValue(a.Name), sobek.Null(), e.vm.ToValue(a.Value), sobek.Null())
			}
		}
	}
	if def.connected != nil && e.connected(n) {
		e.call(def.connected, o)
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
		} else if def.connected != nil && e.connected(x) {
			e.call(def.connected, e.wrap(x))
		}
	}
}

// upgradeCloned upgrades the custom elements in x, just cloned, if it's
// in the page's document (as zscriptce.go's).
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
func (e *scriptEnv) construct(c sobek.ConstructorCall) *sobek.Object {
	r := e.ce
	var def *ceDef
	if r != nil && c.NewTarget != nil {
		def = r.byCtor[c.NewTarget]
	}
	if def == nil {
		panic(e.vm.NewTypeError("Illegal constructor"))
	}
	if k := len(r.building); k > 0 && r.building[k-1].def == def && !r.building[k-1].used {
		b := r.building[k-1]
		b.used = true
		o := e.wrap(b.n).(*sobek.Object)
		if p, ok := c.NewTarget.Get("prototype").(*sobek.Object); ok {
			o.SetPrototype(p)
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
	o := c.This
	e.bindNode(o, n)
	e.wrappers[n] = o
	n.SetState(dom.Custom, true)
	return o
}

// createElement makes an element as document.createElement does: a
// defined custom one constructed.
func (e *scriptEnv) createElement(tag string, is string) *dom.Node {
	tag = strings.ToLower(tag)
	if e.ce != nil {
		name := tag
		if is != "" {
			name = is
		}
		if def := e.ce.defs[name]; def != nil && (def.extends == "" && name == tag || def.extends == tag) {
			var made *dom.Node
			e.guard("<"+def.name+">'s constructor", func() error {
				o, err := e.vm.New(def.ctor)
				if err == nil {
					made = e.nodeOf(o)
				}
				return err
			})
			if made != nil {
				return made
			}
		}
	}
	n := e.d.dom.NewElement(tag)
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
func (e *scriptEnv) setupShadow(el *sobek.Object) {
	vm := e.vm
	e.method(el, "attachShadow", func(n *dom.Node, c sobek.FunctionCall) any {
		if !dom.ShadowHostOK(n) {
			panic(e.domErr("NotSupportedError", "this element doesn't support attachShadow"))
		}
		if n.Shadow() != nil {
			panic(e.domErr("NotSupportedError", "the element already has a shadow root"))
		}
		mode, focus := "", false
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			if m := o.Get("mode"); m != nil && !sobek.IsUndefined(m) {
				mode = m.String()
			}
			if f := o.Get("delegatesFocus"); f != nil {
				focus = f.ToBoolean()
			}
		}
		if mode != "open" && mode != "closed" {
			panic(vm.NewTypeError("attachShadow: mode must be \"open\" or \"closed\""))
		}
		r := n.AttachShadow(mode, focus)
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			si := r.ShadowInfo()
			if v := o.Get("serializable"); v != nil {
				si.Serializable = v.ToBoolean()
			}
			if v := o.Get("clonable"); v != nil {
				si.Clonable = v.ToBoolean()
			}
		}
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
	e.acc(el, "slot", func(n *dom.Node) any { return n.Attr("slot") }, func(n *dom.Node, v sobek.Value) {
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
	flatten := func(c sobek.FunctionCall) bool {
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			if f := o.Get("flatten"); f != nil {
				return f.ToBoolean()
			}
		}
		return false
	}
	assigned := func(n *dom.Node, c sobek.FunctionCall) []*dom.Node {
		if !dom.IsSlot(n) {
			return nil
		}
		if flatten(c) {
			return dom.AssignedFlat(n)
		}
		return dom.Assigned(n)
	}
	e.method(el, "assignedNodes", func(n *dom.Node, c sobek.FunctionCall) any {
		var out []any
		for _, x := range assigned(n, c) {
			out = append(out, e.wrap(x))
		}
		return vm.NewArray(out...)
	})
	e.method(el, "assignedElements", func(n *dom.Node, c sobek.FunctionCall) any {
		var out []any
		for _, x := range assigned(n, c) {
			if x.Type == dom.ElementNode {
				out = append(out, e.wrap(x))
			}
		}
		return vm.NewArray(out...)
	})
	sr := e.protos["ShadowRoot"]
	e.acc(sr, "host", func(n *dom.Node) any { return n.Host() }, nil)
	e.acc(sr, "mode", func(n *dom.Node) any { return n.ShadowInfo().Mode }, nil)
	e.acc(sr, "delegatesFocus", func(n *dom.Node) any { return n.ShadowInfo().DelegatesFocus }, nil)
	e.acc(sr, "serializable", func(n *dom.Node) any { return n.ShadowInfo().Serializable }, nil)
	e.acc(sr, "clonable", func(n *dom.Node) any { return n.ShadowInfo().Clonable }, nil)
	getHTML := func(n *dom.Node, c sobek.FunctionCall) any {
		ser, roots := false, []*dom.Node(nil)
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			if v := o.Get("serializableShadowRoots"); v != nil {
				ser = v.ToBoolean()
			}
			if l, ok := o.Get("shadowRoots").(*sobek.Object); ok {
				for i, k := 0, int(l.Get("length").ToInteger()); i < k; i++ {
					if x := e.nodeOf(l.Get(strconv.Itoa(i))); x != nil && x.IsShadowRoot() {
						roots = append(roots, x)
					}
				}
			}
		}
		return n.ShadowHTML(ser, roots)
	}
	e.method(el, "getHTML", getHTML)
	e.method(sr, "getHTML", getHTML)
	e.acc(sr, "slotAssignment", func(n *dom.Node) any { return "named" }, nil)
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
	e.acc(sr, "innerHTML", func(n *dom.Node) any { return n.HTML(false) }, func(n *dom.Node, v sobek.Value) {
		f := e.d.dom.ParseFragment(n.Host(), v.String())
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
		n.InsertBefore(f, nil)
	})
	e.method(sr, "getElementById", func(n *dom.Node, c sobek.FunctionCall) any {
		id := c.Argument(0).String()
		return n.Find(func(x *dom.Node) bool { return x.ID() == id })
	})
	e.method(sr, "elementFromPoint", func(n *dom.Node, c sobek.FunctionCall) any {
		z := e.z
		z.scriptLayout()
		if z.page == nil {
			return nil
		}
		hit, _ := z.page.Hit(float32(c.Argument(0).ToFloat()), float32(c.Argument(1).ToFloat()), z.scrollY)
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

// slotWatch notes the slots whose assigned nodes may have changed (a
// host's child came or went, or its slot attribute or a slot's name
// changed, or slots came or went); slotchange is fired for those that
// did, after the task.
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
	if e.slotRoots == nil {
		e.slotRoots = map[*dom.Node]bool{}
		e.post(e.slotChanges) // once this task's done
	}
	e.slotRoots[root] = true
}

// slotChanges fires slotchange at the slots whose assignees changed since
// last time.
func (e *scriptEnv) slotChanges() {
	if len(e.slotRoots) == 0 {
		return
	}
	roots := e.slotRoots
	e.slotRoots = nil
	if e.slotSeen == nil {
		e.slotSeen = map[*dom.Node][]*dom.Node{}
	}
	var fire []*dom.Node
	for r := range roots {
		r.Walk(func(x *dom.Node) bool {
			if dom.IsSlot(x) {
				now := dom.Assigned(x)
				if !sameNodes(now, e.slotSeen[x]) {
					e.slotSeen[x] = now
					fire = append(fire, x)
				}
			}
			return true
		})
	}
	for _, s := range fire {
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
