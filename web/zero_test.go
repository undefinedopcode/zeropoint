package web

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func zupdate(z *Zero) zp.WebState {
	var s zp.WebState
	z.Update(&s)
	return s
}

func TestZeroNavigation(t *testing.T) {
	var sheets []string
	f := pages(map[string]string{
		"https://e.com/a":       `<title>A</title><link rel=stylesheet href="s.css"><p id="p">Go to <a href="/b">B</a>.</p>`,
		"https://e.com/b":       `<title>B</title><p>Here.</p>`,
		"https://e.com/s.css":   `p { color: rgb(1, 2, 3) }`,
		"https://e.com/doc.txt": `x`,
	})
	z := NewZero(ZeroOptions{Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		if strings.HasSuffix(r.URL.Path, ".css") {
			sheets = append(sheets, r.URL.String())
		}
		return f.Fetch(ctx, r)
	})})
	woken := make(chan bool, 64)
	z.Notify(func() { woken <- true })
	z.Load("https://e.com/a")
	if !z.WaitLoaded(time.Second) {
		t.Fatal("not loaded")
	}
	s := zupdate(z)
	if s.Title != "A" || s.URL != "https://e.com/a" || s.Loading || len(woken) == 0 {
		t.Fatalf("loaded: %+v", s)
	}
	// Its style sheet was loaded, and applies.
	z.mu.Lock()
	d := z.doc
	z.mu.Unlock()
	d.styler.Compute(d.dom)
	if c := style.Of(d.dom.ByID("p")); len(sheets) != 1 || c == nil || c.Color.String() != "rgb(1, 2, 3)" {
		t.Fatalf("sheets %v, style %v", sheets, c)
	}

	z.follow("https://e.com/b", false)
	z.WaitLoaded(time.Second)
	if s := zupdate(z); s.Title != "B" || !s.CanBack {
		t.Fatalf("followed: %+v", s)
	}
	z.Back()
	z.WaitLoaded(time.Second)
	if s := zupdate(z); s.Title != "A" || !s.CanForward {
		t.Fatalf("back: %+v", s)
	}
	z.follow("mailto:x@e.com", false)
	z.follow("https://e.com/b", true)
	s = zupdate(z)
	if len(s.Effects) != 2 || s.Effects[0] != (zp.WebOpenRequested{URL: "mailto:x@e.com"}) ||
		s.Effects[1] != (zp.WebOpenRequested{URL: "https://e.com/b", NewWindow: true}) {
		t.Fatalf("asked: %v", s.Effects)
	}
	// An anchor in the page stays in it.
	z.follow("https://e.com/a#p", false)
	if s := zupdate(z); s.Loading || s.URL != "https://e.com/a#p" {
		t.Fatalf("anchor: %+v", s)
	}

	z.Load("https://e.com/none")
	z.WaitLoaded(time.Second)
	s = zupdate(z)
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

func TestZeroFollow(t *testing.T) {
	z := NewZero(ZeroOptions{
		Fetcher: pages(map[string]string{"file:///d/a.html": `<a href="b.html">b</a>`}),
		Follow:  func(u string) bool { return false },
	})
	z.Load("file:///d/a.html")
	z.WaitLoaded(time.Second)
	zupdate(z)
	z.follow("file:///d/b.html", false)
	if s := zupdate(z); len(s.Effects) != 1 || s.Effects[0] != (zp.WebOpenRequested{URL: "file:///d/b.html"}) {
		t.Fatalf("effects %v", s.Effects)
	}
}

func TestZeroImages(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	png.Encode(&buf, img)
	z := NewZero(ZeroOptions{Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		if r.URL.Path == "/i.png" {
			return &Response{URL: r.URL, Status: 200, ContentType: "image/png", Body: io.NopCloser(bytes.NewReader(buf.Bytes()))}, nil
		}
		return &Response{URL: r.URL, Status: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	})})
	woken := make(chan bool, 64)
	z.Notify(func() { woken <- true })
	for _, u := range []string{"https://e.com/i.png", "https://e.com/missing.png",
		"data:image/png;base64," + encode64(buf.Bytes())} {
		if _, _, ok := z.image(u); ok {
			t.Fatalf("%s known before it's fetched", u)
		}
	}
	end := time.Now().Add(2 * time.Second)
	for z.ImagesPending() > 0 && time.Now().Before(end) {
		time.Sleep(5 * time.Millisecond)
	}
	if w, h, ok := z.image("https://e.com/i.png"); !ok || w != 3 || h != 2 || z.painted("https://e.com/i.png") == nil {
		t.Fatalf("image: %v %v %v", w, h, ok)
	}
	if _, _, ok := z.image("https://e.com/missing.png"); ok {
		t.Fatal("a missing image has a size")
	}
	if w, _, ok := z.image("data:image/png;base64," + encode64(buf.Bytes())); !ok || w != 3 {
		t.Fatal("data: URL image")
	}
	if len(woken) == 0 {
		t.Fatal("images arriving don't wake the view")
	}
}

func encode64(b []byte) string {
	const a = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var sb strings.Builder
	for i := 0; i < len(b); i += 3 {
		var v uint32
		n := min(3, len(b)-i)
		for j := range 3 {
			v <<= 8
			if j < n {
				v |= uint32(b[i+j])
			}
		}
		for j := range 4 {
			if j <= n {
				sb.WriteByte(a[v>>(18-6*j)&63])
			} else {
				sb.WriteByte('=')
			}
		}
	}
	return sb.String()
}

func TestZeroTextAndImagesAsPages(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		ct := "text/plain"
		if strings.HasSuffix(r.URL.Path, ".png") {
			ct = "image/png"
		}
		if strings.HasSuffix(r.URL.Path, ".bin") {
			ct = "application/octet-stream"
		}
		return &Response{URL: r.URL, Status: 200, ContentType: ct, Body: io.NopCloser(strings.NewReader("a <b> c"))}, nil
	})})
	z.Load("https://e.com/t.txt")
	z.WaitLoaded(time.Second)
	if pre := z.doc.dom.Body().FirstElement(); pre == nil || pre.Tag != "pre" || pre.TextContent() != "a <b> c" {
		t.Fatalf("text: %v", pre)
	}
	z.Load("https://e.com/i.png")
	z.WaitLoaded(time.Second)
	if img := z.doc.dom.Body().FirstElement(); img == nil || img.Tag != "img" || img.Attr("src") != "https://e.com/i.png" {
		t.Fatalf("image: %v", img)
	}
	z.Load("https://e.com/x.bin")
	z.WaitLoaded(time.Second)
	if s := zupdate(z); s.Title != "Can't load the page" {
		t.Fatalf("binary: %v", s.Title)
	}
}
