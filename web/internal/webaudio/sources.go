package webaudio

import (
	"math"
	"sync"
)

// --------------------------------------------------------- oscillator --

// Wave is a PeriodicWave: its harmonics' cosine (real) and sine (imag)
// terms, and whether it's normalized to a peak of 1.
type Wave struct {
	Real, Imag []float64
	Normalize  bool

	mu     sync.Mutex
	tables map[int][]float32 // by the harmonics it keeps: a period's table
	scale  float64
}

const tableSize = 4096

// BuiltinWave is the wave of an oscillator type: sine, square, sawtooth
// or triangle (as the spec gives their Fourier series).
func BuiltinWave(kind string) *Wave {
	builtinMu.Lock()
	defer builtinMu.Unlock()
	if w := builtins[kind]; w != nil {
		return w
	}
	const n = tableSize / 2
	re, im := make([]float64, n), make([]float64, n)
	for k := 1; k < n; k++ {
		fk := float64(k)
		switch kind {
		case "sine":
			if k == 1 {
				im[k] = 1
			}
		case "square":
			if k%2 == 1 {
				im[k] = 4 / (math.Pi * fk)
			}
		case "sawtooth":
			im[k] = 2 / (math.Pi * fk)
			if k%2 == 0 {
				im[k] = -im[k]
			}
		case "triangle":
			if k%2 == 1 {
				im[k] = 8 / (math.Pi * math.Pi * fk * fk)
				if (k-1)/2%2 == 1 {
					im[k] = -im[k]
				}
			}
		}
	}
	w := &Wave{Real: re, Imag: im, Normalize: true}
	builtins[kind] = w
	return w
}

var (
	builtinMu sync.Mutex
	builtins  = map[string]*Wave{}
)

// terms is the wave's harmonics if it has few (its scale applied): it's
// synthesized from them, exactly; nil if it has many.
func (w *Wave) terms() [][3]float64 {
	w.table(1) // (its scale)
	var out [][3]float64
	for k := 1; k < min(len(w.Real), len(w.Imag)); k++ {
		if w.Real[k] != 0 || w.Imag[k] != 0 {
			if len(out) == 8 {
				return nil
			}
			out = append(out, [3]float64{float64(k), w.Real[k] * w.scale, w.Imag[k] * w.scale})
		}
	}
	return out
}

// table is a period of the wave with its harmonics up to keep.
func (w *Wave) table(keep int) []float32 {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.tables == nil {
		w.tables = map[int][]float32{}
		// The normalization's that of the whole wave.
		full := w.synth(len(w.Real))
		peak := 0.0
		for _, v := range full {
			peak = math.Max(peak, math.Abs(v))
		}
		w.scale = 1
		if w.Normalize && peak > 0 {
			w.scale = 1 / peak
		}
	}
	if t := w.tables[keep]; t != nil {
		return t
	}
	vals := w.synth(keep)
	t := make([]float32, tableSize+1)
	for i, v := range vals {
		t[i] = float32(v * w.scale)
	}
	t[tableSize] = t[0]
	w.tables[keep] = t
	return t
}

func (w *Wave) synth(keep int) []float64 {
	out := make([]float64, tableSize)
	n := min(keep+1, len(w.Real), len(w.Imag), tableSize/2)
	for k := 1; k < n; k++ {
		a, b := w.Real[k], w.Imag[k]
		if a == 0 && b == 0 {
			continue
		}
		for i := range out {
			ph := 2 * math.Pi * float64(k) * float64(i) / tableSize
			out[i] += a*math.Cos(ph) + b*math.Sin(ph)
		}
	}
	return out
}

// NewOscillator makes an OscillatorNode.
func (g *Graph) NewOscillator() *Node {
	o := &oscillator{wave: BuiltinWave("sine")}
	n := g.newNode(0, 1, o, 2, ModeMax, Speakers)
	nyq := float32(g.Rate / 2)
	n.NewParam("frequency", 440, -nyq, nyq, true)
	n.NewParam("detune", 0, -153600, 153600, true)
	return n
}

type oscillator struct {
	schedule
	wave  *Wave
	phase float64 // in periods
}

// SetWave sets an oscillator's wave.
func SetWave(n *Node, w *Wave) { n.Proc.(*oscillator).wave = w }

func (o *oscillator) Process(n *Node, in, out []Bus, t int64) {
	a, b, done := o.span(n.g, t)
	ob := newBus(1)
	f, d := n.Params["frequency"], n.Params["detune"]
	rate := n.g.Rate
	nyq := rate / 2
	var tab []float32
	keep := -1
	terms := o.wave.terms()
	for i := a; i < b; i++ {
		freq := float64(f.Vals[i]) * math.Pow(2, float64(d.Vals[i])/1200)
		if math.IsNaN(freq) || math.Abs(freq) > nyq {
			continue // (silent past the Nyquist frequency)
		}
		if terms != nil {
			v := 0.0
			for _, h := range terms {
				if h[0]*math.Abs(freq) >= nyq {
					break
				}
				ph := 2 * math.Pi * h[0] * o.phase
				v += h[1]*math.Cos(ph) + h[2]*math.Sin(ph)
			}
			ob[0][i] = float32(v)
		} else {
			k := 0
			if freq != 0 {
				k = int(nyq / math.Abs(freq))
			}
			k = max(1, min(k, tableSize/2-1))
			// (a power of two's worth of harmonics: tables are shared)
			p := 1
			for p*2 <= k {
				p *= 2
			}
			if p != keep {
				keep, tab = p, o.wave.table(p)
			}
			x := o.phase * tableSize
			j := int(x)
			fr := float32(x - float64(j))
			ob[0][i] = tab[j]*(1-fr) + tab[j+1]*fr
		}
		o.phase += freq / rate
		o.phase -= math.Floor(o.phase)
	}
	out[0] = ob
	if done {
		o.end(n)
	}
}

