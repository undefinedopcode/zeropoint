//go:build !sobek

package web

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Images with loading=lazy are asked for once they're near the view, or
// not lazy any more, sizes=auto going by their width then; those not
// shown never are.
func TestLazyImages(t *testing.T) {
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="3"/>`
	pages := map[string]string{"https://v.test/": `<!doctype html><style>body { margin: 0 } #w { width: 60px } #w img { width: 100% }</style>
<div id=w><img loading=lazy sizes=auto srcset="a.svg 100w, b.svg 900w"></div>
<img loading=lazy src=near.svg><img loading=lazy src=none.svg hidden><div style="height: 4000px"></div>
<img id=far loading=lazy src=far.svg width=30><div style="height: 4000px"></div><img id=eager loading=lazy src=eager.svg>
<script>var log = []; document.querySelectorAll("img").forEach(function (i) { i.onload = function () { log.push(i.currentSrc.replace(/.*\//, "")); }; });</script>`}
	heads := map[string]http.Header{}
	for _, n := range []string{"a", "b", "near", "none", "far", "eager"} {
		u := "https://v.test/" + n + ".svg"
		pages[u], heads[u] = svg, http.Header{"Content-Type": {"image/svg+xml"}}
	}
	s := &site{pages: pages, heads: heads}
	z := scripted(t, s, "https://v.test/")
	expect := func(what string, want ...string) {
		t.Helper()
		var got []string
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			z.relayout()
			got = strings.Fields(eval(t, z, `log.join(" ")`))
			slices.Sort(got)
			if slices.Equal(got, want) {
				break
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: loaded %q, want %q", what, got, want)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		n := 0
		for _, r := range s.asked {
			if r.Dest == "image" && strings.HasSuffix(r.URL.Path, ".svg") {
				n++
			}
		}
		if n != len(want) {
			t.Errorf("%s: %d images asked for, want %d", what, n, len(want))
		}
	}
	expect("at first", "a.svg", "near.svg")
	if got := eval(t, z, `[far.complete, far.currentSrc, far.width, far.naturalWidth].join()`); got != "false,,30,0" {
		t.Errorf("held: %s", got)
	}
	eval(t, z, `eager.loading = "eager"; ""`)
	expect("made eager", "a.svg", "eager.svg", "near.svg")
	eval(t, z, `scrollTo(0, 3000); ""`)
	expect("scrolled", "a.svg", "eager.svg", "far.svg", "near.svg")
}
