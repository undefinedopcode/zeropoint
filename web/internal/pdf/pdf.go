// Package pdf reads PDF documents with PDFium, Chrome's PDF engine, run
// as WebAssembly: a document's code reaches nothing but the bytes it's
// given and, to read, the system's fonts.
//
// PDFium is BSD-3-Clause and Apache-2.0; go-pdfium, which has it built
// (updated about monthly: keep it current, for its security fixes), MIT.
package pdf

import (
	"context"
	"errors"
	"image"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	perrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// ErrPassword is a document that needs a password (or another one).
var ErrPassword = errors.New("the PDF is locked with a password")

// errClosed is a document used after Close.
var errClosed = errors.New("the PDF is closed")

// maxDocs is how many documents may be open at once, over all pages.
const maxDocs = 16

// maxMemory is the most memory a document may have, in 64KB pages.
const maxMemory = 1 << 30 / (64 << 10)

var (
	engineMu sync.Mutex
	engine   pdfium.Pool
)

// start is the engine, compiled the first time (a second or two; with a
// cacheDir, the next run needn't).
func start(cacheDir string) (pdfium.Pool, error) {
	engineMu.Lock()
	defer engineMu.Unlock()
	if engine != nil {
		return engine, nil
	}
	// (WithCloseOnContextDone for its returns to Go from loops, not to stop
	// them: a garbage collection has to wait for compiled code to return,
	// and everything else waits for the collection)
	cfg := wazero.NewRuntimeConfig().WithMemoryLimitPages(maxMemory).WithCloseOnContextDone(true).
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling)
	if cacheDir != "" {
		if c, err := wazero.NewCompilationCacheWithDir(cacheDir); err == nil {
			cfg = cfg.WithCompilationCache(c)
		}
	}
	p, err := webassembly.Init(webassembly.Config{
		Context:       experimental.WithCompilationWorkers(context.Background(), min(runtime.NumCPU(), 8)),
		MaxIdle:       1,
		MaxTotal:      maxDocs,
		RuntimeConfig: cfg,
		FSConfig:      fonts(),
		Stdout:        io.Discard,
		Stderr:        io.Discard,
	})
	if err != nil {
		return nil, err
	}
	engine = p
	return p, nil
}

// fonts are the folders PDFium looks for fonts in (for text whose fonts
// the document hasn't), the system's, to read only. By default the
// library would give it the whole disk.
func fonts() wazero.FSConfig {
	fs := wazero.NewFSConfig()
	dirs := [][2]string{{"/usr/share/fonts", "/usr/share/fonts"}, {"/usr/local/share/fonts", "/usr/local/share/fonts"}}
	if runtime.GOOS == "darwin" {
		dirs = [][2]string{{"/System/Library/Fonts", "/usr/share/fonts"}, {"/Library/Fonts", "/usr/local/share/fonts"}}
	}
	for _, d := range dirs {
		if st, err := os.Stat(d[0]); err == nil && st.IsDir() {
			fs = fs.WithReadOnlyDirMount(d[0], d[1])
		}
	}
	return fs
}

// Size is a page's, in points (1/72 inch), as it's shown (turned).
type Size struct{ W, H float64 }

// Rect is a part of a page, in points from its top left.
type Rect struct{ X, Y, W, H float64 }

// Run is a stretch of a page's text on one line.
type Run struct {
	Text string
	Rect
}

// Link is a part of a page that leads somewhere: to a URL, or else to a
// page of the document (from 0).
type Link struct {
	Rect
	URL  string
	Page int
}

// Doc is an open document. Its methods may be called from any goroutine
// (they take turns).
type Doc struct {
	Title string
	Sizes []Size

	mu   sync.Mutex
	in   pdfium.Pdfium
	doc  references.FPDF_DOCUMENT
	data []byte // (the document reads from it while it's open)
}

// Open reads a document, with its password if it has one.
func Open(data []byte, password, cacheDir string) (*Doc, error) {
	p, err := start(cacheDir)
	if err != nil {
		return nil, err
	}
	in, err := p.GetInstance(20 * time.Second)
	if err != nil {
		return nil, err
	}
	d := &Doc{in: in, data: data}
	req := &requests.OpenDocument{File: &d.data}
	if password != "" {
		req.Password = &password
	}
	o, err := in.OpenDocument(req)
	if err != nil {
		in.Close()
		if errors.Is(err, perrors.ErrPassword) {
			err = ErrPassword
		}
		return nil, err
	}
	d.doc = o.Document
	n, err := in.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.doc})
	if err != nil {
		in.Close()
		return nil, err
	}
	d.Sizes = make([]Size, n.PageCount)
	for i := range d.Sizes {
		d.Sizes[i] = Size{612, 792}
		if s, err := in.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{Document: d.doc, Index: i}); err == nil && s.Width > 0 && s.Height > 0 {
			d.Sizes[i] = Size{s.Width, s.Height}
		}
	}
	if t, err := in.FPDF_GetMetaText(&requests.FPDF_GetMetaText{Document: d.doc, Tag: "Title"}); err == nil {
		d.Title = strings.TrimSpace(t.Value)
	}
	return d, nil
}

// Data is the document's file.
func (d *Doc) Data() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.data
}

// Close frees the document, once what it's doing is done.
func (d *Doc) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.in != nil {
		d.in.Close()
		d.in, d.data = nil, nil
	}
}

