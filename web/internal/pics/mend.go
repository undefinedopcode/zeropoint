package pics

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/draw"
	"io"

	"golang.org/x/image/webp"

	"github.com/undefinedopcode/zeropoint/web/internal/cutjpeg"
)

// Mend is what there is of a picture that's cut short or damaged, the rest
// of it clear, as browsers show it: a PNG whose checksums are wrong or whose
// end is missing, a JPEG up to where it can't be read. ok is false if there's
// nothing to show, not even how big it is.
func Mend(data []byte) (img *image.NRGBA, format string, ok bool) {
	switch {
	case bytes.HasPrefix(data, []byte(pngSig)):
		img, ok = mendPNG(data)
		return img, "png", ok
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		all, rows, err := cutjpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, "jpeg", false
		}
		img = image.NewNRGBA(all.Bounds())
		r := img.Rect
		r.Max.Y = min(r.Max.Y, r.Min.Y+rows)
		draw.Draw(img, r, all, r.Min, draw.Src)
		return img, "jpeg", true
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		// (only its size: no more can be said of it)
		if c, err := webp.DecodeConfig(bytes.NewReader(data)); err == nil && c.Width*c.Height <= maxPixels && len(data)*3 > int(binary.LittleEndian.Uint32(data[4:])) {
			return image.NewNRGBA(image.Rect(0, 0, c.Width, c.Height)), "webp", true
		}
	}
	return nil, "", false
}

func mendPNG(data []byte) (*image.NRGBA, bool) {
	// (wrong about its size, there's no telling)
	if len(data) < 33 || crc32.ChecksumIEEE(data[12:29]) != binary.BigEndian.Uint32(data[29:]) {
		return nil, false
	}
	f, err := parsePNG(data, true)
	if err != nil || len(f.frames) == 0 {
		return nil, false
	}
	fr, head := &f.frames[0], f.head
	if fr.w != f.w || fr.h != f.h {
		return nil, false
	}
	depth, chans := int(head[8]), [7]int{0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[min(head[9], 6)]
	if chans == 0 || depth == 0 || depth > 16 {
		return nil, false
	}
	passes := [][4]int{{0, 0, 1, 1}} // from x, y, every so many
	if head[12] != 0 {
		passes = [][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}}
	}
	type pass struct{ row, rows int }
	var ps []pass
	size := 0
	for _, p := range passes {
		w, h := (fr.w-p[0]+p[2]-1)/p[2], (fr.h-p[1]+p[3]-1)/p[3]
		if w > 0 && h > 0 {
			ps = append(ps, pass{1 + (w*depth*chans+7)/8, h})
			size += (1 + (w*depth*chans+7)/8) * h
		}
	}
	z := bytes.Join(fr.data, nil)
	if len(z) < 2 || z[0]&15 != 8 {
		return nil, false
	}
	raw := make([]byte, size)
	n, _ := io.ReadFull(flate.NewReader(bytes.NewReader(z[2:])), raw) // (its checksum's passed over)
	// The rows that came whole, and make sense.
	at, rows := 0, 0
	whole := true
	for _, p := range ps {
		for range p.rows {
			if at+p.row > n || raw[at] > 4 {
				whole = false
				break
			}
			at += p.row
			rows++
		}
		if !whole {
			break
		}
	}
	clear(raw[at:])
	if !whole && len(ps) > 1 {
		if rows < ps[0].rows {
			rows = 0
		} else {
			rows = fr.h // (coarser, but all over)
		}
	}
	var b bytes.Buffer
	w, _ := zlib.NewWriterLevel(&b, zlib.BestSpeed)
	w.Write(raw)
	w.Close()
	img, err := f.decode(fr, b.Bytes())
	if err != nil {
		return nil, false
	}
	if !whole {
		clear(img.Pix[min(rows, fr.h)*img.Stride:])
	}
	return img, true
}
