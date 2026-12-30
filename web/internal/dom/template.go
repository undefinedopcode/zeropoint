package dom

import "golang.org/x/net/html/atom"

// <template>'s contents: a fragment of its own, in a document of its own
// that no window shows, so what's in one isn't found, styled, loaded, run
// or upgraded where the template is.

// isTemplate says whether n is an HTML <template>.
func isTemplate(n *Node) bool {
	return n.Atom == atom.Template && n.Type == ElementNode && n.Namespace == ""
}

// Inert is the document d's templates' contents are in.
func (d *Document) Inert() *Document {
	if d.inert == nil {
		x := &Document{ids: map[string]*Node{}, IsXML: d.IsXML, ContentType: d.ContentType, URL: d.URL, Quirks: d.Quirks, Plain: d.Plain}
		x.Root = &Node{Type: DocumentNode, doc: x}
		x.inert = x // (a template's in a template)
		if d.IsXML {
			x.ContentType = "application/xml"
		}
		d.inert = x
	}
	return d.inert
}

// IsInert says whether d is where templates' contents are.
func (d *Document) IsInert() bool { return d.inert == d }

// Content is a template's contents, or nil if n isn't one.
func (n *Node) Content() *Node {
	if n.content == nil && isTemplate(n) && n.doc != nil {
		n.content = n.doc.Inert().NewFragment()
		n.content.content = n
	}
	if n.Type != ElementNode {
		return nil
	}
	return n.content
}

// ContentOf is the template n is the contents of, or nil.
func (n *Node) ContentOf() *Node {
	if n.Type != FragmentNode {
		return nil
	}
	return n.content
}

// inside is the node n's markup is in: a template's contents, or n.
func (n *Node) inside() *Node {
	if c := n.Content(); c != nil {
		return c
	}
	return n
}

// walkAll is Walk, into templates' contents too.
func (n *Node) walkAll(f func(*Node) bool) {
	if !f(n) {
		return
	}
	if n.content != nil && n.Type == ElementNode {
		n.content.walkAll(f)
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		c.walkAll(f)
	}
}
