package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A background image with no size of its own but a ratio (an SVG icon
// with only a view box) fits its box at auto, as for contain; with
// neither, it fills it; one length gives the other by the ratio.
func TestBgSizeSizeless(t *testing.T) {
	auto := style.Length{Kind: style.Auto}
	for _, c := range []struct {
		kw     string
		w, h   style.Length
		nw, nh float32
		ratio  float32
		ww, wh float32
	}{
		{"", auto, auto, 0, 0, 1, 29, 29},   // a square icon in a 29×40 button
		{"", auto, auto, 0, 0, 0, 29, 40},   // no ratio: the box
		{"", auto, auto, 0, 0, 2, 29, 14.5}, // 2:1
		{"cover", auto, auto, 0, 0, 1, 40, 40},
		{"", style.Px(10), auto, 0, 0, 2, 10, 5},
		{"", auto, style.Px(10), 0, 0, 2, 20, 10},
		{"", auto, auto, 16, 8, 2, 16, 8}, // a sized image: its own size
		{"", auto, auto, 8, 0, 0, 8, 40},  // a width and no more: the box's height
		{"", auto, auto, 0, 32, 0, 29, 32},
		{"", style.Px(10), auto, 0, 32, 0, 10, 32}, // (its own height, without a ratio)
		{"", auto, style.Px(10), 0, 32, 0, 29, 10},
		{"cover", auto, auto, 8, 0, 0, 29, 40},
	} {
		l := &style.BgLayer{SizeKw: c.kw, SizeW: c.w, SizeH: c.h}
		if w, h := bgSize(l, 29, 40, c.nw, c.nh, c.ratio); w != c.ww || h != c.wh {
			t.Errorf("%+v: %v×%v, want %v×%v", c, w, h, c.ww, c.wh)
		}
	}
}
