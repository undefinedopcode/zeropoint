package web

import (
	"bytes"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"math"
	"slices"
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
	ranges               []*dom.Range // the target ranges a page gave it
	typ                  string
	bubbles, cancelable  bool
	target, current      any // *dom.Node or windowKey
	phase                int
	prevented            bool
	stop, stopNow        bool
	dispatching, trusted bool
	passive              bool     // in a passive listener
	composed             bool     // crosses shadow roots
	path                 []any    // while dispatching: what it goes to
	steps                []evStep // and how it's seen there, a node's
	at                   int      // where on it it is
	parents              []any    // an IndexedDB request's: its transaction, its connection
	ts                   float64
	init                 map[string]any   // its other fields: clientX, key, detail…
	coalesced            []map[string]any // a pointermove's moves (getCoalescedEvents), or
	coalescedEvs         []*jsEvent       // as events, once asked for
	hide                 bool             // its listener's in a shadow tree: window.event isn't it
	uninit               bool             // createEvent's, not initialized yet
	kind                 string           // its interface: Event, MouseEvent…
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
	var steps []evStep
	switch t := target.(type) {
	case *dom.Node:
		if path, steps = e.eventPath(t, ev); path == nil {
			return !ev.prevented // (its relatedTarget's in the same place, seen from there)
		}
	default:
		path = append([]any{target}, ev.parents...)
	}

	ev.target, ev.dispatching, ev.path, ev.steps, ev.at = target, true, path, steps, 0
	if _, ok := target.(windowKey); ok && ev.trusted && e.d != nil && e.d.dom != nil {
		switch ev.typ {
		case "load", "pageshow", "pagehide", "beforeunload", "unload":
			ev.target = e.d.dom.Root // (the page's, told at its window)
		}
	}
	if n, ok := target.(*dom.Node); ok {
		e.smilHeard(n, ev.typ)
	}
	obj := e.eventObj(ev)
	// (what was in a shadow tree when it set out, wherever listeners put it)
	var shaded map[any]bool
	for _, p := range path {
		if n, ok := p.(*dom.Node); ok && n.RootOf().IsShadowRoot() {
			if shaded == nil {
				shaded = map[any]bool{}
			}
			shaded[p] = true
		}
	}
	at := func(i int, capture bool) {
		t := path[i]
		ev.at = i
		switch {
		case i == 0 || i < len(steps) && steps[i].target != steps[i-1].target:
			ev.phase = 2
		case capture:
			ev.phase = 1
		case !ev.bubbles:
			return
		case (ev.typ == "submit" || ev.typ == "reset") && isForm(t):
			ev.stop = true // (another form's stays inside it, as Blink has it)
			return
		default:
			ev.phase = 3
		}
		ev.hide = shaded[t]
		e.invoke(t, ev, obj, capture)
		if !ev.stopNow {
			e.invokeGuests(t, ev, obj, capture)
		}
	}
	// (one that ends in a shadow tree says nothing of what was in it
	// afterwards)
	hidden := false
	if k := len(steps) - 1; k >= 0 {
		hidden = steps[k].target.RootOf().IsShadowRoot() || steps[k].related != nil && steps[k].related.RootOf().IsShadowRoot()
	}
	for i := len(path) - 1; i >= 0 && !ev.stop; i-- {
		at(i, true)
	}
	for i := 0; i < len(path) && !ev.stop; i++ {
		at(i, false)
	}
	ev.phase, ev.current, ev.dispatching, ev.path = 0, nil, false, nil
	ev.stop, ev.stopNow = false, false
	// Afterwards they're as the last to be told saw them.
	if k := len(steps) - 1; k >= 0 {
		_, rel := ev.init["relatedTarget"]
		if ev.target = steps[k].target; hidden {
			ev.target = nil
		}
		switch {
		case !rel:
		case hidden:
			ev.init["relatedTarget"] = nil
		case steps[k].related != nil:
			ev.init["relatedTarget"] = any(steps[k].related)
		}
	}
	ev.steps = nil
	if sourced[ev.kind] {
		if n := e.initNode(ev, "source"); n != nil {
			ev.init["source"] = any(retarget(n, nil))
		}
	}
	return !ev.prevented
}

func isForm(t any) bool {
	n, ok := t.(*dom.Node)
	return ok && n.Is(atom.Form) && n.Namespace == ""
}

// sourced are the kinds of event whose source is an element, given to each
// listener as what stands for it in its tree.
var sourced = map[string]bool{"CommandEvent": true, "ToggleEvent": true, "InterestEvent": true}

// relatedNode is ev's relatedTarget, if that's a node.
func (e *scriptEnv) relatedNode(ev *jsEvent) *dom.Node { return e.initNode(ev, "relatedTarget") }

// initNode is a member of ev's that's a node, if it is.
func (e *scriptEnv) initNode(ev *jsEvent, name string) *dom.Node {
	switch v := ev.init[name].(type) {
	case *dom.Node:
		return v
	case js.Value:
		return e.nodeOf(v)
	}
	return nil
}

