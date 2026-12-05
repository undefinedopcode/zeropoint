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
		has    bool
		nw, nh float32
		ratio  float32
		ww, wh float32
	}{
		{"", auto, auto, false, 300, 300, 1, 29, 29},   // a square icon in a 29×40 button
		{"", auto, auto, false, 300, 150, 0, 29, 40},   // no ratio: the box
		{"", auto, auto, false, 300, 150, 2, 29, 14.5}, // 2:1
		{"cover", auto, auto, false, 300, 300, 1, 40, 40},
		{"", style.Px(10), auto, false, 300, 300, 2, 10, 5},
		{"", auto, style.Px(10), false, 300, 300, 2, 20, 10},
		{"", auto, auto, true, 16, 8, 0, 16, 8}, // a sized image: its own size
	} {
		l := &style.BgLayer{SizeKw: c.kw, SizeW: c.w, SizeH: c.h}
		if w, h := bgSize(l, 29, 40, c.nw, c.nh, c.has, c.ratio); w != c.ww || h != c.wh {
			t.Errorf("%+v: %v×%v, want %v×%v", c, w, h, c.ww, c.wh)
		}
	}
}