// ----------------------------------------------------- buffer source --

// Buffer is an AudioBuffer's contents as a source has them.
type Buffer struct {
	Rate  float64
	Chans [][]float32
}

func (b *Buffer) frames() int {
	if b == nil || len(b.Chans) == 0 {
		return 0
	}
	return len(b.Chans[0])
}

// NewBufferSource makes an AudioBufferSourceNode.
func (g *Graph) NewBufferSource() *Node {
	s := &bufferSource{}
	n := g.newNode(0, 1, s, 2, ModeMax, Speakers)
	n.NewParam("playbackRate", 1, -math.MaxFloat32, math.MaxFloat32, false)
	n.NewParam("detune", 0, -math.MaxFloat32, math.MaxFloat32, false)
	for _, p := range n.Params {
		p.FixedRate = true
	}
	return n
}

type bufferSource struct {
	schedule
	buf                *Buffer
	Loop               bool
	LoopStart, LoopEnd float64
	offset, duration   float64 // (start()'s)
	pos                float64 // where it's playing, in buffer frames
	begun              bool
	played             float64 // buffer frames played (for duration)
}

// SetBuffer sets a buffer source's buffer.
func SetBuffer(n *Node, b *Buffer) { n.Proc.(*bufferSource).buf = b }

// SetLoop sets a buffer source's looping.
func SetLoop(n *Node, loop bool, start, end float64) {
	s := n.Proc.(*bufferSource)
	s.Loop, s.LoopStart, s.LoopEnd = loop, start, end
}

// StartBuffer starts a buffer source at when, from offset, for duration
// (seconds; duration Inf: all of it).
func StartBuffer(n *Node, when, offset, duration float64) {
	s := n.Proc.(*bufferSource)
	s.Start(when)
	s.offset, s.duration = offset, duration
}

func (s *bufferSource) Process(n *Node, in, out []Bus, t int64) {
	a, b, done := s.span(n.g, t)
	nb := s.buf.frames()
	if nb == 0 || a == b && !done {
		// (not playing: a channel of silence)
		out[0] = newBus(1)
		if done {
			s.end(n)
		}
		return
	}
	o := newBus(len(s.buf.Chans))
	rate := n.g.Rate
	br := s.buf.Rate
	pr := float64(n.Params["playbackRate"].Vals[0]) * math.Pow(2, float64(n.Params["detune"].Vals[0])/1200)
	step := pr * br / rate
	// (loop points in buffer frames: the whole buffer's exactly its
	// length, not its seconds' worth, which rounds)
	lsF, leF := 0.0, float64(nb)
	if s.Loop && s.LoopStart >= 0 && s.LoopEnd > 0 && s.LoopStart < s.LoopEnd {
		lsF, leF = s.LoopStart*br, math.Min(s.LoopEnd*br, float64(nb))
	}
	if s.Loop && lsF >= leF {
		lsF, leF = 0, float64(nb)
	}
	if !s.begun && a < b {
		s.begun = true
		// (where it starts: forwards, past a loop's end is its start;
		// backwards, before its start is its start, past the buffer's
		// end is its end)
		off := s.offset * br
		if s.Loop && step >= 0 && off >= leF {
			off = lsF
		} else if s.Loop && step < 0 && off < lsF {
			off = lsF
		}
		if step < 0 {
			off = min(off, float64(nb))
		}
		s.pos = math.Max(0, off)
		// (a start between frames: the first sample's that far in)
		startF := s.start * rate
		if frac := math.Ceil(startF) - startF; frac > 0 && a == int(math.Ceil(startF)-float64(t)) {
			s.pos += frac * step
		}
	}
	for i := a; i < b; i++ {
		if !math.IsInf(s.duration, 1) && s.played >= s.duration*br-1e-6 {
			done = true
			break
		}
		if s.Loop {
			if step >= 0 && s.pos >= leF {
				s.pos = lsF + math.Mod(s.pos-lsF, leF-lsF)
			} else if step < 0 && s.pos < lsF {
				s.pos = leF - math.Mod(lsF-s.pos, leF-lsF)
			}
		} else if step >= 0 && s.pos >= float64(nb) || step < 0 && s.pos < 0 {
			done = true
			break
		}
		k := int(math.Floor(s.pos))
		f := float32(s.pos - float64(k))
		// (the frame after's the loop's start only from within the loop)
		inLoop := s.Loop && s.pos >= lsF && s.pos < leF
		for c, ch := range s.buf.Chans {
			v0 := sampleAt(ch, k, inLoop, lsF, leF)
			v1 := sampleAt(ch, k+1, inLoop, lsF, leF)
			o[c][i] = v0*(1-f) + v1*f
		}
		s.pos += step
		s.played += math.Abs(step)
	}
	out[0] = o
	if done {
		s.end(n)
	}
}

func sampleAt(ch []float32, k int, loop bool, ls, le float64) float32 {
	if loop && float64(k) >= le && le > ls {
		k = int(ls) + (k - int(le))
	}
	if k < 0 || k >= len(ch) {
		return 0
	}
	return ch[k]
}
