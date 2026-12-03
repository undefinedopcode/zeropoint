package web

import (
	"strings"

	"github.com/grafana/sobek"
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
		if len(r.defs) > 0 && e.connected(n) {
			e.connectAll(n)
		}
	}
	d.Removed = func(n, from *dom.Node) {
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
	o.DefineDataPropertySymbol(e.nodeSym, e.vm.ToValue(nodeRef{n}), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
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
	if is != "" {
		n.Attrs = append(n.Attrs, dom.Attr{Name: "is", Value: is})
	}
	return n
}

// connected says whether n is in the document, through shadow roots'
// hosts.
func (e *scriptEnv) connected(n *dom.Node) bool {
	for n != nil {
		if n.Connected() {
			return true
		}
		for n.Parent != nil {
			n = n.Parent
		}
		n = e.hosts[n]
	}
	return false
}

// walkShadow walks n and what's in it, into shadow roots, as f does
// (false: not into x).
func (e *scriptEnv) walkShadow(n *dom.Node, f func(x *dom.Node) bool) {
	n.Walk(func(x *dom.Node) bool {
		if !f(x) {
			return false
		}
		if r := e.shadows[x]; r != nil {
			e.walkShadow(r, f)
		}
		return true
	})
}

func (e *scriptEnv) setupShadow(el *sobek.Object) {
	vm := e.vm
	e.method(el, "attachShadow", func(n *dom.Node, c sobek.FunctionCall) any {
		if e.shadows[n] != nil {
			panic(e.domErr("NotSupportedError", "the element already has a shadow root"))
		}
		mode := "open"
		if o, ok := c.Argument(0).(*sobek.Object); ok {
			if m := o.Get("mode"); m != nil && !sobek.IsUndefined(m) {
				mode = m.String()
			}
		}
		r := e.d.dom.NewFragment()
		e.shadows[n], e.hosts[r], e.shadowOpen[r] = r, n, mode == "open"
		w := e.wrap(r).(*sobek.Object)
		w.Set("mode", mode)
		w.Set("delegatesFocus", false)
		w.Set("adoptedStyleSheets", vm.NewArray())
		return w
	})
	e.acc(el, "shadowRoot", func(n *dom.Node) any {
		if r := e.shadows[n]; r != nil && e.shadowOpen[r] {
			return r
		}
		return nil
	}, nil)
	sr := e.protos["ShadowRoot"]
	e.acc(sr, "host", func(n *dom.Node) any { return e.hosts[n] }, nil)
	e.acc(sr, "activeElement", func(n *dom.Node) any { return nil }, nil)
	e.acc(sr, "innerHTML", func(n *dom.Node) any { return n.HTML(false) }, func(n *dom.Node, v sobek.Value) {
		ctx := e.hosts[n]
		if ctx == nil {
			return
		}
		f := e.d.dom.ParseFragment(ctx, v.String())
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
		n.InsertBefore(f, nil)
	})
	e.method(sr, "getElementById", func(n *dom.Node, c sobek.FunctionCall) any {
		id := c.Argument(0).String()
		var found *dom.Node
		n.Walk(func(x *dom.Node) bool {
			if found == nil && x.Type == dom.ElementNode && x.ID() == id {
				found = x
			}
			return found == nil
		})
		return found
	})
}
