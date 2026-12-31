package style

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Scroll markers and scroll buttons (CSS Overflow 5): pseudo-elements with
// nodes of their own (dom.Carousel). The boxes are layout's (carousel.go);
// what's current and what's disabled is the web package's.

// Extras are the styles of an element's scroll markers and buttons: nil for
// those that make no box.
type Extras struct {
	// Group is a scroll container's ::scroll-marker-group's.
	Group *Style
	// Mark is that of the element's own ::scroll-marker, in the group of the
	// nearest container with one.
	Mark *Style
	// Buttons are the ::scroll-button()s', as dom.ButtonSides.
	Buttons [4]*Style
	// Cols are those of its columns' ::scroll-markers, as many as it had
	// when last laid out; Counted says whether they're wanted. Column is
	// its columns' own, if it says anything.
	Cols    []*Style
	Counted bool
	Column  *Style
}

func (x *Extras) all() []*Style {
	if x == nil {
		return make([]*Style, 7)
	}
	return append([]*Style{x.Group, x.Mark, x.Buttons[0], x.Buttons[1], x.Buttons[2], x.Buttons[3], x.Column}, x.Cols...)
}

// Made are those that make boxes.
func (x *Extras) Made() (out []*Style) {
	if x == nil {
		return nil
	}
	for _, s := range x.all() {
		if s != nil {
			out = append(out, s)
		}
	}
	return out
}

// Same says whether x's boxes are as o's.
func (x *Extras) Same(o *Extras) bool {
	was, is := o.all(), x.all()
	if len(was) != len(is) || (x != nil && x.Counted) != (o != nil && o.Counted) {
		return false
	}
	for i, s := range is {
		if (s == nil) != (was[i] == nil) || s != nil && s != was[i] && !reflect.DeepEqual(s, was[i]) {
			return false
		}
	}
	return true
}

// extras are those of element n, styled s.
func (st *Styler) extras(n *dom.Node, s *Style, root bool) *Extras {
	var x Extras
	any := false
	made := func(p *Style) *Style {
		any = any || p != nil
		return p
	}
	if v := s.SaidValue("scroll-marker-group"); v != "" && v != "none" && s.Display.Kind != DisplayContents && (root || scrollable(s)) {
		x.Group = made(st.carouselStyle(n, "scroll-marker-group", s))
	}
	box := func(name string) *Style {
		if !st.rulesFor(name) || s.Display.Kind == DisplayContents && name == "scroll-marker" {
			return nil
		}
		return made(st.carouselBox(n, name, s))
	}
	x.Mark = box("scroll-marker")
	for i, side := range dom.ButtonSides {
		x.Buttons[i] = box("scroll-button(" + side + ")")
	}
	if s.ColumnCount > 0 || s.ColumnWidth.Kind == Fixed || s.ColumnHeight.Kind == Fixed {
		if st.rulesFor("column") {
			x.Column = made(st.columnStyle(n, s))
		}
		if c := n.Carousel(false); st.rulesFor("column::scroll-marker") && s.Display.Kind != DisplayContents {
			count := 1
			if c != nil {
				count = max(1, c.Columns)
			}
			for k := range count {
				p := st.carouselBox(n, "scroll-marker("+strconv.Itoa(k+1)+")", s)
				if p == nil {
					break
				}
				x.Cols, x.Counted = append(x.Cols, made(p)), true
				ColumnsSaid.Store(true)
			}
		}
	}
	if !any {
		return nil
	}
	return &x
}

// scrollable says whether what's styled s is a scroll container.
func scrollable(s *Style) bool {
	on := func(v string) bool { return v != "" && v != "visible" && v != "clip" }
	return on(s.OverflowX) || on(s.OverflowY)
}

// rulesFor says whether the page has rules for pseudo-element name.
func (st *Styler) rulesFor(name string) bool {
	name, _, _ = strings.Cut(name, "(")
	if st.saysPseudo(st.pseudo[name]) {
		return true
	}
	for _, sc := range st.scopes {
		found := false
		sc.each(func(set *ruleSet, _ int) { found = found || st.saysPseudo(set.pseudo[name]) })
		if found {
			return true
		}
	}
	return false
}

