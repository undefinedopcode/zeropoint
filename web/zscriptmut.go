package web

// MutationObserver, as the DOM spec has it: registrations on nodes (kept
// on the node, so they go when it does), records queued as the tree
// changes (dom.Document.Observe), delivered at a microtask, observers in
// the order they were made.

import (
	"cmp"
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
	e       *scriptEnv // its window's
	obj     *js.Object
	cb      js.Value
	records []*mutRec
	nodes   []*dom.Node // where it's registered (disconnect)
	// transient are the nodes given registrations of it when taken out
	// of a subtree it watched; they go at the next delivery.
	transient []*dom.Node
	pending   bool // in the agent's mutPending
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
	op             int        // the script call that made it (merging)
	by             *scriptEnv // whose document's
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
		e.agent.mutIDs++
		o := &mutObs{id: e.agent.mutIDs, e: e, obj: c.This.Object(), cb: cb}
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
	if d := n.Doc(); d != nil && d.Observe == nil {
		d.Observe = e.mutation // (a document a script made)
	}
	n.Observers = append(regs, &mutReg{o: o, opts: opts})
	o.nodes = append(o.nodes, n)
	o.regs(1)
}

// regs notes n more registrations of o (fewer, if negative).
func (o *mutObs) regs(n int) {
	if !o.e.closed {
		o.e.mutRegs += n
		o.e.agent.mutRegs += n
	}
}

// mutationsLeave is e's window gone: its observers are told of nothing more,
// and what others have been waiting for is asked for again, if e was to.
func (e *scriptEnv) mutationsLeave() {
	a := e.agent
	a.mutRegs, e.mutRegs = a.mutRegs-e.mutRegs, 0
	a.mutPending = slices.DeleteFunc(a.mutPending, func(o *mutObs) bool { return o.e == e })
	if !a.mutQueued {
		return
	}
	a.mutQueued = false
	for _, x := range a.envs {
		if len(a.mutPending) > 0 || len(x.slotSignals) > 0 || len(x.slotsDue) > 0 {
			x.queueMutations()
			return
		}
	}
}

// unregister takes o's registrations off n.
func (e *scriptEnv) unregister(n *dom.Node, o *mutObs) {
	regs := regsOf(n)
	k := len(regs)
	regs = slices.DeleteFunc(regs, func(r *mutReg) bool { return r.o == o })
	o.regs(len(regs) - k)
	if len(regs) == 0 {
		n.Observers = nil
	} else {
		n.Observers = regs
	}
}

// mutation queues m's records for the observers interested in it.
func (e *scriptEnv) mutation(m dom.Mutation) {
	if e.agent.mutRegs == 0 {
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
			if x != m.Target && !op.subtree || r.o.e.closed {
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
				if r.opts.subtree && !r.o.e.closed {
					m.Node.Observers = append(regsOf(m.Node), &mutReg{o: r.o, opts: r.opts, source: cmp.Or(r.source, r)})
					r.o.transient = append(r.o.transient, m.Node)
					r.o.regs(1)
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
		if r.kind == dom.MutChildren && r.target == m.Target && r.op == e.mutOp && r.by == e && r.js == nil && !m.Apart {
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
	r := &mutRec{kind: m.Kind, target: m.Target, op: e.mutOp, by: e}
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
		e.agent.mutPending = append(e.agent.mutPending, o)
	}
	e.queueMutations()
}

// inMicrotask runs f in a microtask (a task, when no script's running).
func (e *scriptEnv) inMicrotask(f func()) {
	if e.agent.depth == 0 && !e.vm.Running() || e.microtask == nil {
		e.post(f)
		return
	}
	e.microtask(js.Undefined, e.vm.ToValue(func(js.Call) js.Value { f(); return js.Undefined }))
}

// queueMutations asks for a mutation observer delivery: a microtask
// (a task too, when no script's running: a change from the engine's side
// would wait for the next script otherwise).
func (e *scriptEnv) queueMutations() {
	if e.agent.mutQueued {
		return
	}
	e.agent.mutQueued = true
	if e.agent.mutHeld {
		return
	}
	deliver := e.vm.ToValue(func(js.Call) js.Value { e.notifyMutations(); return js.Undefined })
	if e.microtask != nil {
		e.microtask(js.Undefined, deliver)
	}
	if e.agent.depth == 0 { // (no script of its engine's running)
		e.post(e.notifyMutations)
	}
}

// together does what f does to the document, no script running, and then has
// observers told of all of it.
func (e *scriptEnv) together(f func()) {
	a := e.agent
	if a.depth > 0 || a.mutHeld {
		f()
		return
	}
	a.mutHeld = true
	f()
	a.mutHeld = false
	e.notifyMutations()
}

// notifyMutations delivers the records: each observer's, in the order
// the observers were made.
func (e *scriptEnv) notifyMutations() {
	a := e.agent
	if !a.mutQueued {
		return
	}
	for _, x := range a.envs {
		x.slotSettle()
	}
	a.mutQueued = false
	os := a.mutPending
	a.mutPending = nil
	type signals struct {
		e *scriptEnv
		s []*dom.Node
	}
	var slots []signals // (those so far: what observers do is told of next time)
	for _, x := range a.envs {
		if len(x.slotSignals) > 0 {
			slots = append(slots, signals{x, x.slotSignals})
			x.slotSignals = nil
		}
	}
	slices.SortFunc(slots, func(x, y signals) int { return x.e.vm.Realm() - y.e.vm.Realm() })
	slices.SortFunc(os, func(a, b *mutObs) int { return a.id - b.id })
	for _, o := range os {
		o.pending = false
		rs := o.records
		o.records = nil
		for _, n := range o.transient {
			k := len(regsOf(n))
			n.Observers = slices.DeleteFunc(regsOf(n), func(r *mutReg) bool { return r.o == o && r.source != nil })
			o.regs(len(regsOf(n)) - k)
			if len(regsOf(n)) == 0 {
				n.Observers = nil
			}
		}
		o.transient = nil
		if e := o.e; len(rs) > 0 && !e.closed && (e.worker != nil || !e.adrift()) && !e.lapsed(o.cb) {
			e.call(o.cb, o.obj.Value(), e.recordList(rs).Value(), o.obj.Value())
		}
	}
	for _, x := range slots { // (after the observers, as the standard has it)
		x.e.slotChanges(x.s)
	}
}
