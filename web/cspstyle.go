package web

import (
	"net/url"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Content Security Policy for styles: style-src (and -elem, -attr) say
// which <style> elements, style attributes, linked and imported sheets
// may be used. The document notes those refused (dom.Document.NoStyle),
// which the styler leaves out: a page's own as it's parsed, those scripts
// put in as they do. What scripts set through CSSOM (el.style) is theirs
// to set, and stays so in clones (StyleOK).

// styleCheck is what policies say of one thing's styles.
type styleCheck struct {
	ok   bool
	vs   []cspViolation
	what string // what's refused, for the console
	val  string // what was looked at: the text, or the address given
	elem bool   // an element's sheet, not its style attribute
}

// governsStyle says whether any of ps has a say in styles.
func governsStyle(ps []*cspPolicy) bool {
	for _, p := range ps {
		for _, k := range []string{"style-src-elem", "style-src-attr", "style-src", "default-src"} {
			if _, ok := p.dirs[k]; ok {
				return true
			}
		}
	}
	return false
}

// isSheetLink says whether n is a <link> to a style sheet in use.
func isSheetLink(n *dom.Node) bool {
	if !n.Is(atom.Link) || n.HasAttr("disabled") || strings.TrimSpace(n.Attr("href")) == "" {
		return false
	}
	rels := strings.Fields(strings.ToLower(n.Attr("rel")))
	return has(rels, "stylesheet") && !has(rels, "alternate")
}

// styleURLOK says whether list allows a sheet from u.
func styleURLOK(list []string, u, self *url.URL, nonce string) bool {
	return nonceOK(list, nonce) || sourceMatches(list, u, self)
}

// checkStyles checks element n's sheet and style attribute against ps,
// for a page at self; base is what its addresses are relative to.
func checkStyles(ps []*cspPolicy, n *dom.Node, self, base *url.URL) []styleCheck {
	var out []styleCheck
	nonce := policyNonce(n)
	switch {
	case n.Tag == "style" && n.Type == dom.ElementNode:
		if t := strings.TrimSpace(n.Attr("type")); t != "" && !strings.EqualFold(t, "text/css") {
			break
		}
		text := n.TextContent()
		c := styleCheck{what: "apply inline style", val: text, elem: true}
		c.ok, c.vs = checkCSP(ps, func(l []string) bool {
			return nonceOK(l, nonce) || hashOK(l, text) || hasKeyword(l, "'unsafe-inline'") && !hasNonceOrHash(l)
		}, "style-src-elem", "inline", text)
		out = append(out, c)
	case isSheetLink(n):
		href := n.Attr("href")
		if base == nil {
			break
		}
		u, err := refURL(base, strings.TrimSpace(href))
		if err != nil {
			break
		}
		c := styleCheck{what: "load the stylesheet '" + u.String() + "'", val: href, elem: true}
		c.ok, c.vs = checkCSP(ps, func(l []string) bool { return styleURLOK(l, u, self, nonce) }, "style-src-elem", u.String(), "")
		out = append(out, c)
	}
	if v := n.Attr("style"); v != "" {
		c := styleCheck{what: "apply inline style", val: v}
		c.ok, c.vs = checkCSP(ps, func(l []string) bool {
			return hasKeyword(l, "'unsafe-hashes'") && hashOK(l, v) || hasKeyword(l, "'unsafe-inline'") && !hasNonceOrHash(l)
		}, "style-src-attr", "inline", v)
		out = append(out, c)
	}
	return out
}

// noStyle notes what checkStyles made of n in its document, and says
// whether that's a change.
func noStyle(d *dom.Document, n *dom.Node, cs []styleCheck) {
	for _, c := range cs {
		k := dom.StyleOf{Node: n, Attr: !c.elem}
		if c.ok {
			delete(d.NoStyle, k)
			continue
		}
		if d.NoStyle == nil {
			d.NoStyle = map[dom.StyleOf]string{}
		}
		d.NoStyle[k] = c.val
	}
}

// guardStyles goes through a document just parsed, with its response's
// policies and those its <meta>s add from where they are on, and notes
// the styles they refuse. It returns the policies, those that govern
// styles at all (nil: none).
func guardStyles(doc *dom.Document, ps []*cspPolicy, self, base *url.URL) []*cspPolicy {
	on := governsStyle(ps)
	doc.Root.Walk(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode {
			return true
		}
		if s, ok := metaCSP(n); ok {
			ps = append(ps[:len(ps):len(ps)], parseCSP(s, false, true)...)
			on = governsStyle(ps)
		}
		if on {
			noStyle(doc, n, checkStyles(ps, n, self, base))
		}
		return !n.Is(atom.Template)
	})
	if !on {
		return nil
	}
	return ps
}

// importOK says whether an @import of u may load, noting it if not.
func (d *zeroDoc) importOK(ps []*cspPolicy, addr string) bool {
	u, err := url.Parse(addr)
	if err != nil {
		return false
	}
	ok, vs := checkCSP(ps, func(l []string) bool { return styleURLOK(l, u, d.url, "") }, "style-src-elem", addr, "")
	if len(vs) > 0 && !d.importsTold[addr] {
		if d.importsTold == nil {
			d.importsTold = map[string]bool{}
		}
		d.importsTold[addr] = true
		d.importsBad = append(d.importsBad, styleCheck{vs: vs, what: "load the stylesheet '" + addr + "'"})
	}
	return ok
}

