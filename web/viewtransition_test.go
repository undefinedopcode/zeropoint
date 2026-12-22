package web

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// A group goes from where the old state's element was to where the new
// one is, each picture as wide as the group.
func TestViewTransitionGeometry(t *testing.T) {
	old := &layout.Grabbed{X: 10, Y: 20, W: 100, H: 50, M: [6]float32{1, 0, 0, 1, 0, 0}}
	now := &layout.Grabbed{X: 110, Y: 40, W: 200, H: 100, M: [6]float32{0, 1, -1, 0, 0, 0}} // turned 90 degrees about the origin
	at := func(im *vtImage, x, y float32) [2]float64 {
		m := im.m
		return [2]float64{math.Round(float64(m[0]*x + m[2]*y + m[4])), math.Round(float64(m[1]*x + m[3]*y + m[5]))}
	}
	a, b := geomOf(old, 0, 0), geomOf(now, 0, 0)
	if p := at(a.to(b, 0).image(old), 10, 20); p != [2]float64{10, 20} {
		t.Errorf("start: old corner at %v, want where it was", p)
	}
	if p := at(a.to(b, 1).image(now), 110, 40); p != [2]float64{-40, 110} {
		t.Errorf("end: new corner at %v, want where it is", p)
	}
	mid := a.to(b, 0.5)
	if mid.w != 150 || math.Abs(mid.angle-math.Pi/4) > 1e-6 {
		t.Errorf("half way: %v wide, turned %v; want 150, 45 degrees", mid.w, mid.angle)
	}
	if im := mid.image(old); math.Abs(math.Hypot(float64(im.m[0]), float64(im.m[1]))-1.5) > 1e-6 {
		t.Errorf("half way: the old picture scaled by %v, want 1.5", math.Hypot(float64(im.m[0]), float64(im.m[1])))
	}
}

// A cross-fade adds its halves in a group; one with only one half fades.
func TestViewTransitionFade(t *testing.T) {
	pic := func() *render.List {
		l := &render.List{}
		l.AddQuad(render.Quad{Rect: render.Rect{X: 10, Y: 10, W: 20, H: 20}})
		return l
	}
	id := [6]float32{1, 0, 0, 1, 0, 0}
	c := vtCompose{l: &render.List{}, view: render.Rect{W: 100, H: 100}}
	c.fade(&vtImage{pic: pic(), m: id}, &vtImage{pic: pic(), m: id}, 0.25)
	if ls := c.l.Layers; len(ls) != 3 || ls[0].Plus || ls[1].Plus || !ls[2].Plus || ls[1].Opacity != 0.75 || ls[2].Opacity != 0.25 {
		t.Errorf("both: %+v", ls)
	}
	c.l = &render.List{}
	c.fade(&vtImage{pic: pic(), m: id}, nil, 0.25)
	if ls := c.l.Layers; len(ls) != 1 || ls[0].Opacity != 0.75 {
		t.Errorf("only old: %+v", ls)
	}
}
