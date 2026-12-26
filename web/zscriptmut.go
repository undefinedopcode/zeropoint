package web

// MutationObserver, as the DOM spec has it: registrations on nodes (kept
// on the node, so they go when it does), records queued as the tree
// changes (dom.Document.Observe), delivered at a microtask, observers in
// the order they were made.

import (
	"slices"
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

var (
	mobsSym = js.NewSlotKey("mutationobserver")
	mrecSym = js.NewSlotKey("mutationrecord")
)

// mutObs is a MutationObserver.
type mutObs struct {
	id      int
	obj     *js.Object
	cb      js.Value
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
	name, ns       string
	old            string
	hasOld         bool
	op             int // the script call that made it (merging)
	js             *js.Object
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
	if f, err := vm.RunScript("", `(function (then, p) { return function (f) { then.call(p.resolve(), f); }; })(Promise.prototype.then, Promise)`); err == nil {
		e.microtask, _ = assertFunction(f)
	}
	e.d.dom.Observe = e.mutation
	e.d.dom.QueueSelect = e.inMicrotask

	p := vm.NewObject()
	f := ctorFunc(vm, func(c js.Call) *js.Object {
		cb := c.Arg(0)
		if _, ok := assertFunction(cb); !ok {
			panic(vm.TypeError("Failed to construct 'MutationObserver': parameter 1 is not of type 'Function'."))
		}
		e.mutIDs++
		o := &mutObs{id: e.mutIDs, obj: c.This.Object(), cb: cb}
		c.This.Object().SetSlot(mobsSym, o)
		return nil
	}).Object()
	e.ifaceObject("MutationObserver", f, p)
	vm.Global().Define("WebKitMutationObserver", f.Value(), js.Writable|js.Configurable) // the legacy alias
	self := func(c js.Call) *mutObs {
		if t := c.This.Object(); t != nil {
			if v := t.Slot(mobsSym); v != nil {
				if o, ok := v.(*mutObs); ok {
					return o
				}
			}
		}
		panic(vm.TypeError("Illegal invocation"))
	}
	def := func(name string, fn func(c js.Call) js.Value) {
		v := vm.ToValue(fn).Object()
		v.Define("name", vm.ToValue(name), js.Configurable)
		p.Define(name, v.Value(), js.Default)
	}
	def("observe", func(c js.Call) js.Value {
		o := self(c)
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			panic(vm.TypeError("Failed to execute 'observe' on 'MutationObserver': parameter 1 is not of type 'Node'."))
		}
		opts := e.mutOptions(c.Arg(1))
		e.observe(o, n, opts)
		return js.Undefined
	})
	def("disconnect", func(c js.Call) js.Value {
		o := self(c)
		for _, n := range o.nodes {
			e.unregister(n, o)
		}
		for _, n := range o.transient {
			e.unregister(n, o)
		}
		o.nodes, o.transient, o.records = nil, nil, nil
		return js.Undefined
	})
	def("takeRecords", func(c js.Call) js.Value {
		o := self(c)
		rs := o.records
		o.records = nil
		return e.recordList(rs).Value()
	})

	rp := e.ctor("MutationRecord", nil)
	field := func(name string, get func(r *mutRec) js.Value) {
		g := vm.ToValue(func(c js.Call) js.Value {
			if t := c.This.Object(); t != nil {
				if v := t.Slot(mrecSym); v != nil {
					if r, ok := v.(*mutRec); ok {
						return get(r)
					}
				}
			}
			panic(vm.TypeError("Illegal invocation"))
		}).Object()
		g.Define("name", vm.ToValue("get "+name), js.Configurable)
		rp.DefineAccessor(name, g, nil, js.Enumerable|js.Configurable)
	}
	node := func(n *dom.Node) js.Value {
		if n == nil {
			return js.Null
		}
		return e.wrap(n)
	}
	field("type", func(r *mutRec) js.Value {
		return vm.ToValue([...]string{dom.MutChildren: "childList", dom.MutAttr: "attributes", dom.MutData: "characterData"}[r.kind])
	})
	field("target", func(r *mutRec) js.Value { return node(r.target) })
	field("addedNodes", func(r *mutRec) js.Value { return e.recList(r, 0) })
	field("removedNodes", func(r *mutRec) js.Value { return e.recList(r, 1) })
	field("previousSibling", func(r *mutRec) js.Value { return node(r.prev) })
	field("nextSibling", func(r *mutRec) js.Value { return node(r.next) })
	field("attributeName", func(r *mutRec) js.Value {
		if r.kind != dom.MutAttr {
			return js.Null
		}
		return vm.ToValue(dom.Attr{Name: r.name, NS: r.ns}.Local())
	})
	field("attributeNamespace", func(r *mutRec) js.Value {
		if r.ns == "" {
			return js.Null
		}
		return vm.ToValue(r.ns)
	})
	field("oldValue", func(r *mutRec) js.Value {
		if !r.hasOld {
			return js.Null
		}
		return vm.ToValue(r.old)
	})
}

