package audio

import (
	"sync/atomic"
	"testing"
	"time"
)

type counter struct{ n atomic.Int64 }

func (c *counter) Mix(buf []float32) {
	c.n.Add(int64(len(buf) / 2))
	for i := range buf {
		buf[i] += 0.75
	}
}

// Sources are added up (and held to [-1, 1]); a silent mixer is driven
// at Rate only while it has sources. (Never the device: tests make no
// sound.)
func TestMixer(t *testing.T) {
	m := Silent()
	a, b := &counter{}, &counter{}
	m.Add(a)
	m.Add(b)
	buf := make([]float32, 8)
	m.Mix(buf)
	if buf[0] != 1 {
		t.Errorf("mixed %v, want 1 (0.75+0.75, held)", buf[0])
	}
	m.Remove(b)
	time.Sleep(200 * time.Millisecond)
	got := a.n.Load()
	if got < Rate/10 || got > Rate/2 {
		t.Errorf("in 200ms the clock mixed %d frames (%d a second)", got, Rate)
	}
	m.Remove(a)
	time.Sleep(30 * time.Millisecond)
	before := a.n.Load()
	time.Sleep(50 * time.Millisecond)
	if a.n.Load() != before {
		t.Error("the clock ran with no sources")
	}
}
