package layout

import (
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// clip-path: what's not a plain rectangle is a mask. The box is drawn into a
// layer that's composited through the shape's coverage, drawn (and kept)
// at device pixels as a mask over the part of the view the shape covers.

// maxShapeMask is how large (a side, device pixels) a shape's mask gets;
// a bigger one is cut to the view round it.
const maxShapeMask = 8192

// clipBox is clip-path's reference box of b, from its border box's top
// left.
func clipBox(b *Box, which string) (x, y, w, h float32) {
	switch which {
	case "margin-box":
		return -b.M[3], -b.M[0], b.W + b.M[1] + b.M[3], b.H + b.M[0] + b.M[2]
	case "fill-box":
		which = "content-box"
	}
	return edgeBox(b, 0, 0, b.W, b.H, which)
}

// clipRect is b's clip-path as a rectangle (from its border box's top left)
// with corners of radius r, if it's one.
func clipRect(b *Box) (x, y, w, h, r float32, ok bool) {
	s := b.Style.ClipShape
	if s == nil {
		return
	}
	bx, by, bw, bh := clipBox(b, s.Box)
	switch s.Kind {
	case "box":
		c := cornersOf(b, b.W, b.H)
		return bx, by, bw, bh, 0, c.zero()
	case "inset":
		way, _ := turnedShape(b) // (vertical-lr's is turned over by now)
		if way != 0 {
			bw, bh = bh, bw
		}
		for a := range 2 {
			base := [2]float32{bw, bh}[a]
			for i, c := range s.Corners[a] {
				v := max(0, c.Resolve(base))
				if a+i > 0 && v != r {
					return
				}
				r = v
			}
		}
		x, y = s.Sides[3].Resolve(bw), s.Sides[0].Resolve(bh)
		w = max(0, bw-s.Sides[1].Resolve(bw)-x)
		h = max(0, bh-s.Sides[2].Resolve(bh)-y)
		if way != 0 {
			x0, y0 := unturned(way, false, x, y, bw, bh)
			x1, y1 := unturned(way, false, x+w, y+h, bw, bh)
			x, y, w, h = min(x0, x1), min(y0, y1), h, w
		}
		x, y = bx+x, by+y
		if r > 0 && 2*r > min(w, h) {
			r = min(w, h) / 2
		}
		return x, y, w, h, r, true
	}
	return
}

// cssClip is clip: rect(), from b's border box's top left.
func cssClip(b *Box) (x, y, w, h float32, ok bool) {
	c := b.Style.ClipRect
	if c == nil {
		return
	}
	at := func(l style.Length, auto float32) float32 {
		if l.IsAuto() {
			return auto
		}
		return l.Resolve(0)
	}
	x, y = at(c[3], 0), at(c[0], 0)
	if way, _ := turnedIn(b); way != 0 && b.vstyle != nil { // (it's of the box as it's seen)
		w, h = max(0, at(c[1], b.H)-x), max(0, at(c[2], b.W)-y)
		if way < 0 {
			return b.W - y - h, x, h, w, true
		}
		return y, b.H - x - w, h, w, true
	}
	return x, y, max(0, at(c[1], b.W)-x), max(0, at(c[2], b.H)-y), true
}

// clipOutline is b's clip-path, from its border box's top left (nothing in
// it: nil).
func clipOutline(b *Box) ([]icon.Seg, bool) {
	s := b.Style.ClipShape
	bx, by, bw, bh := clipBox(b, s.Box)
	if ct := contourOf(b, b.W, b.H); ct != nil && s.Kind == "box" {
		return polygon(cutTo(ct.round([4]float32{by, b.W - bx - bw, b.H - by - bh, bx}), float64(bx), float64(by), float64(bx+bw), float64(by+bh))), false
	}
	if s.Kind == "box" {
		c := cornersOf(b, b.W, b.H)
		if s.Box == "margin-box" {
			c = c.inset(-b.M[0], -b.M[1], -b.M[2], -b.M[3])
		} else {
			c = edgeCorners(b, c, strings.Replace(s.Box, "fill-box", "content-box", 1))
		}
		s = &style.Shape{Kind: "inset"}
		for i := range 4 {
			s.Corners[0][i].Length, s.Corners[1][i].Length = style.Px(c[i][0]), style.Px(c[i][1])
		}
	}
	way, _ := turnedShape(b)             // (vertical-lr's is turned over by now)
	if b.Style.ClipShape.Kind == "box" { // (its corners are turned already)
		way = 0
	}
	if way != 0 {
		bw, bh = bh, bw
	}
	segs, err := icon.ParsePath(s.Path(bw, bh, float64(b.Style.EffectiveZoom())))
	if err != nil {
		return nil, false
	}
	for i := range segs {
		for j, p := range segs[i].P {
			px, py := unturned(way, false, float32(p.X), float32(p.Y), bw, bh)
			segs[i].P[j] = icon.Point{X: float64(bx + px), Y: float64(by + py)}
		}
	}
	return segs, s.EvenOdd
}

// ClipAround is the rectangle round b's clip-path, where it shows (ok false:
// it hasn't one, or not a shape's).
func (v *View) ClipAround(b *Box) (r [4]float32, ok bool) {
	if b.Style == nil || b.Style.ClipShape == nil || b.Kind == Inline {
		return r, false
	}
	x, y, w, h, _, ok := clipRect(b)
	if !ok {
		segs, _ := clipOutline(b)
		x0, y0, x1, y1 := float32(0), float32(0), float32(0), float32(0)
		first := true
		for _, s := range segs {
			for _, p := range s.P {
				px, py := float32(p.X), float32(p.Y)
				if first {
					x0, y0, x1, y1, first = px, py, px, py, false
				}
				x0, y0, x1, y1 = min(x0, px), min(y0, py), max(x1, px), max(y1, py)
			}
		}
		x, y, w, h = x0, y0, x1-x0, y1-y0
	}
	return v.pt.where(b, false, b.Y).rect(b.X+x, b.Y+y, w, h), true
}

// clippedOff says whether b's clip-path or clip cuts off (x, y), from its
// border box's top left.
func clippedOff(b *Box, x, y float32) bool {
	in := func(cx, cy, cw, ch, r float32) bool {
		if x < cx || y < cy || x >= cx+cw || y >= cy+ch {
			return false
		}
		c := [2]float32{r, r}
		return corners{c, c, c, c}.has(x-cx, y-cy, cw, ch)
	}
	if cx, cy, cw, ch, ok := cssClip(b); ok && !in(cx, cy, cw, ch, 0) {
		return true
	}
	if b.Style.ClipShape == nil {
		cl, _ := svgClip(b)
		z := float64(b.Style.EffectiveZoom())
		return cl != nil && !cl.Has(float64(x)/z, float64(y)/z)
	}
	if cx, cy, cw, ch, r, ok := clipRect(b); ok {
		return !in(cx, cy, cw, ch, r)
	}
	segs, even := clipOutline(b)
	return !icon.Inside(icon.FillPolygons(segs, icon.Affine{1, 0, 0, 1, 0, 0}), float64(x), float64(y), even)
}

// shapeMask is the mask for b's clip-path, its border box's top left at
// ox, oy device pixels at scale k; ok false if it covers nothing (then
// nothing of b shows).
func (pt *painter) shapeMask(b *Box, ox, oy, k float32) (im render.Image, ok bool) {
	cl, clKey := svgClip(b)
	var segs []icon.Seg
	evenOdd := false
	if cl == nil {
		segs, evenOdd = clipOutline(b)
	}
	return pt.maskOf(b, cl, clKey, segs, evenOdd, ox, oy, k)
}

// cutMask is shapeMask for a polygon in the document.
func (pt *painter) cutMask(b *Box, ps [][2]float64, ox, oy, k float32) (render.Image, bool) {
	var segs []icon.Seg
	for i, p := range ps {
		s := icon.Seg{Op: icon.LineTo}
		if i == 0 {
			s.Op = icon.MoveTo
		}
		s.P[0] = icon.Point{X: p[0] - float64(b.X), Y: p[1] - float64(b.Y)}
		segs = append(segs, s)
	}
	return pt.maskOf(b, nil, "", append(segs, icon.Seg{Op: icon.Close}), false, ox, oy, k)
}

func (pt *painter) maskOf(b *Box, cl *svg.Clip, clKey string, segs []icon.Seg, evenOdd bool, ox, oy, k float32) (im render.Image, ok bool) {
	for i := range segs {
		for j, p := range segs[i].P {
			segs[i].P[j] = icon.Point{X: float64(ox) + p.X*float64(k), Y: float64(oy) + p.Y*float64(k)}
		}
	}
	// The pixels it covers, within the view and a screen round it.
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range segs {
		n := 1
		if s.Op == icon.CubeTo {
			n = 3
		} else if s.Op == icon.Close {
			n = 0
		}
		for _, p := range s.P[:n] {
			x0, y0, x1, y1 = math.Min(x0, p.X), math.Min(y0, p.Y), math.Max(x1, p.X), math.Max(y1, p.Y)
		}
	}
	z := float64(k * b.Style.EffectiveZoom())
	cm := icon.Affine{z, 0, 0, z, float64(ox), float64(oy)}
	if cl != nil {
		c, ok := cl.Box(cm)
		if !ok {
			return im, false
		}
		x0, y0, x1, y1 = c[0], c[1], c[2], c[3]
	}
	t := pt.t
	vx0, vy0 := float64(t.X-pt.vw*k), float64(t.Y-pt.vh*k)
	vx1, vy1 := vx0+float64(3*pt.vw*k), vy0+float64(3*pt.vh*k)
	x0, y0 = math.Floor(math.Max(x0, vx0)), math.Floor(math.Max(y0, vy0))
	x1, y1 = math.Ceil(math.Min(x1, vx1)), math.Ceil(math.Min(y1, vy1))
	W, H := int(x1-x0), int(y1-y0)
	if W <= 0 || H <= 0 {
		return im, false
	}
	W, H = min(W, maxShapeMask), min(H, maxShapeMask)
	var key strings.Builder
	fmt.Fprintf(&key, "clip %v %dx%d", evenOdd, W, H)
	for _, s := range segs {
		fmt.Fprintf(&key, " %d", s.Op)
		for _, p := range s.P {
			fmt.Fprintf(&key, " %.2f,%.2f", p.X-x0, p.Y-y0)
		}
	}
	if cl != nil {
		fmt.Fprintf(&key, " %.2f,%.2f %.4f %s", float64(ox)-x0, float64(oy)-y0, z, clKey)
	}
	src := pt.raster(key.String(), W, H, func() []byte {
		c := icon.NewCanvas(W, H)
		var cov []float32
		if by := (icon.Affine{1, 0, 0, 1, -x0, -y0}); cl != nil {
			cov = cl.Cover(c, by.Mul(cm))
		} else {
			cov = c.Mask()
			c.CoverageInto(cov, segs, by, evenOdd)
		}
		pix := make([]byte, 4*W*H)
		for i, v := range cov {
			a := byte(min(1, max(0, v))*255 + 0.5)
			pix[4*i], pix[4*i+1], pix[4*i+2], pix[4*i+3] = a, a, a, a
		}
		return pix
	})
	if src == nil {
		return im, false
	}
	return render.Image{Rect: render.Rect{X: float32(x0), Y: float32(y0), W: float32(W), H: float32(H)}, Src: src, Opacity: 1, Clip: render.NoClip}, true
}

// svgClip is the <clipPath> b's clip-path names, as it clips b (in CSS
// pixels, before zoom), and it as text; nil if there's none.
func svgClip(b *Box) (*svg.Clip, string) {
	if b.Style.ClipShape != nil || len(b.Style.ClipPath) == 0 || b.Node == nil {
		return nil, ""
	}
	id := clipRef(b.Node)
	doc := b.Node.Doc()
	if id == "" || doc == nil {
		return nil, ""
	}
	var sb strings.Builder
	sb.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">`)
	seen := map[string]bool{}
	var add func(id string)
	add = func(id string) {
		n := doc.ByID(id)
		if n == nil || seen[id] || n.Namespace != "svg" {
			return
		}
		seen[id] = true
		sb.WriteString(n.XML(nil))
		n.Walk(func(e *dom.Node) bool { // (what it's itself of)
			if e.Type != dom.ElementNode {
				return true
			}
			if r := clipRef(e); r != "" {
				add(r)
			}
			if e.Tag == "use" {
				for _, k := range []string{"href", "xlink:href"} {
					if h, ok := attrOK(e, k); ok && strings.HasPrefix(h, "#") {
						add(h[1:])
					}
				}
			}
			return true
		})
	}
	add(id)
	if len(seen) == 0 {
		return nil, ""
	}
	sb.WriteString("</svg>")
	z := float64(b.Style.EffectiveZoom())
	w, h := float64(b.W)/z, float64(b.H)/z
	key := fmt.Sprintf("%s %g %g %s", id, w, h, sb.String())
	clipDocs.Lock()
	defer clipDocs.Unlock()
	cl, ok := clipDocs.of[key]
	if !ok {
		if d, err := svg.Parse([]byte(sb.String())); err == nil {
			cl = d.ClipOf(id, w, h)
		}
		if clipDocs.of == nil || len(clipDocs.of) >= 64 {
			clipDocs.of = map[string]*svg.Clip{}
		}
		clipDocs.of[key] = cl
	}
	return cl, key
}

// clipDocs are the last <clipPath>s worked out.
var clipDocs struct {
	sync.Mutex
	of map[string]*svg.Clip
}
