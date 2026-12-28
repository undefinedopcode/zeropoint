package layout

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// A backdrop-filter's box that's turned, masked or in something turned has
// what's behind it copied through the layers that show it, and no
// further than what it fades, filters or clips with.
func TestBackdropLayers(t *testing.T) {
	in := func(outer, own string) string {
		return `<div style="` + outer + `"><div style="width:50px;height:50px;` + own + `;backdrop-filter:blur(4px)"></div></div>`
	}
	for _, c := range []struct {
		src    string
		plain  bool // drawn as a Backdrop, not by copying
		behind int
		blur   float32
		seen   bool // through the layer it's in
	}{
		{in("", ""), true, 0, 0, false},
		{in("", "transform:translate(5px)"), true, 0, 0, false},
		{in("", "transform:scale(2)"), false, 2, 8, false},
		{in("", "mask:linear-gradient(#000,#0000)"), false, 2, 4, false},
		{in("", "filter:blur(2px)"), false, 3, 4, false},
		{in("", "filter:invert(1)"), false, 3, 4, false},
		{in("transform:rotate(9deg)", ""), false, 2, 8, true}, // (drawn at twice its size)
		{in("transform:rotate(9deg);opacity:.5", ""), true, 0, 0, false},
		{in("will-change:opacity", ""), true, 0, 0, false},
	} {
		p, _ := lay(t, page+c.src, 600)
		var l render.List
		p.Paint(canvasx.NewPainter(&l, sys, 600, 400, 1, time.Time{}, false).(*zp.Painter), 0, nil)
		if got := len(l.Backdrops) > 0; got != c.plain {
			t.Errorf("%s: a plain backdrop: %v, want %v", c.src, got, c.plain)
		}
		behind, blur, seen := 0, float32(0), false
		for _, y := range l.Layers {
			if y.Behind > 0 {
				behind, blur = y.Behind, y.Blur
			}
			seen = seen || y.Through && y.Opacity == 1 && c.behind > 0 && y.Transform != [6]float32{} && y.Rect.W > 0 && y.Mask == nil
		}
		if behind != c.behind || blur < c.blur-.01 || blur > c.blur+.01 || c.seen && !seen {
			t.Errorf("%s: %d out, blurred %v, seen through %v; want %d, %v, %v", c.src, behind, blur, seen, c.behind, c.blur, c.seen)
		}
	}
}
