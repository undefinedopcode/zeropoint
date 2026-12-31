package web

import (
	"strings"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// curAt is what the pointer was last found over: element n, in box b, at
// (x, y) in the view.
type curAt struct {
	on   bool
	n    *dom.Node
	b    *layout.Box
	x, y float32
}

// setCursor gives the pointer the shape what it's over has.
func (z *Zero) setCursor() {
	at := z.curAt
	c := z.barHot.cursor()
	if at.n != nil && !z.barHot.on { // a scrollbar's the arrow
		s := style.Of(at.n)
		if part := layout.PartAt(at.b); part != nil && at.b != nil {
			s = &style.Computed{Style: at.b.Style}
		}
		c = z.cursorOf(s, at)
	}
	z.mu.Lock()
	z.cursor = c
	z.mu.Unlock()
}

// recursor is setCursor with the pointer still: its element's style may
// have changed, or its picture come.
func (z *Zero) recursor() {
	if z.curAt.on && z.curAt.n != nil && z.carry == nil {
		z.setCursor()
	}
}

// cursorOf is the cursor CSS asks for over what's at.
func (z *Zero) cursorOf(c *style.Computed, at curAt) zp.Cursor {
	if c == nil || c.Style == nil {
		return zp.CursorDefault
	}
	for i := range c.CursorPics {
		if p, ok := z.cursorPicture(&c.CursorPics[i], at); ok {
			return p
		}
	}
	if s, ok := zp.CSSCursor(strings.TrimPrefix(c.Cursor, "-webkit-")); ok {
		return s
	}
	// auto: over text that can be selected, or typed in, the text cursor.
	typed := at.n != nil && !at.n.Is(atom.Img) && editingHostOf(at.n) != nil
	if typed || at.b != nil && at.b.Kind == layout.Text && c.UserSelect != "none" {
		if strings.HasPrefix(c.WritingMode, "vertical") || strings.HasPrefix(c.WritingMode, "sideways") {
			return zp.CursorVerticalText
		}
		return zp.CursorText
	}
	return zp.CursorDefault
}

// Chrome's: a picture bigger than cursorMost isn't shown, and one bigger
// than cursorFree only where it's all in the page (it could pass for a
// part of the browser).
const (
	cursorMost = 128
	cursorFree = 32
)

// cursorPicture is cursor picture p as a pointer, if it's here and may be
// shown.
func (z *Zero) cursorPicture(p *style.CursorPic, at curAt) (zp.Cursor, bool) {
	if p.Image.URL == "" {
		return 0, false
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	im := z.images[p.Image.URL]
	if im == nil {
		im = z.newImage(p.Image.URL)
	}
	im.used = z.frames0
	if !im.done || im.w <= 0 || im.zero != [2]bool{} {
		return 0, false
	}
	k := p.Image.Density
	if k <= 0 {
		k = 1
	}
	w, h := int(float32(im.w)/k+0.5), int(float32(im.h)/k+0.5)
	if w <= 0 || h <= 0 || w > cursorMost || h > cursorMost {
		return 0, false
	}
	hot := [2]int{int(float32(im.hot[0]) / k), int(float32(im.hot[1]) / k)}
	if p.Said {
		hot = [2]int{int(p.X), int(p.Y)}
	}
	hot = [2]int{max(0, min(hot[0], w-1)), max(0, min(hot[1], h-1))}
	if w > cursorFree || h > cursorFree {
		x, y := at.x-float32(hot[0]), at.y-float32(hot[1])
		if x < 0 || y < 0 || x+float32(w) > z.laid.w || y+float32(h) > z.laid.h {
			return 0, false
		}
	}
	var data *zp.ImageData
	switch {
	case im.svg != nil:
		data = z.svgPixels(im, im.svg, 2*w, 2*h, [4]int{}) // (sharp on dense screens)
	case len(im.frames) > 0:
		data = im.frames[0]
	default:
		z.bring(im, false)
		data = im.data
	}
	if data == nil {
		return 0, false
	}
	return zp.PictureCursor(data, w, h, hot[0], hot[1]), true
}
