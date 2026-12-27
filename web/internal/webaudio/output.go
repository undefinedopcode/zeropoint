package webaudio

import (
	"sync"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/audio"
)

// Output plays a graph through a mixer (an AudioContext's), rendering
// quanta as the mixer wants frames, while it runs.
type Output struct {
	g        *Graph
	mixer    *audio.Mixer
	OnEvents func([]Event) // (called on the mixer's goroutine)

	mu      sync.Mutex
	running bool
	muted   atomic.Bool  // it plays to nothing
	queue   [][2]float32 // rendered frames not yet mixed
	pos     float64      // (resampling: where in the queue the next frame is)
}

// NewOutput makes g's output to mixer (not running yet).
func NewOutput(g *Graph, mixer *audio.Mixer) *Output { return &Output{g: g, mixer: mixer} }

// Run starts or stops it.
func (o *Output) Run(on bool) {
	o.mu.Lock()
	was := o.running
	o.running = on
	o.mu.Unlock()
	if on && !was {
		o.mixer.Add(o)
	} else if !on && was {
		o.mixer.Remove(o)
	}
}

// Mute has it play to nothing, its time going on as ever.
func (o *Output) Mute(on bool) { o.muted.Store(on) }

// Running says whether it runs.
func (o *Output) Running() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.running
}

// Mix renders what the mixer wants, at its rate.
func (o *Output) Mix(buf []float32) {
	frames := len(buf) / 2
	step := o.g.Rate / audio.Rate
	var events []Event
	need := int(o.pos+float64(frames)*step) + 2
	if len(o.queue) < need {
		o.g.Mu.Lock()
		for len(o.queue) < need {
			o.queue = append(o.queue, stereo(o.g.RenderQuantum())...)
		}
		events = o.g.TakeEvents()
		o.g.Mu.Unlock()
	}
	muted := o.muted.Load()
	for i := range frames {
		if muted {
			o.pos += step
			continue
		}
		k := int(o.pos)
		f := float32(o.pos - float64(k))
		a, b := o.queue[k], o.queue[k+1]
		buf[2*i] += a[0]*(1-f) + b[0]*f
		buf[2*i+1] += a[1]*(1-f) + b[1]*f
		o.pos += step
	}
	drop := int(o.pos)
	o.queue = append(o.queue[:0], o.queue[drop:]...)
	o.pos -= float64(drop)
	if len(events) > 0 && o.OnEvents != nil {
		o.OnEvents(events)
	}
}

// stereo is a quantum as stereo frames (down- or up-mixed).
func stereo(b Bus) [][2]float32 {
	out := make([][2]float32, Quantum)
	s := b
	if len(b) != 2 {
		s = newBus(2)
		MixInto(s, b, Speakers)
	}
	for i := range out {
		out[i] = [2]float32{s[0][i], s[1][i]}
	}
	return out
}

// RenderOffline renders the next quanta of an offline graph into chans
// (its channels, each the context's length), up to frame stop.
func (g *Graph) RenderOffline(chans [][]float32, stop int64) {
	for g.Frame < stop && g.Frame < int64(len(chans[0])) {
		at := g.Frame
		b := g.RenderQuantum()
		for c := range chans {
			for i := 0; i < Quantum && at+int64(i) < int64(len(chans[c])); i++ {
				if c < len(b) {
					chans[c][at+int64(i)] = b[c][i]
				}
			}
		}
	}
}
