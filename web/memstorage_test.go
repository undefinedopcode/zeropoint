package web

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// A private window's storage is shared by its own tabs, apart from other
// pages', not on disk, and gone once forgotten.
func TestMemoryStorage(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir) // (a file made by its name would be here)
	s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><script>
window.got = [];
window.bc = new BroadcastChannel("c");
bc.onmessage = e => got.push(e.data);
const db = (f) => new Promise((ok, no) => { const r = indexedDB.open("d", 1);
	r.onupgradeneeded = () => r.result.createObjectStore("s");
	r.onerror = no; r.onsuccess = () => { const q = f(r.result.transaction("s", "readwrite").objectStore("s"));
	q.onsuccess = () => { r.result.close(); ok(q.result) } } });
window.put = async () => {
	localStorage.setItem("k", "secret");
	await db(s => s.put("secret", "k"));
	const c = await caches.open("c"); await c.put("/x", new Response("secret"));
	const f = await (await navigator.storage.getDirectory()).getFileHandle("f", {create: true});
	const w = await f.createWritable(); await w.write("secret"); await w.close();
	bc.postMessage("secret");
	window.did = "yes";
};
window.look = async () => {
	const out = [localStorage.getItem("k"), await db(s => s.get("k")), await caches.has("c")];
	try { await (await navigator.storage.getDirectory()).getFileHandle("f"); out.push("file") } catch (e) { out.push(e.name) }
	window.saw = out.join();
};
</script>`}}
	at := func(dir string) *Zero {
		return scripted(t, s, "https://e.com/", func(o *ZeroOptions) { o.StorageDir = dir })
	}
	look := func(z *Zero) string {
		eval(t, z, `window.saw = ""; look().catch(e => saw = String(e)); 0`)
		return waitEval(t, z, `saw`)
	}
	const all, none = "secret,secret,true,file", ",,false,NotFoundError"
	mine, normal := MemoryStorage(), dir+"/storage"
	a, b, other, plain := at(mine), at(mine), at(MemoryStorage()), at(normal)
	eval(t, a, `put().catch(e => did = String(e)); 0`)
	if got := waitEval(t, a, `window.did || ""`); got != "yes" {
		t.Fatal("storing: " + got)
	}
	if got := look(b); got != all {
		t.Errorf("its other tab sees %q", got)
	}
	if got := waitEval(t, b, `got.join()`); got != "secret" {
		t.Errorf("its other tab heard %q", got)
	}
	for name, z := range map[string]*Zero{"another private session": other, "a normal page": plain} {
		if got := look(z); got != none {
			t.Errorf("%s sees %q", name, got)
		}
		if got := eval(t, z, `got.join()`); got != "" {
			t.Errorf("%s heard %q", name, got)
		}
	}
	a.Close()
	b.Close()
	ForgetStorage(mine)
	if got := look(at(mine)); got != none {
		t.Errorf("once forgotten there's %q", got)
	}
	time.Sleep(700 * time.Millisecond) // (localStorage is written half a second later)
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.Name() != "storage" {
			t.Errorf("%s is on disk", e.Name())
		}
	}
}

func TestMemoryCache(t *testing.T) {
	t.Chdir(t.TempDir())
	c := NewHTTPCache("")
	c.put(&cacheEntry{URL: "u", Status: 200, Header: http.Header{}, body: []byte("x")})
	if e := c.get("u"); e == nil || string(e.body) != "x" {
		t.Error("not kept")
	}
	c.put(&cacheEntry{URL: "big", body: []byte(strings.Repeat("x", cacheMemoryMax+1))})
	c.drop("u")
	if c.get("u") != nil || c.get("big") != nil {
		t.Error("kept what it's not to")
	}
	c.put(&cacheEntry{URL: "u"})
	c.Flush()
	if c.Clear() != nil || c.get("u") != nil {
		t.Error("not cleared")
	}
	if es, _ := os.ReadDir("."); len(es) > 0 {
		t.Errorf("%s is on disk", es[0].Name())
	}
}

// NewClient's connections are its own, made as the others are.
func TestNewClient(t *testing.T) {
	c := NewClient()
	s := c.Transport.(*switchTransport)
	if s == browserTransports || s.as != browserTransports {
		t.Error("it's to have its own connections, of the kind that's set")
	}
}
