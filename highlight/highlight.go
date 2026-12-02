// Package highlight colours source code in zeropoint's code editors
// (CodeEditor, CodeView): For("go") is a Syntax for the editor's Syntax.
// It splits text into spans of token kinds with chroma's lexers, but none
// of its styles or formatters: the editor colours each kind
// (SyntaxColors). It is its own package so apps that don't use it don't
// carry chroma's lexers.
package highlight

import (
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	zp "github.com/undefinedopcode/zeropoint"
)

// Kind is what a span of text is, as far as colouring goes: zeropoint's
// SyntaxKind.
type Kind = zp.SyntaxKind

const (
	Plain       = zp.SyntaxPlain
	Keyword     = zp.SyntaxKeyword
	Type        = zp.SyntaxType
	Function    = zp.SyntaxFunction
	Constant    = zp.SyntaxConstant
	String      = zp.SyntaxString
	Number      = zp.SyntaxNumber
	Comment     = zp.SyntaxComment
	Operator    = zp.SyntaxOperator
	Punctuation = zp.SyntaxPunctuation
	Tag         = zp.SyntaxTag
	Attribute   = zp.SyntaxAttribute
	Heading     = zp.SyntaxHeading
	Emphasis    = zp.SyntaxEmphasis
	Strong      = zp.SyntaxStrong
	Inserted    = zp.SyntaxInserted
	Deleted     = zp.SyntaxDeleted
)

// Span is bytes Start..End of a line, of one kind.
type Span = zp.SyntaxSpan

// For is the Syntax for a language: its name or an alias ("go",
// "Python"), a file extension ("rs") or a file name ("main.c",
// "Dockerfile"). It is nil if there's none.
func For(lang string) zp.Syntax {
	if l := Lexer(lang); l != nil {
		return syntax{l}
	}
	return nil
}

// ForFile is the Syntax for a file: by its name, else by what its content
// looks like (a "#!" line, say), or nil.
func ForFile(name, content string) zp.Syntax {
	if l := lexers.Match(path.Base(name)); l != nil { // its patterns: "*.rs", "Makefile"
		return syntax{coalesced(l)}
	}
	if s := forShebang(content); s != nil {
		return s
	}
	if l := lexers.Analyse(content); l != nil {
		return syntax{coalesced(l)}
	}
	return nil
}

// interpreters are languages by an interpreter chroma doesn't know.
var interpreters = map[string]string{
	"node": "javascript", "nodejs": "javascript", "bun": "javascript", "deno": "typescript",
	"dash": "bash", "ash": "bash", "ksh": "bash",
}

// forShebang is the Syntax for a script's interpreter, from its "#!"
// line: "#!/usr/bin/env python3" is Python, "#!/bin/sh -e" shell.
func forShebang(content string) zp.Syntax {
	line, _, _ := strings.Cut(content, "\n")
	if !strings.HasPrefix(line, "#!") {
		return nil
	}
	f := strings.Fields(line[2:])
	if len(f) == 0 {
		return nil
	}
	prog := path.Base(f[0])
	if prog == "env" { // env [-S] [VAR=x] prog
		prog = ""
		for _, a := range f[1:] {
			if !strings.HasPrefix(a, "-") && !strings.Contains(a, "=") {
				prog = path.Base(a)
				break
			}
		}
	}
	if l, ok := interpreters[prog]; ok {
		prog = l
	}
	for _, name := range []string{prog, strings.TrimRight(prog, "0123456789.")} {
		if name == "" {
			continue
		}
		if s := For(name); s != nil {
			return s
		}
	}
	return nil
}

// Name is the language a Syntax from For or ForFile highlights ("Go"),
// or "".
func Name(s zp.Syntax) string {
	if s, ok := s.(syntax); ok {
		return s.lexer.Config().Name
	}
	return ""
}

// coalescedCache holds each lexer's coalescing one, so a language always
// has the same lexer: Syntax values for it are equal, and the editor
// keeps its highlighting across frames.
var coalescedCache sync.Map // chroma.Lexer -> chroma.Lexer

