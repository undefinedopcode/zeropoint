package render

import (
	"math/rand"
	"testing"
)

// prim identifies a primitive by kind and the id the test stored in its
// color's red channel.
type prim struct {
	kind Kind
	id   int
}

// drawOrder is the order the list draws its primitives in.
func drawOrder(l *List) []prim {
	var out []prim
	for _, b := range l.Batches {
		for i := b.Start; i < b.End; i++ {
			switch b.Kind {
			case KindQuad:
				out = append(out, prim{b.Kind, int(l.Quads[i].Fill.R)})
			case KindShadow:
				out = append(out, prim{b.Kind, int(l.Shadows[i].Color.R)})
			case KindGlyph:
				out = append(out, prim{b.Kind, int(l.Glyphs[i].Color.R)})
			default:
				out = append(out, prim{b.Kind, -1 - i})
			}
		}
	}
	return out
}

// randomList adds n primitives of random kinds and sizes, some clipped,
// with the odd layer, backdrop or custom pass. It returns each id's
// bounds.
func randomList(r *rand.Rand, l *List, n int) map[int]Rect {
	bounds := map[int]Rect{}
	var layers []int
	for id := range n {
		x, y := float32(r.Intn(600)), float32(r.Intn(400))
		rect := Rect{x, y, float32(1 + r.Intn(80)), float32(1 + r.Intn(40))}
		if r.Intn(10) == 0 {
			l.PushClip(Clip{Rect: Rect{float32(r.Intn(600)), float32(r.Intn(400)), 100, 60}})
			defer l.PopClip()
		}
		switch k := r.Intn(20); {
		case k < 8:
			l.AddQuad(Quad{Rect: rect, Fill: Color{R: float32(id), A: 1}, Opacity: 1})
			bounds[id] = l.bounds(KindQuad, len(l.Quads)-1)
		case k < 16:
			l.AddGlyph(Glyph{Rect: rect, Color: Color{R: float32(id), A: 1}, Opacity: 1})
			bounds[id] = l.bounds(KindGlyph, len(l.Glyphs)-1)
		case k < 18:
			l.AddShadow(Shadow{Rect: rect, Sigma: float32(r.Intn(10)), Color: Color{R: float32(id), A: 1}, Opacity: 1})
			bounds[id] = l.bounds(KindShadow, len(l.Shadows)-1)
		case k == 18:
			if len(layers) > 0 && r.Intn(2) == 0 {
				l.EndLayer(layers[len(layers)-1], 1)
				layers = layers[:len(layers)-1]
			} else {
				layers = append(layers, l.BeginLayer(Rect{0, 0, 600, 400}))
			}
		default:
			if r.Intn(2) == 0 {
				l.AddBackdrop(Backdrop{Rect: rect, Sigma: 4, Opacity: 1})
			} else {
				l.AddCustom(rect, func(CustomTarget) {})
			}
		}
	}
	for i := len(layers) - 1; i >= 0; i-- {
		l.EndLayer(layers[i], 1)
	}
	return bounds
}

func TestMergeKeepsOrder(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var l List
	total, merged := 0, 0
	for trial := range 300 {
		l.Reset()
		bounds := randomList(r, &l, 1+r.Intn(200))
		before := drawOrder(&l)
		nb := len(l.Batches)
		l.Merge()
		after := drawOrder(&l)
		total, merged = total+nb, merged+len(l.Batches)
		if len(after) != len(before) {
			t.Fatalf("trial %d: %d primitives became %d", trial, len(before), len(after))
		}
		pos := map[prim]int{}
		for i, p := range after {
			pos[p] = i
		}
		for i, a := range before {
			for _, b := range before[i+1:] {
				// Barriers, same-kind pairs and overlapping pairs keep
				// their order.
				keep := a.kind > KindGlyph || b.kind > KindGlyph || a.kind == b.kind ||
					!bounds[a.id].Intersect(bounds[b.id]).Empty()
				if keep && pos[a] > pos[b] {
					t.Fatalf("trial %d: %v (%v) moved after %v (%v)", trial, a, bounds[a.id], b, bounds[b.id])
				}
			}
		}
		// Batches are contiguous and cover each slice exactly once.
		var next [KindGlyph + 1]int
		for _, b := range l.Batches {
			if b.Kind <= KindGlyph {
				if b.Start != next[b.Kind] || b.End <= b.Start {
					t.Fatalf("trial %d: batch %+v after %d", trial, b, next[b.Kind])
				}
				next[b.Kind] = b.End
			}
		}
		if next[KindQuad] != len(l.Quads) || next[KindShadow] != len(l.Shadows) || next[KindGlyph] != len(l.Glyphs) {
			t.Fatalf("trial %d: batches cover %v", trial, next)
		}
	}
	t.Logf("%d batches merged to %d", total, merged)
	if merged >= total {
		t.Fatal("nothing merged")
	}
}

func TestMergeRows(t *testing.T) {
	// A list of rows: a background, an icon's shadow, and text each, as
	// a sidebar draws them.
	var l List
	for frame := range 2 { // the second reuses the scratch space
		l.Reset()
		for i := range 40 {
			y := float32(i * 30)
			l.AddQuad(Quad{Rect: Rect{0, y, 200, 28}, Fill: Color{R: float32(i), A: 1}, Opacity: 1})
			l.AddShadow(Shadow{Rect: Rect{4, y + 5, 18, 18}, Sigma: 1, Color: Color{R: float32(i), A: 1}, Opacity: 1})
			for c := range 10 {
				l.AddGlyph(Glyph{Rect: Rect{float32(30 + c*8), y + 6, 8, 16}, Color: Color{R: float32(i*10 + c), A: 1}, Opacity: 1})
			}
		}
		if len(l.Batches) != 120 {
			t.Fatalf("%d batches before", len(l.Batches))
		}
		l.Merge()
		// Rows don't overlap, so each kind becomes one batch.
		if len(l.Batches) != 3 {
			t.Errorf("frame %d: %d batches after merging: %+v", frame, len(l.Batches), l.Batches)
		}
	}
	allocs := testing.AllocsPerRun(10, func() {
		l.Reset()
		for i := range 40 {
			y := float32(i * 30)
			l.AddQuad(Quad{Rect: Rect{0, y, 200, 28}, Opacity: 1})
			l.AddGlyph(Glyph{Rect: Rect{30, y + 6, 8, 16}, Opacity: 1})
		}
		l.Merge()
	})
	if allocs > 0 {
		t.Errorf("%v allocations a frame", allocs)
	}
}

func TestMergeRespectsOverlap(t *testing.T) {
	// A shadow whose blur reaches into the next row's background must stay
	// under it: nothing merges.
	var l List
	for i := range 5 {
		y := float32(i * 30)
		l.AddQuad(Quad{Rect: Rect{0, y, 200, 28}, Opacity: 1})
		l.AddShadow(Shadow{Rect: Rect{4, y + 4, 20, 20}, Sigma: 2, Opacity: 1})
	}
	l.Merge()
	if len(l.Batches) != 10 {
		t.Fatalf("%d batches: merged across an overlap", len(l.Batches))
	}
}
