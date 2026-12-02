package highlight

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// kinds renders a line as "text:kind" pairs, for compact expectations.
func kinds(line string, spans []Span) string {
	names := map[Kind]string{Plain: "plain", Keyword: "kw", Type: "type", Function: "fn", Constant: "const",
		String: "str", Number: "num", Comment: "comment", Operator: "op", Punctuation: "punct",
		Heading: "heading", Emphasis: "em", Strong: "strong", Tag: "tag", Attribute: "attr"}
	var parts []string
	for _, s := range spans {
		if t := strings.TrimSpace(line[s.Start:s.End]); t != "" {
			parts = append(parts, t+":"+names[s.Kind])
		}
	}
	return strings.Join(parts, " ")
}

func TestHighlightsGo(t *testing.T) {
	lines := []string{
		"package main",
		"",
		"/* a comment",
		"   over two lines */",
		`func greet(n int) string { return "hi" + 42 } // done`,
	}
	d := New(Lexer("go"), lines)
	want := []string{
		"package:kw main:plain",
		"",
		"/* a comment:comment",
		"over two lines */:comment",
		`func:kw greet:fn (:punct n:plain int:type ):punct string:type {:punct return:kw "hi":str +:op 42:num }:punct // done:comment`,
	}
	for i, line := range lines {
		spans := d.Line(i)
		if got := kinds(line, spans); got != want[i] {
			t.Errorf("line %d: got %q\nwant %q", i, got, want[i])
		}
		// Spans cover the line exactly, in order.
		at := 0
		for _, s := range spans {
			if s.Start != at || s.End <= s.Start {
				t.Errorf("line %d: span %v after %d", i, s, at)
			}
			at = s.End
		}
		if at != len(line) {
			t.Errorf("line %d: spans end at %d of %d", i, at, len(line))
		}
	}
	if d.Line(len(lines)) != nil || d.Line(-1) != nil {
		t.Error("out-of-range lines have spans")
	}
}

func TestLexerLookup(t *testing.T) {
	for _, name := range []string{"go", "Go", "golang", "rs", "main.py", "Dockerfile", "markdown", "md"} {
		if Lexer(name) == nil {
			t.Errorf("no lexer for %q", name)
		}
	}
	for _, name := range []string{"", "no-such-language-at-all"} {
		if Lexer(name) != nil {
			t.Errorf("lexer for %q", name)
		}
	}
	if Lexer("go") != Lexer("go") {
		t.Error("lookups aren't cached")
	}
}

func TestMarkdownKinds(t *testing.T) {
	lines := []string{"# Title", "some *em* and **strong**"}
	d := New(Lexer("markdown"), lines)
	if got := kinds(lines[0], d.Line(0)); got != "# Title:heading" {
		t.Errorf("got %q", got)
	}
	if got := kinds(lines[1], d.Line(1)); !strings.Contains(got, "*em*:em") || !strings.Contains(got, "**strong**:strong") {
		t.Errorf("got %q", got)
	}
}

func TestDocIsLazyAndMatches(t *testing.T) {
	lines := []string{"x := 1", "y := 2", "z := 3"}
	l := Lexer("go")
	d := New(l, lines)
	d.Line(0)
	if len(d.spans) != 1 {
		t.Errorf("tokenised %d lines for the first", len(d.spans))
	}
	if !d.For(l, lines) || d.For(l, lines[:2]) || d.For(Lexer("python"), lines) {
		t.Error("For is wrong")
	}
	edited := []string{"x := 1", "y := 22", "z := 3"}
	if d.For(l, edited) {
		t.Error("For ignores edits")
	}
	// Lines the lexer never reaches (an empty last line) still get spans.
	d = New(l, []string{"x", ""})
	if d.Line(1) == nil && len(d.spans) != 2 {
		t.Error("last line missing")
	}
}

// sample is a Go file with block comments and multi-line strings, which
// make restarting the lexer mid-file risky.
func sample(n int) []string {
	var lines []string
	for i := range n {
		lines = append(lines, strings.Split(fmt.Sprintf(`// Sum%d adds up xs, which may be empty.
func Sum%d(xs []int) (total int) {
	for _, x := range xs {
		total += x * 2 /* twice
but not thrice */
	}
	s := fmt.Sprintf("%%d items", len(xs))
	_ = `+"`"+`raw
string`+"`"+`
	return total
}
`, i, i), "\n")...)
	}
	return lines
}

