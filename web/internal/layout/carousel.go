package layout

import (
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll markers and scroll buttons (CSS Overflow 5). A scroll container's
// ::scroll-marker-group is a box beside it, holding the ::scroll-markers of
// the elements in it; its ::scroll-button()s come right after it (as Chrome
// has them: the specification says before).

// markers are the ::scroll-marker boxes made for a group.
type markers struct{ boxes []*Box }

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
		for _, k := range own.boxes {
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
			if b.Pseudo == "scroll-marker" {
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
