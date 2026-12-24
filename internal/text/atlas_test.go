package text

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// An atlas that fills up grows, what's in it staying where it is; at its
// highest it's cleared, and what's too big for it doesn't fill it.
func TestAtlasGrows(t *testing.T) {
	s := New(256, nil)
	var l render.List
	draw := func(size float32) {
		s.Draw(&l, s.Shape("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", Style{Size: size}), 0, 0, render.Color{A: 1}, 1)
	}
	draw(14)
	first := append([]render.Glyph(nil), l.Glyphs...)
	at := func(g render.Glyph) []byte {
		return s.Atlas.Pix[(int(g.UV[1]+g.UV[3]/2)*s.Atlas.W+int(g.UV[0]+g.UV[2]/2))*4:][:4]
	}
	was := append([]byte(nil), at(first[1])...)
	size := float32(40)
	for ; size < 60 && s.Atlas.H == 256; size++ {
		draw(size)
	}
	if s.Atlas.H <= 256 || s.Overflowed() || s.Atlas.Generation != 0 || len(s.Atlas.Pix) != s.Atlas.W*s.Atlas.H*4 {
		t.Fatalf("height %d, full %v, generation %d", s.Atlas.H, s.Overflowed(), s.Atlas.Generation)
	}
	l.Reset()
	draw(14)
	if len(l.Glyphs) != len(first) || l.Glyphs[1].UV != first[1].UV || string(at(first[1])) != string(was) {
		t.Error("a glyph moved")
	}
	for ; size < 120 && !s.Overflowed(); size++ {
		draw(size)
	}
	if !s.Overflowed() || s.Atlas.H != 1024 {
		t.Fatalf("never full: height %d", s.Atlas.H)
	}
	s.BeginFrame()
	if s.Overflowed() || s.Atlas.Generation != 1 || len(s.Atlas.Dirty) != 1 || s.Atlas.Dirty[0].H != 1024 {
		t.Errorf("not cleared: %v", s.Atlas.Dirty)
	}
	if _, _, ok := s.place(300, 10); ok || s.Overflowed() {
		t.Error("too wide a glyph fills it")
	}
}

// Changes far apart are uploaded on their own; near ones together.
func TestAtlasDirty(t *testing.T) {
	a := render.Atlas{W: 2048, H: 2048}
	for i := range 20 {
		a.MarkDirty(render.Rect{X: float32(i * 12), Y: 0, W: 11, H: 16})
	}
	a.MarkDirty(render.Rect{X: 2000, Y: 1500, W: 11, H: 16})
	if len(a.Dirty) != 2 || a.Dirty[0].W != 239 || a.Dirty[1].Y != 1500 {
		t.Errorf("%v", a.Dirty)
	}
	for i := range 500 {
		a.MarkDirty(render.Rect{X: float32(i * 997 % 2000), Y: float32(i * 613 % 2000), W: 11, H: 16})
	}
	if len(a.Dirty) > 24 {
		t.Errorf("%d regions", len(a.Dirty))
	}
	in := func(x, y float32) (ok bool) {
		for _, d := range a.Dirty {
			ok = ok || x >= d.X && y >= d.Y && x+11 <= d.X+d.W && y+16 <= d.Y+d.H
		}
		return ok
	}
	for i := range 500 {
		if !in(float32(i*997%2000), float32(i*613%2000)) {
			t.Fatalf("%d isn't in any", i)
		}
	}
}