func (st *Styler) saysPseudo(m map[string][]*rule) bool {
	for _, rs := range m {
		for _, r := range rs {
			if r.origin != UA {
				return true
			}
		}
	}
	return false
}

// carouselBox is the style of n's pseudo-element name if it makes a box.
func (st *Styler) carouselBox(n *dom.Node, name string, s *Style) *Style {
	p := st.carouselStyle(n, name, s)
	if p.Content == nil || p.Display.Kind == DisplayNone {
		s.refs = s.refs.with(p.refs)
		return nil
	}
	return p
}

// columnStyle is the style of n's ::columns.
func (st *Styler) columnStyle(n *dom.Node, s *Style) *Style {
	defer st.originIn(s)()
	return st.compute(n, st.matched(n, "column"), s, false)
}

// carouselStyle is the style of n's scroll marker, group or button name.
func (st *Styler) carouselStyle(n *dom.Node, name string, s *Style) *Style {
	c := n.Carousel(true)
	if c == nil {
		return st.compute(n, nil, s, false)
	}
	base, arg, _ := strings.Cut(strings.TrimSuffix(name, ")"), "(")
	at := &c.Mark
	col := 0
	switch base {
	case "scroll-marker":
		if arg != "" {
			col, _ = strconv.Atoi(arg)
			arg = ""
			for len(c.Cols) < col {
				c.Cols = append(c.Cols, nil)
			}
			at = &c.Cols[col-1]
		}
	case "scroll-marker-group":
		at = &c.Group
	case "scroll-button":
		at = &c.Buttons[0]
		for i, side := range dom.ButtonSides {
			if side == arg || s.sideNamed(side) == arg {
				at, arg = &c.Buttons[i], side
			}
		}
	}
	if *at == nil {
		*at = dom.NewPseudo(n, &dom.PseudoElement{Of: n, Name: base, Arg: arg, Col: col})
	}
	node := *at
	if arg != "" {
		node.Pseudo.Also = s.sideNamed(arg)
	}
	defer st.originIn(s)()
	st.cont.beside = base != "scroll-marker" && !(n.Parent != nil && n.Parent.Type == dom.DocumentNode)
	defer func() { st.cont.beside = false }()
	p := st.compute(node, st.matched(node, ""), s, false)
	switch {
	case base == "scroll-marker-group":
		p.Display = p.Display.blockify()
		// (Its markers count for nothing in how big it is, where it's among
		// others.)
		more := []string{"layout"}
		if p.Position != "absolute" && p.Position != "fixed" {
			more = []string{"size", "layout"}
		}
		if p.Contain == "strict" {
			more = nil
		} else if p.Contain == "content" || p.Contain == "none" || p.Contain == "" {
			if p.Contain == "content" {
				more = append(more, "paint", "style")
			}
			p.Contain = ""
		}
		for _, w := range more {
			if !slices.Contains(strings.Fields(p.Contain), w) {
				p.Contain = strings.TrimSpace(p.Contain + " " + w)
			}
		}
	case p.Content == nil:
		if base == "scroll-button" && p.ContentNone { // (Chrome has it as if nothing was said)
			return st.compute(node, nil, s, false)
		}
	default:
		attrContent(n, p)
		if base == "scroll-button" && p.Display.Kind == DisplayInline {
			p.Display.Kind = DisplayInlineBlock
		}
	}
	return p
}

// sideNamed is physical side (up, left…) as the lines of what's styled s
// have it: block-start…
func (s *Style) sideNamed(side string) string {
	i := map[string]int{"up": 0, "right": 1, "down": 2, "left": 3}[side]
	for _, name := range []string{"block-start", "block-end", "inline-start", "inline-end"} {
		if Physical("margin-"+name, s.LogicalDir()) == [...]string{"margin-top", "margin-right", "margin-bottom", "margin-left"}[i] {
			return name
		}
	}
	return ""
}

// Blockified is s as a child of what's styled in: a block, if that's a flex
// or grid container.
func Blockified(s, in *Style) *Style {
	if in == nil || !blockifies(in.Display) {
		return s
	}
	d := s.Display.blockify()
	if d == s.Display {
		return s
	}
	c := *s
	c.Display = d
	return &c
}
