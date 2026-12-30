package dom

import (
	"strconv"
	"strings"
)

// The DOM written as XML (XMLSerializer, and innerHTML in XML documents),
// with the prefixes and namespace declarations Chrome gives it.

var (
	xmlText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	xmlAttr = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\t", "&#9;", "\n", "&#10;", "\r", "&#13;")
)

// SerializeXML is n as XML: itself, or only what it holds (each of those
// on its own, as innerHTML has them).
func (n *Node) SerializeXML(outer bool) string {
	w := &xmlWriter{}
	if outer {
		w.node(n, nsScope{})
		return w.sb.String()
	}
	for k := n.inside().FirstChild; k != nil; k = k.Next {
		w.n = 0
		w.node(k, nsScope{})
	}
	return w.sb.String()
}

type xmlWriter struct {
	sb strings.Builder
	n  int // prefixes made up
}

// nsScope is what's declared where something's written: the namespace of
// names with no prefix, and the prefixes', the nearest last.
type nsScope struct {
	def string
	in  []nsPrefix
}

type nsPrefix struct{ prefix, ns string }

// of is prefix's namespace.
func (s nsScope) of(prefix string) (string, bool) {
	for i := len(s.in) - 1; i >= 0; i-- {
		if s.in[i].prefix == prefix {
			return s.in[i].ns, true
		}
	}
	return "", false
}

// pick is a prefix for ns: want if that's one, else the nearest.
func (s nsScope) pick(ns, want string) string {
	if x, ok := s.of(want); ok && want != "" && x == ns {
		return want
	}
	for i := len(s.in) - 1; i >= 0; i-- {
		if p := s.in[i]; p.ns == ns {
			if x, _ := s.of(p.prefix); x == ns { // (not hidden by a nearer one)
				return p.prefix
			}
		}
	}
	return ""
}

func (s *nsScope) add(prefix, ns string) {
	s.in = append(s.in[:len(s.in):len(s.in)], nsPrefix{prefix, ns})
}

// made is a prefix of our own, for ns.
func (w *xmlWriter) made(s *nsScope, ns string) string {
	for {
		w.n++
		p := "ns" + strconv.Itoa(w.n)
		if _, taken := s.of(p); !taken {
			s.add(p, ns)
			return p
		}
	}
}

func (w *xmlWriter) attr(name, value string) {
	w.sb.WriteString(" " + name + `="` + xmlAttr.Replace(value) + `"`)
}

func (w *xmlWriter) node(n *Node, s nsScope) {
	switch n.Type {
	case TextNode:
		if n.CDATA {
			w.sb.WriteString("<![CDATA[" + n.Data + "]]>")
		} else {
			w.sb.WriteString(xmlText.Replace(n.Data))
		}
	case CommentNode:
		w.sb.WriteString("<!--" + n.Data + "-->")
	case ProcessingInstructionNode:
		w.sb.WriteString("<?" + n.Tag + " " + n.Data + "?>")
	case DoctypeNode:
		w.sb.WriteString("<!DOCTYPE " + n.Data)
		pub, sys := n.Attr("public"), n.Attr("system")
		if pub != "" {
			w.sb.WriteString(` PUBLIC "` + pub + `"`)
		} else if sys != "" {
			w.sb.WriteString(" SYSTEM")
		}
		if sys != "" {
			w.sb.WriteString(` "` + sys + `"`)
		}
		w.sb.WriteString(">")
	case DocumentNode, FragmentNode:
		if d := n.doc; n.Type == DocumentNode && d.XMLDeclared {
			w.sb.WriteString(`<?xml version="` + d.XMLVersion + `"`)
			if d.XMLEncoding != "" {
				w.sb.WriteString(` encoding="` + d.XMLEncoding + `"`)
			}
			if d.XMLStandalone {
				w.sb.WriteString(` standalone="yes"`)
			} else if d.XMLNotAlone {
				w.sb.WriteString(` standalone="no"`)
			}
			w.sb.WriteString("?>")
		}
		for k := n.FirstChild; k != nil; k = k.Next {
			w.node(k, s)
		}
	case ElementNode:
		w.element(n, s)
	}
}

func (w *xmlWriter) element(n *Node, s nsScope) {
	ns, inherited := n.NamespaceURI(), s.def
	// What it declares itself.
	own, declares, local := "", false, map[string]bool{}
	for i := range n.Attrs {
		if a := &n.Attrs[i]; a.NS == NSXMLNS {
			if a.Prefix() == "" {
				own, declares = a.Value, true
			} else {
				s.add(a.Local(), a.Value)
				local[a.Local()] = true
			}
		}
	}
	prefix, declare := "", ""
	switch owned := declares && own == ns; {
	case ns == NSXML:
		prefix = "xml"
	case inherited == ns:
	case ns == "":
		if !owned {
			declare = "xmlns"
		}
	default:
		if prefix = s.pick(ns, n.Prefix); owned && (n.Prefix == "" || prefix == "") {
			prefix = ""
		}
		switch {
		case prefix != "":
		case n.Prefix != "":
			if prefix = n.Prefix; local[prefix] {
				prefix = w.made(&s, ns)
			} else {
				s.add(prefix, ns)
			}
			declare = "xmlns:" + prefix
		case !owned:
			declare = "xmlns"
		}
	}
	name := n.Tag
	switch {
	case prefix == "":
		s.def = ns
	default:
		name = prefix + ":" + name
		if declares {
			s.def = own
		}
	}
	w.sb.WriteString("<" + name)
	if declare != "" {
		w.attr(declare, ns)
	}
	if n.writesNull() {
		w.sb.WriteString(` customelementregistry=""`)
	}
	for i := range n.Attrs {
		a := &n.Attrs[i]
		switch a.NS {
		case "":
			w.attr(a.Name, a.Value)
			continue
		case NSXMLNS:
			if a.Prefix() != "" {
				w.attr("xmlns:"+a.Local(), a.Value)
			} else if prefix != "" || own == ns {
				w.attr("xmlns", a.Value) // (else it says what isn't so)
			}
			continue
		case NSXML:
			w.attr("xml:"+a.Local(), a.Value)
			continue
		}
		p := s.pick(a.NS, a.Prefix())
		if p == "" {
			if p = a.Prefix(); p == "" {
				p = w.made(&s, a.NS)
			} else if _, taken := s.of(p); taken {
				p = w.made(&s, a.NS)
			} else {
				s.add(p, a.NS)
			}
			w.attr("xmlns:"+p, a.NS)
		}
		w.attr(p+":"+a.Local(), a.Value)
	}
	first := n.inside().FirstChild
	if first == nil {
		if n.Namespace != "" {
			w.sb.WriteString("/>")
			return
		} else if voids[n.Tag] || n.Tag == "basefont" || n.Tag == "bgsound" || n.Tag == "keygen" || n.Tag == "param" {
			w.sb.WriteString(" />")
			return
		}
	}
	w.sb.WriteString(">")
	for k := first; k != nil; k = k.Next {
		w.node(k, s)
	}
	w.sb.WriteString("</" + name + ">")
}
