package style

import "github.com/undefinedopcode/zeropoint/web/internal/css"

// Scrollbars and overscrolling: scrollbar-width, scrollbar-color and
// scrollbar-gutter (the engine's scrollbars are overlays, which take no
// room, so a gutter is none, as with overlay scrollbars in browsers);
// overscroll-behavior, whether scrolling past a scroll container's end
// goes on to what's round it.

// ScrollbarColor is scrollbar-color's: its thumb and track colours (auto
// if Set is false).
type ScrollbarColor struct {
	Set          bool
	Thumb, Track Color
}

func init() {
	reg("scrollbar-width", false, "auto", keywords(func(s *Style) *string { return &s.ScrollbarWidth }, "auto", "thin", "none"),
		field(func(s *Style) *string { return &s.ScrollbarWidth }))
	reg("scrollbar-color", true, "auto", func(c *computer, v []css.Token) bool {
		if kw(v) == "auto" {
			c.s.ScrollbarColor = ScrollbarColor{}
			return true
		}
		ws := words(v)
		if len(ws) != 2 {
			return false
		}
		thumb, ok1 := parseColor(ws[0], c.cc)
		track, ok2 := parseColor(ws[1], c.cc)
		if !ok1 || !ok2 {
			return false
		}
		c.s.ScrollbarColor = ScrollbarColor{true, thumb, track}
		return true
	}, nil)
	reg("scrollbar-gutter", false, "auto", func(c *computer, v []css.Token) bool {
		ws := words(v)
		switch {
		case kw(v) == "auto":
			c.s.ScrollbarGutter = "auto"
		case len(ws) == 1 && kw(ws[0]) == "stable":
			c.s.ScrollbarGutter = "stable"
		case len(ws) == 2 && (kw(ws[0]) == "stable" && kw(ws[1]) == "both-edges" || kw(ws[1]) == "stable" && kw(ws[0]) == "both-edges"):
			c.s.ScrollbarGutter = "stable both-edges"
		default:
			return false
		}
		return true
	}, field(func(s *Style) *string { return &s.ScrollbarGutter }))
	canonical["scrollbar-gutter"] = func(v []css.Token) (string, bool) {
		return "stable both-edges", len(words(v)) == 2
	}
	for i, axis := range []string{"x", "y"} {
		reg("overscroll-behavior-"+axis, false, "auto", keywords(func(s *Style) *string { return &s.Overscroll[i] }, "auto", "contain", "none", "chain"),
			func(dst, src *Style) { dst.Overscroll[i] = src.Overscroll[i] })
	}
	shorthands["overscroll-behavior"] = shorthand{fixed("overscroll-behavior-x", "overscroll-behavior-y"), func(v []css.Token, _ string) []longhand {
		ws := words(v)
		if len(ws) == 0 || len(ws) > 2 {
			return nil
		}
		return []longhand{{"overscroll-behavior-x", ws[0]}, {"overscroll-behavior-y", ws[len(ws)-1]}}
	}}
	for _, axis := range []string{"inline", "block"} {
		phys := map[string]string{"inline": "overscroll-behavior-x", "block": "overscroll-behavior-y"}[axis]
		aliases["overscroll-behavior-"+axis] = phys // (for horizontal writing)
	}
}

// Contains says whether scrolling a container that has reached its end
// the way axis (0 across, 1 down) stops there, not going on to what's
// round it.
func (s *Style) Contains(axis int) bool {
	return s.Overscroll[axis] == "contain" || s.Overscroll[axis] == "none"
}

// scrollbarValue is these properties' computed values.
func scrollbarValue(s *Style, p string) (string, bool) {
	switch p {
	case "scrollbar-width":
		return orDefault(s.ScrollbarWidth, "auto"), true
	case "scrollbar-color":
		if !s.ScrollbarColor.Set {
			return "auto", true
		}
		return s.ScrollbarColor.Thumb.String() + " " + s.ScrollbarColor.Track.String(), true
	case "scrollbar-gutter":
		return orDefault(s.ScrollbarGutter, "auto"), true
	case "overscroll-behavior-x":
		return orDefault(s.Overscroll[0], "auto"), true
	case "overscroll-behavior-y":
		return orDefault(s.Overscroll[1], "auto"), true
	}
	return "", false
}
