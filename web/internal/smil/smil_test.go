package smil

import (
	"fmt"
	"strings"
	"testing"
)

func TestClock(t *testing.T) {
	for s, want := range map[string]float64{"02:30:03": 9003, "02:33": 153, "3.5h": 12600, "45min": 2700, "30s": 30, "5ms": .005, "12.467": 12.467, "00:10.5": 10.5, "100:00:00": 360000, ".5s": .5} {
		if v, ok := ParseClock(s); !ok || v != want {
			t.Errorf("%q: %v %v", s, v, ok)
		}
	}
	for _, s := range []string{"", "s", "1:2", "00:60", "1:00:00:00", "5 s", "-3s", "1e3", "5m"} {
		if v, ok := ParseClock(s); ok {
			t.Errorf("%q: %v", s, v)
		}
	}
	got := fmt.Sprint(ParseConds(`1s; a.begin+2s;a\.b.end - 1s;click; x-1.repeat(2);indefinite;;q.click-1`))
	if want := `[{0   -1 1} {1 a begin -1 2} {1 a.b end -1 -1} {2  click -1 0} {2 x-1 repeatEvent 2 0} {3   -1 0} {2 q click -1 -1}]`; got != want {
		t.Error(got)
	}
}

// TestTimeline steps animations through time: what happens, and how far
// along they are.
func TestTimeline(t *testing.T) {
	mk := func(begin, end string, dur float64) *Anim {
		a := &Anim{Begin: ParseConds(begin), End: ParseConds(end), HasEnd: end != "", Dur: dur, RepeatDur: Indefinite, Max: Indefinite, Key: ""}
		return a
	}
	seek := false
	run := func(as map[string]*Anim, order string, steps ...float64) string {
		tl := &Timeline{Base: func(_ *Anim, id string) *Anim { return as[id] }}
		for _, id := range strings.Split(order, "") {
			as[id].Key = id
			tl.Add(as[id])
		}
		var out []string
		for _, s := range steps {
			go2 := tl.Step
			if s < tl.Now || seek {
				go2 = tl.Seek
			}
			for _, e := range go2(s) {
				out = append(out, fmt.Sprintf("%s%s%g", e.Anim.Key, map[string]string{"beginEvent": "+", "endEvent": "-", "repeatEvent": "*"}[e.Name], e.T))
			}
			for _, id := range strings.Split(order, "") {
				if st := as[id].At(tl.Now); st.On {
					out = append(out, fmt.Sprintf("%s=%.2g/%g", id, st.Pos, st.Iter))
				}
			}
		}
		return strings.Join(out, " ")
	}
	rep := mk("1s", "", 2)
	rep.Count, rep.Freeze = 2.5, true
	never := mk("0s;3s", "", 1)
	never.Restart = Never
	for i, c := range []struct {
		as    map[string]*Anim
		order string
		steps []float64
		want  string
	}{
		{map[string]*Anim{"a": mk("1s", "", 4)}, "a", []float64{0, 1, 3, 5, 2}, "a+1 a=0/0 a=0.5/0 a-5 a+1 a=0.25/0"},
		{map[string]*Anim{"a": rep}, "a", []float64{2, 4, 10}, "a+1 a=0.5/0 a*4 a=0.5/1 a-6 a=0.5/2"},
		{map[string]*Anim{"a": mk("0s", "", 2), "b": mk("a.end+1s", "", 1)}, "ba", []float64{1, 3.5, 5}, "a+0 a=0.5/0 a-2 b+3 b=0.5/0 b-4"},
		{map[string]*Anim{"a": mk("0s;b.end", "", 1), "b": mk("a.end", "", 1)}, "ab", []float64{4.5}, "a+0 a-1 b+1 b-2 a+2 a-3 b+3 b-4 a+4 a=0.5/0"},
		{map[string]*Anim{"a": mk("0s;2s", "", 4)}, "a", []float64{1, 3}, "a+0 a=0.25/0 a-2 a+2 a=0.25/0"},
		{map[string]*Anim{"a": never}, "a", []float64{4}, "a+0 a-1"},
		{map[string]*Anim{"a": mk("0s", "3s", Indefinite)}, "a", []float64{1, 4}, "a+0 a=0/0 a-3"},
		{map[string]*Anim{"a": mk("-5s", "", 10)}, "a", []float64{0}, "a+-5 a=0.5/0"},
	} {
		if got := run(c.as, c.order, c.steps...); got != c.want {
			t.Errorf("%d: %s, want %s", i, got, c.want)
		}
	}
	// A seek tells of the difference it makes, no more.
	seek = true
	b := mk("5s;9s", "", 1)
	b.Count = 2
	if got, want := run(map[string]*Anim{"b": b}, "b", 5.5, 6.5, 8, 10, 5.5, 20), "b+5 b=0.5/0 b=0.5/1 b-8 b+9 b=0/1 b-5.5 b+5 b=0.5/0 b-20"; got != want {
		t.Errorf("seeking: %s, want %s", got, want)
	}
}

func TestValues(t *testing.T) {
	num := Vector{Parse: func(s string) []float64 {
		var v float64
		if n, _ := fmt.Sscanf(s, "%g", &v); n != 1 {
			return nil
		}
		return []float64{v}
	}, Write: func(v []float64) string { return Num(v[0]) }}
	p := func(s string) *string { return &s }
	at := State{On: true, Pos: .25}
	third := State{On: true, Pos: .5, Iter: 2}
	for i, c := range []struct {
		v    Values
		k    Kind
		s    State
		want string
	}{
		{Values{From: p("0"), To: p("100")}, num, at, "25"},
		{Values{To: p("100")}, num, at, "32.5"},
		{Values{By: p("20")}, num, at, "15"},
		{Values{From: p("50"), By: p("20"), Sum: true}, num, at, "65"},
		{Values{List: []string{"0", "10", "30"}}, num, at, "5"},
		{Values{List: []string{"0", "10", "30"}, Mode: "paced"}, num, at, "7.5"},
		{Values{List: []string{"0", "10", "30"}, Times: []float64{0, .1, 1}}, num, State{On: true, Pos: .55}, "20"},
		{Values{List: []string{"0", "10", "30"}, Times: []float64{0, .1}}, num, at, "none"},
		{Values{List: []string{"0", "10"}, Accumulate: true}, num, third, "25"},
		{Values{From: p("a"), To: p("b")}, Words{}, at, "a"},
		{Values{From: p("a"), To: p("b")}, Words{}, State{On: true, Pos: .6}, "b"},
		{Values{To: p("b")}, Words{}, at, "b"},
		{Values{From: p("0"), To: p("x")}, num, at, "none"},
		{Values{From: p("0"), To: p("100"), Mode: "spline", Splines: [][4]float64{{0, 0, 1, 1}}}, num, at, "25"},
	} {
		got, ok := c.v.At(c.k, c.s, "10")
		if !ok {
			got = "none"
		}
		if got != c.want {
			t.Errorf("%d: %s, want %s", i, got, c.want)
		}
	}
}
