// Package upload paces pictures' uploads to the GPU, so that many (or a
// big one) appearing at once don't hold a frame up: a millisecond or so
// for each megabyte, which for a page of photos is a quarter of a second.
package upload

import "time"

const (
	// perFrame is how long a frame may spend on uploads before the rest
	// wait for the next.
	perFrame = 4 * time.Millisecond
	// slice is how much is uploaded between looks at the clock.
	slice = 1 << 20
	// Small is a picture (its bytes) not worth pacing.
	Small = 256 << 10
	// previewSize is the longer side of a Preview.
	previewSize = 128
)

// Pace is a frame's uploads.
type Pace struct {
	// Whole says nothing's to wait: the frame's to be read back.
	Whole bool
	// Late says something was left for the next frame.
	Late  bool
	spent time.Duration
}

// Begin starts a frame.
func (p *Pace) Begin() { p.Late, p.spent = false, 0 }

// Rows uploads the rows of a picture, h of them of rowBytes each, that
// are left from row at, with put, for as long as the frame has time; it
// returns the row it got to. A frame's first gets somewhere always.
func (p *Pace) Rows(at, h, rowBytes int, put func(y, n int)) int {
	n := max(1, slice/max(1, rowBytes))
	for at < h && (p.Whole || p.spent < perFrame) {
		t := time.Now()
		k := min(n, h-at)
		put(at, k)
		at += k
		p.spent += time.Since(t)
	}
	if at < h {
		p.Late = true
	}
	return at
}

// Preview is a small copy of a w x h RGBA picture, quickly made, to draw
// until all of it's uploaded.
func Preview(w, h int, pix []byte) (pw, ph int, small []byte) {
	step := max(1, (max(w, h)+previewSize-1)/previewSize)
	pw, ph = max(1, w/step), max(1, h/step)
	small = make([]byte, pw*ph*4)
	for y := range ph {
		row := pix[(y*h/ph+h/ph/2)*w*4:]
		for x := range pw {
			copy(small[(y*pw+x)*4:][:4], row[(x*w/pw+w/pw/2)*4:])
		}
	}
	return pw, ph, small
}
