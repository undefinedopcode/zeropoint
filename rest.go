package zeropoint

import "time"

// OnRest sends Rested{ID, On: true} once the pointer has been on e for
// after, and Rested{ID} once it's been off it for grace: for a sidebar
// that opens under it. It counts as on e while a button's held, and while
// a menu opened from in it is open. e needs an ID.
func (e *El) OnRest(after, grace time.Duration) *El {
	e.restAfter, e.restGrace = after, grace
	return e
}

// Rested is OnRest's.
type Rested struct {
	ID string
	On bool
}

func (Rested) isEvent() {}

// restState is the window's: the element the pointer's come to, and
// since when; and the one it's rested on, and when it left that.
type restState struct {
	pending string
	since   time.Time
	on      string
	grace   time.Duration
	leftAt  time.Time
}

// updateRest follows the pointer: called as it moves, and each frame.
func (w *Window) updateRest(now time.Time) {
	r := &w.rest
	var over *node
	for i := len(w.hoverPath) - 1; i >= 0 && over == nil; i-- {
		if n := w.hoverPath[i]; n.el.restAfter > 0 && n.el.id != "" {
			over = n
		}
	}
	if r.on != "" {
		n := w.byID(r.on)
		switch {
		case n != nil && (over == n || w.pressed != nil || menuOpenIn(n)):
			r.leftAt = time.Time{}
			return
		case n != nil && r.leftAt.IsZero():
			r.leftAt = now
			w.wakeBy(now.Add(r.grace))
			return
		case n != nil && now.Sub(r.leftAt) < r.grace:
			w.wakeBy(r.leftAt.Add(r.grace))
			return
		}
		w.emit(Rested{ID: r.on})
		*r = restState{}
	}
	if over == nil || w.pressed != nil {
		r.pending = ""
		return
	}
	if over.el.id != r.pending {
		r.pending, r.since = over.el.id, now
	}
	if due := r.since.Add(over.el.restAfter); now.Before(due) {
		w.wakeBy(due)
		return
	}
	*r = restState{on: over.el.id, grace: over.el.restGrace}
	w.hideTooltip()
	w.emit(Rested{ID: r.on, On: true})
}

// menuOpenIn says whether a popover or menu of something in n is open.
func menuOpenIn(n *node) bool {
	if n.ctxOpen || n.el.popover != nil && n.el.popOpen {
		return true
	}
	for _, k := range n.kids {
		if menuOpenIn(k) {
			return true
		}
	}
	return false
}