// evStep is a step of an event's path: what its target and relatedTarget
// are there, and whether it's a closed shadow root, or a slot in a tree of
// one that what's before it is assigned to.
type evStep struct {
	target, related  *dom.Node
	closed, slotShut bool
}

// eventPath is what an event at node t goes to, in order from t; nil if it
// goes nowhere, being about something t stands for (moving about inside a
// shadow tree isn't seen outside it).
func (e *scriptEnv) eventPath(t *dom.Node, ev *jsEvent) (path []any, steps []evStep) {
	rel, about := e.relatedNode(ev), true
	if rel == nil { // (what's done for something is its tree's business)
		if ev.kind == "SubmitEvent" {
			rel, about = e.initNode(ev, "submitter"), false
		} else if sourced[ev.kind] {
			rel, about = e.initNode(ev, "source"), false
		}
	}
	see := func(x *dom.Node) *dom.Node {
		if rel == nil {
			return nil
		}
		return retarget(rel, x)
	}
	if about && rel != nil && rel != t && see(t) == t {
		return nil, nil
	}
	shut := func(x *dom.Node) bool { return x.IsShadowRoot() && x.ShadowInfo().Mode == "closed" }
	root, seen := t.RootOf(), t
	add := func(x *dom.Node, slotted bool) {
		path = append(path, x)
		steps = append(steps, evStep{target: seen, related: see(x), closed: shut(x), slotShut: slotted && shut(x.RootOf())})
	}
	add(t, false)
	for x := t; ; {
		slot := dom.AssignedSlot(x)
		if x = eventParent(x, root, ev.composed); x == nil {
			break
		}
		if !inShadowIncluding(seen.RootOf(), x) {
			if x == see(x) {
				break
			}
			seen = x
		}
		add(x, slot != nil)
	}
	if last := path[len(path)-1].(*dom.Node); last.Type == dom.DocumentNode && ev.typ != "load" {
		path = append(path, windowKey{})
		steps = append(steps, evStep{target: seen, related: see(last)})
	}
	return path, steps
}

// composedPath is the part of its path what's hearing it now may know of: not
// what's in closed shadow trees that isn't in.
func (x *jsEvent) composedPath() []any {
	if len(x.steps) == 0 {
		return x.path
	}
	from, to := x.at, x.at+1
	take := map[int]bool{x.at: true}
	level, most := 0, 0
	for i := x.at - 1; i >= 0; i-- { // (levels from where it is now)
		if x.steps[i].closed {
			level++
		}
		if level <= most {
			take[i], from = true, i
		}
		if x.steps[i].slotShut {
			level--
			most = min(most, level)
		}
	}
	level, most = 0, 0
	for i := x.at + 1; i < len(x.path); i++ {
		if x.steps[i].slotShut {
			level++
		}
		if level <= most {
			take[i], to = true, i+1
		}
		if x.steps[i].closed {
			level--
			most = min(most, level)
		}
	}
	var out []any
	for i := from; i < to; i++ {
		if take[i] {
			out = append(out, x.path[i])
		}
	}
	return out
}

// reinit is what initEvent and its kin do besides.
func (x *jsEvent) reinit() {
	x.uninit, x.prevented, x.trusted, x.stop, x.stopNow, x.target = false, false, false, false, false, nil
}

// composedTypes are the UA's events that cross shadow boundaries.
var composedTypes = map[string]bool{
	"click": true, "dblclick": true, "auxclick": true, "contextmenu": true, "mousedown": true, "mouseup": true,
	"mousemove": true, "mouseover": true, "mouseout": true, "pointerdown": true, "pointerup": true,
	"pointermove": true, "pointerover": true, "pointerout": true, "pointercancel": true, "gotpointercapture": true, "lostpointercapture": true, "wheel": true,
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
	if ev.dispatching && ev.at < len(ev.steps) {
		return ev.steps[ev.at].target
	}
	return t
}

// fireOn fires a plain event of a type at a node.
func (e *scriptEnv) fireOn(n *dom.Node, typ string, bubbles bool) bool {
	return e.fire(n, newEvent(typ, bubbles, false))
}

