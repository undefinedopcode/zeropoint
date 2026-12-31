package media

import (
	"errors"
	"io"
	"sync"
)

// ErrClosed is what reading a closed Buffer gives.
var ErrClosed = errors.New("media: closed")

// Buffer holds a resource as it downloads: its readers wait for bytes
// that haven't come yet (and for the end, to seek from it).
type Buffer struct {
	mu     sync.Mutex
	cond   *sync.Cond
	data   []byte
	done   bool
	err    error
	closed bool
}

// NewBuffer makes an empty Buffer.
func NewBuffer() *Buffer {
	b := &Buffer{}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// BufferOf is a Buffer holding all of data.
func BufferOf(data []byte) *Buffer {
	b := NewBuffer()
	b.data, b.done = data, true
	return b
}

// Write adds bytes that came.
func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0, ErrClosed
	}
	b.data = append(b.data, p...)
	b.cond.Broadcast()
	return len(p), nil
}

// Finish says the rest isn't coming: it all came (err nil), or the
// download failed.
func (b *Buffer) Finish(err error) {
	b.mu.Lock()
	b.done, b.err = true, err
	b.cond.Broadcast()
	b.mu.Unlock()
}

// Close gives up on the resource: readers waiting get ErrClosed.
func (b *Buffer) Close() {
	b.mu.Lock()
	b.closed = true
	b.data = nil
	b.cond.Broadcast()
	b.mu.Unlock()
}

// Progress is how many bytes have come, and whether that's all of them.
func (b *Buffer) Progress() (n int64, done bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return int64(len(b.data)), b.done
}

// Err is the download's error, once it's finished.
func (b *Buffer) Err() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err
}

// wait waits for n bytes (or the end), and says how many there are.
func (b *Buffer) wait(n int64) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.closed && !b.done && int64(len(b.data)) < n {
		b.cond.Wait()
	}
	if b.closed {
		return 0, ErrClosed
	}
	return int64(len(b.data)), nil
}

// waitAll waits for the whole resource.
func (b *Buffer) waitAll() (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for !b.closed && !b.done {
		b.cond.Wait()
	}
	if b.closed {
		return 0, ErrClosed
	}
	return int64(len(b.data)), nil
}

// NewReader reads the Buffer from its start.
func (b *Buffer) NewReader() *Reader { return &Reader{b: b} }

// Reader reads a Buffer, waiting for what hasn't come.
type Reader struct {
	b   *Buffer
	off int64
}

func (r *Reader) Read(p []byte) (int, error) {
	n, err := r.ReadAt(p, r.off)
	r.off += int64(n)
	if n > 0 && err == io.EOF {
		err = nil
	}
	return n, err
}

// ReadAt reads at off, waiting for the bytes.
func (r *Reader) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	have, err := r.b.wait(off + int64(len(p)))
	if err != nil {
		return 0, err
	}
	if off >= have {
		if e := r.b.Err(); e != nil {
			return 0, e
		}
		return 0, io.EOF
	}
	r.b.mu.Lock()
	if r.b.closed { // (since)
		r.b.mu.Unlock()
		return 0, ErrClosed
	}
	n := copy(p, r.b.data[off:have])
	r.b.mu.Unlock()
	if n < len(p) {
		if e := r.b.Err(); e != nil {
			return n, e
		}
		return n, io.EOF
	}
	return n, nil
}

// Seek moves the reader; from the end, it waits for the whole resource.
func (r *Reader) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		off += r.off
	case io.SeekEnd:
		size, err := r.b.waitAll()
		if err != nil {
			return r.off, err
		}
		off += size
	}
	if off < 0 {
		return r.off, errors.New("media: seek before the start")
	}
	r.off = off
	return off, nil
}

// Size is the resource's size, if it's all come.
func (r *Reader) Size() (int64, bool) {
	n, done := r.b.Progress()
	return n, done
}

// readOnly hides a reader's Seek (for decoders that would read to the
// end when they can).
type readOnly struct{ io.Reader }
