package zeropoint

import (
	"fmt"
	"testing"
)

// fileLinksIn are the file links fileRE and fileLink find in a line.
func fileLinksIn(text string, exists func(string) bool) []string {
	var out []string
	for _, m := range fileRE.FindAllStringSubmatchIndex(text, -1) {
		if l, ok := fileLink(text, m, exists); ok {
			s := l.url
			if l.line > 0 {
				s += fmt.Sprintf("@%d", l.line)
			}
			if l.col > 0 {
				s += fmt.Sprintf(",%d", l.col)
			}
			out = append(out, s)
		}
	}
	return out
}

func TestFileLinkPatterns(t *testing.T) {
	has := func(name string) bool { return name == "main.go" || name == "README.md" }
	for _, c := range []struct{ in, want string }{
		{"open /etc/hosts now", "[/etc/hosts]"},
		{"see ~/notes.txt.", "[~/notes.txt]"},
		{"./build.sh and ../lib/x.c", "[./build.sh ../lib/x.c]"},
		{"src/main.go:12:5: undefined: x", "[src/main.go@12,5]"},
		{"main.go:40: oops", "[main.go@40]"},
		{"ls: main.go README.md other.txt", "[main.go README.md]"}, // bare names that exist
		{"e.g. version 1.5 or v2.0", "[]"},                         // not names that exist
		{"mail me@example.com", "[]"},
		{"(cmd/zeropoint-demo/main.go)", "[cmd/zeropoint-demo/main.go]"},
		{"user@host:/srv/x", "[]"},                     // scp's, not this machine's
		{"git push origin main/topic", "[main/topic]"}, // a slash: a path to check
		{"just / and // and ./", "[]"},
	} {
		if got := fmt.Sprint(fileLinksIn(c.in, has)); got != c.want {
			t.Errorf("%q: %s, want %s", c.in, got, c.want)
		}
	}
	// Without exists, no bare names.
	if got := fileLinksIn("main.go", nil); len(got) != 0 {
		t.Errorf("bare name without a check: %v", got)
	}
}

func TestTerminalFileLinks(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).FileLinks(true, func(n string) bool { return n == "go.mod" }).
		W(Px(500)).H(Px(200)).Padding(4)).Align(Start))
	h.frame()
	ts := h.node("term").term
	ft.write(0, "x.go:3: see https://a.b/c/d.go")
	ft.write(1, "ls: go.mod  notes")
	ft.dirty = true
	h.w.sync()
	h.frame()
	l, ok := ts.linkAt(1, 0, true, nil)
	if !ok || !l.file || l.url != "x.go" || l.line != 3 || l.from != 0 || l.to != 6 {
		// "x.go" is a bare name: with no check here it isn't a link.
		if ok {
			t.Fatalf("bare name without a check: %+v", l)
		}
	}
	// The URL stays a URL; its path isn't a file of this machine's.
	links := ts.rowLinks(0, true, nil)
	if len(links) != 1 || links[0].file || links[0].url != "https://a.b/c/d.go" {
		t.Fatalf("row 0: %+v", links)
	}

	// ListLinks: every link, the one under the pointer marked.
	h.at((ts.ox+5*ts.cellW)/h.w.scale, (ts.oy+1.5*ts.cellH)/h.w.scale)
	h.frame()
	h.events()
	h.w.ListLinks("term")
	h.w.sync()
	h.frame()
	var got []TerminalLinks
	for _, e := range h.events() {
		if l, ok := e.(TerminalLinks); ok {
			got = append(got, l)
		}
	}
	if len(got) != 1 || len(got[0].Links) != 2 || got[0].Pointer != 1 {
		t.Fatalf("listed %+v", got)
	}
	if g := got[0].Links[1]; !g.File || g.URL != "go.mod" || g.Row != 1 || g.From != 4 || g.To != 10 {
		t.Fatalf("go.mod: %+v", g)
	}
	// A terminal that isn't there still answers.
	h.w.ListLinks("nope")
	h.w.sync()
	h.frame()
	if e := only[TerminalLinks](h.events()); len(e) != 1 || e[0].ID != "nope" || len(e[0].Links) != 0 {
		t.Fatalf("no terminal: %+v", e)
	}
}
