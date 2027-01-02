package web

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// Loading, as browsers do it: the page shows as soon as some of its HTML
// has come (then again, whole, keeping the place); style sheets are
// fetched together and hold the first showing back until they come, for
// sheetWait at most; any later are applied when they do. Images come in
// after, as they arrive.

// sheetWait is how long style sheets may hold a page back, and earlyShow
// how long the HTML may take before what's come is shown (vars, for
// tests).
var (
	sheetWait = 2500 * time.Millisecond
	earlyShow = 300 * time.Millisecond
)

var errLate = errors.New("the style sheet took too long")

// sheetLoader fetches a navigation's style sheets at once, each once.
type sheetLoader struct {
	ctx      context.Context
	fetch    Fetcher
	ref      *url.URL
	deadline time.Time

	mu      sync.Mutex
	csp     []*cspPolicy    // the response's policies
	links   []string        // its Link headers
	charset string          // its encoding, once it's known: its sheets' that don't say
	known   chan struct{}   // closed once it is
	cors    map[string]bool // the sheets links ask for with CORS; whether with cookies
	quirks  bool            // the document's in quirks mode (see styleType)
	sheets  map[string]*sheetFetch
	from    *sheetLoader // what fetches the sheets that haven't come (arrived's)
	ahead   *preloads    // what the preload scan's asked for
	late    bool         // one was given up on: apply it when it comes
	// inline are its <style>s, by their text, parsed ahead: set once.
	inline map[string]*sheetFetch
	// live: the page's scripts are to run as it's parsed (docFeed).
	live   bool
	srcdoc bool     // the page is an iframe's srcdoc: never in quirks mode
	outer  *url.URL // zeroDoc's
}

type sheetFetch struct {
	done chan struct{}
	src  string
	err  error
	// crossed: it isn't of the document's origin, its request went by way of
	// another, or it had no answer: the page can't read it.
	crossed bool
	// at is where it came from, after redirects, if not where it was asked
	// for: what's in it is by that.
	at *url.URL
	// empty: what came is no style sheet.
	empty bool
	// parsed is src parsed, as soon as it came.
	parsed *style.Ahead
}

// parse parses what came, for the page's thread not to.
func (f *sheetFetch) parse() {
	if f.err == nil && f.src != "" {
		f.parsed = style.ParseAhead(f.src)
	}
}

// longInline is how much text makes a <style> worth another goroutine.
const longInline = 2 << 10

// parseInline starts parsing the document's <style>s.
func (l *sheetLoader) parseInline(doc *dom.Document) {
	m := map[string]*sheetFetch{}
	doc.Root.WalkShadow(func(n *dom.Node) bool {
		if n.Tag != "style" {
			return true
		}
		if src := n.TextContent(); len(src) >= longInline && m[src] == nil {
			f := &sheetFetch{done: make(chan struct{}), src: src}
			m[src] = f
			go func() {
				defer close(f.done)
				f.parse()
			}()
		}
		return false
	})
	l.mu.Lock()
	l.inline = m
	l.mu.Unlock()
}

// parsedAhead is src as it was parsed when it came (style.Styler's Ahead).
func (l *sheetLoader) parsedAhead(src string) *style.Ahead {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	f := l.inline[src]
	if f == nil {
		for _, o := range l.sheets {
			select {
			case <-o.done:
				if o.parsed != nil && o.src == src {
					f = o
				}
			default:
			}
			if f != nil {
				break
			}
		}
	}
	l.mu.Unlock()
	if f == nil {
		return nil
	}
	<-f.done // (it's being parsed: no longer than doing it here)
	return f.parsed
}

func newSheetLoader(ctx context.Context, f Fetcher, ref *url.URL, wait time.Duration) *sheetLoader {
	return &sheetLoader{ctx: ctx, fetch: f, ref: ref, deadline: time.Now().Add(wait), sheets: map[string]*sheetFetch{}, known: make(chan struct{}), ahead: &preloads{}}
}

// start begins fetching a sheet (once) a link asks for.
func (l *sheetLoader) start(u string) *sheetFetch { return l.startBy(u, "link", false) }

// startBy is start for by, a link or a sheet's import ("css"): blocking,
// one the parser met, which the page waits for.
func (l *sheetLoader) startBy(u, by string, blocking bool) *sheetFetch {
	return l.startAs(u, by, blocking, prioAuto)
}

