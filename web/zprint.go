package web

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/pdf"
	"github.com/undefinedopcode/zeropoint/web/internal/pdfw"
)

// Printing: the page is styled for paper (@media print) and laid out as
// wide as a sheet's room, broken into sheets, and written as a PDF, which
// an app saves or gives to a printer; then it's laid out for the window
// again. A page may ask to be printed (window.print): the app's Dialogs
// has that as a Dialog of kind "print", and calls Print while it's open.

// PrintOptions are how a page is printed. Sizes are in points (72 to the
// inch).
type PrintOptions struct {
	// W and H are the paper's size, as it's turned: 595×842 is A4 upright.
	W, H float64
	// Margins are round what's printed: top, right, bottom and left.
	Margins [4]float64
	// Scale is how large the page is drawn (0: 1, its own size). One too
	// wide for the paper is made smaller still, down to two thirds.
	Scale float64
	// Backgrounds prints backgrounds, not only text and pictures.
	Backgrounds bool
	// Headers puts the date and title, the address and the sheet's number
	// in the margins.
	Headers bool
	// Sheets are those wanted, from 1 (nil: all).
	Sheets []int
	// IgnorePage goes by W, H and Margins whatever the page's @page says.
	IgnorePage bool
}

// Printed is a page printed.
type Printed struct {
	PDF   []byte
	Title string
	// Count is how many sheets the page takes (not only those wanted).
	Count int
	// W and H are the paper's size, which may be the page's own choice:
	// OwnSize, and OwnMargins, say it is.
	W, H                float64
	OwnSize, OwnMargins bool
	// File says it's a PDF the page shows, as it came: none of
	// PrintOptions apply, Sheets neither.
	File bool
}

// The most a page may be widened, and so drawn smaller, to fit (Chrome's).
const printShrink = 1.5

// printDPI is what's drawn as pixels is drawn at, by the CSS pixel (96
// to the inch).
const printScale = 3

var errNoPage = errors.New("web: there's no page to print")

// Print prints the page as shown. It waits for pictures the page holds
// back till they're near the view, so it's called on a goroutine of its
// own.
//
// A page is told once it's to be printed (beforeprint), however often it
// is (to show how it'll look, with one choice and another); call
// DonePrinting after the last.
func (z *Zero) Print(o PrintOptions) (*Printed, error) {
	if o.W <= 0 || o.H <= 0 {
		o.W, o.H = 595.276, 841.89
	}
	if o.Scale <= 0 {
		o.Scale = 1
	}
	o.Scale = max(0.1, min(o.Scale, 5))
	var out *Printed
	var err error
	until := time.Now().Add(8 * time.Second)
	for first := true; ; first = false {
		more := false
		ok := z.printJob(func(t *Zero) {
			if t.page == nil && t.viewed.ts == nil { // (not shown yet)
				t.layoutIn(text.New(1024, nil), 1024, 768)
			}
			if t.cur == nil || t.page == nil || t.viewed.ts == nil {
				err = errNoPage
				return
			}
			if t.cur.pdf != nil {
				out, err = t.printPDF()
				return
			}
			if first {
				t.wantLazy()
			}
			if more = t.picturesComing() && time.Now().Before(until); !more {
				out, err = t.printNow(o)
			}
		})
		if !ok {
			return nil, errors.New("web: the page is busy")
		}
		if !more {
			return out, err
		}
		time.Sleep(60 * time.Millisecond)
	}
}

// DonePrinting tells the page it's been printed, or isn't to be after all
// (afterprint). (One that asked to be is told once its dialog's closed.)
func (z *Zero) DonePrinting() {
	z.printJob(func(t *Zero) { t.donePrinting() })
}

func (z *Zero) donePrinting() {
	if d := z.cur; d != nil && d.printed {
		d.printed = false
		z.tellPrint(z.scriptsOn(), "afterprint")
	}
}

func (z *Zero) tellPrint(e *scriptEnv, typ string) {
	if e != nil && !e.closed {
		e.fire(windowKey{}, &jsEvent{typ: typ, kind: "Event", trusted: true})
	}
}

// printJob runs f with the page to print, on its goroutine: while it
// waits for its own print dialog, there.
func (z *Zero) printJob(f func(t *Zero)) bool {
	ds := &z.dialogs
	ds.mu.Lock()
	jobs, of, ended := ds.jobs, ds.printing, ds.ended
	ds.mu.Unlock()
	if jobs != nil {
		done := make(chan struct{})
		select {
		case jobs <- func() { defer close(done); f(of) }:
			<-done
			return true
		case <-ended: // (closed meanwhile)
		}
	}
	return z.call(60*time.Second, func() { f(z) })
}

