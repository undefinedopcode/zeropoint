package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// frameFetcher is an engine's fetcher: its page's requests say where
// they're from (Request.Frames), for their cookies: the page, and the
// frames it's in.
type frameFetcher struct {
	f Fetcher
	z *Zero
}

func (ff *frameFetcher) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if ff.z.blocker != nil {
		if resp, err, ok := ff.z.blocking(r); ok {
			ff.z.recordNet(r).answered(resp, err)
			return resp, err
		}
	}
	if r.rec == nil { // (not a worker's)
		if resp, err, ok := ff.z.usePreload(ctx, r); ok {
			return resp, err // (recorded when it was asked for ahead)
		}
	}
	rec := ff.z.recordNet(r)
	l, timed := ff.z.timed(r)
	resp, err := (*Response)(nil), r.refused
	if err == nil {
		resp, err = ff.fetch(ctx, r)
	}
	if timed != nil {
		l.timing(timed, resp, err)
	}
	rec.answered(resp, err)
	return resp, err
}

func (ff *frameFetcher) fetch(ctx context.Context, r *Request) (*Response, error) {
	z := ff.z
	if r.ReferrerPolicy == "" {
		r.ReferrerPolicy = z.docPolicy()
	}
	if r.ColorScheme == "" {
		r.ColorScheme = "light"
		if z.prefDark.Load() {
			r.ColorScheme = "dark"
		}
	}
	if r.clearStorage == nil {
		r.clearStorage = z.clearStorage
	}
	r.ReducedMotion = r.ReducedMotion || z.prefReduced.Load()
	if r.page == nil && !z.opaqueFor(r) {
		r.page = z.topEngine().pageHints.Load()
	}
	if r.page == nil {
		r.page = &hintPrefs{}
	}
	r.boxed = z.workerOf == nil && z.opaqueFor(r)
	if nf := z.netFetcher(); nf != nil && z.workerOf == nil {
		r.asked = &nf.hints
	}
	if r.view.w == 0 {
		of := z
		if r.Mode == "navigate" && z.host != nil {
			of = z.host.parent // (a frame's document: as its page has them)
		}
		if v := of.viewNow.Load(); v != nil {
			r.view.w, r.view.h, r.view.scale = v.w, v.h, v.scale
		} else {
			r.view.scale = float64(of.pixelRatio())
		}
	}
	if r.view.width == 0 && r.Dest == "image" {
		r.view.width = z.imageWidth(r.URL.String())
	}
	if r.Frames == nil && r.Mode != "navigate" {
		if anc := ff.z.frameAncestors(); len(anc) > 0 {
			page := r.Initiator
			if page == nil {
				page = r.Referrer
			}
			r.Frames = append([]*url.URL{page}, anc...)
		}
	}
	if r.CacheMode == "" && z.fsTop().pastCache.Load() {
		r.CacheMode = "reload"
		h := r.Header.Clone()
		if h == nil {
			h = http.Header{}
		}
		h.Set("Cache-Control", "no-cache")
		h.Set("Pragma", "no-cache")
		r.Header = h
	}
	// (A page's service worker hears of what it asks for: its
	// navigations, and its requests once it's controlled.)
	if z.scripts && !r.NoSW && r.Header.Get("Service-Worker") == "" {
		return ff.swFetch(ctx, r)
	}
	return ff.f.Fetch(ctx, r)
}

// frameAncestors are the pages the engine's frame is in, nearest first
// (none at the top level), as they were when it last navigated.
func (z *Zero) frameAncestors() []*url.URL {
	if p := z.frameAnc.Load(); p != nil {
		return *p
	}
	return nil
}

// baseFetcher is the fetcher the engine was made with.
func (z *Zero) baseFetcher() Fetcher {
	f := z.fetch
	if wf, ok := f.(*workerFetcher); ok {
		f = wf.f
	}
	if ff, ok := f.(*frameFetcher); ok {
		return ff.f
	}
	if bf, ok := f.(*blockedFetcher); ok {
		return bf.f
	}
	return f
}

// netFetcher is the engine's NetFetcher, if it fetches with one (its
// cookies, user agent and languages).
func (z *Zero) netFetcher() *NetFetcher {
	f := z.baseFetcher()
	for {
		// (an app's own over it may say what it's over)
		u, ok := f.(interface{ Unwrap() Fetcher })
		if !ok {
			break
		}
		f = u.Unwrap()
	}
	nf, _ := f.(*NetFetcher)
	return nf
}

// docPolicy is the engine's page's referrer policy: what its response
// or a meta said; a page that wasn't fetched (srcdoc, about:blank) has
// its parent's.
func (z *Zero) docPolicy() string {
	if p := z.refPolicy.Load(); p != nil {
		return *p
	}
	if pe := z.parentEngine(); pe != nil {
		return pe.docPolicy()
	}
	return ""
}

// setPolicy sets the page's referrer policy ("" the default).
func (z *Zero) setPolicy(p string) { z.refPolicy.Store(&p) }

// linkPolicy is the referrer policy of a link being followed to link:
// rel=noreferrer's, or its referrerpolicy's; "" its page's.
func (z *Zero) linkPolicy(link string) string {
	n := z.linkEl
	z.linkEl = nil
	if n == nil || z.resolve(linkHref(n)) != link {
		return ""
	}
	for _, t := range dom.Keywords(n.Attr("rel")) {
		if t == "noreferrer" {
			return "no-referrer"
		}
	}
	return parseReferrerPolicy([]string{n.Attr("referrerpolicy")})
}

// frameRefPolicy is the referrer policy an iframe's navigation goes by:
// its referrerpolicy's, else its page's (def).
func frameRefPolicy(el *dom.Node, def string) string {
	if p := parseReferrerPolicy([]string{el.Attr("referrerpolicy")}); p != "" {
		return p
	}
	return def
}

// docMeta takes what d's metas say of its requests: <meta name=referrer>
// its referrer policy. (Those asking for client hints are heard only in
// the page's own markup, as it's scanned: pageScan.)
func (z *Zero) docMeta(d *zeroDoc) {
	if d.dom == nil || d.dom.Root == nil {
		return
	}
	d.dom.Root.Walk(func(n *dom.Node) bool {
		if n.Type == dom.ElementNode && n.Is(atom.Meta) && n.Namespace == "" {
			z.metaMet(d, n)
		}
		return true
	})
}

// metaMet takes in what <meta> n says of what d asks for.
func (z *Zero) metaMet(d *zeroDoc, n *dom.Node) {
	if strings.EqualFold(n.Attr("name"), "referrer") {
		if p := parseReferrerPolicy([]string{n.Attr("content")}); p != "" {
			z.setPolicy(p)
		}
	}
}
