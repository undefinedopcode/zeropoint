package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/pdf"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// PDFs are shown as pages of the engine's own making: a sheet for each of
// the document's, as wide as it is (or the view, if that's narrower) and
// called page=N (so #page=3 goes there, as in Chrome), with
//
//   - its picture, an image whose URL is pdf-page:DOC/N: drawn by PDFium
//     (web/internal/pdf) on another goroutine, once it's in view, at the
//     size it's shown at, and again at another;
//   - its text, a transparent line over each of the picture's, to select,
//     copy, find and read out, and its links: hidden (so costing nothing)
//     until the page is near the view, or all are looked through.

const pdfScheme = "pdf-page:"

// maxPDF is the largest PDF shown.
const maxPDF = 256 << 20

// pdfEarly is how many pages a PDF is shown before its text is read
// with (reading a page's takes a few ms).
const pdfEarly = 12

// pdfKept is how many pages' pictures are kept besides those shown.
const pdfKept = 6

// maxPDFPixels is the most pixels a page is drawn with: beyond (zoomed
// far in), they're stretched.
const maxPDFPixels = 24 << 20

// pdfDoc is a PDF a document shows.
type pdfDoc struct {
	doc *pdf.Doc
	id  string
	of  *zeroDoc // the document that shows it (the last made)
}

// pdfPage is a page of one, a zeroImage's.
type pdfPage struct {
	doc     *pdf.Doc
	n       int
	next    string // the URL of the page after
	drawing bool
}

func isPDF(ctype string) bool { return ctype == "application/pdf" || ctype == "text/pdf" }

// pdfCache is where PDFium is kept compiled, for all apps.
func pdfCache() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "zeropoint", "pdf")
}

// showPDF makes the document that shows a PDF, publishing it before its
// text is read if it's long.
func (z *Zero) showPDF(ctx context.Context, data []byte, u *url.URL, w, h float32, dark bool, l *sheetLoader,
	publish func(*zeroDoc) bool) (*zeroDoc, error) {
	l.csp = nil // (the server's policy is for its pages, not ours)
	doc, err := pdf.Open(data, "", pdfCache())
	if err != nil {
		why := "This PDF can't be read: it may be damaged."
		if errors.Is(err, pdf.ErrPassword) {
			why = "This PDF is locked with a password."
		}
		return z.parseWith(ctx, strings.NewReader(z.pdfHead(u, pathBase(u))+`<p class=no>`+why), u, "text/html", "utf-8", w, h, dark, l)
	}
	z.mu.Lock()
	z.pdfSeq++
	p := &pdfDoc{doc: doc, id: strconv.Itoa(z.pdfSeq)}
	z.pdfs = append(z.pdfs, p)
	z.mu.Unlock()
	make := func(text bool) (*zeroDoc, error) {
		src, widths := z.pdfHTML(ctx, p, u, text)
		d, err := z.parseWith(ctx, strings.NewReader(src), u, "text/html", "utf-8", w, h, dark, l)
		if err != nil {
			return nil, err
		}
		d.dom.ContentType = "application/pdf"
		d.pdf = &pdfText{}
		if text {
			i := 0
			d.dom.Root.Walk(func(n *dom.Node) bool {
				if n.Is(atom.Section) && i < len(widths) {
					d.pdf.sheets = append(d.pdf.sheets, pdfSheet{n, widths[i]})
					i++
					return false
				}
				return true
			})
		}
		z.mu.Lock()
		p.of = d
		z.mu.Unlock()
		return d, nil
	}
	if len(doc.Sizes) > pdfEarly {
		if d, err := make(false); err == nil {
			publish(d)
		}
	}
	d, err := make(true)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		z.closePDF(p)
		return nil, err
	}
	return d, nil
}

// pdfText is the text over a PDF's pages.
type pdfText struct {
	sheets []pdfSheet // those with text not shown yet
	all    bool       // show all
}

// pdfSheet is a page's text: its element, and the widths of its lines in
// ems, to fit them to.
type pdfSheet struct {
	node   *dom.Node
	widths []float32
}

// pdfsDone closes the PDFs no document shows any more (z.mu held).
func (z *Zero) pdfsDone() {
	z.pdfs = slices.DeleteFunc(z.pdfs, func(p *pdfDoc) bool {
		if p.of == nil || p.of == z.doc || z.doc != nil && z.doc.readerOf == p.of {
			return false
		}
		z.forgetPDF(p)
		return true
	})
}

// closePDF closes one, or (nil) all.
func (z *Zero) closePDF(p *pdfDoc) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.pdfs = slices.DeleteFunc(z.pdfs, func(x *pdfDoc) bool {
		if p != nil && x != p {
			return false
		}
		z.forgetPDF(x)
		return true
	})
}

func (z *Zero) forgetPDF(p *pdfDoc) {
	for u := range z.images {
		if strings.HasPrefix(u, pdfScheme+p.id+"/") {
			delete(z.images, u)
		}
	}
	go p.doc.Close() // (once what it's drawing is drawn)
}

