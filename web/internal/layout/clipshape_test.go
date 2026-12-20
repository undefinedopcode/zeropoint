package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A clip shape's mask covers the shape, at device pixels: a polygon's
// cut corner, an ellipse's middle and not its corners.
func TestShapeMask(t *testing.T) {
	pt := &painter{t: canvasx.Target{Scale: 2}, pg: &Page{}, vw: 400, vh: 300}
	b := &Box{X: 10, Y: 5, W: 100, H: 50}
	at := func(cs *style.ClipShape, x, y int) byte {
		im, ok := pt.shapeMask(cs, b, 20, 10, 2)
		if !ok {
			t.Fatalf("%s: no mask", cs.Kind)
		}
		x0, y0 := int(im.Rect.X), int(im.Rect.Y)
		return im.Src.Pix[4*((y-y0)*im.Src.W+(x-x0))+3]
	}
	px := func(v float32) style.Length { return style.Length{Px: v} }
	poly := &style.ClipShape{Kind: "polygon", Points: [][2]style.Length{{px(0), px(0)}, {style.Pct(100), px(0)},
		{style.Pct(100), px(30)}, {px(80), style.Pct(100)}, {px(0), style.Pct(100)}}}
	// (device pixels: the box from 20,10, 200×100)
	if v := at(poly, 60, 60); v != 255 {
		t.Errorf("polygon's middle: %d", v)
	}
	if v := at(poly, 216, 106); v != 0 {
		t.Errorf("polygon's cut corner: %d", v)
	}
	ell := &style.ClipShape{Kind: "ellipse", At: [2]style.Length{style.Pct(50), style.Pct(50)}, Side: [2]string{"closest-side", "closest-side"}}
	if v := at(ell, 120, 60); v != 255 {
		t.Errorf("ellipse's middle: %d", v)
	}
	if v := at(ell, 25, 15); v != 0 {
		t.Errorf("ellipse's corner: %d", v)
	}
}
