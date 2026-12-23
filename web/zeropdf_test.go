package web

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/pdf"
)

// pdfSite is a site with a PDF of two pages, the second turned: "Hello
// PDF" and "second" on each, a link to the web and one to page 2 on the
// first.
func pdfSite(t *testing.T) *site {
	b, err := os.ReadFile("testdata/two.pdf")
	if err != nil {
		t.Fatal(err)
	}
	is := http.Header{"Content-Type": {"application/pdf"}, "Content-Security-Policy": {"default-src 'none'"}}
	return &site{pages: map[string]string{"https://v.test/two.pdf": string(b), "https://v.test/bad.pdf": "no PDF", "https://v.test/": `<!doctype html><p>page
<embed id=e src=two.pdf><object id=o data=/two.pdf type=application/pdf></object><embed id=x src=a.swf>`},
		heads: map[string]http.Header{"https://v.test/two.pdf": is, "https://v.test/bad.pdf": is}}
}

func TestPDF(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pdfSite(t), Download: func(*Download) string { t.Error("downloaded"); return "" }})
	defer z.Close()
	z.Load("https://v.test/two.pdf")
	if !z.WaitLoaded(20 * time.Second) { // (PDFium's compiled, the first time)
		t.Fatal("not loaded")
	}
	z.relayout()
	if s := z.Status(); s.Title != "A test" {
		t.Errorf("title %q", s.Title)
	}
	b := z.page.BoxOf(z.cur.dom.ByID("page=1"))
	if b == nil || b.W < 266 || b.W > 267 || b.H < 399 || b.H > 401 { // 200×300 points
		t.Fatalf("page 1's box is %+v", b)
	}
	if b := z.page.BoxOf(z.cur.dom.ByID("page=2")); b == nil || b.W < 399 || b.W > 401 {
		t.Errorf("page 2's box is %+v", b)
	}
	if n := z.Find("hello pdf"); n != 2 {
		t.Errorf("found %d", n)
	}
	z.SelectAll()
	if s := z.SelectedText(); !strings.Contains(s, "Hello PDF") || !strings.Contains(s, "second") {
		t.Errorf("selected %q", s)
	}
	html := z.cur.dom.Root.HTML(true)
	for _, w := range []string{`href="https://e.com/x"`, `href="#page=2"`} {
		if !strings.Contains(html, w) {
			t.Errorf("no %s", w)
		}
	}
	// its picture, drawn at the size asked for, and again at another
	for _, w := range []int{200, 400} {
		u := pdfScheme + z.pdfs[0].id + "/1"
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			im := z.painted(u, w, w*3/2)
			if im != nil {
				if gw, gh, pix := im.Pixels(); gw == w {
					if p := pix[(gh-10)*gw*4+20*4:]; p[0] != 255 || p[1] != 0 {
						t.Errorf("the red box is %v", p[:4])
					}
					break
				}
			}
			if time.Now().After(end) {
				t.Fatalf("not drawn %d wide", w)
			}
		}
	}
	doc := z.pdfs[0].doc
	z.Load("https://v.test/bad.pdf")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.relayout()
	z.SelectAll()
	if s := z.SelectedText(); !strings.Contains(s, "can't be read") {
		t.Errorf("a bad one shows %q", s)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := doc.Text(0); err != nil {
			break // closed, as the page has gone
		}
		if time.Now().After(end) {
			t.Fatal("the PDF is open still")
		}
	}
	if len(z.pdfs) != 0 {
		t.Errorf("%d PDFs kept", len(z.pdfs))
	}
}

// An <embed> and an <object> with a PDF show it, as an <iframe> does.
func TestPDFEmbedded(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pdfSite(t)})
	defer z.Close()
	z.Load("https://v.test/")
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.relayout()
		if len(z.frames) == 2 {
			n := 0
			for _, f := range z.frames {
				if f.child.cur != nil && f.child.cur.pdf != nil {
					n++
				}
			}
			if n == 2 {
				return
			}
		}
	}
	t.Errorf("%d frames, and not both with PDFs", len(z.frames))
}

func TestPDFLines(t *testing.T) {
	r := func(s string, x, y, w float64) pdf.Run {
		return pdf.Run{Text: s, Rect: pdf.Rect{X: x, Y: y, W: w, H: 10}}
	}
	var got []string
	for _, l := range pdfLines([]pdf.Run{r("a", 0, 0, 5), r("b", 5, 0, 5), r("word", 13, 1, 20), r("far", 90, 0, 10), r("next", 0, 12, 10)}) {
		got = append(got, l.Text)
	}
	if s := strings.Join(got, "|"); s != "ab word|far|next" {
		t.Errorf("lines %q", s)
	}
}

