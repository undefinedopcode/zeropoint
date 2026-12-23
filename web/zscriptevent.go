//go:build !sobek

package web

import (
	"bytes"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Events, as the DOM has them: a path from the window down to the target,
// listeners called capturing on the way down and bubbling on the way up,
// on<type> properties and attributes as listeners on the bubbling side
// (false from one prevents the default), preventDefault and the
// stopPropagations.

// jsEvent is an event being dispatched (or made by a script).
type jsEvent struct {
	typ                  string
	bubbles, cancelable  bool
	target, current      any // *dom.Node or windowKey
	phase                int
	prevented            bool
	stop, stopNow        bool
	dispatching, trusted bool
	passive              bool  // in a passive listener
	composed             bool  // crosses shadow roots
	path                 []any // while dispatching: composedPath()
	parents              []any // an IndexedDB request's: its transaction, its connection
	ts                   float64
	init                 map[string]any // its other fields: clientX, key, detail…
	kind                 string         // its interface: Event, MouseEvent…
	obj                  *js.Object
	objEnv               *scriptEnv                // obj's runtime
	objs                 map[*scriptEnv]*js.Object // in other windows' runtimes
}

func newEvent(typ string, bubbles, cancelable bool) *jsEvent {
	return &jsEvent{typ: typ, bubbles: bubbles, cancelable: cancelable, trusted: true, kind: "Event"}
}

// transitionEvent is a pageshow or pagehide.
func transitionEvent(typ string) *jsEvent {
	return &jsEvent{typ: typ, bubbles: true, cancelable: true, trusted: true, kind: "PageTransitionEvent", init: map[string]any{"persisted": false}}
}

// eventSym holds an Event object's Go event.
var eventSym = js.NewSlotKey("event")

// eventObj is ev as a JS object.
func (e *scriptEnv) eventObj(ev *jsEvent) *js.Object {
	if ev.obj != nil {
		if ev.objEnv == e || ev.objEnv == nil {
			return ev.obj
		}
		if o := ev.objs[e]; o != nil {
			return o
		}
	}
	proto := e.protos[ev.kind]
	if proto == nil {
		proto = e.protos["Event"]
	}
	o := e.vm.NewObjectWithProto(proto)
	o.SetSlot(eventSym, ev)
	// isTrusted is the event's own ([LegacyUnforgeable]); the rest are
	// its interfaces' accessors. What the engine gave that no interface
	// of its kind has stays on the event itself.
	o.DefineAccessor("isTrusted", e.isTrustedGet.Object(), nil, js.Enumerable)
	if len(ev.init) > 0 {
		fs := kindFields(ev.kind)
		for k, v := range ev.init {
			if _, ok := fs[k]; !ok {
				o.Set(k, e.vm.ToValue(v))
			}
		}
	}
	if ev.obj == nil {
		ev.obj, ev.objEnv = o, e
	} else {
		if ev.objs == nil {
			ev.objs = map[*scriptEnv]*js.Object{}
		}
		ev.objs[e] = o
	}
	return o
}

// eventOf is the Go event of an Event object.
func eventOf(v js.Value) *jsEvent {
	o := v.Object()
	ok := o != nil
	if !ok {
		return nil
	}
	sv := o.Slot(eventSym)
	if sv == nil {
		return nil
	}
	ev, _ := sv.(*jsEvent)
	return ev
}

// targetValue is an event target as JS sees it.
func (e *scriptEnv) targetValue(t any) js.Value {
	switch t := t.(type) {
	case *dom.Node:
		return e.wrap(t)
	case windowKey:
		return e.window.Value()
	case *js.Object:
		return t.Value() // an XHR, a port, an IndexedDB request…
	}
	return js.Null
}

// targetOf is what a JS value is as an event target.
func (e *scriptEnv) targetOf(v js.Value) any {
	if o := v.Object(); o != nil && o == e.window {
		return windowKey{}
	}
	// A bare addEventListener(…) (no receiver) is the window's, as in
	// browsers.
	if v.IsUndefined() || v.IsNull() {
		return windowKey{}
	}
	if n := e.nodeOf(v); n != nil {
		return n
	}
	if o := v.Object(); o != nil {
		// (another window's proxy for this one is this one)
		for _, x := range e.agent.envs {
			if z := x.links.winProxies[o]; z != nil && z == e.z {
				return windowKey{}
			}
		}
		return o // an XHR or another object that's a target
	}
	return nil
}

// fire dispatches ev at target; it reports whether the default action may
// go ahead (no listener prevented it).
func (e *scriptEnv) fire(target any, ev *jsEvent) bool {
	if ev.ts == 0 {
		ev.ts = e.now()
	}
	if ev.trusted && composedTypes[ev.typ] {
		ev.composed = true
	}
	if n, ok := target.(*dom.Node); ok {
		if o := e.envOf(n); o != e {
			return o.fire(target, ev) // at another window's node: its dispatch
		}
	}
	var path []any
	switch t := target.(type) {
	case *dom.Node:
		root := t.RootOf()
		for x := t; x != nil; x = eventParent(x, root, ev.composed) {
			path = append(path, x)
		}
		if last, _ := path[len(path)-1].(*dom.Node); last != nil && last.Type == dom.DocumentNode && ev.typ != "load" {
			path = append(path, windowKey{})
		}
	default:
		path = append([]any{target}, ev.parents...)
	}
	ev.target, ev.dispatching, ev.path = target, true, path
	ev.stop, ev.stopNow = false, false
	if _, ok := target.(windowKey); ok && ev.trusted && e.d != nil && e.d.dom != nil {
		switch ev.typ {
		case "load", "pageshow", "pagehide", "beforeunload", "unload":
			ev.target = e.d.dom.Root // (the page's, told at its window)
		}
	}
	obj := e.eventObj(ev)
	at := func(t any, phase int) {
		ev.phase = phase
		e.invoke(t, ev, obj, phase)
		if !ev.stopNow {
			e.invokeGuests(t, ev, phase)
		}
	}
	for i := len(path) - 1; i > 0 && !ev.stop; i-- {
		at(path[i], 1)
	}
	if !ev.stop {
		at(path[0], 2)
	}
	if ev.bubbles {
		for i := 1; i < len(path) && !ev.stop; i++ {
			at(path[i], 3)
		}
	}
	ev.phase, ev.current, ev.dispatching, ev.path = 0, nil, false, nil
	// Seen from outside afterwards: retargeted to the outermost host.
	if n, ok := target.(*dom.Node); ok {
		ev.target = retarget(n, nil)
	}
	return !ev.prevented
}

// composedTypes are the UA's events that cross shadow boundaries.
var composedTypes = map[string]bool{
	"click": true, "dblclick": true, "auxclick": true, "contextmenu": true, "mousedown": true, "mouseup": true,
	"mousemove": true, "mouseover": true, "mouseout": true, "pointerdown": true, "pointerup": true,
	"pointermove": true, "pointerover": true, "pointerout": true, "pointercancel": true, "wheel": true,
	"keydown": true, "keyup": true, "keypress": true, "focus": true, "blur": true, "focusin": true,
	"focusout": true, "input": true, "beforeinput": true, "compositionstart": true, "compositionupdate": true,
	"compositionend": true, "touchstart": true, "touchmove": true, "touchend": true, "touchcancel": true,
	"select": true, "selectstart": true, "dragstart": true, "drag": true, "dragend": true, "dragenter": true,
	"dragover": true, "dragleave": true, "drop": true, "copy": true, "cut": true, "paste": true,
}

// eventParent is the next node on an event's path above x: a slotted
// node's slot, a shadow root's host (if the event's composed or didn't
// start in that tree), else its parent.
func eventParent(x, root *dom.Node, composed bool) *dom.Node {
	if s := dom.AssignedSlot(x); s != nil {
		return s
	}
	if x.IsShadowRoot() {
		if !composed && x == root {
			return nil
		}
		return x.Host()
	}
	return x.Parent
}

// retarget is target as a listener on cur sees it: hosts in place of
// what's in shadow trees cur isn't in (cur nil: the document's view).
func retarget(target, cur *dom.Node) *dom.Node {
	for t := target; ; {
		r := t.RootOf()
		if !r.IsShadowRoot() || cur != nil && inShadowIncluding(r, cur) {
			return t
		}
		t = r.Host()
	}
}

// inShadowIncluding says whether n is root or under it, through hosts.
func inShadowIncluding(root, n *dom.Node) bool {
	for x := n; x != nil; x = x.HostParent() {
		if x == root {
			return true
		}
	}
	return false
}

// seenTarget is ev's target as its current listener sees it.
func seenTarget(ev *jsEvent) any {
	t, ok := ev.target.(*dom.Node)
	if !ok {
		return ev.target
	}
	cur, _ := ev.current.(*dom.Node)
	if ev.dispatching && cur != nil {
		return retarget(t, cur)
	}
	if ev.dispatching {
		return retarget(t, nil)
	}
	return t
}

// fireOn fires a plain event of a type at a node.
func (e *scriptEnv) fireOn(n *dom.Node, typ string, bubbles bool) bool {
	return e.fire(n, newEvent(typ, bubbles, false))
}

// invoke calls t's listeners for ev in a phase (1 capturing, 2 at the
// target, 3 bubbling), then its on<type> handler.
func (e *scriptEnv) invoke(t any, ev *jsEvent, obj *js.Object, phase int) {
	ev.current = t
	if ev.trusted && ev.typ == "wheel" && len(e.listeners[t]["wheel"]) == 0 && !e.handles(t, "wheel") {
		// (what listens for the old name hears it by that)
		ev.typ = "mousewheel"
		defer func() { ev.typ = "wheel" }()
	}
	this := e.targetValue(t)
	if o, ok := t.(*js.Object); ok {
		this = o.Value()
	}
	// (the listeners as they were when the event got here: a handler
	// set by one of them, or by a promise one settled, waits for the
	// next event)
	// (looked up once: an attribute's is compiled, and CSP told, each time)
	h0 := js.Undefined
	if phase != 1 {
		h0 = e.handler(t, ev.typ)
	}
	ls := e.listeners[t][ev.typ]
	if len(ls) > 0 {
		for _, l := range append([]*listener(nil), ls...) {
			if l.removed || phase == 1 && !l.capture || phase == 3 && l.capture {
				continue
			}
			if l.once {
				e.removeListener(t, ev.typ, l.fn, l.capture)
			}
			e.calls++
			prev := e.curEvent
			e.curEvent = obj.Value() // (window.event, while it runs)
			ev.passive = l.passive
			e.call(l.fn, this, obj.Value())
			ev.passive = false
			e.curEvent = prev
			if ev.stopNow {
				return
			}
		}
	}
	if phase == 1 {
		return
	}
	h := h0
	if p, ok := e.handlers[t][ev.typ]; ok && !h0.IsUndefined() {
		h = p // (set since: the new one runs)
	}
	if !h.IsUndefined() && !h.IsNull() {
		e.calls++
		prev := e.curEvent
		e.curEvent = obj.Value()
		r := e.call(h, this, obj.Value())
		e.curEvent = prev
		// (a handler returning false cancels; not Export: what it returns
		// may be a window, whose graph Export would walk)
		if b, ok := r.AsBool(); ok && !b && ev.typ != "beforeunload" {
			if ev.cancelable {
				ev.prevented = true
			}
		}
	}
}

// handler is t's on<type> handler: the property set, else the attribute
// compiled.
func (e *scriptEnv) handler(t any, typ string) js.Value {
	if h, ok := e.handlers[t][typ]; ok {
		return h
	}
	n, ok := t.(*dom.Node)
	if !ok || n.Type != dom.ElementNode {
		if n != nil && n.Type == dom.DocumentNode {
			return js.Undefined
		}
		if _, isWin := t.(windowKey); isWin {
			// <body onload=…> is the window's.
			if b := e.d.dom.Body(); b != nil && isWindowEvent(typ) {
				return e.attrHandler(b, typ)
			}
		}
		return js.Undefined
	}
	if n.Is(bodyAtom) && isWindowEvent(typ) {
		return js.Undefined // the window has it
	}
	return e.attrHandler(n, typ)
}

// attrHandler compiles an on<type> attribute as a function.
func (e *scriptEnv) attrHandler(n *dom.Node, typ string) js.Value {
	if e.z.ownScriptsOff {
		return js.Undefined // (a sandbox without allow-scripts)
	}
	src, ok := attrValue(n, "on"+typ)
	if !ok {
		return js.Undefined
	}
	if !e.cspAttrOK(n, src) {
		return js.Undefined
	}
	// (Compiled once: reading the property gives the same function each
	// time, till the attribute changes.)
	if c, ok := e.attrFns[n][typ]; ok && c.src == src {
		return c.fn
	}
	// Its names are looked up in the element, its form, then the
	// document, before the globals (so onchange="form.submit()" and
	// oninput="check(value)" work).
	scopes := []js.Value{e.wrap(e.d.dom.Root)}
	head := "(function($zpD"
	body := "with($zpD)"
	if f := formOwner(e.d.dom, n); f != nil {
		scopes = append(scopes, e.elementScope(f))
		head += ",$zpF"
		body += "with($zpF)"
	}
	scopes = append(scopes, e.elementScope(n))
	head += ",$zpE){"
	body += "with($zpE)return function(event){\n" + src + "\n}})"
	var fn js.Value
	e.guard("an on"+typ+" attribute", func() error {
		mk, err := e.vm.RunScript("", head+body)
		if err != nil {
			return err
		}
		call, _ := assertFunction(mk)
		fn, err = call(js.Undefined, scopes...)
		if err == nil {
			if e.attrFns == nil {
				e.attrFns = map[*dom.Node]map[string]attrFn{}
			}
			if e.attrFns[n] == nil {
				e.attrFns[n] = map[string]attrFn{}
			}
			e.attrFns[n][typ] = attrFn{src, fn}
		}
		return err
	})
	return fn
}

// attrFn is an on<type> attribute's function, and the source it's of.
type attrFn struct {
	src string
	fn  js.Value
}

// formOwner is the form a control belongs to: its form attribute's, or
// the form it's in (nil for an element that isn't a form's).
func formOwner(d *dom.Document, n *dom.Node) *dom.Node {
	if !(n.Is(atom.Input) || n.Is(atom.Select) || n.Is(atom.Textarea) || n.Is(atom.Button) || n.Is(atom.Fieldset) ||
		n.Is(atom.Output) || n.Is(atom.Object) || n.Is(atom.Img) || n.Is(atom.Label)) {
		return nil
	}
	if id := n.Attr("form"); id != "" && !n.Is(atom.Img) && !n.Is(atom.Label) {
		if f := d.ByID(id); f != nil && f.Is(atom.Form) {
			return f
		}
		return nil
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Is(atom.Form) {
			return p
		}
	}
	return nil
}

func attrValue(n *dom.Node, name string) (string, bool) {
	for _, a := range n.Attrs {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

func isWindowEvent(typ string) bool {
	switch typ {
	case "load", "unload", "beforeunload", "resize", "scroll", "hashchange", "popstate", "pageshow", "pagehide":
		return true
	}
	return false
}

func (e *scriptEnv) addListener(t any, typ string, fn js.Value, capture, once, passive bool) {
	if fn.IsUndefined() || fn.IsNull() || fn.IsUndefined() {
		return
	}
	if e.listeners[t] == nil {
		e.listeners[t] = map[string][]*listener{}
	}
	for _, l := range e.listeners[t][typ] {
		if l.fn.StrictEquals(fn) && l.capture == capture {
			return
		}
	}
	e.listeners[t][typ] = append(e.listeners[t][typ], &listener{fn: fn, capture: capture, once: once, passive: passive})
	e.types[typ]++
	e.noteTarget(t)
}

func (e *scriptEnv) removeListener(t any, typ string, fn js.Value, capture bool) {
	ls := e.listeners[t][typ]
	for i, l := range ls {
		if l.fn.StrictEquals(fn) && l.capture == capture {
			l.removed = true
			e.listeners[t][typ] = append(ls[:i:i], ls[i+1:]...)
			e.types[typ]--
			return
		}
	}
}

// listenerOpts reads addEventListener's third argument.
func listenerOpts(v js.Value) (capture, once bool) {
	if v.IsUndefined() {
		return false, false
	}
	if o := v.Object(); o != nil {
		return !o.Get("capture").IsUndefined() && o.Get("capture").Truthy(), !o.Get("once").IsUndefined() && o.Get("once").Truthy()
	}
	return v.Truthy(), false
}

// wants says whether anything might handle an event type (so the engine
// needn't make events nobody hears, a pointer's moves say).
func (e *scriptEnv) wants(typ string) bool {
	if e.types[typ] > 0 || e.guestsWant(typ) {
		return true
	}
	// The on<type> attributes in the page, found again when it changes.
	if e.attrTypes == nil || e.attrAt != [2]uint64{e.d.dom.Shape, e.onGen} {
		e.attrTypes, e.attrAt = map[string]bool{}, [2]uint64{e.d.dom.Shape, e.onGen}
		e.d.dom.Root.WalkShadow(func(n *dom.Node) bool {
			if n.Type == dom.ElementNode {
				for _, a := range n.Attrs {
					if strings.HasPrefix(a.Name, "on") {
						e.attrTypes[a.Name[2:]] = true
					}
				}
			}
			return true
		})
	}
	return e.attrTypes[typ]
}

// setupEvents makes Event and its kin, and EventTarget's methods.
func (e *scriptEnv) setupEvents(target *js.Object) {
	vm := e.vm
	ev := vm.NewObject()
	e.protos["Event"] = ev
	e.isTrustedGet = vm.ToValue(func(c js.Call) js.Value {
		x := eventOf(c.This)
		if x == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		return vm.ToValue(x.trusted)
	})
	get := func(o *js.Object, name string, f func(*jsEvent) any) {
		o.DefineAccessor(name, vm.ToValue(func(c js.Call) js.Value {
			if x := eventOf(c.This); x != nil {
				return vm.ToValue(f(x))
			}
			return js.Undefined
		}).Object(), nil, js.Configurable)
	}
	get(ev, "target", func(x *jsEvent) any { return e.targetValue(seenTarget(x)) })
	get(ev, "srcElement", func(x *jsEvent) any { return e.targetValue(seenTarget(x)) })
	get(ev, "currentTarget", func(x *jsEvent) any {
		if o, ok := x.current.(*js.Object); ok {
			return o
		}
		return e.targetValue(x.current)
	})
	get(ev, "eventPhase", func(x *jsEvent) any { return x.phase })
	get(ev, "type", func(x *jsEvent) any { return x.typ })
	get(ev, "bubbles", func(x *jsEvent) any { return x.bubbles })
	get(ev, "cancelable", func(x *jsEvent) any { return x.cancelable })
	get(ev, "composed", func(x *jsEvent) any { return x.composed })
	get(ev, "timeStamp", func(x *jsEvent) any { return x.ts })
	ev.DefineAccessor("cancelBubble", vm.ToValue(func(c js.Call) js.Value {
		x := eventOf(c.This)
		return vm.ToValue(x != nil && x.stop)
	}).Object(), vm.ToValue(func(c js.Call) js.Value {
		if x := eventOf(c.This); x != nil && c.Arg(0).Truthy() {
			x.stop = true
		}
		return js.Undefined
	}).Object(), js.Enumerable|js.Configurable)
	get(ev, "defaultPrevented", func(x *jsEvent) any { return x.prevented })
	ev.DefineAccessor("returnValue", vm.ToValue(func(c js.Call) js.Value {
		x := eventOf(c.This)
		return vm.ToValue(x == nil || !x.prevented)
	}).Object(), vm.ToValue(func(c js.Call) js.Value {
		if x := eventOf(c.This); x != nil && !c.Arg(0).Truthy() && x.cancelable {
			x.prevented = true
		}
		return js.Undefined
	}).Object(), js.Configurable)
	method := func(o *js.Object, name string, f func(x *jsEvent, c js.Call) js.Value) {
		o.Set(name, vm.ToValue(func(c js.Call) js.Value {
			if x := eventOf(c.This); x != nil {
				return f(x, c)
			}
			return js.Undefined
		}))
	}
	method(ev, "preventDefault", func(x *jsEvent, _ js.Call) js.Value {
		if x.cancelable && !x.passive {
			x.prevented = true
		}
		return js.Undefined
	})
	method(ev, "stopPropagation", func(x *jsEvent, _ js.Call) js.Value { x.stop = true; return js.Undefined })
	method(ev, "stopImmediatePropagation", func(x *jsEvent, _ js.Call) js.Value {
		x.stop, x.stopNow = true, true
		return js.Undefined
	})
	method(ev, "composedPath", func(x *jsEvent, _ js.Call) js.Value {
		// While dispatching: the path, less what's in closed shadow trees
		// the current target isn't in.
		var out []any
		cur, _ := x.current.(*dom.Node)
		for _, p := range x.path {
			if n, ok := p.(*dom.Node); ok {
				if r := dom.ShadowRootOf(n); r != nil && r.ShadowInfo().Mode == "closed" && (cur == nil || !inShadowIncluding(r, cur)) {
					continue
				}
			}
			if o, ok := p.(*js.Object); ok {
				out = append(out, o)
			} else {
				out = append(out, e.targetValue(p))
			}
		}
		return vm.ToValue(out)
	})
	method(ev, "initEvent", func(x *jsEvent, c js.Call) js.Value {
		if !x.dispatching {
			x.typ, x.bubbles, x.cancelable = c.Arg(0).String(), c.Arg(1).Truthy(), c.Arg(2).Truthy()
		}
		return js.Undefined
	})
	// Constructors: new Event(type, {bubbles, cancelable, …}).
	ctor := func(kind string, parent *js.Object) {
		proto := ev
		if kind != "Event" {
			proto = vm.NewObjectWithProto(parent)
			e.protos[kind] = proto
		}
		var f *js.Object
		f = ctorFunc(vm, func(c js.Call) *js.Object {
			if c.NewTarget == nil {
				panic(vm.TypeError("Failed to construct '" + kind + "': Please use the 'new' operator, this DOM object constructor cannot be called as a function."))
			}
			if len(c.Args) == 0 {
				panic(vm.TypeError("Failed to construct '" + kind + "': 1 argument required, but only 0 present."))
			}
			x := &jsEvent{typ: c.Arg(0).String(), kind: kind, ts: e.now()}
			// The dictionary's members the kind has (WebIDL reads each,
			// inherited ones too, and ignores the rest).
			if init := c.Arg(1).Object(); init != nil {
				x.bubbles = init.Get("bubbles").Truthy()
				x.cancelable = init.Get("cancelable").Truthy()
				x.composed = init.Get("composed").Truthy()
				for k, fl := range kindFields(kind) {
					if v := init.Get(k); fl.init && !v.IsUndefined() {
						if x.init == nil {
							x.init = map[string]any{}
						}
						x.init[k] = coerce(fl, v)
					}
				}
			}
			o := e.eventObj(x)
			// class X extends Event: X's prototype.
			if c.NewTarget != nil && c.NewTarget != f {
				if p := c.NewTarget.Get("prototype").Object(); p != nil {
					o.SetProto(p)
				}
			}
			return o
		}).Object()
		e.ifaceObject(kind, f, proto)
	}
	ctor("Event", nil)
	for i, k := range []string{"NONE", "CAPTURING_PHASE", "AT_TARGET", "BUBBLING_PHASE"} {
		for _, o := range []*js.Object{ev, vm.Global().Get("Event").Object()} {
			o.Define(k, vm.ToValue(i), js.Enumerable)
		}
	}
	e.setupEventKinds(ctor)

	// EventTarget's methods, on what every target's prototype inherits.
	target.SetOperation("addEventListener", 0, func(c js.Call) js.Value {
		capture, once := listenerOpts(c.Arg(2))
		if t := e.targetOf(c.This); t != nil {
			typ, fn := c.Arg(0).String(), c.Arg(1)
			if o := c.Arg(2).Object(); o != nil {
				if sv := o.Get("signal"); !sv.IsUndefined() {
					sig := sv.Object()
					if sig == nil || sig.Get("aborted").IsUndefined() {
						panic(vm.TypeError("Failed to execute 'addEventListener' on 'EventTarget': Failed to read the 'signal' property from 'AddEventListenerOptions': Failed to convert value to 'AbortSignal'."))
					}
					if sig.Get("aborted").Truthy() {
						return js.Undefined
					}
					if st := e.targetOf(sv); st != nil && !fn.IsNull() && !fn.IsUndefined() {
						// (aborted, it's taken out)
						e.addListener(st, "abort", vm.ToValue(func() { e.removeListener(t, typ, fn, capture) }), false, true, false)
					}
				}
			}
			passive := rootPassive(t, typ)
			if o := c.Arg(2).Object(); o != nil {
				if p := o.Get("passive"); !p.IsUndefined() {
					passive = p.Truthy()
				}
			}
			e.addListener(t, typ, fn, capture, once, passive)
		}
		return js.Undefined
	})
	target.SetOperation("removeEventListener", 0, func(c js.Call) js.Value {
		capture, _ := listenerOpts(c.Arg(2))
		if t := e.targetOf(c.This); t != nil {
			e.removeListener(t, c.Arg(0).String(), c.Arg(1), capture)
		}
		return js.Undefined
	})
	target.SetOperation("dispatchEvent", 0, func(c js.Call) js.Value {
		x := eventOf(c.Arg(0))
		t := e.targetOf(c.This)
		if x == nil || t == nil || x.dispatching {
			panic(vm.TypeError("parameter 1 is not of type 'Event'."))
		}
		x.prevented, x.trusted = false, false
		return vm.ToValue(e.fire(t, x))
	})
	// The on<type> properties are the interfaces' that have them
	// (handlerProps).

}

// globalHandlers are GlobalEventHandlers' and WindowEventHandlers'
// events: HTMLElement, SVGElement, Document and Window have on<type>
// properties for them (Window's own and the body's too).
const globalHandlers = `abort animationcancel animationend animationiteration animationstart auxclick beforeinput beforematch
	beforetoggle blur cancel canplay canplaythrough change click close contextlost contextmenu contextrestored
	cuechange dblclick drag dragend dragenter dragleave dragover dragstart drop durationchange emptied
	ended error focus formdata gotpointercapture input invalid keydown keypress keyup load loadeddata
	loadedmetadata loadstart lostpointercapture mousedown mouseenter mouseleave mousemove mouseout mouseover
	mouseup pause play playing pointercancel pointerdown pointerenter pointerleave pointermove pointerout
	pointerover pointerrawupdate pointerup progress ratechange reset resize scroll scrollend securitypolicyviolation
	seeked seeking select selectionchange selectstart slotchange stalled submit suspend timeupdate toggle
	transitioncancel transitionend transitionrun transitionstart volumechange waiting webkitanimationend
	webkitanimationiteration webkitanimationstart webkittransitionend wheel`

// elementHandlers are DocumentAndElementEventHandlers' (not windows').
const elementHandlers = "copy cut paste"

// windowHandlers are WindowEventHandlers' (window's, and the body's).
const windowHandlers = `afterprint beforeprint beforeunload hashchange languagechange message messageerror offline
	online pagehide pagereveal pageshow pageswap popstate rejectionhandled storage unhandledrejection unload`

// handlerProps gives proto on<type> properties for types (fields-
// separated): a function set is the handler, called with the target's
// listeners; anything else clears it.
func (e *scriptEnv) handlerProps(proto *js.Object, types ...string) {
	vm := e.vm
	for _, list := range types {
		for _, typ := range strings.Fields(list) {
			typ := typ
			proto.DefineAccessor("on"+typ, vm.ToValue(func(c js.Call) js.Value {
				t := e.targetOf(c.This)
				if h, ok := e.handlers[t][typ]; ok {
					return h
				}
				if h := e.handler(t, typ); !h.IsUndefined() {
					return h
				}
				return js.Null
			}).Object(), vm.ToValue(func(c js.Call) js.Value {
				t := e.targetOf(c.This)
				if t == nil {
					return js.Undefined
				}
				if e.handlers[t] == nil {
					e.handlers[t] = map[string]js.Value{}
				}
				v := c.Arg(0)
				if _, ok := assertFunction(v); ok {
					if _, had := e.handlers[t][typ]; !had {
						e.types[typ]++
					}
					e.handlers[t][typ] = v
					e.noteTarget(t)
				} else {
					e.handlers[t][typ] = js.Null
				}
				return js.Undefined
			}).Object(), js.Enumerable|js.Configurable)
		}
	}
}

// uiEvent fires an event the user made (a click, a key) at a node, with
// its fields; it reports whether the default action may go ahead.
func (e *scriptEnv) uiEvent(n *dom.Node, kind, typ string, bubbles, cancelable bool, init map[string]any) bool {
	defer e.timeEvent(n, typ, cancelable)()
	traced := e.trace && n != nil && tracedEvents[typ]
	if n == nil || !e.wants(typ) {
		if traced {
			e.log("trace", typ+" on "+describeNode(n)+": nothing listens for "+typ)
		}
		return true
	}
	ev := &jsEvent{typ: typ, kind: kind, bubbles: bubbles, cancelable: cancelable, trusted: true, init: init}
	c0 := e.calls
	ok := e.fire(n, ev)
	if traced {
		e.log("trace", fmt.Sprintf("%s on %s: %d listener calls%s", typ, describeHit(n), e.calls-c0,
			map[bool]string{false: ", default prevented", true: ""}[ok]))
		if typ == "click" {
			e.snapLater("a click on " + describeNode(n))
		}
	}
	return ok
}

// tracedEvents are the user's events a trace tells of.
var tracedEvents = map[string]bool{"click": true, "mousedown": true, "mouseup": true, "pointerdown": true,
	"pointerup": true, "submit": true, "keydown": true}

// startTrace has the console told of exceptions as they're thrown,
// caught or not.
func (e *scriptEnv) startTrace() {
	e.trace = true
	e.vm.SetThrowHook(func(v js.Value) {
		if e.tracing {
			return
		}
		e.tracing = true
		defer func() { e.tracing = false }()
		text := e.vm.Describe(v)
		if o := v.Object(); o != nil && o.IsError() {
			if s := o.Get("stack"); s.IsString() {
				text = s.String()
			}
		}
		lines := strings.Split(strings.TrimSpace(text), "\n")
		if len(lines) > 8 {
			lines = append(lines[:8], "\t...")
		}
		e.log("trace", "thrown: "+strings.Join(lines, "\n"))
	})
}

// traceNote tells a trace's console of something the page did.
// stackNow is the scripts' call stack where they are (up to depth
// frames), as lines to add to a trace.
func (e *scriptEnv) stackNow(depth int) string {
	var b, fb bytes.Buffer
	for _, f := range e.vm.CaptureStack(depth + 1) {
		fb.Reset()
		fb.WriteString(f.String())
		if bytes.HasSuffix(fb.Bytes(), []byte("(native)")) || bytes.HasPrefix(fb.Bytes(), []byte("interfaces:")) || bytes.Contains(fb.Bytes(), []byte(" (interfaces:")) {
			continue // ours, not the page's
		}
		b.WriteString("\n\tat ")
		b.Write(fb.Bytes())
	}
	return b.String()
}

func (z *Zero) traceNote(msg string) {
	if e := z.scriptsOn(); e != nil && e.trace {
		e.log("trace", msg)
	}
}

// describeHit is the element a pointer event hit, with how it's placed
// and what it's in: why it, and not what's under it.
func describeHit(n *dom.Node) string {
	s := describeNode(n)
	if c := style.Of(n); c != nil {
		s += fmt.Sprintf(" [position %s", c.Position)
		if !c.ZAuto {
			s += fmt.Sprintf(" z %d", c.ZIndex)
		}
		s += " pointer-events " + c.PointerEvents + "]"
	}
	var in []string
	for p := n.Parent; p != nil && p.Type == dom.ElementNode && len(in) < 4; p = p.Parent {
		d := p.Tag
		if id := p.ID(); id != "" {
			d += "#" + id
		}
		if cl := strings.Fields(p.Attr("class")); len(cl) > 0 {
			d += "." + strings.Join(cl[:min(2, len(cl))], ".")
		}
		in = append(in, d)
	}
	if len(in) > 0 {
		s += " in " + strings.Join(in, " < ")
	}
	return s
}

// describeNode is an element as a trace shows it: tag#id.class "text".
func describeNode(n *dom.Node) string {
	if n == nil {
		return "nothing"
	}
	if n.Type != dom.ElementNode {
		return n.Tag + "(" + fmt.Sprint(n.Type) + ")"
	}
	s := n.Tag
	if id := n.ID(); id != "" {
		s += "#" + id
	}
	if c := strings.Fields(n.Attr("class")); len(c) > 0 {
		s += "." + strings.Join(c[:min(3, len(c))], ".")
	}
	t := strings.Join(strings.Fields(n.TextContent()), " ")
	if r := []rune(t); len(r) > 30 {
		t = string(r[:30]) + "…"
	}
	if t != "" {
		s += fmt.Sprintf(" %q", t)
	}
	return s
}
