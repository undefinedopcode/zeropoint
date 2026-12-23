package web

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// iccBytes is a matrix profile: primaries (XYZ, D50) and a gamma.
func iccBytes(prim [3][3]float64, gamma float64) []byte {
	fix := func(f float64) []byte { return binary.BigEndian.AppendUint32(nil, uint32(int32(f*65536))) }
	head := make([]byte, 128)
	copy(head[16:], "RGB XYZ ")
	var tags, body []byte
	tags = binary.BigEndian.AppendUint32(tags, 6)
	put := func(name string, b []byte) {
		tags = append(tags, name...)
		tags = binary.BigEndian.AppendUint32(tags, uint32(128+4+72+len(body)))
		tags = binary.BigEndian.AppendUint32(tags, uint32(len(b)))
		body = append(body, b...)
	}
	for i, c := range []string{"r", "g", "b"} {
		x := append([]byte("XYZ \x00\x00\x00\x00"), fix(prim[i][0])...)
		put(c+"XYZ", append(append(x, fix(prim[i][1])...), fix(prim[i][2])...))
		put(c+"TRC", append([]byte("para\x00\x00\x00\x00\x00\x00\x00\x00"), fix(gamma)...))
	}
	return append(append(head, tags...), body...)
}

func TestICC(t *testing.T) {
	p3 := [3][3]float64{{0.5151, 0.2412, -0.0011}, {0.2920, 0.6922, 0.0419}, {0.1571, 0.0666, 0.7841}}
	srgb := [3][3]float64{{0.4361, 0.2225, 0.0139}, {0.3851, 0.7169, 0.0971}, {0.1431, 0.0606, 0.7141}}
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := range 256 {
		img.SetNRGBA(i%16, i/16, color.NRGBA{200, 100, 50, 255})
	}
	inPNG := func(icc []byte) []byte {
		var b, z bytes.Buffer
		_ = png.Encode(&b, img)
		w := zlib.NewWriter(&z)
		_, _ = w.Write(icc)
		w.Close()
		c := append([]byte("iCCPp\x00\x00"), z.Bytes()...)
		chunk := binary.BigEndian.AppendUint32(nil, uint32(len(c)-4))
		chunk = binary.BigEndian.AppendUint32(append(chunk, c...), crc32.ChecksumIEEE(c))
		d := b.Bytes()
		return append(append(append([]byte(nil), d[:33]...), chunk...), d[33:]...) // (after IHDR)
	}
	inJPEG := func(icc []byte) []byte {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 100})
		d, out := b.Bytes(), []byte{0xff, 0xd8}
		half := len(icc) / 2
		for i, part := range [][]byte{icc[half:], icc[:half]} { // (in pieces, out of order)
			s := append(append([]byte("ICC_PROFILE\x00"), byte(2-i), 2), part...)
			out = append(binary.BigEndian.AppendUint16(append(out, 0xff, 0xe2), uint16(len(s)+2)), s...)
		}
		return append(out, d[2:]...)
	}
	near := func(name string, data []byte, want color.NRGBA) {
		m, _, err := decodeImage(data)
		if err != nil {
			t.Fatal(name, err)
		}
		got := color.NRGBAModel.Convert(m.At(8, 8)).(color.NRGBA)
		for _, d := range [3]int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B)} {
			if d < -3 || d > 3 {
				t.Errorf("%s: %v, not %v", name, got, want)
				return
			}
		}
	}
	near("sRGB", inPNG(iccBytes(srgb, 2.2)), color.NRGBA{200, 100, 50, 255})
	near("P3 PNG", inPNG(iccBytes(p3, 2.2)), color.NRGBA{216, 92, 23, 255})
	near("P3 JPEG", inJPEG(iccBytes(p3, 2.2)), color.NRGBA{216, 92, 23, 255})
	near("broken", inPNG([]byte("nothing of the kind")), color.NRGBA{200, 100, 50, 255})
	for n := range 200 { // (cut short anywhere, it's only not used)
		parseICC(iccBytes(p3, 2.2)[:n])
	}
}
