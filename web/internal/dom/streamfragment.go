package dom

import (
	"slices"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/htmlstream"
)

// FragmentStream parses markup into a place in a document as it comes
// (streamHTML and its kind).
type FragmentStream struct {
	b    *Builder
	m    *maker
	x    *htmlstream.Parser
	last *Parsed
	into *Node // what it goes in
	ref  *Node // and before what there; nil: at its end
	o    FragmentOptions
	// gone are elements the sanitizer refused; open
	// those it unwrapped (and the root), in the parser's nodes.
	gone, open map[*Node]bool
	// before is what an unwrapped one was to go before, if not at its
	// parent's end: what's in it does.
	before map[*Node]*Node
	seen   map[*Node]bool // those the sanitizer's been asked about
	lost   bool
}

// FragmentOptions are how a FragmentStream goes about it.
type FragmentOptions struct {
	Scripting bool // <noscript>'s content is text
	// Keep says whether n, just parsed, is to be put in (it may take
	// attributes off it), and if not whether what's in it still is. (nil:
	// all is.)
	Keep func(n *Node) (keep, unwrap bool)
	// Plain has <template shadowrootmode>s stay templates.
	Plain bool
	// Made is told of each element once it's in, before what's in it.
	Made func(n *Node)
}

// StreamFragment is a stream into into, before ref (nil: at its end),
// parsed as if in ctx.
func StreamFragment(ctx, into, ref *Node, o FragmentOptions) *FragmentStream {
	f := &FragmentStream{m: newMaker(), into: into, ref: ref, o: o, gone: map[*Node]bool{}, open: map[*Node]bool{}, seen: map[*Node]bool{}}
	c := htmlstream.Context{Tag: ctx.Tag, Namespace: ctx.Namespace, Quirks: into.doc != nil && into.doc.Quirks}
	switch c.Namespace {
	case "":
	case "svg", "math":
		if c.Tag == "script" || c.Tag == "style" || c.Tag == "template" {
			c.Tag = "g" // (markup in it is markup, as in any of theirs)
		}
	default:
		c.Tag, c.Namespace = "div", "" // (it's no element HTML knows, by whatever name)
	}
	for n := ctx; n != nil && !c.Form; n = n.Parent {
		c.Form = n.Is(atom.Form)
	}
	x, h := htmlstream.NewFragment(c, htmlstream.Options{Scripting: o.Scripting, Instruction: instruction}, func(s htmlstream.Batch) { f.last = f.m.parsed(s) })
	root := parsedNode(h)
	f.x, f.m.nodes[h] = x, root
	f.b = &Builder{roots: map[*Node]*Node{root: into}, Live: true, root: true, frag: f}
	f.open[root] = true
	return f
}

// Lost says whether what it's to go before is no longer in what it goes in.
func (f *FragmentStream) Lost() bool { return f.lost || f.ref != nil && f.ref.Parent != f.into }

// Into is what it goes in.
func (f *FragmentStream) Into() *Node { return f.into }

// Write parses s, as far as the end of a script (returned): rest is what's
// after it. last says nothing follows s.
func (f *FragmentStream) Write(s string, last bool) (script *Node, rest string, err error) {
	f.last = nil
	rest, err = f.x.Write(s, true, last)
	return f.add(last && rest == ""), rest, err
}

// Stop ends it where it is.
func (f *FragmentStream) Stop() {
	f.last = nil
	f.x.Stop()
	f.add(true)
}

func (f *FragmentStream) add(last bool) *Node {
	p := f.last
	f.last = nil
	if p == nil {
		return nil
	}
	p.at, p.end = [2]int{}, 0
	for _, n := range p.made {
		if n.Tag == "script" {
			n.Started = true // (till its end)
		}
	}
	f.b.d = f.into.doc
	f.b.Add(p)
	f.b.order = nil
	return p.Script
}

// Made are the elements the last Write put in, in order.
func (f *FragmentStream) Made() []*Node { return slices.Clone(f.b.Made) }

// Aside does what may run scripts, from Made.
func (f *FragmentStream) Aside(do func()) {
	d := f.b.d
	was := d.parsing
	d.parsing = false
	do()
	d.parsing = was
	clear(f.b.fresh) // (they may have looked at any)
	f.b.marks = nil
}

