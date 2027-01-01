package web

import (
	"bufio"
	"cmp"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"

	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// Fetcher gets what pages are made of: the pages, their stylesheets,
// pictures and scripts. NetFetcher gets http, https and file URLs; an app
// may wrap it to serve its own (files copied from a server, say), or to
// refuse some.
type Fetcher interface {
	Fetch(ctx context.Context, r *Request) (*Response, error)
}

// FetcherFunc is a function as a Fetcher.
type FetcherFunc func(ctx context.Context, r *Request) (*Response, error)

func (f FetcherFunc) Fetch(ctx context.Context, r *Request) (*Response, error) { return f(ctx, r) }

// Request is something to fetch.
type Request struct {
	refused error // it isn't to be sent, for this
	URL     *url.URL
	Method  string // "" is GET
	Header  http.Header
	Body    io.Reader
	// Referrer is the page asking for it, if any.
	Referrer *url.URL
	// Anonymous sends no cookies and keeps none it's sent (a script's
	// request to another origin).
	Anonymous bool
	// CacheMode is its cache mode, as Fetch has them: "" (or "default"),
	// "no-store", "reload", "no-cache", "force-cache" or "only-if-cached".
	CacheMode string
	// Dest is what it's for, as Fetch's request destination:
	// "document", "iframe", "image", "script", "style", "font", or
	// "empty" (a script's fetch or XHR, and ""). Mode is its mode:
	// "navigate", "cors", "no-cors" or "same-origin"; "" is navigate for a
	// document or iframe, else no-cors. They give its Accept and
	// Sec-Fetch-* headers.
	Dest, Mode string
	// Initiator is the page that asked for it (Sec-Fetch-Site); nil is
	// Referrer, and with neither the user did (typing an address).
	Initiator *url.URL
	// User says a navigation was the user's doing (a click), as
	// Sec-Fetch-User says.
	User bool
	// Frames are where it's from, for its cookies (SameSite, partitioned
	// ones): for a page's request, that page and the frames it's in,
	// nearest first, the top level last; for a frame's navigation, the
	// pages the frame's in. nil for a top-level navigation, or for a
	// request whose Initiator (or Referrer) is a page at the top level.
	Frames []*url.URL
	// ReferrerPolicy is the policy its Referer (and Origin) is told by:
	// its page's, or its own (an element's referrerpolicy, a fetch's
	// option); "" is the default, strict-origin-when-cross-origin.
	ReferrerPolicy string
	// ColorScheme ("dark", "light"; "" unknown) and ReducedMotion are
	// the user's preferences, for the client hints a site asks for.
	ColorScheme   string
	ReducedMotion bool
	// Redirect is its redirect mode: "manual" or "error" stop at the
	// first redirect, whose own response is the answer; "" (or
	// "follow") follows them.
	Redirect string
	// StopAt, if set, stops at a redirect to a URL it says to (as
	// "manual" does): a navigation's, at one a service worker's to hear
	// of.
	StopAt func(*url.URL) bool
	// refuse, if set, is asked of each redirect: an error ends it there
	// (one that's blocked).
	refuse func(*url.URL) error
	// names are its headers' names as its script wrote them, by Go's;
	// sent, if set, is told how much of its body has gone; opaque: its
	// page has no origin another is the same as (a sandboxed one).
	names  map[string]string
	sent   func(int)
	opaque bool
	// refer is the page it's to say it's from, if not Referrer;
	// unreferred: it's not to say.
	refer      *url.URL
	unreferred bool
	// preflight, if set, asks whether a redirect to another origin may be
	// sent (its URL, method, headers and Origin).
	preflight func(*url.URL, string, http.Header, string) bool
	// creds is its credentials mode, if it's one of its own ("": what its
	// mode has it be); past says it's a navigation back or forward.
	creds string
	past  bool
	// bare: it's a service worker's script's, sent without client hints.
	bare bool
	// page is what its page (the top one it's in) has of client hints; nil
	// for what's asked for by no page's engine, which goes by what the
	// page's origin asked for. view is what the hints say of its window.
	page  *hintPrefs
	asked *hintStore // (what origins asked for, for service workers)
	view  hintView
	// boxed: a sandbox without an origin is its, so it carries none.
	boxed bool
	// restarted are the origins its navigation was begun again for
	// (Critical-CH), once each.
	restarted map[string]bool
	// clearStorage, if set, forgets what an origin has stored
	// (Clear-Site-Data).
	clearStorage func(u *url.URL, above []*url.URL)
	// integrity is what it's to be (an element's integrity): what was
	// preloaded without being held to the same isn't used for it.
	integrity string
	// life, if set, is its page's: gone, the page the engine shows next
	// isn't told of it (a beacon outlives its page).
	life context.Context
	// NoSW says no service worker hears of it: a CORS preflight, or one
	// a worker's own fetcher has had a service worker see already.
	NoSW bool
	// chain carries the headers' state through redirects followed hop by
	// hop (a navigation's, that a service worker may see each of).
	chain *redirectChain
	// Upgrade asks for the connection itself (a WebSocket's handshake):
	// over HTTP/1.1, not redirected, cached or decoded, outside the
	// per-host limit, and with no time limit once it's open. A 101
	// answer's Body is the connection, an io.ReadWriteCloser.
	Upgrade bool
	// by is what asked for it, as its Resource Timing entry says
	// (initiatorType: "css", "xmlhttprequest"; "" goes by Dest, "-" has
	// no entry); blocking that the page isn't shown till it's come; rec
	// its timing, once it's being kept.
	by       string
	blocking bool
	rec      *resource
	net      *netRecord // what devtools are told of it
	preload  bool       // it's a preload: not to be answered by one
	prio     priority
}

// Response is what a fetch got. Close its Body.
type Response struct {
	URL         *url.URL // where it came from, after redirects
	Status      int      // HTTP status; 200 for a file
	ContentType string   // the media type, without parameters
	Charset     string   // the content type's charset, if it gave one
	Header      http.Header
	Body        io.ReadCloser
	Proto       string // the HTTP version it came over ("HTTP/2.0"); "" if by none

	wire       wireHead    // what of its head was about its body as it came
	sent       http.Header // the last hop's request headers (its Referer: document.referrer)
	retryHints bool        // it asked for a hint it needs (Critical-CH) that it didn't get
	fromSW     bool        // a service worker made it (a navigation's: serviceworker.go)
	swNoURL    bool        // one a service worker made has no URL (a relative redirect from it goes nowhere)
	login      *httpLogin  // what it was asked for with
	crossed    bool        // a hop on the way was to another origin than its page's
	swMoved    bool        // one a service worker made had been redirected
	swType     string      // a service worker's answer's type (opaque taints; cors doesn't)
}

// wireHead is what a response's head said that its Header doesn't: how
// long its body was as it was sent, how it was coded, and the words after
// its status (HTTP/1's; nil: not known).
type wireHead struct {
	Length string  `json:",omitempty"`
	Coding string  `json:",omitempty"`
	Reason *string `json:",omitempty"`
}

// statusText is the words that go with r's status, as scripts have them.
func (r *Response) statusText() string {
	if r.wire.Reason != nil {
		return *r.wire.Reason
	}
	return http.StatusText(r.Status)
}

// MaxBody is the most of a response engines read.
const MaxBody = 32 << 20

// NetFetcher fetches http, https and file URLs. Over HTTP it follows
// redirects (ten at most), takes gzip, deflate, brotli and zstd, keeps cookies
// in Cookies and responses in Cache when it has them, and asks a host for
// at most PerHost things at once.
type NetFetcher struct {
	Client    *http.Client // nil: one with a 30s timeout
	UserAgent string       // "" is DefaultUserAgent
	Cookies   *CookieJar   // nil: no cookies
	Cache     *HTTPCache   // nil: nothing kept
	PerHost   int          // 0: 6 (over HTTP/1; a host that speaks HTTP/2 gets h2PerHost)
	Timeline  *Timeline    // nil: no timings kept
	// Languages are the user's, most preferred first (BCP 47: "en-CA"),
	// for Accept-Language, navigator.languages and Intl's default
	// locale; nil: from the environment (DefaultLanguages).
	Languages []string

	// Login asks the user for a name and password a site wants (HTTP's
	// own sign-in, a 401 answer): not ok, they'd rather not. It's called
	// on the request's goroutine, and is to end when the context's done.
	// Logins are those given, and needed for any to be used; nil: the
	// site's answer is shown.
	Login  func(context.Context, LoginAsk) (user, pass string, ok bool)
	Logins *Logins
	// Sites is what's known of the sites' connections: those to be reached
	// securely alone, and bad certificates gone past (nil: nothing's kept).
	Sites *SiteSecurity

	mu    sync.Mutex
	hosts map[string]*hostGate
	hints hintStore
	ua    atomic.Pointer[string] // SetUserAgent's
	net   netQuality
}

// SetUserAgent changes the user agent the fetcher's requests (and the
// pages it loads after) give, while it's in use: "" is UserAgent's.
func (f *NetFetcher) SetUserAgent(ua string) { f.ua.Store(&ua) }

// userAgent is what the fetcher's requests say they are.
func (f *NetFetcher) userAgent() string {
	if p := f.ua.Load(); p != nil && *p != "" {
		return *p
	}
	if f.UserAgent != "" {
		return f.UserAgent
	}
	return ownUserAgent()
}

// NewBrowserFetcher is a NetFetcher that keeps what a browser does
// between runs: cookies in $XDG_DATA_HOME/app/web/cookies.json and
// responses under $XDG_CACHE_HOME/app/web. Nothing is written until a
// page is fetched.
func NewBrowserFetcher(app string) *NetFetcher {
	f := &NetFetcher{}
	if d := dataHome(); d != "" {
		f.Cookies = NewCookieJar(filepath.Join(d, app, "web", "cookies.json"))
	} else {
		f.Cookies = NewCookieJar("")
	}
	if d, err := os.UserCacheDir(); err == nil {
		f.Cache = NewHTTPCache(filepath.Join(d, app, "web"))
	}
	return f
}

func dataHome() string {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".local", "share")
	}
	return ""
}

