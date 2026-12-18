//go:build !sobek

package web

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Boxes paint in CSS's stacking order (z-index, stacking contexts, the
// layers of each: backgrounds, floats, inline content, positioned
// boxes) as Chrome paints them: testdata/zorder/page.html's cases,
// probed with elementFromPoint, against what Chrome gave (chrome.txt).
func TestStackingMatchesChrome(t *testing.T) {
	page, err := os.ReadFile("testdata/zorder/page.html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/zorder/chrome.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(string(page)), "https://e.com/")
	z.Settle(testText, 800, 5200, 2*time.Second) // (Chrome's window: every case in view)
	got := map[string]string{}
	for _, l := range strings.Split(eval(t, z, `probe()`), "\n") {
		if f := strings.Fields(l); len(f) >= 3 {
			got[f[0]+" "+f[1]] = f[2]
		}
	}
	for _, l := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		f := strings.Fields(l)
		k := f[0] + " " + f[1]
		if got[k] != f[2] {
			t.Errorf("%s: Chrome has %s on top, we have %s", k, f[2], got[k])
		}
	}
}
