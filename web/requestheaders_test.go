package web

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// headerSites is a TLS server answering for any host, keeping the
// headers each host and path was last asked with, and a NetFetcher
// that reaches it.
func headerSites(t *testing.T) (f *NetFetcher, do func(r *Request) *Response, seen func(hostPath string) http.Header, hits func(string) int) {
	t.Helper()
	var mu sync.Mutex
	got := map[string]http.Header{}
	count := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got[r.Host+r.URL.Path] = r.Header.Clone()
		count[r.Host+r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/redir":
			if p := r.URL.Query().Get("policy"); p != "" {
				w.Header().Set("Referrer-Policy", p)
			}
			code := http.StatusFound
			switch r.URL.Query().Get("c") {
			case "303":
				code = http.StatusSeeOther
			case "307":
				code = http.StatusTemporaryRedirect
			}
			http.Redirect(w, r, r.URL.Query().Get("to"), code)
			return
		case "/ach":
			w.Header().Set("Accept-CH", "Sec-CH-UA-Arch, Sec-CH-Prefers-Color-Scheme, Sec-CH-UA-Full-Version-List")
			w.Header().Set("Permissions-Policy", `ch-ua-arch=(self "https://cdn.test"), geolocation=()`)
		case "/crit":
			w.Header().Set("Accept-CH", "Sec-CH-UA-Bitness")
			w.Header().Set("Critical-CH", "Sec-CH-UA-Bitness")
		}
		io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.InsecureSkipVerify = true
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	f = &NetFetcher{Client: &http.Client{Transport: tr}, Cookies: NewCookieJar("")}
	do = func(r *Request) *Response {
		t.Helper()
		resp, err := f.Fetch(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp
	}
	seen = func(k string) http.Header {
		mu.Lock()
		defer mu.Unlock()
		return got[k]
	}
	hits = func(k string) int {
		mu.Lock()
		defer mu.Unlock()
		return count[k]
	}
	return
}

func q(s string) string { return url.QueryEscape(s) }

// Chromium's GREASE brand, from the major version: Edge 151's is
// "Not=A?Brand";v="99". Our brands are Chrome 159's list (recorded:
// "Google Chrome";v="159", "Not/A)Brand";v="8", "Chromium";v="159") with
// zeropoint's in Google Chrome's place, as Ladybird's are Chrome 153's.
func TestGreaseBrand(t *testing.T) {
	if g := greaseBrand(151); g.Brand != "Not=A?Brand" || g.Version != "99" {
		t.Errorf("151: %+v", g)
	}
	if g := greaseBrand(153); g.Brand != "Not_A Brand" || g.Version != "8" {
		t.Errorf("153 (Ladybird's): %+v", g)
	}
	if got := secCHUA(); got != `"zeropoint";v="`+strconv.Itoa(majorVersion())+`", "Not/A)Brand";v="8", "Chromium";v="159"` {
		t.Errorf("Sec-CH-UA: %s", got)
	}
	if got := formatBrands(uaBrands(true)); got != `"zeropoint";v="`+Version+`", "Not/A)Brand";v="8.0.0.0", "Chromium";v="159.0.0.0"` {
		t.Errorf("full version list: %s", got)
	}
	if !strings.HasSuffix(DefaultUserAgent, " zeropoint/"+Version) {
		t.Errorf("UA: %s", DefaultUserAgent)
	}
}

// The Referer each policy gives.
func TestReferrerPolicies(t *testing.T) {
	from := mustURL("https://a.test/page?q=1#frag")
	same, cross, down := mustURL("https://a.test/x"), mustURL("https://b.test/x"), mustURL("http://b.test/x")
	full, orig := "https://a.test/page?q=1", "https://a.test/"
	for _, c := range []struct {
		policy            string
		same, cross, down string
	}{
		{"", full, orig, ""},
		{"strict-origin-when-cross-origin", full, orig, ""},
		{"no-referrer", "", "", ""},
		{"unsafe-url", full, full, full},
		{"origin", orig, orig, orig},
		{"strict-origin", orig, orig, ""},
		{"same-origin", full, "", ""},
		{"origin-when-cross-origin", full, orig, orig},
		{"no-referrer-when-downgrade", full, full, ""},
	} {
		if g := [3]string{referrerFor(from, same, c.policy), referrerFor(from, cross, c.policy), referrerFor(from, down, c.policy)}; g != [3]string{c.same, c.cross, c.down} {
			t.Errorf("%q: %q", c.policy, g)
		}
	}
	if p := parseReferrerPolicy([]string{"no-referrer, bogus", "origin, unknown"}); p != "origin" {
		t.Errorf("parsed %q", p)
	}
}

// Headers are set again at each hop of a redirect: Sec-Fetch-Site is
// the least related of the hops', the Referer is the page's (not the
// last hop's, as Go's client would have it), by the policy a redirect
// may change; Origin goes with POSTs, is null once a redirect's crossed
// origins, and leaves (with the body's headers) when a 303 makes it a
// GET.
func TestRequestHeadersByHop(t *testing.T) {
	_, do, seen, _ := headerSites(t)
	a, b := "https://a.test", "https://b.test"
	// typed by the user, redirected through b.test: no Referer, Sec-Fetch-Site none
	do(&Request{URL: mustURL(a + "/redir?to=" + q(b+"/end1")), Dest: "document"})
	if h := seen("b.test/end1"); h.Get("Referer") != "" || h.Get("Sec-Fetch-Site") != "none" {
		t.Errorf("a typed address, redirected: Referer %q, Sec-Fetch-Site %q", h.Get("Referer"), h.Get("Sec-Fetch-Site"))
	}
	// a.test's page, by way of b.test back to a.test: cross-site
	do(&Request{URL: mustURL(a + "/redir?to=" + q(b+"/redir?to="+q(a+"/end2"))), Referrer: mustURL(a + "/page?x"), Dest: "image"})
	if h := seen("a.test/end2"); h.Get("Sec-Fetch-Site") != "cross-site" || h.Get("Referer") != a+"/page?x" {
		t.Errorf("a.test → b.test → a.test: Sec-Fetch-Site %q, Referer %q", h.Get("Sec-Fetch-Site"), h.Get("Referer"))
	}
	// a redirect's Referrer-Policy holds for the hops after it
	do(&Request{URL: mustURL(a + "/redir?policy=no-referrer&to=" + q(a+"/end3")), Referrer: mustURL(a + "/page"), Dest: "image"})
	if h := seen("a.test/end3"); h.Get("Referer") != "" {
		t.Errorf("after Referrer-Policy: no-referrer: Referer %q", h.Get("Referer"))
	}
	// a form POST, same origin: Origin
	do(&Request{URL: mustURL(a + "/post1"), Method: "POST", Referrer: mustURL(a + "/form"), Dest: "document",
		Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}})
	if h := seen("a.test/post1"); h.Get("Origin") != a {
		t.Errorf("a same-origin POST: Origin %q", h.Get("Origin"))
	}
	// a GET: none
	do(&Request{URL: mustURL(a + "/get1"), Referrer: mustURL(a + "/form"), Dest: "document"})
	if h := seen("a.test/get1"); h.Get("Origin") != "" {
		t.Errorf("a GET: Origin %q", h.Get("Origin"))
	}
	// a POST 307'd through b.test back to a.test: tainted, null
	do(&Request{URL: mustURL(a + "/redir?c=307&to=" + q(b+"/redir?c=307&to="+q(a+"/post2"))), Method: "POST",
		Referrer: mustURL(a + "/form"), Dest: "document"})
	if h := seen("a.test/post2"); h.Get("Origin") != "null" {
		t.Errorf("a POST through b.test: Origin %q", h.Get("Origin"))
	}
	// a POST answered 303: the GET after has no Origin, nor Content-Type
	do(&Request{URL: mustURL(a + "/redir?c=303&to=" + q(a+"/after303")), Method: "POST", Referrer: mustURL(a + "/form"), Dest: "document",
		Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}})
	if h := seen("a.test/after303"); h.Get("Origin") != "" || h.Get("Content-Type") != "" {
		t.Errorf("after a 303: Origin %q, Content-Type %q", h.Get("Origin"), h.Get("Content-Type"))
	}
	// a page's own policy: no-referrer's POST has Origin null
	do(&Request{URL: mustURL(a + "/post3"), Method: "POST", Referrer: mustURL(a + "/form"), ReferrerPolicy: "no-referrer", Dest: "document"})
	if h := seen("a.test/post3"); h.Get("Origin") != "null" || h.Get("Referer") != "" {
		t.Errorf("no-referrer POST: Origin %q, Referer %q", h.Get("Origin"), h.Get("Referer"))
	}
}

