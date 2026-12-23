//go:build !sobek

package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Beacons go, whatever their body, to another origin too (asked first if
// it isn't a simple request), and from a page as it goes.
func TestSendBeacon(t *testing.T) {
	var mu sync.Mutex
	var got []string
	serve := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/":
				w.Header().Set("Content-Type", "text/html")
				w.Header().Set("Referrer-Policy", "origin")
				io.WriteString(w, `<!doctype html><script>
addEventListener("pagehide", function () { navigator.sendBeacon("/going", "bye" + location.pathname + document.URL.split("/").pop()); });
</script>`)
				return
			case r.URL.Path == "/next":
				w.Header().Set("Content-Type", "text/html")
				w.Header().Set("Referrer-Policy", "no-referrer")
				io.WriteString(w, `<!doctype html><p>next`)
				return
			case r.Method == http.MethodOptions && r.URL.Path == "/yes":
				w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "content-type")
				return
			case r.Method == http.MethodOptions:
				return
			}
			if r.URL.Path == "/going" {
				time.Sleep(150 * time.Millisecond) // (answered once the next page is there)
			}
			b, _ := io.ReadAll(r.Body)
			ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
			mu.Lock()
			got = append(got, strings.Join([]string{name, r.Method, r.URL.Path, ct, string(b), r.Header.Get("Sec-Fetch-Mode"),
				strings.TrimPrefix(r.Referer(), "http://"+r.Host)}, " "))
			mu.Unlock()
		}))
	}
	a, b := serve("a"), serve("b")
	defer a.Close()
	defer b.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	z.Load(a.URL + "/")
	shown := func(path string) {
		t.Helper()
		for i := 0; i < 200; i++ {
			z.Settle(testText, 800, 600, 10*time.Millisecond)
			time.Sleep(5 * time.Millisecond) // (it returns at once with no page)
			if z.js != nil && eval(t, z, `location.pathname + document.readyState`) == path+"complete" {
				return
			}
		}
		t.Fatalf("%s didn't come", path)
	}
	wait := func(n int) []string {
		t.Helper()
		for i := 0; i < 200; i++ {
			z.Settle(testText, 800, 600, 10*time.Millisecond)
			time.Sleep(5 * time.Millisecond)
			mu.Lock()
			l := slices.Clone(got)
			mu.Unlock()
			if len(l) >= n {
				slices.Sort(l)
				return l
			}
		}
		t.Fatalf("got %q, want %d", got, n)
		return nil
	}
	shown("/")
	if s := eval(t, z, `var B = "`+b.URL+`";
[navigator.sendBeacon("/text", "hi"), navigator.sendBeacon("/none"), navigator.sendBeacon("/form", new URLSearchParams({ a: 1 })),
 navigator.sendBeacon("/bytes", new Uint8Array([65, 66])), navigator.sendBeacon(B + "/x", "far"),
 navigator.sendBeacon(B + "/yes", new Blob(["{}"], { type: "application/json" })), navigator.sendBeacon(B + "/no", new Blob(["{}"], { type: "application/json" })),
 navigator.sendBeacon("/big", "x".repeat(65537)),
 (function () { try { navigator.sendBeacon("ftp://x/"); } catch (e) { return e.name; } })(),
 (function () { try { navigator.sendBeacon("/s", new ReadableStream()); } catch (e) { return e.name; } })()].join()`); s != "true,true,true,true,true,true,true,false,TypeError,TypeError" {
		t.Errorf("returned %s", s)
	}
	ref := " no-cors /"
	want := []string{"a POST /bytes  AB" + ref, "a POST /form application/x-www-form-urlencoded a=1" + ref, "a POST /none  " + ref,
		"a POST /text text/plain hi" + ref, "b POST /x text/plain far no-cors " + a.URL + "/", "b POST /yes application/json {} cors " + a.URL + "/"}
	if l := wait(len(want)); !slices.Equal(l, want) {
		t.Errorf("got  %q\nwant %q", l, want)
	}
	waitJS(t, z, `performance.getEntriesByType("resource").filter(function (e) { return e.initiatorType === "beacon"; }).length >= 5`)
	mu.Lock()
	got = nil
	mu.Unlock()
	z.Load(a.URL + "/next")
	if l := wait(1); !slices.Equal(l, []string{"a POST /going text/plain bye/" + ref}) {
		t.Errorf("as it went: %q", l)
	}
	shown("/next")
	if s := eval(t, z, `document.body.textContent.trim() + performance.getEntriesByType("resource").length`); s != "next0" {
		t.Errorf("the next page: %s", s)
	}
	mu.Lock()
	got = nil
	mu.Unlock()
	z.Load(a.URL + "/")
	shown("/")
	z.Close()
	for i := 0; i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			return
		}
	}
	t.Error("none sent as it closed")
}

// A Blob, a form or parameters made in one window are what they are to
// another's.
func TestBodyFromAnotherWindow(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><iframe id=f></iframe><script>
var w = f.contentWindow, out = [], fd = new FormData(), q = new URLSearchParams("a=b"), bl = new Blob(["hey"], { type: "x/y" });
fd.append("k", "v");
var R = function (b) { return new w.Request("https://e.com/", { method: "POST", body: b }); };
Promise.all([bl, fd, q].map(function (b) { var r = R(b); return r.text().then(function (s) { out.push(r.headers.get("content-type").split(";")[0] + " " + /hey|a=b|name="k"/.exec(s)); }); }))
  .then(function () { return new w.Blob([bl, "!"]).text(); }).then(function (s) { out.push(s); done = true; }, function (e) { out.push(String(e)); done = true; });
var done = false;
</script>`), "https://e.com/")
	waitJS(t, z, "done")
	want := `application/x-www-form-urlencoded a=b|multipart/form-data name="k"|x/y hey|hey!`
	if got := eval(t, z, `var l = out.pop(); out.sort().concat(l).join("|")`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
