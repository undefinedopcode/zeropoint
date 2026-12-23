package web

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/gif"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// zeroImage is an image a page shows: a bitmap (or an animated GIF's
// frames), or an SVG drawn at the sizes it's shown at.
type zeroImage struct {
	w, h int
	done bool
	// layout: the layout has asked for its size, so its arriving changes
	// the layout (a background image's doesn't).
	layout bool

	data *zp.ImageData

	// from is where it came from (after redirects, or the URL of a
	// service worker's answer); swType, that answer's type: both say
	// whether it taints a canvas.
	from   *url.URL
	swType string

	frames []*zp.ImageData
	delays []time.Duration
	total  time.Duration

	svg   *svg.Doc
	sized []sizedImage // the latest sizes it was drawn at
	// sizeless: it has no size of its own (an SVG with at most a view
	// box), and w×h is the default; ratio is its ratio, if any.
	sizeless bool
	ratio    float32

	// waiters are told when it's loaded (or couldn't be): scripts'
	// images, for their load events.
	waiters []func(w, h int, ok bool)
	// used is the frame (z.frames0) it was last asked for in.
	used uint64
	// waiting: an SVG's drawn without an image of its that hadn't
	// arrived, when z.imagesDone was waitedAt; drawn again once more have.
	waiting  bool
	waitedAt uint64

	pdf *pdfPage // a PDF's page, drawn at the sizes it's shown at (sized)
}

type sizedImage struct {
	w, h int
	data *zp.ImageData
}

// image is an image's natural size for layout, fetching it the first
// time it's asked for.
func (z *Zero) image(u string) (w, h int, ok bool) {
	if layout.IsVideoURL(u) {
		return z.videoNatural(u)
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	if im == nil {
		im = z.newImage(u)
		im.layout = true
	}
	im.used = z.frames0
	if !im.layout {
		im.layout = true
	}
	if im.done && im.w <= 0 {
		return -1, 0, false // couldn't be loaded
	}
	return im.w, im.h, im.done && im.w > 0
}

// imageThen calls f once the image at u has loaded (or couldn't be),
// fetching it if no one has: on another goroutine, or this one if it's
// here already.
func (z *Zero) imageThen(u string, f func(w, h int, ok bool)) {
	z.mu.Lock()
	im := z.images[u]
	if im == nil {
		im = z.newImage(u)
	}
	if im.done {
		w, h := im.w, im.h
		z.mu.Unlock()
		f(w, h, w > 0)
		return
	}
	im.waiters = append(im.waiters, f)
	z.mu.Unlock()
}

// imageWhen is imageThen for an image to load only when it's shown
// (loading=lazy): it's not fetched for this.
func (z *Zero) imageWhen(u string, f func(w, h int, ok bool)) {
	z.mu.Lock()
	if z.images[u] != nil {
		z.mu.Unlock()
		z.imageThen(u, f)
		return
	}
	if z.lazyImages == nil {
		z.lazyImages = map[string][]func(w, h int, ok bool){}
	}
	z.lazyImages[u] = append(z.lazyImages[u], f)
	z.mu.Unlock()
}

// corsLet notes that the server lets a crossorigin <img> have the image at
// u: one that couldn't be had without CORS is asked for again.
func (z *Zero) corsLet(u string, cred bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.corsImages == nil {
		z.corsImages = map[string]bool{}
	}
	z.corsImages[u] = cred
	if im := z.images[u]; im != nil && im.done && im.w <= 0 {
		delete(z.images, u)
		z.imgGen++
		z.paintGen++
	}
}

// imagesCome has layout count the images that have come since the last
// frame, for scripts told of one to see its size.
func (z *Zero) imagesCome() {
	z.mu.Lock()
	z.lastImg = z.imgGen
	z.mu.Unlock()
}

// sizeless says whether the image at u has no natural size of its own.
func (z *Zero) sizeless(u string) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	return im != nil && im.done && im.sizeless
}

// natural is the image at u's natural size, if it's loaded.
func (z *Zero) natural(u string) (w, h int, ok bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if im := z.images[u]; im != nil && im.done && im.w > 0 {
		return im.w, im.h, true
	}
	return 0, 0, false
}