// DefaultUserAgent is what NetFetcher says it is: Chrome-compatible, as
// other Chromium-like browsers say (Edge, Opera, Vivaldi), with our own
// name at the end. Sites send browsers they don't recognise a stripped
// or legacy page (Google's, whose searches it then takes for a bot's).
// Chrome's version is as Chrome reports it (the major only); bump it
// now and then, or sites will warn of an old browser. The platform is
// the one Chrome reports for the OS, frozen as Chrome freezes it (so it
// agrees with Sec-CH-UA-Platform and navigator.platform).
var DefaultUserAgent = "Mozilla/5.0 (" + uaPlatform() + ") " + chromeCompat + " zeropoint/" + Version

// PlainUserAgent is the user agent without the tokens borrowed from
// Chrome: only our own name, after the Mozilla/5.0 and platform nearly
// every site's sniffing wants. A NetFetcher's UserAgent, for users who'd
// rather sites saw what we are than gave us the pages Chrome gets.
var PlainUserAgent = "Mozilla/5.0 (" + uaPlatform() + ") zeropoint/" + Version

// chromeCompat are the tokens the user agent borrows from Chrome: current
// stable's major version.
const chromeCompat = "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + chromeMajor + ".0.0.0 Safari/537.36"

// chromeMajor is the Chrome version the engine's compatible with: its
// user agent's, and the Chromium brand's (Sec-CH-UA).
const chromeMajor = "159"

