package layout

import "github.com/undefinedopcode/zeropoint/web/internal/style"

// Positioning. Relatively positioned boxes are moved by their insets as
// they're placed; absolutely positioned ones are laid out once the
// document is placed, in their containing blocks (the nearest positioned
// ancestor's padding box, or the viewport), from where they would have
// been in flow (their static position) when their insets don't say;
// fixed ones in the viewport, which painting keeps still as the page
// scrolls. Sticky ones are moved when painted, as their scroller scrolls.

// isAbs says whether a box is absolutely positioned (or fixed).
func isAbs(b *Box) bool {
	return b.Kind == Block && b.Style != nil && b.Style.OutOfFlow() && b.Node != nil
}

// relOffset is how far a relatively positioned box moves: by left (or
// else right) and top (or else bottom), percentages of its containing
// block (cbH < 0: unknown, so vertical percentages are 0).
func relOffset(s *style.Style, cbW, cbH float32) (dx, dy float32) {
	if s.Position != "relative" {
		return 0, 0
	}
	in := s.Inset
	switch {
	case !in[3].IsAuto():
		dx = in[3].Resolve(cbW)
	case !in[1].IsAuto():
		dx = -in[1].Resolve(cbW)
	}
	vert := func(l style.Length) float32 {
		if l.HasPct() && cbH < 0 {
			return 0
		}
		return l.Resolve(cbH)
	}
	switch {
	case !in[0].IsAuto():
		dy = vert(in[0])
	case !in[2].IsAuto():
		dy = -vert(in[2])
	}
	return dx, dy
}

// inlineShift is how far the relatively positioned inline boxes x is in
// (itself included, if it's one) move it, up to its block.
func inlineShift(x *Box, cbW float32) (dx, dy float32) {
	for ; x != nil && x.Kind != Block && x.Kind != Atomic; x = x.Parent {
		if x.Kind == Inline && x.Style.Position == "relative" {
			a, b := relOffset(x.Style, cbW, -1)
			dx, dy = dx+a, dy+b
		}
	}
	return dx, dy
}

// containingBlock is the box an absolutely positioned box is placed in:
// the nearest positioned ancestor (nil: the viewport).
func containingBlock(b *Box) *Box {
	if b.foreign != nil {
		return b.foreign
	}
	if b.Style.Position == "fixed" {
		return nil
	}
	for a := b.Parent; a != nil; a = a.Parent {
		if a.Style != nil && a.Style.Positioned() && !a.Anonymous {
			return a
		}
	}
	return nil
}

// paddingBox is a placed box's padding box; an inline box's is round its
// fragments.
func paddingBox(b *Box) (x, y, w, h float32) {
	if b.Kind != Inline {
		return b.X + b.B[3], b.Y + b.B[0], b.W - b.B[1] - b.B[3], b.H - b.B[0] - b.B[2]
	}
	blk := b.Parent
	for blk != nil && blk.Kind == Inline {
		blk = blk.Parent
	}
	first := true
	var x0, y0, x1, y1 float32
	if blk != nil {
		for _, ln := range blk.Lines {
			for i := range ln.Frags {
				f := &ln.Frags[i]
				if f.Kind != FragBox || f.Box.Node != b.Node || b.Node == nil {
					continue
				}
				if first {
					x0, y0, x1, y1, first = f.X, f.Y, f.X+f.W, f.Y+f.H, false
					continue
				}
				x0, y0, x1, y1 = min(x0, f.X), min(y0, f.Y), max(x1, f.X+f.W), max(y1, f.Y+f.H)
			}
		}
	}
	if first {
		return blk.X, blk.Y, 0, 0
	}
	s := b.Style
	return x0 + sideW(s, 3), y0 + sideW(s, 0), x1 - x0 - sideW(s, 1) - sideW(s, 3), y1 - y0 - sideW(s, 0) - sideW(s, 2)
}

