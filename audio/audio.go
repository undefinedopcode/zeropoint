// Package audio plays sound: a Mixer adds up its sources' stereo
// frames at Rate, for the system's sound output (Device) or for a clock
// that runs at the same pace with nothing to hear (Silent: tests, and
// when there's no device).
package audio

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/oto/v3"
)

// Rate is the mixer's sample rate (frames a second).
const Rate = 48000

// Source makes sound for a Mixer.
type Source interface {
	// Mix adds the source's next len(buf)/2 frames (stereo,
	// interleaved, at Rate) into buf. It's called on the mixer's
	// goroutine, so it mustn't wait.
	Mix(buf []float32)
}

// Mixer adds its sources' sound together.
type Mixer struct {
	mu      sync.Mutex
	sources []Source
	frames  int64      // frames mixed (a clock)
	started func(bool) // the output is told there's sound to play, or none

	muted atomic.Bool  // (a Sub's) mixed silent
	heard atomic.Int64 // when it last mixed sound to hear (UnixNano; 0 never)
}

// Sub is a mixer whose sound goes into m's: a page's, say, so the page
// can be muted (SetMuted) and shown to be playing (Heard). It's mixed
// into m while it has sources, and keeps its own clock (Frames) then.
func (m *Mixer) Sub() *Mixer {
	s := &Mixer{}
	src := &subSource{m: s}
	s.started = func(on bool) {
		if on {
			m.Add(src)
		} else {
			m.Remove(src)
		}
	}
	return s
}

// subSource is a Sub as its parent's source.
type subSource struct {
	m   *Mixer
	buf []float32
}

func (s *subSource) Mix(buf []float32) {
	if cap(s.buf) < len(buf) {
		s.buf = make([]float32, len(buf))
	}
	b := s.buf[:len(buf)]
	s.m.Mix(b)
	if s.m.muted.Load() {
		return
	}
	for i, v := range b {
		buf[i] += v
	}
}

// SetMuted mutes the mixer (a Sub): its sources play on, unheard.
func (m *Mixer) SetMuted(on bool) { m.muted.Store(on) }

// Muted reports whether SetMuted muted it.
func (m *Mixer) Muted() bool { return m.muted.Load() }

// Heard is when the mixer last mixed sound loud enough to hear (muted
// or not); zero if it never has.
func (m *Mixer) Heard() time.Time {
	if t := m.heard.Load(); t != 0 {
		return time.Unix(0, t)
	}
	return time.Time{}
}

// Add starts mixing s.
func (m *Mixer) Add(s Source) {
	m.mu.Lock()
	m.sources = append(m.sources, s)
	first := len(m.sources) == 1
	f := m.started
	m.mu.Unlock()
	if first && f != nil {
		f(true)
	}
}

// Remove stops mixing s.
func (m *Mixer) Remove(s Source) {
	m.mu.Lock()
	for i, x := range m.sources {
		if x == s {
			m.sources = append(m.sources[:i], m.sources[i+1:]...)
			break
		}
	}
	none := len(m.sources) == 0
	f := m.started
	m.mu.Unlock()
	if none && f != nil {
		f(false)
	}
}

// Frames is how many frames have been mixed.
func (m *Mixer) Frames() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.frames
}

// Mix fills buf (stereo, interleaved) with the sources' sound.
func (m *Mixer) Mix(buf []float32) {
	clear(buf)
	m.mu.Lock()
	srcs := append([]Source(nil), m.sources...)
	m.frames += int64(len(buf) / 2)
	m.mu.Unlock()
	for _, s := range srcs {
		s.Mix(buf)
	}
	loud := false
	for i, v := range buf {
		buf[i] = max(-1, min(1, v))
		loud = loud || v > 1e-3 || v < -1e-3
	}
	if loud {
		m.heard.Store(time.Now().UnixNano())
	}
}

// reader gives a Mixer's sound as float32 bytes (oto's format).
type reader struct {
	m   *Mixer
	buf []float32
}

func (r *reader) Read(p []byte) (int, error) {
	n := len(p) / 8 * 2
	if cap(r.buf) < n {
		r.buf = make([]float32, n)
	}
	buf := r.buf[:n]
	r.m.Mix(buf)
	for i, v := range buf {
		binary.LittleEndian.PutUint32(p[4*i:], math.Float32bits(v))
	}
	return n * 4, nil
}

var (
	deviceOnce sync.Once
	device     *Mixer
	deviceErr  error
)

// Device is the mixer the system's sound output plays (opened the first
// time it's asked for: there's one for the process).
func Device() (*Mixer, error) {
	deviceOnce.Do(func() {
		ctx, ready, err := oto.NewContext(&oto.NewContextOptions{SampleRate: Rate, ChannelCount: 2,
			Format: oto.FormatFloat32LE, BufferSize: 40 * time.Millisecond})
		if err != nil {
			deviceErr = err
			return
		}
		<-ready
		m := &Mixer{}
		p := ctx.NewPlayer(&reader{m: m})
		p.SetBufferSize(Rate / 20 * 8) // (50ms)
		m.started = func(on bool) {
			if on {
				p.Play()
			} else {
				p.Pause()
			}
		}
		device = m
	})
	return device, deviceErr
}

// Silent is a mixer that a clock drives at Rate while it has sources,
// with nothing to hear.
func Silent() *Mixer {
	m := &Mixer{}
	var mu sync.Mutex
	var stop chan struct{}
	m.started = func(on bool) {
		mu.Lock()
		defer mu.Unlock()
		if on && stop == nil {
			stop = make(chan struct{})
			go silentClock(m, stop)
		} else if !on && stop != nil {
			close(stop)
			stop = nil
		}
	}
	return m
}

func silentClock(m *Mixer, stop chan struct{}) {
	const tick = 10 * time.Millisecond
	t := time.NewTicker(tick)
	defer t.Stop()
	buf := make([]float32, Rate*2/100)
	last := time.Now()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			// (as many frames as the time that passed)
			n := int(now.Sub(last).Seconds()*Rate) * 2
			last = now
			for n > 0 {
				c := min(n, len(buf))
				m.Mix(buf[:c])
				n -= c
			}
		}
	}
}
