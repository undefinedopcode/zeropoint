package layout

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

func painted(pg *Page, scale, sy float32) *render.List {
	var l render.List
	pg.Paint(canvasx.NewPainter(&l, sys, 400, 300, scale, time.Time{}, false).(*zp.Painter), sy, nil)
	return &l
}

// Boxes are drawn on whole device pixels, those that touch still do, and
// what a transform moves them by isn't rounded.
func TestPixelSnap(t *testing.T) {
	for _, c := range []struct {
		style      string
		scale      float32
		x, y, w, h float32
	}{
		{"left:90.5px;top:10px;width:60px;height:40px", 1, 91, 10, 60, 40},
		{"left:90.3px;top:10.7px;width:60.4px;height:40px", 1, 90, 11, 61, 40},
		{"left:90.5px;top:10px;width:60px;height:40px", 2, 181, 20, 120, 80},
		{"left:90.5px;top:10px;width:60px;height:.3px", 1, 91, 10, 60, 1},
		{"left:90px;top:10px;width:60px;height:40px;transform:translate(.5px,.25px)", 1, 90.5, 10.25, 60, 40},
		{"left:90.5px;top:10px;width:60px;height:40px;transform:translate(.5px,0)", 1, 91.5, 10, 60, 40},
	} {
		p, _ := lay(t, `<!doctype html><body><div style="position:absolute;background:#f00;`+c.style+`"></div>`, 400)
		ok := false
		var got []render.Rect
		for _, q := range painted(p, c.scale, 0).Quads {
			got = append(got, q.Rect)
			ok = ok || near2(q.Rect.X, c.x) && near2(q.Rect.Y, c.y) && near2(q.Rect.W, c.w) && near2(q.Rect.H, c.h)
		}
		if !ok {
			t.Errorf("%s at %g: %v, want %v %v %v %v", c.style, c.scale, got, c.x, c.y, c.w, c.h)
		}
	}
}

func near2(a, b float32) bool { return a-b < 0.01 && b-a < 0.01 }

// Text that's faded, or that moves apart, has no subpixels' colours, nor
// have blurred shadows.
func TestGrayText(t *testing.T) {
	for _, c := range []struct {
		style string
		gray  bool
	}{
		{"", false}, {"position:relative;z-index:1", false}, {"transform:translate(3px,0)", false},
		{"opacity:.5", true}, {"will-change:transform", true}, {"transform:translateZ(0)", true}, {"filter:grayscale(1)", true},
	} {
		p, _ := lay(t, `<!doctype html><body><div style="`+c.style+`">x</div>y`, 400)
		l := painted(p, 1, 0)
		if len(l.Glyphs) != 2 {
			t.Fatalf("%q: %d glyphs", c.style, len(l.Glyphs))
		}
		gray := 0
		for _, g := range l.Glyphs {
			if g.Gray {
				gray++
			}
		}
		if want := map[bool]int{true: 1}[c.gray]; gray != want {
			t.Errorf("%q: %d grey glyphs, want %d", c.style, gray, want)
		}
	}
	p, _ := lay(t, `<!doctype html><body style="text-shadow:1px 1px 2px red">x`, 400)
	if l := painted(p, 1, 0); len(l.Glyphs) != 2 || !l.Glyphs[0].Gray || l.Glyphs[1].Gray {
		t.Errorf("a blurred shadow: %+v", l.Glyphs)
	}
}
