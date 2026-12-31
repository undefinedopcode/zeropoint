package layout

import "github.com/undefinedopcode/zeropoint/web/internal/style"

// ::first-line: a block container's first line is laid out and drawn from
// a copy of its inline content, styled as it is there; the lines after go
// on from where it ended, in the content itself. What's on the line is
// still the tree's boxes' (Frag.Box): Frag.look is how they're drawn.

// firstLine is it's content as it is on its first line, nil if that's no
// ::first-line.
func (l *Layout) firstLine(it *ifc) *ifc {
	b := it.root
	if b.line == nil || b.line.Line == nil || it.self || len(it.cols) > 0 {
		return nil
	}
	if it.first == nil {
		ls := b.line.Line
		s := *b.Style
		s.Inherited = ls.Inherited
		root := *b
		root.Style, root.ifc, root.Lines, root.sig = &s, nil, nil, 0
		var deco []Deco
		if !ls.TextDecoration.None() {
			deco = []Deco{decoOf(ls, ls.Font.Size)}
		}
		tree := map[*Box]*Box{}
		root.Children = onLine(b.Children, &root, b.line, deco, tree)
		f := l.ifcOf(&root, false)
		f.tree, it.first = tree, f
	}
	f := it.first
	if len(f.units) != len(it.units) || len(f.items) != len(it.items) {
		return nil
	}
	for i := range f.items {
		if f.items[i].kind == itAtomic {
			f.items[i].aw = it.items[i].aw
		}
		if k := f.items[i].kind; k == itOpen || k == itClose {
			// (sizes in em go by its font there; vertical text's boxes
			// have theirs turned)
			a, b := f.items[i].box, it.items[i].box
			if way, _ := turnedIn(b); way == 0 && a != b {
				l.edgeOf(&f.items[i], it.edgesIn)
				continue
			}
			f.items[i].edge = it.items[i].edge
			a.M, a.B, a.P = b.M, b.B, b.P
		}
	}
	return f
}

// onLine are copies of kids, inline content, in box in on c's
// ::first-line, whose decorations are deco. tree gets what they're of.
func onLine(kids []*Box, in *Box, c *style.Computed, deco []Deco, tree map[*Box]*Box) []*Box {
	out := make([]*Box, len(kids))
	for i, k := range kids {
		if k.initial != nil && !k.initial.floated {
			k.Children[0].Style = c.LetterIn(in.Style) // (sized as it's laid out)
		}
		if k.Kind == Atomic || k.Kind == Block {
			out[i] = k // (they don't inherit from it)
			continue
		}
		n := *k
		n.Parent = in
		switch {
		case k.Kind != Inline:
			n.Style = heirOf(k, in)
		case k.Pseudo == "first-letter":
			n.Style = c.LetterIn(in.Style)
		case k.Node != nil && style.Of(k.Node) != nil:
			n.Style = style.Of(k.Node).In(heirOf(k, in), k.Pseudo)
		default:
			s := *k.Style
			s.Inherited = in.Style.Inherited
			n.Style = &s
		}
		if k.Kind == Text && len(deco) > 0 {
			n.Deco = append(k.Deco[:len(k.Deco):len(k.Deco)], deco...)
		}
		if k.Pseudo == "marker" { // (it isn't in it)
			n.Style = k.Style
			n.Children = onLine(k.Children, &n, c, nil, tree)
		} else {
			n.Children = onLine(k.Children, &n, c, deco, tree)
		}
		out[i] = &n
		tree[&n] = k
	}
	return out
}

// heirOf is what k, in box in on a ::first-line, inherits from: in, or the
// elements without boxes between them, as they are there.
func heirOf(k, in *Box) *style.Style {
	var es []*style.Computed
	if k.Node != nil && k.Pseudo == "" {
		for p := k.Node.Parent; p != nil && p != in.Node; p = p.Parent {
			c := style.Of(p)
			if c == nil || c.Display.Kind != style.DisplayContents {
				break
			}
			es = append(es, c)
		}
	}
	s := in.Style
	for i := len(es) - 1; i >= 0; i-- {
		s = es[i].In(s, "")
	}
	return s
}

// lookFirst gives ln, built of f, a first line's content, the tree's
// boxes, and the ::first-line's background.
func (l *Layout) lookFirst(f *ifc, ln *Line) {
	x0, x1 := float32(0), float32(0)
	for i := range ln.Frags {
		p := &ln.Frags[i]
		if i == 0 {
			x0, x1 = p.X, p.X+p.W
		}
		x0, x1 = min(x0, p.X), max(x1, p.X+p.W)
		if k := f.tree[p.Box]; k != nil {
			p.Box, p.look = k, p.Box
		}
	}
	s := f.root.line.Line
	if len(ln.Frags) == 0 || s.Background.Color.A == 0 && len(s.Background.Layers) == 0 {
		return
	}
	m := l.metrics(s)
	if ln.scale > 0 {
		m = m.times(ln.scale, m.tm)
	}
	bg := &Box{Kind: Inline, Anonymous: true, Pseudo: "first-line", Style: s, Parent: f.root}
	ln.Frags = append([]Frag{{Kind: FragBox, Box: bg, X: x0, W: x1 - x0, Y: ln.Baseline - m.a, H: m.a + m.d, Start: true, End: true}}, ln.Frags...)
}

// size is how large the font f's in is, which is s's.
func (f *Frag) size(s *style.Style) float32 {
	if f.scale > 0 {
		return s.Font.Size * f.scale
	}
	return s.Font.Size
}

// drawn is f's box as it's drawn.
func (f *Frag) drawn() *Box {
	if f.look != nil {
		return f.look
	}
	return f.Box
}
