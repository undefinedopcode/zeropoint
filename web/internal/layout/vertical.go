package layout

// Vertical writing modes. An element whose writing mode is vertical in a
// horizontal parent (an orthogonal flow's root) has its content put in
// an anonymous block (vwrap) that's laid out horizontally, its inline
// size the element's height, and turned a quarter (rotate(90deg), or
// -90deg for sideways-lr) into the element's content box: lines run
// down, and follow each other right to left. The boxes in it have their
// styles' physical sides and sizes swapped (vstyle) so that what's
// physical about them comes out so once it's turned. vertical-lr is
// turned as vertical-rl is (its lines' order isn't reversed).
//
// What's horizontal in a vertical flow is a flow's root as well: its box
// is as any other's in the turned block it's in, and what it holds is in
// one of its own that's turned back, with their own styles.

import (
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// turn is how a writing mode turns its content: a quarter clockwise
// (1), anticlockwise (-1), or not (0).
func turn(wm string) int {
	switch wm {
	case "vertical-rl", "sideways-rl", "vertical-lr":
		return 1
	case "sideways-lr":
		return -1
	}
	return 0
}

// orthogonal says whether b is a vertical flow's root that vertical.go
// lays out: a block container (not a table, flex or grid container, or
// a replaced element) whose writing mode is vertical.
func orthogonal(b *Box) bool {
	return b.Style != nil && !b.vwrap && (b.vstyle != nil || turn(b.Style.WritingMode) != 0) &&
		(b.Kind == Block || b.Kind == Atomic) && b.Replaced == nil && !isTable(b) && !isFlex(b) && !isGrid(b) &&
		len(b.Children) == 1 && b.Children[0].vwrap
}

// flowOf is the writing mode of what's in b, as it's said.
func flowOf(b *Box) string {
	if b.vstyle != nil && b.vorig != nil {
		return b.vorig.WritingMode
	}
	return b.Style.WritingMode
}

// prepVertical finds the vertical flows' roots in b and puts each one's
// content in its turned block, the styles in it swapped (once a layout:
// a box's style may have changed in place, or been replaced).
func (l *Layout) prepVertical(b *Box, in bool) {
	if b == nil {
		return
	}
	if !in && b.Node != nil && b.Node.Is(atom.Html) && b.Parent == nil {
		principal(b)
	}
	if l.laying && !in && b.sig != 0 {
		return // (kept: nothing in it's turned)
	}
	if !in && len(b.Children) == 1 && b.Children[0].vwrap && (b.Style == nil || turn(b.Style.WritingMode) == 0) {
		unwrapVertical(b) // (no longer vertical)
	}
	if !in && b.vstyle != nil {
		unswap(b) // (moved out of a vertical flow)
	}
	if in {
		back := b.Style != nil && turn(flowOf(b)) == 0 && (b.Kind == Block || b.Kind == Atomic) &&
			b.Replaced == nil && !isTable(b) && !isFlex(b) && !isGrid(b) && b.Node != nil
		if !back && len(b.Children) == 1 && b.Children[0].vwrap {
			unwrapVertical(b)
		}
		if l.swapStyle(b); back {
			cw := turnedBlock(b).clockwise()
			l.wrapVertical(b)
			b, in = b.Children[0], false
			ang := math.Pi / 2
			if cw {
				ang = -ang
			}
			b.Style.Transforms[0].N[0] = ang
			b.Style.Standing = ""
		}
	} else if b.Style != nil && turn(b.Style.WritingMode) != 0 && (b.Kind == Block || b.Kind == Atomic) &&
		b.Replaced == nil && !isTable(b) && !isFlex(b) && !isGrid(b) && !b.vwrap && !isTablePart(b) {
		// (round bare text in a flex box, a grid or a table too)
		l.wrapVertical(b)
		in = true
		b = b.Children[0]
	}
	for i, c := range b.Children {
		if c.vtable { // (as it was)
			t := c.Children[0]
			if t.vwrap {
				t = t.Children[0]
			}
			unswap(t)
			t.Parent, b.Children[i] = b, t
			c = t
		}
		if !in && c.Kind == Block && c.Style != nil && c.Node != nil && isTable(c) && turn(c.Style.WritingMode) != 0 && !outOfFlow(c) && !isFlex(b) && !isGrid(b) {
			l.verticalTable(b, i)
			continue
		}
		l.prepVertical(c, in)
	}
	if b.Marker != nil {
		l.prepVertical(b.Marker, in)
	}
}

// verticalTable puts b's child i, a vertical table in a horizontal flow, in
// a vertical flow of its own, which has its margins: it's then laid out as
// one in vertical text is.
func (l *Layout) verticalTable(b *Box, i int) {
	t := b.Children[i]
	s := style.Anonymous(b.Style, style.DisplayBlock)
	s.WritingMode, s.TextOrientation, s.Margin, s.Clear = t.Style.WritingMode, t.Style.TextOrientation, t.Style.Margin, t.Style.Clear
	o := &Box{Kind: Block, Anonymous: true, Parent: b, vtable: true, Style: s, Children: []*Box{t}}
	t.Parent, b.Children[i] = o, o
	l.prepVertical(o, false)
	t.Style.Margin, t.Style.Clear = [4]style.Length{}, "" // (its swapped one's)
}

// wrapVertical gives vertical flow root b its turned block, holding what
// it holds.
func (l *Layout) wrapVertical(b *Box) {
	var wr *Box
	if len(b.Children) == 1 && b.Children[0].vwrap {
		wr = b.Children[0]
	} else {
		wr = &Box{Kind: Block, Anonymous: true, Parent: b, vwrap: true}
		wr.Children = b.Children
		for _, c := range wr.Children {
			c.Parent = wr
		}
		b.Children = []*Box{wr}
		b.ifc, b.Lines = nil, nil
	}
	ws := style.Anonymous(b.Style, style.DisplayBlock)
	ws.WritingMode = "horizontal-tb"
	ws.Standing = standing(b.Style)
	wr.given = trimsOf(b.Style)
	ang := math.Pi / 2
	if turn(b.Style.WritingMode) < 0 {
		ang = -ang
	}
	ws.Transforms = []style.TransformFn{{Name: "rotate", N: [16]float64{ang}}}
	if s := b.Style; s.ColumnCount > 0 || s.ColumnWidth.Kind == style.Fixed || s.ColumnHeight.Kind == style.Fixed {
		// Its columns are what's turned in it.
		ws.ColumnCount, ws.ColumnWidth, ws.ColumnHeight, ws.Multicol = s.ColumnCount, s.ColumnWidth, s.ColumnHeight, s.Multicol
		ws.Multicol.Span = false
		ws.ColumnGap, ws.RowGap, ws.Rules = s.ColumnGap, s.RowGap, s.Rules
		ws.Height = style.Pct(100) // (of what's said of the block)
	}
	wr.Style = ws
}

// standing is how s's text stands in its vertical lines ("" for on its side,
// all of it, on its own baseline).
func standing(s *style.Style) string {
	if s.WritingMode != "vertical-rl" && s.WritingMode != "vertical-lr" {
		return ""
	}
	switch s.TextOrientation {
	case "":
		return "mixed"
	case "sideways":
		return ""
	}
	return s.TextOrientation
}

// swapStyle gives b (in a turned block) its style with its physical
// sides turned back a quarter and its width and height swapped: what's
// at its right is at its top once turned clockwise, and so on.
func (l *Layout) swapStyle(b *Box) {
	if b.Style == nil {
		return
	}
	orig := b.Style
	if b.vstyle != nil && orig == b.vstyle {
		orig = b.vorig
	}
	s := *orig
	cw := true
	if p := b.Parent; p != nil {
		for q := p; q != nil; q = q.Parent {
			if q.vwrap {
				cw = q.clockwise()
				break
			}
		}
	}
	// i: the physical side that's this logical one (top, right, bottom,
	// left).
	// (vertical-lr's flow is flipped once it's laid out; what's
	// absolutely positioned is placed after that, in it as it is then, so
	// its insets and margins go as vertical-rl's do; what's in it is
	// flipped by itself)
	lr, abs := false, orig.Position == "absolute" || orig.Position == "fixed"
	for q := b; q != nil; q = q.Parent {
		if q.vwrap {
			lr = q.Parent != nil && q.Parent.Style != nil && q.Parent.Style.WritingMode == "vertical-lr"
			break
		}
	}
	placed := false // (it's of where b is placed)
	side := func(i int) int {
		switch {
		case lr && !(abs && placed):
			// (laid out, then turned over: block-start at the left)
			return [4]int{3, 2, 1, 0}[i]
		case cw:
			return (i + 1) % 4
		}
		return (i + 3) % 4
	}
	for i := range 4 {
		s.Padding[i] = orig.Padding[side(i)]
		s.Border[i] = orig.Border[side(i)]
	}
	placed = true
	for i := range 4 {
		s.Margin[i] = orig.Margin[side(i)]
		s.Inset[i] = orig.Inset[side(i)]
	}
	// (shadows fall the way they do whatever way the lines run)
	s.BoxShadow, s.TextShadow = turnShadows(orig.BoxShadow, cw), turnShadows(orig.TextShadow, cw)
	if anchored(orig) {
		// (their anchors' sides are turned with them)
		names := [4]string{"top", "right", "bottom", "left"}
		to := map[string]string{"width": "height", "height": "width"}
		for i, n := range names {
			to[names[side(i)]] = n
		}
		// (block-start is at the turned block's top, but for vertical-lr)
		over := !cw
		if cb := containingBlock(b); cb != nil && cb.Style != nil && cb.Style.WritingMode == "vertical-lr" {
			over = true
		}
		flip := map[string]string{"start": "end", "end": "start", "self-start": "self-end", "self-end": "self-start"}
		turned := func(l style.Length, block bool) style.Length {
			return l.MapAnchors(func(a style.AnchorRef) style.AnchorRef {
				switch t, ok := to[a.Side]; {
				case ok:
					a.Side = t
				case a.Size || !block || !over:
				case a.Side == "%":
					a.Pct = 100 - a.Pct
				case flip[a.Side] != "":
					a.Side = flip[a.Side]
				}
				return a
			})
		}
		for i := range 4 {
			s.Inset[i], s.Margin[i] = turned(s.Inset[i], i%2 == 0), turned(s.Margin[i], false)
		}
		defer func() {
			for _, l := range []*style.Length{&s.Width, &s.Height, &s.MinWidth, &s.MinHeight, &s.MaxWidth, &s.MaxHeight} {
				*l = turned(*l, false)
			}
		}()
	}
	s.Width, s.Height = orig.Height, orig.Width
	s.MinWidth, s.MinHeight = orig.MinHeight, orig.MinWidth
	s.MaxWidth, s.MaxHeight = orig.MaxHeight, orig.MaxWidth
	s.OverflowX, s.OverflowY = orig.OverflowY, orig.OverflowX
	s.WritingMode = "horizontal-tb"
	s.Standing = standing(orig)
	if s.AspectRatio > 0 {
		s.AspectRatio = 1 / s.AspectRatio
	}
	for i := range 4 {
		// (corners from the top left, as they're painted: vertical-lr's
		// are where vertical-rl's are, once turned over)
		r := orig.Radius[(i+1)%4]
		if !cw {
			r = orig.Radius[(i+3)%4]
		}
		s.Radius[i] = [2]style.Length{r[1], r[0]}
	}
	if cw {
		s.TurnCorners(orig, 1)
	} else {
		s.TurnCorners(orig, 3)
	}
	b.flipped, b.lr = false, lr
	b.vorig, b.vstyle, b.Style = orig, &s, &s
	l.turned = true
}

// orthogonal lays out vertical flow root b: its inline size (its
// height) is its height if that's set, or else fits its content in
// what's there (its containing block's height, or the viewport's); its
// block size (its width) is its width if set, or else its content's.
func (l *Layout) orthogonal(b *Box, cbW, cbH float32) {
	l.turned = true
	b.fullAt = nil
	b.cols = nil
	edges(b, cbW)
	s := b.Style
	wr := b.Children[0]
	hz := b.B[1] + b.B[3] + b.P[1] + b.P[3]
	vt := b.B[0] + b.B[2] + b.P[0] + b.P[2]
	inl := float32(-1)
	if v := usedHeight(b, s.Height, cbH); definite(v, cbH) {
		inl = l.clampH(b, contentSize(b, v, cbH, false), cbH)
	}
	if b.forced != nil && b.forced[1] >= 0 {
		inl = b.forced[1]
	}
	blk := float32(-1)
	if !s.Width.IsAuto() {
		blk = l.widthOf(b, cbW, cbH)
	}
	if b.forced != nil && b.forced[0] >= 0 {
		blk = b.forced[0]
	}
	ratio := s.AspectRatio > 0 && b.Replaced == nil
	if cw, ch := contained(b); (cw || ch) && b.Parent != nil {
		if blk < 0 && cw {
			blk = l.clampW(b, l.intrinsicSize(b, false), max(cbW, 0), max(cbW, 0))
		}
		if inl < 0 && ch && !(ratio && blk >= 0) {
			inl = l.clampH(b, l.intrinsicSize(b, true), cbH)
		}
	}
	if inl < 0 && blk >= 0 && ratio {
		inl = ratioHeight(b, blk)
		if s.MinHeight.IsAuto() && s.OverflowY == "visible" {
			mn, _ := l.preferred(wr)
			inl = max(inl, mn)
		}
		inl = l.clampH(b, inl, cbH)
	}
	if inl < 0 {
		avail := l.lengthRoom(b, cbH, vt)
		if b.Parent == nil {
			// The root: the initial containing block has its writing mode
			// (it isn't an orthogonal flow), so it fills the viewport.
			inl = l.clampH(b, avail, cbH)
		} else {
			mn, mx := l.preferred(wr)
			inl = l.clampH(b, max(mn, min(mx, avail)), cbH)
		}
	}
	wr.forced = &[2]float32{inl, blk}
	l.block(wr, inl, blk, true, nil, 0, 0)
	if blk < 0 {
		if blk = wr.H; ratio {
			by := ratioWidth(b, inl)
			if s.MinWidth.IsAuto() && s.OverflowX == "visible" {
				by = max(by, blk)
			}
			blk = l.clampW(b, by, max(cbW, 0), max(cbW, 0))
		}
	}
	wr.forced = &[2]float32{inl, blk}
	l.block(wr, inl, blk, true, nil, 0, 0)
	if alignsBlock(b) {
		if d := alignContent(s.AlignContent, blk-l.contentBottom(wr)); d != 0 {
			shiftContent(wr, d)
		}
	}
	if flowOf(b) == "vertical-lr" {
		flipBlock(wr)
	}
	b.W, b.H = blk+hz, inl+vt
	if s.Width.IsAuto() && cbW >= 0 && !flexItem(b) {
		shareMargins(b, justifiedIn(b), cbW, b.W)
	}
	wr.X, wr.Y = b.B[3]+b.P[3], b.B[0]+b.P[0]
	wr.M = [4]float32{}
	// Its box is b's content box (what's in it is where it was laid out,
	// before it's turned), turned about the point that puts what's in it
	// there: a square's centre, its side the block size (clockwise) or
	// the inline size.
	wr.W, wr.H = blk, inl
	o := blk / 2
	if !wr.clockwise() {
		o = inl / 2
	}
	wr.Style.TransformOriginX, wr.Style.TransformOriginY = style.Px(o), style.Px(o)
	b.Baseline, b.LastBaseline = -1, -1
	b.across = l.linesAcross(b, wr)
	b.Lines = nil
	b.top, b.bottom = b.strut(0), b.strut(2)
	b.selfCollapse = false
	b.rel[0], b.rel[1] = relOffset(b, cbW, realH(b, cbH))
}

// lengthRoom is how long the lines of b, a vertical flow in a horizontal one,
// may be: its containing block's height, or the viewport's, less its edges
// (vt) and margins, or what its insets leave.
func (l *Layout) lengthRoom(b *Box, cbH, vt float32) float32 {
	switch {
	case b.room > 0:
		return b.room - 1
	case b.roomH != nil:
		return max(0, *b.roomH)
	case cbH < 0:
		cbH = l.vh
		if p := pctBlock(b); p != nil && p.Style != nil && p.Style.MaxHeight.Kind == style.Fixed {
			cbH = min(cbH, contentSize(p, p.Style.MaxHeight, -1, false))
		}
	}
	return max(0, cbH-vt-b.M[0]-b.M[2])
}

// uprightLength is the content height of b, a vertical flow's flex or grid
// container in a horizontal one, if that's not said and what's in it would be
// longer than there's room for: that, or the least it can be. Else -1.
func (l *Layout) uprightLength(b *Box, cbW, cbH float32) float32 {
	if b.Style == nil || b.Parent == nil || b.vstyle != nil || turn(b.Style.WritingMode) == 0 || !(isFlex(b) || isGrid(b)) ||
		!b.Style.Height.IsAuto() || b.Style.AspectRatio > 0 || b.forced != nil && b.forced[1] >= 0 || l.upright[b] {
		return -1
	}
	l.turned = true
	if l.upright == nil {
		l.upright = map[*Box]bool{}
	}
	l.upright[b] = true
	forced := b.forced
	defer func() {
		delete(l.upright, b)
		b.forced = forced
	}()
	b.forced = nil
	l.block(b, cbW, cbH, true, nil, 0, 0)
	vt := b.B[0] + b.B[2] + b.P[0] + b.P[2]
	room := l.lengthRoom(b, cbH, vt)
	if b.H-vt <= room+eps {
		return -1
	}
	need := room
	for _, c := range b.Children {
		if o := c.vorig; o != nil && !isAbs(c) && o.Height.Kind == style.Fixed && !o.Height.HasPct() || o == nil && c.Style != nil && !isAbs(c) && c.Style.Height.Kind == style.Fixed && !c.Style.Height.HasPct() {
			need = max(need, c.H+c.M[0]+c.M[2]) // (it gets no shorter)
		}
	}
	defer l.tallFor(b, need)()
	l.block(b, cbW, cbH, true, nil, 0, 0)
	for _, c := range b.Children {
		if !isAbs(c) {
			need = max(need, c.Y+c.H+c.M[2]-b.B[0]-b.P[0])
		}
	}
	return need
}

// tallFor has b's style say its content is h high, till what it gives is
// called.
func (l *Layout) tallFor(b *Box, h float32) func() {
	own := b.Style
	st := *own
	st.Height, st.BoxSizing = style.Px(h), "content-box"
	b.Style = &st
	return func() { b.Style = own }
}

// unwrapVertical takes b's turned block away, what it held back in b
// with their own styles.
func unwrapVertical(b *Box) {
	wr := b.Children[0]
	b.Children = wr.Children
	for _, c := range b.Children {
		c.Parent = b
		unswap(c)
	}
}

// unswap gives b and what's in it their own styles back.
func unswap(b *Box) {
	if b.vstyle != nil {
		if b.Style == b.vstyle {
			b.Style = b.vorig
		}
		b.vorig, b.vstyle, b.flipped, b.lr = nil, nil, false, false
	}
	for _, c := range b.Children {
		unswap(c)
	}
}

// flipBlock turns what's in b over in its block axis (a vertical-lr
// flow's, before it's turned): its children and lines are put as far
// from its bottom as they were from its top, each with its own edges
// swapped top for bottom, and the same done in them.
func flipBlock(b *Box) {
	for _, c := range b.Children {
		if isAbs(c) {
			flipStatic(b, c)
			continue
		}
		if c.Kind == Inline {
			flipInline(b, c)
		}
		if c.Kind == Inline || c.Kind == Text || c.Kind == Atomic && len(b.Lines) > 0 {
			continue // (an atomic one: flipAtomic)
		}
		c.Y = b.H - c.Y - c.H
		c.flipped = true
		c.M[0], c.M[2] = c.M[2], c.M[0]
		c.B[0], c.B[2] = c.B[2], c.B[0]
		c.P[0], c.P[2] = c.P[2], c.P[0]
		if !c.vwrap { // (what's in that isn't of this flow)
			flipBlock(c)
		}
	}
	for _, ln := range b.Lines {
		ln.Y = b.H - ln.Y - ln.H
	}
	if b.cols != nil {
		b.cols.flip(b)
	}
}

// flipAtomic turns b, an atomic inline in a vertical-lr flow, over as
// soon as it's laid out: its line goes by its baseline as it'll be. (Its
// line is moved whole: flipBlock leaves b alone.)
func flipAtomic(b *Box) {
	b.flipped = true
	b.M[0], b.M[2] = b.M[2], b.M[0]
	b.B[0], b.B[2] = b.B[2], b.B[0]
	b.P[0], b.P[2] = b.P[2], b.P[0]
	flipBlock(b)
	if b.LastBaseline >= 0 {
		if y, ok := lastLine(b); ok {
			b.LastBaseline, b.lineUp = y, 0
			if isFlex(b) || isGrid(b) {
				b.Baseline = y
			}
		}
	}
}

// lastLine is how far below b's top its last line's baseline is.
func lastLine(b *Box) (float32, bool) {
	for i := len(b.Lines) - 1; i >= 0; i-- {
		if ln := b.Lines[i]; !ln.Empty {
			return ln.Y + ln.Baseline, true
		}
	}
	for i := len(b.Children) - 1; i >= 0; i-- {
		if c := b.Children[i]; c.Kind == Block && !outOfFlow(c) {
			if y, ok := lastLine(c); ok {
				return c.Y + y, true
			}
		}
	}
	return 0, false
}

// flipInline marks inline box b, and those in it, turned over with their
// lines.
func flipInline(blk, b *Box) {
	b.flipped = true
	for _, c := range b.Children {
		if isAbs(c) {
			flipStatic(blk, c)
		} else if c.Kind == Inline {
			flipInline(blk, c)
		}
	}
}

// flipStatic turns over the static position of c, an absolutely
// positioned box in block b.
func flipStatic(b, c *Box) {
	c.staticY = b.H - c.staticY - c.staticSpace[1]
	c.staticAlign[1] = 1 - c.staticAlign[1]
	c.staticSafe[1] = [4]uint8{0, 2, 1, staticInside}[c.staticSafe[1]]
}

// principal gives the root (html) box the principal writing mode: the
// body's, if there's a body, else its own (the body's propagates to the
// root and the viewport: the computed values are unchanged, the box's
// used style has it).
func principal(root *Box) {
	if root.Style == nil {
		return
	}
	own := root.Style
	if root.vprin != nil && root.Style == root.vprin {
		own = root.vown
	}
	wm := own.WritingMode
	for _, c := range rootKids(root) {
		if c.Node != nil && c.Node.Is(atom.Body) && c.Style != nil {
			if hasContain(c) || hasContain(root) {
				break
			}
			wm = c.Style.WritingMode
			if c.vstyle != nil && c.Style == c.vstyle {
				wm = c.vorig.WritingMode
			}
			break
		}
	}
	if wm == own.WritingMode {
		root.Style, root.vprin, root.vown = own, nil, nil
		return
	}
	s := *own
	s.WritingMode = wm
	root.vown, root.vprin, root.Style = own, &s, &s
}

// rootKids are the root box's children (those in its turned block, if
// it has one).
func rootKids(root *Box) []*Box {
	if len(root.Children) == 1 && root.Children[0].vwrap {
		return root.Children[0].Children
	}
	return root.Children
}

// RightOrigin says whether the page's principal writing mode puts its
// start at the right (vertical-rl, sideways-rl): the viewport is scrolled
// from its right edge.
func (pg *Page) RightOrigin() bool {
	if pg.Root == nil || pg.Root.Style == nil {
		return false
	}
	switch pg.Root.Style.WritingMode {
	case "vertical-rl", "sideways-rl":
		return true
	}
	return false
}

// Rtl says whether the page starts at its right and goes on to the left:
// its principal direction, the body's if it has one (as principal has the
// writing mode), is right to left.
func (pg *Page) Rtl() bool {
	if pg.Root == nil || pg.Root.Style == nil || len(pg.Root.Children) == 1 && pg.Root.Children[0].vwrap {
		return false
	}
	if b := pg.body(); b != nil && b.Style != nil {
		return rtl(b)
	}
	return rtl(pg.Root)
}

// standsUp says whether b is a picture in a turned block: it's drawn
// upright, whatever way the lines run.
func standsUp(b *Box) bool {
	r := b.Replaced
	return r != nil && b.vstyle != nil && r.Control == "" && r.Symbol == "" && r.Pic == nil && r.Grad == nil &&
		!(r.Failed || b.Node == nil || b.Node.Framed() || b.Node.Is(atom.Audio))
}

// stand draws into the content box x, y, w, h (in the document) of a
// picture in a turned block, turned back: draw is given the box's size as
// it's seen, its top left at x, y as well.
func (pt *painter) stand(b *Box, x, y, w, h float32, draw func(w, h float32)) {
	l := pt.t.List
	c := cornersOf(b, b.W, b.H).inset(b.B[0]+b.P[0], b.B[1]+b.P[1], b.B[2]+b.P[2], b.B[3]+b.P[3])
	if !c.zero() {
		l.PushClip(c.clip(pt.dev(x, y, w, h), pt.t.Scale))
		defer l.PopClip()
	}
	pt.stood = true
	pt.standing(b, x, y, w, h, draw)
	pt.stood = false
}

// standing is stand for whatever's drawn in a turned block upright.
func (pt *painter) standing(b *Box, x, y, w, h float32, draw func(w, h float32)) {
	l := pt.t.List
	r := pt.dev(x, y, w, h)
	outer := l.Clip()
	mark := l.Mark()
	ly := l.BeginLayer(render.Rect{})
	l.ResetClip(render.Clip{Rect: render.Rect{X: -1e6, Y: -1e6, W: 2e6, H: 2e6}})
	cull := pt.cull
	pt.cull = &[4]float32{-1e9, -1e9, 1e9, 1e9} // (it's the other way round there)
	draw(h, w)
	pt.cull = cull
	l.PopClip()
	at := &l.Layers[ly]
	if at.Rect = l.Bounds(mark); !at.Rect.Empty() {
		if way, _ := turnedIn(b); way < 0 {
			at.Transform = [6]float32{0, 1, -1, 0, r.X + r.W + r.Y, r.Y - r.X}
		} else {
			at.Transform = [6]float32{0, -1, 1, 0, r.X - r.Y, r.Y + r.H + r.X}
		}
	}
	at.Clip = outer
	l.EndLayer(ly, 1)
}

// upright paints background layer l of box b, whose border box is x, y,
// w, h with corners c, as it's seen: in a turned block that's not the way
// the box lies.
func (pt *painter) upright(l *style.BgLayer, b *Box, x, y, w, h float32, c corners) {
	way, _ := turnedIn(b)
	if way == 0 || b.vstyle == nil || b.vorig == nil || l.Image.URL == "" && l.Image.Grad == nil {
		pt.bgLayer(l, b, x, y, w, h, c)
		return
	}
	as := *b
	as.Style, as.vstyle, as.X, as.Y, as.W, as.H = b.vorig, nil, x, y, h, w
	for i := range 4 {
		at := (i + 1) % 4
		if way < 0 {
			at = (i + 3) % 4
		}
		as.B[at], as.P[at] = b.B[i], b.P[i]
	}
	pt.standing(b, x, y, w, h, func(w, h float32) { pt.bgLayer(l, &as, x, y, w, h, cornersOf(&as, w, h)) })
}

// turnShadows are shadows as they're drawn in a flow that's turned
// (clockwise, or not), for them to fall as said.
func turnShadows(in []style.Shadow, cw bool) []style.Shadow {
	out := slices.Clone(in)
	for i, sh := range in {
		if out[i].X, out[i].Y = sh.Y, -sh.X; !cw {
			out[i].X, out[i].Y = -sh.Y, sh.X
		}
	}
	return out
}