func (z *Zero) pdfHead(u *url.URL, title string) string {
	s := `<!doctype html><meta charset=utf-8><title>` + html.EscapeString(title) + `</title><style>
html { background: #525659; color-scheme: light }
body { margin: 0; padding: 12px 0; font: 16px sans-serif; color: #fff }
.page { position: relative; contain: paint; margin: 0 auto 12px; max-width: calc(100% - 24px); overflow: hidden; background: #fff; container-type: inline-size;
	box-shadow: 0 1px 5px rgba(0, 0, 0, .5) }
.page > img { position: absolute; left: 0; top: 0; width: 100%; height: 100%; -webkit-user-select: none; user-select: none }
.page span { position: absolute; white-space: pre; line-height: 1; color: transparent; font-family: Helvetica, Arial, sans-serif }
.page a { position: absolute }
.no { margin: 20vh 24px; text-align: center }
.save { position: fixed; z-index: 1; right: 16px; top: 16px; padding: 6px 12px; border-radius: 6px; background: rgba(32, 33, 36, .85); color: #fff;
	font-size: 13px; text-decoration: none; -webkit-user-select: none; user-select: none }
.save:hover { background: #000 }
</style>`
	if z.downloadFn != nil && z.host == nil {
		s += `<a class=save download href="` + html.EscapeString(u.String()) + `">Download</a>`
	}
	return s
}

// pdfHTML is the page that shows p, and the widths of
// each page's lines of text.
func (z *Zero) pdfHTML(ctx context.Context, p *pdfDoc, u *url.URL, text bool) (string, [][]float32) {
	var b strings.Builder
	var widths [][]float32
	b.WriteString(z.pdfHead(u, cmp.Or(p.doc.Title, pathBase(u))))
	for i, s := range p.doc.Sizes {
		n := i + 1
		fmt.Fprintf(&b, `<div class=page id="page=%d" role=region aria-label="Page %d of %d" style="width:%.2fpx;aspect-ratio:%.3f/%.3f"><img alt="" src="%s%s/%d">`,
			n, n, len(p.doc.Sizes), s.W*96/72, s.W, s.H, pdfScheme, p.id, n)
		if text && ctx.Err() == nil {
			b.WriteString("<section hidden>")
			var ws []float32
			runs, _ := p.doc.Text(i)
			for _, r := range pdfLines(runs) {
				fmt.Fprintf(&b, `<span style="left:%.3f%%;top:%.3f%%;font-size:%.3fcqw">%s</span>`,
					r.X/s.W*100, r.Y/s.H*100, r.H/s.W*100, html.EscapeString(r.Text))
				ws = append(ws, float32(r.W/r.H))
			}
			widths = append(widths, ws)
			links, _ := p.doc.Links(i)
			for _, k := range links {
				to := fmt.Sprintf("#page=%d", k.Page+1)
				if k.URL != "" {
					if to = pdfLink(k.URL); to == "" {
						continue
					}
				}
				fmt.Fprintf(&b, `<a href="%s" style="left:%.3f%%;top:%.3f%%;width:%.3f%%;height:%.3f%%"></a>`,
					html.EscapeString(to), k.X/s.W*100, k.Y/s.H*100, k.W/s.W*100, k.H/s.H*100)
			}
			b.WriteString("</section>")
		}
		b.WriteString("</div>")
	}
	return b.String(), widths
}

// pdfLink is a document's link as one to follow, or "": only to the web
// and mail (not a script, or a file).
func pdfLink(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return u.String()
	case "":
		if strings.HasPrefix(u.Path, "www.") {
			return "https://" + u.String()
		}
	}
	return ""
}

// pdfLines joins the runs that go on along a line: a document may place
// each word, or letter, by itself.
func pdfLines(runs []pdf.Run) []pdf.Run {
	var ls []pdf.Run
	for _, r := range runs {
		if len(ls) > 0 {
			l := &ls[len(ls)-1]
			h := max(l.H, r.H)
			gap := r.X - (l.X + l.W)
			top, end := min(l.Y, r.Y), max(l.Y+l.H, r.Y+r.H)
			// (side by side, about as large, and next to each other)
			if end-top < 1.4*h && min(l.H, r.H) > 0.4*h && gap > -0.3*h && gap < 0.8*h {
				if gap > 0.12*h && !strings.HasSuffix(l.Text, " ") && !strings.HasPrefix(r.Text, " ") {
					l.Text += " "
				}
				l.Text += r.Text
				l.Y, l.H, l.W = top, end-top, max(l.W, r.X+r.W-l.X)
				continue
			}
		}
		ls = append(ls, r)
	}
	return ls
}

// revealPDF shows the text of d's pages near the view (or all), and
// reports whether there's more to lay out.
func (z *Zero) revealPDF(d *zeroDoc, ts *text.System) bool {
	if d.pdf == nil || len(d.pdf.sheets) == 0 || z.page == nil {
		return false
	}
	any := false
	d.pdf.sheets = slices.DeleteFunc(d.pdf.sheets, func(s pdfSheet) bool {
		if !d.pdf.all {
			b := z.page.BoxOf(s.node.Parent)
			if b == nil || b.Y > z.scrollY+2*z.laidH || b.Y+b.H < z.scrollY-z.laidH {
				return false
			}
		}
		s.fit(ts)
		s.node.RemoveAttr("hidden")
		any = true
		return true
	})
	return any
}