// positioned lays out the absolutely positioned boxes, outer ones first
// (the ones in them are laid out with them, then placed in turn).
func (l *Layout) positioned(p *Page) {
	var abs []*Box
	// An atomic inline is both a child and in a line: once each (twice
	// would be twice at each level it's nested in).
	seen := map[*Box]bool{}
	var walk func(b *Box)
	walk = func(b *Box) {
		if seen[b] {
			return
		}
		seen[b] = true
		for _, c := range b.Children {
			if isAbs(c) {
				abs = append(abs, c)
			}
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
	walk(p.Root)
	for _, b := range abs {
		if b.foreign != nil {
			placeForeign(b)
		}
		cx, cy, cw, ch := float32(0), float32(0), p.W, p.H
		if cb := containingBlock(b); cb != nil {
			cx, cy, cw, ch = paddingBox(cb)
		}
		l.absolute(b, cx, cy, max(0, cw), max(0, ch))
	}
}

// absolute lays out an absolutely positioned box in a containing block
// (cx, cy, cw, ch), from its static position, and places it.
func (l *Layout) absolute(b *Box, cx, cy, cw, ch float32) {
	if anchored(b.Style) {
		l.anchoredAbsolute(b, cx, cy, cw, ch)
		return
	}
	l.absoluteIn(b, cx, cy, cw, ch)
}

// absoluteIn is absolute, b's style's lengths resolved.
func (l *Layout) absoluteIn(b *Box, cx, cy, cw, ch float32) {
	s := b.Style
	edges(b, cw)
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	vt := b.B[0] + b.B[2] + b.P[0] + b.P[2]
	inset := func(i int, base float32) (float32, bool) {
		if s.Inset[i].IsAuto() {
			return 0, false
		}
		return s.Inset[i].Resolve(base), true
	}
	left, lok := inset(3, cw)
	right, rok := inset(1, cw)
	top, tok := inset(0, ch)
	bottom, bok := inset(2, ch)
	staticH, staticV := !lok && !rok, !tok && !bok
	if staticH {
		left, lok = b.sx-cx, true
	}
	if staticV {
		top, tok = b.sy-cy, true
	}

	// The width, and the horizontal margins left auto.
	var w float32
	switch {
	case b.Replaced != nil:
		w, _ = l.replacedSize(b, cw, ch)
	case s.Width.Kind == style.Fixed:
		w = contentSize(b, s.Width, cw, true)
	case lok && rok && s.Width.IsAuto():
		w = cw - left - right - b.M[1] - b.M[3] - hz
	default:
		mn, mx := l.preferred(b)
		avail := cw - b.M[1] - b.M[3] - hz
		if lok {
			avail -= left
		}
		if rok {
			avail -= right
		}
		switch s.Width.Kind {
		case style.MinContent:
			w = mn
		case style.MaxContent:
			w = mx
		default:
			w = min(max(mn, avail), mx)
		}
	}
	if b.Replaced == nil {
		if s.MaxWidth.Kind == style.Fixed {
			w = min(w, contentSize(b, s.MaxWidth, cw, true))
		}
		if s.MinWidth.Kind == style.Fixed {
			w = max(w, contentSize(b, s.MinWidth, cw, true))
		}
	}
	w = max(0, w)
	if lok && rok {
		free := cw - left - right - w - hz - b.M[1] - b.M[3]
		la, ra := s.Margin[3].IsAuto(), s.Margin[1].IsAuto()
		switch {
		case la && ra:
			if free >= 0 {
				b.M[3], b.M[1] = free/2, free/2
			} else {
				b.M[1] = free
			}
		case la:
			b.M[3] = free
		case ra:
			b.M[1] = free
		}
	}
	if !lok {
		left = cw - right - w - hz - b.M[1] - b.M[3]
	}
	if staticH && b.staticAlign[0] != 0 {
		left += (b.staticSpace[0] - (w + hz + b.M[1] + b.M[3])) * b.staticAlign[0]
	}

	// The height, if it's known before the content.
	fh := float32(-1)
	switch {
	case b.Replaced != nil:
	case definite(s.Height, ch):
		fh = contentSize(b, s.Height, ch, false)
	case tok && bok && s.Height.IsAuto():
		fh = max(0, ch-top-bottom-b.M[0]-b.M[2]-vt)
	}
	if fh >= 0 {
		fh = l.clampH(b, fh, ch)
	}
	b.forced = &[2]float32{-1, fh}
	if b.Replaced == nil {
		b.forced[0] = w
	}
	m := b.M
	l.block(b, cw, ch, false, nil, 0, 0)
	b.forced = nil
	b.M = m // as worked out above, auto ones included
	if tok && bok {
		free := ch - top - bottom - b.H - b.M[0] - b.M[2]
		ta, ba := s.Margin[0].IsAuto(), s.Margin[2].IsAuto()
		switch {
		case ta && ba:
			if free >= 0 {
				b.M[0], b.M[2] = free/2, free/2
			} else {
				b.M[2] = free
			}
		case ta:
			b.M[0] = free
		case ba:
			b.M[2] = free
		}
	}
	if !tok {
		top = ch - bottom - b.H - b.M[0] - b.M[2]
	}
	if staticV && b.staticAlign[1] != 0 {
		top += (b.staticSpace[1] - (b.H + b.M[0] + b.M[2])) * b.staticAlign[1]
	}
	b.X, b.Y = cx+left+b.M[3], cy+top+b.M[0]
	place(b, 0, 0)
}

// UsedInsets are absolutely positioned box b's insets as laid out (top,
// right, bottom, left: from its containing block's padding box to its
// margin box), for an auto inset's resolved value. Not ok for a box
// that isn't absolutely positioned.
func (pg *Page) UsedInsets(b *Box) ([4]float32, bool) {
	if b == nil || b.Style == nil || !isAbs(b) {
		return [4]float32{}, false
	}
	cx, cy, cw, ch := float32(0), float32(0), pg.W, pg.H
	if cb := containingBlock(b); cb != nil {
		cx, cy, cw, ch = paddingBox(cb)
	}
	x0, y0 := b.X-b.M[3], b.Y-b.M[0]
	x1, y1 := b.X+b.W+b.M[1], b.Y+b.H+b.M[2]
	return [4]float32{y0 - cy, cx + cw - x1, cy + ch - y1, x0 - cx}, true
}
