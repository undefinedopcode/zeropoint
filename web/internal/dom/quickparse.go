package dom

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/htmlstream"
)

// Plain markup (what innerHTML is mostly given) is read straight into
// nodes here, several times faster than by the whole parser, whose tree is
// then made over into ours. It's for what needs none of HTML's mending, or
// next to none: quickFragment gives up at anything else, and the parser
// does it all. What it makes is always what the parser would
// (TestQuickFragment compares them).

// tagKind is how a start tag goes in, and its end tag comes out.
type tagKind uint8

const (
	tagOther   tagKind = iota // span and the like: nothing special
	tagFormat                 // b and the like, which the parser reopens where they're cut off
	tagA                      // <a>: one of those, never in another
	tagBlock                  // closes an open <p>
	tagP                      // <p>
	tagHeading                // h1 to h6
	tagItem                   // li: closes the one before
	tagTerm                   // dt and dd likewise
	tagButton                 // never in another
	tagVoid                   // has nothing in it
	tagRule                   // hr: void, but closes an open <p>
	tagTable                  // what's in it, down to its cells, is only these four
	tagSection                // tbody, thead and tfoot
	tagRow
	tagCell // as if outside the table: nothing in it closes what's round that
	tagSVG  // in which only its own are
)

type quickTag struct {
	name    string
	atom    atom.Atom
	kind    tagKind
	special bool // an item's start looks no further up than it for the one before
}

var quickTags = func() map[string]quickTag {
	m := map[string]quickTag{}
	add := func(kind tagKind, special bool, names string) {
		for _, n := range strings.Fields(names) {
			m[n] = quickTag{n, atom.Lookup([]byte(n)), kind, special}
		}
	}
	add(tagOther, false, "span label abbr cite sub sup mark time kbd var samp q dfn data del ins bdi bdo output meter progress picture video audio canvas")
	add(tagFormat, false, "b i em strong u s small code big tt strike font")
	add(tagA, false, "a")
	add(tagBlock, false, "address div") // (special, but not to an item)
	add(tagBlock, true, "article aside blockquote center details dir dl fieldset figcaption figure footer header hgroup main menu nav ol section summary ul")
	add(tagP, false, "p")
	add(tagHeading, true, "h1 h2 h3 h4 h5 h6")
	add(tagItem, true, "li")
	add(tagTerm, true, "dt dd")
	add(tagButton, true, "button")
	add(tagVoid, true, "br img input wbr")
	add(tagRule, true, "hr")
	add(tagTable, true, "table")
	add(tagSection, true, "tbody thead tfoot")
	add(tagRow, true, "tr")
	add(tagCell, true, "td th")
	add(tagSVG, false, "svg")
	return m
}()

// svgTags are SVG's elements that are read quickly: those that are plain,
// and named in lower case.
var svgTags = func() map[string]quickTag {
	m := map[string]quickTag{}
	for _, n := range strings.Fields("svg g path circle rect line polyline polygon ellipse use defs symbol text tspan stop mask") {
		m[n] = quickTag{n, atom.Lookup([]byte(n)), tagSVG, false}
	}
	return m
}()

// quickTagOf is the tag called name, if it's one quickFragment knows.
func quickTagOf(name string) (quickTag, bool) {
	if t, ok := quickTags[name]; ok {
		return t, true
	}
	if strings.IndexByte(name, '-') > 0 && atom.Lookup([]byte(name)) == 0 { // (a custom element)
		return quickTag{name: name}, true
	}
	return quickTag{}, false
}

// shareMax is the longest markup whose nodes' text is part of it, kept as
// long as any of them: a longer one's is copied.
const shareMax = 1 << 16

type quickOpen struct {
	n *Node
	quickTag
}

type quickParser struct {
	s      string
	i      int
	share  bool
	open   []quickOpen
	attrs  []Attr
	closed bool // the start tag read ended in />
}

