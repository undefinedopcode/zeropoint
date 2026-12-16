package media

import (
	"bytes"
	"encoding/binary"
	"io"

	"github.com/mewkiz/flac"
)

// oggFLACStream is FLAC in Ogg (the FLAC-to-Ogg mapping): a first
// packet with the stream's STREAMINFO, the other metadata blocks a
// packet each, then a FLAC frame a packet. The decoder reads a native
// FLAC stream made of them (its STREAMINFO, then the frames); a seek
// finds the page by its granule position (samples) and starts another.
type oggFLACStream struct {
	b       *Buffer
	o       *oggReader
	head    []byte // "fLaC" and STREAMINFO, as the last metadata block
	s       *flac.Stream
	rate    int
	ch      int
	bits    int
	total   uint64
	dataOff int64
	blocks
}

// oggPackets reads the native FLAC stream: head, then the packets.
type oggPackets struct {
	head []byte
	o    *oggReader
	cur  []byte
}

func (r *oggPackets) Read(p []byte) (int, error) {
	if len(r.head) > 0 {
		n := copy(p, r.head)
		r.head = r.head[n:]
		return n, nil
	}
	for len(r.cur) == 0 {
		pkt, _, err := r.o.packet()
		if err != nil {
			return 0, err
		}
		r.cur = pkt
	}
	n := copy(p, r.cur)
	r.cur = r.cur[n:]
	return n, nil
}

func openOggFLAC(b *Buffer) (Stream, error) {
	o := &oggReader{r: b.NewReader()}
	p, _, err := o.packet()
	if err != nil || len(p) < 13+4+34 || !bytes.HasPrefix(p, []byte("\x7fFLAC")) || p[5] != 1 || string(p[9:13]) != "fLaC" || p[13]&0x7f != 0 {
		return nil, ErrUnsupported
	}
	head := append([]byte("fLaC\x80"), p[14:13+4+34]...)
	// The other metadata blocks (as many as the header says, or until a
	// frame's sync code when it doesn't): skipped.
	n := int(binary.BigEndian.Uint16(p[7:9]))
	for i := 0; n == 0 || i < n; i++ {
		save := *o
		q, _, err := o.packet()
		if err != nil {
			return nil, ErrUnsupported
		}
		if n == 0 && len(q) >= 2 && q[0] == 0xff && q[1]&0xfe == 0xf8 {
			*o = save // (the first frame)
			break
		}
	}
	f := &oggFLACStream{b: b, o: o, head: head, dataOff: o.off}
	if err := f.start(); err != nil {
		return nil, ErrUnsupported
	}
	info := f.s.Info
	f.rate, f.ch, f.bits, f.total = int(info.SampleRate), int(info.NChannels), int(info.BitsPerSample), info.NSamples
	if f.rate == 0 || f.ch == 0 || f.bits == 0 {
		return nil, ErrUnsupported
	}
	return f, nil
}

// start has the decoder read from where the Ogg reader is.
func (f *oggFLACStream) start() error {
	s, err := flac.New(&oggPackets{head: append([]byte(nil), f.head...), o: f.o})
	if err != nil {
		return err
	}
	f.s = s
	return nil
}

func (f *oggFLACStream) Rate() int     { return f.rate }
func (f *oggFLACStream) Channels() int { return f.ch }

func (f *oggFLACStream) Duration() float64 {
	if f.total > 0 {
		return float64(f.total) / float64(f.rate)
	}
	if _, done := f.b.Progress(); !done {
		return nan
	}
	g, err := lastGranule(f.b.NewReader())
	if err != nil || g <= 0 {
		return nan
	}
	f.total = uint64(g)
	return float64(g) / float64(f.rate)
}

func (f *oggFLACStream) Read(p []float32) (int, error) {
	scale := float32(int64(1) << (f.bits - 1))
	return f.read(p, f.ch, func() ([]float32, error) {
		fr, err := f.s.ParseNext()
		if err != nil {
			if err == io.ErrUnexpectedEOF {
				err = io.EOF
			}
			return nil, err
		}
		n := len(fr.Subframes[0].Samples)
		out := make([]float32, n*f.ch)
		for c := 0; c < f.ch && c < len(fr.Subframes); c++ {
			for i, v := range fr.Subframes[c].Samples {
				out[i*f.ch+c] = float32(v) / scale
			}
		}
		return out, nil
	})
}

func (f *oggFLACStream) Seek(t float64) error {
	target := int64(max(0, t*float64(f.rate)))
	page, from := int64(-1), int64(0)
	if target > 0 {
		size, err := f.o.r.Seek(0, io.SeekEnd)
		if err != nil {
			return err
		}
		// the last page whose granule position is at most target: the
		// packets after it begin there
		lo, hi := f.dataOff, size
		for hi-lo > 8192 {
			mid := lo + (hi-lo)/2
			g, pstart, _ := f.o.pageAt(mid, hi)
			if g == -1 || g > target {
				hi = mid
			} else {
				lo = max(pstart, lo+1)
			}
		}
		for off := lo; off < hi; {
			g, pstart, end := f.o.pageAt(off, size)
			if g == -1 || g > target || end <= off {
				break
			}
			page, from, off = pstart, g, end
		}
	}
	var err error
	if page < 0 {
		f.o.pkt, f.o.segs, f.o.segI = nil, nil, 0
		f.o.off, f.o.dropFirst = f.dataOff, false
	} else {
		err = f.o.resumeAfter(page)
	}
	if err == nil {
		err = f.start()
	}
	if err != nil {
		f.reset(0)
		f.blocks.end = true
		return nil
	}
	f.reset(int(max(0, target-from)) * f.ch)
	return nil
}
