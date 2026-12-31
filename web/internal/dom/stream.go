package dom

import (
	"io"
	"slices"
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
	end    int     // how much of the source that's as far as
	made   []*Node // its new nodes but for text, in the order the parser came to them
	// cut are the scripts the document ends in the middle of: they don't
	// run.
	cut []*Node
}

// step is an htmlstream.Step in this package's nodes. (Text is a node of
// its own; it's put in only where it can't go on another.)
type step struct {
	kind             htmlstream.Kind
	n, parent, table *Node
	form             *Node // the form n's to be of, wherever it goes
	attrs            []Attr
}

// maker makes Parseds of what the parser says.
type maker struct {
	nodes map[*html.Node]*Node
	begun map[*html.Node]bool // scripts, not ended
	made  []*Node             // since the last Parsed
	// again: the nodes are had already, those are next.
	again []*Node
}

func newMaker() *maker {
	return &maker{nodes: map[*html.Node]*Node{}, begun: map[*html.Node]bool{}}
}

func (m *maker) of(h *html.Node) *Node {
	if h == nil {
		return nil
	}
	n := m.nodes[h]
	if n == nil {
		if len(m.again) > 0 {
			n, m.again = m.again[0], m.again[1:]
		} else {
			n = parsedNode(h)
			m.made = append(m.made, n)
		}
		m.nodes[h] = n
	}
	return n
}

func (m *maker) parsed(b htmlstream.Batch) *Parsed {
	p := &Parsed{steps: make([]step, len(b.Steps)), at: b.At, end: b.End}
	for i, s := range b.Steps {
		t := step{kind: s.Kind, parent: m.of(s.Parent), table: m.of(s.Table)}
		if s.Node.Type == html.TextNode {
			t.n = parsedNode(s.Node)
		} else {
			if s.Node.DataAtom == atom.Script && m.nodes[s.Node] == nil {
				m.begun[s.Node] = true
			}
			t.n = m.of(s.Node)
		}
		if s.Form != nil {
			t.form = m.of(s.Form)
		}
		if s.Kind == htmlstream.Attrs {
			t.attrs = parsedAttrs(s.Attr)
		}
		p.steps[i] = t
	}
	if b.Script != nil {
		p.Script = m.of(b.Script)
		delete(m.begun, b.Script)
	}
	p.made, m.made = m.made, nil
	return p
}

// cut is the end of the document: the scripts it ends in the middle of.
func (m *maker) cut(p *Parsed) *Parsed {
	if len(m.begun) == 0 {
		return p
	}
	if p == nil {
		p = &Parsed{}
	}
	for h := range m.begun {
		p.cut = append(p.cut, m.of(h))
	}
	clear(m.begun)
	return p
}

// ParseStream parses the document r has as it comes, giving emit what
// it's done at each script's end, before it waits for more, and at the
// end. The error is r's, if any but its end.
func ParseStream(r io.Reader, scripting bool, emit func(*Parsed)) error {
	m := newMaker()
	_, err := htmlstream.Parse(r, htmlstream.Options{Scripting: scripting, Instruction: instruction}, func(b htmlstream.Batch) { emit(m.parsed(b)) })
	if err == nil {
		if p := m.cut(nil); p != nil {
			emit(p)
		}
	}
	return err
}

// Feeder is a parser of the document a Builder is building, for what
// document.write puts in the middle of its source. It begins where the
// document does, is told of the source as far as the Builder has come
// (Skip), and then parses what's written, and the rest if need be.
type Feeder struct {
	b    *Builder
	m    *maker
	x    *htmlstream.Parser
	last *Parsed
	used int // how many of b.order it has met
}

// Feeder is one for b's document.
func (b *Builder) Feeder(scripting bool) *Feeder {
	f := &Feeder{b: b, m: newMaker()}
	f.x = htmlstream.NewParser(htmlstream.Options{Scripting: scripting, Instruction: instruction}, func(s htmlstream.Batch) { f.last = f.m.parsed(s) })
	return f
}

// Skip goes past src, which the Builder has had from another parser: the
// nodes it made are those.
func (f *Feeder) Skip(src string) error {
	all := f.b.order
	f.m.again = all[f.used:]
	var err error
	for src != "" && err == nil {
		src, err = f.x.Write(src, false, false)
	}
	f.used = len(all) - len(f.m.again)
	f.m.again, f.m.made, f.last = nil, nil, nil
	return err
}

// Write parses s as far as a script's end: rest is what's after it.
// written says it isn't the source's, last that the document ends with it.
// p is what to do, nil for nothing.
func (f *Feeder) Write(s string, written, last bool) (p *Parsed, rest string, err error) {
	f.last = nil
	rest, err = f.x.Write(s, written, last)
	p, f.last = f.last, nil
	if p != nil {
		p.made = nil // (not the other parser's)
		if written {
			p.at, p.end = [2]int{}, 0
		}
	}
	if last && (p == nil || p.Script == nil) {
		p = f.m.cut(p)
	}
	return p, rest, err
}

// State is where it is in the document.
func (f *Feeder) State() htmlstream.State { return f.x.State() }

