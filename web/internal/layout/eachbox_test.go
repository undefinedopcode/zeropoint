package layout

import (
	"strings"
	"testing"
)

// Each box is come to once, however deep inline-blocks are in each other
// (they're in lines, and their parents' children).
func TestEachBoxOnce(t *testing.T) {
	p, _ := lay(t, page+strings.Repeat(`<span style="display:inline-block">a`, 18)+strings.Repeat(`</span>`, 18), 600)
	n, seen := 0, map[*Box]int{}
	p.eachBox(func(b *Box) bool {
		if n++; seen[b] == 0 && b.Node != nil && b.Kind != Text {
			seen[b] = 1
		} else {
			seen[b]++
		}
		return n < 1<<16
	})
	for b, k := range seen {
		if k > 1 {
			t.Fatalf("a box (%v) come to %d times, %d in all", b.Kind, k, n)
		}
	}
	if len(seen) < 36 {
		t.Errorf("%d boxes; want all", len(seen))
	}
}