// allowsImport is importOK for ps, without noting anything (any
// goroutine).
func allowsImport(ps []*cspPolicy, self *url.URL) func(*url.URL) bool {
	if !governsStyle(ps) {
		return nil
	}
	return func(u *url.URL) bool {
		ok, _ := checkCSP(ps, func(l []string) bool { return styleURLOK(l, u, self, "") }, "style-src-elem", u.String(), "")
		return ok
	}
}

// importsReport reports the @imports refused since it last did.
func (e *scriptEnv) importsReport() {
	bad := e.d.importsBad
	e.d.importsBad = nil
	for _, c := range bad {
		e.cspReport(c.vs, nil, c.what)
	}
}

// stylesIn checks the styles of what's put in with n, or changed: those
// not looked at yet.
func (e *scriptEnv) stylesIn(n *dom.Node) {
	if !governsStyle(e.csp) || n.Type != dom.ElementNode || !e.connected(n) {
		return
	}
	d := e.d.dom
	n.Walk(func(x *dom.Node) bool {
		if x.Type != dom.ElementNode {
			return true
		}
		for _, c := range checkStyles(e.csp, x, e.d.url, e.fontBase()) {
			k := dom.StyleOf{Node: x, Attr: !c.elem}
			if v, ok := d.NoStyle[k]; ok && v == c.val || d.StyleOK[k] == c.val || c.elem && x.Is(atom.Link) {
				continue // (told of; or a link's, which linkSheet sees to)
			}
			noStyle(d, x, []styleCheck{c})
			if c.ok {
				if len(c.vs) > 0 { // (report-only: once)
					e.styleOK(k, c.val)
				}
			} else {
				x.MarkStyle(true)
			}
			e.styleRefused(x, c)
		}
		return !x.Is(atom.Template)
	})
}

// styleAttr checks a style attribute set as such, which was old: refused,
// the element keeps the style it had.
func (e *scriptEnv) styleAttr(n *dom.Node, old string) {
	d := e.d.dom
	kept := old
	if d.Refused(n, true, old) {
		kept = d.KeptStyle[n]
	}
	e.stylesIn(n)
	if d.Refused(n, true, n.Attr("style")) {
		if d.KeptStyle == nil {
			d.KeptStyle = map[*dom.Node]string{}
		}
		d.KeptStyle[n] = kept
	}
}

// styleRefused reports what c found of n; a <style> refused has an error.
func (e *scriptEnv) styleRefused(n *dom.Node, c styleCheck) {
	e.cspReport(c.vs, n, c.what)
	if !c.ok && c.elem && !n.Is(atom.Link) {
		e.post(func() { e.fireOn(n, "error", false) })
	}
}

// styleOK notes a style that's allowed as it is, whatever policies say.
func (e *scriptEnv) styleOK(k dom.StyleOf, v string) {
	d := e.d.dom
	delete(d.NoStyle, k)
	if d.StyleOK == nil {
		d.StyleOK = map[dom.StyleOf]string{}
	}
	d.StyleOK[k] = v
}

// styleSet notes a style attribute set through CSSOM: allowed.
func (e *scriptEnv) styleSet(n *dom.Node, v string) {
	if governsStyle(e.csp) {
		e.styleOK(dom.StyleOf{Node: n, Attr: true}, v)
	}
}

// stylesCloned lets clone y of n have the styles n does (those refused
// stay refused).
func (e *scriptEnv) stylesCloned(n, y *dom.Node) {
	d := e.d.dom
	if len(d.NoStyle) == 0 && !governsStyle(e.csp) {
		return
	}
	var walk func(a, b *dom.Node)
	walk = func(a, b *dom.Node) {
		k := dom.StyleOf{Node: a, Attr: true}
		if v := a.Attr("style"); v != "" && (d.StyleOK[k] == v || e.connected(a) && !d.Refused(a, true, v)) {
			e.styleOK(dom.StyleOf{Node: b, Attr: true}, v)
		}
		for ca, cb := a.FirstChild, b.FirstChild; ca != nil && cb != nil; ca, cb = ca.Next, cb.Next {
			walk(ca, cb)
		}
	}
	walk(n, y)
}

// stylePolicies are the policies d's styles are under now.
func (z *Zero) stylePolicies(d *zeroDoc) []*cspPolicy {
	// (jsLive: a page being loaded asks too, on the loader's goroutine)
	if e := z.jsLive.Load(); e != nil && e.d == d {
		return e.csp
	}
	return d.stylePolicies
}

// fontBase is what a style's, and a FontFace's, URLs are relative to.
func (e *scriptEnv) fontBase() *url.URL {
	if b := e.baseOf(e.d.dom); b != nil {
		if u, err := url.Parse(b.String()); err == nil {
			return u
		}
	}
	return e.d.url
}
