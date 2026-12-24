package text

import (
	"fmt"
	"sync"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// A web page lays out and draws on its own thread, with the window's
// text system, while the window draws its frames and the renderer reads
// the atlas: under -race, nothing they do together is a race.
func TestSystemThreads(t *testing.T) {
	s := New(256, nil) // small: the atlas fills, and is cleared
	var wg sync.WaitGroup
	page := func(id int) {
		defer wg.Done()
		var l render.List
		for i := range 200 {
			b := s.ShapeWrap(fmt.Sprintf("page %d line %d: the quick brown fox %d", id, i, i*7919), Style{Size: float32(10 + i%9)}, Wrap{MaxWidth: 120})
			s.Draw(&l, b, 0, 0, render.Color{A: 1}, 1)
			_ = s.Metrics(Style{Size: 12})
			_ = s.AtlasGeneration()
			if len(b.Lines) > 0 {
				_ = b.Lines[0].CaretX(1)
			}
			l.Reset()
		}
	}
	wg.Add(3)
	go page(1)
	go page(2)
	go func() { // the window
		defer wg.Done()
		var l render.List
		for i := range 200 {
			s.BeginFrame()
			s.Draw(&l, s.Shape(fmt.Sprintf("window %d", i), Style{Size: 13}), 0, 0, render.Color{A: 1}, 1)
			s.Lock()
			_ = len(s.Atlas.Pix)
			s.Atlas.Dirty = s.Atlas.Dirty[:0]
			s.Unlock()
			l.Reset()
		}
	}()
	wg.Wait()
}
