package webaudio

import (
	"math"
)

// NewGain makes a GainNode.
func (g *Graph) NewGain() *Node {
	n := g.newNode(1, 1, gain{}, 2, ModeMax, Speakers)
	n.NewParam("gain", 1, -math.MaxFloat32, math.MaxFloat32, true)
	return n
}

type gain struct{}

func (gain) Process(n *Node, in, out []Bus, t int64) {
	p := n.Params["gain"]
	b := newBus(len(in[0]))
	for c := range b {
		for i := range Quantum {
			b[c][i] = in[0][c][i] * p.Vals[i]
		}
	}
	out[0] = b
}

// ---------------------------------------------------------- sources --

// schedule is a scheduled source's start and stop (frames; stop -1:
// none) and whether it's said it ended.
type schedule struct {
	started bool
	start   float64 // seconds
	stop    float64 // seconds (Inf: none)
	ended   bool
	endedAt int64 // (the frame of the quantum it did)
}

func (s *schedule) Start(when float64) { s.started, s.start = true, when; s.stop = math.Inf(1) }
func (s *schedule) Stop(when float64)  { s.stop = when }

// span is the frames of the quantum at t the source plays in: [a, b)
// within it, or a == b for none; done when it's over for good.
func (s *schedule) span(g *Graph, t int64) (a, b int, done bool) {
	if !s.started || s.ended {
		return 0, 0, s.ended
	}
	start := int64(math.Ceil(min(s.start*g.Rate, 1e18)))
	stop := int64(math.MaxInt64)
	if !math.IsInf(s.stop, 1) && s.stop*g.Rate < 1e18 {
		stop = int64(math.Ceil(s.stop * g.Rate))
	}
	if stop < start {
		stop = start
	}
	lo, hi := max(start, t), min(stop, t+Quantum)
	if hi <= lo {
		return 0, 0, t+Quantum >= stop
	}
	return int(lo - t), int(hi - t), hi >= stop
}

func (s *schedule) end(n *Node) {
	if !s.ended {
		s.ended, s.endedAt = true, n.g.Frame
		n.g.emit(n, "ended")
	}
}

// playing says whether it's got something to play in the quantum at t.
func (s *schedule) playing(t int64) bool { return s.started && (!s.ended || s.endedAt == t) }

func (s *schedule) Done() bool { return s.ended || !s.started }

// Scheduled is a source node's schedule.
type Scheduled interface {
	Start(when float64)
	Stop(when float64)
}

// ConstantSource makes a ConstantSourceNode.
func (g *Graph) NewConstantSource() *Node {
	n := g.newNode(0, 1, &constant{}, 2, ModeMax, Speakers)
	n.NewParam("offset", 1, -math.MaxFloat32, math.MaxFloat32, true)
	return n
}

type constant struct{ schedule }

func (c *constant) Process(n *Node, in, out []Bus, t int64) {
	a, b, done := c.span(n.g, t)
	o := newBus(1)
	p := n.Params["offset"]
	for i := a; i < b; i++ {
		o[0][i] = p.Vals[i]
	}
	out[0] = o
	if done {
		c.end(n)
	}
}

// ------------------------------------------------------------ delay --

// NewDelay makes a DelayNode with room for maxDelay seconds.
func (g *Graph) NewDelay(maxDelay float64) *Node {
	d := &delay{size: int(math.Ceil(maxDelay*g.Rate)) + Quantum + 1}
	n := g.newNode(1, 1, d, 2, ModeMax, Speakers)
	n.NewParam("delayTime", 0, 0, float32(maxDelay), true)
	return n
}

type delay struct {
	size  int
	buf   [][]float32 // per channel, a ring
	nch   []uint8     // (each frame's channel count, in step with it)
	w     int         // where the next frame's written
	chans int
	quiet int // frames since its input had sound (for its tail)
}

func (d *delay) ensure(ch int) {
	for len(d.buf) < ch {
		d.buf = append(d.buf, make([]float32, d.size))
	}
	d.chans = max(d.chans, ch)
}

// read fills out with what's delayed, from the ring as it is (min frames
// of delay at least).
func (d *delay) read(n *Node, out []Bus, minDelay float64) {
	p := n.Params["delayTime"]
	// The output's channels: as many as what's delayed had (silence,
	// from before anything came, is one).
	if d.nch == nil {
		d.nch = make([]uint8, d.size)
	}
	o := newBus(max(d.chans, 1))
	ch, rate := 1, n.g.Rate
	for i := range Quantum {
		dt := float64(p.Vals[i]) * rate
		if r := math.Round(dt); math.Abs(dt-r) < 1e-3 {
			dt = r // (a time float32 can't quite hold: 0.3 s)
		}
		dt = max(dt, minDelay)
		pos := float64(d.w+i) - dt
		for pos < 0 {
			pos += float64(d.size)
		}
		k := int(pos)
		f := float32(pos - float64(k))
		k0, k1 := k%d.size, (k+1)%d.size
		ch = max(ch, int(d.nch[k0]))
		if f != 0 {
			ch = max(ch, int(d.nch[k1]))
		}
		for c := 0; c < len(d.buf) && c < len(o); c++ {
			o[c][i] = d.buf[c][k0]*(1-f) + d.buf[c][k1]*f
		}
	}
	out[0] = o[:min(ch, len(o))]
}

