package web

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"
)

// cookieSites is a TLS server answering for any host (a.test, b.test...)
// and a NetFetcher with a jar that reaches it.
func cookieSites(t *testing.T) (*NetFetcher, func(r *Request) string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		set := func(c *http.Cookie) { c.Path = "/"; http.SetCookie(w, c) }
		switch r.URL.Path {
		case "/set":
			set(&http.Cookie{Name: "s", Value: "1", Secure: true, SameSite: http.SameSiteStrictMode})
			set(&http.Cookie{Name: "l", Value: "1", Secure: true, SameSite: http.SameSiteLaxMode})
			set(&http.Cookie{Name: "d", Value: "1", Secure: true})
			set(&http.Cookie{Name: "n", Value: "1", Secure: true, SameSite: http.SameSiteNoneMode})
			set(&http.Cookie{Name: "insecureNone", Value: "1", SameSite: http.SameSiteNoneMode})
		case "/setx":
			set(&http.Cookie{Name: "x", Value: "1", Secure: true, SameSite: http.SameSiteLaxMode})
			set(&http.Cookie{Name: "y", Value: "1", Secure: true, SameSite: http.SameSiteNoneMode})
		case "/setp":
			set(&http.Cookie{Name: "p", Value: "1", Secure: true, SameSite: http.SameSiteNoneMode, Partitioned: true})
		case "/redir":
			code := http.StatusFound
			if r.URL.Query().Get("c") == "303" {
				code = http.StatusSeeOther
			}
			http.Redirect(w, r, r.URL.Query().Get("to"), code)
			return
		}
		var names []string
		for _, c := range r.Cookies() {
			names = append(names, c.Name)
		}
		sort.Strings(names)
		io.WriteString(w, strings.Join(names, " "))
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.InsecureSkipVerify = true
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	f := &NetFetcher{Client: &http.Client{Transport: tr}, Cookies: NewCookieJar("")}
	do := func(r *Request) string {
		t.Helper()
		resp, err := f.Fetch(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	return f, do
}

func us(s ...string) []*url.URL {
	var out []*url.URL
	for _, x := range s {
		out = append(out, mustURL(x))
	}
	return out
}

// Which cookies go with which requests: SameSite against where a request
// is from (its page, the frames it's in, who started a navigation, the
// hops of its redirects), and which ones it may set.
func TestCookieSameSiteRequests(t *testing.T) {
	_, do := cookieSites(t)
	a, b := "https://a.test", "https://b.test"
	do(&Request{URL: mustURL(a + "/set"), Dest: "document"}) // the user goes to a.test
	for _, c := range []struct {
		what string
		r    *Request
		want string
	}{
		{"a top-level navigation by the user", &Request{URL: mustURL(a + "/"), Dest: "document"}, "d l n s"},
		{"a.test's page asking", &Request{URL: mustURL(a + "/"), Referrer: mustURL(a + "/page"), Dest: "image"}, "d l n s"},
		{"a page of another site asking", &Request{URL: mustURL(a + "/"), Referrer: mustURL(b + "/"), Dest: "image"}, "n"},
		{"a.test's page in a frame of b.test", &Request{URL: mustURL(a + "/"), Referrer: mustURL(a + "/f"),
			Frames: us(a+"/f", b+"/"), Mode: "cors"}, "n"},
		{"a link from b.test (GET)", &Request{URL: mustURL(a + "/"), Referrer: mustURL(b + "/"), Mode: "navigate", Dest: "document"}, "d l n"},
		{"a form POST from b.test, the cookie new", &Request{URL: mustURL(a + "/"), Method: "POST", Referrer: mustURL(b + "/"),
			Mode: "navigate", Dest: "document"}, "d n"},
		{"a frame of b.test navigating to a.test", &Request{URL: mustURL(a + "/"), Frames: us(b + "/"), Mode: "navigate", Dest: "iframe"}, "n"},
		{"a.test asking, by way of b.test", &Request{URL: mustURL(a + "/redir?to=" + url.QueryEscape(b+"/redir?to="+url.QueryEscape(a+"/echo"))),
			Referrer: mustURL(a + "/page"), Dest: "image"}, "n"},
		{"a POST from b.test answered 303, back to a.test", &Request{URL: mustURL(b + "/redir?c=303&to=" + url.QueryEscape(a+"/echo")),
			Method: "POST", Referrer: mustURL(b + "/"), Mode: "navigate", Dest: "document"}, "d l n"},
	} {
		if got := do(c.r); got != c.want {
			t.Errorf("%s: sent %q, want %q", c.what, got, c.want)
		}
	}
	// Set from another site's page: only the SameSite=None one keeps.
	do(&Request{URL: mustURL(a + "/setx"), Referrer: mustURL(b + "/"), Dest: "image"})
	if got := do(&Request{URL: mustURL(a + "/"), Dest: "document"}); got != "d l n s y" {
		t.Errorf("after another site's page set x and y: %q", got)
	}
}

// A partitioned cookie goes only where its top-level site is the one it
// was set under.
func TestCookiePartitioned(t *testing.T) {
	_, do := cookieSites(t)
	a, b, c := "https://a.test", "https://b.test", "https://c.test"
	do(&Request{URL: mustURL(a + "/setp"), Frames: us(b + "/"), Mode: "navigate", Dest: "iframe"})
	if got := do(&Request{URL: mustURL(a + "/"), Referrer: mustURL(a + "/f"), Frames: us(a+"/f", b+"/"), Mode: "cors"}); got != "p" {
		t.Errorf("a.test in b.test: %q", got)
	}
	if got := do(&Request{URL: mustURL(a + "/"), Dest: "document"}); got != "" {
		t.Errorf("a.test at the top: %q", got)
	}
	if got := do(&Request{URL: mustURL(a + "/"), Referrer: mustURL(a + "/f"), Frames: us(a+"/f", c+"/"), Mode: "cors"}); got != "" {
		t.Errorf("a.test in c.test: %q", got)
	}
}

// What the jar won't set: prefixed cookies that break their promise,
// cookies over Secure ones from http, over HttpOnly ones from scripts;
// and what scripts see, at the top and in a frame of another site.
func TestCookieJarRules(t *testing.T) {
	j := NewCookieJar("")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	j.now = func() time.Time { return now }
	sec, plain := mustURL("https://a.test/x/y"), mustURL("http://a.test/x/y")
	set := func(u *url.URL, lines ...string) {
		var cs []*http.Cookie
		for _, l := range lines {
			c, err := http.ParseSetCookie(l)
			if err != nil {
				t.Fatal(err)
			}
			cs = append(cs, c)
		}
		j.SetCookies(u, cs)
	}
	names := func(u *url.URL, cx cookieContext) string {
		var n []string
		for _, c := range j.cookiesFor(u, cx) {
			n = append(n, c.Name+"="+c.Value)
		}
		sort.Strings(n)
		return strings.Join(n, " ")
	}
	set(sec, "__Secure-ok=1; Secure", "__Secure-no=1", "__Host-ok=1; Secure; Path=/",
		"__host-nodomain=1; Secure; Path=/; Domain=a.test", "__Host-nopath=1; Secure; Path=/x",
		"tok=1; Secure; HttpOnly; Path=/", "ss=1; Secure; Path=/")
	set(plain, "ss=hacked; Path=/") // over a Secure one, from http
	if got := names(sec, topContext(sec)); got != "__Host-ok=1 __Secure-ok=1 ss=1 tok=1" {
		t.Errorf("set: %q", got)
	}
	// HttpOnly: never a script's to read, make or overwrite; the server's
	// own response may replace it.
	j.SetScriptCookie(sec, "tok=stolen; Path=/")
	j.SetScriptCookie(sec, "made=1; HttpOnly")
	if got := j.ScriptCookies(sec); got != "__Secure-ok=1; __Host-ok=1; ss=1" {
		t.Errorf("document.cookie: %q", got)
	}
	set(sec, "tok=2; Secure; Path=/")
	if got := names(sec, topContext(sec)); !strings.Contains(got, "tok=2") {
		t.Errorf("the server couldn't replace its HttpOnly cookie: %q", got)
	}
	// Lax by default: a top-level POST from another site takes it while
	// it's new (two minutes), then not; a GET always.
	set(sec, "dflt=1; Secure; Path=/")
	post := cookieContext{topNav: true, partition: "https://a.test"}
	if got := names(sec, post); !strings.Contains(got, "dflt=1") {
		t.Errorf("a new default cookie not sent with a cross-site POST: %q", got)
	}
	now = now.Add(3 * time.Minute)
	if got := names(sec, post); strings.Contains(got, "dflt") {
		t.Errorf("an old default cookie sent with a cross-site POST: %q", got)
	}
	// document.cookie in a frame of another site: no Lax or Strict ones,
	// and it can't make them.
	j2 := NewCookieJar("")
	set2 := func(l string) { c, _ := http.ParseSetCookie(l); j2.SetCookies(sec, []*http.Cookie{c}) }
	set2("lax=1; Secure; SameSite=Lax")
	set2("none=1; Secure; SameSite=None")
	framed := us("https://b.test/")
	j2.SetDocumentCookie(sec, framed, "made=1; Secure; SameSite=Lax")
	j2.SetDocumentCookie(sec, framed, "madeNone=1; Secure; SameSite=None")
	if got := j2.DocumentCookies(sec, framed); got != "none=1; madeNone=1" {
		t.Errorf("document.cookie in b.test's frame: %q", got)
	}
	if got := j2.DocumentCookies(sec, nil); got != "lax=1; none=1; madeNone=1" {
		t.Errorf("document.cookie at the top: %q", got)
	}
}

// Cookies a jar saved before it knew SameSite go everywhere, as they did
// then (till their sites set them again).
func TestCookieJarLegacy(t *testing.T) {
	j := NewCookieJar("")
	u := mustURL("https://a.test/")
	j.cookies["old"] = &jarCookie{Name: "old", Value: "1", Domain: "a.test", HostOnly: true, Path: "/", Created: time.Now()}
	cx := cookieContext{partition: "https://b.test"} // a cross-site subresource
	if got := j.cookiesFor(u, cx); len(got) != 1 {
		t.Errorf("a legacy cookie: %v", got)
	}
}

// An engine's requests from a page in a frame say where they're from:
// the page, then the frames it's in (and the frame's own navigation, the
// pages above it).
func TestCookieFrameRequests(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://a.test/":       `<!doctype html><iframe src="https://b.test/f"></iframe>`,
		"https://b.test/f":      `<!doctype html><script>fetch("https://b.test/d.json")</script>`,
		"https://b.test/d.json": `{}`,
	}}
	z := scripted(t, s, "https://a.test/")
	deadline := time.Now().Add(3 * time.Second)
	var nav, sub *Request
	for time.Now().Before(deadline) && (nav == nil || sub == nil) {
		z.Settle(testText, 800, 600, 200*time.Millisecond)
		s.mu.Lock()
		for _, r := range s.asked {
			switch r.URL.String() {
			case "https://b.test/f":
				nav = r
			case "https://b.test/d.json":
				sub = r
			}
		}
		s.mu.Unlock()
	}
	str := func(us []*url.URL) string {
		var out []string
		for _, u := range us {
			out = append(out, u.String())
		}
		return strings.Join(out, ",")
	}
	if nav == nil || str(nav.Frames) != "https://a.test/" {
		t.Errorf("the frame's navigation: %+v", nav)
	}
	if sub == nil || str(sub.Frames) != "https://b.test/f,https://a.test/" {
		t.Errorf("the framed page's fetch: %+v", sub)
	}
}