func (z *Zero) fetchImage(s string, im *zeroImage, ref *url.URL) {
	finish := func(set func()) {
		z.mu.Lock()
		im.done = true
		z.imagesDone++
		if set != nil {
			set()
		}
		if im.layout {
			z.imgGen++ // laid out again
		}
		z.paintGen++
		z.notify()
		waiters, w, h := im.waiters, im.w, im.h
		im.waiters = nil
		z.mu.Unlock()
		for _, f := range waiters {
			f(w, h, w > 0)
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		finish(nil)
		return
	}
	var data []byte
	ctype := ""
	if u.Scheme == "data" {
		data, err = dataURL(s)
		if i := strings.IndexAny(u.Opaque, ";,"); i >= 0 {
			ctype = u.Opaque[:i]
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), loadLimit)
		defer cancel()
		var r *Response
		// (an element's, laid out or waited for, or a background's)
		by := "css"
		z.mu.Lock()
		if im.layout || len(im.waiters) > 0 {
			by = "img"
		}
		z.mu.Unlock()
		ask := func() (cors bool) {
			q := &Request{URL: u, Referrer: ref, Dest: "image", by: by}
			z.mu.Lock()
			cred, cors := z.corsImages[s]
			z.mu.Unlock()
			if cors && ref != nil {
				q.Mode, q.Anonymous, q.Header = "cors", !cred, http.Header{"Origin": {origin(ref)}}
			}
			r, err = fetchVia(ctx, z.fetch, q)
			return cors
		}
		if !ask() && err != nil {
			z.mu.Lock()
			_, let := z.corsImages[s] // (since it was asked for)
			z.mu.Unlock()
			if let {
				ask()
			}
		}
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(r.Body, 32<<20))
			r.Body.Close()
			ctype = r.ContentType
			z.mu.Lock()
			im.from, im.swType = r.URL, r.swType
			z.mu.Unlock()
		}
	}
	if err != nil {
		finish(nil)
		return
	}
	if isSVG(ctype, u.Path, data) {
		doc, err := svg.Parse(data)
		if err != nil {
			finish(nil)
			return
		}
		finish(func() { im.setSVG(doc, z.svgShape, z.svgPictures(im, false)) })
		return
	}
	if g, err := gif.DecodeAll(bytes.NewReader(data)); err == nil && len(g.Image) > 1 {
		frames, delays := gifFrames(g)
		finish(func() {
			im.frames, im.delays = frames, delays
			for _, d := range delays {
				im.total += d
			}
			im.data = frames[0]
			im.w, im.h = g.Config.Width, g.Config.Height
			if im.w == 0 || im.h == 0 {
				b := g.Image[0].Bounds()
				im.w, im.h = b.Dx(), b.Dy()
			}
		})
		return
	}
	img, _, err := decodeImage(data)
	if err != nil {
		finish(nil)
		return
	}
	finish(func() {
		b := img.Bounds()
		im.data = zp.NewImage(img)
		im.w, im.h = b.Dx(), b.Dy()
	})
}

func isSVG(ctype, path string, data []byte) bool {
	if strings.Contains(ctype, "svg") {
		return true
	}
	if strings.HasSuffix(strings.ToLower(path), ".svg") {
		return true
	}
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	t := strings.TrimSpace(string(head))
	return (strings.HasPrefix(t, "<?xml") || strings.HasPrefix(t, "<svg") || strings.HasPrefix(t, "<!--")) &&
		strings.Contains(string(data[:min(len(data), 4096)]), "<svg")
}

// gifFrames composes an animated GIF's frames (each drawn over the last
// as its disposal says) and their delays.
func gifFrames(g *gif.GIF) ([]*zp.ImageData, []time.Duration) {
	w, h := g.Config.Width, g.Config.Height
	if w == 0 || h == 0 {
		b := g.Image[0].Bounds()
		w, h = b.Max.X, b.Max.Y
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	var frames []*zp.ImageData
	var delays []time.Duration
	for i, fr := range g.Image {
		var prev *image.RGBA
		disposal := byte(0)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			prev = image.NewRGBA(canvas.Bounds())
			copy(prev.Pix, canvas.Pix)
		}
		draw.Draw(canvas, fr.Bounds(), fr, fr.Bounds().Min, draw.Over)
		snap := image.NewRGBA(canvas.Bounds())
		copy(snap.Pix, canvas.Pix)
		frames = append(frames, zp.NewImage(snap))
		d := time.Duration(0)
		if i < len(g.Delay) {
			d = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		if d < 20*time.Millisecond {
			d = 100 * time.Millisecond // as browsers treat 0 and 1
		}
		delays = append(delays, d)
		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, fr.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(canvas.Pix, prev.Pix)
		}
	}
	return frames, delays
}

