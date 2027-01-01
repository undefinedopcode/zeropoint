package web

import (
	"time"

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
		return t.pointer
	case "pointerup", "click", "contextmenu":
		return t.pointer
	case "pointercancel":
		t.pointer = 0
	case "keydown":
		t.keys = next()
		return t.keys
	case "keypress", "keyup":
		return t.keys
	}
	return 0
}

// timeEvent starts timing an event at n; the func ends it.
func (e *scriptEnv) timeEvent(n *dom.Node, typ string, cancelable bool) func() {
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
	id, start, began := t.interaction(typ), e.now(), time.Now()
	if e.frame.uiEvent == 0 {
		e.frame.uiEvent = start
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

// longTask tells the page of a task that began at start, if it was long.
func (e *scriptEnv) longTask(start time.Time) {
	if d := time.Since(start); d > 50*time.Millisecond && e.longFn.IsObject() && !e.closed {
		at := e.since(start)
		e.post(func() { e.call(e.longFn, js.Undefined, e.value(at), e.value(float64(d.Milliseconds()))) })
	}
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
