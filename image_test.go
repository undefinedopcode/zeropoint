package zeropoint

import (
	"image"
	"image/color"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

func testImage(w, h int) *ImageData {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 200, 128})
		}
	}
	return NewImage(img)
}

func TestImage(t *testing.T) {
	d := testImage(200, 100)
	if w, h := d.Size(); w != 200 || h != 100 {
		t.Fatalf("size %d×%d", w, h)
	}
	// Premultiplied on the way in.
	if p := d.src.Load().Pix[:4]; p[3] != 128 || p[2] != 100 {
		t.Fatalf("first pixel %v", p)
	}
	view := func(kids ...*El) *El { return Col(kids...).Align(Start) }
	h := newHarness(t, view(Image(d).ID("nat"), Image(d).ID("w").W(Px(100)),
		Image(d).ID("contain").W(Px(100)).H(Px(100)), Image(d).ID("cover").W(Px(100)).H(Px(100)).Fit(FitCover)))
	if r := h.node("nat").abs; r.W != 200 || r.H != 100 {
		t.Fatalf("natural %v", r)
	}
	if r := h.node("w").abs; r.W != 100 || r.H != 50 {
		t.Fatalf("width only %v", r)
	}
	l := &render.List{}
	c := h.node("contain")
	c.paintImage(l, c.abs, render.Radii{}, 1)
	if im := l.Images[0]; im.Rect.H != 50 || im.Rect.Y != c.abs.Y+25 || im.SrcRect.W != 200 {
		t.Fatalf("contain %+v", im)
	}
	cv := h.node("cover")
	cv.paintImage(l, cv.abs, render.Radii{}, 1)
	if im := l.Images[1]; im.Rect != cv.abs || im.SrcRect != (render.Rect{X: 50, W: 100, H: 100}) {
		t.Fatalf("cover %+v", im)
	}
	// Set keeps the ID and bumps the version.
	id, v := d.src.Load().ID, d.src.Load().Version
	d.Set(image.NewRGBA(image.Rect(0, 0, 10, 10)))
	if s := d.src.Load(); s.ID != id || s.Version != v+1 || s.W != 10 {
		t.Fatalf("after Set %+v", s)
	}
}