// wantLazy has the pictures held back till they're near fetched.
func (z *Zero) wantLazy() {
	d := z.cur
	e := z.scriptsOn()
	if !d.dom.HoldLazy || e == nil || e.d != d {
		return
	}
	var held []*dom.Node
	eachShown(d.dom.Root, func(n *dom.Node) {
		if n.Tag == "img" && !n.Near && layout.Lazy(n) {
			held = append(held, n)
		}
	})
	for _, n := range held {
		e.startLazy(n)
	}
}

// eachShown calls f for the elements under n, those in shadow trees too.
func eachShown(n *dom.Node, f func(*dom.Node)) {
	var in func(n *dom.Node)
	in = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.Next {
			if c.Type == dom.ElementNode {
				f(c)
			}
			in(c)
		}
	}
	in(n)
	for _, r := range n.ShadowRoots() {
		in(r)
	}
}

// picturesComing says whether pictures the page shows are still to come.
func (z *Zero) picturesComing() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	for _, im := range z.images {
		if im.layout && !im.done {
			return true
		}
	}
	return false
}

// printPDF prints a PDF being viewed: as it is.
func (z *Zero) printPDF() (*Printed, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	for _, p := range z.pdfs {
		if p.of == z.cur && len(p.doc.Sizes) > 0 {
			s := p.doc.Sizes[0]
			return &Printed{PDF: p.doc.Data(), Title: z.cur.title, Count: len(p.doc.Sizes), W: s.W, H: s.H, OwnSize: true, OwnMargins: true, File: true}, nil
		}
	}
	return nil, errNoPage
}

// printNow prints the page, and puts it back as it was.
func (z *Zero) printNow(o PrintOptions) (*Printed, error) {
	d, ts := z.cur, z.viewed.ts
	e := z.scriptsOn()
	if !d.printed {
		d.printed = true
		z.tellPrint(e, "beforeprint")
	}
	if z.cur != d || z.page == nil {
		return nil, errNoPage
	}
	was, sx, sy := z.laid, z.scrollX, z.scrollY
	lay := func(w, h float32) {
		d.memo.Reset()
		z.motionOf(d).quiet = true // (nothing's to move for it)
		d.needs.add(dueLayout)
		v := was
		v.w, v.h = w, h
		z.layoutDoc(d, v)
	}
	z.printing = true
	defer func() {
		z.printing, z.floatDown = false, nil
		lay(was.w, was.h)
		z.viewed = was
		z.viewed.img = z.laid.img
		z.scrollX, z.scrollY = sx, sy
		if e != nil && !e.closed {
			e.mediaChanges()
		}
		z.redraw()
	}()

	p := &Printed{Title: d.title, W: o.W, H: o.H}
	if d.title == "" {
		p.Title = pathBase(d.url)
	}
	m := o.Margins
	d.styler = nil
	d.styler = z.newStyler(d, was.w, was.h, false, d.sheets.arrived().get)
	if !o.IgnorePage {
		p.ownPage(d.styler.Pages, &m)
	}
	// k is the points to a CSS pixel.
	k := 0.75 * o.Scale
	cw, ch := (p.W-m[1]-m[3])/k, (p.H-m[0]-m[2])/k
	if cw < 10 || ch < 10 {
		return nil, errors.New("web: the margins leave no room on the paper")
	}
	lay(float32(cw), float32(ch))
	if z.page == nil {
		return nil, errNoPage
	}
	if over := float64(z.page.Width) / cw; over > 1.001 {
		over = min(over, printShrink)
		k, cw, ch = k/over, cw*over, ch*over
		lay(float32(cw), float32(ch))
	}
	if e != nil && len(e.mqls) > 0 {
		e.mediaChanges() // (scripts may set the page up for it)
		lay(float32(cw), float32(ch))
	}
	ch = math.Floor(ch) // (what starts a sheet is at a whole pixel: none of it's on the one before)
	pd := z.page.Paginate(float32(ch))
	for range 5 { // (floats that went to the next sheet: what's beside them there makes room)
		if len(pd.Down) == 0 {
			break
		}
		down := maps.Clone(z.floatDown)
		if down == nil {
			down = map[*dom.Node]float32{}
		}
		for n, by := range pd.Down {
			down[n] += by
		}
		z.floatDown = down
		lay(float32(cw), float32(ch))
		pd = z.page.Paginate(float32(ch))
	}
	pg := z.page
	pg.Theme, pg.Host = nil, nil
	pg.Field = z.printField
	pd.Backgrounds = o.Backgrounds
	d.memo.Reset() // (its boxes have been moved)
	p.Count = pd.Count

	var links []layout.Link
	var as []*dom.Node
	eachShown(d.dom.Root, func(n *dom.Node) {
		if linkHref(n) != "" {
			as = append(as, n)
		}
	})
	links = pg.Links(as)

	doc := pdfw.New(p.Title)
	z.painting, z.drawScale = true, printScale
	defer func() { z.painting = false }()
	now := time.Now()
	z.now = now
	for i := range pd.Count {
		if o.Sheets != nil && !slices.Contains(o.Sheets, i+1) {
			continue
		}
		l := &render.List{Vector: true}
		pt := canvasx.NewPainter(l, ts, float32(cw), float32(ch), printScale, now, true).(*zp.Painter)
		pg.PaintSheet(pt, i, zeroPaint{z})
		parts := []pdfw.Part{{List: l, X: m[3], Y: m[0], W: cw * k, H: ch * k, K: k / printScale}}
		if o.Headers {
			parts = append(parts, z.printEdges(ts, p, m, i+1, now))
		}
		var ls []pdfw.Link
		for _, at := range links {
			if u := z.resolve(linkHref(at.Node)); at.Sheet == i && (strings.HasPrefix(u, "http") || strings.HasPrefix(u, "mailto:")) {
				ls = append(ls, pdfw.Link{X: m[3] + float64(at.X)*k, Y: m[0] + float64(at.Y)*k, W: float64(at.W) * k, H: float64(at.H) * k, URL: u})
			}
		}
		doc.AddPage(p.W, p.H, parts, ls)
	}
	p.PDF = doc.Bytes()
	return p, nil
}

