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
	r.Draw(&l, 40, 40)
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
	r.Draw(&l, 40, 40)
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
	r.Draw(&l, 40, 40)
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
	r.Draw(&l, 40, 40)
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
	r.Draw(&l, 40, 40)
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
		r.Draw(&l, 40, 40)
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

// Filters: a layer's colour matrix and its shadow (its shape, moved, and
// soft with a Sigma), and a backdrop's colours and its Within.
func TestFilters(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	swap := render.ColorMatrix{0: 0, 2: 1, 6: 1, 10: 1, 18: 1} // red for blue
	var px []byte
	draw := func(f func(l *render.List)) func(x, y int) []byte {
		var l render.List
		f(&l)
		r.Draw(&l, 60, 60)
		px = r.ReadPixels(0, 0, 60, 60, 60)
		r.Present()
		return func(x, y int) []byte { i := (y*60 + x) * 4; return px[i : i+4] }
	}
	check := func(what string, got []byte, want ...int) {
		t.Helper()
		for i, w := range want {
			if d := int(got[i]) - w; d < -3 || d > 3 {
				t.Errorf("%s: %v, want %v", what, got, want)
				return
			}
		}
	}
	box := render.Rect{X: 10, Y: 10, W: 20, H: 20}
	red := func(l *render.List, o float32) {
		l.AddQuad(render.Quad{Rect: box, Fill: render.Color{R: 1, A: 1}, Opacity: o})
	}
	all := render.Rect{W: 60, H: 60}

	at := draw(func(l *render.List) {
		ly := l.BeginLayer(all)
		red(l, 0.5) // (the matrix is of colours not multiplied by alpha)
		l.EndLayer(ly, 1)
		l.Layers[ly].Colors = swap
	})
	check("swapped", at(20, 20), 0, 0, 128, 128)
	check("outside", at(50, 50), 0, 0, 0, 0)

	at = draw(func(l *render.List) {
		ly := l.BeginLayer(all)
		red(l, 1)
		l.EndLayer(ly, 1)
		l.Layers[ly].Shadow = render.LayerShadow{X: 15, Y: 15, Color: render.Color{G: 1, A: 0.5}}
	})
	check("over its shadow", at(28, 28), 255, 0, 0, 255)
	check("the shadow", at(40, 40), 0, 128, 0, 128)
	check("beside it", at(40, 15), 0, 0, 0, 0)

	at = draw(func(l *render.List) {
		ly := l.BeginLayer(all)
		red(l, 1)
		l.EndLayer(ly, 1)
		l.Layers[ly].Shadow = render.LayerShadow{X: 15, Y: 15, Sigma: 3, Color: render.Color{G: 1, A: 1}}
	})
	if g := at(45, 35); g[1] < 90 || g[1] > 165 {
		t.Errorf("a soft shadow's edge: %v, want about half", g)
	}

	// Half red, half green behind; the backdrop over the green, up to its
	// edge: Within, no red comes into it.
	for _, within := range []bool{false, true} {
		at = draw(func(l *render.List) {
			l.AddQuad(render.Quad{Rect: render.Rect{W: 30, H: 60}, Fill: render.Color{R: 1, A: 1}, Opacity: 1})
			l.AddQuad(render.Quad{Rect: render.Rect{X: 30, W: 30, H: 60}, Fill: render.Color{G: 1, A: 1}, Opacity: 1})
			l.AddBackdrop(render.Backdrop{Rect: render.Rect{X: 30, W: 30, H: 60}, Sigma: 4, Opacity: 1, Within: within, Colors: swap})
		})
		check("left alone", at(10, 30), 255, 0, 0, 255)
		if b := at(31, 30)[2]; within != (b < 6) { // (the red, swapped, is blue)
			t.Errorf("within %v: %v at the edge", within, at(31, 30))
		}
		check("far from the edge", at(50, 30), 0, 255, 0, 255)
	}
}

