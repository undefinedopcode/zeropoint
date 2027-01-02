package web

import (
	"context"
	"errors"
	"image"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/ico"
	"github.com/undefinedopcode/zeropoint/web/internal/jxl"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/pics"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// zeroImage is an image a page shows: a bitmap (or an animation's
// frames), or an SVG drawn at the sizes it's shown at.
type zeroImage struct {
	refused bool // the page's policy doesn't let it load
	w, h    int
	done    bool
	came    uint64 // when (z.arrivals)
	// layout: the layout has asked for its size, so its arriving changes
	// the layout (a background image's doesn't).
	layout bool

	data *zp.ImageData
	// raw is what data was decoded from, if data may be let go of (and
	// coming: it's being decoded again; zimagekeep.go).
	raw    []byte
	coming bool

	// from is where it came from (after redirects, or the URL of a
	// service worker's answer); swType, that answer's type: both say
	// whether it taints a canvas.
	from   *url.URL
	swType string

	frames []*zp.ImageData
	delays []time.Duration
	total  time.Duration
	// plays is how many times the frames are shown (0: for ever), since
	// start: when it was first painted.
	plays int
	start time.Time

	svg   *svg.Doc
	sized []sizedImage // the latest sizes it was drawn at
	// spill is svg with room for what it paints outside spillAt, the size
	// it was last drawn at with overflow: visible.
	spill     *svg.Doc
	spillAt   [2]int
	spillOf   *svg.Doc
	spillRoom [4]int
	// sizeless: it has no size of its own (an SVG with at most a view
	// box), and w×h is the default; ratio is its ratio, if any.
	sizeless bool
	// zero: its width, or height, is 0 (w and h are what it's drawn at).
	zero  [2]bool
	ratio float32

	// waiters are told when it's loaded (or couldn't be): scripts'
	// images, for their load events.
	waiters []func(w, h int, ok bool)
	// used is the frame (z.frames0) it was last asked for in.
	used uint64
	// hot is a .cur's hot spot.
	hot [2]int
	// orient is how it was turned to be shown (EXIF's: 0 or 1, not).
	orient int
	// waiting: an SVG's drawn without an image of its that hadn't
	// arrived, when z.imagesDone was waitedAt; drawn again once more have.
	waiting  bool
	waitedAt uint64

	pdf *pdfPage // a PDF's page, drawn at the sizes it's shown at (sized)
}

type sizedImage struct {
	w, h int
	data *zp.ImageData
	room [4]int // of w and h, what's round the picture (Spill)
	unit float64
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
	if !z.here(im) {
		return 0, 0, false
	}
	if im.w <= 0 {
		return -1, 0, false // couldn't be loaded
	}
	w, h = im.w, im.h
	if im.zero[0] {
		w = 0
	}
	if im.zero[1] {
		h = 0
	}
	return w, h, true
}

// defaulted says which of the image at u's natural sizes, across and down,
// are only the default ones: a pixel density has no say in them.
func (z *Zero) defaulted(u string) (w, h bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if im := z.images[u]; im != nil && z.here(im) && im.svg != nil {
		_, _, w, h = im.svg.Said()
		return !w, !h
	}
	return false, false
}

// brokenImage says whether the image at u couldn't be loaded.
func (z *Zero) brokenImage(u string) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	return im != nil && z.here(im) && im.w <= 0
}

// unsizedImage says whether the image at u has no size of its own, and
// what its ratio is, if it has one.
func (z *Zero) unsizedImage(u string) (ratio float32, ok bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if im := z.images[u]; im != nil && z.here(im) && im.sizeless {
		return im.ratio, true
	}
	return 0, false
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
		im.used = z.frames0
		w, h := im.w, im.h
		z.mu.Unlock()
		f(w, h, w > 0)
		return
	}
	im.used = z.frames0
	im.waiters = append(im.waiters, f)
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
	if had, ok := z.corsImages[u]; ok && had == cred {
		return
	}
	z.corsImages[u] = cred
	if im := z.images[u]; im != nil && im.done && im.w <= 0 {
		delete(z.images, u)
		z.imgGen++
	}
}