// invoke calls t's listeners for ev (the capturing ones or the others),
// its on<type> handler among the latter, where it was first set.
func (e *scriptEnv) invoke(t any, ev *jsEvent, obj *js.Object, capture bool) {
	ev.current = t
	if old := prefixed[ev.typ]; old != "" && ev.trusted && len(e.listeners[t][ev.typ]) == 0 && !e.handled(t, ev.typ) {
		// (what listens for the old name hears it by that)
		typ := ev.typ
		ev.typ = old
		defer func() { ev.typ = typ }()
	}
	on := ev.typ // (its handler's name)
	if strings.HasPrefix(on, "webkit") {
		on = prefixedHandlers[on]
	}
	switch ev.typ {
	case "beginEvent", "endEvent", "repeatEvent": // (an SVG animation's)
		on = strings.TrimSuffix(ev.typ, "Event")
	case "begin", "end", "repeat":
		if n, ok := t.(*dom.Node); ok && n.IsAnimation() {
			on = "" // (onbegin is beginEvent's)
		}
	}
	if ev.trusted && ev.typ == "wheel" && len(e.listeners[t]["wheel"]) == 0 && !e.handles(t, "wheel") {
		// (what listens for the old name hears it by that)
		ev.typ, on = "mousewheel", "mousewheel"
		defer func() { ev.typ = "wheel" }()
	}
	this := e.targetValue(t)
	if o, ok := t.(*js.Object); ok {
		this = o.Value()
	}
	// (window.event, while each runs: not what's in a shadow tree)
	cur := obj.Value()
	if ev.hide {
		cur = js.Undefined
	}
	call := func(fn js.Value, args ...js.Value) js.Value {
		// (in its own window: that one's window.event, and errors)
		x := e.ownerOf(fn)
		if n, ok := t.(*dom.Node); ok && n.Type == dom.ElementNode && e.windowGone(n) || e.closed {
			return js.Undefined
		}
		x.calls++
		prev := x.curEvent
		x.curEvent = cur
		defer func() { x.curEvent = prev }()
		var out js.Value
		x.timeScript("event-listener", func() string { return x.listenerName(t, on) }, fn, func() { out = x.call(fn, this, args...) })
		e.vm.Checkpoint()
		return out
	}
	// (the listeners as they were when the event got here: a handler
	// set by one of them, or by a promise one settled, waits for the
	// next event)
	// (an attribute's compiled only as its turn comes)
	due, at := !capture && e.handled(t, on), 0
	if due {
		var ok bool
		if at, ok = e.handlerSeq[t][on]; !ok {
			if _, isWin := t.(windowKey); isWin {
				at = math.MaxInt // (its body's attribute: parsed after most)
			}
		}
	}
	handle := func() {
		due = false
		h := e.handler(t, on)
		if !h.IsFunction() || e.deaf(t, ev, h) {
			return
		}
		if _, isWin := t.(windowKey); isWin && ev.typ == "error" && ev.kind == "ErrorEvent" {
			// (onerror's own way: true cancels)
			r := call(h, obj.Get("message"), obj.Get("filename"), obj.Get("lineno"), obj.Get("colno"), obj.Get("error"))
			if b, ok := r.AsBool(); ok && b && ev.cancelable {
				ev.prevented = true
			}
			return
		}
		r := call(h, obj.Value())
		// (a handler returning false cancels; not Export: what it returns
		// may be a window, whose graph Export would walk)
		if _, isWin := t.(windowKey); isWin && ev.kind == "BeforeUnloadEvent" && ev.typ == "beforeunload" {
			x := e.ownerOf(h)
			prev := x.curEvent
			x.curEvent = cur // (still, as what it gave is made words)
			defer func() { x.curEvent = prev }()
			e.unloadSaid(ev, obj, r)
			return
		}
		if b, ok := r.AsBool(); ok && !b && ev.typ != "beforeunload" && ev.cancelable {
			ev.prevented = true
		}
	}
	if ls := e.listeners[t][ev.typ]; len(ls) > 0 {
		for _, l := range append([]*listener(nil), ls...) {
			if l.capture != capture {
				continue
			}
			if due && l.seq > at {
				handle()
				if ev.stopNow {
					return
				}
			}
			if l.removed || e.deaf(t, ev, l.fn) {
				continue
			}
			if l.once {
				e.removeListener(t, ev.typ, l.fn, l.capture)
			}
			ev.passive = l.passive
			call(l.fn, obj.Value())
			ev.passive = false
			if ev.stopNow {
				return
			}
		}
	}
	if due {
		handle()
	}
}

// prefixed are the old names trusted events have where only those are
// listened for; prefixedHandlers, those names' on<type>s.
var (
	prefixed = map[string]string{"animationstart": "webkitAnimationStart", "animationend": "webkitAnimationEnd",
		"animationiteration": "webkitAnimationIteration", "transitionend": "webkitTransitionEnd"}
	prefixedHandlers = map[string]string{"webkitAnimationStart": "webkitanimationstart", "webkitAnimationEnd": "webkitanimationend",
		"webkitAnimationIteration": "webkitanimationiteration", "webkitTransitionEnd": "webkittransitionend"}
)

// deaf says whether fn, listening at t for ev, isn't to hear it: its
// window, or that of the document t's in, has gone (a frame that was taken
// out, or is at another page). Listeners before it may have moved t.
func (e *scriptEnv) deaf(t any, ev *jsEvent, fn js.Value) bool {
	if e.worker != nil {
		return false
	}
	if ev.trusted {
		switch ev.typ {
		case "beforeunload", "pagehide", "unload", "visibilitychange":
			return false // (its going)
		}
	}
	if n, ok := t.(*dom.Node); ok && e.docGone(n.Doc()) || !ok && e.adrift() {
		return true
	}
	return e.lapsed(fn)
}