func TestPDFLink(t *testing.T) {
	for in, want := range map[string]string{"https://a.b/c": "https://a.b/c", "mailto:x@y.z": "mailto:x@y.z", "www.a.b": "https://www.a.b",
		"javascript:alert(1)": "", "file:///etc/passwd": "", "data:text/html,x": "", "x.pdf": ""} {
		if got := pdfLink(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// The bar over a PDF: its page number and zoom follow the view, and say
// where to go.
func TestPDFBar(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pdfSite(t)})
	defer z.Close()
	z.Load("https://v.test/two.pdf")
	if !z.WaitLoaded(20 * time.Second) {
		t.Fatal("not loaded")
	}
	z.layoutIn(testText, 800, 300)
	page := func() string { return z.form.value(z.fieldAt(z.cur.pdf.page)).text }
	width := func() int { return int(z.page.BoxOf(z.cur.dom.ByID("page=1")).W + 0.5) }
	say := func(what, pg, zoom string, w int) {
		t.Helper()
		z.layoutIn(testText, 800, 300)
		if s := z.page.Text(z.page.All()); !strings.Contains(s, zoom) {
			t.Errorf("%s: the bar shows %q", what, s)
		}
		if page() != pg || z.cur.pdf.zoomIs != zoom || width() != w {
			t.Errorf("%s: page %s at %s, %d wide; want %s at %s, %d", what, page(), z.cur.pdf.zoomIs, width(), pg, zoom, w)
		}
	}
	say("first", "1", "100%", 267)
	z.follow("pdf-do:in", false)
	say("in", "1", "110%", 293)
	z.follow("pdf-do:out", false)
	z.follow("pdf-do:out", false)
	z.layoutIn(testText, 800, 300)
	z.follow("pdf-do:out", false)
	say("out", "1", "90%", 240)
	f := z.fieldAt(z.cur.pdf.page)
	z.form.value(f).text = "2"
	z.submitNow(f, nil)
	say("page 2", "2", "90%", 240)
	z.follow("pdf-do:fit", false)
	say("fit", "2", "194%", 517) // the widest, page 2, is 400 of 800-24
	z.form.value(f).text = "99"
	z.submitNow(f, nil)
	say("page 99", "2", "194%", 517)
	if u := z.Status().URL; !strings.HasPrefix(u, "https://v.test/two.pdf") {
		t.Errorf("gone to %s", u)
	}
	// on another page, such links do nothing here
	z.Load("https://v.test/")
	z.WaitLoaded(5 * time.Second)
	z.relayout()
	if z.pdfDo("pdf-do:in") {
		t.Error("a web page's link was taken")
	}
}

func TestPDFLocked(t *testing.T) {
	b, err := os.ReadFile("testdata/locked.pdf")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{"https://v.test/l.pdf": string(b)}, heads: map[string]http.Header{"https://v.test/l.pdf": {"Content-Type": {"application/pdf"}}}}
	z := NewZero(ZeroOptions{Fetcher: s})
	defer z.Close()
	z.Load("https://v.test/l.pdf")
	try := func(pass string) {
		t.Helper()
		if !z.WaitLoaded(20 * time.Second) {
			t.Fatal("not loaded")
		}
		z.relayout()
		if pass == "" {
			return
		}
		if z.cur.pdf == nil || z.cur.pdf.locked == nil {
			t.Fatal("not asking for a password")
		}
		for _, f := range z.form.fields {
			if f.kind == fieldPassword {
				z.form.value(f).text = pass
				z.submitNow(f, nil)
			}
		}
	}
	try("wrong")
	try("")
	z.SelectAll()
	if s := z.SelectedText(); !strings.Contains(s, "isn't right") {
		t.Errorf("a wrong password: %q", s)
	}
	try("opensesame")
	try("")
	if n := z.Find("hello pdf"); n != 2 {
		t.Errorf("unlocked, found %d", n)
	}
	if len(s.asked) != 1 {
		t.Errorf("%d requests", len(s.asked))
	}
	if u := z.Status().URL; u != "https://v.test/l.pdf" || z.hist.CanBack() {
		t.Errorf("at %s, back %v", u, z.hist.CanBack())
	}
}
