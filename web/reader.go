package web

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Reader view: a page's article on its own, in a calm style: the text,
// its headings, pictures, quotes and code, without the site's menus,
// sidebars, comments and adverts. It finds the article as Readability
// does: paragraphs score their containers, by how much text they hold and
// how few of their words are links, and names like "content" and
// "sidebar" weigh for and against.

var (
	unlikely = regexp.MustCompile(`(?i)-ad-|^ad-|advert|banner|breadcrumb|editsection|combx|comment|community|cookie|disqus|extra|footer|gdpr|header|legends|menu|modal|nav|newsletter|outbrain|pager|popup|promo|related|remark|replies|rss|share|shoutbox|sidebar|skyscraper|social|sponsor|subscribe|taboola|tags|toolbar|tweet|widget`)
	likely   = regexp.MustCompile(`(?i)and|article|body|column|content|entry|hentry|main|page|post|story|text`)
	positive = regexp.MustCompile(`(?i)article|body|content|entry|hentry|h-entry|main|page|post|story|text|blog`)
	negative = regexp.MustCompile(`(?i)-ad-|hidden|^hid$|banner|combx|comment|com-|contact|foot|footer|footnote|masthead|media|meta|outbrain|promo|related|scroll|share|shoutbox|sidebar|skyscraper|sponsor|shopping|tags|tool|widget`)
)

// readerMin is how much text an article must have (in runes).
const readerMin = 400

// dropTags are left out of an article, with all they hold.
var dropTags = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true, atom.Nav: true,
	atom.Aside: true, atom.Form: true, atom.Iframe: true, atom.Button: true, atom.Input: true,
	atom.Select: true, atom.Textarea: true, atom.Svg: true, atom.Footer: true, atom.Link: true,
	atom.Meta: true, atom.Object: true, atom.Embed: true, atom.Canvas: true, atom.Dialog: true,
}

// keepTags are kept as they are; other elements are left out, keeping
// what they hold.
var keepTags = map[atom.Atom]bool{
	atom.P: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Ul: true, atom.Ol: true, atom.Li: true, atom.Dl: true, atom.Dt: true, atom.Dd: true,
	atom.Pre: true, atom.Code: true, atom.Kbd: true, atom.Samp: true, atom.Blockquote: true, atom.Q: true,
	atom.Em: true, atom.I: true, atom.Strong: true, atom.B: true, atom.U: true, atom.S: true, atom.Mark: true,
	atom.Sub: true, atom.Sup: true, atom.Small: true, atom.Abbr: true, atom.Cite: true, atom.Time: true,
	atom.Br: true, atom.Hr: true, atom.Figure: true, atom.Figcaption: true,
	atom.Table: true, atom.Thead: true, atom.Tbody: true, atom.Tfoot: true, atom.Tr: true, atom.Td: true,
	atom.Th: true, atom.Caption: true, atom.Div: true,
}

// blockish are elements that end a paragraph (for a div's loose text).
var blockish = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Section: true, atom.Article: true, atom.Ul: true, atom.Ol: true,
	atom.Table: true, atom.Pre: true, atom.Blockquote: true, atom.Figure: true, atom.H1: true, atom.H2: true,
	atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Hr: true, atom.Dl: true,
}

// hidden says whether an element isn't shown (by its attributes).
func hidden(n *dom.Node) bool {
	if n.HasAttr("hidden") || strings.EqualFold(n.Attr("aria-hidden"), "true") {
		return true
	}
	st := strings.ToLower(strings.ReplaceAll(n.Attr("style"), " ", ""))
	return strings.Contains(st, "display:none") || strings.Contains(st, "visibility:hidden")
}

func classID(n *dom.Node) string { return n.Attr("class") + " " + n.ID() }

// strict says whether skip goes by class and id names too (article
// tries without them when it finds nothing with them, as Readability
// does). Only article changes it, under readerMu.
var (
	strict   = true
	readerMu sync.Mutex
)

// skip says whether to leave an element out of the article.
func skip(n *dom.Node) bool {
	if dropTags[n.Atom] || n.Namespace != "" || hidden(n) {
		return true
	}
	if !strict {
		return n.Is(atom.Header) && n.ParentElement() != nil && n.ParentElement().Is(atom.Body)
	}
	if n.Is(atom.Body) || n.Is(atom.Article) || n.Is(atom.Main) || n.Is(atom.A) {
		return false
	}
	ci := classID(n)
	if strings.TrimSpace(ci) == "" {
		return n.Is(atom.Header) && n.ParentElement() != nil && n.ParentElement().Is(atom.Body)
	}
	if role := n.Attr("role"); role == "navigation" || role == "complementary" || role == "dialog" || role == "banner" {
		return true
	}
	return unlikely.MatchString(ci) && !likely.MatchString(ci)
}

