package webaudio

// What a worklet's processor made of a quantum.
const (
	WorkletOff  = iota // its last (nothing more unless there's input)
	WorkletOn          // it goes on
	WorkletWait        // it's not there yet, or late: silence
	WorkletDead        // it threw: silence from now on
)

// WorkletParam describes a param of an AudioWorkletNode's.
type WorkletParam struct {
	Name          string
	Def, Min, Max float32
	ARate         bool
}

// worklet is an AudioWorkletNode: its processor's a script's, run by run.
type worklet struct {
	outCh  []int // each output's channels (nil: one, or as the input has)
	params []*Param
	run    func(id int, frame int64, in []float32) (state int, out []float32)
	done   bool
	dead   bool
}

// NewWorklet makes an AudioWorkletNode. run has its processor's process()
// called, with g locked. It's given, each as numbers in a row: each input's
// channel count, then its channels' samples; each param's number of
// values, then those; each output's channel count. It gives the outputs'
// channels' samples.
func (g *Graph) NewWorklet(ins, outs int, outCh []int, params []WorkletParam, run func(id int, frame int64, in []float32) (int, []float32)) *Node {
	w := &worklet{outCh: outCh, run: run}
	n := g.newNode(ins, outs, w, 2, ModeMax, Speakers)
	for _, p := range params {
		w.params = append(w.params, n.NewParam(p.Name, p.Def, p.Min, p.Max, p.ARate))
	}
	return n
}

func (w *worklet) Process(n *Node, in, out []Bus, t int64) {
	size, driven := 0, false
	for i := range in {
		if !activeIn(n.inputs[i], 0) {
			in[i] = nil // (none, not silence)
		} else {
			driven = true
		}
		size += 1 + len(in[i])*Quantum
	}
	total := 0
	for i := range out {
		ch := 1
		if w.outCh != nil {
			ch = w.outCh[i]
		} else if len(in) == 1 && len(out) == 1 {
			ch = max(1, len(in[0]))
		}
		out[i] = newBus(ch)
		total += ch * Quantum
	}
	if w.dead || w.done && !driven {
		return
	}
	msg := make([]float32, 0, size+len(w.params)*(1+Quantum)+len(out))
	for _, b := range in {
		msg = append(msg, float32(len(b)))
		for _, c := range b {
			msg = append(msg, c...)
		}
	}
	for _, p := range w.params {
		v := p.Vals[:]
		if p.Const || !p.ARate {
			v = v[:1]
		}
		msg = append(append(msg, float32(len(v))), v...)
	}
	for _, b := range out {
		msg = append(msg, float32(len(b)))
	}
	state, made := w.run(n.ID, t, msg)
	switch state {
	case WorkletDead:
		w.dead = true
		return
	case WorkletWait:
		return
	}
	w.done = state == WorkletOff
	if len(made) != total {
		return
	}
	for _, b := range out {
		for _, c := range b {
			made = made[copy(c, made):]
		}
	}
}

// activeIn says whether anything's coming through conns: a source that's
// playing, not one that's over (or not begun), however far back.
func activeIn(conns []conn, depth int) bool {
	for _, c := range conns {
		if c.from.active(depth) {
			return true
		}
	}
	return false
}

func (n *Node) active(depth int) bool {
	switch p := n.Proc.(type) {
	case gain, splitter, merger, stereoPanner, *shaper:
		// (what's got no sound of its own, nor a tail)
	case interface{ playing(t int64) bool }:
		return p.playing(n.g.Frame)
	case tailer:
		if !p.Done() {
			return true
		}
	default:
		return true
	}
	if depth > 64 {
		return true // (a cycle)
	}
	for _, cs := range n.inputs {
		if activeIn(cs, depth+1) {
			return true
		}
	}
	return false
}

func (w *worklet) Done() bool { return w.done || w.dead }
