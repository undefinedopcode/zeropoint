package style

import (
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// -webkit-text-stroke, paint-order and text-emphasis.

// Emphasis is an element's text-emphasis.
type Emphasis struct {
	// Style is text-emphasis-style: "" (none), a shape ("dot", "open
	// circle"…; "filled" and "open" alone are the writing mode's), or,
	// with String, a string's text.
	Style  string
	String bool
	Color  *Color // nil: currentcolor
	// Under and Left are where text-emphasis-position puts the marks
	// (else over, and right in vertical text).
	Under, Left bool
}

// Mark is the character drawn by each of the text's (0: none).
func (e *Emphasis) Mark(vertical bool) rune {
	if e.String {
		for _, r := range e.Style {
			return r
		}
		return 0
	}
	switch e.shape(vertical) {
	case "dot":
		return '•'
	case "open dot":
		return '◦'
	case "circle":
		return '●'
	case "open circle":
		return '○'
	case "double-circle":
		return '◉'
	case "open double-circle":
		return '◎'
	case "triangle":
		return '▲'
	case "open triangle":
		return '△'
	case "sesame":
		return '﹅'
	case "open sesame":
		return '﹆'
	}
	return 0
}

// shape is Style, with the shape filled and open alone have.
func (e *Emphasis) shape(vertical bool) string {
	s := "dot"
	if vertical {
		s = "sesame"
	}
	switch e.Style {
	case "filled":
		return s
	case "open":
		return "open " + s
	}
	return e.Style
}

// Emphasized says whether text-emphasis marks r: not spaces, controls or
// punctuation (but for what css-text-decor lists as symbols).
func Emphasized(r rune) bool {
	switch r {
	case '#', '﹟', '＃', '%', '٪', '‰', '‱', '؉', '؊', '﹪', '％', '&', '﹠', '＆', '⁊', '@', '﹫', '＠', '§', '¶', '⁋', '⁓', '〽':
		return true
	}
	return !unicode.In(r, unicode.Z, unicode.Cc, unicode.Cf, unicode.P)
}

// emphasisShape reads [filled | open] || <shape>, as computed.
func emphasisShape(ws [][]css.Token) (string, bool) {
	fill, shape := "", ""
	for _, w := range ws {
		switch k := kw(w); k {
		case "filled", "open":
			if fill != "" {
				return "", false
			}
			fill = k
		case "dot", "circle", "double-circle", "triangle", "sesame":
			if shape != "" {
				return "", false
			}
			shape = k
		default:
			return "", false
		}
	}
	switch {
	case shape == "":
		return fill, fill != ""
	case fill == "open":
		return "open " + shape, true
	}
	return shape, true
}

// emphasisAt reads [over | under] && [right | left]?.
func emphasisAt(v []css.Token) (under, left bool, text string, ok bool) {
	line, side := "", ""
	for _, w := range words(v) {
		switch k := kw(w); {
		case (k == "over" || k == "under") && line == "":
			line = k
		case (k == "right" || k == "left") && side == "":
			side = k
		default:
			return false, false, "", false
		}
	}
	return line == "under", side == "left", strings.TrimSpace(line + " " + side), line != ""
}

// paintOrder is a paint-order's shortest form.
func paintOrder(v []css.Token) (string, bool) {
	if kw(v) == "normal" {
		return "normal", true
	}
	all := []string{"fill", "stroke", "markers"}
	var said []string
	for _, w := range words(v) {
		k := kw(w)
		if !contains(all, k) || contains(said, k) {
			return "", false
		}
		said = append(said, k)
	}
	if len(said) == 0 {
		return "", false
	}
	full := append([]string(nil), said...)
	for _, k := range all {
		if !contains(full, k) {
			full = append(full, k)
		}
	}
	for n := 1; n < 3; n++ {
		short := append([]string(nil), full[:n]...)
		for _, k := range all {
			if !contains(short, k) {
				short = append(short, k)
			}
		}
		if strings.Join(short, " ") == strings.Join(full, " ") {
			return strings.Join(full[:n], " "), true
		}
	}
	return strings.Join(full[:2], " "), true
}

// StrokeFirst says whether paint-order draws strokes under fills.
func (s *Style) StrokeFirst() bool {
	o := s.SVG["paint-order"]
	if o == "" || o == "normal" {
		return false
	}
	f, k := strings.Index(o, "fill"), strings.Index(o, "stroke")
	return k >= 0 && (f < 0 || k < f)
}

// StrokeColor is the colour text's outline is drawn in.
func (s *Style) StrokeColor() Color {
	if s.TextStrokeColor != nil {
		return *s.TextStrokeColor
	}
	return s.Color
}

// EmphasisColor is the colour of its emphasis marks.
func (s *Style) EmphasisColor() Color {
	if s.Emphasis.Color != nil {
		return *s.Emphasis.Color
	}
	return s.Color
}

// LineColor is what s's text-decoration is drawn in: with currentcolor,
// its text's outline's colour, or its fill's.
func (s *Style) LineColor() Color {
	if !CurrentColorIn(s, "text-decoration-color") {
		return s.TextDecoration.Color
	}
	if s.TextStroke > 0 {
		if c := s.StrokeColor(); c.A > 0 {
			return c
		}
	}
	if s.FillColor != nil {
		return *s.FillColor
	}
	return s.TextDecoration.Color
}

func init() {
	reg("-webkit-text-stroke-width", true, "0", func(c *computer, v []css.Token) bool {
		switch kw(v) {
		case "thin":
			c.s.TextStroke = float32(c.u.z(1. / 3))
			return true
		case "medium":
			c.s.TextStroke = float32(c.u.z(1))
			return true
		case "thick":
			c.s.TextStroke = float32(c.u.z(5. / 3))
			return true
		}
		l, ok := c.u.parseLength(v, 0)
		if !ok || l.HasPct() {
			return false
		}
		c.s.TextStroke = max(0, l.Px)
		return true
	}, nil)
	color := func(get func(*Style) **Color) func(c *computer, v []css.Token) bool {
		return func(c *computer, v []css.Token) bool {
			if kw(v) == "currentcolor" {
				*get(c.s) = nil
				return true
			}
			col, ok := parseColor(v, c.cc)
			if ok {
				*get(c.s) = &col
			}
			return ok
		}
	}
	reg("-webkit-text-stroke-color", true, "currentcolor", color(func(s *Style) **Color { return &s.TextStrokeColor }), nil)
	reg("text-emphasis-color", true, "currentcolor", color(func(s *Style) **Color { return &s.Emphasis.Color }), nil)
	reg("text-emphasis-style", true, "none", func(c *computer, v []css.Token) bool {
		if v = css.TrimWS(v); len(v) == 1 && v[0].Kind == css.String {
			c.s.Emphasis.Style, c.s.Emphasis.String = v[0].Value, true
			return true
		}
		s, ok := "", kw(v) == "none"
		if !ok {
			s, ok = emphasisShape(words(v))
		}
		if ok {
			c.s.Emphasis.Style, c.s.Emphasis.String = s, false
		}
		return ok
	}, func(d, s *Style) { d.Emphasis.Style, d.Emphasis.String = s.Emphasis.Style, s.Emphasis.String })
	reg("text-emphasis-position", true, "over", func(c *computer, v []css.Token) bool {
		under, left, _, ok := emphasisAt(v)
		if ok {
			c.s.Emphasis.Under, c.s.Emphasis.Left = under, left
		}
		return ok
	}, func(d, s *Style) { d.Emphasis.Under, d.Emphasis.Left = s.Emphasis.Under, s.Emphasis.Left })

	canonical["text-emphasis-style"] = func(v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) == 2 && kw(ws[0]) != "filled" && kw(ws[0]) != "open" {
			ws[0], ws[1] = ws[1], ws[0] // (the fill first)
			if _, ok := emphasisShape(ws); ok {
				return kw(ws[0]) + " " + kw(ws[1]), true
			}
		}
		return "", false
	}
	canonical["text-emphasis-position"] = func(v []css.Token) (string, bool) {
		_, _, s, ok := emphasisAt(v)
		return s, ok
	}
	canonical["paint-order"] = paintOrder

	shorthands["-webkit-text-stroke"] = shorthand{fixed("-webkit-text-stroke-width", "-webkit-text-stroke-color"), func(v []css.Token, _ string) []longhand {
		width, color := initial("-webkit-text-stroke-width"), initial("-webkit-text-stroke-color")
		var w0, c0 bool
		for _, w := range words(v) {
			if k := kw(w); k == "thin" || k == "medium" || k == "thick" || isLengthish(w) {
				if w0 {
					return nil
				}
				width, w0 = w, true
			} else {
				if c0 {
					return nil
				}
				color, c0 = w, true
			}
		}
		return []longhand{{"-webkit-text-stroke-width", width}, {"-webkit-text-stroke-color", color}}
	}}
	shorthands["text-emphasis"] = shorthand{fixed("text-emphasis-style", "text-emphasis-color"), func(v []css.Token, _ string) []longhand {
		var sty [][]css.Token
		color, c0 := initial("text-emphasis-color"), false
		for _, w := range words(v) {
			switch k := kw(w); {
			case w[0].Kind == css.String, k == "none", k == "filled", k == "open", k == "dot", k == "circle",
				k == "double-circle", k == "triangle", k == "sesame":
				sty = append(sty, w)
			case c0:
				return nil
			default:
				color, c0 = w, true
			}
		}
		style := initial("text-emphasis-style")
		if sty != nil {
			style = join(sty)
		}
		return []longhand{{"text-emphasis-style", style}, {"text-emphasis-color", color}}
	}}
}

