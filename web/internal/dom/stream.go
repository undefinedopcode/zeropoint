package dom

import (
	"io"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/htmlstream"
)

// Parsed is what the parser did to a document up to somewhere: to be done
// to the one it's for (Builder.Add), by whoever has that. Its nodes are
// already made.
type Parsed struct {
	steps []step
	// Script is the script whose end the parser came to, if that's where
	// it stopped, and at where its text is in the source (Document.
	// ScriptPos).
	Script *Node
	at     [2]int
	// cut are the scripts the document ends in the middle of: they don't
	// run.
	cut []*Node
}

// step is an htmlstream.Step in this package's nodes. (Text is a node of
// its own; it's put in only where it can't go on another.)
type step struct {
	kind             htmlstream.Kind
	n, parent, table *Node
	attrs            []Attr
}

// ParseStream parses the document r has as it comes, giving emit what
// it's done at each script's end, before it waits for more, and at the
// end. The error is r's, if any but its end.
func ParseStream(r io.Reader, scripting bool, emit func(*Parsed)) error {
	nodes := map[*html.Node]*Node{}
	of := func(h *html.Node) *Node {
		if h == nil {
			return nil
		}
		n := nodes[h]
		if n == nil {
			n = parsedNode(h)
			nodes[h] = n
		}
		return n
	}
	begun := map[*html.Node]bool{} // scripts, not ended
	_, err := htmlstream.Parse(r, htmlstream.Options{Scripting: scripting, Instruction: instruction}, func(b htmlstream.Batch) {
		p := &Parsed{steps: make([]step, len(b.Steps)), at: b.At}
		for i, s := range b.Steps {
			t := step{kind: s.Kind, parent: of(s.Parent), table: of(s.Table)}
			if s.Node.Type == html.TextNode {
				t.n = parsedNode(s.Node)
			} else {
				if s.Node.DataAtom == atom.Script && nodes[s.Node] == nil {
					begun[s.Node] = true
				}
				t.n = of(s.Node)
			}
			if s.Kind == htmlstream.Attrs {
				t.attrs = parsedAttrs(s.Attr)
			}
			p.steps[i] = t
		}
		if b.Script != nil {
			p.Script = of(b.Script)
			delete(begun, b.Script)
		}
		emit(p)
	})
	if err == nil && len(begun) > 0 {
		p := &Parsed{}
		for h := range begun {
			p.cut = append(p.cut, of(h))
		}
		emit(p)
	}
	return err
}

// Builder does to a document what a parser did.
type Builder struct {
	d *Document
	// roots are the shadow roots <template shadowrootmode>s made, by them:
	// what's parsed in one goes there.
	roots map[*Node]*Node
	root  bool // the root element, or a doctype, has come
	// moved: some have gone in before others that were there, or been put
	// elsewhere; dups: some have the same id.
	moved, dups bool
	// Live: the document has scripts, and styles made of it: they're told
	// of what's put in.
	Live bool
	// Made are the elements the last Add put in, in order.
	Made []*Node
	// fresh are what's been put in since scripts could last run: nothing
	// has been styled in them.
	fresh map[*Node]bool
}

// Elements gives f each element p makes, in order, not in the document
// yet, with what they go in: what's to be asked for before they're come
// to.
func (p *Parsed) Elements(f func(n, parent *Node)) {
	for i := range p.steps {
		if s := &p.steps[i]; s.n != nil && s.n.Type == ElementNode && s.n.doc == nil && (s.kind == htmlstream.Append || s.kind == htmlstream.Foster) {
			f(s.n, s.parent)
		}
	}
}

// TextIn is the text p puts in n.
func (p *Parsed) TextIn(n *Node) string {
	t := ""
	for i := range p.steps {
		if s := &p.steps[i]; s.parent == n && s.kind == htmlstream.Append && s.n.Type == TextNode {
			t += s.n.Data
		}
	}
	return t
}

// At is where its script's text is in the source.
func (p *Parsed) At() [2]int { return p.at }

