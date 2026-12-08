//go:build ghostty

package ghostty

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"slices"
	"sync"
	"time"

	gt "go.mitchellh.com/libghostty"

	zp "github.com/undefinedopcode/zeropoint"
)

// Kitty graphics: libghostty stores the images and works out where each
// placement goes; Update copies the placements into the screen and keeps
// an ImageData per image, refreshed when its generation changes.

// imageKey is an image's: each screen keeps its own, IDs and all.
type imageKey struct {
	alt bool
	id  uint32
}

// kittyImage is an image's pixels as the toolkit holds them.
type kittyImage struct {
	data *zp.ImageData
	gen  uint64
	seen bool
}

var pngOnce sync.Once

// decodePNG decodes PNG data for libghostty, as straight RGBA.
func decodePNG(data []byte) (*gt.SysImage, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	n, ok := img.(*image.NRGBA)
	if !ok || n.Stride != 4*b.Dx() || b.Min != (image.Point{}) {
		n = image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
	}
	return &gt.SysImage{Width: uint32(b.Dx()), Height: uint32(b.Dy()), Data: n.Pix}, nil
}

// imageLimit is the bytes kept for images, as the options say: 0 turns
// kitty graphics off.
func (t *Terminal) imageLimit() uint64 {
	switch o := t.opts.ImageStorage; {
	case o < 0:
		return 0
	case o > 0:
		return uint64(o)
	}
	return 320 << 20 // as kitty's default
}

// enableKitty sets up kitty graphics for the terminal: PNG decoding, and
// the iterator over the placements, if the options have images on.
func (t *Terminal) enableKitty() error {
	pngOnce.Do(func() { gt.SysSetDecodePng(decodePNG) })
	if t.imageLimit() == 0 {
		return nil
	}
	var err error
	t.imgs, err = gt.NewRenderStateImageIterator()
	t.kitty = err == nil
	return err
}

// setKitty gives vt the storage limit and the local mediums (files,
// temporary files and shared memory), as the options say.
func (t *Terminal) setKitty(vt *gt.Terminal) error {
	limit := t.imageLimit()
	if err := vt.SetKittyImageStorageLimit(&limit); err != nil {
		return err
	}
	if limit == 0 || t.opts.NoImageFiles {
		return nil
	}
	if err := vt.SetKittyImageMediumFile(true); err != nil {
		return err
	}
	tmp := ""
	if err := vt.SetKittyImageMediumTempFile(&tmp); err != nil {
		return err
	}
	return vt.SetKittyImageMediumSharedMem(true)
}

// graphics is the active screen's image storage: asked for each time, as
// libghostty's handle is the screen's (the alternate screen has its own)
// and lasts only until the terminal next changes. nil if graphics are off.
func (t *Terminal) graphics() *gt.KittyGraphics {
	if !t.kitty {
		return nil
	}
	kg, err := t.vt.KittyGraphics()
	if err != nil {
		return nil
	}
	return kg
}

// advanceAnimations moves playing animations on (before the render state
// is updated) and reports when the next frame is due.
func (t *Terminal) advanceAnimations() time.Time {
	kg := t.graphics()
	if kg == nil {
		return time.Time{}
	}
	next, ok, err := kg.AdvanceAnimations(time.Since(epoch))
	if err != nil || !ok {
		return time.Time{}
	}
	return epoch.Add(max(next, time.Since(epoch)+8*time.Millisecond))
}

