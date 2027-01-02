package layout

import (
	"golang.org/x/net/html/atom"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll markers and scroll buttons (CSS Overflow 5). A scroll container's
// ::scroll-marker-group is a box beside it, holding the ::scroll-markers of
// the elements in it; its ::scroll-button()s come right after it (as Chrome
// has them: the specification says before).

// markers are the ::scroll-marker boxes made for a group.
type markers struct {
	boxes []*Box
	cols  []*Box // the container's columns', which go after the others
}

// carousel is make for an element with scroll markers or buttons.
func (b *builder) carousel(n *dom.Node, c *style.Computed, deco []Deco) []*Box {
	x, was, marks := c.Extras, b.group, b.marks
	out := b.makes(n, c, deco)
	own := b.group
	b.group = was
	if len(out) == 0 {
		return nil
	}
	letter, line := b.letter, b.line
	b.letter, b.line = nil, nil
	defer func() { b.letter, b.line = letter, line }()
	var in *style.Style
	root := n.Parent != nil && n.Parent.Type == dom.DocumentNode
	if root {
		in = c.Style
	} else {
		for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
			if pc := style.Of(p); pc != nil && pc.Display.Kind != style.DisplayContents {
				in = pc.Style
				break
			}
		}
	}
	var before, after []*Box
	for i, s := range x.Buttons {
		if s != nil {
			after = append(after, b.generated(n, style.Blockified(s, in), "scroll-button("+dom.ButtonSides[i]+")", nil)...)
		}
	}
	if own != was {
		g := &Box{Node: n, Style: style.Blockified(x.Group, in), Pseudo: "scroll-marker-group", Anonymous: true, Kind: Block}
		if g.Style.Display.InlineLevel() {
			g.Kind = Atomic
		}
		for _, k := range append(own.boxes, own.cols...) {
			if k.Style = style.Blockified(k.Style, g.Style); !k.Style.Display.InlineLevel() {
				k.Kind = Block
			}
			k.Parent = g
			g.Children = append(g.Children, k)
		}
		if b.wants(g.Style); groupBefore(c.Style) {
			before = append(before, g)
		} else {
			after = append(after, g)
		}
		b.marks = marks
		if x.Mark != nil {
			b.marks++
		}
	}
	if root { // (there's nothing beside it)
		r := out[0]
		r.Children = append(append(before, r.Children...), after...)
		for _, k := range r.Children {
			k.Parent = r
		}
		return out
	}
	return append(append(before, out...), after...)
}

// toViewport says whether n is the body and its overflow (it's styled s) is
// the viewport's, so that it's no scroll container.
func toViewport(n *dom.Node, s *style.Style) bool {
	if !n.Is(atom.Body) || n.Parent == nil || !n.Parent.Is(atom.Html) {
		return false
	}
	for p := n.Prev; p != nil; p = p.Prev {
		if p.Is(atom.Body) {
			return false
		}
	}
	c := style.Of(n.Parent)
	return c != nil && c.OverflowX == "visible" && c.OverflowY == "visible" && !hasContain(&Box{Node: n, Style: s}) && !hasContain(&Box{Node: n.Parent, Style: c.Style})
}

// scrollNode is what how far b is scrolled goes by: its element, or a
// ::scroll-marker-group's own node.
func (b *Box) scrollNode() *dom.Node {
	if b.Pseudo == "scroll-marker-group" && b.Node != nil {
		return b.Node.PartNamed(b.Pseudo)
	}
	return b.Node
}

// noScroller says whether b, that's Anonymous or not, can't be a scroll
// container by its style.
func noScroller(b *Box) bool {
	return b.Node == nil || b.Anonymous && b.Pseudo != "scroll-marker-group" || b.Replaced != nil
}

// columnMarks makes the ::scroll-markers of n's columns. (They count, for
// counters, before what's in it, but show after that's.)
func (b *builder) columnMarks(n *dom.Node, x *style.Extras) {
	letter, line := b.letter, b.line
	b.letter, b.line = nil, nil
	for i, s := range x.Cols {
		if b.marks++; b.group != nil {
			b.group.cols = append(b.group.cols, b.generated(n, s, "scroll-marker("+strconv.Itoa(i+1)+")", nil)...)
		}
	}
	b.letter, b.line = letter, line
}

// ColumnCounts are the elements whose columns are wanted, for their
// markers, with how many there are.
func (pg *Page) ColumnCounts() map[*dom.Node]int {
	out := map[*dom.Node]int{}
	pg.eachBox(func(b *Box) bool {
		if b.Node == nil || b.Anonymous || b.Pseudo != "" || b.Kind == Text {
			return true
		}
		if c := style.Of(b.Node); c != nil && c.Extras != nil && c.Extras.Counted && out[b.Node] == 0 {
			out[b.Node] = max(1, len(columnsOf(b)))
		}
		return true
	})
	return out
}

