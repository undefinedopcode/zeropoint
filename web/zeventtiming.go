package web

import (
	"time"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Event Timing and Long Tasks: how long the page took over the user's
// events, to the next paint, and its tasks of more than 50 ms.

// timedEvents are the events timed (not those that come in streams:
// moves, wheels).
var timedEvents = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range eventCountOrder {
		m[t] = true
	}
	return m
}()

// eventCountOrder is them in eventCounts' order.
var eventCountOrder = []string{"pointerdown", "touchend", "input", "keydown", "mouseleave", "mouseenter", "drop", "beforeinput", "pointerenter",
	"dragend", "pointercancel", "compositionupdate", "mousedown", "dragleave", "dragover", "mouseup", "pointerover", "lostpointercapture",
	"mouseover", "gotpointercapture", "dblclick", "keyup", "keypress", "pointerup", "compositionstart", "auxclick", "dragstart",
	"touchstart", "compositionend", "pointerout", "dragenter", "touchcancel", "click", "contextmenu", "mouseout", "pointerleave"}

// eventNote is an event timed, waiting for the paint after it.
type eventNote struct {
	typ             string
	start, from, to float64 // it happened; its listeners ran
	cancelable      bool
	target          *dom.Node
	id              int // its interaction's
}

// eventTiming is a page's event timing (scriptEnv).
type eventTiming struct {
	notes  []eventNote
	counts map[string]int
	fn     js.Value // told of them, once painted
	// interactions: the last's id, how many there were, and which keys
	// are down of which.
	id, pointer, count int
	keys               int
	// clicks: what the last press or key that may click is the interaction
	// of: a click it makes is that's, but not one that click passes on (a
	// label's, to its control).
	clicks int
}

// interaction is the id of the interaction an event's of (0: none): a
// press, its release and its click are one, as are a key's.
func (t *eventTiming) interaction(typ string) int {
	next := func() int {
		if t.id == 0 {
			t.id = 1000 + int(time.Now().UnixNano()%9000)
		}
		t.id += 7
		t.count++
		return t.id
	}
	switch typ {
	case "pointerdown":
		t.pointer = next()
		t.clicks = t.pointer
		return t.pointer
	case "click":
		id := t.clicks
		t.clicks = 0
		return id
	case "pointerup", "contextmenu":
		return t.pointer
	case "pointercancel":
		t.pointer = 0
	case "keydown":
		t.keys = next()
		t.clicks = t.keys
		return t.keys
	case "keypress", "keyup":
		return t.keys
	}
	return 0
}

// timeEvent starts timing an event at n, that came at start; the func ends it.
func (e *scriptEnv) timeEvent(n *dom.Node, typ string, cancelable bool, start float64, init map[string]any) func() {
	if e.frame.uiEvent == 0 && n != nil && e.worker == nil {
		e.frame.uiEvent = start
	}
	if !timedEvents[typ] || n == nil || e.worker != nil {
		return func() {}
	}
	t := &e.events
	if t.counts == nil {
		t.counts = map[string]int{}
	}
	t.counts[typ]++
	e.shifts.input(e, typ)
	e.paints.used(typ)
	id, began := t.interaction(typ), time.Now()
	// (what the page sees it was at: nothing, if it stayed in a shadow tree)
	if host := retarget(n, nil); host != n {
		if rel, ok := init["relatedTarget"].(*dom.Node); ok && rel != nil && retarget(rel, nil) == host {
			host = nil
		}
		n = host
	}
	return func() {
		if !e.frame.inTask {
			e.frameTask(began)
		}
		if e.closed || !t.fn.IsObject() {
			return
		}
		t.notes = append(t.notes, eventNote{typ, start, start, e.now(), cancelable, n, id})
		if len(t.notes) == 1 {
			// (nothing may need painting: it was done as they ran)
			e.waits.after(100*time.Millisecond, func() { e.post(func() { e.eventsPainted(false) }) })
		}
	}
}

