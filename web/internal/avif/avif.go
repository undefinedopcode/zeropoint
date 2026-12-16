// Package avif decodes AVIF and HEIC still images (HEIF's, with AV1 or
// H.265 pictures): the primary item (a picture, or a grid of them), its
// alpha plane, and its rotation and mirroring, as NRGBA. Image
// sequences show their primary item.
package avif

import (
	"errors"
	"fmt"
	"image"
	"io"

	"github.com/go-avkit/av1"
	"github.com/go-avkit/av1/header"
	"github.com/go-avkit/av1/obu"
	"github.com/undefinedopcode/zeropoint/web/internal/heif"
)

// maxPixels bounds a picture (a grid's included).
const maxPixels = 1 << 26

// Is says whether data looks like AVIF (its ftyp's brands).
func Is(data []byte) bool { return hasBrand(data, "avif", "avis") }

func init() {
	image.RegisterFormat("avif", "????ftypavif", Decode, DecodeConfig)
	image.RegisterFormat("avif", "????ftypavis", Decode, DecodeConfig)
}

func registerHEIC(brand string) { image.RegisterFormat("heic", "????ftyp"+brand, Decode, DecodeConfig) }

// Decode decodes an AVIF or HEIC image.
func Decode(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return DecodeBytes(data)
}

// DecodeConfig is the image's size (after rotation).
func DecodeConfig(r io.Reader) (image.Config, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return image.Config{}, err
	}
	f, err := heif.Parse(data)
	if err != nil {
		return image.Config{}, err
	}
	it := f.Items[f.Primary]
	w, h, ok := it.Size()
	if !ok {
		return image.Config{}, heif.ErrFormat
	}
	if _, _, cw, ch, ok := it.Clap(w, h); ok {
		w, h = cw, ch
	}
	if rot, _, _ := it.Transform(); rot&1 == 1 {
		w, h = h, w
	}
	return image.Config{ColorModel: nil, Width: w, Height: h}, nil
}

// plane is a decoded picture as 8 bits a sample: Y (or alpha), and
// U and V at the picture's subsampling.
type plane struct {
	w, h       int
	y, u, v    []byte
	subX, subY int
	mono       bool
	matrix     int
	full       bool
}

// DecodeBytes decodes an AVIF or HEIC image.
func DecodeBytes(data []byte) (img image.Image, err error) {
	defer func() {
		if x := recover(); x != nil { // (a broken image, not a crash)
			img, err = nil, fmt.Errorf("heif: %v", x)
		}
	}()
	f, err := heif.Parse(data)
	if err != nil {
		return nil, err
	}
	prim := f.Items[f.Primary]
	pic, err := picture(f, prim)
	if err != nil {
		return nil, err
	}
	out := pic.rgba()
	for _, id := range f.RefsTo(prim.ID, "auxl") {
		a := f.Items[id]
		if a == nil || !a.IsAlpha() {
			continue
		}
		ap, err := picture(f, a)
		if err != nil || ap.w != pic.w || ap.h != pic.h {
			break // (no alpha, rather than no picture)
		}
		for y := range ap.h {
			for x := range ap.w {
				v := ap.y[y*ap.w+x]
				if !ap.full { // (limited range alpha)
					v = byte(max(0, min(255, (int(v)-16)*255/219)))
				}
				out.Pix[y*out.Stride+4*x+3] = v
			}
		}
		break
	}
	// (cropped to its clean aperture, then turned and mirrored)
	if x0, y0, cw, ch, ok := prim.Clap(out.Rect.Dx(), out.Rect.Dy()); ok {
		out = out.SubImage(image.Rect(x0, y0, x0+cw, y0+ch)).(*image.NRGBA)
		c := image.NewNRGBA(image.Rect(0, 0, cw, ch))
		for y := range ch {
			copy(c.Pix[y*c.Stride:y*c.Stride+4*cw], out.Pix[y*out.Stride:])
		}
		out = c
	}
	return transform(out, prim), nil
}

