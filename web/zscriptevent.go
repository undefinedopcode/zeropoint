package web

import (
	"strings"

	"github.com/grafana/sobek"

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
	ts                   float64
	init                 map[string]any // its other fields: clientX, key, detail…
	kind                 string         // its interface: Event, MouseEvent…
	obj                  *sobek.Object
}

func newEvent(typ string, bubbles, cancelable bool) *jsEvent {
	return &jsEvent{typ: typ, bubbles: bubbles, cancelable: cancelable, trusted: true, kind: "Event"}
}

// eventSym holds an Event object's Go event.
var eventSym = sobek.NewSymbol("event")

// eventObj is ev as a JS object.
func (e *scriptEnv) eventObj(ev *jsEvent) *sobek.Object {
	if ev.obj != nil {
		return ev.obj
	}
	proto := e.protos[ev.kind]
	if proto == nil {
		proto = e.protos["Event"]
	}
	o := e.vm.CreateObject(proto)
	o.DefineDataPropertySymbol(eventSym, e.vm.ToValue(ev), sobek.FLAG_FALSE, sobek.FLAG_FALSE, sobek.FLAG_FALSE)
	o.Set("type", ev.typ)
	o.Set("bubbles", ev.bubbles)
	o.Set("cancelable", ev.cancelable)
	o.Set("isTrusted", ev.trusted)
	o.Set("timeStamp", ev.ts)
	o.Set("composed", false)
	for k, v := range ev.init {
		o.Set(k, v)
	}
	ev.obj = o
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
	}
	return sobek.Null()
}

