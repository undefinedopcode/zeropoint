package web

import (
	_ "embed"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/caretmove.txt
var caretMoves string

// The caret moves by words, sentences, lines and paragraphs as recorded
// from Chrome (but where it looks words up in a dictionary, and selections
// reaching from outside an editor into it).
func TestCaretMoves(t *testing.T) {
	for _, p := range strings.Split(caretMoves, "== page\n")[1:] {
		page, want, _ := strings.Cut(p, "== chrome\n")
		// (fonts of the tests' own: the lines are broken by width in ch)
		z := scripted(t, onePage(page), "https://e.com/")
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		got := map[string]string{}
		for _, l := range strings.Split(eval(t, z, `L.join("\n")`), "\n") {
			k, v, _ := strings.Cut(l, ": ")
			if v == "" {
				k, v = l, "y"
			}
			got[k] = v
		}
		for _, w := range strings.Split(strings.TrimSpace(want), "\n") {
			k, v, _ := strings.Cut(w, ": ")
			if v == "" {
				k, v = w, "y"
			}
			if got[k] != v {
				t.Errorf("%s:\n got %s\nwant %s", k, got[k], v)
			}
		}
	}
}

func TestSentenceStops(t *testing.T) {
	for s, want := range map[string]int{
		"One. Two? Three!": 3, "It's e.g. this one. Yes": 2, "3.14 is it.": 1, "He said \"No.\" Then left.": 2, "一。二！三": 3, "": 0, "no stop": 1,
	} {
		if got := sentenceStops(s); len(got) != want {
			t.Errorf("%q: %v, want %d", s, got, want)
		}
	}
}