// NewBuilder is for a document to be parsed.
func NewBuilder() (*Document, *Builder) {
	d := &Document{ids: map[string]*Node{}, Quirks: true}
	d.Root = &Node{Type: DocumentNode, doc: d, Dirty: StyleDirty | LayoutDirty}
	return d, &Builder{d: d, roots: map[*Node]*Node{}}
}

// Add does what p says.
func (b *Builder) Add(p *Parsed) {
	b.Made = b.Made[:0]
	if b.Live {
		b.fresh = map[*Node]bool{}
		defer func() {
			b.fresh = nil
			if d := b.d; d.Changed != nil && len(p.steps) > 0 {
				d.Changed(d.Root) // (what's in fresh nodes wasn't told of)
			}
		}()
	}
	for i := 0; i < len(p.steps); i++ {
		s := &p.steps[i]
		switch s.kind {
		case htmlstream.Append:
			if i+1 < len(p.steps) && b.Live && wholeText(s.n) {
				// (its text's in it as it's put in: it's what it does)
				if t := &p.steps[i+1]; t.kind == htmlstream.Append && t.parent == s.n && t.n.Type == TextNode {
					s.n.appendRaw(t.n)
					s.n.Dirty |= ChildStyleDirty | ChildLayoutDirty
					i++
				}
			}
			b.put(b.in(s.parent), nil, s.n)
		case htmlstream.Foster:
			if t := s.table; t != nil && t.Parent != nil {
				b.put(t.Parent, t, s.n)
			} else {
				b.put(b.in(s.parent), nil, s.n)
			}
		case htmlstream.Move:
			from := b.in(s.n)
			if s.parent.doc == nil {
				s.parent.doc = from.doc
			}
			to := b.in(s.parent)
			for k := from.FirstChild; k != nil; k = from.FirstChild {
				b.put(to, nil, k)
			}
		case htmlstream.Remove:
			if s.n.Parent != nil {
				if b.Live {
					s.n.Parent.RemoveChild(s.n)
				} else {
					s.n.Parent.unlink(s.n)
				}
			}
		case htmlstream.Attrs:
			for _, a := range s.attrs {
				if s.n.HasAttr(a.Name) {
					continue
				}
				if b.Live {
					s.n.SetAttr(a.Name, a.Value)
				} else {
					s.n.Attrs = append(s.n.Attrs, a)
				}
			}
			if !b.Live {
				b.moved = true // (it may come before others of its id)
				b.named(s.n)
			}
		}
	}
	for _, n := range p.cut {
		n.Started = true
	}
	if p.Script != nil && p.at[0] != 0 {
		if b.d.ScriptPos == nil {
			b.d.ScriptPos = map[*Node][2]int{}
		}
		b.d.ScriptPos[p.Script] = p.at
	}
}

// in is what what's parsed in n goes in.
func (b *Builder) in(n *Node) *Node {
	switch {
	case n.Type == DocumentNode:
		return b.d.Root // (the parser's own stands for it)
	case b.roots[n] != nil:
		return b.roots[n]
	}
	c := n.inside()
	if c != n && b.fresh[n] {
		b.fresh[c] = true
	}
	return c
}

// wholeText says whether n is an element whose text is what it does.
func wholeText(n *Node) bool {
	if n.Type != ElementNode || n.doc != nil || n.FirstChild != nil {
		return false
	}
	switch n.Tag {
	case "script", "style", "title", "textarea":
		return true
	}
	return false
}

