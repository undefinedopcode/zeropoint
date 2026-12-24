// Package webaudio renders Web Audio graphs: nodes connected output to
// input (and to AudioParams), rendered 128 frames at a time, as the Web
// Audio API has it (https://webaudio.github.io/web-audio-api/). A Graph
// is one context's: an AudioContext's plays through an audio.Mixer, an
// OfflineAudioContext's renders as fast as it can into buffers.
package webaudio

import (
	"math"
	"sort"
	"sync"
)

// Quantum is the frames rendered at once (a render quantum).
const Quantum = 128

// Bus is a node's input or output for a quantum: a slice of channels,
// Quantum samples each.
type Bus [][]float32

func newBus(channels int) Bus {
	b := make(Bus, channels)
	for i := range b {
		b[i] = make([]float32, Quantum)
	}
	return b
}

// Channel count modes and interpretations.
const (
	ModeMax = iota
	ModeClampedMax
	ModeExplicit
)
const (
	Speakers = iota
	Discrete
)

// Event is what a graph tells its script side: a node's source ended
// (Kind "ended"), and the like.
type Event struct {
	Node int
	Kind string
}

// Graph is a context's nodes.
type Graph struct {
	Mu    sync.Mutex
	Rate  float64
	Frame int64 // frames rendered so far

	nodes    map[int]*Node
	order    []*Node // (by id: each quantum processes them all)
	nextID   int
	Dest     *Node
	Listener *Listener
	pass     int64
	events   []Event

	OnBlock func(Block) // (a ScriptProcessorNode's, for its page)
	Waits   bool        // it waits for what pages make of them (offline)

	topo     int     // (bumped as connections and nodes change)
	cyclesAt int     // (the topo cycles is of)
	cycles   []*Node // the delays in cycles
}

// NewGraph makes a graph at rate frames a second, its destination with
// channels channels (maxChannels at most).
func NewGraph(rate float64, channels int) *Graph {
	g := &Graph{Rate: rate, nodes: map[int]*Node{}, cyclesAt: -1}
	g.Listener = newListener(g)
	g.Dest = g.newNode(1, 1, &destination{}, channels, ModeExplicit, Speakers)
	return g
}

// Node is one of a graph's nodes.
type Node struct {
	ID           int
	g            *Graph
	NumIn        int
	NumOut       int
	ChannelCount int
	Mode         int
	Interp       int
	Proc         Processor
	Params       map[string]*Param

	inputs   [][]conn // each input's connections
	outs     []conn   // where its outputs go (input or param)
	released bool     // the script side's done with it

	heardAt int  // (the topo isHeard is of)
	isHeard bool // its output gets to the destination

	pass  int64
	busy  bool
	early bool // (a delay's output, taken before its input: in a cycle)
	muted bool // (in a cycle with no delay)
	out   []Bus
	ins   []Bus
}

type conn struct {
	from  *Node
	out   int
	to    *Node
	in    int    // its input, or -1 for a param
	param *Param // (in == -1)
}

// Processor is what a kind of node does with a quantum.
type Processor interface {
	// Process fills n's outputs from its inputs (each mixed to its
	// computed channel count) at frame t, its params' values computed.
	// out has NumOut buses for it to set.
	Process(n *Node, in []Bus, out []Bus, t int64)
}

// Early is a processor that can give its output before its input's
// rendered (a delay, in a cycle).
type Early interface {
	EarlyOut(n *Node, out []Bus, t int64)
}

// tailer is a processor whose output is silent from now on (and its
// node can go when the script side's done with it).
type tailer interface{ Done() bool }

func (g *Graph) newNode(in, out int, p Processor, cc, mode, interp int) *Node {
	g.topo++
	g.nextID++
	n := &Node{ID: g.nextID, g: g, NumIn: in, NumOut: out, ChannelCount: cc, Mode: mode, Interp: interp, Proc: p,
		Params: map[string]*Param{}, inputs: make([][]conn, in)}
	g.nodes[n.ID] = n
	g.order = append(g.order, n)
	return n
}

// Node is the node with id, or nil.
func (g *Graph) Node(id int) *Node { return g.nodes[id] }

