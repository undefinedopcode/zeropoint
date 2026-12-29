package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Bodies, and what a failed fetch says, as Chrome has them.
func TestFetchBodies(t *testing.T) {
	z := scripted(t, onePage(`<body><script>
var log = [];
(async function () {
  async function say(name, p) { try { log.push(name + " " + await p()); } catch (e) { log.push(name + " " + e.name + ": " + e.message); } }
  await say("failed", () => fetch("http://127.0.0.1:1/"));
  await say("text", async () => (await new Response("\uFEFFa\uFEFF").text()).length);
  await say("json", async () => (await new Response("\uFEFF[1]").json())[0]);
  await say("null", async () => { var r = new Response(); await r.text(); return r.bodyUsed + " " + r.body; });
  await say("used", async () => { var r = new Response("a"); r.text(); return r.bodyUsed + " " + r.body.locked; });
  await say("wrong", () => Response.prototype.text.call({}));
  await say("symbol", () => new Headers({ [Symbol("a")]: "b" }));
  await say("aborted", () => fetch("/", { signal: AbortSignal.abort() }));
  await say("boundary", async () => (await new Response('--a"b  \r\nContent-Disposition: form-data; name=n\r\n\r\nv\r\n--a"b--\r\n', { headers: { "Content-Type": 'multipart/form-data; boundary="a\\"b"' } }).formData()).get("n"));
  await say("clone", async () => { var u = new Uint8Array([1]), r = new Response(new ReadableStream({ start(c) { c.enqueue(u); c.close(); } })), k = r.clone();
    var a = (await r.body.getReader().read()).value, b = (await k.body.getReader().read()).value; return (a === u) + " " + (b === u) + " " + b[0]; });
  log.push("END");
})();
</script>`), "https://e.com/")
	till(t, z, `log.includes("END")`)
	want := `failed TypeError: Failed to fetch
text 2
json 1
null false null
used true true
wrong TypeError: Failed to execute 'text' on 'Response': Illegal invocation
symbol TypeError: Failed to construct 'Headers': Cannot convert a Symbol value to a string
aborted AbortError: signal is aborted without reason
boundary v
clone true false 1
END`
	if got := eval(t, z, `log.join("\n")`); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// What a request says of where it's from, and one that outlives its page.
func TestFetchReferrerAndKeepalive(t *testing.T) {
	var mu sync.Mutex
	refs, late := []string{}, make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/late":
			time.Sleep(300 * time.Millisecond)
			if r.Context().Err() == nil {
				late <- r.URL.RawQuery
			}
		case strings.HasPrefix(r.URL.Path, "/r"):
			mu.Lock()
			refs = append(refs, r.URL.Path+" "+strings.TrimPrefix(r.Header.Get("Referer"), "http://"+r.Host))
			mu.Unlock()
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<body><script>var log = [];
(async function () {
  await fetch("/r1");
  await fetch("/r2", { referrer: "/other?q#f" });
  await fetch("/r3", { referrer: "" });
  await fetch("/r4", { referrer: "/other", referrerPolicy: "origin" });
  try { await fetch("/r5", { method: "POST", body: "a".repeat(70000), keepalive: true }); log.push("sent"); } catch (e) { log.push(e.message); }
  fetch("/late?kept", { keepalive: true });
  log.push("END");
})();
</script>`))
		}
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	z.Load(srv.URL + "/page")
	z.WaitLoaded(5 * time.Second)
	z.Settle(testText, 800, 600, 2*time.Second)
	till(t, z, `log.includes("END")`)
	if got := eval(t, z, `log.join()`); got != "Failed to fetch,END" {
		t.Errorf("too much kept alive: %s", got)
	}
	z.Close()
	select {
	case got := <-late:
		if got != "kept" {
			t.Errorf("late: %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("the keepalive request went with its page")
	}
	mu.Lock()
	defer mu.Unlock()
	if got, want := strings.Join(refs, ", "), "/r1 /page, /r2 /other?q, /r3 , /r4 /"; got != want {
		t.Errorf("referrers %s, want %s", got, want)
	}
}

func TestSimpleHeader(t *testing.T) {
	for _, c := range []struct {
		k, v string
		ok   bool
	}{{"Range", "bytes=0-", true}, {"Range", "bytes=0-5", true}, {"Range", "bytes=-5", false}, {"Range", "bytes 0-", false},
		{"DPR", "2.0", true}, {"DPR", "", false}, {"rtt", "-1", false}, {"ect", "2g", true}, {"ect", "6g", false}, {"Save-Data", "on", true}, {"X-A", "b", false}} {
		if simpleHeader(c.k, c.v) != c.ok {
			t.Errorf("%s: %s is simple %v, want %v", c.k, c.v, !c.ok, c.ok)
		}
	}
}
