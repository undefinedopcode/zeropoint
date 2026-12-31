package dom

import (
	"bufio"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/net/html/charset"

	"github.com/undefinedopcode/zeropoint/web/internal/xmlent"
)

// ParseXML reads an XML document (XHTML, SVG or any other XML) with
// namespaces, as a browser's XML parser does: its elements in the
// namespaces their prefixes and xmlns attributes say. contentType is the
// document's type (application/xhtml+xml, image/svg+xml...). A document
// that isn't well-formed is an error.
func ParseXML(r io.Reader, contentType string) (*Document, error) {
	return parseXML(r, contentType, charset.NewReaderLabel)
}

// ParseXMLText is ParseXML for text already decoded (by its header's
// charset): its <?xml encoding?> is ignored.
func ParseXMLText(r io.Reader, contentType string) (*Document, error) {
	return parseXML(r, contentType, func(_ string, r io.Reader) (io.Reader, error) { return r, nil })
}

// xmlDeclRE finds an XML declaration's encoding and standalone.
var xmlDeclRE = regexp.MustCompile(`^\s*version\s*=\s*["'][^"']*["'](?:\s+encoding\s*=\s*["']([^"']*)["'])?(?:\s+standalone\s*=\s*["'](yes|no)["'])?`)

func parseXML(r io.Reader, contentType string, charsetReader func(string, io.Reader) (io.Reader, error)) (*Document, error) {
	d := NewXMLDocument(contentType)
	d.XMLVersion = "1.0"
	if err := d.parseXML(r, charsetReader, nil, nil); err != nil {
		return nil, err
	}
	return d, nil
}

// nsBindings are the namespaces of prefixes, and of names with none ("").
type nsBindings map[string]string

// parseXMLFragment is s parsed as what ctx (nil: a <body>) holds.
func (d *Document) parseXMLFragment(ctx *Node, s string) (*Node, error) {
	in := nsBindings{"xml": NSXML, "xmlns": NSXMLNS, "": NSHTML}
	var up []*Node
	for n := ctx; n != nil && n.Type == ElementNode; n = n.Parent {
		up = append(up, n)
	}
	for i := len(up) - 1; i >= 0; i-- {
		n := up[i]
		in[n.Prefix] = n.NamespaceURI()
		for _, a := range n.Attrs {
			if a.NS == NSXMLNS {
				if a.Prefix() == "" {
					in[""] = a.Value
				} else {
					in[a.Local()] = a.Value
				}
			}
		}
	}
	f := d.NewFragment()
	return f, d.parseXML(strings.NewReader(s), nil, f, in)
}

// cdataTap reads for the decoder, and keeps the first of what it's read
// since from was cleared: the decoder doesn't say what's a CDATA section.
type cdataTap struct {
	*bufio.Reader
	from []byte
}

func (t *cdataTap) ReadByte() (byte, error) {
	b, err := t.Reader.ReadByte()
	if err == nil && len(t.from) < len(cdataStart) {
		t.from = append(t.from, b)
	}
	return b, err
}

const cdataStart = "<![CDATA["