// uaPlatform is the user agent's platform, as Chrome reports it for the
// OS (frozen: the same macOS version and CPU on every Mac, x86_64 on
// every Linux).
func uaPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "Macintosh; Intel Mac OS X 10_15_7"
	case "windows":
		return "Windows NT 10.0; Win64; x64"
	}
	return "X11; Linux x86_64"
}

// (no Timeout: a request's given up when it stalls, not for taking long,
// fetchstall.go)
var defaultClient = &http.Client{CheckRedirect: checkRedirect, Transport: browserTransports}

// browserTransports is the default transport: Go's (goTransport), or,
// with ChromeConnections (ZEROPOINT_TLS=chrome, to begin with), one whose
// connections are Chrome-shaped (chrometls.go).
var browserTransports = &switchTransport{}

func init() { browserTransports.chrome.Store(chromeTLSWanted()) }

// SetChromeConnections says whether new connections are Chrome-shaped
// (its TLS handshake and HTTP/2 settings), as servers that tell browsers
// apart by them expect; else Go's. Connections made the other way go
// once they're idle.
func SetChromeConnections(on bool) {
	if browserTransports.chrome.Swap(on) != on {
		browserTransports.closeIdle()
	}
}

// ChromeConnections says whether new connections are Chrome-shaped.
func ChromeConnections() bool { return browserTransports.chrome.Load() }

// switchTransport sends a request by Go's transport or Chrome's, made
// when first wanted.
type switchTransport struct {
	chrome atomic.Bool
	as     *switchTransport // whose chrome it goes by (nil: its own)
	mu     sync.Mutex
	gt, ct http.RoundTripper
}

func (s *switchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	by := s
	if s.as != nil {
		by = s.as
	}
	s.mu.Lock()
	var t http.RoundTripper
	if by.chrome.Load() {
		if s.ct == nil {
			s.ct = newChromeTransport(nil)
		}
		t = s.ct
	} else {
		if s.gt == nil {
			s.gt = goTransport(nil)
		}
		t = s.gt
	}
	s.mu.Unlock()
	if x := transportFor(req); x != nil {
		t = x
	}
	resp, err := t.RoundTrip(chromeCase(req))
	if err == nil {
		if err = readAsChrome(req, resp); err != nil {
			resp.Body.Close()
			return nil, err
		}
	}
	return resp, err
}

// chromeCase is req with its client hints' names in lowercase, as
// Chrome sends them over HTTP/1.1 too (sec-ch-ua, not Sec-Ch-Ua, which
// Go makes of them; HTTP/2 has every name in lowercase). The request
// itself keeps its names, which the fetcher reads.
func chromeCase(req *http.Request) *http.Request {
	var h http.Header
	names, _ := req.Context().Value(namesKey{}).(map[string]string)
	for k, v := range req.Header {
		if as := names[k]; as != "" {
			if h == nil {
				h = req.Header.Clone()
			}
			delete(h, k)
			h[as] = v
		} else if strings.HasPrefix(k, "Sec-Ch-") {
			if h == nil {
				h = req.Header.Clone()
			}
			delete(h, k)
			h[strings.ToLower(k)] = v
		}
	}
	if h == nil {
		return req
	}
	r := *req
	r.Header = h
	return &r
}

