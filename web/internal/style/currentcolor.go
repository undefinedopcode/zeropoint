package style

import (
	"slices"
	"sync"
)

// currentColorBit numbers the colour properties whose value may be
// currentcolor, for Style.currentColors.
var currentColorBit = map[string]uint{}

func init() {
	for i, n := range []string{"background-color", "border-top-color", "border-right-color", "border-bottom-color",
		"border-left-color", "outline-color", "text-decoration-color", "caret-color", "fill",
		"stroke", "-webkit-text-fill-color", "-webkit-text-stroke-color", "accent-color", "flood-color",
		"lighting-color", "stop-color", "text-emphasis-color"} {
		currentColorBit[n] = uint(i)
	}
}

// inheritedCurrentColors are the bits of the inherited properties
// (which an element takes from its parent unless it sets them).
func inheritedCurrentColors() uint32 {
	inheritedOnce.Do(func() {
		for n, b := range currentColorBit {
			if p := props[n]; p != nil && p.inherited {
				inheritedBits |= 1 << b
			}
		}
	})
	return inheritedBits
}

var (
	inheritedBits uint32
	inheritedOnce sync.Once
)

// noteCurrentColor records whether property name, given keyword k (its
// value's, if a keyword), computed to currentcolor.
func (s *Style) noteCurrentColor(name, k string, p *prop, parent *Style) {
	b, ok := currentColorBit[name]
	if !ok {
		return
	}
	cur := false
	switch {
	case k == "currentcolor":
		cur = true
	case k == "inherit" || k == "unset" && p.inherited:
		cur = parent.currentColors&(1<<b) != 0
	case k == "initial" || k == "unset" || reverting(k):
		cur = kw(p.initial) == "currentcolor"
	}
	if cur {
		s.currentColors |= 1 << b
	} else {
		s.currentColors &^= 1 << b
	}
}

// CurrentColorIn says whether p's computed value in s is currentcolor
// (so that a change of color is no change of it).
func CurrentColorIn(s *Style, p string) bool {
	if s != nil && ruleCurrent(s, p) {
		return true
	}
	b, ok := currentColorBit[p]
	return ok && s != nil && s.currentColors&(1<<b) != 0
}

// ForgetCurrentColors forgets which colours are currentcolor (comparing
// styles for what's laid out, which colours aren't).
func (s *Style) ForgetCurrentColors() { s.currentColors = 0 }

// ownShadows is sh with those whose colour's currentcolor in cur.
func ownShadows(sh []Shadow, cur Color) []Shadow {
	cloned := false
	for i := range sh {
		if sh[i].Current && sh[i].Color != cur {
			if !cloned {
				sh, cloned = slices.Clone(sh), true
			}
			sh[i].Color = cur
		}
	}
	return sh
}