// Shadows with corners of their own, sharp and soft, inside and outside
// their boxes; and clips rounded at some corners.
func TestShadowsAndClips(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	black := render.Color{A: 1}
	box := render.Rect{X: 10, Y: 10, W: 40, H: 40}
	corners := render.Corners{{20, 20}, {}, {20, 10}, {}} // (top left, and an ellipse at the bottom right)
	// How opaque it is at the four corners, 2px in, and in the middle.
	at := func(what string, f func(l *render.List), want [5]int) {
		t.Helper()
		var l render.List
		f(&l)
		r.Draw(&l, 60, 60)
		px := r.ReadPixels(0, 0, 60, 60, 60)
		r.Present()
		var got [5]int
		ok := true
		for i, p := range [5][2]int{{12, 12}, {47, 12}, {47, 47}, {12, 47}, {30, 30}} {
			got[i] = int(px[(p[1]*60+p[0])*4+3])
			ok = ok && got[i]-want[i] <= 25 && want[i]-got[i] <= 25
		}
		if !ok {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	at("sharp", func(l *render.List) {
		l.AddShadow(render.Shadow{Rect: box, Corners: corners, Color: black, Opacity: 1})
	}, [5]int{0, 255, 0, 255, 255})
	at("round its box", func(l *render.List) {
		l.AddShadow(render.Shadow{Rect: box, Color: black, Opacity: 1, Box: box, BoxCorners: corners})
	}, [5]int{255, 0, 255, 0, 0})
	at("inside", func(l *render.List) {
		l.AddShadow(render.Shadow{Rect: render.Rect{X: 20, Y: 20, W: 20, H: 20}, Color: black, Opacity: 1, Inset: true, Box: box, BoxCorners: corners})
	}, [5]int{0, 255, 0, 255, 0})
	at("soft", func(l *render.List) {
		l.AddShadow(render.Shadow{Rect: box, Sigma: 2, Color: black, Opacity: 1})
	}, [5]int{200, 200, 200, 200, 255})
	at("clipped", func(l *render.List) {
		l.PushClip(render.Clip{Rect: box, Radius: 20, Square: 0b1010})
		l.AddQuad(render.Quad{Rect: render.Rect{W: 60, H: 60}, Fill: black, Opacity: 1})
		l.PopClip()
	}, [5]int{0, 255, 0, 255, 255})
}

// halved is a Layer.Filter: it halves the green, and turns the top row
// blue.
type halved struct{ ran *int }

func (halved) Key() string { return "halved" }
func (h halved) Filter(pix []byte, w, hh int) {
	*h.ran++
	for i := 0; i < len(pix); i += 4 {
		pix[i+1] /= 2
		if i < 4*w {
			copy(pix[i:], []byte{0, 0, 255, 255})
		}
	}
}

// A layer's pixels are filtered as it ends, once while they're the same.
func TestPixelFilter(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	ran := 0
	for range 3 {
		var l render.List
		l.AddQuad(render.Quad{Rect: render.Rect{W: 40, H: 40}, Fill: render.Color{R: 1, A: 1}, Opacity: 1})
		ly := l.BeginLayer(render.Rect{X: 10, Y: 10, W: 20, H: 20})
		l.AddQuad(render.Quad{Rect: render.Rect{X: 10, Y: 10, W: 20, H: 20}, Fill: render.Color{G: 1, A: 1}, Opacity: 1})
		l.EndLayer(ly, 1)
		l.Layers[ly].Filter = halved{&ran}
		r.Draw(&l, 40, 40)
		px := r.ReadPixels(0, 0, 40, 40, 40)
		r.Present()
		if px == nil {
			t.Fatal("nothing drawn")
		}
		for _, c := range []struct {
			x, y int
			want [4]byte
		}{{5, 20, [4]byte{255, 0, 0, 255}}, {20, 20, [4]byte{0, 127, 0, 255}}, {20, 10, [4]byte{0, 0, 255, 255}}, {20, 29, [4]byte{0, 127, 0, 255}}} {
			if got := [4]byte(px[(c.y*40+c.x)*4:]); got != c.want {
				t.Errorf("(%d, %d) = %v, want %v", c.x, c.y, got, c.want)
			}
		}
	}
	if ran != 1 {
		t.Errorf("filtered %d times, want once", ran)
	}
}

// A layer that starts as a copy of what's behind it (Behind), seen
// through the turned layer it's in, too.
func TestBehind(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	var l render.List
	l.AddQuad(render.Quad{Rect: render.Rect{W: 40, H: 40}, Fill: render.Color{R: 1, A: 1}, Opacity: 1})
	l.AddQuad(render.Quad{Rect: render.Rect{Y: 20, W: 40, H: 20}, Fill: render.Color{G: 1, A: 1}, Opacity: 1})
	invert := render.ColorMatrix{0: -1, 3: 1, 6: -1, 8: 1, 12: -1, 13: 1, 18: 1}
	// Over (10, 10) 20 x 20, in a layer drawn at half the size.
	turned := l.BeginLayer(render.Rect{W: 80, H: 80})
	b := l.BeginLayer(render.Rect{X: 20, Y: 20, W: 40, H: 40})
	l.Layers[b].Behind, l.Layers[b].Colors = 1, invert
	l.EndLayer(b, 1)
	l.EndLayer(turned, 1)
	l.Layers[turned].Transform, l.Layers[turned].Through = [6]float32{.5, 0, 0, .5, 0, 0}, true
	r.Draw(&l, 40, 40)
	px := r.ReadPixels(0, 0, 40, 40, 40)
	r.Present()
	if px == nil {
		t.Fatal("nothing drawn")
	}
	for _, c := range []struct {
		x, y int
		want [4]byte
	}{{5, 5, [4]byte{255, 0, 0, 255}}, {15, 15, [4]byte{0, 255, 255, 255}}, {15, 25, [4]byte{255, 0, 255, 255}}, {35, 35, [4]byte{0, 255, 0, 255}}} {
		if got := [4]byte(px[(c.y*40+c.x)*4:]); got != c.want {
			t.Errorf("(%d, %d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
}
