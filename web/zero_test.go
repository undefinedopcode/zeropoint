package web

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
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
	if w, h, ok := z.image("https://e.com/i.png"); !ok || w != 3 || h != 2 || z.painted("https://e.com/i.png", 3, 2) == nil {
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

func TestZeroSVGAndAnimatedImages(t *testing.T) {
	// A two-frame GIF, 4x3, and an SVG 20x10.
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	g := &gif.GIF{Delay: []int{10, 30}}
	for i := range 2 {
		f := image.NewPaletted(image.Rect(0, 0, 4, 3), pal)
		for p := range f.Pix {
			f.Pix[p] = uint8(i)
		}
		g.Image = append(g.Image, f)
	}
	var gb bytes.Buffer
	if err := gif.EncodeAll(&gb, g); err != nil {
		t.Fatal(err)
	}
	svgSrc := `<svg xmlns="http://www.w3.org/2000/svg" width="20" height="10"><rect width="20" height="10" fill="#0f0"/></svg>`
	z := NewZero(ZeroOptions{Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		switch r.URL.Path {
		case "/a.gif":
			return &Response{URL: r.URL, Status: 200, ContentType: "image/gif", Body: io.NopCloser(bytes.NewReader(gb.Bytes()))}, nil
		case "/s.svg":
			return &Response{URL: r.URL, Status: 200, ContentType: "image/svg+xml", Body: io.NopCloser(strings.NewReader(svgSrc))}, nil
		case "/v.svg": // a view box alone: no size, a ratio
			return &Response{URL: r.URL, Status: 200, ContentType: "image/svg+xml", Body: io.NopCloser(strings.NewReader(
				`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 29 29"><rect width="29" height="29"/></svg>`))}, nil
		}
		return &Response{URL: r.URL, Status: 200, ContentType: "image/png", Body: io.NopCloser(strings.NewReader("not a png"))}, nil
	})})
	for _, u := range []string{"https://e.com/a.gif", "https://e.com/s.svg", "https://e.com/v.svg", "https://e.com/bad.png"} {
		z.image(u)
	}
	for end := time.Now().Add(2 * time.Second); z.ImagesPending() > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if w, h, ok := z.image("https://e.com/s.svg"); !ok || w != 20 || h != 10 {
		t.Errorf("svg size %v %v %v", w, h, ok)
	}
	if r, sizeless := (zeroPaint{z}).Sizeless("https://e.com/v.svg"); !sizeless || r != 1 {
		t.Errorf("a view box alone: sizeless %v, ratio %v", sizeless, r)
	}
	if _, sizeless := (zeroPaint{z}).Sizeless("https://e.com/s.svg"); sizeless {
		t.Error("an SVG with a width and height has a size")
	}
	if d := z.painted("https://e.com/s.svg", 40, 20); d == nil || func() bool { w, _ := d.Size(); return w != 40 }() {
		t.Error("an SVG is drawn at the size it's shown")
	}
	if w, _, ok := z.image("https://e.com/bad.png"); ok || w >= 0 {
		t.Errorf("an undecodable image: %v %v (want a negative width)", w, ok)
	}
	if w, _, ok := (zeroPaint{z}).Natural("https://e.com/bad.png"); ok || w >= 0 {
		t.Errorf("painting's view of it: %v %v", w, ok)
	}
	// The frame shown is the one for the time since animation started.
	z.animStart = time.Unix(100, 0)
	z.now = z.animStart.Add(50 * time.Millisecond)
	first := z.painted("https://e.com/a.gif", 4, 3)
	z.now = z.animStart.Add(200 * time.Millisecond)
	second := z.painted("https://e.com/a.gif", 4, 3)
	if first == nil || second == nil || first == second || !z.animating {
		t.Errorf("animated GIF frames: %p %p animating %v", first, second, z.animating)
	}
}
