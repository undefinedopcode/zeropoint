package web

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Custom element registries: a window's own (customElements) and those
// scripts make (new CustomElementRegistry), for shadow trees and
// elements that are to have definitions of their own. Which one a node
// has is the DOM's (dom.Node.Registry).

type ceDef struct {
	reg           *ceRegistry
	name, extends string
	ctor          *js.Object
	connected     js.Value
	moved         js.Value
	disconnected  js.Value
	adopted       js.Value
	attrChanged   js.Value
	form          map[string]js.Value // its form callbacks, by name
	formAssoc     bool                // its class's static formAssociated
	noInternals   bool                // disabledFeatures: internals
	noShadow      bool                // and shadow
	observed      map[string]bool
	// building is the elements being upgraded by it, innermost last;
	// super() takes the last one (once).
	building []*ceBuild
}

type ceBuild struct {
	n    *dom.Node
	used bool
}

type ceRegistry struct {
	e       *scriptEnv // the window it was made in
	obj     *js.Object
	dom     *dom.Registry
	defs    map[string]*ceDef
	byCtor  map[*js.Object]*ceDef
	waiting map[string]*ceWait
	// docs are the documents with elements of a scoped one's.
	docs     []*dom.Document
	defining bool // define is reading a class
}

// ceWait is whenDefined's promise for a name.
type ceWait struct {
	p       js.Value
	resolve func(js.Value)
}

// newRegistry makes o a registry of e's.
func (e *scriptEnv) newRegistry(o *js.Object, scoped bool) *ceRegistry {
	r := &ceRegistry{e: e, obj: o, defs: map[string]*ceDef{}, byCtor: map[*js.Object]*ceDef{}, waiting: map[string]*ceWait{}}
	r.dom = &dom.Registry{Scoped: scoped, Host: r}
	o.Embed(r)
	return r
}

// registryOf is the registry reg is, in e's engine (nil: none).
func (e *scriptEnv) registryOf(reg *dom.Registry) *ceRegistry {
	if reg == nil {
		return nil
	}
	if r, ok := reg.Host.(*ceRegistry); ok && r.e.agent == e.agent {
		return r
	}
	return nil
}

// registryValue is reg for scripts: its object, or null.
func (e *scriptEnv) registryValue(reg *dom.Registry) js.Value {
	if r := e.registryOf(reg); r != nil {
		return r.obj.Value()
	}
	return js.Null
}

// registryArg is the member customElementRegistry of the dictionary
// opts, and whether it has one. Null is a registry of nil, if it may be.
func (e *scriptEnv) registryArg(opts *js.Object, null bool) (*dom.Registry, bool) {
	if opts == nil {
		return nil, false
	}
	v := opts.Get("customElementRegistry")
	if v.IsUndefined() {
		return nil, false
	}
	if v.IsNull() && null {
		return nil, true
	}
	if o := v.Object(); o != nil {
		if r, ok := o.Embedded().(*ceRegistry); ok {
			return r.dom, true
		}
	}
	panic(e.vm.TypeError("Failed to read the 'customElementRegistry' property: Failed to convert value to 'CustomElementRegistry'."))
}

// registryFits refuses a window's registry for a document that isn't
// that window's.
func (e *scriptEnv) registryFits(reg *dom.Registry, d *dom.Document) {
	if reg != nil && !reg.Scoped && reg != d.Reg {
		panic(e.domErr("NotSupportedError", "The registry is another document's global one."))
	}
}

// find is the definition for an element of that name (and is value).
func (r *ceRegistry) find(tag, is string) *ceDef {
	if len(r.defs) == 0 {
		return nil
	}
	if d := r.defs[tag]; d != nil && d.extends == "" {
		return d
	}
	if is != "" {
		if d := r.defs[is]; d != nil && d.extends == tag {
			return d
		}
	}
	return nil
}

// defOf is the definition an element is to be upgraded by, if any.
func (e *scriptEnv) defOf(n *dom.Node) *ceDef {
	if n.Type != dom.ElementNode || n.Namespace != "" {
		return nil
	}
	r := e.registryOf(n.Registry())
	if r == nil {
		return nil
	}
	is, _ := n.IsValue()
	return r.find(n.Tag, is)
}

// ceOf is the definition n was upgraded by, if it was.
func ceOf(n *dom.Node) *ceDef {
	if n.State&dom.Custom == 0 {
		return nil
	}
	d, _ := n.Definition().(*ceDef)
	return d
}

// homeOf is the window of the realm function f was made in: where what
// it throws is reported.
func (e *scriptEnv) homeOf(f *js.Object) *scriptEnv {
	if r, ok := e.vm.RealmOf(f); ok {
		if x := e.agent.envs[r.Realm()]; x != nil && !x.closed {
			return x
		}
	}
	return e
}

// reactions is the elements a DOM operation has reactions of to run, in
// order ([CEReactions]).
type reactions struct{ els []*dom.Node }

// react begins a DOM operation: what it does to custom elements is told
// them when it ends, by the func returned.
func (e *scriptEnv) react() func() {
	a := e.agent
	was, now := a.reacting, &reactions{}
	a.reacting = now
	return func() {
		a.reacting = was
		for i := 0; i < len(now.els); i++ {
			runReactions(now.els[i])
		}
	}
}

func runReactions(n *dom.Node) {
	for f := n.NextReaction(); f != nil; f = n.NextReaction() {
		f()
	}
}

