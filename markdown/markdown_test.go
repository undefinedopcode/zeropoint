package markdown

import (
	"os"
	"strings"
	"testing"

	"github.com/yuin/goldmark/ast"

	zp "github.com/undefinedopcode/zeropoint"
)

func TestSlug(t *testing.T) {
	b := &builder{slugs: map[string]int{}}
	for _, c := range []struct{ in, want string }{
		{"Getting started", "getting-started"},
		{"What's new in 0.3?", "whats-new-in-03"},
		{"Getting started", "getting-started-1"},
		{"API: zp.Span", "api-zpspan"},
	} {
		if got := b.slug(c.in); got != c.want {
			t.Errorf("slug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestInlines(t *testing.T) {
	src := []byte("A **bold** and *it* `code` ~~gone~~ [link](x.md) <https://e.com>\nnext")
	doc := parse(src)
	b := &builder{t: &zp.DarkTheme, src: src, slugs: map[string]int{}}
	spans := b.inlines(doc.FirstChild(), zp.Span{})
	want := []zp.Span{
		{Text: "A "}, {Text: "bold", Bold: true}, {Text: " and "}, {Text: "it", Italic: true}, {Text: " "},
		{Text: "code", Code: true}, {Text: " "}, {Text: "gone", Strike: true}, {Text: " "},
		{Text: "link", Link: "x.md"}, {Text: " "}, {Text: "https://e.com", Link: "https://e.com"}, {Text: " "}, {Text: "next"},
	}
	if len(spans) != len(want) {
		t.Fatalf("got %d spans %+v", len(spans), spans)
	}
	for i := range want {
		if spans[i] != want[i] {
			t.Errorf("span %d: %+v, want %+v", i, spans[i], want[i])
		}
	}
}

func TestCodeColours(t *testing.T) {
	src := []byte("```go\nfunc f() {}\n```\n")
	var asked string
	b := &builder{t: &zp.DarkTheme, src: src, slugs: map[string]int{}, o: Options{Syntax: func(lang string) zp.Syntax {
		asked = lang
		return nil
	}}}
	doc := parse(src)
	if b.code(doc.FirstChild(), string(doc.FirstChild().(*ast.FencedCodeBlock).Language(src))) == nil || asked != "go" {
		t.Fatalf("asked for %q's syntax; want go", asked)
	}
}

func TestHTMLImages(t *testing.T) {
	src := []byte("<p align=\"center\">\n  <img src=\"docs/logo.png\" alt=\"Logo\" width=\"200\">\n</p>\n\n<!-- a comment -->\n")
	var loaded []string
	b := &builder{t: &zp.DarkTheme, src: src, slugs: map[string]int{}, o: Options{Image: func(s string) *zp.ImageData {
		loaded = append(loaded, s)
		return nil
	}}}
	doc := parse(src)
	n := 0
	for k := doc.FirstChild(); k != nil; k = k.NextSibling() {
		if b.block(k) != nil {
			n++
		}
	}
	if n != 1 || len(loaded) != 1 || loaded[0] != "docs/logo.png" {
		t.Fatalf("%d blocks shown, images %v; want the logo alone (the comment shows nothing)", n, loaded)
	}
}

func TestExpandTabs(t *testing.T) {
	if got := expandTabs("\tx\ty"); got != "    x   y" {
		t.Fatalf("%q", got)
	}
}

// TestViews builds views of real documents, to catch panics on what
// READMEs throw at it.
func TestViews(t *testing.T) {
	for _, f := range []string{"../DESIGN.md", "../README.md", "../docs/macos-controls.html"} {
		src, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if e := View(&zp.DarkTheme, "doc", string(src), Options{}); e == nil {
			t.Errorf("%s: no view", f)
		}
	}
	tricky := strings.Join([]string{
		"* a\n\n  * b\n    1. c\n", "> > nested\n> quote", "| a |\n|---|\n| 1 | 2 | 3 |", "[ref]\n\n[ref]: x.md",
		"- [ ] \n", "```\n```", "<details><summary>More</summary>\n\nhidden\n</details>", "![](missing.png)",
		"Setext\n===", "\\*not em\\*", "a  \nb", "&copy; &amp;",
	}, "\n\n")
	View(&zp.DarkTheme, "doc", tricky, Options{})
}

func TestKbd(t *testing.T) {
	src := []byte("Press <kbd>Ctrl</kbd>+<kbd>C</kbd>.")
	b := &builder{t: &zp.DarkTheme, src: src, slugs: map[string]int{}}
	spans := b.inlines(parse(src).FirstChild(), zp.Span{})
	var got []string
	for _, s := range spans {
		if s.Code {
			got = append(got, s.Text)
		}
	}
	if strings.Join(got, ",") != "Ctrl,C" {
		t.Fatalf("code spans %v; want Ctrl and C", got)
	}
}

func TestDetails(t *testing.T) {
	for _, c := range []struct {
		name, src string
		n         int    // <details> made
		after     string // the text of the block after the last one taken, "" for none
	}{
		{"split", "<details>\n<summary>More</summary>\n\nhidden\n\n- a list\n\n</details>\n\nAfter\n", 1, "After"},
		{"one block", "<details><summary>More</summary>hidden</details>\n\nAfter\n", 1, "After"},
		{"nested", "<details>\n<summary>Outer</summary>\n\nx\n\n<details>\n<summary>Inner</summary>\n\ny\n\n</details>\n\nz\n\n</details>\n\nAfter\n", 2, "After"},
		{"unclosed", "<details>\n<summary>More</summary>\n\nhidden to the end\n", 1, ""},
	} {
		src := []byte(c.src)
		b := &builder{t: &zp.DarkTheme, id: "doc", src: src, slugs: map[string]int{}}
		doc := parse(src)
		first := doc.FirstChild().(*ast.HTMLBlock)
		_, last := b.details(first, b.htmlSrc(first))
		if b.nd != c.n {
			t.Errorf("%s: %d details, want %d", c.name, b.nd, c.n)
		}
		after := ""
		if last != nil && last.NextSibling() != nil {
			after = string(last.NextSibling().Text(src))
		}
		if after != c.after {
			t.Errorf("%s: then %q, want %q", c.name, after, c.after)
		}
	}
	for attrs, open := range map[string]bool{"": false, " open": true, ` open=""`: true, ` class="opened"`: false, " OPEN class=x": true} {
		if openAttr.MatchString(attrs) != open {
			t.Errorf("%q: open %v", attrs, !open)
		}
	}
	View(&zp.DarkTheme, "doc", "<details open>\n<summary><b>Bold</b> summary</summary>\n\nbody\n</details>", Options{})
}