// Connect connects n's output to m's input.
func (n *Node) Connect(out int, m *Node, in int) {
	n.g.topo++
	for _, c := range m.inputs[in] {
		if c.from == n && c.out == out {
			return
		}
	}
	c := conn{from: n, out: out, to: m, in: in}
	m.inputs[in] = append(m.inputs[in], c)
	n.outs = append(n.outs, c)
}

// ConnectParam connects n's output to param p.
func (n *Node) ConnectParam(out int, p *Param) {
	n.g.topo++
	for _, c := range p.inputs {
		if c.from == n && c.out == out {
			return
		}
	}
	c := conn{from: n, out: out, in: -1, param: p, to: p.owner}
	p.inputs = append(p.inputs, c)
	n.outs = append(n.outs, c)
}

// Disconnect takes away n's connections that match: out -1 any output,
// to nil any node or param, in -1 any input.
func (n *Node) Disconnect(out int, to *Node, param *Param, in int) (found bool) {
	n.g.topo++
	var keep []conn
	for _, c := range n.outs {
		match := (out < 0 || c.out == out) && (to == nil && param == nil ||
			to != nil && c.param == nil && c.to == to && (in < 0 || c.in == in) ||
			param != nil && c.param == param)
		if !match {
			keep = append(keep, c)
			continue
		}
		found = true
		if c.param != nil {
			c.param.inputs = without(c.param.inputs, c)
		} else {
			c.to.inputs[c.in] = without(c.to.inputs[c.in], c)
		}
	}
	n.outs = keep
	return found
}

// Connected says whether n's output goes to (to's input in, or param).
func (n *Node) Connected(out int, to *Node, param *Param, in int) bool {
	for _, c := range n.outs {
		if (out < 0 || c.out == out) && (param != nil && c.param == param || to != nil && c.param == nil && c.to == to && (in < 0 || c.in == in)) {
			return true
		}
	}
	return false
}

func without(cs []conn, x conn) []conn {
	out := cs[:0]
	for _, c := range cs {
		if c.from != x.from || c.out != x.out {
			out = append(out, c)
		}
	}
	return out
}

// Release says the script side's done with n: it goes once nothing's
// connected to it and it makes no more sound.
func (n *Node) Release() { n.released = true }

// Graph is n's graph.
func (n *Node) Graph() *Graph { return n.g }

// emit queues an event for the script side.
func (g *Graph) emit(n *Node, kind string) { g.events = append(g.events, Event{n.ID, kind}) }

// TakeEvents is the events since the last take.
func (g *Graph) TakeEvents() []Event {
	ev := g.events
	g.events = nil
	return ev
}

// RenderQuantum renders the next quantum: what the destination plays.
func (g *Graph) RenderQuantum() Bus {
	g.pass++
	t := g.Frame
	// A delay in a cycle is two halves: what it gives, read first (from
	// what it's had, a quantum back at least), and what it takes, written
	// last.
	ds := g.cycleDelays()
	for _, d := range ds {
		d.ensureOut()
		d.Proc.(Early).EarlyOut(d, d.out, t)
		d.early = true
	}
	out := g.Dest.pull(g.pass, t)[0]
	// Every node's processed each quantum, connected to the destination or
	// not (an analyser's, a source's that ends).
	for _, n := range g.order {
		if n.pass != g.pass {
			n.pull(g.pass, t)
		}
	}
	for _, d := range ds {
		d.process(g.pass, t)
	}
	g.Frame += Quantum
	g.collect()
	return out
}

// collect lets go of nodes the script side's done with that make no
// sound and have nothing connected to them (every 64 quanta).
func (g *Graph) collect() {
	if g.pass%64 != 0 {
		return
	}
	var keep []*Node
	for _, n := range g.order {
		gone := n.released && n != g.Dest
		if gone {
			for _, cs := range n.inputs {
				if len(cs) > 0 {
					gone = false
				}
			}
			for _, p := range n.Params {
				if len(p.inputs) > 0 {
					gone = false
				}
			}
			if t, ok := n.Proc.(tailer); ok && !t.Done() {
				gone = false
			} else if !ok && len(n.outs) > 0 {
				gone = false
			}
		}
		if gone {
			n.Disconnect(-1, nil, nil, -1)
			delete(g.nodes, n.ID)
			g.topo++
			continue
		}
		keep = append(keep, n)
	}
	g.order = keep
}

