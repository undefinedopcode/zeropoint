package text

import (
	"bytes"
	"testing"

	"github.com/go-text/typesetting/font"
)

// The installed fonts are found by the names they have; one of a
// collection is a file of its own.
func TestLocalFont(t *testing.T) {
	if LocalFont("No Such Font At All") != nil {
		t.Error("a font that isn't there")
	}
	seen := map[bool]int{}
	for name, loc := range localFonts() {
		coll := loc.Index > 0
		if seen[coll] >= 5 {
			continue
		}
		seen[coll]++
		b := LocalFont(name)
		if _, err := font.ParseTTF(bytes.NewReader(b)); err != nil {
			t.Errorf("%s (%v): %v", name, loc, err)
		}
	}
	t.Log(seen)
}
