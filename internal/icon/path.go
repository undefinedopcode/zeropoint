// Package icon parses vector icons (SVG path data and simple SVG
// documents) and rasterizes them to coverage masks.
package icon

import (
	"fmt"
	"math"
	"strconv"
)

// Point is a position in the icon's coordinates.
type Point struct{ X, Y float64 }

func (p Point) add(q Point) Point             { return Point{p.X + q.X, p.Y + q.Y} }
func (p Point) sub(q Point) Point             { return Point{p.X - q.X, p.Y - q.Y} }
func (p Point) mul(k float64) Point           { return Point{p.X * k, p.Y * k} }
func (p Point) lerp(q Point, t float64) Point { return p.add(q.sub(p).mul(t)) }
func (p Point) len() float64                  { return math.Hypot(p.X, p.Y) }

// Op is a normalized path operation: every SVG command becomes one of
// these (quadratics and arcs are converted to cubics).
type Op uint8

const (
	MoveTo Op = iota
	LineTo
	CubeTo
	Close
)

// Seg is one path operation. MoveTo and LineTo use P[0]; CubeTo uses
// P[0] and P[1] as control points and P[2] as the end.
type Seg struct {
	Op Op
	P  [3]Point
}

// ParsePath parses SVG path data (the d attribute): with an error, the
// segments before it.
func ParsePath(d string) ([]Seg, error) {
	p := pathParser{s: d}
	return p.parse()
}

type pathParser struct {
	s   string
	i   int
	out []Seg
}

func (p *pathParser) skipSep() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r', '\f', ',':
			p.i++
		default:
			return
		}
	}
}

// more reports whether a number follows (an implicit repeat of the last
// command).
func (p *pathParser) more() bool {
	p.skipSep()
	if p.i >= len(p.s) {
		return false
	}
	c := p.s[p.i]
	return c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9')
}

func (p *pathParser) num() (float64, error) {
	p.skipSep()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '-' || p.s[p.i] == '+') {
		p.i++
	}
	dot, digits := false, false
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c >= '0' && c <= '9':
			digits = true
		case c == '.' && !dot: // "1.5.5" is 1.5 then .5
			if dot = true; p.i+1 >= len(p.s) || p.s[p.i+1] < '0' || p.s[p.i+1] > '9' {
				return 0, fmt.Errorf("icon: no digits after a point at %d", p.i)
			}
		case (c == 'e' || c == 'E') && digits:
			if p.i+1 < len(p.s) && (p.s[p.i+1] == '-' || p.s[p.i+1] == '+') {
				p.i++
			}
		default:
			goto done
		}
		p.i++
	}
done:
	if !digits {
		return 0, fmt.Errorf("icon: expected a number at %d in %q", start, p.s)
	}
	return strconv.ParseFloat(p.s[start:p.i], 64)
}

// flag reads an arc flag, which may be packed without separators ("a1 1 0 01 1 1").
func (p *pathParser) flag() (bool, error) {
	p.skipSep()
	if p.i < len(p.s) && (p.s[p.i] == '0' || p.s[p.i] == '1') {
		p.i++
		return p.s[p.i-1] == '1', nil
	}
	return false, fmt.Errorf("icon: expected an arc flag at %d", p.i)
}

func (p *pathParser) pt(rel bool, cur Point) (Point, error) {
	x, err := p.num()
	if err != nil {
		return Point{}, err
	}
	y, err := p.num()
	if err != nil {
		return Point{}, err
	}
	if rel {
		return Point{cur.X + x, cur.Y + y}, nil
	}
	return Point{x, y}, nil
}

