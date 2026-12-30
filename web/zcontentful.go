package web

// What Paint Timing looks for in a page laid out: the text and images in
// view, and the biggest of them.

import (
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// contentfulPuts is how many times in a row contentful puts off looking
// at a page that's to be laid out afresh: it's looked at after
// the layout that's coming, not laid out for this.
const contentfulPuts = 5

// contentful is the biggest thing in view that has content, and the area
// of it that shows (first: the first there is). later says the page is
// about to be laid out again: ask then.
func (e *scriptEnv) contentful(first bool) (best *dom.Node, area float32, later bool) {
	z := e.z
	if e.d == nil || e.d != z.cur || z.page == nil {
		return nil, 0, true
	}
	if z.holdsPicture() {
		e.frameHeld = true
		return nil, 0, false // (not shown yet: renderFreed)
	}
	if z.due(e.d, z.viewed)&dueOther != 0 && e.contentPuts < contentfulPuts {
		e.contentPuts++
		return nil, 0, true
	}
	e.contentPuts = 0
	z.scriptLayout()
	if z.page == nil {
		return nil, 0, true
	}
	view := z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h)
	w, h := z.viewed.w, z.viewed.h
	var walk func(n *dom.Node) bool
	walk = func(n *dom.Node) bool {
		for c := n.FirstChild; c != nil; c = c.Next {
			if c.Type != dom.ElementNode {
				continue
			}
			s := style.Of(c)
			if s == nil || s.Display.Kind == style.DisplayNone || s.Opacity <= 0 {
				continue // (nor does anything in it show)
			}
			if s.Visibility == "visible" && e.hasContent(c, s) {
				if r, ok := view.Rect(c); ok && r[2] > 0 && r[3] > 0 {
					a := max(0, min(r[0]+r[2], w)-max(r[0], 0)) * max(0, min(r[1]+r[3], h)-max(r[1], 0))
					if a > area {
						best, area = c, a
						if first {
							return false
						}
					}
				}
			}
			if !walk(c) {
				return false
			}
		}
		return true
	}
	if body := e.d.dom.Body(); body != nil {
		walk(body)
	}
	return best, area, false
}

// hasContent says whether n is an image that's loaded, a video with a
// poster, an <svg>, a canvas, a field with something in it, or has text of
// its own or a background image.
func (e *scriptEnv) hasContent(n *dom.Node, s *style.Computed) bool {
	switch {
	case n.Is(atom.Img):
		if _, loading := e.imgLoads[n]; loading {
			return false
		}
		w, _ := e.imgNatural(n)
		return w > 0
	case n.Is(atom.Video):
		return n.Attr("poster") != ""
	case n.Is(atom.Canvas), isSVGTag(n, "svg"):
		return true
	case n.Is(atom.Script), n.Is(atom.Style), n.Is(atom.Noscript), n.Is(atom.Template), n.Is(atom.Title):
		return false
	case n.Is(atom.Input), n.Is(atom.Textarea):
		return n.Attr("placeholder") != "" || e.fieldValue(n) != ""
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type == dom.TextNode && strings.TrimSpace(c.Data) != "" {
			return true
		}
	}
	for _, l := range s.Background.Layers {
		if l.Image.URL != "" {
			return true
		}
	}
	return false
}
