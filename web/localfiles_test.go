package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A page from the web gets nothing of this computer's files, and can't go
// to one; a file's page has its own.
func TestLocalFiles(t *testing.T) {
	d := t.TempDir()
	page := func(at string) string {
		return fmt.Sprintf(`<!doctype html><link rel=stylesheet href="%[1]ss.css"><p id=p>x<img id=im src="%[1]sp.svg"><script src="%[1]ss.js"></script><iframe id=fr src="%[1]sf.html"></iframe><a id=a href="%[1]sf.html">l</a><a id=b target=_blank href="%[1]sf.html">l</a>`, at)
	}
	for n, s := range map[string]string{"s.css": "p{color:rgb(1,2,3)}", "s.js": "window.got = 'yes'", "f.html": "<p>file page",
		"p.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="33" height="22"/>`, "page.html": page("")} {
		os.WriteFile(filepath.Join(d, n), []byte(s), 0o644)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, page("file://"+filepath.ToSlash(d)+"/"))
	}))
	defer srv.Close()
	open := func(u string) (*Zero, string) {
		z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
		t.Cleanup(z.Close)
		z.Load(u)
		z.WaitLoaded(2 * time.Second)
		z.Settle(testText, 800, 600, time.Second)
		v := eval(t, z, `[im.naturalWidth, window.got, getComputedStyle(p).color].join(' | ')`)
		for _, f := range z.frames {
			if c := f.child.cur; c != nil && c.dom != nil && strings.Contains(c.dom.Root.TextContent(), "file page") {
				v += " | frame"
			}
		}
		return z, v
	}
	if _, v := open("file://" + filepath.ToSlash(d) + "/page.html"); v != "33 | yes | rgb(1, 2, 3) | frame" {
		t.Error("a file's:", v)
	}
	z, v := open(srv.URL + "/")
	if v != "0 |  | rgb(0, 0, 0)" {
		t.Error("the web's:", v)
	}
	for _, js := range []string{`a.click()`, `b.click()`, `location.href = a.href`, `location.replace(a.href)`, `window.open(a.href)`} {
		eval(t, z, js+";1")
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		if u := z.Status().URL; u != srv.URL+"/" {
			t.Errorf("%s went to %s", js, u)
			z.Load(srv.URL + "/")
			z.WaitLoaded(2 * time.Second)
			z.Settle(testText, 800, 600, time.Second)
		}
	}
	for _, p := range z.groupTops() {
		if p.cur != nil && strings.Contains(p.cur.dom.Root.TextContent(), "file page") {
			t.Error("a window it opened has the file")
		}
	}
}
