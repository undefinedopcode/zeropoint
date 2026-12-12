//go:build !jsnew

package web

// MutationObserver, as the DOM spec has it: registrations on nodes (kept
// on the node, so they go when it does), records queued as the tree
// changes (dom.Document.Observe), delivered at a microtask, observers in
// the order they were made.

import (
	"slices"
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

var (
	mobsSym = sobek.NewPrivateSymbol("mutationobserver")
	mrecSym = sobek.NewPrivateSymbol("mutationrecord")
)

// mutObs is a MutationObserver.
type mutObs struct {
	id      int
	obj     *sobek.Object
	cb      sobek.Value
	records []*mutRec
	nodes   []*dom.Node // where it's registered (disconnect)
	// transient are the nodes given registrations of it when taken out
	// of a subtree it watched; they go at the next delivery.
	transient []*dom.Node
	pending   bool // in e.mutPending
}

// mutOpts are a registration's options.
type mutOpts struct {
	childList, attributes, characterData, subtree bool
	attrOld, dataOld                              bool
	filter                                        []string // nil: every attribute
}

// mutReg is a registration of an observer on a node; source is set on a
// transient one (the registration it came from).
type mutReg struct {
	o      *mutObs
	opts   mutOpts
	source *mutReg
}

// mutRec is a MutationRecord: Go's while queued, JS's once handed over.
type mutRec struct {
	kind           dom.MutKind
	target         *dom.Node
	added, removed []*dom.Node
	prev, next     *dom.Node
	name           string
	old            string
	hasOld         bool
	op             int // the script call that made it (merging)
	js             *sobek.Object
}

func regsOf(n *dom.Node) []*mutReg {
	r, _ := n.Observers.([]*mutReg)
	return r
}

// setupMutations makes MutationObserver and MutationRecord.
func (e *scriptEnv) setupMutations() {
	vm := e.vm
	// A microtask, by the Promise machinery as it is now (pages replace
	// Promise.prototype.then: zone.js).
	if f, err := vm.RunString(`(function (then, p) { return function (f) { then.call(p.resolve(), f); }; })(Promise.prototype.then, Promise)`); err == nil {
		e.microtask, _ = sobek.AssertFunction(f)
	}
	e.d.dom.Observe = e.mutation

	p := vm.NewObject()
	f := vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object {
		cb := c.Argument(0)
		if _, ok := sobek.AssertFunction(cb); !ok {
			panic(vm.NewTypeError("Failed to construct 'MutationObserver': parameter 1 is not of type 'MutationCallback'."))
		}
		e.mutIDs++
		o := &mutObs{id: e.mutIDs, obj: c.This, cb: cb}
		c.This.DefineDataPropertySymbol(mobsSym, vm.ToValue(o), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		return nil
	}).(*sobek.Object)
	e.ifaceObject("MutationObserver", f, p)
	vm.GlobalObject().DefineDataProperty("WebKitMutationObserver", f, sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_FALSE) // the legacy alias
	self := func(c sobek.FunctionCall) *mutObs {
		if t, ok := c.This.(*sobek.Object); ok {
			if v := t.GetSymbol(mobsSym); v != nil {
				if o, ok := v.Export().(*mutObs); ok {
					return o
				}
			}
		}
		panic(vm.NewTypeError("Illegal invocation"))
	}
	def := func(name string, fn func(c sobek.FunctionCall) sobek.Value) {
		v := vm.ToValue(fn).(*sobek.Object)
		v.DefineDataProperty("name", vm.ToValue(name), sobek.FLAG_FALSE, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
		p.DefineDataProperty(name, v, sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	def("observe", func(c sobek.FunctionCall) sobek.Value {
		o := self(c)
		n := e.nodeOf(c.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("Failed to execute 'observe' on 'MutationObserver': parameter 1 is not of type 'Node'."))
		}
		opts := e.mutOptions(c.Argument(1))
		e.observe(o, n, opts)
		return sobek.Undefined()
	})
	def("disconnect", func(c sobek.FunctionCall) sobek.Value {
		o := self(c)
		for _, n := range o.nodes {
			e.unregister(n, o)
		}
		for _, n := range o.transient {
			e.unregister(n, o)
		}
		o.nodes, o.transient, o.records = nil, nil, nil
		return sobek.Undefined()
	})
	def("takeRecords", func(c sobek.FunctionCall) sobek.Value {
		o := self(c)
		rs := o.records
		o.records = nil
		return e.recordList(rs)
	})

	rp := e.ctor("MutationRecord", nil)
	field := func(name string, get func(r *mutRec) sobek.Value) {
		g := vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			if t, ok := c.This.(*sobek.Object); ok {
				if v := t.GetSymbol(mrecSym); v != nil {
					if r, ok := v.Export().(*mutRec); ok {
						return get(r)
					}
				}
			}
			panic(vm.NewTypeError("Illegal invocation"))
		}).(*sobek.Object)
		g.DefineDataProperty("name", vm.ToValue("get "+name), sobek.FLAG_FALSE, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
		rp.DefineAccessorProperty(name, g, nil, sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	}
	node := func(n *dom.Node) sobek.Value {
		if n == nil {
			return sobek.Null()
		}
		return e.wrap(n)
	}
	field("type", func(r *mutRec) sobek.Value {
		return vm.ToValue([...]string{dom.MutChildren: "childList", dom.MutAttr: "attributes", dom.MutData: "characterData"}[r.kind])
	})
	field("target", func(r *mutRec) sobek.Value { return node(r.target) })
	field("addedNodes", func(r *mutRec) sobek.Value { return e.recList(r, 0) })
	field("removedNodes", func(r *mutRec) sobek.Value { return e.recList(r, 1) })
	field("previousSibling", func(r *mutRec) sobek.Value { return node(r.prev) })
	field("nextSibling", func(r *mutRec) sobek.Value { return node(r.next) })
	field("attributeName", func(r *mutRec) sobek.Value {
		if r.kind != dom.MutAttr {
			return sobek.Null()
		}
		return vm.ToValue(r.name)
	})
	field("attributeNamespace", func(r *mutRec) sobek.Value { return sobek.Null() })
	field("oldValue", func(r *mutRec) sobek.Value {
		if !r.hasOld {
			return sobek.Null()
		}
		return vm.ToValue(r.old)
	})
}

// recList is a record's addedNodes (0) or removedNodes (1): the same
// NodeList each time it's read.
func (e *scriptEnv) recList(r *mutRec, i int) sobek.Value {
	if v := r.js.GetSymbol(recListSym[i]); v != nil {
		return v
	}
	ns := r.added
	if i == 1 {
		ns = r.removed
	}
	l := e.list(ns)
	r.js.DefineDataPropertySymbol(recListSym[i], l, sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	return l
}

var recListSym = [2]*sobek.Symbol{sobek.NewPrivateSymbol("addedNodes"), sobek.NewPrivateSymbol("removedNodes")}

// recordList is records as a JS array of MutationRecords.
func (e *scriptEnv) recordList(rs []*mutRec) *sobek.Object {
	out := make([]any, len(rs))
	for i, r := range rs {
		if r.js == nil {
			r.js = e.vm.CreateObject(e.protos["MutationRecord"])
			r.js.DefineDataPropertySymbol(mrecSym, e.vm.ToValue(r), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
		}
		out[i] = r.js
	}
	return e.vm.NewArray(out...)
}

// mutOptions are observe's options, checked as the spec does.
func (e *scriptEnv) mutOptions(v sobek.Value) mutOpts {
	vm := e.vm
	var o mutOpts
	fail := func(msg string) {
		panic(vm.NewTypeError("Failed to execute 'observe' on 'MutationObserver': " + msg))
	}
	obj, _ := v.(*sobek.Object)
	get := func(k string) (bool, bool) { // value, present
		if obj == nil {
			return false, false
		}
		x := obj.Get(k)
		if x == nil || sobek.IsUndefined(x) {
			return false, false
		}
		return x.ToBoolean(), true
	}
	var hasAttrs, hasData bool
	o.childList, _ = get("childList")
	o.attributes, hasAttrs = get("attributes")
	o.characterData, hasData = get("characterData")
	o.subtree, _ = get("subtree")
	var hasAttrOld, hasDataOld bool
	o.attrOld, hasAttrOld = get("attributeOldValue")
	o.dataOld, hasDataOld = get("characterDataOldValue")
	hasFilter := false
	if obj != nil {
		if x := obj.Get("attributeFilter"); x != nil && !sobek.IsUndefined(x) {
			hasFilter = true
			xo, ok := x.(*sobek.Object)
			if !ok {
				fail("The provided value cannot be converted to a sequence.")
			}
			o.filter = []string{}
			n := int(xo.Get("length").ToInteger())
			for i := range n {
				o.filter = append(o.filter, xo.Get(strconv.Itoa(i)).String())
			}
		}
	}
	if (hasAttrOld || hasFilter) && !hasAttrs {
		o.attributes = true
	}
	if hasDataOld && !hasData {
		o.characterData = true
	}
	if !o.childList && !o.attributes && !o.characterData {
		fail("The options object must set at least one of 'attributes', 'characterData', or 'childList' to true.")
	}
	if o.attrOld && !o.attributes {
		fail("The options object may only set 'attributeOldValue' to true when 'attributes' is true or not present.")
	}
	if hasFilter && !o.attributes {
		fail("The options object may only set 'attributeFilter' when 'attributes' is true or not present.")
	}
	if o.dataOld && !o.characterData {
		fail("The options object may only set 'characterDataOldValue' to true when 'characterData' is true or not present.")
	}
	return o
}

// observe registers o on n (again: new options, and the transient
// registrations its old one made go).
func (e *scriptEnv) observe(o *mutObs, n *dom.Node, opts mutOpts) {
	regs := regsOf(n)
	for _, r := range regs {
		if r.o == o && r.source == nil {
			for _, t := range o.transient {
				t.Observers = slices.DeleteFunc(regsOf(t), func(x *mutReg) bool { return x.source == r })
			}
			r.opts = opts
			return
		}
	}
	n.Observers = append(regs, &mutReg{o: o, opts: opts})
	o.nodes = append(o.nodes, n)
	e.mutRegs++
}

// unregister takes o's registrations off n.
func (e *scriptEnv) unregister(n *dom.Node, o *mutObs) {
	regs := regsOf(n)
	k := len(regs)
	regs = slices.DeleteFunc(regs, func(r *mutReg) bool { return r.o == o })
	e.mutRegs -= k - len(regs)
	if len(regs) == 0 {
		n.Observers = nil
	} else {
		n.Observers = regs
	}
}

// mutation queues m's records for the observers interested in it.
func (e *scriptEnv) mutation(m dom.Mutation) {
	if e.mutRegs == 0 {
		return
	}
	// Who's interested, and whether each wants the old value.
	type want struct {
		o   *mutObs
		old bool
	}
	var ws []want
	for x := m.Target; x != nil; x = x.Parent {
		for _, r := range regsOf(x) {
			op := r.opts
			if x != m.Target && !op.subtree {
				continue
			}
			wantsOld := false
			switch m.Kind {
			case dom.MutAttr:
				if !op.attributes || op.filter != nil && !slices.Contains(op.filter, m.Name) {
					continue
				}
				wantsOld = op.attrOld
			case dom.MutData:
				if !op.characterData {
					continue
				}
				wantsOld = op.dataOld
			case dom.MutChildren:
				if !op.childList {
					continue
				}
			}
			i := slices.IndexFunc(ws, func(w want) bool { return w.o == r.o })
			if i < 0 {
				ws = append(ws, want{r.o, wantsOld})
			} else if wantsOld {
				ws[i].old = true
			}
		}
	}
	// A node taken out of a watched subtree stays watched until the
	// records are delivered (the spec's transient registrations).
	if m.Kind == dom.MutChildren && !m.Added {
		for x := m.Target; x != nil; x = x.Parent {
			for _, r := range regsOf(x) {
				if r.opts.subtree {
					m.Node.Observers = append(regsOf(m.Node), &mutReg{o: r.o, opts: r.opts, source: r})
					r.o.transient = append(r.o.transient, m.Node)
					e.mutRegs++
					e.pend(r.o)
				}
			}
		}
	}
	for _, w := range ws {
		e.record(w.o, m, w.old)
	}
}

// record adds m to o's records: to the last one, if it's the same call's
// change to the same children next to it (innerHTML, replaceChildren,
// a fragment: one record each, as browsers make).
func (e *scriptEnv) record(o *mutObs, m dom.Mutation, old bool) {
	if m.Kind == dom.MutChildren && len(o.records) > 0 {
		r := o.records[len(o.records)-1]
		if r.kind == dom.MutChildren && r.target == m.Target && r.op == e.mutOp && r.js == nil {
			switch {
			case m.Added && len(r.added) > 0 && m.Prev == r.added[len(r.added)-1],
				m.Added && len(r.added) == 0 && m.Prev == r.prev:
				r.added = append(r.added, m.Node)
				r.next = m.Next
				return
			case !m.Added && len(r.added) == 0 && m.Prev == r.prev:
				r.removed = append(r.removed, m.Node)
				r.next = m.Next
				return
			}
		}
	}
	r := &mutRec{kind: m.Kind, target: m.Target, op: e.mutOp}
	switch m.Kind {
	case dom.MutChildren:
		r.prev, r.next = m.Prev, m.Next
		if m.Added {
			r.added = []*dom.Node{m.Node}
		} else {
			r.removed = []*dom.Node{m.Node}
		}
	case dom.MutAttr:
		r.name = m.Name
		r.old, r.hasOld = m.Old, old && m.Had
	case dom.MutData:
		r.old, r.hasOld = m.Old, old
	}
	o.records = append(o.records, r)
	e.pend(o)
}

// pend puts o among the observers to notify, and asks for a delivery:
// a microtask (a task too, when no script's running: a change from the
// engine's side would wait for the next script otherwise).
func (e *scriptEnv) pend(o *mutObs) {
	if !o.pending {
		o.pending = true
		e.mutPending = append(e.mutPending, o)
	}
	if e.mutQueued {
		return
	}
	e.mutQueued = true
	deliver := e.vm.ToValue(func(sobek.FunctionCall) sobek.Value { e.notifyMutations(); return sobek.Undefined() })
	if e.microtask != nil {
		e.microtask(sobek.Undefined(), deliver)
	}
	if e.depth == 0 {
		e.post(e.notifyMutations)
	}
}

// notifyMutations delivers the records: each observer's, in the order
// the observers were made.
func (e *scriptEnv) notifyMutations() {
	if !e.mutQueued {
		return
	}
	e.mutQueued = false
	os := e.mutPending
	e.mutPending = nil
	slices.SortFunc(os, func(a, b *mutObs) int { return a.id - b.id })
	for _, o := range os {
		o.pending = false
		rs := o.records
		o.records = nil
		for _, n := range o.transient {
			k := len(regsOf(n))
			n.Observers = slices.DeleteFunc(regsOf(n), func(r *mutReg) bool { return r.o == o && r.source != nil })
			e.mutRegs -= k - len(regsOf(n))
			if len(regsOf(n)) == 0 {
				n.Observers = nil
			}
		}
		o.transient = nil
		if len(rs) > 0 {
			e.call(o.cb, o.obj, e.recordList(rs), o.obj)
		}
	}
}
