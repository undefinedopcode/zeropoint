package dom

import (
	"strconv"
	"strings"
)

// Carousel is the nodes of an element's scroll markers and buttons (CSS
// Overflow 5), which have states of their own: hovered, focused, disabled…
// Each is made when it's first styled.
type Carousel struct {
	Group   *Node    // the ::scroll-marker-group of a scroll container
	Mark    *Node    // the element's ::scroll-marker
	Cols    []*Node  // the ::scroll-markers of its columns
	Columns int      // how many columns it had when last laid out
	Buttons [4]*Node // a scroll container's ::scroll-button()s, as ButtonSides
}

// ButtonSides are the ways ::scroll-button()s scroll, in their order.
var ButtonSides = [4]string{"up", "left", "right", "down"}

// IsCarousel says whether n is one of a Carousel's.
func IsCarousel(n *Node) bool { return n.Pseudo != nil && strings.HasPrefix(n.Pseudo.Name, "scroll-") }

// Carousel is n's, nil if it has none and make is false.
func (n *Node) Carousel(make bool) *Carousel {
	d := n.doc
	if d == nil {
		return nil
	}
	c := d.carousels[n]
	if c == nil && make {
		if d.carousels == nil {
			d.carousels = map[*Node]*Carousel{}
		}
		c = &Carousel{}
		d.carousels[n] = c
	}
	return c
}

// PartNamed is n's pseudo-element with a node of its own that a box of it
// is, as Box.Pseudo names it (nil: none).
func (n *Node) PartNamed(name string) *Node {
	if !strings.HasPrefix(name, "scroll-") {
		return nil
	}
	c := n.Carousel(false)
	if c == nil {
		return nil
	}
	switch name {
	case "scroll-marker":
		return c.Mark
	case "scroll-marker-group":
		return c.Group
	}
	if k, ok := strings.CutPrefix(name, "scroll-marker("); ok { // (a column's)
		i, _ := strconv.Atoi(strings.TrimSuffix(k, ")"))
		if i < 1 || i > len(c.Cols) {
			return nil
		}
		return c.Cols[i-1]
	}
	for i, s := range ButtonSides {
		if name == "scroll-button("+s+")" {
			return c.Buttons[i]
		}
	}
	return nil
}

// FreshCarousels forgets the markers and buttons of elements that have
// gone, and that markers which aren't shown (as shown has it) were current.
func (d *Document) FreshCarousels(shown func(mark *Node) bool) {
	for n, c := range d.carousels {
		if !n.Connected() {
			delete(d.carousels, n)
			continue
		}
		if m := c.Mark; m != nil && m.State != 0 && !shown(m) {
			m.State = 0
		}
		for _, m := range c.Cols {
			if m != nil && m.State != 0 && !shown(m) {
				m.State = 0
			}
		}
	}
}
