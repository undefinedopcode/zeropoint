package layout

import "testing"

// background-clip: text keeps to all the text in the box's flow, whatever
// layers it's in, but not to what's placed in it, as Chrome has it.
func TestClipTextLayers(t *testing.T) {
	glyphs := func(inner string) int {
		p, _ := lay(t, `<!DOCTYPE html><style>body{margin:0;font:20px/20px Arial}#c{color:transparent;background:green;background-clip:text}</style><div id=c>ab`+inner+`</div>`, 400)
		return len(painted(p, 1, 0).Glyphs)
	}
	none := glyphs("")
	if none == 0 {
		t.Fatal("no glyphs")
	}
	for _, c := range []struct {
		style string
		in    bool
	}{
		{"", true}, {"opacity:.5", true}, {"transform:translateX(20px)", true}, {"filter:blur(2px)", true},
		{"position:relative;z-index:1", true}, {"will-change:opacity", true}, {"position:absolute", false},
	} {
		// (nothing else draws them: they're transparent)
		if n := glyphs(`<div style="` + c.style + `">cd</div>`); (n > none) != c.in {
			t.Errorf("%q: %d glyphs, %d without it; want it in: %v", c.style, n, none, c.in)
		}
	}
}