// cycleDelays is the delays in cycles (worked out again when the
// connections have changed).
func (g *Graph) cycleDelays() []*Node {
	if g.cyclesAt == g.topo {
		return g.cycles
	}
	g.cyclesAt, g.cycles = g.topo, nil
	for _, n := range g.order {
		if _, ok := n.Proc.(Early); !ok {
			continue
		}
		// (does what it feeds come back to it?)
		seen := map[*Node]bool{}
		stack := []*Node{n}
		for len(stack) > 0 && !seen[n] {
			m := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, c := range m.outs {
				to := c.to
				if to == nil && c.param != nil {
					to = c.param.owner
				}
				if to != nil && !seen[to] {
					seen[to] = true
					stack = append(stack, to)
				}
			}
		}
		if seen[n] {
			g.cycles = append(g.cycles, n)
		}
	}
	g.muteCycles()
	return g.cycles
}

// muteCycles mutes the nodes of cycles with no delay in them: the strongly
// connected parts of the graph with what delays give left out.
func (g *Graph) muteCycles() {
	index := map[*Node]int{}
	low := map[*Node]int{}
	on := map[*Node]bool{}
	var stack []*Node
	next := 0
	edges := func(n *Node) []*Node {
		if _, ok := n.Proc.(Early); ok {
			return nil
		}
		var to []*Node
		for _, c := range n.outs {
			m := c.to
			if m == nil && c.param != nil {
				m = c.param.owner
			}
			if m != nil {
				to = append(to, m)
			}
		}
		return to
	}
	var visit func(n *Node)
	visit = func(n *Node) {
		index[n], low[n] = next, next
		next++
		stack = append(stack, n)
		on[n] = true
		self := false
		for _, m := range edges(n) {
			if m == n {
				self = true
			}
			if _, ok := index[m]; !ok {
				visit(m)
				low[n] = min(low[n], low[m])
			} else if on[m] {
				low[n] = min(low[n], index[m])
			}
		}
		if low[n] != index[n] {
			return
		}
		var part []*Node
		for {
			m := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			on[m] = false
			part = append(part, m)
			if m == n {
				break
			}
		}
		for _, m := range part {
			m.muted = len(part) > 1 || self
		}
	}
	for _, n := range g.order {
		if _, ok := index[n]; !ok {
			visit(n)
		}
	}
}

// pull renders n for this pass (once), and gives its outputs.
func (n *Node) pull(pass, t int64) []Bus {
	if n.pass == pass || n.early && !n.busy {
		// (a delay in a cycle: its output's given before its input's
		// taken)
		return n.out
	}
	if n.busy {
		// A cycle: a delay gives what it has; anything else is silent.
		if e, ok := n.Proc.(Early); ok {
			n.ensureOut()
			e.EarlyOut(n, n.out, t)
			n.early = true
			return n.out
		}
		return nil
	}
	n.process(pass, t)
	return n.out
}

// process renders n's inputs and params, then n.
func (n *Node) process(pass, t int64) {
	n.busy = true
	if len(n.ins) != n.NumIn {
		n.ins = make([]Bus, n.NumIn)
	}
	for i := range n.NumIn {
		n.ins[i] = n.mixInput(i, pass, t)
	}
	for _, p := range n.paramList() {
		p.render(pass, t)
	}
	n.ensureOut()
	n.Proc.Process(n, n.ins, n.out, t)
	if n.muted {
		for i := range n.out {
			n.out[i] = newBus(1)
		}
	}
	n.early = false
	n.busy = false
	n.pass = pass
}

func (n *Node) ensureOut() {
	if len(n.out) != n.NumOut {
		n.out = make([]Bus, n.NumOut)
	}
}

