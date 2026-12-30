package web

import (
	_ "embed"
	"fmt"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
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

// A double click selects the word under it, or what's there between words,
// as recorded from Chrome.
func TestDoubleClickWords(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/30px monospace}div{white-space:pre;height:30px}</style><body><div>one two,  three.four don't</div><div>a_b foo@bar.com (x) 3.14</div><div>well-known... end  한국ab</div><div><b>bo</b>ld wo<i>rd</i> x</div><script>
function at(l,i){var w=document.createTreeWalker(document.querySelectorAll("div")[l],4),n;while(n=w.nextNode()){if(i<n.data.length){var r=new Range();r.setStart(n,i);r.setEnd(n,i+1);r=r.getBoundingClientRect();return [r.left,r.right].join()}i-=n.data.length}}</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	now := time.Now()
	for l, words := range [][]string{
		{"one", " ", "two", ",", "  ", "three", ".", "four", " ", "don't"},
		{"a_b", " ", "foo", "@", "bar", ".", "com", " ", "(", "x", ")", " ", "3.14"},
		{"well", "-", "known", ".", ".", ".", " ", "end", "  ", "한국", "ab"},
		{"bold", " ", "word", " ", "x"},
	} {
		i := 0
		for _, w := range words {
			for range []rune(w) {
				var x0, x1 float32
				fmt.Sscanf(eval(t, z, fmt.Sprintf("at(%d,%d)", l, i)), "%g,%g", &x0, &x1)
				for _, f := range []float32{0.2, 0.8} {
					now = now.Add(5 * time.Second)
					for k := range 2 {
						at := now.Add(time.Duration(k) * 80 * time.Millisecond)
						for _, a := range []zp.WebPointerAction{zp.WebPress, zp.WebRelease} {
							z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x0 + (x1-x0)*f, Y: float32(l*30 + 15), Time: at})
						}
					}
					if got := eval(t, z, "getSelection().toString()"); got != w {
						t.Errorf("line %d, character %d (%g): %q, want %q", l, i, f, got, w)
					}
				}
				i++
			}
		}
	}
}
