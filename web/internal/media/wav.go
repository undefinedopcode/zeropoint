package media

import (
	"encoding/binary"
	"io"
	"math"
)

// wavStream is PCM in a RIFF WAVE file: 8, 16, 24 or 32-bit integers,
// or 32 or 64-bit floats.
type wavStream struct {
	r                  *Reader
	rate, ch, bits     int
	float              bool
	dataOff, dataBytes int64 // dataBytes -1: to the end
	pos                int64 // frames
	buf                []byte
}

func openWAV(r *Reader) (Stream, error) {
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return nil, err
	}
	w := &wavStream{r: r}
	format := 0
	for {
		ck := make([]byte, 8)
		if _, err := io.ReadFull(r, ck); err != nil {
			return nil, ErrUnsupported
		}
		id, size := string(ck[:4]), int64(binary.LittleEndian.Uint32(ck[4:]))
		switch id {
		case "fmt ":
			f := make([]byte, size)
			if size < 16 {
				return nil, ErrUnsupported
			}
			if _, err := io.ReadFull(r, f); err != nil {
				return nil, err
			}
			format = int(binary.LittleEndian.Uint16(f))
			w.ch = int(binary.LittleEndian.Uint16(f[2:]))
			w.rate = int(binary.LittleEndian.Uint32(f[4:]))
			w.bits = int(binary.LittleEndian.Uint16(f[14:]))
			if format == 0xfffe && size >= 26 {
				format = int(binary.LittleEndian.Uint16(f[24:])) // (WAVE_FORMAT_EXTENSIBLE's subformat)
			}
			if size%2 == 1 {
				r.Seek(1, io.SeekCurrent)
			}
		case "data":
			if format != 1 && format != 3 || w.ch < 1 || w.rate < 1 {
				return nil, ErrUnsupported
			}
			w.float = format == 3
			switch {
			case !w.float && (w.bits == 8 || w.bits == 16 || w.bits == 24 || w.bits == 32):
			case w.float && (w.bits == 32 || w.bits == 64):
			default:
				return nil, ErrUnsupported
			}
			w.dataOff, w.dataBytes = r.off, size
			if size == 0 || size == 0xffffffff {
				w.dataBytes = -1 // (written as it streamed)
			}
			return w, nil
		default:
			if _, err := r.Seek(size+size%2, io.SeekCurrent); err != nil {
				return nil, err
			}
		}
	}
}

func (w *wavStream) Rate() int     { return w.rate }
func (w *wavStream) Channels() int { return w.ch }
func (w *wavStream) frameBytes() int64 {
	return int64(w.ch * w.bits / 8)
}

func (w *wavStream) Duration() float64 {
	n := w.dataBytes
	if n < 0 {
		size, done := w.r.Size()
		if !done {
			return nan
		}
		n = size - w.dataOff
	}
	return float64(n/w.frameBytes()) / float64(w.rate)
}

func (w *wavStream) Read(p []float32) (int, error) {
	fb := w.frameBytes()
	frames := int64(len(p) / w.ch)
	if w.dataBytes >= 0 {
		frames = min(frames, w.dataBytes/fb-w.pos)
	}
	if frames <= 0 {
		return 0, io.EOF
	}
	if need := int(frames * fb); cap(w.buf) < need {
		w.buf = make([]byte, need)
	}
	buf := w.buf[:frames*fb]
	n, err := w.r.ReadAt(buf, w.dataOff+w.pos*fb)
	got := int64(n) / fb
	if got == 0 {
		if err == nil {
			err = io.EOF
		}
		return 0, err
	}
	bs := w.bits / 8
	for i := 0; i < int(got)*w.ch; i++ {
		b := buf[i*bs:]
		var v float32
		switch {
		case w.float && w.bits == 32:
			v = math.Float32frombits(binary.LittleEndian.Uint32(b))
		case w.float:
			v = float32(math.Float64frombits(binary.LittleEndian.Uint64(b)))
		case w.bits == 8:
			v = (float32(b[0]) - 128) / 128
		case w.bits == 16:
			v = float32(int16(binary.LittleEndian.Uint16(b))) / 32768
		case w.bits == 24:
			v = float32(int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24)>>8) / 8388608
		default:
			v = float32(int32(binary.LittleEndian.Uint32(b))) / 2147483648
		}
		p[i] = v
	}
	w.pos += got
	return int(got) * w.ch, nil
}

func (w *wavStream) Seek(t float64) error {
	w.pos = max(0, int64(t*float64(w.rate)))
	return nil
}
