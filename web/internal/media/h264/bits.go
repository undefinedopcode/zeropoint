// Package h264 decodes H.264 (ITU-T H.264, MPEG-4 AVC) video: the
// Constrained Baseline, Main and High profiles' progressive frames, 8-bit
// 4:2:0, as the web serves it.
package h264

import (
	"encoding/binary"
	"errors"
)

var (
	// ErrUnsupported is a stream using what this decoder doesn't do
	// (interlace, 4:2:2 and 4:4:4, more than 8 bits, slice groups, ...).
	ErrUnsupported = errors.New("h264: unsupported stream")
	// ErrCorrupt is a stream that breaks the syntax.
	ErrCorrupt = errors.New("h264: corrupt stream")
)

// bitReader reads an RBSP's bits, most significant first. Reading past
// its end panics with ErrCorrupt (recovered where a NAL unit's decoded).
type bitReader struct {
	b    []byte
	pos  int // bits read
	end  int // bits in all
	stop int // where the rbsp_stop_one_bit is (-1: none)
}

func newBitReader(b []byte) bitReader {
	r := bitReader{b: b, end: len(b) * 8, stop: -1}
	for i := len(b) - 1; i >= 0; i-- {
		if c := b[i]; c != 0 {
			k := 0
			for c&1 == 0 {
				c >>= 1
				k++
			}
			r.stop = i*8 + 7 - k
			break
		}
	}
	return r
}

// peek is the next n bits (n ≤ 32), zeros past the end.
func (r *bitReader) peek(n int) uint32 {
	i := r.pos >> 3
	var w uint64
	if i+8 <= len(r.b) {
		w = binary.BigEndian.Uint64(r.b[i:])
	} else {
		for k := 0; k < 8; k++ {
			w <<= 8
			if i+k < len(r.b) {
				w |= uint64(r.b[i+k])
			}
		}
	}
	return uint32(w << uint(r.pos&7) >> (64 - n))
}

func (r *bitReader) u(n int) uint32 {
	if n == 0 {
		return 0
	}
	if r.pos+n > r.end {
		panic(ErrCorrupt)
	}
	v := r.peek(n)
	r.pos += n
	return v
}

func (r *bitReader) flag() bool { return r.u(1) != 0 }

// ue is an unsigned Exp-Golomb code.
func (r *bitReader) ue() uint32 {
	lz := 0
	for r.u(1) == 0 {
		lz++
		if lz > 31 {
			panic(ErrCorrupt)
		}
	}
	if lz == 0 {
		return 0
	}
	return 1<<lz - 1 + r.u(lz)
}

// uei is ue, which must be at most max.
func (r *bitReader) uei(max int) int {
	v := r.ue()
	if v > uint32(max) {
		panic(ErrCorrupt)
	}
	return int(v)
}

// se is a signed Exp-Golomb code.
func (r *bitReader) se() int {
	k := r.ue()
	if k&1 != 0 {
		return int((k + 1) / 2)
	}
	return -int(k / 2)
}

// te is a truncated Exp-Golomb code whose values go up to max.
func (r *bitReader) te(max int) int {
	if max > 1 {
		return r.uei(max)
	}
	return int(1 - r.u(1))
}

// more says whether there's more data before the RBSP's trailing bits.
func (r *bitReader) more() bool { return r.pos < r.stop }

func (r *bitReader) aligned() bool { return r.pos&7 == 0 }

func (r *bitReader) align() { r.pos = (r.pos + 7) &^ 7 }

// unescape is a NAL unit's payload without its emulation prevention
// bytes (the 3 of each 00 00 03).
func unescape(b []byte) []byte {
	i := 0
	for ; i+2 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 3 {
			break
		}
	}
	if i+2 >= len(b) {
		return b
	}
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		out = append(out, c)
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// SplitAnnexB splits a byte stream (start codes, 00 00 01) into its NAL
// units.
func SplitAnnexB(b []byte) [][]byte {
	var out [][]byte
	start := -1
	for i := 0; i+2 < len(b); {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				out = append(out, trimZeros(b[start:i]))
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start >= 0 && start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

func trimZeros(b []byte) []byte {
	for len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return b
}

func clip3(lo, hi, v int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clip1(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