// painted is an image's pixels for painting at about w×h device pixels
// (an SVG is drawn at that size), fetching it the first time it's asked
// for (background images aren't asked for by the layout); nil until it's
// arrived.
func (z *Zero) painted(u string, w, h int) *zp.ImageData {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	if im == nil {
		if im = z.newImage(u); !im.done {
			return nil
		}
	}
	im.used = z.frames0
	switch {
	case im.pdf != nil:
		return z.pdfPixels(im, w, h)
	case im.svg != nil:
		w, h = max(1, min(w, 4096)), max(1, min(h, 4096))
		if im.waiting && im.waitedAt != z.imagesDone {
			im.sized, im.waiting = nil, false
		}
		for i, s := range im.sized {
			if s.w == w && s.h == h {
				if i > 0 { // most recent first
					copy(im.sized[1:i+1], im.sized[:i])
					im.sized[0] = s
				}
				return s.data
			}
		}
		im.waiting = false // (until it's drawn without one)
		d := zp.NewImageRGBA(w, h, z.renderSVG(im.svg, w, h))
		im.waitedAt = z.imagesDone
		im.sized = append([]sizedImage{{w, h, d}}, im.sized...)
		if len(im.sized) > 4 {
			im.sized = im.sized[:4]
		}
		return d
	case len(im.frames) > 0:
		z.animating = true
		t := time.Duration(z.now.Sub(z.animStart)) % im.total
		for i, d := range im.delays {
			if t < d {
				return im.frames[i]
			}
			t -= d
		}
		return im.frames[len(im.frames)-1]
	}
	return im.data
}

// ImagesPending says how many images are still loading.
func (z *Zero) ImagesPending() int {
	z.mu.Lock()
	defer z.mu.Unlock()
	n := 0
	for _, im := range z.images {
		if !im.done {
			n++
		}
	}
	return n
}

// zeroPaint gives painting the page's images.
type zeroPaint struct{ z *Zero }

func (p zeroPaint) Natural(u string) (w, h float32, ok bool) {
	z := p.z
	if layout.IsCanvasURL(u) {
		if ce := z.canvasImage(u); ce != nil && ce.bmp.W > 0 && ce.bmp.H > 0 {
			return float32(ce.bmp.W), float32(ce.bmp.H), true
		}
		return 0, 0, false // nothing drawn: nothing to show
	}
	if layout.IsVideoURL(u) {
		w, h, ok := z.videoNatural(u)
		return float32(w), float32(h), ok
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	if im == nil {
		if im = z.newImage(u); !im.done {
			return 0, 0, false
		}
	}
	im.used = z.frames0
	if im.done && im.w <= 0 {
		return -1, 0, false
	}
	return float32(im.w), float32(im.h), im.done && im.w > 0
}

func (p zeroPaint) Sizeless(u string) (ratio float32, sizeless bool) {
	p.z.mu.Lock()
	defer p.z.mu.Unlock()
	if im := p.z.images[u]; im != nil && im.done && im.sizeless {
		return im.ratio, true
	}
	return 0, false
}

func (p zeroPaint) Pixels(u string, w, h int) *zp.ImageData {
	if layout.IsCanvasURL(u) {
		if ce := p.z.canvasImage(u); ce != nil {
			return ce.pixels()
		}
		return nil
	}
	if layout.IsVideoURL(u) {
		if pl, _, _ := p.z.videoAt(u); pl != nil {
			return pl.picture()
		}
		return nil
	}
	return p.z.painted(u, w, h)
}

// pageURL is the shown document's URL (the referrer for what it asks
// for), or nil; on the UI thread.
func (z *Zero) pageURL() *url.URL {
	if z.js != nil && !z.js.closed && z.js.d != z.cur {
		return z.js.d.url // its scripts run before it's laid out (a frame's first document)
	}
	if z.cur != nil {
		return z.cur.url
	}
	return nil
}
