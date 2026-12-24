package webaudio

import "testing"

// A graph that plays gives its page blocks, plays what it makes of them
// two blocks later (more if it's late), and leaves some out rather than
// fall ever further behind a page that's stopped answering.
func TestScriptLate(t *testing.T) {
	g := NewGraph(48000, 1)
	n := g.NewScript(0, 1, 256)
	n.Connect(0, g.Dest, 0)
	var asked []Block
	g.OnBlock = func(b Block) { asked = append(asked, b) }
	made := float32(0)
	answer := func() {
		for range asked {
			made++
			out := make([]float32, 256)
			for i := range out {
				out[i] = made
			}
			Processed(n, [][]float32{out})
		}
		asked = nil
	}
	play := func(quanta int, page bool) (heard []float32) {
		for range quanta {
			heard = append(heard, g.RenderQuantum()[0][0])
			if page {
				answer()
			}
		}
		return heard
	}
	got := play(8, true)
	for i, want := range []float32{0, 0, 0, 0, 1, 1, 2, 2} {
		if got[i] != want {
			t.Fatalf("heard %v", got)
		}
	}
	// It stops for ten seconds: it's asked for no more than the lag.
	play(3750, false)
	if len(asked)*256 > scriptLag+256 || len(asked) < 3 {
		t.Errorf("%d blocks waiting", len(asked))
	}
	// Then goes on: every block it makes is played, in order.
	last := float32(0)
	silent := 0
	for i, v := range play(400, true) {
		if v == 0 {
			silent++
		} else if v != last && v != last+1 && last != 0 {
			t.Fatalf("quantum %d: %v after %v", i, v, last)
		} else {
			last = v
		}
	}
	if silent > 2 || len(n.Proc.(*script).ready[0]) > scriptLag+3*256 {
		t.Errorf("%d silent quanta, %d frames behind", silent, len(n.Proc.(*script).ready[0]))
	}
}
