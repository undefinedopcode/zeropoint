//go:build !darwin

package freetype

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
)

// A font that came with a page has no file for FreeType: it's drawn in Go,
// and looks the same.
func TestFallbackMatches(t *testing.T) {
	out, err := exec.Command("fc-match", "-f", "%{file}", "sans:fontformat=TrueType:variable=false").Output()
	file := strings.TrimSpace(string(out))
	if err != nil || !strings.HasSuffix(file, ".ttf") {
		t.Skip("no font to try: ", file, err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Skip(err)
	}
	face, err := font.ParseTTF(bytes.NewReader(b))
	if err != nil {
		t.Skip(err)
	}
	for _, order := range []int{OrderRGB, OrderBGR} {
		for _, filter := range []int{0, 1, 2} {
			r, err := New(Settings{Antialias: true, Order: order, LCDFilter: filter}, ModeSystem)
			if err != nil {
				t.Fatal(err)
			}
			v := &text.VectorRasterizer{LCD: r.LCD()}
			worst, sum, n := 0, 0, 0
			for _, c := range "Rossmiai0e" {
				id, _ := face.NominalGlyph(c)
				for _, sub := range []float32{0, 0.25, 0.75} {
					q := text.GlyphRequest{Face: face, Location: fontscan.Location{File: file}, ID: id, Size: 15, SubX: sub}
					a, ok1 := r.Rasterize(q)
					b, ok2 := v.Rasterize(q)
					if !ok1 || !ok2 {
						t.Fatal("not drawn")
					}
					at := func(m text.Bitmap, x, y, ch int) int {
						x, y = x-m.Left, m.Top-y
						if x < 0 || y < 0 || x >= m.W || y >= m.H {
							return 0
						}
						return int(m.Pix[(y*m.W+x)*4+ch])
					}
					for y := -5; y < 18; y++ {
						for x := -3; x < 20; x++ {
							for ch := range 4 {
								d := at(a, x, y, ch) - at(b, x, y, ch)
								d = max(d, -d)
								worst = max(worst, d)
								if at(a, x, y, ch) > 0 {
									sum, n = sum+d, n+1
								}
							}
						}
					}
				}
			}
			t.Logf("order %d filter %d: worst %d, mean %.2f", order, filter, worst, float64(sum)/float64(n))
			if worst > 32 || sum > n*4 {
				t.Errorf("order %d filter %d: they differ by up to %d", order, filter, worst)
			}
			r.Close()
		}
	}
}
