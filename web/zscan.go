package web

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// The preload scanner: as a page's HTML arrives, what it's going to ask
// for (sheets, scripts, the first images) is asked for, without waiting
// for the page to be parsed, its sheets to come and its scripts to begin.
// What it finds is kept (preload.go) for the requests that want it.

// scanImages is how many images are asked for ahead: those a page starts
// with (the rest are when it's laid out).
const scanImages = 10

// pageScan scans one page's HTML.
type pageScan struct {
	z    *Zero
	ctx  context.Context
	page *url.URL
	env  css.Env
	// unsized: the page is asked for before its window has a size.
	unsized bool
	sheets  *sheetLoader
	ahead   *preloads
	seen    map[string]bool

	at int // what's before it is scanned
	scanState
}

// scanState is where the scan is in the page.
type scanState struct {
	base      *wurl.URL
	csp       []*cspPolicy
	policy    string // a <meta name=referrer>'s
	templates int
	picture   bool
	body      bool // past the head
	images    int
}

// newPageScan scans the page at u, whose response said csp; nil if it
// isn't one to scan.
func (z *Zero) newPageScan(ctx context.Context, u *url.URL, env css.Env, charset string, sheets *sheetLoader) *pageScan {
	base, err := wurl.Parse(u.String(), nil)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || strings.HasPrefix(strings.ToLower(charset), "utf-16") {
		return nil
	}
	s := &pageScan{z: z, ctx: context.WithoutCancel(ctx), page: u, env: env, sheets: sheets, ahead: sheets.ahead, seen: map[string]bool{}}
	s.base, s.csp = base, sheets.csp
	return s
}

// rawTags are the elements whose content is text.
var rawTags = map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Title: true, atom.Textarea: true, atom.Xmp: true,
	atom.Iframe: true, atom.Noembed: true, atom.Noframes: true, atom.Noscript: true, atom.Plaintext: true}

// scan looks at what's come of the page (all of it, from its start).
func (s *pageScan) scan(all []byte) {
	if len(all) < s.at { // (it broke off, and begins again)
		s.at = 0
	}
	t := html.NewTokenizer(bytes.NewReader(all[s.at:]))
	pos, raw := s.at, atom.Atom(0)
	st := s.scanState
	for {
		tt := t.Next()
		if tt == html.ErrorToken {
			break // (a tag cut short is looked at again when there's more)
		}
		pos += len(t.Raw())
		if tt == html.TextToken || tt == html.CommentToken || tt == html.DoctypeToken {
			continue
		}
		name, more := t.TagName()
		tag := atom.Lookup(name)
		if raw != 0 {
			if tt == html.EndTagToken && tag == raw {
				raw = 0
				s.at, st = pos, s.scanState
			}
			continue
		}
		if tt == html.EndTagToken {
			switch tag {
			case atom.Template:
				s.templates = max(s.templates-1, 0)
			case atom.Picture:
				s.picture = false
			case atom.Head:
				s.body = true
			}
		} else {
			attrs := map[string]string{}
			for more {
				var k, v []byte
				k, v, more = t.TagAttr()
				if _, ok := attrs[string(k)]; !ok {
					attrs[string(k)] = string(v)
				}
			}
			s.tag(tag, attrs)
			if rawTags[tag] && (tag != atom.Noscript || s.z.scripts) {
				raw = tag
				if tag == atom.Noscript {
					// (the tokenizer reads it as markup)
					continue
				}
			}
		}
		if raw == 0 {
			s.at, st = pos, s.scanState
		}
	}
	s.scanState = st // (what's after s.at is scanned again)
}

// url is an address in the page, as what asks for it resolves it (nil:
// not one to ask for ahead).
func (s *pageScan) url(v string) *url.URL {
	if v = strings.TrimSpace(v); v == "" || strings.IndexFunc(v, func(r rune) bool { return r >= 0x80 }) >= 0 {
		return nil // (what's not ASCII goes by the page's encoding)
	}
	u, err := url.Parse(resolveInW(s.base, v, nil))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || s.page.Scheme == "https" && u.Scheme == "http" {
		return nil
	}
	return u
}

func (s *pageScan) allowed(kind string, ok func(l []string) bool) bool {
	is, _ := checkCSP(s.csp, ok, kind, "", "")
	return is
}

