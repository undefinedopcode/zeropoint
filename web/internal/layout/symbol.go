package layout

import (
	"fmt"
	"math"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// List markers that are drawn, not written: discs, circles, squares and
// disclosure triangles, sized by their font as Chrome's are.

// symbolOf is the shape an item styled s has for its marker: "disc",
// "circle", "square", or the way a disclosure triangle points ("up",
// "down", "left", "right"); "" if it's written.
func symbolOf(s *style.Style) string {
	if s.ListStyleString || s.ListStyle == nil && s.ListStyleType != "square" {
		return ""
	}
	switch t := s.ListStyleType; t {
	case "disc", "circle", "square":
		return t
	case "disclosure-open", "disclosure-closed":
		for _, r := range s.ListStyle.For(s).Marker(1) {
			switch r {
			case '\u25b4':
				return "up"
			case '\u25be':
				return "down"
			case '\u25c2':
				return "left"
			case '\u25b8':
				return "right"
			}
			break
		}
	}
	return ""
}

// symbol is the box of a marker drawn as shape, of an item styled s, the
// marker's own style being ms.
func (b *builder) symbol(shape string, s, ms *style.Style) *Box {
	is := style.Anonymous(ms, style.DisplayInlineBlock)
	return &Box{Kind: Atomic, Style: is, Anonymous: true,
		Replaced: &Replaced{Symbol: shape, Inside: s.ListStylePosition == "inside", Rtl: s.Direction == "rtl"}}
}

// sizeSymbol gives b, a marker's shape, its size and margins, which are of
// its font's: it takes no height of its line.
func (l *Layout) sizeSymbol(b *Box) {
	r, s := b.Replaced, b.Style
	if r.Symbol == brokenIcon {
		return
	}
	var size, up, gap float32 // up is its bottom's height above the baseline
	switch r.Symbol {
	case "disc", "circle", "square":
		a := int(l.metrics(s).a)
		big := a * 2 / 3
		n := (big + 1) / 2
		size = float32(n)
		up = float32(a - 3*(a-big)/2 - n)
		if gap = float32(big) + markerGap - size; r.Inside {
			gap = 1 + s.Font.Size
		}
	default:
		size = s.Font.Size * 0.66
		if gap = markerGap + 1; r.Inside {
			gap = s.Font.Size * 0.4
		}
	}
	at := 1
	if r.Rtl {
		at = 3
	}
	s.Width, s.Height = style.Px(size), style.Px(size)
	s.Margin = [4]style.Length{0: style.Px(-size - up), 2: style.Px(up)}
	for i := range s.Margin {
		if i == at {
			s.Margin[i] = style.Px(gap)
		} else if i != 0 && i != 2 {
			s.Margin[i] = style.Px(0)
		}
	}
}

// symbol paints a marker's shape in x, y, w, h.
func (pt *painter) symbol(b *Box, shape string, x, y, w, h float32) {
	cl := b.Style.Color
	if f := b.Style.FillColor; f != nil {
		cl = *f
	}
	c := zc(cl)
	X, Y := x+pt.dx, y+pt.dy
	switch shape {
	case brokenIcon:
		pt.brokenImage(X, Y, w, h)
	case "disc":
		pt.p.Box(X, Y, w, h, zp.BoxStyle{Fill: c, Radius: [4]float32{w / 2, w / 2, w / 2, w / 2}})
	case "circle":
		pt.p.Box(X, Y, w, h, zp.BoxStyle{Border: c, BorderWidth: 1, Radius: [4]float32{w / 2, w / 2, w / 2, w / 2}})
	case "square":
		pt.p.Rect(X, Y, w, h, c)
	default:
		r := pt.dev(x, y, w, h)
		n := max(1, int(math.Ceil(float64(r.W))))
		src := pt.raster(fmt.Sprintf("triangle|%s|%v|%d", shape, cl, n), n, n, func() []byte { return triangle(shape, cl, n) })
		if src != nil {
			r.W, r.H = float32(n), float32(n)
			pt.t.List.AddImage(render.Image{Rect: r, Src: src, Opacity: pt.t.Opacity})
		}
	}
}

// triangle is a disclosure triangle's pixels, n by n.
func triangle(way string, c style.Color, n int) []byte {
	const fine = 4
	pix := make([]byte, n*n*4)
	for y := range n {
		for x := range n {
			in := 0
			for k := range fine * fine {
				u := (float64(x) + (float64(k%fine)+0.5)/fine) / float64(n)
				v := (float64(y) + (float64(k/fine)+0.5)/fine) / float64(n)
				// Along the way it points, and across it.
				along, across := u, v
				switch way {
				case "left":
					along = 1 - u
				case "down":
					along, across = v-0.07, u
				case "up":
					along, across = 1-v-0.07, u
				}
				if along >= 0 && along <= 0.86*(1-math.Abs(2*across-1)) {
					in++
				}
			}
			p := pix[(y*n+x)*4:]
			p[0], p[1], p[2] = byte(c.R*255+0.5), byte(c.G*255+0.5), byte(c.B*255+0.5)
			p[3] = byte(c.A*255*float32(in)/(fine*fine) + 0.5)
		}
	}
	return pix
}