func (p *pathParser) parse() ([]Seg, error) {
	var cur, start, lastCtrl Point
	var lastCmd byte
	for {
		p.skipSep()
		if p.i >= len(p.s) {
			return p.out, nil
		}
		cmd := p.s[p.i]
		if p.more() {
			if lastCmd == 0 {
				return nil, fmt.Errorf("icon: path data starts with a number")
			}
			cmd = lastCmd
			if cmd == 'M' {
				cmd = 'L' // numbers after a moveto are linetos
			} else if cmd == 'm' {
				cmd = 'l'
			}
		} else {
			p.i++
		}
		if len(p.out) == 0 && cmd|0x20 != 'm' {
			return nil, fmt.Errorf("icon: path data doesn't start with a move")
		}
		rel := cmd >= 'a'
		up := cmd &^ 0x20
		var err error
		switch up {
		case 'M':
			if cur, err = p.pt(rel, cur); err != nil {
				return p.out, err
			}
			start = cur
			p.out = append(p.out, Seg{Op: MoveTo, P: [3]Point{cur}})
		case 'L':
			if cur, err = p.pt(rel, cur); err != nil {
				return p.out, err
			}
			p.out = append(p.out, Seg{Op: LineTo, P: [3]Point{cur}})
		case 'H', 'V':
			v, err := p.num()
			if err != nil {
				return p.out, err
			}
			c := &cur.X
			if up == 'V' {
				c = &cur.Y
			}
			if rel {
				*c += v
			} else {
				*c = v
			}
			p.out = append(p.out, Seg{Op: LineTo, P: [3]Point{cur}})
		case 'C', 'S':
			var c1 Point
			if up == 'S' {
				c1 = cur
				if l := lastCmd &^ 0x20; l == 'C' || l == 'S' {
					c1 = cur.add(cur.sub(lastCtrl)) // reflected
				}
			} else if c1, err = p.pt(rel, cur); err != nil {
				return p.out, err
			}
			c2, err := p.pt(rel, cur)
			if err != nil {
				return p.out, err
			}
			end, err := p.pt(rel, cur)
			if err != nil {
				return p.out, err
			}
			p.out = append(p.out, Seg{Op: CubeTo, P: [3]Point{c1, c2, end}})
			cur, lastCtrl = end, c2
		case 'Q', 'T':
			var q Point
			if up == 'T' {
				q = cur
				if l := lastCmd &^ 0x20; l == 'Q' || l == 'T' {
					q = cur.add(cur.sub(lastCtrl))
				}
			} else if q, err = p.pt(rel, cur); err != nil {
				return p.out, err
			}
			end, err := p.pt(rel, cur)
			if err != nil {
				return p.out, err
			}
			p.out = append(p.out, Seg{Op: CubeTo, P: [3]Point{cur.lerp(q, 2.0/3), end.lerp(q, 2.0/3), end}})
			cur, lastCtrl = end, q
		case 'A':
			rx, err := p.num()
			if err != nil {
				return p.out, err
			}
			ry, err := p.num()
			if err != nil {
				return p.out, err
			}
			rot, err := p.num()
			if err != nil {
				return p.out, err
			}
			large, err := p.flag()
			if err != nil {
				return p.out, err
			}
			sweep, err := p.flag()
			if err != nil {
				return p.out, err
			}
			end, err := p.pt(rel, cur)
			if err != nil {
				return p.out, err
			}
			p.out = appendArc(p.out, cur, end, rx, ry, rot, large, sweep)
			cur = end
		case 'Z':
			p.out = append(p.out, Seg{Op: Close})
			cur = start
		default:
			return p.out, fmt.Errorf("icon: unknown path command %q", cmd)
		}
		lastCmd = cmd
	}
}

// appendArc converts an SVG elliptical arc to cubic Béziers (SVG 1.1
// appendix F.6: endpoint to centre parameterization).
func appendArc(out []Seg, p0, p1 Point, rx, ry, rotDeg float64, large, sweep bool) []Seg {
	if p0 == p1 {
		return out
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return append(out, Seg{Op: LineTo, P: [3]Point{p1}})
	}
	phi := rotDeg * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (p0.X-p1.X)/2, (p0.Y-p1.Y)/2
	x1 := cos*dx + sin*dy
	y1 := -sin*dx + cos*dy
	// Radii too small to reach: scale them up.
	if l := x1*x1/(rx*rx) + y1*y1/(ry*ry); l > 1 {
		s := math.Sqrt(l)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	den := rx*rx*y1*y1 + ry*ry*x1*x1
	co := math.Sqrt(math.Max(0, num/den))
	if large == sweep {
		co = -co
	}
	cxp, cyp := co*rx*y1/ry, -co*ry*x1/rx
	cx := cos*cxp - sin*cyp + (p0.X+p1.X)/2
	cy := sin*cxp + cos*cyp + (p0.Y+p1.Y)/2
	angle := func(ux, uy, vx, vy float64) float64 { return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy) }
	t1 := angle(1, 0, (x1-cxp)/rx, (y1-cyp)/ry)
	dt := angle((x1-cxp)/rx, (y1-cyp)/ry, (-x1-cxp)/rx, (-y1-cyp)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 2)))
	if n < 1 || n > 4 { // (radii too unlike for it to be worked out)
		return append(out, Seg{Op: LineTo, P: [3]Point{p1}})
	}
	step := dt / float64(n)
	k := 4.0 / 3 * math.Tan(step/4)
	ellipse := func(t float64) (Point, Point) { // point and derivative
		ct, st := math.Cos(t), math.Sin(t)
		pt := Point{cx + rx*ct*cos - ry*st*sin, cy + rx*ct*sin + ry*st*cos}
		d := Point{-rx*st*cos - ry*ct*sin, -rx*st*sin + ry*ct*cos}
		return pt, d
	}
	t := t1
	a, da := ellipse(t)
	for i := range n {
		t += step
		b, db := ellipse(t)
		if i == n-1 {
			b = p1 // exact end
		}
		out = append(out, Seg{Op: CubeTo, P: [3]Point{a.add(da.mul(k)), b.sub(db.mul(k)), b}})
		a, da = b, db
	}
	return out
}
