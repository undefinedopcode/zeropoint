package web

// View transitions' share of the page (what the prelude's
// startViewTransition asks for): the root's :active-view-transition state
// and the transition's types, the old state captured (the frame recorded
// at the next rendering opportunity, kept), shown in place of the page
// while the update runs, then faded out over the new one: the default
// cross-fade of the root.

import (
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// vtState is a view transition's frames.
type vtState struct {
	want    bool        // capture the next frame recorded
	held    bool        // the old state is shown (the update runs)
	fading  bool        // it fades out
	old     render.List // the old state
	atlas   int         // the glyph atlas's generation old's glyphs are in
	start   time.Time   // when it began to fade (zero: at the next frame)
	dur     time.Duration
	started bool // anything captured
}

// vtSet puts root in (or takes it out of) an active view transition, with
// types (newline-separated).
func (e *scriptEnv) vtSet(root *dom.Node, on bool, types string) {
	if root != nil {
		root.SetStateReach(dom.ActiveViewTransition, on, false, false, false, false, true)
	}
	var ts []string
	if on && types != "" {
		ts = strings.Split(types, "\n")
	}
	e.d.dom.ViewTransitionTypes = ts
	e.z.restyled()
}

// vtCapture asks for the old state: the next frame.
func (e *scriptEnv) vtCapture() {
	e.z.vt = vtState{want: true}
	e.z.redraw()
}

// vtAnimate fades the old state out over ms milliseconds.
func (e *scriptEnv) vtAnimate(ms float64) {
	v := &e.z.vt
	if !v.started {
		*v = vtState{}
		return
	}
	v.held, v.fading, v.start, v.dur = false, true, time.Time{}, time.Duration(ms*float64(time.Millisecond))
	e.z.redraw()
}

// vtEnd ends the transition's frames.
func (e *scriptEnv) vtEnd() {
	e.z.vt = vtState{}
	e.z.redraw()
}

// vtFrame takes f's part in a view transition: f is the old state
// captured, or has the old state over it (held, or fading).
func (z *Zero) vtFrame(f *pageFrame, now time.Time) {
	v := &z.vt
	switch {
	case v.want:
		v.old.Reset()
		v.old.Append(&f.list, 0, 0)
		v.atlas, v.want, v.held, v.started = f.atlas, false, true, true
		return
	case !v.held && !v.fading:
		return
	case v.atlas != f.atlas:
		*v = vtState{} // (its glyphs are gone)
		return
	}
	op := float32(1)
	if v.fading {
		if v.start.IsZero() {
			v.start = now
		}
		t := float32(now.Sub(v.start)) / float32(max(v.dur, time.Millisecond))
		if t >= 1 {
			*v = vtState{}
			return
		}
		op = 1 - ease(t)
		f.animate = true
	}
	l := &f.list
	if op >= 1 {
		l.Append(&v.old, 0, 0)
		return
	}
	ly := l.BeginLayer(render.Rect{})
	m := l.Mark()
	l.Append(&v.old, 0, 0)
	l.Layers[ly].Rect = l.Bounds(m)
	l.EndLayer(ly, op)
}

// ease is CSS's ease timing function, near enough (a smoothstep).
func ease(t float32) float32 { return t * t * (3 - 2*t) }