// parseXML parses r into d, or (in one) into fragment frag, where bound are
// the namespaces declared around it.
func (d *Document) parseXML(r io.Reader, charsetReader func(string, io.Reader) (io.Reader, error), frag *Node, bound nsBindings) error {
	br := bufio.NewReader(r)
	if b, _ := br.Peek(3); string(b) == "\ufeff" { // (a byte order mark isn't text)
		br.Discard(3)
	}
	tap := &cdataTap{Reader: br}
	dec := xml.NewDecoder(tap)
	dec.Strict = true
	if charsetReader != nil {
		dec.CharsetReader = func(name string, r io.Reader) (io.Reader, error) {
			r, err := charsetReader(name, r)
			if err != nil {
				return nil, err
			}
			tap = &cdataTap{Reader: bufio.NewReader(r)}
			return tap, nil
		}
	}
	type scope = nsBindings
	cur := d.Root
	scopes := []scope{{"xml": NSXML, "xmlns": NSXMLNS}}
	base := 0 // how deep the top is
	if frag != nil {
		cur, scopes, base = frag, []scope{bound}, 1
	}
	lookup := func(prefix string) (string, bool) {
		ns, ok := scopes[len(scopes)-1][prefix]
		return ns, ok
	}
	depth := base
	text := false // text was last (so the < after it has been read)
	for {
		tap.from = tap.from[:0]
		tok, err := dec.RawToken()
		wasText := text
		text = false
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 && d.DocumentElement() != nil {
				return errors.New("xml: more than one root element")
			}
			if depth >= MaxDepth {
				return errors.New("xml: elements nested too deep")
			}
			if !qname(t.Name) {
				return fmt.Errorf("xml: bad name %s:%s", t.Name.Space, t.Name.Local)
			}
			for _, a := range t.Attr {
				if !qname(a.Name) {
					return fmt.Errorf("xml: bad attribute name %s:%s", a.Name.Space, a.Name.Local)
				}
			}
			// the element's namespace declarations first
			sc := scopes[len(scopes)-1]
			copied := false
			for _, a := range t.Attr {
				prefix := ""
				switch {
				case a.Name.Space == "xmlns":
					prefix = a.Name.Local
					if a.Value == "" && frag != nil {
						continue // (it's as if it weren't there)
					}
					if a.Value == "" || prefix == "xmlns" || prefix == "xml" && a.Value != NSXML {
						return fmt.Errorf("xml: bad namespace declaration xmlns:%s", prefix)
					}
				case a.Name.Space == "" && a.Name.Local == "xmlns":
				default:
					continue
				}
				if !copied {
					nsc := scope{}
					for k, v := range sc {
						nsc[k] = v
					}
					sc, copied = nsc, true
				}
				sc[prefix] = a.Value
			}
			scopes = append(scopes, sc)
			ns, ok := lookup(t.Name.Space)
			if !ok && t.Name.Space != "" {
				return fmt.Errorf("xml: unbound prefix %s", t.Name.Space)
			}
			n := cur.doc.NewElementNS(ns, t.Name.Space, t.Name.Local)
			for _, a := range t.Attr {
				at := Attr{Name: a.Name.Local, Value: a.Value}
				switch {
				case a.Name.Space == "xmlns" && a.Value == "":
					continue
				case a.Name.Space == "" && a.Name.Local == "xmlns":
					at.NS = NSXMLNS
				case a.Name.Space != "":
					ans, ok := lookup(a.Name.Space)
					if !ok {
						return fmt.Errorf("xml: unbound prefix %s", a.Name.Space)
					}
					at.Name, at.NS = a.Name.Space+":"+a.Name.Local, ans
				}
				if n.AttrIndexNS(at.NS, at.Local()) >= 0 {
					return fmt.Errorf("xml: attribute %s repeated", at.Name)
				}
				n.Attrs = append(n.Attrs, at)
				if n.Namespace == "" && at.NS == "" {
					switch at.Name {
					case "is":
						n.SetIsValue(at.Value)
					case "customelementregistry":
						d.ceAttrs = true
					}
				}
			}
			if id := n.Attr("id"); id != "" && frag == nil {
				if _, dup := d.ids[id]; !dup {
					d.ids[id] = n
				}
			}
			cur.appendRaw(n)
			cur = n
			if isTemplate(n) {
				cur = n.Content()
				cur.Parent = n // (till it ends)
			}
			depth++
		case xml.EndElement:
			// (RawToken doesn't check it matches)
			q := t.Name.Local
			if t.Name.Space != "" {
				q = t.Name.Space + ":" + q
			}
			if t := cur.ContentOf(); t != nil {
				cur.Parent = nil
				cur = t
			}
			if depth == base || cur.QName() != q {
				return fmt.Errorf("xml: </%s> doesn't close an element", q)
			}
			scopes = scopes[:len(scopes)-1]
			cur = cur.Parent
			depth--
		case xml.CharData:
			if depth == 0 {
				if strings.TrimSpace(string(t)) != "" {
					return errors.New("xml: text outside the root element")
				}
				continue
			}
			start := cdataStart
			if wasText {
				start = start[1:]
			}
			if strings.HasPrefix(string(tap.from), start) {
				n := cur.doc.NewText(string(t))
				n.CDATA = true
				cur.appendRaw(n)
				continue
			}
			text = true
			if len(t) == 0 {
			} else if l := cur.LastChild; l != nil && l.Type == TextNode && !l.CDATA {
				l.Data += string(t)
			} else {
				cur.appendRaw(cur.doc.NewText(string(t)))
			}
		case xml.Comment:
			cur.appendRaw(cur.doc.NewComment(string(t)))
		case xml.ProcInst:
			if t.Target == "xml" {
				if frag != nil {
					return errors.New("xml: a declaration, not at the beginning")
				}
				if m := xmlDeclRE.FindStringSubmatch(string(t.Inst)); m != nil {
					d.XMLDeclared, d.XMLNotAlone = true, m[2] == "no"
					d.XMLEncoding, d.XMLStandalone = m[1], m[2] == "yes"
				}
				continue
			}
			cur.appendRaw(cur.doc.NewProcessingInstruction(t.Target, strings.TrimLeft(string(t.Inst), " \t\r\n")))
		case xml.Directive:
			// only a doctype, before the root element (<!CDATA[ is no
			// CDATA section)
			dt := doctype(string(t), d)
			if dt == nil || depth != 0 || frag != nil || d.DocumentElement() != nil {
				return fmt.Errorf("xml: <!%.20s not allowed here", string(t))
			}
			cur.appendRaw(dt)
			if xhtmlDoctypes[dt.Attr("public")] {
				dec.Entity = xhtmlEntities()
			}
			if own := xmlent.Declared(string(t)); own != nil {
				all := maps.Clone(dec.Entity)
				if all == nil {
					all = own
				}
				maps.Copy(all, own)
				dec.Entity = all
			}
		}
	}
	if depth != base || frag == nil && d.DocumentElement() == nil {
		return errors.New("xml: no root element, or one not closed")
	}
	if frag != nil {
		return nil
	}
	if d.ceAttrs {
		d.Root.parsedRegistries()
		d.ceAttrs = false
	}
	return nil
}

