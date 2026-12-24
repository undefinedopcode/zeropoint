package avif

import (
	"encoding/binary"
	"errors"

	"github.com/go-avkit/av1"
	"github.com/go-avkit/av1/header"
	"github.com/go-avkit/av1/obu"
	"github.com/undefinedopcode/zeropoint/web/internal/heif"
)

// YUV is a picture's planes as they're coded, tightly packed: a byte a
// sample, or two (little-endian) for a Depth over 8. Its colours are by
// CICP's numbers (2: not said).
type YUV struct {
	W, H, SubX, SubY, Depth     int
	Planes                      [3][]byte
	Primaries, Transfer, Matrix int
	Full                        bool
}

// Planes is an AVIF still's planes: nil if it has alpha or is in parts,
// turned or cropped, or grey (DecodeBytes gives those).
func Planes(data []byte) (*YUV, error) {
	f, err := heif.Parse(data)
	if err != nil {
		return nil, err
	}
	it := f.Items[f.Primary]
	if it.Type != "av01" || it.Prop("clap") != nil || it.Prop("irot") != nil || it.Prop("imir") != nil {
		return nil, nil
	}
	if p := it.Prop("colr"); len(p) >= 4 && string(p[:4]) != "nclx" {
		return nil, nil // (by a profile)
	}
	for _, id := range f.RefsTo(it.ID, "auxl") {
		if a := f.Items[id]; a != nil && a.IsAlpha() {
			return nil, nil
		}
	}
	b, err := f.Data(it)
	if err != nil {
		return nil, err
	}
	if c := it.Prop("av1C"); len(c) > 4 && c[0] == 0x81 {
		b = append(append([]byte(nil), c[4:]...), b...)
	}
	var d av1.Decoder
	pics, err := d.Decode(b)
	if err != nil {
		return nil, err
	}
	if len(pics) == 0 {
		return nil, errors.New("avif: no picture")
	}
	pic := pics[len(pics)-1]
	if pic.NumPlanes < 3 || pic.Width*pic.Height > maxPixels {
		return nil, nil
	}
	y := &YUV{W: pic.Width, H: pic.Height, SubX: pic.SubX, SubY: pic.SubY, Depth: pic.BitDepth, Primaries: 2, Transfer: 2, Matrix: 2}
	if p := it.Prop("colr"); len(p) >= 11 {
		n := func(i int) int { return int(binary.BigEndian.Uint16(p[i:])) }
		y.Primaries, y.Transfer, y.Matrix, y.Full = n(4), n(6), n(8), p[10]&0x80 != 0
	} else if s := sequence(b); s != nil {
		c := s.Color
		y.Primaries, y.Transfer, y.Matrix, y.Full = int(c.ColorPrimaries), int(c.TransferCharacteristics), int(c.MatrixCoefficients), c.ColorRange
	}
	for i := range 3 {
		w, h := y.W, y.H
		if i > 0 {
			w, h = (w+y.SubX)>>y.SubX, (h+y.SubY)>>y.SubY
		}
		src := pic.Planes[i]
		if y.Depth > 8 {
			out := make([]byte, 2*w*h)
			for r := range h {
				for x, v := range src.Pix[r*src.Stride : r*src.Stride+w] {
					binary.LittleEndian.PutUint16(out[2*(r*w+x):], v)
				}
			}
			y.Planes[i] = out
			continue
		}
		out := make([]byte, w*h)
		for r := range h {
			for x, v := range src.Pix[r*src.Stride : r*src.Stride+w] {
				out[r*w+x] = byte(v)
			}
		}
		y.Planes[i] = out
	}
	return y, nil
}

// sequence is a stream's sequence header (nil: none).
func sequence(data []byte) *header.SequenceHeader {
	units, err := obu.ParseSection5(data, obu.Limits{})
	if err != nil {
		return nil
	}
	for _, u := range units {
		if u.Type != obu.TypeSequenceHeader {
			continue
		}
		var hd header.Decoder
		if res, err := hd.Decode(u); err == nil && res.Seq != nil {
			return res.Seq
		}
	}
	return nil
}
