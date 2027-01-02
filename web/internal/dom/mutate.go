package dom

import (
	"bytes"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// What scripts need of the tree beyond what parsing gives: fragments,
// copies, HTML in and out.

// NewFragment is an empty DocumentFragment.
func (d *Document) NewFragment() *Node { return &Node{Type: FragmentNode, doc: d} }

// NewComment is a new comment node.
// NewDoctype is <!DOCTYPE name>, with its public and system ids (as
// the parser keeps them: attributes public and system).
func (d *Document) NewDoctype(name, public, system string) *Node {
	n := &Node{Type: DoctypeNode, Data: name, doc: d}
	n.Attrs = []Attr{{Name: "public", Value: public}, {Name: "system", Value: system}}
	return n
}

// NewProcessingInstruction is <?target data?>.
func (d *Document) NewProcessingInstruction(target, data string) *Node {
	return &Node{Type: ProcessingInstructionNode, Tag: target, Data: data, doc: d}
}

// NewAttribute is a node for an attribute of that name.
func (d *Document) NewAttribute(name string) *Node {
	return &Node{Type: AttributeNode, Tag: name, doc: d}
}

// IsParent says whether n's a kind of node that has children.
func (n *Node) IsParent() bool {
	return n.Type == DocumentNode || n.Type == ElementNode || n.Type == FragmentNode
}

func (d *Document) NewComment(s string) *Node {
	return &Node{Type: CommentNode, Data: s, doc: d}
}

// Clone is a copy of n (deep: with its subtree), not in the tree.
func (n *Node) Clone(deep bool) *Node { return n.clone(n.doc, deep, nil) }

func (n *Node) clone(d *Document, deep bool, fallback *Registry) *Node {
	if n.Type == DocumentNode && n.doc != nil {
		// A document's is a document, without a window.
		o := n.doc
		d = &Document{ids: map[string]*Node{}, IsXML: o.IsXML, ContentType: o.ContentType, URL: o.URL, Quirks: o.Quirks, Plain: o.Plain, Shadows: o.Shadows}
		if o.Reg != nil && o.Reg.Scoped {
			d.Reg = o.Reg
		}
	}
	c := &Node{Type: n.Type, Atom: n.Atom, Tag: n.Tag, Namespace: n.Namespace, Prefix: n.Prefix, Data: n.Data, CDATA: n.CDATA,
		Attrs: append([]Attr(nil), n.Attrs...), doc: d, Dirty: StyleDirty | LayoutDirty, Started: n.Started && n.Tag == "script"}
	if n.Type == ElementNode && n.Atom == atom.Input {
		c.State = n.State & (Checked | CheckedSet | CheckDirty | Indeterminate)
	}
	if n.Type == DocumentNode {
		d.Root = c
	}
	d.animationMade(c)
	if n.doc != nil && d != nil && len(n.doc.Nonces) > 0 {
		if x, ok := n.doc.Nonces[n]; ok {
			if d.Nonces == nil {
				d.Nonces = map[*Node][2]string{}
			}
			d.Nonces[c] = x
		}
	}
	if n.Type == ElementNode && (n.ce != nil || d != n.doc) {
		n.cloneRegistry(c, d, fallback)
		if is, ok := n.IsValue(); ok {
			c.SetIsValue(is)
		}
		if n.Registry() == nil && n.KeepsNull() {
			fallback = nil // (its children's too)
		}
	}
	if deep {
		for k := n.FirstChild; k != nil; k = k.Next {
			c.appendRaw(k.clone(d, true, fallback))
		}
		if n.content != nil && n.Type == ElementNode {
			cc := c.Content()
			for k := n.content.FirstChild; k != nil; k = k.Next {
				cc.appendRaw(k.clone(cc.doc, true, nil))
			}
		}
	}
	// A clonable shadow root comes too, with its tree (deep or not).
	if r := n.shadow; r != nil && r.sr.Clonable {
		sr := *r.sr
		sr.ver, sr.slots, sr.Adopted = 0, nil, slices.Clone(r.sr.Adopted)
		cr := &Node{Type: FragmentNode, doc: d, host: c, sr: &sr}
		r.cloneRegistry(cr, d, nil)
		for k := r.FirstChild; k != nil; k = k.Next {
			cr.appendRaw(k.clone(d, true, nil))
		}
		c.shadow = cr
	}
	d.selectMade(c)
	if deep && c.Is(atom.Select) {
		c.settle()
	}
	return c
}

// CloneInto is a copy of n (with its subtree, if deep) made in d, as
// importNode makes one: d's from the start, not adopted from n's.
// Elements with no custom element registry get fallback.
func (n *Node) CloneInto(d *Document, deep bool, fallback *Registry) *Node {
	return n.clone(d, deep, fallback)
}

// ParseFragment parses s as HTML in the context of element ctx (as
// innerHTML does), returning the nodes made, in a fragment. Their custom
// element registry is root's (nil: ctx's).
func (d *Document) ParseFragment(ctx *Node, s string, root *Node) *Node {
	if f, ok := d.quickFragment(ctx, s); ok {
		d.fragmentParsed(f, ctx, root)
		return f
	}
	return d.parseFragment(ctx, s, root)
}

// parseFragment is ParseFragment by the whole parser.
func (d *Document) parseFragment(ctx *Node, s string, root *Node) *Node {
	hctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	if ctx != nil && ctx.Type == ElementNode {
		ns := ctx.Namespace
		switch ns {
		case "", "svg", "math":
		default: // (it's no element HTML knows, by whatever name)
			ns = ""
			ctx = &Node{Type: ElementNode, Tag: "div", Atom: atom.Div, Parent: ctx.Parent}
		}
		if ns != "" && (ctx.Tag == "script" || ctx.Tag == "style" || ctx.Tag == "template") {
			// (markup in it is markup, as in any of theirs, not text as
			// in HTML's)
			ctx = &Node{Type: ElementNode, Namespace: ns, Tag: "g", Atom: atom.Lookup([]byte("g"))}
		}
		if ns != "" || ctx.Tag != "head" { // (in a head, as in a body)
			hctx = &html.Node{Type: html.ElementNode, Data: ctx.Tag, DataAtom: atom.Lookup([]byte(ctx.Tag)), Namespace: ns}
		}
	}
	if low := LowerASCII(s); d.Quirks && strings.Contains(low, "<table") || // (a table in a <p> stays there)
		strings.Contains(low, "<template") && (strings.Contains(low, "<?") || strings.Contains(low, "<svg") || strings.Contains(low, "<math")) ||
		strings.Contains(low, "<![cdata[") && strings.Contains(low, "&") || // (patches, or what html's parser leaves off at)
		attrsSorted(low) {
		return d.SanitizedFragment(ctx, s, root, nil)
	}
	f := d.NewFragment()
	nodes, err := html.ParseFragment(bytes.NewReader(markPIs([]byte(s))), hctx)
	if err != nil {
		return f
	}
	for _, h := range nodes {
		f.appendRaw(d.convert(h))
	}
	d.fragmentParsed(f, ctx, root)
	return f
}

// XMLFragment is ParseFragment in an XML document: an error where s isn't
// well-formed.
func (d *Document) XMLFragment(ctx *Node, s string, root *Node) (*Node, error) {
	f, err := d.parseXMLFragment(ctx, s)
	if err != nil {
		return nil, err
	}
	d.fragmentParsed(f, ctx, root)
	return f, nil
}

// fragmentParsed settles what's been parsed into f, for root (or ctx): the
// custom elements' registry, and scripts that aren't to run.
func (d *Document) fragmentParsed(f, ctx, root *Node) {
	if root == nil {
		root = ctx
	}
	reg := d.Reg
	switch {
	case root == nil || root.fragment():
	case isTemplate(root):
		reg = nil // (it's for its contents)
	default:
		reg = root.Registry()
	}
	if reg != d.global() {
		f.ce = &ceInfo{reg: reg, own: true} // (what's parsed is in it)
	}
	if d.ceAttrs || f.ce != nil {
		f.parsedRegistries()
		d.ceAttrs, f.ce = false, nil
	}
	// Scripts parsed as a fragment don't run (but see Unstart).
	f.walkAll(func(x *Node) bool {
		if x.Type == ElementNode && x.Tag == "script" {
			x.Started = true
		}
		return true
	})
}

// Unstart clears "already started" on the scripts in n's subtree, for
// fragments whose scripts do run (createContextualFragment,
// *HTMLUnsafe's runScripts). src is the markup they came from: one it
// ends in, with no end tag, still doesn't.
func (n *Node) Unstart(src string) {
	open := n
	for open.LastChild != nil {
		open = open.LastChild
	}
	if open.Type == TextNode {
		open = open.Parent
	}
	if src = LowerASCII(src); strings.Contains(src[max(strings.LastIndex(src, "<script"), 0):], "</script") {
		open = nil
	}
	n.walkAll(func(x *Node) bool {
		if x.Type == ElementNode && x.Tag == "script" && x != open {
			x.Started, x.ForceAsync = false, true
		}
		return true
	})
}

// voids are elements with no end tag.
var voids = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "frame": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true,
}

