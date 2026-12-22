package style

import (
	"net/url"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Fetch gets a style sheet's text.
type Fetch func(url string) (string, error)

// maxImportDepth bounds @import chains.
const maxImportDepth = 8

// Supports answers @supports: whether a declaration is one the engine
// accepts.
func (st *Styler) Supports(prop string, value []css.Token) bool {
	if strings.HasPrefix(prop, "--") {
		return true
	}
	if hasSubst(value) {
		return expand(prop, css.Tokenize("initial"), "ltr") != nil
	}
	_, ok := st.check(st.scratch(), prop, value, "ltr")
	return ok
}

// ParseSheet parses CSS with this Styler's @supports answers.
func (st *Styler) ParseSheet(src string) *css.Sheet {
	return css.Parse(src, css.Options{Supports: st.Supports})
}

// DocumentBase is the address the document's relative URLs resolve
// against: its first <base href>, or its own.
func DocumentBase(doc *dom.Document, docURL *url.URL) *url.URL {
	b := doc.Root.Find(func(n *dom.Node) bool { return n.Is(atom.Base) && n.HasAttr("href") })
	if b == nil || docURL == nil {
		return docURL
	}
	u, err := docURL.Parse(strings.TrimSpace(b.Attr("href")))
	if err != nil {
		return docURL
	}
	return u
}

// LoadDocument adds the document's style sheets, <style> and <link
// rel=stylesheet> in document order, with what they @import, then its
// adoptedStyleSheets; and each shadow tree's, for that tree. fetch may be
// nil (linked sheets are skipped). Errors fetching a sheet skip it, as
// browsers do.
func (st *Styler) LoadDocument(doc *dom.Document, docURL *url.URL, fetch Fetch) {
	base := DocumentBase(doc, docURL)
	if doc.Quirks && !st.quirks {
		st.quirks = true
		st.AddSheet(quirksOnce(), UA, nil, "")
	}
	st.loadTree(doc.Root, base, fetch, nil)
	for _, src := range doc.Adopted {
		sh := st.parseCached(src)
		st.loaded = append(st.loaded, loadedSheet{sheetText{"adopted", "", "", src}, sh})
		st.AddSheet(sh, Author, base, "")
	}
	for _, r := range doc.Root.ShadowRoots() {
		st.loadTree(r, base, fetch, r)
		for _, src := range r.ShadowInfo().Adopted {
			st.AddScopedSheet(st.parseCached(src), base, r)
		}
	}
}

// parseCached parses a sheet's text once for this Styler (components
// share their sheets between instances).
func (st *Styler) parseCached(src string) *css.Sheet {
	if sh, ok := st.parsed[src]; ok {
		return sh
	}
	if st.parsed == nil {
		st.parsed = map[string]*css.Sheet{}
	}
	sh := st.ParseSheet(src)
	st.parsed[src] = sh
	return sh
}

// loadTree adds the sheets in one tree (not in shadow trees in it), for
// scope (nil the document).
func (st *Styler) loadTree(root *dom.Node, base *url.URL, fetch Fetch, scope *dom.Node) {
	root.Walk(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode || n.Namespace == "svg" && n.Tag != "style" {
			return true
		}
		switch {
		case n.Tag == "style":
			if t := strings.ToLower(strings.TrimSpace(n.Attr("type"))); t != "" && t != "text/css" {
				return false
			}
			var sh *css.Sheet
			media := mediaAttr(n)
			text := n.TextContent()
			if n.Doc().Refused(n, false, text) {
				return false
			}
			if d := n.Doc(); d != nil {
				if o, ok := d.CSSOM[n]; ok && o[0] == text {
					text = o[1] // as a script changed it
				}
			}
			switch {
			case scope == nil && media == nil:
				sh = st.parseCached(text)
				st.loaded = append(st.loaded, loadedSheet{sheetText{"style", "", "", text}, sh})
			case scope == nil:
				sh = st.copySheet(st.parseCached(text)) // takes the media
				st.loaded = append(st.loaded, loadedSheet{sheetText{"style", "", n.Attr("media"), text}, sh})
			case media != nil:
				sh = st.copySheet(st.parseCached(text)) // takes the media
			default:
				sh = st.parseCached(text)
			}
			st.addWithImports(sh, base, media, "", fetch, 0, map[string]bool{}, scope)
			return false
		case n.Is(atom.Link):
			rels := strings.Fields(strings.ToLower(n.Attr("rel")))
			if !contains(rels, "stylesheet") || contains(rels, "alternate") || n.HasAttr("disabled") || fetch == nil {
				return false
			}
			if t := strings.ToLower(strings.TrimSpace(n.Attr("type"))); t != "" && t != "text/css" {
				return false
			}
			href := strings.TrimSpace(n.Attr("href"))
			if href == "" || base == nil || n.Doc().Refused(n, false, n.Attr("href")) {
				return false
			}
			u, err := base.Parse(href)
			if err != nil {
				return false
			}
			src, err := fetch(u.String())
			if err != nil {
				return false
			}
			if d := n.Doc(); d != nil {
				if o, ok := d.CSSOM[n]; ok && o[0] == src {
					src = o[1] // as a script changed it
				}
			}
			sh := st.parseCached(src)
			if n.Attr("media") != "" {
				sh = st.copySheet(sh) // takes the media
			}
			if scope == nil {
				st.loaded = append(st.loaded, loadedSheet{sheetText{"link", u.String(), n.Attr("media"), src}, sh})
			}
			st.addWithImports(sh, u, mediaAttr(n), "", fetch, 0, map[string]bool{u.String(): true}, scope)
			return false
		case n.Is(atom.Template), n.Is(atom.Noscript):
			return false
		}
		return true
	})
}

