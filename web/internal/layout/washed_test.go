package layout

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A selection's colour over an image, against Chrome's: blue shows it
// through (51, 51, 255 on white), a half clear one is as it is.
func TestWashed(t *testing.T) {
	on := func(c style.Color) (r, g, b float64) {
		f := func(v float32) float64 { return math.Round(float64(255 * (v*c.A + 1 - c.A))) }
		return f(c.R), f(c.G), f(c.B)
	}
	if r, g, b := on(washed(style.Color{B: 1, A: 1})); r != 51 || g != 51 || b != 255 {
		t.Error("blue:", r, g, b)
	}
	if r, g, b := on(washed(style.Color{R: .2, G: .4, B: .8, A: 1})); r != 51 || g != 102 || b != 204 {
		t.Error("a colour light enough looks the same on white:", r, g, b)
	}
	if c := (style.Color{B: 1, A: .5}); washed(c) != c {
		t.Error("half clear:", washed(c))
	}
}