// quickFragment is what ParseFragment makes of s in ctx, if s is plain
// enough; else false, nothing having changed.
func (d *Document) quickFragment(ctx *Node, s string) (*Node, bool) {
	var in quickTag
	if ctx != nil && ctx.Type == ElementNode {
		if ctx.Namespace != "" {
			return nil, false
		}
		t, ok := quickTagOf(ctx.Tag)
		if !ok && ctx.Tag != "body" {
			return nil, false
		}
		switch t.kind {
		case tagTable, tagSection, tagRow: // (as if it were open)
			in = t
		}
	}
	if strings.IndexByte(s, 0) >= 0 || strings.IndexByte(s, '\r') >= 0 {
		return nil, false
	}
	f := d.NewFragment()
	p := quickParser{s: s, share: len(s) <= shareMax, open: make([]quickOpen, 1, 32)}
	p.open[0] = quickOpen{f, in}
	for p.i < len(s) {
		if s[p.i] != '<' {
			j := strings.IndexByte(s[p.i:], '<')
			if j < 0 {
				j = len(s) - p.i
			}
			t := s[p.i : p.i+j]
			if strings.IndexByte(t, '&') >= 0 {
				t = html.UnescapeString(t)
			} else {
				t = p.keep(t)
			}
			p.i += j
			if p.inTable() && strings.Trim(t, " \n\t\f") != "" {
				return nil, false // (it'd go before the table)
			}
			p.add(&Node{Type: TextNode, Data: t, doc: d, Dirty: StyleDirty | LayoutDirty})
			continue
		}
		p.i++
		if p.i < len(s) && s[p.i] == '/' {
			p.i++
			if !p.end() {
				return nil, false
			}
		} else if !p.start(d) {
			return nil, false
		}
	}
	// It's all plain: what the document knows of its nodes.
	f.walkAll(func(n *Node) bool {
		if n.Type != ElementNode {
			return true
		}
		if len(n.Attrs) > 0 {
			if id := n.Attr("id"); id != "" {
				if _, dup := d.ids[id]; !dup {
					d.ids[id] = n
				}
			}
			d.selectMade(n)
		}
		return true
	})
	return f, true
}

// inTable says whether what's next is in a table, and in none of its cells.
func (p *quickParser) inTable() bool {
	k := p.open[len(p.open)-1].kind
	return k == tagTable || k == tagSection || k == tagRow
}

// toTable closes what's open in the innermost table down to one of the
// kinds given, if there's such a one.
func (p *quickParser) toTable(kinds ...tagKind) bool {
	for i := len(p.open) - 1; i >= 0; i-- {
		switch k := p.open[i].kind; {
		case slices.Contains(kinds, k):
			return i == len(p.open)-1 || p.cut(i+1)
		case k == tagTable, k == tagSVG:
			return false
		}
	}
	return false
}

func (p *quickParser) keep(s string) string {
	if p.share {
		return s
	}
	return strings.Clone(s)
}

// add puts n in what's open.
func (p *quickParser) add(n *Node) {
	in := p.open[len(p.open)-1].n
	if in.Type == ElementNode {
		in.Dirty |= ChildStyleDirty | ChildLayoutDirty
	}
	in.appendRaw(n)
}

// name reads a tag's name (one in lower case: the rest is the parser's).
func (p *quickParser) name() string {
	i := p.i
	if i >= len(p.s) || p.s[i] < 'a' || p.s[i] > 'z' {
		return ""
	}
	for p.i < len(p.s) {
		if c := p.s[p.i]; c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' {
			p.i++
		} else {
			break
		}
	}
	return p.s[i:p.i]
}

// cut closes the elements open from at on. Not if one's a formatting
// element, which would open again in what follows.
func (p *quickParser) cut(at int) bool {
	for _, o := range p.open[at:] {
		if o.kind == tagFormat || o.kind == tagA {
			return false
		}
	}
	clear(p.open[at:])
	p.open = p.open[:at]
	return true
}

