package style

import (
	"math"
	"strconv"
	"strings"
)

// Value is a property's computed value as getComputedStyle gives it (in
// Chrome's form); false for a property it doesn't give.
func Value(s *Style, p string) (string, bool) { return ValueIn(s, p, 0, 0, false) }

// ValueIn is Value for an element laid out with a border box w by h
// (sized): what's relative to it (transform, transform-origin) is then
// in px.
//
// Under a zoom, lengths read back unzoomed (as Chrome gives them).
func ValueIn(s *Style, p string, w, h float32, sized bool) (string, bool) {
	v, ok := valueIn(s, p, w, h, sized)
	if p == "row-rule-color" && v == "currentcolor" { // (kept as said)
		return s.Color.String(), true
	}
	if z := s.EffectiveZoom(); z != 1 && ok && !unzoomed[p] {
		v = unzoom(v, z)
	}
	return v, ok
}

func valueIn(s *Style, p string, w, h float32, sized bool) (string, bool) {
	p = Physical(p, s.LogicalDir())
	side := func(name string) int {
		for i, n := range []string{"top", "right", "bottom", "left"} {
			if strings.Contains(name, n) {
				return i
			}
		}
		return 0
	}
	fixed := func(l Length) (string, bool) {
		if l.Kind != Fixed || l.HasPct() {
			return "", false
		}
		return px(l.Px), true
	}
	switch p {
	case "display":
		if s.Clamped() { // (what it's laid out as)
			return displayNames[s.Display.Kind], true
		}
		return s.Display.String(), true
	case "position":
		return s.Position, true
	case "float":
		return s.Float, true
	case "visibility":
		return s.Visibility, true
	case "box-sizing":
		return s.BoxSizing, true
	case "color":
		return s.Color.String(), true
	case "background-color":
		return s.Background.Color.String(), true
	case "font-family":
		return familiesText(s.Font.Families), true
	case "font-size":
		return px(s.Font.Size), true
	case "font-weight":
		return strconv.Itoa(s.Font.Weight), true
	case "font-style":
		return s.Font.Style, true
	case "line-height":
		if s.LineHeight.Kind == LineNormal {
			return "normal", true
		}
		return px(s.LineHeightPx()), true
	case "letter-spacing":
		if s.LetterPct != (Length{}) {
			return s.LetterPct.String(), true
		}
		if s.LetterSpacing == 0 {
			return "normal", true
		}
		return px(s.LetterSpacing), true
	case "text-align":
		return s.TextAlign, true
	case "text-transform":
		return s.TextTransform, true
	case "text-decoration-line":
		if s.TextDecoration.Line != "" {
			return s.TextDecoration.Line, true
		}
		var parts []string
		td := s.TextDecoration
		if td.Underline {
			parts = append(parts, "underline")
		}
		if td.Overline {
			parts = append(parts, "overline")
		}
		if td.LineThrough {
			parts = append(parts, "line-through")
		}
		if parts == nil {
			return "none", true
		}
		return strings.Join(parts, " "), true
	case "white-space-collapse":
		return s.WhiteSpaceCollapse, true
	case "text-wrap-mode":
		if s.TextWrap == "nowrap" {
			return "nowrap", true
		}
		return "wrap", true
	case "vertical-align":
		if s.VerticalAlign.Keyword != "" {
			return s.VerticalAlign.Keyword, true
		}
		return s.VerticalAlign.Length.String(), true
	case "list-style-type":
		if s.ListStyleString {
			return quote(s.ListStyleType), true
		}
		return s.ListStyleType, true
	case "list-style-position":
		return s.ListStylePosition, true
	case "overflow-x":
		return s.overflowAxis(0), true
	case "overflow-y":
		return s.overflowAxis(1), true
	case "opacity":
		return strconv.FormatFloat(roundTo(float64(s.Opacity), 6), 'f', -1, 64), true
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		return px(s.Border[side(p)].Width), true
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		return orInitial(s.Border[side(p)].Style, p), true
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		return s.Border[side(p)].Color.String(), true
	case "margin-top", "margin-right", "margin-bottom", "margin-left":
		if v, ok := fixed(s.Margin[side(p)]); ok {
			return v, true
		}
		return s.Margin[side(p)].String(), true
	case "padding-top", "padding-right", "padding-bottom", "padding-left":
		if v, ok := fixed(s.Padding[side(p)]); ok {
			return v, true
		}
		return s.Padding[side(p)].String(), true
	case "-webkit-box-orient":
		if s.Box.vertical() {
			return "vertical", true
		}
		return "horizontal", true
	case "-webkit-box-direction":
		return s.Box.Direction, true
	case "-webkit-box-pack":
		return s.Box.Pack, true
	case "-webkit-box-align":
		return s.Box.Align, true
	case "-webkit-box-flex":
		return strconv.FormatFloat(float64(s.Box.Flex), 'f', -1, 32), true
	case "-webkit-box-ordinal-group":
		return strconv.Itoa(s.Box.Ordinal), true
	case "flex-direction":
		return s.FlexDirection, true
	case "flex-grow":
		return strconv.FormatFloat(float64(s.FlexGrow), 'f', -1, 32), true
	case "flex-shrink":
		return strconv.FormatFloat(float64(s.FlexShrink), 'f', -1, 32), true
	case "flex-basis":
		return s.FlexBasis.String(), true
	case "justify-content":
		return alignText(s.JustifyContent), true
	case "align-items":
		return alignText(s.AlignItems), true
	case "border-collapse":
		if s.BorderCollapse {
			return "collapse", true
		}
		return "separate", true
	case "border-spacing":
		if s.BorderSpacing[0] == s.BorderSpacing[1] {
			return px(s.BorderSpacing[0]), true
		}
		return px(s.BorderSpacing[0]) + " " + px(s.BorderSpacing[1]), true
	case "z-index":
		if s.ZAuto {
			return "auto", true
		}
		return strconv.Itoa(s.ZIndex), true
	case "cursor":
		return s.Cursor, true
	}
	return more(s, p, w, h, sized)
}

func px(f float32) string { return Num(float64(f)) + "px" }

// Num is a number as computed values give it: to six significant
// digits, as Chrome's are (a float32's 13.000002 is 13).
func Num(v float64) string {
	if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return strconv.FormatFloat(v+0, 'f', -1, 64) // (no -0)
	}
	scale := math.Pow(10, 6-math.Ceil(math.Log10(math.Abs(v))))
	v = math.Round(v*scale) / scale
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// overflowAxis is overflow-x's (0) or overflow-y's (1) computed value.
func (s *Style) overflowAxis(i int) string {
	if s.OverflowClip&(1<<i) != 0 {
		return "clip"
	}
	if i == 0 {
		return s.OverflowX
	}
	return s.OverflowY
}

// roundTo is v to n significant digits, as Chrome writes numbers.
func roundTo(v float64, n int) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', n, 64), 64)
	return r
}