// asksCORS notes that a link asks for the sheet at u by a crossorigin
// attribute, attr: as it's first asked for it counts.
func (l *sheetLoader) asksCORS(u, attr string) {
	if l.from != nil {
		l.from.asksCORS(u, attr)
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cors == nil {
		l.cors = map[string]bool{}
	}
	if _, ok := l.cors[u]; !ok {
		l.cors[u] = strings.EqualFold(strings.TrimSpace(attr), "use-credentials")
	}
}

// startLink is startBy for a link's sheet, by its priority: one for another
// medium holds nothing up
// (whatever its blocking attribute says), nor does one in the body.
func (l *sheetLoader) startLink(u string, prio priority, inBody bool, attr string) *sheetFetch {
	return l.startAs(u, "link", prio != prioLowest && (!inBody || has(dom.Keywords(attr), "render")), prio)
}

// startAs is startBy with the request's priority.
func (l *sheetLoader) startAs(u, by string, blocking bool, prio priority) *sheetFetch {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f, ok := l.sheets[u]; ok {
		return f
	}
	if l.from != nil {
		f := l.from.startAs(u, by, blocking, prio)
		l.sheets[u] = f
		return f
	}
	f := &sheetFetch{done: make(chan struct{})}
	l.sheets[u] = f
	cred, cors := l.cors[u]
	go func() {
		defer close(f.done)
		defer f.parse()
		pu, err := url.Parse(u)
		if err != nil {
			f.err = err
			return
		}
		if pu.Scheme == "data" {
			mt, b, err := processDataURL(u)
			if mt, _, _ = strings.Cut(mt, ";"); err == nil && !strings.EqualFold(strings.TrimSpace(mt), "text/css") {
				b, f.empty = nil, true // (as below)
			}
			if f.err = err; err == nil {
				f.src = string(b)
			}
			return
		}
		// Not the navigation's context: that ends once the page has
		// loaded, and sheets scripts add come after.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), loadLimit)
		defer cancel()
		var crossed atomic.Bool
		see := func(to *url.URL) error {
			if l.ref == nil || !sameOrigin(to, l.ref) {
				crossed.Store(true)
			}
			return nil
		}
		see(pu)
		q := &Request{URL: pu, Referrer: l.ref, Dest: "style", by: by, blocking: blocking, prio: prio, Header: http.Header{"Accept": {"text/css,*/*;q=0.1"}}, refuse: see}
		if cors && l.ref != nil {
			if q.Mode = "cors"; cred {
				q.creds = "include"
			}
		}
		if cors = cors && l.ref != nil && !sameOrigin(pu, l.ref) && (pu.Scheme == "http" || pu.Scheme == "https"); cors {
			q.Anonymous = !cred
			q.Header.Set("Origin", origin(l.ref))
		}
		r, err := l.fetch.Fetch(ctx, q)
		if err == nil && cors && r.swType == "" && !corsAllowed(r.Header, origin(l.ref), cred) {
			r.Body.Close()
			err = errors.New("the server didn't allow it (CORS)")
		}
		if err == nil && r.URL != nil {
			see(r.URL)
		}
		f.crossed = err != nil || crossed.Load()
		if err == nil {
			if r.swType != "" {
				f.crossed = r.swType == "opaque" // (a service worker's answer's as it says)
			}
			if r.URL != nil && r.URL.String() != pu.String() {
				f.at = r.URL
			}
		}
		if err != nil {
			f.err = err
			return
		}
		defer r.Body.Close()
		if r.Status >= 400 {
			f.err = fmt.Errorf("status %d", r.Status)
			return
		}
		l.mu.Lock()
		quirks := l.quirks
		l.mu.Unlock()
		if pu.Scheme == "http" || pu.Scheme == "https" {
			if f.err = styleType(r.Header, quirks && !f.crossed); f.err != nil {
				if t, _ := headerType(r.Header); !noSniff(r.Header) && !(f.crossed && (strings.HasSuffix(t, "html") || strings.HasSuffix(t, "xml") || strings.HasSuffix(t, "json"))) {
					f.err, f.empty = nil, true // (it has loaded, as Chrome sees it, with nothing in it)
				}
				return
			}
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		doc := ""
		if r.Charset == "" && !ascii(b) {
			doc = l.encoding(ctx)
		}
		f.src, f.err = textIn(b, r.Charset, atCharset(b), doc), err
	}()
	return f
}

// overdue says whether the page is shown without what hasn't come.
func (l *sheetLoader) overdue() bool { return time.Now().After(l.deadline) }

// imports waits for what the sheet src (from base) imports, and what they
// do; ok says they all came, waited that some hadn't yet.
func (l *sheetLoader) imports(ctx context.Context, src string, base *url.URL, allow func(*url.URL) bool, depth int) (ok, waited bool) {
	ok = true
	if base == nil || depth > 8 || !strings.Contains(src, "@") {
		return
	}
	var imps []css.Import
	if a := l.parsedAhead(src); a != nil {
		imps = a.Imports()
	} else {
		imps = style.Imports(src)
	}
	for _, imp := range imps {
		u, err := refURL(base, imp.URL)
		if err != nil || allow != nil && !allow(u) {
			ok = false
			continue
		}
		f := l.startBy(u.String(), "css", !l.overdue())
		select {
		case <-f.done:
		default:
			waited = true
			select {
			case <-f.done:
			case <-ctx.Done():
				return false, waited
			}
		}
		if f.err != nil {
			ok = false
			continue
		}
		// (what those import may fail)
		if f.at != nil {
			u = f.at
		}
		_, w := l.imports(ctx, f.src, u, allow, depth+1)
		waited = waited || w
	}
	return
}

var errSheetType = errors.New("not a style sheet")

// styleType says whether a response may be a style sheet: not if its type
// is another's (an error page given as 200, say), but a quirks mode
// page's own server may be wrong about it; nor if it has none and says
// not to guess.
func styleType(h http.Header, lax bool) error {
	t, _ := headerType(h)
	if t == "text/css" || !noSniff(h) && (lax || !strings.Contains(t, "/")) {
		return nil
	}
	return fmt.Errorf("%w: its type is %q", errSheetType, t)
}

// get is a sheet's text, waiting until the deadline at most (a style.Fetch).
func (l *sheetLoader) get(u string) (string, error) {
	f := l.startBy(u, "css", !l.overdue()) // (the links' have begun: prefetch)
	wait := time.Until(l.deadline)
	if wait <= 0 {
		select {
		case <-f.done:
			return f.src, f.err
		default:
			l.mu.Lock()
			l.late = true
			l.mu.Unlock()
			return "", errLate
		}
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-f.done:
		return f.src, f.err
	case <-t.C:
		l.mu.Lock()
		l.late = true
		l.mu.Unlock()
		return "", errLate
	case <-l.ctx.Done():
		return "", l.ctx.Err()
	}
}

// opaque says whether the sheet that came from u isn't for its page to
// read: another origin's, or one there was no answer for.
func (l *sheetLoader) opaque(u string) bool {
	l.mu.Lock()
	f := l.sheets[u]
	l.mu.Unlock()
	if f == nil {
		return false
	}
	select {
	case <-f.done:
		return f.crossed
	default:
		return false
	}
}

// cameFrom is where the sheet asked for at u came from: what its addresses are
// by.
func (l *sheetLoader) cameFrom(u *url.URL) *url.URL {
	if l == nil || u == nil {
		return u
	}
	l.mu.Lock()
	f := l.sheets[u.String()]
	l.mu.Unlock()
	if f != nil {
		select {
		case <-f.done:
			if f.at != nil {
				return f.at
			}
		default:
		}
	} else if l.from != nil {
		return l.from.cameFrom(u)
	}
	return u
}

// has is a sheet's text, if it has come ("" if it couldn't be loaded).
func (l *sheetLoader) has(u string) (string, bool) {
	l.mu.Lock()
	f := l.sheets[u]
	l.mu.Unlock()
	if f == nil {
		return "", false
	}
	select {
	case <-f.done:
		if f.err != nil {
			return "", true
		}
		return f.src, true
	default:
		return "", false
	}
}

// inEncoding says the document's in the encoding name.
func (l *sheetLoader) inEncoding(name string) {
	if l != nil {
		l.mu.Lock()
		if l.charset == "" {
			l.charset = name
			close(l.known)
		}
		l.mu.Unlock()
	}
}

// encoding is the document's, once it's known: a sheet the scan ahead has
// found may be here before that.
func (l *sheetLoader) encoding(ctx context.Context) string {
	select {
	case <-l.known:
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.charset
}

// prefetch starts fetching the document's linked sheets, all at once.
func (l *sheetLoader) prefetch(doc *dom.Document, base *url.URL, env css.Env) {
	l.mu.Lock()
	l.quirks = doc.Quirks
	l.mu.Unlock()
	l.inEncoding(cmp.Or(doc.Charset, "utf-8"))
	if base == nil {
		return
	}
	down := false
	doc.Root.WalkShadow(func(n *dom.Node) bool {
		down = down || n.Is(atom.Img)
		if n.Is(atom.Link) {
			rels := dom.Keywords(n.Attr("rel"))
			if has(rels, "stylesheet") && !has(rels, "alternate") && !n.HasAttr("disabled") && !doc.Refused(n, false, n.Attr("href")) {
				if u, err := wurl.RefIn(base, strings.TrimSpace(n.Attr("href")), docEncoding(doc)); err == nil && n.Attr("href") != "" {
					if n.HasAttr("crossorigin") {
						l.asksCORS(u.String(), n.Attr("crossorigin"))
					}
					l.startLink(u.String(), l.sheetPriority(n.Attr("media"), n.Attr("fetchpriority"), down, env), !n.Parent.Is(atom.Head), n.Attr("blocking"))
				}
			}
		}
		return true
	})
}

func has(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// settled waits (until ctx ends, or limit) for every sheet started; it
// reports whether one had been given up on.
func (l *sheetLoader) settled(limit time.Duration) bool {
	end := time.After(limit)
	l.mu.Lock()
	all := make([]*sheetFetch, 0, len(l.sheets))
	for _, f := range l.sheets {
		all = append(all, f)
	}
	late := l.late
	l.mu.Unlock()
	for _, f := range all {
		select {
		case <-f.done:
		case <-end:
			return late
		case <-l.ctx.Done():
			return false
		}
	}
	return late
}

// come waits (until ctx ends, or limit) for every sheet started, as
// settled does, but not only while the page is loading: for those scripts
// add once it has. It reports whether they all came.
func (l *sheetLoader) come(ctx context.Context, limit time.Duration) bool {
	end := time.After(limit)
	l.mu.Lock()
	all := make([]*sheetFetch, 0, len(l.sheets))
	for _, f := range l.sheets {
		all = append(all, f)
	}
	l.mu.Unlock()
	for _, f := range all {
		select {
		case <-f.done:
		case <-end:
			return false
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// navOpts are how a navigation goes.
type navOpts struct {
	srcdoc     bool     // an iframe's srcdoc
	outer      *url.URL // its base, then: the page's it's in
	post       *formPost
	reload     bool       // ask the server again, past the cache's fresh copies
	hard       bool       // ReloadPastCache
	restore    [2]float32 // where to scroll to, with restoreSet
	restoreSet bool
	// from is the page that started it (its referrer and Sec-Fetch-Site);
	// nil: the user, typing an address, or the history. user: a click or
	// key started it (Sec-Fetch-User).
	from *url.URL
	user bool
	// source is the link that did, of the page followBy's from.
	source *dom.Node
	// referrer is the document.referrer of a page given, not fetched.
	referrer string
	// ancestors are the documents a frame's in, nearest first (whether
	// the page lets them show it: X-Frame-Options, frame-ancestors).
	ancestors []*url.URL
	// saves: what comes is downloaded if it's a file to save; noSaves:
	// it's sandboxed not to, so nothing comes of it.
	saves, noSaves bool
	// policy is the referrer policy it goes by: a link's own (rel=
	// noreferrer, referrerpolicy); "": its page's.
	policy string
	// directive is its address's fragment directive, which the address
	// given needn't have been parted from.
	directive string
	// csp are the policies a data: page has: those of the page it's from.
	csp []*cspPolicy
	// again: it's to a page the history has, reloaded or gone back to, from
	// the page that first sent it there.
	again bool
	// past: it's back or forward to it.
	past bool
	// by is the element that asked for it, a frame's own ("iframe"): it's
	// in its page's resource timeline.
	by string
	// timing is filled in as the page is fetched.
	timing *navTiming
	// detach takes the navigation's context from it, for a download to
	// keep: the context's cancel, the navigation no longer cancelling it.
	detach func() context.CancelFunc
	// refuse says whether a form's submission may be redirected on.
	refuse func(*url.URL) error
	// pdf is a PDF fetched already, to show with its password.
	pdf *givenPDF
}

// navTiming is when a navigation's parts happened (Navigation Timing):
// its start (the page's time origin), its response's first and last
// bytes, and how much came.
type navTiming struct {
	start, responseStart, responseEnd time.Time
	kind                              string // navigate, reload, back_forward
	status                            int
	// directive is its address's fragment directive; may says it may be of
	// text (textTarget.may).
	directive   string
	may         bool
	size        int
	contentType string
	// rec is its fetch's timing; unload0 and unload1 when the page before,
	// of the same origin, was told it's going.
	rec              *resource
	unload0, unload1 time.Time
	// proto is the HTTP version, as nextHopProtocol names it: h2, http/1.1.
	proto string
}

// load is start, for a form's POST too (post, when not nil).
func (z *Zero) load(u *url.URL, src string, given bool, post *formPost) {
	z.navigate(u, src, given, navOpts{post: post})
}

// fetchDocument fetches a page: the network's, or a blob: URL's.
func (z *Zero) fetchDocument(ctx context.Context, r *Request) (*Response, error) {
	if r.URL.Scheme == "blob" {
		return blobResponse(r)
	}
	if r.URL.Scheme == "data" && z.host != nil { // (a frame's alone)
		return dataResponse(r)
	}
	return z.fetch.Fetch(ctx, r)
}

// navigate loads u (or shows src as u) in the background.
func (z *Zero) navigate(u *url.URL, src string, given bool, o navOpts) {
	if u.Scheme == "about" && u.Opaque == "srcdoc" && z.host == nil && src == "" {
		// (only a frame has a srcdoc: a window gets an error page, of no
		// origin the page that sent it there has)
		z.failed(u, errors.New("about:srcdoc is only a frame's"))
		return
	}
	if u.Scheme == "about" && u.Opaque == "blank" && o.from != nil && !given {
		// (its origin and base URL are those of the page that sent it
		// there; its URL's in its history entry)
		from := *o.from
		u, given = &from, true
		if d := z.docHere(); o.csp == nil && d != nil {
			o.csp = pinSelf(z.policies(d), d.url)
		}
	}
	if !z.toldLeave && (!o.srcdoc || z.cur != nil) {
		z.beforeUnload()
	}
	z.toldLeave = false
	z.abandon()
	if h := z.host; h != nil {
		if f := h.parent.frames[h.el]; f != nil {
			f.later = nil // (sent elsewhere before it was near)
		}
	}
	z.mark("navigate")
	z.pastCache.Store(o.hard)
	if d := z.docHere(); u.Scheme == "data" && o.csp == nil && d != nil {
		o.csp = pinSelf(z.policies(d), d.url)
	}
	o.ancestors = nil
	o.saves = z.host == nil || z.host.el.Is(atom.Iframe) || z.host.el.Is(atom.Frame) // (not what an <object> can't show)
	o.noSaves = z.noDownloads()
	u, dir := cutDirectiveURL(u)
	if dir == "" {
		dir = o.directive
	}
	if o.reload {
		z.mu.Lock()
		if e, ok := z.hist.Current(); ok && dir == "" {
			dir = e.Directive
		}
		z.mu.Unlock()
	}
	o.timing = &navTiming{start: time.Now(), kind: "navigate", directive: dir, may: o.again || z.mayPointAtText(u, o.from, o.user)}
	switch {
	case o.reload:
		o.timing.kind = "reload"
	case o.restoreSet:
		o.timing.kind = "back_forward"
	}
	for e := z.parentEngine(); e != nil; e = e.parentEngine() {
		o.ancestors = append(o.ancestors, e.pageURL())
	}
	anc := o.ancestors
	z.frameAnc.Store(&anc)
	// The navigation goes by its page's policy (or its link's); the page
	// it brings has its own (unset till its response says: one that
	// isn't fetched has its parent's).
	o.policy = z.sentPolicy(o.policy) // (said, not left for its parent's to stand in)
	z.goingFrom()
	z.refPolicy.Store(nil)
	z.mu.Lock()
	if z.cancel != nil {
		z.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	z.gen++
	gen := z.gen
	z.certErr = nil
	if o.post != nil {
		z.postNav, z.postURL = gen, u.String()
	}
	z.cancel, z.loading, z.prog = cancel, true, 0.1
	w, h, dark := z.w, z.h, z.dark
	z.refreshTo = ""
	z.notify()
	z.mu.Unlock()
	var detached atomic.Bool
	o.detach = func() context.CancelFunc {
		detached.Store(true)
		z.mu.Lock()
		if z.gen == gen {
			z.cancel = nil
		}
		z.mu.Unlock()
		return cancel
	}

	go func() {
		defer func() {
			if !detached.Load() {
				cancel()
			}
		}()
		sheets := newSheetLoader(ctx, z.fetch, u, sheetWait)
		// publish shows d; final marks the whole page.
		shown := false
		publish := func(d *zeroDoc, final bool) bool {
			if o.referrer != "" {
				d.referrer = o.referrer
			}
			d.nav, d.restore, d.restoreSet, d.partial, d.timing = gen, o.restore, o.restoreSet, !final, o.timing
			z.mu.Lock()
			defer z.mu.Unlock()
			if gen != z.gen {
				return false
			}
			z.setDoc(d)
			if d.body != nil {
				d.partial = false
				if !final {
					z.cancel = nil // (the page is there: another's coming doesn't stop it, till that's there too)
				}
			}
			z.ahead.Store(sheets.ahead)
			z.pdfsDone()
			if final {
				z.mark("page whole")
			} else {
				z.mark("page partly shown")
			}
			if !shown {
				z.hist.Arrive()
				if e, ok := z.hist.Current(); ok {
					e.from, e.policy = o.from, o.policy
				}
				if d.url.String() != u.String() {
					z.hist.Replace(d.url.String())
				}
				z.effects = append(z.effects, zp.WebNavigated{URL: d.url.String()})
				shown = true
			}
			if e, ok := z.hist.Current(); ok {
				z.atEntry(d)
				e.Title = d.title
			}
			z.effects = append(z.effects, zp.WebTitleChanged{Title: d.title})
			if final {
				z.loading, z.prog, z.cancel = false, 1, nil
				z.effects = append(z.effects, zp.WebLoaded{URL: d.url.String()})
				z.scheduleRefresh(d)
				if z.iconsOn && z.host == nil && !d.coming.Load() {
					go z.loadIcon(d, iconLinks(d))
				}
			} else {
				z.prog = max(z.prog, 0.6)
			}
			z.notify()
			return true
		}
		// arrived is the end of a page shown as it came.
		arrived := func() {
			z.mu.Lock()
			defer z.mu.Unlock()
			if gen != z.gen {
				return
			}
			z.mark("page whole")
			z.loading, z.prog = false, 1
			z.effects = append(z.effects, zp.WebLoaded{URL: z.doc.url.String()})
			if d := z.doc; !d.coming.Load() { // (else that's for when it's parsed: fed)
				z.scheduleRefresh(d)
				if z.iconsOn && z.host == nil {
					go z.loadIcon(d, iconLinks(d))
				}
			}
			z.notify()
		}
		fail := func(err error) {
			z.mu.Lock()
			if gen != z.gen {
				z.mu.Unlock()
				return
			}
			// (loading, till what says it failed is there)
			told := ctx.Err() == nil && !errors.Is(err, errDownloaded)
			z.loading, z.prog, z.cancel = told, 1, nil
			if errors.Is(err, errDownloaded) {
				// saved, not shown: the page stays as it was
				z.hist.Stay()
				z.savedInstead = true
				z.mu.Unlock()
				z.notify()
				return
			}
			z.mu.Unlock()
			if !told {
				z.notify()
				return
			}
			if z.host != nil && errors.Is(err, errBlocked) {
				z.frameBlocked(gen, u)
				return
			}
			z.failedAt(gen, u, err)
		}
		var final *zeroDoc
		if given || u.Scheme == "about" {
			// (text, not bytes: UTF-8, whatever a meta says)
			sheets.srcdoc, sheets.outer, sheets.live, sheets.csp = o.srcdoc, o.outer, true, o.csp
			d, err := z.parseWith(ctx, strings.NewReader(src), u, "text/html", "utf-8", w, h, dark, sheets)
			if err != nil {
				fail(err)
				return
			}
			d.csp = o.csp
			final = d
		} else if o.pdf != nil {
			d, err := z.showPDF(ctx, u, o.pdf, w, h, dark, sheets, func(d *zeroDoc) bool {
				z.docMeta(d)
				return publish(d, false)
			})
			if err != nil {
				fail(err)
				return
			}
			z.docMeta(d)
			final = d
		} else {
			d, err := z.fetchPage(ctx, u, o, sheets, w, h, dark, publish, arrived)
			if err != nil {
				fail(err)
				return
			}
			final = d
		}
		if final.body == nil && !publish(final, true) {
			return
		}
		// Sheets that came too late: style the page again with them.
		if sheets.settled(30 * time.Second) {
			z.restyleLate(final)
		}
	}()
}

// fetchPage fetches u and parses it, publishing what's come of an HTML
// page if it takes a while, and returns the whole of it.
// traceLoads says to log every page load's status, not only refusals.
var traceLoads = os.Getenv("ZEROPOINT_WEB_TRACE") != ""

func (z *Zero) fetchPage(ctx context.Context, u *url.URL, o navOpts, sheets *sheetLoader, w, h float32, dark bool,
	publish func(*zeroDoc, bool) bool, arrived func()) (*zeroDoc, error) {
	if u.Scheme == sourceScheme {
		return z.showSource(ctx, u, o, w, h, dark, sheets)
	}
	dest := "document"
	if z.host != nil {
		dest = z.host.el.Tag // iframe, frame, object or embed
	}
	req := &Request{URL: u, Dest: dest, Mode: "navigate", Referrer: o.from, User: o.user, Frames: o.ancestors, ReferrerPolicy: o.policy, by: o.by, refuse: o.refuse, past: o.past}
	if o.post != nil {
		req.Method, req.Body = "POST", bytes.NewReader(o.post.body)
		req.Header = http.Header{"Content-Type": {o.post.ctype}, "Cache-Control": {"max-age=0"}}
		req.Referrer = o.post.from
	}
	if o.reload && !o.hard { // (hard: the fetcher sees to it, for all the page asks for)
		if req.Header == nil {
			req.Header = http.Header{}
		}
		req.Header.Set("Cache-Control", "max-age=0")
		req.CacheMode = "no-cache"
	}
	body := newPageBody(ctx)
	r, err := z.fetchDocument(body.ctx, req)
	if err != nil {
		return nil, err
	}
	defer func() { r.Body.Close() }()                // (the body then: a download takes it)
	if u, dir := cutDirectiveURL(r.URL); dir != "" { // (a redirect's)
		if r.URL = u; o.timing != nil {
			o.timing.directive = dir
		}
	}
	if t := o.timing; t != nil && t.directive != "" {
		ct, _, _ := strings.Cut(strings.ToLower(r.ContentType), ";")
		switch strings.TrimSpace(ct) {
		case "text/html", "text/plain", "application/xhtml+xml", "":
		default:
			t.directive = ""
		}
		t.may = t.may && (o.from == nil || o.again || r.URL.Host == u.Host || z.host == nil && z.opener == nil)
	}
	z.swCommit(r.URL, r.fromSW)
	z.blockFor(r.URL)
	tm := o.timing
	if tm == nil {
		tm = &navTiming{}
	}
	tm.rec = req.rec
	tm.responseStart, tm.status, tm.contentType = time.Now(), r.Status, r.ContentType
	if tm.proto = strings.ToLower(r.Proto); strings.HasPrefix(tm.proto, "http/2") {
		tm.proto = "h2"
	}
	z.mark("response")
	if r.Status >= 400 || traceLoads {
		// What a page's load came to (where redirects ended): always
		// when the server refused it (a 429, say, as a site that takes
		// us for a robot answers), every load with ZEROPOINT_WEB_TRACE.
		log.Printf("zeropoint: %s %d %s (asked for %s)", dest, r.Status, r.URL, u)
	}
	if r.Status == http.StatusNoContent || r.Status == http.StatusResetContent {
		return nil, errDownloaded // (nothing to show: the page there stays)
	}
	if o.saves && z.downloadFn != nil && r.Status < 400 && downloadable(r) {
		req.rec.drop()
		if o.noSaves {
			return nil, errDownloaded
		}
		// a file to save: the navigation's context goes with it (a
		// later navigation doesn't cancel it)
		if z.download(&Response{URL: r.URL, Status: r.Status, ContentType: r.ContentType, Header: r.Header, Body: r.Body, wire: r.wire}, req, "", o.detach()) {
			r.Body = io.NopCloser(strings.NewReader("")) // (the download closes it)
			return nil, errDownloaded
		}
	}
	if dest != "document" {
		z.reportAncestors(r.Header, r.URL, o.ancestors, r.Status, referrerFor(req.Referrer, r.URL, req.ReferrerPolicy))
		if why := frameRefused(r.Header, r.URL, o.ancestors); why != "" {
			return nil, &frameRefusal{site: r.URL.Host, why: why}
		}
	}
	// what the navigation sent as its Referer, the page's document.referrer;
	// and its referrer policy, for what it asks for
	ref := referrerFor(req.Referrer, r.URL, req.ReferrerPolicy)
	if r.sent != nil {
		ref = r.sent.Get("Referer")
	}
	z.setPolicy(parseReferrerPolicy(r.Header.Values("Referrer-Policy")))
	features := headerFeatures(r.Header)
	if u.Scheme == "blob" {
		if b, ok := blobAt(u); ok && b.feat != nil {
			features = b.feat // (its maker's)
		}
	}
	z.featPolicy.Store(features)
	if nf := z.netFetcher(); nf != nil && z.host == nil {
		z.pageHints.Store(nf.hints.pagePrefs(r.URL, r.Header))
		z.mu.Lock()
		z.imageWidths = nil
		z.mu.Unlock()
	}
	sheets.csp = headerCSP(r.Header)
	if u.Scheme == "blob" {
		if b, ok := blobAt(u); ok {
			sheets.csp = b.csp
		}
	} else if u.Scheme == "data" {
		sheets.csp = o.csp
	}
	sheets.links = r.Header.Values("Link")
	finish := func(d *zeroDoc, err error) (*zeroDoc, error) {
		if d != nil {
			d.referrer = ref
			d.csp, d.ends = sheets.csp, reportEndpoints(r.Header)
			d.modified = byteText(r.Header.Get("Last-Modified"))
			d.refreshHead = byteText(r.Header.Get("Refresh"))
			z.docMeta(d)
		}
		return d, err
	}
	html := r.ContentType == "" || strings.Contains(r.ContentType, "html") && !xmlType(r.ContentType)
	// A server's own error page is shown, as browsers do, whatever it's
	// written in; without one, ours (a frame's is blank).
	if r.Status >= 400 && (!html && downloadable(r) || dest == "document" && bodiless(r)) {
		return nil, fmt.Errorf("the server said %d", r.Status)
	}
	z.mu.Lock()
	z.prog = 0.3
	z.notify()
	z.mu.Unlock()

	// Read in the background, asking for what it needs as it's seen; show
	// what's come if it's slow.
	var scan *pageScan
	if html {
		scan = z.newPageScan(ctx, r.URL, z.scanEnv(w, h, dark), r.Charset, sheets)
		if scan != nil {
			scan.unsized = w <= 0
		}
	}
	most := MaxBody
	if isPDF(r.ContentType) {
		most = maxPDF
	}
	done := make(chan error, 1)
	go func() {
		chunk := make([]byte, 32<<10)
		cur, tries, wait := r.Body, 0, retryWait
		defer func() {
			if cur != r.Body {
				cur.Close()
			}
		}()
		for {
			n, err := cur.Read(chunk)
			all := body.add(chunk[:n]) // (only this goroutine adds to it)
			big := len(all) >= most
			if scan != nil && n > 0 {
				scan.scan(all)
			}
			if big {
				err = io.EOF
			}
			if err != nil && err != io.EOF && req.Body == nil && tries < fetchRetries && retryable(body.ctx, err) {
				// Broken off (a network that drops connections): the
				// page again, from the start, what's shown of it kept
				// till it's in.
				tries++
				log.Printf("zeropoint: %s broke off after %d bytes (%v): again", r.URL, len(all), err)
				select {
				case <-time.After(wait):
				case <-body.ctx.Done():
					body.end(body.ctx.Err())
					done <- body.ctx.Err()
					return
				}
				wait *= 2
				if again, err2 := z.fetch.Fetch(body.ctx, req); err2 == nil && again.Status == r.Status {
					if cur != r.Body {
						cur.Close()
					}
					cur = again.Body
					body.again()
					continue
				} else if err2 == nil {
					again.Body.Close()
				}
			}
			if err != nil {
				if err == io.EOF {
					err = nil
				}
				body.end(err)
				done <- err
				return
			}
		}
	}()
	if html && z.streams(r.URL) {
		sheets.live = true
		var gone bool
		d, ok, err := z.streamPage(body, r.URL, r.Charset, w, h, dark, sheets, func(d *zeroDoc) {
			finish(d, nil)
			gone = !publish(d, false)
			if gone {
				body.cancel()
			}
		}, func() {
			z.mark(fmt.Sprintf("HTML in (%d KB)", len(body.all())>>10))
			arrived()
		})
		if gone {
			return nil, context.Canceled
		}
		if ok {
			return d, err
		}
		sheets.live = false
	}
	early := time.NewTimer(earlyShow)
	defer early.Stop()
	for {
		select {
		case err := <-done:
			if err != nil {
				return nil, err
			}
			tm.responseEnd, tm.size = time.Now(), len(body.all())
			z.mark(fmt.Sprintf("HTML in (%d KB)", len(body.all())>>10))
			if isPDF(r.ContentType) {
				return finish(z.showPDF(ctx, r.URL, &givenPDF{data: body.all()}, w, h, dark, sheets, func(d *zeroDoc) bool {
					finish(d, nil)
					return publish(d, false)
				}))
			}
			sheets.live = true
			return finish(z.parseWith(ctx, bytes.NewReader(body.all()), r.URL, r.ContentType, r.Charset, w, h, dark, sheets))
		case <-early.C:
			part := body.all()
			if !html || len(part) < 512 {
				early.Reset(earlyShow)
				continue
			}
			if d, err := finish(z.parseWith(ctx, bytes.NewReader(part), r.URL, r.ContentType, r.Charset, w, h, dark, sheets)); err == nil {
				publish(d, false)
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// restyleLate marks d for styling again once its late sheets have come;
// the UI thread does it (it owns the document).
func (z *Zero) restyleLate(d *zeroDoc) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.doc == d {
		d.needs.add(dueLate)
		z.notify()
	}
}

// pending says a sheet is still coming.
func (l *sheetLoader) pending() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.sheets {
		select {
		case <-f.done:
		default:
			return true
		}
	}
	return false
}

// arrived is a loader with the sheets l has fetched, waiting for none.
func (l *sheetLoader) arrived() *sheetLoader {
	n := newSheetLoader(l.ctx, l.fetch, l.ref, 0)
	n.from = l // (an @import only now known of is l's to fetch)
	l.mu.Lock()
	for u, f := range l.sheets {
		n.sheets[u] = f
	}
	l.mu.Unlock()
	return n
}

// ------------------------------------------------------- meta refresh --

// bodiless says whether nothing comes of r's body.
func bodiless(r *Response) bool {
	var b [1]byte
	n, err := io.ReadFull(r.Body, b[:])
	if n == 0 && err == io.EOF {
		return true
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(b[:n]), r.Body), r.Body}
	return false
}
