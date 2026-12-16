package avif

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/go-avkit/h265"
	"github.com/undefinedopcode/zeropoint/web/internal/heif"
)

// HEIC is HEIF with H.265 pictures: this package decodes it as it does
// AVIF (its grids, alpha, rotation and mirroring), its pictures by
// github.com/go-avkit/h265.

// IsHEIC says whether data looks like HEIC (its ftyp's brands).
func IsHEIC(data []byte) bool {
	return hasBrand(data, "heic", "heix", "heim", "heis", "hevc", "hevx")
}

// hasBrand says whether data's ftyp lists one of brands.
func hasBrand(data []byte, brands ...string) bool {
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return false
	}
	n := min(len(data), int(binary.BigEndian.Uint32(data)))
	for i := 8; i+4 <= n; i += 4 {
		if i == 12 {
			continue // (minor version)
		}
		for _, b := range brands {
			if string(data[i:i+4]) == b {
				return true
			}
		}
	}
	return false
}

func init() {
	for _, b := range []string{"heic", "heix", "hevc", "hevx"} {
		registerHEIC(b)
	}
}

// hvc1 decodes an H.265 item: its hvcC's parameter sets, then its data
// (NAL units after their lengths).
func hvc1(f *heif.File, it *heif.Item) (p *plane, err error) {
	data, err := f.Data(it)
	if err != nil {
		return nil, err
	}
	c := it.Prop("hvcC")
	if len(c) < 23 {
		return nil, heif.ErrFormat
	}
	lengthSize := int(c[21]&3) + 1
	var units []h265.Unit
	n, q := int(c[22]), c[23:]
	for range n {
		if len(q) < 3 {
			return nil, heif.ErrFormat
		}
		count := int(binary.BigEndian.Uint16(q[1:]))
		q = q[3:]
		for range count {
			if len(q) < 2 || len(q) < 2+int(binary.BigEndian.Uint16(q)) {
				return nil, heif.ErrFormat
			}
			l := int(binary.BigEndian.Uint16(q))
			us, err := h265.SplitLengthPrefixed(q[:2+l], 2)
			if err != nil {
				return nil, heif.ErrFormat
			}
			units = append(units, us...)
			q = q[2+l:]
		}
	}
	us, err := h265.SplitLengthPrefixed(data, lengthSize)
	if err != nil {
		return nil, err
	}
	units = append(units, us...)
	matrix, full, haveColr := it.Colr()
	if !haveColr {
		matrix, full = 6, false // (BT.601, limited: HEIF's default)
	}
	defer func() {
		if x := recover(); x != nil {
			p, err = nil, fmt.Errorf("heic: %v", x)
		}
	}()
	d := h265.NewDecoder(h265.Options{Limits: h265.Limits{MaxPixels: maxPixels, MaxDPBBytes: 256 << 20}})
	var outs []h265.Output
	for _, u := range units {
		o, err := d.Decode(u)
		if err != nil {
			return nil, err
		}
		outs = append(outs, o...)
	}
	o, err := d.Flush()
	if err != nil {
		return nil, err
	}
	outs = append(outs, o...)
	if len(outs) == 0 || outs[len(outs)-1].Picture == nil {
		return nil, errors.New("heic: no picture")
	}
	pic := outs[len(outs)-1].Picture
	y := pic.Planes[0]
	if y.Width <= 0 || y.Height <= 0 || y.Width*y.Height > maxPixels || pic.Components != 1 && pic.Components != 3 {
		return nil, heif.ErrFormat
	}
	p = &plane{w: y.Width, h: y.Height, mono: pic.Components < 3, matrix: matrix, full: full}
	conv := func(pl h265.Plane, depth int) []byte {
		out := make([]byte, pl.Width*pl.Height)
		shift := uint(max(0, depth-8))
		for r := range pl.Height {
			for c := range pl.Width {
				var v uint32
				if pl.Pix8 != nil {
					v = uint32(pl.Pix8[r*pl.Stride+c])
				} else {
					v = uint32(pl.Pix16[r*pl.Stride+c])
					if shift > 0 {
						v = (v + 1<<(shift-1)) >> shift
					}
				}
				out[r*pl.Width+c] = byte(min(v, 255))
			}
		}
		return out
	}
	p.y = conv(y, pic.BitDepth[0])
	if !p.mono {
		u := pic.Planes[1]
		if u.Width*2 <= y.Width+1 {
			p.subX = 1
		}
		if u.Height*2 <= y.Height+1 {
			p.subY = 1
		}
		if u.Width != (p.w+p.subX)>>p.subX || u.Height != (p.h+p.subY)>>p.subY {
			return nil, heif.ErrFormat
		}
		p.u, p.v = conv(u, pic.BitDepth[1]), conv(pic.Planes[2], pic.BitDepth[2])
	}
	return p, nil
}
