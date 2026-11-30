package icon

import (
	"math"
	"testing"
)

func TestParsePath(t *testing.T) {
	segs, err := ParsePath("M1.5.5l2-1H10v3h-1Q1 1 2 2t3 3c1 1 2 2 3 3s1 1 2 2a5 5 0 01-5 5Z")
	if err != nil {
		t.Fatal(err)
	}
	ops := []Op{MoveTo, LineTo, LineTo, LineTo, LineTo, CubeTo, CubeTo, CubeTo, CubeTo}
	for i, op := range ops {
		if segs[i].Op != op {
			t.Fatalf("seg %d is %v, want %v", i, segs[i].Op, op)
		}
	}
	if p := segs[0].P[0]; p != (Point{1.5, 0.5}) {
		t.Fatalf("1.5.5 parsed as %v", p)
	}
	if p := segs[1].P[0]; p != (Point{3.5, -0.5}) {
		t.Fatalf("relative lineto went to %v", p)
	}
	if p := segs[4].P[0]; p != (Point{9, 2.5}) {
		t.Fatalf("h-1 after v3 went to %v", p)
	}
	if segs[len(segs)-1].Op != Close {
		t.Fatal("no close")
	}
	// Implicit lineto after moveto.
	segs, _ = ParsePath("M0 0 10 0 10 10")
	if len(segs) != 3 || segs[2].Op != LineTo {
		t.Fatalf("implicit lineto: %+v", segs)
	}
	if _, err := ParsePath("M0 0 L"); err == nil {
		t.Fatal("no error for a missing number")
	}
}

func TestArcEnds(t *testing.T) {
	// A half circle from (0,0) to (10,0), radius 5: passes through (5,±5).
	for _, sweep := range []string{"0", "1"} {
		segs, err := ParsePath("M0 0A5 5 0 0 " + sweep + " 10 0")
		if err != nil {
			t.Fatal(err)
		}
		last := segs[len(segs)-1].P[2]
		if last != (Point{10, 0}) {
			t.Fatalf("arc ends at %v", last)
		}
		mid := segs[1].P[2] // after the first quarter
		if math.Abs(math.Abs(mid.Y)-5) > 1e-6 || math.Abs(mid.X-5) > 1e-6 {
			t.Fatalf("sweep %s: quarter point %v, want (5, ±5)", sweep, mid)
		}
	}
}

func at(m []byte, w, x, y int) byte { return m[y*w+x] }

func TestFillCoverage(t *testing.T) {
	ic, _ := Paths(10, 0, "M2 2H8V8H2Z")
	m := Rasterize(ic, 10, 10)
	if at(m, 10, 5, 5) != 255 || at(m, 10, 1, 5) != 0 || at(m, 10, 8, 5) != 0 {
		t.Fatalf("square: inside %d, outside %d %d", at(m, 10, 5, 5), at(m, 10, 1, 5), at(m, 10, 8, 5))
	}
	// Half-pixel edges get half coverage.
	ic, _ = Paths(10, 0, "M2.5 2H8V8H2.5Z")
	if c := Rasterize(ic, 10, 10)[5*10+2]; c < 120 || c > 135 {
		t.Fatalf("half-covered pixel is %d", c)
	}
	// A hole wound the same way: nonzero fills it, even-odd doesn't.
	outer, inner := "M0 0H10V10H0Z", "M3 3H7V7H3Z"
	ic, _ = Paths(10, 0, outer+inner)
	if c := Rasterize(ic, 10, 10)[5*10+5]; c != 255 {
		t.Fatalf("nonzero: centre %d", c)
	}
	ic.Shapes[0].EvenOdd = true
	if c := Rasterize(ic, 10, 10)[5*10+5]; c != 0 {
		t.Fatalf("even-odd: centre %d", c)
	}
}

func TestStroke(t *testing.T) {
	// A 2-wide horizontal line through y=5 covers rows 4 and 5 fully.
	ic, _ := Paths(20, 2, "M5 5H15")
	m := Rasterize(ic, 20, 20)
	if at(m, 20, 10, 4) != 255 || at(m, 20, 10, 5) != 255 || at(m, 20, 10, 3) != 0 || at(m, 20, 10, 6) != 0 {
		t.Fatalf("line rows: %d %d %d %d", at(m, 20, 10, 3), at(m, 20, 10, 4), at(m, 20, 10, 5), at(m, 20, 10, 6))
	}
	// Round caps reach past the ends; butt caps don't.
	if at(m, 20, 4, 4) == 0 || at(m, 20, 4, 5) == 0 {
		t.Fatal("no round cap")
	}
	ic.Shapes[0].Cap = CapButt
	m = Rasterize(ic, 20, 20)
	if at(m, 20, 4, 4) != 0 || at(m, 20, 5, 4) != 255 {
		t.Fatalf("butt cap: %d %d", at(m, 20, 4, 4), at(m, 20, 5, 4))
	}
	// Overlapping pieces (a corner) don't over-cover: still exactly full
	// inside, and the join has no gap.
	ic, _ = Paths(20, 2, "M5 5H15V15")
	m = Rasterize(ic, 20, 20)
	if at(m, 20, 14, 4) != 255 || at(m, 20, 15, 5) != 255 {
		t.Fatalf("corner: %d %d", at(m, 20, 14, 4), at(m, 20, 15, 5))
	}
	// A zero-length round-capped segment is a dot (as icon sets use).
	ic, _ = Paths(20, 4, "M10 10h0")
	if at(Rasterize(ic, 20, 20), 20, 10, 10) == 0 {
		t.Fatal("no dot")
	}
}

func TestParseSVG(t *testing.T) {
	src := `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"
		fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
		<title>test</title>
		<circle cx="12" cy="12" r="10"/>
		<g><line x1="12" y1="8" x2="12" y2="16"/></g>
		<rect x="3" y="3" width="18" height="18" rx="2"/>
		<path d="M8 12h8" style="stroke-width:3"/>
		<polygon points="1 1 3 1 2 3" fill="black" stroke="none"/>
	</svg>`
	ic, err := ParseSVG(src)
	if err != nil {
		t.Fatal(err)
	}
	if ic.ViewBox != [4]float64{0, 0, 24, 24} || len(ic.Shapes) != 5 {
		t.Fatalf("view box %v, %d shapes", ic.ViewBox, len(ic.Shapes))
	}
	for i, sh := range ic.Shapes[:4] {
		if sh.Fill || sh.Cap != CapRound {
			t.Fatalf("shape %d: fill %v cap %v", i, sh.Fill, sh.Cap)
		}
	}
	if ic.Shapes[3].Stroke != 3 || ic.Shapes[0].Stroke != 2 {
		t.Fatalf("stroke widths %v %v", ic.Shapes[0].Stroke, ic.Shapes[3].Stroke)
	}
	if p := ic.Shapes[4]; !p.Fill || p.Stroke != 0 {
		t.Fatalf("polygon: fill %v stroke %v", p.Fill, p.Stroke)
	}
	m := Rasterize(ic, 48, 48)
	if at(m, 48, 24, 2+1) == 0 { // the circle's top, at 2× scale
		t.Fatal("circle not drawn")
	}
	if _, err := ParseSVG("<g/>"); err == nil {
		t.Fatal("no error without <svg>")
	}
}
