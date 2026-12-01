//go:build !darwin

package freetype

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

var white = render.Color{R: 1, G: 1, B: 1, A: 1}

func TestSystemSettings(t *testing.T) {
	t.Logf("fontconfig: %+v", SystemSettings())
}

func TestRasterize(t *testing.T) {
	for _, mode := range []Mode{ModeGray, ModeLCD} {
		r, err := New(SystemSettings(), mode)
		if err != nil {
			t.Fatal(err)
		}
		s := text.New(512, r)
		b := s.Shape("Hello", text.Style{Size: 15})
		// Drawing goes through the rasterizer; check the atlas got ink and,
		// in LCD mode, color fringes (channels that differ).
		var l render.List
		s.Draw(&l, b, 0, 0, white, 1)
		if len(l.Glyphs) != 5 {
			t.Fatalf("mode %v: %d glyphs drawn", mode, len(l.Glyphs))
		}
		ink, fringe := 0, false
		for i := 0; i < len(s.Atlas.Pix); i += 4 {
			p := s.Atlas.Pix[i : i+4]
			ink += int(p[3])
			fringe = fringe || p[0] != p[1] || p[1] != p[2]
		}
		if ink == 0 {
			t.Fatalf("mode %v: no ink", mode)
		}
		if fringe != (mode == ModeLCD) || r.Subpixel() != (mode == ModeLCD) {
			t.Fatalf("mode %v: fringes %v, subpixel %v", mode, fringe, r.Subpixel())
		}
		r.Close()
	}
}