func coalesced(l chroma.Lexer) chroma.Lexer {
	if c, ok := coalescedCache.Load(l); ok {
		return c.(chroma.Lexer)
	}
	c, _ := coalescedCache.LoadOrStore(l, chroma.Coalesce(l))
	return c.(chroma.Lexer)
}

// syntax is a zeropoint Syntax on a chroma lexer.
type syntax struct{ lexer chroma.Lexer }

func (s syntax) Highlight(prev zp.SyntaxDoc, lines []string) zp.SyntaxDoc {
	d, _ := prev.(*Doc)
	return d.Update(s.lexer, lines)
}

// lexerCache memoizes Lexer: an unknown name makes chroma glob-match every
// lexer's filename patterns, which is slow, and the registry never changes.
var lexerCache sync.Map // string -> chroma.Lexer (nil for none)

// Lexer finds the lexer for a language name or alias ("go", "Python"), a
// file extension ("rs") or a file name ("main.c", "Dockerfile"). It
// returns nil if there is none.
func Lexer(lang string) chroma.Lexer {
	if lang == "" {
		return nil
	}
	if l, ok := lexerCache.Load(lang); ok {
		l, _ := l.(chroma.Lexer)
		return l
	}
	l := lexers.Get(lang)
	if l != nil {
		l = coalesced(l)
	}
	lexerCache.Store(lang, l)
	return l
}

// Doc is the highlighting of one text, worked out a line at a time as it
// is asked for, so that showing the top of a long file doesn't tokenise
// all of it.
type Doc struct {
	lexer chroma.Lexer
	lines []string
	next  chroma.Iterator
	// spans are the lines done so far. Those before the lexer's starting
	// line came from an earlier Doc (see Update).
	spans [][]Span
	// cur is the line being filled, and at its byte offset.
	cur []Span
	at  int
}

// New highlights lines (which have no "\n") with lexer.
func New(lexer chroma.Lexer, lines []string) *Doc {
	return start(lexer, slices.Clone(lines), nil)
}

// start lexes lines from len(done) on, taking the earlier lines' spans
// from done.
func start(lexer chroma.Lexer, lines []string, done [][]Span) *Doc {
	d := &Doc{lexer: lexer, lines: lines, spans: done}
	// Some lexers only finish a line at its newline, so the last needs one.
	text := strings.Join(lines[len(done):], "\n") + "\n"
	it, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root"}, text)
	if err != nil {
		it = chroma.Literator()
	}
	d.next = it
	return d
}

// verifyLines is how many unchanged lines a restart point must lex the
// same way as before to be trusted.
const verifyLines = 3

// Update highlights lines, an edited version of d's, reusing what it can.
// Lexing from the top after each keystroke is too slow for long files
// (chroma manages ~1 MB/s), and chroma doesn't expose its state to
// resume from. So Update keeps the lines above the first change and
// restarts the lexer at a line that looks top-level (unindented, not in a
// comment or string), trusting it only if the lines between there and
// the change come out as they did before. Otherwise it tries further up,
// and in the end lexes from the top.
func (d *Doc) Update(lexer chroma.Lexer, lines []string) *Doc {
	if d.For(lexer, lines) {
		return d
	}
	lines = slices.Clone(lines)
	if d == nil || d.lexer != lexer {
		return start(lexer, lines, nil)
	}
	same := 0
	for same < min(len(d.lines), len(lines)) && d.lines[same] == lines[same] {
		same++
	}
	same = min(same, len(d.spans))
	k := same - verifyLines
	for tries := 0; tries < 4 && k > 0; tries++ {
		k = d.restartBefore(k)
		if k <= 0 {
			break
		}
		nd := start(lexer, lines, slices.Clone(d.spans[:k]))
		if nd.matches(d, same) {
			return nd
		}
		k -= 50
	}
	return start(lexer, lines, nil)
}

// restartBefore is the closest line at or before i that could start at
// the lexer's top level, or 0.
func (d *Doc) restartBefore(i int) int {
	for ; i > 0; i-- {
		line, spans := d.lines[i], d.spans[i]
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		if k := spans[0].Kind; k != Comment && k != String {
			return i
		}
	}
	return 0
}

