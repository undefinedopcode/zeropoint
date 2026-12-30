package web

import (
	_ "embed"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/shadowselection.txt
var shadowSelections string

// Selections with ends in shadow trees: what scripts are told of them,
// getComposedRanges, and scripts moving the ends of their range, as
// recorded from Chrome (but the text of one across trees, and modify).
func TestShadowSelection(t *testing.T) {
	pages := strings.Split(shadowSelections, "== page\n")[1:]
	for _, p := range pages {
		page, want, _ := strings.Cut(p, "== chrome\n")
		z := scripted(t, onePage(page), "https://e.com/")
		got := strings.Split(eval(t, z, `L.join("\n")`), "\n")
		for i, w := range strings.Split(strings.TrimSpace(want), "\n") {
			if i >= len(got) || got[i] != w {
				t.Errorf("%d of %d:\n got %s\nwant %s", i, len(got), strings.Join(got[min(i, len(got)):min(i+1, len(got))], ""), w)
			}
		}
	}
	// the text across trees
	z := scripted(t, onePage(`<!doctype html><body><p id=a>before</p><div id=h></div><script>h.attachShadow({mode:"open"}).innerHTML="<p>inside</p>"; getSelection().setBaseAndExtent(a.firstChild, 2, h.shadowRoot.firstChild.firstChild, 3)</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 0)
	if got := eval(t, z, `getSelection().toString().replace(/\n+/g, "|")`); got != "fore|ins" {
		t.Errorf("text %q", got)
	}
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	z.scriptHighlight()
	if got := strings.Join(strings.Fields(z.SelectedText()), "|"); got != "fore|ins" {
		t.Errorf("highlighted %q", got)
	}
}
