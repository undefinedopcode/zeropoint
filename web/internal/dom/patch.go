package dom

import (
	"html"
	"strconv"
	"strings"
	"unicode"
)

// <template for=name>, as it's parsed, isn't put in: what's in it goes
// where a <?marker name=name?> is, or in place of what's between a <?start
// name=name?> and its <?end?>, in what the template would have gone in.
// (To the parser it's a template like another: only where things go
// differs. Contents are HTML's wherever they go, as in Chrome.)

// patch is one being parsed.
type patch struct {
	to         *Node // what it goes in
	start, end *Node // the instructions (one, for a marker; end may be nil)
}

// place is where what's parsed in n goes: in what, and before what. at
// says that ref nil is that one's very end.
func (b *Builder) place(n *Node) (to, ref *Node, at bool) {
	to = b.in(n)
	if p := b.patches[n]; p != nil {
		if p.end != nil && p.end.Parent == p.to {
			ref = p.end
		}
		return to, ref, true
	}
	if b.frag != nil {
		ref = b.frag.at(n)
	}
	return to, ref, false
}

// patching has n, a <template for> that would go in parent, be where
// what's parsed in it goes elsewhere, if there's a place of its name.
func (b *Builder) patching(parent, n *Node) bool {
	if n.Type != ElementNode || n.Tag != "template" || n.Namespace != "" || b.willHost(parent, n) {
		return false
	}
	name := n.Attr("for")
	if name == "" {
		return false
	}
	scope := parent
	if d := parent.doc; d != nil && d.Body() == parent && parent.Parent != nil {
		scope = parent.Parent // (so that the head's within reach)
	}
	start := b.marked(scope, name)
	if start == nil {
		return false
	}
	p := &patch{to: start.Parent, start: start}
	if start.Tag == "marker" {
		p.end = start
	} else {
		var old []*Node
		depth := 0
	siblings:
		for k := start.Next; k != nil; k = k.Next {
			if k.Type == ProcessingInstructionNode {
				switch k.Tag {
				case "start":
					depth++
				case "end":
					if depth == 0 {
						p.end = k
						break siblings
					}
					depth--
				}
			}
			old = append(old, k)
		}
		d := p.to.doc
		d.Making++ // (what this has frames' scripts do isn't to write in it)
		for _, k := range old {
			if k.Parent == p.to {
				b.takeOut(k)
			}
		}
		d.Making--
	}
	if n.doc == nil {
		n.doc = parent.doc
	}
	if b.patches == nil {
		b.patches = map[*Node]*patch{}
	}
	b.patches[n] = p
	return true
}

// patched is the end of n: its instructions go.
func (b *Builder) patched(n *Node) {
	p := b.patches[n]
	if p == nil {
		return
	}
	delete(b.patches, n)
	b.takeOut(p.start)
	if p.end != nil && p.end != p.start {
		b.takeOut(p.end)
	}
}

// takeOut takes n from wherever it is.
func (b *Builder) takeOut(n *Node) {
	if n.Parent == nil {
		return
	}
	if b.Live {
		if n.Type == ElementNode && !b.quiet(n) {
			b.marks = nil // (scripts may hear of it)
		}
		n.Parent.RemoveChild(n)
		return
	}
	n.Parent.unlink(n)
	n.Walk(func(k *Node) bool {
		if id := k.Attr("id"); id != "" && k.doc != nil && k.doc.ids[id] == k {
			delete(k.doc.ids, id)
		}
		return true
	})
}

// quiet says whether nothing in n has scripts that hear of its going.
func (b *Builder) quiet(n *Node) bool {
	ok := true
	n.Walk(func(k *Node) bool {
		if k.Tag == "iframe" || k.Tag == "object" || k.shadow != nil || strings.Contains(k.Tag, "-") || k.HasAttr("is") {
			ok = false
		}
		return ok
	})
	return ok
}

// marks are the instructions of a tree that things may go at, by name:
// those there were when it was looked through, and what's been put in
// since.
type marks struct {
	root *Node
	by   map[string][]*Node
}

func markName(n *Node) string {
	if n.Type != ProcessingInstructionNode || n.Tag != "marker" && n.Tag != "start" {
		return ""
	}
	for _, a := range n.InstructionAttrs() {
		if a.Name == "name" {
			return a.Value
		}
	}
	return ""
}

func (m *marks) add(n *Node) {
	if s := markName(n); s != "" {
		m.by[s] = append(m.by[s], n)
	}
}