// matches lexes nd up to line upto and says whether it agrees with old
// from where nd's lexer started.
func (nd *Doc) matches(old *Doc, upto int) bool {
	from := len(nd.spans)
	for i := from; i < upto; i++ {
		if !slices.Equal(nd.Line(i), old.spans[i]) {
			return false
		}
	}
	return true
}

// For says whether d highlights exactly these lines with this lexer.
func (d *Doc) For(lexer chroma.Lexer, lines []string) bool {
	return d != nil && d.lexer == lexer && slices.Equal(d.lines, lines)
}

// Lexed is how many lines from the top have been worked out: Line is
// quick for them, and lexes up to the line asked for otherwise.
func (d *Doc) Lexed() int { return len(d.spans) }

// Line is the spans of line i, in order and covering all of it.
func (d *Doc) Line(i int) []Span {
	if i < 0 || i >= len(d.lines) {
		return nil
	}
	for len(d.spans) <= i {
		t := d.next()
		if t == chroma.EOF {
			// Close the line in progress and any the lexer left out.
			d.endLine()
			for len(d.spans) < len(d.lines) {
				d.endLine()
			}
			break
		}
		d.add(t)
	}
	return d.spans[i]
}

func (d *Doc) add(t chroma.Token) {
	kind := kindOf(t.Type)
	for v := t.Value; v != ""; {
		part, rest, nl := strings.Cut(v, "\n")
		if part != "" {
			line := len(d.spans)
			end := min(d.at+len(part), len(d.lineText(line)))
			if end > d.at {
				if n := len(d.cur); n > 0 && d.cur[n-1].Kind == kind {
					d.cur[n-1].End = end
				} else {
					d.cur = append(d.cur, Span{Start: d.at, End: end, Kind: kind})
				}
			}
			d.at += len(part)
		}
		if !nl {
			break
		}
		d.endLine()
		v = rest
	}
}

func (d *Doc) lineText(i int) string {
	if i < len(d.lines) {
		return d.lines[i]
	}
	return ""
}

// endLine finishes the current line, filling any gap the lexer left
// (which it shouldn't) with plain text.
func (d *Doc) endLine() {
	line := len(d.spans)
	if line >= len(d.lines) {
		d.cur, d.at = nil, 0
		return
	}
	end, n := len(d.lines[line]), len(d.cur)
	switch {
	case n == 0 && end > 0:
		d.cur = append(d.cur, Span{Start: 0, End: end, Kind: Plain})
	case n > 0 && d.cur[n-1].End < end:
		d.cur = append(d.cur, Span{Start: d.cur[n-1].End, End: end, Kind: Plain})
	}
	d.spans = append(d.spans, d.cur)
	d.cur, d.at = nil, 0
}

func kindOf(t chroma.TokenType) Kind {
	switch t {
	case chroma.KeywordType, chroma.NameClass, chroma.NameBuiltin, chroma.NameNamespace:
		return Type
	case chroma.KeywordConstant, chroma.NameConstant, chroma.NameBuiltinPseudo:
		return Constant
	case chroma.NameFunction, chroma.NameFunctionMagic:
		return Function
	case chroma.NameTag:
		return Tag
	case chroma.NameAttribute, chroma.NameDecorator:
		return Attribute
	case chroma.CommentPreproc, chroma.OperatorWord:
		return Keyword
	case chroma.CommentPreprocFile:
		return String
	case chroma.GenericHeading, chroma.GenericSubheading:
		return Heading
	case chroma.GenericEmph:
		return Emphasis
	case chroma.GenericStrong:
		return Strong
	case chroma.GenericInserted:
		return Inserted
	case chroma.GenericDeleted:
		return Deleted
	}
	switch {
	case t.InCategory(chroma.Keyword):
		return Keyword
	case t.InSubCategory(chroma.LiteralString):
		return String
	case t.InSubCategory(chroma.LiteralNumber), t == chroma.LiteralDate:
		return Number
	case t.InCategory(chroma.Comment):
		return Comment
	case t.InCategory(chroma.Operator):
		return Operator
	case t.InCategory(chroma.Punctuation):
		return Punctuation
	}
	return Plain
}
