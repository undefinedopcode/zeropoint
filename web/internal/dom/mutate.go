package dom

import (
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

func (d *Document) NewComment(s string) *Node {
	return &Node{Type: CommentNode, Data: s, doc: d}
}

// Clone is a copy of n (deep: with its subtree), not in the tree.
func (n *Node) Clone(deep bool) *Node {
	c := &Node{Type: n.Type, Atom: n.Atom, Tag: n.Tag, Namespace: n.Namespace, Data: n.Data,
		Attrs: append([]Attr(nil), n.Attrs...), doc: n.doc, Dirty: StyleDirty | LayoutDirty}
	if deep {
		for k := n.FirstChild; k != nil; k = k.Next {
			c.appendRaw(k.Clone(true))
		}
	}
	return c
}

// CloneInto is a copy of n (with its subtree, if deep) made in d, as
// importNode makes one: d's from the start, not adopted from n's.
func (n *Node) CloneInto(d *Document, deep bool) *Node {
	c := n.Clone(deep)
	c.Walk(func(x *Node) bool { x.doc = d; return true })
	return c
}

// ParseFragment parses s as HTML in the context of element ctx (as
// innerHTML does), returning the nodes made, in a fragment.
func (d *Document) ParseFragment(ctx *Node, s string) *Node {
	hctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	if ctx != nil && ctx.Type == ElementNode {
		hctx = &html.Node{Type: html.ElementNode, Data: ctx.Tag, DataAtom: ctx.Atom, Namespace: ctx.Namespace}
	}
	f := d.NewFragment()
	nodes, err := html.ParseFragment(strings.NewReader(s), hctx)
	if err != nil {
		return f
	}
	for _, h := range nodes {
		f.appendRaw(d.convert(h))
	}
	return f
}

// voids are elements with no end tag.
var voids = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true,
}

// HTML is n serialized as HTML: outer (its own tags too) or only what it
// holds (innerHTML).
func (n *Node) HTML(outer bool) string {
	var sb strings.Builder
	if outer {
		serialize(&sb, n)
	} else {
		for k := n.FirstChild; k != nil; k = k.Next {
			serialize(&sb, k)
		}
	}
	return sb.String()
}

var textEsc = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", " ", "&nbsp;")
var attrEsc = strings.NewReplacer("&", "&amp;", `"`, "&quot;", " ", "&nbsp;")

func serialize(sb *strings.Builder, n *Node) {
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
		sb.WriteString("<?" + n.Tag + " " + n.Data + ">")
	case DoctypeNode:
		sb.WriteString("<!DOCTYPE " + n.Data + ">")
	case DocumentNode, FragmentNode:
		for k := n.FirstChild; k != nil; k = k.Next {
			serialize(sb, k)
		}
	case ElementNode:
		sb.WriteString("<" + n.Tag)
		for _, a := range n.Attrs {
			sb.WriteString(" " + a.Name + `="` + attrEsc.Replace(a.Value) + `"`)
		}
		sb.WriteString(">")
		if voids[n.Tag] && n.Namespace == "" {
			return
		}
		for k := n.FirstChild; k != nil; k = k.Next {
			serialize(sb, k)
		}
		sb.WriteString("</" + n.Tag + ">")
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
		sb.WriteString(xmlTextEsc.Replace(n.Data))
	case ElementNode:
		sb.WriteString("<" + n.Tag)
		extra := ""
		if more != nil {
			extra = more(n)
		}
		styled := false
		for _, a := range n.Attrs {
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
		sb.WriteString("</" + n.Tag + ">")
	}
}

// Adopt makes n (and its subtree) d's, taking it out of its parent
// first (adoptNode).
func (n *Node) Adopt(d *Document) {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
	n.setDoc(d)
}
