package web

import (
	"os"
	"strings"
	"testing"
)

func usingFile(t *testing.T, name string) string {
	b, err := os.ReadFile("testdata/using/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func sameLines(t *testing.T, got, want string) {
	g, w := strings.Split(strings.TrimSpace(got), "\n"), strings.Split(strings.TrimSpace(want), "\n")
	if len(g) != len(w) {
		t.Errorf("%d lines, not %d", len(g), len(w))
	}
	for i := range min(len(g), len(w)) {
		if strings.TrimSpace(g[i]) != strings.TrimSpace(w[i]) {
			t.Errorf("%s\nnot %s", g[i], w[i])
		}
	}
}

// TestUsing is using, await using, DisposableStack, AsyncDisposableStack
// and SuppressedError, against Chrome: their properties, errors, stacks,
// and the order things happen in.
func TestUsing(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://example.com/api.html": usingFile(t, "api.html")}}, "https://example.com/api.html")
	waitJS(t, z, `window.done === true`)
	sameLines(t, eval(t, z, `o.textContent`), usingFile(t, "api.txt"))
}

// TestUsingRandom runs random functions with usings, against V8.
func TestUsingRandom(t *testing.T) {
	page := "<!doctype html><script>" + usingFile(t, "random.js") + "\nmain(7, 400).then(r => { window.res = r.join('\\n') })</script>"
	z := scripted(t, &site{pages: map[string]string{"https://example.com/": page}}, "https://example.com/")
	waitJS(t, z, `typeof window.res === "string"`)
	sameLines(t, eval(t, z, `window.res`), usingFile(t, "random.txt"))
}
