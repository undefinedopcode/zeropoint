package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/block"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Blocking ads and trackers (ZeroOptions.Blocker; docs/content-blocking.md):
// what a page asks for is asked of the blocker first, as are the
// redirects it comes to and the windows its scripts open. What's blocked
// is a network error to the page, and an image or frame that was isn't
// shown at all.

var errBlocked = errors.New("blocked by a filter list")

// blockerState is an engine's part in it.
type blockerState struct {
	blocker block.Blocker
	// blockAs is the page its requests are from (nil: one with no address
	// of its own, whose parent's it is).
	blockAs atomic.Pointer[url.URL]
	blocked atomic.Int64 // how many were, of the page and its frames (a top level's)
	// noImages are the addresses of the page's images that were blocked,
	// noFrames its frames' elements; uncollapsed those layout has yet to
	// hear of (all under blockMu).
	blockMu     sync.Mutex
	noImages    map[string]bool
	noFrames    map[*dom.Node]bool
	uncollapsed bool
}

// Blocked is how many of the things the page and its frames asked for
// were blocked.
func (z *Zero) Blocked() int { return int(z.fsTop().blocked.Load()) }

// blockFor notes that the engine's gone to the page at u.
func (z *Zero) blockFor(u *url.URL) {
	if z.blocker == nil {
		return
	}
	if u != nil && u.Host == "" {
		u = nil
	}
	z.blockAs.Store(u)
	if z.host == nil {
		z.blocked.Store(0)
	}
	z.blockMu.Lock()
	z.noImages, z.noFrames = nil, nil
	z.blockMu.Unlock()
}

// blockPages are the page z's requests are from, and the one at the top.
func (z *Zero) blockPages() (page, top *url.URL) {
	for x := z; x != nil; x = x.parentEngine() {
		u := x.blockAs.Load()
		if page == nil {
			page = u
		}
		top = u
	}
	return page, top
}

func blockType(r *Request) block.Type {
	switch r.Dest {
	case "", "empty":
		if r.by == "beacon" {
			return block.Ping
		}
		return block.XHR
	case "script", "worker", "sharedworker", "serviceworker", "audioworklet", "paintworklet":
		return block.Script
	case "style":
		return block.Style
	case "image":
		return block.Image
	case "font":
		return block.Font
	case "iframe", "frame":
		return block.Frame
	case "video", "audio", "track":
		return block.Media
	case "object", "embed":
		return block.Object
	case "websocket":
		return block.WebSocket
	}
	return block.Other
}

// blocking is what a request of z's comes to if it's blocked (ok). One
// that isn't has its redirects asked about.
func (z *Zero) blocking(r *Request) (resp *Response, err error, ok bool) {
	if r.URL == nil || r.URL.Host == "" || r.Dest == "document" {
		return nil, nil, false
	}
	from := z
	if r.Mode == "navigate" {
		if from = z.parentEngine(); from == nil {
			return nil, nil, false
		}
	}
	page, top := from.blockPages()
	return blockedBy(z.blocker, r, page, top, &z.fsTop().blocked)
}

func blockedBy(b block.Blocker, r *Request, page, top *url.URL, n *atomic.Int64) (*Response, error, bool) {
	q := block.Request{URL: r.URL, Page: page, Top: top, Type: blockType(r)}
	v := b.Check(&q)
	if !v.Block {
		also := r.refuse // (the page's policy)
		r.refuse = func(u *url.URL) error {
			if also != nil {
				if err := also(u); err != nil {
					return err
				}
			}
			q := q
			if q.URL = u; b.Check(&q).Block {
				n.Add(1)
				return errBlocked
			}
			return nil
		}
		return nil, nil, false
	}
	n.Add(1)
	if resp := standIn(r, v.As); resp != nil {
		return resp, nil, true
	}
	return nil, errBlocked, true
}

var standIns = map[string]struct{ ctype, body string }{
	"js": {"text/javascript", ""}, "css": {"text/css", ""}, "text": {"text/plain", ""}, "html": {"text/html", "<!doctype html>"},
	"gif": {"image/gif", "GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\x00\x00\x00!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"},
}

// standIn is an empty answer of a kind to r, for a page that breaks
// without one (nil: no such kind).
func standIn(r *Request, as string) *Response {
	s, ok := standIns[as]
	if !ok {
		return nil
	}
	h := http.Header{"Content-Type": {s.ctype}, "Access-Control-Allow-Origin": {"*"}}
	if o := r.Header.Get("Origin"); o != "" {
		h.Set("Access-Control-Allow-Origin", o)
		h.Set("Access-Control-Allow-Credentials", "true")
	}
	return &Response{URL: r.URL, Status: 200, ContentType: s.ctype, Charset: "utf-8", Header: h, Body: io.NopCloser(bytes.NewReader([]byte(s.body)))}
}

// blockedFetcher is a service worker's fetcher: it has no page of its own.
type blockedFetcher struct {
	f    Fetcher
	b    block.Blocker
	page *url.URL
	n    atomic.Int64
}

