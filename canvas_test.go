package zeropoint

import (
	"image"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

func TestCanvas(t *testing.T) {
	red, blue := Hex("#ff0000"), Hex("#0000ff")
	var size [2]float32
	var custom []GLTarget
	paint := func(p *Painter) {
		size[0], size[1] = p.Size()
		p.Rect(10, 10, 20, 5, red)
		p.Line(0, 0, 40, 30, 2, blue)
		p.Text(5, 40, "hi", TextStyle{})
		p.Rect(-50, -50, 10, 10, red) // outside: clipped away
		p.Custom(0, 0, 50, 25, func(t GLTarget) { custom = append(custom, t) })
	}
	h := newHarness(t, Col(Canvas(paint).ID("cv").W(Px(200)).H(Px(100)).Padding(4).Border(1, Transparent)).Padding(20))
	cv := h.node("cv")
	if size != [2]float32{190, 90} {
		t.Fatalf("size %v", size)
	}
	ox, oy := cv.abs.X+5, cv.abs.Y+5 // border + padding
	var rect, line *render.Quad
	for i := range h.w.list.Quads {
		q := &h.w.list.Quads[i]
		switch {
		case q.Segment:
			line = q
		case q.Fill == red.r():
			if rect != nil {
				// The clipped one still goes in the list; its clip hides it.
				if c := q.Rect.Intersect(q.Clip.Rect); !c.Empty() {
					t.Fatalf("offscreen rect not clipped: %+v", q)
				}
				continue
			}
			rect = q
		}
	}
	if rect == nil || rect.Rect != (render.Rect{X: ox + 10, Y: oy + 10, W: 20, H: 5}) {
		t.Fatalf("rect %+v (origin %v, %v)", rect, ox, oy)
	}
	if line == nil || line.Radii != (render.Radii{ox, oy, ox + 40, oy + 30}) || line.BorderWidth != 2 {
		t.Fatalf("line %+v", line)
	}
	if want := (render.Rect{X: cv.abs.X + 1, Y: cv.abs.Y + 1, W: 198, H: 98}); line.Clip.Rect != want {
		t.Fatalf("clip %+v, want %+v", line.Clip.Rect, want)
	}
	glyphs := 0
	for _, g := range h.w.list.Glyphs {
		if g.Rect.Y >= oy+40 && g.Rect.Y < oy+60 && g.Rect.X >= ox+5 {
			glyphs++
		}
	}
	if glyphs != 2 {
		t.Fatalf("%d glyphs for \"hi\"", glyphs)
	}
	if len(h.w.list.Customs) != 1 || h.w.list.Customs[0].Rect != (render.Rect{X: ox, Y: oy, W: 50, H: 25}) {
		t.Fatalf("customs %+v", h.w.list.Customs)
	}
	if h.w.animating {
		t.Fatal("animating without Animate")
	}

	// Clicks carry element-relative positions.
	h.events()
	h.at((cv.abs.X+30)/h.w.scale, (cv.abs.Y+12)/h.w.scale)
	h.press()
	h.release()
	var click *Click
	for _, e := range h.events() {
		if c, ok := e.(Click); ok {
			click = &c
		}
	}
	if click == nil || click.ID != "cv" || click.X != 30 || click.Y != 12 {
		t.Fatalf("click %+v", click)
	}
}

func TestCanvasAnimate(t *testing.T) {
	frames := 0
	h := newHarness(t, Canvas(func(p *Painter) {
		frames++
		if frames < 3 {
			p.Animate()
		}
	}).W(Px(10)).H(Px(10)))
	if frames < 3 || h.w.animating {
		t.Fatalf("frames %d, animating %v", frames, h.w.animating)
	}
}

func TestCanvasScaled(t *testing.T) {
	var got [2]float32
	h := newHarness(t, Col(Canvas(func(p *Painter) {
		got[0], got[1] = p.Size()
		p.Line(0, 0, 10, 0, 1, Hex("#fff"))
	}).ID("cv").W(Px(100)).H(Px(50))).Align(Start))
	h.w.scale = 1.5
	h.w.treeDirty = true
	h.frame()
	cv := h.node("cv")
	if got != [2]float32{100, 50} {
		t.Fatalf("logical size %v", got)
	}
	for _, q := range h.w.list.Quads {
		if q.Segment {
			if q.Radii[2]-q.Radii[0] != 15 || q.BorderWidth != 1.5 || q.Radii[0] != cv.abs.X {
				t.Fatalf("scaled line %+v", q)
			}
			return
		}
	}
	t.Fatal("no line")
}

func TestCanvasImage(t *testing.T) {
	img := testImage(4, 2)
	h := newHarness(t, Col(Canvas(func(p *Painter) {
		p.Image(img, 10, 5, 40, 20)
	}).ID("cv").W(Px(100)).H(Px(50))).Align(Start))
	cv := h.node("cv")
	if len(h.w.list.Images) != 1 {
		t.Fatalf("%d images", len(h.w.list.Images))
	}
	im := h.w.list.Images[0]
	if im.Rect != (render.Rect{X: cv.abs.X + 10, Y: cv.abs.Y + 5, W: 40, H: 20}) || im.Src.W != 4 {
		t.Fatalf("image %+v", im)
	}

	// UpdateRGBA: a new version, live, with what changed.
	w, hh, pix := img.Pixels()
	v := im.Src.Version
	img.UpdateRGBA(w, hh, pix, []image.Rectangle{image.Rect(1, 0, 3, 1)})
	s := img.src.Load()
	if s.Version != v+1 || !s.Live || len(s.Dirty) != 1 || s.Dirty[0] != (render.Rect{X: 1, W: 2, H: 1}) {
		t.Fatalf("updated %+v", s)
	}
	img.UpdateRGBA(w, hh, pix, nil)
	if s := img.src.Load(); s.Dirty != nil || s.Version != v+2 {
		t.Fatalf("updated whole %+v", s)
	}
}