// copyImages fills s.Images from the render state's placements.
func (t *Terminal) copyImages(s *zp.TermScreen) {
	s.Images = s.Images[:0]
	kg := t.graphics()
	if kg == nil || t.imgs == nil || t.rs.ImageIterator(t.imgs) != nil {
		return
	}
	screen, _ := t.vt.ActiveScreen()
	alt := screen == gt.ScreenAlternate
	for _, k := range t.images {
		k.seen = false
	}
	for t.imgs.Next() {
		if err := t.imgs.InfoInto(&t.info); err != nil || t.info.Protocol != gt.ImageProtocolKitty {
			continue
		}
		in := &t.info
		k := t.image(kg, imageKey{alt, in.ImageID}, in.ImageGeneration)
		if k == nil {
			continue
		}
		k.seen = true
		layer := zp.TermImageAboveText
		switch in.Layer {
		case gt.ImageLayerBelowBackground:
			layer = zp.TermImageBelowBackground
		case gt.ImageLayerBelowText:
			layer = zp.TermImageBelowText
		}
		s.Images = append(s.Images, zp.TermImage{
			Image: k.data,
			SrcX:  float32(in.SourceX), SrcY: float32(in.SourceY), SrcW: float32(in.SourceWidth), SrcH: float32(in.SourceHeight),
			X: float32(in.ViewportCol)*t.cellW + float32(in.CellOffsetX),
			Y: float32(in.ViewportRow)*t.cellH + float32(in.CellOffsetY),
			W: float32(in.PixelWidth), H: float32(in.PixelHeight),
			Layer: layer, Z: in.Z,
		})
	}
	slices.SortStableFunc(s.Images, func(a, b zp.TermImage) int {
		if a.Layer != b.Layer {
			return int(a.Layer) - int(b.Layer)
		}
		return int(a.Z) - int(b.Z)
	})
	for id, k := range t.images {
		if !k.seen {
			delete(t.images, id) // off screen: its texture goes in time
		}
	}
}

// image is the toolkit's copy of the image at generation gen, converted
// from libghostty's format if it changed.
func (t *Terminal) image(kg *gt.KittyGraphics, key imageKey, gen uint64) *kittyImage {
	if t.images == nil {
		t.images = map[imageKey]*kittyImage{}
	}
	k := t.images[key]
	if k != nil && k.gen == gen {
		return k
	}
	img := kg.Image(key.id)
	if img == nil {
		return k
	}
	info, err := img.Info()
	if err != nil {
		return k
	}
	pix, err := img.Pixels()
	if err != nil {
		return k
	}
	w, h := int(info.Width), int(info.Height)
	rgba := toRGBA(pix, info.Format, w, h)
	if rgba == nil {
		return k
	}
	if k == nil {
		k = &kittyImage{data: zp.NewImageRGBA(w, h, rgba)}
		t.images[key] = k
	} else {
		// Sent again: a program redrawing it (atlui's tiles, an
		// animation's frames). Updated in place: without mipmaps, and
		// into the same texture while its size holds.
		var all []image.Rectangle
		if ow, oh := k.data.Size(); ow == w && oh == h {
			all = []image.Rectangle{image.Rect(0, 0, w, h)}
		}
		k.data.UpdateRGBA(w, h, rgba, all)
	}
	k.gen = gen
	return k
}

// toRGBA converts libghostty's pixels to premultiplied RGBA (a copy: the
// borrowed pixels don't outlive the next terminal call).
func toRGBA(pix []byte, f gt.KittyImageFormat, w, h int) []byte {
	n := w * h
	out := make([]byte, n*4)
	switch f {
	case gt.KittyImageFormatRGBA, gt.KittyImageFormatPNG: // PNGs are stored decoded
		if len(pix) < n*4 {
			return nil
		}
		for i := range n {
			r, g, b, a := pix[i*4], pix[i*4+1], pix[i*4+2], pix[i*4+3]
			out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = mul(r, a), mul(g, a), mul(b, a), a
		}
	case gt.KittyImageFormatRGB:
		if len(pix) < n*3 {
			return nil
		}
		for i := range n {
			out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = pix[i*3], pix[i*3+1], pix[i*3+2], 255
		}
	case gt.KittyImageFormatGrayAlpha:
		if len(pix) < n*2 {
			return nil
		}
		for i := range n {
			v := mul(pix[i*2], pix[i*2+1])
			out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = v, v, v, pix[i*2+1]
		}
	case gt.KittyImageFormatGray:
		if len(pix) < n {
			return nil
		}
		for i := range n {
			out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = pix[i], pix[i], pix[i], 255
		}
	default:
		return nil
	}
	return out
}

func mul(c, a byte) byte { return byte((uint16(c)*uint16(a) + 127) / 255) }
