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

// metaLang is the language d's <meta http-equiv=content-language>s say, in lower
// case: the last to have come or changed, wherever it's gone since.
func (d *Document) metaLang() string {
	if d == nil {
		return ""
	}
	if !d.langKnown {
		d.langKnown = true
		d.Root.Walk(func(n *Node) bool {
			if n.Pragma("content-language") && n.HasAttr("content") {
				d.lang = pragmaLang(n.Attr("content"))
			}
			return true
		})
	}
	return d.lang
}

// FindLang has what Lang falls back on found now, not when it's first asked
// for: before a few threads ask.
func (n *Node) FindLang() { n.doc.metaLang() }

// LangSaid takes in what n, a <meta> its document met or that changed,
// says its language is; whether that's news.
func (n *Node) LangSaid() bool {
	d := n.doc
	if d == nil || !n.Pragma("content-language") || !n.HasAttr("content") || !d.Root.Contains(n) {
		return false
	}
	was, l := d.lang, pragmaLang(n.Attr("content"))
	known := d.langKnown
	d.lang, d.langKnown = l, true
	if known && was == l {
		return false
	}
	d.Root.MarkStyle(true)
	return true
}

// pragmaLang is the language content gives (a list gives none).
func pragmaLang(content string) string {
	if strings.ContainsRune(content, ',') {
		return ""
	}
	if f := strings.Fields(content); len(f) == 1 {
		return strings.ToLower(f[0])
	}
	return ""
}
