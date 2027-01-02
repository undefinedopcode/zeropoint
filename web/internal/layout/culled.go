package layout

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Culled says whether inline n's box is no box of its own in Blink:
// nothing of it shows but what's in it, all in its font and on its
// baseline. Its rectangles are then those of what's in it.
func Culled(n *dom.Node, s *style.Style) bool {
	if s.Display.Kind != style.DisplayInline && s.Display.Kind != style.DisplayRuby ||
		s.Position != "" && s.Position != "static" || s.Opacity != 1 || len(s.Filters) > 0 || len(s.ClipPath) > 0 ||
		len(s.BoxShadow) > 0 || s.Outlined() || !s.Background.Color.Invisible() || len(s.Background.Layers) > 0 || len(s.Mask) > 0 ||
		s.ViewTransitionName != "" && s.ViewTransitionName != "none" || s.AnchorName != "" && s.AnchorName != "none" {
		return false
	}
	for i := range 4 {
		if s.Border[i].Width != 0 || s.Padding[i] != (style.Length{}) || s.Margin[i] != (style.Length{}) {
			return false
		}
	}
	// alike says whether what's in it, inline, leaves it culled.
	alike := func(in *style.Style) bool {
		return sameFont(&in.Font, &s.Font) && (in.VerticalAlign == (style.VerticalAlign{}) || in.VerticalAlign.Keyword == "baseline") &&
			in.Margin[1] == (style.Length{}) && in.Margin[3] == (style.Length{})
	}
	if c := style.Of(n); c != nil && c.Style == s {
		for _, p := range []*style.Style{c.Before, c.After} {
			if p != nil && p.Display.Kind != style.DisplayNone && !p.OutOfFlow() && (p.Display.Kind != style.DisplayInline || !alike(p)) {
				return false
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		cs := style.Of(c)
		if c.Type != dom.ElementNode || cs == nil || cs.Display.Kind == style.DisplayNone || cs.OutOfFlow() || cs.Float != "" && cs.Float != "none" || c.Tag == "br" {
			continue
		}
		switch cs.Display.Kind {
		case style.DisplayInline, style.DisplayRuby, style.DisplayContents:
			if !alike(cs.Style) || atomicInline(c) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// sameFont says whether text in a and b sits on a line alike.
func sameFont(a, b *style.Font) bool {
	return a.Size == b.Size && slices.Equal(a.Families, b.Families) // (bold and italic too)
}

// atomicInline says whether n is a thing on a line that text can't be in.
func atomicInline(n *dom.Node) bool {
	switch n.Tag {
	case "img", "svg", "canvas", "video", "audio", "iframe", "object", "embed", "input", "textarea", "select", "button", "meter", "progress", "math":
		return true
	}
	return false
}

// inCulled says whether b is, or is text right in, a culled inline box.
func inCulled(b *Box) bool {
	if b.Kind == Text {
		b = b.Parent
	}
	return b != nil && b.Kind == Inline && b.Node != nil && b.Style != nil && b.Pseudo == "" && Culled(b.Node, b.Style)
}
