package web

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// Hit testing in the page's <svg>s (zeropoint). An <svg> is one box in
// the layout, drawn as one picture: what's in it at a point is asked of
// the picture's document (svg.Doc.At), whose elements are the <svg>'s in
// the same order, and each one's pointer-events says whether it's a
// target there.

// hitSVG is layout.Page.HitSVG.
func (z *Zero) hitSVG(b *layout.Box, u string, x, y, w, h float32) []*dom.Node {
	iw, ih := int(math.Ceil(float64(w))), int(math.Ceil(float64(h)))
	if iw <= 0 || ih <= 0 {
		return nil
	}
	z.mu.Lock()
	im := z.images[u]
	if im == nil {
		im = z.newImage(u)
	}
	im.used = z.frames0
	var ts []svg.Target
	if im.svg != nil {
		ts = im.svg.At(iw, ih, float64(x)*float64(iw)/float64(w), float64(y)*float64(ih)/float64(h))
	}
	z.mu.Unlock()
	if len(ts) == 0 {
		return nil
	}
	want := map[int]*dom.Node{}
	for _, t := range ts {
		want[t.Elem] = nil
	}
	i, left := 0, len(want)
	b.Node.Walk(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode {
			return left > 0
		}
		if _, ok := want[i]; ok {
			want[i] = n
			left--
		}
		i++
		return left > 0
	})
	var out []*dom.Node
	for k := len(ts) - 1; k >= 0; k-- {
		t := ts[k]
		// (another's: what an <svg> elsewhere has, or the page's changed)
		if n := want[t.Elem]; n != nil && n.Tag == t.Name && svgTarget(n, t) {
			out = append(out, n)
		}
	}
	return out
}

// svgTarget says whether n's pointer-events make it a target where t
// says it is.
func svgTarget(n *dom.Node, t svg.Target) bool {
	pe := ""
	if c := style.Of(n); c != nil {
		pe = strings.ToLower(c.PointerEvents)
	}
	fill, stroke := t.InFill, t.InStroke
	switch pe {
	case "none":
		return false
	case "all", "bounding-box":
	case "fill":
		stroke = false
	case "stroke":
		fill = false
	case "painted":
		fill, stroke = fill && t.Filled, stroke && t.Stroked
	case "visible":
		return t.Visible && (fill || stroke)
	case "visiblefill":
		return t.Visible && fill
	case "visiblestroke":
		return t.Visible && stroke
	default: // auto, visiblePainted
		return t.Visible && (fill && t.Filled || stroke && t.Stroked)
	}
	return fill || stroke
}
