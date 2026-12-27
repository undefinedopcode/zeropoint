package svg

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Char is one of a <text>'s characters as it's laid out, in the <text>'s
// user space: the element it's in (its place among the document's), the
// character, where its pen starts and ends, its turn in degrees, how far
// it moves the pen, and the box round its cell; not Placed if it has no
// place (it's off the end of its path).
type Char struct {
	Elem          int
	Rune          rune
	Placed        bool
	X, Y, X1, Y1  float64
	Turn, Advance float64
	Box           [4]float64 // x0, y0, x1, y1
	fromCell      icon.Affine
	h0, h1, w     float64
}

// Has says whether (x, y) is in c's cell.
func (c *Char) Has(x, y float64) bool {
	if !c.Placed {
		return false
	}
	p := c.fromCell.Apply(icon.Point{X: x, Y: y})
	return p.X >= 0 && p.X <= c.w && p.Y >= c.h0 && p.Y <= c.h1
}

// Chars are the characters of the document's <text>s, in order, laid out
// in a viewport w by h.
func (d *Doc) Chars(w, h float64) []Char {
	var out []Char
	r := &renderer{d: d, used: map[*node]bool{}, chars: &out, hits: &hits{}, px: 1, vp: [2]float64{w, h}}
	r.children(d.root, icon.Identity, r.inherit(defaultState(), r.props(d.root)))
	return out
}

// listChars is what a renderer with chars does with text laid out.
func (r *renderer) listChars(cs []tchar) {
	for i := range cs {
		c := &cs[i]
		o := Char{Elem: c.from.parent.idx, Rune: c.c, Advance: c.own}
		if g, ok := c.place(); ok {
			w := max(c.own/max(c.k, 1e-6), 0)
			// (the pen's on its line, whatever its baseline is)
			pen := g.Mul(icon.Affine{1, 0, 0, 1, 0, -c.shift()})
			a, b := pen.Apply(icon.Point{}), pen.Apply(icon.Point{X: w})
			o.Placed, o.X, o.Y, o.X1, o.Y1 = true, a.X, a.Y, b.X, b.Y
			if o.Turn = math.Atan2(g[1], g[0]) * 180 / math.Pi; math.Abs(o.Turn) < 1e-9 {
				o.Turn = 0
			}
			o.w, o.h0, o.h1 = w, -c.ascent, c.descent
			o.fromCell = g.Invert()
			o.Box = [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
			for _, p := range [4]icon.Point{{X: 0, Y: o.h0}, {X: w, Y: o.h0}, {X: 0, Y: o.h1}, {X: w, Y: o.h1}} {
				q := g.Apply(p)
				o.Box = union(o.Box, [4]float64{q.X, q.Y, q.X, q.Y})
			}
		}
		*r.chars = append(*r.chars, o)
	}
}
