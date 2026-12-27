package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

func TestPaintOrder(t *testing.T) {
	for in, want := range map[string]string{"normal": "normal", "stroke fill": "stroke", "fill stroke": "fill",
		"stroke markers fill": "stroke markers", "markers stroke": "markers stroke", "markers fill": "markers", "fill fill": "", "10px": ""} {
		if got, _ := paintOrder(css.Tokenize(in)); got != want {
			t.Errorf("%s: %q, not %q", in, got, want)
		}
	}
}

func TestEmphasisValues(t *testing.T) {
	for in, want := range map[string]string{"dot open": "open dot", "filled dot": "dot", "open": "open", "dot circle": "", "open filled": ""} {
		if got, _ := emphasisShape(words(css.Tokenize(in))); got != want {
			t.Errorf("%s: %q, not %q", in, got, want)
		}
	}
	for r, want := range map[rune]bool{'a': true, '漢': true, ' ': false, '、': false, '。': false, '(': false, '&': true, '〽': true, '+': true} {
		if Emphasized(r) != want {
			t.Errorf("%q: %v", r, !want)
		}
	}
	for in, want := range map[string]string{"red 1px": "1px red", "1px": "1px"} {
		if got := Normalize("-webkit-text-stroke", css.Tokenize(in)); got != want {
			t.Errorf("%s: %q, not %q", in, got, want)
		}
	}
	e := Emphasis{Style: "filled"}
	if e.Mark(false) != '•' || e.Mark(true) != '﹅' {
		t.Error("filled's shape is the writing mode's")
	}
}
