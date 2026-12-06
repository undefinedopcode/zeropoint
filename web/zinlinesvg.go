package web

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/svg"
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
	if !isDataSVG(u) {
		go z.fetchImage(u, im, z.pageURL())
		return im
	}
	z.forgetSVGs()
	im.done = true
	data, err := dataURL(u)
	if err != nil {
		return im
	}
	if doc, err := svg.Parse(data); err == nil {
		im.setSVG(doc, z.svgShape)
	}
	return im
}

// setSVG makes im the SVG document doc, its text shaped by shape.
func (im *zeroImage) setSVG(doc *svg.Doc, shape func(string, svg.Font) svg.TextRun) {
	doc.Shape = shape
	im.svg = doc
	w, h, ok := doc.Size()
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
	if w*h < 128*128 {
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
