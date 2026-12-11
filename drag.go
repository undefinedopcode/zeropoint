package zeropoint

import (
	"math"
	"slices"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Dragging an app's own items: a Draggable element follows the pointer
// itself (Drag events: a timeline block moved in time, or resized by an
// edge), and a DragItem is carried to a DropTarget elsewhere in the window
// (a list row dropped onto a calendar), with a picture of it under the
// pointer. Both scroll the Scroll they're over when the pointer nears its
// edge, and Escape cancels either.

// DragItem makes an element (with an ID) one the user can carry to a
// DropTarget that takes kind: past the drag threshold, a faded copy of
// it follows the pointer, held where it was taken. Its own Drag events
// come as a Draggable's; DragEnd's Target says where it was dropped. A
// target hears DragOver as it passes and ItemDropped when it's let go.
// Kind and data are the app's: "task" and the task's id, say.
func (e *El) DragItem(kind, data string) *El {
	e.dragItem = &dragItem{kind: kind, data: data}
	return e
}

type dragItem struct{ kind, data string }

// DropTarget makes an element (with an ID) take DragItems of these kinds:
// it's ringed in the accent color while one is over it, and hears
// DragOver and ItemDropped.
func (e *El) DropTarget(kinds ...string) *El {
	e.dropItems = kinds
	return e
}

// DragStep makes a Draggable's DX and DY move in steps (logical pixels;
// 0 is free): a grid's cells, or quarter hours on a timeline.
func (e *El) DragStep(x, y float32) *El {
	e.dragStep = [2]float32{x, y}
	return e
}

// DragOver reports a DragItem over a DropTarget: X, Y is the pointer,
// in logical pixels from the target's top left (its content's, for a
// Scroll). Over is false when it leaves, or the drag's cancelled; a drop
// ends it with ItemDropped instead.
type DragOver struct {
	ID         string
	Kind, Data string
	X, Y       float32
	Over       bool
}

// ItemDropped reports a DragItem dropped on a DropTarget: Source is the
// item's ID, and X, Y where it was let go (as DragOver's).
type ItemDropped struct {
	ID, Source string
	Kind, Data string
	X, Y       float32
}

func (DragOver) isEvent()    {}
func (ItemDropped) isEvent() {}

// Autoscroll: within dragEdge (logical px) of a Scroll's edge, or past it,
// a drag scrolls it, faster the nearer (or further past).
const (
	dragEdge      = 36
	dragScrollMax = 2400 // logical px a second
)

// takesItem reports whether n is a DropTarget for kind.
func (n *node) takesItem(kind string) bool {
	return n.el.id != "" && slices.Contains(n.el.dropItems, kind)
}

// scrollOf is the innermost Scroll above n (or n's own), or nil.
func (w *Window) scrollOf(n *node) *node {
	path := pathTo(w.tree, n)
	for i := len(path) - 1; i >= 0; i-- {
		if p := path[i]; p.el.role == roleScroll {
			return p
		}
	}
	return nil
}

// scrollAt is the innermost Scroll under (x, y), physical px.
func (w *Window) scrollAt(x, y float32) *node {
	path := w.tree.hitPath(x, y, nil)
	for i := len(path) - 1; i >= 0; i-- {
		if p := path[i]; p.el.role == roleScroll && (p.contentH > p.viewH || p.contentW > p.viewW) {
			return p
		}
	}
	return nil
}

// startUserDrag notes what a drag needs once it's past the threshold:
// the source's Scroll, to follow its content, and where it was held.
func (w *Window) startUserDrag(d *dragState) {
	n := d.node
	sc := w.scale
	if s := w.scrollOf(n); s != nil && s != n {
		d.scroll, d.scrollX, d.scrollY = s, s.sx.to, s.sy.to
	}
	d.grabX, d.grabY = d.startX*sc-n.abs.X, d.startY*sc-n.abs.Y // where it was pressed
}

// dragDelta is how far a user drag has gone over its content (logical):
// the pointer, plus what its Scroll has scrolled since; stepped.
func (w *Window) dragDelta(d *dragState) (dx, dy float32) {
	dx, dy = w.ptrX-d.startX, w.ptrY-d.startY
	if s := d.scroll; s != nil && !s.gone() {
		dx += (s.sx.to - d.scrollX) / w.scale
		dy += (s.sy.to - d.scrollY) / w.scale
	}
	step := d.node.el.dragStep
	if step[0] > 0 {
		dx = float32(math.Round(float64(dx/step[0]))) * step[0]
	}
	if step[1] > 0 {
		dy = float32(math.Round(float64(dy/step[1]))) * step[1]
	}
	return dx, dy
}

// itemOver follows a DragItem: the target under the pointer, told as it
// enters, moves and leaves.
func (w *Window) itemOver(d *dragState) {
	it := d.node.el.dragItem
	if it == nil {
		return
	}
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	var t *node
	path := w.tree.hitPath(px, py, nil)
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] != d.node && path[i].takesItem(it.kind) {
			t = path[i]
			break
		}
	}
	if old := d.over; old != nil && old != t {
		w.emit(DragOver{ID: old.el.id, Kind: it.kind, Data: it.data})
	}
	if t != d.over {
		w.dropOver = t // ringed, as a drop from another app
		w.dirty = true
	}
	d.over = t
	if t != nil {
		x, y := w.itemAt(t)
		if x != d.overX || y != d.overY || !d.told {
			d.overX, d.overY, d.told = x, y, true
			w.emit(DragOver{ID: t.el.id, Kind: it.kind, Data: it.data, X: x, Y: y, Over: true})
		}
	} else {
		d.told = false
	}
}

