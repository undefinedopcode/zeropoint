package web

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A page's Content Security Policies over what it loads: pictures, fonts,
// media, modules' imports, workers, its base URL and where its forms go.
// What loads those isn't on the script's thread, so each document keeps
// what its policies are now where any goroutine may read them.

// pagePolicy is a document's policies, as they are at a time.
type pagePolicy struct {
	ps   []*cspPolicy
	self *url.URL
	e    *scriptEnv // its window, once its scripting's begun (nil: none's told)
	here bool       // it's asked on its script's thread
}

var errPolicy = errors.New("refused by the page's Content Security Policy")

// setPol notes d's policies (e: its window, or nil).
func (d *zeroDoc) setPol(ps []*cspPolicy, e *scriptEnv) {
	if len(ps) == 0 && d.pol.Load() == nil {
		return
	}
	d.pol.Store(&pagePolicy{ps: slices.Clip(ps), self: d.url, e: e})
}

// away is p for another goroutine to ask.
func (p *pagePolicy) away() *pagePolicy {
	if p == nil || !p.here {
		return p
	}
	q := *p
	q.here = false
	return &q
}

// check says whether p lets a load of kind (a directive) be of a source
// list that ok takes, telling the page if not (any goroutine): blocked is
// what's told of.
func (p *pagePolicy) check(kind string, u, blocked *url.URL, ok func(l []string) bool) bool {
	if p == nil || len(p.ps) == 0 {
		return true
	}
	yes, vs := checkCSP(p.ps, ok, kind, reportedURL(blocked), "")
	if e := p.e; e != nil && len(vs) > 0 {
		what := "load '" + clip16(u.String(), 200) + "'"
		if p.here { // (the script that asks is where it's from)
			e.cspReport(vs, nil, what)
		} else {
			e.post(func() { e.cspTelling(vs, nil, what)() })
		}
	}
	return yes
}

// lets says whether p lets the page load u as kind.
func (p *pagePolicy) lets(kind string, u *url.URL) bool {
	return p == nil || p.check(kind, u, u, func(l []string) bool { return sourceMatches(l, u, p.self) })
}

// hop is what says whether a load of u as kind may be redirected on.
func (p *pagePolicy) hop(kind string, u *url.URL) func(*url.URL) error {
	if p == nil || len(p.ps) == 0 {
		return nil
	}
	p = p.away()
	return func(to *url.URL) error {
		if !p.check(kind, to, u, func(l []string) bool {
			return originMatches(l, to, p.self) || strings.HasPrefix(kind, "script-src") && hasKeyword(l, "'strict-dynamic'")
		}) {
			return errPolicy
		}
		return nil
	}
}

// script says whether p lets a script that no parser put in, or that has
// the nonce of one that may run, come from u: a module's import.
func (p *pagePolicy) script(kind string, u *url.URL, nonce string) bool {
	return p == nil || p.check(kind, u, u, func(l []string) bool {
		return hasKeyword(l, "'strict-dynamic'") || urlOK(l, u, p.self, nonce)
	})
}

// polNow is the policy of z's document as it is now (z.mu held).
func (z *Zero) polNow() *pagePolicy {
	if z.doc == nil {
		return nil
	}
	return z.doc.pol.Load()
}

// pagePol is polNow for who doesn't hold z.mu.
func (z *Zero) pagePol() *pagePolicy {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.polNow()
}

// governs says whether any of the policies is about kind.
func governs(ps []*cspPolicy, kind string) bool {
	return slices.ContainsFunc(ps, func(p *cspPolicy) bool { _, _, has := p.directive(kind); return has })
}

// letBase has d's <base> be under its policies (base-uri): those of its
// response, and of the <meta>s before it.
func (d *zeroDoc) letBase(header []*cspPolicy) {
	told := map[string]bool{}
	d.dom.BaseOK = func(b *dom.Node, u *url.URL) bool {
		ps := slices.Clone(header)
		d.dom.Root.Find(func(n *dom.Node) bool {
			if s, ok := metaCSP(n); ok {
				ps = append(ps, parseCSP(s, false, true)...)
			}
			return n == b
		})
		if !governs(ps, "base-uri") {
			return true
		}
		ok, vs := checkCSP(ps, func(l []string) bool { return sourceMatches(l, u, d.url) }, "base-uri", reportedURL(u), "")
		if p := d.pol.Load(); p != nil && p.e != nil && len(vs) > 0 && !told[u.String()] {
			told[u.String()] = true
			// (told of as a task: whoever asked comes first)
			p.e.post(func() { p.e.cspReport(vs, nil, "set the document's base URI to '"+u.String()+"'") })
		}
		return ok
	}
}

// formOK says whether z's page may send a form to u (form-action).
func (z *Zero) formOK(u *url.URL, link string) (ok bool, hop func(*url.URL) error) {
	d := z.docHere()
	if d == nil || u == nil {
		return true, nil
	}
	p := &pagePolicy{ps: z.policies(d), self: d.url, e: z.liveScripts(), here: true}
	if !governs(p.ps, "form-action") {
		return true, nil
	}
	if isJSURL(link) {
		if j, err := url.Parse("javascript:"); err == nil {
			u = j
		}
	}
	return p.lets("form-action", u), p.hop("form-action", u)
}

// workerOK says whether e's policies let a worker's script come from u (and,
// a blob: URL, whether it's of e's partition).
func (e *scriptEnv) workerOK(u *url.URL) bool {
	return !e.foreignBlob(u.String()) && e.polOf().script("worker-src", u, "")
}

// polOf is e's document's policies (e's thread).
func (e *scriptEnv) polOf() *pagePolicy {
	if len(e.csp) == 0 {
		return nil
	}
	return &pagePolicy{ps: slices.Clip(e.csp), self: e.d.url, e: e, here: true}
}
