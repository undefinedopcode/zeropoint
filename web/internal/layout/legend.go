package layout

import (
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A fieldset's first legend, if it's in its flow, is rendered on its top
// border: the border's as if it were as tall as the legend, drawn through
// the legend's middle, and not behind it.

// notTable is s, a fieldset's style, with a table's display or that of a
// part of one a block's: a fieldset is never one.
func notTable(s *style.Style) *style.Style {
	k := style.DisplayBlock
	switch {
	case s.Display.Kind == style.DisplayInlineTable:
		k = style.DisplayInlineBlock
	case s.Display.Kind == style.DisplayTable, s.Display.Kind == style.DisplayTableCell, s.Display.Kind == style.DisplayTableCaption,
		s.Display.Kind == style.DisplayTableRow, isRowGroup(s.Display.Kind), isColumn(s.Display.Kind):
	default:
		return s
	}
	st := *s
	st.Display.Kind = k
	return &st
}

// isFieldset says whether b is a fieldset's box.
func isFieldset(b *Box) bool {
	return b.Node != nil && b.Node.Is(atom.Fieldset) && b.Node.Namespace == "" && b.Pseudo == "" && !b.Anonymous
}

// setLegend marks which of fieldset b's children is its rendered legend.
func setLegend(b *Box) {
	found := false
	for i, c := range b.Children {
		c.legend = !found && c.Kind == Block && c.Pseudo == "" && c.Node != nil && c.Node.Is(atom.Legend) &&
			!c.Style.OutOfFlow() && c.Style.Float == "none"
		if c.legend {
			// (what's before it and after go on as if it weren't there)
			found = true
			copy(b.Children[1:i+1], b.Children[:i])
			b.Children[0] = c
		}
	}
}

// inFieldset says whether n is a legend that may be its fieldset's
// rendered one: it's a block then, whatever it says.
func inFieldset(n *dom.Node, s *style.Style) bool {
	return n.Is(atom.Legend) && n.Namespace == "" && n.Parent != nil && n.Parent.Is(atom.Fieldset) && !s.OutOfFlow() && s.Float == "none"
}

// legendOf is fieldset b's rendered legend, or nil.
func legendOf(b *Box) *Box {
	if b.Node == nil || !b.Node.Is(atom.Fieldset) {
		return nil
	}
	for _, c := range b.Children {
		if c.legend {
			return c
		}
	}
	return nil
}

// layLegend lays out b's rendered legend, b's content being w wide and cbH tall (< 0: not known), and
// gives how much further down than b's top border what's in b starts.
func (l *Layout) layLegend(b, c *Box, w, cbH float32) float32 {
	edges(c, w)
	m := c.M
	l.block(c, w, cbH, true, nil, 0, 0)
	c.M = m
	left := w - c.W - m[1] - m[3]
	la, ra := c.Style.Margin[3].IsAuto(), c.Style.Margin[1].IsAuto()
	rtl := b.Style.Direction == "rtl"
	var at float32
	switch {
	case la && ra:
		at = max(0, left) / 2
	case la:
		at = max(0, left)
	case ra:
	default:
		switch c.Style.TextAlign {
		case "center":
			at = (w - c.W) / 2 // (and its margin)
		case "right":
			at = left
		case "left":
		case "end":
			if !rtl {
				at = left
			}
		default:
			if rtl {
				at = left
			}
		}
	}
	c.X = b.B[3] + b.P[3] + m[3] + at
	c.Y = max(0, (b.B[0]-c.H)/2)
	return max(0, c.Y+c.H+m[2]-b.B[0])
}

// legendLead is how much further down fieldset b's border its rendered
// legend, laid out, has put what's in it.
func legendLead(b *Box) float32 {
	if c := legendOf(b); c != nil {
		return max(0, max(0, (b.B[0]-c.H)/2)+c.H+c.M[2]-b.B[0])
	}
	return 0
}

// inLegend says whether b is in fieldset f's rendered legend.
func inLegend(b, f *Box) bool {
	for ; b != nil && b != f; b = b.Parent {
		if b.legend && b.Parent == f {
			return true
		}
	}
	return false
}

// slit is how far down fieldset b's border and background start, and the
// part of its top border that isn't drawn, its rendered legend being
// there (on: it has one).
func slit(b *Box) (down, x0, x1, y1 float32, on bool) {
	c := legendOf(b)
	if c == nil {
		return 0, 0, 0, 0, false
	}
	x, y := c.X-c.rel[0], c.Y-c.rel[1]
	return max(0, (c.H-b.B[0])/2), x, x + c.W, max(y+c.H, b.Y+b.B[0]), true
}
