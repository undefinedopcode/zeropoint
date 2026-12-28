package web

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestIDBKeyText(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html>`), "https://e.com/")
	for src, want := range map[string]string{
		`5`: "5", `-1.5`: "-1.5", `"aé"`: `"aé"`, `[1,["x"],2]`: `[1, ["x"], 2]`, `new Date(0)`: "1970-01-01T00:00:00Z",
	} {
		db := "k" + want
		eval(t, z, `window.ok = ""; (function () { var r = indexedDB.open(`+"`"+db+"`"+`); r.onupgradeneeded = function () { r.result.createObjectStore("s").put({v: 1, d: new Date(43200000), a: [true, "x"], m: new Map([[1, 2]]), b: new ArrayBuffer(2)}, `+src+`); };
r.onsuccess = function () { ok = "1"; }; })()`)
		waitEval(t, z, `ok`)
		found := false
		for _, a := range z.stored(func(*StoreArea) bool { return true }) {
			if a.Kind == StoreDatabase && a.Name == db+" / s (version 1)" {
				found = true
				if len(a.Items) != 1 || a.Items[0].Name != want || !strings.HasPrefix(oneLine(a.Items[0].Value, 500), `{ "v": 1, "d": Thu Jan 01 1970 `) || !strings.HasSuffix(oneLine(a.Items[0].Value, 500), `, "a": [ true, "x" ], "m": Map {…}, "b": ArrayBuffer {…} }`) {
					t.Errorf("%s: %+v", src, a.Items)
				}
			}
		}
		if !found {
			t.Errorf("%s: no database", src)
		}
	}
}

// What a page stored is seen, HttpOnly cookies too, taken out, and in a
// trace without its values.
func TestStoredByPage(t *testing.T) {
	jar := NewCookieJar("")
	u := mustURL("https://e.com/")
	jar.SetCookies(u, []*http.Cookie{{Name: "sid", Value: "cookiesecret", HttpOnly: true, Secure: true}, {Name: "deep", Value: "x", Path: "/deep"}})
	jar.SetCookies(mustURL("https://other.test/"), []*http.Cookie{{Name: "not", Value: "ours"}})
	z := scripted(t, onePage(`<!doctype html><script>localStorage.a = "localsecret"; localStorage.b = "2"; sessionStorage.s = "3";
var done = ""; caches.open("v1").then(function (c) { return c.put("/x.json", new Response('{"n":1}', {headers: {"content-type": "application/json"}})); }).then(function () { done = "1"; });</script>`), "https://e.com/")
	z.fetch.(*frameFetcher).f = &NetFetcher{Cookies: jar}
	waitEval(t, z, `done`)
	look := func() map[string]StoreArea {
		m := map[string]StoreArea{}
		for _, a := range z.stored(func(*StoreArea) bool { return true }) {
			m[a.Kind] = a
		}
		return m
	}
	m := look()
	if c := m[StoreCookies]; c.Count != 2 || c.Items[1].Name != "sid" || c.Items[1].Value != "cookiesecret" {
		t.Errorf("cookies: %+v", c)
	}
	if l := m[StoreLocal]; l.Count != 2 || l.Items[0].Value != "localsecret" {
		t.Errorf("local: %+v", l)
	}
	if s := m[StoreSession]; s.Count != 1 {
		t.Errorf("session: %+v", s)
	}
	if c := m[StoreCache]; c.Name != "v1" || c.Count != 1 || !strings.Contains(c.Items[0].Value, `"n": 1`) {
		t.Errorf("cache: %+v", c)
	}
	trace := func(secrets bool) string {
		var b bytes.Buffer
		if err := z.SaveTrace(&b, TraceOptions{Secrets: secrets}); err != nil {
			t.Fatal(err)
		}
		zr, _ := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		f, err := zr.Open("storage.json")
		if err != nil {
			t.Fatal(err)
		}
		d, _ := io.ReadAll(f)
		return string(d)
	}
	if s := trace(false); strings.Contains(s, "secret") || !strings.Contains(s, `"sid"`) || !strings.Contains(s, "HttpOnly") {
		t.Errorf("trace: %s", s)
	}
	if s := trace(true); !strings.Contains(s, "cookiesecret") || !strings.Contains(s, "localsecret") {
		t.Errorf("trace with secrets: %s", s)
	}
	z.storeRemove(m[StoreCookies].Key, m[StoreCookies].Items[1].Key)
	z.storeRemove(m[StoreLocal].Key, "a")
	z.storeRemove(m[StoreSession].Key, "")
	m = look()
	if m[StoreCookies].Count != 1 || m[StoreLocal].Count != 1 || m[StoreSession].Count != 0 || jar.Len() != 2 {
		t.Errorf("after: %+v", m)
	}
	if got := eval(t, z, `[localStorage.a, localStorage.b, sessionStorage.length].join()`); got != ",2,0" {
		t.Errorf("the page has %s", got)
	}
	for i := 0; i < 100 && len(z.storeAreas()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if len(z.storeAreas()) == 0 {
		t.Error("the panel has nothing to show")
	}
}
