package layout

import "github.com/undefinedopcode/zeropoint/web/internal/dom"

// eachBox calls f for each box, in the tree's order, till it says not to
// go into one.
func (pg *Page) eachBox(f func(*Box) bool) {
	var walk func(b *Box)
	walk = func(b *Box) {
		if b == nil || !f(b) {
			return
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				if fr := &ln.Frags[i]; fr.Kind == FragAtomic {
					walk(fr.Box)
				}
			}
		}
		for _, k := range b.Children {
			walk(k)
		}
	}
	walk(pg.Root)
}

// AutoVisible are the elements that show whose content-visibility is
// auto, in the tree's order.
func (pg *Page) AutoVisible() []*dom.Node {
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
func (pg *Page) SnapTargets(n *dom.Node, at [2]float32, cur [2]*dom.Node) (out [2]*dom.Node) {
	var c *Box
	t := pg.SnapType(n)
	mx, my := max(0, pg.Width-pg.W), max(0, pg.Height-pg.H)
	if n != nil {
		if c = pg.BoxOf(n); c == nil {
			return out
		}
		mx, my = Reach(c)
	}
	xs, ys := pg.snapPoints(c, t)
	p := pg.portOf(c)
	pick := func(pts []snapPoint, at, most, near float32, was *dom.Node) (best *dom.Node) {
		at = Within(at, most)
		to, ok := choose(pts, at, at, most, near, false, t.Mandatory)
		if !ok {
			return nil
		}
		for _, p := range pts {
			if abs(Within(p.at, most)-to) < 1 || p.covers && to >= p.lo-0.5 && to <= p.hi+0.5 {
				if p.node == was {
					return was
				}
				if best == nil {
					best = p.node
				}
			}
		}
		return best
	}
	return [2]*dom.Node{pick(ys, at[1], my, p.h/3, cur[0]), pick(xs, at[0], mx, p.w/3, cur[1])}
}
