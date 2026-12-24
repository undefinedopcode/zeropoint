package pics

import (
	"image"
)

// composed is a file whose frames are parts drawn over each other.
type composed interface {
	track() Track
	size() (w, h int)
	part(i int) part
	// pixels decodes a part: rows is how many of its rows there are (all
	// of them, or, partial, those that have come).
	pixels(i int, partial bool) (img *image.NRGBA, rows int, err error)
}

// part is what a frame draws, and how.
type part struct {
	x, y, w, h int
	alpha      bool // it may have transparent pixels
	over       bool // drawn over what's there (or in place of it)
	dispose    int  // what's done with it before the next
}

const (
	keep       = iota
	background // its rectangle's cleared
	previous   // what was there's put back
)

// compositor draws a composed file's frames, keeping the canvas as it is
// for the next.
type compositor struct {
	next   int // the frame that's drawn on canvas next
	canvas *image.NRGBA
	alpha  bool // the canvas may have transparent pixels
	last   *Picture
}

func covers(p part, w, h int) bool { return p.x <= 0 && p.y <= 0 && p.x+p.w >= w && p.y+p.h >= h }

// frame is frame i, composed.
func (c *compositor) frame(f composed, i int, partial bool) (*Picture, error) {
	if c.last != nil && c.next == i+1 {
		return c.last, nil
	}
	w, h := f.size()
	if w <= 0 || h <= 0 || w*h > maxPixels {
		return nil, errBad
	}
	// (from the latest frame at or before it that nothing before shows
	// through, or on from the last drawn)
	from := i
	for ; from > 0; from-- {
		if p := f.part(from); covers(p, w, h) && (!p.over || !p.alpha) {
			break
		}
		if p := f.part(from - 1); p.dispose == background && covers(p, w, h) {
			break
		}
	}
	if c.canvas == nil || c.next > i || c.next < from {
		c.next, c.canvas, c.alpha = from, image.NewNRGBA(image.Rect(0, 0, w, h)), true
	}
	c.last = nil
	for ; ; c.next++ {
		p := f.part(c.next)
		img, rows, err := f.pixels(c.next, partial && c.next == i)
		if err != nil {
			return nil, err
		}
		alpha := c.alpha
		switch {
		case covers(p, w, h) && !p.alpha:
			alpha = false
		case !p.over:
			alpha = p.alpha || alpha && !covers(p, w, h)
		}
		whole := rows == p.h
		var before *image.NRGBA
		if p.dispose == previous || !whole {
			before = clone(c.canvas)
		}
		put(c.canvas, img, p, rows)
		pic := &Picture{Img: c.canvas, Alpha: alpha || !whole, Rows: rows, Complete: whole}
		if !whole {
			c.canvas = before
			return pic, nil
		}
		if c.next == i {
			pic.Img = clone(c.canvas)
			pic.Rows = h
		}
		c.alpha = alpha
		switch p.dispose {
		case background:
			wipe(c.canvas, p)
			c.alpha = true
		case previous:
			c.canvas = before
			c.alpha = true
		}
		if c.next == i {
			c.next++
			c.last = pic
			return pic, nil
		}
	}
}

func clone(m *image.NRGBA) *image.NRGBA {
	return &image.NRGBA{Pix: append([]byte(nil), m.Pix...), Stride: m.Stride, Rect: m.Rect}
}

func wipe(m *image.NRGBA, p part) {
	r := image.Rect(p.x, p.y, p.x+p.w, p.y+p.h).Intersect(m.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		clear(m.Pix[y*m.Stride+4*r.Min.X : y*m.Stride+4*r.Max.X])
	}
}

// put draws the first rows of img at p on dst.
func put(dst, img *image.NRGBA, p part, rows int) {
	r := image.Rect(p.x, p.y, p.x+p.w, p.y+min(rows, p.h)).Intersect(dst.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		d := dst.Pix[y*dst.Stride+4*r.Min.X : y*dst.Stride+4*r.Max.X]
		s := img.Pix[(y-p.y)*img.Stride+4*(r.Min.X-p.x):]
		if !p.over {
			copy(d, s)
			continue
		}
		for i := 0; i < len(d); i += 4 {
			sa := uint32(s[i+3])
			da := uint32(d[i+3])
			switch {
			case sa == 255 || da == 0:
				copy(d[i:i+4], s[i:i+4])
			case sa == 0:
			default:
				// (not premultiplied: each colour by its share)
				oa := sa*255 + da*(255-sa) // (in 255ths)
				for k := range 3 {
					d[i+k] = byte((uint32(s[i+k])*sa*255 + uint32(d[i+k])*da*(255-sa) + oa/2) / oa)
				}
				d[i+3] = byte((oa + 127) / 255)
			}
		}
	}
}
