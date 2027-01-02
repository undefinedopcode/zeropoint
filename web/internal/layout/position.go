package layout

import (
	"math"
	"slices"
	"strings"

	zl "github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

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
func relOffset(b *Box, cbW, cbH float32) (dx, dy float32) {
	s := b.Style
	if s.Position != "relative" {
		return 0, 0
	}
	b.relIn = [2]float32{cbW, cbH}
	in := s.Inset
	switch {
	case !in[3].IsAuto() && !in[1].IsAuto() && rtlIn(b): // (right wins)
		dx = -in[1].Resolve(cbW)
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
	if b.lr { // (its flow's been turned over)
		dy = -dy
	}
	return dx, dy
}

// inlineShift is how far the relatively positioned inline boxes x is in
// (itself included, if it's one) move it, up to its block.
func inlineShift(x *Box, cbW float32) (dx, dy float32) {
	for ; x != nil && x.Kind != Block && x.Kind != Atomic; x = x.Parent {
		if x.Kind == Inline && x.Style.Position == "relative" {
			in := x.Parent // (what it's in, whose height percentages are of)
			for in != nil && in.Kind != Block && in.Kind != Atomic {
				in = in.Parent
			}
			a, b := relOffset(x, cbW, inlineH(in))
			dx, dy = dx+a, dy+b
		}
	}
	return dx, dy
}

// inlineH is the height percentages are of for the inline boxes in b (-1:
// none that's known).
func inlineH(b *Box) float32 {
	for b != nil && b.Anonymous && b.Parent != nil {
		b = b.Parent
	}
	if b == nil || b.Style == nil || !fixedHeight(b) {
		return -1
	}
	return max(0, b.H-b.B[0]-b.B[2]-b.P[0]-b.P[2])
}

// containingBlock is the box an absolutely positioned box is placed in:
// the nearest ancestor that's positioned (for a fixed one, no matter) or
// holds what's fixed in it (nil: the viewport).
func containingBlock(b *Box) *Box {
	if b.foreign != nil {
		return b.foreign
	}
	if topmost(b) {
		return nil // (whatever it's in)
	}
	fixed := b.Style.Position == "fixed"
	for a := b.Parent; a != nil; a = a.Parent {
		if a.Style == nil || a.Anonymous && a.Pseudo != "scroll-marker-group" && !skips(a) {
			continue
		}
		if !fixed && a.Style.Positioned() || holdsFixed(a) && !(a.Parent == nil && len(a.Style.Transforms) == 0 && !apartFrom(a.Style)) {
			return a
		}
		// (split out of inline boxes: the innermost that holds it)
		for _, p := range a.inPieces {
			if !fixed && p.Style.Positioned() || holdsFixed(p) {
				return p
			}
		}
		if topmost(a) {
			break // (what that's in holds nothing of what's in it)
		}
	}
	return nil
}

// topmost says whether b is the box of something in the top layer.
func topmost(b *Box) bool {
	return b.Pseudo == "backdrop" || b.Node != nil && (b.Node.State&dom.InTop != 0 || dom.IsPicker(b.Node)) && !b.Anonymous
}

// viewFixed says whether b is fixed in the viewport (not in an ancestor
// that holds what's fixed).
func viewFixed(b *Box) bool {
	return b.Style != nil && b.Style.Position == "fixed" && b.Kind != Inline && containingBlock(b) == nil
}

// holdsFixed is HoldsFixed for a box of any kind: of what makes one hold
// them, only a filter does an inline one.
func holdsFixed(b *Box) bool {
	if b.Kind != Inline {
		return HoldsFixed(b.Style)
	}
	s := b.Style
	return len(s.Filters) > 0 || hasBackdrop(s) || willChange(s, "filter", "backdrop-filter")
}

// holding is what of s's is said to hold positioned boxes: 0, nothing;
// 2 if an inline box does too.
func holding(s *style.Style) int {
	switch {
	case len(s.Filters) > 0 || hasBackdrop(s) || willChange(s, "filter", "backdrop-filter"):
		return 2
	case HoldsFixed(s):
		return 1
	}
	return 0
}

// willChange says whether s's will-change names one of props.
func willChange(s *style.Style, props ...string) bool {
	if s.WillChange {
		for _, p := range strings.Split(s.WillChangeText, ",") {
			if slices.Contains(props, strings.TrimSpace(strings.ToLower(p))) {
				return true
			}
		}
	}
	return false
}

// HoldsFixed says whether a box styled s (not an inline one) is the
// containing block of what's fixed, or absolutely positioned, in it: as
// transformed boxes are, and filtered, contained ones.
func HoldsFixed(s *style.Style) bool {
	if len(s.Transforms) > 0 || s.Perspective > 0 || s.Preserve3D || len(s.Filters) > 0 || hasBackdrop(s) ||
		apartFrom(s) || s.ContentVisibility == "auto" || s.ContentVisibility == "hidden" {
		return true
	}
	return willChange(s, "transform", "translate", "rotate", "scale", "filter", "backdrop-filter", "perspective",
		"transform-style", "contain", "offset-path")
}

func hasBackdrop(s *style.Style) bool {
	return len(s.BackdropFilter) > 0 && !strings.EqualFold(s.BackdropFilter[0].Value, "none")
}

// cbRect is the rectangle an absolutely positioned box is placed in, in
// a view w by h: its containing block's padding box, or, in a grid
// container that's its parent, the grid area it says (whose edges, where
// it doesn't, are the padding box's).
func cbRect(b *Box, w, h float32) (cx, cy, cw, ch float32) {
	cb := containingBlock(b)
	if cb == nil {
		cw, ch = w, h
	} else {
		cx, cy, cw, ch = paddingBox(cb)
		if d := legendLead(cb); d > 0 && !inLegend(b, cb) {
			cy, ch = cy+d, max(0, ch-d)
		}
		if g := cb.lines; g != nil {
			cx, cw = g[0].span(b, 0, cb.X, cx, cw)
			cy, ch = g[1].span(b, 1, cb.Y, cy, ch)
		}
	}
	cx, cy, cw, ch = rectIn(b.Parent, cb, cx, cy, cw, ch)
	return cx, cy, cw, ch
}

// rectIn is a rectangle in box to's coordinates (nil: the page's) in
// those of a, in it, inside the turned blocks (vertical.go) between.
func rectIn(a, to *Box, x, y, w, h float32) (float32, float32, float32, float32) {
	for a != nil && a != to && !a.vwrap {
		a = a.Parent
	}
	if a == nil || a == to {
		return x, y, w, h
	}
	x, y, w, h = rectIn(a.Parent, to, x, y, w, h)
	if a.clockwise() {
		return a.X + y - a.Y, a.Y + a.W - (x + w - a.X), h, w
	}
	return a.X + a.H - (y + h - a.Y), a.Y + x - a.X, h, w
}

// rectOut is a rectangle among box a's children in the page's own
// coordinates, out of the turned blocks it's in: rectIn the other way.
func rectOut(a *Box, x, y, w, h float32) (float32, float32, float32, float32) {
	for ; a != nil; a = a.Parent {
		if !a.vwrap {
			continue
		}
		if a.clockwise() {
			x, y, w, h = a.X+a.W-(y-a.Y)-h, a.Y+x-a.X, h, w
		} else {
			x, y, w, h = a.X+y-a.Y, a.Y+a.H-(x-a.X)-w, h, w
		}
	}
	return x, y, w, h
}

// clockwise says which way turned block b is turned.
func (b *Box) clockwise() bool {
	return b.Style == nil || len(b.Style.Transforms) == 0 || b.Style.Transforms[0].N[0] > 0
}

// paddingBox is a placed box's padding box; an inline box's is from where
// its first fragment starts to where its last one ends, as Chrome has it:
// which may leave no width.
func paddingBox(b *Box) (x, y, w, h float32) {
	if b.Kind != Inline {
		return b.X + b.B[3], b.Y + b.B[0], b.W - b.B[1] - b.B[3], b.H - b.B[0] - b.B[2]
	}
	blk := b.Parent
	for blk != nil && blk.Kind == Inline {
		blk = blk.Parent
	}
	first, lr := true, inLR(b) // (lr: its lines go up, turned)
	rtl := blk != nil && blk.Style != nil && blk.Style.Direction == "rtl"
	var x0, y0, x1, y1 float32
	var top *Line
	in := []*Box{blk}
	if (b.NoStart || b.NoEnd) && blk != nil && blk.Anonymous && blk.Parent != nil {
		// (split by blocks in it: from its first piece to its last)
		in = blk.Parent.Children
	}
	for _, blk := range in {
		if blk == nil || len(in) > 1 && !blk.Anonymous {
			continue
		}
		for _, ln := range blk.Lines {
			for i := range ln.Frags {
				f := &ln.Frags[i]
				if f.Kind != FragBox || f.Box.Node != b.Node || b.Node == nil {
					continue
				}
				if first {
					x0, y0, x1, y1, first = f.X, f.Y, f.X+f.W, f.Y+f.H, false
					top = ln
					continue
				}
				switch {
				case ln.Empty: // (what's left of it after a block)
				case ln == top: // (its pieces on one line, bidi's)
					x0, y0, x1, y1 = min(x0, f.X), min(y0, f.Y), max(x1, f.X+f.W), max(y1, f.Y+f.H)
				default:
					if rtl {
						x0 = f.X
					} else {
						x1 = f.X + f.W
					}
					if lr {
						y0 = f.Y
					} else {
						y1 = f.Y + f.H
					}
				}
			}
		}
	}
	if first {
		return blk.X, blk.Y, 0, 0
	}
	s := b.Style
	above, below := sideW(s, 0), sideW(s, 2)
	if lr {
		above, below = below, above
	}
	x, y, w, h = x0+sideW(s, 3), y0+above, x1-x0-sideW(s, 1)-sideW(s, 3), y1-y0-above-below
	if w < 0 && rtl {
		x += w
	}
	return x, y, max(0, w), max(0, h)
}

// positioned lays out the absolutely positioned boxes, outer ones first
// (the ones in them are laid out with them, then placed in turn).
func (l *Layout) positioned(p *Page) {
	var abs []*Box
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.sig != 0 && !b.abs {
			return // (none in it)
		}
		if b.Kind != Inline && b.Kind != Text {
			if !b.anew && b.placed && l.holdsAbs(b) {
				return // (they're where they were in it)
			}
			b.anew = false
		}
		for _, c := range b.Children {
			if isAbs(c) {
				abs = append(abs, c)
				l.inPlace(p, c)
			}
			walk(c) // (after it: it may have been laid out again)
		}
	}
	walk(p.Root)
	if len(abs) > 0 {
		moreColumns(abs)
	}
}

// inPlace lays out c, out of the flow, where it's placed.
func (l *Layout) inPlace(p *Page, c *Box) {
	if anchored(c.Style) {
		p.Root.settleAll() // (it goes by where others are)
	}
	in := c.block()
	if in != nil {
		in.settleTo()
	}
	if c.foreign != nil {
		placeForeign(c)
	}
	cx, cy, cw, ch := cbRect(c, p.W, p.H)
	l.absolute(c, cx, cy, max(0, cw), max(0, ch))
	if in != nil {
		c.from = [2]float32{c.X - in.X, c.Y - in.Y}
	}
	c.noteLate()
}

// absolute lays out an absolutely positioned box in a containing block
// (cx, cy, cw, ch), from its static position, and places it.
func (l *Layout) absolute(b *Box, cx, cy, cw, ch float32) {
	b.anchorStyle, b.areaIn, b.follow, b.hidden = nil, [4]float32{}, nil, false
	if p := b.Parent; p != nil && p.lines != nil && containingBlock(b) == p {
		// (from its grid area, not the content box)
		b.sx, b.sy, b.staticSpace = cx, cy, [2]float32{cw, ch}
	}
	if topmost(b) {
		// As if it were the page's own: at its start.
		b.sx, b.sy, b.staticSpace, b.staticSafe = cx, cy, [2]float32{cw, ch}, [2]uint8{}
		b.staticAlign = pageStart(b)
	}
	if anchored(b.Style) {
		l.anchoredAbsolute(b, cx, cy, cw, ch)
		return
	}
	l.absoluteIn(b, cx, cy, cw, ch)
}

// pageStart is which corner of the page is its start, in the flow b is in,
// which may be turned.
func pageStart(b *Box) (at [2]float32) {
	r := b
	var turns []*Box // (innermost first)
	for ; r.Parent != nil; r = r.Parent {
		if r.vwrap {
			turns = append(turns, r)
		}
	}
	if s := r.Style; s != nil {
		var end float32
		if s.Direction == "rtl" {
			end = 1
		}
		switch s.WritingMode {
		case "vertical-rl", "sideways-rl":
			at = [2]float32{1, end}
		case "vertical-lr":
			at = [2]float32{0, end}
		case "sideways-lr":
			at = [2]float32{0, 1 - end}
		default:
			at = [2]float32{end, 0}
		}
	}
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].clockwise() {
			at = [2]float32{at[1], 1 - at[0]}
		} else {
			at = [2]float32{1 - at[1], at[0]}
		}
	}
	return at
}

