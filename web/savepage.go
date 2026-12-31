package web

import (
	"context"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Saving a page as one HTML file any browser opens, with no network: the
// page as it stands now (what its scripts made of it, what's typed in it),
// its style sheets, pictures and fonts in it, and no scripts. Films and
// sound stay where they are, and links lead where they did.

// PageFile is a page as a file.
type PageFile struct {
	Data  []byte
	Type  string // its media type: "text/html", or what the document is
	Title string
	URL   string
}

const (
	savedOne   = 24 << 20  // the largest thing put in a page
	savedAll   = 160 << 20 // and all of them
	savedFonts = 12        // how many fonts, and other things a sheet
	savedCSS   = 24        // names, are fetched that the page hasn't used
)

// savedWait is how long a page that's still loading is waited for.
const savedWait = 8 * time.Second

// SavePage makes the page a file, once it's been read to its end. It fetches what the page has shown again
// (from the cache, as a rule), so it's called on a goroutine of its own;
// what hasn't come when ctx is over is left on the network.
func (z *Zero) SavePage(ctx context.Context) (*PageFile, error) {
	s := &pageSaver{z: z, got: map[string]*savedThing{}, sem: make(chan struct{}, 12)}
	var parts []savePart
	var out PageFile
	var at *url.URL
	whole := true       // it's HTML
	var ts *text.System // (it's not shown yet)
	until := time.Now().Add(savedWait)
	for more := true; more; {
		if !z.call(60*time.Second, func() {
			if z.page == nil && z.viewed.ts == nil {
				ts = text.New(1024, nil)
			}
			if ts != nil {
				z.layoutIn(ts, 1024, 768)
			}
			z.mu.Lock()
			more = z.loading
			z.mu.Unlock()
			d := z.cur
			more = (more || d != nil && !d.feed.allIn()) && time.Now().Before(until) && ctx.Err() == nil
			if more || d == nil || d.dom == nil || d.url == nil {
				return
			}
			at = d.hereURL()
			out.Title, out.URL = d.title, at.String()
			if ct := d.dom.ContentType; ct != "" && ct != "text/html" && ct != "application/xhtml+xml" {
				whole, out.Type = false, ct
				return
			}
			parts = s.gather(z)
		}) {
			return nil, errors.New("web: the page is busy")
		}
		if more {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if at == nil {
		return nil, errors.New("web: there's no page to save")
	}
	if !whole { // (a picture, a PDF, some text: the file itself)
		r, err := fetchVia(ctx, z.fetch, &Request{URL: at, Dest: "document", Mode: "navigate", CacheMode: "force-cache"})
		if err != nil {
			return nil, err
		}
		defer r.Body.Close()
		out.Data, err = io.ReadAll(io.LimitReader(r.Body, maxPDF))
		return &out, err
	}
	out.Type = "text/html"
	out.Data = []byte(s.write(ctx, parts))
	return &out, nil
}

// savePart is a piece of the file: text, or what's to be put in it.
type savePart struct {
	text  string
	url   string     // a thing's address: its data's instead
	css   bool       // text is a sheet's, or a style attribute's: what it names is put in it
	base  *url.URL   // (its)
	sheet string     // a sheet's address, to be put here
	frame []savePart // a frame's page
	data  bool       // (a <frame>'s, which has no srcdoc)
	attr  bool       // it's in an attribute's quotes
	from  *url.URL   // the page it's in
}

type savedThing struct {
	once sync.Once
	url  string // its data: URL ("" it couldn't be had)
	text string // a sheet's
	at   *url.URL
}

type pageSaver struct {
	z      *Zero
	zs     []*Zero // and its frames
	mu     sync.Mutex
	got    map[string]*savedThing
	sem    chan struct{}
	total  atomic.Int64
	fonts  atomic.Int32
	others atomic.Int32
}

// ----------------------------------------------- what the page is like --

type pageWriter struct {
	s     *pageSaver
	z     *Zero
	d     *zeroDoc
	at    *url.URL
	parts []savePart
	sb    strings.Builder
}

func (w *pageWriter) add(p savePart) {
	if w.sb.Len() > 0 {
		w.parts = append(w.parts, savePart{text: w.sb.String()})
		w.sb.Reset()
	}
	p.from = w.at
	w.parts = append(w.parts, p)
}

// gather writes down z's page, on its goroutine.
func (s *pageSaver) gather(z *Zero) []savePart {
	d := z.cur
	if d == nil || d.dom == nil {
		return nil
	}
	s.zs = append(s.zs, z)
	w := &pageWriter{s: s, z: z, d: d, at: d.hereURL()}
	if !d.dom.Quirks {
		w.sb.WriteString("<!DOCTYPE html>\n")
	}
	if w.at != nil && z.host == nil {
		w.sb.WriteString("<!-- Saved from " + strings.ReplaceAll(w.at.String(), "-->", "--%3E") + " on " + time.Now().Format("2 January 2006") + " -->\n")
	}
	w.kids(d.dom.Root)
	w.add(savePart{})
	return w.parts
}

func (w *pageWriter) kids(n *dom.Node) {
	for k := n.FirstChild; k != nil; k = k.Next {
		w.node(k)
	}
}

func (w *pageWriter) sheet(text string) {
	if strings.TrimSpace(text) != "" {
		w.add(savePart{text: text, css: true, base: w.d.base})
	}
}

func (w *pageWriter) attr(name, value string) {
	w.sb.WriteString(" " + name + `="` + html.EscapeString(value) + `"`)
}

// thing is an attribute that's a picture's address.
func (w *pageWriter) thing(name, u string) {
	if u == "" {
		return
	}
	w.sb.WriteString(" " + name + `="`)
	w.add(savePart{url: u, attr: true})
	w.sb.WriteString(`"`)
}

func (w *pageWriter) resolve(href string) string {
	if u, err := refURL(w.d.base, strings.TrimSpace(href)); err == nil {
		return u.String()
	}
	return href
}

// savedDrop are attributes a saved page does without.
var savedDrop = map[string]bool{"srcset": true, "sizes": true, "integrity": true, "crossorigin": true, "nonce": true, "ping": true,
	"loading": true, "srcdoc": true, "imagesrcset": true, "imagesizes": true, "autofocus": true, "autoplay": true}

func (w *pageWriter) node(n *dom.Node) {
	if n.Type != dom.ElementNode {
		switch {
		case n.Type == dom.CommentNode, n.Type == dom.DoctypeNode:
		case n.Type == dom.DocumentNode || n.Type == dom.FragmentNode:
			w.kids(n)
		default:
			w.sb.WriteString(n.HTML(true))
		}
		return
	}
	z, e := w.z, w.z.liveScripts()
	plain := n.Namespace == ""
	drop := func(string) bool { return false }
	if plain {
		switch n.Tag {
		case "script", "base", "template":
			return
		case "noscript":
			if z.scripts {
				return
			}
		case "meta":
			if n.HasAttr("charset") || n.HasAttr("http-equiv") {
				return
			}
		case "link":
			rel := strings.Fields(strings.ToLower(n.Attr("rel")))
			for _, r := range rel {
				switch r {
				case "stylesheet":
					if !n.HasAttr("disabled") && !strings.Contains(strings.ToLower(n.Attr("rel")), "alternate") {
						w.sb.WriteString("<style")
						if m := n.Attr("media"); m != "" {
							w.attr("media", m)
						}
						w.sb.WriteString(">")
						w.add(savePart{sheet: w.resolve(n.Attr("href")), base: w.d.base})
						w.sb.WriteString("</style>")
					}
					return
				case "preload", "prefetch", "preconnect", "dns-prefetch", "modulepreload", "manifest", "prerender", "expect":
					return
				case "icon":
					w.sb.WriteString("<link rel=icon")
					w.thing("href", w.resolve(n.Attr("href")))
					w.sb.WriteString(">")
					return
				}
			}
		case "source":
			if n.Parent != nil && n.Parent.Tag == "picture" {
				return // (the picture it chose is the img's)
			}
		case "style":
			text := n.TextContent()
			if o, ok := w.d.dom.CSSOM[n]; ok && o[0] == text {
				text = o[1]
			}
			w.sb.WriteString("<style")
			if m := n.Attr("media"); m != "" {
				w.attr("media", m)
			}
			w.sb.WriteString(">")
			w.sheet(text)
			w.sb.WriteString("</style>")
			return
		case "img", "input", "option", "iframe", "frame", "textarea":
			drop = func(a string) bool {
				switch a {
				case "src":
					return true
				case "value", "checked":
					return n.Tag == "input"
				case "selected":
					return n.Tag == "option"
				}
				return false
			}
		}
	}
	w.sb.WriteString("<" + n.QName())
	style := ""
	for _, a := range n.Attrs {
		l := strings.ToLower(a.Name)
		switch {
		case strings.HasPrefix(l, "on"), plain && savedDrop[l], drop(l):
		case l == "style":
			style = a.Value
		case l == "poster" && plain && n.Tag == "video":
			w.thing(a.Name, w.resolve(a.Value))
		case l == "background" && plain:
			w.thing(a.Name, w.resolve(a.Value))
		case (l == "href" || l == "xlink:href") && n.Namespace == "svg":
			switch v := strings.TrimSpace(a.Value); {
			case strings.HasPrefix(v, "#") || v == "":
				w.attr(a.Name, v)
			case scriptLink(v):
			case strings.EqualFold(n.Tag, "image") || strings.EqualFold(n.Tag, "feImage"):
				w.thing(a.Name, w.resolve(v))
			default:
				w.attr(a.Name, w.resolve(v))
			}
		case plain && (l == "href" || l == "src" || l == "action" || l == "formaction" || l == "cite" || l == "data"):
			if v := strings.TrimSpace(a.Value); !scriptLink(v) {
				if !strings.HasPrefix(v, "#") {
					v = w.resolve(v)
				}
				w.attr(a.Name, v)
			}
		default:
			w.attr(a.Name, a.Value)
		}
	}
	inside := true // what's in it is written too
	if plain {
		switch n.Tag {
		case "img":
			src, density := "", 1.0
			if e != nil && e.d == w.d {
				src, density = e.imgSource(n)
			}
			if src == "" && n.Attr("src") != "" {
				src = w.resolve(n.Attr("src"))
			}
			if src != "" && density > 0 && density != 1 { // (its size is by this)
				w.sb.WriteString(` srcset="`)
				w.add(savePart{url: src, attr: true})
				w.sb.WriteString(" " + strconv.FormatFloat(density, 'g', 6, 64) + `x"`)
				break
			}
			w.thing("src", src)
		case "input":
			w.input(n)
		case "option":
			if dom.Selected(n) {
				w.sb.WriteString(` selected=""`)
			}
		case "canvas":
			if e != nil && e.d == w.d {
				if ce := e.canvas(n, false); ce != nil && ce.bmp != nil {
					ce.gl.frame()
					snap := &canvas2d.Bitmap{W: ce.bmp.W, H: ce.bmp.H, Pix: ce.bmp.Pix}
					if typ, data := encodeBitmap(snap, "", 0); data != nil {
						style = strings.TrimRight(style, "; ") + ";background:url(" + dataURLOf(typ, data) + ") 0 0/100% 100% no-repeat"
						style = strings.TrimPrefix(style, ";")
					}
				}
			}
		case "iframe", "frame":
			inside = false
			if f := z.frames[n]; f != nil && f.child != nil && f.child.cur != nil {
				name := ` srcdoc="`
				if n.Tag == "frame" {
					name = ` src="`
				}
				w.sb.WriteString(name)
				w.add(savePart{frame: w.s.gather(f.child), data: n.Tag == "frame", attr: true})
				w.sb.WriteString(`"`)
			} else if src := n.Attr("src"); src != "" && !scriptLink(src) {
				w.attr("src", w.resolve(src))
			}
		case "textarea":
			if text, _, ok := z.printField(n); ok {
				inside = false
				defer func() { w.sb.WriteString("\n" + html.EscapeString(text) + "</textarea>") }()
			}
		}
	}
	if style != "" {
		w.sb.WriteString(` style="`)
		w.add(savePart{text: style, css: true, base: w.d.base, attr: true})
		w.sb.WriteString(`"`)
	}
	w.sb.WriteString(">")
	if plain && savedVoid[n.Tag] || plain && n.Tag == "textarea" && !inside {
		return
	}
	if plain && n.Tag == "head" {
		w.sb.WriteString(`<meta charset="utf-8">`)
	}
	if r := n.Shadow(); r != nil && r.ShadowInfo() != nil {
		mode := r.ShadowInfo().Mode
		if mode != "closed" {
			mode = "open"
		}
		w.sb.WriteString(`<template shadowrootmode="` + mode + `">`)
		for _, a := range r.ShadowInfo().Adopted {
			w.sb.WriteString("<style>")
			w.sheet(a.Text)
			w.sb.WriteString("</style>")
		}
		w.kids(r)
		w.sb.WriteString("</template>")
	}
	if inside {
		w.kids(n)
	}
	if plain && n.Tag == "body" && n.Parent != nil && n.Parent.Parent == w.d.dom.Root {
		for _, a := range w.d.dom.Adopted {
			w.sb.WriteString("<style>")
			w.sheet(a.Text)
			w.sb.WriteString("</style>")
		}
	}
	w.sb.WriteString("</" + n.QName() + ">")
}

var savedVoid = map[string]bool{"area": true, "br": true, "col": true, "embed": true, "hr": true, "img": true, "input": true,
	"frame": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}

func scriptLink(s string) bool {
	s = strings.ToLower(strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, s))
	return strings.HasPrefix(s, "javascript:")
}

// input writes how a field stands (but for a password).
func (w *pageWriter) input(n *dom.Node) {
	typ := strings.ToLower(n.Attr("type"))
	value, checked := n.Attr("value"), n.HasAttr("checked")
	switch typ {
	case "password", "file":
		return
	case "image":
		w.thing("src", w.resolve(n.Attr("src")))
	}
	if text, on, ok := w.z.printField(n); ok {
		if typ == "checkbox" || typ == "radio" {
			checked = on
		} else if text != "" || n.HasAttr("value") {
			if f := w.z.fieldAt(n); f != nil && f.kind == fieldText {
				value = text
			}
		}
	}
	if value != "" {
		w.attr("value", value)
	}
	if checked {
		w.sb.WriteString(` checked=""`)
	}
}

// ------------------------------------------------------ the file itself --

func dataURLOf(typ string, data []byte) string {
	return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// write is the file parts make.
func (s *pageSaver) write(ctx context.Context, parts []savePart) string {
	texts := make([]string, len(parts))
	var wg sync.WaitGroup
	for i, p := range parts {
		if p.url == "" && !p.css && p.sheet == "" && p.frame == nil {
			texts[i] = p.text
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := ""
			switch {
			case p.frame != nil:
				if t = s.write(ctx, p.frame); p.data {
					t = dataURLOf("text/html;charset=utf-8", []byte(t))
				}
			case p.url != "":
				t = s.thing(ctx, p.url, "image", p.from)
			case p.sheet != "":
				text, base := s.sheet(ctx, p.sheet, p.from)
				t = s.css(ctx, text, base, p.from, 0)
			default:
				t = s.css(ctx, p.text, p.base, p.from, 0)
			}
			if p.attr {
				t = html.EscapeString(t)
			}
			texts[i] = t
		}()
	}
	wg.Wait()
	return strings.Join(texts, "")
}

func (s *pageSaver) entry(key string) *savedThing {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.got[key]
	if t == nil {
		t = &savedThing{}
		s.got[key] = t
	}
	return t
}

func (s *pageSaver) fetch(ctx context.Context, u *url.URL, dest string, from *url.URL, mode string) (*Response, []byte, bool) {
	if u.Scheme == "file" && (from == nil || from.Scheme != "file") {
		return nil, nil, false
	}
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, false
	}
	defer func() { <-s.sem }()
	r, err := fetchVia(ctx, s.z.fetch, &Request{URL: u, Referrer: from, Dest: dest, CacheMode: mode})
	if err != nil {
		return nil, nil, false
	}
	defer r.Body.Close()
	if r.Status >= 400 {
		return nil, nil, false
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, savedOne+1))
	if err != nil || len(data) > savedOne || s.total.Add(int64(len(data))) > savedAll {
		return nil, nil, false
	}
	return r, data, true
}

// thing is the data: URL of what's at u, or u if it can't be had. A sheet's
// (dest "font" or "css") that the page hasn't used is fetched only if there
// are few.
func (s *pageSaver) thing(ctx context.Context, addr, dest string, from *url.URL) string {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "file" && u.Scheme != "blob" {
		return addr
	}
	frag := ""
	if u.Fragment != "" { // (an SVG's view)
		frag = "#" + u.EscapedFragment()
		u.Fragment, u.RawFragment = "", ""
	}
	t := s.entry(u.String())
	t.once.Do(func() {
		as, budget, most := dest, (*atomic.Int32)(nil), int32(0)
		switch dest {
		case "font":
			budget, most = &s.fonts, savedFonts
		case "css":
			as, budget, most = "image", &s.others, savedCSS
		}
		var r *Response
		var data []byte
		ok := false
		if dest == "css" && s.shown(u.String()) {
			budget = nil
		}
		if budget != nil && u.Scheme != "file" && u.Scheme != "blob" {
			if r, data, ok = s.fetch(ctx, u, as, from, "only-if-cached"); !ok && budget.Add(1) > most {
				return
			}
		}
		if !ok {
			if r, data, ok = s.fetch(ctx, u, as, from, "force-cache"); !ok {
				return
			}
		}
		ct := r.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		t.url = dataURLOf(ct, data)
	})
	if t.url == "" {
		return addr
	}
	return t.url + frag
}

// shown says whether the page (or a frame of it) has loaded the picture at u.
func (s *pageSaver) shown(u string) bool {
	for _, z := range s.zs {
		z.mu.Lock()
		im := z.images[u]
		got := im != nil && im.done && im.w > 0
		z.mu.Unlock()
		if got {
			return true
		}
	}
	return false
}

// sheet is the text of the sheet at addr, and where it came from.
func (s *pageSaver) sheet(ctx context.Context, addr string, from *url.URL) (string, *url.URL) {
	u, err := url.Parse(addr)
	if err != nil {
		return "", nil
	}
	t := s.entry("sheet " + addr)
	t.once.Do(func() {
		if r, data, ok := s.fetch(ctx, u, "style", from, "force-cache"); ok {
			t.text, t.at = textIn(data, r.Charset, atCharset(data)), r.URL
			if t.at == nil {
				t.at = u
			}
		}
	})
	return t.text, t.at
}

// css is a sheet's text with what it names put in it.
func (s *pageSaver) css(ctx context.Context, text string, base, from *url.URL, depth int) string {
	text = eachCSSURL(text, func(v string, kind string) string {
		if v == "" || strings.HasPrefix(v, "#") {
			return v
		}
		u, err := refURL(base, v)
		if err != nil {
			return v
		}
		if kind != "import" {
			return s.thing(ctx, u.String(), kind, from)
		}
		if depth > 5 {
			return "data:text/css,"
		}
		t, at := s.sheet(ctx, u.String(), from)
		return dataURLOf("text/css;charset=utf-8", []byte(s.css(ctx, t, at, from, depth+1)))
	})
	return strings.ReplaceAll(text, "</", `<\/`) // (not to end the <style>)
}

// eachCSSURL is a sheet's text with the addresses in it as f has them: of
// other sheets (kind "import"), fonts ("font") and pictures ("css").
func eachCSSURL(src string, f func(u, kind string) string) string {
	var out strings.Builder
	done := 0
	put := func(from, to int, u string) {
		out.WriteString(src[done:from])
		out.WriteString(`url("` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\a `, "\r", `\d `).Replace(u) + `")`)
		done = to
	}
	ident := func(i int) bool {
		return i >= 0 && (src[i] == '-' || src[i] == '_' || src[i] == '\\' || src[i] >= 0x80 || asciiLetter(src[i]) || src[i] >= '0' && src[i] <= '9')
	}
	str := func(i int) int { // past the string at i
		for q := src[i]; ; {
			if i++; i >= len(src) || src[i] == '\n' {
				return min(i, len(src))
			} else if src[i] == '\\' {
				i++
			} else if src[i] == q {
				return i + 1
			}
		}
	}
	has := func(i int, w string) bool { return len(src)-i >= len(w) && strings.EqualFold(src[i:i+len(w)], w) }
	kind := "css"
	for i := 0; i < len(src); {
		switch c := src[i]; {
		case c == '/' && has(i, "/*"):
			e := strings.Index(src[i+2:], "*/")
			if e < 0 {
				i = len(src)
				break
			}
			i += e + 4
		case c == '"' || c == '\'':
			e := min(str(i), len(src))
			if ts := css.Tokenize(src[i:e]); kind == "import" && len(ts) > 0 && ts[0].Kind == css.String {
				put(i, e, f(ts[0].Value, kind))
				kind = "css"
			}
			i = e
		case c == '@' && has(i, "@import"):
			kind, i = "import", i+7
		case c == '@' && has(i, "@namespace"):
			kind, i = "", i+10
		case c == '@' && has(i, "@font-face"):
			kind, i = "font", i+10
		case c == ';' && kind != "font", c == '}':
			kind = "css"
			i++
		case (c == 'u' || c == 'U') && has(i, "url(") && !ident(i-1):
			e := i + 4
			for e < len(src) && strings.IndexByte(" \t\r\n\f", src[e]) >= 0 {
				e++
			}
			if e < len(src) && (src[e] == '"' || src[e] == '\'') {
				e = min(str(e), len(src))
			}
			for e < len(src) && src[e] != ')' {
				if src[e] == '\\' {
					e++
				}
				e++
			}
			e = min(e+1, len(src))
			v, ok := "", false
			for _, t := range css.Tokenize(src[i:e]) {
				if t.Kind == css.URL || t.Kind == css.String {
					v, ok = t.Value, true
					break
				}
			}
			if ok && kind != "" {
				put(i, e, f(v, kind))
			}
			if kind == "import" {
				kind = "css"
			}
			i = e
		case c == '\\':
			i += 2
		default:
			i++
		}
	}
	out.WriteString(src[done:])
	return out.String()
}
