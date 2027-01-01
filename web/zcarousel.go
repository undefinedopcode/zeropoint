package web

import (
	"math"
	"slices"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// What pressing scroll markers and scroll buttons does (CSS Overflow 5), and
// their having the focus: as Chrome has it. Pages see a marker's events as
// its element's, and a button's as its scroll container's.

// focusHolder is what's :focus: a scroll marker or button, or the focused
// element.
func (z *Zero) focusHolder() *dom.Node {
	if z.focusPart != nil {
		return z.focusPart
	}
	return z.focusEl
}

// setPartFocus gives the focus to scroll marker or button p.
func (z *Zero) setPartFocus(p *dom.Node, visible bool) {
	z.focusGive = p
	z.setFocus(p.Pseudo.Of, visible)
	if visible && z.focusPart == p {
		z.revealPart(p)
	}
}

// revealPart scrolls what p's container is in to show p.
func (z *Zero) revealPart(p *dom.Node) {
	z.scriptStyled()
	if z.page == nil {
		return
	}
	b := z.page.PartBox(p)
	in := p.Pseudo.Of
	if g := z.page.GroupOf(p); g != nil {
		in = g
	}
	in = dom.FlatParentElement(in)
	o := z.page.BoxOf(in)
	if b == nil || o == nil {
		return
	}
	x, y, _, _ := o.ContentBox()
	aim := layout.Aim{Block: "nearest", Inline: "nearest"}
	z.scrolling(nil, "", func() {
		z.toShow(aim, func(at [2]float32) ([2]float32, [4]float32, bool) {
			return z.page.InnerIntoView(in, [4]float32{b.X - x, b.Y - y, b.W, b.H}, aim, at)
		})
	})
}

// partStops are the scroll markers and buttons Tab stops at before what's in
// x: all the markers in its group, or as tabs, the current one.
func (z *Zero) partStops(x *dom.Node) (out []*dom.Node) {
	c := x.Carousel(false)
	if c == nil {
		return nil
	}
	shown := func(p *dom.Node) bool {
		b := z.page.PartBox(p)
		return b != nil && !b.Style.Hidden() && !z.page.PartInert(p)
	}
	if c.Group != nil && z.page.PartBox(c.Group) != nil {
		ms := slices.DeleteFunc(z.page.MarksOf(x), func(p *dom.Node) bool { return !shown(p) })
		if z.tabbed(x) && len(ms) > 0 {
			i := max(0, slices.IndexFunc(ms, func(p *dom.Node) bool { return p.State&dom.TargetCurrent != 0 }))
			if f := slices.Index(ms, z.focusPart); f >= 0 {
				i = f
			}
			ms = ms[i : i+1]
		}
		out = append(out, ms...)
	}
	for _, p := range c.Buttons {
		if p != nil && shown(p) && !p.Pseudo.Off {
			out = append(out, p)
		}
	}
	return out
}

// tabbed says whether container n's markers are tabs, not links.
func (z *Zero) tabbed(n *dom.Node) bool {
	c := style.Of(n)
	return c != nil && strings.HasSuffix(c.SaidValue("scroll-marker-group"), "tabs")
}

// partKey is a key for the scroll marker or button with the focus: it
// reports whether it did something.
func (z *Zero) partKey(k zp.WebKey) bool {
	p := z.focusPart
	if p == nil || z.page == nil {
		return false
	}
	switch k.Key {
	case zp.KeyEnter, zp.Key(' '):
		e, ok := z.scriptsOn(), true
		if n := p.Pseudo.Of; e != nil && !e.clicking[n] {
			e.clicking[n] = true
			ok = e.fire(n, &jsEvent{typ: "click", kind: "PointerEvent", bubbles: true, cancelable: true, composed: true, trusted: true,
				init: map[string]any{"button": 0, "detail": 0, "pointerId": -1, placelessKey: true, "pseudoTarget": e.partObj(p)}})
			delete(e.clicking, n)
		}
		if ok {
			z.partClicked(p)
		}
		return true
	case zp.KeyLeft, zp.KeyRight, zp.KeyUp, zp.KeyDown:
		g := z.page.GroupOf(p)
		if g == nil || !z.tabbed(g) {
			return false
		}
		ms := z.page.MarksOf(g)
		i := slices.Index(ms, p)
		if i < 0 {
			return false
		}
		if keyGoesOn(k.Key, style.Of(g).Style) {
			i++
		} else {
			i += len(ms) - 1
		}
		to := ms[i%len(ms)]
		z.setPartFocus(to, true)
		if z.focusPart == to {
			z.partClicked(to)
		}
		return true
	}
	return false
}

// keyGoesOn says whether an arrow key goes to the next scroll marker, not
// the one before, in a container styled s.
func keyGoesOn(k zp.Key, s *style.Style) bool {
	on := k == zp.KeyRight || k == zp.KeyDown
	across := k == zp.KeyRight || k == zp.KeyLeft
	rtl := s.Direction == "rtl"
	switch wm := s.WritingMode; {
	case !strings.HasPrefix(wm, "vertical") && !strings.HasPrefix(wm, "sideways"):
		return on != (across && rtl)
	case across:
		return on != strings.HasSuffix(wm, "-rl")
	default:
		return on != (rtl != (wm == "sideways-lr"))
	}
}

// pressable is p (a part hit, or nil) if pressing it does something of its
// own: a scroll marker, or the button of something that scrolls. (Another's
// is a press on its element.)
func (z *Zero) pressable(p *dom.Node) *dom.Node {
	if p == nil || z.page == nil {
		return nil
	}
	n := p.Pseudo.Of
	switch p.Pseudo.Name {
	case "scroll-marker":
		if g := z.page.GroupOf(p); g != nil {
			if c := g.Carousel(false); c.Group != nil {
				if b := z.page.PartBox(c.Group); b != nil && b.Style.SaidValue("interactivity") == "inert" {
					return nil
				}
			}
			return p
		}
	case "scroll-button":
		if n == z.cur.dom.DocumentElement() {
			return p
		}
		if b := z.page.BoxOf(n); b != nil {
			if _, _, scrolls := layout.Clips(b); scrolls {
				return p
			}
		}
	}
	return nil
}

// setPartHover sets whether part p (nil: none) is hovered, with the group
// it's in.
func (z *Zero) setPartHover(p *dom.Node, on bool) {
	z.setState(p, dom.Hover, on)
	if p == nil || p.Pseudo.Name != "scroll-marker" || z.page == nil {
		return
	}
	if g := z.page.GroupOf(p); g != nil {
		if c := g.Carousel(false); c.Group != nil {
			z.setState(c.Group, dom.Hover, on)
		}
	}
}

// holdFocus notes which scroll marker or button (nil: none) has the focus,
// and in what, for :focus-within.
func (z *Zero) holdFocus(p *dom.Node) {
	if z.cur == nil {
		return
	}
	d := z.cur.dom
	if p == nil && d.FocusPart == nil {
		return
	}
	was := d.FocusPartIn
	d.FocusPart, d.FocusPartIn = p, nil
	if p != nil {
		if d.FocusPartIn = p.Pseudo.Of; p.Pseudo.Name == "scroll-marker" && z.page != nil {
			d.FocusPartIn = z.page.GroupOf(p)
		}
	}
	up, all := z.cur.styler.FocusWithin()
	if all && d.Root != nil {
		d.Root.MarkStyle(true)
	}
	for _, x := range []*dom.Node{was, d.FocusPartIn} {
		for ; up && x != nil; x = x.HostParent() {
			if x.Type == dom.ElementNode {
				x.MarkStyle(false)
			}
		}
	}
	d.Version++
}

// focusFollows gives the focus to the marker that's current now, if one that
// was has it as a tab.
func (z *Zero) focusFollows(was, now map[*dom.Node]dom.State) {
	p := z.focusPart
	if p == nil || was[p] != dom.TargetCurrent || now[p] == dom.TargetCurrent {
		return
	}
	g := z.page.GroupOf(p)
	if g == nil || !z.tabbed(g) {
		return
	}
	for _, m := range z.page.MarksOf(g) {
		if now[m] == dom.TargetCurrent {
			z.focusGive = m
			z.setFocus(m.Pseudo.Of, p.State&dom.FocusVisible != 0)
			return
		}
	}
}

// columnsCount notes how many columns those with scroll markers for them
// have, as page has them: true if any has others than it was styled with.
func (z *Zero) columnsCount(page *layout.Page) (changed bool) {
	for n, k := range page.ColumnCounts() {
		if c := n.Carousel(true); c != nil && c.Columns != k {
			c.Columns, changed = k, true
			n.MarkStyle(false)
		}
	}
	return changed
}

// markPin is a scroll marker that's current for what it's of (or what's in
// that, or after it) having been scrolled into view, till its container is
// scrolled elsewhere.
type markPin struct {
	mark *dom.Node
	at   [2]float32
}

// pinMarks has the scroll markers for n, just scrolled into view, current.
func (z *Zero) pinMarks(n *dom.Node) {
	if !style.CarouselSaid.Load() || z.page == nil || dom.IsCarousel(n) {
		return
	}
	cs, ok := z.page.ScrollersOf(layout.Mark{El: n})
	if !ok {
		return
	}
	for _, ms := range z.page.MarkGroups() {
		if len(ms) == 0 {
			continue
		}
		g := z.page.GroupOf(ms[0])
		c := z.scrollerOf(g)
		if !slices.Contains(cs, c) {
			continue
		}
		delete(z.pins, g)
		z.marks.laid = nil // (even if nothing moved)
		var last *dom.Node // (of what's come to, the last to begin: a column does before what's in it)
		for _, m := range ms {
			of := m.Pseudo.Of
			is := of == n || of.Precedes(n)
			if k := m.Pseudo.Col; k > 0 {
				is = of != n && k == z.page.ColumnOf(of, n) && (last == nil || z.page.ColumnOf(of, last) < k)
			} else if is {
				last = of
			}
			if is {
				if z.pins == nil {
					z.pins = map[*dom.Node]markPin{}
				}
				z.pins[g] = markPin{m, z.bound(c)}
			}
		}
	}
}

// heldMark is which of ms, in container g's group, is so (-1: none).
func (z *Zero) heldMark(g *dom.Node, ms []*dom.Node) int {
	p, ok := z.pins[g]
	if !ok {
		return -1
	}
	i := slices.Index(ms, p.mark)
	if at := z.bound(z.scrollerOf(g)); i < 0 || p.at != at {
		delete(z.pins, g)
		return -1
	}
	return i
}

// scrollerOf is container g as scrolling has it: nil for the root.
func (z *Zero) scrollerOf(g *dom.Node) *dom.Node {
	if g == z.cur.dom.DocumentElement() {
		return nil
	}
	return g
}

// showCurrent scrolls the group that marker m, now current, is in to show
// it.
func (z *Zero) showCurrent(m *dom.Node) {
	b := z.page.PartBox(m)
	if b == nil || z.scrolls == nil {
		return
	}
	g := z.page.GroupOf(m).Carousel(false).Group
	gb := z.page.PartBox(g)
	if gb == nil {
		return
	}
	if x, y := z.page.ScrollRange(gb); x == 0 && y == 0 {
		return
	}
	behave := gb.Style.ScrollBehavior
	if behave == "" || behave == "auto" {
		behave = "instant"
	}
	aim := layout.Aim{Block: "nearest", Inline: "nearest", Here: true, Upto: g}
	snapAim(&aim, b.Style)
	z.scrolling(nil, behave, func() {
		z.toShow(aim, func(at [2]float32) ([2]float32, [4]float32, bool) { return z.page.IntoView(m, aim, at) })
	})
}

// snapAim aims for where what's styled s says it's to be snapped to, if it
// does.
func snapAim(aim *layout.Aim, s *style.Style) {
	if a := s.SnapAlign[0]; a != "" && a != "none" {
		aim.Block = a
	}
	if a := s.SnapAlign[1]; a != "" && a != "none" {
		aim.Inline = a
	}
}

// partClicked does what pressing scroll marker or button p does.
func (z *Zero) partClicked(p *dom.Node) {
	z.scriptLayout()
	n := p.Pseudo.Of
	if z.page == nil || !n.Connected() {
		return
	}
	if p.Pseudo.Name == "scroll-button" {
		z.pageBy(p)
		return
	}
	in := z.page.GroupOf(p)
	if in == nil {
		return
	}
	behave := in
	if in == z.cur.dom.DocumentElement() {
		in = nil
	}
	aim := layout.Aim{Block: "start", Inline: "start", Here: true, Upto: in}
	if k := p.Pseudo.Col; k > 0 {
		if c := style.Of(n); c != nil && c.Extras != nil && c.Extras.Column != nil {
			snapAim(&aim, c.Extras.Column)
		}
		z.scrolling(behave, "", func() {
			z.toShow(aim, func(at [2]float32) ([2]float32, [4]float32, bool) { return z.page.ColumnIntoView(n, k, aim, at) })
		})
		if z.pins == nil {
			z.pins = map[*dom.Node]markPin{}
		}
		z.pins[behave] = markPin{p, z.bound(in)}
		z.marks.laid = nil
		z.nearTargets()
		if !z.tabbed(behave) {
			if z.focusPart == p {
				z.setFocus(nil, false)
			}
			z.target.from = z.beforeColumn(n, k)
		}
		return
	}
	if c := style.Of(n); c != nil {
		snapAim(&aim, c.Style)
	}
	z.scrolling(behave, "", func() { z.intoView(n, aim) })
	z.nearTargets()
	if !z.tabbed(behave) { // (as a link to it does)
		if z.focusPart == p {
			z.setFocus(nil, false)
		}
		z.target.from = n
	}
}

// beforeColumn is the last of what's in n that begins before its column k:
// Tab goes on from there.
func (z *Zero) beforeColumn(n *dom.Node, k int) *dom.Node {
	last := n
	if k > 1 && z.page != nil {
		n.Walk(func(x *dom.Node) bool {
			if x != n && x.Type == dom.ElementNode && z.page.BoxOf(x) != nil {
				if c := z.page.ColumnOf(n, x); c > 0 && c < k {
					last = x
				}
			}
			return true
		})
	}
	return last
}

// pageBy scrolls ::scroll-button() p's container its way, by most of what
// it shows.
func (z *Zero) pageBy(p *dom.Node) {
	n := p.Pseudo.Of
	c, size := n, [2]float32{z.laid.w, z.laid.h}
	if n == z.cur.dom.DocumentElement() {
		c = nil
	} else if b := z.page.BoxOf(n); b == nil {
		return
	} else {
		size = layout.PortSize(z.page, b)
	}
	a, way := buttonAxis(p)
	from := z.bound(c)
	to, on := from, [2]bool{}
	to[a] += way * float32(math.Floor(float64(size[a]*barPage)))
	on[a] = true
	z.scrolling(n, "", func() {
		if c == nil {
			z.scrollPageTo(to, on, true)
		} else {
			z.scrollElTo(c, to[0], to[1], on, true)
		}
	})
}

// buttonAxis is which way ::scroll-button() p goes: across (0) or down (1),
// back (-1) or on.
func buttonAxis(p *dom.Node) (axis int, way float32) {
	switch p.Pseudo.Arg {
	case "up":
		return 1, -1
	case "down":
		return 1, 1
	case "left":
		return 0, -1
	}
	return 0, 1
}

// buttonsOff disables the scroll buttons that can go no further, and
// enables those that can; it reports whether any changed.
func (z *Zero) buttonsOff() (changed bool) {
	inf := float32(math.Inf(1))
	for _, p := range z.page.ScrollButtons() {
		n := p.Pseudo.Of
		root := n == z.cur.dom.DocumentElement()
		off := true
		if b := z.page.BoxOf(n); root || b != nil {
			scrolls := root
			if root {
				n = nil
			} else {
				_, _, scrolls = layout.Clips(b)
			}
			if a, way := buttonAxis(p); scrolls {
				at := z.bound(n)
				end := z.inReach(n, [2]float32{way * inf, way * inf}, true)[a]
				if off = (end-at[a])*way < 1; !off {
					if s := z.page.SnapOf(n); s != nil { // (it'd come back)
						to, on := at, [2]bool{}
						to[a], on[a] = end, true
						to, _ = s.To(at, to, false, on)
						off = (to[a]-at[a])*way < 1
					}
				}
			}
		}
		if off != p.Pseudo.Off {
			p.Pseudo.Off, changed = off, true
			p.Pseudo.Of.MarkStyle(false)
		}
	}
	return changed
}

// partObj is the CSSPseudoElement events on scroll marker p tell of (null
// for a button).
func (e *scriptEnv) partObj(p *dom.Node) any {
	if p == nil || p.Pseudo.Name != "scroll-marker" || p.Pseudo.Col > 0 || e.partHook == nil {
		return nil
	}
	v := js.Null
	e.guard("pseudoTarget", func() (err error) {
		v, err = e.partHook(js.Undefined, e.wrap(p.Pseudo.Of), e.vm.ToValue("::scroll-marker"))
		return err
	})
	return v
}

// grouped says whether n's ::scroll-marker has a group to be in.
func (z *Zero) grouped(n *dom.Node) bool {
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		if c := style.Of(p); c != nil && c.Extras != nil && c.Extras.Group != nil {
			return true
		}
	}
	return false
}

// partNode is the node of n's scroll marker, group or button name; a
// button's by its lines (inline-end…) too.
func partNode(n *dom.Node, name string) *dom.Node {
	if p := n.PartNamed(name); p != nil {
		return p
	}
	if c := n.Carousel(false); c != nil && strings.HasPrefix(name, "scroll-button(") {
		for _, p := range c.Buttons {
			if p != nil && name == "scroll-button("+p.Pseudo.Also+")" {
				return p
			}
		}
	}
	return nil
}
