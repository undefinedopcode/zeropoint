package svg

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// A <clipPath>'s shapes are cut to their own clip-paths, and it's turned by
// a transform in its style.
func TestClipInClip(t *testing.T) {
	d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg">
<clipPath id="a"><rect x="50" y="50" width="100" height="100"/></clipPath>
<clipPath id="b"><rect width="80" height="80" clip-path="url(#a)"/><rect x="150" width="20" height="20"/></clipPath>
<clipPath id="c" style="transform:scale(10) translate(5px,5px)"><rect width="10" height="10"/></clipPath></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   string
		x, y int
		in   bool
	}{{"b", 60, 60, true}, {"b", 20, 20, false}, {"b", 100, 100, false}, {"b", 160, 10, true}, {"c", 60, 60, true}, {"c", 20, 20, false}, {"c", 140, 140, true}} {
		cl := d.ClipOf(c.id, 200, 200)
		if got := cl.Has(float64(c.x)+.5, float64(c.y)+.5); got != c.in {
			t.Errorf("%s has %d,%d: %v", c.id, c.x, c.y, got)
		}
		if cov := cl.Cover(icon.NewCanvas(200, 200), icon.Identity)[c.y*200+c.x]; (cov > 0.5) != c.in {
			t.Errorf("%s covers %g of %d,%d", c.id, cov, c.x, c.y)
		}
	}
}