// qname says n is a namespace-well-formed name: a local name, with a
// prefix or not, neither with a colon or starting with a digit, - or .
func qname(n xml.Name) bool {
	ncname := func(s string) bool {
		return s != "" && !strings.ContainsRune(s, ':') && !strings.ContainsAny(s[:1], "0123456789-.")
	}
	return ncname(n.Local) && (n.Space == "" || ncname(n.Space))
}

// NewXMLDocument is an empty XML document of type contentType.
func NewXMLDocument(contentType string) *Document {
	d := &Document{ids: map[string]*Node{}, IsXML: true, ContentType: contentType}
	d.Root = &Node{Type: DocumentNode, doc: d}
	return d
}

// xhtmlDoctypes are the doctypes' public identifiers that have a
// document know HTML's named entities, as browsers do in place of reading
// the DTD: others know XML's five alone.
var xhtmlDoctypes = map[string]bool{
	"-//W3C//DTD XHTML 1.0 Transitional//EN": true, "-//W3C//DTD XHTML 1.0 Strict//EN": true, "-//W3C//DTD XHTML 1.0 Frameset//EN": true,
	"-//W3C//DTD XHTML 1.1//EN": true, "-//W3C//DTD XHTML Basic 1.0//EN": true,
	"-//W3C//DTD XHTML 1.1 plus MathML 2.0//EN": true, "-//W3C//DTD XHTML 1.1 plus MathML 2.0 plus SVG 1.1//EN": true,
	"-//W3C//DTD MathML 2.0//EN": true, "-//WAPFORUM//DTD XHTML Mobile 1.0//EN": true,
	"-//WAPFORUM//DTD XHTML Mobile 1.1//EN": true, "-//WAPFORUM//DTD XHTML Mobile 1.2//EN": true,
}

// entityNames are HTML's named entities (those with a semicolon), but
// for two.
//
//go:embed entities.txt
var entityNames string

// xhtmlEntities is what they stand for.
var xhtmlEntities = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, n := range strings.Fields(entityNames) {
		m[n] = html.UnescapeString("&" + n + ";")
	}
	m["nLt"], m["nGt"] = "\u226a\u20d2", "\u226b\u20d2" // (package html hasn't these)
	return m
})

var doctypeRE = regexp.MustCompile(`^DOCTYPE\s+([^\s\[>]+)(?:\s+(?:PUBLIC\s+(?:"([^"]*)"|'([^']*)')\s+(?:"([^"]*)"|'([^']*)')|SYSTEM\s+(?:"([^"]*)"|'([^']*)')))?`)

// doctype is the doctype a <!DOCTYPE ...> directive makes, or nil.
func doctype(dir string, d *Document) *Node {
	m := doctypeRE.FindStringSubmatch(dir)
	if m == nil {
		return nil
	}
	if rest := strings.TrimLeft(dir[len(m[0]):], " \t\r\n"); rest != "" && rest[0] != '[' {
		return nil // (PUBLIC with no system identifier, say)
	}
	return d.NewDoctype(m[1], m[2]+m[3], m[4]+m[5]+m[6]+m[7])
}