// picture decodes an item: an av01 or hvc1 picture, or a grid of them.
func picture(f *heif.File, it *heif.Item) (*plane, error) {
	switch it.Type {
	case "av01":
		return av01(f, it)
	case "hvc1":
		return hvc1(f, it)
	case "grid":
		data, err := f.Data(it)
		if err != nil {
			return nil, err
		}
		g, err := heif.ParseGrid(data)
		if err != nil {
			return nil, err
		}
		tiles := f.Refs(it.ID, "dimg")
		if len(tiles) != g.Rows*g.Cols || g.W <= 0 || g.H <= 0 || g.W*g.H > maxPixels {
			return nil, heif.ErrFormat
		}
		var out *plane
		var tw, th int
		for i, id := range tiles {
			t := f.Items[id]
			if t == nil || t.Type != "av01" && t.Type != "hvc1" {
				return nil, heif.ErrFormat
			}
			p, err := picture(f, t)
			if err != nil {
				return nil, err
			}
			if out == nil {
				tw, th = p.w, p.h
				out = &plane{w: g.W, h: g.H, subX: p.subX, subY: p.subY, mono: p.mono, matrix: p.matrix, full: p.full}
				out.y = make([]byte, g.W*g.H)
				if !p.mono {
					cw, ch := (g.W+p.subX)>>p.subX, (g.H+p.subY)>>p.subY
					out.u, out.v = make([]byte, cw*ch), make([]byte, cw*ch)
				}
			} else if p.w != tw || p.h != th || p.subX != out.subX || p.subY != out.subY || p.mono != out.mono {
				return nil, heif.ErrFormat
			}
			out.paste(p, (i%g.Cols)*tw, (i/g.Cols)*th)
		}
		return out, nil
	}
	return nil, fmt.Errorf("heif: item type %q", it.Type)
}

// paste copies p into o at (x0, y0), clipped.
func (o *plane) paste(p *plane, x0, y0 int) {
	cp := func(dst []byte, dw, dh int, src []byte, sw, sh, x0, y0 int) {
		for y := 0; y < sh && y0+y < dh; y++ {
			if x0 >= dw {
				return
			}
			n := min(sw, dw-x0)
			copy(dst[(y0+y)*dw+x0:], src[y*sw:y*sw+n])
		}
	}
	cp(o.y, o.w, o.h, p.y, p.w, p.h, x0, y0)
	if o.mono {
		return
	}
	cw, ch := (o.w+o.subX)>>o.subX, (o.h+o.subY)>>o.subY
	pw, ph := (p.w+p.subX)>>p.subX, (p.h+p.subY)>>p.subY
	cp(o.u, cw, ch, p.u, pw, ph, x0>>o.subX, y0>>o.subY)
	cp(o.v, cw, ch, p.v, pw, ph, x0>>o.subX, y0>>o.subY)
}

// av01 decodes an AV1 item: its av1C's OBUs, then its data.
func av01(f *heif.File, it *heif.Item) (p *plane, err error) {
	data, err := f.Data(it)
	if err != nil {
		return nil, err
	}
	if c := it.Prop("av1C"); len(c) > 4 && c[0] == 0x81 {
		data = append(append([]byte(nil), c[4:]...), data...)
	}
	matrix, full, haveColr := it.Colr()
	if !haveColr {
		matrix, full = seqColor(data)
	}
	defer func() {
		if x := recover(); x != nil {
			p, err = nil, fmt.Errorf("avif: %v", x)
		}
	}()
	var d av1.Decoder
	pics, err := d.Decode(data)
	if err != nil {
		return nil, err
	}
	if len(pics) == 0 {
		return nil, errors.New("avif: no picture")
	}
	pic := pics[len(pics)-1]
	if pic.Width*pic.Height > maxPixels || pic.Width <= 0 || pic.Height <= 0 {
		return nil, heif.ErrFormat
	}
	p = &plane{w: pic.Width, h: pic.Height, subX: pic.SubX, subY: pic.SubY, mono: pic.NumPlanes < 3, matrix: matrix, full: full}
	shift := uint(pic.BitDepth - 8)
	px := func(v uint16) byte {
		if shift > 0 {
			v = (v + 1<<(shift-1)) >> shift
		}
		return byte(min(v, 255))
	}
	conv := func(pl int, w, h int) []byte {
		out := make([]byte, w*h)
		src := pic.Planes[pl]
		for y := range h {
			row := src.Pix[y*src.Stride:]
			for x := range w {
				out[y*w+x] = px(row[x])
			}
		}
		return out
	}
	p.y = conv(0, p.w, p.h)
	if !p.mono {
		cw, ch := (p.w+p.subX)>>p.subX, (p.h+p.subY)>>p.subY
		p.u, p.v = conv(1, cw, ch), conv(2, cw, ch)
	}
	return p, nil
}