// lapsed says whether fn is another window's that's gone (a frame that
// was taken out): no browser runs it any more.
func (e *scriptEnv) lapsed(fn js.Value) bool {
	if o := fn.Object(); o != nil {
		if e.vm.RealmOver(o) {
			return true
		}
		if r, ok := e.vm.RealmOf(o); ok && r != e.vm {
			x := e.agent.envs[r.Realm()]
			return x == nil || x.worker == nil && x.z.host != nil && x.gone()
		}
	}
	return false
}

// adrift says whether e's window is a frame's that's gone, or is about to
// be: one it's in is at another page (whose layout has it closed).
func (e *scriptEnv) adrift() bool {
	if e.z.host == nil {
		return false
	}
	for z := e.z; z.host != nil; z = z.host.parent {
		if d := z.host.el.Doc(); d != nil && d.Gone {
			return true
		}
	}
	return e.gone()
}

// docGone says whether d had a window that's gone.
func (e *scriptEnv) docGone(d *dom.Document) bool {
	if d == nil || d.Gone {
		return d != nil
	}
	if d == e.d.dom {
		return e.adrift()
	}
	for _, x := range e.agent.envs {
		if x.d != nil && x.d.dom == d {
			return x.adrift()
		}
	}
	return false
}

// listensIn is where what's heard at t through e's window is kept: e, or
// once that's gone the window of the document t's in.
func (e *scriptEnv) listensIn(t any) *scriptEnv {
	if n, ok := t.(*dom.Node); ok && e.closed && e.worker == nil {
		if o := e.docOwner(n.Doc()); o != nil {
			return o
		}
	}
	return e
}

// handOver gives what listens through e's window, which is gone, at nodes
// in other windows' documents to those: it goes on hearing.
func (e *scriptEnv) handOver() {
	for _, o := range e.agent.envs {
		if o == e || o.d == nil || !slices.Contains(o.guests, e) {
			continue
		}
		for t, all := range e.listeners {
			if n, ok := t.(*dom.Node); !ok || n.Doc() != o.d.dom {
				continue
			}
			if o.listeners[t] == nil {
				o.listeners[t] = map[string][]*listener{}
			}
			for typ, ls := range all {
				for _, l := range ls {
					l.seq = o.nextSeq()
					o.types[typ]++
				}
				o.listeners[t][typ] = append(o.listeners[t][typ], ls...)
				o.viewWatch(typ)
			}
			o.noteTarget(t)
			delete(e.listeners, t)
		}
		for t, all := range e.handlers {
			if n, ok := t.(*dom.Node); !ok || n.Doc() != o.d.dom {
				continue
			}
			for typ, h := range all {
				if _, had := o.handlers[t][typ]; !had {
					o.setHandler(t, typ, h)
				}
			}
			delete(e.handlers, t)
		}
	}
}

// windowGone says whether n is in a document whose window is gone: a
// removed iframe's. (Not one that never had a window.)
func (e *scriptEnv) windowGone(n *dom.Node) bool {
	d := n.Doc()
	if d == nil || d.Gone {
		return d != nil
	}
	z := e.z
	if d != e.d.dom {
		if o := e.docOwner(d); o != nil {
			z = o.z
		}
	}
	return z.host != nil && !z.host.el.Connected()
}

// ownerOf is the runtime of the window fn was made in: e's, if that's not
// known.
func (e *scriptEnv) ownerOf(fn js.Value) *scriptEnv {
	if o := fn.Object(); o != nil && e.worker == nil && len(e.agent.envs) > 1 {
		if r, ok := e.vm.RealmOf(o); ok && r != e.vm {
			if x := e.agent.envs[r.Realm()]; x != nil && !x.closed {
				return x
			}
		}
	}
	return e
}

// windowBody says whether n is a <body> or <frameset>, whose handlers for
// windowsEvents are its window's.
func windowBody(n *dom.Node, typ string) bool {
	return n != nil && n.Type == dom.ElementNode && (n.Is(bodyAtom) || n.Is(atom.Frameset)) && isWindowEvent(typ)
}

// bodyOf is document.body: the first <body> or <frameset>.
func bodyOf(d *dom.Document) *dom.Node {
	if h := d.DocumentElement(); h != nil && h.Is(atom.Html) && h.Namespace == "" {
		for c := h.FirstChild; c != nil; c = c.Next {
			if c.Is(bodyAtom) || c.Is(atom.Frameset) {
				return c
			}
		}
	}
	return nil
}

// winOf is the window of the document n is in, nil if that has none (one
// DOMParser made, a template's).
func (e *scriptEnv) winOf(n *dom.Node) *scriptEnv {
	d := n.Doc()
	if d == nil || d == e.d.dom {
		return e
	}
	return e.docOwner(d)
}

// setHandler sets t's on<type> handler to v, an object or null.
func (e *scriptEnv) setHandler(t any, typ string, v js.Value) {
	if e.handlers[t] == nil {
		e.handlers[t] = map[string]js.Value{}
	}
	if _, isWin := t.(windowKey); isWin && e.worker == nil {
		if bodyOf(e.d.dom) == nil {
			if e.preBody == nil {
				e.preBody = map[string]bool{}
			}
			e.preBody[typ] = true
		} else {
			delete(e.preBody, typ)
		}
	}
	if v.Object() == nil {
		e.handlers[t][typ] = js.Null
		delete(e.handlerSeq[t], typ)
		return
	}
	if !e.handled(t, typ) {
		e.placeHandler(t, typ)
	}
	if _, had := e.handlers[t][typ]; !had {
		e.types[typ]++
		e.viewWatch(typ)
	}
	e.handlers[t][typ] = v
	e.noteTarget(t)
}

