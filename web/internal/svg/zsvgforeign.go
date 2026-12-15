package svg

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// <foreignObject> (zeropoint): its content is HTML, laid out by the page
// (the layout package places it over the <svg>'s picture, by these);
// the picture draws nothing for it. Conditional processing: an element
// whose requiredExtensions or systemLanguage don't pass isn't drawn, and
// a <switch> draws the first of its children that pass.

// Transform is a transform attribute's transform.
func Transform(s string) icon.Affine { return parseTransform(s) }

// ViewBoxTransform maps a viewBox (none: no scaling) into the viewport
// x, y, w, h by a preserveAspectRatio.
func ViewBoxTransform(viewBox, par string, x, y, w, h float64) icon.Affine {
	vb := numbers(viewBox)
	if len(vb) != 4 || vb[2] <= 0 || vb[3] <= 0 {
		return icon.Affine{1, 0, 0, 1, x, y}
	}
	return aspectXform(par, [4]float64(vb), x, y, w, h)
}

// Length is a length attribute's in user units (percentages of base).
func Length(s string, base float64) float64 { return unitLength(s, base) }

// extensions are the requiredExtensions that pass: the namespaces a
// foreignObject's content may be in.
var extensions = map[string]bool{"http://www.w3.org/1999/xhtml": true, "http://www.w3.org/1998/Math/MathML": true}

// Passes says whether an element with attributes attr passes its
// conditions (requiredExtensions, systemLanguage: English).
func Passes(attr func(string) (string, bool)) bool {
	if v, ok := attr("requiredExtensions"); ok {
		f := strings.Fields(v)
		if len(f) == 0 {
			return false
		}
		for _, e := range f {
			if !extensions[e] {
				return false
			}
		}
	}
	if v, ok := attr("systemLanguage"); ok {
		pass := false
		for _, l := range strings.Split(v, ",") {
			l = strings.ToLower(strings.TrimSpace(l))
			if l == "en" || strings.HasPrefix(l, "en-") {
				pass = true
			}
		}
		if !pass {
			return false
		}
	}
	return true
}

func (n *node) passes() bool {
	return Passes(func(k string) (string, bool) { v, ok := n.attr[k]; return v, ok })
}

// chosen is the child a <switch> draws: its first element that passes,
// or nil.
func (n *node) chosen() *node {
	for _, k := range n.kids {
		if k.name != "#text" && k.passes() {
			return k
		}
	}
	return nil
}

// Shape is a basic shape's (or path's) outline: element name, with its
// attributes, in a viewport w by h (for percentages). Nil: not a shape,
// or nothing to draw.
func Shape(name string, attr map[string]string, w, h float64) []icon.Seg {
	r := &renderer{vp: [2]float64{w, h}}
	return r.shape(name, attr)
}