// Client hints beyond the defaults go only where they're asked for: a
// site's Accept-CH has its pages' requests carry them, to its own
// origin, and to others only as its Permissions-Policy passes them on.
// A Critical-CH hint not sent has the page asked for again, with it.
func TestClientHints(t *testing.T) {
	f, do, seen, hits := headerSites(t)
	a := "https://a.test"
	do(&Request{URL: mustURL(a + "/first"), Dest: "document"})
	if h := seen("a.test/first"); h.Get("Sec-CH-UA-Arch") != "" || h.Get("Sec-CH-UA") == "" {
		t.Errorf("before asking: arch %q, ua %q", h.Get("Sec-CH-UA-Arch"), h.Get("Sec-CH-UA"))
	}
	do(&Request{URL: mustURL(a + "/ach"), Dest: "document", ColorScheme: "dark"})
	do(&Request{URL: mustURL(a + "/page"), Dest: "document", ColorScheme: "dark"})
	h := seen("a.test/page")
	if h.Get("Sec-CH-UA-Arch") == "" || h.Get("Sec-CH-Prefers-Color-Scheme") != "dark" ||
		!strings.Contains(h.Get("Sec-CH-UA-Full-Version-List"), `"zeropoint";v="`+Version+`"`) {
		t.Errorf("after Accept-CH: %v", h)
	}
	page := mustURL(a + "/page")
	prefs := f.hints.pagePrefs(page, http.Header{"Permissions-Policy": {`ch-ua-arch=(self "https://cdn.test"), geolocation=()`}})
	do(&Request{URL: mustURL("https://cdn.test/lib.js"), Referrer: page, Dest: "script", ColorScheme: "dark", page: prefs})
	if h := seen("cdn.test/lib.js"); h.Get("Sec-CH-UA-Arch") == "" || h.Get("Sec-CH-Prefers-Color-Scheme") != "" {
		t.Errorf("to cdn.test (arch delegated, not the scheme): %v", h)
	}
	do(&Request{URL: mustURL("https://other.test/x.js"), Referrer: page, Dest: "script", page: prefs})
	if h := seen("other.test/x.js"); h.Get("Sec-CH-UA-Arch") != "" {
		t.Errorf("to other.test: arch %q", h.Get("Sec-CH-UA-Arch"))
	}
	// Critical-CH: asked again, with the hint
	do(&Request{URL: mustURL("https://c.test/crit"), Dest: "document"})
	if n, h := hits("c.test/crit"), seen("c.test/crit"); n != 2 || h.Get("Sec-CH-UA-Bitness") == "" {
		t.Errorf("Critical-CH: %d asks, bitness %q", n, h.Get("Sec-CH-UA-Bitness"))
	}
	// (and once from then on)
	do(&Request{URL: mustURL("https://c.test/crit"), Dest: "document"})
	if n := hits("c.test/crit"); n != 3 {
		t.Errorf("Critical-CH, its hints sent: %d asks", n-2)
	}
}

