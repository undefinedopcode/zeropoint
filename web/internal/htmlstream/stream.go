// Package htmlstream parses HTML as it comes, telling what it does to the
// document step by step, so that a page's scripts can run where the parser
// is when it comes to their end, with what follows them not there yet.
//
// The tree construction (parse.go, foreign.go, doctype.go, const.go and
// node.go) is golang.org/x/net/html's, which gives its tree only when all
// is parsed. It still makes one, that its own decisions go by; Steps say
// what to do to another, as the HTML standard words it (put this before
// the table, wherever that is now), whatever scripts have done to it.
package htmlstream

import (
	"bytes"
	"fmt"
	"io"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Kind is what a Step does.
type Kind uint8

const (
	// Append puts Node (with what's in it, if it's been put somewhere
	// before) at the end of Parent. Text goes on the text there, if any.
	Append Kind = iota
	// Foster puts Node just before Table, where Table is now, or if it's
	// nowhere at the end of Parent. (Table nil: at Parent's end.) Text
	// goes on the text before it, if any.
	Foster
	// Move puts what's in Node at the end of Parent.
	Move
	// Remove takes Node out of its parent.
	Remove
	// Attrs gives Node those of Attr it hasn't.
	Attrs
)

// Step is one thing the parser does to the document.
type Step struct {
	Kind                Kind
	Node, Parent, Table *html.Node
	Attr                []html.Attribute
}

// Batch is some steps to take one after another.
type Batch struct {
	Steps []Step
	// Script is the <script> whose end the steps came to, if they did,
	// and At where its text starts in the source (line and column, from
	// 1, the column in UTF-16 units; zero without text).
	Script *html.Node
	At     [2]int
}

// Options are how to parse.
type Options struct {
	// Scripting: <noscript>'s content is text.
	Scripting bool
	// Instruction is what a comment written "<?…" (raw, without its >) is
	// to have for its text; drop says it's to be nothing if cut off.
	Instruction func(raw string) (text string, ok bool)
}

const (
	// maxDepth is how deep the tree gets: what's nested deeper goes
	// beside the last that's as deep, as in Chrome.
	maxDepth = 512
	// maxOpen is how many elements are open at once.
	maxOpen = 1024
)

// stream is what a parser has for telling its steps.
type stream struct {
	batch Batch
	emit  func(Batch)
	// Where the tokens read so far end, and whether that's after a \r.
	line, col int
	cr        bool
	// starts is where the text of the script being read starts.
	starts [2]int
}

func (p *parser) step(s Step) { p.batch.Steps = append(p.batch.Steps, s) }

// flush tells of the steps since the last time.
func (p *parser) flush() {
	if len(p.batch.Steps) > 0 || p.batch.Script != nil {
		b := p.batch
		p.batch = Batch{}
		p.emit(b)
	}
}

// under is where what's to go in n, the current node, goes.
func (p *parser) under(n *Node) *Node {
	if len(p.oe) > maxDepth && n.Parent != nil {
		return n.Parent
	}
	return n
}

// append puts n at the end of parent.
func (p *parser) append(parent, n *Node) {
	p.step(Step{Kind: Append, Parent: parent, Node: n})
	if t := parent.LastChild; n.Type == TextNode && t != nil && t.Type == TextNode {
		return // (more of it)
	}
	parent.AppendChild(n)
}

// remove takes n out of the document.
func (p *parser) remove(n *Node) {
	p.step(Step{Kind: Remove, Node: n})
	n.Parent.RemoveChild(n)
}

// detach takes n from its parent, to be put elsewhere.
func detach(n *Node) {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
}

// ended is the end of n, by its end tag (or its being empty).
func (p *parser) ended(n *Node) {
	if n.DataAtom == atom.Script && (n.Namespace == "" || n.Namespace == "svg") {
		p.batch.Script = n
		if n.FirstChild != nil {
			p.batch.At = p.starts
		}
		p.flush()
	}
}

// read takes in where raw, the source of a token, ends.
func (p *parser) read(raw []byte) {
	if len(raw) == 0 {
		return
	}
	if p.cr && raw[0] == '\n' {
		raw = raw[1:] // (the \r's)
	}
	p.cr = len(raw) > 0 && raw[len(raw)-1] == '\r'
	if bytes.IndexByte(raw, '\r') >= 0 {
		p.line += bytes.Count(raw, []byte("\r")) - bytes.Count(raw, []byte("\r\n"))
	}
	p.line += bytes.Count(raw, []byte("\n"))
	if i := max(bytes.LastIndexByte(raw, '\n'), bytes.LastIndexByte(raw, '\r')); i >= 0 {
		raw, p.col = raw[i+1:], 1
	}
	for _, c := range raw {
		switch {
		case c&0xC0 == 0x80: // the rest of a character
		case c >= 0xF0:
			p.col += 2
		default:
			p.col++
		}
	}
}

// waits has a parser tell its steps before it waits for more. (Not that
// an element whose text is what it does has begun: its text comes with
// it.)
type waits struct {
	r io.Reader
	p *parser
}

func (w *waits) Read(b []byte) (int, error) {
	if t := w.p.top(); t.Namespace != "" {
		w.p.flush()
	} else {
		switch t.DataAtom {
		case atom.Script, atom.Style, atom.Title, atom.Textarea:
		default:
			w.p.flush()
		}
	}
	return w.r.Read(b)
}

// Parse parses the document r has, telling emit what to do to one that's
// empty: at each script's end, before reading more, and at the end. The
// nodes in the steps are the parser's own: emit may read them (not what
// they're in, or have in them) until it returns, and tell one from another
// later. It gives r's error, if any but its end.
func Parse(r io.Reader, o Options, emit func(Batch)) (doc *html.Node, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("html: %v", e)
		}
	}()
	p := &parser{doc: &Node{Type: DocumentNode}, scripting: o.Scripting, framesetOK: true, im: initialIM}
	p.emit, p.line, p.col = emit, 1, 1
	p.tokenizer = html.NewTokenizer(&waits{r, p})
	for err != io.EOF {
		// CDATA sections are allowed only in foreign content.
		n := p.oe.top()
		p.tokenizer.AllowCDATA(n != nil && n.Namespace != "")
		tt := p.tokenizer.Next()
		raw := p.tokenizer.Raw()
		p.read(raw)
		if tt == StartTagToken || tt == SelfClosingTagToken {
			p.starts = [2]int{p.line, p.col}
		}
		if tt == CommentToken && o.Instruction != nil && bytes.HasPrefix(raw, []byte("<?")) {
			if text, ok := o.Instruction(string(bytes.TrimSuffix(raw, []byte(">")))); ok {
				if raw[len(raw)-1] != '>' {
					continue // (cut off by the end: nothing)
				}
				p.tok = Token{Type: CommentToken, Data: text}
				p.parseCurrentToken()
				continue
			}
		}
		p.tok = p.tokenizer.Token()
		if p.tok.Type == ErrorToken {
			if err = p.tokenizer.Err(); err != nil && err != io.EOF {
				return nil, err
			}
		}
		p.parseCurrentToken()
	}
	p.flush()
	return p.doc, nil
}
