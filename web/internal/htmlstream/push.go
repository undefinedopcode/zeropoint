package htmlstream

import (
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Parser parses a document it's given piece by piece (document.write's
// way), a piece ending anywhere: in the middle of a tag, say, that the next
// goes on with. It tells its steps as Parse does, at the end of each piece
// too.
type Parser struct {
	p    *parser
	o    Options
	held string // the beginning of a token the last piece ended in
	// only is what a fragment is if it's all text ("rcdata": with character
	// references; "raw").
	only string
}

// NewParser is a parser at the beginning of a document.
func NewParser(o Options, emit func(Batch)) *Parser {
	return &Parser{p: newParser(o, emit), o: o}
}

// Eager has it tell of text in a <style>, <title> or <textarea> at the end
// of each piece, not only once that's all come.
func (x *Parser) Eager() { x.p.eager = true }

// chunk is a piece being read; over says more was asked for than it has.
type chunk struct {
	s    string
	over bool
}

func (c *chunk) Read(b []byte) (int, error) {
	if c.s == "" {
		c.over = true
		return 0, io.EOF
	}
	n := copy(b, c.s)
	c.s = c.s[n:]
	return n, nil
}

// Write parses s, as far as the end of a script: rest is what's after it.
// written says s isn't of the source (Batch.At and End go by that). last
// says the document ends with s: once rest is "" without a script's end
// having been told of, all's done.
func (x *Parser) Write(s string, written, last bool) (rest string, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("html: %v", e)
		}
	}()
	p := x.p
	p.stopped = false
	if x.only != "" {
		x.text(s, last)
		return "", nil
	}
	text := x.held + s
	x.held = ""
	begin := func() *chunk {
		c := &chunk{s: text}
		if p.raw != "" {
			c.s = "<" + p.raw + ">" + text
		}
		p.tokenizer = html.NewTokenizer(c)
		if p.raw != "" {
			p.tokenizer.Next()
		}
		return c
	}
	if text == "" && !last {
		return "", nil
	}
	c := begin()
	for !p.stopped && (text != "" || last) {
		tt := p.next()
		n := len(p.tokenizer.Raw())
		if c.over && !last {
			// (it may go on)
			k := 0
			if tt == TextToken && (p.raw == "" || p.raw == "plaintext") && !strings.HasPrefix(text, "<!") && !p.inTable() {
				k = sure(text, p.raw == "")
			}
			refs := p.raw == "" // (with character references)
			if p.eager && tt == TextToken && (p.raw == "title" || p.raw == "textarea" || p.raw == "style") {
				refs = p.raw != "style"
				k = sureRaw(text, p.raw, refs)
			}
			t := strings.ReplaceAll(strings.ReplaceAll(text[:k], "\r\n", "\n"), "\r", "\n")
			if refs {
				t = html.UnescapeString(t)
			} else {
				t = strings.ReplaceAll(t, "\x00", "\ufffd")
			}
			if t == "\n" && (p.top().DataAtom == atom.Pre || p.top().DataAtom == atom.Listing || p.raw == "textarea") {
				k = 0 // (which newline's the first is still to be seen)
			}
			if k > 0 {
				x.source(text[:k], written)
				p.tok = Token{Type: TextToken, Data: t}
				p.parseCurrentToken()
			}
			x.held, text = text[k:], ""
			break
		}
		x.source(text[:n], written)
		text = text[n:]
		if err := p.take(tt, x.o); err == io.EOF {
			break
		} else if err != nil {
			return "", err
		}
	}
	if last {
		p.flush()
	} else {
		p.tell()
	}
	return text, nil
}

// inTable says whether text goes by all of it (whether it's only space):
// it's straight in a table.
func (p *parser) inTable() bool {
	if t := p.top(); t.Namespace == "" {
		switch t.DataAtom {
		case atom.Table, atom.Tbody, atom.Thead, atom.Tfoot, atom.Tr:
			return true
		}
	}
	return false
}

// source takes in where some of the source ends.
func (x *Parser) source(s string, written bool) {
	if !written {
		x.p.read([]byte(s))
	}
}

// sure is how much of text, whose end is all there is so far, is text
// whatever comes next: not a tag that may be beginning, half a line's end,
// nor (refs) half a character reference.
func sure(text string, refs bool) int {
	for i := len(text) - 1; i >= max(len(text)-utf8.UTFMax, 0); i-- {
		if utf8.RuneStart(text[i]) {
			if !utf8.FullRuneInString(text[i:]) {
				return i
			}
			break
		}
	}
	if strings.HasSuffix(text, "\r") {
		return len(text) - 1
	}
	if !refs {
		return len(text)
	}
	for _, t := range []string{"<", "</"} {
		if strings.HasSuffix(text, t) {
			return len(text) - len(t)
		}
	}
	return sureRefs(text)
}

// sureRaw is sure of text in a raw element, which only its end tag ends.
func sureRaw(text, raw string, refs bool) int {
	if i := strings.LastIndexByte(text, '<'); i >= 0 {
		end, tail := "</"+raw, text[i:]
		if n := min(len(end), len(tail)); strings.EqualFold(end[:n], tail[:n]) {
			text = text[:i]
		}
	}
	return sure(text, refs)
}

// State is where a parser is in a document: what it makes of what follows
// goes by that.
type State struct {
	oe, afe        []*Node
	modes          []uintptr
	head, form     *Node
	framesetOK     bool
	foster, quirks bool
	raw, held      string
}

// State is where x is.
func (x *Parser) State() State {
	p := x.p
	s := State{oe: slices.Clone(p.oe), afe: slices.Clone(p.afe), head: p.head, form: p.form, framesetOK: p.framesetOK,
		foster: p.fosterParenting, quirks: p.quirks, raw: p.raw, held: x.held}
	for _, m := range append([]insertionMode{p.im, p.originalIM}, p.templateStack...) {
		s.modes = append(s.modes, reflect.ValueOf(m).Pointer())
	}
	return s
}

// Same says whether what follows is parsed alike from both.
func (s State) Same(o State) bool {
	return slices.Equal(s.oe, o.oe) && slices.Equal(s.afe, o.afe) && slices.Equal(s.modes, o.modes) && s.head == o.head && s.form == o.form &&
		s.framesetOK == o.framesetOK && s.foster == o.foster && s.quirks == o.quirks && s.raw == o.raw && s.held == o.held
}
