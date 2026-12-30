package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Cookies are read, kept and sent as they were written: quotes, spaces,
// commas, names with none and those that aren't ASCII (the lines are of
// WPT's cookies/value and cookies/name).
func TestCookieLines(t *testing.T) {
	u, _ := url.Parse("https://a.test/x/y")
	for _, c := range []struct{ lines, want string }{
		{`test=1, baz=qux`, `test=1, baz=qux`},
		{`test="2, baz=qux"`, `test="2, baz=qux"`},
		{`test="3zz;pp" ; ;`, `test="3zz`},
		{`test="5zzz "   "ppp"  ;`, `test="5zzz "   "ppp"`},
		{`JSESSIONID="ajax:123"; path=/`, `JSESSIONID="ajax:123"`},
		{`test7`, `test7`},
		{`=test10`, `test10`},
		{`===test=2b`, `==test=2b`},
		{`test	=	21	 	;	ttt`, `test=21`},
		{`a=1|b=|c=3`, `a=1; b=; c=3`},
		{`test11|test11a|=test11b|test=11c`, `test11b; test=11c`},
		{"test=a\x01b", ``},
		{`=`, ``},
		{`=__Secure-abc=123|__Host-abc|__http-x`, ``},
		{`__Http-a=1; secure|__Http-b=1; secure; httponly|__Host-Http-c=1; secure; httponly; path=/`, `__Http-b=1; __Host-Http-c=1`},
		{`é=ü`, `é=ü`},
		{`a=` + strings.Repeat("x", 4096), ``},
		{`a=1; path=/x; path=/` + strings.Repeat("y", 1024), `a=1`},
		{`a=1; max-age=3600, c=d`, `a=1`},
		{`a=1; max-age=-` + strings.Repeat("1", 30), ``},
		{`a=1; expires=Thu Apr 10 1980 16:33:12 GMT-0700 (PDT)`, ``},
		{`a=1; expires=Fri Jan 01 03:14:07 2038`, `a=1`},
		{`a=1; expires=Thu Apr 10 1980 16:33:12 GMT; max-age=1000`, `a=1`},
		{`a=1; expires=rubbish`, `a=1`},
		{`a=1; domain=a.test|a=2`, `a=1; a=2`},
		{`a=1; samesite=none`, ``},
	} {
		j := NewCookieJar("")
		rj := j.requestCookies(&Request{URL: u}, "GET")
		rj.set(u, strings.Split(c.lines, "|"))
		if got := rj.line(u); got != c.want {
			t.Errorf("%.80s: %q, not %q", c.lines, got, c.want)
		}
	}
	j := NewCookieJar("")
	j.SetScriptCookie(u, "a=1; max-age=99999999999999999999999")
	if d := time.Until(j.find(u, topContext(u))[0].Expires); d < 399*24*time.Hour || d > 400*24*time.Hour {
		t.Errorf("kept for %v, not 400 days", d)
	}
}

// The store hears of cookies whoever sets them, a server's too, and wakes
// the service workers that asked to.
func TestCookieStoreHears(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sw.js":
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, `oninstall = () => skipWaiting();
				oncookiechange = e => e.waitUntil(clients.matchAll({includeUncontrolled: true}).then(cs => cs.forEach(c =>
					c.postMessage([e.constructor.name, e.isTrusted, JSON.stringify(e.changed.concat(e.deleted))].join()))));`)
		case "/set":
			w.Header().Add("Set-Cookie", `h="a b"; path=/`)
			w.Header().Add("Set-Cookie", `hidden=1; path=/; HttpOnly`)
		case "/sent":
			io.WriteString(w, r.Header.Get("Cookie"))
		default:
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<script>var log = []; cookieStore.onchange = e => log.push(JSON.stringify([e.changed, e.deleted]));
				navigator.serviceWorker.onmessage = e => log.push(e.data);</script>`)
		}
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{Cookies: NewCookieJar("")}, Scripts: true})
	defer z.Close()
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `fetch("/set").then(() => fetch("/sent")).then(r => r.text()).then(t => log.push(t)); 0`)
	waitJS(t, z, `log.length >= 2`)
	if got := eval(t, z, `log.sort().join("\n")`); got != `[[{"domain":null,"expires":null,"name":"h","partitioned":false,"path":"/","sameSite":"lax","secure":false,"value":"\"a b\""}],[]]
h="a b"; hidden=1` {
		t.Errorf("from the server: %s", got)
	}
	eval(t, z, `log = []; cookieStore.onchange = null; var reg;
		navigator.serviceWorker.register("/sw.js").then(r => { reg = r; return navigator.serviceWorker.ready })
			.then(() => reg.cookies.subscribe([{name: "x"}, {name: "x"}]))
			.then(async () => { await cookieStore.set("y", "1"); await cookieStore.set("x", "1"); await cookieStore.delete("x") })
			.catch(e => log.push(String(e))); 0`)
	waitJS(t, z, `log.length >= 2`)
	if got := eval(t, z, `log.join("\n")`); got != `ExtendableCookieChangeEvent,true,[{"domain":null,"expires":null,"name":"x","partitioned":false,"path":"/","sameSite":"strict","secure":true,"value":"1"}]
ExtendableCookieChangeEvent,true,[{"domain":null,"name":"x","partitioned":false,"path":"/","sameSite":"strict","secure":true}]` {
		t.Errorf("a service worker: %s", got)
	}
}
