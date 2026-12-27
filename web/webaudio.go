package web

// Web Audio: the scripts' side is zscript_webaudio.js (AudioContext,
// the nodes, AudioParam, AudioBuffer); the graphs are rendered by
// web/internal/webaudio. Scripts reach the graphs through one host
// operation, audio(op, ...args) (audioOp), and hear of what happens in
// them (a source ended, an offline render done, a file decoded) through
// the hook they gave (audioNotify).

import (
	_ "embed"
	"encoding/binary"
	"math"
	"sync"

	"github.com/undefinedopcode/zeropoint/audio"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/media"
	"github.com/undefinedopcode/zeropoint/web/internal/webaudio"
)

//go:embed zscript_webaudio.js
var scriptWebAudio string

// audioCtx is a context's graph: an AudioContext's plays through the
// page's mixer, an OfflineAudioContext's renders into chans.
type audioCtx struct {
	id      int
	g       *webaudio.Graph
	out     *webaudio.Output
	offline bool
	chans   [][]float32
	waves   map[int]*webaudio.Wave
	// (an offline render: the frames it stops at, and how to go on)
	stops  []int64
	resume chan bool
	closed bool
	// (an offline render waiting for a page's audioprocess handlers: the
	// blocks they have, one done with, and what the time's ahead by)
	scripts bool
	worklet *audioWorklet // its AudioWorklet, once used
	asked   int
	made    chan struct{}
	ahead   int64
	// its MediaStreamAudioDestinationNodes' tracks, by node
	streamTracks map[int]int
}

// audioState is a page's contexts.
type audioState struct {
	ctxs  map[int]*audioCtx
	seq   int
	waves int
	taps  map[*dom.Node]*mediaTap
}

// audioErr is an error a script's call gets: a DOMException's name.
type audioErr struct{ name, msg string }

func f32s(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

func f32bytes(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

func f64sOf(b []byte) []float64 {
	f := f32s(b)
	out := make([]float64, len(f))
	for i, x := range f {
		out[i] = float64(x)
	}
	return out
}

// f64s64 is a Float64Array's bytes as numbers.
func f64s64(b []byte) []float64 {
	out := make([]float64, len(b)/8)
	for i := range out {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(b[8*i:]))
	}
	return out
}

func f64bytes(v []float64) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(float32(x)))
	}
	return b
}

// args are a host call's arguments, exported.
type audioArgs []any

func (a audioArgs) num(i int) float64 {
	if i >= len(a) {
		return 0
	}
	switch v := a[i].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	case bool:
		if v {
			return 1
		}
	}
	return 0
}
func (a audioArgs) int(i int) int { return int(a.num(i)) }
func (a audioArgs) str(i int) string {
	if i < len(a) {
		if s, ok := a[i].(string); ok {
			return s
		}
	}
	return ""
}
func (a audioArgs) bytes(i int) []byte {
	if i < len(a) {
		if b, ok := a[i].([]byte); ok {
			return b
		}
	}
	return nil
}
func (a audioArgs) bool(i int) bool { return a.num(i) != 0 }
func (a audioArgs) node(i int) *dom.Node {
	if i < len(a) {
		if n, ok := a[i].(*dom.Node); ok {
			return n
		}
	}
	return nil
}

func (e *scriptEnv) audioMixer() *audio.Mixer {
	if e.z.audioOut != nil {
		return e.z.audioOut
	}
	return silentMixer()
}

