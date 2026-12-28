package web

import (
	"os"
	"strings"
	"testing"
)

// TestFirstLetter and TestFirstLine find the first letters and lines
// Chrome does (testdata/firstletter.html and firstline.html write what
// they find).
func TestFirstLetter(t *testing.T) { asRecorded(t, "firstletter") }

func TestFirstLine(t *testing.T) { asRecorded(t, "firstline") }

func asRecorded(t *testing.T, name string) {
	page, err := os.ReadFile("testdata/" + name + ".html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(string(page)), "https://e.com/")
	got := strings.Split(eval(t, z, `document.getElementById("o").textContent`), "\n")
	for i, w := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		// (the letters; the heights go by the fonts)
		cut := func(s string) string { return s[:strings.LastIndex(s, " ")] }
		if i >= len(got) || cut(got[i]) != cut(w) {
			t.Errorf("%d: got %v, want %s", i, got[min(i, len(got)-1)], w)
		}
	}
}

// TestFirstLetterRestyled keeps a first letter right as its page changes.
func TestFirstLetterRestyled(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>p::first-letter{font-size:40px;float:left} p.g::first-letter{color:#010203}
		.n::first-letter{font-size:16px;float:none}</style><p id=p><a id=a>Word</a> more</p>`), "https://e.com/")
	const h = `(() => { const t = a.firstChild, r = document.createRange(), hs = [];
		for (let i = 0; i < 2; i++) { r.setStart(t, i); r.setEnd(t, i+1); hs.push(r.getBoundingClientRect().height > 30 ? 1 : 0) }
		return hs.join("") + getComputedStyle(p, "::first-letter").color })()`
	for _, c := range [][2]string{
		{``, "10rgb(0, 0, 0)"},
		{`a.style.color = "red"`, "10rgb(0, 0, 0)"},
		{`p.className = "g"`, "10rgb(1, 2, 3)"},
		{`a.firstChild.data = "“Quote”"`, "11rgb(1, 2, 3)"},
		{`p.className = "n"`, "00rgb(0, 0, 0)"},
		{`p.className = ""; a.firstChild.data = "Again"`, "10rgb(0, 0, 0)"},
		{`p.style.color = "rgb(9, 9, 9)"`, "10rgb(9, 9, 9)"},
	} {
		if got := eval(t, z, c[0]+";"+h); got != c[1] {
			t.Errorf("%s: got %s, want %s", c[0], got, c[1])
		}
	}
}

// TestFirstLineRestyled keeps a first line right as its page changes.
func TestFirstLineRestyled(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>p{width:min-content} p::first-line{font-size:40px;color:#010203} .n::first-line{font-size:16px}</style>
		<p id=p><a id=a>One two</a> three</p>`), "https://e.com/")
	const h = `(() => { const t = a.firstChild, r = document.createRange(), hs = [];
		for (const i of [0, t.length-1]) { r.setStart(t, i); r.setEnd(t, i+1); hs.push(r.getBoundingClientRect().height > 30 ? 1 : 0) }
		return hs.join("") + (a.offsetWidth > 40 ? "w" : "") })()`
	for _, c := range [][2]string{
		{``, "10w"},
		{`a.style.color = "red"`, "10w"},
		{`p.style.width = "500px"`, "11w"},
		{`p.className = "n"`, "00w"},
		{`p.className = ""; p.style.width = ""`, "10w"},
		{`a.firstChild.data = "Again and again"`, "10w"},
	} {
		if got := eval(t, z, c[0]+";"+h); got != c[1] {
			t.Errorf("%s: got %s, want %s", c[0], got, c[1])
		}
	}
}