func (f *blockedFetcher) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if resp, err, ok := blockedBy(f.b, r, f.page, f.page, &f.n); ok {
		return resp, err
	}
	return f.f.Fetch(ctx, r)
}

// workerNet is the fetcher of the service workers z's page registers.
func (z *Zero) workerNet() Fetcher {
	if z.blocker == nil {
		return z.baseFetcher()
	}
	page, _ := z.blockPages()
	return &blockedFetcher{f: z.baseFetcher(), b: z.blocker, page: page}
}

// popupBlocked says whether a window a script of z's opens at link is
// blocked.
func (z *Zero) popupBlocked(link string) bool {
	if z.blocker == nil {
		return false
	}
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	page, top := z.blockPages()
	if !z.blocker.Check(&block.Request{URL: u, Page: page, Top: top, Type: block.Popup}).Block {
		return false
	}
	z.fsTop().blocked.Add(1)
	return true
}

// ------------------------------------------------------------- hiding --

// pageHider is what's hidden in a document.
type pageHider struct {
	*block.Hiding
	z *Zero
	d *zeroDoc
}

func (h *pageHider) Class(name string) bool { return h.Hiding != nil && h.Hiding.Class(name) }
func (h *pageHider) Link(href string) bool  { return h.Hiding != nil && h.Hiding.Link(href) }
func (h *pageHider) ID(name string) bool    { return h.Hiding != nil && h.Hiding.ID(name) }

// Element is whether n is an image or a frame that was blocked.
func (h *pageHider) Element(n *dom.Node) bool {
	if n.Namespace != "" || !n.Is(atom.Img) && !n.IsFrame() {
		return false
	}
	z := h.z
	z.blockMu.Lock()
	defer z.blockMu.Unlock()
	if n.IsFrame() {
		return z.noFrames[n]
	}
	if len(z.noImages) == 0 || h.d.base == nil {
		return false
	}
	u, err := refURL(h.d.base, n.Attr("src"))
	return err == nil && z.noImages[u.String()]
}

// hideIn has st hide what's hidden in d.
func (z *Zero) hideIn(d *zeroDoc, st *style.Styler) {
	if z.blocker == nil {
		return
	}
	if d.hider == nil {
		u, _ := z.blockPages()
		if d.url != nil && d.url.Host != "" {
			u = d.url
		}
		h := &pageHider{z: z, d: d}
		if u != nil {
			var top *url.URL
			if p := z.parentEngine(); p != nil {
				_, top = p.blockPages()
			}
			h.Hiding = z.blocker.Hide(u, top)
		}
		d.hider = h
	}
	st.Hider = d.hider
	if h := d.hider.Hiding; h != nil {
		for _, s := range []string{h.Generic, h.Site} {
			if s != "" {
				st.AddSheet(hideSheet(s), style.User, nil, "")
			}
		}
	}
}

// lastHide is the last generic sheet parsed: the same for nearly all
// pages.
var lastHide atomic.Pointer[parsedHide]

type parsedHide struct {
	src string
	sh  *css.Sheet
}

func hideSheet(src string) *css.Sheet {
	if p := lastHide.Load(); p != nil && p.src == src {
		return p.sh
	}
	p := &parsedHide{src, css.Parse(src, css.Options{})}
	if len(src) > 8<<10 {
		lastHide.Store(p)
	}
	return p.sh
}

// imageBlocked notes that the image at u was blocked (any goroutine).
func (z *Zero) imageBlocked(u string) {
	z.blockMu.Lock()
	if z.noImages == nil {
		z.noImages = map[string]bool{}
	}
	z.noImages[u], z.uncollapsed = true, true
	z.blockMu.Unlock()
}

// frameBlocked has z, a frame whose page at u was blocked, show nothing,
// and its element not be shown.
func (z *Zero) frameBlocked(gen int, u *url.URL) {
	z.showInstead(gen, u, "<!doctype html>", errBlocked)
	p := z.parentEngine()
	p.blockMu.Lock()
	if p.noFrames == nil {
		p.noFrames = map[*dom.Node]bool{}
	}
	p.noFrames[z.host.el], p.uncollapsed = true, true
	p.blockMu.Unlock()
	p.mu.Lock()
	p.imgGen++ // (laid out again)
	p.notify()
	p.mu.Unlock()
}

// collapse marks the elements of d newly known to be blocked, before it's
// styled.
func (z *Zero) collapse(d *zeroDoc) {
	z.blockMu.Lock()
	some := z.uncollapsed
	z.uncollapsed = false
	z.blockMu.Unlock()
	if !some || d.hider == nil {
		return
	}
	d.dom.Root.Walk(func(n *dom.Node) bool {
		if n.Type == dom.ElementNode && (n.Is(atom.Img) || n.IsFrame()) && d.hider.Element(n) {
			n.MarkStyle(false)
		}
		return true
	})
}