// targetOf is what a JS value is as an event target.
func (e *scriptEnv) targetOf(v sobek.Value) any {
	if o, ok := v.(*sobek.Object); ok && o == e.window {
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
	var path []any
	switch t := target.(type) {
	case *dom.Node:
		for x := t; x != nil; x = x.Parent {
			path = append(path, x)
		}
		if t.Connected() && ev.typ != "load" {
			path = append(path, windowKey{})
		}
	default:
		path = []any{target}
	}
	ev.target, ev.dispatching = target, true
	ev.stop, ev.stopNow = false, false
	obj := e.eventObj(ev)
	for i := len(path) - 1; i > 0 && !ev.stop; i-- {
		ev.phase = 1
		e.invoke(path[i], ev, obj, 1)
	}
	if !ev.stop {
		ev.phase = 2
		e.invoke(path[0], ev, obj, 2)
	}
	if ev.bubbles {
		for i := 1; i < len(path) && !ev.stop; i++ {
			ev.phase = 3
			e.invoke(path[i], ev, obj, 3)
		}
	}
	ev.phase, ev.current, ev.dispatching = 0, nil, false
	return !ev.prevented
}

// fireOn fires a plain event of a type at a node.
func (e *scriptEnv) fireOn(n *dom.Node, typ string, bubbles bool) bool {
	return e.fire(n, newEvent(typ, bubbles, false))
}

// invoke calls t's listeners for ev in a phase (1 capturing, 2 at the
// target, 3 bubbling), then its on<type> handler.
func (e *scriptEnv) invoke(t any, ev *jsEvent, obj *sobek.Object, phase int) {
	ev.current = t
	this := e.targetValue(t)
	if o, ok := t.(*sobek.Object); ok {
		this = o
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
			e.call(l.fn, this, obj)
			if ev.stopNow {
				return
			}
		}
	}
	if phase == 1 {
		return
	}
	if h := e.handler(t, ev.typ); h != nil {
		r := e.call(h, this, obj)
		if b, ok := r.Export().(bool); ok && !b && ev.typ != "beforeunload" {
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
	src, ok := attrValue(n, "on"+typ)
	if !ok {
		return nil
	}
	var fn sobek.Value
	e.guard("an on"+typ+" attribute", func() (err error) {
		fn, err = e.vm.RunString("(function(event){\n" + src + "\n})")
		return
	})
	return fn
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

func (e *scriptEnv) addListener(t any, typ string, fn sobek.Value, capture, once bool) {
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
	e.listeners[t][typ] = append(e.listeners[t][typ], &listener{fn: fn, capture: capture, once: once})
	e.types[typ]++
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
	if e.types[typ] > 0 {
		return true
	}
	// The on<type> attributes in the page, found again when it changes.
	if e.attrTypes == nil || e.attrAt != [2]uint64{e.d.dom.Shape, e.onGen} {
		e.attrTypes, e.attrAt = map[string]bool{}, [2]uint64{e.d.dom.Shape, e.onGen}
		e.d.dom.Root.Walk(func(n *dom.Node) bool {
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
	get := func(o *sobek.Object, name string, f func(*jsEvent) any) {
		o.DefineAccessorProperty(name, vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
			if x := eventOf(c.This); x != nil {
				return vm.ToValue(f(x))
			}
			return sobek.Undefined()
		}), nil, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
	}
	get(ev, "target", func(x *jsEvent) any { return e.targetValue(x.target) })
	get(ev, "srcElement", func(x *jsEvent) any { return e.targetValue(x.target) })
	get(ev, "currentTarget", func(x *jsEvent) any {
		if o, ok := x.current.(*sobek.Object); ok {
			return o
		}
		return e.targetValue(x.current)
	})
	get(ev, "eventPhase", func(x *jsEvent) any { return x.phase })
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
		if x.cancelable {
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
		var out []any
		if n, ok := x.target.(*dom.Node); ok {
			for y := n; y != nil; y = y.Parent {
				out = append(out, e.wrap(y))
			}
			out = append(out, e.window)
		}
		return vm.NewArray(out...)
	})
	method(ev, "initEvent", func(x *jsEvent, c sobek.FunctionCall) sobek.Value {
		x.typ, x.bubbles, x.cancelable = c.Argument(0).String(), c.Argument(1).ToBoolean(), c.Argument(2).ToBoolean()
		if x.obj != nil {
			x.obj.Set("type", x.typ)
			x.obj.Set("bubbles", x.bubbles)
			x.obj.Set("cancelable", x.cancelable)
		}
		return sobek.Undefined()
	})
	ev.Set("NONE", 0)
	ev.Set("CAPTURING_PHASE", 1)
	ev.Set("AT_TARGET", 2)
	ev.Set("BUBBLING_PHASE", 3)
	// Constructors: new Event(type, {bubbles, cancelable, …}).
	ctor := func(kind string, parent *sobek.Object) {
		proto := ev
		if kind != "Event" {
			proto = vm.CreateObject(parent)
			e.protos[kind] = proto
		}
		var f *sobek.Object
		f = vm.ToValue(func(c sobek.ConstructorCall) *sobek.Object {
			x := &jsEvent{typ: c.Argument(0).String(), kind: kind}
			if init, ok := c.Argument(1).(*sobek.Object); ok {
				x.init = map[string]any{}
				for _, k := range init.Keys() {
					switch k {
					case "bubbles":
						x.bubbles = init.Get(k).ToBoolean()
					case "cancelable":
						x.cancelable = init.Get(k).ToBoolean()
					default:
						x.init[k] = init.Get(k)
					}
				}
			}
			if kind == "CustomEvent" {
				if x.init == nil || x.init["detail"] == nil {
					if x.init == nil {
						x.init = map[string]any{}
					}
					x.init["detail"] = sobek.Null()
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
		f.Set("prototype", proto)
		proto.DefineDataProperty("constructor", f, sobek.FLAG_TRUE, sobek.FLAG_TRUE, sobek.FLAG_FALSE)
		vm.GlobalObject().Set(kind, f)
	}
	ctor("Event", nil)
	for _, k := range []string{"CustomEvent", "UIEvent", "HashChangeEvent", "PopStateEvent", "ProgressEvent", "SubmitEvent", "ErrorEvent"} {
		ctor(k, ev)
	}
	ui := e.protos["UIEvent"]
	for _, k := range []string{"MouseEvent", "KeyboardEvent", "FocusEvent", "InputEvent", "WheelEvent", "PointerEvent"} {
		ctor(k, ui)
	}

	// EventTarget's methods, on what every target's prototype inherits.
	target.Set("addEventListener", func(c sobek.FunctionCall) sobek.Value {
		capture, once := listenerOpts(c.Argument(2))
		if t := e.targetOf(c.This); t != nil {
			e.addListener(t, c.Argument(0).String(), c.Argument(1), capture, once)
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
	// on<type> properties.
	for _, typ := range strings.Fields(`click dblclick mousedown mouseup mousemove mouseover mouseout mouseenter
		mouseleave contextmenu wheel keydown keyup keypress input change submit reset focus blur focusin
		focusout load error scroll resize abort select toggle readystatechange hashchange popstate
		pointerdown pointerup pointermove touchstart touchend touchmove animationend transitionend
		beforeunload unload pageshow pagehide message`) {
		typ := typ
		target.DefineAccessorProperty("on"+typ, vm.ToValue(func(c sobek.FunctionCall) sobek.Value {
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
			} else {
				e.handlers[t][typ] = sobek.Null()
			}
			return sobek.Undefined()
		}), sobek.FLAG_TRUE, sobek.FLAG_FALSE)
	}
}

// uiEvent fires an event the user made (a click, a key) at a node, with
// its fields; it reports whether the default action may go ahead.
func (e *scriptEnv) uiEvent(n *dom.Node, kind, typ string, bubbles, cancelable bool, init map[string]any) bool {
	if n == nil || !e.wants(typ) {
		return true
	}
	ev := &jsEvent{typ: typ, kind: kind, bubbles: bubbles, cancelable: cancelable, trusted: true, init: init}
	return e.fire(n, ev)
}
