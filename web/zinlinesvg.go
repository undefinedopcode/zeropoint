package web

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// SVGs in the page (zeropoint): an <svg> is drawn as an image whose URL
// is its markup (a data: URL), a new one each time it's changed: a chart,
// at each move of the pointer over it. Such an image is read when it's
// first asked for, not on another goroutine as images fetched are, so
// there's no frame without it (the chart gone, a moment, as it changes).
// The last few SVGs drawn are kept with what they paint where
// (svg.Painted), so that one that's changed a little is drawn only where
// it has, over the pixels of the one it was. And the versions the page
// has done with are forgotten.

// isDataSVG says whether u is an SVG in a data: URL.
func isDataSVG(u string) bool { return strings.HasPrefix(u, "data:image/svg+xml") }

// newImage makes the entry for the image at u (z.mu held): read now if
// it's an SVG in a data: URL, or fetched on another goroutine.
func (z *Zero) newImage(u string) *zeroImage {
	im := &zeroImage{used: z.frames0}
	z.images[u] = im
	if strings.HasPrefix(u, pdfScheme) {
		z.pdfImage(im, u)
		return im
	}
	if of, ok := strings.CutPrefix(u, layout.AsIs); ok {
		z.asIsImage(im, of)
		return im
	}
	p := z.polNow()
	if !isDataSVG(u) || p != nil && governs(p.ps, "img-src") && !strings.HasPrefix(u, layout.DrawnSVG) {
		go z.fetchImage(u, im, z.pageURL(), p)
		return im
	}
	z.forgetSVGs()
	im.done = true
	data, err := dataURL(u)
	if err != nil {
		return im
	}
	if doc, err := svg.Parse(data); err == nil {
		drawn := strings.HasPrefix(u, layout.DrawnSVG)
		doc.Whole = !drawn
		pics := z.svgPictures(im, drawn)
		if im.setSVG(doc, z.svgShape, pics); drawn {
			doc.Use = z.svgUses(pics)
		}
	}
	return im
}

// setSVG makes im the SVG document doc, its text shaped by shape, its
// images' pictures pics'.
func (im *zeroImage) setSVG(doc *svg.Doc, shape func(string, svg.Font) svg.TextRun, pics func(string) *svg.Picture) {
	doc.Shape, doc.Image = shape, pics
	im.svg = doc
	w, h, ok := doc.Size()
	if nw, nh, okW, okH := doc.Said(); (okW || okH) && (nw == 0 || nh == 0) {
		im.zero = [2]bool{nw == 0, nh == 0} // (drawn as the smallest there is)
		w, h, ok = nw, nh, true
	}
	if !ok {
		// No size, maybe a ratio: the default object size's width.
		w, h = 300, 150
		if r := doc.Ratio(); r > 0 {
			h = w / r
		}
		im.sizeless, im.ratio = true, float32(doc.Ratio())
	}
	im.w, im.h = max(1, int(w+0.5)), max(1, int(h+0.5))
}

// forgetSVGs forgets the SVGs in data: URLs not asked for in the last few
// frames (z.mu held; at most once a frame): versions of a page's <svg>
// it's changed since.
func (z *Zero) forgetSVGs() {
	if z.forgot == z.frames0 {
		return
	}
	z.forgot = z.frames0
	for u, im := range z.images {
		if im.done && len(im.waiters) == 0 && im.used+3 < z.frames0 && isDataSVG(u) {
			delete(z.images, u)
		}
	}
}

// svgDrawn is an SVG drawn: what it paints where, and its pixels.
type svgDrawn struct {
	w, h   int
	paints *svg.Painted
	pix    []byte
}

// svgsKept is how many SVGs drawn are kept to draw others over.
const svgsKept = 6

