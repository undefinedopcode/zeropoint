package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// Resource hints: <link rel=preload>, modulepreload and prefetch, and
// the same in a response's Link headers.

// hintRels are the rels that ask for something ahead of its use.
var hintRels = []string{"modulepreload", "preload", "prefetch"}

// hintOf is which of them a link is, "" none (a stylesheet's link is
// that first).
func hintOf(rels []string) string {
	if has(rels, "stylesheet") {
		return ""
	}
	for _, r := range hintRels {
		if has(rels, r) {
			return r
		}
	}
	return ""
}

// hinted is what a hint asked for: done once it's come, failed (then)
// whether it couldn't.
type hinted struct {
	done   <-chan struct{}
	failed func() bool
}

var refusedHint = func() *hinted {
	c := make(chan struct{})
	close(c)
	return &hinted{c, func() bool { return true }}
}()

// preloadDest is the Request.Dest of each as= that's preloaded, and
// the policy that governs it.
var preloadDest = map[string]struct{ dest, csp string }{
	"script": {"script", "script-src-elem"}, "style": {"style", "style-src-elem"}, "image": {"image", "img-src"},
	"font": {"font", "font-src"}, "track": {"track", "media-src"}, "fetch": {"", "connect-src"},
}

// preloadType says whether a preload as as= may be of MIME type t.
func preloadType(as, t string) bool {
	t, _, _ = strings.Cut(strings.ToLower(t), ";")
	switch t = strings.TrimSpace(t); as {
	case "script":
		return t != "" && jsType(t)
	case "style":
		return t == "text/css"
	case "image":
		return layout.ImageTypeShown(t)
	case "track":
		return t == "text/vtt"
	case "font":
		switch t {
		case "font/ttf", "font/otf", "font/woff", "font/woff2", "font/collection", "font/sfnt", "application/font-woff",
			"application/x-font-woff", "application/font-woff2", "application/x-font-woff2", "application/font-sfnt",
			"application/x-font-ttf", "application/x-font-otf", "application/x-font-opentype", "application/x-font-truetype",
			"application/vnd.ms-opentype":
			return true
		}
		return false
	}
	return true
}

// startHint starts what a hint (rel, with attributes attr; n its link,
// nil for a header's) asks for, relative to base; nil if that's nothing.
func (e *scriptEnv) startHint(rel string, attr func(string) string, given func(string) bool, n *dom.Node, base *url.URL) *hinted {
	if e.d == nil || e.d.url == nil || base == nil {
		return nil
	}
	env := e.z.imageEnv(e.d)
	if m := strings.TrimSpace(attr("media")); m != "" && !css.ParseMediaList(css.Tokenize(m)).Matches(env) {
		return nil
	}
	as := strings.ToLower(strings.TrimSpace(attr("as")))
	href := strings.TrimSpace(attr("href"))
	if rel == "preload" && as == "image" {
		href = layout.PreloadSource(attr("imagesrcset"), attr("imagesizes"), href, env)
	}
	if href == "" {
		return nil
	}
	if n != nil {
		href = e.resolve(href) // (by the page's encoding)
	}
	u, err := refURL(base, href)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "data" && u.Scheme != "blob" {
		return nil
	}
	policy := parseReferrerPolicy([]string{attr("referrerpolicy")})
	cors, cred := given("crossorigin"), strings.EqualFold(strings.TrimSpace(attr("crossorigin")), "use-credentials")
	nonce := attr("nonce")
	if n != nil {
		nonce = policyNonce(n)
	}
	allowed := func(kind string) bool {
		if len(e.csp) == 0 {
			return true
		}
		ok, vs := e.cspCheck(func(l []string) bool {
			switch kind {
			case "script-src-elem":
				return urlOK(l, u, e.d.url, nonce) || integrityOK(l, attr("integrity"))
			case "style-src-elem":
				return styleURLOK(l, u, e.d.url, nonce)
			}
			return sourceMatches(l, u, e.d.url)
		}, kind, u.String(), "")
		e.cspReport(vs, n, "load '"+u.String()+"'")
		return ok
	}
	req := &Request{URL: u, Referrer: e.d.hereURL(), ReferrerPolicy: policy, by: "link", Header: http.Header{}}
	if as == "image" {
		req.view.width = layout.PreloadWidth(attr("imagesrcset"), attr("imagesizes"), "", env)
	}
	if cors {
		req.Mode = "cors"
		if origin(u) != origin(e.d.url) && u.Scheme != "data" {
			req.Header.Set("Origin", origin(e.d.url))
			req.Anonymous = !cred
		}
	}
	integrity := attr("integrity")
	if as == "image" || rel == "prefetch" {
		integrity = "" // (they've none)
	}
	// (another origin's, not asked for by CORS, can't be checked: it fails)
	alg, _ := sriHashes(integrity)
	blind := alg != "" && !cors && u.Scheme != "data" && u.Scheme != "blob" && !sameOrigin(u, e.d.url)
	req.integrity = integrity
	kept := func(keep bool) *hinted {
		p := e.z.preload(e.ctx, req, blind, keep)
		return &hinted{p.done, func() bool {
			return p.err != nil || req.Mode == "cors" && req.Header.Get("Origin") != "" && !p.resp.fromSW &&
				!corsAllowed(p.resp.Header, origin(e.d.url), cred)
		}}
	}
	switch rel {
	case "prefetch":
		if !e.prefetchOK(u) {
			req.refused = errPolicy
		}
		req.Header.Set("Sec-Purpose", "prefetch")
		return kept(false)
	case "modulepreload":
		key := u.String()
		switch as {
		case "", "script", "audioworklet", "paintworklet", "serviceworker", "sharedworker", "worker":
		case "json", "text":
			key += "\x00" + as
		case "style":
			key += "\x00css"
		default:
			return refusedHint
		}
		if !allowed(map[bool]string{true: "style-src-elem", false: "script-src-elem"}[as == "style"]) {
			return refusedHint
		}
		o := fetchOpts{hinted: true, cors: true, credentials: cred, policy: policy, integrity: attr("integrity")}
		if o.integrity == "" && given("integrity") {
			o.integrity = " " // (scriptOpts)
		}
		m := e.mods.start(key, o)
		// (what it imports is fetched when it runs)
		return &hinted{m.done, func() bool { return m.err != nil }}
	}
	d, ok := preloadDest[as]
	if !ok || given("type") && attr("type") != "" && !preloadType(as, attr("type")) {
		return nil
	}
	if !allowed(d.csp) {
		return refusedHint
	}
	req.Dest = d.dest
	if as == "style" && e.d.sheets != nil {
		if cors {
			e.d.sheets.asksCORS(u.String(), attr("crossorigin"))
		}
		f := e.d.sheets.start(u.String())
		return &hinted{f.done, func() bool {
			return blind || f.err != nil && !errors.Is(f.err, errSheetType) || !sriOK(integrity, []byte(f.src))
		}}
	}
	return kept(true)
}

