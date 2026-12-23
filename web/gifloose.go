package web

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/gif"
)

// decodeLooseGIF decodes GIFs browsers show and image/gif refuses, as
// the smallest spacers and tracking pixels are: with no colour table
// (their colours are black), or a picture with no pixels (it's clear).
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
	// Has it a picture at all?
	for i := rest; i+1 < len(data); {
		switch data[i] {
		case 0x2c:
			if i+10 <= len(data) {
				return image.NewNRGBA(image.Rect(0, 0, w, h)), i+10 < len(data)
			}
			return nil, false
		case 0x21:
			for i += 2; i < len(data) && data[i] != 0; i += int(data[i]) + 1 {
			}
			i++
		default:
			return nil, false
		}
	}
	return nil, false
}
