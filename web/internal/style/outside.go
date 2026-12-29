package style

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// shape-outside, shape-margin and shape-image-threshold (CSS Shapes 1): the
// shape lines go round a float by.

// Outside is what a shape-outside says: a shape in a reference box (Box "":
// the margin box), or a picture's.
type Outside struct {
	Shape *Shape
	Image *Image
	text  string
}

var outsideBoxes = []string{"margin-box", "border-box", "padding-box", "content-box"}

// outsideShape reads shape-outside but for pictures and none, as specified
// or (said false) as computed.
func (c *computer) outsideShape(v []css.Token) (*Shape, bool) {
	for _, w := range words(v) {
		if k := kw(w); k != "" && !slices.Contains(outsideBoxes, k) {
			return nil, false
		}
	}
	sh, ok := c.clipPathOf(v)
	if !ok {
		return nil, false
	}
	switch {
	case sh.Box == "":
		// (border-box is what clip-path leaves out)
		for _, w := range words(v) {
			if kw(w) == "border-box" {
				sh.Box = "border-box"
			}
		}
	case sh.Box == "margin-box" && sh.Kind != "box":
		sh.Box = ""
	}
	return sh, true
}

func init() {
	reg("shape-outside", false, "none", func(c *computer, v []css.Token) bool {
		if kw(v) == "none" {
			c.s.Outside = nil
			return true
		}
		if sh, ok := c.outsideShape(v); ok {
			as := sh.asInset()
			c.s.Outside = &Outside{Shape: as, text: css.Serialize(c.unzoomed(sh.text(false)))}
			return true
		}
		im, ok := c.image(v)
		if ok && im != nil {
			c.s.Outside = &Outside{Image: im}
		}
		return ok && im != nil
	}, func(dst, src *Style) { dst.Outside = src.Outside })
	was := canonical["background-image"]
	canonical["shape-outside"] = func(v []css.Token) (string, bool) {
		c := &computer{s: &Style{}, parent: &Style{}, u: units{em: 16, rem: 16, zoom: 1}}
		if sh, ok := c.outsideShape(css.TrimWS(v)); ok {
			return sh.text(true), true
		}
		if was != nil {
			return was(v)
		}
		return "", false
	}
	reg("shape-margin", false, "0px", length(func(s *Style) *Length { return &s.OutsideMargin }, allowPct),
		field(func(s *Style) *Length { return &s.OutsideMargin }))
	reg("shape-image-threshold", false, "0", func(c *computer, v []css.Token) bool {
		n, ok := c.u.parseNumber(v)
		if !ok {
			var l Length
			if l, ok = c.u.parseLength(v, allowPct|allowNeg); !ok || l.Kind != Fixed || !l.HasPct() || l.Px != 0 {
				return false
			}
			n = float64(l.Pct) / 100
		}
		c.s.OutsideAlpha = float32(min(max(n, 0), 1))
		return true
	}, field(func(s *Style) *float32 { return &s.OutsideAlpha }))
	blenders["shape-outside"] = blender{func(s *Style) any { return s.Outside }, func(dst, a, b *Style, t float64) bool {
		if a.Outside == nil || b.Outside == nil || a.Outside.Shape == nil || b.Outside.Shape == nil {
			return false
		}
		x, y, z := a.Outside.Shape, b.Outside.Shape, float64(dst.EffectiveZoom())
		if x.Kind != y.Kind && (x.Kind == "shape" || y.Kind == "shape") {
			var ok1, ok2 bool
			x, ok1 = x.asShape(z)
			y, ok2 = y.asShape(z)
			if !ok1 || !ok2 {
				return false
			}
		}
		sh, ok := blendShapes(x, y, t)
		if ok {
			dst.Outside = &Outside{Shape: sh, text: unzoom(sh.text(false), float32(z))}
		}
		return ok
	}}
}
