package web

// The Compression standard's streams' work: gzip, deflate (zlib),
// deflate-raw and brotli, both ways, a chunk at a time. A decompressor
// runs on its own goroutine reading from the chunks it's given; giving
// it one waits till it has made what it can of it and asks for the next,
// so its output comes as the input does, and only one of the two runs at
// once.

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"

	"github.com/andybalholm/brotli"
)

var (
	errCodecData  = errors.New("The compressed data was not valid.")
	errCodecAfter = errors.New("There was data after the end of the compressed data.")
)

func codecFormat(format string) bool {
	switch format {
	case "gzip", "deflate", "deflate-raw", "brotli":
		return true
	}
	return false
}

type codec interface {
	// push takes a chunk, giving what's ready of the output (and, once
	// the data's found not to be good, an error).
	push(b []byte) ([]byte, error)
	// end finishes: the rest of the output.
	end() ([]byte, error)
	// stop drops it, unfinished.
	stop()
}

// newCodec is a codec for format, or nil for a format there's none of.
func newCodec(format string, compress bool) codec {
	if !codecFormat(format) {
		return nil
	}
	if compress {
		c := &compressor{}
		switch format {
		case "gzip":
			c.w = gzip.NewWriter(&c.out)
		case "deflate":
			c.w = zlib.NewWriter(&c.out)
		case "deflate-raw":
			c.w, _ = flate.NewWriter(&c.out, flate.DefaultCompression)
		default:
			c.w = brotli.NewWriter(&c.out)
		}
		return c
	}
	d := &decompressor{in: make(chan []byte), want: make(chan struct{}), done: make(chan struct{})}
	go d.run(format)
	d.wait()
	return d
}

type compressor struct {
	out bytes.Buffer
	w   io.WriteCloser
}

func (c *compressor) push(b []byte) ([]byte, error) {
	if _, err := c.w.Write(b); err != nil {
		return nil, err
	}
	return c.take(), nil
}

func (c *compressor) end() ([]byte, error) {
	if err := c.w.Close(); err != nil {
		return nil, err
	}
	return c.take(), nil
}

func (c *compressor) stop() {}

func (c *compressor) take() []byte {
	b := bytes.Clone(c.out.Bytes())
	c.out.Reset()
	return b
}

type decompressor struct {
	in   chan []byte   // chunks to it (closed: the end)
	want chan struct{} // from it: it's made what it can, and wants more
	done chan struct{} // closed when it's finished, err set
	err  error
	out  bytes.Buffer // only touched by whichever of the two is running

	waiting bool // it's waiting on in
	buf     []byte
	ended   bool
	// probe: at the end, a byte more (brotli's reader says the input
	// ended, not that it was cut short; a byte after a whole stream it
	// says is too much, and one in the middle of one, isn't good).
	probe, probed bool
}

// Read and ReadByte are the input, as the formats' readers read it (one
// byte at a time where they can, so none is read past the data's end).
func (d *decompressor) fill() bool {
	for len(d.buf) == 0 {
		if d.ended {
			if d.probe && !d.probed {
				d.probed = true
				d.buf = []byte{0}
				return true
			}
			return false
		}
		d.want <- struct{}{}
		b, ok := <-d.in
		if !ok {
			d.ended = true
			if d.probe && !d.probed {
				d.probed = true
				d.buf = []byte{0}
				return true
			}
			return false
		}
		d.buf = b
	}
	return true
}

func (d *decompressor) Read(p []byte) (int, error) {
	if !d.fill() {
		return 0, io.EOF
	}
	n := copy(p, d.buf)
	d.buf = d.buf[n:]
	return n, nil
}

func (d *decompressor) ReadByte() (byte, error) {
	if !d.fill() {
		return 0, io.EOF
	}
	b := d.buf[0]
	d.buf = d.buf[1:]
	return b, nil
}

func (d *decompressor) run(format string) {
	defer close(d.done)
	var r io.Reader
	var err error
	switch format {
	case "gzip":
		var z *gzip.Reader
		if z, err = gzip.NewReader(d); err == nil {
			z.Multistream(false)
			r = z
		}
	case "deflate":
		r, err = zlib.NewReader(d)
	case "deflate-raw":
		r = flate.NewReader(d)
	default:
		d.probe = true
		r = brotli.NewReader(d)
	}
	if err != nil {
		d.err = errCodecData
		return
	}
	chunk := make([]byte, 32<<10)
	for {
		n, err := r.Read(chunk)
		d.out.Write(chunk[:n])
		if err == io.EOF {
			break
		}
		if d.probe && err != nil && err.Error() == "brotli: excessive input" {
			// Whole, with only the probe after it; or with input after it.
			if !d.probed {
				d.err = errCodecAfter
			}
			return
		}
		if err != nil {
			d.err = errCodecData // (cut short: io.ErrUnexpectedEOF)
			return
		}
	}
	if d.probe {
		d.err = errCodecData // input that ended without the stream's end
		return
	}
	if _, err := d.ReadByte(); err == nil {
		d.err = errCodecAfter
	}
}

// wait waits for the goroutine to want more or to finish.
func (d *decompressor) wait() {
	select {
	case <-d.want:
		d.waiting = true
	case <-d.done:
		d.waiting = false
	}
}

func (d *decompressor) take() []byte {
	b := bytes.Clone(d.out.Bytes())
	d.out.Reset()
	return b
}

func (d *decompressor) push(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	if !d.waiting {
		<-d.done
		if d.err == nil {
			d.err = errCodecAfter
		}
		return d.take(), d.err
	}
	d.waiting = false
	d.in <- b
	d.wait()
	if !d.waiting {
		return d.take(), d.err
	}
	return d.take(), nil
}

func (d *decompressor) end() ([]byte, error) {
	if d.waiting {
		d.waiting = false
		close(d.in)
	}
	<-d.done
	if d.err == nil && !d.ended && len(d.buf) > 0 {
		d.err = errCodecAfter
	}
	return d.take(), d.err
}

// stop ends its goroutine (it's given the end; what it makes is dropped).
func (d *decompressor) stop() {
	if d.waiting {
		d.waiting = false
		close(d.in)
	}
	go func() { <-d.done }()
}