// audioOp does what a script's audio(op, ...args) asks: its result, or
// an *audioErr.
func (e *scriptEnv) audioOp(op string, a audioArgs) any {
	st := &e.audio
	if st.ctxs == nil {
		st.ctxs = map[int]*audioCtx{}
	}
	switch op {
	case "new":
		// new(rate, channels, offline, length): a context's id.
		rate := a.num(0)
		if rate == 0 {
			rate = audio.Rate
		}
		st.seq++
		c := &audioCtx{id: st.seq, g: webaudio.NewGraph(rate, max(1, a.int(1))), offline: a.bool(2), waves: map[int]*webaudio.Wave{}}
		id := c.id
		c.g.OnBlock = func(b webaudio.Block) {
			c.asked++
			data := []any{b.Time}
			for _, ch := range b.In {
				data = append(data, f32bytes(ch))
			}
			e.audioNotify(id, b.Node, "process", data)
		}
		if c.offline {
			c.g.Waits, c.made = true, make(chan struct{}, 1)
			c.chans = make([][]float32, max(1, a.int(1)))
			for i := range c.chans {
				c.chans[i] = make([]float32, a.int(3))
			}
		} else {
			c.out = webaudio.NewOutput(c.g, e.audioMixer())
			c.out.OnEvents = func(evs []webaudio.Event) {
				for _, ev := range evs {
					e.audioNotify(id, ev.Node, ev.Kind, nil)
				}
			}
		}
		st.ctxs[c.id] = c
		return []any{float64(c.id), float64(c.g.Listener.Node.ID), rate, float64(c.g.Dest.ID)}
	case "decode":
		return e.audioDecode(a.num(0), a.bytes(1))
	case "mayPlay":
		return e.z.mediaMayPlay(false)
	}
	c := st.ctxs[a.int(0)]
	if c == nil {
		return &audioErr{"InvalidStateError", "The context is closed."}
	}
	g := c.g
	switch op {
	case "streamtrack":
		// streamtrack(ctx, node): a MediaStreamAudioDestinationNode's
		// track's id
		return float64(c.streamTracks[a.int(1)])
	case "mute":
		if c.out != nil {
			c.out.Mute(a.bool(1))
		}
		return nil
	case "run":
		if c.out != nil {
			c.out.Run(a.bool(1))
		}
		return nil
	case "close":
		if c.out != nil {
			c.out.Run(false)
		}
		c.closed = true
		if c.worklet != nil {
			c.worklet.w.terminate()
		}
		if c.resume != nil {
			close(c.resume)
			c.resume = nil
		}
		delete(st.ctxs, c.id)
		return nil
	case "addModule":
		// addModule(ctx, request, url, credentials): "module" comes when
		// it's done
		e.workletOf(c).addModule(a.int(1), a.str(2), a.bool(3))
		return nil
	case "worklet":
		// worklet(ctx): its worker's id
		return float64(e.workletOf(c).w.id)
	case "render":
		e.audioRender(c, a[1:])
		return nil
	case "resumeRender":
		if c.resume != nil {
			c.resume <- true
		}
		return nil
	case "wave":
		// wave(ctx, real, imag, normalize) / wave(ctx, type): a wave's id.
		st.waves++
		if t := a.str(1); t != "" {
			c.waves[st.waves] = webaudio.BuiltinWave(t)
		} else {
			c.waves[st.waves] = &webaudio.Wave{Real: f64sOf(a.bytes(1)), Imag: f64sOf(a.bytes(2)), Normalize: a.bool(3)}
		}
		return float64(st.waves)
	}
	g.Mu.Lock()
	defer g.Mu.Unlock()
	switch op {
	case "time":
		return float64(g.Frame-c.ahead) / g.Rate
	case "processed":
		// processed(ctx, node, channels...): what an audioprocess handler
		// made
		if n := g.Node(a.int(1)); n != nil {
			made := make([][]float32, 0, len(a))
			for i := 2; i < len(a); i++ {
				made = append(made, f32s(a.bytes(i)))
			}
			webaudio.Processed(n, made)
		}
		if c.asked--; c.asked == 0 && c.made != nil {
			select {
			case c.made <- struct{}{}:
			default:
			}
		}
		return nil
	case "create":
		return e.audioCreate(c, a.str(1), a[2:])
	}
	n := g.Node(a.int(1))
	if n == nil {
		return &audioErr{"InvalidStateError", "No such node."}
	}
	switch op {
	case "connect":
		to := g.Node(a.int(3))
		if to == nil {
			return &audioErr{"InvalidAccessError", "No such node."}
		}
		if p := a.str(5); p != "" {
			n.ConnectParam(a.int(2), to.Params[p])
		} else {
			n.Connect(a.int(2), to, a.int(4))
		}
	case "disconnect":
		// disconnect(ctx, node, out, to, in, param): whether there was one.
		var to *webaudio.Node
		var p *webaudio.Param
		if id := a.int(3); id != 0 {
			to = g.Node(id)
			if to == nil {
				return false
			}
			if name := a.str(5); name != "" {
				p, to = to.Params[name], nil
			}
		}
		return n.Disconnect(a.int(2), to, p, a.int(4))
	case "channels":
		n.ChannelCount, n.Mode, n.Interp = a.int(2), a.int(3), a.int(4)
	case "release":
		n.Release()
	case "start":
		if s, ok := n.Proc.(webaudio.Scheduled); ok {
			if len(a) > 3 {
				webaudio.StartBuffer(n, a.num(2), a.num(3), a.num(4))
			} else {
				s.Start(a.num(2))
			}
		}
	case "stop":
		if s, ok := n.Proc.(webaudio.Scheduled); ok {
			s.Stop(a.num(2))
		}
	case "param":
		return audioParamOp(n.Params[a.str(2)], a.str(3), a[4:])
	case "setWave":
		if w := c.waves[a.int(2)]; w != nil {
			webaudio.SetWave(n, w)
		}
	case "buffer":
		webaudio.SetBuffer(n, audioBuffer(a[2:]))
	case "loop":
		webaudio.SetLoop(n, a.bool(2), a.num(3), a.num(4))
	case "biquadType":
		webaudio.SetBiquadType(n, a.str(2))
	case "response":
		freqs := f64sOf(a.bytes(2))
		var mag, ph []float64
		if a.str(3) == "iir" {
			mag, ph = webaudio.IIRResponse(n, freqs)
		} else {
			mag, ph = webaudio.BiquadResponse(n, freqs)
		}
		return []any{f64bytes(mag), f64bytes(ph)}
	case "curve":
		var curve []float32
		if b := a.bytes(2); b != nil {
			curve = f32s(b)
		}
		webaudio.SetCurve(n, curve, a.str(3))
	case "response-buffer":
		webaudio.SetResponse(n, audioBuffer(a[3:]), a.bool(2))
	case "analyser":
		an := webaudio.AnalyserOf(n)
		an.FFTSize, an.MinDB, an.MaxDB, an.Smoothing = a.int(2), a.num(3), a.num(4), a.num(5)
	case "analyse":
		an := webaudio.AnalyserOf(n)
		if a.str(2) == "time" {
			return f32bytes(an.TimeDomain(a.int(3)))
		}
		return f64bytes(an.Spectrum(g.Frame))
	case "reduction":
		return float64(webaudio.Reduction(n))
	case "panner":
		p := webaudio.PannerOf(n)
		p.Model, p.Distance = a.str(2), a.str(3)
		p.Ref, p.MaxD, p.Rolloff = a.num(4), a.num(5), a.num(6)
		p.Inner, p.Outer, p.OuterGain = a.num(7), a.num(8), a.num(9)
	}
	return nil
}

