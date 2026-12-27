package text

import (
	"math"
	"strings"
)

// combinable are the features for narrow forms, widest first.
var combinable = []string{"hwid", "twid", "qwid"}

// Combine shapes str as one character of a vertical line, an em each way,
// across the page in it (CSS's text-combine-upright: 平成31年's 31): in
// narrower forms, if its font has them, or squeezed if it's more than a
// tenth wider than that.
func (s *System) Combine(str string, st Style) *Line {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Vert = VertNone
	runes := []rune(str)
	text := strings.Trim(str, " ")
	if text == "" {
		return nil
	}
	lead := len([]rune(str)) - len([]rune(strings.TrimLeft(str, " ")))
	shape := func(st Style) *Line { return s.shapeWrap(text, st, Wrap{}).Lines[0] }
	from, most := shape(st), st.Size*1.1
	for _, f := range combinable {
		if from.Width <= most {
			break
		}
		narrow := st
		narrow.Features = strings.TrimPrefix(st.Features+","+f+" 1", ",")
		if l := shape(narrow); l.Width < from.Width {
			from = l
		}
	}
	squeeze := float32(1)
	if from.Width > most {
		squeeze = most / from.Width
	}
	a, d := float32(math.Round(float64(from.Ascent))), float32(math.Round(float64(from.Descent)))
	l := &Line{Width: st.Size, Ascent: (a + d) / 2, Descent: (a + d) / 2, Runes: len(runes), size: from.size,
		rtl: make([]bool, len(runes)), carets: make([]float32, len(runes)+1)}
	for i := lead + 1; i < len(l.carets); i++ {
		l.carets[i] = st.Size
	}
	along := st.Size/2 + (a-d)/2 // where their baseline is
	for _, g := range from.Glyphs {
		across := (g.X - from.Width/2) * squeeze
		g.Cluster += lead
		g.X, g.Y = along+g.Y, -across
		g.pen, g.adv, g.in, g.turn = 0, 0, along, turnUp
		if squeeze < 1 {
			g.squeeze = uint16(squeeze * 1024)
		}
		l.Glyphs = append(l.Glyphs, g)
	}
	return l
}

// squeezed is bm made k/1024 as wide.
func squeezed(bm Bitmap, k uint16) Bitmap {
	f := float64(k) / 1024
	x0 := float64(bm.Left) * f
	left := math.Floor(x0)
	out := bm
	out.Left = int(left)
	out.W = max(1, int(math.Ceil(x0+float64(bm.W)*f-left)))
	out.Pix = make([]byte, out.W*bm.H*4)
	for x := range out.W {
		// What of bm this column covers.
		a := max(0, (left+float64(x)-x0)/f)
		b := min(float64(bm.W), (left+float64(x)+1-x0)/f)
		for y := range bm.H {
			var sum [4]float64
			for i := int(a); float64(i) < b; i++ {
				w := (min(b, float64(i+1)) - max(a, float64(i))) * f
				for c := range 4 {
					sum[c] += w * float64(bm.Pix[(y*bm.W+i)*4+c])
				}
			}
			for c := range 4 {
				out.Pix[(y*out.W+x)*4+c] = byte(min(255, sum[c]+0.5))
			}
		}
	}
	return out
}
