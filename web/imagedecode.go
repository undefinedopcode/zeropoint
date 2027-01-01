package web

import (
	"bytes"
	"image"

	"github.com/undefinedopcode/zeropoint/web/internal/avif"
	"github.com/undefinedopcode/zeropoint/web/internal/jxl"
	"github.com/undefinedopcode/zeropoint/web/internal/pics"
)

// decodeImage decodes an image (a format image.Decode knows, AVIF
// whichever HEIF brand it's under, HEIC, or JPEG XL). A WebP's
// VP8 picture is BT.601 studio-range YCbCr, which image's YCbCr colour
// model (JPEG's: full range) would show washed out; it's converted as
// browsers do. Colours by a profile are turned to sRGB (icc.go), and a
// photo's turned as its EXIF says it was taken.
func decodeImage(data []byte) (image.Image, string, error) {
	img, format, err := decodeUnturned(data)
	if err == nil && img != nil && (format == "jpeg" || format == "png" || format == "webp") {
		img = pics.Turn(img, pics.Orientation(data))
	}
	return img, format, err
}

func decodeUnturned(data []byte) (image.Image, string, error) {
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
	if err != nil { // (what there is of one that's cut short, or damaged)
		if m, f, ok := pics.Mend(data); ok {
			return m, f, nil
		}
	}
	if err != nil || format != "webp" {
		return img, format, err
	}
	return pics.WebPRGB(img), format, nil
}
