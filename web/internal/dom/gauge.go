package dom

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"
)

// ParseFloat is the rules for parsing floating-point number values:
// white space, a sign, digits, a fraction and an exponent, each as far as
// it goes; an error for no number, or one too big for a double.
func ParseFloat(s string) (float64, bool) {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] >= '\t' && s[i] <= '\r' && s[i] != '\v') {
		i++
	}
	var b strings.Builder
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		if s[i] == '-' {
			b.WriteByte('-')
		}
		i++
	}
	digit := func(j int) bool { return j < len(s) && s[j] >= '0' && s[j] <= '9' }
	switch {
	case digit(i):
		for digit(i) {
			b.WriteByte(s[i])
			i++
		}
	case i < len(s) && s[i] == '.' && digit(i+1):
		b.WriteByte('0')
	default:
		return 0, false
	}
	if i < len(s) && s[i] == '.' && (digit(i+1) || i+1 < len(s) && (s[i+1] == 'e' || s[i+1] == 'E')) {
		i++ // a fraction, or "1.e2"
		if digit(i) {
			b.WriteByte('.')
		}
		for ; digit(i); i++ {
			b.WriteByte(s[i])
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		sign := ""
		if j < len(s) && (s[j] == '-' || s[j] == '+') {
			sign = s[j : j+1]
			j++
		}
		if digit(j) {
			b.WriteString("e" + sign)
			for ; digit(j); j++ {
				b.WriteByte(s[j])
			}
		}
	}
	v, err := strconv.ParseFloat(b.String(), 64)
	if err != nil && (math.IsInf(v, 0) || v == 0 && !strings.Contains(err.Error(), "range")) {
		return 0, false // too big, or not a number at all
	}
	if v == 0 {
		v = 0 // not -0
	}
	return v, true
}

// MeterValue is a <meter>'s min, max, value, low, high or optimum: each
// as its attribute has it, or its default, then kept in order.
func MeterValue(n *Node, which string) float64 {
	get := func(a string, d float64) float64 {
		if f, ok := ParseFloat(n.Attr(a)); ok {
			return f
		}
		return d
	}
	clamp := func(v, lo, hi float64) float64 { return math.Max(lo, math.Min(v, hi)) }
	min := get("min", 0)
	max := math.Max(get("max", 1), min)
	switch which {
	case "min":
		return min
	case "max":
		return max
	case "value":
		return clamp(get("value", 0), min, max)
	case "low":
		return clamp(get("low", min), min, max)
	case "high":
		low := clamp(get("low", min), min, max)
		return clamp(get("high", max), low, max)
	}
	return clamp(get("optimum", (min+max)/2), min, max)
}

// GaugeFull is how full <progress> or <meter> n is, from 0 to 1; not ok:
// it's a progress bar that doesn't know how far it is.
func GaugeFull(n *Node) (f float64, ok bool) {
	if n.Is(atom.Meter) {
		lo, hi := MeterValue(n, "min"), MeterValue(n, "max")
		if hi <= lo {
			return 0, true
		}
		return (MeterValue(n, "value") - lo) / (hi - lo), true
	}
	if !n.HasAttr("value") {
		return 0, false
	}
	v, _ := ParseFloat(n.Attr("value"))
	hi := 1.0
	if m, ok := ParseFloat(n.Attr("max")); ok && m > 0 {
		hi = m
	}
	return min(max(v/hi, 0), 1), true
}

// MeterLevel is how good <meter> n's value is: 0 where its optimum is, 1
// in the part beside that, 2 beyond.
func MeterLevel(n *Node) int {
	v, low, high, best := MeterValue(n, "value"), MeterValue(n, "low"), MeterValue(n, "high"), MeterValue(n, "optimum")
	part := func(x float64) int {
		switch {
		case x < low:
			return 0
		case x > high:
			return 2
		}
		return 1
	}
	at := part(v)
	switch want := part(best); {
	case want == 0 && v == low, want == 2 && v == high:
		return 0 // (the edge is of the better part)
	case at > want:
		return at - want
	default:
		return want - at
	}
}