// recList is a record's addedNodes (0) or removedNodes (1): the same
// NodeList each time it's read.
func (e *scriptEnv) recList(r *mutRec, i int) js.Value {
	if l, ok := r.js.Slot(recListSym[i]).(*js.Object); ok {
		return l.Value()
	}
	ns := r.added
	if i == 1 {
		ns = r.removed
	}
	l := e.list(ns)
	r.js.SetSlot(recListSym[i], l)
	return l.Value()
}

var recListSym = [2]*js.SlotKey{js.NewSlotKey("addedNodes"), js.NewSlotKey("removedNodes")}

// recordList is records as a JS array of MutationRecords.
func (e *scriptEnv) recordList(rs []*mutRec) *js.Object {
	out := make([]any, len(rs))
	for i, r := range rs {
		if r.js == nil {
			r.js = e.vm.NewObjectWithProto(e.protos["MutationRecord"])
			r.js.SetSlot(mrecSym, r)
		}
		out[i] = r.js
	}
	return e.vm.ToValue(out).Object()
}

// mutOptions are observe's options, checked as the spec does.
func (e *scriptEnv) mutOptions(v js.Value) mutOpts {
	vm := e.vm
	var o mutOpts
	fail := func(msg string) {
		panic(vm.TypeError("Failed to execute 'observe' on 'MutationObserver': " + msg))
	}
	obj := v.Object()
	get := func(k string) (bool, bool) { // value, present
		if obj == nil {
			return false, false
		}
		x := obj.Get(k)
		if x.IsUndefined() {
			return false, false
		}
		return x.Truthy(), true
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
		if x := obj.Get("attributeFilter"); !x.IsUndefined() {
			hasFilter = true
			xo := x.Object()
			ok := xo != nil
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
				if !op.attributes || op.filter != nil && (m.NS != "" || !slices.Contains(op.filter, m.Name)) {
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
		r.name, r.ns = m.Name, m.NS
		r.old, r.hasOld = m.Old, old && m.Had
	case dom.MutData:
		r.old, r.hasOld = m.Old, old
	}
	o.records = append(o.records, r)
	e.pend(o)
}

// pend puts o among the observers to notify, and asks for a delivery.
func (e *scriptEnv) pend(o *mutObs) {
	if !o.pending {
		o.pending = true
		e.mutPending = append(e.mutPending, o)
	}
	e.queueMutations()
}

// inMicrotask runs f in a microtask (a task, when no script's running).
func (e *scriptEnv) inMicrotask(f func()) {
	if e.agent.depth == 0 || e.microtask == nil {
		e.post(f)
		return
	}
	e.microtask(js.Undefined, e.vm.ToValue(func(js.Call) js.Value { f(); return js.Undefined }))
}

// queueMutations asks for a mutation observer delivery: a microtask
// (a task too, when no script's running: a change from the engine's side
// would wait for the next script otherwise).
func (e *scriptEnv) queueMutations() {
	if e.mutQueued {
		return
	}
	e.mutQueued = true
	deliver := e.vm.ToValue(func(js.Call) js.Value { e.notifyMutations(); return js.Undefined })
	if e.microtask != nil {
		e.microtask(js.Undefined, deliver)
	}
	if e.agent.depth == 0 { // (no script of its engine's running)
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
			e.call(o.cb, o.obj.Value(), e.recordList(rs).Value(), o.obj.Value())
		}
	}
	e.slotChanges() // (after the observers, as the standard has it)
}
