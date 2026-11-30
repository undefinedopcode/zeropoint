package zeropoint

import (
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// A terminal's scrollbar: an overlay thumb over the padding box's edge,
// shown while there's history to scroll to and the view has just moved
// (not just followed output),
// or the pointer is near it, or it's held. Dragging it, or pressing the
// track, scrolls the history.

// TermScroll is where the view is in the history, in rows: Total of them
// (history and screen), the view's first row at Offset, Len rows shown.
// On the alternate screen Total is Len: no history.
type TermScroll struct {
	Total, Offset, Len int
}

// TermBar is where a terminal's scrollbar goes.
type TermBar uint8

const (
	TermBarRight TermBar = iota
	TermBarLeft
	TermBarHidden
)

// Scrollbar puts a terminal's scrollbar on the left or right (the
// default), or hides it.
func (e *El) Scrollbar(b TermBar) *El {
	e.termBar = b
	return e
}

const (
	termBarShow = time.Second // after the view moves
	termBarNear = 18          // logical px from the edge that shows it
)

// paintTermBar lays out and draws the scrollbar along box.
func (n *node) paintTermBar(l *render.List, c *frameCtx, box render.Rect, op float32) {
	ts := n.term
	ts.thumb, ts.track = render.Rect{}, render.Rect{}
	sb := ts.screen.Scroll
	if n.el.termBar == TermBarHidden || sb.Total <= sb.Len || sb.Len <= 0 {
		n.barAlpha.jump(0)
		return
	}
	sc := c.scale
	// Output following the bottom doesn't count as moving, or a busy
	// terminal would keep it showing.
	bottom := sb.Offset >= sb.Total-sb.Len
	if sb.Offset != ts.barOffset {
		if !bottom || ts.barAway {
			ts.barMoved = c.now
		}
		ts.barOffset = sb.Offset
	}
	ts.barAway = !bottom
	w := scrollbarWidth * sc
	x := box.X + box.W - w - scrollbarInset*sc
	if n.el.termBar == TermBarLeft {
		x = box.X + scrollbarInset*sc
	}
	ts.track = render.Rect{X: x, Y: box.Y + scrollbarInset*sc, W: w, H: box.H - 2*scrollbarInset*sc}
	length := max(thumbMin*sc, ts.track.H*float32(sb.Len)/float32(sb.Total))
	pos := float32(sb.Offset) / float32(sb.Total-sb.Len) * (ts.track.H - length)
	ts.thumb = render.Rect{X: x, Y: ts.track.Y + pos, W: w, H: length}

	show := float32(0)
	if n.barHeld || n.hovered && ts.barNear(c.win) || c.now.Sub(ts.barMoved) < termBarShow {
		show = 1
	}
	if c.win != nil && show == 1 && !n.barHeld {
		c.win.wakeBy(ts.barMoved.Add(termBarShow))
	}
	n.barAlpha.target(show, 200*time.Millisecond, c.now)
	if n.barAlpha.step(c.now) {
		c.wantFrame = true
	}
	a := n.barAlpha.cur
	if a <= 0.001 {
		return
	}
	col := c.theme.TextDim.WithAlpha(0.45)
	if n.barHeld {
		col = c.theme.TextDim.WithAlpha(0.75)
	}
	r := 3 * sc
	l.AddQuad(render.Quad{Rect: ts.thumb, Radii: render.Radii{r, r, r, r}, Fill: col.r(), Opacity: op * a})
}

// barNear reports whether the pointer is near the scrollbar's edge.
func (ts *termState) barNear(w *Window) bool {
	if w == nil || ts.track.Empty() {
		return false
	}
	px, py := w.ptrX*w.scale, w.ptrY*w.scale
	near := termBarNear * w.scale
	return py >= ts.track.Y-near && py < ts.track.Y+ts.track.H+near &&
		px >= ts.track.X-near && px < ts.track.X+ts.track.W+near
}

// termBarPress starts dragging the thumb if the press is on the track (a
// press off the thumb jumps it there first); it reports whether it was.
func (w *Window) termBarPress(n *node) bool {
	ts := n.term
	if ts == nil || ts.track.Empty() || n.barAlpha.cur < 0.1 {
		return false
	}
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	t := ts.track
	if px < t.X-2*sc || px >= t.X+t.W+2*sc || py < t.Y || py >= t.Y+t.H {
		return false
	}
	sb := ts.screen.Scroll
	ts.barSent = sb.Offset
	start := sb.Offset
	if py < ts.thumb.Y || py >= ts.thumb.Y+ts.thumb.H {
		// Centre the thumb on the press.
		start = ts.barRowAt(py - ts.thumb.H/2)
		ts.eng.Scroll(start - ts.barSent)
		ts.barSent = start
	}
	w.drag = dragState{kind: dragTermBar, node: n, startY: w.ptrY, to: start}
	n.barHeld = true
	w.dirty = true
	return true
}

// barRowAt is the offset that puts the thumb's top at y.
func (ts *termState) barRowAt(y float32) int {
	sb := ts.screen.Scroll
	span := ts.track.H - ts.thumb.H
	if span <= 0 {
		return sb.Offset
	}
	f := max(0, min((y-ts.track.Y)/span, 1))
	return int(f*float32(sb.Total-sb.Len) + 0.5)
}

// termBarDrag scrolls to follow the held thumb.
func (w *Window) termBarDrag() {
	d := &w.drag
	ts := d.node.term
	if ts == nil || ts.eng == nil {
		return
	}
	sb := ts.screen.Scroll
	span := ts.track.H - ts.thumb.H
	if span <= 0 || sb.Total <= sb.Len {
		return
	}
	dy := (w.ptrY - d.startY) * w.scale
	to := d.to + int(dy/span*float32(sb.Total-sb.Len)+0.5*sign(dy))
	to = max(0, min(to, sb.Total-sb.Len))
	if to != ts.barSent {
		ts.eng.Scroll(to - ts.barSent)
		ts.barSent = to
		w.dirty = true
	}
}

func sign(f float32) float32 {
	if f < 0 {
		return -1
	}
	return 1
}