// staticShift is how far b, size big across (axis 0) or down, goes along
// the room there is for it in its static position.
func (b *Box) staticShift(axis int, size float32) float32 {
	free, at := b.staticSpace[axis]-size, b.staticAlign[axis]
	if safe := b.staticSafe[axis]; free < 0 && safe != 0 && safe != staticInside {
		at = float32(safe - 1)
	}
	return free * at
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

	// How it's aligned in the room its insets leave, if they say both.
	cbRTL := false
	if cb := containingBlock(b); cb != nil && cb.Style != nil {
		cbRTL = cb.Style.Direction == "rtl"
	}
	lr := inLR(b)
	// Insets that cross leave no room, where the start one is.
	if lok && rok && left+right > cw {
		if cbRTL {
			left = cw - right
		} else {
			right = cw - left
		}
	}
	if tok && bok && top+bottom > ch {
		if lr {
			top = ch - bottom
		} else {
			bottom = ch - top
		}
	}
	var at [2]float32
	var says, unsafe [2]bool
	if lok && rok {
		at[0], says[0], unsafe[0] = selfAlign(s.JustifySelf, cbRTL, s.Direction == "rtl")
	}
	if tok && bok {
		at[1], says[1], unsafe[1] = selfAlign(s.AlignSelf, lr, lr)
	}
	stretch := func(v string) bool { return lastWord(v) == "stretch" }
	room := cw - left - right - b.M[1] - b.M[3] - hz
	if staticH && b.staticAlign[0] == 1 && b.staticSafe[0] == 0 {
		// (it goes left from there)
		room = left + b.staticSpace[0] - b.M[1] - b.M[3] - hz
	}
	roomH := max(0, ch-top-bottom-b.M[0]-b.M[2]-vt)
	if staticV && b.staticAlign[1] == 1 && b.staticSafe[1] == 0 {
		// (it goes up from there: a vertical-lr flow's)
		roomH = max(0, top+b.staticSpace[1]-b.M[0]-b.M[2]-vt)
	}
	// Centred on where it'd be, it has room as far as the nearer edge, and as
	// far the other way.
	about := func(axis int, start, size float32) (float32, bool) {
		if b.staticAlign[axis] != .5 || b.staticSafe[axis] == staticInside {
			return 0, false
		}
		c := start + b.staticSpace[axis]/2
		return 2 * max(0, min(c, size-c)), true
	}
	if staticH {
		if v, ok := about(0, left, cw); ok {
			room = v - b.M[1] - b.M[3] - hz
		}
	}
	if staticV {
		if v, ok := about(1, top, ch); ok {
			roomH = max(0, v-b.M[0]-b.M[2]-vt)
		}
	}
	b.roomH = &roomH
	defer func() { b.roomH = nil }()
	fillW := lok && rok && s.Width.IsAuto() && !s.Width.IsCalcSize() && !says[0] && (!isTable(b) || stretch(s.JustifySelf))

	// The height, if it's known before the content.
	if !tok || !bok {
		if h := l.uprightLength(b, cw, ch); h >= 0 {
			defer l.tallFor(b, h)()
			s = b.Style
		}
	}
	fh := float32(-1)
	ratio := b.Replaced == nil && s.AspectRatio > 0
	switch v := usedHeight(b, s.Height, ch); {
	case b.Replaced != nil:
	case definite(v, ch):
		fh = contentSize(b, v, ch, false)
	case tok && bok && s.Height.IsAuto() && !s.Height.IsCalcSize() && !says[1] && (!isTable(b) || stretch(s.AlignSelf)) &&
		(!ratio || stretch(s.AlignSelf) || !fillW && s.Width.IsAuto()):
		fh = roomH
	}
	if tok && bok && !says[1] && s.Height.Kind == style.Auto && s.Height.IsCalcSize() {
		// (calc-size(auto, …): auto is the room)
		if v, ok := s.Height.CalcSize(roomH+boxAdd(b, false), ch); ok {
			fh = max(0, v-boxAdd(b, false))
		}
	}
	if fh >= 0 {
		fh = l.clampH(b, fh, ch)
	}
	if fh >= 0 && l.hangs(b) {
		defer l.tallNow(b, fh)()
	}
	if ratio && fillW && definite(usedHeight(b, s.Height, ch), ch) && !stretch(s.JustifySelf) {
		fillW = false // (its ratio gives it)
	}
	field := b.Replaced != nil && b.Replaced.Control != ""
	fillW = fillW && (b.Replaced == nil || field || stretch(s.JustifySelf))
	fillH := b.Replaced != nil && tok && bok && s.Height.IsAuto() && !s.Height.IsCalcSize() && !says[1] && (field || stretch(s.AlignSelf))
	if b.Replaced != nil && (fillW || fillH) {
		// (a form control fills the room, as a block does; an image is its
		// own size, unless it's stretched)
		st := *s
		if fillW {
			st.Width = style.Px(max(0, room) + boxAdd(b, true))
		}
		if fillH {
			st.Height = style.Px(roomH + boxAdd(b, false))
		}
		own := b.Style
		b.Style = &st
		defer func() { b.Style = own }()
	}

	// The width, and the horizontal margins left auto.
	var w float32
	if b.Replaced != nil {
		r := room
		b.roomW = &r // (for a picture that's no size of its own)
		w, _ = l.replacedSize(b, cw, ch)
	} else {
		v := l.usedWidth(b, s.Width, cw, room, true)
		if lok && rok && !says[0] && s.Width.Kind == style.Auto {
			if c, ok := s.Width.CalcSize(max(0, room)+boxAdd(b, true), cw); ok {
				v = style.Px(c)
			}
		}
		switch {
		case v.Kind == style.Fixed:
			w = contentSize(b, v, cw, true)
		case fillW:
			w = ratioLimits(b, room, ch)
		case ratio && fh >= 0:
			w = l.ratioFloor(b, ratioWidth(b, fh))
		case orthogonal(b) && !isTable(b) && s.Width.Kind == style.Auto:
			// (what its lines take, as long as its height or the room)
			h := fh
			if h < 0 {
				h = float32(math.NaN())
			}
			w = l.measureAcross(b, float32(math.NaN()), h, cw, zl.Definite(roomH))[0]
		default:
			if isTable(b) {
				room = min(room, cw-hz) // (no wider than what it's placed in, wherever that starts)
			}
			w = ratioLimits(b, l.fitWidth(b, cw, room), ch)
		}
		w = max(l.clampW(b, w, cw, room), l.tableNeeds(b))
	}
	w = max(0, w)
	if lok && rok {
		free := cw - left - right - w - hz - b.M[1] - b.M[3]
		la, ra := s.Margin[3].IsAuto(), s.Margin[1].IsAuto()
		switch {
		case la && ra:
			if free >= 0 {
				b.M[3], b.M[1] = free/2, free/2
			} else if cbRTL {
				b.M[3] = free
			} else {
				b.M[1] = free
			}
		case la:
			b.M[3] = free
		case ra:
			b.M[1] = free
		default:
			left += alignIn(free, at[0], unsafe[0], left, right, cbRTL)
		}
	}
	if !lok {
		left = cw - right - w - hz - b.M[1] - b.M[3]
	}
	if staticH && (b.staticAlign[0] != 0 || b.staticSafe[0] != 0) {
		outer := w + hz + b.M[1] + b.M[3]
		left += b.staticShift(0, outer)
		if b.staticSafe[0] == staticInside {
			if lo, hi := float32(0), cw-outer; cbRTL {
				left = min(max(left, lo), hi)
			} else {
				left = max(min(left, hi), lo)
			}
		}
	}

	b.forced = &[2]float32{-1, fh}
	if b.Replaced == nil {
		b.forced[0] = w
	}
	m := b.M
	l.block(b, cw, ch, false, nil, 0, 0)
	b.forced, b.roomW = nil, nil
	b.M = m // as worked out above, auto ones included
	if b.lr {
		b.flipped = true
		b.B[0], b.B[2] = b.B[2], b.B[0]
		b.P[0], b.P[2] = b.P[2], b.P[0]
		flipBlock(b)
	}
	if tok && bok {
		free := ch - top - bottom - b.H - b.M[0] - b.M[2]
		ta, ba := s.Margin[0].IsAuto(), s.Margin[2].IsAuto()
		switch {
		case ta && ba:
			b.M[0], b.M[2] = free/2, free/2 // (below 0 too)
		case ta:
			b.M[0] = free
		case ba:
			b.M[2] = free
		default:
			top += alignIn(free, at[1], unsafe[1], top, bottom, lr)
		}
	}
	if !tok {
		top = ch - bottom - b.H - b.M[0] - b.M[2]
	}
	if staticV && (b.staticAlign[1] != 0 || b.staticSafe[1] != 0) {
		top += b.staticShift(1, b.H+b.M[0]+b.M[2])
		if b.staticSafe[1] == staticInside {
			top = max(top, 0)
		}
	}
	b.X, b.Y = cx+left+b.M[3], cy+top+b.M[0]
	// (Moved with what it's in, and what it's placed in, it's as it was to
	// them.)
	same := b.placed && b.pw == b.W && b.ph == b.H && !b.lr
	moved := place(b, 0, 0)
	if at := b.placedAt(); moved && !same || !near4(at, b.offs) { // (they may have moved, and not it)
		b.offs = at
		unseen(b)
	}
}

