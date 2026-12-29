package style

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// BorderShape is border-shape: one shape, whose border is a line along it,
// or two, with the border between them.
type BorderShape struct {
	Outer, Inner       *Shape
	OuterBox, InnerBox string // their reference boxes, always said
	One                bool   // (they're the same)
}

const halfBox = "half-border-box"

func (c *computer) borderShapeOf(v []css.Token) (*BorderShape, bool) {
	cc := *c
	cc.cornerSizes = true
	var shapes []*Shape
	var boxes []string
	for _, w := range words(v) {
		n := len(shapes)
		if k := kw(w); k != "" {
			if n == 0 || boxes[n-1] != "" || k != halfBox && !slices.Contains(shapeBoxes, k) {
				return nil, false
			}
			boxes[n-1] = k
			continue
		}
		sh, ok := cc.basicShape(w)
		if !ok || n == 2 {
			return nil, false
		}
		shapes, boxes = append(shapes, sh), append(boxes, "")
	}
	or := func(s, d string) string {
		if s == "" {
			return d
		}
		return s
	}
	switch len(shapes) {
	case 1:
		box := or(boxes[0], halfBox)
		return &BorderShape{shapes[0], shapes[0], box, box, true}, true
	case 2:
		b := &BorderShape{shapes[0], shapes[1], or(boxes[0], "border-box"), or(boxes[1], "padding-box"), false}
		b.One = b.OuterBox == b.InnerBox && b.Outer.own(false) == b.Inner.own(false)
		return b, true
	}
	return nil, false
}

func (b *BorderShape) text(said bool) string {
	part := func(s *Shape, box, usual string) string {
		if box == usual {
			return s.own(said)
		}
		return s.own(said) + " " + box
	}
	if b.One {
		return part(b.Outer, b.OuterBox, halfBox)
	}
	return part(b.Outer, b.OuterBox, "border-box") + " " + part(b.Inner, b.InnerBox, "padding-box")
}

func init() {
	saidProp("border-shape", "none", false, func(c *computer, v []css.Token) (string, bool) {
		c.s.BorderShape = nil
		if kw(v) == "none" {
			return "none", true
		}
		b, ok := c.borderShapeOf(v)
		if !ok {
			return "", false
		}
		c.s.BorderShape = b
		return css.Serialize(c.unzoomed(b.text(false))), true
	})
	was := props["border-shape"].copy
	props["border-shape"].copy = func(dst, src *Style) {
		was(dst, src)
		dst.BorderShape = src.BorderShape
	}
	canonical["border-shape"] = func(v []css.Token) (string, bool) {
		if v = css.TrimWS(v); kw(v) == "none" {
			return "none", true
		}
		b, ok := (&computer{s: &Style{}, parent: &Style{}, u: units{em: 16, rem: 16, zoom: 1}}).borderShapeOf(v)
		if !ok {
			return "", false
		}
		return b.text(true), true
	}
	blenders["border-shape"] = blender{func(s *Style) any { return s.SaidValue("border-shape") }, func(dst, a, b *Style, t float64) bool {
		x, y := a.BorderShape, b.BorderShape
		if x == nil || y == nil || x.OuterBox != y.OuterBox || x.InnerBox != y.InnerBox {
			return false
		}
		o, ok1 := blendShapes(x.Outer.asInset(), y.Outer.asInset(), t)
		i, ok2 := blendShapes(x.Inner.asInset(), y.Inner.asInset(), t)
		if !ok1 || !ok2 {
			return false
		}
		s := &BorderShape{o, i, x.OuterBox, x.InnerBox, x.One && y.One}
		dst.BorderShape = s
		*dst.slot("border-shape") = saidIntern(unzoom(s.text(false), dst.EffectiveZoom()))
		return true
	}}
}

// BorderSides are s's sides in the order the one a border-shape goes by is
// looked for: where blocks start, lines start, blocks end and lines end.
func (s *Style) BorderSides() (at [4]int) {
	dir := s.LogicalDir()
	for i, side := range []string{"block-start", "inline-start", "block-end", "inline-end"} {
		at[i] = slices.Index(sideNames[:], logical(side, dir))
	}
	return at
}

// PlainBorder makes s's border-shape unsaid.
func (s *Style) PlainBorder() {
	if s.BorderShape != nil {
		s.BorderShape = nil
	}
	*s.slot("border-shape") = 0
}
