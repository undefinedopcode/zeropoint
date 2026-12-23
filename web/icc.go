package web

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	"image/draw"
	"io"
	"math"
	"slices"
)

// Images' colour profiles: an RGB image whose ICC profile isn't sRGB's
// (a phone's Display P3 photo, an Adobe RGB one) is turned to sRGB, as
// what it's drawn on is. Profiles by matrix and curves are read; ones by
// lookup table (printers', some scanners'), grey and CMYK ones aren't.

// iccOf is the ICC profile an image file has in it (nil: none).
func iccOf(data []byte, format string) []byte {
	switch format {
	case "jpeg":
		return jpegICC(data)
	case "png":
		return pngICC(data)
	case "webp":
		for p := data[min(12, len(data)):]; len(p) >= 8; {
			n := int(binary.LittleEndian.Uint32(p[4:]))
			if n < 0 || n > len(p)-8 {
				return nil
			}
			if string(p[:4]) == "ICCP" {
				return p[8 : 8+n]
			}
			p = p[min(8+n+n&1, len(p)):]
		}
	}
	return nil
}

func jpegICC(data []byte) []byte {
	const tag = "ICC_PROFILE\x00"
	parts := map[byte][]byte{}
	for p := data[min(2, len(data)):]; len(p) >= 4 && p[0] == 0xff; {
		m, n := p[1], int(binary.BigEndian.Uint16(p[2:]))
		if m == 0xff { // (fill)
			p = p[1:]
			continue
		}
		if m == 0xda || m == 0xd9 || n < 2 || n > len(p)-2 {
			break
		}
		if b := p[4 : 2+n]; m == 0xe2 && len(b) > len(tag)+2 && string(b[:len(tag)]) == tag {
			parts[b[len(tag)]] = b[len(tag)+2:]
		}
		p = p[2+n:]
	}
	var out []byte
	for i := 1; i <= len(parts); i++ {
		out = append(out, parts[byte(i)]...)
	}
	return out
}

func pngICC(data []byte) []byte {
	for p := data[min(8, len(data)):]; len(p) >= 12; {
		n := int(binary.BigEndian.Uint32(p))
		if n < 0 || n > len(p)-12 {
			return nil
		}
		switch b := p[8 : 8+n]; string(p[4:8]) {
		case "IDAT", "sRGB":
			return nil
		case "iCCP":
			i := bytes.IndexByte(b, 0)
			if i < 0 || i+2 > len(b) {
				return nil
			}
			r, err := zlib.NewReader(bytes.NewReader(b[i+2:]))
			if err != nil {
				return nil
			}
			out, _ := io.ReadAll(io.LimitReader(r, 4<<20))
			return out
		}
		p = p[12+n:]
	}
	return nil
}

// iccProfile is one read: each channel's light by its 8-bit value, and
// what takes light to linear sRGB.
type iccProfile struct {
	curve [3][256]float64
	m     [3][3]float64
}

// d50ToSRGB takes ICC's XYZ (D50) to linear sRGB.
var d50ToSRGB = [3][3]float64{{3.1341359569, -1.6173863321, -0.4906619460}, {-0.9787954765, 1.9162543774, 0.0334427339}, {0.0719553798, -0.2289768264, 1.4053860350}}

func parseICC(b []byte) *iccProfile {
	if len(b) < 132 || string(b[16:20]) != "RGB " || string(b[20:24]) != "XYZ " {
		return nil
	}
	tags := map[string][]byte{}
	n := int(binary.BigEndian.Uint32(b[128:]))
	for i := 0; i < n && 144+12*i <= len(b); i++ {
		t := b[132+12*i:]
		off, size := uint64(binary.BigEndian.Uint32(t[4:])), uint64(binary.BigEndian.Uint32(t[8:]))
		if off+size > uint64(len(b)) || size < 8 {
			return nil
		}
		tags[string(t[:4])] = b[off : off+size]
	}
	if tags["A2B0"] != nil {
		return nil // (by table)
	}
	fixed := func(b []byte) float64 { return float64(int32(binary.BigEndian.Uint32(b))) / 65536 }
	p := &iccProfile{}
	var xyz [3][3]float64
	for c, k := range []string{"r", "g", "b"} {
		x := tags[k+"XYZ"]
		if len(x) < 20 || !p.setCurve(c, tags[k+"TRC"], fixed) {
			return nil
		}
		for i := range 3 {
			xyz[i][c] = fixed(x[8+4*i:])
		}
	}
	for i := range 3 {
		for j := range 3 {
			for k := range 3 {
				p.m[i][j] += d50ToSRGB[i][k] * xyz[k][j]
			}
		}
	}
	return p
}