// handled says whether t has an on<type> handler (one that compiles or
// not).
func (e *scriptEnv) handled(t any, typ string) bool {
	if h, ok := e.handlers[t][typ]; ok {
		return !h.IsNull()
	}
	if _, isWin := t.(windowKey); isWin {
		if e.worker != nil {
			return false
		}
		b := bodyOf(e.d.dom)
		return e.winAttrs[typ] != nil || b != nil && isWindowEvent(typ) && b.HasAttr("on"+typ)
	}
	n, ok := t.(*dom.Node)
	return ok && n.Type == dom.ElementNode && n.HasAttr("on"+typ)
}

// placeHandler puts t's on<type> handler after the listeners it has.
func (e *scriptEnv) placeHandler(t any, typ string) {
	if e.handlerSeq == nil {
		e.handlerSeq = map[any]map[string]int{}
	}
	if e.handlerSeq[t] == nil {
		e.handlerSeq[t] = map[string]int{}
	}
	e.seq++
	e.handlerSeq[t][typ] = e.seq
}

// handlerAttr is told an on<type> attribute was set or removed: what it
// says is the handler now, whatever a property said.
func (e *scriptEnv) handlerAttr(n *dom.Node, typ string, had bool) {
	var t any = n
	has := n.HasAttr("on" + typ)
	if windowBody(n, typ) {
		o := e.winOf(n)
		if o == nil {
			return
		}
		e, t = o, windowKey{}
		if e.winAttrs == nil {
			e.winAttrs = map[string]*dom.Node{}
		}
		if h, ok := e.handlers[t][typ]; ok && h.IsNull() || !ok && !had && e.winAttrs[typ] == nil {
			e.placeHandler(t, typ)
		}
		if has {
			e.winAttrs[typ] = n
		} else {
			delete(e.winAttrs, typ)
		}
		delete(e.preBody, typ)
	} else if h, ok := e.handlers[t][typ]; has && (ok && h.IsNull() || !ok && !had) {
		e.placeHandler(t, typ)
	}
	if !has {
		delete(e.handlerSeq[t], typ)
	}
	for _, x := range e.agent.envs {
		if _, isWin := t.(windowKey); !isWin || x == e {
			delete(x.handlers[t], typ)
		}
		delete(x.attrFns[n], typ)
	}
}

// handler is t's on<type> handler: the property set, else the attribute
// compiled (null if it doesn't compile; undefined if there's neither).
func (e *scriptEnv) handler(t any, typ string) js.Value {
	h, ok := e.handlers[t][typ]
	n, isNode := t.(*dom.Node)
	if !isNode {
		if _, isWin := t.(windowKey); isWin && e.worker == nil && isWindowEvent(typ) {
			// <body onload=…> is the window's.
			b, pre := e.winAttrs[typ], false
			if b == nil {
				b, pre = bodyOf(e.d.dom), e.preBody[typ]
			}
			if b != nil && b.HasAttr("on"+typ) && (!ok || pre) {
				if ok { // (parsed since the property was set)
					delete(e.handlers[t], typ)
					delete(e.preBody, typ)
				}
				return e.attrHandler(b, typ)
			}
		}
		if ok {
			return h
		}
		return js.Undefined
	}
	if ok {
		return h
	}
	if n.Type != dom.ElementNode || windowBody(n, typ) {
		return js.Undefined
	}
	return e.attrHandler(n, typ)
}

