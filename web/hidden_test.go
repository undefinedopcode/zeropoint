//go:build !sobek

package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// no-cors requests to another origin go, and what comes back is hidden
// from the page: its Response is opaque.
func TestNoCors(t *testing.T) {
	var mu sync.Mutex
	var got []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b)+" "+r.Header.Get("Sec-Fetch-Mode")+" "+r.Header.Get("Cookie"))
		mu.Unlock()
		switch r.URL.Path {
		case "/corp":
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		case "/cut":
			w.Header().Set("Content-Length", "100")
		}
		w.Header().Set("X-Secret", "hush")
		io.WriteString(w, "secret")
	}))
	defer other.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, other.URL+"/redirected", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<!doctype html><title>.</title><script>
var o = "`+other.URL+`", out = [];
async function one(name, u, init) {
  try {
    var r = await fetch(u, Object.assign({ mode: "no-cors" }, init));
    var c = r.clone();
    out.push([name, r.type, r.status, r.ok, r.url === "", [...r.headers].length, r.body === null, (await r.text()).length, (await c.blob()).size].join(" "));
  } catch (e) { out.push(name + " " + e.name); }
}
(async function () {
  await one("get", o + "/get");
  await one("post", o + "/post", { method: "POST", body: "hello" });
  await one("away", "/away");
  await one("corp", o + "/corp");
  await one("manual", o + "/manual", { redirect: "manual" });
  await one("dead", "http://127.0.0.1:1/");
  document.title = out.join("|");
})();
</script>`)
	}))
	defer page.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	z.Load(page.URL + "/")
	seen := ""
	for i := 0; i < 1000 && (seen == "" || seen == "."); i++ {
		z.Settle(testText, 800, 600, 10*time.Millisecond)
		time.Sleep(5 * time.Millisecond) // (it returns at once with no page)
		if z.js != nil {
			seen = eval(t, z, `document.title`)
		}
	}
	const opaque = " opaque 0 false true 0 true 0 0|"
	if want := "get" + opaque + "post" + opaque + "away" + opaque + "corp TypeError|manual TypeError|dead TypeError"; seen != want {
		t.Errorf("the page saw\n%s\nnot\n%s", seen, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if s, want := strings.Join(got, "|"), "GET /get  no-cors |POST /post hello no-cors |GET /redirected  no-cors |GET /corp  no-cors "; s != want {
		t.Errorf("the server got\n%s\nnot\n%s", s, want)
	}
}

// A hidden response lasts as long as something has it.
func TestHiddenGone(t *testing.T) {
	h := hide(&Response{Status: 200, Body: io.NopCloser(strings.NewReader("abc"))})
	id := h.id
	if n, err := h.fill(); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if r, err := hiddenByID(id).response(); err != nil || r.swType != "opaque" {
		t.Fatal(r, err)
	}
	runtime.KeepAlive(h)
	h = nil
	for range 50 {
		runtime.GC()
		if hiddenByID(id) == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("it's still there")
}
