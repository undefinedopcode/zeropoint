package zeropoint

import (
	"math"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Moving a tree's items by dragging them onto others (Tree.Move).

// TreeMoved reports an item of a tree dropped on another (Onto), or below
// the tree's rows (Onto ""): Tree.Event reads it as a TreeMove.
type TreeMoved struct {
	ID, Item, Onto string
}

func (TreeMoved) isEvent() {}

// treeMoveItem finds the tree row under the hover path's target, and its
// tree, if the tree's items move.
func (w *Window) treeMoveItem() (row, tree *node) {
	p := w.hoverPath
	for i := len(p) - 1; i >= 0; i-- {
		if p[i].el.tree != nil && p[i].el.key != "" {
			row = p[i]
			continue
		}
		if row != nil && p[i].el.treeMove != nil {
			return row, p[i]
		}
	}
	return nil, nil
}

// maybeTreeMove arms a move drag for a left press on a tree's row.
func (w *Window) maybeTreeMove() {
	if w.drag.kind != dragNone {
		return
	}
	if row, tree := w.treeMoveItem(); row != nil {
		w.drag = dragState{kind: dragTreeMove, parent: tree, startX: w.ptrX, startY: w.ptrY, treeItem: row.el.key}
	}
}

// treeMoveDrag follows the pointer: the row it's over, if the item may
// be dropped there.
func (w *Window) treeMoveDrag(d *dragState) {
	if !d.started {
		if math.Hypot(float64(w.ptrX-d.startX), float64(w.ptrY-d.startY)) < dragThreshold {
			return
		}
		d.started = true
		w.setPressed(nil) // no click when it's dropped
	}
	onto, ok := w.treeDropAt(d.parent, d.treeItem)
	d.treeOnto, d.treeOK = onto, ok
	w.dirty = true
}

// treeDropAt is the item of tree the pointer is over ("" below its rows),
// and whether item may be dropped on it.
func (w *Window) treeDropAt(tree *node, item string) (string, bool) {
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	if !tree.contains(px, py) {
		return "", false
	}
	var rows []*node
	treeRows(tree, &rows)
	onto := ""
	for _, r := range rows {
		if py >= r.abs.Y && py < r.abs.Y+r.abs.H {
			onto = r.el.key
			break
		}
		if py < r.abs.Y { // between rows: not a place
			return "", false
		}
	}
	return onto, onto != item && tree.el.treeMove(item, onto)
}

// treeRows are a tree's rows that are items, in order.
func treeRows(n *node, out *[]*node) {
	for _, k := range n.kids {
		if k.el.tree != nil && k.el.key != "" {
			if !k.gone() {
				*out = append(*out, k)
			}
			continue
		}
		treeRows(k, out)
	}
}

// treeMoveEnd drops the item where it was let go; it reports whether the
// release is a click (it didn't move).
func (w *Window) treeMoveEnd(d dragState) bool {
	if !d.started {
		return true
	}
	w.dirty = true
	if onto, ok := w.treeDropAt(d.parent, d.treeItem); ok {
		w.emit(TreeMoved{ID: d.parent.el.id, Item: d.treeItem, Onto: onto})
	}
	return false
}

// paintTreeMove draws a move under way: the place it would go ringed,
// and the item's name by the pointer.
func (w *Window) paintTreeMove(l *render.List, c *frameCtx) {
	d := &w.drag
	if d.kind != dragTreeMove || !d.started || d.parent.gone() {
		return
	}
	s, th, tree := c.scale, w.theme, d.parent
	accent := th.Accent
	var rows []*node
	treeRows(tree, &rows)
	label := d.treeItem
	for _, r := range rows {
		if r.el.key == d.treeItem && r.el.tree.label != "" {
			label = r.el.tree.label
		}
	}
	if d.treeOK {
		r, rad := tree.abs, tree.style.Radius
		if d.treeOnto != "" {
			for _, row := range rows {
				if row.el.key == d.treeOnto {
					r, rad = row.abs, row.style.Radius
				}
			}
		}
		l.PushClip(render.Clip{Rect: tree.abs})
		l.AddQuad(render.Quad{
			Rect:  r,
			Radii: render.Radii{rad[0] * s, rad[1] * s, rad[2] * s, rad[3] * s},
			Fill:  accent.WithAlpha(0.14).r(), Border: accent.r(), BorderWidth: 1.5 * s, Opacity: 1,
		})
		l.PopClip()
	}
	// The item, by the pointer.
	b := c.text.Shape(label, text.Style{Family: tree.style.Font, Weight: font.WeightNormal, Size: tree.style.FontSize * s})
	padX, padY := 8*s, 4*s
	x, y := w.ptrX*s+14*s, w.ptrY*s+6*s
	l.AddQuad(render.Quad{
		Rect:  render.Rect{X: x, Y: y, W: b.Width + 2*padX, H: b.Height + 2*padY},
		Radii: render.Radii{6 * s, 6 * s, 6 * s, 6 * s},
		Fill:  th.Surface.r(), Border: th.Border.r(), BorderWidth: s, Opacity: 0.95,
	})
	c.text.Draw(l, b, x+padX, y+padY, th.Text.r(), 0.95)
}
