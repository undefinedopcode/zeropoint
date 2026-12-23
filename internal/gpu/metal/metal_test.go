//go:build darwin

package metal

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// A list draws: a quad, a layer composited at half opacity, a blurred
// backdrop; and reads back top down, as RGBA.
func TestDraw(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err) // no Metal device (a VM without a GPU)
	}
	r.SetSurface(newLayer())
	var l render.List
	l.AddQuad(render.Quad{Rect: render.Rect{X: 0, Y: 0, W: 20, H: 20}, Fill: render.Color{R: 1, A: 1}, Opacity: 1})
	ly := l.BeginLayer(render.Rect{X: 20, W: 20, H: 20})
	l.AddQuad(render.Quad{Rect: render.Rect{X: 20, Y: 0, W: 20, H: 20}, Fill: render.Color{B: 1, A: 1}, Opacity: 1})
	l.EndLayer(ly, 0.5)
	l.AddQuad(render.Quad{Rect: render.Rect{X: 0, Y: 30, W: 40, H: 10}, Fill: render.Color{G: 1, A: 1}, Opacity: 1})
	l.AddBackdrop(render.Backdrop{Rect: render.Rect{X: 0, Y: 20, W: 40, H: 20}, Sigma: 3, Opacity: 1, Clip: render.NoClip})
	r.Draw(&l, nil, 40, 40)
	px := r.ReadPixels(0, 0, 40, 40, 40)
	r.Present()
	if px == nil {
		t.Fatal("nothing drawn")
	}
	at := func(x, y int) [4]byte {
		i := (y*40 + x) * 4
		return [4]byte{px[i], px[i+1], px[i+2], px[i+3]}
	}
	near := func(a, b [4]byte) bool {
		for i := range a {
			if d := int(a[i]) - int(b[i]); d < -3 || d > 3 {
				return false
			}
		}
		return true
	}
	for _, c := range []struct {
		x, y int
		want [4]byte
	}{
		{10, 10, [4]byte{255, 0, 0, 255}}, // the quad
		{30, 10, [4]byte{0, 0, 128, 128}}, // the layer, at half: premultiplied
		{39, 39, [4]byte{0, 255, 0, 255}}, // under the blur, inside the green
	} {
		if got := at(c.x, c.y); !near(got, c.want) {
			t.Errorf("(%d, %d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
	// The blur reaches the clear rows above the green: soft, not hard.
	if g := at(10, 28); g[1] == 0 || g[1] == 255 {
		t.Errorf("(10, 28) = %v: not blurred", g)
	}
	// A second frame draws too (the first one's waited for).
	r.Draw(&l, nil, 40, 40)
	if r.ReadPixels(10, 10, 1, 1, 40) == nil {
		t.Error("no second frame")
	}
	r.Present()
}

// A layer with a perspective (Persp) is drawn perspective-correct: its
// far side is narrowed and shortened, as w divides it.
func TestPerspective(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	var l render.List
	ly := l.BeginLayer(render.Rect{W: 40, H: 40})
	l.AddQuad(render.Quad{Rect: render.Rect{W: 40, H: 40}, Fill: render.Color{R: 1, A: 1}, Opacity: 1})
	l.EndLayer(ly, 1)
	l.Layers[ly].Transform = [6]float32{1, 0, 0, 1, 0, 0}
	l.Layers[ly].Persp = [3]float32{0.01, 0, 1} // w = 1 + x/100
	r.Draw(&l, nil, 40, 40)
	px := r.ReadPixels(0, 0, 40, 40, 40)
	r.Present()
	if px == nil {
		t.Fatal("nothing drawn")
	}
	red := func(x, y int) bool { return px[(y*40+x)*4] > 128 }
	// (x, y) goes to (x/w, y/w): the right edge, x = 40, to 28.6; at
	// x' = 27 (x = 37), the bottom edge is at y' = 40/1.37 = 29.
	for _, c := range []struct {
		x, y int
		want bool
	}{{5, 5, true}, {20, 5, true}, {35, 5, false}, {5, 35, true}, {27, 20, true}, {27, 35, false}} {
		if got := red(c.x, c.y); got != c.want {
			t.Errorf("(%d, %d) red: %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

// A layer with In keeps what's before it only where it is.
func TestIn(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	var l render.List
	all := render.Rect{W: 40, H: 40}
	group := l.BeginLayer(all)
	l.AddQuad(render.Quad{Rect: all, Fill: render.Color{R: 1, A: 1}, Opacity: 1})
	ly := l.BeginLayer(all)
	l.AddQuad(render.Quad{Rect: render.Rect{W: 20, H: 40}, Fill: render.Color{A: 1}, Opacity: 1})
	l.EndLayer(ly, 1)
	l.Layers[ly].In = true
	l.EndLayer(group, 1)
	r.Draw(&l, nil, 40, 40)
	in, out := r.ReadPixels(10, 20, 1, 1, 40), r.ReadPixels(30, 20, 1, 1, 40)
	r.Present()
	if len(in) < 4 || in[0] < 250 || in[3] < 250 || out[0] > 5 || out[3] > 5 {
		t.Errorf("inside %v, want red; outside %v, want nothing", in, out)
	}
}

// Layers with Plus are added to what's there: two halves of the same
// opaque colour in a group make it whole.
func TestPlus(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	var l render.List
	all := render.Rect{W: 40, H: 40}
	group := l.BeginLayer(all)
	for _, plus := range []bool{false, true} {
		ly := l.BeginLayer(all)
		l.AddQuad(render.Quad{Rect: all, Fill: render.Color{R: 1, A: 1}, Opacity: 1})
		l.EndLayer(ly, 0.5)
		l.Layers[ly].Plus = plus
	}
	l.EndLayer(group, 1)
	r.Draw(&l, nil, 40, 40)
	px := r.ReadPixels(20, 20, 1, 1, 40)
	r.Present()
	if len(px) < 4 || px[0] < 250 || px[3] < 250 || px[1] > 5 {
		t.Errorf("two halves added: %v, want opaque red", px)
	}
}

// A layer's colours are mixed with what's there by its Blend.
func TestBlend(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	all := render.Rect{W: 40, H: 40}
	for _, c := range []struct {
		mode render.Blend
		want [3]int
	}{{render.BlendMultiply, [3]int{128, 0, 0}}, {render.BlendScreen, [3]int{255, 128, 255}}, {render.BlendDifference, [3]int{127, 128, 255}}} {
		var l render.List
		l.AddQuad(render.Quad{Rect: all, Fill: render.Color{R: 1, G: 0.5, A: 1}, Opacity: 1})
		ly := l.BeginLayer(render.Rect{X: 10, Y: 10, W: 20, H: 20})
		l.AddQuad(render.Quad{Rect: all, Fill: render.Color{R: 0.5, B: 1, A: 1}, Opacity: 1})
		l.EndLayer(ly, 1)
		l.Layers[ly].Blend = c.mode
		r.Draw(&l, nil, 40, 40)
		px := r.ReadPixels(20, 20, 1, 1, 40)
		r.Present()
		for i, w := range c.want {
			if d := int(px[i]) - w; d < -2 || d > 2 {
				t.Errorf("mode %d: %v, want %v", c.mode, px[:3], c.want)
				break
			}
		}
	}
}
