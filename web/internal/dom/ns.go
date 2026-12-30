package dom

import (
	"strings"

	"golang.org/x/net/html/atom"
)

// Namespaces. An element's Namespace is "" for HTML, "svg" and "math"
// for SVG and MathML, NoNS for none (null), and otherwise the
// namespace's URI. An attribute's NS is "" for none, or the URI.
const (
	NSHTML  = "http://www.w3.org/1999/xhtml"
	NSSVG   = "http://www.w3.org/2000/svg"
	NSMath  = "http://www.w3.org/1998/Math/MathML"
	NSXML   = "http://www.w3.org/XML/1998/namespace"
	NSXMLNS = "http://www.w3.org/2000/xmlns/"
	NSXLink = "http://www.w3.org/1999/xlink"
	// NoNS is an element's Namespace when it has none.
	NoNS = "\x00"
)

// ElementNS is the Namespace value for namespace URI ns ("" for none).
func ElementNS(ns string) string {
	switch ns {
	case NSHTML:
		return ""
	case NSSVG:
		return "svg"
	case NSMath:
		return "math"
	case "":
		return NoNS
	}
	return ns
}

// NamespaceURI is element n's namespace URI, "" for none.
func (n *Node) NamespaceURI() string {
	switch n.Namespace {
	case "":
		return NSHTML
	case "svg":
		return NSSVG
	case "math":
		return NSMath
	case NoNS:
		return ""
	}
	return n.Namespace
}

// QName is element n's qualified name (prefix:local).
func (n *Node) QName() string {
	if n.Prefix != "" {
		return n.Prefix + ":" + n.Tag
	}
	return n.Tag
}

// IsHTMLDoc says n's document is an HTML document (not an XML one).
func (n *Node) IsHTMLDoc() bool { return n.doc == nil || !n.doc.IsXML }

// NewElementNS is a new element in namespace URI ns ("" none), with
// prefix and local name as given (not lowercased).
func (d *Document) NewElementNS(ns, prefix, local string) *Node {
	n := &Node{Type: ElementNode, Tag: local, Prefix: prefix, Namespace: ElementNS(ns), doc: d, Dirty: StyleDirty | LayoutDirty}
	if n.Namespace == "" {
		n.Atom = atom.Lookup([]byte(local))
	}
	if d.Reg != nil && d.Reg.Scoped {
		n.SetRegistry(d.Reg)
	}
	d.selectMade(n)
	d.animationMade(n)
	return n
}

// Local is the attribute's local name.
func (a Attr) Local() string {
	if a.NS != "" {
		if i := strings.IndexByte(a.Name, ':'); i >= 0 {
			return a.Name[i+1:]
		}
	}
	return a.Name
}

// foreign says whether a is in a namespace, but by its name could be taken
// for one that's not.
func (a *Attr) foreign() bool {
	return a.NS != "" && a.NS != NSXMLNS && strings.IndexByte(a.Name, ':') < 0
}

// Prefix is the attribute's prefix ("" none).
func (a Attr) Prefix() string {
	if a.NS != "" {
		if i := strings.IndexByte(a.Name, ':'); i >= 0 {
			return a.Name[:i]
		}
	}
	return ""
}

// AttrIndexNS is the index of n's attribute in namespace ns ("" none)
// with local name local, or -1.
func (n *Node) AttrIndexNS(ns, local string) int {
	for i, a := range n.Attrs {
		if a.NS == ns && a.Local() == local {
			return i
		}
	}
	return -1
}

// AttrIndex is the index of n's first attribute with qualified name
// name (as stored: see AttrName), or -1.
func (n *Node) AttrIndex(name string) int {
	for i, a := range n.Attrs {
		if a.Name == name {
			return i
		}
	}
	return -1
}

// SetAttrNS sets the attribute in namespace ns ("" none) with local name
// local, made with prefix if it's new.
func (n *Node) SetAttrNS(ns, prefix, local, value string) {
	if i := n.AttrIndexNS(ns, local); i >= 0 {
		n.SetAttrAt(i, value)
		return
	}
	name := local
	if prefix != "" {
		name = prefix + ":" + local
	}
	n.Attrs = append(n.Attrs, Attr{Name: name, Value: value, NS: ns})
	n.attrChanged(name, "", value)
	n.attrHook(name, ns, "", false)
}

// SetAttrAt sets the value of n's i'th attribute.
func (n *Node) SetAttrAt(i int, value string) {
	name, ns := n.Attrs[i].Name, n.Attrs[i].NS
	if n.Attrs[i].Value == value {
		n.attrHook(name, ns, value, true)
		return
	}
	old := n.Attrs[i].Value
	n.Attrs[i].Value = value
	n.attrChanged(name, old, value)
	n.attrHook(name, ns, old, true)
}

// RemoveAttrAt removes n's i'th attribute.
func (n *Node) RemoveAttrAt(i int) {
	name, old, ns := n.Attrs[i].Name, n.Attrs[i].Value, n.Attrs[i].NS
	n.Attrs = append(n.Attrs[:i], n.Attrs[i+1:]...)
	n.attrChanged(name, old, "")
	n.attrHook(name, ns, old, true)
}

// LookupNamespaceURI is the namespace prefix ("" the default) is bound
// to at n ("" none), as the DOM's "locate a namespace" does.
func (n *Node) LookupNamespaceURI(prefix string) string {
	switch n.Type {
	case ElementNode:
		if prefix == "xml" {
			return NSXML
		}
		if prefix == "xmlns" {
			return NSXMLNS
		}
		if ns := n.NamespaceURI(); ns != "" && n.Prefix == prefix {
			return ns
		}
		for _, a := range n.Attrs {
			if a.NS != NSXMLNS {
				continue
			}
			if prefix != "" && a.Prefix() == "xmlns" && a.Local() == prefix || prefix == "" && a.Prefix() == "" && a.Local() == "xmlns" {
				return a.Value
			}
		}
		if p := n.ParentElement(); p != nil {
			return p.LookupNamespaceURI(prefix)
		}
		return ""
	case DocumentNode:
		for k := n.FirstChild; k != nil; k = k.Next {
			if k.Type == ElementNode {
				return k.LookupNamespaceURI(prefix)
			}
		}
		return ""
	case DoctypeNode, FragmentNode:
		return ""
	}
	if p := n.ParentElement(); p != nil {
		return p.LookupNamespaceURI(prefix)
	}
	return ""
}

// LookupPrefix is a prefix bound to namespace ns at n, and whether
// there is one ("locate a namespace prefix").
func (n *Node) LookupPrefix(ns string) (string, bool) {
	if ns == "" {
		return "", false
	}
	var el *Node
	switch n.Type {
	case ElementNode:
		el = n
	case DocumentNode:
		for k := n.FirstChild; k != nil; k = k.Next {
			if k.Type == ElementNode {
				el = k
				break
			}
		}
	case DoctypeNode, FragmentNode:
	default:
		el = n.ParentElement()
	}
	for ; el != nil; el = el.ParentElement() {
		if el.NamespaceURI() == ns && el.Prefix != "" {
			return el.Prefix, true
		}
		for _, a := range el.Attrs {
			if a.NS == NSXMLNS && a.Prefix() == "xmlns" && a.Value == ns {
				return a.Local(), true
			}
		}
	}
	return "", false
}