// paramList is n's params in a fixed order.
func (n *Node) paramList() []*Param {
	if len(n.Params) == 0 {
		return nil
	}
	ps := make([]*Param, 0, len(n.Params))
	for _, p := range n.Params {
		ps = append(ps, p)
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return ps
}

// ComputedChannels is the channels input i mixes its connections to,
// given theirs.
func (n *Node) computedChannels(max int) int {
	switch n.Mode {
	case ModeClampedMax:
		return min(max, n.ChannelCount)
	case ModeExplicit:
		return n.ChannelCount
	}
	return max
}

// mixInput sums input i's connections, each up- or down-mixed to its
// computed channel count (silent mono with none).
func (n *Node) mixInput(i int, pass, t int64) Bus {
	cs := n.inputs[i]
	outs := make([]Bus, 0, len(cs))
	most := 0
	for _, c := range cs {
		o := c.from.pull(pass, t)
		if o == nil || c.out >= len(o) || o[c.out] == nil {
			continue
		}
		outs = append(outs, o[c.out])
		most = max(most, len(o[c.out]))
	}
	if len(outs) == 0 {
		if n.Mode == ModeExplicit {
			return newBus(n.ChannelCount)
		}
		return newBus(1)
	}
	b := newBus(n.computedChannels(most))
	for _, o := range outs {
		MixInto(b, o, n.Interp)
	}
	return b
}

// MixInto adds src into dst, up- or down-mixed to dst's channels.
func MixInto(dst, src Bus, interp int) {
	nd, ns := len(dst), len(src)
	add := func(d, s []float32, k float32) {
		for i := range d {
			d[i] += s[i] * k
		}
	}
	if nd == ns {
		for c := range dst {
			add(dst[c], src[c], 1)
		}
		return
	}
	speakers := interp == Speakers && (nd == 1 || nd == 2 || nd == 4 || nd == 6) && (ns == 1 || ns == 2 || ns == 4 || ns == 6)
	if !speakers {
		for c := 0; c < min(nd, ns); c++ {
			add(dst[c], src[c], 1)
		}
		return
	}
	const h = float32(math.Sqrt2 / 2)
	switch {
	case ns == 1 && nd == 2:
		add(dst[0], src[0], 1)
		add(dst[1], src[0], 1)
	case ns == 1 && nd == 4:
		add(dst[0], src[0], 1)
		add(dst[1], src[0], 1)
	case ns == 1 && nd == 6:
		add(dst[2], src[0], 1)
	case ns == 2 && (nd == 4 || nd == 6):
		add(dst[0], src[0], 1)
		add(dst[1], src[1], 1)
	case ns == 4 && nd == 6:
		add(dst[0], src[0], 1)
		add(dst[1], src[1], 1)
		add(dst[4], src[2], 1)
		add(dst[5], src[3], 1)
	case nd == 1 && ns == 2:
		add(dst[0], src[0], 0.5)
		add(dst[0], src[1], 0.5)
	case nd == 1 && ns == 4:
		for c := range 4 {
			add(dst[0], src[c], 0.25)
		}
	case nd == 1 && ns == 6:
		add(dst[0], src[0], h)
		add(dst[0], src[1], h)
		add(dst[0], src[2], 1)
		add(dst[0], src[4], 0.5)
		add(dst[0], src[5], 0.5)
	case nd == 2 && ns == 4:
		add(dst[0], src[0], 0.5)
		add(dst[0], src[2], 0.5)
		add(dst[1], src[1], 0.5)
		add(dst[1], src[3], 0.5)
	case nd == 2 && ns == 6:
		add(dst[0], src[0], 1)
		add(dst[0], src[2], h)
		add(dst[0], src[4], h)
		add(dst[1], src[1], 1)
		add(dst[1], src[2], h)
		add(dst[1], src[5], h)
	case nd == 4 && ns == 6:
		add(dst[0], src[0], 1)
		add(dst[0], src[2], h)
		add(dst[1], src[1], 1)
		add(dst[1], src[2], h)
		add(dst[2], src[4], 1)
		add(dst[3], src[5], 1)
	}
}

// destination passes its input on (the graph's output).
type destination struct{}

func (destination) Process(n *Node, in, out []Bus, t int64) { out[0] = in[0] }

// NewParam adds a param to n.
func (n *Node) NewParam(name string, def, lo, hi float32, aRate bool) *Param {
	p := &Param{Name: name, owner: n, g: n.g, Default: def, Min: lo, Max: hi, ARate: aRate, intrinsic: def, current: def}
	n.Params[name] = p
	return p
}
