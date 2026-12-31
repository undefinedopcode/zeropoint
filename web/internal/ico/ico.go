// Package ico decodes Windows icons (.ico, and .cur): the largest of
// their pictures, a PNG or a BMP (1, 4, 8, 24 or 32 bits a pixel, with
// its AND mask for transparency). Importing it registers the format with
// package image.
package ico

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
)

func init() {
	image.RegisterFormat("ico", "\x00\x00\x01\x00", Decode, DecodeConfig)
	image.RegisterFormat("cur", "\x00\x00\x02\x00", Decode, DecodeConfig)
}

var errFormat = errors.New("ico: not a valid icon")

type entry struct {
	w, h         int
	bits, planes int
	size, offset uint32
}

// entries are the icon's pictures, from its directory.
func entries(b []byte) ([]entry, error) {
	if len(b) < 6 || b[0] != 0 || b[1] != 0 || (b[2] != 1 && b[2] != 2) || b[3] != 0 {
		return nil, errFormat
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	if n == 0 || len(b) < 6+16*n {
		return nil, errFormat
	}
	out := make([]entry, 0, n)
	for i := range n {
		d := b[6+16*i:]
		e := entry{w: int(d[0]), h: int(d[1]), planes: int(binary.LittleEndian.Uint16(d[4:])), bits: int(binary.LittleEndian.Uint16(d[6:])),
			size: binary.LittleEndian.Uint32(d[8:]), offset: binary.LittleEndian.Uint32(d[12:])}
		if e.w == 0 {
			e.w = 256
		}
		if e.h == 0 {
			e.h = 256
		}
		if uint64(e.offset)+uint64(e.size) > uint64(len(b)) || e.size < 8 {
			continue
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, errFormat
	}
	return out, nil
}

// best is the largest picture, the deepest of those.
func best(es []entry) entry {
	b := es[0]
	for _, e := range es[1:] {
		if e.w*e.h > b.w*b.h || e.w*e.h == b.w*b.h && e.bits > b.bits {
			b = e
		}
	}
	return b
}

// Decode decodes an icon's largest picture.
func Decode(r io.Reader) (image.Image, error) {
	b, err := io.ReadAll(io.LimitReader(r, 64<<20))
	if err != nil {
		return nil, err
	}
	return DecodeBytes(b)
}

// DecodeBytes is Decode, from bytes.
func DecodeBytes(b []byte) (image.Image, error) {
	es, err := entries(b)
	if err != nil {
		return nil, err
	}
	e := best(es)
	return picture(b[e.offset : e.offset+e.size])
}

// HotSpot is where a cursor's (.cur) largest picture has the pointer's
// place; false if it isn't one.
func HotSpot(b []byte) (x, y int, ok bool) {
	es, err := entries(b)
	if err != nil || b[2] != 2 {
		return 0, 0, false
	}
	e := best(es)
	return e.planes, e.bits, true // (where an icon has those)
}

// DecodeConfig is the largest picture's size.
func DecodeConfig(r io.Reader) (image.Config, error) {
	b, err := io.ReadAll(io.LimitReader(r, 64<<20))
	if err != nil {
		return image.Config{}, err
	}
	es, err := entries(b)
	if err != nil {
		return image.Config{}, err
	}
	e := best(es)
	d := b[e.offset : e.offset+e.size]
	if bytes.HasPrefix(d, []byte("\x89PNG")) {
		return png.DecodeConfig(bytes.NewReader(d))
	}
	return image.Config{ColorModel: color.NRGBAModel, Width: e.w, Height: e.h}, nil
}

// picture decodes one of the pictures: a PNG, or a BMP's DIB (no file
// header; its height twice the picture's, for the AND mask after it).
func picture(d []byte) (image.Image, error) {
	if bytes.HasPrefix(d, []byte("\x89PNG")) {
		return png.Decode(bytes.NewReader(d))
	}
	if len(d) < 40 {
		return nil, errFormat
	}
	hs := int(binary.LittleEndian.Uint32(d))
	w := int(int32(binary.LittleEndian.Uint32(d[4:])))
	h := int(int32(binary.LittleEndian.Uint32(d[8:]))) / 2
	bits := int(binary.LittleEndian.Uint16(d[14:]))
	comp := binary.LittleEndian.Uint32(d[16:])
	used := int(binary.LittleEndian.Uint32(d[32:]))
	if hs < 40 || hs > len(d) || w <= 0 || h <= 0 || w > 1024 || h > 1024 || (comp != 0 && comp != 3) {
		return nil, errFormat
	}
	var pal []color.NRGBA
	p := hs
	if bits <= 8 {
		n := used
		if n == 0 {
			n = 1 << bits
		}
		if p+4*n > len(d) {
			return nil, errFormat
		}
		pal = make([]color.NRGBA, n)
		for i := range pal {
			q := d[p+4*i:]
			pal[i] = color.NRGBA{q[2], q[1], q[0], 255}
		}
		p += 4 * n
	}
	switch bits {
	case 1, 4, 8, 24, 32:
	default:
		return nil, errFormat
	}
	stride := (w*bits + 31) / 32 * 4
	maskStride := (w + 31) / 32 * 4
	if p+stride*h > len(d) {
		return nil, errFormat
	}
	mask := d[p+stride*h:]
	hasMask := len(mask) >= maskStride*h
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := range h {
		row := d[p+stride*(h-1-y):] // bottom up
		for x := range w {
			var c color.NRGBA
			switch bits {
			case 32:
				q := row[4*x:]
				c = color.NRGBA{q[2], q[1], q[0], q[3]}
				anyAlpha = anyAlpha || q[3] != 0
			case 24:
				q := row[3*x:]
				c = color.NRGBA{q[2], q[1], q[0], 255}
			default:
				per := 8 / bits
				v := int(row[x/per]>>(8-bits*(x%per+1))) & (1<<bits - 1)
				if v < len(pal) {
					c = pal[v]
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	// The AND mask says what's transparent, but for 32-bit pictures with
	// an alpha channel of their own.
	if hasMask && !(bits == 32 && anyAlpha) {
		for y := range h {
			row := mask[maskStride*(h-1-y):]
			for x := range w {
				if row[x/8]>>(7-x%8)&1 != 0 {
					img.Pix[y*img.Stride+4*x+3] = 0
				} else if bits == 32 {
					img.Pix[y*img.Stride+4*x+3] = 255
				}
			}
		}
	}
	return img, nil
}
