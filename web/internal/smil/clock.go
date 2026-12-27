// Package smil is SVG's declarative animation (<animate>, <set>,
// <animateTransform>, <animateMotion>): when each runs, by SMIL 3's timing
// model, and how far along it is. What it animates is its caller's.
package smil

import (
	"math"
	"strconv"
	"strings"
)

// Times are in seconds of the document's timeline. Indefinite comes after
// all others; Unresolved (which isn't known yet) after that.
var (
	Indefinite = math.MaxFloat64
	Unresolved = math.Inf(1)
)

// Finite says whether t is a time, not Indefinite or Unresolved.
func Finite(t float64) bool { return t < Indefinite }

// ParseClock is a clock value: "02:30:03", "02:33", "3.2h", "45min",
// "30s", "5ms", "12.467".
func ParseClock(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		if len(parts) > 3 {
			return 0, false
		}
		t := 0.0
		for i, p := range parts {
			whole, frac, dot := strings.Cut(p, ".")
			last := i == len(parts)-1
			if dot && (!last || !digits(frac)) || !digits(whole) {
				return 0, false
			}
			hours := i == 0 && len(parts) == 3
			if !hours && len(whole) != 2 {
				return 0, false
			}
			v, err := strconv.ParseFloat(p, 64)
			if err != nil || !hours && v >= 60 {
				return 0, false
			}
			t = t*60 + v
		}
		return t, true
	}
	unit := 1.0
	for _, u := range []struct {
		name string
		by   float64
	}{{"ms", .001}, {"min", 60}, {"h", 3600}, {"s", 1}} {
		if r, ok := strings.CutSuffix(s, u.name); ok {
			s, unit = r, u.by
			break
		}
	}
	whole, frac, dot := strings.Cut(s, ".")
	if !digits(whole) && !(whole == "" && dot) || dot && !digits(frac) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v * unit, err == nil
}

func digits(s string) bool {
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// Cond is one of what begin and end list: a time, another animation's
// begin or end (Event "begin" or "end", of Base), an event (of Base, or
// if "" the target), or a key.
type Cond struct {
	Kind   CondKind
	Base   string
	Event  string
	Repeat int // for repeat(n), its n (else -1)
	Offset float64
}

type CondKind uint8

const (
	AtOffset CondKind = iota
	AtSync
	AtEvent
	AtIndefinite
)

// ParseConds are a begin or end attribute's conditions; those that aren't
// valid are left out.
func ParseConds(s string) []Cond {
	var out []Cond
	for _, p := range strings.Split(s, ";") {
		if c, ok := parseCond(strings.TrimSpace(p)); ok {
			out = append(out, c)
		}
	}
	return out
}

func parseCond(s string) (Cond, bool) {
	c := Cond{Repeat: -1}
	if s == "" {
		return c, false
	}
	if s == "indefinite" {
		c.Kind = AtIndefinite
		return c, true
	}
	offset := func(s string) (float64, bool) {
		sign := 1.0
		switch s[0] {
		case '-':
			sign, s = -1, s[1:]
		case '+':
			s = s[1:]
		}
		v, ok := ParseClock(s)
		return sign * v, ok
	}
	if b := s[0]; b >= '0' && b <= '9' || b == '+' || b == '-' || b == '.' {
		v, ok := offset(s)
		c.Offset = v
		return c, ok
	}
	// The name (whose dots and signs are escaped, if they're its own),
	// up to a sign that starts an offset.
	var name strings.Builder
	dot, i := -1, 0
	for ; i < len(s); i++ {
		switch b := s[i]; {
		case b == '\\' && i+1 < len(s):
			i++
			name.WriteByte(s[i])
			continue
		case b == '.' && dot < 0:
			dot = name.Len()
		case b == '+', b == '-':
			// (an id may have a hyphen: an offset is what parses as one)
			if v, ok := offset(strings.ReplaceAll(s[i:], " ", "")); ok {
				c.Offset = v
				goto named
			}
		}
		name.WriteByte(s[i])
	}
named:
	n := strings.TrimSpace(name.String())
	if dot >= 0 && dot < len(n) {
		c.Base, n = n[:dot], n[dot+1:]
		if c.Base == "" {
			return c, false
		}
	}
	if n == "" || strings.HasPrefix(n, "accesskey(") || strings.HasPrefix(n, "accessKey(") {
		return c, false // (a key's, which no browser takes any more)
	}
	c.Kind, c.Event = AtEvent, n
	switch {
	case c.Base != "" && (n == "begin" || n == "end"):
		c.Kind = AtSync
	case strings.HasPrefix(n, "repeat(") && strings.HasSuffix(n, ")"):
		v, err := strconv.Atoi(n[len("repeat(") : len(n)-1])
		if err != nil || v < 0 {
			return c, false
		}
		c.Event, c.Repeat = "repeatEvent", v
	}
	return c, true
}