func (d *delay) EarlyOut(n *Node, out []Bus, t int64) {
	// (in a cycle: at least a quantum's delay)
	n.Params["delayTime"].render(n.g.pass, t)
	d.read(n, out, Quantum)
}

func (d *delay) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	d.ensure(len(x))
	if d.nch == nil {
		d.nch = make([]uint8, d.size)
	}
	// Write first, so a delay under a quantum reads what's just come.
	for i := range Quantum {
		j := (d.w + i) % d.size
		d.nch[j] = uint8(len(x))
		for c := range d.buf {
			if c < len(x) {
				d.buf[c][j] = x[c][i]
			} else {
				d.buf[c][j] = 0
			}
		}
	}
	if !n.early {
		d.read(n, out, 0)
	}
	d.w = (d.w + Quantum) % d.size
	if silent(x) {
		d.quiet += Quantum
	} else {
		d.quiet = 0
	}
}

func (d *delay) Done() bool { return d.quiet > d.size }

func silent(b Bus) bool {
	for _, c := range b {
		for _, v := range c {
			if v != 0 {
				return false
			}
		}
	}
	return true
}

// ---------------------------------------------- splitter and merger --

// NewSplitter makes a ChannelSplitterNode of outputs outputs.
func (g *Graph) NewSplitter(outputs int) *Node {
	return g.newNode(1, outputs, splitter{}, outputs, ModeExplicit, Discrete)
}

type splitter struct{}

func (splitter) Process(n *Node, in, out []Bus, t int64) {
	for i := range out {
		b := newBus(1)
		if i < len(in[0]) {
			copy(b[0], in[0][i])
		}
		out[i] = b
	}
}

// NewMerger makes a ChannelMergerNode of inputs inputs.
func (g *Graph) NewMerger(inputs int) *Node {
	return g.newNode(inputs, 1, merger{}, 1, ModeExplicit, Speakers)
}

type merger struct{}

func (merger) Process(n *Node, in, out []Bus, t int64) {
	b := newBus(len(in))
	for i, x := range in {
		// (each input's down-mixed to mono: its channel count's 1)
		copy(b[i], x[0])
	}
	out[0] = b
}

// ----------------------------------------------------- stereo panner --

// NewStereoPanner makes a StereoPannerNode.
func (g *Graph) NewStereoPanner() *Node {
	n := g.newNode(1, 1, stereoPanner{}, 2, ModeClampedMax, Speakers)
	n.NewParam("pan", 0, -1, 1, true)
	return n
}

type stereoPanner struct{}

func (stereoPanner) Process(n *Node, in, out []Bus, t int64) {
	p := n.Params["pan"]
	x := in[0]
	o := newBus(2)
	for i := range Quantum {
		pan := float64(p.Vals[i])
		if len(x) == 1 {
			a := (pan + 1) / 2 * math.Pi / 2
			o[0][i] = x[0][i] * float32(math.Cos(a))
			o[1][i] = x[0][i] * float32(math.Sin(a))
			continue
		}
		l, r := x[0][i], x[1][i]
		if pan <= 0 {
			a := (pan + 1) * math.Pi / 2
			gl, gr := float32(math.Cos(a)), float32(math.Sin(a))
			o[0][i] = l + r*gl
			o[1][i] = r * gr
		} else {
			a := pan * math.Pi / 2
			gl, gr := float32(math.Cos(a)), float32(math.Sin(a))
			o[0][i] = l * gl
			o[1][i] = r + l*gr
		}
	}
	out[0] = o
}

// ------------------------------------------------- an outside source --

// Feed is sound from outside the graph (a media element's, a stream's):
// Pull fills a quantum's channels at the graph's rate, or gives nil for
// none.
type Feed interface {
	Pull(frames int) [][]float32
}

// NewFeedSource makes a node whose output is f's (a MediaElement- or
// MediaStreamAudioSourceNode).
func (g *Graph) NewFeedSource(f Feed) *Node {
	return g.newNode(0, 1, &feed{f: f}, 2, ModeMax, Speakers)
}

type feed struct{ f Feed }

func (s *feed) Process(n *Node, in, out []Bus, t int64) {
	chans := s.f.Pull(Quantum)
	if len(chans) == 0 {
		out[0] = newBus(1)
		return
	}
	b := make(Bus, len(chans))
	for c := range chans {
		b[c] = make([]float32, Quantum)
		copy(b[c], chans[c])
	}
	out[0] = b
}

// Tap is a node whose input's kept for outside (a
// MediaStreamAudioDestinationNode's): Take gives what's come since.
func (g *Graph) NewTap(channels int) (*Node, *Tapped) {
	tp := &Tapped{}
	n := g.newNode(1, 0, tp, channels, ModeExplicit, Speakers)
	return n, tp
}

// Tapped holds what a tap's heard (up to a second's).
type Tapped struct {
	Chans [][]float32
	limit int
}

func (tp *Tapped) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	for len(tp.Chans) < len(x) {
		tp.Chans = append(tp.Chans, nil)
	}
	limit := int(n.g.Rate)
	for c := range x {
		tp.Chans[c] = append(tp.Chans[c], x[c]...)
		if over := len(tp.Chans[c]) - limit; over > 0 {
			tp.Chans[c] = tp.Chans[c][over:]
		}
	}
}

// Take is what the tap's heard since the last take.
func (tp *Tapped) Take() [][]float32 {
	c := tp.Chans
	tp.Chans = nil
	return c
}
