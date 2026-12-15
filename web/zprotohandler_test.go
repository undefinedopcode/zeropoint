package web

import (
	"strings"
	"sync"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

type fakeProtoHandlers struct {
	mu  sync.Mutex
	got map[string]string // scheme → handler
	log []string
}

func (f *fakeProtoHandlers) Register(origin, scheme, handler string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got[scheme] = handler
	f.log = append(f.log, "+"+origin+" "+scheme+" "+handler)
}

func (f *fakeProtoHandlers) Unregister(origin, scheme, handler string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.got[scheme] == handler {
		delete(f.got, scheme)
	}
	f.log = append(f.log, "-"+origin+" "+scheme+" "+handler)
}

func (f *fakeProtoHandlers) Handler(scheme string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.got[scheme]
}

// navigator.registerProtocolHandler: its arguments checked as HTML has
// them, the app asked to keep what's allowed, and links (and typed
// addresses) of the scheme going to the handler's page.
func TestRegisterProtocolHandler(t *testing.T) {
	ph := &fakeProtoHandlers{got: map[string]string{}}
	s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><a id=a href="web+zz:hi there/x?y">zz</a>`,
		"https://e.com/h?u=web%2Bzz%3Ahi%20there%2Fx%3Fy": `<!doctype html><title>handled</title>`,
		"https://e.com/m?to=mailto%3Ab%40e.com":           `<!doctype html><title>mail</title>`}}
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) { o.ProtocolHandlers = ph })
	got := eval(t, z, `function err(f) { try { f(); return "ok"; } catch (e) { return e.name; } }
JSON.stringify([typeof navigator.registerProtocolHandler, typeof navigator.unregisterProtocolHandler,
  err(function () { navigator.registerProtocolHandler("http", "/h?u=%s"); }),
  err(function () { navigator.registerProtocolHandler("web+", "/h?u=%s"); }),
  err(function () { navigator.registerProtocolHandler("web+Zz1", "/h?u=%s"); }),
  err(function () { navigator.registerProtocolHandler("web+zz", "/h?u=x"); }),
  err(function () { navigator.registerProtocolHandler("web+zz", "https://other.com/h?u=%s"); }),
  err(function () { navigator.registerProtocolHandler("web+zz", "ftp://e.com/%s"); }),
  err(function () { navigator.registerProtocolHandler("web+zz"); }),
  err(function () { navigator.registerProtocolHandler("WEB+ZZ", "/h?u=%s"); }),
  err(function () { navigator.registerProtocolHandler("mailto", "m?to=%s"); }),
  err(function () { navigator.registerProtocolHandler("mailto", "m?x=%s"); navigator.unregisterProtocolHandler("mailto", "m?x=%s"); })])`)
	if want := `["function","function","SecurityError","SecurityError","SecurityError","SyntaxError","SecurityError","SecurityError","TypeError","ok","ok","ok"]`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if l := strings.Join(ph.log, "\n"); l != "+https://e.com web+zz https://e.com/h?u=%s\n+https://e.com mailto https://e.com/m?to=%s\n"+
		"+https://e.com mailto https://e.com/m?x=%s\n-https://e.com mailto https://e.com/m?x=%s" {
		t.Errorf("the app was asked:\n%s", l)
	}
	ph.got["mailto"] = "https://e.com/m?to=%s" // (the one unregistered took it away)
	waitURL := func(want string) {
		t.Helper()
		var seen []string
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			for _, ef := range zupdate(z).Effects {
				if l, ok := ef.(zp.WebLoaded); ok {
					if l.URL == want {
						return
					}
					seen = append(seen, l.URL)
				}
			}
		}
		t.Fatalf("loaded %v, want %s", seen, want)
	}
	eval(t, z, `document.getElementById("a").click()`)
	waitURL("https://e.com/h?u=web%2Bzz%3Ahi%20there%2Fx%3Fy")
	z.Load("mailto:b@e.com")
	waitURL("https://e.com/m?to=mailto%3Ab%40e.com")
}

// Over http there's no registerProtocolHandler ([SecureContext]).
func TestRegisterProtocolHandlerInsecure(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"http://e.com/": `<!doctype html>`}}, "http://e.com/")
	if got := eval(t, z, `typeof navigator.registerProtocolHandler`); got != "undefined" {
		t.Errorf("over http: %s", got)
	}
}
