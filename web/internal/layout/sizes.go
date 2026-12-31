package layout

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Sizes said by keyword: min-content, max-content, fit-content, stretch,
// and calc-size() of them.

// keyword says whether v is one (not a length or percentage, or auto,
// none or the like).
func keyword(v style.Length) bool {
	switch v.Kind {
	case style.MinContent, style.MaxContent, style.FitContent, style.Stretch:
		return true
	}
	return v.IsCalcSize()
}

func anyKeyword(vs ...style.Length) bool { return slices.ContainsFunc(vs, keyword) }

// boxAdd is what b's box-sizing box is bigger than its content box by.
func boxAdd(b *Box, horizontal bool) float32 {
	if b.Style.BoxSizing != "border-box" {
		return 0
	}
	if horizontal {
		return b.B[1] + b.B[3] + b.P[1] + b.P[3]
	}
	return b.B[0] + b.B[2] + b.P[0] + b.P[2]
}

// usedWidth is v, b's width (main), min-width or max-width, as a length
// if it's a keyword: in a containing block cbW wide that leaves b's
// content avail (cbW < 0: not known; what it depends on is auto then).
// Other values are as they are.
func (l *Layout) usedWidth(b *Box, v style.Length, cbW, avail float32, main bool) style.Length {
	if !keyword(v) {
		return v
	}
	var w float32
	switch v.Kind {
	case style.MinContent:
		w, _ = l.preferred(b)
	case style.MaxContent:
		_, w = l.preferred(b)
	case style.FitContent:
		w = l.fitWidth(b, cbW, avail)
	case style.Stretch:
		if cbW < 0 {
			return style.Length{Kind: style.Auto}
		}
		w = avail
	case style.Auto:
		if main {
			if cbW < 0 || shrinks(b) || isItem(b) {
				w = l.fitWidth(b, cbW, avail)
			} else {
				w = avail
			}
		}
	}
	w = max(0, w) + boxAdd(b, true)
	if c, ok := v.CalcSize(w, cbW); ok {
		w = c
	}
	return style.Px(w)
}

// fitWidth is b's fit-content width: what it takes, up to what there is,
// its min-content width at least.
func (l *Layout) fitWidth(b *Box, cbW, avail float32) float32 {
	mn, mx := l.preferred(b)
	if cbW < 0 {
		return mx
	}
	return min(max(mn, avail), mx)
}

// usedHeight is v, b's height, min-height or max-height, as a length if
// it's stretch in a containing block of a known height cbH (< 0: not),
// and auto if it isn't known. Other keywords are its content's height,
// which its layout finds (contentHeights).
func usedHeight(b *Box, v style.Length, cbH float32) style.Length {
	if v.Kind != style.Stretch {
		return v
	}
	if cbH = realH(b, cbH); cbH < 0 {
		return style.Length{Kind: style.Auto}
	}
	room := cbH - b.B[0] - b.B[2] - b.P[0] - b.P[2]
	switch {
	case b.roomH != nil:
		room = *b.roomH
	case b.Kind == Block && !isFloat(b) && !isAbs(b) && !isItem(b):
		// (those of its margins that may collapse with what it's in don't
		// count)
		top, bottom := keepsMargins(b)
		if top {
			room -= b.M[0]
		}
		if bottom {
			room -= b.M[2]
		}
	default:
		room -= b.M[0] + b.M[2]
	}
	h := max(0, room) + boxAdd(b, false)
	if c, ok := v.CalcSize(h, cbH); ok {
		h = c
	}
	return style.Px(h)
}

// keepsMargins says whether the block b is in keeps the margins of what's
// in it from getting out of it: at its top, and at its bottom.
func keepsMargins(b *Box) (top, bottom bool) {
	p := b.Parent
	for p != nil && (p.Kind == Inline || p.Anonymous && !p.vwrap && p.Kind == Block && p.Parent != nil && !bfcRoot(p, false)) {
		p = p.Parent
	}
	if p == nil || p.Style == nil || p.vwrap || bfcRoot(p, p.Parent == nil) {
		return true, true
	}
	return p.B[0]+p.P[0] > 0, p.B[2]+p.P[2] > 0
}

// realH is cbH, the height b's percentages are of, if it's its container's
// own, or -1 if that only passed it on (quirks mode's, which is for
// percentage heights alone).
func realH(b *Box, cbH float32) float32 {
	for p := b.Parent; p != nil; p = p.Parent {
		if p.passes {
			return -1
		}
		if !p.Anonymous && p.Kind != Inline {
			break
		}
	}
	return cbH
}

