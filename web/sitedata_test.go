package web

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const storeAll = `<!doctype html><script>
const db = (f) => new Promise((ok, no) => { const r = indexedDB.open("d", 1);
	r.onupgradeneeded = () => r.result.createObjectStore("s");
	r.onerror = no; r.onsuccess = () => { const q = f(r.result.transaction("s", "readwrite").objectStore("s"));
	q.onsuccess = () => { r.result.close(); ok(q.result) } } });
window.put = async () => {
	localStorage.setItem("k", "v"); document.cookie = "c=v; max-age=999";
	await db(s => s.put("v", "k"));
	const c = await caches.open("c"); await c.put("/x", new Response("v"));
	const f = await (await navigator.storage.getDirectory()).getFileHandle("f", {create: true});
	const w = await f.createWritable(); await w.write("v"); await w.close();
	window.did = "yes";
};
window.look = async () => {
	const out = [localStorage.getItem("k"), document.cookie, await db(s => s.get("k")), await caches.has("c")];
	try { await (await navigator.storage.getDirectory()).getFileHandle("f"); out.push("file") } catch (e) { out.push(e.name) }
	window.saw = out.join();
};
</script>`

type storePages struct{}

func (storePages) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Request: r, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(storeAll))}, nil
}

// A site's data is found and cleared, its subdomains' too, and the other
// sites' stays; pages that are open see it gone.
func TestClearSiteData(t *testing.T) {
	for _, memory := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "st[o]re")
		if memory {
			dir = MemoryStorage()
		}
		jar := NewCookieJar("")
		s := &site{pages: map[string]string{"https://www.a.test/": storeAll, "https://a.test/": storeAll, "https://b.test/": storeAll}}
		open := func(u string) *Zero {
			return scripted(t, s, u, func(o *ZeroOptions) {
				o.StorageDir, o.Fetcher = dir, &NetFetcher{Client: &http.Client{Transport: storePages{}}, Cookies: jar}
			})
		}
		look := func(z *Zero) string {
			eval(t, z, `window.saw = ""; look().catch(e => saw = String(e)); 0`)
			return waitEval(t, z, `saw`)
		}
		zs := map[string]*Zero{}
		for u := range s.pages {
			zs[u] = open(u)
			eval(t, zs[u], `put().catch(e => did = String(e)); 0`)
			if got := waitEval(t, zs[u], `window.did || ""`); got != "yes" {
				t.Fatal(got)
			}
		}
		sites := func() string {
			var l []string
			for _, d := range StoredSites(dir, jar) {
				if d.Bytes == 0 || d.Cookies == 0 {
					t.Errorf("%+v", d)
				}
				l = append(l, d.Site)
			}
			return strings.Join(l, " ")
		}
		if got := sites(); got != "a.test b.test" {
			t.Errorf("sites: %s", got)
		}
		if err := ClearSiteData(dir, jar, "a.test"); err != nil {
			t.Error(err)
		}
		if got := sites(); got != "b.test" {
			t.Errorf("sites left: %s", got)
		}
		for u, z := range zs {
			want := ",,,false,NotFoundError"
			if u == "https://b.test/" {
				want = "v,c=v,v,true,file"
			}
			if got := look(z); got != want {
				t.Errorf("memory %v, %s sees %q", memory, u, got)
			}
		}
		if err := ClearSiteData(dir, jar, ""); err != nil || jar.Len() != 0 || look(zs["https://b.test/"]) != ",,,false,NotFoundError" {
			t.Error("not all cleared", err)
		}
	}
}

// What's on disk from other runs is found by its files, and only ours are
// removed.
func TestStoredFiles(t *testing.T) {
	dir := t.TempDir()
	for _, u := range []string{"https://x.co.uk", "http://10.0.0.1:8080", "https://b.test in https://a.test"} {
		n := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
				return r
			}
			return '_'
		}, u)
		os.WriteFile(filepath.Join(dir, n+"-0011aaff.json"), []byte("{}"), 0o600)
	}
	os.WriteFile(filepath.Join(dir, "notes.json"), nil, 0o600)
	os.Mkdir(filepath.Join(dir, "opfs"), 0o700)
	got := func() string {
		var l []string
		for _, d := range StoredSites(dir, nil) {
			l = append(l, d.Site)
		}
		return strings.Join(l, " ")
	}
	if g := got(); g != "10.0.0.1 a.test b.test x.co.uk" {
		t.Error(g)
	}
	ClearSiteData(dir, nil, "a.test")
	if g := got(); g != "10.0.0.1 x.co.uk" {
		t.Error("left: " + g)
	}
	ClearSiteData(dir, nil, "")
	if es, _ := os.ReadDir(dir); len(es) != 1 || es[0].Name() != "notes.json" {
		t.Errorf("left: %v", es)
	}
}