// audioBuffer is an AudioBuffer's contents from a call's arguments:
// rate, then each channel's samples.
func audioBuffer(a audioArgs) *webaudio.Buffer {
	if len(a) < 2 {
		return nil
	}
	b := &webaudio.Buffer{Rate: a.num(0)}
	for i := 1; i < len(a); i++ {
		b.Chans = append(b.Chans, f32s(a.bytes(i)))
	}
	return b
}

func (e *scriptEnv) audioCreate(c *audioCtx, kind string, a audioArgs) any {
	g := c.g
	var n *webaudio.Node
	switch kind {
	case "gain":
		n = g.NewGain()
	case "delay":
		n = g.NewDelay(a.num(0))
	case "constant":
		n = g.NewConstantSource()
	case "oscillator":
		n = g.NewOscillator()
	case "buffersource":
		n = g.NewBufferSource()
	case "biquad":
		n = g.NewBiquad()
	case "iir":
		n = g.NewIIR(f64s64(a.bytes(0)), f64s64(a.bytes(1)))
	case "waveshaper":
		n = g.NewWaveShaper()
	case "splitter":
		n = g.NewSplitter(a.int(0))
	case "merger":
		n = g.NewMerger(a.int(0))
	case "stereopanner":
		n = g.NewStereoPanner()
	case "panner":
		n = g.NewPanner()
	case "analyser":
		n = g.NewAnalyser()
	case "convolver":
		n = g.NewConvolver()
	case "script":
		// script(input channels, output channels, frames)
		n = g.NewScript(a.int(0), a.int(1), a.int(2))
		c.scripts = true
	case "worklet":
		// worklet(inputs, outputs, their channels or null, params: name,
		// default, min, max, a-rate each)
		var chans []int
		if l, ok := a[2].([]any); ok {
			for i := range l {
				chans = append(chans, audioArgs(l).int(i))
			}
		}
		var ps []webaudio.WorkletParam
		l, _ := a[3].([]any)
		for p := audioArgs(l); len(p) >= 5; p = p[5:] {
			ps = append(ps, webaudio.WorkletParam{Name: p.str(0), Def: float32(p.num(1)), Min: float32(p.num(2)), Max: float32(p.num(3)), ARate: p.bool(4)})
		}
		n = g.NewWorklet(a.int(0), a.int(1), chans, ps, e.workletOf(c).run)
	case "compressor":
		n = g.NewCompressor()
	case "mediaelement":
		el := a.node(0)
		if el == nil {
			return &audioErr{"InvalidStateError", "Not a media element."}
		}
		if e.audio.taps == nil {
			e.audio.taps = map[*dom.Node]*mediaTap{}
		}
		tap := &mediaTap{}
		e.audio.taps[el] = tap
		if m := e.mediaUIs[el]; m != nil {
			if p := e.media[m.id]; p != nil {
				p.setTap(tap)
			}
		}
		n = g.NewFeedSource(tap)
	case "streamdest":
		var tp *webaudio.Tapped
		n, tp = g.NewTap(2)
		if c.streamTracks == nil {
			c.streamTracks = map[int]int{}
		}
		c.streamTracks[n.ID] = e.graphTrack(g, tp).id
	case "streamsource":
		t := e.track(a.int(0))
		if t == nil {
			return &audioErr{"InvalidStateError", "The track has ended."}
		}
		n = g.NewFeedSource(&trackFeed{t: t, rate: g.Rate, pos: -1})
	default:
		return &audioErr{"NotSupportedError", "Not supported: " + kind}
	}
	return float64(n.ID)
}