func (s *switchTransport) CloseIdleConnections() { s.closeIdle() }

func (s *switchTransport) closeIdle() {
	s.mu.Lock()
	ts := []http.RoundTripper{s.gt, s.ct}
	s.mu.Unlock()
	for _, t := range ts {
		if c, ok := t.(interface{ CloseIdleConnections() }); ok {
			c.CloseIdleConnections()
		}
	}
}

// goTransport is Go's transport (HTTP/2, proxies from the environment)
// with TLS sessions kept, so connections to a server resume their
// sessions as browsers' do. roots are the certificates trusted (nil: the
// system's).
func goTransport(roots *x509.CertPool) http.RoundTripper { return goTransportBy(roots, checkCert) }

// goTransportBy is goTransport with certificates checked by check.
func goTransportBy(roots *x509.CertPool, check certCheck) http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{RootCAs: roots, ClientSessionCache: tls.NewLRUClientSessionCache(512)}
	direct := t.TLSClientConfig.Clone()
	direct.NextProtos = []string{"h2", "http/1.1"}
	t.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) { // (not through proxies)
		c, err := dialTLS(ctx, network, addr, direct, check)
		if err != nil {
			return nil, err
		}
		return tidied(c), nil
	}
	tidyPlain(t)
	healthy(t)
	return t
}

// healthy sets t up for networks that drop connections without a word
// (phones', hotels'): an HTTP/2 connection that's been quiet a while is
// pinged, and given up if it doesn't answer, rather than requests waiting
// on it; TLS handshakes may be slow.
func healthy(t *http.Transport) {
	keepIdle(t)
	t.TLSHandshakeTimeout = 30 * time.Second
	if t.HTTP2 == nil {
		t.HTTP2 = &http.HTTP2Config{}
	}
	t.HTTP2.SendPingTimeout = 15 * time.Second
	t.HTTP2.PingTimeout = 15 * time.Second
}

// keepIdle has t keep as many connections to a host open as it makes:
// Go's two would have it make the others again for each burst of
// requests.
func keepIdle(t *http.Transport) {
	t.MaxIdleConns, t.MaxIdleConnsPerHost = 256, h1PerHost
}

// tidyPlain has t's plain connections' answers put right.
func tidyPlain(t *http.Transport) {
	dial := t.DialContext
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return tidied(c), nil
	}
}

// checkRedirect stops after ten redirects, as browsers about do.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 20 { // (as many as Fetch has it)
		return errors.New("too many redirects")
	}
	return nil
}

// h2PerHost is how many requests go to a host at once once it's
// answered over HTTP/2, which takes them all on one connection (Chrome
// sends as many as the server allows, mostly 100; Go's transport keeps to
// the server's limit, opening another connection past it).
const h2PerHost = 128

// h1PerHost is how many go to it at once otherwise, a connection each
// (as in browsers).
const h1PerHost = 6

// localRefused says whether u is a file of this computer's that a page from
// the web asks for: it can't have one, nor go to it.
func localRefused(u, by *url.URL) bool {
	if u == nil || by == nil || u.Scheme != "file" {
		return false
	}
	switch by.Scheme {
	case "http", "https", "blob", "data":
		return true
	}
	return false
}

// Fetch gets r.URL.
func (f *NetFetcher) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if localRefused(r.URL, r.Referrer) || localRefused(r.URL, r.Initiator) {
		return nil, fmt.Errorf("Not allowed to load local resource: %s", r.URL)
	}
	if f.Sites != nil {
		ctx = context.WithValue(ctx, sitesKey{}, f.Sites)
		if u := f.Sites.upgraded(r.URL); u != nil {
			at := *r
			at.URL = u
			r = &at
		}
	}
	body := r.again()
	resp, err := f.fetchOnce(ctx, r)
	// (failed of the network: again, if it's safe to)
	safe := r.Body == nil && !r.Upgrade && (r.Method == "" || r.Method == http.MethodGet || r.Method == http.MethodHead)
	wait := retryWait
	for try := 0; safe && try < fetchRetries && retryable(ctx, err) && (r.Dest == "document" || !unreached(err)); try++ {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, err
		}
		wait *= 2
		resp, err = f.fetchOnce(ctx, r)
	}
	if err == nil && resp.Status == http.StatusUnauthorized {
		if resp, err = f.loggedIn(ctx, r, body, resp); err != nil {
			return nil, err
		}
	}
	if err == nil && safe && watchesStalls(r) && resp.Status == http.StatusOK {
		resp.Body = newResumeBody(ctx, resp, func(h http.Header) (*Response, error) {
			rr := *r
			rr.Header = r.Header.Clone()
			if rr.Header == nil {
				rr.Header = http.Header{}
			}
			for k, v := range h {
				rr.Header[k] = v
			}
			return f.fetchOnce(ctx, &rr)
		})
	}
	for err == nil && resp.retryHints && !r.restarted[origin(resp.URL)] && r.Body == nil && (r.Method == "" || r.Method == http.MethodGet || r.Method == http.MethodHead) {
		// Critical-CH: once more, with the hints it's just asked for
		resp.Body.Close()
		if r.restarted == nil {
			r.restarted = map[string]bool{}
		}
		r.restarted[origin(resp.URL)] = true
		resp, err = f.fetchOnce(ctx, r)
	}
	if err == nil {
		if cerr := corpCheck(r, resp.URL, resp.Header); cerr != nil {
			resp.Body.Close()
			return nil, cerr
		}
	}
	return resp, err
}

