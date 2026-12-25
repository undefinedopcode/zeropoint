package jxl

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"time"
)

// header is what a file's start says that the decoder (lib/decode.c)
// doesn't pass on.
type header struct {
	// An animation's: how many ticks a second (num/den), how many times
	// it's played (0: for ever).
	animated bool
	num, den uint32
	loops    int
	// premultiplied: its colours have been multiplied by its alpha.
	premultiplied bool
	// Its colours', when it says (icc: a profile does; they're not known).
	icc, grey bool
	primaries [4][2]float64 // red, green, blue and white
	transfer  int           // (enum below, or gammaTF)
	gamma     float64
}

// Transfer functions.
const (
	gammaTF  = 0
	bt709TF  = 1
	linearTF = 8
	srgbTF   = 13
	pqTF     = 16
	dciTF    = 17
	hlgTF    = 18
)

var (
	d65    = [2]float64{0.3127, 0.3290}
	srgbXY = [4][2]float64{{0.639998686, 0.330010138}, {0.300003784, 0.600003357}, {0.150002046, 0.059997204}, d65}
	p3XY   = [4][2]float64{{0.680, 0.320}, {0.265, 0.690}, {0.150, 0.060}, d65}
	bt2100 = [4][2]float64{{0.708, 0.292}, {0.170, 0.797}, {0.131, 0.046}, d65}
)

var errHeader = errors.New("jxl: a broken header")

// codestreamOf is the start of the image's own data in a file: the file's,
// or in a container its boxes'.
func codestreamOf(data []byte) []byte {
	if !bytes.HasPrefix(data, []byte(container)) {
		return data
	}
	var parts []byte
	for p := data; len(p) >= 8; {
		n, kind, at := uint64(binary.BigEndian.Uint32(p)), string(p[4:8]), uint64(8)
		if n == 1 {
			if len(p) < 16 {
				break
			}
			n, at = binary.BigEndian.Uint64(p[8:]), 16
		}
		if n == 0 || n > uint64(len(p)) {
			n = uint64(len(p)) // (to the end)
		}
		if n < at {
			break
		}
		switch body := p[at:n]; kind {
		case "jxlc":
			return body
		case "jxlp":
			if len(body) >= 4 {
				parts = append(parts, body[4:]...)
			}
			if len(parts) > 4096 { // (more than a header is)
				return parts
			}
		}
		p = p[n:]
	}
	return parts
}

// bits reads a codestream's fields; past its end they're zeros, and bad.
type bits struct {
	b   []byte
	at  int
	bad bool
}

func (r *bits) u(n int) (v uint32) {
	for i := range n {
		if r.at>>3 >= len(r.b) {
			r.bad = true
			return 0
		}
		v |= uint32(r.b[r.at>>3]>>(r.at&7)&1) << i
		r.at++
	}
	return v
}

func (r *bits) flag() bool { return r.u(1) == 1 }

// u32 is a field that's one of four: each a number and how many bits are
// to be added to it.
func (r *bits) u32(d [4][2]uint32) uint32 {
	c := d[r.u(2)]
	return c[0] + r.u(int(c[1]))
}

func (r *bits) enum() int { return int(r.u32([4][2]uint32{{0, 0}, {1, 0}, {2, 4}, {18, 6}})) }

func (r *bits) size() {
	small := r.flag()
	side := func() {
		if small {
			r.u(5)
		} else {
			r.u32([4][2]uint32{{1, 9}, {1, 13}, {1, 18}, {1, 30}})
		}
	}
	side()
	if r.u(3) == 0 { // (its shape: else one of some)
		side()
	}
}

func (r *bits) preview() {
	d := [4][2]uint32{{1, 6}, {65, 8}, {321, 10}, {1345, 12}}
	if r.flag() {
		d = [4][2]uint32{{16, 0}, {32, 0}, {1, 5}, {33, 9}}
	}
	r.u32(d)
	if r.u(3) == 0 {
		r.u32(d)
	}
}

