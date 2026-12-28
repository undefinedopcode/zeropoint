package dom

import "strings"

// Lang is the language n says it's in, in lower case: the nearest xml:lang
// or lang attribute's, or the document's <meta http-equiv=
// content-language>'s. "" if nothing says. Slotted content is in its slot's
// if flat, its own parent's if not.
func (n *Node) Lang(flat bool) string {
	d := n.doc
	for p := n; p != nil; {
		if p.Type == ElementNode {
			if i := p.AttrIndexNS(NSXML, "lang"); i >= 0 {
				return strings.ToLower(p.Attrs[i].Value)
			}
			if p.HasAttr("lang") {
				return strings.ToLower(p.Attr("lang"))
			}
		}
		if flat {
			p = FlatParent(p)
			continue
		}
		if p.Parent == nil {
			p = p.Host()
			continue
		}
		p = p.Parent
	}
	return d.metaLang()
}

// metaLang is the language d's <meta http-equiv=content-language> says, in
// lower case.
func (d *Document) metaLang() string {
	if d == nil {
		return ""
	}
	h := d.Head()
	if h == nil {
		return ""
	}
	for m := h.LastChild; m != nil; m = m.Prev {
		if m.Tag != "meta" || !strings.EqualFold(m.Attr("http-equiv"), "content-language") {
			continue
		}
		l := strings.TrimSpace(m.Attr("content"))
		if strings.ContainsRune(l, ',') {
			return ""
		}
		if f := strings.Fields(l); len(f) > 0 {
			return strings.ToLower(f[0])
		}
		return ""
	}
	return ""
}