// reaction has f run for n: when the DOM operation running ends, or now
// if none is.
func (a *agent) reaction(n *dom.Node, f func()) {
	n.React(f)
	if r := a.reacting; r != nil {
		r.els = append(r.els, n)
	} else {
		runReactions(n)
	}
}

// call has one of d's callbacks run for n, if it has it.
func (d *ceDef) call(fn js.Value, n *dom.Node, args ...js.Value) {
	if !fn.IsUndefined() {
		e := d.reg.e
		e.agent.reaction(n, func() { e.homeOf(fn.Object()).call(fn, e.wrap(n), args...) })
	}
}

// internalsRefused is why n can't have ElementInternals ("": it can).
func (e *scriptEnv) internalsRefused(n *dom.Node) string {
	if n == nil {
		return "Unable to attach ElementInternals to non-custom elements."
	}
	if _, is := n.IsValue(); is {
		return "Unable to attach ElementInternals to a customized built-in element."
	}
	def, _ := n.Definition().(*ceDef)
	if def == nil {
		def = e.defOf(n)
	}
	switch {
	case def == nil:
		return "Unable to attach ElementInternals to non-custom elements."
	case def.noInternals:
		return "ElementInternals is disabled by disabledFeatures static field."
	case n.CEState() != dom.CECustom && n.CEState() != dom.CEPrecustomized:
		return "The attachInternals() function cannot be called prior to the execution of the custom element constructor."
	}
	return ""
}

func (e *scriptEnv) setupCustomElements() {
	vm := e.vm
	reg := e.ctor("CustomElementRegistry", nil)
	this := func(c js.Call) *ceRegistry {
		if o := c.This.Object(); o != nil {
			if r, ok := o.Embedded().(*ceRegistry); ok {
				return r
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	reg.SetOperation("define", 0, func(c js.Call) js.Value {
		this(c).define(e, c.Arg(0).String(), c.Arg(1), c.Arg(2))
		return js.Undefined
	})
	reg.SetOperation("get", 0, func(c js.Call) js.Value {
		if d := this(c).defs[c.Arg(0).String()]; d != nil {
			return d.ctor.Value()
		}
		return js.Undefined
	})
	reg.SetOperation("getName", 0, func(c js.Call) js.Value {
		r := this(c)
		if o := c.Arg(0).Object(); o != nil {
			if d := r.byCtor[o]; d != nil {
				return vm.ToValue(d.name)
			}
		}
		if o := c.Arg(0).Object(); o == nil || !o.IsFunction() {
			panic(vm.TypeError("parameter 1 is not of type 'Function'."))
		}
		return js.Null
	})
	reg.SetOperation("whenDefined", 0, func(c js.Call) js.Value {
		r, name := this(c), c.Arg(0).String()
		if w := r.waiting[name]; w != nil {
			return w.p
		}
		p, resolve, reject := vm.NewPromise()
		switch {
		case !dom.CustomName(name):
			reject(e.domErr("SyntaxError", "'"+name+"' is not a valid custom element name").Value())
		case r.defs[name] != nil:
			resolve(r.defs[name].ctor.Value())
		default:
			r.waiting[name] = &ceWait{vm.ToValue(p), resolve}
		}
		return vm.ToValue(p)
	})
	reg.SetOperation("upgrade", 0, func(c js.Call) js.Value {
		r := this(c)
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			panic(vm.TypeError("parameter 1 is not of type 'Node'."))
		}
		e.upgradeIn(n, r.dom)
		return js.Undefined
	})
	reg.SetOperation("initialize", 0, func(c js.Call) js.Value {
		r := this(c)
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			panic(vm.TypeError("parameter 1 is not of type 'Node'."))
		}
		r.initialize(e, n)
		return js.Undefined
	})
	r := e.newRegistry(vm.NewObjectWithProto(reg), false)
	e.window.Set("customElements", r.obj.Value())
	vm.Global().Set("customElements", r.obj.Value())
	e.d.dom.Reg = r.dom
	for _, p := range []string{"Element", "Document", "ShadowRoot"} {
		e.acc(e.protos[p], "customElementRegistry", func(n *dom.Node) any { return e.registryValue(n.Registry()) }, nil)
	}
	e.watchElements(e.d.dom)
}

// initialize is CustomElementRegistry.initialize: what in root has no
// registry gets r.
func (r *ceRegistry) initialize(e *scriptEnv, root *dom.Node) {
	d := e.docOf(root)
	if !r.dom.Scoped && (root.Type == dom.DocumentNode || d.Reg != r.dom) {
		panic(e.domErr("NotSupportedError", "The registry is a window's, and the node isn't one of its document's."))
	}
	if (root.Type == dom.DocumentNode || root.IsShadowRoot()) && root.Registry() == nil {
		root.SetKeepsNull(false)
		root.SetRegistry(r.dom)
	}
	var todo []*dom.Node
	root.Walk(func(x *dom.Node) bool {
		if x.Type == dom.ElementNode {
			if x.Registry() == nil {
				x.SetKeepsNull(false)
				x.SetRegistry(r.dom)
				r.in(e, d)
			}
			if x.Registry() == r.dom && x.CEState() == dom.CEUndefined && e.defOf(x) != nil {
				todo = append(todo, x)
			}
		}
		return true
	})
	defer e.react()()
	for _, x := range todo {
		e.toUpgrade(x)
	}
}

// in notes that d has elements of r's.
func (r *ceRegistry) in(e *scriptEnv, d *dom.Document) {
	if !r.dom.Scoped || slices.Contains(r.docs, d) {
		return
	}
	r.docs = append(r.docs, d)
	e.watchElements(d)
}