// articleText is an element's text, without what's skipped, its spaces
// collapsed.
func articleText(n *dom.Node) string {
	var sb strings.Builder
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.Next {
			switch c.Type {
			case dom.TextNode:
				sb.WriteString(c.Data)
			case dom.ElementNode:
				if !skip(c) {
					walk(c)
				}
			}
		}
	}
	walk(n)
	return strings.Join(strings.Fields(sb.String()), " ")
}

// linkDensity is how much of an element's text is in links.
func linkDensity(n *dom.Node, total int) float64 {
	if total == 0 {
		return 0
	}
	links := 0
	n.Walk(func(c *dom.Node) bool {
		if c.Is(atom.A) {
			links += utf8.RuneCountInString(articleText(c))
			return false
		}
		return c.Type != dom.ElementNode || !skip(c) || c == n
	})
	return float64(links) / float64(total)
}

// weight is what an element's class and id say of it.
func weight(n *dom.Node) float64 {
	w := 0.0
	ci := classID(n)
	if negative.MatchString(ci) {
		w -= 25
	}
	if positive.MatchString(ci) {
		w += 25
	}
	return w
}

// article finds a document's article: the element holding it, or nil.
// It holds readerMu while it runs; callers that go on to use skip hold it
// themselves, with lenient's answer.
func article(doc *dom.Document) *dom.Node {
	readerMu.Lock()
	defer readerMu.Unlock()
	a, _ := articleLocked(doc)
	return a
}

// articleLocked is article, with readerMu held; lenient says it took
// leaving class and id names aside to find it (skip is left so).
func articleLocked(doc *dom.Document) (a *dom.Node, lenient bool) {
	strict = true
	if a = findArticle(doc); a != nil {
		return a, false
	}
	strict = false
	if a = findArticle(doc); a != nil {
		return a, true
	}
	strict = true
	return nil, false
}

func findArticle(doc *dom.Document) *dom.Node {
	body := doc.Body()
	if body == nil {
		return nil
	}
	scores := map[*dom.Node]float64{}
	var order []*dom.Node
	add := func(n *dom.Node, s float64) {
		if n == nil || n.Type != dom.ElementNode {
			return
		}
		if _, ok := scores[n]; !ok {
			base := weight(n)
			switch n.Atom {
			case atom.Article, atom.Main:
				base += 10
			case atom.Div, atom.Section:
				base += 5
			case atom.Pre, atom.Td, atom.Blockquote:
				base += 3
			case atom.Form, atom.Ol, atom.Ul, atom.Dl, atom.Th, atom.Li:
				base -= 3
			case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				base -= 5
			}
			scores[n] = base
			order = append(order, n)
		}
		scores[n] += s
	}
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.Next {
			if c.Type != dom.ElementNode || skip(c) {
				continue
			}
			if c.Is(atom.P) || c.Is(atom.Pre) || c.Is(atom.Td) || c.Is(atom.Blockquote) {
				t := articleText(c)
				nr := utf8.RuneCountInString(t)
				if nr >= 25 {
					s := 1 + float64(strings.Count(t, ",")+strings.Count(t, "，")) + min(float64(nr)/100, 3)
					p := c.ParentElement()
					add(p, s)
					if p != nil {
						add(p.ParentElement(), s/2)
						if g := p.ParentElement(); g != nil {
							add(g.ParentElement(), s/3)
						}
					}
				}
				if !c.Is(atom.Td) {
					continue
				}
			}
			walk(c)
		}
	}
	walk(body)
	var best *dom.Node
	bestScore := 0.0
	for _, n := range order {
		t := articleText(n)
		s := scores[n] * (1 - linkDensity(n, utf8.RuneCountInString(t)))
		if best == nil || s > bestScore {
			best, bestScore = n, s
		}
	}
	if best == nil {
		return nil
	}
	// A lone child of the article's container: the container, which may
	// hold its headline and pictures.
	if p := best.ParentElement(); p != nil && p != body && onlyElement(p, best) {
		best = p
	}
	// Enough text, and not mostly links (a front page, a list).
	n := utf8.RuneCountInString(articleText(best))
	if n < readerMin || linkDensity(best, n) > 0.35 {
		return nil
	}
	return best
}

