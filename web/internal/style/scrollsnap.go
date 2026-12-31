package style

import (
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Scroll snapping and scroll offsets: scroll-snap-type (a scroll
// container's), scroll-snap-align and scroll-snap-stop (its descendants'),
// scroll-padding (a scroll container's: how far in from its edges what
// it scrolls to goes) and scroll-margin (an element's: how far out from
// its box it's scrolled to).

// SnapType is a scroll container's scroll-snap-type.
type SnapType struct {
	Axis      string // "" (none), x, y, block, inline, both or pair
	Mandatory bool   // mandatory, else proximity
}

// SnapSaid and AimSaid say whether any page has said anything of
// scroll-snap-type, and of scroll-initial-target: what's not scrolled may
// not be at its start then.
var SnapSaid, AimSaid atomic.Bool

// TargetsSaid says whether any page has scroll markers (scroll-target-group).
var TargetsSaid atomic.Bool

// CarouselSaid says whether any page's sheets have rules for scroll markers
// or scroll buttons.
var CarouselSaid atomic.Bool

// ColumnsSaid says whether any page has had scroll markers for columns.
var ColumnsSaid atomic.Bool

func init() {
	for i, side := range sideNames {
		reg("scroll-margin-"+side, false, "0px", func(c *computer, v []css.Token) bool {
			l, ok := c.u.parseLength(v, allowNeg)
			if ok {
				c.s.ScrollMargin[i] = l.Px
			}
			return ok
		}, func(dst, src *Style) { dst.ScrollMargin[i] = src.ScrollMargin[i] })
		reg("scroll-padding-"+side, false, "auto", length(func(s *Style) *Length { return &s.ScrollPadding[i] }, allowPct|allowAuto),
			func(dst, src *Style) { dst.ScrollPadding[i] = src.ScrollPadding[i] })
	}
	reg("scroll-snap-type", false, "none", func(c *computer, v []css.Token) bool {
		ws := words(v)
		if len(ws) == 0 || len(ws) > 2 {
			return false
		}
		t := SnapType{Axis: kw(ws[0])}
		switch t.Axis {
		case "none":
			if len(ws) > 1 {
				return false
			}
			t.Axis = ""
		case "x", "y", "block", "inline", "both", "pair":
		default:
			return false
		}
		if len(ws) == 2 {
			switch kw(ws[1]) {
			case "mandatory":
				t.Mandatory = true
			case "proximity":
			default:
				return false
			}
		}
		c.s.SnapType = t
		if t.Axis != "" {
			SnapSaid.Store(true)
		}
		return true
	}, field(func(s *Style) *SnapType { return &s.SnapType }))
	canonical["scroll-snap-type"] = func(v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) != 2 || kw(ws[1]) != "proximity" {
			return "", false
		}
		return kw(ws[0]), true
	}
	reg("scroll-snap-align", false, "none", func(c *computer, v []css.Token) bool {
		ws := words(v)
		if len(ws) == 0 || len(ws) > 2 {
			return false
		}
		var a [2]string
		for i, w := range ws {
			switch k := kw(w); k {
			case "none", "start", "end", "center":
				a[i] = k
			default:
				return false
			}
		}
		if a[1] == "" {
			a[1] = a[0]
		}
		for i := range a {
			if a[i] == "none" {
				a[i] = ""
			}
		}
		c.s.SnapAlign = a
		return true
	}, field(func(s *Style) *[2]string { return &s.SnapAlign }))
	canonical["scroll-snap-align"] = func(v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) != 2 || kw(ws[0]) != kw(ws[1]) {
			return "", false
		}
		return kw(ws[0]), true
	}
	reg("scroll-snap-stop", false, "normal", func(c *computer, v []css.Token) bool {
		switch kw(v) {
		case "normal":
			c.s.SnapStop = false
		case "always":
			c.s.SnapStop = true
		default:
			return false
		}
		return true
	}, field(func(s *Style) *bool { return &s.SnapStop }))

	for _, base := range []string{"scroll-margin", "scroll-padding"} {
		names := sides(base+"-", "")
		shorthands[base] = shorthand{fixed(names...), func(v []css.Token, _ string) []longhand {
			ws := fourSides(words(v))
			if ws == nil {
				return nil
			}
			out := make([]longhand, 4)
			for i := range out {
				out[i] = longhand{names[i], ws[i]}
			}
			return out
		}}
		for _, axis := range []string{"inline", "block"} {
			base, axis := base, axis
			parts := func(dir string) []string {
				return []string{base + "-" + logical(axis+"-start", dir), base + "-" + logical(axis+"-end", dir)}
			}
			shorthands[base+"-"+axis] = shorthand{parts, func(v []css.Token, dir string) []longhand {
				ws := words(v)
				if len(ws) == 0 || len(ws) > 2 {
					return nil
				}
				p := parts(dir)
				return []longhand{{p[0], ws[0]}, {p[1], ws[len(ws)-1]}}
			}}
		}
	}
}

// scrollSnapValue is the scroll properties' computed values.
func scrollSnapValue(s *Style, p string) (string, bool) {
	for i, side := range sideNames {
		switch p {
		case "scroll-margin-" + side:
			return px(s.ScrollMargin[i]), true
		case "scroll-padding-" + side:
			return s.ScrollPadding[i].String(), true
		}
	}
	switch p {
	case "scroll-snap-type":
		if s.SnapType.Axis == "" {
			return "none", true
		}
		if s.SnapType.Mandatory {
			return s.SnapType.Axis + " mandatory", true
		}
		return s.SnapType.Axis, true
	case "scroll-snap-align":
		a, b := orDefault(s.SnapAlign[0], "none"), orDefault(s.SnapAlign[1], "none")
		if a == b {
			return a, true
		}
		return a + " " + b, true
	case "scroll-snap-stop":
		if s.SnapStop {
			return "always", true
		}
		return "normal", true
	}
	return "", false
}

// SnapMoved says whether a and b may differ in where containers snap,
// though nothing's laid out again for it (what's positioned is only moved).
func SnapMoved(a, b *Computed) bool {
	return a.SnapType != b.SnapType || a.SnapAlign != b.SnapAlign || a.SnapStop != b.SnapStop ||
		a.ScrollMargin != b.ScrollMargin || a.ScrollPadding != b.ScrollPadding || MovedBy(a, b)
}
