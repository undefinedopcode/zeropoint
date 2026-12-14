package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

func blockText(d *basicDoc) []string {
	var out []string
	for _, b := range d.blocks {
		var sb strings.Builder
		for _, r := range b.runs {
			sb.WriteString(r.text)
		}
		out = append(out, sb.String())
	}
	return out
}

func TestParseBasic(t *testing.T) {
	u, _ := url.Parse("https://e.com/dir/page.html")
	src := `<!doctype html><html><head><title> The   Title </title><base href="https://cdn.e.com/x/">
<style>p{color:red}</style><script>alert(1)</script></head><body>
<h1>Head <em>line</em></h1>
<p>Some   <b>bold</b>
 text, and <a href="next.html">a link</a>.</p>
<ul><li>one</li><li>two<ul><li>nested</li></ul></li></ul>
<pre>  keep
   spaces</pre>
<div>a<br>b</div>
<p>caf&eacute; <img alt="pic" src="p.png"></p>
</body></html>`
	d, err := parseBasic(strings.NewReader(src), u, "text/html")
	if err != nil {
		t.Fatal(err)
	}
	if d.title != "The Title" || d.base.String() != "https://cdn.e.com/x/" {
		t.Fatalf("title %q, base %v", d.title, d.base)
	}
	want := []string{"Head line", "Some bold text, and a link.", "one", "two", "nested", "  keep\n   spaces", "a\nb", "café [pic]"}
	if got := blockText(d); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("blocks\n got %q\nwant %q", got, want)
	}
	if d.blocks[0].kind != blockHeading || d.blocks[0].level != 1 || d.blocks[5].kind != blockPre {
		t.Fatalf("kinds %+v", d.blocks)
	}
	if d.blocks[4].kind != blockItem || d.blocks[4].level <= d.blocks[2].level {
		t.Fatalf("nested item level %d, outer %d", d.blocks[4].level, d.blocks[2].level)
	}
	var link basicRun
	for _, r := range d.blocks[1].runs {
		if r.href != "" {
			link = r
		}
	}
	if link.text != "a link" || link.href != "https://cdn.e.com/x/next.html" {
		t.Fatalf("link %+v", link)
	}
}

func TestParseBasicCharset(t *testing.T) {
	u, _ := url.Parse("https://e.com/")
	latin1 := "<html><head><meta charset=\"iso-8859-1\"></head><body><p>caf\xe9</p></body></html>"
	d, err := parseBasic(strings.NewReader(latin1), u, "text/html")
	if err != nil {
		t.Fatal(err)
	}
	if got := blockText(d); len(got) != 1 || got[0] != "café" {
		t.Fatalf("latin-1: %q", got)
	}
}

func TestHistory(t *testing.T) {
	h := NewHistory()
	if h.CanBack() || h.CanForward() {
		t.Fatal("empty: can move")
	}
	h.Push("a")
	h.Push("b")
	h.Push("c")
	if e := h.Back(); e == nil || e.URL != "b" || !h.CanForward() {
		t.Fatal("back to b")
	}
	h.Back()
	h.Push("d") // drops b and c
	if h.Len() != 2 || h.CanForward() {
		t.Fatalf("pushed after going back: %d entries", h.Len())
	}
	h.Replace("d2")
	if e, _ := h.Current(); e.URL != "d2" {
		t.Fatal("replace")
	}
}

func TestParseLocation(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "x.html")
	os.WriteFile(f, nil, 0o644)
	for in, want := range map[string]string{
		"https://e.com/a?b": "https://e.com/a?b",
		"e.com":             "https://e.com",
		f:                   "file://" + filepath.ToSlash(f),
		"file:///tmp/a":     "file:///tmp/a",
		"about:blank":       "about:blank",
	} {
		u, err := ParseLocation(in)
		if err != nil || u.String() != want {
			t.Errorf("%q: %v %v, want %s", in, u, err, want)
		}
	}
}

