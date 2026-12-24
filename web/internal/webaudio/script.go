package webaudio

// Block is a buffer of a ScriptProcessorNode's for the page's handler:
// what came in, and the time what it makes will play.
type Block struct {
	Node int
	Time float64 // seconds
	In   [][]float32
}

// scriptLag is the frames a ScriptProcessorNode may have on their way in a
// graph that plays. A page that's slower than that misses some, rather
// than its sound falling behind for good.
const scriptLag = 4800

// script is a ScriptProcessorNode: it gathers its input into blocks of
// size frames, which the page's handler makes its output of, two blocks
// later. A page that's late gets silence meanwhile, and its sound later by
// that much from then on (a device may ask for more than a block at once).
type script struct {
	outs    int // output channels
	size    int
	block   [][]float32 // what's come in
	fill    int         // frames of it
	ready   [][]float32 // each output channel's, to play
	waiting int         // blocks the page has
}

// NewScript makes a ScriptProcessorNode: its input and output channels,
// and frames to a block. Its blocks go to g.OnBlock, called with g locked;
// what the page makes of each comes back by Processed.
func (g *Graph) NewScript(in, out, size int) *Node {
	s := &script{outs: out, size: size, block: newChans(in, size), ready: newChans(out, 2*size)}
	return g.newNode(1, 1, s, in, ModeExplicit, Speakers)
}

func newChans(n, frames int) [][]float32 {
	c := make([][]float32, n)
	for i := range c {
		c[i] = make([]float32, frames)
	}
	return c
}

func (s *script) Process(n *Node, in, out []Bus, t int64) {
	b := newBus(s.outs)
	out[0] = b
	if !n.heard() {
		return
	}
	if s.outs > 0 && len(s.ready[0]) >= Quantum {
		for c := range b {
			copy(b[c], s.ready[c])
			s.ready[c] = append(s.ready[c][:0], s.ready[c][Quantum:]...)
		}
	}
	for c := range s.block {
		if c < len(in[0]) {
			copy(s.block[c][s.fill:], in[0][c])
		}
	}
	if s.fill += Quantum; s.fill < s.size {
		return
	}
	s.fill = 0
	g := n.g
	have := s.waiting * s.size
	if s.outs > 0 {
		have += len(s.ready[0])
	}
	if g.OnBlock == nil || !g.Waits && have+s.size > max(3*s.size, scriptLag+s.size) {
		return
	}
	s.waiting++
	block := s.block
	s.block = newChans(len(block), s.size)
	g.OnBlock(Block{Node: n.ID, Time: float64(t+int64(s.size)) / g.Rate, In: block})
}

// Processed gives n (a ScriptProcessorNode) what the page made of a block.
func Processed(n *Node, made [][]float32) {
	s, ok := n.Proc.(*script)
	if !ok || s.waiting == 0 {
		return
	}
	s.waiting--
	for c := range s.ready {
		at := len(s.ready[c])
		s.ready[c] = append(s.ready[c], make([]float32, s.size)...)
		if c < len(made) {
			copy(s.ready[c][at:], made[c])
		}
	}
}

// heard says whether n's output gets to the destination, or an analyser: a
// ScriptProcessorNode's page isn't asked for what doesn't.
func (n *Node) heard() bool {
	if n.heardAt == n.g.topo {
		return n.isHeard
	}
	n.heardAt, n.isHeard = n.g.topo, false
	seen := map[*Node]bool{n: true}
	stack := []*Node{n}
	for len(stack) > 0 {
		m := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, ok := m.Proc.(*Analyser); ok || m == n.g.Dest {
			n.isHeard = true
			break
		}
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
	return n.isHeard
}
