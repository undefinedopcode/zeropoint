package media

import "io"

// blocks hands out decoded blocks (interleaved) through Read, dropping
// what a seek landed before: decoders that make a block at a time embed
// it and give next.
type blocks struct {
	pending []float32
	skip    int // samples to drop (to reach where a seek asked)
	end     bool
}

func (b *blocks) read(p []float32, ch int, next func() ([]float32, error)) (int, error) {
	p = p[:len(p)/ch*ch]
	n := 0
	for n < len(p) {
		if len(b.pending) == 0 {
			if b.end {
				break
			}
			blk, err := next()
			if err != nil {
				if err != io.EOF {
					if n > 0 {
						return n, nil
					}
					return 0, err
				}
				b.end = true
			}
			if b.skip > 0 {
				d := min(b.skip, len(blk))
				blk, b.skip = blk[d:], b.skip-d
			}
			b.pending = blk
			continue
		}
		c := copy(p[n:], b.pending)
		b.pending = b.pending[c:]
		n += c
	}
	if n == 0 && b.end {
		return 0, io.EOF
	}
	return n, nil
}

// reset forgets what's pending (for a seek), and drops skip samples of
// what comes next.
func (b *blocks) reset(skip int) {
	b.pending, b.skip, b.end = nil, skip, false
}
