package pics

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"time"
)

const pngSig = "\x89PNG\r\n\x1a\n"

// pngFile is a PNG, animated or not, or as much of one as there is.
type pngFile struct {
	head     []byte // IHDR's data
	common   []byte // the chunks each frame's decoded with (PLTE, tRNS)
	w, h     int
	alpha    bool
	animated bool
	plays    int
	frames   []pngFrame
}

type pngFrame struct {
	part
	delay time.Duration
	data  [][]byte // its compressed data
	whole bool
}

func parsePNG(data []byte, done bool) (*pngFile, error) {
	if n := min(len(data), 8); string(data[:n]) != pngSig[:n] {
		return nil, errBad
	}
	be := binary.BigEndian
	f := &pngFile{}
	var ctl *pngFrame // a frame's control, whose data hasn't come
	cur := -1         // the frame whose data's coming
	ends := func() {
		if cur >= 0 {
			f.frames[cur].whole = true
		}
		cur = -1
	}
	for i := 8; i+8 <= len(data); {
		n, typ := int(be.Uint32(data[i:])), string(data[i+4:i+8])
		if n < 0 || n > 1<<30 {
			break
		}
		b := data[i+8 : min(i+8+n, len(data))]
		short := len(b) < n
		if f.head == nil && typ != "IHDR" {
			return nil, errBad
		}
		if short && typ != "IDAT" && typ != "fdAT" {
			break
		}
		switch typ {
		case "IHDR":
			if n != 13 {
				return nil, errBad
			}
			f.head, f.w, f.h = b, int(be.Uint32(b)), int(be.Uint32(b[4:]))
			f.alpha = b[9]&4 != 0
			if f.w <= 0 || f.h <= 0 || f.w > maxPixels || f.h > maxPixels || f.w*f.h > maxPixels {
				return nil, errBad
			}
		case "PLTE", "tRNS":
			f.common = chunk(f.common, typ, b)
			f.alpha = f.alpha || typ == "tRNS"
		case "acTL":
			if n >= 8 && len(f.frames) == 0 {
				f.animated, f.plays = true, int(be.Uint32(b[4:]))
			}
		case "fcTL":
			ends()
			if n < 26 || !f.animated {
				break
			}
			fr := pngFrame{part: part{w: int(be.Uint32(b[4:])), h: int(be.Uint32(b[8:])), x: int(be.Uint32(b[12:])), y: int(be.Uint32(b[16:])),
				alpha: f.alpha, over: b[25] == 1}}
			if fr.w <= 0 || fr.h <= 0 || fr.x < 0 || fr.y < 0 || fr.x+fr.w > f.w || fr.y+fr.h > f.h {
				return nil, errBad
			}
			num, den := int(be.Uint16(b[20:])), int(be.Uint16(b[22:]))
			if den == 0 {
				den = 100
			}
			fr.delay = time.Duration(num) * time.Second / time.Duration(den)
			switch b[24] {
			case 1:
				fr.dispose = background
			case 2:
				fr.dispose = previous
			}
			ctl = &fr
		case "IDAT", "fdAT":
			if typ == "fdAT" {
				if len(b) < 4 {
					break
				}
				b = b[4:]
			}
			switch {
			case ctl != nil:
				f.frames, cur = append(f.frames, *ctl), len(f.frames)
				ctl = nil
			case typ == "IDAT" && !f.animated && len(f.frames) == 0:
				f.frames, cur = append(f.frames, pngFrame{part: part{w: f.w, h: f.h, alpha: f.alpha}}), 0
			}
			if cur >= 0 { // (or it's a picture for what shows no animation)
				f.frames[cur].data = append(f.frames[cur].data, b)
			}
		case "IEND":
			ends()
		default:
			if cur >= 0 {
				ends()
			}
		}
		i += 12 + n
		if typ == "IEND" {
			break
		}
	}
	if len(f.frames) == 0 {
		return nil, ErrMore
	}
	return f, nil
}

func chunk(out []byte, typ string, data []byte) []byte {
	out = binary.BigEndian.AppendUint32(out, uint32(len(data)))
	at := len(out)
	out = append(append(out, typ...), data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[at:]))
}

func (f *pngFile) track() Track {
	t := Track{Animated: f.animated}
	if f.animated {
		t.Repeat = f.plays - 1 // (0: for ever)
	}
	for _, fr := range f.frames {
		t.Frames = append(t.Frames, fr.delay)
	}
	return t
}

func (f *pngFile) size() (w, h int) { return f.w, f.h }
func (f *pngFile) part(i int) part  { return f.frames[i].part }

func (f *pngFile) pixels(i int, partial bool) (*image.NRGBA, int, error) {
	fr := &f.frames[i]
	if !fr.whole && !partial {
		// (all its data may have come, with nothing after it yet)
		if img, err := f.decode(fr, bytes.Join(fr.data, nil)); err == nil {
			return img, fr.h, nil
		}
		return nil, 0, ErrMore
	}
	data := bytes.Join(fr.data, nil)
	img, err := f.decode(fr, data)
	if err == nil {
		return img, fr.h, nil
	}
	if !partial || fr.whole {
		return nil, 0, err
	}
	// As much as there is of it, and the rest empty.
	head := f.head
	depth, chans := int(head[8]), [7]int{0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[min(head[9], 6)]
	if head[12] != 0 || chans == 0 {
		return nil, 0, ErrMore // (interlaced: when it's all here)
	}
	row := 1 + (fr.w*depth*chans+7)/8
	raw := make([]byte, row*fr.h)
	z, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, 0, ErrMore
	}
	n, _ := io.ReadFull(z, raw)
	rows := n / row
	clear(raw[rows*row:])
	var b bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&b, zlib.BestSpeed)
	zw.Write(raw)
	zw.Close()
	img, err = f.decode(fr, b.Bytes())
	return img, rows, err
}

// decode decodes a frame's data as a PNG of its own.
func (f *pngFile) decode(fr *pngFrame, data []byte) (*image.NRGBA, error) {
	head := append([]byte(nil), f.head...)
	binary.BigEndian.PutUint32(head, uint32(fr.w))
	binary.BigEndian.PutUint32(head[4:], uint32(fr.h))
	b := chunk([]byte(pngSig), "IHDR", head)
	b = append(b, f.common...)
	b = chunk(b, "IDAT", data)
	b = chunk(b, "IEND", nil)
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return NRGBA(img), nil
}
