package ico

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// icon builds an .ico of the pictures given (each a PNG or a DIB).
func icon(pics ...[]byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(pics))})
	off := 6 + 16*len(pics)
	for _, p := range pics {
		w, h := 16, 16
		if bytes.HasPrefix(p, []byte("\x89PNG")) {
			c, _ := png.DecodeConfig(bytes.NewReader(p))
			w, h = c.Width, c.Height
		}
		b.Write([]byte{byte(w), byte(h), 0, 0})
		binary.Write(&b, binary.LittleEndian, [2]uint16{1, 32})
		binary.Write(&b, binary.LittleEndian, [2]uint32{uint32(len(p)), uint32(off)})
		off += len(p)
	}
	for _, p := range pics {
		b.Write(p)
	}
	return b.Bytes()
}

// dib24 is a 16×16 24-bit DIB, red, its top left pixel masked out.
func dib24() []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, struct {
		Size          uint32
		W, H          int32
		Planes, Bits  uint16
		Comp, ImgSize uint32
		XR, YR        int32
		Used, Imp     uint32
	}{40, 16, 32, 1, 24, 0, 0, 0, 0, 0, 0})
	for range 16 {
		for range 16 {
			b.Write([]byte{0, 0, 255}) // BGR
		}
	}
	for y := range 16 { // the mask, bottom up: the last row's the top
		row := make([]byte, 4)
		if y == 15 {
			row[0] = 0x80
		}
		b.Write(row)
	}
	return b.Bytes()
}

func TestDecode(t *testing.T) {
	var pb bytes.Buffer
	big := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	big.SetNRGBA(1, 1, color.NRGBA{0, 255, 0, 255})
	png.Encode(&pb, big)

	img, format, err := image.Decode(bytes.NewReader(icon(dib24(), pb.Bytes())))
	if err != nil || format != "ico" {
		t.Fatal(format, err)
	}
	if img.Bounds().Dx() != 32 {
		t.Errorf("chose the %v picture, not the largest", img.Bounds())
	}
	if c := color.NRGBAModel.Convert(img.At(1, 1)).(color.NRGBA); c.G != 255 {
		t.Errorf("PNG picture: %v", c)
	}

	img, err = DecodeBytes(icon(dib24()))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 16 || b.Dy() != 16 {
		t.Fatalf("DIB picture %v", b)
	}
	if c := img.At(0, 0).(color.NRGBA); c.A != 0 {
		t.Errorf("masked pixel %v", c)
	}
	if c := img.At(5, 5).(color.NRGBA); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("pixel %v", c)
	}
	if _, err := DecodeBytes([]byte("\x00\x00\x01\x00\x01\x00")); err == nil {
		t.Error("a truncated icon decoded")
	}
}
