package icon

import (
	"math"
	"testing"
)

func alphaAt(c *Canvas, x, y int) float32 { return c.Pix[4*(y*c.W+x)+3] }

func TestCanvasFillClipStroke(t *testing.T) {
	red := Paint{Color: RGBA{R: 1, A: 1}}
	c := NewCanvas(20, 20)
	c.Fill(RectPath(2, 2, 10, 10, 0, 0), Identity, false, red)
	if a := alphaAt(c, 5, 5); a != 1 {
		t.Errorf("inside a filled square: %v", a)
	}
	if a := alphaAt(c, 15, 15); a != 0 {
		t.Errorf("outside it: %v", a)
	}
	// Clipped to the left half: only that is drawn.
	c = NewCanvas(20, 20)
	c.PushClip(RectPath(0, 0, 10, 20, 0, 0), Identity, false)
	c.Fill(RectPath(0, 0, 20, 20, 0, 0), Identity, false, red)
	c.PopClip()
	if alphaAt(c, 5, 10) != 1 || alphaAt(c, 15, 10) != 0 {
		t.Errorf("clip: %v %v", alphaAt(c, 5, 10), alphaAt(c, 15, 10))
	}
	// Half a pixel's edge is half covered.
	c = NewCanvas(4, 4)
	c.Fill(RectPath(0, 0, 1.5, 4, 0, 0), Identity, false, red)
	if a := alphaAt(c, 1, 1); math.Abs(float64(a)-0.5) > 0.07 {
		t.Errorf("edge coverage: %v", a)
	}
	// A dashed line: on, off, on.
	c = NewCanvas(30, 4)
	line := []Seg{{Op: MoveTo, P: [3]Point{{0, 2}}}, {Op: LineTo, P: [3]Point{{30, 2}}}}
	c.Stroke(line, Identity, StrokeStyle{Width: 2, Dashes: []float64{10, 5}}, red)
	if alphaAt(c, 5, 2) != 1 || alphaAt(c, 12, 2) != 0 || alphaAt(c, 20, 2) != 1 {
		t.Errorf("dashes: %v %v %v", alphaAt(c, 5, 2), alphaAt(c, 12, 2), alphaAt(c, 20, 2))
	}
	// A closed stroke has no NaNs from its closing segment.
	c = NewCanvas(20, 20)
	c.Stroke(RectPath(4, 4, 10, 10, 3, 3), Identity, StrokeStyle{Width: 2, Join: JoinRound}, red)
	for _, v := range c.Pix {
		if v != v {
			t.Fatal("NaN in a stroked rounded rectangle")
		}
	}
	if alphaAt(c, 9, 4) < 0.9 || alphaAt(c, 9, 9) != 0 {
		t.Errorf("stroke: edge %v middle %v", alphaAt(c, 9, 4), alphaAt(c, 9, 9))
	}
}