// printEdges is what's in the margins of sheet n: the date, title,
// address and number.
func (z *Zero) printEdges(ts *text.System, p *Printed, m [4]float64, n int, now time.Time) pdfw.Part {
	l := &render.List{Vector: true}
	w, h := float32(p.W/0.75), float32(p.H/0.75) // (in CSS pixels)
	pt := canvasx.NewPainter(l, ts, w, h, printScale, now, true).(*zp.Painter)
	st := zp.TextStyle{Font: "sans-serif", Size: 10, Color: zp.RGB(70, 70, 70)}
	const in = 24
	fit := func(s string, room float32) string {
		r := []rune(s)
		for len(r) > 0 {
			if tw, _ := pt.MeasureText(string(r), st); tw <= room {
				break
			} else {
				r = r[:max(0, min(len(r)-1, int(float32(len(r))*room/tw)))]
			}
		}
		if len(r) < len([]rune(s)) {
			return strings.TrimSpace(string(r)) + "…"
		}
		return s
	}
	line := func(y float32, left, mid, right string) {
		pt.Text(in, y, left, st)
		if mid != "" {
			mid = fit(mid, w/2)
			tw, _ := pt.MeasureText(mid, st)
			pt.Text((w-tw)/2, y, mid, st)
		}
		tw, _ := pt.MeasureText(right, st)
		pt.Text(w-in-tw, y, right, st)
	}
	_, lh := pt.MeasureText("X", st)
	if t := float32(m[0] / 0.75); t >= lh {
		line((t-lh)/2, now.Format("2 Jan 2006 15:04"), p.Title, "")
	}
	if b := float32(m[2] / 0.75); b >= lh {
		u := ""
		if z.cur != nil {
			u = z.cur.hereURL().Redacted()
		}
		line(h-(b+lh)/2, fit(u, w*0.75), "", fmt.Sprintf("%d/%d", n, p.Count))
	}
	return pdfw.Part{List: l, W: p.W, H: p.H, K: 0.75 / printScale}
}

// printField is how a field stands, to print it.
func (z *Zero) printField(n *dom.Node) (text string, on, ok bool) {
	f := z.fieldAt(n)
	if f == nil {
		return "", false, false
	}
	v := z.form.value(f)
	switch f.kind {
	case fieldPassword:
		return strings.Repeat("•", len([]rune(v.text))), false, true
	case fieldText, fieldTextArea:
		return v.text, false, true
	}
	return "", f.n.IsChecked(), true
}

// ------------------------------------------------------------- @page --

