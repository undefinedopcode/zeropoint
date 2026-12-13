package web

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// docNow is the document the engine has now.
func (z *Zero) docNow() *zeroDoc {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.doc
}

// eventually waits for cond, for a second at most.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

func TestZeroProgressive(t *testing.T) {
	defer func(d time.Duration) { earlyShow = d }(earlyShow)
	earlyShow = 20 * time.Millisecond
	pr, pw := io.Pipe()
	z := NewZero(ZeroOptions{Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		return &Response{URL: r.URL, Status: 200, ContentType: "text/html", Body: pr}, nil
	})})
	z.Load("https://e.com/slow")
	fmt.Fprintf(pw, "<title>Slow</title><p id=a>%s</p>", strings.Repeat("first part ", 100))
	// What's come shows, while it's still loading.
	eventually(t, "the first part shown", func() bool { d := z.docNow(); return d != nil && d.partial })
	if s := zupdate(z); !s.Loading || s.Title != "Slow" {
		t.Fatalf("partly: %+v", s)
	}
	z.relayout()
	z.scrollY = 40
	fmt.Fprintf(pw, "<p id=b>%s</p>", strings.Repeat("the rest ", 2000))
	pw.Close()
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	d := z.docNow()
	if d.partial || d.dom.ByID("b") == nil {
		t.Fatal("the whole page didn't come")
	}
	z.relayout()
	if z.scrollY != 40 {
		t.Errorf("the whole page lost the place: %v", z.scrollY)
	}
}

// TestZeroProgressiveNavigatedOnce: a page shown in part, then whole,
// is one navigation in the console, however often the part is laid out.
func TestZeroProgressiveNavigatedOnce(t *testing.T) {
	defer func(d time.Duration) { earlyShow = d }(earlyShow)
	earlyShow = 20 * time.Millisecond
	pr, pw := io.Pipe()
	z := NewZero(ZeroOptions{Scripts: true, Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		return &Response{URL: r.URL, Status: 200, ContentType: "text/html", Charset: "utf-8", Body: pr}, nil
	})})
	z.Load("https://e.com/slow")
	fmt.Fprintf(pw, "<p>%s</p>", strings.Repeat("first part ", 100))
	eventually(t, "the first part shown", func() bool { d := z.docNow(); return d != nil && d.partial })
	for range 5 {
		z.relayout()
	}
	fmt.Fprintf(pw, "<p>the rest</p>")
	pw.Close()
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.relayout()
	n := 0
	for _, e := range z.ConsoleSince(0) {
		if e.Level == "nav" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d navigations logged, want 1", n)
	}
}

func TestZeroLateSheet(t *testing.T) {
	defer func(d time.Duration) { sheetWait = d }(sheetWait)
	sheetWait = 30 * time.Millisecond
	release := make(chan struct{})
	z := NewZero(ZeroOptions{Fetcher: FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
		if strings.HasSuffix(r.URL.Path, ".css") {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return &Response{URL: r.URL, Status: 200, ContentType: "text/css", Body: io.NopCloser(strings.NewReader("p{color:rgb(9,8,7)}"))}, nil
		}
		return &Response{URL: r.URL, Status: 200, ContentType: "text/html",
			Body: io.NopCloser(strings.NewReader(`<link rel=stylesheet href=s.css><p id=p>x`))}, nil
	})})
	z.Load("https://e.com/")
	// The page shows without the sheet once it's waited long enough.
	if !z.WaitLoaded(time.Second) {
		t.Fatal("held back by a slow sheet")
	}
	z.relayout()
	if c := style.Of(z.cur.dom.ByID("p")); c.Color.String() == "rgb(9, 8, 7)" {
		t.Fatal("styled before the sheet came")
	}
	close(release)
	eventually(t, "the late sheet applied", func() bool {
		z.relayout()
		c := style.Of(z.cur.dom.ByID("p"))
		return c != nil && c.Color.String() == "rgb(9, 8, 7)"
	})
}

