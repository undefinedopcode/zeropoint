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
//
// Over them is a bar: the page in view, zooming, and saving. The page has
// no scripts: the bar's links and forms are to pdf-do: URLs, which the
// engine acts on itself, on these pages only (pdfDo, pdfForm).

const (
	pdfScheme = "pdf-page:"
	pdfAct    = "pdf-do:"
)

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
func (z *Zero) showPDF(ctx context.Context, u *url.URL, given *givenPDF, w, h float32, dark bool, l *sheetLoader,
	publish func(*zeroDoc) bool) (*zeroDoc, error) {
	l.csp = nil // (the server's policy is for its pages, not ours)
	doc, err := pdf.Open(given.data, given.password, pdfCache())
	if err != nil {
		locked := errors.Is(err, pdf.ErrPassword)
		src := pdfHead(pathBase(u)) + `<div class=no>`
		if locked {
			src += `<form action="` + pdfAct + `unlock" method=post><p>` + html.EscapeString(pathBase(u)) + ` is locked with a password.`
			if given.password != "" {
				src += `<p role=alert>That password isn't right.`
			}
			src += `<p><input type=password name=password aria-label=Password autocomplete=off autofocus> <button>Open</button></form>`
		} else {
			src += `<p>This PDF can't be read: it may be damaged.`
		}
		d, err := z.parseWith(ctx, strings.NewReader(src), u, "text/html", "utf-8", w, h, dark, l)
		if err == nil {
			d.pdf = &pdfText{}
			if locked {
				d.pdf.locked = given.data
			}
		}
		return d, err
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
		d.pdf = &pdfText{id: p.id, sizes: doc.Sizes}
		d.dom.Root.Walk(func(n *dom.Node) bool {
			switch {
			case n.Is(atom.Input):
				d.pdf.page = n
			case n.Is(atom.Output):
				d.pdf.zoom = n
			}
			return !n.Is(atom.Section)
		})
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

	id    string // the PDF's
	sizes []pdf.Size
	// The bar's page number and zoom, what they say, and the scale the
	// pages are set to (0: as wide as they are, or the view if narrower).
	page, zoom *dom.Node
	pageIs     int
	zoomIs     string
	scale      float32

	locked []byte // the PDF, if this is asking for its password
}

// givenPDF is a PDF's data, and its password.
type givenPDF struct {
	data     []byte
	password string
}

// pdfView is how the user has a PDF shown (id's): at a scale (0: as made),
// or as wide as the view.
type pdfView struct {
	id    string
	scale float32
	fit   bool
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

func pdfHead(title string) string {
	return `<!doctype html><meta charset=utf-8><title>` + html.EscapeString(title) + `</title><style>
html { background: #525659; color-scheme: light; scroll-padding-top: 52px }
body { margin: 0; padding: 52px 0 1px; font: 16px sans-serif; color: #fff; width: var(--b, auto); min-width: 100% }
.page { position: relative; contain: paint; margin: 0 auto 12px; max-width: var(--m, calc(100% - 24px)); overflow: hidden; background: #fff; container-type: inline-size;
	box-shadow: 0 1px 5px rgba(0, 0, 0, .5) }
.page > img { position: absolute; left: 0; top: 0; width: 100%; height: 100%; -webkit-user-select: none; user-select: none }
.page span { position: absolute; white-space: pre; line-height: 1; color: transparent; font-family: Helvetica, Arial, sans-serif }
.page a { position: absolute }
.no { padding: 20vh 24px 0; text-align: center }
.no input, .no button { font: inherit; padding: 6px 10px }
.bar { position: fixed; z-index: 1; left: 0; right: 0; top: 0; height: 40px; box-sizing: border-box; padding: 0 12px; display: flex; align-items: center; gap: 4px;
	background: #323639; box-shadow: 0 1px 4px rgba(0, 0, 0, .5); font-size: 13px; white-space: nowrap; -webkit-user-select: none; user-select: none }
.bar b { flex: 1 1 0; min-width: 0; overflow: hidden; text-overflow: ellipsis; font-weight: 500 }
.bar form { margin: 0 12px }
.bar input { width: 44px; box-sizing: border-box; padding: 3px 6px; border: 0; border-radius: 3px; background: #191b1c; color: #fff; font: inherit; text-align: right }
.bar output { min-width: 44px; text-align: center }
.bar a { padding: 5px 10px; border-radius: 4px; color: #fff; text-decoration: none }
.bar a:hover { background: rgba(255, 255, 255, .15) }
@media (max-width: 460px) { .bar b { display: none } .bar { justify-content: center } }
</style>`
}

// pdfHTML is the page that shows p, and the widths of
// each page's lines of text.
func (z *Zero) pdfHTML(ctx context.Context, p *pdfDoc, u *url.URL, text bool) (string, [][]float32) {
	var b strings.Builder
	var widths [][]float32
	b.WriteString(pdfHead(cmp.Or(p.doc.Title, pathBase(u))))
	n := len(p.doc.Sizes)
	fmt.Fprintf(&b, `<div class=bar role=toolbar aria-label="PDF"><b>%s</b><form action="%spage" method=post><input name=page inputmode=numeric autocomplete=off aria-label="Page" value=1> / %d</form>`,
		html.EscapeString(cmp.Or(p.doc.Title, pathBase(u))), pdfAct, n)
	for _, k := range [][3]string{{"out", "Zoom out", "−"}, {"", "", ""}, {"in", "Zoom in", "+"}, {"fit", "Fit to the width", "Fit"}} {
		if k[0] == "" {
			b.WriteString(`<output aria-label=Zoom>100%</output>`)
			continue
		}
		fmt.Fprintf(&b, `<a href="%s%s" title="%s" aria-label="%s" role=button>%s</a>`, pdfAct, k[0], k[1], k[1], k[2])
	}
	if z.downloadFn != nil && z.host == nil {
		b.WriteString(`<a download href="` + html.EscapeString(u.String()) + `">Download</a>`)
	}
	b.WriteString("</div>")
	for i, s := range p.doc.Sizes {
		n := i + 1
		fmt.Fprintf(&b, `<div class=page id="page=%d" role=region aria-label="Page %d of %d" style="width:calc(var(--z, 1) * %.2fpx);aspect-ratio:%.3f/%.3f"><img alt="" src="%s%s/%d">`,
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

// pdfZooms are the scales zooming steps through.
var pdfZooms = []float32{.25, .33, .5, .67, .75, .9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3, 4, 5}

// pdfPageAt is the page across the view's top (from 0), below the bar,
// and how far down it that is, of its height.
func (z *Zero) pdfPageAt(d *zeroDoc) (int, float32) {
	y := z.scrollY + pdfBar
	for i := range d.pdf.sizes {
		if b := z.page.BoxOf(d.dom.ByID("page=" + strconv.Itoa(i+1))); b != nil && b.H > 0 && b.Y+b.H > y {
			return i, max(0, (y-b.Y)/b.H)
		}
	}
	return max(0, len(d.pdf.sizes)-1), 0
}

// pdfBar is how much of the view's top the bar takes, with the space
// under it.
const pdfBar = 52

// pdfScale is how large d's pages are to be: as the user has said.
func (z *Zero) pdfScale(d *zeroDoc, w float32) float32 {
	v := z.pdfShown
	switch {
	case v.id != d.pdf.id:
		return 0
	case !v.fit:
		return v.scale
	}
	widest := 1.0
	for _, s := range d.pdf.sizes {
		widest = max(widest, s.W*96/72)
	}
	return max(0.1, min(5, (w-24)/float32(widest)))
}

// layoutPDF lays d, a PDF's, out as large as it's to be, keeping the
// place in it, with the text of the pages near and its bar's numbers.
func (z *Zero) layoutPDF(d *zeroDoc, ts *text.System, w, h float32, imgGen int) {
	if k := z.pdfScale(d, w); k != d.pdf.scale {
		at, down := -1, float32(0)
		if d == z.cur && z.page != nil {
			at, down = z.pdfPageAt(d)
		}
		d.pdf.scale = k
		css := ""
		if k > 0 {
			css = "--z:" + strconv.FormatFloat(float64(k), 'f', 4, 32) + ";--m:none;--b:max-content"
		}
		d.dom.DocumentElement().SetAttr("style", css)
		z.layoutDoc(d, ts, w, h, imgGen)
		if at >= 0 {
			if b := z.page.BoxOf(d.dom.ByID("page=" + strconv.Itoa(at+1))); b != nil {
				z.scrollTo(b.Y + down*b.H - pdfBar)
				z.scrollToX(z.maxX() / 2)
			}
		}
	}
	if z.page == nil || d != z.cur || len(d.pdf.sizes) == 0 {
		return
	}
	more := z.revealPDF(d, ts)
	at, _ := z.pdfPageAt(d)
	if f := z.fieldAt(d.pdf.page); f != nil && d.pdf.pageIs != at+1 && z.focusEl != d.pdf.page {
		d.pdf.pageIs = at + 1
		setFieldValue(z.form, f, strconv.Itoa(at+1))
		more = true
	}
	if b := z.page.BoxOf(d.dom.ByID("page=" + strconv.Itoa(at+1))); b != nil && d.pdf.zoom != nil {
		if s := strconv.Itoa(int(float64(b.W)/(d.pdf.sizes[at].W*96/72)*100+0.5)) + "%"; s != d.pdf.zoomIs {
			d.pdf.zoomIs = s
			d.pdf.zoom.FirstChild.SetData(s)
			more = true
		}
	}
	if more {
		z.laidW = -1
		z.layoutDoc(d, ts, w, h, imgGen)
	}
}

// pdfDo does what a link of a PDF's bar says, if link is one.
func (z *Zero) pdfDo(link string) bool {
	do, ok := strings.CutPrefix(link, pdfAct)
	d := z.cur
	if !ok || d == nil || d.pdf == nil || d.pdf.id == "" || z.page == nil {
		return false
	}
	at, _ := z.pdfPageAt(d)
	b := z.page.BoxOf(d.dom.ByID("page=" + strconv.Itoa(at+1)))
	if b == nil {
		return true
	}
	now := b.W / float32(d.pdf.sizes[at].W*96/72)
	v := pdfView{id: d.pdf.id, scale: now}
	switch do {
	case "fit":
		v.fit = true
	case "in":
		for _, k := range pdfZooms {
			if k > now*1.02 {
				v.scale = k
				break
			}
		}
	case "out":
		for _, k := range slices.Backward(pdfZooms) {
			if k < now*0.98 {
				v.scale = k
				break
			}
		}
	}
	z.pdfShown = v
	z.laidW = -1
	z.restyled()
	return true
}

// pdfForm takes a form of a PDF's page, if u is to one: the number of a
// page to go to, or a password. (It goes nowhere else.)
func (z *Zero) pdfForm(u *url.URL, post *formPost) bool {
	d := z.cur
	if u.Scheme+":" != pdfAct || post == nil || d == nil || d.pdf == nil {
		return false
	}
	q, _ := url.ParseQuery(string(post.body))
	switch u.Opaque {
	case "page":
		n, err := strconv.Atoi(strings.TrimSpace(q.Get("page")))
		d.pdf.pageIs = 0 // (the number's to say where it is again)
		z.setFocus(nil, false)
		if err == nil && len(d.pdf.sizes) > 0 {
			z.scrollToID("page=" + strconv.Itoa(max(1, min(n, len(d.pdf.sizes)))))
		}
		z.restyled()
	case "unlock":
		if d.pdf.locked != nil && q.Get("password") != "" {
			z.navigate(d.url, "", false, navOpts{pdf: &givenPDF{d.pdf.locked, q.Get("password")}})
		}
	}
	return true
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