// setCurve reads channel c's tone curve.
func (p *iccProfile) setCurve(c int, t []byte, fixed func([]byte) float64) bool {
	if len(t) < 12 {
		return false
	}
	var f func(x float64) float64
	switch string(t[:4]) {
	case "curv":
		n := int(binary.BigEndian.Uint32(t[8:]))
		if n < 0 || n > (len(t)-12)/2 {
			return false
		}
		at := func(i int) float64 { return float64(binary.BigEndian.Uint16(t[12+2*i:])) }
		switch n {
		case 0:
			f = func(x float64) float64 { return x }
		case 1:
			g := at(0) / 256
			f = func(x float64) float64 { return math.Pow(x, g) }
		default:
			f = func(x float64) float64 {
				v := x * float64(n-1)
				i := min(int(v), n-2)
				return (at(i) + (at(i+1)-at(i))*(v-float64(i))) / 65535
			}
		}
	case "para":
		kind := int(binary.BigEndian.Uint16(t[8:]))
		count := []int{1, 3, 4, 5, 7}
		if kind >= len(count) || len(t) < 12+4*count[kind] {
			return false
		}
		var v [7]float64 // g a b c d e f
		v[1] = 1
		for i := range count[kind] {
			v[i] = fixed(t[12+4*i:])
		}
		g, a, b, cc, d, e, ff := v[0], v[1], v[2], v[3], v[4], v[5], v[6]
		switch kind {
		case 1: // (below -b/a: 0)
			d = -b / a
		case 2: // (below: c, and it's added above)
			d, e, ff, cc = -b/a, cc, cc, 0
		}
		f = func(x float64) float64 {
			if kind > 0 && x < d {
				return cc*x + ff
			}
			return math.Pow(max(a*x+b, 0), g) + e
		}
	default:
		return false
	}
	for i := range p.curve[c] {
		v := f(float64(i) / 255)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
		p.curve[c][i] = v
	}
	return true
}

// plain says whether p is sRGB, near enough.
func (p *iccProfile) plain() bool {
	for i := range 3 {
		for j := range 3 {
			want := 0.0
			if i == j {
				want = 1
			}
			if math.Abs(p.m[i][j]-want) > 0.01 {
				return false
			}
		}
		for k, v := range p.curve[i] {
			if math.Abs(v-linear[k]) > 0.01 {
				return false
			}
		}
	}
	return true
}

// toSRGB is img, whose colours are p's, in sRGB.
func (p *iccProfile) toSRGB(img image.Image) image.Image {
	b := img.Bounds()
	var out *image.NRGBA
	if n, ok := img.(*image.NRGBA); ok {
		out = &image.NRGBA{Pix: slices.Clone(n.Pix), Stride: n.Stride, Rect: n.Rect}
	} else {
		out = image.NewNRGBA(b)
		draw.Draw(out, b, img, b.Min, draw.Src)
	}
	var enc [4097]uint8 // light, in 4096ths, as sRGB
	for i := range enc {
		v := float64(i) / 4096
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		enc[i] = uint8(math.Round(255 * v))
	}
	var t [3][3][256]float32 // each channel's part of each
	for i := range 3 {
		for c := range 3 {
			for k, v := range p.curve[c] {
				t[i][c][k] = float32(4096 * p.m[i][c] * v)
			}
		}
	}
	for y := range b.Dy() {
		row := out.Pix[y*out.Stride:][:4*b.Dx()]
		for x := 0; x < len(row); x += 4 {
			px := row[x : x+3 : x+3]
			r, g, bl := px[0], px[1], px[2]
			for i := range 3 {
				v := t[i][0][r] + t[i][1][g] + t[i][2][bl] + 0.5
				px[i] = enc[int(min(max(v, 0), 4096))]
			}
		}
	}
	return out
}

// linear is sRGB's curve: an 8-bit value's light.
var linear = func() (t [256]float64) {
	for i := range t {
		if v := float64(i) / 255; v <= 0.04045 {
			t[i] = v / 12.92
		} else {
			t[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return
}()