// tag sees a start tag.
func (s *pageScan) tag(tag atom.Atom, a map[string]string) {
	if s.templates > 0 && tag != atom.Template {
		return
	}
	has1 := func(k string) bool { _, ok := a[k]; return ok }
	switch tag {
	case atom.Template:
		s.templates++
	case atom.Picture:
		s.picture = true
	case atom.Body, atom.Div, atom.Main, atom.Header, atom.P:
		s.body = true
	case atom.Base:
		if u, err := wurl.Parse(strings.TrimSpace(a["href"]), s.base); err == nil && has1("href") {
			s.base = u
		}
	case atom.Meta:
		if strings.EqualFold(a["name"], "referrer") {
			if p := parseReferrerPolicy([]string{a["content"]}); p != "" {
				s.policy = p
			}
		}
		s.hints(a)
		if dom.Keyword(a["http-equiv"]) == "content-security-policy" && !s.body {
			s.csp = append(s.csp[:len(s.csp):len(s.csp)], parseCSP(a["content"], false, true)...)
		}
	case atom.Link:
		s.link(a, has1)
	case atom.Script:
		s.script(a, has1)
	case atom.Img:
		s.img(a, has1)
	}
}

func (s *pageScan) link(a map[string]string, has1 func(string) bool) {
	rels := dom.Keywords(a["rel"])
	if rel := hintOf(rels); rel == "preload" || rel == "modulepreload" {
		s.hint(rel, a, has1)
		return
	}
	if !has(rels, "stylesheet") || has(rels, "alternate") || has1("disabled") {
		return
	}
	u := s.url(a["href"])
	if u == nil || !s.allowed("style-src-elem", func(l []string) bool { return styleURLOK(l, u, s.page, a["nonce"]) }) {
		return
	}
	if has1("crossorigin") {
		s.sheets.asksCORS(u.String(), a["crossorigin"])
	}
	s.sheets.startLink(u.String(), s.sheets.sheetPriority(a["media"], a["fetchpriority"], s.body && s.images > 0, s.env), s.body, a["blocking"])
}

// hints hears a <meta http-equiv=accept-ch> or delegate-ch: what the top
// page's requests are to carry of client hints (from a secure origin).
func (s *pageScan) hints(a map[string]string) {
	if s.z.host != nil || s.page == nil || !trustworthy(s.page) {
		return
	}
	of := &s.z.pageHints
	switch strings.ToLower(a["http-equiv"]) {
	case "accept-ch":
		of.Store(of.Load().with(hintTokens([]string{a["content"]}), nil))
	case "delegate-ch":
		of.Store(of.Load().with(delegated(a["content"]), parseDelegateCH(a["content"])))
	}
}

// hint sees a preload or modulepreload (as startHint asks for them, once
// the page's scripts begin).
func (s *pageScan) hint(rel string, a map[string]string, has1 func(string) bool) {
	as := strings.ToLower(strings.TrimSpace(a["as"]))
	if m := strings.TrimSpace(a["media"]); !s.z.scripts || m != "" && !css.ParseMediaList(css.Tokenize(m)).Matches(s.env) {
		return
	}
	href := a["href"]
	if as == "image" && s.unsized && (has1("imagesrcset") || has1("imagesizes")) {
		return
	}
	if as == "image" {
		href = layout.PreloadSource(a["imagesrcset"], a["imagesizes"], href, s.env)
	}
	d, ok := preloadDest[as]
	if rel == "modulepreload" {
		d, ok = preloadDest["script"], as == "" || as == "script"
	} else if has1("type") && a["type"] != "" && !preloadType(as, a["type"]) {
		return
	}
	u := s.url(href)
	if u == nil || !ok || !s.allowed(d.csp, func(l []string) bool {
		switch d.csp {
		case "script-src-elem":
			return urlOK(l, u, s.page, a["nonce"]) || integrityOK(l, a["integrity"])
		case "style-src-elem":
			return styleURLOK(l, u, s.page, a["nonce"])
		}
		return sourceMatches(l, u, s.page)
	}) {
		return
	}
	if as == "style" {
		s.sheets.startAs(u.String(), "link", false, prioHighest)
		return
	}
	r := &Request{URL: u, Dest: d.dest, by: "link", Header: http.Header{}, preload: true}
	if as == "image" {
		r.view.width = layout.PreloadWidth(a["imagesrcset"], a["imagesizes"], "", s.env)
	} else {
		r.integrity = a["integrity"]
	}
	if as == "script" || rel == "modulepreload" {
		r.Header.Set("Accept", "*/*")
	}
	if rel == "modulepreload" {
		r.by = "" // (told of as the module's own)
	}
	if has1("crossorigin") || rel == "modulepreload" {
		s.cors(r, strings.EqualFold(strings.TrimSpace(a["crossorigin"]), "use-credentials"))
	} else if alg, _ := sriHashes(r.integrity); alg != "" && !sameOrigin(u, s.page) {
		return // (it can't be checked)
	}
	r.prio = fetchPriority(a["fetchpriority"], r.urgency())
	s.ask(r, a["referrerpolicy"])
}

