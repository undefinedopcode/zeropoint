package web

// Paint Timing and Largest Contentful Paint: when a page first painted
// anything, and anything with content, and the biggest of what it's shown,
// looked for as each frame's painted.

import (
	"strings"
	"time"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// paintWatch is a page's look at what it paints (scriptEnv).
type paintWatch struct {
	fn       js.Value // told of first-paint, first-contentful-paint and the largest yet
	any, had bool     // something's been painted; something with content
	done     bool     // the user's begun to use the page: what comes isn't its start
	best     float64
	looks    int
	last     time.Time
	due      bool // it's to be looked at again, though nothing may be painted
}

// Every frame is looked at to begin with, then one in paintGap.
const (
	paintLooks = 40
	paintGap   = 200 * time.Millisecond
)

// lookForPaint looks at the frame that's just been painted.
func (e *scriptEnv) lookForPaint() {
	z, w := e.z, &e.paints
	if !w.fn.IsObject() || e.closed || w.had && w.done || z.page == nil || z.cur != e.d || z.holdsPicture() {
		return
	}
	if gap := paintGap - time.Since(w.last); w.looks >= paintLooks && gap > 0 {
		if !w.due {
			w.due = true
			e.waits.after(gap, func() { e.post(func() { w.due = false; e.lookForPaint() }) })
		}
		return
	}
	w.looks++
	w.last = time.Now()
	var best *layout.Content
	size, content := w.best, false
	view := z.viewed.w * z.viewed.h
	painted := z.page.Contents(z.scrollX, z.scrollY, !w.had, e.pictureSize, func(c layout.Content) bool {
		if c.Own && (isSVGTag(c.Node, "svg") || layout.IsCanvasURL(c.URL)) {
			c.URL = ""
		}
		if c.Own && c.Node.Is(atom.Video) && (zeroPaint{z}).MediaFrame(c.Node) {
			c.URL = layout.VideoURL(c.Node)
		}
		if !c.Text && c.URL == "" && !e.drawsContent(c.Node) {
			return true
		}
		content = true
		if w.done {
			return false
		}
		if c.URL == "" && !c.Text {
			if u := e.svgPicture(c.Node); u != nil { // (not one of those compared, but for a picture in it)
				c = *u
			} else {
				return true
			}
		}
		if c.Faint || c.Seen <= 0 {
			return true
		}
		// (each is taken once, as it's first seen)
		if c.Node.Spot == nil {
			c.Node.Spot = &dom.Spot{}
		}
		at := c.Node.Spot
		if c.Text && at.Read || !c.Text && (at.Drawn == c.URL || at.Drawn != "" && c.Node.Is(atom.Video)) { // (a video once, by its poster if it has one)
			return true
		}
		if c.Text {
			at.Read = true
		} else {
			at.Drawn = c.URL
		}
		if c.Seen >= view && !c.Text { // (behind all the rest, most likely)
			return true
		}
		n := float64(c.Seen)
		if !c.Text { // (no bigger than it is, if it's stretched)
			iw, ih := e.pictureSize(c.URL)
			if c.Own && c.Node.Is(atom.Img) {
				if nw, nh := e.imgNatural(c.Node); nw > 0 && nh > 0 {
					iw, ih = nw, nh
				}
			}
			if shown := float64(c.Size[0] * c.Size[1]); shown > float64(iw*ih) {
				n *= float64(iw*ih) / shown
			}
		}
		if n > size {
			size, best = n, &c
		}
		return true
	})
	at := e.now()
	told := func(args ...any) {
		e.post(func() {
			vs := make([]js.Value, len(args))
			for i, a := range args {
				if n, ok := a.(*dom.Node); ok {
					vs[i] = e.wrap(n)
				} else {
					vs[i] = e.value(a)
				}
			}
			e.call(w.fn, js.Undefined, vs...)
		})
	}
	if (painted || content || e.paintsCanvas()) && !w.any {
		w.any = true
		told("first-paint", at)
	}
	if content && !w.had {
		w.had = true
		told("first-contentful-paint", at)
	}
	if best != nil {
		w.best = size
		url, loaded := "", 0.0
		if !best.Text {
			url, loaded = best.URL, at
			if t := best.Node.Spot.Loaded; best.Own && t > 0 {
				loaded = min(t, at)
			}
			if layout.IsVideoURL(url) {
				url = e.resolve(strings.TrimSpace(best.Node.Attr("src")))
			}
			if strings.HasPrefix(url, "data:") {
				url = url[:min(len(url), 100)]
			}
		}
		told("largest-contentful-paint", at, float64(int(size+0.5)), url, loaded, best.Node)
	}
}

// used ends the look for the largest: the user's begun to use the page.
func (w *paintWatch) used(typ string) {
	switch typ {
	case "keydown", "pointerdown", "mousedown", "click", "scroll":
		w.done = true
	}
}

// pictureSize is how big the picture at u is (0: it isn't here).
func (e *scriptEnv) pictureSize(u string) (w, h int) {
	if u == "" {
		return 0, 0
	}
	if layout.IsVideoURL(u) {
		w, h, _ = e.z.videoNatural(u)
		return w, h
	}
	w, h, ok := e.z.natural(u)
	if ok && (w == 0 || h == 0) { // (an svg that doesn't say)
		return 300, 150
	}
	return w, h
}

// paintsCanvas says whether the page gives its canvas a colour or a picture.
func (e *scriptEnv) paintsCanvas() bool {
	for _, n := range []*dom.Node{e.d.dom.DocumentElement(), e.d.dom.Body()} {
		if n == nil {
			continue
		}
		if s := style.Of(n); s != nil && s.Opacity > 0 && (!s.Background.Color.Invisible() || len(s.Background.Layers) > 0) {
			return true
		}
	}
	return false
}

// drawsContent says whether n, that draws itself, has something in it: a
// canvas with a context, an <svg> with anything to see, a field with text.
func (e *scriptEnv) drawsContent(n *dom.Node) bool {
	switch {
	case n.Is(atom.Canvas):
		ce := e.canvas(n, false)
		return ce != nil && (ce.obj != nil || ce.gl != nil || ce.ctx != nil)
	case isSVGTag(n, "svg"):
		return svgShows(n)
	case n.Is(atom.Input), n.Is(atom.Textarea):
		return strings.TrimSpace(n.Attr("placeholder")) != "" || strings.TrimSpace(e.fieldValue(n)) != ""
	}
	return false
}

// svgShows says whether anything in n is drawn.
func svgShows(n *dom.Node) bool {
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type != dom.ElementNode {
			continue
		}
		s := style.Of(c)
		if s != nil && (s.Display.Kind == style.DisplayNone || s.Opacity <= 0) {
			continue
		}
		switch c.Tag {
		case "defs", "symbol", "clipPath", "mask", "marker", "pattern", "linearGradient", "radialGradient", "filter", "title", "desc", "metadata", "style", "script":
			continue
		case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text", "image", "use", "foreignObject":
			if s == nil || s.Visibility == "visible" {
				return true
			}
		}
		if svgShows(c) {
			return true
		}
	}
	return false
}

// svgPicture is the first <image> in an <svg>, as content (nil: none that's
// here).
func (e *scriptEnv) svgPicture(n *dom.Node) *layout.Content {
	if n.Namespace != "svg" {
		return nil
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type != dom.ElementNode {
			continue
		}
		if !isSVGTag(c, "image") {
			if u := e.svgPicture(c); u != nil {
				return u
			}
			continue
		}
		href, _ := c.SVGHref()
		u := e.resolve(strings.TrimSpace(href))
		if w, _ := e.pictureSize(u); w <= 0 {
			continue
		}
		r, ok := e.viewRect(c)
		if !ok {
			continue
		}
		in, _ := meet(r, [4]float32{0, 0, e.z.viewed.w, e.z.viewed.h})
		return &layout.Content{Node: c, URL: u, Own: true, Size: [2]float32{r[2], r[3]}, Seen: in[2] * in[3]}
	}
	return nil
}