// closeP closes the <p> that's open, if one is (in the same button).
func (p *quickParser) closeP() bool {
	for i := len(p.open) - 1; i > 0; i-- {
		switch p.open[i].kind {
		case tagP:
			return p.cut(i)
		case tagButton, tagCell:
			return true
		}
	}
	return true
}

// closeItem closes the item of this kind that's open, if one is that the
// next comes after.
func (p *quickParser) closeItem(kind tagKind) bool {
	for i := len(p.open) - 1; i > 0; i-- {
		if p.open[i].kind == kind {
			return p.cut(i)
		} else if p.open[i].special {
			return true
		}
	}
	return true
}

// end reads an end tag from its name on.
func (p *quickParser) end() bool {
	name := p.name()
	if name == "" || p.i >= len(p.s) || p.s[p.i] != '>' {
		return false
	}
	p.i++
	at := len(p.open) - 1
	if at > 0 && p.open[at].name == name {
		p.open[at] = quickOpen{}
		p.open = p.open[:at]
		return true
	}
	// Items' and paragraphs' end tags can be left out.
	t, ok := quickTags[name]
	if !ok {
		return false
	}
	switch t.kind {
	case tagBlock, tagItem, tagTerm, tagButton:
	case tagTable, tagSection, tagRow, tagCell:
		// (cells', rows' and sections' can be left out too)
		for ; at > 0; at-- {
			if p.open[at].name == name {
				return p.cut(at)
			} else if k := p.open[at].kind; k == tagTable || k == tagSVG || k == tagCell && t.kind == tagCell {
				return false
			}
		}
		return false
	default:
		return false
	}
	for ; at > 0; at-- {
		if o := p.open[at]; o.name == name {
			return p.cut(at)
		} else if o.kind != tagP && o.kind != tagItem && o.kind != tagTerm {
			return false
		}
	}
	return false
}

// start reads a start tag from its name on.
func (p *quickParser) start(d *Document) bool {
	var t quickTag
	var ok bool
	svg := p.open[len(p.open)-1].kind == tagSVG
	if name := p.name(); svg {
		t, ok = svgTags[name]
	} else {
		t, ok = quickTagOf(name)
		svg = t.kind == tagSVG
	}
	if !ok || !p.readAttrs(svg) {
		return false
	}
	if p.inTable() && (t.kind < tagTable || t.kind > tagCell) {
		return false
	}
	switch t.kind {
	case tagTable:
		ok = !p.inTable() && (d.Quirks || p.closeP())
	case tagSection:
		ok = p.toTable(tagTable)
	case tagRow:
		if ok = p.toTable(tagSection, tagTable); ok && p.open[len(p.open)-1].kind == tagTable {
			b := quickTags["tbody"]
			n := &Node{Type: ElementNode, Atom: b.atom, Tag: b.name, doc: d, Dirty: StyleDirty | LayoutDirty, Attrs: []Attr{}}
			p.add(n)
			p.open = append(p.open, quickOpen{n, b})
		}
	case tagCell:
		ok = p.toTable(tagRow)
	case tagBlock, tagP, tagRule:
		ok = p.closeP()
	case tagHeading:
		ok = p.closeP() && p.open[len(p.open)-1].kind != tagHeading
	case tagItem, tagTerm:
		ok = p.closeItem(t.kind) && p.closeP()
	case tagA, tagButton:
		for i := len(p.open) - 1; i > 0 && p.open[i].kind != tagCell; i-- {
			if p.open[i].kind == t.kind {
				return false
			}
		}
	}
	if !ok || len(p.open) > 500 { // (the parser gives up at 512)
		return false
	}
	if t.atom == 0 {
		t.name = p.keep(t.name)
	}
	n := &Node{Type: ElementNode, Atom: t.atom, Tag: t.name, doc: d, Dirty: StyleDirty | LayoutDirty}
	n.Attrs = make([]Attr, len(p.attrs))
	copy(n.Attrs, p.attrs)
	if svg {
		n.Namespace = "svg"
	}
	p.add(n)
	if t.kind != tagVoid && t.kind != tagRule && !(svg && p.closed) {
		p.open = append(p.open, quickOpen{n, t})
	}
	return true
}

