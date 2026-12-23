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
