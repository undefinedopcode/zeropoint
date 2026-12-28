package layout

import (
	"fmt"
	"math"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// borderImage paints box b's border-image round its border box x, y, w,
// h, its borders sd, in their place. False if there's no image to paint
// (not loaded, or broken): the borders are painted then.
func (pt *painter) borderImage(x, y, w, h float32, b *Box, sd [4]side) bool {
	s := b.Style
	im, bi := s.BorderImage, s.BorderImageParts()
	if u := pictureURL(s, im); u != im.URL {
		as := *im
		as.URL, im = u, &as
	}
	// The image's area: the border box, and what it's outset by.
	size := func(v style.BorderImageSize, bw, base float32) float32 {
		if v.IsLen {
			return max(0, v.Len.Resolve(base))
		}
		return v.N * bw
	}
	var out [4]float32
	for i := range 4 {
		out[i] = size(bi.Outset[i], sd[i].w, 0)
	}
	x, y, w, h = x-out[3], y-out[0], w+out[1]+out[3], h+out[0]+out[2]
	// Its natural size: a gradient's is the area's.
	nw, nh := w, h
	if im.URL != "" {
		if pt.images == nil {
			return false
		}
		iw, ih, ok := pt.images.Natural(im.URL)
		if !ok || iw < 0 {
			return false
		}
		if si, ok := pt.images.(SizelessImages); ok {
			if nw, nh, r, sizeless := si.Sizeless(im.URL); sizeless {
				auto := style.Length{Kind: style.Auto}
				iw, ih = bgSize(&style.BgLayer{SizeW: auto, SizeH: auto}, w, h, nw, nh, r)
			}
		}
		if iw <= 0 || ih <= 0 {
			return false
		}
		if im.Density > 0 {
			iw, ih = iw/im.Density, ih/im.Density
		}
		nw, nh = iw, ih
	} else if im.Grad == nil {
		return false
	}
	if !pt.visible(x, y, w, h) {
		return true
	}
	var sl, wd [4]float32 // the slices in the image, and how wide each is painted
	for i := range 4 {
		full, base := nh, h
		if i%2 == 1 {
			full, base = nw, w
		}
		sl[i] = min(size(bi.Slice[i], 1, full), full)
		if bi.Width[i].IsAuto {
			wd[i] = sl[i]
		} else {
			wd[i] = size(bi.Width[i], sd[i].w, base)
		}
	}
	if f := min(w/max(wd[1]+wd[3], 1e-6), h/max(wd[0]+wd[2], 1e-6)); f < 1 {
		for i := range wd {
			wd[i] *= f
		}
	}
	src := &slicer{pt: pt, im: im, w: nw, h: nh}
	// across and down: the slices' bounds in the image, and where they go.
	sx, sy := [4]float32{0, sl[3], nw - sl[1], nw}, [4]float32{0, sl[0], nh - sl[2], nh}
	dx, dy := [4]float32{x, x + wd[3], x + w - wd[1], x + w}, [4]float32{y, y + wd[0], y + h - wd[2], y + h}
	for r := range 3 {
		for c := range 3 {
			if r == 1 && c == 1 && !bi.Fill {
				continue
			}
			a := [4]float32{sx[c], sy[r], sx[c+1] - sx[c], sy[r+1] - sy[r]}
			d := [4]float32{dx[c], dy[r], dx[c+1] - dx[c], dy[r+1] - dy[r]}
			if a[2] <= 0 || a[3] <= 0 || d[2] <= 0 || d[3] <= 0 {
				continue
			}
			// A tile's size, and how it's repeated.
			tw, th, rx, ry := d[2], d[3], "stretch", "stretch"
			if c == 1 {
				k := float32(1)
				switch {
				case r != 1:
					k = d[3] / a[3]
				case sl[0] > 0 && wd[0] > 0:
					k = wd[0] / sl[0]
				case sl[2] > 0 && wd[2] > 0:
					k = wd[2] / sl[2]
				}
				tw, rx = a[2]*k, bi.Repeat[0]
			}
			if r == 1 {
				k := float32(1)
				switch {
				case c != 1:
					k = d[2] / a[2]
				case sl[3] > 0 && wd[3] > 0:
					k = wd[3] / sl[3]
				case sl[1] > 0 && wd[1] > 0:
					k = wd[1] / sl[1]
				}
				th, ry = a[3]*k, bi.Repeat[1]
			}
			xs, tw := sliceTiles(rx, d[0], d[2], tw)
			ys, th := sliceTiles(ry, d[1], d[3], th)
			if len(xs) == 0 || len(ys) == 0 {
				continue
			}
			img := src.slice(a, tw, th)
			if img == nil {
				continue
			}
			clip := rx == "repeat" || ry == "repeat"
			if clip {
				pt.t.List.PushClip(render.Clip{Rect: pt.dev(d[0], d[1], d[2], d[3])})
			}
			for _, ty := range ys {
				for _, tx := range xs {
					// (whole pixels, where tiles touch: no seams)
					r := pt.dev(tx, ty, tw, th)
					if len(xs) > 1 && rx != "space" {
						x0, x1 := roundf(r.X), roundf(r.X+r.W)
						r.X, r.W = x0, x1-x0
					}
					if len(ys) > 1 && ry != "space" {
						y0, y1 := roundf(r.Y), roundf(r.Y+r.H)
						r.Y, r.H = y0, y1-y0
					}
					img := img
					if b.Style.PixelatedImages() {
						img = pixelatedSource(img, r.W, r.H)
					}
					pt.t.List.AddImage(render.Image{Rect: r, Src: img, Opacity: pt.t.Opacity})
				}
			}
			if clip {
				pt.t.List.PopClip()
			}
		}
	}
	return true
}

// sliceTiles is where tiles t long go along an edge from at, room long,
// and how long they are then.
func sliceTiles(how string, at, room, t float32) ([]float32, float32) {
	const most = 4096
	var n int
	step := t
	switch how {
	case "repeat":
		// (one in the middle, and on each way)
		first := at + (room-t)/2
		k := float32(math.Ceil(float64((first - at) / t)))
		if first > at {
			first -= k * t
		}
		at, n = first, int(math.Ceil(float64((at+room-first)/t-1e-3)))
	case "round":
		n = max(1, int(math.Round(float64(room/t))))
		t = room / float32(n)
		step = t
	case "space":
		n = int(math.Floor(float64(room/t) + 1e-3))
		gap := (room - float32(n)*t) / float32(n+1)
		at, step = at+gap, t+gap
	default:
		return []float32{at}, room
	}
	if n > most {
		return []float32{at}, room // (too fine to see)
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = at + float32(i)*step
	}
	return out, t
}

// slicer cuts slices out of an image w by h.
type slicer struct {
	pt   *painter
	im   *style.Image
	w, h float32
}

// slice is the part a of the image (x, y, w, h), to be painted tw by th.
func (s *slicer) slice(a [4]float32, tw, th float32) *render.ImageSource {
	k := s.pt.t.Scale
	if s.im.URL == "" {
		pw, ph := int(math.Ceil(float64(min(tw*k, 1024)))), int(math.Ceil(float64(min(th*k, 1024))))
		pw, ph = max(pw, 1), max(ph, 1)
		key := fmt.Sprintf("bislice|%p|%g|%g|%v|%dx%d", s.im.Grad, s.w, s.h, a, pw, ph)
		return s.pt.raster(key, pw, ph, func() []byte {
			// (drawn whole, so that the slice is its size, then cut out)
			fw, fh := float64(s.w)*float64(pw)/float64(a[2]), float64(s.h)*float64(ph)/float64(a[3])
			f := math.Min(1, 4096/math.Max(fw, fh))
			gw, gh := max(1, int(math.Round(fw*f))), max(1, int(math.Round(fh*f)))
			pix := gradientPixels(s.im.Grad, float64(s.w), float64(s.h), gw, gh)
			return cutOut(pix, gw, gh, a, s.w, s.h, pw, ph)
		})
	}
	// As big as the image is, or as it's painted for one that scales.
	d := s.pt.images.Pixels(s.im.URL, int(math.Ceil(float64(s.w*max(1, tw*k/a[2])))), int(math.Ceil(float64(s.h*max(1, th*k/a[3])))))
	if d == nil {
		return nil
	}
	iw, ih, pix := d.Pixels()
	pw, ph := max(1, int(math.Round(float64(a[2]*float32(iw)/s.w)))), max(1, int(math.Round(float64(a[3]*float32(ih)/s.h))))
	if len(pix) == 0 {
		return nil
	}
	key := fmt.Sprintf("bislice|%s|%p|%v|%dx%d", s.im.URL, &pix[0], a, pw, ph)
	return s.pt.raster(key, pw, ph, func() []byte { return cutOut(pix, iw, ih, a, s.w, s.h, pw, ph) })
}

// cutOut is part a of an image w by h, whose pixels are pix (iw by ih,
// four bytes each), pw by ph pixels of it.
func cutOut(pix []byte, iw, ih int, a [4]float32, w, h float32, pw, ph int) []byte {
	if len(pix) < iw*ih*4 {
		return nil
	}
	out := make([]byte, pw*ph*4)
	x0, y0 := int(math.Round(float64(a[0]*float32(iw)/w))), int(math.Round(float64(a[1]*float32(ih)/h)))
	for y := range ph {
		sy := min(max(y0+y, 0), ih-1)
		for x := range pw {
			sx := min(max(x0+x, 0), iw-1)
			copy(out[(y*pw+x)*4:][:4], pix[(sy*iw+sx)*4:][:4])
		}
	}
	return out
}

func roundf(v float32) float32 { return float32(math.Round(float64(v))) }
