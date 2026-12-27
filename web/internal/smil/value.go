package smil

import (
	"math"
	"strconv"
	"strings"
)

// Values is what an animation goes through: its values attribute, or its
// from, to and by.
type Values struct {
	List         []string
	From, To, By *string
	Mode         string // calcMode: "linear", "discrete", "paced", "spline"
	Times        []float64
	Splines      [][4]float64
	Points       []float64 // keyPoints
	Sum          bool      // additive="sum"
	Accumulate   bool
}

// A Kind works with one kind of value, in its written form.
type Kind interface {
	// Mix is a value t of the way from a to b, and Add a plus n times b;
	// false if they can't be.
	Mix(a, b string, t float64) (string, bool)
	Add(a, b string, n float64) (string, bool)
	// Dist is how far apart two are (for calcMode="paced").
	Dist(a, b string) float64
	Valid(v string) bool
}

// ParseList is a values attribute's.
func ParseList(s string) []string {
	parts := strings.Split(s, ";")
	if n := len(parts); n > 1 && strings.TrimSpace(parts[n-1]) == "" {
		parts = parts[:n-1] // (one may end in a semicolon)
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// ParseTimes is a keyTimes or keyPoints attribute's, each 0 to 1 (and, if
// rising, none before the last); nil if it's wrong.
func ParseTimes(s string, rising bool) []float64 {
	var out []float64
	for _, p := range ParseList(s) {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil || !(v >= 0 && v <= 1) || rising && len(out) > 0 && v < out[len(out)-1] {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// ParseSplines is a keySplines attribute's; nil if it's wrong.
func ParseSplines(s string) [][4]float64 {
	var out [][4]float64
	for _, p := range ParseList(s) {
		f := strings.FieldsFunc(p, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
		if len(f) != 4 {
			return nil
		}
		var k [4]float64
		for i := range f {
			v, err := strconv.ParseFloat(f[i], 64)
			if err != nil || !(v >= 0 && v <= 1) {
				return nil
			}
			k[i] = v
		}
		out = append(out, k)
	}
	return out
}

// along is where in n values pos is: between i and i+1, t of the way.
// ok is false if the timing's attributes don't go together.
func (v *Values) along(n int, pos float64, dist func(i int) float64) (i int, t float64, ok bool) {
	times := v.Times
	switch v.Mode {
	case "paced":
		var sum float64
		at := make([]float64, n)
		for k := 1; k < n; k++ {
			sum += dist(k - 1)
			at[k] = sum
		}
		if sum > 0 {
			for k := range at {
				at[k] /= sum
			}
			times = at
		} else {
			times = nil
		}
	default:
		if times != nil && (len(times) != n || times[0] != 0 || v.Mode != "discrete" && times[n-1] != 1) {
			return 0, 0, false
		}
	}
	if v.Mode == "spline" && len(v.Splines) != n-1 {
		return 0, 0, false
	}
	if v.Mode == "discrete" {
		if times == nil {
			return min(int(pos*float64(n)+1e-9), n-1), 0, true
		}
		for i = n - 1; i > 0 && times[i] > pos; i-- {
		}
		return i, 0, true
	}
	if n == 1 {
		return 0, 0, true
	}
	if times == nil {
		f := pos * float64(n-1)
		i = min(int(f), n-2)
		t = f - float64(i)
	} else {
		for i = n - 2; i > 0 && times[i] > pos; i-- {
		}
		if d := times[i+1] - times[i]; d > 0 {
			t = min(1, (pos-times[i])/d)
		} else {
			t = 1
		}
	}
	if v.Mode == "spline" {
		t = bezier(v.Splines[i], t)
	}
	return i, t, true
}

// Step is which of n values it is at pos, if calcMode is discrete.
func (v *Values) Step(n int, pos float64) (int, bool) {
	i, _, ok := v.along(n, pos, nil)
	return i, ok
}

// bezier is a key spline's y at x.
func bezier(k [4]float64, x float64) float64 {
	at := func(a, b, t float64) float64 { return 3*(1-t)*(1-t)*t*a + 3*(1-t)*t*t*b + t*t*t }
	lo, hi := 0.0, 1.0
	for range 40 {
		if m := (lo + hi) / 2; at(k[0], k[2], m) < x {
			lo = m
		} else {
			hi = m
		}
	}
	return at(k[1], k[3], (lo+hi)/2)
}

// At is the value of a kind at s, over base (what it'd be without this
// animation); false if it has no effect.
func (v *Values) At(k Kind, s State, base string) (string, bool) {
	list, sum, to := v.List, v.Sum, false
	switch {
	case list != nil:
	case v.To != nil && v.From != nil:
		list = []string{*v.From, *v.To}
	case v.To != nil:
		// (from what's under it, which it isn't added to)
		list, sum, to = []string{base, *v.To}, false, true
	case v.By != nil && v.From != nil:
		b, ok := k.Add(*v.From, *v.By, 1)
		if !ok {
			return "", false
		}
		list = []string{*v.From, b}
	case v.By != nil:
		// (by alone is added to what's under it)
		z, ok := k.Add(*v.By, *v.By, -1)
		if !ok {
			return "", false
		}
		list, sum = []string{z, *v.By}, true
	default:
		return "", false
	}
	for i, x := range list {
		if !(to && i == 0) && !k.Valid(x) {
			return "", false
		}
	}
	mode, words := *v, false
	if _, ok := k.Mix(list[0], list[len(list)-1], .5); !ok && len(list) > 1 && mode.Mode != "discrete" {
		if _, w := k.(Words); w && v.List != nil {
			mode.Mode = "discrete"
		} else {
			words = true // (it's one, then the other)
		}
	}
	i, t, ok := mode.along(len(list), s.Pos, func(i int) float64 { return k.Dist(list[i], list[i+1]) })
	if !ok {
		return "", false
	}
	if words {
		if _, w := k.(Words); t > .5 || to || t == .5 && !w {
			i++
		}
		t = 0
	}
	if to && mode.Mode == "discrete" && mode.Times == nil {
		i = 1 // (it's to's all along)
	}
	out := list[i]
	if t > 0 && i+1 < len(list) {
		if out, ok = k.Mix(list[i], list[i+1], t); !ok {
			return "", false
		}
	}
	if v.Accumulate && !to && s.Iter > 0 {
		if o, ok := k.Add(out, list[len(list)-1], s.Iter); ok {
			out = o
		}
	}
	if sum {
		if o, ok := k.Add(base, out, 1); ok {
			out = o
		}
	}
	return out, true
}

// Num writes a number.
func Num(v float64) string {
	if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	return strconv.FormatFloat(float64(float32(v)), 'g', -1, 32)
}

// A Vector is a kind whose values are lists of numbers: Parse reads one
// (nil: it isn't one), Write writes it. Lists of unlike lengths don't mix.
type Vector struct {
	Parse func(string) []float64
	Write func([]float64) string
}

func (k Vector) Valid(v string) bool { return k.Parse(v) != nil }

func (k Vector) both(a, b string, f func(x, y float64) float64) (string, bool) {
	x, y := k.Parse(a), k.Parse(b)
	if y == nil || len(x) != len(y) {
		return "", false
	}
	out := make([]float64, len(x))
	for i := range x {
		out[i] = f(x[i], y[i])
	}
	return k.Write(out), true
}

func (k Vector) Mix(a, b string, t float64) (string, bool) {
	return k.both(a, b, func(x, y float64) float64 { return x + (y-x)*t })
}

func (k Vector) Add(a, b string, n float64) (string, bool) {
	return k.both(a, b, func(x, y float64) float64 { return x + n*y })
}

func (k Vector) Dist(a, b string) float64 {
	x, y := k.Parse(a), k.Parse(b)
	if len(x) != len(y) {
		return 0
	}
	d := 0.0
	for i := range x {
		d += (x[i] - y[i]) * (x[i] - y[i])
	}
	return math.Sqrt(d)
}

// Words is the kind of values that are only ever one or another. Is says
// which are valid (nil: all).
type Words struct{ Is func(string) bool }

func (Words) Mix(a, b string, t float64) (string, bool) { return "", false }
func (Words) Add(a, b string, n float64) (string, bool) { return "", false }
func (Words) Dist(a, b string) float64                  { return 0 }
func (k Words) Valid(v string) bool                     { return k.Is == nil || k.Is(v) }
