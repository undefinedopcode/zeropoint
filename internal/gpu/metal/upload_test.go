//go:build darwin

package metal

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// A big picture is drawn from its preview until it's uploaded, over some
// frames; and at once in a frame that's to be whole.
func TestPacedUpload(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Skip(err)
	}
	r.SetSurface(newLayer())
	const w, h = 3000, 6000
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i+1], pix[i+3] = 200, 255
	}
	frame := func(id uint64) {
		var l render.List
		l.AddImage(render.Image{Rect: render.Rect{W: 40, H: 40}, Src: &render.ImageSource{ID: id, Version: 1, W: w, H: h, Pix: pix}, Opacity: 1})
		r.Draw(&l, 40, 40)
		px := r.ReadPixels(0, 0, 40, 40, 40)
		r.Present()
		if px == nil {
			t.Fatal("nothing drawn")
		}
		if p := px[(20*40+20)*4:]; p[0] != 0 || p[1] != 200 || p[3] != 255 {
			t.Fatalf("drew %v", p[:4])
		}
	}
	frame(1)
	n := 1
	for ; r.Late(); n++ {
		if n > 200 {
			t.Fatal("never uploaded")
		}
		frame(1)
	}
	t.Logf("%d frames", n)
	if im := r.images[1]; im.next != nil || im.w != w {
		t.Error("not kept")
	}
	r.SetWhole(true)
	if frame(2); r.Late() {
		t.Error("a whole frame's late")
	}
}