// seqColor is the sequence header's matrix and range (BT.601 limited,
// if none).
func seqColor(data []byte) (int, bool) {
	units, err := obu.ParseSection5(data, obu.Limits{})
	if err == nil {
		for _, u := range units {
			if u.Type != obu.TypeSequenceHeader {
				continue
			}
			var hd header.Decoder
			if res, err := hd.Decode(u); err == nil && res.Seq != nil {
				return int(res.Seq.Color.MatrixCoefficients), res.Seq.Color.ColorRange
			}
		}
	}
	return 6, false
}

// rgba converts the picture by its matrix (BT.709, BT.601, BT.2020;
// identity: GBR) and range.
func (p *plane) rgba() *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, p.w, p.h))
	kr, kb := 0.299, 0.114 // BT.601
	switch p.matrix {
	case 1:
		kr, kb = 0.2126, 0.0722
	case 9, 10:
		kr, kb = 0.2627, 0.0593
	case 4:
		kr, kb = 0.30, 0.11
	case 7:
		kr, kb = 0.212, 0.087
	}
	kg := 1 - kr - kb
	ys, yo, cs := 1.0, 0.0, 1.0
	if !p.full {
		ys, yo, cs = 255.0/219, 16, 255.0/224
	}
	// (fixed point, 16 bits)
	fy := int32(ys * 65536)
	fcr := int32(2 * (1 - kr) * cs * 65536)
	fcb := int32(2 * (1 - kb) * cs * 65536)
	fgb := int32(2 * (1 - kb) * kb / kg * cs * 65536)
	fgr := int32(2 * (1 - kr) * kr / kg * cs * 65536)
	clamp := func(v int32) uint8 { return uint8(max(0, min(255, (v+32768)>>16))) }
	cw := (p.w + p.subX) >> p.subX
	for y := range p.h {
		row := out.Pix[y*out.Stride:]
		crow := (y >> p.subY) * cw
		for x := range p.w {
			o := row[4*x:]
			o[3] = 255
			Y := (int32(p.y[y*p.w+x]) - int32(yo)) * fy
			if p.mono {
				v := clamp(Y)
				o[0], o[1], o[2] = v, v, v
				continue
			}
			ci := crow + x>>p.subX
			u, v := int32(p.u[ci])-128, int32(p.v[ci])-128
			if p.matrix == 0 { // (identity: Y is G, U is B, V is R)
				o[0], o[1], o[2] = p.v[ci], p.y[y*p.w+x], p.u[ci]
				continue
			}
			o[0] = clamp(Y + fcr*v)
			o[1] = clamp(Y - fgb*u - fgr*v)
			o[2] = clamp(Y + fcb*u)
		}
	}
	return out
}

// transform applies the item's rotation and mirroring, in their order.
func transform(img *image.NRGBA, it *heif.Item) *image.NRGBA {
	rot, mir, order := it.Transform()
	for _, op := range order {
		switch op {
		case "irot":
			for range rot {
				img = rotate(img)
			}
		case "imir":
			img = mirror(img, mir)
		}
	}
	return img
}

// rotate turns img a quarter counter-clockwise.
func rotate(img *image.NRGBA) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := range h {
		for x := range w {
			copy(out.Pix[(w-1-x)*out.Stride+4*y:][:4], img.Pix[y*img.Stride+4*x:][:4])
		}
	}
	return out
}

// mirror flips img: axis 0 vertical (left and right), 1 horizontal.
func mirror(img *image.NRGBA, axis int) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewNRGBA(img.Rect)
	for y := range h {
		for x := range w {
			sx, sy := w-1-x, y
			if axis == 1 {
				sx, sy = x, h-1-y
			}
			copy(out.Pix[y*out.Stride+4*x:][:4], img.Pix[sy*img.Stride+4*sx:][:4])
		}
	}
	return out
}
