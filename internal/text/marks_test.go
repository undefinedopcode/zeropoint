package text

import (
	"testing"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
)

// An accent of its own goes in its letter's font if that has the two as
// one, else its letter goes in the accent's.
func TestRemark(t *testing.T) {
	s := New(256, nil)
	fm, err := s.fontMap("sans-serif", 400, false)
	if err != nil {
		t.Skip(err)
	}
	full := fm.ResolveFace('e')
	face := func(rs ...rune) *font.Face { // full with only these
		f := *full
		fo := *full.Font
		f.Font = &fo
		var in [][2]rune
		for _, r := range rs {
			in = append(in, [2]rune{r, r})
		}
		limit(&f, in)
		return &f
	}
	text := []rune("xe\u0301y")
	for _, c := range []struct {
		name string
		own  *font.Face
		ends []int
		fall []bool
	}{
		{"has both as one", face('x', 'e', 'y', 'é'), []int{4}, []bool{false}},
		{"hasn't", face('x', 'e', 'y'), []int{1, 3, 4}, []bool{false, true, false}},
	} {
		other := face('e', 0x301)
		in := func(a, b int, f *font.Face) shaping.Input {
			return shaping.Input{Text: text, RunStart: a, RunEnd: b, Face: f, Direction: di.DirectionLTR}
		}
		out := remark([]shaping.Input{in(0, 2, c.own), in(2, 3, other), in(3, 4, c.own)}, text)
		if len(out) != len(c.ends) {
			t.Errorf("%s: %d runs; want %d", c.name, len(out), len(c.ends))
			continue
		}
		for i, r := range out {
			if r.RunEnd != c.ends[i] || (r.Face == other) != c.fall[i] {
				t.Errorf("%s: run %d ends at %d, in the other font: %v", c.name, i, r.RunEnd, r.Face == other)
			}
		}
	}
}