// goes is before what in parent n goes, if anywhere: where the stream's
// place is, unless what it's to be before has gone, and if the sanitizer
// has it.
func (f *FragmentStream) goes(parent, ref, n *Node) (*Node, bool) {
	inert := f.inert(parent)
	if parent.doc == nil && !inert {
		parent.doc = f.into.doc // (a clone, not put anywhere yet)
	}
	if parent == f.into && ref == nil && !f.b.atEnd {
		if f.Lost() {
			f.lost = true
			f.drop(n)
			return nil, false
		}
		ref = f.ref
	}
	switch {
	case parent.Type == DocumentNode && n.Type != CommentNode:
		f.drop(n) // (a script's put the table it would go before there)
		return nil, false
	case f.gone[n]:
		f.drop(n) // (it's been moved, and is no more wanted there)
		return nil, false
	case f.open[n]:
		f.unwrap(parent, ref, n) // (so's what comes in it from now on)
		return nil, false
	}
	keep, unwrap := true, false
	if n.Type != TextNode && f.o.Keep != nil && !f.seen[n] {
		f.seen[n] = true
		keep, unwrap = f.o.Keep(n)
	}
	switch {
	case keep && inert:
		if !n.holds(parent) {
			f.setAside(parent, ref, n)
		}
	case keep:
		return ref, true
	case unwrap && !isTemplate(n):
		n.doc = parent.doc
		f.unwrap(parent, ref, n)
	default:
		f.drop(n)
	}
	return nil, false
}

// inert says whether n is in one refused, where nothing's made or loaded.
func (f *FragmentStream) inert(n *Node) bool {
	if len(f.gone) == 0 {
		return false
	}
	for n != nil {
		if f.gone[n] {
			return true
		}
		if n.Parent == nil {
			n = n.host
		} else {
			n = n.Parent
		}
	}
	return false
}

// setAside puts n in parent, itself in one refused, before ref or at its
// end, and does no more about it.
func (f *FragmentStream) setAside(parent, ref, n *Node) {
	switch {
	case n.Parent == nil:
	case n.doc != nil:
		n.Parent.RemoveChild(n)
	default:
		n.Parent.unlink(n)
	}
	if isTemplate(n) && n.doc == nil {
		n.doc = f.into.doc // (its contents are nowhere anyway)
	}
	prev := parent.LastChild
	if ref != nil {
		prev = ref.Prev
	}
	switch {
	case n.Type == TextNode && prev != nil && prev.Type == TextNode:
		prev.Data += n.Data
	case ref != nil:
		n.linkBefore(parent, ref)
	default:
		parent.appendRaw(n)
	}
}

// drop has n, refused, be nowhere: the parser still puts things in it, and
// may yet take them out to go elsewhere (so they're asked about too).
func (f *FragmentStream) drop(n *Node) {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
	n.doc = f.into.doc
	f.gone[n] = true
}

// unwrap has what's put in n, which isn't itself, go in parent before ref.
func (f *FragmentStream) unwrap(parent, ref, n *Node) {
	f.open[n] = true
	f.b.roots[n] = parent
	delete(f.before, n)
	if ref != nil && ref != f.ref {
		if f.before == nil {
			f.before = map[*Node]*Node{}
		}
		f.before[n] = ref
	}
	for k := n.FirstChild; k != nil; k = n.FirstChild {
		n.RemoveChild(k) // (it was filled before it was put anywhere)
		f.b.put(parent, ref, k)
	}
}

// at is what's put at the end of unwrapped n goes before (nil: where it
// goes is the end).
func (f *FragmentStream) at(n *Node) *Node {
	for ; n != nil; n = f.b.roots[n] {
		if r := f.before[n]; r != nil && r.Parent == f.b.in(n) {
			return r
		}
	}
	return nil
}

// SanitizedFragment is ParseFragment with what keep refuses left out as
// it's parsed (as FragmentOptions'), and shadow roots made where s has
// them. keep nil: ParseFragment's, for documents in quirks mode.
func (d *Document) SanitizedFragment(ctx *Node, s string, root *Node, keep func(*Node) (keep, unwrap bool)) *Node {
	f := d.NewFragment()
	if ctx == nil {
		ctx = d.NewElement("body")
	}
	x := StreamFragment(ctx, f, nil, FragmentOptions{Scripting: true, Keep: keep, Plain: keep == nil})
	for {
		script, rest, err := x.Write(s, true)
		if err != nil || script == nil && rest == "" {
			break
		}
		s = rest
	}
	d.fragmentParsed(f, ctx, root)
	return f
}