func (f *NetFetcher) fetchOnce(ctx context.Context, r *Request) (*Response, error) {
	switch r.URL.Scheme {
	case "file":
		return fetchFile(r.URL)
	case "http", "https":
	default:
		return nil, fmt.Errorf("can't fetch %s: URLs", r.URL.Scheme)
	}
	method := r.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, wurl.Tidy(r.URL).String(), r.Body)
	if err != nil {
		return nil, err
	}
	for k, v := range r.Header {
		req.Header[k] = v
	}
	if r.sent != nil && req.Body != nil {
		tellSent(req, r.sent)
	}
	if len(r.names) > 0 {
		req = req.WithContext(context.WithValue(ctx, namesKey{}, r.names))
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", f.userAgent())
	}
	r.view.rtt, r.view.kbps = f.NetQuality()
	hs := newHeaderState(r, func(u *url.URL) http.Header { return f.hints.hintsFor(r, u) })
	hs.first(req.Header, acceptLanguage(f.languages()))
	hs.save()
	if r.Upgrade {
		return f.upgrade(req, r)
	}
	key := cacheKey(r)
	tl := f.Timeline
	var rt *RequestTiming
	if tl != nil {
		rt = &RequestTiming{URL: r.URL.String(), Dest: r.Dest, Start: time.Now()}
		tl.request(rt)
	}
	failed := func(err error) error {
		tl.update(func() { rt.Err, rt.End = err.Error(), time.Now() })
		return err
	}
	var cached *cacheEntry
	cacheMode, asked := requestCacheMode(r, req), req.Header.Clone()
	if f.Cache != nil && cacheMode != "no-store" && cacheMode != "reload" {
		if cached = f.Cache.get(key); cached != nil && !cached.suits(asked) {
			cached = nil
		}
		if cached == nil && cacheMode == "only-if-cached" {
			return nil, failed(errors.New("not in the cache"))
		}
		if cached != nil {
			if cacheMode == "force-cache" || cacheMode == "only-if-cached" ||
				cacheMode != "no-cache" && cached.fresh(f.Cache.now()) {
				tl.update(func() {
					rt.Cached, rt.Status, rt.Bytes, rt.End = true, cached.Status, int64(len(cached.body)), time.Now()
				})
				if r.rec != nil {
					r.rec.cached = true
				}
				r.net.cached()
				return cached.response(&Response{URL: r.URL}), nil
			}
			if et := cached.Header.Get("ETag"); et != "" {
				req.Header.Set("If-None-Match", et)
			}
			if lm := cached.Header.Get("Last-Modified"); lm != "" {
				req.Header.Set("If-Modified-Since", lm)
			}
		}
	}
	c := f.Client
	if c == nil {
		c = defaultClient
	}
	var rj *requestJar
	{
		cc := *c
		if f.Cookies != nil && !r.Anonymous {
			rj = f.Cookies.requestCookies(r, method)
			withCookies(&cc, rj)
		}
		check := cc.CheckRedirect
		if check == nil {
			check = checkRedirect
		}
		cc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			req.URL = wurl.Tidy(req.URL) // (a Location with spaces in it, say)
			if len(via) > 0 && req.Response != nil {
				f.Sites.heard(via[len(via)-1].URL, req.Response.Header)
				f.hints.learnHints(r, via[len(via)-1].URL, req.Response.Header, via[len(via)-1].Header)
				f.clears(r, rj, via[len(via)-1].URL, req.Response.Header)
			}
			if u := f.Sites.upgraded(req.URL); u != nil {
				req.URL = u
			}
			if r.Redirect == "manual" || r.Redirect == "error" || r.StopAt != nil && r.StopAt(req.URL) {
				return http.ErrUseLastResponse
			}
			if r.refuse != nil {
				if err := r.refuse(req.URL); err != nil {
					return err
				}
			}
			if err := check(req, via); err != nil {
				return err
			}
			if rj != nil {
				rj.redirected(req)
			}
			if r.rec != nil {
				r.rec.redirect(req, via)
			}
			r.net.redirected(req, via)
			if len(via) > 0 && req.Response != nil {
				if err := corpCheck(r, via[len(via)-1].URL, req.Response.Header); err != nil {
					return err
				}
			}
			hs.redirect(req, via)
			hs.save()
			return corsRedirect(r, req, via)
		}
		c = &cc
	}
	c, logins := f.withLogins(c, r)
	host := canonicalHost(r.URL.Host)
	release, err := f.slot(ctx, host, r.urgency())
	if err != nil {
		return nil, failed(err)
	}
	// The TLS handshake says whether the host speaks HTTP/2 (ALPN), before
	// its first answer: those waiting for a turn may go then. (The first
	// connection only: a redirect's is another host's.)
	first, at := true, ""
	// When the request went and its answer began: an HTTP round trip, for
	// the network's quality (navigator.connection).
	var wrote, firstByte time.Time
	sampled := sampledHost(r.URL.Hostname())
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GetConn: func(addr string) { at = addr },
		WroteRequest: func(httptrace.WroteRequestInfo) {
			if wrote.IsZero() {
				wrote = time.Now()
			}
		},
		GotFirstResponseByte: func() {
			if firstByte.IsZero() {
				firstByte = time.Now()
				if sampled && !wrote.IsZero() {
					f.net.rtt(firstByte.Sub(wrote))
				}
			}
		},
		GotConn: func(info httptrace.GotConnInfo) {
			if c, ok := info.Conn.(interface{ expectHead() }); ok {
				c.expectHead()
			}
			if tc, ok := info.Conn.(interface{ ConnectionState() tls.ConnectionState }); ok && f.Sites != nil {
				f.Sites.connected(at, tc.ConnectionState())
			}
			if !first {
				return
			}
			first = false
			if tc, ok := info.Conn.(interface{ ConnectionState() tls.ConnectionState }); ok && tc.ConnectionState().NegotiatedProtocol == "h2" {
				f.spokeH2(host)
			}
		},
	}))
	if r.rec != nil {
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), r.rec.trace()))
	}
	if r.net != nil {
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), r.net.t.trace()))
	}
	sent := time.Now()
	if tl != nil {
		tl.update(func() { rt.Slot = sent })
		inner := release
		release = func() {
			inner()
			tl.update(func() {
				if rt.End.IsZero() {
					rt.End = time.Now()
				}
			})
		}
	}
	var stall *stallWatch
	if watchesStalls(r) {
		stall = newStallWatch(req.Context())
		req = req.WithContext(stall.ctx)
	}
	resp, err := c.Do(req)
	if err != nil {
		release()
		if stall != nil {
			err = stall.err(err)
			stall.done()
		}
		return nil, failed(err)
	}
	if stall != nil {
		stall.alive() // (the answer's begun)
		resp.Body = &stallBody{ReadCloser: resp.Body, w: stall}
	}
	tl.update(func() { rt.Head, rt.Proto, rt.Status = time.Now(), resp.Proto, resp.StatusCode })
	if f.Cache != nil && method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions && resp.StatusCode < 400 {
		// It's changed what's there, likely, and where it says.
		f.Cache.drop(key)
		for _, k := range []string{"Location", "Content-Location"} {
			if u, err := r.URL.Parse(resp.Header.Get(k)); err == nil && resp.Header.Get(k) != "" && origin(u) == origin(r.URL) {
				at := *r
				at.URL = u
				f.Cache.drop(cacheKey(&at))
			}
		}
	}
	if resp.ProtoMajor == 2 && canonicalHost(resp.Request.URL.Host) == host {
		f.spokeH2(host)
	}
	out := &Response{URL: resp.Request.URL, Status: resp.StatusCode, Header: resp.Header, Proto: resp.Proto, sent: resp.Request.Header}
	for q := resp.Request; q != nil && r.Referrer != nil && !out.crossed; {
		out.crossed = !sameOrigin(q.URL, r.Referrer)
		if q.Response == nil {
			break
		}
		q = q.Response.Request
	}
	if logins != nil {
		out.login = logins.sent
	}
	r.net.head(resp.Request.Header, resp.Header)
	f.Sites.heard(resp.Request.URL, resp.Header)
	// (what it asks for and clears both, it's not sent)
	out.retryHints = f.hints.learnHints(r, resp.Request.URL, resp.Header, resp.Request.Header)
	f.clears(r, rj, resp.Request.URL, resp.Header)
	if resp.StatusCode == http.StatusNotModified && cached != nil {
		r.net.cached()
		resp.Body.Close()
		release()
		// Still good: what came is the head to keep now.
		if r.rec != nil {
			r.rec.validated = true
		}
		now := *cached
		now.Header = cached.Header.Clone()
		for k, v := range resp.Header {
			if k != "Content-Length" && k != "Content-Encoding" {
				now.Header[k] = v
			}
		}
		now.Stored, now.Request = time.Now(), sent
		cached = &now
		f.Cache.touch(cached)
		return cached.response(out), nil
	}
	if sampled && !firstByte.IsZero() {
		resp.Body = &throughputReader{ReadCloser: resp.Body, from: firstByte, q: &f.net}
	}
	if r.rec != nil {
		r.rec.coding = strings.ToLower(strings.Join(resp.Header.Values("Content-Encoding"), ","))
		resp.Body = &wireBody{ReadCloser: resp.Body, r: r.rec}
	}
	if r.net != nil {
		resp.Body = &wireBody{ReadCloser: resp.Body, r: &r.net.t}
	}
	body := decoded(resp)
	if tl != nil {
		body = &countingReader{r: body, add: func(n int) { tl.update(func() { rt.Bytes += int64(n) }) }}
	}
	_, reason, _ := strings.Cut(resp.Status, " ")
	if resp.ProtoMajor > 1 {
		reason = ""
	}
	out.wire = wireHead{resp.Header.Get("Content-Length"), strings.Join(resp.Header.Values("Content-Encoding"), ", "), &reason}
	out.Header.Del("Content-Encoding")
	out.Header.Del("Content-Length")
	out.ContentType, out.Charset = headerType(resp.Header)
	if cached != nil {
		f.Cache.drop(key) // changed (kept again below, if it's to be)
	}
	_, _, clearsCache, _ := clearing(resp.Header)
	if f.Cache != nil && !clearsCache && cacheMode != "no-store" && storable(req, resp.StatusCode, resp.Header) && resp.ContentLength <= f.Cache.entryMax() &&
		resp.Request.URL.String() == r.URL.String() {
		// Kept as it's read, if it all is.
		c, head, vary := f.Cache, out.Header.Clone(), varied(asked, resp.Header)
		body = &cacheTee{r: body, max: c.entryMax(), store: func(b []byte) {
			c.put(&cacheEntry{URL: key, Status: resp.StatusCode, Header: head, Stored: time.Now(), Request: sent, Vary: vary, Wire: out.wire, body: b})
		}}
	}
	out.Body = &releaser{ReadCloser: readCloser{body, resp.Body}, release: release}
	return out, nil
}

