package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// How images and text are drawn: image-rendering, text-decoration-skip-ink,
// font-size-adjust and font-synthesis.

// SizeAdjust is font-size-adjust's: the font is sized so its metric
// (ex-height, cap-height, ch-width, ic-width or ic-height) is Value
// times the font size (none if Metric is ""; FromFont: the first
// available font's own).
type SizeAdjust struct {
	Metric   string
	Value    float32
	FromFont bool
}

// Synthesis bits are what font-synthesis lets the engine synthesize.
const (
	NoSynthWeight uint8 = 1 << iota
	NoSynthStyle
	NoSynthSmallCaps
)

var synthLonghands = []string{"font-synthesis-weight", "font-synthesis-style", "font-synthesis-small-caps"}

func init() {
	reg("image-rendering", true, "auto", keywords(func(s *Style) *string { return &s.ImageRendering },
		"auto", "smooth", "high-quality", "pixelated", "crisp-edges", "-webkit-optimize-contrast", "optimizespeed",
		"optimizequality", "-moz-crisp-edges"), nil)
	reg("vector-effect", false, "none", keywords(func(s *Style) *string { return &s.VectorEffect },
		"none", "non-scaling-stroke", "non-scaling-size", "non-rotation", "fixed-position"),
		func(dst, src *Style) { dst.VectorEffect = src.VectorEffect })
	reg("text-decoration-skip-ink", true, "auto", keywords(func(s *Style) *string { return &s.SkipInk }, "auto", "none", "all"), nil)
	reg("font-size-adjust", true, "none", func(c *computer, v []css.Token) bool {
		ws := words(v)
		if kw(v) == "none" {
			c.s.Font.SizeAdjust = SizeAdjust{}
			return true
		}
		a := SizeAdjust{Metric: "ex-height"}
		switch len(ws) {
		case 2:
			switch m := kw(ws[0]); m {
			case "ex-height", "cap-height", "ch-width", "ic-width", "ic-height":
				a.Metric = m
			default:
				return false
			}
			ws = ws[1:]
		case 1:
		default:
			return false
		}
		if kw(ws[0]) == "from-font" {
			a.FromFont = true
		} else {
			n, ok := c.u.parseNumber(ws[0])
			if !ok || n < 0 {
				return false
			}
			a.Value = float32(n)
		}
		c.s.Font.SizeAdjust = a
		return true
	}, nil)
	for i, n := range synthLonghands {
		bit := uint8(1) << i
		reg(n, true, "auto", func(c *computer, v []css.Token) bool {
			switch kw(v) {
			case "auto":
				c.s.Font.NoSynth &^= bit
			case "none":
				c.s.Font.NoSynth |= bit
			default:
				return false
			}
			return true
		}, nil)
	}
	shorthands["font-synthesis"] = shorthand{fixed(synthLonghands...), func(v []css.Token, _ string) []longhand {
		vals := []string{"none", "none", "none"}
		if kw(v) != "none" {
			for _, w := range words(v) {
				i := map[string]int{"weight": 0, "style": 1, "small-caps": 2}[kw(w)]
				if k := kw(w); k != "weight" && k != "style" && k != "small-caps" || vals[i] == "auto" {
					return nil
				}
				vals[i] = "auto"
			}
		}
		out := make([]longhand, 3)
		for i, n := range synthLonghands {
			out[i] = longhand{n, css.Tokenize(vals[i])}
		}
		return out
	}}
	canonical["font-synthesis"] = func(v []css.Token) (string, bool) {
		ls := shorthands["font-synthesis"].expand(v, "")
		if ls == nil {
			return "", false
		}
		vals := make([]string, len(ls))
		for i, l := range ls {
			vals[i] = kw(l.value)
		}
		return synthesisValue(vals), true
	}
}

// renderingValue is these properties' computed values.
func renderingValue(s *Style, p string) (string, bool) {
	switch p {
	case "image-rendering":
		return orDefault(s.ImageRendering, "auto"), true
	case "vector-effect":
		return orDefault(s.VectorEffect, "none"), true
	case "text-decoration-skip-ink":
		return orDefault(s.SkipInk, "auto"), true
	case "font-size-adjust":
		a := s.Font.SizeAdjust
		if a.Metric == "" {
			return "none", true
		}
		v := Num(float64(a.Value))
		if a.FromFont {
			v = "from-font"
		}
		if a.Metric != "ex-height" {
			v = a.Metric + " " + v
		}
		return v, true
	}
	for i, n := range synthLonghands {
		if p == n {
			if s.Font.NoSynth&(1<<i) != 0 {
				return "none", true
			}
			return "auto", true
		}
	}
	return "", false
}

// synthesisValue is font-synthesis' value from its longhands'.
func synthesisValue(vals []string) string {
	var on []string
	for i, v := range vals {
		if v == "auto" {
			on = append(on, strings.TrimPrefix(synthLonghands[i], "font-synthesis-"))
		}
	}
	if len(on) == 0 {
		return "none"
	}
	return strings.Join(on, " ")
}

// PixelatedImages says whether images are scaled up keeping their pixels
// sharp-edged (image-rendering: pixelated or crisp-edges).
func (s *Style) PixelatedImages() bool {
	switch s.ImageRendering {
	case "pixelated", "crisp-edges", "-moz-crisp-edges", "optimizespeed", "-webkit-optimize-contrast":
		return true
	}
	return false
}