// marked is the first instruction in scope that has things go there by
// name.
func (b *Builder) marked(scope *Node, name string) *Node {
	root := scope
	for root.Parent != nil {
		root = root.Parent
	}
	if b.marks == nil || b.marks.root != root {
		b.marks = &marks{root: root, by: map[string][]*Node{}}
		root.Walk(func(k *Node) bool {
			b.marks.add(k)
			return true
		})
	}
	var first *Node
	left := b.marks.by[name][:0]
	for _, k := range b.marks.by[name] {
		if k.Parent == nil || markName(k) != name {
			continue // (it's been used)
		}
		left = append(left, k)
		if k != scope && scope.Contains(k) && (first == nil || k.Precedes(first)) {
			first = k
		}
	}
	b.marks.by[name] = left
	return first
}

// InstructionAttrs are a processing instruction's attributes: its data,
// read as what's in a tag's (as XML has it; up to a > if there's one), if
// all of it is that.
func (n *Node) InstructionAttrs() []Attr {
	var out []Attr
	s := n.Data
	for first := true; ; first = false {
		t := strings.TrimLeft(s, " \t\r\n")
		spaced := first || t != s
		s = t
		if s == "" || s[0] == '>' || strings.HasPrefix(s, "/>") {
			return out
		}
		i := strings.IndexAny(s, "= \t\r\n<>\"'/")
		if i <= 0 || !spaced {
			return nil
		}
		name := s[:i]
		for j, r := range name {
			if !nameStart(r) && (j == 0 || !unicode.Is(nameMore, r)) {
				return nil
			}
		}
		s = strings.TrimLeft(s[i:], " \t\r\n")
		if s == "" || s[0] != '=' {
			return nil
		}
		s = strings.TrimLeft(s[1:], " \t\r\n")
		if s == "" || s[0] != '"' && s[0] != '\'' {
			return nil
		}
		i = strings.IndexByte(s[1:], s[0])
		if i < 0 {
			return nil
		}
		v, ok := xmlValue(s[1 : 1+i])
		if !ok {
			return nil
		}
		s = s[i+2:]
		for _, a := range out {
			if a.Name == name {
				return nil
			}
		}
		if name != "xmlns" && !strings.HasPrefix(name, "xmlns:") {
			out = append(out, Attr{Name: name, Value: v})
		}
	}
}

// xmlValue is an attribute's value as XML writes it.
func xmlValue(s string) (string, bool) {
	if strings.IndexFunc(s, func(r rune) bool { return r == '<' || !xmlChar(r) }) >= 0 {
		return "", false
	}
	s = strings.NewReplacer("\r\n", " ", "\t", " ", "\n", " ", "\r", " ").Replace(s)
	if strings.IndexByte(s, '&') < 0 {
		return s, true
	}
	var sb strings.Builder
	for {
		i := strings.IndexByte(s, '&')
		if i < 0 {
			sb.WriteString(s)
			return sb.String(), true
		}
		sb.WriteString(s[:i])
		j := strings.IndexByte(s[i:], ';')
		if j < 0 {
			return "", false
		}
		ref := s[i+1 : i+j]
		s = s[i+j+1:]
		switch ref {
		case "lt", "gt", "amp", "quot", "apos":
			sb.WriteString(html.UnescapeString("&" + ref + ";"))
			continue
		}
		num, base := strings.CutPrefix(ref, "#")
		if !base {
			return "", false
		}
		b := 10
		if h, ok := strings.CutPrefix(num, "x"); ok {
			num, b = h, 16
		}
		c, err := strconv.ParseUint(num, b, 32)
		if err != nil || c > unicode.MaxRune || !xmlChar(rune(c)) {
			return "", false
		}
		sb.WriteRune(rune(c))
	}
}

// nameStart says whether r can begin a name in XML, and nameMore is what
// else can be in one.
func nameStart(r rune) bool {
	return r == ':' || r == '_' || r|0x20 >= 'a' && r|0x20 <= 'z' || r >= 0xC0 && r <= 0x2FF && r != 0xD7 && r != 0xF7 ||
		r >= 0x370 && r <= 0x1FFF && r != 0x37E || r == 0x200C || r == 0x200D || r >= 0x2070 && r <= 0x218F ||
		r >= 0x2C00 && r <= 0x2FEF || r >= 0x3001 && r <= 0xD7FF || r >= 0xF900 && r <= 0xFDCF || r >= 0xFDF0 && r <= 0xFFFD ||
		r >= 0x10000 && r <= 0xEFFFF
}

var nameMore = &unicode.RangeTable{R16: []unicode.Range16{{Lo: '-', Hi: '.', Stride: 1}, {Lo: '0', Hi: '9', Stride: 1}, {Lo: 0xB7, Hi: 0xB7, Stride: 1},
	{Lo: 0x300, Hi: 0x36F, Stride: 1}, {Lo: 0x203F, Hi: 0x2040, Stride: 1}}, LatinOffset: 3}

// xmlChar says whether r can be in an XML document.
func xmlChar(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r < 0xD800 || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= unicode.MaxRune
}
