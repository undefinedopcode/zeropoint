package media

import (
	"bytes"
	"encoding/binary"
	"io"
)

// oggReader reads one logical stream's packets from Ogg pages.
type oggReader struct {
	r          *Reader
	off        int64 // the next page's
	serial     uint32
	haveSerial bool
	segs, data []byte
	segI, datI int
	granule    int64 // the current page's
	eos        bool  // the current page ends the stream
	pkt        []byte
	dropFirst  bool // (after a jump: a page's first packet began before it)
}

// page reads the next page of the stream.
func (o *oggReader) page() error {
	hdr := make([]byte, 27)
	for {
		if _, err := o.r.ReadAt(hdr, o.off); err != nil {
			if err == io.ErrUnexpectedEOF {
				err = io.EOF
			}
			return err
		}
		if string(hdr[:4]) != "OggS" {
			if err := o.sync(o.off + 1); err != nil {
				return err
			}
			continue
		}
		segs := make([]byte, hdr[26])
		if _, err := o.r.ReadAt(segs, o.off+27); err != nil {
			return io.EOF
		}
		total := 0
		for _, s := range segs {
			total += int(s)
		}
		data := make([]byte, total)
		if _, err := o.r.ReadAt(data, o.off+27+int64(len(segs))); err != nil {
			return io.EOF
		}
		o.off += 27 + int64(len(segs)) + int64(total)
		serial := binary.LittleEndian.Uint32(hdr[14:])
		if !o.haveSerial {
			o.serial, o.haveSerial = serial, true
		}
		if serial != o.serial {
			continue
		}
		o.segs, o.data, o.segI, o.datI = segs, data, 0, 0
		o.granule = int64(binary.LittleEndian.Uint64(hdr[6:]))
		o.eos = hdr[5]&4 != 0
		if hdr[5]&1 != 0 && o.dropFirst {
			// The first packet's start was on a page skipped.
			for o.segI < len(o.segs) {
				s := o.segs[o.segI]
				o.segI++
				o.datI += int(s)
				if s < 255 {
					break
				}
			}
		}
		o.dropFirst = false
		return nil
	}
}

// packet is the next packet, and whether it's the page's last (whose
// end the page's granule position marks).
func (o *oggReader) packet() ([]byte, bool, error) {
	for {
		for o.segI < len(o.segs) {
			s := int(o.segs[o.segI])
			o.segI++
			o.pkt = append(o.pkt, o.data[o.datI:o.datI+s]...)
			o.datI += s
			if s < 255 {
				p := o.pkt
				o.pkt = nil
				// (what's left, if anything, goes on to the next page)
				last := true
				for _, r := range o.segs[o.segI:] {
					if r < 255 {
						last = false
						break
					}
				}
				return p, last, nil
			}
		}
		if err := o.page(); err != nil {
			return nil, false, err
		}
	}
}

// sync goes to the first page at or after off.
func (o *oggReader) sync(off int64) error {
	buf := make([]byte, 8192)
	for {
		n, err := o.r.ReadAt(buf, off)
		if i := bytes.Index(buf[:n], []byte("OggS")); i >= 0 {
			o.off = off + int64(i)
			return nil
		}
		if err != nil || n < 4 {
			return io.EOF
		}
		off += int64(n - 3)
	}
}

// jump goes to the first page at or after off, dropping what's read.
func (o *oggReader) jump(off int64) error {
	o.segs, o.data, o.segI, o.datI, o.pkt = nil, nil, 0, 0, nil
	o.dropFirst = true
	return o.sync(off)
}

// pageAt is the granule position of the first page of the stream at or
// after off with one (-1 for none), and where that page starts and ends.
func (o *oggReader) pageAt(off, limit int64) (g, start, end int64) {
	save := *o
	defer func() { *o = save }()
	if o.jump(off) != nil {
		return -1, 0, 0
	}
	for o.off < limit {
		start = o.off
		if o.page() != nil {
			return -1, 0, 0
		}
		if o.granule != -1 {
			return o.granule, start, o.off
		}
	}
	return -1, 0, 0
}

// resumeAfter reads the page at off and goes past the packets that end
// on it (to the one it begins, if any, and the pages after).
func (o *oggReader) resumeAfter(off int64) error {
	o.off, o.pkt, o.dropFirst = off, nil, false
	if err := o.page(); err != nil {
		return err
	}
	end := -1
	for i, s := range o.segs {
		if s < 255 {
			end = i
		}
	}
	for i := 0; i <= end; i++ {
		o.datI += int(o.segs[i])
	}
	o.segI = end + 1
	return nil
}

// lastGranule is the granule position of the resource's last page (it
// waits for the whole resource).
func lastGranule(r *Reader) (int64, error) {
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	for end := size; end > 0; {
		start := max(0, end-65536)
		buf := make([]byte, end-start)
		if _, err := r.ReadAt(buf, start); err != nil && err != io.EOF {
			return 0, err
		}
		for i := len(buf) - 27; i >= 0; i-- {
			if string(buf[i:i+4]) == "OggS" {
				if g := int64(binary.LittleEndian.Uint64(buf[i+6:])); g != -1 {
					return g, nil
				}
			}
		}
		if start == 0 {
			break
		}
		end = start + 27
	}
	return 0, io.EOF
}

// openOgg decodes Ogg by its first packet: Opus, Vorbis or FLAC.
func openOgg(b *Buffer) (Stream, error) {
	o := &oggReader{r: b.NewReader()}
	p, _, err := o.packet()
	if err != nil {
		return nil, ErrUnsupported
	}
	switch {
	case bytes.HasPrefix(p, []byte("OpusHead")):
		return openOpus(b)
	case bytes.HasPrefix(p, []byte("\x01vorbis")):
		return openVorbis(b)
	case bytes.HasPrefix(p, []byte("\x7fFLAC")):
		return openOggFLAC(b)
	}
	return nil, ErrUnsupported
}