// HTML is n serialized as HTML: outer (its own tags too) or only what it
// holds (innerHTML).
func (n *Node) HTML(outer bool) string {
	var sb strings.Builder
	if outer {
		serialize(&sb, n)
	} else {
		for k := n.inside().FirstChild; k != nil; k = k.Next {
			serialize(&sb, k)
		}
	}
	return sb.String()
}

// ShadowHTML is what n holds as HTML with shadow roots written out as
// <template shadowrootmode> (getHTML): the serializable ones if
// serializable, and those in roots. n's own shadow root comes first.
func (n *Node) ShadowHTML(serializable bool, roots []*Node) string {
	var sb strings.Builder
	o := &shadowOpts{serializable, roots}
	if n.Type == ElementNode {
		o.root(&sb, n)
	}
	for k := n.inside().FirstChild; k != nil; k = k.Next {
		serializeOpts(&sb, k, o)
	}
	return sb.String()
}

type shadowOpts struct {
	serializable bool
	roots        []*Node
}

// root writes host n's shadow root, if it's one to write.
func (o *shadowOpts) root(sb *strings.Builder, n *Node) {
	r := n.shadow
	if r == nil {
		return
	}
	want := o.serializable && r.sr.Serializable
	for _, x := range o.roots {
		want = want || x == r
	}
	if !want {
		return
	}
	sb.WriteString(`<template shadowrootmode="` + r.sr.Mode + `"`)
	if r.sr.DelegatesFocus {
		sb.WriteString(` shadowrootdelegatesfocus=""`)
	}
	if r.sr.Serializable {
		sb.WriteString(` shadowrootserializable=""`)
	}
	if r.sr.Manual {
		sb.WriteString(` shadowrootslotassignment="manual"`)
	}
	if r.sr.Clonable {
		sb.WriteString(` shadowrootclonable=""`)
	}
	if t := r.sr.RefTarget; t != nil {
		sb.WriteString(` shadowrootreferencetarget="` + attrEsc.Replace(*t) + `"`)
	}
	if n.doc != nil && !(n.doc.Reg == nil && r.Registry() == nil) && !(n.doc.global() != nil && globalOf(r.Registry()) != nil) {
		sb.WriteString(` shadowrootcustomelementregistry=""`)
	}
	sb.WriteString(">")
	for k := r.FirstChild; k != nil; k = k.Next {
		serializeOpts(sb, k, o)
	}
	sb.WriteString("</template>")
}