// wholePDF shows the text of all a PDF's pages, to look through.
func (z *Zero) wholePDF() {
	if d := z.cur; d != nil && d.pdf != nil && len(d.pdf.sheets) > 0 && z.viewTS != nil {
		d.pdf.all = true
		z.layoutIn(z.viewTS, z.viewW, z.viewH)
	}
}

// fit spaces the letters of the page's lines of text out (or in), for
// each to be as long as the line in the picture under it.
func (s pdfSheet) fit(ts *text.System) {
	const size = 64
	st := layout.TextStyle(style.Font{Families: []string{"Helvetica", "Arial", "sans-serif"}, Size: size, Weight: 400, Style: "normal", Stretch: 100}, nil)
	i := 0
	for n := s.node.FirstChild; n != nil && i < len(s.widths); n = n.Next {
		t := n.FirstChild
		if !n.Is(atom.Span) {
			continue
		}
		if t != nil {
			if b, k := ts.Shape(t.Data, st), utf8.RuneCountInString(t.Data); len(b.Lines) > 0 && k > 0 {
				by := (s.widths[i] - b.Lines[0].Width/size) / float32(k)
				n.SetAttr("style", n.Attr("style")+";letter-spacing:"+strconv.FormatFloat(float64(by), 'f', 4, 32)+"em")
			}
		}
		i++
	}
}

// pdfImage makes im the page at u of a PDF shown (z.mu held).
func (z *Zero) pdfImage(im *zeroImage, u string) {
	im.done = true
	id, n, _ := strings.Cut(strings.TrimPrefix(u, pdfScheme), "/")
	i, err := strconv.Atoi(n)
	for _, p := range z.pdfs {
		if p.id == id && err == nil && i >= 1 && i <= len(p.doc.Sizes) {
			s := p.doc.Sizes[i-1]
			im.w, im.h = max(1, int(s.W*96/72+0.5)), max(1, int(s.H*96/72+0.5))
			im.pdf = &pdfPage{doc: p.doc, n: i - 1}
			if i < len(p.doc.Sizes) {
				im.pdf.next = pdfScheme + id + "/" + strconv.Itoa(i+1)
			}
		}
	}
}

// pdfPixels is the page im is, for painting at w×h device pixels: what's
// drawn of it now (at another size, say, or nil), while it's drawn on
// another goroutine (z.mu held).
func (z *Zero) pdfPixels(im *zeroImage, w, h int) *zp.ImageData {
	w, h = max(w, 1), max(h, 1)
	if k := math.Sqrt(maxPDFPixels / (float64(w) * float64(h))); k < 1 {
		w, h = max(1, int(float64(w)*k)), max(1, int(float64(h)*k))
	}
	var now *zp.ImageData
	if len(im.sized) > 0 {
		now = im.sized[0].data
		if a := im.sized[0]; max(a.w-w, w-a.w, a.h-h, h-a.h) <= 1 { // (or as near as rounding)
			return now
		}
	}
	if !im.pdf.drawing {
		im.pdf.drawing = true
		go z.drawPDF(im, w, h, true)
	}
	return now
}

// drawPDF draws a page, and (ahead) the next after it.
func (z *Zero) drawPDF(im *zeroImage, w, h int, ahead bool) {
	var pic *image.RGBA
	z.mu.Lock()
	// (scrolled past while others were drawn: not now)
	skip := ahead && im.used+3 < z.frames0
	z.mu.Unlock()
	if !skip {
		pic, _ = im.pdf.doc.Render(im.pdf.n, w, h)
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	im.pdf.drawing = false
	if skip {
		return
	}
	if pic == nil { // (one it can't draw stays as it is)
		pic = image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	im.sized = []sizedImage{{w, h, zp.NewImage(pic)}}
	z.dropPDFPictures()
	z.paintGen++
	z.notify()
	if !ahead || im.pdf.next == "" {
		return
	}
	nx := z.images[im.pdf.next]
	if nx == nil {
		nx = z.newImage(im.pdf.next)
	}
	if nx.pdf != nil && !nx.pdf.drawing && len(nx.sized) == 0 {
		nx.pdf.drawing = true
		s, t := im.pdf.doc.Sizes[im.pdf.n], im.pdf.doc.Sizes[nx.pdf.n]
		k := float64(w) / s.W
		go z.drawPDF(nx, max(1, int(math.Ceil(t.W*k))), max(1, int(math.Ceil(t.H*k))), false)
	}
}

// dropPDFPictures forgets the pictures of the pages longest out of view
// (z.mu held).
func (z *Zero) dropPDFPictures() {
	var ims []*zeroImage
	for _, im := range z.images {
		if im.pdf != nil && len(im.sized) > 0 && im.used+3 < z.frames0 {
			ims = append(ims, im)
		}
	}
	if len(ims) <= pdfKept {
		return
	}
	slices.SortFunc(ims, func(a, b *zeroImage) int { return cmp.Compare(b.used, a.used) })
	for _, im := range ims[pdfKept:] {
		im.sized = nil
	}
}
