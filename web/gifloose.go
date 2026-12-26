package web

import (
	"bytes"
	"compress/lzw"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"io"
)

// decodeLooseGIF decodes GIFs browsers show and image/gif refuses, as
// the smallest spacers and tracking pixels are: with no colour table
// (their colours are black), or a picture whose pixels are cut short, or
// left out (it's clear there).
func decodeLooseGIF(data []byte) (image.Image, bool) {
	if len(data) < 13 || !bytes.HasPrefix(data, []byte("GIF8")) {
		return nil, false
	}
	w, h := int(binary.LittleEndian.Uint16(data[6:])), int(binary.LittleEndian.Uint16(data[8:]))
	if w == 0 || h == 0 || w*h > 1<<26 {
		return nil, false
	}
	rest := 13
	if data[10]&0x80 != 0 {
		rest += 3 << (data[10]&7 + 1)
	} else {
		black := append([]byte{}, data[:13]...)
		black[10] |= 0x87
		black = append(black, make([]byte, 3*256)...)
		if img, err := gif.Decode(bytes.NewReader(append(black, data[13:]...))); err == nil {
			return img, true
		}
	}
	pal := color.Palette{}
	if data[10]&0x80 != 0 {
		pal = gifPalette(data[13:min(rest, len(data))])
	}
	clear := -1
	for i := rest; i+1 < len(data); {
		switch data[i] {
		case 0x2c:
			// (its place and size are enough: where the data ends short, so
			// does the picture)
			if i+9 > len(data) {
				return nil, false
			}
			img := image.NewNRGBA(image.Rect(0, 0, w, h))
			drawCutGIF(img, data[i+1:], pal, clear)
			return img, true
		case 0x21:
			if data[i+1] == 0xf9 && i+6 < len(data) && data[i+3]&1 != 0 {
				clear = int(data[i+6])
			}
			for i += 2; i < len(data) && data[i] != 0; i += int(data[i]) + 1 {
			}
			i++
		default:
			return nil, false
		}
	}
	return nil, false
}

// gifPalette is a GIF's colour table.
func gifPalette(b []byte) color.Palette {
	p := make(color.Palette, 0, len(b)/3)
	for ; len(b) >= 3; b = b[3:] {
		p = append(p, color.NRGBA{b[0], b[1], b[2], 255})
	}
	return p
}

// drawCutGIF draws as much as there is of a GIF's frame into img: d is
// from its place on, pal the image's colours, clear the transparent one
// (-1: none).
func drawCutGIF(img *image.NRGBA, d []byte, pal color.Palette, clear int) {
	if len(d) < 9 {
		return
	}
	at := func(i int) int { return int(binary.LittleEndian.Uint16(d[i:])) }
	x0, y0, w, h, flags := at(0), at(2), at(4), at(6), d[8]
	if d = d[9:]; flags&0x80 != 0 {
		n := min(3<<(flags&7+1), len(d))
		pal, d = gifPalette(d[:n]), d[n:]
	}
	if len(d) == 0 || d[0] < 2 || d[0] > 8 || w == 0 || w*h > 1<<26 {
		return
	}
	width := int(d[0])
	var code []byte
	for d = d[1:]; len(d) > 0 && d[0] != 0; {
		n := min(int(d[0])+1, len(d))
		code = append(code, d[1:n]...)
		d = d[n:]
	}
	px := make([]byte, w*h)
	n, _ := io.ReadFull(lzw.NewReader(bytes.NewReader(code), lzw.LSB, width), px)
	rows := make([]int, 0, h)
	if flags&0x40 != 0 {
		for _, p := range [4][2]int{{0, 8}, {4, 8}, {2, 4}, {1, 2}} {
			for y := p[0]; y < h; y += p[1] {
				rows = append(rows, y)
			}
		}
	}
	for i, c := range px[:n] {
		y := i / w
		if len(rows) > 0 {
			y = rows[y]
		}
		if int(c) < len(pal) && int(c) != clear {
			img.Set(x0+i%w, y0+y, pal[c])
		}
	}
}