// imagesCome has layout count the images that have come since the last
// frame, for scripts told of one to see its size.
func (z *Zero) imagesCome() {
	z.mu.Lock()
	if a := z.arrived; a != nil {
		a.n, a.gen = z.arrivals, z.imgGen
	}
	z.viewed.img = z.imgGen
	z.mu.Unlock()
}

// asIsImage has im be the image at u, once it's come, not turned as its
// EXIF says (z.mu held). One from another origin is as it's always
// shown: it isn't said that it's turned.
func (z *Zero) asIsImage(im *zeroImage, u string) {
	page := z.refURL()
	take := func(of *zeroImage) {
		used, asked, waiters := im.used, im.layout, im.waiters
		z.bring(of, false)
		*im = *of
		im.raw, im.coming = nil, false
		im.used, im.layout, im.waiters, im.sized = used, asked, waiters, nil
		_, let := z.corsImages[u]
		if of.data != nil && of.orient > 1 && (let || of.from == nil || page == nil || sameOrigin(of.from, page)) {
			w, h, pix := of.data.Pixels()
			w, h, pix = unturn(w, h, pix, of.orient)
			im.data, im.w, im.h = zp.NewImageRGBA(w, h, pix), w, h
		}
	}
	of := z.images[u]
	if of == nil {
		of = z.newImage(u)
	}
	if of.done {
		take(of)
		return
	}
	of.waiters = append(of.waiters, func(int, int, bool) {
		z.mu.Lock()
		defer z.mu.Unlock()
		take(of)
		if im.layout {
			z.imgGen++
		}
		z.notify()
	})
}

// unturn is w×h RGBA pixels turned as an orientation says, as they were
// before.
func unturn(w, h int, pix []byte, orient int) (int, int, []byte) {
	switch orient {
	case 6:
		orient = 8
	case 8:
		orient = 6
	}
	m := pics.NRGBA(pics.Turn(&image.NRGBA{Pix: pix, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}, orient))
	return m.Rect.Dx(), m.Rect.Dy(), m.Pix
}

// natural is the image at u's natural size, if it's loaded.
func (z *Zero) natural(u string) (w, h int, ok bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if im := z.images[u]; im != nil && z.here(im) && im.w > 0 {
		if im.svg != nil {
			w, h, _, _ := im.svg.Said()
			return int(w + 0.5), int(h + 0.5), true
		}
		return im.w, im.h, true
	}
	return 0, 0, false
}

