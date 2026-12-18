package audio

import (
	"testing"
	"time"
)

type tone struct{ v float32 }

func (t tone) Mix(buf []float32) {
	for i := range buf {
		buf[i] += t.v
	}
}

// A Sub's sound goes into its parent's (unless muted), and it's in the
// parent only while it has sources of its own.
func TestSub(t *testing.T) {
	var on []bool
	m := &Mixer{started: func(b bool) { on = append(on, b) }}
	s := m.Sub()
	buf := make([]float32, 8)
	m.Mix(buf)
	if len(on) != 0 || !s.Heard().IsZero() {
		t.Fatal("an empty sub started its parent, or was heard")
	}
	s.Add(tone{0.25})
	m.Add(tone{0.5})
	m.Mix(buf)
	if buf[0] != 0.75 || len(on) != 1 || !on[0] {
		t.Errorf("mixed %v, parent started %v", buf[0], on)
	}
	if time.Since(s.Heard()) > time.Second || s.Frames() != 4 {
		t.Errorf("sub heard %v, %d frames", s.Heard(), s.Frames())
	}
	s.SetMuted(true)
	m.Mix(buf)
	if buf[0] != 0.5 || s.Frames() != 8 {
		t.Errorf("muted: mixed %v (sub's clock %d)", buf[0], s.Frames())
	}
	s.Remove(tone{0.25})
	m.Mix(buf)
	if s.Frames() != 8 {
		t.Error("a sub without sources still mixed")
	}
}
