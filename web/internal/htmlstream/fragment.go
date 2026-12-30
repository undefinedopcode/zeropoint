package htmlstream

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Context is the element a fragment is parsed as if in.
type Context struct {
	Tag, Namespace string
	// Form: it's in a form (or is one).
	Form bool
	// Quirks: its document's in quirks mode.
	Quirks bool
}

// NewFragment is a parser of markup that's to go in an element: its steps'
// parents begin at root, which stands for that.
func NewFragment(c Context, o Options, emit func(Batch)) (x *Parser, root *html.Node) {
	p := newParser(o, emit)
	p.fragment, p.quirks = true, c.Quirks
	p.context = &Node{Type: ElementNode, Data: c.Tag, DataAtom: atom.Lookup([]byte(c.Tag)), Namespace: c.Namespace}
	root = &Node{Type: ElementNode, Data: "html", DataAtom: atom.Html}
	p.doc.AppendChild(root)
	p.oe = nodeStack{root}
	x = &Parser{p: p, o: o}
	if c.Namespace == "" {
		switch p.context.DataAtom {
		case atom.Template:
			p.templateStack = append(p.templateStack, inTemplateIM)
		case atom.Title, atom.Textarea:
			x.only = "rcdata"
		case atom.Style, atom.Xmp, atom.Iframe, atom.Noembed, atom.Noframes, atom.Script:
			x.only = "raw"
		case atom.Noscript:
			if o.Scripting {
				x.only = "raw"
			}
		case atom.Plaintext:
			x.only = "raw"
		}
	}
	p.resetInsertionMode()
	if c.Form {
		p.form = &Node{Type: ElementNode, Data: "form", DataAtom: atom.Form}
	}
	return x, root
}

// text parses s as nothing but text, which all in some elements is.
func (x *Parser) text(s string, last bool) {
	s = x.held + s
	k := len(s)
	if !last {
		k = sure(s, false)
		if x.only == "rcdata" {
			k = min(k, sureRefs(s))
		}
	}
	x.held = s[k:]
	x.add(s[:k], x.only == "rcdata")
	x.p.flush()
}

// add parses s, text with character references if refs.
func (x *Parser) add(s string, refs bool) {
	if s == "" {
		return
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.ReplaceAll(s, "\x00", "\ufffd")
	if refs {
		s = html.UnescapeString(s)
	}
	x.p.tok = Token{Type: TextToken, Data: s}
	x.p.parseCurrentToken()
}

// sureRefs is how much of text is before a character reference its end may
// be in the middle of.
func sureRefs(text string) int {
	if i := strings.LastIndexByte(text, '&'); i >= 0 && len(text)-i < 40 && strings.IndexFunc(text[i+1:], func(r rune) bool {
		return !(r == '#' || '0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z')
	}) < 0 {
		return i
	}
	return len(text)
}

// Stop ends the parsing where it is, as if nothing were to have followed:
// what's certain of an element's text goes in it; half a tag or a character
// reference doesn't.
func (x *Parser) Stop() {
	p := x.p
	if s := x.held; s != "" && p.raw != "" && x.only == "" {
		if i := strings.LastIndexByte(s, '<'); i >= 0 && strings.HasPrefix("</"+p.raw, strings.ToLower(s[i:])) {
			s = s[:i]
		}
		refs := p.raw == "title" || p.raw == "textarea"
		if refs {
			s = s[:sureRefs(s)]
		}
		x.add(s, refs)
	}
	x.held = ""
	p.flush()
}
