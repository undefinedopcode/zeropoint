package casing

import (
	_ "embed"
	"slices"
	"strings"
	"testing"
)

//go:embed testdata/chrome.txt
var chrome string

// Case changes as Chrome changes it.
func TestChromeCase(t *testing.T) {
	n := 0
	for _, l := range strings.Split(strings.TrimSpace(chrome), "\n") {
		if strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.SplitN(l, "|", 3)
		// (the text can have a ": " of its own only after the first)
		src, want, ok := strings.Cut(f[2], ": ")
		if !ok {
			t.Fatalf("no result: %q", l)
		}
		out, from := Transform([]rune(src), f[0], strings.Replace(f[1], "und", "", 1), 0)
		if string(out) != want {
			t.Errorf("%s %s %q: %q; want %q", f[0], f[1], src, string(out), want)
		}
		if len(from) != len(out) || !slices.IsSorted(from) || len(from) > 0 && from[len(from)-1] >= len([]rune(src)) {
			t.Errorf("%s %s %q: from %v", f[0], f[1], src, from)
		}
		n++
	}
	if n < 50 {
		t.Errorf("only %d cases", n)
	}
}

// A word goes on from what's before.
func TestGoesOn(t *testing.T) {
	for _, c := range []struct {
		before rune
		in     string
		out    string
	}{{0, "ab", "Ab"}, {'x', "ab cd", "ab Cd"}, {' ', "ab", "Ab"}, {'-', "ab", "Ab"}, {'x', "'s", "'s"}} {
		if got, _ := Transform([]rune(c.in), "capitalize", "", c.before); string(got) != c.out {
			t.Errorf("%q after %q: %q; want %q", c.in, c.before, string(got), c.out)
		}
	}
	if r := Last([]rune("ab\u0301"), 0); r != 'b' {
		t.Errorf("last: %q", r)
	}
}

func TestMath(t *testing.T) {
	for r, want := range map[rune]rune{'a': 0x1d44e, 'h': 0x210e, 'Z': 0x1d44d, 'ı': 0x1d6a4, 'ω': 0x1d714, '∂': 0x1d715, 'ϖ': 0x1d71b, 'é': 'é', '1': '1', 'Ω': 0x1d6fa} {
		if got := Math(r); got != want {
			t.Errorf("%q: %x; want %x", r, got, want)
		}
	}
}
