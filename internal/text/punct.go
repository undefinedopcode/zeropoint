package text

import (
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

// Fullwidth punctuation: an ideograph wide, its ink in half of that. Lines
// set next to each other's marks closer (text-spacing-trim) if their font
// is made for it.

// InkSide is where in its em a fullwidth mark's ink is.
type InkSide uint8

const (
	InkNone  InkSide = iota // its font isn't made for half widths, or it isn't fullwidth
	InkLeft                 // in the left half
	InkRight                // in the right half
	InkMiddle
)

// Side is where g's ink is, if g is as wide as its font's em and the font
// has half-width positions for its marks (halt).
func (s *System) Side(g Glyph) InkSide {
	if g.Face == nil || g.size == 0 {
		return InkNone
	}
	s.mu.Lock()
	halt, ok := s.halts[g.Face.Font]
	if !ok {
		for _, f := range g.Face.Font.GPOS.Features {
			halt = halt || f.Tag == tagHalt
		}
		if s.halts == nil {
			s.halts = map[*font.Font]bool{}
		}
		s.halts[g.Face.Font] = halt
	}
	s.mu.Unlock()
	if em := f26(g.size); !halt || g.adv < em*0.99 || g.adv > em*1.01 {
		return InkNone
	}
	ext, ok := g.Face.GlyphExtents(g.ID)
	if !ok {
		return InkNone
	}
	half := float32(g.Face.Upem()) / 2
	if g.turn == turnUp {
		// (along the line is down the glyph)
		from := g.in/f26(g.size)*2*half - ext.YBearing
		switch to := from - ext.Height; {
		case to <= half:
			return InkLeft
		case from >= half:
			return InkRight
		}
		return InkMiddle
	}
	switch {
	case ext.XBearing+ext.Width <= half:
		return InkLeft
	case ext.XBearing >= half:
		return InkRight
	}
	return InkMiddle
}

var tagHalt = ot.MustNewTag("halt")