// putLive is put's end for a document that's told: n goes in parent,
// before ref or at its end.
func (b *Builder) putLive(parent, ref, n *Node, made bool) {
	d := parent.doc
	id := ""
	if n.Type == ElementNode {
		id = n.Attr("id")
	}
	text := n.FirstChild
	if made && (b.fresh[parent] || d.Styles == nil) {
		// Nothing's been styled in it: it's all to be, as it is.
		n.setDoc(d)
		if ref == nil {
			parent.appendRaw(n)
		} else {
			n.linkBefore(parent, ref)
		}
		if up := ChildStyleDirty | ChildLayoutDirty; parent.Dirty&up != up {
			parent.Dirty |= up
			markUp(parent, up, 0)
		}
		d.Version++
		d.shaped(n, parent)
		d.idsIn(n)
		parent.rangesInserted(n)
		parent.observe(Mutation{Kind: MutChildren, Target: parent, Node: n, Prev: n.Prev, Next: n.Next, Added: true})
		if d.Inserted != nil {
			d.Inserted(n)
		}
	} else {
		parent.InsertBefore(n, ref)
	}
	if id != "" && d.ids != nil && d.ids[id] == nil && !d.dupIDs && n.doc == d {
		d.ids[id] = n
	}
	if made && text != nil && text.Parent == n {
		n.observe(Mutation{Kind: MutChildren, Target: n, Node: text, Added: true})
	}
	if n.Type != ElementNode || !made {
		return
	}
	if strings.Contains(n.Tag, "-") || n.HasAttr("is") {
		clear(b.fresh) // (its constructor may have looked at any)
	} else {
		b.fresh[n] = true
	}
}

// linkBefore links n into parent before ref.
func (n *Node) linkBefore(parent, ref *Node) {
	n.Parent, n.Prev, n.Next = parent, ref.Prev, ref
	if ref.Prev != nil {
		ref.Prev.Next = n
	} else {
		parent.FirstChild = n
	}
	ref.Prev = n
}

// put puts n in parent, before ref, or at its end.
func (b *Builder) put(parent, ref, n *Node) {
	if n.Type == TextNode && n.Parent == nil {
		prev := parent.LastChild
		if ref != nil {
			prev = ref.Prev
		}
		if prev != nil && prev.Type == TextNode {
			if b.Live {
				at := Len16(prev.Data)
				prev.setData(prev.Data+n.Data, at, 0, Len16(n.Data))
			} else {
				prev.Data += n.Data
			}
			return
		}
	}
	if b.roots[n] != nil {
		return // (it's in nothing)
	}
	if parent.doc == nil {
		parent.doc = n.doc // (a clone, given what's in the one it's of)
	}
	d := parent.doc
	fresh := n.doc == nil
	if b.Live {
		if fresh && n.Type == ElementNode {
			b.registry(parent, n)
			if b.shadow(parent, n) {
				return
			}
			b.Made = append(b.Made, n)
		}
		b.putLive(parent, ref, n, fresh)
		b.doctype(parent, n)
		return
	}
	if n.Parent != nil {
		n.Parent.unlink(n)
	}
	n.Parent, n.Prev, n.Next = nil, nil, nil
	switch n.doc {
	case d:
	case nil:
		n.doc = d
	default:
		n.setDoc(d)
	}
	if n.Type == ElementNode {
		if fresh {
			b.registry(parent, n)
		}
		if b.shadow(parent, n) {
			return
		}
	}
	if ref == nil {
		parent.appendRaw(n)
	} else {
		n.linkBefore(parent, ref)
	}
	parent.Dirty |= ChildStyleDirty | ChildLayoutDirty
	b.moved = b.moved || ref != nil || !fresh
	b.named(n)
	b.doctype(parent, n)
}

// doctype has the document be in quirks mode or not, by the first thing in
// it.
func (b *Builder) doctype(parent, n *Node) {
	if parent == b.d.Root && !b.root && (n.Type == DoctypeNode || n.Type == ElementNode) {
		b.root = true
		b.d.Quirks = n.Type != DoctypeNode || quirksDoctype(n)
	}
}

// named puts n in its document's index of ids, while that's known to have
// the first of each.
func (b *Builder) named(n *Node) {
	if n.Type != ElementNode || n.doc == nil {
		return
	}
	if id := n.Attr("id"); id != "" {
		if o := n.doc.ids[id]; o != nil && o != n {
			b.dups, n.doc.dupIDs = true, true
		} else if !b.moved || !b.dups {
			n.doc.ids[id] = n
		}
		if b.moved && b.dups {
			clear(n.doc.ids) // (which is first is for ByID to find)
		}
	}
}

