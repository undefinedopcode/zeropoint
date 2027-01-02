package text

import (
	"math"
	"strings"
	"testing"
)

// Exact text's letters are as wide as the font has them, not in 64ths of a
// pixel: a line of them doesn't drift.
func TestExactWidths(t *testing.T) {
	s := New(1024, nil)
	for _, str := range []string{"a", strings.Repeat("a", 200), strings.Repeat("Hello, World ", 20)} {
		big := s.Shape(str, Style{Size: 1024, Exact: true}).Width
		for _, size := range []float32{11, 14, 16, 13.5} {
			got, want := s.Shape(str, Style{Size: size, Exact: true}).Width, big*size/1024
			if math.Abs(float64(got-want)) > 0.005 {
				t.Errorf("%.20q at %v: %v wide, want %v", str, size, got, want)
			}
		}
	}
}
