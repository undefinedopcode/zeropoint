package web

import (
	"bytes"
	"image"

	"github.com/undefinedopcode/zeropoint/web/internal/avif"
	_ "github.com/undefinedopcode/zeropoint/web/internal/ico" // .ico and .cur, as image.Decode formats
	"github.com/undefinedopcode/zeropoint/web/internal/jxl"
)

// decodeImage decodes an image (a format image.Decode knows, AVIF
// whichever HEIF brand it's under, HEIC, or JPEG XL). A WebP's
// VP8 picture is BT.601 studio-range YCbCr, which image's YCbCr colour
// model (JPEG's: full range) would show washed out; it's converted as
// browsers do. Colours by a profile are turned to sRGB (icc.go).
func decodeImage(data []byte) (image.Image, string, error) {
	img, format, err := decodePixels(data)
	if err == nil && img != nil {
		if icc := iccOf(data, format); icc != nil {
			if p := parseICC(icc); p != nil && !p.plain() {
				switch img.(type) {
				case *image.CMYK, *image.Gray, *image.Gray16: // (not RGB)
				default:
					img = p.toSRGB(img)
				}
			}
		}
	}
	return img, format, err
}

// decodePixels is an image's pixels, as they are in it.
func decodePixels(data []byte) (image.Image, string, error) {
	if avif.Is(data) {
		img, err := avif.DecodeBytes(data)
		return img, "avif", err
	}
	if avif.IsHEIC(data) {
		img, err := avif.DecodeBytes(data)
		return img, "heic", err
	}
	if jxl.Is(data) {
		img, err := jxl.DecodeBytes(data)
		return img, "jxl", err
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		if g, ok := decodeLooseGIF(data); ok {
			return g, "gif", nil
		}
	}
	if err != nil || format != "webp" {
		return img, format, err
	}
	switch m := img.(type) {
	case *image.YCbCr:
		return studioRGBA(m, nil), format, nil
	case *image.NYCbCrA:
		return studioRGBA(&m.YCbCr, m), format, nil
	}
	return img, format, nil
}

// studioRGBA is yc (with a's alpha, if any) as NRGBA, its YCbCr taken
// as BT.601 studio range.
func studioRGBA(yc *image.YCbCr, a *image.NYCbCrA) *image.NRGBA {
	b := yc.Rect
	out := image.NewNRGBA(b)
	clamp := func(v int32) uint8 { return uint8(max(0, min(255, (v+512)>>10))) }
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := out.Pix[(y-b.Min.Y)*out.Stride:]
		for x := b.Min.X; x < b.Max.X; x++ {
			Y := (int32(yc.Y[yc.YOffset(x, y)]) - 16) * 1192 // (1.164, in 1024ths)
			ci := yc.COffset(x, y)
			cb, cr := int32(yc.Cb[ci])-128, int32(yc.Cr[ci])-128
			p := row[4*(x-b.Min.X):]
			p[0] = clamp(Y + 1634*cr)
			p[1] = clamp(Y - 401*cb - 832*cr)
			p[2] = clamp(Y + 2066*cb)
			p[3] = 255
			if a != nil {
				p[3] = a.A[a.AOffset(x, y)]
			}
		}
	}
	return out
}