// eventsPainted tells the page of the events timed since the last paint:
// this one shows what they did (or, painted false, there's none).
func (e *scriptEnv) eventsPainted(painted bool) {
	t := &e.events
	if painted {
		e.frameOver(true)
	}
	if len(t.notes) == 0 {
		return
	}
	at, list := e.now(), []any{}
	for _, n := range t.notes {
		end := n.to
		if painted {
			end = at
		}
		list = append(list, []any{n.typ, n.start, n.from, n.to, n.cancelable, e.wrap(n.target), n.id, end})
	}
	t.notes = nil
	tell := func() { e.call(t.fn, js.Undefined, e.value(list)) }
	if painted {
		e.post(tell) // (not in the midst of painting)
	} else {
		tell()
	}
}

// eventsPainted is the page's, as it's been painted.
func (z *Zero) eventsPainted() {
	if z.js != nil {
		z.js.eventsPainted(true)
		z.js.lookForPaint()
		z.js.lookForShifts()
	}
}

// longTask tells the page of a task of this window's that began at start, if
// it was long, and the other windows of the page's that wait for it too.
func (e *scriptEnv) longTask(start time.Time) {
	d := time.Since(start)
	if d <= 50*time.Millisecond || e.closed {
		return
	}
	var all func(z *Zero)
	all = func(z *Zero) {
		if o := z.js; o != nil && !o.closed && o.longFn.IsObject() {
			args := append([]any{o.since(start), float64(d.Milliseconds())}, o.longTaskOf(e)...)
			o.post(func() {
				vs := make([]js.Value, len(args))
				for i, a := range args {
					vs[i] = o.value(a)
				}
				o.call(o.longFn, js.Undefined, vs...)
			})
		}
		for _, f := range z.frames {
			if f.child != nil {
				all(f.child)
			}
		}
	}
	all(e.z.top())
}

// longTaskOf is what e's page is told of a long task of o's: whose it was,
// and the frame that's in, if it may know: its kind, address, id and name.
func (e *scriptEnv) longTaskOf(o *scriptEnv) []any {
	same := "cross-origin"
	if e.sameOrigin(o.z) {
		same = "same-origin"
	}
	frame := func(el *dom.Node) []any {
		src := el.Attr("src")
		if el.Is(atom.Object) {
			src = el.Attr("data")
		}
		return []any{el.Tag, src, el.Attr("id"), el.Attr("name")}
	}
	window := []any{"window", "", "", ""}
	if o == e {
		if h := e.z.host; h != nil && h.el != nil && e.sameOrigin(h.parent) {
			window = frame(h.el)
		}
		return append([]any{"self"}, window...)
	}
	for z := o.z; z.host != nil; z = z.host.parent {
		if z.host.parent == e.z && z.host.el != nil {
			return append([]any{same + "-descendant"}, frame(z.host.el)...)
		}
	}
	for z := e.z; z.host != nil; z = z.host.parent {
		if z.host.parent == o.z {
			return append([]any{same + "-ancestor"}, window...)
		}
	}
	if same == "cross-origin" {
		same += "-unreachable"
	} else if h := o.z.host; h != nil && h.el != nil {
		window = frame(h.el)
	}
	return append([]any{same}, window...)
}

// setupEventTiming gives the prelude eventTimings(f), longTasks(f),
// eventCount(type) and interactionCount().
func (e *scriptEnv) setupEventTiming(host *js.Object) {
	host.SetOperation("eventTimings", 0, func(c js.Call) js.Value { e.events.fn = c.Arg(0); return js.Undefined })
	host.SetOperation("longTasks", 0, func(c js.Call) js.Value { e.longFn = c.Arg(0); return js.Undefined })
	host.SetOperation("longFrames", 0, func(c js.Call) js.Value { e.frame.fn = c.Arg(0); return js.Undefined })
	host.SetOperation("eventCount", 0, func(c js.Call) js.Value { return js.Int(e.events.counts[c.Arg(0).String()]) })
	host.SetOperation("interactionCount", 0, func(js.Call) js.Value { return js.Int(e.events.count) })
	host.SetOperation("layoutShifts", 0, func(c js.Call) js.Value { e.shifts.fn = c.Arg(0); return js.Undefined })
	names := []any{}
	for _, t := range eventCountOrder {
		names = append(names, t)
	}
	host.Set("timedEvents", e.value(names))
}

// allPainted is eventsPainted for a page that's only laid out (Settle),
// and the frames in it: a frame's over.
func (z *Zero) allPainted() {
	z.eventsPainted()
	for _, f := range z.frames {
		if f.child != nil {
			f.child.allPainted()
		}
	}
}