// requestCacheMode is how a request, sent as req, is to use the cache
// (Request.CacheMode).
func requestCacheMode(r *Request, req *http.Request) string {
	h := req.Header
	if req.Method != http.MethodGet || h.Get("Authorization") != "" {
		return "no-store"
	}
	// (a part of a response, or a page asking what's changed itself)
	for _, k := range []string{"Range", "If-None-Match", "If-Modified-Since", "If-Match", "If-Unmodified-Since", "If-Range"} {
		if h.Get(k) != "" {
			return "no-store"
		}
	}
	if r.CacheMode == "" || r.CacheMode == "default" {
		// (a page's own headers mean what Chrome takes them to)
		switch {
		case h.Get("Cache-Control") == "no-cache", h.Get("Pragma") == "no-cache":
			return "reload"
		case h.Get("Cache-Control") == "max-age=0":
			return "no-cache"
		}
	}
	return r.CacheMode
}

// upgrade sends a request for the connection (Request.Upgrade).
func (f *NetFetcher) upgrade(req *http.Request, r *Request) (*Response, error) {
	c := f.Client
	if c == nil {
		c = defaultClient
	}
	cc := *c
	cc.Timeout = 0 // the socket lives as long as it's wanted
	cc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if f.Cookies != nil && !r.Anonymous {
		withCookies(&cc, f.Cookies.requestCookies(r, http.MethodGet))
	}
	lc, _ := f.withLogins(&cc, r)
	req.Header.Del("Accept-Encoding") // a handshake has no body to encode
	resp, err := lc.Do(req)
	if err != nil {
		return nil, err
	}
	return &Response{URL: resp.Request.URL, Status: resp.StatusCode, Header: resp.Header, Body: resp.Body}, nil
}