// attrHandler compiles an on<type> attribute as a function.
func (e *scriptEnv) attrHandler(n *dom.Node, typ string) js.Value {
	if e.z.ownScriptsOff.Load() {
		return js.Undefined // (a sandbox without allow-scripts)
	}
	src, ok := attrValue(n, "on"+typ)
	if !ok {
		return js.Undefined
	}
	win := e.winOf(n)
	if typ == "readystatechange" || typ == "visibilitychange" {
		return js.Undefined // (the document's alone)
	}
	if win != nil && win != e && !win.closed {
		return win.attrHandler(n, typ) // (a function of its document's window)
	}
	if e.inTemplate(n) || win == nil || win.z.host != nil && win.gone() {
		return js.Undefined // (no script runs in a document with no window)
	}
	if !e.handlerOK(n, "on"+typ, src) {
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
	params := "event"
	if typ == "error" && windowBody(n, typ) {
		params = "event, source, lineno, colno, error" // (the window's)
	}
	body += "with($zpE)return function on" + typ + "(" + params + ") {\n" + src + "\n}})"
	if e.attrFns == nil {
		e.attrFns = map[*dom.Node]map[string]attrFn{}
	}
	if e.attrFns[n] == nil {
		e.attrFns[n] = map[string]attrFn{}
	}
	fn := js.Null
	e.attrFns[n][typ] = attrFn{src, fn} // (it not compiling is told once)
	e.guard("an on"+typ+" attribute", func() error {
		p, err := e.vm.CompileHandler("", head+body)
		if err != nil {
			return err
		}
		mk, err := e.vm.RunProgram(p)
		if err != nil {
			return err
		}
		call, _ := assertFunction(mk)
		fn, err = call(js.Undefined, scopes...)
		if err == nil {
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
	return n.FormOwner()
}

func attrValue(n *dom.Node, name string) (string, bool) {
	for _, a := range n.Attrs {
		if a.Name == name && (a.NS == "" || strings.Contains(name, ":")) {
			return a.Value, true
		}
	}
	return "", false
}

func isWindowEvent(typ string) bool {
	return windowTypes[typ]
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
	e.listeners[t][typ] = append(e.listeners[t][typ], &listener{fn: fn, capture: capture, once: once, passive: passive, seq: e.nextSeq()})
	e.types[typ]++
	e.viewWatch(typ)
	e.noteTarget(t)
}

func (e *scriptEnv) nextSeq() int { e.seq++; return e.seq }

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
	if old := prefixed[typ]; old != "" && (e.wants(old) || e.wants(prefixedHandlers[old])) {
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
	this := func(c js.Call) *jsEvent {
		x := eventOf(c.This)
		if x == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		return x
	}
	get := func(o *js.Object, name string, f func(*jsEvent) any) {
		o.DefineAccessor(name, vm.ToValue(func(c js.Call) js.Value {
			return vm.ToValue(f(this(c)))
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
		return vm.ToValue(this(c).stop)
	}).Object(), vm.ToValue(func(c js.Call) js.Value {
		if x := this(c); c.Arg(0).Truthy() {
			x.stop = true
		}
		return js.Undefined
	}).Object(), js.Enumerable|js.Configurable)
	get(ev, "defaultPrevented", func(x *jsEvent) any { return x.prevented })
	ev.DefineAccessor("returnValue", vm.ToValue(func(c js.Call) js.Value {
		return vm.ToValue(!this(c).prevented)
	}).Object(), vm.ToValue(func(c js.Call) js.Value {
		if x := this(c); !c.Arg(0).Truthy() && x.cancelable && !x.passive {
			x.prevented = true
		}
		return js.Undefined
	}).Object(), js.Configurable)
	method := func(o *js.Object, name string, f func(x *jsEvent, c js.Call) js.Value) {
		o.Set(name, vm.ToValue(func(c js.Call) js.Value {
			return f(this(c), c)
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
		var out []any
		for _, p := range x.composedPath() {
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
			x.reinit()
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
			if k := neededFields[kind]; k != "" {
				if len(c.Args) < 2 {
					panic(vm.TypeError("Failed to construct '" + kind + "': 2 arguments required, but only 1 present."))
				}
				if o := c.Arg(1).Object(); o == nil || o.Get(k).IsUndefined() {
					panic(vm.TypeError("Failed to construct '" + kind + "': Failed to read the '" + k + "' property from '" + kind + "Init': Required member is undefined."))
				} else if o.Get(k).Object() == nil {
					panic(vm.TypeError("Failed to construct '" + kind + "': Failed to read the '" + k + "' property from '" + kind + "Init': Failed to convert value to 'FormData'."))
				}
			}
			// The dictionary's members the kind has (WebIDL reads each,
			// inherited ones too, and ignores the rest).
			if init := c.Arg(1).Object(); init != nil {
				x.bubbles = init.Get("bubbles").Truthy()
				x.cancelable = init.Get("cancelable").Truthy()
				x.composed = init.Get("composed").Truthy()
				var list []js.Value
				switch kind {
				case "InputEvent":
					if list = e.listInit(kind, "targetRanges", "StaticRange", init); list != nil {
						x.ranges = e.rangesOf(list)
						list = nil
					}
				case "TextFormatUpdateEvent":
					list = e.listInit(kind, "textFormats", "TextFormat", init)
				}
				if list != nil {
					x.init = map[string]any{targetsKey: list}
				}
				if kind == "PointerEvent" {
					x.init = map[string]any{}
					for k, name := range map[string]string{coalescedKey: "coalescedEvents", predictedKey: "predictedEvents"} {
						if l := e.listInit(kind, name, kind, init); l != nil {
							x.init[k] = l
						}
					}
				}
				for _, fl := range dictFields(kind) {
					k := fl.name
					if v := init.Get(k); !v.IsUndefined() {
						if t := typedFields[k]; t != "" && !v.IsNull() && !e.takes(t, v) {
							panic(vm.TypeError("Failed to construct '" + kind + "': Failed to read the '" + k + "' property from '" + fl.of + "Init': Failed to convert value to '" + t + "'."))
						}
						if x.init == nil {
							x.init = map[string]any{}
						}
						if k == "dataTransfer" || k == "clipboardData" {
							if v.IsNull() {
								continue
							}
							if e.fileHooks != nil && !e.fileHook("isTransfer", v).Truthy() {
								panic(vm.TypeError("Failed to construct '" + kind + "': Failed to read the '" + k + "' property from '" + fl.of + "Init': Failed to convert value to 'DataTransfer'."))
							}
						}
						if k == "source" && sourced[kind] {
							n := e.nodeOf(v)
							if n == nil && !v.IsNull() || n != nil && n.Type != dom.ElementNode {
								panic(vm.TypeError("Failed to construct '" + kind + "': Failed to read the 'source' property from '" + fl.of + "Init': Failed to convert value to 'Element'."))
							}
						}
						x.init[k] = coerce(fl, v)
						if f, ok := x.init[k].(float64); ok && fl.of == "MouseEvent" && kind != "PointerEvent" {
							if k == "button" {
								if f == -1 {
									x.init[k] = 0.0
								}
							}
						}
						if f, ok := x.init[k].(float64); ok && finite[k] && (math.IsNaN(f) || math.IsInf(f, 0)) {
							panic(vm.TypeError("Failed to construct '" + kind + "': Failed to read the '" + k + "' property from '" + fl.of + "Init': The provided " + map[bool]string{true: "float", false: "double"}[singles[k]] + " value is non-finite."))
						} else if ok && singles[k] {
							x.init[k] = float64(float32(f))
						}
					}
				}
			}
			if kind == "PointerEvent" {
				tiltPen(x.init)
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
					if sig == nil || e.agent.privs["abort"] == nil || !sig.GetProperty(e.agent.privs["abort"].Value(), sv).Truthy() {
						panic(vm.TypeError("Failed to execute 'addEventListener' on 'EventTarget': Failed to read the 'signal' property from 'AddEventListenerOptions': Failed to convert value to 'AbortSignal'."))
					}
					if sig.Get("aborted").Truthy() {
						return js.Undefined
					}
					if !fn.IsNull() && !fn.IsUndefined() {
						// (aborted, it's taken out)
						e.call(e.onAbortFn, js.Undefined, sv, vm.ToValue(func() { e.listensIn(t).removeListener(t, typ, fn, capture) }))
					}
				}
			}
			passive := rootPassive(t, typ)
			if o := c.Arg(2).Object(); o != nil {
				if p := o.Get("passive"); !p.IsUndefined() {
					passive = p.Truthy()
				}
			}
			e.listensIn(t).addListener(t, typ, fn, capture, once, passive)
		}
		return js.Undefined
	})
	target.SetOperation("removeEventListener", 0, func(c js.Call) js.Value {
		capture, _ := listenerOpts(c.Arg(2))
		if t := e.targetOf(c.This); t != nil {
			e.listensIn(t).removeListener(t, c.Arg(0).String(), c.Arg(1), capture)
		}
		return js.Undefined
	})
	target.SetOperation("dispatchEvent", 0, func(c js.Call) js.Value {
		x := eventOf(c.Arg(0))
		t := e.targetOf(c.This)
		if x == nil || t == nil {
			panic(vm.TypeError("parameter 1 is not of type 'Event'."))
		}
		if x.uninit {
			panic(e.domErr("InvalidStateError", "The event provided is uninitialized."))
		}
		if x.dispatching {
			panic(e.domErr("InvalidStateError", "The event is already being dispatched."))
		}
		// (the browser's own events come through here too, from the
		// engine's scripts: those are trusted)
		x.trusted = vm.CalledByBuiltin()
		n, ok := t.(*dom.Node)
		if ok && x.typ == "click" && (x.kind == "MouseEvent" || x.kind == "PointerEvent") && (x.bubbles && n.Type != dom.DocumentNode || n.Type == dom.ElementNode && activates(n)) {
			// (a script's own click does what a click does)
			if o := e.winOf(n); o != nil && !o.gone() {
				on := pathOf(n)
				if !x.bubbles {
					on = on.alone()
				}
				ok, done := o.z.clickThen(on, func() bool { return e.fire(t, x) })
				if ok && !done {
					o.z.activate(on, false, nil)
				}
				return vm.ToValue(ok)
			}
		}
		return vm.ToValue(e.fire(t, x))
	})
	// The on<type> properties are the interfaces' that have them
	// (handlerProps).

}

// globalHandlers are GlobalEventHandlers' and WindowEventHandlers'
// events: HTMLElement, SVGElement, Document and Window have on<type>
// properties for them (Window's own and the body's too).
const globalHandlers = `abort animationcancel animationend animationiteration animationstart auxclick beforeinput beforematch
	beforetoggle blur cancel canplay canplaythrough change click close command contextlost contextmenu contextrestored
	cuechange dblclick drag dragend dragenter dragleave dragover dragstart drop durationchange emptied
	ended error focus formdata gotpointercapture input invalid keydown keypress keyup load loadeddata
	loadedmetadata loadstart lostpointercapture mousedown mouseenter mouseleave mousemove mouseout mouseover
	mouseup mousewheel pause play playing pointercancel pointerdown pointerenter pointerleave pointermove pointerout
	pointerover pointerrawupdate pointerup progress ratechange reset resize scroll scrollend scrollsnapchange scrollsnapchanging
	securitypolicyviolation
	seeked seeking select selectionchange selectstart slotchange stalled submit suspend timeupdate toggle
	transitioncancel transitionend transitionrun transitionstart volumechange waiting webkitanimationend
	webkitanimationiteration webkitanimationstart webkittransitionend wheel`

// windowTypes is bodyHandlers, as a set.
var windowTypes = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields(bodyHandlers) {
		m[t] = true
	}
	return m
}()

// bodyHandlers are the events <body>'s and <frameset>'s on<type>s are the
// window's for.
const bodyHandlers = `blur error focus load resize scroll afterprint beforeprint beforeunload hashchange languagechange
	message messageerror offline online pagehide pageshow popstate rejectionhandled storage unhandledrejection unload
	gamepadconnected gamepaddisconnected`

// elementHandlers are DocumentAndElementEventHandlers' (not windows').
const elementHandlers = "copy cut paste"

// oldElementHandlers are the ones on Element itself.
const oldElementHandlers = `beforecopy beforecut beforepaste search fullscreenchange fullscreenerror webkitfullscreenchange
	webkitfullscreenerror`

// windowHandlers are WindowEventHandlers' (window's, and the body's).
const windowHandlers = `afterprint beforeprint beforeunload hashchange languagechange message messageerror offline
	online pagehide pagereveal pageshow pageswap popstate rejectionhandled storage unhandledrejection unload`

// handlerProps gives proto on<type> properties for types (fields-
// separated): a function set is the handler, called with the target's
// listeners; anything else clears it.
func (e *scriptEnv) handlerProps(proto *js.Object, types ...string) {
	vm := e.vm
	global := proto == vm.Global()
	var anyone []*js.Object
	defer func() { vm.TakeAnyReceiver(anyone...) }()
	for _, list := range types {
		for _, typ := range strings.Fields(list) {
			if typ == "pointerrawupdate" && !e.secureContext() {
				continue
			}
			typ := typ
			// ([LegacyLenientThis]: these do nothing for another's receiver,
			// where the others throw)
			lenient := typ == "mouseenter" || typ == "mouseleave" || typ == "readystatechange" && proto == e.protos["Document"]
			refused := func(c js.Call) bool {
				if global && (!lenient || c.This.IsUndefined() || c.This.IsNull() || js.IsWindow(c.This)) || js.IsPlatform(c.This) && !global {
					return false
				}
				if !lenient {
					panic(vm.TypeError("Illegal invocation"))
				}
				return true
			}
			get, set := vm.ToValue(func(c js.Call) js.Value {
				if refused(c) {
					return js.Undefined
				}
				t, e := e.handlerTarget(c.This, typ)
				if t == nil {
					return js.Null
				}
				if h := e.listensIn(t).handler(t, typ); !h.IsUndefined() {
					return h
				}
				return js.Null
			}).Object(), vm.NewFunction("set on"+typ, 1, func(c js.Call) js.Value {
				if refused(c) {
					return js.Undefined
				}
				if t, e := e.handlerTarget(c.This, typ); t != nil {
					e.listensIn(t).setHandler(t, typ, c.Arg(0))
				}
				return js.Undefined
			})
			proto.DefineAccessor("on"+typ, get, set, js.Enumerable|js.Configurable)
			if global && lenient {
				anyone = append(anyone, get, set)
			}
		}
	}
}

// uiEvent fires an event the user made (a click, a key) at a node, with
// its fields; it reports whether the default action may go ahead.
func (e *scriptEnv) uiEvent(n *dom.Node, kind, typ string, bubbles, cancelable bool, init map[string]any) bool {
	at := e.now()
	defer e.timeEvent(n, typ, cancelable, at, init)()
	traced := e.trace && n != nil && tracedEvents[typ]
	if n == nil || !e.wants(typ) {
		if traced {
			e.log("trace", typ+" on "+describeNode(n)+": nothing listens for "+typ)
		}
		return true
	}
	switch kind {
	case "MouseEvent", "PointerEvent", "WheelEvent", "KeyboardEvent", "FocusEvent", "CompositionEvent", "TextEvent":
		if init == nil {
			init = map[string]any{}
		}
		init["view"] = e.window.Value()
	}
	ev := &jsEvent{typ: typ, kind: kind, bubbles: bubbles, cancelable: cancelable, composed: kind == "SubmitEvent", trusted: true, init: init, ts: at}
	if ms, ok := init[coalescedKey].([]map[string]any); ok {
		ev.coalesced = ms
		delete(init, coalescedKey)
	}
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

// handlerTarget is what this's on<type> is the handler of, and whose
// runtime has it: a <body>'s may be its window's (nil if it has none).
func (e *scriptEnv) handlerTarget(this js.Value, typ string) (any, *scriptEnv) {
	t := e.targetOf(this)
	if n, ok := t.(*dom.Node); ok && windowBody(n, typ) {
		if o := e.winOf(n); o != nil {
			return windowKey{}, o
		}
		return nil, e
	}
	return t, e
}
