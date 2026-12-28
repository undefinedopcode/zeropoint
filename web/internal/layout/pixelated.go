package layout

import (
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// image-rendering: pixelated (and crisp-edges): an image drawn larger
// keeps its pixels square-edged. It's drawn from a copy scaled up a whole
// number of times by repeating each pixel, which the renderer's smooth
// scaling then barely softens, kept until the image changes.

// maxPixelated is how large (a side, in pixels) a scaled-up copy gets.
const maxPixelated = 4096

var pixelated struct {
	sync.Mutex
	m map[uint64]*render.ImageSource
}

// pixelatedSource is src scaled up for drawing w×h device pixels, or src
// itself if it isn't drawn larger.
func pixelatedSource(src *render.ImageSource, w, h float32) *render.ImageSource {
	if src == nil || src.W <= 0 || src.H <= 0 || len(src.Pix) < 4*src.W*src.H {
		return src
	}
	kx, ky := int(w/float32(src.W)+0.5), int(h/float32(src.H)+0.5)
	kx, ky = max(1, min(kx, maxPixelated/src.W, 255)), max(1, min(ky, maxPixelated/src.H, 255))
	if kx < 2 && ky < 2 {
		return src
	}
	id := src.ID | uint64(kx)<<56 | uint64(ky)<<48 // (its own texture; IDs are far smaller)
	pixelated.Lock()
	defer pixelated.Unlock()
	if s := pixelated.m[id]; s != nil && s.Version == src.Version {
		return s
	}
	W, H := src.W*kx, src.H*ky
	pix := make([]byte, 4*W*H)
	for y := range src.H {
		row := pix[4*W*y*ky:]
		for x := range src.W {
			px := src.Pix[4*(y*src.W+x) : 4*(y*src.W+x)+4]
			for i := range kx {
				copy(row[4*(x*kx+i):], px)
			}
		}
		for i := 1; i < ky; i++ {
			copy(pix[4*W*(y*ky+i):4*W*(y*ky+i+1)], row[:4*W])
		}
	}
	if pixelated.m == nil || len(pixelated.m) >= 64 {
		pixelated.m = map[uint64]*render.ImageSource{}
	}
	s := &render.ImageSource{ID: id, Version: src.Version, W: W, H: H, Pix: pix, Live: src.Live}
	pixelated.m[id] = s
	return s
}
