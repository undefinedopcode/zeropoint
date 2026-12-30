package text

import (
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

// Synthesized bold and italic: text asked for in a weight or style its
// family has no face for is drawn from the face it has, emboldened or
// slanted (as browsers do, unless font-synthesis says not to). Such a
// run gets its own copy of the face, so its glyphs are kept apart from
// the plain face's; it shapes the same (the font is shared), and its
// advances stay the face's, as Skia's fake bold leaves them.

// Bits of Style.NoSynth: what's not to be synthesized.
const (
	NoSynthWeight uint8 = 1 << iota
	NoSynthStyle
)

// Synthesis kinds (bits).
const (
	synthBold uint8 = 1 << iota
	synthItalic
)

const obliqueSkew = 0.25 // as Skia slants fake italics (about 14°)

type synthKey struct {
	face *font.Face
	kind uint8
}

// synthesized is face, or a copy of it to synthesize what st asks for
// that it hasn't got.
func (s *System) synthesized(face *font.Face, st Style) *font.Face {
	if face == nil {
		return nil
	}
	var kind uint8
	weight, italic := s.aspect(face)
	_, told := s.said[face.Font]
	varied := !told && len(face.Coords()) > 0 && len(s.instances[face.Font]) == 0 // (at an instance we can't read the weight of)
	// (one that's bold or italic itself is left as it is, whatever it was
	// said to be)
	own := face.Describe().Aspect
	if st.NoSynth&NoSynthWeight == 0 && st.Weight >= 600 && weight < 600 && own.Weight < 600 && !varied {
		kind |= synthBold
	}
	if st.NoSynth&NoSynthStyle == 0 && st.Italic && !italic && own.Style == font.StyleNormal {
		kind |= synthItalic
	}
	if kind == 0 {
		return face
	}
	k := synthKey{face, kind}
	if f, ok := s.synth[k]; ok {
		return f
	}
	cp := *face
	if s.synth == nil {
		s.synth, s.synthOf = map[synthKey]*font.Face{}, map[*font.Face]uint8{}
	}
	s.synth[k], s.synthOf[&cp] = &cp, kind
	return &cp
}

// aspect is the weight face draws at and whether it's italic (or
// oblique), counting a variable face's axes.
func (s *System) aspect(face *font.Face) (font.Weight, bool) {
	if d, ok := s.said[face.Font]; ok {
		return d.weight, d.italic // (a page's: as it says)
	}
	a := face.Describe().Aspect
	weight, italic := a.Weight, a.Style != font.StyleNormal
	for _, v := range s.instances[face.Font] {
		switch v.Tag {
		case ot.MustNewTag("wght"):
			weight = font.Weight(v.Value)
		case ot.MustNewTag("ital"):
			italic = italic || v.Value > 0
		case ot.MustNewTag("slnt"):
			italic = italic || v.Value != 0
		}
	}
	return weight, italic
}

// synthesize emboldens or slants a coverage bitmap for a glyph size px.
func synthesize(bm Bitmap, kind uint8, size float32) Bitmap {
	if kind&synthBold != 0 {
		bm = embolden(bm, size)
	}
	if kind&synthItalic != 0 {
		bm = oblique(bm)
	}
	return bm
}

// embolden thickens bm across by about a 24th of the size (a 32nd at
// larger sizes), as Skia does.
func embolden(bm Bitmap, size float32) Bitmap {
	k := float32(1) / 24
	if size > 36 {
		k = 1.0 / 32
	} else if size > 9 {
		k = 1.0/24 + (1.0/32-1.0/24)*(size-9)/27
	}
	str := max(size*k, 0.5)
	n := int(str)
	frac := str - float32(n)
	W := bm.W + n + 1
	out := make([]byte, 4*W*bm.H)
	for y := range bm.H {
		in := bm.Pix[4*bm.W*y : 4*bm.W*(y+1)]
		o := out[4*W*y : 4*W*(y+1)]
		for x := range W {
			for c := range 4 {
				var v float32
				for j := 0; j <= n; j++ {
					if sx := x - j; sx >= 0 && sx < bm.W {
						v = max(v, float32(in[4*sx+c]))
					}
				}
				if sx := x - n - 1; frac > 0 && sx >= 0 && sx < bm.W {
					v = max(v, frac*float32(in[4*sx+c]))
				}
				o[4*x+c] = byte(v + 0.5)
			}
		}
	}
	bm.W, bm.Pix = W, out
	return bm
}

// oblique slants bm to the right, rows above the baseline moving further.
func oblique(bm Bitmap) Bitmap {
	shift := func(y int) float32 { return obliqueSkew * (float32(bm.Top-y) - 0.5) }
	lo := int(math.Floor(float64(shift(bm.H - 1))))
	hi := int(math.Ceil(float64(shift(0))))
	W := bm.W + hi - lo + 1
	out := make([]byte, 4*W*bm.H)
	for y := range bm.H {
		s := shift(y) - float32(lo)
		i := int(s)
		f := s - float32(i)
		in := bm.Pix[4*bm.W*y : 4*bm.W*(y+1)]
		o := out[4*W*y : 4*W*(y+1)]
		for x := range bm.W {
			for c := range 4 {
				v := float32(in[4*x+c])
				o[4*(x+i)+c] = byte(min(255, float32(o[4*(x+i)+c])+(1-f)*v+0.5))
				if x+i+1 < W {
					o[4*(x+i+1)+c] = byte(min(255, float32(o[4*(x+i+1)+c])+f*v+0.5))
				}
			}
		}
	}
	bm.Left += lo
	bm.W, bm.Pix = W, out
	return bm
}