// decoded is resp's body with its Content-Encoding undone (as it is, if
// that names what we don't know).
func decoded(resp *http.Response) io.Reader {
	var body io.Reader = resp.Body
	codings := strings.Split(strings.Join(resp.Header.Values("Content-Encoding"), ","), ",")
	for i := len(codings) - 1; i >= 0; i-- { // (the last done first)
		r, ok := uncoded(codings[i], body)
		if !ok {
			if c := strings.ToLower(strings.TrimSpace(codings[i])); c == "" || c == "identity" {
				continue
			}
			return resp.Body
		}
		body = r
	}
	return body
}

// decoders are the content codings' own.
var decoders = map[string]func(*bufio.Reader) (io.Reader, error){
	"gzip": ungzip, "x-gzip": ungzip,
	"deflate": func(br *bufio.Reader) (io.Reader, error) {
		// zlib, as servers mostly send it, or raw deflate.
		if h, err := br.Peek(2); err == nil && h[0]&0x0f == 8 && (uint16(h[0])<<8|uint16(h[1]))%31 == 0 {
			return zlib.NewReader(br)
		}
		return flate.NewReader(br), nil
	},
	"br": func(br *bufio.Reader) (io.Reader, error) { return brotli.NewReader(br), nil },
	"zstd": func(br *bufio.Reader) (io.Reader, error) {
		// (a window of 8MB at most, as RFC 9659 has HTTP's)
		d, err := zstd.NewReader(br, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(8<<20))
		if err != nil {
			return nil, err
		}
		return d.IOReadCloser(), nil
	},
}

