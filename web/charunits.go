package web

import (
	"unicode/utf16"

	"github.com/go-text/typesetting/segmenter"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

// charUnits is how many UTF-16 units of s Delete (fwd) or Backspace takes
// from offset: a whole character and what's on it forwards, and
// text.BackspaceRunes' backwards.
func charUnits(s string, offset int, fwd bool) int {
	units := utf16.Encode([]rune(s))
	offset = max(0, min(offset, len(units)))
	size := func(rs []rune) (n int) {
		for _, r := range rs {
			n += utf16.RuneLen(r)
		}
		return n
	}
	var seg segmenter.Segmenter
	if fwd {
		// (a window: characters aren't long)
		seg.Init(utf16.Decode(units[offset:min(len(units), offset+256)]))
		if g := seg.GraphemeIterator(); g.Next() {
			return max(1, size(g.Grapheme().Text))
		}
		return 1
	}
	seg.Init(utf16.Decode(units[max(0, offset-256):offset]))
	var last []rune
	for g := seg.GraphemeIterator(); g.Next(); {
		last = g.Grapheme().Text
	}
	return max(1, size(last[len(last)-text.BackspaceRunes(last):]))
}
