package web

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/webpenc"
)

// encodeBitmap encodes b as an image of the type asked for: PNG, or
// JPEG or WebP at quality (0..1; else the default) (the rest fall back
// to PNG, as the spec allows); nil for an empty canvas. Any goroutine.
func encodeBitmap(b *canvas2d.Bitmap, typ string, quality float64) (string, []byte) {
	if b.W == 0 || b.H == 0 {
		return "", nil
	}
	img := &image.NRGBA{Pix: b.Get(0, 0, b.W, b.H), Stride: 4 * b.W, Rect: image.Rect(0, 0, b.W, b.H)}
	var buf bytes.Buffer
	if strings.ToLower(typ) == "image/jpeg" {
		q := 0.92
		if quality >= 0 && quality <= 1 {
			q = quality
		}
		// Transparent pixels are black in a JPEG, as in browsers.
		rgb := image.NewRGBA(img.Rect)
		copy(rgb.Pix, b.Pix)
		for i := 3; i < len(rgb.Pix); i += 4 {
			rgb.Pix[i] = 255
		}
		if jpeg.Encode(&buf, rgb, &jpeg.Options{Quality: max(1, int(q*100+0.5))}) == nil {
			return "image/jpeg", buf.Bytes()
		}
		buf.Reset()
	}
	if strings.ToLower(typ) == "image/webp" {
		q := 0.8
		if quality >= 0 && quality <= 1 {
			q = quality
		}
		if data, err := webpenc.Encode(img, q); err == nil {
			return "image/webp", data
		}
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if enc.Encode(&buf, img) != nil {
		return "", nil
	}
	return "image/png", buf.Bytes()
}
