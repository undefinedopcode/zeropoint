package web

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

func TestSavePage(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n not really"
	s := &site{pages: map[string]string{
		"https://e.com/a/": `<!doctype html><html lang=en><head><title>A &amp; B</title><base href="/b/">
			<meta http-equiv=refresh content="900"><link rel=stylesheet href=main.css media=screen><link rel=preload href=x as=font>
			<style id=st>p{color:red}</style><script>var x = "</b>"</script></head>
			<body onload="go()"><p style="background:url('p.png')">Hello <a href="next?a=1&amp;b=2">next</a> <a href="#top">top</a> <a href="javascript:go()">js</a>
			<picture><source srcset="p.png 2x"><img id=im src=p.png srcset="p.png 1x" onclick="go()" alt="a &quot;b&quot;"></picture>
			<input id=i value=old><input type=password id=pw><input type=checkbox id=c><textarea id=ta>was</textarea>
			<select><option>1<option id=o>2</select><noscript>none</noscript><div id=h></div><canvas id=cv width=4 height=4></canvas>
			<video src=film.mp4 poster=p.png autoplay></video><iframe srcdoc="<p>in &amp;lt;frame&amp;gt;<img src=/b/p.png>"></iframe></body></html>`,
		"https://e.com/b/main.css":     `@import "more/x.css" print; /* url(no.png) */ body{background:URL( "p.png" )} @font-face{font-family:F;src:url(f.woff2) format("woff2")} a::after{content:"url(no.png) </style>"}`,
		"https://e.com/b/more/x.css":   `i{background:url(../p.png#v)} @namespace svg url(http://www.w3.org/2000/svg);`,
		"https://e.com/b/p.png":        png,
		"https://e.com/b/f.woff2":      "font",
		"https://e.com/b/missing.woff": "",
	}, heads: map[string]http.Header{
		"https://e.com/b/main.css": {"Content-Type": {"text/css"}}, "https://e.com/b/more/x.css": {"Content-Type": {"text/css"}},
		"https://e.com/b/p.png": {"Content-Type": {"image/png"}}, "https://e.com/b/f.woff2": {"Content-Type": {"font/woff2"}},
	}}
	z := scripted(t, s, "https://e.com/a/")
	eval(t, z, `document.getElementById('st').sheet.insertRule('b{color:blue}', 1);
		i.value = 'typed "x"'; pw.value = 'secret'; c.checked = true; ta.value = '<new>'; o.selected = true;
		h.attachShadow({mode:'open'}).innerHTML = '<em>shade</em>';
		cv.getContext('2d').fillRect(0, 0, 4, 4);
		const sh = new CSSStyleSheet(); sh.replaceSync('u{color:green}'); document.adoptedStyleSheets = [sh]; 1`)
	z.Settle(testText, 800, 600, 2*time.Second)
	p, err := z.SavePage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := string(p.Data)
	pic := dataURLOf("image/png", []byte(png))
	for _, want := range []string{
		"<!DOCTYPE html>\n<!-- Saved from https://e.com/a/ on ", `<meta charset="utf-8">`, "<title>A &amp; B</title>", "b { color: blue; }", "u { color: green; }",
		`href="https://e.com/b/next?a=1&amp;b=2"`, `href="#top"`, `srcset="` + pic + ` 2x"`, `body{background:url("` + pic + `")}`,
		`src:url("` + dataURLOf("font/woff2", []byte("font")) + `") format("woff2")`, `content:"url(no.png) <\/style>"`, `/* url(no.png) */`,
		`value="typed &#34;x&#34;"`, `checked=""`, "\n&lt;new&gt;</textarea>", `selected="">2`, `<template shadowrootmode="open"><em>shade</em></template>`,
		`background:url(&#34;data:image/png;base64,`, `src="https://e.com/b/film.mp4"`, `srcdoc="`, "in &amp;lt;frame&amp;gt;&lt;img", `poster="` + pic, `url(&#34;` + pic,
		`<style media="screen">@import url("data:text/css;charset=utf-8;base64,`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("without %q", want)
		}
	}
	for _, not := range []string{"<script", "onload", "onclick", "javascript:", "secret", "noscript", "<base", "refresh", "<source", "preload", "autoplay"} {
		if strings.Contains(got, not) {
			t.Errorf("with %q", not)
		}
	}
	if t.Failed() {
		t.Log(got)
	}
	// One not shown yet.
	z1 := unloaded(t, s)
	z1.Load("https://e.com/a/")
	z1.WaitLoaded(2 * time.Second)
	if p, err := z1.SavePage(context.Background()); err != nil || !strings.Contains(string(p.Data), "Hello <a") {
		t.Errorf("not shown yet: %v %.900s", err, p.Data)
	}
	// It's the same page with no network and no scripts.
	z2 := scripted(t, &site{pages: map[string]string{"https://saved.test/": got}}, "https://saved.test/")
	if v := eval(t, z2, `[document.title, getComputedStyle(document.querySelector('p')).color, i.value, c.checked, ta.value, h.shadowRoot.textContent, document.querySelector('iframe').srcdoc.includes('in ')].join('|')`); v != `A & B|rgb(255, 0, 0)|typed "x"|true|<new>|shade|true` {
		t.Error(v)
	}
}