// linkHint is linkSheet for a link that's a hint: what it asks for is
// started once for each thing it asks, and its load or error told; early,
// before its turn to tell of anything (its scripts' are to run first).
func (e *scriptEnv) linkHint(x *dom.Node, rel string, early bool) {
	key := rel
	for _, a := range []string{"as", "href", "type", "imagesrcset", "imagesizes", "crossorigin"} {
		key += " " + a + "=" + x.Attr(a)
	}
	load := e.linkURLs[x]
	if load == nil || load.key != key || load.hint == nil {
		load = &linkLoad{key: key, hint: e.startHint(rel, x.Attr, x.HasAttr, x, e.fontBase())}
		e.linkURLs[x] = load
	}
	h := load.hint
	if early || h == nil || load.told {
		return
	}
	load.told = true
	go func() {
		select {
		case <-h.done:
		case <-e.ctx.Done():
			return
		}
		e.post(func() {
			if e.linkURLs[x] != load {
				return
			}
			if h.failed() {
				e.fireOn(x, "error", false)
			} else {
				e.fireOn(x, "load", false)
			}
		})
	}()
}

// headerHints starts what the page's Link headers ask for.
func (e *scriptEnv) headerHints() {
	for _, l := range parseLinks(e.d.links) {
		if rel := hintOf(dom.Keywords(l["rel"])); rel != "" {
			e.startHint(rel, func(k string) string { return l[k] }, func(k string) bool { _, ok := l[k]; return ok }, nil, e.d.url)
		}
	}
}

// parseLinks reads Link headers (RFC 8288): each link's parameters, by
// their names in lower case (the first of each), its target "href".
func parseLinks(hs []string) (out []map[string]string) {
	for _, h := range hs {
		for h != "" {
			i := strings.IndexByte(h, '<')
			if i < 0 {
				break
			}
			h = h[i+1:]
			if i = strings.IndexByte(h, '>'); i < 0 {
				break
			}
			l := map[string]string{"href": strings.TrimSpace(h[:i])}
			h = h[i+1:]
			for {
				h = strings.TrimLeft(h, " \t")
				if h == "" || h[0] != ';' {
					break
				}
				h = strings.TrimLeft(h[1:], " \t;")
				i = strings.IndexAny(h, "=;, \t")
				if i < 0 {
					i = len(h)
				}
				k, v := strings.ToLower(h[:i]), ""
				h = strings.TrimLeft(h[i:], " \t")
				if strings.HasPrefix(h, "=") {
					h = strings.TrimLeft(h[1:], " \t")
					if strings.HasPrefix(h, `"`) {
						var b strings.Builder
						for i = 1; i < len(h) && h[i] != '"'; i++ {
							if h[i] == '\\' && i+1 < len(h) {
								i++
							}
							b.WriteByte(h[i])
						}
						v, h = b.String(), h[min(i+1, len(h)):]
					} else {
						if i = strings.IndexAny(h, ";, \t"); i < 0 {
							i = len(h)
						}
						v, h = h[:i], h[i:]
					}
				}
				if _, had := l[k]; !had && k != "" {
					l[k] = v
				}
			}
			out = append(out, l)
			if i = strings.IndexByte(h, ','); i < 0 {
				break
			}
			h = h[i+1:]
		}
	}
	return out
}
