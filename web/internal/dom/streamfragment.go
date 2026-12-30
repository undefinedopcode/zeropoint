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
	// gone are elements the sanitizer refused, and what's in them; open
	// those it unwrapped (and the root), in the parser's nodes.
	gone, open map[*Node]bool
	lost       bool
}

// FragmentOptions are how a FragmentStream goes about it.
type FragmentOptions struct {
	Scripting bool // <noscript>'s content is text
	// Keep says whether n, just parsed, is to be put in (it may take
	// attributes off it), and if not whether what's in it still is. (nil:
	// all is.)
	Keep func(n *Node) (keep, unwrap bool)
	// Made is told of each element once it's in, before what's in it.
	Made func(n *Node)
}

// StreamFragment is a stream into into, before ref (nil: at its end),
// parsed as if in ctx.
func StreamFragment(ctx, into, ref *Node, o FragmentOptions) *FragmentStream {
	f := &FragmentStream{m: newMaker(), into: into, ref: ref, o: o, gone: map[*Node]bool{}, open: map[*Node]bool{}}
	c := htmlstream.Context{Tag: ctx.Tag, Namespace: ctx.Namespace, Quirks: into.doc != nil && into.doc.Quirks}
	if c.Namespace != "svg" && c.Namespace != "math" {
		c.Namespace = ""
	} else if c.Tag == "script" || c.Tag == "style" {
		c.Tag = "g" // (markup in it is markup, as in any of theirs)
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
}

// goes is before what in parent n goes, if anywhere: where the stream's
// place is, unless what it's to be before has gone, and if the sanitizer
// has it.
func (f *FragmentStream) goes(parent, ref, n *Node) (*Node, bool) {
	b := f.b
	if parent == f.into && ref == nil {
		if f.Lost() {
			f.lost = true
			f.drop(nil, n)
			return nil, false
		}
		ref = f.ref
	}
	if f.gone[parent] || f.gone[n] {
		f.drop(parent, n)
		return nil, false
	}
	if n.Type == TextNode || n.doc != nil || f.o.Keep == nil {
		return ref, true
	}
	keep, unwrap := f.o.Keep(n)
	switch {
	case keep:
		return ref, true
	case unwrap:
		n.doc = parent.doc
		f.open[n] = true
		b.roots[n] = parent
	default:
		f.drop(nil, n)
	}
	return nil, false
}

// drop has n, refused, be nowhere, or in parent, refused as well: the
// parser still puts things in it.
func (f *FragmentStream) drop(parent, n *Node) {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
	n.doc = f.into.doc
	f.gone[n] = true
	if parent != nil && !n.holds(parent) {
		parent.appendRaw(n)
	}
}