func ungzip(br *bufio.Reader) (io.Reader, error) {
	z, err := gzip.NewReader(br)
	if err != nil {
		return nil, err
	}
	z.Multistream(false) // (what's after it is nothing)
	return z, nil
}

// readCloser reads one thing and closes another.
type readCloser struct {
	io.Reader
	c io.Closer
}

func (r readCloser) Close() error {
	if c, ok := r.Reader.(io.Closer); ok {
		c.Close() // (a decoder: zstd's has goroutines to stop)
	}
	return r.c.Close()
}

// releaser gives the host's turn back when the body is closed.
type releaser struct {
	io.ReadCloser
	release func()
}

// countingReader tells add how much it read.
type countingReader struct {
	r   io.Reader
	add func(int)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.add(n)
	}
	return n, err
}

func (r *releaser) Close() error {
	err := r.ReadCloser.Close()
	r.release()
	return err
}

func fetchFile(u *url.URL) (*Response, error) {
	p := u.Path
	if p == "" {
		p = u.Opaque
	}
	p = filepath.FromSlash(p)
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		idx := filepath.Join(p, "index.html")
		if _, err := os.Stat(idx); err != nil {
			return nil, errors.New("a folder")
		}
		p = idx
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	ct := mime.TypeByExtension(filepath.Ext(p))
	if ct == "" {
		ct = "application/octet-stream"
	}
	out := &Response{URL: u, Status: http.StatusOK, Header: http.Header{}, Body: f}
	out.ContentType, out.Charset = mediaType(ct)
	return out, nil
}

// mediaType splits a Content-Type into its media type and charset.
func mediaType(ct string) (string, string) {
	if t, _, _ := strings.Cut(ct, ";"); !strings.Contains(t, "/") || strings.TrimSpace(t) == "*/*" {
		return "", "" // (says nothing: what it is, is looked for)
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		// (as browsers read it: a charset such as iso_8859-2:1987, which
		// isn't a MIME token, is still the charset)
		parts := strings.Split(ct, ";")
		cs := ""
		for _, p := range parts[1:] {
			if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(strings.TrimSpace(k), "charset") {
				cs = strings.ToLower(strings.Trim(strings.TrimSpace(v), `"`))
				break
			}
		}
		return strings.ToLower(strings.TrimSpace(parts[0])), cs
	}
	return mt, strings.ToLower(params["charset"])
}

// ParseLocation is what a user typed as an address: a URL, or a path
// (relative to the working directory) as a file URL; a bare host gets
// https.
func ParseLocation(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("no address")
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "~/") {
		return fileURL(s)
	}
	if u, err := parseLink(s); err == nil && u.Scheme != "" && (u.Host != "" || u.Scheme == "file" || u.Opaque != "") {
		return u, nil
	}
	if _, err := os.Stat(s); err == nil {
		return fileURL(s)
	}
	return url.Parse("https://" + s)
}

func fileURL(p string) (*url.URL, error) {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		p = filepath.Join(home, p[2:])
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil, err
	}
	return &url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}, nil
}

// corsRedirect sets the Origin a CORS request's redirect to req sends:
// its page's where req goes to another origin, and "null" once a hop
// from an origin not the page's went elsewhere (Fetch's tainted origin).
//
// A redirect from another origin has to allow the page itself, as an
// answer does: an error if it doesn't.
func corsRedirect(r *Request, req *http.Request, via []*http.Request) error {
	if r.Mode != "cors" || r.Referrer == nil || len(via) == 0 {
		return nil
	}
	crossed := r.opaque || slices.ContainsFunc(via, func(v *http.Request) bool { return !sameOrigin(v.URL, r.Referrer) })
	if crossed && req.Response != nil {
		// (begun at its own origin, it may be one without cookies elsewhere:
		// then only the answer's check is as strict)
		creds := !r.Anonymous && (r.opaque || !sameOrigin(via[0].URL, r.Referrer))
		from := via[len(via)-1].Header.Get("Origin")
		if from == "" {
			from = origin(r.Referrer)
		}
		if r.opaque {
			from = "null"
		}
		if !corsAllowed(req.Response.Header, from, creds) {
			return errors.New("the server didn't allow it to be redirected: CORS")
		}
	}

	page, prev, next := origin(r.Referrer), origin(via[len(via)-1].URL), origin(req.URL)
	switch {
	case via[len(via)-1].Header.Get("Origin") == "null":
		req.Header.Set("Origin", "null")
	case next != prev && prev != page:
		req.Header.Set("Origin", "null")
	case next != page:
		req.Header.Set("Origin", page)
	}
	if next != page || crossed {
		if req.URL.User != nil {
			return errors.New("a redirect to another origin, with a login in its address: CORS")
		}
		if from := cmp.Or(req.Header.Get("Origin"), page); r.preflight != nil && !r.preflight(req.URL, req.Method, req.Header, from) {
			return errors.New("the server didn't allow it to be redirected to: CORS")
		}
	}
	return nil
}
