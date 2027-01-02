package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// The pictures shape-outside goes by: a page may only see the shape of one
// it could read the pixels of (CSS Shapes 1 §3.4: they're asked for with
// CORS).

// shapeImage is the image at u's pixels, for a shape (layout.ShapeImage).
func (z *Zero) shapeImage(u string, w, h int) (pw, ph int, pix []byte) {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	if im == nil || !z.here(im) || im.w <= 0 || im.pdf != nil {
		return 0, 0, nil
	}
	if page := z.refURL(); im.from != nil && page != nil && !sameOrigin(im.from, page) || im.swType == "opaque" {
		if _, let := z.corsImages[u]; !let {
			z.askShape(u, page)
			return 0, 0, nil
		}
	}
	im.used = z.frames0
	if w <= 0 || h <= 0 {
		return im.w, im.h, nil
	}
	if im.svg != nil {
		pw, ph, pix = z.svgPixels(im, im.svg, min(w, 4096), min(h, 4096), [4]int{}).Pixels()
		return pw, ph, pix
	}
	if len(im.frames) > 0 {
		return im.frames[0].Pixels()
	}
	z.bring(im, false)
	if im.data == nil {
		return 0, 0, nil
	}
	return im.data.Pixels()
}

// wantsPicture fetches the picture at u, which a style of a box laid out
// has, if it hasn't been: before it's painted, as browsers do, so what's
// scrolled to is there. The window's load waits for it.
func (z *Zero) wantsPicture(u string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[u]
	if im == nil {
		im = z.newImage(u)
		im.used = z.frames0
	}
	if im.done || z.cur != nil && z.cur.loadOver || strings.HasPrefix(u, "data:") {
		return
	}
	if z.stylesDue == nil {
		z.stylesDue = map[string]bool{}
	}
	z.stylesDue[u] = true
}

// stylesComing says whether pictures styles have are on their way.
func (z *Zero) stylesComing() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	for u := range z.stylesDue {
		if im := z.images[u]; im != nil && !im.done {
			return true
		}
		delete(z.stylesDue, u)
	}
	return false
}

// askShape asks, once, whether u's server lets the page see it, and has it
// laid out again if so (z.mu held).
func (z *Zero) askShape(u string, page *url.URL) {
	if page == nil || z.shapeAsked[origin(page)+" "+u] {
		return
	}
	if z.shapeAsked == nil {
		z.shapeAsked = map[string]bool{}
	}
	z.shapeAsked[origin(page)+" "+u] = true
	go func() {
		x, err := url.Parse(u)
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), loadLimit)
		defer cancel()
		r, err := fetchVia(ctx, z.fetch, &Request{URL: x, Header: http.Header{"Origin": {origin(page)}}, Referrer: page, Anonymous: true, Dest: "image", Mode: "cors"})
		if err != nil {
			return
		}
		io.Copy(io.Discard, io.LimitReader(r.Body, MaxBody))
		r.Body.Close()
		if r.Status < 200 || r.Status >= 300 || !corsOK(r.Header, origin(page)) {
			return
		}
		z.corsLet(u, false)
		z.mu.Lock()
		defer z.mu.Unlock()
		z.imgGen++
		z.notify()
	}()
}
