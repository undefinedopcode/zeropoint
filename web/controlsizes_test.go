package web

import (
	"os"
	"strings"
	"testing"
)

// TestControlSizes has form controls and images as wide and as tall as
// Chrome's in blocks, grids and flex containers, however they're styled
// (testdata/controlsizes.html, whose answers are Chrome's).
func TestControlSizes(t *testing.T) {
	src, err := os.ReadFile("testdata/controlsizes.html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/controlsizes.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(string(src)), "https://e.com/")
	got := strings.Split(eval(t, z, `document.getElementById("o").textContent`), "\n")
	exp := strings.Split(strings.TrimSpace(string(want)), "\n")
	if len(got) != len(exp) {
		t.Fatalf("%d cases, want %d", len(got), len(exp))
	}
	for i, w := range exp {
		if got[i] != w {
			t.Errorf("got %s, want %s", got[i], w)
		}
	}
}