// renderSVG draws doc at w×h (z.mu held): over an SVG drawn lately that
// it differs from only in parts, if there is one, those parts.
func (z *Zero) renderSVG(doc *svg.Doc, w, h int) []byte {
	if w*h < 128*128 || doc.Whole {
		return doc.Render(w, h) // (an icon: quick to draw, and drawn once)
	}
	paints := doc.Paints(w, h)
	var pix []byte
	best, least := -1, w*h/2 // (more than half: as well drawn whole)
	var parts []svg.Rect
	for i, d := range z.svgDrawn {
		if d.w != w || d.h != h {
			continue
		}
		if rs, ok := paints.Changed(d.paints); ok && svg.Area(rs) < least {
			best, least, parts = i, svg.Area(rs), rs
		}
	}
	if best >= 0 {
		z.svgParts++
		pix = doc.RenderOver(w, h, z.svgDrawn[best].pix, parts)
	} else {
		pix = doc.Render(w, h)
	}
	z.svgDrawn = append([]svgDrawn{{w, h, paints, pix}}, z.svgDrawn...)
	if len(z.svgDrawn) > svgsKept {
		z.svgDrawn = z.svgDrawn[:svgsKept]
	}
	return pix
}

// svgPictures gives an SVG's <image>s their pictures (z.mu held, as SVGs
// are drawn): images of the page's, fetched the first time (relative to
// the page), and while one's on its way, the SVG drawn without it is
// drawn again once it's here. A fetched SVG file (fetch false) has only
// those in data: URLs, as in browsers (an SVG as an image loads nothing).
func (z *Zero) svgPictures(im *zeroImage, fetch bool) func(string) *svg.Picture {
	return func(href string) *svg.Picture {
		if href == "" || !fetch && !strings.HasPrefix(href, "data:") {
			return nil
		}
		u := href
		if !strings.HasPrefix(href, "data:") {
			ref, err := wurl.RefIn(z.pageBase(), href, z.pageEncoding())
			if err != nil {
				return nil
			}
			u = ref.String()
		}
		pic := z.images[u]
		if pic == nil {
			pic = z.newImage(u)
		}
		pic.used = z.frames0
		if !pic.done {
			im.waiting = true
			return nil
		}
		if pic.svg != nil && pic != im {
			return &svg.Picture{Doc: pic.svg, Key: fmt.Sprintf("%p", pic.svg)}
		}
		if z.bring(pic, false); pic.data == nil {
			return nil
		}
		w, h, pix := pic.data.Pixels()
		return &svg.Picture{W: w, H: h, Pix: pix, Key: fmt.Sprintf("%p", pic.data)}
	}
}

// svgUses is svgPictures for <use>s: the document at an address, of the
// page's origin only, as in browsers.
func (z *Zero) svgUses(pics func(string) *svg.Picture) func(string) *svg.Doc {
	return func(href string) *svg.Doc {
		if u, err := refURL(z.pageBase(), href); err != nil || !z.usable(u) {
			return nil
		}
		if p := pics(href); p != nil {
			return p.Doc
		}
		return nil
	}
}

// usable says whether the page may use parts of the document at u.
func (z *Zero) usable(u *url.URL) bool {
	page := z.pageURL()
	return page != nil && u.Scheme != "data" && sameOrigin(u, page)
}

// Apart: see layout.PaintDocs.
func (p zeroPaint) Apart(n *dom.Node) bool { return p.z.apart(n, p.z.docOrigin()) }

func (z *Zero) apart(n *dom.Node, from string) bool {
	f := z.frames[n]
	if f == nil || f.child == nil {
		return false
	}
	if o := f.child.docOrigin(); o != from || o == "null" {
		return true
	}
	for in := range f.child.frames {
		if f.child.apart(in, from) {
			return true
		}
	}
	return false
}

// Doc is the SVG document at u, for what's painted with a part of it (a
// filter: layout.PaintDocs), or nil: not here yet, or no SVG (z.mu held).
func (p zeroPaint) Doc(u string) *svg.Doc {
	z := p.z
	if !strings.HasPrefix(u, "data:") {
		ref, err := refURL(z.pageBase(), u)
		if err != nil {
			return nil
		}
		u = ref.String()
	}
	im := z.images[u]
	if im == nil {
		im = z.newImage(u)
	}
	im.used = z.frames0
	return im.svg
}
