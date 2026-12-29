package layout

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// Motion path: where a box's offset-path puts it. A path() and a URL's
// shape are from the box's own corner; the shapes, the boxes and ray()
// are in its containing block.

// keptTrack is a box's path made ready to move along.
type keptTrack struct {
	shape *style.Shape
	in    [4]float32 // the box it's in: its size, and where the shape starts
	zoom  float32
	t     *style.Track
}

// offsetTransforms are b's transforms, with where its path puts it; its
// transform's origin is (ox, oy), in its reference box x, y, w, h, all
// from its border box's corner.
func offsetTransforms(b *Box, ox, oy, x, y, w, h float32) []style.TransformFn {
	o := b.Style.Offset
	if !o.HasPath() {
		return b.Style.Transforms
	}
	px, py, angle := offsetAt(b, o)
	return b.Style.PlaceOffset(px, py, angle, ox, oy, x, y, w, h)
}

func offsetAt(b *Box, o *style.Offset) (x, y, angle float64) {
	zoom := b.Style.EffectiveZoom()
	if o.URL != "" {
		segs := outlineOf(b.Node, o.URL)
		if zoom != 1 {
			for i := range segs {
				for j := range segs[i].P {
					segs[i].P[j].X *= float64(zoom)
					segs[i].P[j].Y *= float64(zoom)
				}
			}
		}
		return o.Moved(style.NewTrack(segs))
	}
	if o.Shape != nil && o.Shape.Kind == "path" {
		return o.Moved(trackOf(b, o.Shape, 0, 0, 0, 0, zoom))
	}
	// The box it's in, from b's corner.
	cb := offsetBlock(b)
	var bx, by, bw, bh float32
	if cb != nil {
		bx, by, bw, bh = clipBox(cb, orBox(o.Box))
		bx, by = bx+cb.X-b.X, by+cb.Y-b.Y
	} else {
		r := b
		for r.Parent != nil {
			r = r.Parent
		}
		bx, by, bw, bh = -b.X, -b.Y, r.port[0], r.port[1]
	}
	// Where it starts, if it doesn't say.
	sx, sy := bw/2, bh/2
	switch o.Position {
	case "auto":
		sx, sy = -bx, -by
	case "at":
		sx, sy = o.At[0].Resolve(bw), o.At[1].Resolve(bh)
	}
	if r := o.Ray; r != nil {
		if r.At != nil {
			sx, sy = r.At.X.Resolve(bw), r.At.Y.Resolve(bh)
		}
		x, y, angle = o.MovedRay(float64(sx), float64(sy), float64(bw), float64(bh), float64(max(b.W, b.H)))
	} else {
		sh := o.Shape
		if sh.Kind == "box" && cb != nil {
			c, ct := cornersOf(cb, bw, bh), contourOf(cb, bw, bh) // (as Chrome has them: whichever box it is)
			t := &style.Shape{Kind: "inset"}
			for i := range 4 {
				t.Corners[0][i].Length, t.Corners[1][i].Length = style.Px(c[i][0]), style.Px(c[i][1])
			}
			if ct != nil {
				x, y, angle = o.Moved(style.NewTrack(ct.outline([4]float32{})))
			} else {
				x, y, angle = o.Moved(makeTrack(t, bw, bh, zoom))
			}
		} else {
			x, y, angle = o.Moved(trackOf(b, sh, bw, bh, sx, sy, zoom))
		}
	}
	return x + float64(bx), y + float64(by), angle
}

func orBox(s string) string {
	if s == "" {
		return "border-box"
	}
	return s
}

// offsetBlock is the box b's path is in: its containing block (nil: the
// viewport).
func offsetBlock(b *Box) *Box {
	if isAbs(b) {
		return containingBlock(b)
	}
	p := parentElement(b)
	for p != nil && p.Kind == Inline {
		p = parentElement(p)
	}
	return p
}