// Builder does to a document what a parser did.
type Builder struct {
	d *Document
	// roots are the shadow roots <template shadowrootmode>s made, by them:
	// what's parsed in one goes there.
	roots map[*Node]*Node
	// plain has <template shadowrootmode>s stay templates.
	plain bool
	root  bool // the root element, or a doctype, has come
	// moved: some have gone in before others that were there, or been put
	// elsewhere; dups: some have the same id.
	moved, dups bool
	// Live: the document has scripts, and styles made of it: they're told
	// of what's put in.
	Live bool
	// Made are the elements the last Add put in, in order.
	Made []*Node
	// subs are the custom elements made for those parsed, which they stand
	// for; made is the one being put in.
	subs map[*Node]*Node
	made *Node
	// fresh are what's been put in since scripts could last run: nothing
	// has been styled in them.
	fresh map[*Node]bool
	// order are the parser's nodes put in so far (Parsed.made), and End how
	// much of the source it had read.
	order []*Node
	End   int
	// selects are those options (or anything, if it may be shown elsewhere
	// too) went in, whose <selectedcontent>s are to be updated.
	selects []*Node
	// frag is what a fragment's being parsed into, instead of all of a
	// document.
	frag *FragmentStream
	// patches are the <template for>s being parsed whose contents go
	// elsewhere, by them; marks where such may, once looked for.
	patches map[*Node]*patch
	marks   *marks
	// atEnd: what's being put with nothing to go before is for its
	// parent's very end, not where frag's place is.
	atEnd bool
	// loose: what's being put is straight in the fragment, or in an
	// element its sanitizer unwrapped: a <template> there is one.
	loose bool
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
	b.order = append(b.order, p.made...)
	b.End = max(b.End, p.end)
	b.d.parsing, b.d.apart = true, b.frag == nil
	defer func() {
		b.d.parsing, b.d.apart = false, false
		if !b.Live {
			parsedSelects(b.selects)
			b.selects = b.selects[:0]
			return
		}
		was := slices.Clone(b.selects)
		b.selects = b.selects[:0]
		for _, s := range was {
			if p.Script != nil && s.Contains(p.Script) {
				b.selects = append(b.selects, s) // (once it's run)
				continue
			}
			s.UpdateSelectedContent()
		}
	}()
	if b.Live {
		b.marks = nil // (scripts may have been at them)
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
		b.loose = b.frag != nil && b.frag.open[s.parent]
		if b.subs != nil {
			s.n, s.parent, s.table, s.form = b.stands(s.n), b.stands(s.parent), b.stands(s.table), b.stands(s.form)
		}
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
			b.putIn(s.parent, s.n)
		case htmlstream.Foster:
			if t := s.table; t != nil && t.Parent != nil {
				b.put(t.Parent, t, s.n)
			} else {
				b.putIn(s.parent, s.n)
			}
		case htmlstream.Ended:
			b.patched(s.n)
		case htmlstream.Move:
			if b.frag != nil && b.frag.open[s.n] {
				continue // (it's unwrapped: what was in it is where it was)
			}
			from := b.in(s.n)
			if b.frag != nil && b.frag.inert(from) && s.parent.doc == nil {
				for k := from.FirstChild; k != nil; k = from.FirstChild {
					b.frag.setAside(s.parent, nil, k)
				}
				continue
			}
			if s.parent.doc == nil {
				s.parent.doc = from.doc
			}
			to := b.in(s.parent)
			for n, p := range b.roots {
				if p == from && b.frag != nil {
					b.roots[n] = to // (n, unwrapped, was in it: what's yet to come in n is where the rest goes)
				}
			}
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
				if s.n.HasAttr(a.Name) || b.frag != nil {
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
		if s.form != nil && b.frag == nil {
			b.stands(s.n).parserOwned(s.form)
		}
	}
	p.Script = b.stands(p.Script)
	for _, n := range p.cut {
		b.stands(n).Started = true
	}
	if p.Script != nil && p.at[0] != 0 {
		if b.d.ScriptPos == nil {
			b.d.ScriptPos = map[*Node][2]int{}
		}
		b.d.ScriptPos[p.Script] = p.at
	}
}

// stands is what's in the document for n, as it was parsed.
func (b *Builder) stands(n *Node) *Node {
	if x := b.subs[n]; x != nil {
		return x
	}
	return n
}

// putIn puts n where what's parsed at the end of parent goes.
func (b *Builder) putIn(parent, n *Node) {
	to, ref, at := b.place(parent)
	b.atEnd = at && ref == nil
	b.put(to, ref, n)
	b.atEnd = false
}

// in is what what's parsed in n goes in.
func (b *Builder) in(n *Node) *Node {
	switch {
	case b.patches[n] != nil:
		return b.patches[n].to
	case n.Type == DocumentNode:
		return b.d.Root // (the parser's own stands for it)
	case b.roots[n] != nil:
		for b.roots[n] != nil {
			n = b.roots[n] // (one unwrapped may be in another)
		}
		return n
	}
	c := n.inside()
	if c != n && b.fresh[n] {
		b.fresh[c] = true
	}
	if c != n && b.frag != nil && b.frag.gone[n] {
		b.frag.gone[c] = true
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
	was := d.Placing
	d.Placing = n
	defer func() { d.Placing = was }()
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
		if d.HideNonces {
			d.HideNoncesIn(n)
		}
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
		b.marks = nil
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
	if b.frag != nil {
		var ok bool
		if ref, ok = b.frag.goes(parent, ref, n); !ok {
			return
		}
	}
	var in []*Node
	if b.frag != nil && n.doc == nil && n.Parent != nil {
		// It was in one refused: now it's made, and what's in it.
		n.Parent.unlink(n)
		if k := n.FirstChild; k != nil && (k.Type != TextNode || k.Next != nil) {
			for ; k != nil; k = n.FirstChild {
				n.unlink(k)
				in = append(in, k)
			}
		}
	}
	if d := parent.doc; b.Live && b.frag == nil && n.doc == nil && d != nil && d.Make != nil && n.Type == ElementNode &&
		n.Namespace == "" && (strings.Contains(n.Tag, "-") || n.HasAttr("is")) {
		b.registry(parent, n)
		if x := d.Make(parent, n); x != nil {
			if b.subs == nil {
				b.subs = map[*Node]*Node{}
			}
			b.subs[n], b.made = x, x
			b.marks = nil
			n = x
			if ref != nil && ref.Parent != parent {
				ref = nil
			}
		}
	}
	if (n.doc == nil || n == b.made) && b.patching(parent, n) {
		b.made = nil
		return
	}
	b.put1(parent, ref, n)
	if b.marks != nil {
		b.marks.add(n)
	}
	b.made = nil
	if b.frag != nil && b.frag.o.Made != nil && n.Type == ElementNode {
		b.frag.o.Made(n)
	}
	for _, k := range in {
		if k.doc == nil {
			n.appendRaw(k) // (as it was: so's what's in it to be made)
		}
		b.put(n, nil, k)
	}
	b.d.selectMade(n)
	if n.Atom == atom.Input {
		b.d.inputs = nil // (a document nobody's told of doesn't count what's put in)
		n.radiosIn()
	}
	b.d.animationMade(n)
	var sel *Node
	switch {
	case n.Is(atom.Select):
		sel = n
	case n.Is(atom.Option), b.d.selectedContents:
		sel = parent.selectAbove()
	}
	if sel == nil {
		return
	}
	if sel != n && sel.sel != nil && n.Type == ElementNode && n.Parent == parent {
		n.selectInserted(sel) // (scripts or styling have seen it: it's settled)
	}
	if !slices.Contains(b.selects, sel) {
		b.selects = append(b.selects, sel)
	}
}

// holds says whether p is n or in it, shadow trees counted.
func (n *Node) holds(p *Node) bool {
	if n.FirstChild == nil && n.shadow == nil {
		return n == p
	}
	for p != nil {
		if p == n {
			return true
		}
		if p.Parent == nil {
			p = p.host
		} else {
			p = p.Parent
		}
	}
	return false
}

func (b *Builder) put1(parent, ref, n *Node) {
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
	if n.holds(parent) {
		// A script has moved what it's to go in into it: it's dropped, as
		// other browsers do.
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
		return
	}
	if parent.doc == nil {
		parent.doc = n.doc // (a clone, given what's in the one it's of)
	}
	d := parent.doc
	fresh := n.doc == nil || n == b.made
	if b.Live && n.Parent != nil {
		// Taken out first: what that tells (a frame in it that's going) may
		// move things about, so that it's not to go in after all.
		n.Parent.RemoveChild(n)
		if n.Parent != nil || n.holds(parent) {
			return
		}
		if ref != nil && ref.Parent != parent {
			ref = nil
		}
	}
	if b.Live {
		if fresh && n.Type == ElementNode {
			if n != b.made {
				b.registry(parent, n)
			}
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

// willHost says whether n, in parent, is a <template> that makes it a
// shadow root.
func (b *Builder) willHost(parent, n *Node) bool {
	if n.Tag != "template" || n.Namespace != "" || b.loose || b.plain || b.frag != nil && b.frag.o.Plain || !ShadowHostOK(parent) || parent.shadow != nil {
		return false
	}
	mode := LowerASCII(n.Attr("shadowrootmode"))
	if mode != "open" && mode != "closed" || parent.doc.NoShadow != nil && parent.doc.NoShadow(parent) {
		return false
	}
	return true
}

// shadow makes n's parent a shadow root if n's a <template> that says so:
// what's in it goes there then, and it nowhere.
func (b *Builder) shadow(parent, n *Node) bool {
	if !b.willHost(parent, n) {
		return false
	}
	mode := LowerASCII(n.Attr("shadowrootmode"))
	r := &Node{Type: FragmentNode, doc: parent.doc, host: parent,
		sr: &ShadowRoot{Mode: mode, Manual: LowerASCII(n.Attr("shadowrootslotassignment")) == "manual", RefTarget: refTargetOf(n), DelegatesFocus: n.HasAttr("shadowrootdelegatesfocus"),
			Serializable: n.HasAttr("shadowrootserializable"), Clonable: n.HasAttr("shadowrootclonable"), Internals: true, Declarative: true}}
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