// colsBox is the box whose columns multicol box b's are: b, or what turns
// its text.
func colsBox(b *Box) *Box {
	if b.cols == nil && len(b.Children) == 1 && b.Children[0].vwrap {
		return b.Children[0]
	}
	return b
}

// columnsOf are b's columns, as it lays them out: from its corner.
func columnsOf(b *Box) (out [][4]float32) {
	if b = colsBox(b); b.cols == nil {
		return nil
	}
	cs := b.cols
	for i, p := range cs.pieces {
		if p.span != nil {
			continue
		}
		top, h := p.out, cs.h
		for _, s := range cs.sets {
			if i >= s.first && i < s.first+s.n {
				top, h = s.top, s.h // (a piece turned over isn't put by its own top)
			}
		}
		out = append(out, [4]float32{b.B[3] + b.P[3] + p.x, top, cs.w, h})
	}
	_, over := turnedIn(b)
	if b.vwrap {
		over = b.Parent != nil && b.Parent.Style != nil && flowOf(b.Parent) == "vertical-lr"
	}
	if over { // (the last's the first: flip)
		slices.Reverse(out)
	}
	return out
}

// column is where column k (from 1) of element n shows.
func (v *View) column(n *dom.Node, k int) (r [4]float32, ok bool) {
	b := v.on.BoxOf(n)
	if b == nil {
		return r, false
	}
	cols := columnsOf(b)
	if len(cols) == 0 && k == 1 { // (it's all one)
		x, y, w, h := b.ContentBox()
		cols = [][4]float32{{x - b.X, y - b.Y, w, h}}
	}
	if k > len(cols) {
		return r, false
	}
	c, in := cols[k-1], colsBox(b)
	var ox, oy float32
	if !v.pt.unscrolled {
		ox, oy = v.pt.pg.movedBy(b)
	}
	if in != b { // (turned)
		at := v.pt.where(in, false, in.Y).rect(in.X+c[0], in.Y+c[1], c[2], c[3])
		return at, true
	}
	return v.pt.where(b, false, b.Y).rect(b.X+c[0]-ox, b.Y+c[1]-oy, c[2], c[3]), true
}

// ColumnOf is which of element n's columns, from 1, what's in it, x,
// begins in (0: none).
func (pg *Page) ColumnOf(n, x *dom.Node) int {
	pg.settled()
	v := pg.document()
	r, ok := v.Rect(x)
	b := pg.BoxOf(n)
	if !ok || b == nil {
		return 0
	}
	rs := v.Boxes(x)
	if len(rs) > 0 {
		r = rs[0]
	}
	is, near := 0, float32(math.Inf(1))
	for k := range columnsOf(b) {
		c, _ := v.column(n, k+1)
		dx := max(0, c[0]-r[0]-0.5, r[0]-(c[0]+c[2])+0.5)
		dy := max(0, c[1]-r[1]-0.5, r[1]-(c[1]+c[3])+0.5)
		if d := dx + dy; d < near {
			is, near = k+1, d
		}
	}
	return is
}

// ColumnIntoView is IntoView for column k of element n.
func (pg *Page) ColumnIntoView(n *dom.Node, k int, aim Aim, at [2]float32) (to [2]float32, shown [4]float32, ok bool) {
	pg.settled()
	b := pg.BoxOf(n)
	if b == nil {
		return at, shown, false
	}
	return pg.areaIntoView(b, b, n, aim, at, func(v *View) ([4]float32, bool) { return v.column(n, k) })
}

func groupBefore(s *style.Style) bool {
	v := s.SaidValue("scroll-marker-group")
	return len(v) >= 6 && v[:6] == "before"
}

// mark makes element n's ::scroll-marker, styled s, for the group it's in.
func (b *builder) mark(n *dom.Node, s *style.Style) {
	b.marks++
	if b.group == nil {
		return
	}
	letter, line := b.letter, b.line
	b.letter, b.line = nil, nil
	if s.Display.Kind == style.DisplayContents { // (its box is what's pressed)
		in := *style.Anonymous(s, style.DisplayInline)
		in.Content, in.AltItems = s.Content, s.AltItems
		s = &in
	}
	b.group.boxes = append(b.group.boxes, b.generated(n, s, "scroll-marker", nil)...)
	b.letter, b.line = letter, line
}

