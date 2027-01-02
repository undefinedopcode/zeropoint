package text

import (
	"bytes"
	"sync"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Systems used at the same time, each on a goroutine of its own, draw
// glyphs as one alone does.
func TestSystemsAtOnce(t *testing.T) {
	draw := func() []byte {
		s := New(512, nil)
		var l render.List
		for size := float32(10); size < 40; size += 3 {
			s.Draw(&l, s.Shape("The quick brown fox jumps over 0123456789", Style{Size: size}), 0, 0, render.Color{A: 1}, 1)
		}
		return s.Atlas.Pix
	}
	want := draw()
	if bytes.Count(want, []byte{0}) == len(want) {
		t.Skip("no fonts")
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for range 5 {
				if !bytes.Equal(draw(), want) {
					t.Error("glyphs drawn otherwise")
				}
			}
		})
	}
	wg.Wait()
}
