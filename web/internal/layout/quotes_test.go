package layout

import (
	"os"
	"strings"
	"testing"
)

// TestQuotes puts the quotation marks round nested <q>s that Chrome does,
// in each language (testdata/quotes.txt), and those quotes says.
func TestQuotes(t *testing.T) {
	marks := func(src string) string {
		pg, _ := lay(t, src, 800)
		var out []string
		var walk func(b *Box)
		walk = func(b *Box) {
			if b.Kind == Text && b.Parent.Pseudo != "" {
				out = append(out, b.Text)
			}
			for _, k := range b.Children {
				walk(k)
			}
		}
		walk(pg.Root)
		return strings.Join(out, " ")
	}
	b, err := os.ReadFile("testdata/quotes.txt")
	if err != nil {
		t.Fatal(err)
	}
	const three = "<q>a<q>b<q>c</q></q></q>"
	for row := range strings.Lines(string(b)) {
		lang, want, _ := strings.Cut(strings.TrimSpace(row), "\t")
		if got := marks(`<p lang="` + lang + `">` + three); got != want {
			t.Errorf("%s: got %s, want %s", lang, got, want)
		}
	}
	if got := marks(`<p lang=fr style='quotes: "<" ">" "(" ")"'>` + three); got != "< ( ( ) ) >" {
		t.Errorf("its own: got %s", got)
	}
	if got := marks(`<p style="quotes: none">` + three); got != "" {
		t.Errorf("none: got %s", got)
	}
}
