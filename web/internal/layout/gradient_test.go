package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A repeating gradient whose stops are all in one place is the last's
// colour.
func TestGradientNoPeriod(t *testing.T) {
	red, blue := style.RGB8(255, 0, 0), style.RGB8(0, 0, 255)
	for _, kind := range []string{"linear", "radial", "conic"} {
		g := &style.Gradient{Kind: kind, Repeating: true, Size: "farthest-corner", PosX: style.Pct(50), PosY: style.Pct(50),
			Stops: []style.Stop{{Color: red, Pos: style.Pct(50), HasPos: true}, {Color: blue, Pos: style.Pct(50), HasPos: true}}}
		pix := gradientPixels(g, 10, 10, 10, 10)
		for i := 0; i < len(pix); i += 4 {
			if pix[i] != 0 || pix[i+2] != 255 {
				t.Errorf("%s: pixel %d is %v", kind, i/4, pix[i:i+4])
				break
			}
		}
	}
}

func BenchmarkGradient(b *testing.B) {
	g := &style.Gradient{Kind: "linear", Angle: 1, Stops: []style.Stop{{Color: style.RGB8(255, 0, 0)}, {Color: style.RGB8(0, 255, 0)}, {Color: style.RGB8(0, 0, 255)}}}
	for b.Loop() {
		gradientPixels(g, 400, 300, 400, 300)
	}
}