// trackOf is sh to move along, in a w×h box, starting (if it's round, and
// doesn't say where it is) at x, y.
func trackOf(b *Box, sh *style.Shape, w, h, x, y, zoom float32) *style.Track {
	if round := sh.Kind == "circle" || sh.Kind == "ellipse"; !round || sh.HasAt {
		x, y = 0, 0
	}
	in := [4]float32{w, h, x, y}
	if k := b.track; k != nil && k.shape == sh && k.in == in && k.zoom == zoom {
		return k.t
	}
	s := sh
	if (sh.Kind == "circle" || sh.Kind == "ellipse") && !sh.HasAt {
		c := *sh
		c.At.X.Length, c.At.Y.Length = style.Px(x), style.Px(y)
		s = &c
	}
	t := makeTrack(s, w, h, zoom)
	b.track = &keptTrack{sh, in, zoom, t}
	return t
}

func makeTrack(s *style.Shape, w, h, zoom float32) *style.Track {
	segs, _ := icon.ParsePath(s.Path(w, h, float64(zoom)))
	if len(segs) == 0 && (s.Kind == "circle" || s.Kind == "ellipse") { // (a point)
		segs = []icon.Seg{{Op: icon.MoveTo, P: [3]icon.Point{{X: float64(s.At.X.Resolve(w)), Y: float64(s.At.Y.Resolve(h))}}}}
	}
	return style.NewTrack(segs)
}

// outlineOf is the outline of the SVG shape url names in n's document
// (nil: there's none).
func outlineOf(n *dom.Node, url string) []icon.Seg {
	if n == nil || n.Doc() == nil {
		return nil
	}
	id, ok := strings.CutPrefix(url, "#")
	if here := n.Doc().Address; !ok && here != nil { // (in full, but the page's own)
		at, _, _ := strings.Cut(here(), "#")
		id, ok = strings.CutPrefix(url, at+"#")
	}
	if !ok {
		return nil
	}
	e := n.Doc().ByID(id)
	if e == nil || e.Namespace != "svg" {
		return nil
	}
	w, h := 0.0, 0.0
	for p := e.Parent; p != nil; p = p.Parent {
		if p.Namespace == "svg" && p.Tag == "svg" {
			if f := numbersOf(p.AttrNow("viewBox")); len(f) == 4 && f[2] > 0 && f[3] > 0 {
				w, h = f[2], f[3]
			} else if b, _ := p.Box.(*Box); b != nil {
				w, h = float64(b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3]), float64(b.H-b.B[0]-b.B[2]-b.P[0]-b.P[2])
			}
			break
		}
	}
	return svg.Shape(e.Tag, SVGAttrs(e), w, h)
}

// SVGAttrs are an SVG element's attributes, with what a style sheet says
// of its geometry instead.
func SVGAttrs(n *dom.Node) map[string]string {
	m := make(map[string]string, len(n.Attrs))
	for _, a := range n.AttrsNow() {
		if a.NS == "" {
			m[a.Name] = a.Value
		}
	}
	if c := style.Of(n); c != nil && (len(c.SVGOwn) > 0 || c.SVGSized != 0) {
		for _, p := range []string{"x", "y", "width", "height", "cx", "cy", "r", "rx", "ry", "d"} {
			if v, ok := style.SVGDrawn(n, p); ok {
				m[p] = v
			}
		}
	}
	return m
}

// svgMoved is SVGMoved for style.SVGTransform.
func svgMoved(n *dom.Node) func(o *style.Offset) (x, y, angle float64, ok bool) {
	return func(o *style.Offset) (x, y, angle float64, ok bool) { return SVGMoved(n, o) }
}

// SVGMoved is where o puts n, an element in an <svg>, in its user space. (Its
// path is a path()'s or a URL's: others aren't done.)
func SVGMoved(n *dom.Node, o *style.Offset) (x, y, angle float64, ok bool) {
	var segs []icon.Seg
	switch {
	case o.URL != "":
		segs = outlineOf(n, o.URL)
	case o.Shape != nil && o.Shape.Kind == "path":
		segs, _ = icon.ParsePath(o.Shape.Path(0, 0, 1))
	default:
		return 0, 0, 0, false
	}
	x, y, angle = o.Moved(style.NewTrack(segs))
	return x, y, angle, !math.IsNaN(x + y + angle)
}