func (z *Zero) fetchImage(s string, im *zeroImage, ref *url.URL, pol *pagePolicy) {
	finish := func(set func()) {
		z.mu.Lock()
		im.done = true
		z.arrivals++
		im.came = z.arrivals
		z.imagesDone++
		if set != nil {
			set()
		}
		if im.layout || im.w <= 0 { // (its alt text's laid out)
			z.imgGen++ // laid out again
		}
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
	if !pol.lets("img-src", u) {
		finish(func() { im.refused = true })
		return
	}
	var data []byte
	var again func() []byte // the image, not as JPEG XL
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
		noJXL := false
		ask := func() (cors bool) {
			q := &Request{URL: u, Referrer: ref, Dest: "image", by: by, refuse: pol.hop("img-src", u)}
			z.mu.Lock()
			cred, cors := z.corsImages[s]
			z.mu.Unlock()
			if cors && ref != nil {
				q.Mode = "cors"
				if origin(ref) != origin(u) {
					q.Anonymous, q.Header = !cred, http.Header{"Origin": {origin(ref)}}
				}
				if cred {
					q.creds = "include"
				}
			}
			if noJXL {
				if q.Header == nil {
					q.Header = http.Header{}
				}
				q.Header.Set("Accept", strings.Replace(acceptFor("image"), "image/jxl,", "", 1))
				q.CacheMode = "reload"
				r, err = z.fetch.Fetch(ctx, q)
				return cors
			}
			r, err = fetchVia(ctx, z.fetch, q)
			return cors
		}
		again = func() []byte {
			noJXL = true
			if ask(); err != nil {
				return nil
			}
			defer r.Body.Close()
			b, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
			if err != nil {
				return nil
			}
			return b
		}
		if ask() || err == nil || errors.Is(err, errBlocked) {
			if errors.Is(err, errBlocked) {
				z.imageBlocked(s)
			}
		} else {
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
	decoding <- struct{}{}
	defer func() { <-decoding }()
	if isSVG(ctype, u.Path, data) {
		doc, err := svg.Parse(data)
		if err != nil {
			finish(nil)
			return
		}
		doc.Whole = true
		finish(func() { im.setSVG(doc, z.svgShape, z.svgPictures(im, false)) })
		return
	}
	if frames, delays, plays := animation(data); len(frames) > 1 {
		finish(func() {
			im.frames, im.delays, im.plays = frames, delays, plays
			for _, d := range delays {
				im.total += d
			}
			im.data = frames[0]
			im.w, im.h = frames[0].Size()
		})
		return
	}
	img, _, err := decodeImage(data)
	if err != nil && jxl.Is(data) && again != nil {
		// (a server that sends what's asked for may have it as something
		// else)
		if data = again(); data != nil {
			img, _, err = decodeImage(data)
		}
	}
	if err != nil {
		finish(nil)
		return
	}
	pix := zp.NewImage(img)
	finish(func() {
		b := img.Bounds()
		im.data = pix
		if b.Dx()*b.Dy()*4 >= rawPixels {
			im.raw = data
		}
		im.orient = pics.Orientation(data)
		if x, y, ok := ico.HotSpot(data); ok {
			im.hot = [2]int{x, y}
		}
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

// maxAnimation bounds an animation's frames, in pixels: one with more is
// shown still.
const maxAnimation = 1 << 27

// animation is an animated GIF, PNG, WebP or AVIF's frames, as they're
// shown, how long each is, and how many times they're played (0: for
// ever). None: it isn't one, or it can't be read.
func animation(data []byte) (frames []*zp.ImageData, delays []time.Duration, plays int) {
	kind := pics.Sniff(data)
	switch kind {
	case "gif", "png", "webp", "avif", "jxl":
	default:
		return nil, nil, 0
	}
	f, err := pics.Parse(kind, data, true)
	if err != nil {
		return nil, nil, 0
	}
	t := f.Tracks[f.Prefer]
	if !t.Animated || len(t.Frames) < 2 {
		return nil, nil, 0
	}
	profile := parseICC(iccOf(data, kind))
	for i, d := range t.Frames {
		p, err := f.Decode(f.Prefer, i, false, false)
		if err != nil {
			break // (as far as it goes)
		}
		img := p.Img
		b := img.Rect
		if b.Dx()*b.Dy()*len(t.Frames) > maxAnimation {
			return nil, nil, 0
		}
		if profile != nil && !profile.plain() {
			frames = append(frames, zp.NewImage(profile.toSRGB(img)))
		} else {
			frames = append(frames, zp.NewImage(img))
		}
		if d <= 10*time.Millisecond {
			d = 100 * time.Millisecond // as browsers treat 0 and 1
		}
		delays = append(delays, d)
	}
	return frames, delays, t.Repeat + 1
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
		return z.svgPixels(im, im.svg, w, h, [4]int{})
	case len(im.frames) > 0:
		if im.start.IsZero() {
			im.start = z.now
		}
		t := z.now.Sub(im.start)
		if im.plays > 0 && t >= time.Duration(im.plays)*im.total {
			return im.frames[len(im.frames)-1] // (it's done)
		}
		z.animating = true
		t %= im.total
		for i, d := range im.delays {
			if t < d {
				return im.frames[i]
			}
			t -= d
		}
		return im.frames[len(im.frames)-1]
	}
	if im.data == nil {
		z.bring(im, z.painting)
	}
	return im.data
}

// svgPixels is an SVG (im's, or that with room round it) drawn at w×h
// (z.mu held).
func (z *Zero) svgPixels(im *zeroImage, doc *svg.Doc, w, h int, room [4]int) *zp.ImageData {
	if im.waiting && im.waitedAt != z.imagesDone {
		im.sized, im.waiting = nil, false
	}
	unit := 1.0
	if z.painting && z.drawScale > 0 && doc.ViewBox[2] <= 0 {
		unit = float64(z.drawScale)
	}
	for i, s := range im.sized {
		if s.w == w && s.h == h && s.room == room && s.unit == unit {
			if i > 0 { // most recent first
				copy(im.sized[1:i+1], im.sized[:i])
				im.sized[0] = s
			}
			return s.data
		}
	}
	im.waiting = false // (until it's drawn without one)
	doc.Unit = unit
	d := zp.NewImageRGBA(w, h, z.renderSVG(doc, w, h))
	im.waitedAt = z.imagesDone
	im.sized = append([]sizedImage{{w, h, d, room, unit}}, im.sized...)
	if len(im.sized) > 4 {
		im.sized = im.sized[:4]
	}
	return d
}

// Spill is an SVG drawn at w×h with what it paints outside that, and how
// many pixels round it that takes (layout.SpillImages).
func (p zeroPaint) Spill(u string, w, h int) (*zp.ImageData, [4]int) {
	z := p.z
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	if im == nil || im.svg == nil || w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return nil, [4]int{}
	}
	if im.spillOf != im.svg || im.spillAt != [2]int{w, h} {
		im.spill, im.spillRoom = im.svg.Spilling(w, h)
		im.spillOf, im.spillAt = im.svg, [2]int{w, h}
	}
	r := im.spillRoom
	if r == [4]int{} {
		return nil, r
	}
	im.used = z.frames0
	return z.svgPixels(im, im.spill, w+r[1]+r[3], h+r[0]+r[2], r), r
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

// DrawnAt is layout.PaintMotion's.
func (p zeroPaint) DrawnAt(scale float32) { p.z.drawScale = scale }

// Moves says whether an animation has n's transform change.
func (p zeroPaint) Moves(n *dom.Node) bool {
	if p.z.cur == nil || p.z.cur.motion == nil {
		return false
	}
	m := p.z.cur.motion
	em := m.els[n]
	if em == nil {
		if len(m.scripts[n]) == 0 {
			return false
		}
		em = &elMotion{}
	}
	for _, k := range []string{"transform", "scale", "rotate", "translate"} {
		if p.z.animates(m, n, em, k) {
			return true
		}
	}
	return false
}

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

func (p zeroPaint) Sizeless(u string) (w, h, ratio float32, sizeless bool) {
	p.z.mu.Lock()
	defer p.z.mu.Unlock()
	if im := p.z.images[u]; im != nil && im.done && im.svg != nil {
		w, h, r := im.svg.Natural()
		return float32(w), float32(h), float32(r), w <= 0 || h <= 0
	}
	return 0, 0, 0, false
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
			p.z.videoShown(pl, w, h)
			return pl.picture()
		}
		return nil
	}
	return p.z.painted(u, w, h)
}

// pageEncoding is what the queries of the page's addresses are in.
func (z *Zero) pageEncoding() *wurl.Encoding {
	if z.cur == nil {
		return nil
	}
	return docEncoding(z.cur.dom)
}

// pageBase is what the page's addresses are relative to.
func (z *Zero) pageBase() *url.URL {
	d := z.cur
	if z.js != nil && !z.js.closed && z.js.d != nil {
		d = z.js.d
	} else if z.jsDue != nil {
		d = z.jsDue
	}
	if d != nil && d.base != nil {
		return d.base
	}
	return z.pageURL()
}

// docHere is z's page's document: the one its scripts run in, though it
// may not be laid out yet (as pageURL).
func (z *Zero) docHere() *zeroDoc {
	if z.js != nil && !z.js.closed && z.js.d != z.cur {
		return z.js.d
	}
	if z.jsDue != nil {
		return z.jsDue
	}
	return z.cur
}

// pageURL is the shown document's URL (the referrer for what it asks
// for), or nil; on the UI thread.
func (z *Zero) pageURL() *url.URL {
	if z.js != nil && !z.js.closed && z.js.d != z.cur {
		return z.js.d.url // its scripts run before it's laid out (a frame's first document)
	}
	if z.jsDue != nil {
		return z.jsDue.url
	}
	if z.cur != nil {
		return z.cur.url
	}
	return nil
}
