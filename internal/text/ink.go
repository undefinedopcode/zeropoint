package text

import (
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

// Ink: where a glyph's outline crosses a horizontal band (an underline's),
// for underlines that skip the ink of descenders (text-decoration-skip-ink).

// inkKey is a glyph of a face.
type inkKey struct {
	face *font.Face
	id   font.GID
}

// inkEdges are a glyph's outline as straight edges, in font units (y up):
// x0 y0 x1 y1 each.
type inkEdges []float32

// edgesOf is glyph id's outline flattened (nil for one that has none, or
// isn't an outline: its extents box stands for it then).
func edgesOf(face *font.Face, id font.GID) inkEdges {
	o, ok := face.GlyphDataOutline(id)
	if !ok {
		if ext, ok := face.GlyphExtents(id); ok && ext.Width != 0 && ext.Height != 0 {
			x0, x1, y0, y1 := ext.XBearing, ext.XBearing+ext.Width, ext.YBearing, ext.YBearing+ext.Height
			return inkEdges{x0, y0, x1, y0, x1, y0, x1, y1, x1, y1, x0, y1, x0, y1, x0, y0}
		}
		return inkEdges{}
	}
	var e inkEdges
	var cur, start ot.SegmentPoint
	line := func(p ot.SegmentPoint) {
		e = append(e, cur.X, cur.Y, p.X, p.Y)
		cur = p
	}
	for _, s := range o.Segments {
		switch s.Op {
		case ot.SegmentOpMoveTo:
			if cur != start {
				line(start)
			}
			cur, start = s.Args[0], s.Args[0]
		case ot.SegmentOpLineTo:
			line(s.Args[0])
		case ot.SegmentOpQuadTo:
			p0, c, p1 := cur, s.Args[0], s.Args[1]
			for i := 1; i <= 8; i++ {
				t := float32(i) / 8
				u := 1 - t
				line(ot.SegmentPoint{X: u*u*p0.X + 2*u*t*c.X + t*t*p1.X, Y: u*u*p0.Y + 2*u*t*c.Y + t*t*p1.Y})
			}
		case ot.SegmentOpCubeTo:
			p0, c0, c1, p1 := cur, s.Args[0], s.Args[1], s.Args[2]
			for i := 1; i <= 12; i++ {
				t := float32(i) / 12
				u := 1 - t
				line(ot.SegmentPoint{X: u*u*u*p0.X + 3*u*u*t*c0.X + 3*u*t*t*c1.X + t*t*t*p1.X,
					Y: u*u*u*p0.Y + 3*u*u*t*c0.Y + 3*u*t*t*c1.Y + t*t*t*p1.Y})
			}
		}
	}
	if cur != start {
		line(start)
	}
	return e
}

// Ink is where glyph g's ink crosses the band from top to bottom (in
// pixels below its baseline, y down), across, relative to the glyph's X:
// false if it doesn't.
func (s *System) Ink(g Glyph, top, bottom float32) (x0, x1 float32, ok bool) {
	if g.Face == nil || g.turn == turnUp {
		return 0, 0, false
	}
	if g.turn == turnSide {
		top, bottom = top-g.Y, bottom-g.Y // (its baseline's off the line's)
	}
	s.mu.Lock()
	e, have := s.inks[inkKey{g.Face, g.ID}]
	if !have {
		e = edgesOf(g.Face, g.ID)
		if s.inks == nil || len(s.inks) > 20000 {
			s.inks = map[inkKey]inkEdges{}
		}
		s.inks[inkKey{g.Face, g.ID}] = e
	}
	s.mu.Unlock()
	upem := float32(g.Face.Upem())
	if upem == 0 || len(e) == 0 {
		return 0, 0, false
	}
	k := float32(g.size) / 64 / upem
	// The band in font units, y up.
	lo, hi := -bottom/k, -top/k
	x0, x1 = 1e9, -1e9
	for i := 0; i+3 < len(e); i += 4 {
		ax, ay, bx, by := e[i], e[i+1], e[i+2], e[i+3]
		if ay > by {
			ax, ay, bx, by = bx, by, ax, ay
		}
		if by < lo || ay > hi {
			continue
		}
		// The part of the edge in the band.
		for _, y := range [2]float32{max(ay, lo), min(by, hi)} {
			x := ax
			if by != ay {
				x = ax + (bx-ax)*(y-ay)/(by-ay)
			}
			x0, x1 = min(x0, x), max(x1, x)
		}
	}
	if x0 > x1 {
		return 0, 0, false
	}
	return x0 * k, x1 * k, true
}

// InkBox is the box round glyph g's ink, in whole pixels: from its X and
// its baseline, y down (false if it has none).
func (s *System) InkBox(g Glyph) (x0, y0, x1, y1 float32, ok bool) {
	if g.Face == nil || g.turn == turnUp {
		return 0, 0, 0, 0, false
	}
	s.mu.Lock() // (a face keeps what it's asked)
	defer s.mu.Unlock()
	return inkBox(g.Face, g.ID, float32(g.size)/64)
}

func inkBox(f *font.Face, g font.GID, size float32) (x0, y0, x1, y1 float32, ok bool) {
	if f.Upem() == 0 {
		return 0, 0, 0, 0, false
	}
	ext, ok := f.GlyphExtents(g)
	if !ok || ext.Width == 0 || ext.Height == 0 {
		return 0, 0, 0, 0, false
	}
	k := size / float32(f.Upem())
	floor := func(v float32) float32 { return float32(math.Floor(float64(v) + 0.02)) }
	ceil := func(v float32) float32 { return float32(math.Ceil(float64(v) - 0.02)) }
	top := -ext.YBearing * k
	return floor(ext.XBearing * k), floor(top), ceil((ext.XBearing + ext.Width) * k), ceil(top - ext.Height*k), true
}
