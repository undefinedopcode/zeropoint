package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestChromeLayout lays out testdata/chromelayout's pages, which each
// print where boxes went (or values as written) a line a case, and compares them with what
// Chrome printed (NAME.txt). NAME.known are the lines that differ: a line
// that starts to match is to be taken out of it (UPDATE_KNOWN=1 does).
func TestChromeLayout(t *testing.T) {
	pages, _ := filepath.Glob("testdata/chromelayout/*.html")
	if len(pages) == 0 {
		t.Fatal("no pages")
	}
	for _, p := range pages {
		base := strings.TrimSuffix(p, ".html")
		t.Run(filepath.Base(base), func(t *testing.T) {
			src, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(base + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			z := scripted(t, &site{pages: map[string]string{"https://w.test/": string(src)}}, "https://w.test/")
			if !strings.Contains(string(src), "monospace") {
				// (no text in it to measure)
			} else if w := eval(t, z, `w.innerHTML = '<span>abc</span>'; var r = w.firstChild.getBoundingClientRect(); Math.floor(r.width) + "x" + Math.round(r.height)`); w != "18x14" {
				t.Skip("not the monospace font Chrome's were recorded with")
			}
			got := strings.Split(eval(t, z, `o.textContent`), "\n")
			lines := strings.Split(strings.TrimRight(string(want), "\n"), "\n")
			if len(got) != len(lines) {
				t.Fatalf("%d lines, want %d", len(got), len(lines))
			}
			known := map[string]bool{}
			if b, err := os.ReadFile(base + ".known"); err == nil {
				for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
					known[l] = true
				}
			}
			var differ []string
			for i, g := range got {
				name, _, _ := strings.Cut(lines[i], " = ")
				same := g == lines[i]
				if !same {
					differ = append(differ, name)
				}
				switch {
				case os.Getenv("UPDATE_KNOWN") != "":
				case !same && !known[name]:
					t.Errorf("got  %s\nwant %s", g, lines[i])
				case same && known[name]:
					t.Errorf("%s: matches now: take it out of %s.known", name, base)
				}
			}
			if os.Getenv("UPDATE_KNOWN") != "" {
				if err := os.WriteFile(base+".known", []byte(strings.Join(differ, "\n")+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