func TestZeroBackRestoresScroll(t *testing.T) {
	long := `<title>%s</title><p style="height:5000px">long</p><a id=l href="%s">next</a>`
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"https://e.com/a": fmt.Sprintf(long, "A", "/b"),
		"https://e.com/b": fmt.Sprintf(long, "B", "/a"),
	})})
	z.Load("https://e.com/a")
	z.WaitLoaded(time.Second)
	z.relayout()
	z.scrollTo(1234)
	z.follow("https://e.com/b", false)
	z.WaitLoaded(time.Second)
	z.relayout()
	if z.scrollY != 0 {
		t.Fatalf("a new page starts at %v", z.scrollY)
	}
	z.scrollTo(300)
	z.Back()
	z.WaitLoaded(time.Second)
	z.relayout()
	if z.scrollY != 1234 {
		t.Errorf("back to %v, not 1234", z.scrollY)
	}
	z.Forward()
	z.WaitLoaded(time.Second)
	z.relayout()
	if z.scrollY != 300 {
		t.Errorf("forward to %v, not 300", z.scrollY)
	}
}

func TestParseRefresh(t *testing.T) {
	for in, want := range map[string]string{
		"5":                  "5|",
		"0; url=next.html":   "0|next.html",
		"0;URL='a b.html'":   "0|a b.html",
		"3, http://e.com/x":  "3|http://e.com/x",
		"1.5 ; url = \"/y\"": "1.5|/y",
		"soon":               "bad",
	} {
		secs, target, ok := parseRefresh(in)
		got := fmt.Sprintf("%g|%s", secs, target)
		if !ok {
			got = "bad"
		}
		if got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestZeroMetaRefreshAndBase(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"https://e.com/old": `<meta http-equiv=refresh content="0; url=new"><title>Old</title>`,
		"https://e.com/new": `<base href="https://cdn.e.com/dir/"><title>New</title><a id=l href="page">x</a>`,
	})})
	z.Load("https://e.com/old")
	z.WaitLoaded(time.Second)
	eventually(t, "redirected", func() bool {
		z.relayout()
		return zupdate(z).Title == "New" && !z.loadingNow() && z.resolve("page") == "https://cdn.e.com/dir/page"
	})
	z.mu.Lock()
	n := z.hist.Len()
	cur, _ := z.hist.Current()
	z.mu.Unlock()
	if n != 1 || cur.URL != "https://e.com/new" {
		t.Errorf("a redirect replaces the entry: %d entries, at %s", n, cur.URL)
	}
	if got := z.resolve("page"); got != "https://cdn.e.com/dir/page" {
		t.Errorf("<base>: %s", got)
	}
}

func TestZeroBrowserKeys(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"https://e.com/a": `<title>A</title>`, "https://e.com/b": `<title>B</title>`,
	})})
	z.Load("https://e.com/a")
	z.WaitLoaded(time.Second)
	z.relayout()
	z.follow("https://e.com/b", false)
	z.WaitLoaded(time.Second)
	z.relayout()
	press := func(k zp.Key, m zp.Mods) {
		if !z.Key(zp.WebKey{Key: k, Mods: m, Pressed: true}) {
			t.Errorf("key %x not taken", k)
		}
		z.WaitLoaded(time.Second)
		z.relayout()
	}
	press(zp.KeyLeft, zp.ModAlt)
	if s := z.Status(); s.Title != "A" || !s.CanForward {
		t.Fatalf("Alt+Left: %+v", s)
	}
	press(zp.KeyRight, zp.ModAlt)
	if s := z.Status(); s.Title != "B" {
		t.Fatalf("Alt+Right: %+v", s)
	}
	press(zp.KeyF5, 0)
	if s := z.Status(); s.Title != "B" || s.Loading {
		t.Fatalf("F5: %+v", s)
	}
}
