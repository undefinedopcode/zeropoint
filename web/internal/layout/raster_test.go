package layout

import (
	"math"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// What's in a scaled box is drawn at the size it's seen at.
func TestRasterScale(t *testing.T) {
	for _, c := range []struct {
		css  string
		size float32 // the red box's width as drawn
		x    float32 // the layer's scale
	}{
		{"transform:scale(2)", 40, 1},
		{"transform:scale(.5)", 10, 1},
		{"transform:rotate(90deg) scale(2)", 40, 0},
		{"transform:rotate(180deg)", 20, -1},
		{"transform:rotate(30deg)", 40, float32(math.Cos(math.Pi/6) / 2)}, // twice, for smooth edges
		{"transform:skewX(45deg)", 20, 1},
		{"transform:perspective(200px) rotateY(20deg)", 20, 0},
		{"transform:scale(1.2);will-change:transform", 30, .8}, // (one of a few sizes)
		{"transform:scale(.7);will-change:transform", 20, .7},
	} {
		p, _ := lay(t, page+`<div style="width:50px;height:50px;`+c.css+`"><div style="width:20px;height:20px;background:rgb(255,0,0)"></div></div>`, 600)
		var l render.List
		p.Paint(canvasx.NewPainter(&l, sys, 600, 400, 1, time.Time{}, false).(*zp.Painter), 0, nil)
		if len(l.Layers) != 1 {
			t.Fatalf("%s: %d layers", c.css, len(l.Layers))
		}
		var w float32
		for _, q := range l.Quads {
			if q.Fill.R == 1 && q.Fill.G == 0 {
				w = q.Rect.W
			}
		}
		y := l.Layers[0]
		if math.Abs(float64(w-c.size)) > .01 || c.x != 0 && math.Abs(float64(y.Transform[0]-c.x)) > .001 {
			t.Errorf("%s: drawn %v wide, in a layer at %v; want %v, %v", c.css, w, y.Transform, c.size, c.x)
		}
		if c.x == 1 && c.css != "transform:skewX(45deg)" && (y.Transform[4] != float32(math.Floor(float64(y.Transform[4]))) || y.Transform[5] != float32(math.Floor(float64(y.Transform[5])))) {
			t.Errorf("%s: its layer isn't at whole pixels: %v", c.css, y.Transform)
		}
	}
}
