package layout

import (
	"encoding/base64"
	"strings"
	"testing"
)

// A foreignObject in a group with a clip-path (Google's logo: a
// conic-gradient cut to a G) is masked by that clipPath, in its own
// box's space (its transform and x, y undone).
func TestForeignObjectClipped(t *testing.T) {
	p, _ := lay(t, `<!doctype html><body><svg viewBox="0 0 24 24" width="26" height="26"><clipPath id="c"><path d="M0 0h10v10z"/></clipPath><g style="clip-path:url(#c)"><foreignObject width="28" height="28" transform="translate(-2,-2)"><div style="width:100%;height:100%;background:red"></div></foreignObject></g></svg>`, 400)
	var fo *Box
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.foreign != nil {
			fo = b
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(p.Root)
	if fo == nil || len(fo.Style.Mask) != 1 {
		t.Fatal("the foreignObject has no mask")
	}
	u := fo.Style.Mask[0].Image.URL
	d, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(u, "data:image/svg+xml;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	m := string(d)
	for _, want := range []string{`<clipPath id="c">`, `clip-path="url(#c)"`, `matrix(1 0 0 1 2 2)`, `width="28"`} {
		if !strings.Contains(m, want) {
			t.Errorf("mask lacks %s: %s", want, m)
		}
	}
	p, _ = lay(t, `<!doctype html><body><svg width="26" height="26"><foreignObject width="28" height="28"><div></div></foreignObject></svg>`, 400)
	fo = nil
	walk(p.Root)
	if fo == nil || len(fo.Style.Mask) != 0 {
		t.Error("an unclipped foreignObject is masked")
	}
}