// strokeValue is these properties' computed values.
func strokeValue(s *Style, p string) (string, bool) {
	switch p {
	case "-webkit-text-stroke-width":
		return px(s.TextStroke), true
	case "-webkit-text-stroke-color":
		return s.StrokeColor().String(), true
	case "-webkit-text-stroke":
		return px(s.TextStroke) + " " + s.StrokeColor().String(), true
	case "text-emphasis-color":
		return s.EmphasisColor().String(), true
	case "text-emphasis-style":
		e := &s.Emphasis
		if e.String {
			return css.Serialize([]css.Token{{Kind: css.String, Value: e.Style}}), true
		}
		return orDefault(e.shape(strings.HasPrefix(s.WritingMode, "vertical")), "none"), true
	case "text-emphasis":
		v, _ := strokeValue(s, "text-emphasis-style")
		return v + " " + s.EmphasisColor().String(), true
	case "text-emphasis-position":
		v := "over"
		if s.Emphasis.Under {
			v = "under"
		}
		if s.Emphasis.Left {
			v += " left"
		}
		return v, true
	}
	return "", false
}

// colorLast is a text-stroke or text-emphasis with its colour last.
func colorLast(ts []css.Token) []css.Token {
	var color, rest [][]css.Token
	for _, w := range words(ts) {
		if _, ok := parseColor(w, colorCtx{}); ok && w[0].Kind != css.Number {
			color = append(color, w)
		} else {
			rest = append(rest, w)
		}
	}
	return join(append(rest, color...))
}