// placedAt is where b is from its parent, and from what it's placed in.
func (b *Box) placedAt() (at [4]float32) {
	at = [4]float32{b.X, b.Y, b.X, b.Y}
	p := b.Parent
	for p != nil && p.Kind == Inline {
		p = p.Parent
	}
	if p != nil {
		at[0], at[1] = b.X-p.X, b.Y-p.Y
	}
	cb := containingBlock(b)
	for cb != nil && cb.Kind == Inline {
		cb = cb.Parent
	}
	if cb != nil {
		at[2], at[3] = b.X-cb.X, b.Y-cb.Y
	}
	return at
}

func near4(a, b [4]float32) bool {
	for i := range a {
		if abs32(a[i]-b[i]) > 0.01 {
			return false
		}
	}
	return true
}

// inLR says whether absolutely positioned b is in a vertical-lr flow
// (turned, its start is at the bottom: what's in the flow is flipped
// before b is laid out).
func inLR(b *Box) bool {
	for q := b.Parent; q != nil; q = q.Parent {
		if q.vwrap {
			return q.Parent != nil && q.Parent.Style != nil && q.Parent.Style.WritingMode == "vertical-lr"
		}
	}
	return false
}

// alignIn is how far along a box goes in the room its insets (before and
// after) leave it, free of it left over: at says where. Unless it may
// overflow, it's kept in the containing block, its start edge (the far
// one if rev) at the least.
func alignIn(free, at float32, unsafe bool, before, after float32, rev bool) float32 {
	d := free * at
	if unsafe || free >= 0 {
		return d
	}
	lo, hi := min(0, -before), max(free, free+after)
	if rev {
		return min(max(d, lo), hi)
	}
	return max(min(d, hi), lo)
}