func (s *pageScan) script(a map[string]string, has1 func(string) bool) {
	if !s.z.scripts || !has1("src") {
		return
	}
	module := false
	switch t := strings.ToLower(strings.TrimSpace(a["type"])); {
	case t == "module":
		module = true
	case a["type"] == "" && (has1("type") || a["language"] == ""), jsEssence[t]:
		if has1("nomodule") {
			return
		}
	default:
		return
	}
	u := s.url(a["src"])
	if u == nil || !s.allowed("script-src-elem", func(l []string) bool {
		return urlOK(l, u, s.page, a["nonce"]) || integrityOK(l, a["integrity"])
	}) {
		return
	}
	later := has1("async") || has1("defer")
	r := &Request{URL: u, Dest: "script", integrity: a["integrity"], Header: http.Header{"Accept": {"*/*"}},
		blocking: !s.body && !later && !module || has(dom.Keywords(a["blocking"]), "render"), prio: scriptPriority(later && !module, s.body && s.images > 0, a["fetchpriority"])}
	if has1("crossorigin") || module {
		s.cors(r, strings.EqualFold(strings.TrimSpace(a["crossorigin"]), "use-credentials"))
	}
	s.ask(r, a["referrerpolicy"])
}

// cors makes r a CORS request, as a script's or a module's is made.
func (s *pageScan) cors(r *Request, cred bool) {
	r.Mode = "cors"
	if origin(r.URL) != origin(s.page) {
		r.Header.Set("Origin", origin(s.page))
		r.Anonymous = !cred
	}
}

func (s *pageScan) img(a map[string]string, has1 func(string) bool) {
	s.images++
	if s.unsized && (has1("srcset") || has1("sizes")) {
		return // (which it's to be isn't known)
	}
	if s.picture || s.images > scanImages || strings.EqualFold(strings.TrimSpace(a["loading"]), "lazy") || has1("crossorigin") {
		return
	}
	u := s.url(layout.PreloadSource(a["srcset"], a["sizes"], a["src"], s.env))
	if u == nil || !s.allowed("img-src", func(l []string) bool { return sourceMatches(l, u, s.page) }) {
		return
	}
	s.ask(&Request{URL: u, Dest: "image", by: "img", prio: fetchPriority(a["fetchpriority"], prioLow),
		view: hintView{width: layout.PreloadWidth(a["srcset"], a["sizes"], a["width"], s.env)}}, a["referrerpolicy"])
}

// ask asks for r, once.
func (s *pageScan) ask(r *Request, policy string) {
	key := r.Dest + r.Mode + " " + r.URL.String()
	if s.seen[key] {
		return
	}
	s.seen[key] = true
	r.Referrer = s.page
	if r.ReferrerPolicy = parseReferrerPolicy([]string{policy}); r.ReferrerPolicy == "" {
		r.ReferrerPolicy = s.policy
	}
	ctx, cancel := context.WithTimeout(s.ctx, loadLimit)
	p := s.ahead.start(ctx, afterUrgent{s.z.fetch}, r, false, true)
	go func() {
		<-p.done
		cancel()
	}()
}

// afterUrgent fetches a moment later the less urgent a request is: of
// those found together, the most urgent are first in line at their host.
type afterUrgent struct{ Fetcher }

func (f afterUrgent) Fetch(ctx context.Context, r *Request) (*Response, error) {
	time.Sleep(time.Duration(r.urgency()-prioHighest) * time.Millisecond)
	return f.Fetcher.Fetch(ctx, r)
}

// scriptPriority is a <script>'s: later, async or deferred; down, in the
// body, past an image.
func scriptPriority(later, down bool, attr string) priority {
	p := prioHigh
	switch {
	case later:
		p = prioLow
	case down:
		p = prioMedium
	}
	if strings.EqualFold(strings.TrimSpace(attr), "low") {
		return p
	}
	return fetchPriority(attr, p)
}

// sheetPriority is a sheet link's (down: as scriptPriority).
func (l *sheetLoader) sheetPriority(media, attr string, down bool, env css.Env) priority {
	p := prioHighest
	if m := strings.TrimSpace(media); m != "" && !css.ParseMediaList(css.Tokenize(m)).Matches(env) {
		return prioLowest
	}
	if down {
		p = prioMedium
	}
	return fetchPriority(attr, p)
}
