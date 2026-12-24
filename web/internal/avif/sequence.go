package avif

import (
	"encoding/binary"
	"image"
	"time"

	"github.com/go-avkit/av1"
	"github.com/undefinedopcode/zeropoint/web/internal/heif"
)

// Sequence is an AVIF image sequence (its moov's picture track, and that
// one's alpha).
type Sequence struct {
	Durations []time.Duration
	Repeat    int // how many times it's shown again (-1: for ever)

	color, alpha *seqTrack
	next         int // the frame decoded next
	last         *image.NRGBA
}

type seqTrack struct {
	id, alphaOf uint32
	kind        string // its handler
	scale       uint32
	durs        []uint32
	samples     [][]byte
	conf        []byte // its av1C's OBUs
	matrix      int
	full        bool
	repeat      int
	dec         av1.Decoder
	fed         bool
}

// Whole says whether all of a file's boxes are here.
func Whole(data []byte) bool {
	return heif.Boxes(data, func(string, []byte) error { return nil }) == nil
}

// HasStill says whether a file has a still picture (a primary item).
func HasStill(data []byte) bool {
	_, err := heif.Parse(data)
	return err == nil
}

// ParseSequence reads a file's image sequence.
func ParseSequence(data []byte) (*Sequence, error) {
	var tracks []*seqTrack
	err := heif.Boxes(data, func(typ string, moov []byte) error {
		if typ != "moov" {
			return nil
		}
		return heif.Boxes(moov, func(typ string, trak []byte) error {
			if typ != "trak" {
				return nil
			}
			t := &seqTrack{matrix: -1, repeat: -1}
			if err := t.read(data, trak); err != nil {
				return err
			}
			tracks = append(tracks, t)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	s := &Sequence{}
	for _, t := range tracks {
		if t.kind == "pict" && t.alphaOf == 0 && s.color == nil && len(t.samples) > 0 && t.scale > 0 {
			s.color = t
		}
	}
	if s.color == nil {
		return nil, heif.ErrFormat
	}
	for _, t := range tracks {
		if t != s.color && t.alphaOf == s.color.id && t.alphaOf != 0 && len(t.samples) == len(s.color.samples) {
			s.alpha = t
			break
		}
	}
	s.Repeat = s.color.repeat
	for i := range s.color.samples {
		d := uint32(0)
		if i < len(s.color.durs) {
			d = s.color.durs[i]
		}
		s.Durations = append(s.Durations, time.Duration(float64(d)/float64(s.color.scale)*float64(time.Second)))
	}
	return s, nil
}

// maxFrames bounds a sequence.
const maxFrames = 1 << 16

func (t *seqTrack) read(file, trak []byte) error {
	be := binary.BigEndian
	var sizes []uint32
	var chunks []uint64
	var runs [][2]uint32
	var life, edit uint64 // tkhd's and the edit's durations
	var looped bool
	// counted is a table's entries of size bytes, after its header.
	counted := func(b []byte, at, size int, f func(e []byte)) {
		if len(b) < at {
			return
		}
		n := int(be.Uint32(b[at-4:]))
		for b = b[at:]; n > 0 && len(b) >= size; n, b = n-1, b[size:] {
			f(b)
		}
	}
	var walk func(typ string, b []byte) error
	walk = func(typ string, b []byte) error {
		switch typ {
		case "mdia", "minf", "stbl", "edts", "tref":
			return heif.Boxes(b, walk)
		case "tkhd":
			if len(b) >= 36 && b[0] == 1 {
				t.id, life = be.Uint32(b[20:]), be.Uint64(b[28:])
			} else if len(b) >= 24 {
				t.id, life = be.Uint32(b[12:]), uint64(be.Uint32(b[20:]))
				if life >= 0x7fffffff {
					life = 1<<64 - 1
				}
			}
		case "auxl":
			if len(b) >= 4 {
				t.alphaOf = be.Uint32(b)
			}
		case "elst":
			if len(b) >= 8 {
				looped = b[3]&1 != 0
				t.repeat = 0
				if b[0] == 1 && len(b) >= 16 {
					edit = be.Uint64(b[8:])
				} else if len(b) >= 12 {
					edit = uint64(be.Uint32(b[8:]))
				}
			}
		case "mdhd":
			if len(b) >= 24 && b[0] == 1 {
				t.scale = be.Uint32(b[20:])
			} else if len(b) >= 16 {
				t.scale = be.Uint32(b[12:])
			}
		case "hdlr":
			if len(b) >= 12 {
				t.kind = string(b[8:12])
			}
		case "stts":
			counted(b, 8, 8, func(e []byte) {
				for n := be.Uint32(e); n > 0 && len(t.durs) < maxFrames; n-- {
					t.durs = append(t.durs, be.Uint32(e[4:]))
				}
			})
		case "stsz":
			if len(b) >= 12 {
				if one := be.Uint32(b[4:]); one != 0 {
					for n := be.Uint32(b[8:]); n > 0 && len(sizes) < maxFrames; n-- {
						sizes = append(sizes, one)
					}
				}
			}
			if len(sizes) == 0 {
				counted(b, 12, 4, func(e []byte) { sizes = append(sizes, be.Uint32(e)) })
			}
		case "stco":
			counted(b, 8, 4, func(e []byte) { chunks = append(chunks, uint64(be.Uint32(e))) })
		case "co64":
			counted(b, 8, 8, func(e []byte) { chunks = append(chunks, be.Uint64(e)) })
		case "stsc":
			counted(b, 8, 12, func(e []byte) { runs = append(runs, [2]uint32{be.Uint32(e), be.Uint32(e[4:])}) })
		case "stsd":
			if len(b) < 8 {
				return nil
			}
			return heif.Boxes(b[8:], func(typ string, b []byte) error {
				if typ != "av01" || len(b) < 78 || t.conf != nil {
					return nil
				}
				return heif.Boxes(b[78:], func(typ string, b []byte) error {
					switch {
					case typ == "av1C" && len(b) >= 4 && b[0] == 0x81:
						t.conf = append([]byte{}, b[4:]...)
					case typ == "colr" && len(b) >= 11 && string(b[:4]) == "nclx":
						t.matrix, t.full = int(be.Uint16(b[8:])), b[10]&0x80 != 0
					}
					return nil
				})
			})
		}
		return nil
	}
	if err := heif.Boxes(trak, walk); err != nil {
		return err
	}
	if looped {
		switch {
		case life >= 1<<62: // (it has no end)
			t.repeat = -1
		case edit > 0:
			t.repeat = int(min((life+edit-1)/edit, 1<<30)) - 1
		}
	}
	k, run := 0, 0
	for c, off := range chunks {
		for run+1 < len(runs) && runs[run+1][0] <= uint32(c+1) {
			run++
		}
		if len(runs) == 0 {
			break
		}
		for n := runs[run][1]; n > 0 && k < len(sizes); n, k = n-1, k+1 {
			size := uint64(sizes[k])
			if off > uint64(len(file)) || size > uint64(len(file))-off {
				return heif.ErrFormat
			}
			t.samples = append(t.samples, file[off:off+size])
			off += size
		}
	}
	return nil
}

// frame decodes sample i, the one after the last decoded.
func (t *seqTrack) frame(i int) (*plane, error) {
	if !t.fed {
		t.fed = true
		if len(t.conf) > 0 {
			t.dec.Decode(t.conf) // (a sequence header: no pictures)
		}
	}
	if t.matrix < 0 {
		t.matrix, t.full = seqColor(append(append([]byte(nil), t.conf...), t.samples[i]...))
	}
	pics, err := t.dec.Decode(t.samples[i])
	if err != nil {
		return nil, err
	}
	if len(pics) == 0 {
		return nil, heif.ErrFormat
	}
	return planeOf(pics[len(pics)-1], t.matrix, t.full)
}

// Frame is frame i, and whether it has alpha.
func (s *Sequence) Frame(i int) (*image.NRGBA, bool, error) {
	if i < 0 || i >= len(s.color.samples) {
		return nil, false, heif.ErrFormat
	}
	if s.last != nil && s.next == i+1 {
		return s.last, s.alpha != nil, nil
	}
	s.last = nil
	if s.next > i {
		s.next = 0
		for _, t := range []*seqTrack{s.color, s.alpha} {
			if t != nil {
				t.dec, t.fed = av1.Decoder{}, false
			}
		}
	}
	for ; ; s.next++ {
		p, err := s.color.frame(s.next)
		var a *plane
		if err == nil && s.alpha != nil {
			a, err = s.alpha.frame(s.next)
		}
		if err != nil {
			s.next = 1 << 30 // (from the start, if it's asked for again)
			return nil, false, err
		}
		if s.next < i {
			continue
		}
		s.last = p.rgba()
		if a != nil && a.w == p.w && a.h == p.h {
			a.alphaTo(s.last)
		}
		s.next++
		return s.last, s.alpha != nil, nil
	}
}