// paperSizes are @page's named sizes, in points.
var paperSizes = map[string][2]float64{
	"a5": {mm(148), mm(210)}, "a4": {mm(210), mm(297)}, "a3": {mm(297), mm(420)},
	"b5": {mm(176), mm(250)}, "b4": {mm(250), mm(353)}, "jis-b5": {mm(182), mm(257)}, "jis-b4": {mm(257), mm(364)},
	"letter": {612, 792}, "legal": {612, 1008}, "ledger": {792, 1224},
}

func mm(v float64) float64 { return v * 72 / 25.4 }

// pageLength is an absolute length in points.
func pageLength(t css.Token) (float64, bool) {
	if t.Kind == css.Number && t.Num == 0 {
		return 0, true
	}
	if t.Kind != css.Dimension {
		return 0, false
	}
	unit, ok := map[string]float64{"px": 0.75, "pt": 1, "pc": 12, "in": 72, "cm": 72 / 2.54, "mm": 72 / 25.4, "q": 72 / 101.6}[strings.ToLower(t.Unit)]
	return t.Num * unit, ok
}

// ownPage takes what the page's @page rules say of all its sheets: their
// size, and the margins m.
func (p *Printed) ownPage(rules []css.PageRule, m *[4]float64) {
	for _, r := range rules {
		if r.Selector != "" {
			continue
		}
		for _, d := range r.Decls {
			var ls []float64
			var ids []string
			ok := true
			for _, t := range d.Value {
				if t.Kind == css.Whitespace {
					continue
				}
				if t.Kind == css.Ident {
					ids = append(ids, strings.ToLower(t.Value))
				} else if v, is := pageLength(t); is {
					ls = append(ls, v)
				} else if t.Kind == css.Percentage && strings.HasPrefix(d.Name, "margin") {
					ls = append(ls, t.Num/100*p.W)
				} else {
					ok = false
				}
			}
			if !ok {
				continue
			}
			switch side := slices.Index([]string{"margin-top", "margin-right", "margin-bottom", "margin-left"}, d.Name); {
			case side >= 0 && len(ls) == 1:
				m[side], p.OwnMargins = max(0, ls[0]), true
			case d.Name == "margin" && len(ls) >= 1 && len(ls) <= 4 && len(ids) == 0:
				of := [4][4]int{{0, 0, 0, 0}, {0, 1, 0, 1}, {0, 1, 2, 1}, {0, 1, 2, 3}}[len(ls)-1]
				for i := range m {
					m[i] = max(0, ls[of[i]])
				}
				p.OwnMargins = true
			case d.Name == "size":
				w, h := p.W, p.H
				own := false
				switch {
				case len(ls) > 0 && len(ids) == 0 && ls[0] > 0:
					w, h, own = ls[0], ls[len(ls)-1], true
				case len(ls) == 0:
					for _, id := range ids {
						if s, is := paperSizes[id]; is {
							w, h, own = s[0], s[1], true
						}
					}
					if slices.Contains(ids, "landscape") {
						w, h, own = max(w, h), min(w, h), true
					} else if slices.Contains(ids, "portrait") {
						w, h, own = min(w, h), max(w, h), true
					}
				}
				if own && h > 0 && w <= 14400 && h <= 14400 { // (as large as a PDF's may be)
					p.W, p.H, p.OwnSize = w, h, true
				}
			}
		}
	}
}

// ------------------------------------------------------------ preview --

// PDFFile is a PDF opened to show its pages (what's to be printed, say),
// apart from any page. It may be used from any goroutine, but one that
// draws a window: drawing a page can take a while.
type PDFFile struct{ doc *pdf.Doc }

// OpenPDF opens a PDF. Close it after.
func OpenPDF(data []byte) (*PDFFile, error) {
	doc, err := pdf.Open(data, "", pdfCache())
	if err != nil {
		return nil, err
	}
	return &PDFFile{doc}, nil
}

// Pages is how many pages it has.
func (f *PDFFile) Pages() int { return len(f.doc.Sizes) }

// Size is page i's (from 0), in points.
func (f *PDFFile) Size(i int) (w, h float64) { return f.doc.Sizes[i].W, f.doc.Sizes[i].H }

// Picture draws page i, w pixels wide.
func (f *PDFFile) Picture(i, w int) (*image.RGBA, error) {
	s := f.doc.Sizes[i]
	return f.doc.Render(i, w, max(1, int(math.Round(float64(w)*s.H/s.W))))
}

// Close frees it.
func (f *PDFFile) Close() { f.doc.Close() }