// audioParamOp does a param's op: its value (get), or an *audioErr.
func audioParamOp(p *webaudio.Param, op string, a audioArgs) any {
	if p == nil {
		return &audioErr{"InvalidStateError", "No such param."}
	}
	var err error
	switch op {
	case "get":
		return float64(p.Current())
	case "set":
		err = p.SetValue(float32(a.num(0)))
	case "setAt":
		err = p.SetValueAtTime(float64(float32(a.num(0))), a.num(1))
	case "linear":
		err = p.LinearRampToValueAtTime(float64(float32(a.num(0))), a.num(1))
	case "exp":
		err = p.ExponentialRampToValueAtTime(float64(float32(a.num(0))), a.num(1))
	case "target":
		err = p.SetTargetAtTime(float64(float32(a.num(0))), a.num(1), a.num(2))
	case "curve":
		err = p.SetValueCurveAtTime(f32s(a.bytes(0)), a.num(1), a.num(2))
	case "cancel":
		p.CancelScheduledValues(a.num(0))
	case "hold":
		p.CancelAndHoldAtTime(a.num(0))
	case "rate":
		p.ARate = a.bool(0)
	}
	if err != nil {
		return &audioErr{"NotSupportedError", "Failed to execute on 'AudioParam': " + err.Error()}
	}
	return nil
}

// audioRender renders an offline context (on a goroutine of its own),
// stopping at the frames scripts asked to suspend at (each told:
// "suspended"), to the end ("complete", with its channels).
func (e *scriptEnv) audioRender(c *audioCtx, stops audioArgs) {
	c.g.Mu.Lock()
	for i := range stops {
		c.stops = append(c.stops, int64(stops.num(i)))
	}
	rendering := c.resume != nil
	c.g.Mu.Unlock()
	if rendering {
		return // (a stop added as it renders)
	}
	c.resume = make(chan bool)
	resume := c.resume
	go func() {
		g := c.g
		length := int64(len(c.chans[0]))
		for {
			for {
				g.Mu.Lock()
				stop := length
				for _, s := range c.stops {
					if s >= g.Frame && s < stop {
						stop = s
					}
				}
				g.Mu.Unlock()
				if g.Frame >= stop {
					break
				}
				g.Mu.Lock()
				// (a while at a time, so scripts' calls get in)
				some := int64(8 * webaudio.Quantum)
				if c.scripts {
					some = webaudio.Quantum
				}
				g.RenderOffline(c.chans, min(stop, g.Frame+some))
				evs := g.TakeEvents()
				if c.asked > 0 {
					// (as if within the quantum)
					c.ahead = webaudio.Quantum
					g.Mu.Unlock()
					select {
					case <-c.made:
					case <-e.ctx.Done():
						return
					}
					g.Mu.Lock()
					c.ahead = 0
				}
				g.Mu.Unlock()
				for _, ev := range evs {
					e.audioNotify(c.id, ev.Node, ev.Kind, nil)
				}
			}
			if g.Frame >= length {
				data := make([]any, len(c.chans))
				for i, ch := range c.chans {
					data[i] = f32bytes(ch)
				}
				e.audioNotify(c.id, 0, "complete", data)
				return
			}
			// Suspended: told, then it waits to go on.
			g.Mu.Lock()
			at := g.Frame
			c.stops = without64(c.stops, at)
			g.Mu.Unlock()
			e.audioNotify(c.id, 0, "suspended", float64(at))
			if _, ok := <-resume; !ok {
				return
			}
		}
	}()
}

