package style

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Path data (zeropoint), as the d property and path() have it: read
// strictly, written as CSS writes it, and blended.

// pathCmd is a command and its numbers (one set of them).
type pathCmd struct {
	op byte
	a  [7]float64
}

// pathArgs is how many numbers a command takes.
func pathArgs(op byte) int {
	switch op | 0x20 {
	case 'm', 'l', 't':
		return 2
	case 'h', 'v':
		return 1
	case 'c':
		return 6
	case 's', 'q':
		return 4
	case 'a':
		return 7
	case 'z':
		return 0
	}
	return -1
}

// parsePathData reads path data: what comes before an error, and whether
// there was none.
func parsePathData(d string) (out []pathCmd, ok bool) {
	i := 0
	space := func() {
		for i < len(d) && strings.IndexByte(" \t\n\r\f", d[i]) >= 0 {
			i++
		}
	}
	// comma skips space and a comma.
	comma := func() bool {
		space()
		if i < len(d) && d[i] == ',' {
			i++
			space()
			return true
		}
		return false
	}
	number := func() (float64, bool) {
		j := i
		if j < len(d) && (d[j] == '+' || d[j] == '-') {
			j++
		}
		n := 0
		for ; j < len(d) && d[j] >= '0' && d[j] <= '9'; j++ {
			n++
		}
		if j+1 < len(d) && d[j] == '.' && d[j+1] >= '0' && d[j+1] <= '9' {
			for j++; j < len(d) && d[j] >= '0' && d[j] <= '9'; j++ {
				n++
			}
		}
		if n == 0 {
			return 0, false
		}
		if j < len(d) && d[j]|0x20 == 'e' {
			k := j + 1
			if k < len(d) && (d[k] == '+' || d[k] == '-') {
				k++
			}
			if k < len(d) && d[k] >= '0' && d[k] <= '9' {
				for ; k < len(d) && d[k] >= '0' && d[k] <= '9'; k++ {
				}
				j = k
			}
		}
		v, err := strconv.ParseFloat(d[i:j], 64)
		if err != nil || math.Abs(v) > math.MaxFloat32 {
			return 0, false
		}
		i = j
		return v, true
	}
	space()
	for i < len(d) {
		op := d[i]
		n := pathArgs(op)
		if n < 0 || len(out) == 0 && op|0x20 != 'm' {
			return out, false
		}
		i++
		space()
		if n == 0 {
			out = append(out, pathCmd{op: 'Z'})
			continue
		}
		for first := true; ; first = false {
			c := pathCmd{op: op}
			for k := range n {
				if k > 0 {
					comma()
				}
				if n == 7 && (k == 3 || k == 4) {
					if i >= len(d) || d[i] != '0' && d[i] != '1' {
						return out, false
					}
					c.a[k] = float64(d[i] - '0')
					i++
					continue
				}
				v, ok := number()
				if !ok {
					return out, false
				}
				c.a[k] = v
			}
			if !first && op|0x20 == 'm' {
				c.op = op - 'm' + 'l' // (more points are lines; the same step in either case)
			}
			out = append(out, c)
			had := comma()
			if i >= len(d) || strings.IndexByte("+-.0123456789", d[i]) < 0 {
				if had {
					return out, false
				}
				break
			}
		}
	}
	return out, true
}

// absolutePath is cs with its relative commands made absolute.
func absolutePath(cs []pathCmd) []pathCmd {
	out := make([]pathCmd, len(cs))
	var x, y, sx, sy float64
	for i, c := range cs {
		rel := c.op >= 'a'
		op := c.op &^ 0x20
		c.op = op
		n := pathArgs(op)
		if rel && op != 'Z' {
			switch op {
			case 'H':
				c.a[0] += x
			case 'V':
				c.a[0] += y
			case 'A':
				c.a[5], c.a[6] = c.a[5]+x, c.a[6]+y
			default:
				for k := 0; k < n; k += 2 {
					c.a[k], c.a[k+1] = c.a[k]+x, c.a[k+1]+y
				}
			}
		}
		switch op {
		case 'Z':
			x, y = sx, sy
		case 'H':
			x = c.a[0]
		case 'V':
			y = c.a[0]
		default:
			x, y = c.a[n-2], c.a[n-1]
			if op == 'M' {
				sx, sy = x, y
			}
		}
		out[i] = c
	}
	return out
}

// pathText is path(), as CSS writes it.
func pathText(cs []pathCmd) string {
	var b strings.Builder
	b.WriteString(`path("`)
	for i, c := range cs {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(c.op)
		for k := range pathArgs(c.op) {
			b.WriteByte(' ')
			b.WriteString(strconv.FormatFloat(roundTo6(c.a[k]), 'f', -1, 64))
		}
	}
	b.WriteString(`")`)
	return b.String()
}

// roundTo6 is v to six digits, as path data is written.
func roundTo6(v float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 6, 64), 64)
	return r + 0
}

// blendPaths blends two d values, of the same commands.
func blendPaths(a, b []css.Token, t float64) ([]css.Token, bool) {
	read := func(v []css.Token) ([]pathCmd, bool) {
		if len(v) == 0 || v[0].Kind != css.Function {
			return nil, false
		}
		inner, _ := css.Block(v, 0)
		if inner = css.TrimWS(inner); len(inner) != 1 {
			return nil, false
		}
		cs, ok := parsePathData(inner[0].Value)
		return absolutePath(cs), ok
	}
	x, ok1 := read(a)
	y, ok2 := read(b)
	if !ok1 || !ok2 || len(x) != len(y) {
		return nil, false
	}
	out := make([]pathCmd, len(x))
	for i, c := range x {
		if c.op != y[i].op {
			return nil, false
		}
		for k := range pathArgs(c.op) {
			if c.op == 'A' && (k == 3 || k == 4) {
				if t != adding && mix(c.a[k], y[i].a[k], t) > 0 {
					c.a[k] = 1
				} else if t == adding {
					c.a[k] = max(c.a[k], y[i].a[k])
				} else {
					c.a[k] = 0
				}
				continue
			}
			if t == adding {
				c.a[k] += y[i].a[k]
			} else {
				c.a[k] = mix(c.a[k], y[i].a[k], t)
			}
		}
		out[i] = c
	}
	return css.Tokenize(pathText(out)), true
}