func (r *bits) depth() {
	if r.flag() { // floats
		r.u32([4][2]uint32{{32, 0}, {16, 0}, {24, 0}, {1, 6}})
		r.u(4)
	} else {
		r.u32([4][2]uint32{{8, 0}, {10, 0}, {12, 0}, {1, 6}})
	}
}

func (r *bits) xy() (p [2]float64) {
	for i := range p {
		v := r.u32([4][2]uint32{{0, 19}, {524288, 19}, {1048576, 20}, {2097152, 21}})
		p[i] = float64(int32(v>>1)^-int32(v&1)) / 1e6
	}
	return p
}

// readHeader reads the header of a codestream.
func readHeader(b []byte) (h header, err error) {
	h = header{num: 1000, den: 1, primaries: srgbXY, transfer: srgbTF}
	if len(b) < 2 || b[0] != 0xff || b[1] != 0x0a {
		return h, errHeader
	}
	r := &bits{b: b[2:]}
	defer func() {
		if r.bad {
			err = errHeader
		}
	}()
	r.size()
	if r.flag() {
		return h, nil // (all as usual)
	}
	if r.flag() {
		r.u(3) // orientation (the decoder turns it)
		if r.flag() {
			r.size() // the size it's meant to be shown
		}
		if r.flag() {
			r.preview()
		}
		if h.animated = r.flag(); h.animated {
			h.num = r.u32([4][2]uint32{{100, 0}, {1000, 0}, {1, 10}, {1, 30}})
			h.den = r.u32([4][2]uint32{{1, 0}, {1001, 0}, {1, 8}, {1, 10}})
			h.loops = int(r.u32([4][2]uint32{{0, 0}, {0, 3}, {0, 16}, {0, 32}}))
			r.u(1) // timecodes
		}
	}
	r.depth()
	r.u(1) // whether 16 bits will do to decode it
	for range r.u32([4][2]uint32{{0, 0}, {1, 0}, {2, 4}, {1, 12}}) {
		if r.bad {
			return h, errHeader
		}
		if r.flag() {
			continue // (alpha, as usual)
		}
		kind := r.enum()
		r.depth()
		r.u32([4][2]uint32{{0, 0}, {3, 0}, {4, 0}, {1, 3}})
		for range r.u32([4][2]uint32{{0, 0}, {0, 4}, {16, 5}, {48, 10}}) {
			r.u(8) // its name
		}
		switch kind {
		case 0: // alpha
			h.premultiplied = r.flag() || h.premultiplied
		case 2: // a spot colour
			r.u(32)
			r.u(32)
		case 5: // a filter's
			r.u32([4][2]uint32{{1, 0}, {0, 2}, {3, 4}, {19, 8}})
		}
	}
	r.u(1) // whether it's coded as XYB
	if r.flag() {
		return h, nil // sRGB
	}
	h.icc = r.flag()
	space := r.enum()
	h.grey = space == 1
	if h.icc || space == 2 {
		return h, nil
	}
	white := d65
	switch r.enum() {
	case 2:
		white = r.xy()
	case 10:
		white = [2]float64{1. / 3, 1. / 3}
	case 11:
		white = [2]float64{0.314, 0.351}
	}
	if !h.grey {
		switch r.enum() {
		case 2:
			for i := range 3 {
				h.primaries[i] = r.xy()
			}
		case 9:
			h.primaries = bt2100
		case 11:
			h.primaries = p3XY
		}
	}
	h.primaries[3] = white
	if r.flag() {
		h.transfer, h.gamma = gammaTF, float64(r.u(24))/1e7
	} else {
		h.transfer = r.enum()
	}
	return h, nil
}

// ticks is n of the animation's ticks.
func (h *header) ticks(n uint32) time.Duration {
	if h.num == 0 {
		return 0
	}
	return time.Duration(math.Min(float64(n)*float64(h.den)/float64(h.num), 1e6) * float64(time.Second))
}
