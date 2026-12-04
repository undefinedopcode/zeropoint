package web

import (
	"os"
	"testing"
	"time"
)

// TestAPISurface runs apisurface/index.html in the engine and writes
// what it found to $ZP_SURFACE, to compare with a browser's
// (apisurface/compare.py). Without ZP_SURFACE it only checks the page
// runs.
func TestAPISurface(t *testing.T) {
	page, err := os.ReadFile("apisurface/index.html")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, &site{pages: map[string]string{"https://surface.test/": string(page)}}, "https://surface.test/")
	z.Settle(testText, 1280, 800, 5*time.Second)
	got := eval(t, z, `typeof surface === "string" ? surface : "not run: " + document.getElementById("status").textContent`)
	if len(got) < 1000 {
		t.Fatalf("the page: %s", got)
	}
	if out := os.Getenv("ZP_SURFACE"); out != "" {
		if err := os.WriteFile(out, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
