package style

import (
	"math"
	"strconv"
	"strings"
)

// TypedValue is a property's computed value where that isn't what
// getComputedStyle gives (its resolved value: a used size, a matrix):
// for Element.computedStyleMap(). false: they're the same.
func TypedValue(s *Style, prop string) (string, bool) {
	switch prop {
	case "width", "height", "min-width", "min-height",
		"margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left":
		return Value(s, prop)
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		b := s.Border[map[byte]int{'t': 0, 'r': 1, 'b': 2, 'l': 3}[prop[len("border-")]]]
		return px(max(b.Width, b.Unused)), true
	case "animation-duration":
		if v := s.Motion.AnimationDuration; len(v) == 0 || kw(v) == "auto" {
			return "auto", true
		}
	case "line-height":
		if s.LineHeight.Kind == LineNumber {
			return fmtF(s.LineHeight.V), true
		}
	case "transform":
		own := s.Transforms[len(s.Transforms)-min(s.TransformOwn, len(s.Transforms)):]
		if len(own) == 0 {
			return "", false
		}
		out := make([]string, len(own))
		for i, f := range own {
			t, ok := f.text()
			if !ok {
				return "", false
			}
			out[i] = t
		}
		return strings.Join(out, " "), true
	}
	return "", false
}

// text is f as a transform list has it, computed.
func (f *TransformFn) text() (string, bool) {
	num := func(v float64) string { return strconv.FormatFloat(v, 'g', 12, 64) }
	deg := func(v float64) string { return num(v*180/math.Pi) + "deg" }
	call := func(name string, a ...string) (string, bool) { return name + "(" + strings.Join(a, ", ") + ")", true }
	nums := func(n int) []string {
		a := make([]string, n)
		for i := range a {
			a[i] = num(f.N[i])
		}
		return a
	}
	switch f.Name {
	case "translate":
		if f.In3D {
			return call("translate3d", f.L[0].String(), f.L[1].String(), num(f.N[0])+"px")
		}
		return call("translate", f.L[0].String(), f.L[1].String())
	case "scale":
		if f.In3D {
			return call("scale3d", nums(3)...)
		}
		return call("scale", nums(2)...)
	case "rotate":
		return call("rotate", deg(f.N[0]))
	case "rotate3d":
		return call("rotate3d", append(nums(3), deg(f.N[3]))...)
	case "skew":
		switch f.Skew {
		case "x":
			return call("skewX", deg(f.N[0]))
		case "y":
			return call("skewY", deg(f.N[1]))
		}
		return call("skew", deg(f.N[0]), deg(f.N[1]))
	case "matrix":
		return call("matrix", nums(6)...)
	case "matrix3d":
		return call("matrix3d", nums(16)...)
	case "perspective":
		if f.N[0] == 0 {
			return "perspective(none)", true
		}
		return call("perspective", num(f.N[0])+"px")
	}
	return "", false
}