// copySheet is a shallow copy of a cached sheet whose rules can take
// media conditions without changing the cached one.
func (st *Styler) copySheet(sh *css.Sheet) *css.Sheet {
	c := *sh
	c.Rules = make([]*css.StyleRule, len(sh.Rules))
	for i, r := range sh.Rules {
		rc := *r
		c.Rules[i] = &rc
	}
	c.PositionTry = append([]css.PositionTry(nil), sh.PositionTry...)
	return &c
}

func mediaAttr(n *dom.Node) []css.MediaList {
	m := strings.TrimSpace(n.Attr("media"))
	if m == "" {
		return nil
	}
	return []css.MediaList{css.ParseMediaList(css.Tokenize(m))}
}

// addWithImports adds a sheet after the sheets it imports, under media
// conditions and a layer.
func (st *Styler) addWithImports(sh *css.Sheet, base *url.URL, media []css.MediaList, layer string, fetch Fetch, depth int, seen map[string]bool, scope *dom.Node) {
	for _, imp := range sh.Imports {
		if fetch == nil || depth >= maxImportDepth || base == nil {
			break
		}
		u, err := base.Parse(imp.URL)
		if err != nil || seen[u.String()] || st.ImportOK != nil && !st.ImportOK(u.String()) {
			continue
		}
		src, err := fetch(u.String())
		if err != nil {
			continue
		}
		seen[u.String()] = true
		m := media
		if !imp.Media.Empty() {
			m = append(media[:len(media):len(media)], imp.Media)
		}
		l := layer
		if imp.Layer != "" {
			name := imp.Layer
			if name == "\x00import" {
				name = "\x00import:" + u.String()
			}
			if l != "" {
				l += "." + name
			} else {
				l = name
			}
		}
		st.addWithImports(st.ParseSheet(src), u, m, l, fetch, depth+1, seen, scope)
		delete(seen, u.String())
	}
	if len(media) > 0 {
		for _, r := range sh.Rules {
			r.Media = append(media[:len(media):len(media)], r.Media...)
		}
		for i := range sh.PositionTry {
			sh.PositionTry[i].Media = append(media[:len(media):len(media)], sh.PositionTry[i].Media...)
		}
	}
	st.addSheet(sh, Author, base, layer, scope)
}
