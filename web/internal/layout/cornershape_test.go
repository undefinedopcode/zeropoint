package layout

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// What each corner-shape covers of a box, against what it should.
func TestCornerShapes(t *testing.T) {
	inf := math.Inf(1)
	for _, c := range []struct {
		k    float64
		want float64 // of 100×100 with 40px corners
	}{{0, 10000 - 4*800}, {-inf, 10000 - 4*1600}, {-1, 10000 - 4*1600*math.Pi/4}, {1, 10000 - 4*1600*(1-math.Pi/4)}, {inf, 10000}} {
		r := [2]float32{40, 40}
		ct := &contour{corners{r, r, r, r}, [4]float64{c.k, c.k, c.k, c.k}, 100, 100}
		cv := icon.NewCanvas(100, 100)
		sum := 0.0
		for _, v := range ct.cover(cv, [4]float32{}, icon.Identity) {
			sum += float64(v)
		}
		if math.Abs(sum-c.want) > 25 {
			t.Errorf("superellipse(%v) covers %.0f px, want %.0f", c.k, sum, c.want)
		}
		if ct.has(1, 1, [4]float32{}) != (c.k == inf) || !ct.has(50, 50, [4]float32{}) {
			t.Errorf("superellipse(%v): a hit in the wrong place", c.k)
		}
	}
	// Notches opposite each other that would overlap get smaller.
	p, doc := lay(t, `<style>div{width:80px;height:60px;border-radius:80px 0/60px 0;corner-shape:notch}</style><div id=a></div>`, 400)
	b := boxOf(t, p, doc, "a")
	if c := cornersOf(b, b.W, b.H); abs(c[0][0]-40) > 0.01 || abs(c[2][1]-30) > 0.01 {
		t.Errorf("opposite notches are %v", c)
	}
}
