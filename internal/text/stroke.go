package text

import (
	"image"
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"golang.org/x/image/vector"
)

// Stroked text (-webkit-text-stroke): glyphs' outlines, drawn as lines of
// a width centred on them, kept in the atlas as the glyphs themselves are.

// strokeRasterizer draws them, in grayscale.
type strokeRasterizer struct {
	r       *vector.Rasterizer
	scratch []byte
}

// outlinePath is glyph id's outline in pixels (y down), slanted if it's a
// synthesized italic.
func outlinePath(face *font.Face, id font.GID, size, dx float32, kind uint8) []icon.Seg {
	o, ok := face.GlyphDataOutline(id)
	if !ok {
		return nil
	}
	k := size / float32(face.Upem())
	pt := func(p ot.SegmentPoint) icon.Point {
		x, y := p.X*k+dx, -p.Y*k
		if kind&synthItalic != 0 {
			x -= y * obliqueSkew
		}
		return icon.Point{X: float64(x), Y: float64(y)}
	}
	var out []icon.Seg
	var cur icon.Point
	for _, s := range o.Segments {
		switch s.Op {
		case ot.SegmentOpMoveTo:
			if len(out) > 0 {
				out = append(out, icon.Seg{Op: icon.Close})
			}
			out = append(out, icon.Seg{Op: icon.MoveTo, P: [3]icon.Point{pt(s.Args[0])}})
		case ot.SegmentOpLineTo:
			out = append(out, icon.Seg{Op: icon.LineTo, P: [3]icon.Point{pt(s.Args[0])}})
		case ot.SegmentOpQuadTo:
			a, c, b := cur, pt(s.Args[0]), pt(s.Args[1])
			at := func(p icon.Point) icon.Point { return icon.Point{X: p.X + (c.X-p.X)*2/3, Y: p.Y + (c.Y-p.Y)*2/3} }
			out = append(out, icon.Seg{Op: icon.CubeTo, P: [3]icon.Point{at(a), at(b), b}})
		case ot.SegmentOpCubeTo:
			out = append(out, icon.Seg{Op: icon.CubeTo, P: [3]icon.Point{pt(s.Args[0]), pt(s.Args[1]), pt(s.Args[2])}})
		}
		cur = pt(s.ArgsSlice()[len(s.ArgsSlice())-1])
	}
	if len(out) > 0 {
		out = append(out, icon.Seg{Op: icon.Close})
	}
	return out
}

func (v *strokeRasterizer) rasterize(face *font.Face, id font.GID, size, dx, width float32, kind uint8) (Bitmap, bool) {
	if kind&synthBold != 0 {
		width += size / 28 // (as much thicker as its glyphs are made)
	}
	polys := icon.StrokePolygons(outlinePath(face, id, size, dx, kind), icon.Affine{1, 0, 0, 1, 0, 0},
		icon.StrokeStyle{Width: float64(width), MiterLimit: 4})
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range polys {
		for _, q := range p {
			x0, x1, y0, y1 = min(x0, q.X), max(x1, q.X), min(y0, q.Y), max(y1, q.Y)
		}
	}
	left, top := math.Floor(x0), math.Floor(y0)
	w, h := int(math.Ceil(x1)-left), int(math.Ceil(y1)-top)
	if len(polys) == 0 || w <= 0 || h <= 0 || w > 1<<13 || h > 1<<13 {
		return Bitmap{}, false
	}
	if v.r == nil {
		v.r = vector.NewRasterizer(w, h)
	}
	v.r.Reset(w, h)
	for _, p := range polys {
		for i, q := range p {
			x, y := float32(q.X-left), float32(q.Y-top)
			if i == 0 {
				v.r.MoveTo(x, y)
			} else {
				v.r.LineTo(x, y)
			}
		}
		v.r.ClosePath()
	}
	if cap(v.scratch) < w*h {
		v.scratch = make([]byte, w*h)
	}
	dst := &image.Alpha{Pix: v.scratch[:w*h], Stride: w, Rect: image.Rect(0, 0, w, h)}
	clear(dst.Pix)
	v.r.Draw(dst, dst.Rect, image.Opaque, image.Point{})
	return Bitmap{W: w, H: h, Left: int(left), Top: -int(top), Pix: GrayToRGBA(dst.Pix, nil)}, true
}
