package web

import (
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Long animation frames: a page's observers of "long-animation-frame"
// are told of the frames that took 50ms or more, from the start of the
// first task in one until it's painted (or, with nothing to paint, until
// the task ends), and which scripts took 5ms or more of it.

const (
	longFrame       = 50 * time.Millisecond
	longFrameScript = 5 * time.Millisecond
	longFrameGap    = 200 * time.Millisecond // from a task to the frame it's shown by
)

// frameNote is a realm's frame under way.
type frameNote struct {
	fn       js.Value // told of long ones
	open     bool
	inScript bool // a script is being timed (what it calls is its own)
	inTask   bool // a task is running (an event a script fires in one is its own)
	start    time.Time
	last     time.Time // its last task's end
	render   time.Time // the rendering's start: the animation frame callbacks
	layout   time.Time // the styling and layout's, before the paint
	block    time.Duration
	longest  time.Duration // of its tasks
	uiEvent  float64
	scripts  []any
}

// begin has the frame begun by at.
func (f *frameNote) begin(at time.Time) {
	if !f.open {
		*f = frameNote{fn: f.fn, open: true, inScript: f.inScript, inTask: f.inTask, start: at, last: at, uiEvent: f.uiEvent}
	}
}

// frameStep notes the frame's rendering begun, now: the animation frame
// callbacks, or (layout) the layout to paint it by.
func (e *scriptEnv) frameStep(layout bool) {
	f := &e.frame
	if !f.fn.IsObject() || e.closed {
		return
	}
	now := time.Now()
	if f.open && now.Sub(f.last) > longFrameGap {
		f.open = false // (it wasn't shown a while: not the frame's doing)
	}
	f.begin(now)
	f.last = now
	if layout {
		f.layout = now
	} else {
		f.render = now
	}
}

// frameTask notes a task over, that began at start: the frame's done
// unless something's to be painted.
func (e *scriptEnv) frameTask(start time.Time) {
	f := &e.frame
	d := time.Since(start)
	if !f.fn.IsObject() || e.closed {
		return
	}
	f.begin(start)
	f.last = start.Add(d)
	f.block += max(0, d-longFrame)
	f.longest = max(f.longest, d)
	if z := e.z; len(e.rafs) == 0 && (e.d == nil || e.d.needs.v.Load() == 0 && z.due(e.d, z.laid) == 0) {
		e.frameOver(false)
	}
}

// frameOver tells the page of the frame under way, if it was long.
func (e *scriptEnv) frameOver(painted bool) {
	f := &e.frame
	if !f.open {
		return
	}
	ui := f.uiEvent
	f.open, f.uiEvent = false, 0
	now := time.Now()
	d := now.Sub(f.start)
	if d < longFrame || e.closed || e.z.top().unseen {
		return
	}
	render, layout, paint, block := 0.0, 0.0, 0.0, f.block
	if painted {
		if f.layout.IsZero() {
			f.layout = f.last // (its tasks ran as it was being laid out)
		}
		if f.render.IsZero() {
			f.render = f.layout
		}
		// (the rendering counts with the longest of the tasks)
		if r := now.Sub(f.render); f.longest+r > longFrame {
			block += f.longest + r - max(f.longest, longFrame)
		}
		render, layout, paint = e.since(f.render), e.since(f.layout), e.since(now)
	}
	args := []any{e.since(f.start), ms(d), render, layout, ui, ms(block), paint, f.scripts}
	f.scripts = nil
	e.post(func() { e.call(f.fn, js.Undefined, e.value(args)) })
}

// ms is d in milliseconds, as coarse as a page's times.
func ms(d time.Duration) float64 { return float64(d.Microseconds()/100) / 10 }

// timeScript runs run, a script or a callback fn of one, noting it for
// the frame under way if it takes long: by what kind of thing, and which,
// it was run (invoker is only asked then).
func (e *scriptEnv) timeScript(kind string, invoker func() string, fn js.Value, run func()) {
	f := &e.frame
	if f.inScript || !f.fn.IsObject() {
		run()
		return
	}
	f.inScript = true
	t, work := time.Now(), e.engineWork.Load()
	defer func() {
		f.inScript = false
		d := time.Since(t)
		if d < longFrameScript {
			return
		}
		f.begin(t)
		url, name, pos := "", "", -1
		if o := fn.Object(); o != nil {
			url, name, pos = o.FunctionPlace()
			url = strings.TrimSuffix(url, " (inline)")
		}
		by := invoker()
		if strings.HasSuffix(kind, "-script") {
			url, pos = by, 0
		}
		f.scripts = append(f.scripts, []any{e.since(t), ms(d), kind, by, ms(time.Duration(e.engineWork.Load() - work)), url, name, pos})
	}()
	run()
}

// listenerName is a target's handler for events typ, as long animation
// frames name it: IMG#logo.onload.
func (e *scriptEnv) listenerName(t any, typ string) string {
	on := ".on" + typ
	switch t := t.(type) {
	case windowKey:
		return "DOMWindow" + on
	case *dom.Node:
		if t.Type != dom.ElementNode {
			return nodeName(t) + on
		}
		name := strings.ToUpper(t.Tag)
		if id := t.Attr("id"); id != "" {
			return name + "#" + id + on
		}
		if src := t.Attr("src"); src != "" {
			return name + `[src="` + src + `"]` + on
		}
		return name + on
	case *js.Object:
		name := t.Class()
		e.vm.Try(func() {
			if c := t.Get("constructor").Object(); c != nil {
				name = c.Get("name").String()
			}
		})
		return name + on
	}
	return "EventTarget" + on
}
