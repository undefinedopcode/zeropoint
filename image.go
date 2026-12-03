package zeropoint

import (
	"image"
	"image/draw"
	"math"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// ImageData is pixels the toolkit can draw, shown by Image elements (any
// number of them). Set replaces the pixels, from any goroutine; show the
// tree again to see them.
type ImageData struct {
	src atomic.Pointer[render.ImageSource]
}

var imageIDs atomic.Uint64

// NewImage makes ImageData from an image.
func NewImage(img image.Image) *ImageData {
	d := &ImageData{}
	d.Set(img)
	return d
}

// NewImageRGBA makes ImageData from w×h premultiplied RGBA pixels, rows
// top first; pix is used as is (don't change it afterwards).
func NewImageRGBA(w, h int, pix []byte) *ImageData {
	d := &ImageData{}
	d.SetRGBA(w, h, pix)
	return d
}

// Set replaces the pixels with img's.
func (d *ImageData) Set(img image.Image) {
	b := img.Bounds()
	rgba, ok := img.(*image.RGBA) // already premultiplied
	if !ok || rgba.Stride != 4*b.Dx() || b.Min != (image.Point{}) {
		rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	}
	d.SetRGBA(b.Dx(), b.Dy(), rgba.Pix)
}

// SetRGBA replaces the pixels as NewImageRGBA describes.
func (d *ImageData) SetRGBA(w, h int, pix []byte) {
	id, version := uint64(0), uint64(1)
	if old := d.src.Load(); old != nil {
		id, version = old.ID, old.Version+1
	} else {
		id = imageIDs.Add(1)
	}
	d.src.Store(&render.ImageSource{ID: id, Version: version, W: w, H: h, Pix: pix})
}

// UpdateRGBA replaces the pixels with w×h premultiplied RGBA pix that
// change often (a video, a web page): drawn without mipmaps, and, when
// dirty isn't nil, uploaded only where dirty says they changed since the
// last Set or Update. pix may be the same slice each time, changed in
// place, if it's changed and drawn on the UI thread only.
func (d *ImageData) UpdateRGBA(w, h int, pix []byte, dirty []image.Rectangle) {
	id, version := uint64(0), uint64(1)
	if old := d.src.Load(); old != nil {
		id, version = old.ID, old.Version+1
	} else {
		id = imageIDs.Add(1)
	}
	var rs []render.Rect
	if dirty != nil {
		rs = make([]render.Rect, 0, len(dirty))
		for _, r := range dirty {
			rs = append(rs, render.Rect{X: float32(r.Min.X), Y: float32(r.Min.Y), W: float32(r.Dx()), H: float32(r.Dy())})
		}
	}
	d.src.Store(&render.ImageSource{ID: id, Version: version, W: w, H: h, Pix: pix, Dirty: rs, Live: true})
}

// Pixels is the image's size and its pixels: premultiplied RGBA, rows
// top first. Don't change them.
func (d *ImageData) Pixels() (w, h int, pix []byte) {
	if s := d.src.Load(); s != nil {
		return s.W, s.H, s.Pix
	}
	return 0, 0, nil
}

// Size is the image's size in pixels.
func (d *ImageData) Size() (w, h int) {
	if s := d.src.Load(); s != nil {
		return s.W, s.H
	}
	return 0, 0
}

// ImageFit is how an Image fills its box.
type ImageFit uint8

const (
	FitContain ImageFit = iota // all of it, as large as fits, centered
	FitCover                   // filling the box, cropped, centered
	FitFill                    // stretched to the box
)

// Image shows img. Its natural size is its size in pixels (as logical
// pixels); given only a width or a height, it keeps its aspect ratio.
// Radius rounds it.
func Image(img *ImageData) *El {
	e := box(false, nil)
	e.image = img
	return e.widget("image")
}

// Fit sets how an Image fills its box (FitContain by default).
func (e *El) Fit(f ImageFit) *El { e.fit = f; return e }

// measureImage sizes an Image: its pixels, or keeping its aspect ratio
// when the layout knows one side.
func (n *node) measureImage(scale float32) layout.MeasureFunc {
	iw, ih := n.el.image.Size()
	return func(known [2]float32, _ [2]layout.AvailableSpace) [2]float32 {
		kw, kh := !math.IsNaN(float64(known[0])), !math.IsNaN(float64(known[1]))
		switch {
		case iw == 0 || ih == 0:
			return [2]float32{0, 0}
		case kw && kh:
			return known
		case kw:
			return [2]float32{known[0], known[0] * float32(ih) / float32(iw)}
		case kh:
			return [2]float32{known[1] * float32(iw) / float32(ih), known[1]}
		}
		return [2]float32{float32(iw) * scale, float32(ih) * scale}
	}
}

// paintImage draws an Image into its content box.
func (n *node) paintImage(l *render.List, content render.Rect, radii render.Radii, op float32) {
	src := n.el.image.src.Load()
	if src == nil || src.W == 0 || src.H == 0 || content.Empty() {
		return
	}
	iw, ih := float32(src.W), float32(src.H)
	dst, sr := content, render.Rect{W: iw, H: ih}
	switch n.el.fit {
	case FitContain:
		k := min(content.W/iw, content.H/ih)
		w, h := iw*k, ih*k
		dst = render.Rect{X: content.X + (content.W-w)/2, Y: content.Y + (content.H-h)/2, W: w, H: h}
	case FitCover:
		k := max(content.W/iw, content.H/ih)
		w, h := content.W/k, content.H/k
		sr = render.Rect{X: (iw - w) / 2, Y: (ih - h) / 2, W: w, H: h}
	}
	l.AddImage(render.Image{Rect: dst, Radii: radii, Src: src, SrcRect: sr, Opacity: op})
}