var textEsc = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", " ", "&nbsp;")
var attrEsc = strings.NewReplacer("&", "&amp;", `"`, "&quot;", " ", "&nbsp;", "<", "&lt;", ">", "&gt;")

func serialize(sb *strings.Builder, n *Node) { serializeOpts(sb, n, nil) }

func serializeOpts(sb *strings.Builder, n *Node, o *shadowOpts) {
	switch n.Type {
	case TextNode:
		if p := n.Parent; p != nil && p.Type == ElementNode && p.Namespace == "" {
			switch p.Tag {
			case "script", "style", "xmp", "iframe", "noembed", "noframes", "plaintext", "noscript":
				sb.WriteString(n.Data)
				return
			}
		}
		sb.WriteString(textEsc.Replace(n.Data))
	case CommentNode:
		sb.WriteString("<!--" + n.Data + "-->")
	case ProcessingInstructionNode:
		sb.WriteString("<?" + n.Tag + " " + n.Data + "?>")
	case DoctypeNode:
		sb.WriteString("<!DOCTYPE " + n.Data + ">")
	case DocumentNode, FragmentNode:
		for k := n.FirstChild; k != nil; k = k.Next {
			serializeOpts(sb, k, o)
		}
	case ElementNode:
		sb.WriteString("<" + n.QName())
		if n.writesNull() {
			sb.WriteString(` customelementregistry=""`)
		}
		if is, ok := n.IsValue(); ok && !n.HasAttr("is") {
			sb.WriteString(` is="` + attrEsc.Replace(is) + `"`)
		}
		for _, a := range n.Attrs {
			sb.WriteString(" " + a.Name + `="` + attrEsc.Replace(a.Value) + `"`)
		}
		sb.WriteString(">")
		if voids[n.Tag] && n.Namespace == "" {
			return
		}
		if o != nil {
			o.root(sb, n)
		}
		for k := n.inside().FirstChild; k != nil; k = k.Next {
			serializeOpts(sb, k, o)
		}
		sb.WriteString("</" + n.QName() + ">")
	}
}