// registry gives n, new in parent, the custom element registry the markup
// says it has: none, with a customelementregistry attribute, or its
// parent's (which may be none so).
func (b *Builder) registry(parent, n *Node) {
	if n.Namespace == "" && n.HasAttr("customelementregistry") {
		n.SetKeepsNull(true)
		n.info().reg, n.ce.own = nil, true
	} else if parent.ce != nil && parent.ce.own {
		n.info().reg, n.ce.own = parent.ce.reg, true
	}
}

// shadow makes n's parent a shadow root if n's a <template> that says so:
// what's in it goes there then, and it nowhere.
func (b *Builder) shadow(parent, n *Node) bool {
	if n.Tag != "template" || n.Namespace != "" || !ShadowHostOK(parent) || parent.shadow != nil {
		return false
	}
	mode := LowerASCII(n.Attr("shadowrootmode"))
	if mode != "open" && mode != "closed" {
		return false
	}
	r := &Node{Type: FragmentNode, doc: parent.doc, host: parent,
		sr: &ShadowRoot{Mode: mode, DelegatesFocus: n.HasAttr("shadowrootdelegatesfocus"),
			Serializable: n.HasAttr("shadowrootserializable"), Clonable: n.HasAttr("shadowrootclonable"), Internals: true}}
	parent.shadow = r
	parent.Dirty |= ChildStyleDirty | ChildLayoutDirty
	if b.Live {
		parent.MarkStyle(true)
		parent.doc.Version++
		parent.doc.Shape++
		b.fresh[r] = true
	}
	if n.HasAttr("shadowrootcustomelementregistry") {
		r.SetKeepsNull(true)
		r.info().reg, r.ce.own = nil, true
	} else {
		r.SetRegistry(parent.doc.Reg)
	}
	b.roots[n] = r
	return true
}

// parsedNode is h as a node of ours, in no document yet.
func parsedNode(h *html.Node) *Node {
	n := &Node{Dirty: StyleDirty | LayoutDirty}
	switch h.Type {
	case html.DocumentNode:
		n.Type = DocumentNode
	case html.ElementNode:
		n.Type = ElementNode
		n.Atom, n.Tag, n.Namespace = h.DataAtom, LowerASCII(h.Data), h.Namespace
		if n.Namespace != "" {
			n.Tag = h.Data // SVG keeps its case: foreignObject
		}
		n.Attrs = parsedAttrs(h.Attr)
		for i := range n.Attrs {
			switch a := &n.Attrs[i]; {
			case a.Name == "is" && n.Namespace == "":
				n.SetIsValue(a.Value)
			case a.Name == "xmlns" && n.Namespace != "":
				a.NS = NSXMLNS
			}
		}
	case html.TextNode:
		n.Type, n.Data = TextNode, h.Data
	case html.CommentNode:
		n.Type, n.Data = CommentNode, h.Data
		if t, rest, ok := markedPI(h.Data); ok {
			n.Type, n.Tag, n.Data = ProcessingInstructionNode, t, rest
		}
	case html.DoctypeNode:
		n.Type, n.Data = DoctypeNode, h.Data
		for _, a := range h.Attr { // its public and system identifiers
			n.Attrs = append(n.Attrs, Attr{Name: a.Key, Value: a.Val})
		}
	default:
		n.Type = CommentNode
	}
	return n
}

// parsedAttrs are attributes as the parser gives them.
func parsedAttrs(as []html.Attribute) []Attr {
	out := make([]Attr, len(as))
	for i, a := range as {
		name, ns := a.Key, ""
		if a.Namespace != "" {
			name = a.Namespace + ":" + a.Key
			switch a.Namespace {
			case "xlink":
				ns = NSXLink
			case "xml":
				ns = NSXML
			case "xmlns":
				ns = NSXMLNS
			}
		}
		out[i] = Attr{Name: name, Value: a.Val, NS: ns}
	}
	return out
}
