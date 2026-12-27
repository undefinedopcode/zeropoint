package text

import (
	"math"
	"sort"
	"unicode"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// Vertical lines. They're shaped, laid out and drawn as horizontal ones are,
// for what they're in to be turned a quarter clockwise: x runs down the line
// and y to its left. In them Latin lies on its side and Chinese stands
// upright, drawn turned the other way. Their baseline is the central one:
// halfway between their fonts' ascents and descents.

// Vert is how a Style's characters stand in a vertical line.
type Vert uint8

const (
	VertNone    Vert = iota // the text isn't in one (or all of it's turned, on its own baseline)
	VertMixed               // each as its script does
	VertUpright             // all upright
)

// Glyph turns.
const (
	turnNone uint8 = iota
	turnSide       // on its side, in a vertical line
	turnUp         // upright in one
)

// Upright says whether g stands upright in a vertical line.
func (g Glyph) Upright() bool { return g.turn == turnUp }

// standsUp says whether r stands upright among others (UAX #50).
func standsUp(r rune) bool {
	if r < uprights[0][0] {
		return false
	}
	i := sort.Search(len(uprights), func(i int) bool { return uprights[i][1] >= r })
	return i < len(uprights) && uprights[i][0] <= r
}

// stand splits runs where how their characters stand changes: those that
// stand upright are to be shaped down the page.
func stand(runs []shaping.Input, para []rune, v Vert) []shaping.Input {
	out := make([]shaping.Input, 0, len(runs)+4)
	for _, run := range runs {
		up := func(i int) bool { return v == VertUpright || standsUp(para[i]) }
		add := func(a, b int, up bool) {
			r := run
			r.RunStart, r.RunEnd = a, b
			if up {
				r.Direction = di.DirectionTTB
				r.Direction.SetSideways(false)
			}
			out = append(out, r)
		}
		a := run.RunStart
		if a >= run.RunEnd {
			out = append(out, run)
			continue
		}
		was := up(a)
		for i := a + 1; i < run.RunEnd; i++ {
			// (what joins on to a character stands as it does)
			if unicode.In(para[i], unicode.M, unicode.Cf) || para[i-1] == 0x200d {
				continue
			}
			if is := up(i); is != was {
				add(a, i, was)
				a, was = i, is
			}
		}
		add(a, run.RunEnd, was)
	}
	return out
}

// upright says whether run is shaped down the page.
func upright(run shaping.Input) bool {
	return run.Direction.IsVertical() && !run.Direction.IsSideways()
}

// centre is how far the middle of face's text is above its baseline.
func (s *System) centre(face *font.Face, size float32) float32 {
	a, d, _ := s.FaceBox(face, size)
	return float32(math.Round(float64(a))-math.Round(float64(d))) / 2
}

// layDown makes o, shaped down the page, a run along a line that's to be
// turned: glyphs' offsets are from the line's centre.
func (s *System) layDown(o *shaping.Output) {
	size := f26(o.Size)
	fx := func(v float32) fixed.Int26_6 { return fixed.Int26_6(math.Round(float64(v) * 64)) }
	own := o.Face.Font.HasVerticalMetrics()
	a, d, _ := s.FaceBox(o.Face, size)
	a, d = float32(math.Round(float64(a))), float32(math.Round(float64(d)))
	var sum fixed.Int26_6
	for i := range o.Glyphs {
		g := &o.Glyphs[i]
		adv, x, y := -g.YAdvance, g.XOffset, g.YOffset
		if !own && adv != 0 {
			// (a font that says nothing of vertical lines: its line's
			// height each, as browsers round it)
			adv = fx(a + d)
			y = fx(-a)
		}
		g.XAdvance, g.YAdvance, g.Advance = adv, 0, adv
		g.XOffset, g.YOffset = -y, x
		sum += adv
	}
	half := fx((a + d) / 2)
	o.LineBounds = shaping.Bounds{Ascent: half, Descent: -half}
	o.Direction = di.DirectionLTR
	o.Advance = sum
}

// turned is bm a quarter anticlockwise.
func turned(bm Bitmap) Bitmap {
	out := bm
	out.W, out.H = bm.H, bm.W
	out.Pix = make([]byte, len(bm.Pix))
	for v := range bm.H {
		for u := range bm.W {
			copy(out.Pix[((bm.W-1-u)*bm.H+v)*4:][:4], bm.Pix[(v*bm.W+u)*4:][:4])
		}
	}
	// (its origin's still the glyph's: what was above it is before it,
	// and what was after it above)
	out.Left, out.Top = -bm.Top, bm.Left+bm.W
	return out
}

// spot is where a glyph at px along its line and y down is drawn: the
// whole pixels its bitmap is placed from, and the quarter pixel it's
// rasterized at.
func spot(turn uint8, px, y, gy float32) (ix int, oy float32, sub uint8) {
	along := float64(px)
	if turn == turnUp {
		along = -float64(y + gy) // across the page, once it's turned
	}
	i := math.Floor(along)
	q := int(math.Round((along - i) * subpixelSteps))
	if q == subpixelSteps {
		i, q = i+1, 0
	}
	switch turn {
	case turnUp:
		return int(math.Round(float64(px))), float32(-i), uint8(q)
	case turnSide:
		return int(i), float32(math.Round(float64(y + gy))), uint8(q)
	}
	return int(i), float32(math.Round(math.Round(float64(y)) + float64(gy))), uint8(q)
}