func TestCSSURLs(t *testing.T) {
	for in, want := range map[string]string{
		`a{b:url(x)}`:                         `a{b:url("css:x")}`,
		`a{b:url( 'x\'y' )}`:                  `a{b:url("css:x'y")}`,
		`@import 'x' screen;a{b:url(y)}`:      `@import url("import:x") screen;a{b:url("css:y")}`,
		`@import url(x);b{c:"d"}`:             `@import url("import:x");b{c:"d"}`,
		`@font-face{a:b;src:url(x)}c{d:url(y`: `@font-face{a:b;src:url("font:x")}c{d:url("css:y")`,
		`a{b:myurl(x);c:"url(x)"}/*url(x)*/`:  `a{b:myurl(x);c:"url(x)"}/*url(x)*/`,
		`"\`:                                  `"\`,
		`a\`:                                  `a\`,
		`/*`:                                  `/*`,
		`url("`:                               `url("css:")`,
		`@namespace url(x);a{b:url(y)}`:       `@namespace url(x);a{b:url("css:y")}`,
	} {
		if got := eachCSSURL(in, func(u, kind string) string { return kind + ":" + u }); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func FuzzCSSURLs(f *testing.F) {
	f.Add(`a{b:url( 'x\'y' )}@import "x"`)
	f.Fuzz(func(t *testing.T, s string) { eachCSSURL(s, func(u, _ string) string { return u }) })
}

func FuzzSourceHTML(f *testing.F) {
	f.Add("<a href='x' b=c d>e</a><script>a<b</script><!-- x")
	base := &url.URL{Scheme: "https", Host: "e.com", Path: "/"}
	f.Fuzz(func(t *testing.T, s string) { sourceHTML(s, base, true) })
}

func TestViewSource(t *testing.T) {
	const src = "<!doctype html>\r\n<title>T</title>\n<!-- a\nb -->\n<script src=/s.js>if (a<b) {}\n</script><a class=\"x\" href='/next?a&amp;b'>\u00e9 &lt; 1 < 2</a>\n"
	s := &site{pages: map[string]string{"https://e.com/": src, "https://e.com/next?a&b": "<p>next", "https://e.com/evil": `<a id=a href="view-source:https://e.com/">x</a>`}}
	z := unloaded(t, s)
	z.Load("view-source:https://e.com/")
	z.WaitLoaded(2 * time.Second)
	z.Settle(testText, 800, 600, 2*time.Second)
	shown := ""
	z.cur.dom.Root.Walk(func(n *dom.Node) bool {
		if n.Tag == "p" {
			shown += n.TextContent()
			return false
		}
		return true
	})
	if v := shown; strings.TrimRight(v, "\n") != strings.TrimRight(strings.ReplaceAll(src, "\r", ""), "\n") {
		t.Errorf("%q", v)
	}
	v := z.Status().Title
	z.cur.dom.Root.Walk(func(n *dom.Node) bool {
		switch n.Tag {
		case "script":
			v += " script"
		case "p":
			v += " " + n.Attr("n")
		case "a":
			v += " " + n.Attr("href")
		}
		return true
	})
	if v != "view-source:https://e.com/ 1 2 3 4 5 view-source:https://e.com/s.js 6 https://e.com/next?a&b 7" {
		t.Error(v)
	}
	if st := z.Status(); st.URL != "view-source:https://e.com/" {
		t.Error(st.URL)
	}
	// A page can't go there.
	z = scripted(t, s, "https://e.com/evil")
	for _, js := range []string{`a.click()`, `location.href = a.href`, `location.replace(a.href)`} {
		eval(t, z, js+";1")
		z.Settle(testText, 800, 600, 200*time.Millisecond)
		if st := z.Status(); st.URL != "https://e.com/evil" {
			t.Errorf("%s went to %s", js, st.URL)
		}
	}
}

// A download that's paused, or breaks off, goes on from where it was.
func TestDownloadResume(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), 40<<10)
	etag, stop := `"one"`, make(chan bool, 9)
	var ranges []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.Header.Get("Range")+" "+r.Header.Get("If-Range"))
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Type", "application/zip")
		if len(ranges)%2 == 1 { // half of it, then nothing till it's let go
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.Write(body[:len(body)/2])
			w.(http.Flusher).Flush()
			select {
			case <-stop:
			case <-r.Context().Done():
			}
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}))
	defer srv.Close()
	got := make(chan *Download, 1)
	to := filepath.Join(t.TempDir(), "a.zip")
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Download: func(d *Download) string { d.Keep = true; got <- d; return to }})
	defer z.Close()
	till := func(what string, f func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !f(); time.Sleep(2 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}
	for _, same := range []bool{true, false} {
		os.Remove(to)
		z.Load(srv.URL + "/a.zip")
		d := <-got
		till("half of it", func() bool { return d.Received() == int64(len(body)/2) })
		if d.CanResume() {
			t.Error("it's under way")
		}
		d.Pause()
		till("paused", d.CanResume)
		if _, err := d.State(); err != ErrPaused {
			t.Error(err)
		}
		if st, err := os.Stat(to + ".part"); err != nil || st.Size() != int64(len(body)/2) {
			t.Error("what came isn't kept", err)
		}
		want := fmt.Sprintf(`bytes=%d- %s`, len(body)/2, etag)
		if !same {
			etag, body[0] = `"two"`, 'x'
		}
		if kept, ok := d.Stopped(); !ok {
			t.Error("it isn't stopped")
		} else if d = ReopenDownload(&NetFetcher{}, kept); d == nil || !d.CanResume() || d.Received() != int64(len(body)/2) || d.Path() != to {
			t.Fatalf("reopened: %+v", d)
		}
		d.Resume()
		till("finished", func() bool { done, _ := d.State(); return done })
		if b, err := os.ReadFile(to); err != nil || !bytes.Equal(b, body) || d.Received() != int64(len(body)) {
			_, err2 := d.State()
			t.Errorf("same %v: %d bytes, %v %v", same, len(b), err, err2)
		}
		if ranges[len(ranges)-1] != want {
			t.Errorf("asked for %q, want %q", ranges, want)
		}
	}
	// Cancelled once it's paused: nothing's left.
	os.Remove(to)
	z.Load(srv.URL + "/a.zip")
	d := <-got
	till("half of it", func() bool { return d.Received() == int64(len(body)/2) })
	d.Pause()
	till("paused", d.CanResume)
	kept, _ := d.Stopped()
	d.Cancel()
	if ReopenDownload(&NetFetcher{}, kept) != nil {
		t.Error("reopened with nothing there")
	}
	if es, _ := os.ReadDir(filepath.Dir(to)); len(es) != 0 || d.CanResume() {
		t.Error("something's left")
	}
}
