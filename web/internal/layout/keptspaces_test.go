package layout

import (
	"math"
	"testing"
)

// White space that's kept (white-space: pre-wrap) is on its line where it
// ends one, as Chrome has it: content at a paragraph's end, as far as
// there's room; hanging where the line wrapped; and none of it overflows.
func TestKeptSpaces(t *testing.T) {
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 0.6 }
	p, doc := lay(t, page+`<pre style="margin:0"><span id=m>aaaaaaaaaa</span></pre>`, 600)
	r, _ := p.RectOf(doc.ByID("m"))
	ch := r[2] / 10 // (a character's width, as wide in all of them)
	for _, c := range []struct {
		name, css, text string
		x, w            float32 // the text's box, in characters
		lines           int
	}{
		{"at the end", "pre-wrap;text-align:right", "ab  ", 6, 4, 1},
		{"nothing else", "pre-wrap;text-align:right", "  ", 8, 2, 1},
		{"where there's no room for all of them", "pre-wrap;text-align:right", "abcdefgh    ", 0, 12, 1},
		{"where the line wraps", "pre-wrap;text-align:right", "abcdef  ghij", 4, 8, 2},
		{"right to left", "pre-wrap;direction:rtl", "ab  ", 6, 4, 1},
		{"break-spaces", "break-spaces", "abcdefghi   ", 0, 10, 2},
		{"a new line", "pre-wrap", "ab \n \nab", 0, 3, 3},
	} {
		p, doc := lay(t, page+`<pre id=b style="margin:0;width:10ch;overflow:auto;white-space:`+c.css+`"><span id=a>`+c.text+`</span></pre>`, 600)
		b, _ := p.RectOf(doc.ByID("b"))
		a, _ := p.RectOf(doc.ByID("a"))
		if !near((a[0]-b[0])/ch, c.x) || !near(a[2]/ch, c.w) {
			t.Errorf("%s: at %.1f, %.1f wide; want %g and %g", c.name, (a[0]-b[0])/ch, a[2]/ch, c.x, c.w)
		}
		box := p.BoxOf(doc.ByID("b"))
		if n := len(box.Lines); n != c.lines {
			t.Errorf("%s: %d lines; want %d", c.name, n, c.lines)
		}
		if _, x := p.ScrollRange(box); x > 1 && c.css != "break-spaces" {
			t.Errorf("%s: can be scrolled by %g", c.name, x)
		}
	}
	// As wide as they need: the spaces count, but not at the least.
	for css, want := range map[string]float32{"max-content": 6, "min-content": 4} {
		p, doc := lay(t, page+`<pre id=b style="margin:0;white-space:pre-wrap;width:`+css+`">abcd  </pre>`, 600)
		if b, _ := p.RectOf(doc.ByID("b")); !near(b[2]/ch, want) {
			t.Errorf("%s: %.1f characters; want %g", css, b[2]/ch, want)
		}
	}
}

// A <wbr> is a place to break the line, whatever white-space says, and
// nothing else; spaces collapse past it.
func TestWbr(t *testing.T) {
	for _, c := range []struct {
		html  string
		lines int
		text  string
	}{
		{"aaaa<wbr>bbbb", 2, ""},
		{"<span style='white-space:nowrap'>aaaa<wbr>bbbb</span>", 2, ""},
		{"<span style='word-break:keep-all'>aaaa<b><wbr></b>bbbb</span>", 2, ""},
		{"aa<wbr>bb", 1, "aabb"},
		{"a <wbr> b", 1, "a b"},
		{"aaaa<wbr style='display:none'>bbbb", 1, "aaaabbbb"},
	} {
		p, doc := lay(t, page+`<div id=b style="font:16px monospace;width:5ch">`+c.html+`</div>`, 600)
		if n := len(p.BoxOf(doc.ByID("b")).Lines); n != c.lines {
			t.Errorf("%s: %d lines; want %d", c.html, n, c.lines)
		}
		if got := p.Text(p.All()); c.text != "" && got != c.text {
			t.Errorf("%s: the text is %q; want %q", c.html, got, c.text)
		}
	}
}

// As many characters as a width in ch says fit in it.
func TestAsManyFit(t *testing.T) {
	for _, size := range []string{"13px", "16px", "20px", "32px", "33.3px"} {
		p, doc := lay(t, page+`<div id=b style="font:`+size+` monospace;width:4ch;white-space:break-spaces">123    8</div>`, 600)
		if n := len(p.BoxOf(doc.ByID("b")).Lines); n != 2 {
			t.Errorf("%s: %d lines; want 2", size, n)
		}
	}
}
