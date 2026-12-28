package text

import (
	"math"

	"github.com/go-text/typesetting/font"
	"golang.org/x/image/math/fixed"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Text for what isn't a screen (render.List.Vector): the fonts' glyphs
// where they go, not pixels of them.

// addVec adds gs[i] (as g has it), its origin at x, y and its em size
// pixels. One that's a picture (an emoji) is added as that.
func (s *System) addVec(l *render.List, gs []Glyph, i int, g Glyph, x, y, size, stroke float32, c render.Color, opacity float32) {
	if g.Face == nil || size <= 0 {
		return
	}
	if stroke == 0 {
		if _, ok := g.Face.GlyphData(g.ID).(font.GlyphOutline); !ok {
			if bm, ok := s.bitmap(glyphKey{face: g.Face, id: g.ID, size: fixed.Int26_6(size * 64)}); ok && bm.Color {
				at := render.Rect{X: x + float32(bm.Left), Y: y - float32(bm.Top), W: float32(bm.W), H: float32(bm.H)}
				l.AddImage(render.Image{Rect: at, Src: &render.ImageSource{W: bm.W, H: bm.H, Pix: bm.Pix}, Opacity: opacity})
				c.A = 0 // (its text's there still, unseen)
			}
		}
	}
	kind := s.synthOf[g.Face]
	v := &render.VecGlyph{Face: g.Face, ID: uint32(g.ID), Bold: kind&synthBold != 0, Slant: kind&synthItalic != 0,
		Up: g.turn == turnUp, Squeeze: 1, Stroke: stroke, Text: clusterText(l, gs, i)}
	if g.squeeze > 0 {
		v.Squeeze = float32(g.squeeze) / 1024
	}
	l.AddGlyph(render.Glyph{Rect: render.Rect{X: x, Y: y - size, W: size, H: size}, Color: c, Opacity: opacity, Vec: v})
}

// clusterText is what gs[i] says of the list's text: its cluster's, if
// it's the first glyph of that.
func clusterText(l *render.List, gs []Glyph, i int) string {
	c := gs[i].Cluster
	if l.Text == "" || c < 0 || i > 0 && gs[i-1].Cluster == c {
		return ""
	}
	next := math.MaxInt
	for _, d := range [2]int{-1, 1} { // (the next cluster is on one side or the other)
		for j := i + d; j >= 0 && j < len(gs); j += d {
			if k := gs[j].Cluster; k != c {
				if k > c {
					next = min(next, k)
				}
				break
			}
		}
	}
	a, b := c-l.TextFrom, next-l.TextFrom
	if a < 0 {
		return ""
	}
	n, from, to := 0, -1, len(l.Text)
	for at := range l.Text {
		if n == a {
			from = at
		}
		if n == b {
			to = at
			break
		}
		n++
	}
	if from < 0 || from >= to {
		return ""
	}
	return l.Text[from:to]
}

// SlantBy is how far a glyph slanted for want of an italic leans, and
// BoldBy how much wider one emboldened is drawn, size pixels to the em.
const SlantBy = obliqueSkew

func BoldBy(size float32) float32 {
	k := float32(1) / 24
	if size > 36 {
		k = 1.0 / 32
	} else if size > 9 {
		k = 1.0/24 + (1.0/32-1.0/24)*(size-9)/27
	}
	return size * k
}
