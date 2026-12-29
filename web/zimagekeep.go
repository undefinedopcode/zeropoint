package web

import (
	"cmp"
	"runtime"
	"slices"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// How a page's images are kept: decoded a few at a time, those of the
// page before dropped, the ones not seen for a while let go of when there
// are too many, and the page laid out for those that come a few at once.

// decoding is a turn at decoding an image (all pages' together): a page
// of a hundred leaves processors for laying it out.
var decoding = make(chan struct{}, min(max(runtime.GOMAXPROCS(0)/2, 1), 8))

const (
	// imagesKept is how many bytes of pixels a page keeps before it lets
	// go of the ones longest unseen.
	imagesKept = 512 << 20
	// rawPixels is the size (in bytes) of the images that can be let go
	// of, what they were decoded from being kept.
	rawPixels = 256 << 10
	// unseenFrames is how many frames an image goes unpainted before its
	// pixels may be let go of.
	unseenFrames = 30
)

// tidyImages drops what the page has no more use for (its goroutine; once
// a frame).
func (z *Zero) tidyImages() {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.oldImages && !z.loading && (z.js == nil || !z.js.loading()) {
		z.oldImages = false
		for u, im := range z.images {
			if im.done && len(im.waiters) == 0 && im.used < z.docFrame && im.pdf == nil && im.w > 0 {
				delete(z.images, u)
			}
		}
	}
	if z.imagesTidy == z.imagesDone {
		return
	}
	z.imagesTidy = z.imagesDone
	kept, limit := 0, z.imagesMax
	if limit == 0 {
		limit = imagesKept
	}
	var can []*zeroImage
	for _, im := range z.images {
		n := im.bytes()
		kept += n
		if n > 0 && im.raw != nil && im.used+unseenFrames < z.frames0 {
			can = append(can, im)
		}
	}
	if kept <= limit {
		return
	}
	slices.SortFunc(can, func(a, b *zeroImage) int { return cmp.Compare(a.used, b.used) })
	for _, im := range can {
		if kept <= limit*3/4 {
			break
		}
		kept -= im.bytes()
		im.data = nil
	}
}

// bytes is how much im's pixels take.
func (im *zeroImage) bytes() int {
	size := func(d *zp.ImageData) int {
		if d == nil {
			return 0
		}
		w, h := d.Size()
		return w * h * 4
	}
	if len(im.frames) > 0 {
		return size(im.frames[0]) * len(im.frames)
	}
	return size(im.data)
}

// decodedAgain is raw's pixels, as an image shows them.
func decodedAgain(raw []byte) *zp.ImageData {
	img, _, err := decodeImage(raw)
	if err != nil {
		return nil
	}
	return zp.NewImage(img)
}

// bring has the pixels im let go of decoded again: now, or (later) in the
// background, for a frame to come (z.mu held).
func (z *Zero) bring(im *zeroImage, later bool) {
	if im.data != nil || im.raw == nil || im.w <= 0 {
		return
	}
	if !later {
		im.data = decodedAgain(im.raw)
		z.imagesDone++
		return
	}
	if im.coming {
		return
	}
	im.coming = true
	go func() {
		decoding <- struct{}{}
		d := decodedAgain(im.raw)
		<-decoding
		z.mu.Lock()
		defer z.mu.Unlock()
		if im.coming = false; im.data == nil {
			im.data = d
		}
		z.imagesDone++
		z.notify()
	}()
}

const (
	// quickLayout is a layout that takes so little that the page has one
	// whenever an image comes.
	quickLayout = 8 * time.Millisecond
	// imagesWait is how long, at most, images that have come wait for
	// others, to be laid out with them.
	imagesWait = 400 * time.Millisecond
)

// imagesDue is the count of images come that a frame lays out d with:
// imgGen, or on a page that takes a while to lay out, the last layout's
// till that's long enough ago (three times what it took), when those
// that came meanwhile are laid out together. (wait: how long till then.)
func (z *Zero) imagesDue(d *zeroDoc, imgGen int) (gen int, wait time.Duration) {
	if d != z.cur || z.page == nil || d.needs.has(dueLayout) || imgGen == z.laid.img || z.laidTook < quickLayout || z.settling {
		return imgGen, 0
	}
	if wait = min(3*z.laidTook, imagesWait) - time.Since(z.laidAt); wait <= 0 {
		return imgGen, 0
	}
	return z.laid.img, wait
}

// wakeForImages has the page laid out in a while, for images that wait.
func (z *Zero) wakeForImages(wait time.Duration) {
	if z.imagesTimer.Swap(true) {
		return
	}
	z.waits.after(wait, func() {
		z.imagesTimer.Store(false)
		z.restyled()
	})
}
