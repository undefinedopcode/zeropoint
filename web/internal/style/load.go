package style

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"

	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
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
		if !fnsOK(value) {
			return false
		}
		return Known(prop)
	}
	c, done := st.checker()
	defer done()
	_, ok := st.check(c, prop, value, "ltr")
	return ok
}

var initialWord = css.Tokenize("initial")

// Known says whether prop is a property the styler knows.
func Known(prop string) bool { return prop == "all" || expand(prop, initialWord, "ltr") != nil }

// ParseSheet parses CSS with this Styler's @supports answers.
func (st *Styler) ParseSheet(src string) *css.Sheet {
	o := css.Options{Supports: st.Supports}
	if st.quirks { // (its @supports, but not CSS.supports())
		o.Supports = func(prop string, v []css.Token) bool { return st.Supports(prop, quirked(prop, v)) }
	}
	return css.Parse(src, o)
}

// DocumentBase is the address the document's relative URLs resolve
// against: its first <base href>, or its own.
func DocumentBase(doc *dom.Document, docURL *url.URL) *url.URL {
	b := doc.Root.Find(func(n *dom.Node) bool { return n.Is(atom.Base) && n.HasAttr("href") })
	if b == nil || docURL == nil {
		return docURL
	}
	u, err := wurl.Ref(docURL, strings.TrimSpace(b.Attr("href")))
	if err != nil {
		return docURL
	}
	if doc.BaseOK != nil && !doc.BaseOK(b, u) {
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
	st.docBase = base
	st.scheme = PageScheme(doc)
	if !doc.IsXML && !st.html {
		st.html = true
		st.AddSheet(htmlOnce(), UA, nil, "")
	}
	if doc.Quirks && !st.quirks {
		st.quirks = true
		st.AddSheet(quirksOnce(), UA, nil, "")
	}
	st.loadTree(doc.Root, base, fetch, nil)
	baseOf := func(a dom.AdoptedSheet) *url.URL {
		if a.Base != "" {
			if u, err := url.Parse(a.Base); err == nil {
				return u
			}
		}
		return base
	}
	for _, a := range doc.Adopted {
		sh := st.parseCached(a.Text)
		st.loaded = append(st.loaded, loadedSheet{sheetText{"adopted", a.Base, "", a.Text}, sh})
		st.owner = doc.Root
		st.AddSheet(sh, Author, baseOf(a), "")
	}
	slices.SortStableFunc(st.FontFaces, func(a, b FontFaceRule) int {
		return st.layerRank(a.rank, false, false) - st.layerRank(b.rank, false, false)
	})
	for _, p := range doc.Registered {
		st.register(p)
	}
	for _, r := range doc.Root.ShadowRoots() {
		st.loadTree(r, base, fetch, r)
		for _, a := range r.ShadowInfo().Adopted {
			st.owner = r
			st.AddScopedSheet(st.parseCached(a.Text), baseOf(a), r)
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
	sh := st.parse(src)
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
			if !sheetType(n) || !sheetWanted(n, false, scope) {
				return false
			}
			var sh *css.Sheet
			media := mediaAttr(n)
			text := n.ChildText()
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
			st.owner = n
			st.addWithImports(sh, base, media, "", fetch, 0, map[string]bool{}, scope)
			return false
		case n.Is(atom.Link):
			rels := dom.Keywords(n.Attr("rel"))
			if !contains(rels, "stylesheet") || n.HasAttr("disabled") || fetch == nil {
				return false
			}
			if !sheetType(n) || !sheetWanted(n, contains(rels, "alternate"), scope) {
				return false
			}
			href := strings.TrimSpace(n.Attr("href"))
			if href == "" || base == nil || n.Doc().Refused(n, false, n.Attr("href")) {
				return false
			}
			u, err := wurl.Ref(base, href)
			if d := n.Doc(); d != nil {
				if s, ok := d.LinkSheet[n]; ok && s == "" {
					return false // (its first hasn't come)
				} else if ok {
					u, err = url.Parse(s)
				}
			}
			if err != nil {
				return false
			}
			src, err := fetch(u.String())
			if err != nil {
				return false
			}
			if d := n.Doc(); d != nil {
				if d.SheetOK != nil && !d.SheetOK(n, u, src) {
					return false
				}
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
			st.owner = n
			st.addWithImports(sh, st.sheetFrom(u), mediaAttr(n), "", fetch, 0, map[string]bool{u.String(): true}, scope)
			return false
		case n.Is(atom.Template), n.Is(atom.Noscript):
			return false
		}
		return true
	})
}

// sheetType says whether a style element or link n is of CSS.
func sheetType(n *dom.Node) bool {
	return n.CSSType()
}

// SheetSet is the title of doc's style sheets that apply, of those that have
// one: what a <meta http-equiv=default-style> says or the first such sheet
// has, whichever's first. Once there's one it stays, whatever goes or comes.
func SheetSet(doc *dom.Document) string {
	if doc.SheetSet != "" {
		return doc.SheetSet
	}
	doc.Root.Find(func(n *dom.Node) bool {
		if !doc.MetasDue[n] {
			doc.SheetSet = NamesSet(n)
		}
		return doc.SheetSet != ""
	})
	return doc.SheetSet
}

// NamesSet is the title n has the sheets that apply be of, if none did
// before ("": n says nothing of it).
func NamesSet(n *dom.Node) string {
	switch {
	case n.IsStyle() && sheetType(n):
		return n.Attr("title")
	case n.Is(atom.Link) && sheetType(n) && !n.HasAttr("disabled"):
		if rels := dom.Keywords(n.Attr("rel")); contains(rels, "stylesheet") && !contains(rels, "alternate") {
			return n.Attr("title")
		}
	case n.Pragma("default-style"):
		return n.Attr("content")
	}
	return ""
}

// sheetWanted says whether sheet n is of those that apply, by its title: in
// a shadow tree (scope) that says nothing.
func sheetWanted(n *dom.Node, alternate bool, scope *dom.Node) bool {
	title := n.Attr("title")
	if n.Doc() != nil && n.Doc().LinksOn[n] {
		return true
	}
	if title == "" || scope != nil || n.Doc() == nil {
		return !alternate
	}
	return title == SheetSet(n.Doc())
}

// sheetFrom is where the sheet asked for at u came from.
func (st *Styler) sheetFrom(u *url.URL) *url.URL {
	if st.SheetFrom != nil {
		return st.SheetFrom(u)
	}
	return u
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
	c.CounterStyles = append([]css.CounterStyle(nil), sh.CounterStyles...)
	c.FeatureValues = append([]css.FeatureValues(nil), sh.FeatureValues...)
	c.Functions = append([]css.CustomFunction(nil), sh.Functions...)
	c.Named = append([]css.LayerName(nil), sh.Named...)
	c.Properties = append([]css.Property(nil), sh.Properties...)
	c.Keyframes = append([]css.Keyframes(nil), sh.Keyframes...)
	c.FontFaces = append([]css.FontFace(nil), sh.FontFaces...)
	c.Pages = append([]css.PageRule(nil), sh.Pages...)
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
	holds := func(media []css.MediaList) bool {
		for _, m := range media {
			if !m.Matches(st.env) {
				return false
			}
		}
		return true
	}
	for _, imp := range sh.Imports {
		for _, l := range sh.Named[:imp.After] {
			// (layers named before it come before its)
			if name := sh.Layers[l.Layer]; holds(l.Media) && !strings.Contains(name, "\x00") {
				if layer != "" {
					name = layer + "." + name
				}
				st.layer(name)
			}
		}
		if fetch == nil || depth >= maxImportDepth || base == nil {
			break
		}
		u, err := wurl.Ref(base, imp.URL)
		if err != nil || seen[u.String()] || st.ImportOK != nil && !st.ImportOK(u.String()) {
			continue
		}
		src, err := fetch(u.String())
		if err != nil {
			continue
		}
		seen[u.String()] = true
		st.imported = append(st.imported, sheetText{"import", u.String(), "", src})
		m := media
		if !imp.Media.Empty() {
			m = append(media[:len(media):len(media)], imp.Media)
		}
		st.conds = append(st.conds, m)
		if !holds(m) {
			continue
		}
		l := layer
		if imp.Layer != "" {
			name := imp.Layer
			if name == "\x00import" {
				st.sheetSeq++
				name = "\x00import" + strconv.Itoa(st.sheetSeq)
			}
			if l != "" {
				l += "." + name
			} else {
				l = name
			}
		}
		ish := st.parseCached(src)
		if len(m) > 0 {
			ish = st.copySheet(ish) // takes the media
		}
		st.addWithImports(ish, st.sheetFrom(u), m, l, fetch, depth+1, seen, scope)
		delete(seen, u.String())
	}
	if len(media) > 0 {
		for _, r := range sh.Rules {
			r.Media = append(media[:len(media):len(media)], r.Media...)
		}
		under := func(m *[]css.MediaList) { *m = append(media[:len(media):len(media)], *m...) }
		for i := range sh.PositionTry {
			under(&sh.PositionTry[i].Media)
		}
		for i := range sh.CounterStyles {
			under(&sh.CounterStyles[i].Media)
		}
		for i := range sh.FeatureValues {
			under(&sh.FeatureValues[i].Media)
		}
		for i := range sh.Functions {
			under(&sh.Functions[i].Media)
		}
		for i := range sh.Named {
			under(&sh.Named[i].Media)
		}
		for i := range sh.Properties {
			under(&sh.Properties[i].Media)
		}
		for i := range sh.Keyframes {
			under(&sh.Keyframes[i].Media)
		}
		for i := range sh.FontFaces {
			under(&sh.FontFaces[i].Media)
		}
		for i := range sh.Pages {
			under(&sh.Pages[i].Media)
		}
	}
	st.addSheet(sh, Author, base, layer, scope)
}

var importParser = sync.OnceValue(func() *Styler { return New(css.Env{}) })

// Imports are what a sheet's text imports.
func Imports(src string) []css.Import { return importParser().ParseSheet(src).Imports }