func onlyElement(p, c *dom.Node) bool {
	for k := p.FirstChild; k != nil; k = k.Next {
		if k.Type == dom.ElementNode && k != c && !skip(k) {
			return false
		}
		if k.Type == dom.TextNode && strings.TrimSpace(k.Data) != "" {
			return false
		}
	}
	return true
}

// Readable says whether a document has an article for the reader view.
func readable(doc *dom.Document) bool { return article(doc) != nil }

// readerHTML is a document's article as a page of its own (ok: it has
// one). URLs in it are made absolute against base.
func readerHTML(doc *dom.Document, base *url.URL, title string) (string, bool) {
	readerMu.Lock()
	defer func() { strict = true; readerMu.Unlock() }()
	a, _ := articleLocked(doc)
	if a == nil {
		return "", false
	}
	abs := func(s string) string {
		s = strings.TrimSpace(s)
		if base == nil || s == "" {
			return s
		}
		if u, err := refURL(base, s); err == nil {
			return u.String()
		}
		return s
	}
	var sb strings.Builder
	title = headline(doc, title)
	sb.WriteString(`<!doctype html><html><head><meta charset="utf-8"><title>`)
	sb.WriteString(html.EscapeString(title))
	sb.WriteString(`</title><style>` + readerCSS + `</style></head><body><article>`)
	if base != nil && base.Host != "" {
		sb.WriteString(`<p class="site">` + html.EscapeString(strings.TrimPrefix(base.Host, "www.")) + `</p>`)
	}
	sb.WriteString(`<h1>` + html.EscapeString(title) + `</h1>`)
	droppedTitle := false
	img := func(c *dom.Node) {
		src := c.Attr("src")
		for _, lazy := range []string{"data-src", "data-original", "data-lazy-src"} {
			if v := c.Attr(lazy); v != "" && (src == "" || strings.HasPrefix(src, "data:")) {
				src = v
			}
		}
		if src == "" {
			if f := strings.Fields(strings.Split(c.Attr("srcset"), ",")[0]); len(f) > 0 {
				src = f[0]
			}
		}
		if src != "" {
			sb.WriteString(`<img src="` + html.EscapeString(abs(src)) + `" alt="` + html.EscapeString(c.Attr("alt")) + `">`)
		}
	}
	var emit func(n *dom.Node, pre bool)
	emit = func(n *dom.Node, pre bool) {
		for c := n.FirstChild; c != nil; c = c.Next {
			switch c.Type {
			case dom.TextNode:
				t := c.Data
				if !pre {
					t = collapse(t)
				}
				sb.WriteString(html.EscapeString(t))
			case dom.ElementNode:
				if skip(c) {
					continue
				}
				switch {
				case c.Is(atom.H1) && !droppedTitle && sameText(articleText(c), title):
					droppedTitle = true // the headline, already shown
				case c.Is(atom.Img):
					img(c)
				case c.Is(atom.Picture):
					if i := c.Find(func(x *dom.Node) bool { return x.Is(atom.Img) }); i != nil {
						img(i)
					}
				case c.Is(atom.A):
					href := c.Attr("href")
					if href == "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(href)), "javascript:") {
						emit(c, pre)
						continue
					}
					sb.WriteString(`<a href="` + html.EscapeString(abs(href)) + `">`)
					emit(c, pre)
					sb.WriteString(`</a>`)
				case c.Is(atom.Section) || c.Is(atom.Article) || c.Is(atom.Main) || c.Is(atom.Header):
					sb.WriteString("<div>")
					emit(c, pre)
					sb.WriteString("</div>")
				case keepTags[c.Atom]:
					tag := c.Tag
					if c.Is(atom.H1) {
						tag = "h2" // one headline
					}
					sb.WriteString("<" + tag)
					for _, at := range []string{"colspan", "rowspan", "datetime", "title", "start"} {
						if c.HasAttr(at) {
							sb.WriteString(" " + at + `="` + html.EscapeString(c.Attr(at)) + `"`)
						}
					}
					sb.WriteString(">")
					if c.Is(atom.Br) || c.Is(atom.Hr) {
						continue
					}
					emit(c, pre || c.Is(atom.Pre))
					sb.WriteString("</" + tag + ">")
				default:
					emit(c, pre)
				}
			}
		}
	}
	emit(a, false)
	sb.WriteString(`</article></body></html>`)
	return sb.String(), true
}