// partsOf are the page's boxes of scroll markers, their groups and buttons,
// by their nodes, and the containers with groups in order.
func (pg *Page) partsOf() *parts {
	if pg.parts != nil {
		return pg.parts
	}
	p := &parts{at: map[*dom.Node]*Box{}, in: map[*dom.Node]*dom.Node{}}
	pg.parts = p
	if !style.CarouselSaid.Load() || pg.Root == nil {
		return p
	}
	var walk func(b *Box)
	var group *dom.Node
	walk = func(b *Box) {
		if b.Pseudo != "" && b.Node != nil {
			if n := b.Node.PartNamed(b.Pseudo); n != nil {
				if p.at[n] == nil {
					p.at[n] = b
				}
				switch n.Pseudo.Name {
				case "scroll-marker-group":
					p.groups, group = append(p.groups, b), b.Node
					defer func() { group = nil }()
				case "scroll-marker":
					p.in[n] = group
				case "scroll-button":
					p.buttons = append(p.buttons, n)
				}
			}
		}
		for _, k := range b.Children {
			walk(k)
		}
	}
	walk(pg.Root)
	return p
}

type parts struct {
	at      map[*dom.Node]*Box
	in      map[*dom.Node]*dom.Node // the containers of markers' groups
	groups  []*Box
	buttons []*dom.Node
}

// PartBox is the box of a scroll marker, group or button's node.
func (pg *Page) PartBox(n *dom.Node) *Box { return pg.partsOf().at[n] }

// MarkGroups are the scroll markers in each ::scroll-marker-group, in order.
func (pg *Page) MarkGroups() (out [][]*dom.Node) {
	for _, g := range pg.partsOf().groups {
		var in []*dom.Node
		var walk func(b *Box)
		walk = func(b *Box) {
			if strings.HasPrefix(b.Pseudo, "scroll-marker") {
				in = append(in, b.Node.PartNamed(b.Pseudo))
				return
			}
			for _, k := range b.Children {
				walk(k)
			}
		}
		for _, k := range g.Children {
			walk(k)
		}
		out = append(out, in)
	}
	return out
}

// GroupOf is the container whose group marker m is in (nil: none).
func (pg *Page) GroupOf(m *dom.Node) *dom.Node {
	return pg.partsOf().in[m]
}

// ScrollButtons are the ::scroll-button()s' nodes.
func (pg *Page) ScrollButtons() []*dom.Node { return pg.partsOf().buttons }

// PartAt is the scroll marker or button box b, which was hit, is or is in.
func PartAt(b *Box) *dom.Node {
	for ; b != nil && (b.Anonymous || b.Node == nil || b.Kind == Text); b = b.Parent {
		if b.Pseudo != "" && b.Node != nil {
			if n := b.Node.PartNamed(b.Pseudo); n != nil {
				return n
			}
		}
	}
	return nil
}

// inertAt says whether n, hit at box b, is inert there. A scroll marker,
// group or button goes by what it's in on the page: a marker by its group
// and the container, not the element it's for.
func inertAt(b *Box, n *dom.Node) bool {
	p := PartAt(b)
	if p == nil {
		return dom.Inert(n)
	}
	for b.Pseudo == "" || b.Node == nil || b.Node.PartNamed(b.Pseudo) != p {
		b = b.Parent
	}
	return inertPart(b)
}

func inertPart(b *Box) bool {
	said := func(s *style.Style) bool { return s != nil && s.SaidValue("interactivity") == "inert" }
	if !strings.HasPrefix(b.Pseudo, "scroll-marker") || b.Pseudo == "scroll-marker-group" {
		return said(b.Style) || dom.Inert(b.Node)
	}
	// (What it inherits from its element doesn't count.)
	if said(b.Style) && !dom.StyledInert(b.Node) {
		return true
	}
	for g := b.Parent; g != nil; g = g.Parent {
		if g.Pseudo == "scroll-marker-group" {
			return inertPart(g)
		}
	}
	return false
}

// PartInert says whether scroll marker or button n is inert.
func (pg *Page) PartInert(n *dom.Node) bool {
	b := pg.PartBox(n)
	return b != nil && inertPart(b)
}

// MarksOf are the scroll markers in container n's group, in order.
func (pg *Page) MarksOf(n *dom.Node) []*dom.Node {
	for i, g := range pg.partsOf().groups {
		if g.Node == n {
			return pg.MarkGroups()[i]
		}
	}
	return nil
}

// PortSize is how big what scroll container b shows is.
func PortSize(pg *Page, b *Box) [2]float32 {
	p := pg.portOf(b)
	return [2]float32{p.w, p.h}
}