func without64(xs []int64, x int64) []int64 {
	var out []int64
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// audioDecode decodes an audio file (on a goroutine of its own), its
// samples resampled to rate: a request's id; the result comes as
// "decoded" (rate, then each channel's samples) or "decodeError".
func (e *scriptEnv) audioDecode(rate float64, data []byte) any {
	e.audio.seq++
	id := e.audio.seq
	go func() {
		s, err := media.Open(media.BufferOf(data))
		if err != nil {
			e.audioNotify(0, id, "decodeError", nil)
			return
		}
		ch := s.Channels()
		var all []float32
		buf := make([]float32, 4096*ch)
		for {
			n, err := s.Read(buf)
			all = append(all, buf[:n]...)
			if err != nil || n == 0 {
				break
			}
		}
		if len(all) == 0 || ch == 0 {
			e.audioNotify(0, id, "decodeError", nil)
			return
		}
		frames := len(all) / ch
		chans := make([][]float32, ch)
		for c := range chans {
			chans[c] = make([]float32, frames)
			for i := range frames {
				chans[c][i] = all[i*ch+c]
			}
		}
		if src := float64(s.Rate()); rate > 0 && src != rate {
			for c := range chans {
				chans[c] = resample(chans[c], src, rate)
			}
		}
		out := []any{rate}
		for _, c := range chans {
			out = append(out, f32bytes(c))
		}
		e.audioNotify(0, id, "decoded", out)
	}()
	return float64(id)
}

// resample resamples x from rate from to rate to (windowed sinc, so a
// file's sound keeps its highs and gets no aliasing).
func resample(x []float32, from, to float64) []float32 {
	n := int(math.Ceil(float64(len(x)) * to / from))
	out := make([]float32, n)
	ratio := to / from
	cutoff := math.Min(1, ratio)
	const taps = 16
	for i := range out {
		t := float64(i) / ratio
		k0 := int(math.Floor(t))
		sum, wsum := 0.0, 0.0
		for k := k0 - taps + 1; k <= k0+taps; k++ {
			if k < 0 || k >= len(x) {
				continue
			}
			d := t - float64(k)
			arg := math.Pi * d * cutoff
			s := 1.0
			if arg != 0 {
				s = math.Sin(arg) / arg
			}
			w := 0.5 + 0.5*math.Cos(math.Pi*d/taps)
			sum += float64(x[k]) * s * w * cutoff
			wsum += s * w * cutoff
		}
		if wsum != 0 {
			sum /= wsum // (unity gain)
		}
		out[i] = float32(sum)
	}
	return out
}

// dropAudio stops a page's contexts (its document's gone).
func (e *scriptEnv) dropAudio() {
	for _, c := range e.audio.ctxs {
		if c.out != nil {
			c.out.Run(false)
		}
		if c.resume != nil {
			close(c.resume)
			c.resume = nil
		}
		if c.worklet != nil {
			c.worklet.w.terminate()
		}
	}
	e.audio = audioState{}
}

// mediaTap is a media element's sound, taken for a graph (a
// MediaElementAudioSourceNode's) instead of the speakers: its player
// writes what it'd have played, the graph pulls it.
type mediaTap struct {
	mu   sync.Mutex
	l, r []float32
}

func (t *mediaTap) write(stereo []float32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := 0; i+1 < len(stereo); i += 2 {
		t.l = append(t.l, stereo[i])
		t.r = append(t.r, stereo[i+1])
	}
	// (no more than a second's kept)
	if over := len(t.l) - audio.Rate; over > 0 {
		t.l, t.r = t.l[over:], t.r[over:]
	}
}

// Pull is the next frames it's heard (silence where it's none).
func (t *mediaTap) Pull(frames int) [][]float32 {
	t.mu.Lock()
	defer t.mu.Unlock()
	l, r := make([]float32, frames), make([]float32, frames)
	n := copy(l, t.l)
	copy(r, t.r)
	t.l, t.r = t.l[n:], t.r[n:]
	return [][]float32{l, r}
}
