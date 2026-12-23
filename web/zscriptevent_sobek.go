//go:build sobek

package web

import (
	"bytes"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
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
	obj                  *sobek.Object
	objEnv               *scriptEnv                   // obj's runtime
	objs                 map[*scriptEnv]*sobek.Object // in other windows' runtimes
}

func newEvent(typ string, bubbles, cancelable bool) *jsEvent {
	return &jsEvent{typ: typ, bubbles: bubbles, cancelable: cancelable, trusted: true, kind: "Event"}
}

// transitionEvent is a pageshow or pagehide.
func transitionEvent(typ string) *jsEvent { return newEvent(typ, false, false) }

// eventSym holds an Event object's Go event.
var eventSym = sobek.NewPrivateSymbol("event")

// eventObj is ev as a JS object.
func (e *scriptEnv) eventObj(ev *jsEvent) *sobek.Object {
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
	o := e.vm.CreateObject(proto)
	o.DefineDataPropertySymbol(eventSym, e.vm.ToValue(ev), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	// isTrusted is the event's own ([LegacyUnforgeable]); the rest are
	// its interfaces' accessors. What the engine gave that no interface
	// of its kind has stays on the event itself.
	o.DefineAccessorProperty("isTrusted", e.isTrustedGet, nil, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
	if len(ev.init) > 0 {
		fs := kindFields(ev.kind)
		for k, v := range ev.init {
			if _, ok := fs[k]; !ok {
				o.Set(k, v)
			}
		}
	}
	if ev.obj == nil {
		ev.obj, ev.objEnv = o, e
	} else {
		if ev.objs == nil {
			ev.objs = map[*scriptEnv]*sobek.Object{}
		}
		ev.objs[e] = o
	}
	return o
}

// eventOf is the Go event of an Event object.
func eventOf(v sobek.Value) *jsEvent {
	o, ok := v.(*sobek.Object)
	if !ok {
		return nil
	}
	sv := o.GetSymbol(eventSym)
	if sv == nil {
		return nil
	}
	ev, _ := sv.Export().(*jsEvent)
	return ev
}

// targetValue is an event target as JS sees it.
func (e *scriptEnv) targetValue(t any) sobek.Value {
	switch t := t.(type) {
	case *dom.Node:
		return e.wrap(t)
	case windowKey:
		return e.window
	case *sobek.Object:
		return t // an XHR, a port, an IndexedDB request…
	}
	return sobek.Null()
}

// targetOf is what a JS value is as an event target.
func (e *scriptEnv) targetOf(v sobek.Value) any {
	if o, ok := v.(*sobek.Object); ok && o == e.window {
		return windowKey{}
	}
	// A bare addEventListener(…) (no receiver) is the window's, as in
	// browsers.
	if v == nil || sobek.IsUndefined(v) || sobek.IsNull(v) {
		return windowKey{}
	}
	if n := e.nodeOf(v); n != nil {
		return n
	}
	if o, ok := v.(*sobek.Object); ok {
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
func (e *scriptEnv) invoke(t any, ev *jsEvent, obj *sobek.Object, phase int) {
	ev.current = t
	if ev.trusted && ev.typ == "wheel" && len(e.listeners[t]["wheel"]) == 0 && !e.handles(t, "wheel") {
		// (what listens for the old name hears it by that)
		ev.typ = "mousewheel"
		defer func() { ev.typ = "wheel" }()
	}
	this := e.targetValue(t)
	if o, ok := t.(*sobek.Object); ok {
		this = o
	}
	// (the listeners as they were when the event got here: see
	// zscriptevent.go)
	// (looked up once: see zscriptevent.go)
	var h0 sobek.Value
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
			e.curEvent = obj // (window.event, while it runs)
			ev.passive = l.passive
			e.call(l.fn, this, obj)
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
	if p, ok := e.handlers[t][ev.typ]; ok && h0 != nil {
		h = p // (set since: the new one runs)
	}
	if h != nil && !sobek.IsNull(h) && !sobek.IsUndefined(h) {
		e.calls++
		prev := e.curEvent
		e.curEvent = obj
		r := e.call(h, this, obj)
		e.curEvent = prev
		if r != nil && r.StrictEquals(e.vm.ToValue(false)) && ev.typ != "beforeunload" { // (not Export: a window's graph is huge)
			if ev.cancelable {
				ev.prevented = true
			}
		}
	}
}

// handler is t's on<type> handler: the property set, else the attribute
// compiled.
func (e *scriptEnv) handler(t any, typ string) sobek.Value {
	if h, ok := e.handlers[t][typ]; ok {
		return h
	}
	n, ok := t.(*dom.Node)
	if !ok || n.Type != dom.ElementNode {
		if n != nil && n.Type == dom.DocumentNode {
			return nil
		}
		if _, isWin := t.(windowKey); isWin {
			// <body onload=…> is the window's.
			if b := e.d.dom.Body(); b != nil && isWindowEvent(typ) {
				return e.attrHandler(b, typ)
			}
		}
		return nil
	}
	if n.Is(bodyAtom) && isWindowEvent(typ) {
		return nil // the window has it
	}
	return e.attrHandler(n, typ)
}

// attrHandler compiles an on<type> attribute as a function.
func (e *scriptEnv) attrHandler(n *dom.Node, typ string) sobek.Value {
	if e.z.ownScriptsOff {
		return sobek.Undefined() // (a sandbox without allow-scripts)
	}
	src, ok := attrValue(n, "on"+typ)
	if !ok {
		return nil
	}
	if !e.cspAttrOK(n, src) {
		return nil
	}
	// (Compiled once: reading the property gives the same function each
	// time, till the attribute changes.)
	if c, ok := e.attrFns[n][typ]; ok && c.src == src {
		return c.fn
	}
	// Its names are looked up in the element, its form, then the
	// document, before the globals (so onchange="form.submit()" and
	// oninput="check(value)" work).
	scopes := []sobek.Value{e.wrap(e.d.dom.Root)}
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
	var fn sobek.Value
	e.guard("an on"+typ+" attribute", func() error {
		mk, err := e.vm.RunString(head + body)
		if err != nil {
			return err
		}
		call, _ := sobek.AssertFunction(mk)
		fn, err = call(sobek.Undefined(), scopes...)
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
	fn  sobek.Value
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

func (e *scriptEnv) addListener(t any, typ string, fn sobek.Value, capture, once, passive bool) {
	if fn == nil || sobek.IsNull(fn) || sobek.IsUndefined(fn) {
		return
	}
	if e.listeners[t] == nil {
		e.listeners[t] = map[string][]*listener{}
	}
	for _, l := range e.listeners[t][typ] {
		if l.fn.SameAs(fn) && l.capture == capture {
			return
		}
	}
	e.listeners[t][typ] = append(e.listeners[t][typ], &listener{fn: fn, capture: capture, once: once, passive: passive})
	e.types[typ]++
	e.noteTarget(t)
}

func (e *scriptEnv) removeListener(t any, typ string, fn sobek.Value, capture bool) {
	ls := e.listeners[t][typ]
	for i, l := range ls {
		if l.fn.SameAs(fn) && l.capture == capture {
			l.removed = true
			e.listeners[t][typ] = append(ls[:i:i], ls[i+1:]...)
			e.types[typ]--
			return
		}
	}
}

// listenerOpts reads addEventListener's third argument.
func listenerOpts(v sobek.Value) (capture, once bool) {
	if v == nil || sobek.IsUndefined(v) {
		return false, false
	}
	if o, ok := v.(*sobek.Object); ok {
		return o.Get("capture") != nil && o.Get("capture").ToBoolean(), o.Get("once") != nil && o.Get("once").ToBoolean()
	}
	return v.ToBoolean(), false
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
func (e *scriptEnv) setupEvents(target *sobek.Object) {
	vm := e.vm
	ev := vm.NewObject()
	e.protos["Event"] = ev
	e.isTrustedGet = vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		x := eventOf(c.This)
		if x == nil {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		return vm.ToValue(x.trusted)
	})
	get := func(o *sobek.Object, name string, f func(*jsEvent) any) {
		o.DefineAccessorProperty(name, vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			if x := eventOf(c.This); x != nil {
				return vm.ToValue(f(x))
			}
			return sobek.Undefined()
		}), nil, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
	}
	get(ev, "target", func(x *jsEvent) any { return e.targetValue(seenTarget(x)) })
	get(ev, "srcElement", func(x *jsEvent) any { return e.targetValue(seenTarget(x)) })
	get(ev, "currentTarget", func(x *jsEvent) any {
		if o, ok := x.current.(*sobek.Object); ok {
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
	ev.DefineAccessorProperty("cancelBubble", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		x := eventOf(c.This)
		return vm.ToValue(x != nil && x.stop)
	}), vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		if x := eventOf(c.This); x != nil && c.Argument(0).ToBoolean() {
			x.stop = true
		}
		return sobek.Undefined()
	}), sobek.FLAG_TRUE, sobek.FLAG_TRUE)
	get(ev, "defaultPrevented", func(x *jsEvent) any { return x.prevented })
	ev.DefineAccessorProperty("returnValue", vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		x := eventOf(c.This)
		return vm.ToValue(x == nil || !x.prevented)
	}), vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
		if x := eventOf(c.This); x != nil && !c.Argument(0).ToBoolean() && x.cancelable {
			x.prevented = true
		}
		return sobek.Undefined()
	}), sobek.FLAG_TRUE, sobek.FLAG_FALSE)
	method := func(o *sobek.Object, name string, f func(x *jsEvent, c sobek.FunctionCall) sobek.Value) {
		o.Set(name, func(c sobek.FunctionCall) sobek.Value {
			if x := eventOf(c.This); x != nil {
				return f(x, c)
			}
			return sobek.Undefined()
		})
	}
	method(ev, "preventDefault", func(x *jsEvent, _ sobek.FunctionCall) sobek.Value {
		if x.cancelable && !x.passive {
			x.prevented = true
		}
		return sobek.Undefined()
	})
	method(ev, "stopPropagation", func(x *jsEvent, _ sobek.FunctionCall) sobek.Value { x.stop = true; return sobek.Undefined() })
	method(ev, "stopImmediatePropagation", func(x *jsEvent, _ sobek.FunctionCall) sobek.Value {
		x.stop, x.stopNow = true, true
		return sobek.Undefined()
	})
	method(ev, "composedPath", func(x *jsEvent, _ sobek.FunctionCall) sobek.Value {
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
			if o, ok := p.(*sobek.Object); ok {
				out = append(out, o)
			} else {
				out = append(out, e.targetValue(p))
			}
		}
		return vm.NewArray(out...)
	})
	method(ev, "initEvent", func(x *jsEvent, c sobek.FunctionCall) sobek.Value {
		if !x.dispatching {
			x.typ, x.bubbles, x.cancelable = c.Argument(0).String(), c.Argument(1).ToBoolean(), c.Argument(2).ToBoolean()
		}
		return sobek.Undefined()
	})
	// Constructors: new Event(type, {bubbles, cancelable, …}).
	ctor := func(kind string, parent *sobek.Object) {
		proto := ev
		if kind != "Event" {
			proto = vm.CreateObject(parent)
			e.protos[kind] = proto
		}
		var f *sobek.Object
		f = vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object {
			if len(c.Arguments) == 0 {
				panic(vm.NewTypeError("Failed to construct '" + kind + "': 1 argument required, but only 0 present."))
			}
			x := &jsEvent{typ: c.Argument(0).String(), kind: kind, ts: e.now()}
			// The dictionary's members the kind has (WebIDL reads each,
			// inherited ones too, and ignores the rest).
			if init, ok := c.Argument(1).(*sobek.Object); ok {
				x.bubbles = init.Get("bubbles") != nil && init.Get("bubbles").ToBoolean()
				x.cancelable = init.Get("cancelable") != nil && init.Get("cancelable").ToBoolean()
				x.composed = init.Get("composed") != nil && init.Get("composed").ToBoolean()
				for k, fl := range kindFields(kind) {
					if v := init.Get(k); fl.init && v != nil && !sobek.IsUndefined(v) {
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
				if p, ok := c.NewTarget.Get("prototype").(*sobek.Object); ok {
					o.SetPrototype(p)
				}
			}
			return o
		}).(*sobek.Object)
		e.ifaceObject(kind, f, proto)
	}
	ctor("Event", nil)
	for i, k := range []string{"NONE", "CAPTURING_PHASE", "AT_TARGET", "BUBBLING_PHASE"} {
		for _, o := range []*sobek.Object{ev, vm.Get("Event").(*sobek.Object)} {
			o.DefineDataProperty(k, vm.ToValue(i), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_TRUE)
		}
	}
	e.setupEventKinds(ctor)

	// EventTarget's methods, on what every target's prototype inherits.
	target.Set("addEventListener", func(c sobek.FunctionCall) sobek.Value {
		capture, once := listenerOpts(c.Argument(2))
		if t := e.targetOf(c.This); t != nil {
			typ := c.Argument(0).String()
			passive := rootPassive(t, typ)
			if o, ok := c.Argument(2).(*sobek.Object); ok {
				if p := o.Get("passive"); p != nil && !sobek.IsUndefined(p) {
					passive = p.ToBoolean()
				}
			}
			e.addListener(t, typ, c.Argument(1), capture, once, passive)
		}
		return sobek.Undefined()
	})
	target.Set("removeEventListener", func(c sobek.FunctionCall) sobek.Value {
		capture, _ := listenerOpts(c.Argument(2))
		if t := e.targetOf(c.This); t != nil {
			e.removeListener(t, c.Argument(0).String(), c.Argument(1), capture)
		}
		return sobek.Undefined()
	})
	target.Set("dispatchEvent", func(c sobek.FunctionCall) sobek.Value {
		x := eventOf(c.Argument(0))
		t := e.targetOf(c.This)
		if x == nil || t == nil || x.dispatching {
			panic(vm.NewTypeError("not an event that can be dispatched"))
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
const globalHandlers = `abort animationcancel animationend animationiteration animationstart auxclick beforeinput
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
func (e *scriptEnv) handlerProps(proto *sobek.Object, types ...string) {
	vm := e.vm
	for _, list := range types {
		for _, typ := range strings.Fields(list) {
			typ := typ
			proto.DefineAccessorProperty("on"+typ, vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
				t := e.targetOf(c.This)
				if h, ok := e.handlers[t][typ]; ok {
					return h
				}
				if h := e.handler(t, typ); h != nil {
					return h
				}
				return sobek.Null()
			}), vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
				t := e.targetOf(c.This)
				if t == nil {
					return sobek.Undefined()
				}
				if e.handlers[t] == nil {
					e.handlers[t] = map[string]sobek.Value{}
				}
				v := c.Argument(0)
				if _, ok := sobek.AssertFunction(v); ok {
					if _, had := e.handlers[t][typ]; !had {
						e.types[typ]++
					}
					e.handlers[t][typ] = v
					e.noteTarget(t)
				} else {
					e.handlers[t][typ] = sobek.Null()
				}
				return sobek.Undefined()
			}), sobek.FLAG_TRUE, sobek.FLAG_TRUE)
		}
	}
}

// uiEvent fires an event the user made (a click, a key) at a node, with
// its fields; it reports whether the default action may go ahead.
func (e *scriptEnv) uiEvent(n *dom.Node, kind, typ string, bubbles, cancelable bool, init map[string]any) bool {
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
	e.vm.SetThrowHook(func(ex *sobek.Exception) {
		if e.tracing {
			return
		}
		e.tracing = true
		defer func() { e.tracing = false }()
		lines := strings.Split(strings.TrimSpace(ex.String()), "\n")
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
	for _, f := range e.vm.CaptureCallStack(depth+1, nil) {
		fb.Reset()
		f.Write(&fb)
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