// readAttrs reads a start tag's attributes (an SVG element's, if svg), and
// its end.
func (p *quickParser) readAttrs(svg bool) bool {
	p.attrs, p.closed = p.attrs[:0], false
	s := p.s
	for {
		at := p.i
		for p.i < len(s) && (s[p.i] == ' ' || s[p.i] == '\n' || s[p.i] == '\t') {
			p.i++
		}
		if p.i >= len(s) {
			return false
		}
		if s[p.i] == '>' {
			p.i++
			return true
		}
		if s[p.i] == '/' {
			if p.i+1 < len(s) && s[p.i+1] == '>' {
				p.i += 2
				p.closed = true
				return true
			}
			return false
		}
		if at == p.i {
			return false
		}
		at = p.i
		for p.i < len(s) {
			if c := s[p.i]; c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == ':' || c == '.' || c == '@' || svg && c >= 'A' && c <= 'Z' {
				p.i++
			} else {
				break
			}
		}
		name, ns := s[at:p.i], ""
		if svg {
			if name = htmlstream.SVGAttribute(name); name == "xmlns" {
				ns = NSXMLNS
			} else if strings.HasPrefix(name, "x") && strings.Contains(name, ":") {
				return false // (xlink:href: one with a namespace)
			}
		}
		switch name {
		case "", "is", "customelementregistry":
			return false
		}
		for i := range p.attrs {
			if p.attrs[i].Name == name {
				return false
			}
		}
		a := Attr{Name: name, NS: ns}
		if p.i < len(s) && s[p.i] == '=' {
			p.i++
			if p.i >= len(s) {
				return false
			}
			var v string
			if q := s[p.i]; q == '"' || q == '\'' {
				p.i++
				j := strings.IndexByte(s[p.i:], q)
				if j < 0 {
					return false
				}
				v = s[p.i : p.i+j]
				p.i += j + 1
			} else {
				at = p.i
			value:
				for ; p.i < len(s); p.i++ {
					switch s[p.i] {
					case ' ', '\n', '\t', '>':
						break value
					case '\f', '"', '\'', '=', '<', '`':
						return false
					}
				}
				if v = s[at:p.i]; v == "" {
					return false
				}
			}
			var ok bool
			if a.Value, ok = p.value(v); !ok {
				return false
			}
		} else if p.i < len(s) && s[p.i] != ' ' && s[p.i] != '\n' && s[p.i] != '\t' && s[p.i] != '/' && s[p.i] != '>' {
			return false
		}
		if x := atom.Lookup([]byte(name)); x != 0 {
			a.Name = x.String()
		} else {
			a.Name = p.keep(name)
		}
		p.attrs = append(p.attrs, a)
	}
}

// value is an attribute's value, its character references read: the plain
// ones, ended by a semicolon, and &s that begin none.
func (p *quickParser) value(v string) (string, bool) {
	i := strings.IndexByte(v, '&')
	if i < 0 {
		return p.keep(v), true
	}
	var b strings.Builder
	b.Grow(len(v))
	for i >= 0 {
		b.WriteString(v[:i])
		v = v[i:]
		j := 1
		for j < len(v) && (v[j] >= 'a' && v[j] <= 'z' || v[j] >= 'A' && v[j] <= 'Z' || v[j] >= '0' && v[j] <= '9' || j == 1 && v[j] == '#') {
			j++
		}
		switch {
		case j < len(v) && v[j] == ';' && j > 1:
			j++
			r := html.UnescapeString(v[:j])
			if strings.HasSuffix(r, ";") { // (none there is, or part of it)
				return "", false
			}
			b.WriteString(r)
		case j == 1, j < len(v) && v[j] == '=' && v[1] != '#': // (?a=1&b=2)
			b.WriteString(v[:j])
		default:
			return "", false
		}
		v = v[j:]
		i = strings.IndexByte(v, '&')
	}
	b.WriteString(v)
	return b.String(), true
}