func (d *Doc) page(i int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: d.doc, Index: i}}
}

// Render draws page i about w×h pixels large.
func (d *Doc) Render(i, w, h int) (*image.RGBA, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.in == nil {
		return nil, errClosed
	}
	r, err := d.in.RenderPageInPixels(&requests.RenderPageInPixels{Page: d.page(i), Width: w, Height: h,
		RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT, RenderForm: true, Document: &d.doc})
	if err != nil {
		return nil, err
	}
	defer r.Cleanup()
	src, ok := r.Result.RenderedImage.(*image.RGBA)
	if !ok {
		return nil, errors.New("pdf: no picture")
	}
	// (its pixels are the sandbox's memory)
	return &image.RGBA{Pix: append([]byte(nil), src.Pix...), Stride: src.Stride, Rect: src.Rect}, nil
}

// Text is page i's text, in the document's order.
func (d *Doc) Text(i int) ([]Run, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.in == nil {
		return nil, errClosed
	}
	t, err := d.in.GetPageTextStructured(&requests.GetPageTextStructured{Page: d.page(i), Mode: requests.GetPageTextStructuredModeRects})
	if err != nil {
		return nil, err
	}
	runs := make([]Run, 0, len(t.Rects))
	for _, r := range t.Rects {
		s := strings.TrimRight(r.Text, "\r\n\x00")
		b, ok := d.rect(i, r.PointPosition.Left, r.PointPosition.Top, r.PointPosition.Right, r.PointPosition.Bottom)
		if ok && strings.TrimSpace(s) != "" {
			runs = append(runs, Run{s, b})
		}
	}
	return runs, nil
}

// rect is a rectangle in the page's own space (from its bottom left) as
// one in points from its top left, and whether it's on the page.
func (d *Doc) rect(i int, l, t, r, b float64) (Rect, bool) {
	s := d.Sizes[i]
	const k = 1000 // (whole numbers come back: thousandths of a page)
	at := func(x, y float64) (float64, float64, bool) {
		p, err := d.in.FPDF_PageToDevice(&requests.FPDF_PageToDevice{Page: d.page(i), SizeX: int(s.W * k), SizeY: int(s.H * k), PageX: x, PageY: y})
		if err != nil {
			return 0, 0, false
		}
		return float64(p.DeviceX) / k, float64(p.DeviceY) / k, true
	}
	x0, y0, ok := at(l, t)
	x1, y1, ok1 := at(r, b)
	x0, x1, y0, y1 = min(x0, x1), max(x0, x1), min(y0, y1), max(y0, y1)
	return Rect{x0, y0, x1 - x0, y1 - y0}, ok && ok1 && x1 > x0 && y1 > y0 && x1 > 0 && y1 > 0 && x0 < s.W && y0 < s.H && !math.IsNaN(x0+y0+x1+y1)
}

// Links are page i's links.
func (d *Doc) Links(i int) ([]Link, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.in == nil {
		return nil, errClosed
	}
	var ls []Link
	for pos, n := 0, 0; n < 5000; n++ {
		l, err := d.in.FPDFLink_Enumerate(&requests.FPDFLink_Enumerate{Page: d.page(i), StartPos: pos})
		if err != nil || l.Link == nil {
			break
		}
		if k, ok := d.link(i, *l.Link); ok {
			ls = append(ls, k)
		}
		if l.NextStartPos == nil || *l.NextStartPos <= pos {
			break
		}
		pos = *l.NextStartPos
	}
	return ls, nil
}

func (d *Doc) link(i int, l references.FPDF_LINK) (Link, bool) {
	r, err := d.in.FPDFLink_GetAnnotRect(&requests.FPDFLink_GetAnnotRect{Link: l})
	if err != nil || r.Rect == nil {
		return Link{}, false
	}
	b, ok := d.rect(i, float64(r.Rect.Left), float64(r.Rect.Top), float64(r.Rect.Right), float64(r.Rect.Bottom))
	if !ok {
		return Link{}, false
	}
	k := Link{Rect: b}
	var dest *references.FPDF_DEST
	if t, err := d.in.FPDFLink_GetDest(&requests.FPDFLink_GetDest{Document: d.doc, Link: l}); err == nil {
		dest = t.Dest
	}
	if dest == nil {
		a, err := d.in.FPDFLink_GetAction(&requests.FPDFLink_GetAction{Link: l})
		if err != nil || a.Action == nil {
			return Link{}, false
		}
		if u, err := d.in.FPDFAction_GetURIPath(&requests.FPDFAction_GetURIPath{Document: d.doc, Action: *a.Action}); err == nil && u.URIPath != nil && *u.URIPath != "" {
			k.URL = *u.URIPath
			return k, true
		}
		t, err := d.in.FPDFAction_GetDest(&requests.FPDFAction_GetDest{Document: d.doc, Action: *a.Action})
		if err != nil || t.Dest == nil {
			return Link{}, false
		}
		dest = t.Dest
	}
	p, err := d.in.FPDFDest_GetDestPageIndex(&requests.FPDFDest_GetDestPageIndex{Document: d.doc, Dest: *dest})
	if err != nil || p.Index < 0 || p.Index >= len(d.Sizes) {
		return Link{}, false
	}
	k.Page = p.Index
	return k, true
}
