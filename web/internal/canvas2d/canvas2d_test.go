package canvas2d

import (
	"math"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

func px(b *Bitmap, x, y int) [4]byte {
	i := 4 * (y*b.W + x)
	return [4]byte{b.Pix[i], b.Pix[i+1], b.Pix[i+2], b.Pix[i+3]}
}

func near(a, b [4]byte, tol int) bool {
	for i := range a {
		if d := int(a[i]) - int(b[i]); d > tol || d < -tol {
			return false
		}
	}
	return true
}

func red() Style { return Style{Color: Color{1, 0, 0, 1}, Text: "#ff0000"} }

func TestFillRectExact(t *testing.T) {
	b := NewBitmap(10, 10)
	c := New(b)
	c.S.Fill = red()
	c.FillRect(2, 3, 4, 5)
	for y := range 10 {
		for x := range 10 {
			want := [4]byte{}
			if x >= 2 && x < 6 && y >= 3 && y < 8 {
				want = [4]byte{255, 0, 0, 255}
			}
			if got := px(b, x, y); got != want {
				t.Fatalf("(%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}
	if b.Dirty.Empty() || b.Dirty.Min.X > 2 || b.Dirty.Max.X < 6 {
		t.Errorf("dirty %v", b.Dirty)
	}
}

func TestHalfPixelCoverage(t *testing.T) {
	b := NewBitmap(4, 1)
	c := New(b)
	c.FillRect(0.5, 0, 1, 1) // half of pixels 0 and 1
	if got := px(b, 0, 0); !near(got, [4]byte{0, 0, 0, 128}, 2) {
		t.Errorf("pixel 0 = %v", got)
	}
	if got := px(b, 1, 0); !near(got, [4]byte{0, 0, 0, 128}, 2) {
		t.Errorf("pixel 1 = %v", got)
	}
}

func TestTransformAndAlpha(t *testing.T) {
	b := NewBitmap(20, 20)
	c := New(b)
	c.S.Fill = red()
	c.Translate(10, 10)
	c.Scale(2, 2)
	c.S.Alpha = 0.5
	c.FillRect(-1, -1, 2, 2) // device 8..12
	if got := px(b, 9, 9); !near(got, [4]byte{128, 0, 0, 128}, 1) {
		t.Errorf("inside = %v", got)
	}
	if got := px(b, 7, 7); got != [4]byte{} {
		t.Errorf("outside = %v", got)
	}
}

func TestSaveRestore(t *testing.T) {
	c := New(NewBitmap(1, 1))
	c.S.Fill = red()
	c.Save()
	c.Translate(5, 5)
	c.S.Line.Dashes = []float64{1, 2}
	c.Save()
	c.S.Line.Dashes[0] = 9
	c.Restore()
	if c.S.Line.Dashes[0] != 1 {
		t.Errorf("the saved dashes changed: %v", c.S.Line.Dashes)
	}
	c.Restore()
	if c.S.M != icon.Identity || len(c.S.Line.Dashes) != 0 || c.S.Fill.Text != "#ff0000" {
		t.Errorf("restored %+v", c.S)
	}
	c.Restore() // nothing to pop
}

func TestArcFill(t *testing.T) {
	b := NewBitmap(40, 40)
	c := New(b)
	c.BeginPath()
	c.Arc(20, 20, 10, 0, 2*math.Pi, false)
	c.Fill(false)
	if px(b, 20, 20)[3] != 255 || px(b, 20, 11)[3] != 255 || px(b, 20, 8)[3] != 0 || px(b, 28, 28)[3] != 0 {
		t.Errorf("circle: centre %v top %v above %v corner %v", px(b, 20, 20), px(b, 20, 11), px(b, 20, 8), px(b, 28, 28))
	}
	// Its area, in coverage, is about πr².
	var sum float64
	for i := 3; i < len(b.Pix); i += 4 {
		sum += float64(b.Pix[i]) / 255
	}
	if math.Abs(sum-math.Pi*100) > 2 {
		t.Errorf("area %.1f, want %.1f", sum, math.Pi*100)
	}
}

func TestStrokeWidth(t *testing.T) {
	b := NewBitmap(20, 20)
	c := New(b)
	c.S.Line.Width = 4
	c.BeginPath()
	c.MoveTo(0, 10)
	c.LineTo(20, 10)
	c.Stroke()
	for _, y := range []int{8, 9, 10, 11} {
		if px(b, 10, y)[3] != 255 {
			t.Errorf("row %d = %v", y, px(b, 10, y))
		}
	}
	if px(b, 10, 7)[3] != 0 || px(b, 10, 12)[3] != 0 {
		t.Errorf("outside the stroke: %v %v", px(b, 10, 7), px(b, 10, 12))
	}
	// A non-uniform scale makes it wider one way only.
	b2 := NewBitmap(40, 40)
	c2 := New(b2)
	c2.Scale(1, 4)
	c2.BeginPath()
	c2.MoveTo(0, 5)
	c2.LineTo(40, 5) // device y 20, width 4
	c2.Stroke()
	if px(b2, 20, 18)[3] != 255 || px(b2, 20, 21)[3] != 255 || px(b2, 20, 17)[3] != 0 {
		t.Errorf("scaled stroke: %v %v %v", px(b2, 20, 18), px(b2, 20, 21), px(b2, 20, 17))
	}
}

func TestDashes(t *testing.T) {
	b := NewBitmap(20, 4)
	c := New(b)
	c.S.Line.Width = 2
	c.S.Line.Dashes = []float64{4, 4}
	c.BeginPath()
	c.MoveTo(0, 2)
	c.LineTo(20, 2)
	c.Stroke()
	if px(b, 2, 2)[3] != 255 || px(b, 6, 2)[3] != 0 || px(b, 10, 2)[3] != 255 {
		t.Errorf("dashes: %v %v %v", px(b, 2, 2), px(b, 6, 2), px(b, 10, 2))
	}
}

func TestEvenOdd(t *testing.T) {
	b := NewBitmap(10, 10)
	c := New(b)
	c.BeginPath()
	c.Rect(0, 0, 10, 10)
	c.Rect(3, 3, 4, 4)
	c.Fill(true)
	if px(b, 5, 5)[3] != 0 || px(b, 1, 1)[3] != 255 {
		t.Errorf("evenodd: %v %v", px(b, 5, 5), px(b, 1, 1))
	}
	c.Fill(false)
	if px(b, 5, 5)[3] != 255 {
		t.Errorf("nonzero: %v", px(b, 5, 5))
	}
}

func TestCompositeOps(t *testing.T) {
	setup := func() (*Bitmap, *Context) {
		b := NewBitmap(10, 1)
		c := New(b)
		c.S.Fill = red()
		c.FillRect(0, 0, 5, 1) // red on the left half
		c.S.Fill = Style{Color: Color{0, 0, 1, 1}}
		return b, c
	}
	for _, tc := range []struct {
		op          string
		left, right [4]byte // at x=2 (red under) and x=7 (nothing under), filling 2..8
		outside     [4]byte // at x=0 (red, outside the shape)
	}{
		{"source-over", [4]byte{0, 0, 255, 255}, [4]byte{0, 0, 255, 255}, [4]byte{255, 0, 0, 255}},
		{"destination-over", [4]byte{255, 0, 0, 255}, [4]byte{0, 0, 255, 255}, [4]byte{255, 0, 0, 255}},
		{"source-in", [4]byte{0, 0, 255, 255}, [4]byte{}, [4]byte{}},
		{"source-out", [4]byte{}, [4]byte{0, 0, 255, 255}, [4]byte{}},
		{"destination-out", [4]byte{}, [4]byte{}, [4]byte{255, 0, 0, 255}},
		{"destination-in", [4]byte{255, 0, 0, 255}, [4]byte{}, [4]byte{}},
		{"copy", [4]byte{0, 0, 255, 255}, [4]byte{0, 0, 255, 255}, [4]byte{}},
		{"xor", [4]byte{}, [4]byte{0, 0, 255, 255}, [4]byte{255, 0, 0, 255}},
		{"lighter", [4]byte{255, 0, 255, 255}, [4]byte{0, 0, 255, 255}, [4]byte{255, 0, 0, 255}},
	} {
		b, c := setup()
		c.S.Op = Ops[tc.op]
		c.FillRect(2, 0, 6, 1)
		if px(b, 2, 0) != tc.left || px(b, 7, 0) != tc.right || px(b, 0, 0) != tc.outside {
			t.Errorf("%s: %v %v %v, want %v %v %v", tc.op, px(b, 2, 0), px(b, 7, 0), px(b, 0, 0), tc.left, tc.right, tc.outside)
		}
	}
}

func TestClipAndClear(t *testing.T) {
	b := NewBitmap(10, 10)
	c := New(b)
	c.S.Fill = red()
	c.FillRect(0, 0, 10, 10)
	c.Save()
	c.BeginPath()
	c.Rect(0, 0, 5, 10)
	c.Clip(false)
	c.ClearRect(0, 0, 10, 10)
	c.Restore()
	if px(b, 2, 2)[3] != 0 || px(b, 7, 2)[3] != 255 {
		t.Errorf("clipped clear: %v %v", px(b, 2, 2), px(b, 7, 2))
	}
	c.ClearRect(0, 0, 10, 10)
	if px(b, 7, 2)[3] != 0 {
		t.Errorf("clear after restore: %v", px(b, 7, 2))
	}
}

func TestGradients(t *testing.T) {
	b := NewBitmap(100, 1)
	c := New(b)
	g := &Gradient{Kind: Linear, X0: 0, X1: 100}
	g.AddStop(Stop{Offset: 0, R: 1, A: 1})
	g.AddStop(Stop{Offset: 1, B: 1, A: 1})
	c.S.Fill = Style{Grad: g}
	c.FillRect(0, 0, 100, 1)
	if got := px(b, 0, 0); !near(got, [4]byte{254, 0, 1, 255}, 2) {
		t.Errorf("start %v", got)
	}
	if got := px(b, 50, 0); !near(got, [4]byte{126, 0, 129, 255}, 2) {
		t.Errorf("middle %v", got)
	}
	// Radial: inside the inner circle is the first stop, outside the
	// outer one the last.
	b2 := NewBitmap(40, 40)
	c2 := New(b2)
	r := &Gradient{Kind: Radial, X0: 20, Y0: 20, R0: 5, X1: 20, Y1: 20, R1: 15}
	r.AddStop(Stop{Offset: 0, R: 1, A: 1})
	r.AddStop(Stop{Offset: 1, G: 1, A: 1})
	c2.S.Fill = Style{Grad: r}
	c2.FillRect(0, 0, 40, 40)
	if got := px(b2, 20, 20); got != [4]byte{255, 0, 0, 255} {
		t.Errorf("radial centre %v", got)
	}
	if got := px(b2, 0, 0); got != [4]byte{0, 255, 0, 255} {
		t.Errorf("radial corner %v", got)
	}
	if got := px(b2, 30, 20); !near(got, [4]byte{115, 140, 0, 255}, 3) { // centre 10.5 out: t = 0.55
		t.Errorf("radial halfway %v", got)
	}
}

func TestDrawImage(t *testing.T) {
	src := Image{W: 2, H: 2, Pix: []byte{255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 255}}
	b := NewBitmap(8, 8)
	c := New(b)
	c.S.Smoothing = false
	c.DrawImage(src, 0, 0, 2, 2, 0, 0, 8, 8)
	for _, tc := range []struct {
		x, y int
		want [4]byte
	}{{1, 1, [4]byte{255, 0, 0, 255}}, {6, 1, [4]byte{0, 255, 0, 255}}, {1, 6, [4]byte{0, 0, 255, 255}}, {6, 6, [4]byte{255, 255, 255, 255}}} {
		if got := px(b, tc.x, tc.y); got != tc.want {
			t.Errorf("(%d,%d) = %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
	// A source rectangle past the image draws only the part that's there.
	b2 := NewBitmap(8, 8)
	c2 := New(b2)
	c2.DrawImage(src, 1, 1, 2, 2, 0, 0, 8, 8) // only (1,1): white, into 0..4
	if px(b2, 2, 2) != [4]byte{255, 255, 255, 255} || px(b2, 6, 6)[3] != 0 {
		t.Errorf("clipped source: %v %v", px(b2, 2, 2), px(b2, 6, 6))
	}
}

func TestGetPut(t *testing.T) {
	b := NewBitmap(4, 4)
	data := make([]byte, 4*4*4)
	for i := 0; i < len(data); i += 4 {
		data[i], data[i+1], data[i+2], data[i+3] = 200, 100, 50, 128
	}
	b.Put(data, 4, 4, 0, 0, 0, 0, 4, 4)
	got := b.Get(0, 0, 4, 4)
	if !near([4]byte(got[:4]), [4]byte{200, 100, 50, 128}, 2) {
		t.Errorf("round trip %v", got[:4])
	}
	if out := b.Get(-2, -2, 1, 1); out[3] != 0 {
		t.Errorf("outside %v", out)
	}
	b.Put(data, 4, 4, 2, 2, 1, 1, 2, 2) // (1..3) of the source to (3..5): one pixel lands
	if b.Dirty.Empty() {
		t.Error("not dirty")
	}
}

func TestArcTo(t *testing.T) {
	b := NewBitmap(30, 30)
	c := New(b)
	c.S.Line.Width = 2
	c.BeginPath()
	c.MoveTo(0, 5)
	c.ArcTo(25, 5, 25, 30, 10) // a rounded corner at (25, 5)
	c.LineTo(25, 30)
	c.Stroke()
	// The corner itself is cut; the arc passes near (25-10+10cos45, 15-10sin45).
	if px(b, 24, 5)[3] != 0 {
		t.Errorf("corner drawn: %v", px(b, 24, 5))
	}
	if px(b, 22, 8)[3] == 0 {
		t.Errorf("arc missing: %v", px(b, 22, 8))
	}
	if px(b, 10, 5)[3] == 0 || px(b, 25, 20)[3] == 0 {
		t.Errorf("lines missing: %v %v", px(b, 10, 5), px(b, 25, 20))
	}
}

func TestPointInPath(t *testing.T) {
	c := New(NewBitmap(10, 10))
	c.Translate(5, 0)
	c.BeginPath()
	c.Rect(0, 0, 3, 3)
	if !c.IsPointInPath(nil, false, 6, 1, false) || c.IsPointInPath(nil, false, 1, 1, false) {
		t.Error("isPointInPath")
	}
	c.S.Line.Width = 2
	if !c.IsPointInStroke(nil, false, 5, 1.5) || c.IsPointInStroke(nil, false, 6.5, 1.5) {
		t.Error("isPointInStroke")
	}
}

func TestRoundRect(t *testing.T) {
	b := NewBitmap(20, 20)
	c := New(b)
	c.BeginPath()
	c.RoundRect(0, 0, 20, 20, [4][2]float64{{8, 8}, {8, 8}, {8, 8}, {8, 8}})
	c.Fill(false)
	if px(b, 0, 0)[3] != 0 || px(b, 10, 0)[3] != 255 || px(b, 10, 10)[3] != 255 {
		t.Errorf("roundRect: %v %v %v", px(b, 0, 0), px(b, 10, 0), px(b, 10, 10))
	}
}

// The rasteriser's cost is the shape's, not the canvas's.
func TestFillCost(t *testing.T) {
	b := NewBitmap(1000, 1000)
	c := New(b)
	c.S.Fill = red()
	start := time.Now()
	for i := range 10000 {
		c.FillRect(float64(i%990), float64(i/10%990), 10, 10)
	}
	el := time.Since(start)
	t.Logf("10k 10×10 fillRects: %v", el)
	limit := 2 * time.Second // generous: race builds and loaded machines
	if el > limit {
		t.Errorf("10k fillRects took %v", el)
	}
}

func BenchmarkFillRect(bm *testing.B) {
	b := NewBitmap(1000, 1000)
	c := New(b)
	c.S.Fill = red()
	for i := 0; i < bm.N; i++ {
		c.FillRect(float64(i%990), 10, 10, 10)
	}
}

func BenchmarkPathFill(bm *testing.B) {
	b := NewBitmap(1000, 1000)
	c := New(b)
	for i := 0; i < bm.N; i++ {
		c.BeginPath()
		c.MoveTo(100, 100)
		for j := range 100 {
			c.LineTo(100+float64(j)*8, 100+float64((j*37)%300))
		}
		c.Fill(false)
	}
}