// headline is the article's headline: the page's first <h1> (or its
// og:title) when the title is it with the site's name after, else the
// title.
func headline(doc *dom.Document, title string) string {
	for _, h := range []*dom.Node{
		doc.Root.Find(func(n *dom.Node) bool { return n.Is(atom.H1) }),
		doc.Root.Find(func(n *dom.Node) bool { return n.Is(atom.Meta) && n.Attr("property") == "og:title" }),
	} {
		if h == nil {
			continue
		}
		t := strings.Join(strings.Fields(h.TextContent()), " ")
		if h.Is(atom.Meta) {
			t = strings.TrimSpace(h.Attr("content"))
		}
		if t != "" && (title == "" || sameText(t, title)) {
			return t
		}
	}
	return title
}

// collapse is text with its runs of spaces made one.
func collapse(s string) string {
	var sb strings.Builder
	sp := false
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f' {
			if !sp {
				sb.WriteByte(' ')
			}
			sp = true
			continue
		}
		sp = false
		sb.WriteRune(r)
	}
	return sb.String()
}

// sameText says whether a heading is the page's title (or the title
// begins with it, as "Headline - Site" does).
func sameText(h, title string) bool {
	h, title = strings.ToLower(strings.TrimSpace(h)), strings.ToLower(strings.TrimSpace(title))
	return h != "" && (h == title || strings.HasPrefix(title, h))
}

// readerCSS is the reader view's style: a column of text at a size to
// read, in the theme's colours.
const readerCSS = `
html { font-family: Georgia, "Noto Serif", "DejaVu Serif", serif; font-size: 19px; line-height: 1.6 }
body { margin: 0; padding: 2.5em 1.5em 4em }
article { max-width: 36em; margin: 0 auto }
.site { font-family: sans-serif; font-size: 0.8em; opacity: 0.65; margin: 0 0 0.4em }
h1 { font-size: 1.9em; line-height: 1.2; margin: 0 0 1em }
h2 { font-size: 1.4em; line-height: 1.25; margin: 1.6em 0 0.5em }
h3, h4, h5, h6 { font-size: 1.15em; margin: 1.4em 0 0.4em }
p, ul, ol, dl, blockquote, pre, figure, table { margin: 0 0 1em }
img { max-width: 100%; height: auto; display: block; margin: 1em auto }
figure { margin: 1.5em 0 }
figcaption { font-family: sans-serif; font-size: 0.8em; opacity: 0.7; text-align: center }
blockquote { margin-left: 0; padding-left: 1em; border-left: 3px solid rgba(128,128,128,0.5); font-style: italic }
pre { font-size: 0.8em; padding: 0.8em; overflow-x: auto; background: rgba(128,128,128,0.12); border-radius: 4px; white-space: pre-wrap }
code, kbd, samp { font-family: monospace; font-size: 0.85em }
sup, sub { line-height: 0 }
table { border-collapse: collapse; font-size: 0.85em }
td, th { border: 1px solid rgba(128,128,128,0.4); padding: 0.3em 0.6em }
hr { border: 0; border-top: 1px solid rgba(128,128,128,0.4); margin: 2em 0 }
`

// ------------------------------------------------------------- engine --

// CanRead says whether the page shown has an article for the reader view
// (UI thread).
func (z *Zero) CanRead() bool {
	if z.reader {
		return true
	}
	if z.cur == nil || z.cur.partial || z.cur.coming.Load() || z.cur.readerOf != nil {
		return false
	}
	if z.cur != z.readChecked {
		z.readChecked, z.readOK = z.cur, readable(z.cur.dom)
	}
	return z.readOK
}

// Reader says whether the reader view is showing.
func (z *Zero) Reader() bool { return z.reader }

// SetReader shows the page's article in the reader view, or the page
// again (UI thread). It does nothing when the page has no article.
func (z *Zero) doSetReader(on bool) {
	if on == z.reader || z.cur == nil {
		return
	}
	if !on {
		orig := z.cur.readerOf
		z.reader = false
		if orig == nil {
			return
		}
		z.mu.Lock()
		z.doc = orig
		z.notify()
		z.mu.Unlock()
		return
	}
	d := z.cur
	if d.partial || !z.CanRead() {
		return
	}
	src, ok := readerHTML(d.dom, d.base, d.title)
	if !ok {
		return
	}
	rd, err := z.parse(context.Background(), strings.NewReader(src), d.url, "text/html", "", z.w, z.h, z.dark)
	if err != nil {
		return
	}
	rd.readerOf = d
	rd.title = d.title
	z.reader = true
	z.mu.Lock()
	z.doc = rd
	z.notify()
	z.mu.Unlock()
}
