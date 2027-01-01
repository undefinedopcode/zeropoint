package web

import (
	"strings"
	"testing"
)

// What SetIdentity leaves out isn't in headers, nor what scripts see; the
// rest is as it was.
func TestIdentity(t *testing.T) {
	t.Cleanup(func() { SetIdentity(Identity{}) })
	_, do, seen, hits := headerSites(t)
	head := func(u string) string {
		do(&Request{URL: mustURL(u), Dest: "document"})
		var got []string
		for k := range seen(strings.TrimPrefix(u, "https://")) {
			if isUAHint(k) {
				got = append(got, k)
			}
		}
		return strings.Join(got, " ")
	}
	const look = `JSON.stringify([navigator.userAgent.includes("Chrome/"), navigator.userAgent === "", navigator.userAgentData.brands.map(b => b.brand).some(b => b == "Chromium"), navigator.userAgentData.brands.length, navigator.userAgentData.brands.some(b => b.brand == "zeropoint")])`
	page := func() string { return eval(t, scripted(t, onePage(`<!doctype html><p>x`), "https://e.com/"), look) }

	if got := page(); got != `[true,false,true,3,true]` {
		t.Errorf("nothing left out: %s", got)
	}
	if h := head("https://a.test/first"); strings.Count(h, " ") != 2 {
		t.Errorf("nothing left out: sent %q", h)
	}

	SetIdentity(Identity{NoChromium: true})
	if got := page(); got != `[true,false,false,2,true]` {
		t.Errorf("no Chromium: %s", got)
	}
	head("https://a.test/first")
	if h := seen("a.test/first").Get("Sec-CH-UA"); strings.Contains(h, "Chromium") || !strings.Contains(h, "zeropoint") {
		t.Errorf("no Chromium: sent %q", h)
	}

	SetIdentity(Identity{NoUserAgent: true})
	if got := page(); got != `[false,true,true,3,true]` {
		t.Errorf("no user agent: %s", got)
	}
	head("https://a.test/first")
	if h := seen("a.test/first").Get("User-Agent"); h != DefaultUserAgent {
		t.Errorf("no user agent: the header is %q", h)
	}

	const said = `navigator.userAgent + "|" + navigator.appVersion`
	SetIdentity(Identity{NoAppVersion: true})
	if got := eval(t, scripted(t, onePage(`<!doctype html><p>x`), "https://e.com/"), said); got != DefaultUserAgent+"|" {
		t.Errorf("no appVersion: %s", got)
	}
	SetIdentity(Identity{Plain: true})
	if got := eval(t, scripted(t, onePage(`<!doctype html><p>x`), "https://e.com/"), said); got != PlainUserAgent+"|"+strings.TrimPrefix(PlainUserAgent, "Mozilla/") || strings.Contains(got, "Chrome") {
		t.Errorf("plain: %s", got)
	}
	head("https://a.test/first")
	if h := seen("a.test/first").Get("User-Agent"); h != PlainUserAgent {
		t.Errorf("plain: the header is %q", h)
	}

	SetIdentity(Identity{NoClientHints: true})
	if h := head("https://a.test/first"); h != "" {
		t.Errorf("no hints: sent %q", h)
	}
	head("https://a.test/ach") // (it asks for more)
	if h := head("https://a.test/page"); h != "" {
		t.Errorf("no hints, when asked for: sent %q", h)
	}
	if head("https://c.test/crit"); hits("c.test/crit") != 1 {
		t.Errorf("asked %d times for hints that aren't sent", hits("c.test/crit"))
	}
}