func TestNetFetcher(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		ua = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		io.WriteString(w, "<p>hi</p>")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/old")
	f := &NetFetcher{}
	r, err := f.Fetch(context.Background(), &Request{URL: u})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path != "/new" || r.ContentType != "text/html" || r.Charset != "utf-8" || string(body) != "<p>hi</p>" || ua != DefaultUserAgent {
		t.Fatalf("got %v %q %q %q, ua %q", r.URL, r.ContentType, r.Charset, body, ua)
	}
	// A user agent changed while in use: the next request's.
	f.SetUserAgent(PlainUserAgent)
	if r2, err := f.Fetch(context.Background(), &Request{URL: u}); err != nil || ua != PlainUserAgent {
		t.Fatalf("after SetUserAgent: %v, ua %q", err, ua)
	} else {
		r2.Body.Close()
	}
	f.SetUserAgent("")

	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "index.html"), []byte("<p>file</p>"), 0o644)
	fu, _ := ParseLocation(d)
	r, err = f.Fetch(context.Background(), &Request{URL: fu})
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.ContentType != "text/html" {
		t.Fatalf("a folder's index: %q", r.ContentType)
	}
	if _, err := f.Fetch(context.Background(), &Request{URL: &url.URL{Scheme: "gopher", Host: "x"}}); err == nil {
		t.Fatal("fetched gopher:")
	}
}

// pages serves a set of pages by URL.
func pages(m map[string]string) Fetcher {
	return FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		s, ok := m[r.URL.String()]
		if !ok {
			return &Response{URL: r.URL, Status: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &Response{URL: r.URL, Status: 200, ContentType: "text/html", Charset: fixtureCharset("text/html", s), Body: io.NopCloser(strings.NewReader(s))}, nil
	})
}

func update(b *Basic) zp.WebState {
	var s zp.WebState
	b.Update(&s)
	return s
}

func TestBasicNavigation(t *testing.T) {
	b := NewBasic(BasicOptions{Fetcher: pages(map[string]string{
		"https://e.com/a": `<title>A</title><p>Go to <a href="/b">B</a> or <a href="mailto:x@e.com">mail</a>.</p>`,
		"https://e.com/b": `<title>B</title><p>Here.</p>`,
	})})
	woken := make(chan bool, 64)
	b.Notify(func() { woken <- true })
	b.Load("https://e.com/a")
	if !b.WaitLoaded(time.Second) {
		t.Fatal("not loaded")
	}
	s := update(b)
	if s.Title != "A" || s.URL != "https://e.com/a" || s.Loading || s.CanBack || len(woken) == 0 {
		t.Fatalf("loaded a: %+v", s)
	}
	var titled bool
	for _, e := range s.Effects {
		titled = titled || e == zp.WebTitleChanged{Title: "A"}
	}
	if !titled {
		t.Fatalf("effects %v", s.Effects)
	}

	// Following the link (without painting: the layout's links are
	// what Paint placed, so follow directly).
	b.follow("https://e.com/b", false)
	b.WaitLoaded(time.Second)
	if s := update(b); s.Title != "B" || !s.CanBack {
		t.Fatalf("followed: %+v", s)
	}
	b.Back()
	b.WaitLoaded(time.Second)
	if s := update(b); s.Title != "A" || !s.CanForward {
		t.Fatalf("back: %+v", s)
	}
	// Mail and new windows are the app's.
	b.follow("mailto:x@e.com", false)
	b.follow("https://e.com/b", true)
	s = update(b)
	if len(s.Effects) != 2 || s.Effects[0] != (zp.WebOpenRequested{URL: "mailto:x@e.com"}) || s.Effects[1] != (zp.WebOpenRequested{URL: "https://e.com/b", NewWindow: true}) {
		t.Fatalf("asked: %v", s.Effects)
	}
	// A missing page: an error shown, and reported.
	b.Load("https://e.com/none")
	b.WaitLoaded(time.Second)
	s = update(b)
	var failed bool
	for _, e := range s.Effects {
		if l, ok := e.(zp.WebLoaded); ok && l.Err != "" {
			failed = true
		}
	}
	if !failed || s.Title != "Can't load the page" {
		t.Fatalf("404: %+v", s)
	}
}

func TestBasicNeverPanics(t *testing.T) {
	u, _ := url.Parse("https://e.com/")
	for _, src := range []string{"", "<", "<p", "</p></p></div>", "<table><td>x<tr><li>y", "<pre>\n\n</pre>",
		"<a href=':::'>x</a>", "<base href='::'>", strings.Repeat("<div>", 5000) + "deep", "<br><br><hr><hr>"} {
		parseBasic(strings.NewReader(src), u, "") // may fail (x/net/html stops at 512 deep), mustn't panic
	}
}
