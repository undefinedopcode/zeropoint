package web

import (
	"os"
	"strings"
	"testing"
)

// TestControlSizes has form controls and images as wide and as tall as
// Chrome's in blocks, grids and flex containers, however they're styled
// (testdata/controlsizes.html, whose answers are Chrome's).
func TestControlSizes(t *testing.T) { sizesAsChrome(t, "controlsizes.html", "controlsizes.txt", false) }

// TestHeights has percentage heights in table cells, tables' and cells'
// least and most sizes, and quirks mode's percentages, as Chrome has them.
func TestHeights(t *testing.T) {
	sizesAsChrome(t, "heights.html", "heights.txt", false)
	sizesAsChrome(t, "heights.html", "heights-quirks.txt", true)
}

// TestScrollSizes has scrollWidth and scrollHeight as Chrome has them, by
// what's in a box: margins, padding, what's transformed, placed or clipped.
func TestScrollSizes(t *testing.T) { sizesAsChrome(t, "scrollsizes.html", "scrollsizes.txt", false) }

// TestUnscrolledSizes has the scroll sizes of boxes in each writing mode and
// direction as in Chrome, those that don't scroll too.
func TestUnscrolledSizes(t *testing.T) {
	sizesAsChrome(t, "unscrolledsizes.html", "unscrolledsizes.txt", false)
}

// TestEventPlaces has mouse and pointer events where Chrome has them: in
// whole pixels or not, in their targets and layers, transformed ones too;
// and pens lean as they do there.
func TestEventPlaces(t *testing.T) {
	sizesAsChrome(t, "eventplaces.html", "eventplaces.txt", false)
	sizesAsChrome(t, "eventlayers.html", "eventlayers.txt", false)
}

// TestPageSizes has a page as big, and scrolled as far, as in Chrome, by
// what's in it and its overflow.
func TestPageSizes(t *testing.T) { sizesAsChrome(t, "pagesizes.html", "pagesizes.txt", false) }

// TestMargins has margins collapse as in Chrome: those of what's empty,
// beside floats and at a cell's end, and those quirks mode leaves out of
// cells and <body>.
func TestMargins(t *testing.T) {
	sizesAsChrome(t, "margins.html", "margins.txt", false)
	sizesAsChrome(t, "margins.html", "margins-quirks.txt", true)
}

// sizesAsChrome runs a page of testdata that measures things (in quirks
// mode: without its doctype) and compares what it finds with Chrome's
// answers.
func sizesAsChrome(t *testing.T, page, answers string, quirks bool) {
	t.Helper()
	src, err := os.ReadFile("testdata/" + page)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/" + answers)
	if err != nil {
		t.Fatal(err)
	}
	html := string(src)
	if quirks {
		html = strings.TrimPrefix(html, "<!doctype html>")
	}
	z := scripted(t, onePage(html), "https://e.com/")
	got := strings.Split(eval(t, z, `document.getElementById("o").textContent`), "\n")
	exp := strings.Split(strings.TrimSpace(string(want)), "\n")
	if len(got) != len(exp) {
		t.Fatalf("%s: %d cases, want %d", answers, len(got), len(exp))
	}
	for i, w := range exp {
		if got[i] != w {
			t.Errorf("%s: got %s, want %s", answers, got[i], w)
		}
	}
}