// Contains says whether c is n or under it.
func (n *Node) Contains(c *Node) bool {
	for ; c != nil; c = c.Parent {
		if c == n {
			return true
		}
	}
	return false
}

var xmlTextEsc = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
var xmlAttrEsc = strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;")

// XML is n's markup as XML (an inline <svg> as an SVG file), each
// element's style attribute followed by what more(element) gives, when
// that isn't "": declarations that win over those before them.
func (n *Node) XML(more func(*Node) string) string {
	var sb strings.Builder
	serializeXML(&sb, n, more)
	return sb.String()
}

func serializeXML(sb *strings.Builder, n *Node, more func(*Node) string) {
	switch n.Type {
	case TextNode:
		if n.CDATA {
			sb.WriteString("<![CDATA[" + n.Data + "]]>")
			return
		}
		sb.WriteString(xmlTextEsc.Replace(n.Data))
	case ElementNode:
		sb.WriteString("<" + n.QName())
		extra := ""
		if more != nil {
			extra = more(n)
		}
		styled := false
		attrs := n.Attrs
		if more != nil {
			attrs = n.AttrsNow() // (to be drawn)
		}
		for _, a := range attrs {
			v := a.Value
			if a.Name == "style" && extra != "" {
				v, styled = strings.TrimRight(strings.TrimSpace(v), ";")+";"+extra, true
			}
			sb.WriteString(" " + a.Name + `="` + xmlAttrEsc.Replace(v) + `"`)
		}
		if extra != "" && !styled {
			sb.WriteString(` style="` + xmlAttrEsc.Replace(extra) + `"`)
		}
		sb.WriteString(">")
		for k := n.FirstChild; k != nil; k = k.Next {
			serializeXML(sb, k, more)
		}
		sb.WriteString("</" + n.QName() + ">")
	}
}

// Adopt makes n (and its subtree) d's, taking it out of its parent
// first (adoptNode).
func (n *Node) Adopt(d *Document) {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
	from := n.doc
	n.setDoc(d)
	if from != nil && from != d && from.Left != nil {
		from.Left(n, d)
	}
}

// Normalize is the DOM's normalize(): in n's subtree, empty text nodes
// are removed, and each run of adjacent ones made one (the first, with
// the others' text).
func (n *Node) Normalize(each func()) {
	var texts []*Node
	n.Walk(func(x *Node) bool {
		if x != n && x.Type == TextNode && !x.CDATA {
			texts = append(texts, x)
		}
		return true
	})
	for _, t := range texts {
		if t.Parent == nil && t != n {
			continue // (joined to one before it)
		}
		if t.Data == "" {
			each()
			t.Parent.RemoveChild(t)
			continue
		}
		// (each by itself, as observers are told)
		for x := t.Next; x != nil && x.Type == TextNode && !x.CDATA; x = t.Next {
			if x.Data != "" {
				length := Len16(t.Data)
				t.ReplaceData(length, 0, x.Data)
				// (ranges in it, and before it, move into t)
				t.rangesMerged(x, length)
			}
			each()
			t.Parent.RemoveChild(x)
		}
	}
}

// attrsSorted says whether s, in lower case, may have a formatting element
// with more than one attribute: html's parser puts theirs in order by name.
func attrsSorted(s string) bool {
	for {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			return false
		}
		s = s[i+1:]
		j := 0
		for j < len(s) && s[j] >= 'a' && s[j] <= 'z' {
			j++
		}
		if t, ok := quickTags[s[:j]]; s[:j] != "nobr" && (!ok || t.kind != tagFormat && t.kind != tagA) {
			continue
		}
		s = s[j:]
		e := strings.IndexByte(s, '>')
		if e < 0 {
			return false
		}
		spaces, equals, quotes := 0, 0, 0
		for _, c := range []byte(s[:e]) {
			switch c {
			case ' ', '\n', '\t', '\r', '\f':
				spaces++
			case '/': // (between two, not in an address)
				if quotes == 0 {
					spaces++
				}
			case '=':
				equals++
			case '"', '\'':
				quotes++
			}
		}
		if spaces > 1 || equals > 1 || quotes&1 != 0 {
			return true
		}
	}
}
