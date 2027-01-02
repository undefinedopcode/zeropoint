package layout

import (
	"golang.org/x/net/html/atom"
	"maps"
	"math"
	"slices"
	"strings"

	zl "github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Flex and grid containers are laid out by zeropoint's own flexbox and
// grid engine (internal/layout, after taffy): each in-flow child becomes a
// leaf whose content is measured by laying it out here, as a block, at
// the width the engine asks about. Once the engine has sized and placed
// the items, each is laid out for good at its size.

func isFlex(b *Box) bool {
	k := b.Style.Display.Kind
	return b.Replaced == nil && (k == style.DisplayFlex || k == style.DisplayInlineFlex)
}

// flexAxis is flex container b's main axis: 0 across, 1 down.
func flexAxis(b *Box) int {
	if flexColumn(b) {
		return 1
	}
	return 0
}

// wraps says whether flex container b has lines it wraps to.
func wraps(b *Box) bool {
	_, w := b.Style.FlexFlow()
	return w != "nowrap" && w != ""
}

// flexColumn says whether flex container b's items go down it: a column's,
// or a vertical flow's row's.
func flexColumn(b *Box) bool {
	dir, _ := b.Style.FlexFlow()
	return strings.HasPrefix(dir, "column") != (turn(b.Style.WritingMode) != 0)
}

// mirrored says whether flex or grid container b's horizontal axis goes
// from right to left (its lines' direction, or a vertical flow's lines
// following each other that way), and its vertical one from the bottom
// up: it's laid out left to right and top to bottom, and turned over.
func mirrored(b *Box) (x, y bool) {
	s := b.Style
	rtl := s.Direction == "rtl"
	switch s.WritingMode {
	case "vertical-rl", "sideways-rl":
		on := isFlex(b) || gridTurned(b)
		return on, on && rtl
	case "vertical-lr":
		return false, (isFlex(b) || gridTurned(b)) && rtl
	case "sideways-lr":
		return false, (isFlex(b) || gridTurned(b)) && !rtl
	}
	return rtl, false
}

// gridTurned says whether b is a vertical flow's grid, its columns going
// down and its rows across: the engine lays it out with one as the other
// (turnGrid). (Not with subgrids in it.)
func gridTurned(b *Box) bool {
	if !isGrid(b) || turn(b.Style.WritingMode) == 0 || isSubgrid(b) {
		return false
	}
	for _, c := range b.Children {
		if c.Style != nil && isSubgrid(c) {
			return false
		}
	}
	return true
}

// turnGrid makes grid root's columns its rows, and its items' too.
func turnGrid(root *zl.Node) {
	s := &root.Style
	s.Columns, s.Rows = s.Rows, s.Columns
	s.AutoColumns, s.AutoRows = s.AutoRows, s.AutoColumns
	s.AlignItems, s.JustifyItems = s.JustifyItems, s.AlignItems
	s.AlignContent, s.JustifyContent = s.JustifyContent, s.AlignContent
	s.SafeItems, s.SafeJustifyItems = s.SafeJustifyItems, s.SafeItems
	s.Gap[0], s.Gap[1] = s.Gap[1], s.Gap[0]
	s.FlowColumn = !s.FlowColumn
	s.AutoFit[0], s.AutoFit[1] = s.AutoFit[1], s.AutoFit[0]
	for _, c := range root.Children {
		cs := &c.Style
		cs.Column, cs.Row = cs.Row, cs.Column
		cs.AlignSelf, cs.JustifySelf = cs.JustifySelf, cs.AlignSelf
		cs.SafeSelf, cs.SafeJustifySelf = cs.SafeJustifySelf, cs.SafeSelf
	}
}

func isGrid(b *Box) bool {
	k := b.Style.Display.Kind
	return b.Replaced == nil && (k == style.DisplayGrid || k == style.DisplayInlineGrid)
}

// subgrid says, of a grid, whether its columns and rows are its parent
// grid's (grid-template-columns: subgrid).
func subgrid(b *Box) [2]bool {
	if g := b.Style.Grid; g != nil && (g.Columns.Subgrid || g.Rows.Subgrid) && isGrid(b) && !b.apart() {
		return [2]bool{g.Columns.Subgrid, g.Rows.Subgrid}
	}
	return [2]bool{}
}

// apart says whether b's content is laid out apart from what's around it
// (contained), so that it can't be a subgrid.
func (b *Box) apart() bool {
	s := b.Style
	return apartFrom(s) || s.ContentVisibility == "auto" || s.ContentVisibility == "hidden" ||
		s.ContainerType != "" && s.ContainerType != "normal"
}

// isSubgrid says whether b's tracks in either axis come of its parent's:
// what it measures depends on more than its own content (not kept in
// the memo).
func isSubgrid(b *Box) bool {
	s := subgrid(b)
	return s[0] || s[1]
}

// subgridTracks are a subgrid's tracks in an axis, its parent's less its
// own margins, borders and padding at the ends, and the gaps between.
type subgridTracks struct {
	sizes, gutters []float32
	// names are what the parent calls its lines, and areas where the
	// parent's are among them.
	names [][]string
	areas map[string][2]int
}

// isTable says whether b lays its children out as a table.
func isTable(b *Box) bool {
	k := b.Style.Display.Kind
	return b.Replaced == nil && (k == style.DisplayTable || k == style.DisplayInlineTable)
}

var nan = float32(math.NaN())

func isNaN(v float32) bool { return v != v }

// items are a flex or grid container's in-flow children, in order.
func items(b *Box) []*Box {
	var out []*Box
	for _, c := range b.Children {
		if c.Kind == Text || c.Kind == Break || c.Kind == Inline || isAbs(c) || c.legend {
			continue
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, c *Box) int { return a.Style.OrderIn(b.Style) - c.Style.OrderIn(b.Style) })
	return out
}

// lastWord is an alignment keyword's last word (space-between, center…).
func lastWord(s string) string {
	if i := strings.LastIndexByte(s, ' '); i >= 0 {
		return s[i+1:]
	}
	return s
}

func alignOf(s string) zl.Align {
	switch lastWord(s) {
	case "baseline":
		if strings.HasPrefix(s, "last") {
			return zl.AlignFlexEnd
		}
		return zl.AlignFlexStart
	case "start", "self-start":
		return zl.AlignStart
	case "end", "self-end":
		return zl.AlignEnd
	case "flex-start", "left":
		return zl.AlignFlexStart
	case "flex-end", "right":
		return zl.AlignFlexEnd
	case "center", "anchor-center": // (in flow, there's no anchor)
		return zl.AlignCenter
	case "stretch":
		return zl.AlignStretch
	}
	return zl.AlignNormal
}

// sided is v, an alignment along a container's lines, with left and right
// (the lines going from the right, if rtl) as its start and end.
func sided(v string, rtl bool) string {
	w := lastWord(v)
	was := v[:len(v)-len(w)]
	switch {
	case w == "left" && !rtl, w == "right" && rtl:
		return was + "start"
	case w == "left", w == "right":
		return was + "end"
	}
	return v
}

// safely says whether an alignment is a safe one.
func safely(s string) bool { return strings.HasPrefix(s, "safe ") }

func contentOf(s string) zl.Content {
	switch lastWord(s) {
	case "start", "left":
		return zl.ContentStart
	case "end", "right":
		return zl.ContentEnd
	case "flex-start":
		return zl.ContentFlexStart
	case "flex-end":
		return zl.ContentFlexEnd
	case "center":
		return zl.ContentCenter
	case "stretch":
		return zl.ContentStretch
	case "space-between":
		return zl.ContentSpaceBetween
	case "space-around":
		return zl.ContentSpaceAround
	case "space-evenly":
		return zl.ContentSpaceEvenly
	case "baseline":
		return zl.ContentFlexStart
	}
	return zl.ContentNormal
}

// dim is a length for the engine, in border-box terms (add: what a
// content-box size leaves out), resolved against base (< 0: unknown).
func dim(l style.Length, base, add float32) zl.Dimension {
	if l.Kind != style.Fixed || l.HasPct() && base < 0 {
		return zl.Auto
	}
	return zl.Length(max(0, l.Resolve(base)) + add)
}

func gapOf(l style.Length, base float32) float32 {
	if l.Kind != style.Fixed || l.HasPct() && base < 0 {
		return 0
	}
	return max(0, l.Resolve(base))
}

func overflowOf(v string) zl.Overflow {
	if v == "visible" || v == "clip" || v == "" {
		return zl.Visible
	}
	return zl.Hidden
}

// itemStyle is an item's style for the engine, in a container whose
// content box is cw by ch (ch < 0: unknown), its margins and padding being
// percentages of ew.
func (l *Layout) itemStyle(c *Box, cw, ew, ch float32, flex bool) zl.Style {
	s := c.Style
	edges(c, max(ew, 0))
	hz := c.B[1] + c.B[3] + c.P[1] + c.P[3]
	vt := c.B[0] + c.B[2] + c.P[0] + c.P[2]
	ah, av := hz, vt
	if s.BoxSizing == "border-box" {
		ah, av = 0, 0
	}
	st := zl.NewStyle()
	st.Padding = zl.Edges{Left: c.B[3] + c.P[3], Right: c.B[1] + c.P[1], Top: c.B[0] + c.P[0], Bottom: c.B[2] + c.P[2]}
	st.Margin = zl.Edges{Left: c.M[3], Right: c.M[1], Top: c.M[0], Bottom: c.M[2]}
	st.MarginAuto = [4]bool{s.Margin[3].IsAuto(), s.Margin[1].IsAuto(), s.Margin[0].IsAuto(), s.Margin[2].IsAuto()}
	mx, my := mirrored(c.Parent)
	if mx {
		st.Margin.Left, st.Margin.Right = st.Margin.Right, st.Margin.Left
		st.MarginAuto[0], st.MarginAuto[1] = st.MarginAuto[1], st.MarginAuto[0]
	}
	if my {
		st.Margin.Top, st.Margin.Bottom = st.Margin.Bottom, st.Margin.Top
		st.MarginAuto[2], st.MarginAuto[3] = st.MarginAuto[3], st.MarginAuto[2]
	}
	room := cw - hz - c.M[1] - c.M[3]
	ws := [3]style.Length{s.Width, s.MinWidth, s.MaxWidth}
	for i := range ws {
		if c.Replaced == nil || ws[i].Kind == style.Stretch {
			ws[i] = l.usedWidth(c, ws[i], cw, room, i == 0)
		}
	}
	if m := s.MinWidth; flex && !flexColumn(c.Parent) && m.Kind == style.Auto && m.IsCalcSize() && c.Replaced == nil && !scrolls(c) {
		// (auto is its automatic minimum, in a calc-size() as well)
		mn, _ := l.contentWidths(c)
		if v, ok := m.CalcSize(mn+boxAdd(c, true), max(cw, 0)); ok {
			ws[1] = style.Px(max(0, v))
		}
	}
	height := usedHeight(c, s.Height, ch)
	st.Size = [2]zl.Dimension{dim(ws[0], cw, ah), dim(height, ch, av)}
	st.MinSize = [2]zl.Dimension{dim(ws[1], cw, ah), dim(usedHeight(c, s.MinHeight, ch), ch, av)}
	if s.MinHeight.Kind == style.Stretch && !s.MinHeight.IsCalcSize() && ch < 0 && flex {
		st.MinSize[1] = zl.Length(av) // (nothing, not its automatic minimum)
	}
	st.MaxSize = [2]zl.Dimension{dim(ws[2], cw, ah), dim(usedHeight(c, s.MaxHeight, ch), ch, av)}
	if s.Width.IsAuto() && !s.Width.IsCalcSize() && s.AspectRatio > 0 && c.Replaced == nil {
		// Its width by its ratio, if its height is known (a row's item
		// stretched across it too) and it isn't stretched across.
		p := c.Parent
		row := flex && !flexColumn(p)
		across := !flex && justifies(c) == "stretch" || flex && !row && stretchedIn(p, c, 1, 3)
		if !across {
			if w, ok := l.byRatio(c, ch); ok {
				st.Size[0] = zl.Length(w + hz)
			} else if row && ch >= 0 && !wraps(p) && s.Height.IsAuto() && stretched(p, c) {
				h := l.clampH(c, max(0, ch-vt-c.M[0]-c.M[2]), ch)
				st.Size[0] = zl.Length(l.ratioFloor(c, ratioWidth(c, h)) + hz)
			}
		}
	}
	if c.Replaced != nil {
		// A replaced element's size comes from it, through the measure.
		st.Size = [2]zl.Dimension{zl.Auto, zl.Auto}
		if _, ok := gives(c, true); ok && !flex && lastWord(s.JustifySelf) != "stretch" && !s.Width.HasPct() {
			// (its column's asked how wide it can be, whatever width it's
			// given: the measure)
		} else if definite(ws[0], cw) {
			st.Size[0] = dim(ws[0], cw, ah)
		} else if keyword(s.Width) && s.Width.Kind != style.Stretch && !s.Width.IsCalcSize() &&
			(!flex || flexColumn(c.Parent) || c.Replaced.Control != "") {
			// (in a row, an image's can come of the height it's stretched to)
			w, _ := l.replacedSize(c, -1, ch)
			st.Size[0] = zl.Length(w + hz)
		}
		if definite(height, ch) {
			st.Size[1] = dim(height, ch, av)
		}
	}
	if !flex {
		// A grid item's percentage width is of its grid area, which the
		// engine knows once the columns are sized (Google's side panel,
		// width: 100% in its column, was as wide as the whole grid).
		for _, p := range []struct {
			d *zl.Dimension
			l style.Length
		}{{&st.Size[0], s.Width}, {&st.MinSize[0], s.MinWidth}, {&st.MaxSize[0], s.MaxWidth}} {
			if v := p.l; cw >= 0 && (v.Kind == style.Stretch || v.Kind == style.FitContent) && (c.Replaced == nil || v.Kind == style.Stretch) {
				*p.d = zl.Dimension{Kind: zl.DimPercent, Of: func(b float32) float32 {
					return l.usedWidth(c, v, b, b-hz-c.M[1]-c.M[3], false).Px
				}, Add: ah}
				continue
			}
			if p.d.Kind == zl.DimAuto || p.l.Kind != style.Fixed || !p.l.HasPct() {
				continue
			}
			if p.l.Linear() {
				*p.d = zl.Dimension{Kind: zl.DimPercent, Value: p.l.Pct / 100, Add: p.l.Px + ah}
			} else {
				l := p.l
				*p.d = zl.Dimension{Kind: zl.DimPercent, Of: func(b float32) float32 { return max(0, l.Resolve(b)) }, Add: ah}
			}
		}
	}
	if !flex && ch < 0 {
		// (as tall as its grid area)
		for i, v := range []style.Length{s.Height, s.MinHeight, s.MaxHeight} {
			if v.Kind == style.Stretch {
				d := []*zl.Dimension{&st.Size[1], &st.MinSize[1], &st.MaxSize[1]}[i]
				*d = zl.Dimension{Kind: zl.DimPercent, Of: func(b float32) float32 { return usedHeight(c, v, b).Px }, Add: av}
			}
		}
	}
	st.Overflow = [2]zl.Overflow{overflowOf(s.OverflowX), overflowOf(s.OverflowY)}
	for i := range st.Overflow {
		if flex && unscrolled(s, i) { // (a grid's item that scrolls either way has no automatic minimum)
			st.Overflow[i] = zl.Visible
		}
	}
	self := s.AlignSelf
	if self == "auto" || self == "" {
		// (by the item's own direction)
		if v := itemsAlign(c.Parent); strings.HasPrefix(lastWord(v), "self-") {
			self = v
		}
	}
	down := !flex && turn(c.Parent.Style.WritingMode) == 0 || flex && !flexColumn(c.Parent)
	self = selfSided(self, c.Parent, s, down)
	st.AlignSelf, st.SafeSelf = alignOf(self), safely(self)
	justify := s.JustifySelf
	if !flex {
		if justify == "auto" || justify == "" {
			if v := c.Parent.Style.JustifyItems; strings.HasPrefix(lastWord(v), "self-") {
				justify = v
			}
		}
		justify = selfSided(justify, c.Parent, s, !down)
	}
	if ps := c.Parent.Style; !flex && turn(ps.WritingMode) == 0 {
		if justify == "auto" || justify == "" {
			justify = ps.JustifyItems // (by the item's own direction)
		}
		if justify = sided(justify, ps.Direction == "rtl"); lastWord(justify) == "legacy" {
			justify = "auto"
		}
	}
	st.JustifySelf, st.SafeJustifySelf = alignOf(justify), safely(justify)
	lined := false
	if p := c.Parent; flex && c.Replaced == nil {
		// Stretched across, it's as its line is.
		i, v, room, m := 1, s.Height, ch, [2]style.Length{s.Margin[0], s.Margin[2]}
		least, most := s.MinHeight, s.MaxHeight
		if flexColumn(p) {
			i, v, room, m = 0, s.Width, cw, [2]style.Length{s.Margin[1], s.Margin[3]}
			least, most = s.MinWidth, s.MaxWidth
		}
		if room < 0 || wraps(p) {
			st.LinedMin = least.Kind == style.Stretch && !least.IsCalcSize()
			st.LinedMax = most.Kind == style.Stretch && !most.IsCalcSize()
		}
		if v.Kind == style.Stretch && !v.IsCalcSize() && (room < 0 || wraps(p)) && !m[0].IsAuto() && !m[1].IsAuto() {
			if st.AlignSelf, lined, st.Lined = zl.AlignStretch, true, true; room < 0 {
				st.Size[i] = zl.Auto
			}
		}
	}
	for _, a := range []struct {
		self *zl.Align
		says string
	}{{&st.AlignSelf, s.AlignSelf}, {&st.JustifySelf, s.JustifySelf}} {
		if a.says == "normal" { // (its own, whatever its container says)
			if *a.self = zl.AlignStretch; !flex && c.Replaced != nil && c.Replaced.Control == "" {
				*a.self = zl.AlignStart
			}
		}
	}
	if r := c.Replaced; !flex && r != nil && r.Control == "" {
		// (its own size in its area, unless it's said to be stretched)
		for _, a := range []struct {
			self  *zl.Align
			items string
		}{{&st.JustifySelf, c.Parent.Style.JustifyItems}, {&st.AlignSelf, c.Parent.Style.AlignItems}} {
			if *a.self == zl.AlignNormal && alignOf(a.items) == zl.AlignNormal {
				*a.self = zl.AlignStart
			}
		}
	}
	if !flex && s.AspectRatio > 0 {
		// (nor is it stretched along the axis its ratio gives)
		if st.AlignSelf == zl.AlignNormal && alignOf(c.Parent.Style.AlignItems) == zl.AlignNormal && s.Height.IsAuto() && c.Replaced != nil {
			st.AlignSelf = zl.AlignStart
		}
		if c.Replaced != nil && st.JustifySelf == zl.AlignNormal && alignOf(c.Parent.Style.JustifyItems) == zl.AlignNormal && s.Width.IsAuto() && s.Height.Kind == style.Fixed {
			st.JustifySelf = zl.AlignStart
		}
		if c.Replaced == nil && !s.Width.IsCalcSize() && !keyword(s.Width) {
			st.WidthBy = func(h float32) float32 { return l.ratioFloor(c, ratioWidth(c, max(0, h-vt))) + hz }
		}
	}
	if !flex && ch < 0 {
		// (of its area, once the rows are sized)
		for i, v := range []style.Length{s.Height, s.MinHeight, s.MaxHeight} {
			if v.Kind == style.Fixed && v.HasPct() {
				d := []*zl.Dimension{&st.Size[1], &st.MinSize[1], &st.MaxSize[1]}[i]
				*d = zl.Dimension{Kind: zl.DimPercent, Of: func(b float32) float32 { return max(0, v.Resolve(b)) }, Add: av}
			}
		}
	}
	if !flex {
		st.WidthOfHeight = l.hangs(c) || c.Replaced != nil && (pctHigh(c) || st.AlignSelf == zl.AlignStretch ||
			st.AlignSelf == zl.AlignNormal && alignOf(c.Parent.Style.AlignItems) == zl.AlignStretch)
		if c.Replaced != nil && c.Replaced.Control == "" {
			l.keywordHeights(c, &st, cw, ch, room, av)
		}
	}
	if flex && lastWord(s.AlignSelf) == "baseline" {
		st.AlignSelf = flexAlign(s.AlignSelf)
	}
	if p := c.Parent; !flex && (gridTurned(p) || turn(p.Style.WritingMode) == 0) {
		along := turn(p.Style.WritingMode) == 0 // (its rows go across)
		for _, a := range []struct {
			to         *zl.Align
			own, items string
			across     bool
		}{{&st.AlignSelf, s.AlignSelf, p.Style.AlignItems, !along}, {&st.JustifySelf, s.JustifySelf, p.Style.JustifyItems, along}} {
			if a.own == "auto" || a.own == "" {
				a.own = a.items
			}
			if v, ok := baseAlign(p, c, a.own, a.across); ok {
				*a.to = v
			}
		}
	}
	if flex {
		st.ByContent = contentBased(c, ch)
		if isTable(c) {
			// A table's never narrower than its columns, and its height is
			// without its captions.
			if need := l.captionsNeed(c); st.MinSize[0].Kind == zl.DimAuto && need > 0 {
				st.MinSize[0] = zl.Length(need)
			} else if st.MinSize[0].Kind != zl.DimAuto {
				mn, _ := l.preferred(c)
				edges(c, max(ew, 0))
				st.MinSize[0] = zl.Length(max(ws[1].Resolve(max(cw, 0))+ah, mn+hz))
			}
			if len(tableGrid(c).caps) > 0 {
				st.Size[1] = zl.Auto
			}
		}
		if flexColumn(c.Parent) || c.Replaced != nil && c.Replaced.Control == "" || !height.IsAuto() {
			l.keywordHeights(c, &st, cw, ch, room, av)
		}
		st.Grow, st.Shrink = s.FlexIn(c.Parent.Style)
		st.Grow, st.Shrink = min(st.Grow, 1e15), min(st.Shrink, 1e15) // (calc(infinity))
		// A percentage of what isn't known is auto, but not stretched.
		if flexColumn(c.Parent) {
			st.NoStretch = !s.Width.IsAuto() && !lined
		} else {
			st.NoStretch = !s.Height.IsAuto() && !lined
		}
		if c.Parent.Style.Display.WebkitBox && !(c.Node != nil && c.Node.Is(atom.Fieldset)) { // (no automatic minimum in an old box, but a fieldset's)
			if i := flexAxis(c.Parent); st.MinSize[i].Kind == zl.DimAuto {
				st.MinSize[i] = zl.Length(0)
			}
		}
		main := cw
		if flexColumn(c.Parent) {
			main = ch
		}
		switch b := s.FlexBasis; {
		case b.IsCalcSize() && !b.OfSize():
			// (what it's of doesn't matter)
			if v, ok := b.CalcSize(0, main); ok {
				add := ah
				if flexColumn(c.Parent) {
					add = av
				}
				st.Basis = zl.Length(v + add)
			}
		case !flexColumn(c.Parent) && c.Replaced == nil && (keyword(b) || b.IsAuto() && s.Width.IsCalcSize()):
			st.Basis = zl.Length(l.basis(c, b, cw, room, ah))
		case flexColumn(c.Parent) && c.Replaced == nil && (keyword(b) || b.IsAuto() && s.Height.IsCalcSize()):
			st.Basis = zl.Length(l.basisDown(c, b, cw, ch, room, av))
		case b.Kind == style.MinContent || b.Kind == style.MaxContent || b.Kind == style.FitContent:
			// content: size from what's in it
			st.Basis = zl.Auto
			if c.Replaced != nil && c.Replaced.Control == "" {
				st.ByContent = true // (its size still says the least it is)
			} else if flexColumn(c.Parent) {
				st.Size[1] = zl.Auto
			} else {
				st.Size[0] = zl.Auto
			}
		case b.Kind == style.Fixed:
			if b.HasPct() && main < 0 {
				st.Basis = zl.Auto // (content)
			} else {
				add := ah
				if flexColumn(c.Parent) {
					add = av
				}
				st.Basis = zl.Length(max(0, b.Resolve(main)) + add)
			}
		}
	}
	return st
}

// containerStyle is a flex or grid container's style for the engine:
// its content box w wide, h tall (h < 0: auto, up to its min and max
// heights in a containing block cbH tall).
func containerStyle(b *Box, w, h, cbH float32) zl.Style {
	s := b.Style
	st := zl.NewStyle()
	if w >= 0 {
		st.Size[0] = zl.Length(w)
	}
	if h >= 0 {
		st.Size[1] = zl.Length(h)
	} else {
		vt := b.B[0] + b.B[2] + b.P[0] + b.P[2]
		if s.BoxSizing != "border-box" {
			vt = 0
		}
		if definite(s.MinHeight, cbH) {
			st.MinSize[1] = zl.Length(max(0, s.MinHeight.Resolve(cbH)-vt))
		}
		if definite(s.MaxHeight, cbH) {
			st.MaxSize[1] = zl.Length(max(0, s.MaxHeight.Resolve(cbH)-vt))
		}
	}
	st.Gap = [2]float32{gapOf(s.ColumnGap, w), gapOf(s.RowGap, h)}
	if isFlex(b) && turn(s.WritingMode) != 0 { // (its columns go down the page)
		st.Gap = [2]float32{gapOf(s.RowGap, w), gapOf(s.ColumnGap, h)}
	}
	if h < 0 && s.RowGap.HasPct() && isGrid(b) && !gridTurned(b) {
		st.Gap[1] = gapOf(s.RowGap, 0)
		st.RowGapOf = func(h float32) float32 { return gapOf(s.RowGap, h) }
	}
	justify, align := s.JustifyContent, s.AlignItems
	if isFlex(b) {
		justify, align = s.FlexAlign()
	}
	if st.AlignItems = alignOf(align); isFlex(b) {
		st.AlignItems = flexAlign(align)
	}
	if isGrid(b) && turn(s.WritingMode) == 0 {
		justify = sided(justify, s.Direction == "rtl")
	}
	st.JustifyItems = alignOf(s.JustifyItems)
	st.AlignContent = contentOf(s.AlignContent)
	st.JustifyContent = contentOf(justify)
	st.SafeJustify, st.SafeContent, st.SafeItems = safely(justify), safely(s.AlignContent), safely(align)
	st.SafeJustifyItems = safely(s.JustifyItems)
	if isFlex(b) {
		if j := lastWord(justify); j == "left" || j == "right" {
			// (along a column of a horizontal flow, they're the start; of
			// a vertical one, the page's left and right)
			mx, my := mirrored(b)
			from, on := mx, true
			if dir, _ := s.FlexFlow(); strings.HasPrefix(dir, "column") {
				on = turn(s.WritingMode) != 0
			} else if turn(s.WritingMode) != 0 {
				from = my
			}
			st.JustifyContent = zl.ContentStart
			if on && (j == "right") != from {
				st.JustifyContent = zl.ContentEnd
			}
		}
		st.Display = zl.Flex
		st.Direction = zl.Row
		if flexColumn(b) {
			st.Direction = zl.Column
		}
		dir, wrap := s.FlexFlow()
		st.Reverse = strings.HasSuffix(dir, "-reverse")
		st.Wrap = wraps(b)
		st.WrapReverse = strings.HasPrefix(wrap, "wrap-reverse")
		st.Balance, st.Lines = strings.HasSuffix(wrap, "balance"), s.FlexLineCount
	} else {
		st.Display = zl.Grid
	}
	return st
}

// byStyle says whether what itemStyle makes of item c goes by c's style
// (and its container) alone, not by what's in it or what it is.
func byStyle(c *Box) bool {
	s := c.Style
	return c.Replaced == nil && c.Node != nil && c.coll == nil && !isTable(c) && !isTick(c) && !isSubgrid(c) && !orthogonal(c) &&
		s.AspectRatio == 0 && !c.Parent.Style.Display.WebkitBox && !keyword(s.Width) && !keyword(s.Height) && !keyword(s.FlexBasis) &&
		!keyword(s.MinWidth) && !keyword(s.MaxWidth) && !keyword(s.MinHeight) && !keyword(s.MaxHeight)
}

// measureItem is an item's content measure for the engine: its content box
// at the width asked about (or its intrinsic widths), and its height
// laid out at that width; cb (its width), ch are its containing block.
func (l *Layout) measureItem(c *Box, cb *float32, ch float32) zl.MeasureFunc {
	return func(known [2]float32, avail [2]zl.AvailableSpace) [2]float32 {
		cw := *cb
		hz := c.B[1] + c.B[3] + c.P[1] + c.P[3]
		vt := c.B[0] + c.B[2] + c.P[0] + c.P[2]
		kw, kh := known[0]-hz, known[1]-vt
		if c.Replaced != nil {
			if s := c.Style; isFlex(c.Parent) && c.Replaced.Control == "" {
				// What it's asked along the line is its content's size,
				// whatever size it's given there (css-flexbox 4.5, 9.2):
				// the engine sees to that, and to its limits.
				auto, none := style.Length{Kind: style.Auto}, style.Length{Kind: style.None}
				if i := flexAxis(c.Parent); isNaN(known[i]) {
					st := *s
					if i == 0 {
						if st.MinWidth, st.MaxWidth = auto, none; cw >= 0 || !s.Width.HasPct() {
							st.Width = auto
						}
					} else {
						st.Height, st.MinHeight, st.MaxHeight = auto, auto, none
					}
					c.Style = &st
				}
				defer func() { c.Style = s }()
			}
			w, h := l.itemSize(c, cw, ch, avail[0], isNaN(kw))
			// What a size given one way makes of the other: its ratio. A
			// control has none (nor an audio's controls), unless
			// aspect-ratio gives one: a stretched input stays its height.
			ratio := float32(0)
			r := c.Replaced
			shapeless := r.Shapeless || r.NoRatio && (!r.Loaded || c.Node != nil && c.Node.Namespace == "svg")
			switch {
			case c.Style.AspectRatio > 0 && !(c.Style.AspectAuto && w > 0 && h > 0 && !shapeless && r.Control == ""):
				ratio = c.Style.AspectRatio
			case shapeless || r.Control != "" || r.Media && c.Node != nil && c.Node.Is(atom.Audio):
			case w > 0 && h > 0:
				ratio = w / h
			case !r.Loaded && !r.Failed && c.Node.Is(atom.Img):
				ratio = attrRatio(c.Node)
			}
			switch {
			case !isNaN(kw) && !isNaN(kh):
				return [2]float32{kw, kh}
			case !isNaN(kw) && ratio > 0 && !definite(c.Style.Height, ch):
				return [2]float32{kw, kw / ratio}
			case !isNaN(kh) && ratio > 0 && !definite(c.Style.Width, cw) && !keepsWidth(c):
				return [2]float32{kh * ratio, kh}
			}
			return [2]float32{w, h}
		}
		if orthogonal(c) && isGrid(c.Parent) {
			v := l.measureAcross(c, kw, kh, cw, avail[1])
			if isNaN(kw) && isNaN(kh) && avail[1].IsMinContent() {
				// (but as wide as its lines make it in the grid's height, or
				// in what room there is)
				room := zl.MaxContent
				if h, ok := l.areaRoom[c]; ok {
					room = zl.Definite(max(0, h-vt))
				} else if h := l.tall(c.Parent); h >= 0 {
					room = zl.Definite(max(0, h-vt-c.M[0]-c.M[2]))
				}
				v[0] = l.measureAcross(c, kw, kh, cw, room)[0]
			}
			return v
		}
		if orthogonal(c) && isNaN(kh) && flexColumn(c.Parent) && turn(c.Parent.Style.WritingMode) != 0 {
			// Along its lines: as short as its words let it be, or on one
			// line, whatever there's room for.
			if avail[1].IsMinContent() {
				return l.measureAcross(c, kw, kh, cw, avail[1])
			}
			return l.measureAcross(c, kw, kh, cw, zl.Definite(1e6))
		}
		if s := c.Style; isTable(c) && s.MinHeight.Kind == style.Fixed {
			// (its container's to see to)
			st := *s
			st.MinHeight = style.Length{Kind: style.Auto}
			c.Style = &st
			defer func() { c.Style = s }()
		}
		w := kw
		if isNaN(w) {
			w = l.itemWidth(c, kh, avail)
			if s := c.Style; s.AspectRatio > 0 && (cw >= 0 || !s.MinWidth.HasPct() && !s.MaxWidth.HasPct()) {
				w = l.clampW(c, w, cw, max(0, cw-hz)) // (its height is by it)
			}
		}
		if !isNaN(kh) {
			return [2]float32{w, kh}
		}
		if (avail[1].IsMinContent() || contentBased(c, ch)) && !c.Style.Height.IsAuto() {
			// Its content's height, whatever its own: a column's items
			// shrink down to that (css-flexbox 4.5).
			return [2]float32{w, l.contentHeight(c, w, cw, ch)}
		}
		return [2]float32{w, l.heightAt(c, w, cw, ch)}
	}
}

// contentBased says whether item c's of a column, ch high (< 0: not
// known), whose flex-basis has it go by what's in it, not by its height.
func contentBased(c *Box, ch float32) bool {
	b := c.Style.FlexBasis
	return isFlex(c.Parent) && flexColumn(c.Parent) && ch < 0 && !b.IsAuto() && !b.IsCalcSize() && !definite(b, ch)
}

// itemWidth is an item's width with none given: its preferred widths in
// the space it has, or in a grid what its ratio makes of its height h (NaN:
// not known).
func (l *Layout) itemWidth(c *Box, h float32, avail [2]zl.AvailableSpace) float32 {
	if !isNaN(h) && (isGrid(c.Parent) || flexColumn(c.Parent)) && c.Style.AspectRatio > 0 && c.Style.Width.IsAuto() {
		return l.ratioFloor(c, ratioWidth(c, h))
	}
	if !isNaN(h) && isGrid(c.Parent) && l.hangs(c) {
		// (as wide as what's in it is when it's this tall)
		defer l.tallNow(c, h)()
	}
	mn, mx := l.preferred(c)
	switch {
	case avail[0].IsMinContent():
		return mn
	case avail[0].IsDefinite() && finite(avail[0].Value()):
		return min(max(mn, avail[0].Value()), mx)
	}
	return mx
}

// itemSize is a replaced item's own size in avail; ask: its width isn't
// known, and is what's asked for.
func (l *Layout) itemSize(c *Box, cw, ch float32, avail zl.AvailableSpace, ask bool) (w, h float32) {
	grid := isGrid(c.Parent)
	if grid {
		// (its percentages are of its area, not of the grid)
		if cw = -1; avail.IsDefinite() && finite(avail.Value()) {
			cw = avail.Value()
		}
	}
	if s := c.Style; cw >= 0 && grid && (s.MaxWidth.HasPct() || s.MinWidth.HasPct()) {
		// (the space given has them taken into it already)
		st := *s
		if s.MaxWidth.HasPct() {
			st.MaxWidth = style.Px(cw + boxAdd(c, true))
		}
		if s.MinWidth.HasPct() {
			st.MinWidth = style.Length{Kind: style.Auto}
		}
		c.Style = &st
		defer func() { c.Style = s }()
	}
	w, h = l.replacedSize(c, cw, ch)
	if !ask || !avail.IsMinContent() {
		return w, h
	}
	if v, ok := gives(c, grid); ok {
		if c.Style.BoxSizing == "border-box" {
			v = max(0, v-boxAdd(c, true))
		}
		return v, h
	}
	if s := c.Style; !s.Width.IsAuto() && !keyword(s.Width) && !s.Width.IsCalcSize() {
		// The least it is, whatever width it's given: what a row's item
		// shrinks down to (css-flexbox 4.5).
		st := *s
		st.Width = style.Length{Kind: style.Auto}
		c.Style = &st
		w, _ = l.replacedSize(c, cw, ch)
		c.Style = s
	}
	return w, h
}

// measureWidth is measureItem's width alone (no laying out for a height).
func (l *Layout) measureWidth(c *Box, cw *float32, ch float32) func(known [2]float32, avail [2]zl.AvailableSpace) float32 {
	return func(known [2]float32, avail [2]zl.AvailableSpace) float32 {
		if c.Replaced != nil || isGrid(c.Parent) && orthogonal(c) {
			return l.measureItem(c, cw, ch)(known, avail)[0]
		}
		hz := c.B[1] + c.B[3] + c.P[1] + c.P[3]
		if kw := known[0] - hz; !isNaN(kw) {
			return kw
		}
		return l.itemWidth(c, known[1]-(c.B[0]+c.B[2]+c.P[0]+c.P[2]), avail)
	}
}

// big says whether a box has many boxes in it (laying it out is slow).
func (l *Layout) big(b *Box) bool {
	if n, ok := l.sizes[b]; ok {
		return n >= bigBoxes
	}
	if l.signed && b.sig != 0 {
		return b.count >= bigBoxes
	}
	n := 0
	var count func(x *Box) bool
	count = func(x *Box) bool {
		n++
		for _, k := range x.Children {
			if n >= bigBoxes || !count(k) {
				return false
			}
		}
		return true
	}
	count(b)
	if l.sizes == nil {
		l.sizes = map[*Box]int{}
	}
	l.sizes[b] = n
	return n >= bigBoxes
}

const bigBoxes = 1000

type hkey struct {
	b    *Box
	w    float32
	cw   float32
	ch   float32
	kind uint8
}

// heightAt is an item's content height laid out with a content box w
// wide.
func (l *Layout) heightAt(c *Box, w, cw, ch float32) (tall float32) {
	cw = max(cw, 0)
	if !finite(w) {
		_, w = l.preferred(c) // laid out as wide as it would be
	}
	kcw, kch := cbUsed(c, cw, ch)
	k := hkey{c, w, kcw, kch, 0}
	if !l.signed || isSubgrid(c) {
		if h, ok := l.heights[k]; ok {
			return h
		}
		return l.measureHeight(c, w, cw, ch, k)
	}
	mk := memoKey{tableCtx(c, c.sig), w, kcw, kch, l.hangKey(c)}
	at := tallAt{sig: mk.sig, w: w, cw: kcw, ch: kch}
	own := mk.hang == 0 && !c.tabs && !l.turned // (it goes by nothing but the box)
	if own {
		if h, ok := c.tallWas(at); ok {
			if l.Memo.Check {
				if now := l.measureHeight(c, w, cw, ch, k); abs32(now-h) > 0.01 {
					mismatch("height", c, h, now)
				}
			}
			return h
		}
		defer func() {
			at.h = tall
			c.tallIs(at)
		}()
	}
	if h, ok := l.heights[k]; ok {
		return h
	}
	if h, ok := l.Memo.height(mk); ok {
		if l.Memo.Check {
			if now := l.measureHeight(c, w, cw, ch, k); abs32(now-h) > 0.01 {
				mismatch("height", c, h, now)
			}
		}
		l.heights[k] = h
		return h
	}
	h := l.measureHeight(c, w, cw, ch, k)
	l.Memo.heights[mk] = h
	return h
}

// contentHeight is heightAt as if c's height were auto.
func (l *Layout) contentHeight(c *Box, w, cw, ch float32) float32 {
	cw = max(cw, 0)
	if !finite(w) {
		_, w = l.preferred(c)
	}
	k := hkey{c, w, cw, ch, 1}
	if h, ok := l.heights[k]; ok {
		return h
	}
	own := c.Style
	s := *own
	s.Height = style.Length{Kind: style.Auto}
	c.Style = &s
	l.measuring++ // (never kept as its layout in full)
	h := l.measureHeight(c, w, cw, ch, k)
	l.measuring--
	c.Style = own
	c.fullAt = nil
	return h
}

// cbUsed is what of a containing block cw by ch an item laid out w wide
// has its height depend on (for keying what it measured): the width if
// its padding is a percentage of it, the height if its height, min or max
// is. What's in it is in its own content box, w wide; its margins don't
// bear on its height. (Not knowing, an item measured at one width was
// measured again for each container size it was asked about at.)
func cbUsed(c *Box, cw, ch float32) (float32, float32) {
	if c.Replaced != nil {
		return cw, ch
	}
	s := c.Style
	kcw, kch := float32(-2), float32(-2)
	for _, p := range s.Padding {
		if p.HasPct() {
			kcw = cw
			break
		}
	}
	if s.Height.HasPct() || s.MinHeight.HasPct() || s.MaxHeight.HasPct() {
		kch = ch
	}
	return kcw, kch
}

// measureHeight is heightAt's laying out: c's content height at w.
func (l *Layout) measureHeight(c *Box, w, cw, ch float32, k hkey) float32 {
	c.forced = &[2]float32{w, -1}
	// A big item is laid out in full: its container will most likely
	// put it at this width, and then needn't lay it out again.
	full := l.measuring == 0 && l.big(c)
	if !full {
		l.measuring++
		// Laid out to measure, its lines are without their text: what it,
		// and what it's in, were laid out in full at is gone (kept, they'd
		// be shown so: an outer grid sizing its columns measures what's
		// deep in an item laid out in full already).
		unfull(c)
	}
	m := c.M
	l.block(c, cw, ch, true, nil, 0, 0)
	c.M = m // (not what's left over given to its auto margins: its container's to do)
	if !full {
		l.measuring--
	}
	c.forced = nil
	h := c.H - (c.B[0] + c.B[2] + c.P[0] + c.P[2])
	l.heights[k] = h
	if full {
		c.fullAt = &[4]float32{w, cw, ch, h}
	}
	return h
}

// byAreas says whether any of kids, a grid's items (or its subgrids'), is
// as wide as its lines make it in the height of the tracks it's in.
func byAreas(kids []*Box) bool {
	return slices.ContainsFunc(kids, func(c *Box) bool {
		return orthogonal(c) || isSubgrid(c) && byAreas(items(c))
	})
}

// inAreas has those items measured as tall as root's layout has them, until
// what it gives is called.
func (l *Layout) inAreas(root *zl.Node, kids []*Box) func() {
	was := l.areaRoom
	l.areaRoom = maps.Clone(was)
	if l.areaRoom == nil {
		l.areaRoom = map[*Box]float32{}
	}
	var note func(n *zl.Node, kids []*Box)
	note = func(n *zl.Node, kids []*Box) {
		for i, c := range kids {
			if i >= len(n.Children) {
				break
			}
			if orthogonal(c) {
				l.areaRoom[c] = n.Children[i].Layout.H
			} else if isSubgrid(c) {
				note(n.Children[i], items(c))
			}
		}
	}
	note(root, kids)
	return func() { l.areaRoom = was }
}

// flexGrid lays out a flex or grid container's items in its content box,
// w wide and ownH tall (< 0: auto), and returns its content height.
func (l *Layout) flexGrid(b *Box, w, ownH, pct, cbH float32) float32 {
	root, kids, gs := l.engineTree(b, w, ownH, pct, cbH)
	hAvail := zl.MaxContent
	if ownH >= 0 {
		hAvail = zl.Definite(ownH)
	}
	root.NoteGaps = l.measuring == 0 && b.Style.HasRules()
	zl.ComputeExact(root, zl.Definite(w), hAvail)
	if ownH >= 0 && len(kids) > 1 && isGrid(b) && turn(b.Style.WritingMode) != 0 && byAreas(kids) {
		done := l.inAreas(root, kids)
		root, kids, gs = l.engineTree(b, w, ownH, pct, cbH)
		root.NoteGaps = l.measuring == 0 && b.Style.HasRules()
		zl.ComputeExact(root, zl.Definite(w), hAvail)
		done()
	}
	l.rowsH = 0
	if !isFlex(b) {
		i := 1
		if gridTurned(b) {
			i = 0
		}
		for _, v := range [][]float32{root.Tracks[i], root.Gutters[i]} {
			for _, h := range v {
				l.rowsH += h
			}
		}
	}
	if l.measuring == 0 && !isFlex(b) {
		b.Tracks, b.tracksBefore = root.Tracks, root.Before
		if gridTurned(b) {
			b.Tracks[0], b.Tracks[1] = b.Tracks[1], b.Tracks[0]
			b.tracksBefore[0], b.tracksBefore[1] = b.tracksBefore[1], b.tracksBefore[0]
		}
		b.lines = linesOf(b, root, gs, w)
		b.tracksAt = tracksAt(b, root, w)
	}
	if l.measuring == 0 {
		b.gaps = noteGaps(b, root, w)
	}
	left, top, cw := b.B[3]+b.P[3], b.B[0]+b.P[0], w
	col := isFlex(b) && flexColumn(b)
	mx, my := mirrored(b)
	for i, c := range kids {
		n := root.Children[i].Layout
		w, pctH := w, pct
		if isGrid(b) { // (in its area)
			if pctH = n.AreaH; !gridTurned(b) {
				w = n.AreaW
			}
		}
		c.inArea = w
		edges(c, max(w, 0)) // (measuring it may have made something of its auto margins)
		hz := c.B[1] + c.B[3] + c.P[1] + c.P[3]
		vt := c.B[0] + c.B[2] + c.P[0] + c.P[2]
		m := c.M
		c.forced = &[2]float32{max(0, n.W-hz), max(0, n.H-vt)}
		// Its height is definite if it says, or it's stretched across a
		// row's line or a grid area, or by its ratio (once they're sized: Blink's, as
		// css-flexbox 9.8.11), or the container's is and the item's
		// flexed down a column.
		if col {
			c.indefH = pctH < 0 && !basisKnown(c) && !(c.Style.AspectRatio > 0 && c.Replaced == nil && c.Style.Height.IsAuto())
		} else {
			c.indefH = !definite(c.Style.Height, pctH) && !stretched(b, c) && !(c.Style.AspectRatio > 0 && c.Replaced == nil)
		}
		if rn := root.Children[i]; len(rn.Children) == 0 {
			c.subLines = [2]int{}
			for a, on := range rn.Style.Subgrid {
				n := rn.SubTracks(a)
				if !on || n == 0 {
					continue
				}
				c.subLines[a] = n + 1
				if c.Style.HasRules() { // (drawn in its gaps, though it's empty)
					at := rn.Layout.Col
					if a == 1 {
						at = rn.Layout.Line
					}
					sizes, gutters := rn.Given(a)
					names, areas := gs.inherited(a, at, n)
					c.sub[a] = &subgridTracks{sizes, gutters, names, areas}
				}
			}
		} else {
			// A subgrid: laid out on the tracks the grid gave it.
			for a, on := range rn.Style.Subgrid {
				if on {
					at := rn.Layout.Col
					if a == 1 {
						at = rn.Layout.Line
						c.shims = nil
						for _, cn := range rn.Children {
							c.shims = append(c.shims, cn.Shim)
						}
					}
					names, areas := gs.inherited(a, at, len(rn.Tracks[a]))
					c.sub[a] = &subgridTracks{slices.Clone(rn.Tracks[a]), slices.Clone(rn.Gutters[a]), names, areas}
					c.subLines[a] = len(names)
				}
			}
		}
		if f := c.fullAt; f == nil || !c.indefH || f[0] != c.forced[0] || f[1] != w || f[2] != pctH || abs32(f[3]-c.forced[1]) > 0.01 {
			l.block(c, w, pctH, true, nil, 0, 0)
		} // else laid out at this size already, measuring it
		c.fullAt = nil
		c.forced, c.indefH = nil, false
		c.M = m
		c.X, c.Y = left+n.X, top+n.Y
		if mx {
			c.X = left + cw - n.X - n.W
		}
		if my {
			c.Y = top + root.Layout.H - n.Y - n.H
		}
	}
	h := root.Layout.H
	b.baselines(kids, func(i int) *zl.Layout { return &root.Children[i].Layout })
	for _, c := range b.Children {
		if isAbs(c) {
			c.staticX, c.staticY = left, top
			c.staticSpace = [2]float32{w, h}
			c.staticAlign, c.staticSafe = staticAlign(b, c)
		}
	}
	b.top, b.bottom = b.strut(0), b.strut(2)
	b.selfCollapse = false
	return h
}

// justifies is how grid item c goes across its area: its justify-self, or
// the grid's justify-items.
func justifies(c *Box) string {
	v := c.Style.JustifySelf
	if v == "auto" || v == "" {
		v = c.Parent.Style.JustifyItems
	}
	return lastWord(v)
}

// basisKnown says whether item c of a column of unknown height has a
// flex-basis that's a length: its height is then definite, whatever
// flexing makes of it (Chrome's rule).
func basisKnown(c *Box) bool {
	b := c.Style.FlexBasis
	if b.IsAuto() {
		b = c.Style.Height
	}
	return definite(b, -1)
}

// stretched says whether a flex or grid item is stretched across its
// container (align-self stretch, or normal, and no height or auto
// margins).
func stretched(b, c *Box) bool { return c.Style.Height.IsAuto() && stretchedIn(b, c, 0, 2) }

// itemsAlign is the align-items flex or grid container b goes by.
func itemsAlign(b *Box) string {
	if isFlex(b) {
		_, a := b.Style.FlexAlign()
		return a
	}
	return b.Style.AlignItems
}

// stretchedIn is stretched but for its size, its margins on the sides
// given.
func stretchedIn(b, c *Box, m0, m1 int) bool {
	cs := c.Style
	if cs.Margin[m0].IsAuto() || cs.Margin[m1].IsAuto() {
		return false
	}
	a := cs.AlignSelf
	if a == "auto" || a == "" {
		a = itemsAlign(b)
	}
	switch lastWord(a) {
	case "stretch", "normal", "":
		return true
	}
	return false
}

// staticAlign is where an absolutely positioned child of a flex or grid
// container goes in its content box, as if it were its only item: a
// fraction of the free space across and down, and where it goes if there's
// none and it's to be safe (0: there all the same, 1: its left or top
// edge at that, 2: its right or bottom). Safe's only what it says itself,
// in b as its containing block and lying as b does (Chrome's).
func staticAlign(b, c *Box) (at [2]float32, safe [2]uint8) {
	mirror := [2]bool{}
	mirror[0], mirror[1] = mirrored(b)
	own := [2]bool{}
	own[0], own[1] = goesBack(c.Style)
	s, cs := b.Style, c.Style
	self := func(own, items string) string {
		if own == "auto" || own == "" {
			return items
		}
		return own
	}
	// frac is where v puts it in axis a; reverse, a flex container's lines
	// or items going the other way; inline, along its lines.
	apart := containingBlock(c) != b || (turn(cs.WritingMode) == 0) != (turn(s.WritingMode) == 0)
	frac := func(a int, v string, reverse, inline bool) {
		start := float32(0)
		if mirror[a] {
			start = 1
		}
		if !apart && (v == cs.AlignSelf || v == cs.JustifySelf) && strings.HasPrefix(v, "safe ") {
			safe[a] = 1 + uint8(start)
		}
		f := start
		switch w := lastWord(v); w {
		case "center", "space-around", "space-evenly":
			f = 0.5
		case "end":
			f = 1 - start
		case "flex-end":
			if !reverse {
				f = 1 - start
			}
		case "flex-start", "normal", "", "stretch", "space-between":
			if reverse {
				f = 1 - start
			}
		case "baseline":
			if strings.HasPrefix(v, "last") {
				f = 1 - start
			}
		case "self-start", "self-end":
			f = 0
			if own[a] != (w == "self-end") {
				f = 1
			}
		case "left", "right":
			if a == 0 || inline {
				f = 0
				if w == "right" {
					f = 1
				}
			}
		}
		at[a] = f
	}
	across, down := 0, 1 // the axes of its lines, and across them
	if isGrid(b) {
		if gridTurned(b) {
			across, down = 1, 0
		}
		frac(across, self(cs.JustifySelf, s.JustifyItems), false, true)
		frac(down, self(cs.AlignSelf, s.AlignItems), false, false)
		return at, safe
	}
	dir, wrap := s.FlexFlow()
	justify, align := s.FlexAlign()
	if flexColumn(b) {
		across, down = 1, 0
	}
	frac(across, justify, strings.HasSuffix(dir, "-reverse"), !strings.HasPrefix(dir, "column"))
	frac(down, self(cs.AlignSelf, align), strings.HasPrefix(wrap, "wrap-reverse"), false)
	return at, safe
}

// goesBack says whether what's styled s starts at its right, and at its
// bottom.
func goesBack(s *style.Style) (x, y bool) {
	rtl := s.Direction == "rtl"
	switch s.WritingMode {
	case "vertical-rl", "sideways-rl":
		return true, rtl
	case "vertical-lr":
		return false, rtl
	case "sideways-lr":
		return false, !rtl
	}
	return rtl, false
}

// selfSided is v, how flex or grid container b's item styled s is aligned
// down the page (or across it), with self-start and self-end as the
// container's start or end: the item's own starts where its flow does.
func selfSided(v string, b *Box, s *style.Style, down bool) string {
	w := lastWord(v)
	if w != "self-start" && w != "self-end" {
		return v
	}
	ix, iy := goesBack(s)
	bx, by := goesBack(b.Style)
	if was := v[:len(v)-len(w)]; (w == "self-start") == (down && iy == by || !down && ix == bx) {
		return was + "start"
	} else {
		return was + "end"
	}
}

// flexAlign is alignOf for a flex container's items, which may be aligned
// by their baselines.
func flexAlign(s string) zl.Align {
	if lastWord(s) != "baseline" {
		return alignOf(s)
	}
	if strings.HasPrefix(s, "last") {
		return zl.AlignLastBaseline
	}
	return zl.AlignBaseline
}

// based says whether item c of flex or grid container b is aligned by a
// baseline down the page (or across it), and whether that's its last.
func based(b, c *Box, across bool) (yes, last bool) {
	m := c.Style.Margin
	if across {
		m[0], m[2] = m[1], m[3]
	}
	if isFlex(b) && flexColumn(b) != across || isGrid(b) && gridTurned(b) != across || m[0].IsAuto() || m[2].IsAuto() {
		return false, false
	}
	a := c.Style.AlignSelf
	if a == "auto" || a == "" {
		a = itemsAlign(b)
	}
	return lastWord(a) == "baseline", strings.HasPrefix(a, "last")
}

// itemBaseline is how far below its top item c's first or last baseline
// is: its bottom, if it has none.
func itemBaseline(c *Box, last bool) float32 {
	b := c.Baseline
	if last {
		b = c.LastBaseline
	}
	if b < 0 {
		return c.H
	}
	return b
}

// baseIn is how far below the top of b (or, across, from its left) item
// c's first or last baseline is.
func baseIn(b, c *Box, last, across bool) float32 {
	if across {
		at, _ := acrossAt(b, c, last)
		return c.X + at
	}
	return c.Y + itemBaseline(c, last)
}

type baseKey struct {
	c            *Box
	w, h, cw, ch float32
}

// baselineAt is itemBaseline of c, once it's w by h.
func (l *Layout) baselineAt(c *Box, cb *float32, ch float32) func(w, h float32, last bool) float32 {
	f := l.laidAt(c, cb, ch)
	return func(w, h float32, last bool) float32 {
		v := f(w, h)
		if last {
			return v.down[1]
		}
		return v.down[0]
	}
}

// laidAt is where c's baselines are, once it's w by h.
func (l *Layout) laidAt(c *Box, cb *float32, ch float32) func(w, h float32) basesAt {
	return func(w, h float32) basesAt {
		cw := *cb
		k := baseKey{c, w, h, cw, ch}
		v, ok := l.bases[k]
		if !ok {
			hz := c.B[1] + c.B[3] + c.P[1] + c.P[3]
			vt := c.B[0] + c.B[2] + c.P[0] + c.P[2]
			c.forced, c.indefH = &[2]float32{max(0, w-hz), max(0, h-vt)}, !definite(c.Style.Height, ch)
			l.measuring++
			unfull(c)
			m := c.M
			l.block(c, cw, ch, true, nil, 0, 0)
			c.M = m
			l.measuring--
			c.forced, c.indefH = nil, false
			for i := range 2 {
				v.down[i] = itemBaseline(c, i == 1)
				v.ownDown[i] = turn(c.Style.WritingMode) == 0 && [2]float32{c.Baseline, c.LastBaseline}[i] >= 0
				v.across[i], v.ownAcross[i] = acrossAt(c.Parent, c, i == 1)
			}
			if l.bases == nil {
				l.bases = map[baseKey]basesAt{}
			}
			l.bases[k] = v
		}
		return v
	}
}

// baselines sets flex or grid container b's own, from its items laid out,
// at being where the engine put each: of its first and last lines as
// they're seen, an item's aligned by one if there is one, or its first's
// and its last's.
func (b *Box) baselines(kids []*Box, place func(i int) *zl.Layout) {
	b.across = [2]float32{-1, -1}
	b.baselinesIn(kids, place, false)
	if turn(b.Style.WritingMode) != 0 {
		b.baselinesIn(kids, place, true)
	}
}

// baselinesIn is baselines down the page, or a vertical flow's across it.
func (b *Box) baselinesIn(kids []*Box, place func(i int) *zl.Layout, across bool) {
	first, final := &b.Baseline, &b.LastBaseline
	if across {
		first, final = &b.across[0], &b.across[1]
	}
	*first, *final = -1, -1
	n := len(kids)
	if n == 0 {
		return
	}
	if isGrid(b) {
		b.gridBaselines(kids, place, across)
		return
	}
	lines := func(i int) int { return place(i).Line }
	lo, hi := 0, 0
	back, up := false, false
	dir, wrap := b.Style.FlexFlow()
	back, up = strings.HasSuffix(dir, "-reverse"), strings.HasPrefix(wrap, "wrap-reverse")
	hi = lines(n - 1)
	if up {
		lo, hi = hi, lo
	}
	find := func(line int, last bool) float32 {
		var at *Box
		for i := range kids {
			if last != back {
				i = n - 1 - i
			}
			if c := kids[i]; lines(i) == line {
				if at == nil {
					at = c
				}
				if yes, end := based(b, c, across); yes {
					return baseIn(b, c, end, across)
				}
			}
		}
		if at == nil {
			return -1
		}
		return baseIn(b, at, last, across)
	}
	*first, *final = find(lo, false), find(hi, true)
}

// gridBaselines is baselines for a grid: its first and last rows with
// anything in them.
func (b *Box) gridBaselines(kids []*Box, place func(i int) *zl.Layout, across bool) {
	// (turned, its rows are the engine's columns)
	lines := func(i int) (line, lastLine, col int) {
		if p := place(i); !across {
			return p.Line, p.LastLine, p.Col
		} else {
			return p.Col, p.LastCol, p.Line
		}
	}
	find := func(last bool) float32 {
		row := func(i int) int {
			line, lastLine, _ := lines(i)
			if last {
				return -lastLine
			}
			return line
		}
		first := row(0)
		for i := range kids {
			first = min(first, row(i))
		}
		var at, by *Box // the row's first item, and its first aligned by a baseline
		var atCol, byCol int
		var end bool
		for i, c := range kids {
			if row(i) != first {
				continue
			}
			line, lastLine, col := lines(i)
			if last {
				col = -col
			}
			if at == nil || col < atCol {
				at, atCol = c, col
			}
			yes, e := based(b, c, across)
			if e != last && line != lastLine {
				yes = false // (it's aligned with another row's)
			}
			if yes && (by == nil || end != last && e == last || col < byCol && (e == last || end != last)) {
				by, byCol, end = c, col, e
			}
		}
		if by != nil {
			return baseIn(b, by, end, across)
		}
		return baseIn(b, at, last, across)
	}
	if across {
		b.across = [2]float32{find(false), find(true)}
	} else {
		b.Baseline, b.LastBaseline = find(false), find(true)
	}
}

// lineBase is the baseline b, an atomic inline, sits on its line by: its
// last, but a flex or grid container's first.
func (b *Box) lineBase() float32 {
	if isFlex(b) || isGrid(b) {
		return b.Baseline
	}
	return b.LastBaseline - b.lineUp
}

// pctEdges says whether c's margins or padding are percentages.
func pctEdges(c *Box) bool {
	for i := range 4 {
		if c.Style.Margin[i].HasPct() || c.Style.Padding[i].HasPct() {
			return true
		}
	}
	return false
}

// engineTree is b's items as engine nodes (and a grid's setup).
func (l *Layout) engineTree(b *Box, w, ownH, pct, cbH float32) (*zl.Node, []*Box, *gridSetup) {
	kids := items(b)
	root := &zl.Node{Style: containerStyle(b, w, ownH, cbH)}
	flex := isFlex(b)
	if flex && pct < 0 {
		gap := b.Style.RowGap
		if turn(b.Style.WritingMode) != 0 {
			gap = b.Style.ColumnGap
		}
		root.Style.Gap[1] = gapOf(gap, -1) // (its height isn't definite, if known)
	}
	var g *gridSetup
	if !flex {
		if gridTurned(b) {
			g = newGridSetup(b, ownH, w)
		} else {
			g = newGridSetup(b, w, ownH)
		}
		g.apply(&root.Style)
		for a, on := range subgrid(b) {
			if t := b.sub[a]; on && t != nil {
				root.Style.Gap[a] = 0 // its parent's gaps
				root.Style.NoMore[a] = true
				if len(t.gutters) > 0 {
					root.Style.Gap[a] = t.gutters[0]
				}
			}
		}
	}
	if !flex {
		pct = -1 // (an item's percentages are of its area)
	}
	nodes := make([]zl.Node, len(kids))
	var like *Box // the last item that's as its style says (byStyle)
	var alike zl.Style
	root.Children = make([]*zl.Node, 0, len(kids))
	for i, c := range kids {
		cb, ew := &w, w
		byArea := !flex && !isSubgrid(c) && !gridTurned(b) && pctEdges(c)
		if byArea {
			cb, ew = new(float32), 0
			*cb = w
		}
		var st zl.Style
		if plain := byStyle(c); plain && like != nil && like.Style == c.Style && !byArea {
			// (as the one before: most containers' items are alike)
			c.M, c.B, c.P = like.M, like.B, like.P
			if st = alike; !flex {
				st.WidthOfHeight = l.hangs(c)
			}
		} else if st = l.itemStyle(c, w, ew, pct, flex); plain && !byArea {
			like, alike = c, st
		}
		if g != nil {
			g.place(c, &st)
		}
		n := &nodes[i]
		*n = zl.Node{Style: st, Measure: l.measureItem(c, cb, pct), MeasureWidth: l.measureWidth(c, cb, pct),
			Baseline:  l.baselineAt(c, cb, pct),
			BaseAt:    l.baseAt(b, c, cb, pct),
			WidthFree: c.Replaced == nil} // (a replaced item's width can come of its height: its ratio)
		if byArea {
			n.InArea = func(aw float32) {
				st := l.itemStyle(c, w, aw, pct, false)
				s := &n.Style
				s.Size, s.MinSize, s.MaxSize, s.Padding, s.Margin = st.Size, st.MinSize, st.MaxSize, st.Padding, st.Margin
				if *cb = aw; aw < 0 {
					*cb = w
				}
			}
		}
		if g != nil && isSubgrid(c) {
			l.subgridNode(c, n, g, w, pct)
		}
		if g != nil && subgrid(b)[1] && i < len(b.shims) {
			n.Shimmed, n.Shim = true, b.shims[i]
		}
		root.Children = append(root.Children, n)
	}
	if gridTurned(b) {
		turnGrid(root)
	}
	return root, kids, g
}

// subgridNode makes n, subgrid c's node in its parent's tree, a grid of
// c's items, for the parent to size its tracks with them (and lay c out
// on them). Their containing block is taken to be the parent's, w by
// pct.
func (l *Layout) subgridNode(c *Box, n *zl.Node, in *gridSetup, w, pct float32) {
	cs := containerStyle(c, -1, -1, -1)
	st := &n.Style
	st.Display, st.Gap = zl.Grid, cs.Gap
	st.OwnGap = [2]bool{c.Style.ColumnGap.Kind == style.Fixed, c.Style.RowGap.Kind == style.Fixed}
	st.AlignItems, st.JustifyItems, st.AlignContent, st.JustifyContent = cs.AlignItems, cs.JustifyItems, cs.AlignContent, cs.JustifyContent
	st.Subgrid = subgrid(c)
	// Its lines' names, as far as it's known where they are.
	was := c.sub
	for a, on := range st.Subgrid {
		if !on {
			continue
		}
		p := [2]zl.Placement{st.Column, st.Row}[a]
		at, span := -maxLine*2, max(1, p.Span)
		if p.Fixed {
			at, span = p.From, p.To-p.From
		}
		names, areas := in.inherited(a, at, span)
		c.sub[a] = &subgridTracks{names: names, areas: areas}
	}
	cg := newGridSetup(c, -1, -1)
	c.sub = was
	cg.apply(st)
	for _, cc := range items(c) {
		cst := l.itemStyle(cc, w, w, pct, false)
		cg.place(cc, &cst)
		cn := &zl.Node{Style: cst, Measure: l.measureItem(cc, &w, pct), MeasureWidth: l.measureWidth(cc, &w, pct),
			BaseAt: l.baseAt(c, cc, &w, pct), WidthFree: cc.Replaced == nil}
		if isSubgrid(cc) {
			l.subgridNode(cc, cn, cg, w, pct)
		}
		n.Children = append(n.Children, cn)
	}
}

// flexGridPreferred is a flex or grid container's min- and max-content
// widths.
func (l *Layout) flexGridPreferred(b *Box) (mn, mx float32) {
	// (how many columns its items need can depend on its rows; and how
	// wide an image is on how far it's stretched)
	h := l.tall(b)
	if h >= 0 {
		edges(b, 0)
	}
	if isGrid(b) && (h >= 0 || slices.ContainsFunc(items(b), isSubgrid)) && byAreas(items(b)) {
		// (a subgrid may say how tall it is where b doesn't)
		root, kids, _ := l.engineTree(b, -1, h, h, -1)
		root.Style.Size[0] = zl.Auto
		down := zl.MaxContent
		if h >= 0 {
			down = zl.Definite(h)
		}
		zl.ComputeExact(root, zl.MaxContent, down)
		defer l.inAreas(root, kids)()
	}
	for i, a := range []zl.AvailableSpace{zl.MinContent, zl.MaxContent} {
		h := h
		if i == 0 && isFlex(b) && flexColumn(b) && wraps(b) {
			h = -1 // (its least is its widest item's, on however many lines)
		}
		root, kids, _ := l.engineTree(b, -1, h, h, -1)
		root.Style.Size[0] = zl.Auto
		if i == 0 && isFlex(b) {
			// Pictures sized by a percentage give way: they take no room
			// at the least (gives).
			for j, c := range kids {
				if _, ok := gives(c, true); ok && c.Replaced.Control == "" {
					st := &root.Children[j].Style
					st.Size[0] = zl.Length(c.B[1] + c.B[3] + c.P[1] + c.P[3])
					st.Basis, st.ByContent = zl.Auto, false
				}
			}
		}
		w := zl.ComputeWidth(root, a)
		if i == 0 {
			mn = w
		} else {
			mx = w
		}
	}
	return mn, max(mn, mx)
}

// basis is the flex base size (its border box's, add being what its
// box-sizing box lacks of that) of c, a row's item whose flex-basis b is
// a keyword or a calc-size(), or auto with a width that's one.
func (l *Layout) basis(c *Box, b style.Length, cw, room, add float32) float32 {
	if b.Kind != style.Auto {
		return max(0, l.usedWidth(c, b, cw, room, false).Px) + add
	}
	// auto: its width, or what its content makes it.
	_, w := l.preferred(c)
	w += boxAdd(c, true)
	switch v := c.Style.Width; {
	case v.Kind == style.Auto:
		if x, ok := v.CalcSize(w, cw); ok {
			w = x
		}
	case keyword(v):
		w = l.usedWidth(c, v, cw, room, false).Px
	case !v.HasPct() || cw >= 0:
		w = v.Resolve(cw)
	}
	if x, ok := b.CalcSize(w, cw); ok {
		w = x
	}
	return max(0, w) + add
}

// basisDown is basis for a column's item, in ch of height (< 0: auto):
// its content's height as wide as it'll be.
func (l *Layout) basisDown(c *Box, b style.Length, cw, ch, room, add float32) float32 {
	return l.heightsDown(c, cw, ch, room)(b) + add
}

// keywordHeights gives st, a column's item c's style, the minimum and
// maximum heights it says by keyword (min-content…): its content's.
func (l *Layout) keywordHeights(c *Box, st *zl.Style, cw, ch, room, add float32) {
	var of func(style.Length) float32
	for i, v := range []style.Length{c.Style.MinHeight, c.Style.MaxHeight} {
		if v.Kind == style.MinContent || v.Kind == style.MaxContent || v.Kind == style.FitContent {
			if of == nil && c.Replaced != nil {
				h := l.ownHeight(c, cw, ch, room)
				of, add = func(style.Length) float32 { return h }, c.B[0]+c.B[2]+c.P[0]+c.P[2]
			} else if of == nil {
				s := c.Style // (without the limits themselves)
				st := *s
				st.MinHeight, st.MaxHeight = style.Length{Kind: style.Auto}, style.Length{Kind: style.None}
				c.Style = &st
				of = l.heightsDown(c, cw, ch, room)
				c.Style = s
			}
			d := zl.Length(of(v) + add)
			if i == 0 {
				st.MinSize[1] = d
			} else {
				st.MaxSize[1] = d
			}
		}
	}
}

// ownHeight is replaced item c's height by its width alone, stretched to
// room across a column.
func (l *Layout) ownHeight(c *Box, cw, ch, room float32) float32 {
	s := c.Style
	st := *s
	st.Height, st.MinHeight, st.MaxHeight = style.Length{Kind: style.Auto}, style.Length{Kind: style.Auto}, style.Length{Kind: style.None}
	c.Style = &st
	w, h := l.replacedSize(c, cw, ch)
	if flexColumn(c.Parent) && s.Width.IsAuto() && cw >= 0 && stretchedIn(c.Parent, c, 1, 3) && w > 0 {
		h *= max(0, room) / w
	}
	c.Style = s
	return h
}

// keepsBasis says whether a row's item is as wide as what's in it, neither
// shrunk nor grown.
func keepsBasis(c *Box) bool {
	grow, shrink := c.Style.FlexIn(c.Parent.Style)
	return grow == 0 && shrink == 0 && c.Style.Width.IsAuto() && (c.Style.FlexBasis.IsAuto() || keyword(c.Style.FlexBasis))
}

// heightsDown says what lengths and keywords come to, of the height of
// a column's item c.
func (l *Layout) heightsDown(c *Box, cw, ch, room float32) func(style.Length) float32 {
	s := c.Style
	w := room
	switch v := l.usedWidth(c, s.Width, cw, room, true); {
	case !v.IsAuto() && definite(v, cw):
		w = v.Resolve(cw) - boxAdd(c, true)
	case isFlex(c.Parent) && !flexColumn(c.Parent) && keepsBasis(c):
		_, w = l.preferred(c) // (as wide as it is, whatever room there is)
	case cw < 0 || !stretchedIn(c.Parent, c, 1, 3):
		w = l.fitWidth(c, cw, room)
	}
	own := boxAdd(c, false)
	nat := l.contentHeight(c, max(0, w), cw, ch) + own
	// of is what v makes of size, what auto comes to for it.
	of := func(v style.Length, size float32) float32 {
		switch {
		case v.Kind == style.Stretch:
			u := usedHeight(c, style.Length{Kind: style.Stretch}, ch)
			if u.IsAuto() {
				return nat
			}
			size = u.Px
		case v.Kind != style.Auto && keyword(v):
			size = nat
		case !keyword(v) && definite(v, ch):
			return v.Resolve(ch)
		}
		if x, ok := v.CalcSize(size, ch); ok {
			return x
		}
		return size
	}
	return func(b style.Length) float32 {
		h := nat
		if b.Kind == style.Auto {
			h = of(s.Height, nat)
		}
		return max(0, of(b, h))
	}
}
