package fontscan

import (
	"testing"

	"github.com/go-text/typesetting/font"
)

func TestSharedFaces(t *testing.T) {
	c := NewFaceCache()
	var maps [3]*FontMap
	for i := range maps {
		fm := NewFontMap(quiet{})
		fm.ShareFaces(c)
		if err := fm.UseSystemFonts(t.TempDir()); err != nil {
			t.Skip("no system fonts:", err)
		}
		fm.SetQuery(Query{Families: []string{SansSerif}})
		maps[i] = fm
	}
	a, b := maps[0].ResolveFace('a'), maps[1].ResolveFace('a')
	if a == nil || a != b {
		t.Fatalf("faces %p and %p: want the one shared face", a, b)
	}
	if &maps[0].database[0] != &maps[1].database[0] {
		t.Error("each map has its own copy of the system index")
	}

	// A map's added fonts are its own.
	n := len(maps[2].database)
	maps[2].AddFace(a, Location{File: "added"}, font.Description{Family: "Added"})
	if len(maps[0].database) != n || len(maps[1].database) != n || len(maps[2].database) != n+1 {
		t.Errorf("databases %d, %d, %d after adding to the third", len(maps[0].database), len(maps[1].database), len(maps[2].database))
	}
	if &maps[2].database[0] == &maps[0].database[0] {
		t.Error("adding a face wrote into the shared index")
	}
	for s, ix := range maps[2].scriptMap {
		if len(maps[0].scriptMap[s]) != len(ix) && len(maps[0].scriptMap[s])+1 != len(ix) {
			t.Errorf("script %v: %d vs %d entries", s, len(maps[0].scriptMap[s]), len(ix))
		}
	}
	if maps[2].ResolveFace('a') == nil || maps[0].FontLocation(a.Font) == (Location{}) {
		t.Error("lost a face")
	}
}

type quiet struct{}

func (quiet) Printf(string, ...any) {}
