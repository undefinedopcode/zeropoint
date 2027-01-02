package layout

import "github.com/undefinedopcode/zeropoint/web/internal/style"

// Heights known before anything's laid out: a box that shrinks to fit
// what's in it is as wide as an image in it that's as tall as the box
// (height: 100%, the usual logo) makes of that by its ratio. Styles alone
// say how tall that is, so the widths asked for before layout can go by it.

// tall is box b's content height as its style and its containers' give it,
// or -1 if that depends on what's in it.
func (l *Layout) tall(b *Box) float32 {
	if b == nil || b.Style == nil || b.vwrap {
		return -1
	}
	if h, ok := l.tallAs[b]; ok {
		return h
	}
	s := b.Style
	if b.Anonymous && dk(b) != style.DisplayTableCell {
		if p := b.Parent; p != nil && !isFlex(p) && !isGrid(p) {
			return l.tall(p)
		}
	}
	switch k := dk(b); k {
	case style.DisplayTableCell:
		if !fixedHeight(b) {
			return -1
		}
	case style.DisplayTable, style.DisplayInlineTable, style.DisplayTableRow, style.DisplayTableRowGroup,
		style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup:
		return -1
	}
	cbH := float32(-1)
	if s.Height.HasPct() || s.MaxHeight.HasPct() || s.MinHeight.HasPct() || s.Height.Kind == style.Stretch {
		cbH = l.tall(pctBlock(b))
		if b.Parent == nil {
			cbH = l.vh
		}
	}
	if s.Height.IsAuto() && isAbs(b) {
		return -1
	}
	m, bo, p := b.M, b.B, b.P
	defer func() { b.M, b.B, b.P = m, bo, p }() // (they may be as laid out)
	if s.Height.Kind == style.Fixed && definite(s.Height, cbH) {
		edges(b, 0)
		return max(0, l.clampH(b, contentSize(b, s.Height, cbH, false), cbH))
	}
	if f := b.Parent; b.vstyle == nil && s.Height.IsAuto() && f != nil && f.Style != nil && isFlex(f) && !flexColumn(f) && !wraps(f) &&
		!isAbs(b) && stretched(f, b) {
		h := l.tall(f)
		if h < 0 {
			return -1
		}
		edges(b, 0)
		return max(0, l.clampH(b, max(0, h-b.M[0]-b.M[2]-b.B[0]-b.B[2]-b.P[0]-b.P[2]), h))
	}
	if b.vstyle != nil || !s.Height.IsAuto() || b.Replaced != nil || b.Kind == Inline {
		return -1
	}
	if s.AspectRatio > 0 && !s.AspectAuto && s.Width.Kind == style.Fixed && !s.Width.HasPct() {
		edges(b, 0)
		return max(0, l.clampH(b, ratioHeight(b, contentSize(b, s.Width, 0, true)), -1))
	}
	if l.Quirks && b.Parent != nil && !isAbs(b) && !isFlex(b) && !isGrid(b) && dk(b) != style.DisplayTableCell {
		return l.tall(b.Parent) // (it passes on the height it's in)
	}
	return -1
}

// pctBlock is the box whose height b's percentages are of, or nil: not for
// an absolutely positioned box, whose container's height is its padding's
// too, and may be the page's.
func pctBlock(b *Box) *Box {
	if isAbs(b) {
		return nil
	}
	p := b.Parent
	for p != nil && p.Kind == Inline {
		p = p.Parent
	}
	return p
}

// pctHigh says whether b's width can come of its container's height.
func pctHigh(b *Box) bool {
	s := b.Style
	return s != nil && (b.Replaced != nil || s.AspectRatio > 0 || b.Kind != Text && b.Kind != Inline) &&
		(s.Height.HasPct() || s.MinHeight.HasPct() || s.MaxHeight.HasPct())
}

// hangs says whether the width of something in b can come of b's height.
func (l *Layout) hangs(b *Box) bool {
	if v, ok := l.hung[b]; ok {
		return v
	}
	v := false
	for _, c := range b.Children {
		if pctHigh(c) || orthogonal(c) || c.Style != nil && (c.Style.AspectRatio > 0 || c.Replaced != nil) && isFlex(b) || l.hangs(c) {
			v = true
			break
		}
	}
	if len(b.Children) > 0 {
		if l.hung == nil {
			l.hung = map[*Box]bool{}
		}
		l.hung[b] = v
	}
	return v
}

// hangKey is what b's width depends on besides what's in it: the heights
// known round it, if anything goes by them (0: nothing does).
func (l *Layout) hangKey(b *Box) uint64 {
	h, in := float32(-1), float32(-1)
	if v := l.tall(b); v >= 0 && l.hangs(b) {
		in = v
	}
	if pctHigh(b) || orthogonal(b) {
		h = l.tall(pctBlock(b))
	}
	if h < 0 && in < 0 {
		return 0
	}
	return mixF(mixF(1, h), in)
}

// tallNow has b be h tall, for widths asked for, until what it gives is
// called.
func (l *Layout) tallNow(b *Box, h float32) func() {
	was, on := l.tallAs[b]
	if l.tallAs == nil {
		l.tallAs = map[*Box]float32{}
	}
	l.tallAs[b] = max(0, h)
	return func() {
		if delete(l.tallAs, b); on {
			l.tallAs[b] = was
		}
	}
}
