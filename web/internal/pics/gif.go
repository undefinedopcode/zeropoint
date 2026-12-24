package pics

import (
	"bytes"
	"compress/lzw"
	"encoding/binary"
	"image"
	"io"
	"time"
)

// gifFile is a GIF, or as much of one as there is.
type gifFile struct {
	w, h    int
	palette []byte
	frames  []gifFrame
	loops   int // (-2: it doesn't say)
}

type gifFrame struct {
	part
	delay      time.Duration
	clear      int // the transparent colour (-1: none)
	palette    []byte
	interlaced bool
	bits       int
	blocks     []byte // its data, in sub-blocks
	whole      bool
}

func parseGIF(data []byte) (*gifFile, error) {
	if len(data) < 13 {
		if n := min(len(data), 4); string(data[:n]) != "GIF8"[:n] {
			return nil, errBad
		}
		return nil, ErrMore
	}
	if string(data[:4]) != "GIF8" {
		return nil, errBad
	}
	le := binary.LittleEndian
	f := &gifFile{w: int(le.Uint16(data[6:])), h: int(le.Uint16(data[8:])), loops: -2}
	i := 13
	table := func(flags byte) ([]byte, bool) {
		if flags&0x80 == 0 {
			return nil, true
		}
		n := 3 << (flags&7 + 1)
		if len(data) < i+n {
			return nil, false
		}
		t := data[i : i+n]
		i += n
		return t, true
	}
	var ok bool
	if f.palette, ok = table(data[10]); !ok {
		return nil, ErrMore
	}
	// skip passes sub-blocks: false if they aren't all here.
	skip := func() bool {
		for i < len(data) {
			n := int(data[i])
			i += n + 1
			if n == 0 {
				return true
			}
		}
		return false
	}
	next := gifFrame{clear: -1}
scan:
	for i < len(data) {
		switch data[i] {
		case 0x21:
			if i+2 > len(data) {
				break scan
			}
			b := data[i+2:]
			switch data[i+1] {
			case 0xf9:
				if len(b) >= 5 && b[0] >= 4 {
					next.delay = time.Duration(le.Uint16(b[2:])) * 10 * time.Millisecond
					next.clear = -1
					if b[1]&1 != 0 {
						next.clear = int(b[4])
					}
					next.dispose = keep
					switch b[1] >> 2 & 7 {
					case 2:
						next.dispose = background
					case 3, 4:
						next.dispose = previous
					}
				}
			case 0xff:
				if len(b) >= 16 && (string(b[1:12]) == "NETSCAPE2.0" || string(b[1:12]) == "ANIMEXTS1.0") && b[12] == 3 && b[13] == 1 {
					f.loops = int(le.Uint16(b[14:]))
				}
			}
			i += 2
			if !skip() {
				break scan
			}
		case 0x2c:
			if i+10 > len(data) {
				break scan
			}
			b := data[i:]
			fr := next
			next = gifFrame{clear: -1}
			fr.x, fr.y, fr.w, fr.h = int(le.Uint16(b[1:])), int(le.Uint16(b[3:])), int(le.Uint16(b[5:])), int(le.Uint16(b[7:]))
			fr.over, fr.alpha, fr.interlaced = true, fr.clear >= 0, b[9]&0x40 != 0
			i += 10
			if len(f.frames) == 0 {
				// (a first frame bigger than the screen makes it so)
				f.w, f.h = max(f.w, fr.x+fr.w), max(f.h, fr.y+fr.h)
			}
			f.frames = append(f.frames, fr)
			p := &f.frames[len(f.frames)-1]
			if p.palette, ok = table(b[9]); !ok || i >= len(data) {
				break scan
			}
			p.bits = int(data[i])
			i++
			at := i
			p.whole = skip()
			p.blocks = data[at:min(i, len(data))]
			if !p.whole {
				break scan
			}
		case 0x3b:
			break scan
		default:
			i++ // (stray bytes are passed over)
		}
	}
	if len(f.frames) == 0 {
		return nil, ErrMore
	}
	return f, nil
}

func (f *gifFile) track() Track {
	t := Track{Animated: true, Repeat: f.loops}
	switch {
	case f.loops == 0, f.loops == -2 && len(f.frames) == 1:
		t.Repeat = -1
	case f.loops == -2:
		t.Repeat = 0
	}
	for _, fr := range f.frames {
		t.Frames = append(t.Frames, fr.delay)
	}
	return t
}

func (f *gifFile) size() (w, h int) { return f.w, f.h }
func (f *gifFile) part(i int) part  { return f.frames[i].part }

func (f *gifFile) pixels(i int, partial bool) (*image.NRGBA, int, error) {
	fr := &f.frames[i]
	if !fr.whole && !partial {
		return nil, 0, ErrMore
	}
	if fr.w*fr.h > maxPixels {
		return nil, 0, errBad
	}
	img := image.NewNRGBA(image.Rect(0, 0, fr.w, fr.h))
	if fr.w == 0 || fr.h == 0 {
		return img, fr.h, nil
	}
	if fr.bits < 1 || fr.bits > 8 {
		if !fr.whole {
			return nil, 0, ErrMore
		}
		return nil, 0, errBad
	}
	var lz []byte
	for b := fr.blocks; len(b) > 0 && b[0] != 0; {
		n := min(int(b[0])+1, len(b))
		lz = append(lz, b[1:n]...)
		b = b[n:]
	}
	idx := make([]byte, fr.w*fr.h)
	// (a frame with less than all its pixels has the rest clear)
	n, _ := io.ReadFull(lzw.NewReader(bytes.NewReader(lz), lzw.LSB, fr.bits), idx)
	rows := n / fr.w
	pal := fr.palette
	if pal == nil {
		pal = f.palette // (none either: black)
	}
	// (an interlaced frame's rows come every eighth, and so on)
	order := make([]int, 0, fr.h)
	if fr.interlaced {
		for _, pass := range [4][2]int{{0, 8}, {4, 8}, {2, 4}, {1, 2}} {
			for y := pass[0]; y < fr.h; y += pass[1] {
				order = append(order, y)
			}
		}
	}
	for k, c := range idx[:n] {
		y, x := k/fr.w, k%fr.w
		if fr.interlaced {
			y = order[y]
		}
		if int(c) == fr.clear {
			continue
		}
		o := img.Pix[y*img.Stride+4*x:]
		if j := 3 * int(c); j+2 < len(pal) {
			o[0], o[1], o[2] = pal[j], pal[j+1], pal[j+2]
		}
		o[3] = 255
	}
	if fr.whole || rows == fr.h {
		return img, fr.h, nil
	}
	if fr.interlaced {
		return img, fr.h - 1, nil // (rows all through it)
	}
	return img, rows, nil
}