// contentHeights is content height h of b (or what its height says, if
// said) with what height, min-height and max-height make of its content's
// height nat, where they're keywords of it.
func contentHeights(b *Box, h, nat, cbH float32) float32 {
	s, add := b.Style, boxAdd(b, false)
	of := func(v style.Length, size float32) (float32, bool) {
		switch v.Kind {
		case style.MinContent, style.MaxContent, style.FitContent, style.Auto:
		default:
			return 0, false
		}
		if v.IsCalcSize() {
			c, ok := v.CalcSize(size, cbH)
			return max(0, c-add), ok
		}
		return size - add, v.Kind != style.Auto
	}
	if v, ok := of(s.Height, nat+add); ok && s.Height.IsCalcSize() {
		h = v
	}
	if v, ok := of(s.MaxHeight, nat+add); ok {
		h = min(h, v)
	}
	size := nat + add
	if s.MinHeight.Kind == style.Auto {
		size = 0
	}
	if v, ok := of(s.MinHeight, size); ok {
		h = max(h, v)
	}
	return h
}

// ratioWidth is the content width a box h tall (its content) has by its
// aspect-ratio (as ratioHeight).
func ratioWidth(b *Box, h float32) float32 {
	return max(0, (h+ratioAdd(b, false))*b.Style.AspectRatio-ratioAdd(b, true))
}

// ratioAdd is what b's content box lacks of the box its aspect-ratio is
// of: its box-sizing's, or with auto the content box.
func ratioAdd(b *Box, horizontal bool) float32 {
	if b.Style.AspectAuto {
		return 0
	}
	return boxAdd(b, horizontal)
}

// overruns says whether something in b goes further down than bottom.
func overruns(b *Box, bottom float32) bool {
	for _, c := range b.Children {
		if !isAbs(c) && (c.Y+c.H+c.M[2] > bottom+eps || c.H+c.M[0]+c.M[2] > bottom-b.B[0]-b.B[2]-b.P[0]-b.P[2]+eps) {
			return true
		}
	}
	return false
}

// byRatio is b's content width by its aspect-ratio, if its width is auto
// and its height is known (in a containing block cbH tall, < 0: not
// known); at least what's in it takes, if its min-width is auto.
func (l *Layout) byRatio(b *Box, cbH float32) (float32, bool) {
	s := b.Style
	if s.AspectRatio <= 0 || b.Replaced != nil {
		return 0, false
	}
	hl := usedHeight(b, s.Height, cbH)
	if !definite(hl, cbH) {
		return 0, false
	}
	return l.ratioFloor(b, ratioWidth(b, l.clampH(b, contentSize(b, hl, cbH, false), cbH))), true
}

// unscrolled says whether what's too big for a box of style s isn't scrolled
// to in an axis (0: across): it has an automatic minimum size there. (One
// that clips it in one axis may scroll in the other.)
func unscrolled(s *style.Style, axis int) bool {
	o := [2]string{s.OverflowX, s.OverflowY}[axis]
	return o == "visible" || o == "clip" || s.OverflowClip>>axis&1 != 0
}

// ratioFloor is width w, which b has by its aspect-ratio, or what's in
// it takes if that's more (its automatic minimum).
func (l *Layout) ratioFloor(b *Box, w float32) float32 {
	if s := b.Style; s.MinWidth.Kind == style.Auto && unscrolled(s, 0) {
		mn, _ := l.contentWidths(b)
		if m := s.MaxWidth; m.Kind == style.Fixed && !m.HasPct() {
			mn = min(mn, contentSize(b, m, 0, true))
		}
		w = max(w, mn)
	}
	return w
}

// ratioLimits is auto width w of a box with an aspect-ratio and an auto
// height within what its min- and max-height come to by it.
func ratioLimits(b *Box, w, cbH float32) float32 {
	s := b.Style
	if s.AspectRatio <= 0 || b.Replaced != nil || definite(usedHeight(b, s.Height, cbH), cbH) {
		return w
	}
	if m := usedHeight(b, s.MaxHeight, cbH); definite(m, cbH) {
		w = min(w, ratioWidth(b, contentSize(b, m, cbH, false)))
	}
	if m := usedHeight(b, s.MinHeight, cbH); definite(m, cbH) {
		w = max(w, ratioWidth(b, contentSize(b, m, cbH, false)))
	}
	return w
}

// selfAlign is an absolutely positioned box's align-self or justify-self
// v in an axis: where it goes in the room its insets leave, as a fraction
// (0: the left or the top), whether it says (not normal or stretch: the
// box is then as big as its content, not as the room), and whether it may
// overflow. rev and selfRev: its containing block's, and its own, start is
// at the right (or bottom).
func selfAlign(v string, rev, selfRev bool) (at float32, says, unsafe bool) {
	start, end := float32(0), float32(1)
	if rev {
		start, end = 1, 0
	}
	at = start
	switch lastWord(v) {
	case "center", "anchor-center":
		at = 0.5
	case "end", "flex-end":
		at = end
	case "start", "flex-start":
	case "baseline":
		if len(v) > 8 && v[:4] == "last" {
			at = end
		}
	case "self-start", "self-end":
		at = 0
		if selfRev != (lastWord(v) == "self-end") {
			at = 1
		}
	case "left":
		at = 0
	case "right":
		at = 1
	default:
		return start, false, true
	}
	return at, true, len(v) > 7 && v[:6] == "unsafe"
}
