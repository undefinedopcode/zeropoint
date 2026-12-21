package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Measure lays out the box of n, an absolutely positioned element, on its
// own, from n's current styles and content: in its containing block, at
// the static position page p laid it out at. Nothing outside such a box
// depends on what's in it, so a script measuring text in one (chart
// libraries do, in a box off-screen) needn't have the page laid out
// again. n may be new since p: then its parent must have had a block box
// with no inline content, and its static position is worked out from
// that (its top or bottom must be set). It gives n laid out, as a page
// of its own whose Rects, Places and BoxOf answer for n and what's in it;
// ok is false when it can't. p is left as it was.
func (l *Layout) Measure(p *Page, n *dom.Node, resolve func(string) string) (sub *Page, ok bool) {
	old := p.BoxOf(n)
	if old != nil && !isAbs(old) {
		return nil, false // it was in flow: what follows it moves
	}
	var parent *Box
	if old != nil {
		parent = old.Parent
	} else if n.Parent != nil {
		parent = p.BoxOf(n.Parent)
	}
	if parent == nil {
		return nil, false
	}
	if resolve == nil {
		resolve = func(s string) string { return s }
	}
	bd := &builder{counters: map[string][]counter{}, resolve: resolve}
	var deco []Deco
	if old != nil {
		deco = old.Deco
	}
	boxes := bd.element(n, deco)
	if len(boxes) != 1 {
		return nil, false
	}
	b := boxes[0]
	normalize(b)
	b.Parent = parent
	if !isAbs(b) {
		return nil, false
	}
	if old != nil {
		b.staticX, b.staticY, b.sx, b.sy = old.staticX, old.staticY, old.sx, old.sy
		b.staticAlign, b.staticSpace = old.staticAlign, old.staticSpace
	} else {
		// At the end of a block container's blocks: its content box's
		// left edge. Where it would be down the page isn't known.
		s, ps := b.Style, parent.Style
		if s.Inset[0].IsAuto() && s.Inset[2].IsAuto() {
			return nil, false
		}
		if parent.Kind != Block || len(parent.Lines) > 0 || parent.Node == nil || ps == nil {
			return nil, false
		}
		switch ps.Display.Kind {
		case style.DisplayBlock, style.DisplayFlowRoot, style.DisplayListItem, style.DisplayInlineBlock:
		default:
			return nil, false
		}
		if s.Inset[1].IsAuto() && s.Inset[3].IsAuto() && ps.Direction == "rtl" {
			return nil, false
		}
		b.sx = parent.X + parent.B[3] + parent.P[3]
		b.sy = parent.Y + parent.B[0] + parent.P[0]
	}
	l.intrinsic = map[*Box][2]float32{}
	l.heights = map[hkey]float32{}
	l.fonts, l.lms = nil, nil
	l.signed = false // not this tree's signatures: measured afresh
	l.vh = p.H
	l.anchors, l.roots = nil, []*Box{p.Root, b} // (b's anchors after the page's: b's are newer)
	in := false
	for q := b.Parent; q != nil; q = q.Parent {
		if q.vwrap {
			in = true
			break
		}
	}
	l.prepVertical(b, in)
	cx, cy, cw, ch := float32(0), float32(0), p.W, p.H
	if cb := containingBlock(b); cb != nil {
		cx, cy, cw, ch = paddingBox(cb)
	}
	l.absolute(b, cx, cy, max(0, cw), max(0, ch))
	sub = &Page{Root: b, W: p.W, H: p.H, Current: -1}
	l.positioned(sub)
	return sub, true
}

// BoxOf is the box element n made in p (its first, for an inline split
// across lines), or nil.
func (p *Page) BoxOf(n *dom.Node) *Box {
	if p.boxes == nil {
		p.boxes = map[*dom.Node]*Box{}
		seen := map[*Box]bool{}
		var walk func(b *Box)
		walk = func(b *Box) {
			if seen[b] {
				return
			}
			seen[b] = true
			if b.Node != nil && !b.Anonymous && b.Pseudo == "" {
				if _, ok := p.boxes[b.Node]; !ok {
					p.boxes[b.Node] = b
				}
			}
			for _, c := range b.Children {
				walk(c)
			}
			for _, ln := range b.Lines {
				for i := range ln.Frags {
					if f := &ln.Frags[i]; f.Kind == FragAtomic {
						walk(f.Box)
					}
				}
			}
		}
		if p.Root != nil {
			walk(p.Root)
		}
	}
	return p.boxes[n]
}

// Out says whether b is out of flow: absolutely or fixed positioned.
func (b *Box) Out() bool { return isAbs(b) }

// Generated says whether b has generated boxes (::before, ::after, a
// marker) as children.
func (b *Box) Generated() bool {
	if b.Marker != nil {
		return true
	}
	for _, c := range b.Children {
		if c.Pseudo != "" && c.Node == b.Node {
			return true
		}
	}
	return false
}
