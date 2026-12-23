package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// What holds something with mix-blend-mode is a group of its own if it's
// a stacking context, and a page with no background is one too.
func TestBlendGroups(t *testing.T) {
	p, doc := lay(t, `<!doctype html><body><div id=a style="opacity:.5"><div><p id=p style="mix-blend-mode:multiply">x</p></div></div>
<div id=b style="isolation:isolate"><div style="opacity:.9"><p style="mix-blend-mode:screen">x</p></div></div>`, 400)
	box := func(id string) *Box { return p.BoxOf(doc.ByID(id)) }
	if !blendsIn(box("a")) || blendsIn(box("b")) || blendsIn(box("p")) {
		t.Errorf("blendsIn: a %v, b %v, p %v; want only a", blendsIn(box("a")), blendsIn(box("b")), blendsIn(box("p")))
	}
	if !p.bare() || blendsIn(p.Root) {
		t.Errorf("bare %v, mixing in the root %v; want true, false", p.bare(), blendsIn(p.Root))
	}
	if p, _ := lay(t, `<!doctype html><body style="background:#fff"><p style="mix-blend-mode:hue">x</p>`, 400); p.bare() || !blendsIn(p.Root) {
		t.Errorf("bare %v, mixing in the root %v; want false, true", p.bare(), blendsIn(p.Root))
	}
}

func TestBlendOf(t *testing.T) {
	for k, want := range map[string]render.Blend{"normal": 0, "": 0, "multiply": 1, "soft-light": 9, "luminosity": 15, "plus-lighter": 0} {
		if got := blendOf(k); got != want {
			t.Errorf("%q: %d, want %d", k, got, want)
		}
	}
}