// An engine's requests go by its page's referrer policy (its header, or
// a meta), and a link's own (rel=noreferrer); document.referrer is the
// Referer its navigation sent.
func TestReferrerPolicyInPages(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://a.test/": `<!doctype html><meta name=referrer content="no-referrer"><img src="https://a.test/i.png">
<a id=plain href="https://b.test/plain">p</a>`,
		"https://b.test/": `<!doctype html><img src="https://b.test/j.png">
<a id=noref rel=noreferrer href="https://c.test/noref">n</a><a id=ok href="https://c.test/ok">o</a>`,
		"https://c.test/noref": `<!doctype html><p>n`,
		"https://c.test/ok":    `<!doctype html><p>o`,
	}}
	asked := func(u string) *Request {
		s.mu.Lock()
		defer s.mu.Unlock()
		for i := len(s.asked) - 1; i >= 0; i-- {
			if s.asked[i].URL.String() == u {
				return s.asked[i]
			}
		}
		return nil
	}
	z := scripted(t, s, "https://a.test/")
	var img *Request
	for end := time.Now().Add(3 * time.Second); img == nil && time.Now().Before(end); {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		img = asked("https://a.test/i.png")
	}
	if r := img; r == nil || r.ReferrerPolicy != "no-referrer" {
		t.Errorf("the image of a no-referrer page: %+v", r)
	}
	z2 := scripted(t, s, "https://b.test/")
	for _, c := range []struct{ id, page, policy, referrer string }{
		{"noref", "https://c.test/noref", "no-referrer", ""},
		{"ok", "https://c.test/ok", "strict-origin-when-cross-origin", "https://b.test/"},
	} {
		eval(t, z2, `document.getElementById("`+c.id+`").click(), ""`)
		if !z2.WaitLoaded(2e9) {
			t.Fatal("not loaded")
		}
		got := waitEval(t, z2, `location.href == "`+c.page+`" ? "[" + document.referrer + "]" : ""`)
		if r := asked(c.page); r == nil || r.ReferrerPolicy != c.policy || got != "["+c.referrer+"]" {
			t.Errorf("%s: policy %+v, document.referrer %s", c.id, r, got)
		}
		z2.Load("https://b.test/")
		z2.WaitLoaded(2e9)
		waitEval(t, z2, `location.href == "https://b.test/" && document.getElementById("ok") ? "y" : ""`)
	}
}

// The user agent's platform is the OS's as Chrome reports it, and the
// plain one borrows nothing of Chrome's.
func TestUserAgentPlatform(t *testing.T) {
	want := map[string]string{"darwin": "(Macintosh; Intel Mac OS X 10_15_7)", "windows": "(Windows NT 10.0; Win64; x64)"}[runtime.GOOS]
	if want == "" {
		want = "(X11; Linux x86_64)"
	}
	if !strings.HasPrefix(DefaultUserAgent, "Mozilla/5.0 "+want+" AppleWebKit/537.36 (KHTML, like Gecko) Chrome/") {
		t.Errorf("UA: %s", DefaultUserAgent)
	}
	if PlainUserAgent != "Mozilla/5.0 "+want+" zeropoint/"+Version {
		t.Errorf("plain UA: %s", PlainUserAgent)
	}
}

// A page asked for before its window has a size has the images its srcset
// and sizes pick by that asked for once it has, as wide as they then are
// (the Width hint a <meta> asks for).
func TestWidthHint(t *testing.T) {
	var mu sync.Mutex
	got := map[string][]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got[r.URL.Path] = append(got[r.URL.Path], r.Header.Get("Sec-CH-Width")+"/"+r.Header.Get("Sec-CH-Viewport-Width"))
		mu.Unlock()
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<!DOCTYPE html><meta http-equiv="Delegate-CH" content="Sec-CH-Width; Sec-CH-Viewport-Width">
				<img src="/plain" width=70><img src="/sized" sizes="10.01vw"><img srcset="/small 100w, /big 800w">
				<picture><source srcset="/source 300w" sizes="77.4px"><img></picture>`))
		}
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	defer z.Close()
	z.Load(srv.URL + "/")
	z.WaitLoaded(3 * time.Second)
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 5 {
			break
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for path, want := range map[string]string{"/plain": "70/", "/sized": "81/800", "/big": "800/800", "/source": "78/800"} {
		if g := strings.Join(got[path], " "); path == "/plain" && !strings.HasPrefix(g, want) || path != "/plain" && g != want {
			t.Errorf("%s: %q, want %q", path, g, want)
		}
	}
	if got["/small"] != nil {
		t.Error("the small one was asked for")
	}
}
