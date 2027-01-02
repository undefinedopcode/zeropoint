package layout

import (
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// eachBox calls f for each box, once, in the tree's order, till it says not
// to go into one.
func (pg *Page) eachBox(f func(*Box) bool) {
	var walk func(b *Box)
	var inLines map[*Box]bool // come to in their lines, and not again as children
	walk = func(b *Box) {
		if b == nil || !f(b) {
			return
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				if fr := &ln.Frags[i]; fr.Kind == FragAtomic && !inLines[fr.Box] {
					if inLines == nil {
						inLines = map[*Box]bool{}
					}
					inLines[fr.Box] = true
					walk(fr.Box)
				}
			}
		}
		for _, k := range b.Children {
			if !inLines[k] {
				walk(k)
			}
		}
	}
	walk(pg.Root)
}

// Remember notes how big the elements with contain-intrinsic-size: auto
// are, but those whose contents are skipped, and returns those it has
// noted that of. One in several pieces is as big as they come to, as
// Chrome has it.
func (pg *Page) Remember() []*dom.Node {
	var out []*dom.Node
	pg.eachBox(func(b *Box) bool {
		s := b.Style
		if b.Node == nil || s == nil || b.Anonymous || b.Pseudo != "" || b.Kind == Inline || b.Kind == Text || s.ContentVisibility == "hidden" {
			return true
		}
		turned := s == b.vstyle && b.vstyle != nil
		w, h := s.IntrinsicAuto(turned), s.IntrinsicAuto(!turned)
		if !w && !h {
			return true
		}
		nan := float32(math.NaN())
		was := [2]float32{nan, nan}
		if w {
			was[0] = max(0, b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3])
		}
		if h {
			was[1] = max(0, b.H-b.B[0]-b.B[2]-b.P[0]-b.P[2])
		}
		if vertical(b) {
			was[0], was[1] = was[1], was[0]
		}
		if b.Node.Was == nil || *b.Node.Was != was {
			b.Node.Was = &was
		}
		out = append(out, b.Node)
		return true
	})
	return out
}

// AutoVisible are the elements that show whose content-visibility is
// auto, in the tree's order.
func (pg *Page) AutoVisible() []*dom.Node {
	pg.settled()
	var out []*dom.Node
	pg.eachBox(func(b *Box) bool {
		if b.Node != nil && !b.Anonymous && b.Pseudo == "" && b.Kind != Inline && b.Kind != Text && b.Style.ContentVisibility == "auto" {
			out = append(out, b.Node)
		}
		return true
	})
	return out
}

// Snappers are the scroll containers that snap (nil: the viewport).
func (pg *Page) Snappers() []*dom.Node {
	pg.settled()
	var out []*dom.Node
	root := pg.rootStyle()
	if root != nil && root.SnapType.Axis != "" {
		out = append(out, nil)
	}
	pg.eachBox(func(b *Box) bool {
		if b.Node != nil && !b.Anonymous && b.Pseudo == "" && b.Style != root && b.Style.SnapType.Axis != "" && b.Kind != Inline && b.Kind != Text &&
			(ScrollsOn(b, true) || ScrollsOn(b, false)) {
			out = append(out, b.Node)
		}
		return true
	})
	return out
}

// SnapTargets are the elements container n (nil: the viewport), scrolled
// to at, is snapped to or would come to rest at from there: its block and
// inline axes', nil on one it isn't on. One of cur is kept while it's
// still as good.
func (pg *Page) SnapTargets(n *dom.Node, at [2]float32, cur [2]*dom.Node, first ...*dom.Node) (out [2]*dom.Node) {
	pg.settled()
	s := pg.SnapOf(n)
	if s == nil {
		return out
	}
	at, _ = s.To(at, at, false, [2]bool{true, true})
	al := s.Aligned(at)
	is := Pick(al, first...)
	for i := range is {
		if c := cur[1-i]; c != nil && slices.ContainsFunc(al[i], func(t SnapTarget) bool { return t.El == c }) {
			is[i].El = c
		}
	}
	return [2]*dom.Node{is[1].El, is[0].El}
}