// itemAt is the pointer over target t: logical, from its top left (its
// content's, scrolled).
func (w *Window) itemAt(t *node) (x, y float32) {
	sc := w.scale
	x, y = (w.ptrX*sc-t.abs.X)/sc, (w.ptrY*sc-t.abs.Y)/sc
	if t.el.role == roleScroll {
		x, y = x+t.sx.to/sc, y+t.sy.to/sc
	}
	return x, y
}

// itemEnd finishes a DragItem's drag: dropped on its target, or (when
// cancelled) its target told it's gone. The target's ID, if dropped.
func (w *Window) itemEnd(d *dragState, cancelled bool) string {
	it := d.node.el.dragItem
	t := d.over
	if w.dropOver != nil {
		w.dropOver = nil
		w.dirty = true
	}
	if it == nil || t == nil || t.gone() {
		return ""
	}
	if cancelled {
		w.emit(DragOver{ID: t.el.id, Kind: it.kind, Data: it.data})
		return ""
	}
	x, y := w.itemAt(t)
	w.emit(ItemDropped{ID: t.el.id, Source: d.node.el.id, Kind: it.kind, Data: it.data, X: x, Y: y})
	return t.el.id
}

// cancelDrag ends a user drag where it is, with nothing done (Escape).
func (w *Window) cancelDrag() bool {
	d := &w.drag
	if d.kind != dragUser || !d.started {
		return false
	}
	end := *d
	w.drag = dragState{}
	w.itemEnd(&end, true)
	w.emitDragEnd(&end, "", true)
	w.setPressed(nil)
	w.rehover()
	w.updateCursor()
	w.dirty = true
	return true
}

// dragTick scrolls the Scroll a user drag is near the edge of (its own,
// for a Draggable; the one under the pointer, for a DragItem), and moves
// the drag with what scrolls into view; paintFrame calls it.
func (w *Window) dragTick(now time.Time) {
	d := &w.drag
	if d.kind != dragUser || !d.started {
		d.tickAt = time.Time{}
		return
	}
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	v := d.scroll // a Draggable's own (none: nothing scrolls)
	if d.node.el.dragItem != nil {
		v = w.scrollAt(px, py)
	}
	if v == nil || v.gone() {
		d.tickAt = time.Time{}
		return
	}
	// How far into the edge (or past it), on each axis.
	edge := dragEdge * sc
	inside := d.node.el.dragItem != nil // a carried item scrolls only what it's over
	depth := func(p, lo, hi float32) float32 {
		switch {
		case p < lo+edge && (!inside || p >= lo):
			return p - (lo + edge)
		case p > hi-edge && (!inside || p <= hi):
			return p - (hi - edge)
		}
		return 0
	}
	ox, oy := depth(px, v.abs.X, v.abs.X+v.viewW), depth(py, v.abs.Y, v.abs.Y+v.viewH)
	if v.contentW <= v.viewW {
		ox = 0
	}
	if v.contentH <= v.viewH {
		oy = 0
	}
	if (ox == 0 && oy == 0) || !v.canScroll(ox, oy) {
		d.tickAt = time.Time{}
		return
	}
	if !d.tickAt.IsZero() {
		dt := float32(min(now.Sub(d.tickAt), 50*time.Millisecond).Seconds())
		speed := func(o float32) float32 {
			if o == 0 {
				return 0
			}
			s := min(dragScrollMax*sc, 120*sc+abs32(o)*12) * dt
			if o < 0 {
				return -s
			}
			return s
		}
		if v.scrollBy(speed(ox), speed(oy), sc, false, now) {
			w.dirty = true
			d.scrolled = true // told once the frame's laid out (dragScrolled)
		}
	}
	d.tickAt = now
	w.wakeBy(now.Add(16 * time.Millisecond))
}

// dragScrolled tells a drag what scrolled under it, once the frame's
// painted (where things are now).
func (w *Window) dragScrolled() {
	d := &w.drag
	if d.kind != dragUser || !d.started || !d.scrolled {
		return
	}
	d.scrolled = false
	w.emitDrag(d, DragMove)
	w.itemOver(d)
}

// paintDragItem draws a DragItem's picture under the pointer: the
// element again, faded, held where it was taken.
func (w *Window) paintDragItem(l *render.List, c *frameCtx) {
	d := &w.drag
	n := d.node
	if d.kind != dragUser || !d.started || n == nil || n.el.dragItem == nil || n.gone() {
		return
	}
	sc := c.scale
	lay := n.ln.Layout
	// Where its parent put it, to paint it again there…
	ox := n.abs.X - lay.X - n.tx.cur*sc - n.rdx.cur - n.fx.cur
	oy := n.abs.Y - lay.Y - n.ty.cur*sc - n.rdy.cur - n.fy.cur
	abs := n.abs
	m := l.Mark()
	c.ghost = true
	n.paint(l, c, ox, oy, 0.75)
	c.ghost = false
	n.abs = abs
	// …then moved to the pointer.
	l.TranslateSince(m, w.ptrX*sc-d.grabX-abs.X, w.ptrY*sc-d.grabY-abs.Y)
}
