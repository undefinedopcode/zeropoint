package zeropoint

import (
	"slices"
	"time"
)

// Reordered reports an item of a Reorderable container dragged to a new
// place: the item's Key, its index before (From) and the index it should
// have (To). The app moves it and passes the new order back; the items
// settle into place from where they were dropped. An app that keeps the
// old order sees them slide back.
type Reordered struct {
	ID       string
	Key      string
	From, To int
}

func (Reordered) isEvent() {}

// Reorderable lets the user drag e's children (a Row's or Col's, each
// with a Key) to reorder them. A press works as usual until the pointer
// moves a few pixels; then the item follows the pointer along e's axis,
// the others make room, and the release sends Reordered (with e's ID) in
// place of a click.
func (e *El) Reorderable() *El { e.reorder = true; return e }

const reorderSettle = 160 * time.Millisecond

// reorderItem finds the Reorderable item under the hover path's target,
// and its container.
func (w *Window) reorderItem() (item, box *node) {
	p := w.hoverPath
	for i := len(p) - 1; i >= 1; i-- {
		if p[i-1].el.reorder && p[i].el.key != "" && p[i-1].el.id != "" {
			return p[i], p[i-1]
		}
	}
	return nil, nil
}

// maybeReorder arms a reorder drag for a left press, if it's on an item.
func (w *Window) maybeReorder() {
	if w.drag.kind != dragNone {
		return
	}
	if item, box := w.reorderItem(); item != nil {
		w.drag = dragState{kind: dragReorder, node: item, parent: box, startX: w.ptrX, startY: w.ptrY}
	}
}

// reorderSpan is an item's start and size along its container's axis,
// where it is laid out (without the drag offsets).
func reorderSpan(box, n *node) (float32, float32) {
	if box.style.Column {
		return n.abs.Y - n.rdyP, n.abs.H
	}
	return n.abs.X - n.rdxP, n.abs.W
}

func (n *node) reorderOff(box *node) *floatAnim {
	a := &n.rdx
	if box.style.Column {
		a = &n.rdy
	}
	if !a.init {
		a.jump(0) // so the first target animates
	}
	return a
}

// reorderMove follows the pointer during a reorder drag.
func (w *Window) reorderMove(d *dragState) {
	box, item := d.parent, d.node
	delta := w.ptrX - d.startX
	if box.style.Column {
		delta = w.ptrY - d.startY
	}
	if !d.started {
		if delta*delta < dragThreshold*dragThreshold {
			return
		}
		d.started = true
		item.lifted = true
		w.setPressed(nil) // no click when it's dropped
	}
	delta *= w.scale
	items := box.kids
	from := slices.Index(items, item)
	if from < 0 {
		return
	}
	// Keep the item within the container.
	start, size := reorderSpan(box, item)
	first, _ := reorderSpan(box, items[0])
	lastS, lastSz := reorderSpan(box, items[len(items)-1])
	delta = max(first-start, min(delta, lastS+lastSz-(start+size)))
	now := time.Now()
	item.reorderOff(box).jump(delta)
	to := reorderTarget(box, item, start+delta+size/2)
	step := size + reorderGap(box)
	for i, k := range items {
		if k == item {
			continue
		}
		var off float32
		switch {
		case from < to && i > from && i <= to:
			off = -step
		case to < from && i >= to && i < from:
			off = step
		}
		k.reorderOff(box).target(off, reorderSettle, now)
	}
	d.to = to
	w.dirty = true
}

// reorderTarget is the index the dragged item would take with its middle
// at mid: past every other item whose middle it has passed.
func reorderTarget(box, item *node, mid float32) int {
	to := 0
	for _, k := range box.kids {
		if k == item {
			continue
		}
		s, sz := reorderSpan(box, k)
		if s+sz/2 <= mid {
			to++
		}
	}
	return to
}

// reorderGap is the space between neighbouring items.
func reorderGap(box *node) float32 {
	if len(box.kids) < 2 {
		return 0
	}
	s0, sz0 := reorderSpan(box, box.kids[0])
	s1, _ := reorderSpan(box, box.kids[1])
	return max(0, s1-(s0+sz0))
}

// reorderEnd drops the item: it reports the move and remembers where
// every item is shown, so they can settle from there in the new order.
func (w *Window) reorderEnd(d dragState) bool {
	if !d.started {
		return true // a click
	}
	box, item := d.parent, d.node
	item.lifted = false
	from := slices.Index(box.kids, item)
	if from < 0 {
		return false
	}
	order := slices.Clone(box.kids)
	order = slices.Delete(order, from, from+1)
	order = slices.Insert(order, d.to, item)
	// The items' places in the new order, laid end to end.
	pos, _ := reorderSpan(box, box.kids[0])
	gap := reorderGap(box)
	box.settle = map[string]float32{}
	box.settleOrder = box.settleOrder[:0]
	for _, k := range order {
		s, sz := reorderSpan(box, k)
		shown := s + k.reorderOff(box).cur
		box.settle[k.el.key] = shown - pos
		box.settleOrder = append(box.settleOrder, k.el.key)
		pos += sz + gap
	}
	if d.to == from {
		box.settleItems(false)
		w.dirty = true
		return false
	}
	w.emit(Reordered{ID: box.el.id, Key: item.el.key, From: from, To: d.to})
	w.dirty = true
	return false
}

// syncReorder runs as a Reorderable container is reconciled after a drop:
// in the new order, the items settle from where they were dropped;
// otherwise they slide back.
func (n *node) syncReorder(e *El) {
	if n.settle == nil {
		return
	}
	same := len(e.kids) == len(n.settleOrder)
	for i := 0; same && i < len(e.kids); i++ {
		same = e.kids[i].key == n.settleOrder[i]
	}
	n.settleItems(same)
}

// settleItems animates the items' drag offsets away: from where they're
// shown in the new order (moved), or back to their places.
func (n *node) settleItems(moved bool) {
	now := time.Now()
	for _, k := range n.kids {
		off := k.reorderOff(n)
		if moved {
			off.jump(n.settle[k.el.key])
		}
		off.target(0, reorderSettle, now)
	}
	n.settle, n.settleOrder = nil, nil
}
