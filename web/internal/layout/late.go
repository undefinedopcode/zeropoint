package layout

// Boxes that only moved.
//
// A change near the top of a long page moves all that's after it. Placing
// (place) gives a box that's only moved, with all that's in it, its new place
// and leaves what it holds as it was: it's late. settle brings what b holds
// up to it, a level of it: the boxes in it are late then. Each is put where
// it'd have been put at once, by the same sums.
//
// Whoever reads where a box, a line or a piece of text is has to have it
// settled: settleTo for one box that's come to otherwise than from what it's
// in, settle before going into one, settleAll for all there is.

// settle puts what's in b where it is, now that b's moved.
func (b *Box) settle() {
	if b.late {
		b.late = false
		slide(b)
	}
}

// settleTo puts b where it is, and what it holds.
func (b *Box) settleTo() {
	up := make([]*Box, 0, 32)
	for p := b; p != nil; p = p.Parent {
		if p.Kind != Inline && p.Kind != Text {
			up = append(up, p)
		}
	}
	for i := len(up) - 1; i >= 0; i-- {
		up[i].settle()
	}
}

// settleAll puts all that's in b where it is.
func (b *Box) settleAll() {
	b.settle()
	if !b.lateIn {
		return
	}
	b.lateIn = false
	if b.Marker != nil {
		b.Marker.settleIn()
	}
	b.settleIn()
}

func (b *Box) settleIn() {
	for _, c := range b.Children {
		switch c.Kind {
		case Text:
		case Inline:
			c.settleIn()
		default:
			c.settleAll()
		}
	}
}

// settled settles all of pg.
func (pg *Page) settled() {
	if pg != nil && pg.Root != nil {
		pg.Root.settleAll()
	}
}

// to settles b, whatever else isn't: it's where it is, and what's in it.
func (pg *Page) to(b *Box) *Box {
	if b != nil && pg.Root != nil && (pg.Root.late || pg.Root.lateIn) {
		b.settleTo()
	}
	return b
}

// enter has b ready to be gone into, as what it's in is: painting and hit
// testing come to what's near alone, and leave the rest late.
func (pt *painter) enter(b *Box) {
	switch {
	case !b.late && !b.lateIn:
	case b.cols != nil || b.vwrap || b.vstyle != nil || b.tg != nil:
		b.settleAll() // (more than one level of it is looked at together)
	default:
		b.settle()
	}
}

// come has b in its place, come to from elsewhere than what it's in.
func (pt *painter) come(b *Box) {
	if r := pt.pg.Root; r != nil && (r.late || r.lateIn) {
		b.settleTo()
		pt.enter(b)
	}
}

// painted settles what painting pg, or hit testing it, doesn't by itself.
func (pg *Page) painted() {
	if noCull || pg.check || pg.Grab != nil || pg.Paged != nil || pg.Root == nil {
		pg.settled()
		return
	}
	pg.Root.settle()
	pg.to(pg.body()) // (its background is the page's)
}

// noteLate has it known of what b's in that there's something late in it, if
// there is in b.
func (b *Box) noteLate() {
	if b.late || b.lateIn {
		for p := b.block(); p != nil && !p.lateIn; p = p.block() { // (inline boxes are gone through with what they're in)
			p.lateIn = true
		}
	}
}

// block is the box b's placed from: the nearest it's in that isn't inline.
func (b *Box) block() *Box {
	p := b.Parent
	for p != nil && p.Kind == Inline {
		p = p.Parent
	}
	return p
}

// carry moves c, out of the flow, with b, which it's in: as what it's placed
// in (if that's in b or b itself) has moved so. (Else it's put in its place
// after: positioned.)
func carry(b, c *Box) {
	if c.placed {
		c.X, c.Y = b.X+c.from[0], b.Y+c.from[1]
		place(c, 0, 0)
	}
}

// holdsAbs says whether all that's out of the flow in b is placed in b, or in
// something in it, whatever's outside: moved with b, it's where it's to be.
func (l *Layout) holdsAbs(b *Box) bool {
	for p := b; p != nil; p = p.Parent {
		if p.cols != nil {
			return false // (how many columns there are goes by what's in them)
		}
	}
	if b.absHeld == 0 {
		b.absHeld = 1
		var look func(p *Box) bool
		look = func(p *Box) bool {
			for _, c := range p.Children {
				if isAbs(c) {
					cb := containingBlock(c)
					for cb != nil && cb != b {
						cb = cb.Parent
					}
					if cb == nil || c.foreign != nil || anchored(c.Style) || c.Parent != nil && c.Parent.lines != nil {
						return false
					}
				}
				if !look(c) {
					return false
				}
			}
			return true
		}
		if !look(b) {
			b.absHeld = 2
		}
	}
	return b.absHeld == 1
}
