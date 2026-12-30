package web

import (
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// svgShape shapes an SVG's text in the page's fonts (svg.Doc.Shape): its
// glyphs' outlines.
func (z *Zero) svgShape(s string, f svg.Font) svg.TextRun {
	var r svg.TextRun
	ts := z.viewed.ts
	if ts == nil || f.Size <= 0 {
		return r
	}
	sf := style.Font{Families: f.Families, Size: float32(f.Size), Weight: float32(f.Weight), Style: "normal", Stretch: 100}
	if f.Italic {
		sf.Style = "italic"
	}
	var web func(style.Font, string) string
	if z.cur != nil && z.cur.fonts != nil {
		web = z.cur.fonts.webFont
	}
	st := layout.TextStyle(sf, web)
	st.Exact = true
	met := ts.Metrics(st)
	// (whole ones, as text on lines has)
	r.Ascent, r.Descent = math.Round(float64(met.Ascent)), math.Round(float64(met.Descent))
	r.XHeight = float64(met.XHeight)
	b := ts.Shape(s, st)
	if len(b.Lines) == 0 {
		return r
	}
	ln := b.Lines[0]
	r.Advance = float64(ln.Width)
	r.Glyphs = make([]svg.Glyph, len(ln.Glyphs))
	for i, g := range ln.Glyphs {
		r.Glyphs[i] = svg.Glyph{X: float64(g.X), Y: float64(g.Y), Advance: float64(g.Advance()), Cluster: g.Cluster}
		if out, ok := g.Face.GlyphData(g.ID).(font.GlyphOutline); ok {
			r.Glyphs[i].Segs = appendGlyph(nil, out, float64(st.Size)/float64(g.Face.Upem()), 0, 0, nil)
		}
	}
	return r
}

// appendGlyph adds a glyph's outline, at scale with its origin at gx, gy
// (y down), to segs; see, if not nil, is told each point.
func appendGlyph(segs []icon.Seg, out font.GlyphOutline, scale, gx, gy float64, see func(icon.Point)) []icon.Seg {
	pt := func(p font.SegmentPoint) icon.Point {
		q := icon.Point{X: gx + float64(p.X)*scale, Y: gy - float64(p.Y)*scale}
		if see != nil {
			see(q)
		}
		return q
	}
	var pen icon.Point
	for _, sg := range out.Segments {
		switch sg.Op {
		case ot.SegmentOpMoveTo:
			pen = pt(sg.Args[0])
			segs = append(segs, icon.Seg{Op: icon.MoveTo, P: [3]icon.Point{pen}})
		case ot.SegmentOpLineTo:
			pen = pt(sg.Args[0])
			segs = append(segs, icon.Seg{Op: icon.LineTo, P: [3]icon.Point{pen}})
		case ot.SegmentOpQuadTo:
			q, p := pt(sg.Args[0]), pt(sg.Args[1])
			segs = append(segs, icon.Seg{Op: icon.CubeTo, P: [3]icon.Point{
				{X: pen.X + 2.0/3*(q.X-pen.X), Y: pen.Y + 2.0/3*(q.Y-pen.Y)},
				{X: p.X + 2.0/3*(q.X-p.X), Y: p.Y + 2.0/3*(q.Y-p.Y)}, p}})
			pen = p
		case ot.SegmentOpCubeTo:
			a, b, p := pt(sg.Args[0]), pt(sg.Args[1]), pt(sg.Args[2])
			segs = append(segs, icon.Seg{Op: icon.CubeTo, P: [3]icon.Point{a, b, p}})
			pen = p
		}
	}
	if len(out.Segments) > 0 {
		segs = append(segs, icon.Seg{Op: icon.Close})
	}
	return segs
}
