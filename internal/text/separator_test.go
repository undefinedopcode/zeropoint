package text

import "testing"

// A paragraph separator (U+2029) in text, where a direction's forced or
// the text goes both ways, is shaped without a panic, and every rune has
// its place.
func TestParagraphSeparator(t *testing.T) {
	s := New(1024, nil)
	for _, str := range []string{"\u2029", "a\u2029b", "א \u2029 ב", "א + - × ÷ \u00a0\u2029\u00a0 + - × ÷ ת", "\u2029\u2029א", "a\u2028ב", "א\u0085b"} {
		for _, d := range []Dir{DirAuto, DirLTR, DirRTL} {
			b := s.Shape(str, Style{Size: 16, Dir: d})
			if len(b.Lines) == 0 {
				t.Errorf("%q: no lines", str)
				continue
			}
			for i := range []rune(str) {
				b.Lines[0].CaretX(i)
			}
		}
	}
}