// PctBase is the width and height that percentages of positioned box b's
// insets are of, as its own style has the sides (h < 0: it has none).
func (pg *Page) PctBase(b *Box) (w, h float32) {
	pg.settled()
	if isSticky(b) {
		size := [2]float32{}
		for axis := range size {
			at := [4]float32{0, 0, pg.W, pg.H}
			if sc, _ := pg.stickyScroller(b, axis); sc != nil {
				x, y, w, h := sc.ContentBox()
				at = [4]float32{x, y, w, h}
				at = turnedInto(b, sc, at)
			} else {
				at = turnedInto(b, nil, at)
			}
			size[axis] = at[2+axis]
		}
		w, h = size[0], size[1]
	} else if isAbs(b) {
		_, _, w, h = cbRect(b, pg.W, pg.H)
		w, h = w-b.areaIn[1]-b.areaIn[3], h-b.areaIn[0]-b.areaIn[2]
	} else {
		w, h = b.relIn[0], b.relIn[1]
	}
	if way, _ := turnedIn(b); way != 0 {
		w, h = h, w
	}
	return w, h
}

// UsedInsets are absolutely positioned box b's insets as laid out (top,
// right, bottom, left: from its containing block's padding box to its
// margin box), for an auto inset's resolved value. Not ok for a box
// that isn't absolutely positioned.
func (pg *Page) UsedInsets(b *Box) ([4]float32, bool) {
	pg.settled()
	if b == nil || b.Style == nil || !isAbs(b) {
		return [4]float32{}, false
	}
	cx, cy, cw, ch := cbRect(b, pg.W, pg.H)
	x0, y0 := b.X-b.M[3], b.Y-b.M[0]
	x1, y1 := b.X+b.W+b.M[1], b.Y+b.H+b.M[2]
	in := [4]float32{y0 - cy, cx + cw - x1, cy + ch - y1, x0 - cx}
	for i := range in {
		in[i] -= b.areaIn[i]
	}
	if b.vstyle != nil {
		// (as its own style has the sides: swapStyle)
		for a := b.Parent; a != nil; a = a.Parent {
			if a.vwrap {
				by := 3
				if a.clockwise() {
					by = 1
				}
				got := in
				for i := range 4 {
					in[(i+by)%4] = got[i]
				}
				break
			}
		}
	}
	return in, true
}
