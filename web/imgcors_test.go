package web

import "testing"

// A crossorigin image of the page's own origin is asked for in cors mode
// too, with its cookies and no Origin.
func TestOwnImageCORS(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><script>var log = [];
for (const c of [null, "", "use-credentials"]) { const i = new Image(); if (c !== null) i.crossOrigin = c; i.onerror = () => log.push(c); i.src = "/" + (c === null ? "no" : c || "anon") + ".png"; }</script>`}}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.length == 3`)
	got := map[string]string{}
	s.mu.Lock()
	for _, r := range s.asked {
		got[r.URL.Path] = r.Mode + "|" + r.creds + "|" + r.Header.Get("Origin")
		if r.Anonymous {
			t.Errorf("%s without cookies", r.URL)
		}
	}
	s.mu.Unlock()
	for p, want := range map[string]string{"/no.png": "||", "/anon.png": "cors||", "/use-credentials.png": "cors|include|"} {
		if got[p] != want {
			t.Errorf("%s: %q, not %q", p, got[p], want)
		}
	}
}