// TestUpdateMatchesNew checks that highlighting after random edits,
// reusing the previous highlighting, matches highlighting from scratch.
func TestUpdateMatchesNew(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	inserts := []string{"x", " ", "\"", "`", "/*", "*/", "//", "\n", "{", "}", "func ", "\n\n"}
	for _, lang := range []string{"go", "markdown", "python"} {
		l := Lexer(lang)
		lines := sample(8)
		d := New(l, lines)
		for step := range 250 {
			r := rng.IntN(len(lines))
			c := rng.IntN(len(lines[r]) + 1)
			text := strings.Join(lines[:r], "\n")
			if r > 0 {
				text += "\n"
			}
			text += lines[r][:c]
			if rng.IntN(3) == 0 && c > 0 {
				text = text[:len(text)-1] // a backspace
			} else {
				text += inserts[rng.IntN(len(inserts))]
			}
			text += lines[r][c:]
			if r+1 < len(lines) {
				text += "\n" + strings.Join(lines[r+1:], "\n")
			}
			lines = strings.Split(text, "\n")
			// Draw a screenful around the edit, as the text area would.
			for i := range min(r+20, len(lines)) {
				d = d.Update(l, lines)
				d.Line(i)
			}
			fresh := New(l, lines)
			for i := range lines {
				if got, want := d.Line(i), fresh.Line(i); !slices.Equal(got, want) {
					t.Fatalf("%s step %d: line %d %q is %v, want %v", lang, step, i, lines[i], got, want)
				}
			}
		}
	}
}

// BenchmarkLongFile is the cost of re-highlighting a 3,000-line Go file
// to its end from scratch.
func BenchmarkLongFile(b *testing.B) {
	lines := sample(270)
	l := Lexer("go")
	b.ResetTimer()
	for range b.N {
		New(l, lines).Line(len(lines) - 1)
	}
}

// BenchmarkTypingNearEnd is the cost of a keystroke near the end of the
// same file, highlighting a screenful from there.
func BenchmarkTypingNearEnd(b *testing.B) {
	lines := sample(270)
	l := Lexer("go")
	d := New(l, lines)
	row := len(lines) - 30
	d.Line(row + 20)
	b.ResetTimer()
	for i := range b.N {
		lines[row] += string(rune('a' + i%26))
		d = d.Update(l, lines)
		d.Line(row + 20)
	}
}

func TestSyntax(t *testing.T) {
	if For("no-such-language-at-all") != nil || For("") != nil {
		t.Fatal("a syntax for nothing")
	}
	s := For("go")
	if Name(s) != "Go" {
		t.Fatalf("name %q", Name(s))
	}
	lines := []string{"package main", "var x = 1"}
	d := s.Highlight(nil, lines)
	if got := kinds(lines[0], d.Line(0)); got != "package:kw main:plain" {
		t.Fatalf("got %q", got)
	}
	// An edit reuses the doc; the same lines give it back.
	if s.Highlight(d, lines) != d {
		t.Fatal("not reused")
	}
	lines2 := []string{"package main", "var x = 2"}
	if got := kinds(lines2[1], s.Highlight(d, lines2).Line(1)); got != "var:kw x:plain =:punct 2:num" {
		t.Fatalf("after an edit %q", got)
	}
	if For("go") != For("golang") || ForFile("a.go", "") != s {
		t.Fatal("one language, unequal syntaxes")
	}
	// Files: by name, else by content.
	for _, c := range []struct{ name, content, want string }{
		{"/srv/app/main.rs", "", "Rust"},
		{"Makefile", "", "Makefile"},
		{"run", "#!/bin/bash\necho hi\n", "Bash"},
		{"count", "#!/usr/bin/env python3\nimport sys\n", "Python"},
		{"x", "#!/usr/bin/env -S node --flag\n", "JavaScript"},
		{"y", "#!/usr/bin/python3.12 -u\n", "Python"},
		{"z", "#!/bin/sh -e\n", "Bash"},
	} {
		if got := Name(ForFile(c.name, c.content)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if ForFile("notes", "just some words") != nil {
		t.Error("a syntax for plain words")
	}
}
