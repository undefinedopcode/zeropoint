package web

import (
	"slices"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// Layout Instability: a page is told (layout-shift entries) when what it
// shows moves by itself from one frame to the next, and whether the user
// had just done something (layout.Shifts says what's moved).

// shiftInput is how long after the user did something shifts are put down
// to it; shiftSources how many of what moved are told of.
const (
	shiftInput   = 500 * time.Millisecond
	shiftSources = 5
)

// shiftWatch is a page's watch for shifts (scriptEnv).
type shiftWatch struct {
	fn   js.Value // told of them
	was  layout.Shifts
	w, h float32 // the view's size
	// at is when the user last did something, and when that was for the
	// page (0: never); down whether a button's held.
	at   time.Time
	when float64
	down bool
}

// input notes an event of the user's.
func (s *shiftWatch) input(e *scriptEnv, typ string) {
	switch typ {
	case "pointerdown", "mousedown":
		s.down = true
	case "pointerup", "mouseup", "pointercancel":
		s.down = false
	case "keydown", "click":
	default:
		return
	}
	s.at, s.when = time.Now(), e.now()
}

// hold notes scroller c (nil: the page) scrolled by, across or down, to keep
// what shows where it was.
func (s *shiftWatch) hold(c *dom.Node, axis int, by float32) {
	if s.was.Held == nil {
		s.was.Held = map[*dom.Node][2]float32{}
	}
	at := s.was.Held[c]
	at[axis] += by
	s.was.Held[c] = at
}

// lookForShifts tells the page what shifted, now that a frame's painted.
func (e *scriptEnv) lookForShifts() {
	z, s := e.z, &e.shifts
	if !s.fn.IsObject() || e.closed || z.page == nil || z.cur != e.d {
		return
	}
	if s.w != z.page.W || s.h != z.page.H { // (the window's being resized: the user's doing)
		if s.w != 0 {
			s.at, s.when = time.Now(), e.now()
		}
		s.w, s.h = z.page.W, z.page.H
	}
	moved, score := s.was.Look(z.page, z.scrollX, z.scrollY)
	if score <= 0 {
		return
	}
	if s.down {
		s.at, s.when = time.Now(), e.now()
	}
	recent := !s.at.IsZero() && time.Since(s.at) < shiftInput
	// What to blame: the biggest, without those in others of them.
	var of []layout.Shift
	size := func(x layout.Shift) float64 { return layout.Cover(x.Was, x.Now) }
	for _, x := range moved {
		if slices.ContainsFunc(of, func(o layout.Shift) bool { return o.Holds(x) }) {
			continue
		}
		of = slices.DeleteFunc(of, func(o layout.Shift) bool { return x.Holds(o) })
		of = append(of, x)
		slices.SortStableFunc(of, func(a, b layout.Shift) int {
			switch p, q := size(a), size(b); {
			case p > q:
				return -1
			case p < q:
				return 1
			}
			return 0
		})
		of = of[:min(len(of), shiftSources)]
	}
	at, when := e.now(), s.when
	e.post(func() {
		list := []any{}
		for _, x := range of {
			row := []any{nil}
			if x.Node != nil {
				row[0] = e.wrap(x.Node)
			}
			for _, r := range [2][4]float32{x.Was, x.Now} {
				row = append(row, float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3]))
			}
			list = append(list, row)
		}
		e.call(s.fn, js.Undefined, e.value(at), e.value(score), e.value(recent), e.value(when), e.value(list))
	})
}
