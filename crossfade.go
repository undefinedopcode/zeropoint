package zeropoint

import (
	"slices"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Crossfade (El.Crossfade): when a container's content changes, its old
// content is painted once more, offscreen, into a texture the renderer
// keeps (render.Layer.Keep); for the fade's length that's drawn under the
// new content, which fades in over it in a layer of its own; then the
// texture goes back to the pool (render.List.Drop). Between changes it
// costs nothing.

var keepIDs atomic.Uint64

type crossfade struct {
	old      []*node       // to paint once more, into the texture
	id       uint64        // the kept texture's
	start    time.Time     // the fade's start; zero: none
	dur      time.Duration // its length
	dx, dy   float32       // the texture's place from the container's
	w, h     float32
	finished bool   // ended: drop the texture at the next paint
	trigger  string // CrossfadeOn's, last seen
	seen     bool
	shown    bool // old are still in the tree, now Invisible: shown for the paint
}

// firstKey is the key of the first child still in the tree.
func firstKey(kids []*node) string {
	for _, k := range kids {
		if !k.leaving {
			return k.el.key
		}
	}
	return ""
}

// noteCrossfade sees, in reconcile, whether a Crossfade container's
// content changed: if so its old children are kept to paint once more.
func (n *node) noteCrossfade(e *El, live, kids []*node) {
	n.xf.old = nil
	if t := e.xfTrigger; t != nil {
		changed := n.xf.seen && *t != n.xf.trigger
		n.xf.trigger, n.xf.seen = *t, true
		if !changed || n.fresh || e.crossfade <= 0 {
			return
		}
		// What was showing: the children not hidden, as they were
		// styled the frame before (restyle comes after).
		for _, k := range live {
			if !k.leaving && !k.style.Hidden && !k.style.Invisible && slices.Contains(kids, k) {
				n.xf.old = append(n.xf.old, k)
			}
		}
		n.xf.dur, n.xf.shown = e.crossfade, true
		return
	}
	if e.crossfade <= 0 || n.fresh || len(live) == 0 || len(e.kids) == 0 || firstKey(live) == e.kids[0].key {
		return
	}
	for _, k := range live {
		if slices.Contains(kids, k) { // still here: not old content
			return
		}
	}
	n.xf.old, n.xf.dur, n.xf.shown = slices.Clone(live), e.crossfade, false
}

// running reports whether the crossfade needs frames.
func (x *crossfade) running(now time.Time) bool {
	switch {
	case x.old != nil:
		return true
	case x.start.IsZero():
		return false
	case now.Sub(x.start) >= x.dur:
		x.finished = true // one more frame, to drop it
	}
	return true
}

// begin comes before the container's children are painted. The frame
// the content changed, it paints the old into the texture (shown as it
// was, the new not yet); during the fade, it draws the texture, which
// holds then fades out in the second half. Either way it starts the layer
// the new content goes in, returning it with its mark and opacity; -1
// when there's no fade.
func (x *crossfade) begin(l *render.List, c *frameCtx, r render.Rect, kx, ky, op float32) (int, render.Mark, float32) {
	if x.finished {
		l.Drop = append(l.Drop, x.id)
		x.start, x.finished = time.Time{}, false
	}
	if old := x.old; old != nil {
		x.old = nil
		if c.effectsStrength() == 0 || c.reduced {
			return -1, render.Mark{}, 0
		}
		if x.id == 0 {
			x.id = keepIDs.Add(1)
		}
		m := l.Mark()
		ly := l.BeginLayer(render.Rect{})
		gen := c.text.Atlas.Generation
		c.ghost = true
		for _, k := range old {
			inv := k.style.Invisible
			if x.shown {
				k.style.Invisible = false // drawn as it was
			}
			k.paint(l, c, kx, ky, op)
			k.style.Invisible = inv
		}
		c.ghost = false
		if c.text.Atlas.Generation != gen {
			// The glyph atlas started again while it was painted: what
			// came before points at glyphs no longer there. Again next
			// frame (this one's redrawn anyway).
			x.old = old
		}
		rect := l.Bounds(m)
		l.Layers[ly].Rect, l.Layers[ly].Keep = rect, x.id
		l.EndLayer(ly, 1)
		if rect.Empty() {
			return -1, render.Mark{}, 0
		}
		x.dx, x.dy, x.w, x.h = rect.X-r.X, rect.Y-r.Y, rect.W, rect.H
		x.start = c.now
		return l.BeginLayer(render.Rect{}), l.Mark(), 0
	}
	if x.start.IsZero() {
		return -1, render.Mark{}, 0
	}
	u := float32(c.now.Sub(x.start)) / float32(x.dur)
	if u >= 1 {
		return -1, render.Mark{}, 0
	}
	l.AddKept(render.Kept{ID: x.id, Rect: render.Rect{X: r.X + x.dx, Y: r.Y + x.dy, W: x.w, H: x.h},
		Opacity: op * min(1, 2-2*u)})
	return l.BeginLayer(render.Rect{}), l.Mark(), easeOut(u)
}
