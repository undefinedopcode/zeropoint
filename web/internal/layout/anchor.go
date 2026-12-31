package layout

// Anchor positioning: an absolutely positioned box's insets, sizes and
// margins can be had from another box's (its anchor's) with anchor() and
// anchor-size(), and position-area puts it in a region of its containing
// block next to its default anchor (position-anchor's, or its implicit
// anchor: a popover's invoker). The box is laid out with a style that has
// them resolved.

import (
	"cmp"
	"golang.org/x/net/html/atom"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// anchorIndex is the tree's anchors: the boxes with anchor-name, by
// name in tree order, and each box's place in tree order.
type anchorIndex struct {
	named map[string][]*Box
	order map[*Box]int
	boxOf map[*dom.Node]*Box
}

func (l *Layout) anchorIndex() *anchorIndex {
	if l.anchors != nil {
		return l.anchors
	}
	ix := &anchorIndex{named: map[string][]*Box{}, order: map[*Box]int{}, boxOf: map[*dom.Node]*Box{}}
	var walk func(b *Box)
	walk = func(b *Box) {
		if _, seen := ix.order[b]; seen {
			return
		}
		ix.order[b] = len(ix.order)
		if (!b.Anonymous || b.Pseudo == "before" || b.Pseudo == "after" || strings.HasPrefix(b.Pseudo, "scroll-")) && (b.Kind == Block || b.Kind == Atomic || b.Kind == Inline) {
			if _, ok := ix.boxOf[b.Node]; !ok && b.Node != nil && b.Pseudo == "" {
				ix.boxOf[b.Node] = b
			}
			if s := b.Style; s != nil && s.AnchorName != "" && s.AnchorName != "none" {
				for _, n := range strings.Split(s.AnchorName, ", ") {
					ix.named[n] = append(ix.named[n], b)
				}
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
	for _, r := range l.roots {
		if r != nil {
			walk(r)
		}
	}
	l.anchors = ix
	return ix
}

// anchored says whether s positions its box by an anchor (or has
// position fallbacks).
func anchored(s *style.Style) bool {
	if s == nil {
		return false
	}
	if s.PositionArea != "" && s.PositionArea != "none" || s.PositionTryFallbacks != "" && s.PositionTryFallbacks != "none" {
		return true // (fallbacks: any absolutely positioned box has them)
	}
	if lastWord(s.JustifySelf) == "anchor-center" || lastWord(s.AlignSelf) == "anchor-center" ||
		strings.HasPrefix(s.PositionAnchor, "--") || s.PositionAnchor == "auto" || // (its containing block's what scrolls)
		strings.Contains(s.PositionVisibility, "no-overflow") {
		return true
	}
	for _, x := range []style.Length{s.Inset[0], s.Inset[1], s.Inset[2], s.Inset[3], s.Width, s.Height,
		s.MinWidth, s.MinHeight, s.MaxWidth, s.MaxHeight, s.Margin[0], s.Margin[1], s.Margin[2], s.Margin[3]} {
		if x.HasAnchor() {
			return true
		}
	}
	return false
}

// anchorFor is the anchor box b's name refers to ("" for its default
// anchor), or nil: of the boxes with that anchor name, the last in tree
// order before b that isn't in b.
func (l *Layout) anchorFor(b *Box, name string) *Box {
	ix := l.anchorIndex()
	if name == "" {
		switch pa := b.Style.PositionAnchor; {
		case strings.HasPrefix(pa, "--"):
			name = pa
		case pa != "auto" && !(pa == "normal" && b.Style.PositionArea != "" && b.Style.PositionArea != "none"):
			return nil // (normal, the initial value, is auto with a position-area)
		default:
			if b.Pseudo != "" && b.Pseudo != "backdrop" && b.Node != nil {
				// (a pseudo-element's is the element it's of)
				if a := ix.boxOf[b.Node]; a != nil && a != containingBlock(b) {
					return a
				}
				return nil
			}
			if l.ImplicitAnchor == nil || b.Node == nil {
				return nil
			}
			if n := l.ImplicitAnchor(b.Node); n != nil {
				if a := ix.boxOf[n]; a != nil && !within(a, b) {
					return a
				}
			}
			return nil
		}
	}
	at, ok := ix.order[b]
	cb := containingBlock(b) // (nil: the initial containing block, or the viewport)
	if cb != nil && cb.Node != nil && cb.Node.Is(atom.Html) {
		cb = nil
	}
	var best *Box
	for _, a := range ix.named[name] {
		if a == b || within(a, b) {
			continue
		}
		if cb != nil && (a == cb || !within(a, cb) && !(cb.Kind == Inline && cb.Node != nil && a.Node != nil && a.Node != cb.Node && cb.Node.Contains(a.Node))) {
			continue // (an anchor is in the containing block)
		}
		if a.Node != nil && b.Node != nil && a.Node.RootOf() != b.Node.RootOf() {
			continue // (names are the tree's they're in)
		}
		if inTop(a) && !inTop(b) {
			continue // (laid out after what's under the top layer)
		}
		if ok && ix.order[a] > at && isAbs(a) {
			continue // (not laid out yet)
		}
		best = a
	}
	return best
}

// inTop says whether b is in the top layer, or in something that is.
func inTop(b *Box) bool {
	for ; b != nil; b = b.Parent {
		if topmost(b) {
			return true
		}
	}
	return false
}

// within says whether a is b or in it.
func within(a, b *Box) bool {
	for x := a; x != nil; x = x.Parent {
		if x == b {
			return true
		}
	}
	return false
}

// anchoredAbsolute lays out absolutely positioned b, which is positioned
// by an anchor, in its containing block (cx, cy, cw, ch).
func (l *Layout) anchoredAbsolute(b *Box, cx, cy, cw, ch float32) {
	orig := b.Style
	defer func() { b.Style = orig }()
	b.tried = ""
	fits, _ := l.anchoredTry(b, orig, cx, cy, cw, ch)
	defer func() { l.showIf(b, orig, fits) }()
	if fits || orig.PositionTryFallbacks == "" || orig.PositionTryFallbacks == "none" {
		return
	}
	// It overflows: the first of its fallbacks it fits with (in
	// position-try-order's order), or as it was.
	var opts []*style.Style
	names := map[*style.Style]string{}
	for _, opt := range strings.Split(orig.PositionTryFallbacks, ", ") {
		if s, ok := tryOption(orig, opt); ok {
			opts = append(opts, s)
			names[s] = opt
		}
	}
	if axis := tryOrderAxis(b, orig); axis >= 0 && len(opts) > 1 {
		size := make(map[*style.Style]float32, len(opts))
		for _, s := range opts {
			_, cb := l.anchoredTry(b, s, cx, cy, cw, ch)
			size[s] = cb[axis]
		}
		slices.SortStableFunc(opts, func(a, c *style.Style) int { return cmp.Compare(size[c], size[a]) })
	}
	for _, s := range opts {
		if fits, _ = l.anchoredTry(b, s, cx, cy, cw, ch); fits {
			b.tried = names[s]
			return
		}
	}
	l.anchoredTry(b, orig, cx, cy, cw, ch)
}

// tryOrderAxis is the axis position-try-order sorts the options by (0
// width, 1 height; -1: normal, in their order).
func tryOrderAxis(b *Box, s *style.Style) int {
	vertical := false // (by its containing block's lines)
	if cb := containingBlock(b); cb != nil && cb.Style != nil {
		vertical = turn(flowOf(cb)) != 0
	}
	switch s.PositionTryOrder {
	case "most-width":
		return 0
	case "most-height":
		return 1
	case "most-inline-size":
		if vertical {
			return 1
		}
		return 0
	case "most-block-size":
		if vertical {
			return 0
		}
		return 1
	}
	return -1
}

// tryOption is style s with position option opt (a position-area, or
// try tactics) applied; not ok for an @position-try rule's.
func tryOption(s *style.Style, opt string) (*style.Style, bool) {
	ws := strings.Fields(opt)
	if strings.HasPrefix(ws[0], "--") {
		// An @position-try rule's style (none: not an option), then its
		// tactics.
		t := s.PositionTries[ws[0]]
		if t == nil {
			return nil, false
		}
		s, ws = t, ws[1:]
		if len(ws) == 0 {
			return t, true
		}
	}
	c := *s
	if !strings.HasPrefix(ws[0], "flip-") {
		c.PositionArea = opt
		return &c, true
	}
	for _, t := range ws {
		c.PositionArea = style.FlipArea(c.PositionArea, t)
		pairs := [][2]int{}
		sides := map[string]string{}
		switch t {
		case "flip-x", "flip-inline":
			pairs = [][2]int{{1, 3}}
			sides = map[string]string{"left": "right", "right": "left", "start": "end", "end": "start", "self-start": "self-end", "self-end": "self-start"}
		case "flip-y", "flip-block":
			pairs = [][2]int{{0, 2}}
			sides = map[string]string{"top": "bottom", "bottom": "top", "start": "end", "end": "start", "self-start": "self-end", "self-end": "self-start"}
		case "flip-start":
			pairs = [][2]int{{0, 3}, {1, 2}}
			sides = map[string]string{"top": "left", "left": "top", "bottom": "right", "right": "bottom"}
			c.Width, c.Height = c.Height, c.Width
			c.MinWidth, c.MinHeight = c.MinHeight, c.MinWidth
			c.MaxWidth, c.MaxHeight = c.MaxHeight, c.MaxWidth
		}
		switch t {
		case "flip-x", "flip-inline":
			c.JustifySelf = flipSelf(c.JustifySelf)
		case "flip-y", "flip-block":
			c.AlignSelf = flipSelf(c.AlignSelf)
		case "flip-start":
			switch ltr := c.Direction != "rtl"; lastWord(c.JustifySelf) {
			case "left", "right":
				c.JustifySelf = "self-end"
				if ltr == (lastWord(s.JustifySelf) == "left") {
					c.JustifySelf = "self-start"
				}
			}
			c.JustifySelf, c.AlignSelf = c.AlignSelf, c.JustifySelf
		}
		for _, p := range pairs {
			c.Inset[p[0]], c.Inset[p[1]] = c.Inset[p[1]], c.Inset[p[0]]
			c.Margin[p[0]], c.Margin[p[1]] = c.Margin[p[1]], c.Margin[p[0]]
		}
		for i := range 4 {
			// (a flip along one axis changes the insets on that axis)
			if (t == "flip-x" || t == "flip-inline") && (i == 0 || i == 2) || (t == "flip-y" || t == "flip-block") && (i == 1 || i == 3) {
				continue
			}
			c.Inset[i] = c.Inset[i].MapAnchors(func(a style.AnchorRef) style.AnchorRef {
				if o, ok := sides[a.Side]; ok && !a.Size {
					a.Side = o
				} else if a.Side == "%" && t != "flip-start" {
					a.Pct = 100 - a.Pct
				}
				return a
			})
		}
	}
	return &c, true
}

// anchoredTry lays b out with style orig's anchor functions resolved and
// its position-area applied, reporting whether it fits in its containing
// block (the area, with one).
func (l *Layout) anchoredTry(b *Box, orig *style.Style, cx, cy, cw, ch float32) (fits bool, imcb [2]float32) {
	s := *orig
	b.areaIn = [4]float32{}
	b.follow = nil
	own := l.anchorFor(b, "")
	if own != nil {
		l.followed(b, own, orig)
		cx, cy, cw, ch = scrollRoom(b, cx, cy, cw, ch)
	}
	ox, oy, ow, oh := cx, cy, cw, ch // (the containing block itself)
	rect := func(name string) (x, y, w, h float32, ok bool) {
		a := l.anchorFor(b, name)
		if a == nil {
			return 0, 0, 0, 0, false
		}
		return l.anchorAt(a, b)
	}
	// anchor() in inset i, anchor-size() in a length along the x axis
	// (horizontal) or not.
	resolve := func(v style.Length, inset int, horizontal bool, fallback style.Length) style.Length {
		r, ok := v.Anchored(func(a style.AnchorRef) (float32, bool) {
			x, y, w, h, ok := rect(a.Name)
			if !ok {
				return 0, false
			}
			if a.Size {
				switch a.Side {
				case "width", "inline", "self-inline":
					return w, true
				case "height", "block", "self-block":
					return h, true
				}
				if horizontal {
					return w, true
				}
				return h, true
			}
			if inset < 0 {
				return 0, false
			}
			start, size := x, w
			if !horizontal {
				start, size = y, h
			}
			var f float32
			switch a.Side {
			case "left", "right":
				if !horizontal {
					return 0, false
				}
				f = map[string]float32{"left": 0, "right": 1}[a.Side]
			case "top", "bottom":
				if horizontal {
					return 0, false
				}
				f = map[string]float32{"top": 0, "bottom": 1}[a.Side]
			case "start", "self-start":
				f = 0
			case "end", "self-end":
				f = 1
			case "center":
				f = 0.5
			case "%":
				f = float32(a.Pct / 100)
			case "inside", "outside":
				f = 0
				if (inset == 1 || inset == 2) == (a.Side == "inside") {
					f = 1
				}
			}
			pos := start + f*size
			switch inset {
			case 0:
				return pos - cy, true
			case 1:
				return cx + cw - pos, true
			case 2:
				return cy + ch - pos, true
			}
			return pos - cx, true
		})
		if !ok {
			return fallback
		}
		return r
	}
	// position-area: the containing block is the region of it the area
	// names, round the default anchor; the box goes at the side of it
	// that's toward the anchor (or in the middle).
	var align [2]float32
	var anc [4]float32
	area := false
	if pa := s.PositionArea; pa != "" && pa != "none" {
		if ax, ay, aw, ah, ok := rect(""); ok {
			anc = [4]float32{ax, ay, aw, ah}
			kx, ky := style.AreaAxes(pa)
			if b.vstyle != nil && (physicalArea(kx) || physicalArea(ky)) {
				// (its axes are turned)
				if v := turnedBlock(b); v.clockwise() {
					kx, ky = ky, style.FlipArea(kx, "flip-x")
				} else {
					kx, ky = style.FlipArea(ky, "flip-y"), kx
				}
			}
			var x0, x1, y0, y1 float32
			x0, x1, align[0] = areaRange(kx, cx, cx+cw, ax, ax+aw)
			y0, y1, align[1] = areaRange(ky, cy, cy+ch, ay, ay+ah)
			cx, cw, cy, ch = x0, max(0, x1-x0), y0, max(0, y1-y0)
			area = true
			b.areaIn = [4]float32{cy - oy, ox + ow - cx - cw, oy + oh - cy - ch, cx - ox}
		}
	}
	auto := style.Length{Kind: style.Auto}
	for i := range 4 {
		s.Inset[i] = resolve(s.Inset[i], i, i == 1 || i == 3, auto)
		s.Margin[i] = resolve(s.Margin[i], -1, i == 1 || i == 3, style.Length{})
	}
	s.Width = resolve(s.Width, -1, true, auto)
	s.Height = resolve(s.Height, -1, false, auto)
	s.MinWidth = resolve(s.MinWidth, -1, true, auto)
	s.MinHeight = resolve(s.MinHeight, -1, false, auto)
	s.MaxWidth = resolve(s.MaxWidth, -1, true, style.Length{Kind: style.None})
	s.MaxHeight = resolve(s.MaxHeight, -1, false, style.Length{Kind: style.None})

	pre := s // (for getComputedStyle: before the area's zeroed insets)
	defer func() { b.anchorStyle = &pre }()
	var place [2]float32
	var fixed, unsafe [2]bool // it's at the inset it says; it may overflow
	if area {
		// What's auto is 0; and it's placed by its alignment, or the area's,
		// or against the one inset that isn't auto.
		ltr := s.Direction != "rtl"
		for i := range 2 {
			start, end := &s.Inset[3-3*i], &s.Inset[1+i]
			switch {
			case start.IsAuto() == end.IsAuto():
			case start.IsAuto():
				place[i], fixed[i] = 1, true
			default:
				fixed[i] = true
			}
			v := s.JustifySelf
			if i == 1 {
				v = s.AlignSelf
			}
			if !fixed[i] {
				place[i] = align[i]
				w := lastWord(v)
				if w == "stretch" {
					place[i] = 0
				} else if w == "anchor-center" {
					place[i] = anchorCenter
				} else if at, says, un := selfAlign(v, i == 0 && cbRTL(b) || i == 1 && inLR(b), i == 0 && !ltr || i == 1 && inLR(b)); says {
					place[i], unsafe[i] = at, un
				}
			}
			for _, v := range []*style.Length{start, end, &s.Margin[3-3*i], &s.Margin[1+i]} {
				if v.IsAuto() {
					*v = style.Px(0)
				}
			}
		}
		pre = s
		// (laid out at the start of its room, as big as its content)
		if lastWord(s.JustifySelf) != "stretch" {
			s.JustifySelf = "unsafe left"
		}
		if lastWord(s.AlignSelf) != "stretch" {
			s.AlignSelf = "unsafe start"
			if inLR(b) {
				s.AlignSelf = "unsafe end"
			}
		}
	}
	if !area {
		// anchor-center: centred on the anchor, in the containing block
		// as far as it fits.
		if ax, ay, aw, ah, ok := rect(""); ok {
			mid := [2]bool{lastWord(s.JustifySelf) == "anchor-center", lastWord(s.AlignSelf) == "anchor-center"}
			for i := range 4 {
				if mid[(i+1)%2] && s.Margin[i].IsAuto() {
					s.Margin[i] = style.Px(0)
				}
			}
			if mid[0] || mid[1] {
				b.Style = &s
				l.absoluteIn(b, cx, cy, cw, ch)
				own := func(size float32, across bool) style.Length {
					if s.BoxSizing != "border-box" {
						size -= boxEdges(b, across)
					}
					return style.Px(max(0, size))
				}
				if mid[0] {
					w := b.W + b.M[1] + b.M[3]
					s.Inset[3], s.Inset[1] = style.Px(centredOn(ax+aw/2, w, cx, cw, s.Inset[3], s.Inset[1])), auto
					s.Width = own(b.W, true)
				}
				if mid[1] {
					h := b.H + b.M[0] + b.M[2]
					s.Inset[0], s.Inset[2] = style.Px(centredOn(ay+ah/2, h, cy, ch, s.Inset[0], s.Inset[2])), auto
				}
			}
		}
	}
	// The inset-modified containing block's size (position-try-order).
	inset := func(v style.Length, base float32) float32 {
		if v.IsAuto() {
			return 0
		}
		return v.Resolve(base)
	}
	room := [2]float32{cw - inset(s.Inset[1], cw) - inset(s.Inset[3], cw), ch - inset(s.Inset[0], ch) - inset(s.Inset[2], ch)}
	imcb = [2]float32{max(0, room[0]), max(0, room[1])}
	b.Style = &s
	b.anchorStyle = &s
	l.absoluteIn(b, cx, cy, cw, ch)
	if area {
		// Moved to where it goes in its room, and into the containing
		// block as far as it fits.
		at := func(i int, c0, c, a, asize, o0, o, is, size float32) float32 {
			before, after := s.Inset[3-3*i].Resolve(c), s.Inset[1+i].Resolve(c)
			free := c - before - after - size
			d := c0 + before + free*place[i]
			if place[i] == anchorCenter {
				d = a + asize/2 - size/2
			}
			if past := free < 0 && (c0 >= o0+o || c0+c <= o0); !unsafe[i] && !past && (free < 0 || place[i] == anchorCenter) {
				lo, hi := o0, o0+o-size
				if free >= 0 {
					lo, hi = c0+before, c0+before+free
				}
				d = max(min(d, hi), lo)
			}
			return d - is
		}
		dx := at(0, cx, cw, anc[0], anc[2], ox, ow, b.X-b.M[3], b.W+b.M[1]+b.M[3])
		dy := at(1, cy, ch, anc[1], anc[3], oy, oh, b.Y-b.M[0], b.H+b.M[0]+b.M[2])
		if dx != 0 || dy != 0 {
			// (laid out again, its room moved as far)
			for i, d := range [2]float32{dx, dy} {
				c := [2]float32{cw, ch}[i]
				s.Inset[3-3*i] = style.Px(s.Inset[3-3*i].Resolve(c) + d)
				s.Inset[1+i] = style.Px(s.Inset[1+i].Resolve(c) - d)
			}
			l.absoluteIn(b, cx, cy, cw, ch)
		}
	}
	// Its insets' and margins' percentages, for getComputedStyle: in px.
	for i := range 4 {
		base := cw
		if i == 0 || i == 2 {
			base = ch
		}
		if !pre.Inset[i].IsAuto() && pre.Inset[i].HasPct() {
			pre.Inset[i] = style.Px(pre.Inset[i].Resolve(base))
		}
		if !pre.Margin[i].IsAuto() && pre.Margin[i].HasPct() {
			pre.Margin[i] = style.Px(pre.Margin[i].Resolve(cw))
		}
	}
	const slack = 0.5
	if area {
		// (in what its insets leave of the area)
		return b.W+b.M[1]+b.M[3] <= room[0]+slack && b.H+b.M[0]+b.M[2] <= room[1]+slack, imcb
	}
	return b.X-b.M[3] >= cx-slack && b.Y-b.M[0] >= cy-slack &&
		b.X+b.W+b.M[1] <= cx+cw+slack && b.Y+b.H+b.M[2] <= cy+ch+slack, imcb
}

// cbRTL says whether absolutely positioned b's containing block goes from
// right to left.
func cbRTL(b *Box) bool {
	cb := containingBlock(b)
	return cb != nil && cb.Style != nil && cb.Style.Direction == "rtl"
}

// centredOn is the inset, from its containing block's start c0 (size
// long), that puts a box w long in the middle of at, kept in what its
// insets leave it as far as it fits.
func centredOn(at, w, c0, size float32, before, after style.Length) float32 {
	lo, hi := float32(0), size
	if !before.IsAuto() {
		lo = before.Resolve(size)
	}
	if !after.IsAuto() {
		hi = size - after.Resolve(size)
	}
	if hi-lo < w {
		lo, hi = 0, size // (past them, if it has to)
	}
	return max(lo, min(at-w/2-c0, hi-w))
}

// physicalArea says whether position-area keyword k names a side of the
// page's, not one of a writing mode's.
func physicalArea(k string) bool {
	return strings.Contains(k, "left") || strings.Contains(k, "right") || strings.Contains(k, "top") || strings.Contains(k, "bottom") ||
		strings.Contains(k, "x-") || strings.Contains(k, "y-")
}

// turnedBlock is the turned block (vertical.go) b is in, or nil.
func turnedBlock(b *Box) *Box {
	for a := b.Parent; a != nil; a = a.Parent {
		if a.vwrap {
			return a
		}
	}
	return nil
}

// AnchorStyle is b's style with its anchor functions resolved, as it was
// laid out (nil if it wasn't anchor positioned).
func (b *Box) AnchorStyle() *style.Style {
	v := (*Box)(nil)
	if b.anchorStyle != nil && b.vstyle != nil {
		v = turnedBlock(b)
	}
	if v == nil {
		return b.anchorStyle
	}
	// (its sides as they are on the page: swapStyle)
	t := b.anchorStyle
	s := *b.vorig
	by := 3
	if v.clockwise() {
		by = 1
	}
	for i := range 4 {
		s.Inset[(i+by)%4], s.Margin[(i+by)%4] = t.Inset[i], t.Margin[i]
	}
	s.Width, s.Height = t.Height, t.Width
	s.MinWidth, s.MinHeight = t.MinHeight, t.MinWidth
	s.MaxWidth, s.MaxHeight = t.MaxHeight, t.MaxWidth
	return &s
}

// areaRange is the part of a containing block's span (c0 to c1) that
// position-area keyword k names, round an anchor's (a0 to a1), and how
// a box is aligned in it (0 start, 0.5 middle, 1 end).
func areaRange(k string, c0, c1, a0, a1 float32) (float32, float32, float32) {
	k = strings.NewReplacer("x-", "", "y-", "", "block-", "", "inline-", "", "self-", "").Replace(k)
	c0, c1 = min(c0, a0), max(c1, a1) // (out to an anchor that's past it)
	switch k {
	case "left", "top", "start":
		return c0, a0, 1
	case "right", "bottom", "end":
		return a1, c1, 0
	case "center":
		return a0, a1, 0.5
	case "span-left", "span-top", "span-start":
		return c0, a1, 1
	case "span-right", "span-bottom", "span-end":
		return a0, c1, 0
	}
	return c0, c1, anchorCenter
}

// anchorCenter is the alignment of a box centred on its anchor.
const anchorCenter = -2

// flipSelf is justify-self or align-self v, turned over.
func flipSelf(v string) string {
	w := lastWord(v)
	o := map[string]string{"start": "end", "end": "start", "self-start": "self-end", "self-end": "self-start",
		"flex-start": "flex-end", "flex-end": "flex-start", "left": "right", "right": "left"}[w]
	if o == "" {
		return v
	}
	return v[:len(v)-len(w)] + o
}
