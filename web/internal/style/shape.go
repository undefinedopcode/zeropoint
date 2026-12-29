package style

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// CSS Shapes' basic shapes, as clip-path has them: read strictly, written
// as specified and as computed, blended, and as an outline.

// ShapeArg is a length or percentage in a shape, with what it was written
// as.
type ShapeArg struct {
	Length
	said []css.Token
}

// ShapePoint is a point in a shape: a position, or a pair of lengths.
type ShapePoint struct {
	X, Y ShapeArg
	said string // (a position, as specified)
}

// ShapeCmd is one of shape()'s commands.
type ShapeCmd struct {
	Op string // move line hline vline curve smooth arc close
	By bool   // (to a point relative to the last)
	To ShapePoint
	// The control points (Ctl of them), and what they're from: "" (what's
	// usual: start for by, origin for to), start, end or origin.
	C    [2]ShapePoint
	From [2]string
	Ctl  int
	// An arc's radii (R[0] both, if One), angle and flags.
	R         [2]ShapeArg
	One       bool
	Cw, Large bool
	Rotate    float64 // degrees
	angle     []css.Token
}

// Shape is a clip-path's shape: one of the basic shapes, or (box) the
// reference box itself.
type Shape struct {
	Kind    string // inset rect xywh circle ellipse polygon path shape box
	Box     string // the reference box ("" border-box)
	EvenOdd bool

	Sides   [4]ShapeArg    // inset, rect, xywh (as written)
	Corners [2][4]ShapeArg // their corners' radii, across and down
	R       [2]ShapeArg    // circle (the first), ellipse
	Side    [2]string      // (instead: closest-side, farthest-side)
	At      ShapePoint
	HasAt   bool
	Round   ShapeArg     // polygon's corners
	Points  []ShapePoint // polygon's; shape's first
	Cmds    []ShapeCmd
	path    []pathCmd
}

var shapeBoxes = []string{"border-box", "padding-box", "content-box", "margin-box", "fill-box", "stroke-box", "view-box"}

// ------------------------------------------------------------- reading --

func (c *computer) shapeArg(w []css.Token, o lengthOpts) (ShapeArg, bool) {
	l, ok := c.u.parseLength(w, o)
	if ok && l.Kind == Fixed && o&allowNeg == 0 {
		l = l.atLeast0()
	}
	return ShapeArg{l, w}, ok
}

// atLeast0 is l, not negative (as far as can be told).
func (l Length) atLeast0() Length {
	if l.Kind == Fixed && l.expr == nil && (l.Px == 0 || l.Pct == 0) {
		l.Px, l.Pct = max(0, l.Px), max(0, l.Pct)
	}
	return l
}

// shapePos is a <position>.
func (c *computer) shapePos(ws [][]css.Token) (p ShapePoint, ok bool) {
	if len(ws) == 0 {
		return p, false
	}
	x, y, ok := c.exactly(join(ws))
	if !ok {
		return p, false
	}
	return ShapePoint{X: ShapeArg{Length: x}, Y: ShapeArg{Length: y}, said: shapePosText(ws)}, true
}

func (c *computer) shapePair(ws [][]css.Token) (p ShapePoint, ok bool) {
	if len(ws) != 2 {
		return p, false
	}
	x, ok1 := c.shapeArg(ws[0], allowPct|allowNeg)
	y, ok2 := c.shapeArg(ws[1], allowPct|allowNeg)
	return ShapePoint{X: x, Y: y}, ok1 && ok2
}

func shapeSaid(v []css.Token) string {
	n := normalizer{zero: true}
	n.tokens(v)
	return strings.TrimSpace(n.sb.String())
}

// shapePosText is a position as specified: across first, both axes said.
func shapePosText(ws [][]css.Token) string {
	if len(ws) == 1 {
		ws = append(slices.Clone(ws), css.Tokenize("center"))
	}
	up := func(w []css.Token) bool {
		k := kw(w)
		return k == "top" || k == "bottom" || k == "y-start" || k == "y-end"
	}
	across := func(w []css.Token) bool {
		k := kw(w)
		return k == "left" || k == "right" || k == "x-start" || k == "x-end"
	}
	switch {
	case len(ws) == 2 && (up(ws[0]) || across(ws[1])):
		ws = [][]css.Token{ws[1], ws[0]}
	case len(ws) == 4 && up(ws[0]):
		ws = [][]css.Token{ws[2], ws[3], ws[0], ws[1]}
	}
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = shapeSaid(w)
	}
	return strings.Join(out, " ")
}

// clipPathOf reads clip-path but for url() and none.
func (c *computer) clipPathOf(v []css.Token) (*Shape, bool) {
	var sh *Shape
	box := ""
	for _, w := range words(css.TrimWS(v)) {
		switch k := kw(w); {
		case k != "":
			if box != "" || !slices.Contains(shapeBoxes, k) {
				return nil, false
			}
			box = k
		case sh != nil:
			return nil, false
		default:
			var ok bool
			if sh, ok = c.basicShape(w); !ok {
				return nil, false
			}
		}
	}
	if sh == nil {
		if box == "" {
			return nil, false
		}
		sh = &Shape{Kind: "box"}
	}
	if box != "border-box" {
		sh.Box = box
	}
	return sh, true
}

// basicShape reads a basic shape, a function.
func (c *computer) basicShape(w []css.Token) (*Shape, bool) {
	if len(w) == 0 || w[0].Kind != css.Function {
		return nil, false
	}
	inner, end := css.Block(w, 0)
	if end != len(w) {
		return nil, false
	}
	s := &Shape{Kind: strings.ToLower(w[0].Value)}
	inner = css.TrimWS(inner)
	ws := words(inner)
	ok := false
	switch s.Kind {
	case "inset", "rect", "xywh":
		ok = c.readRect(s, ws)
	case "circle", "ellipse":
		ok = c.readRound(s, ws)
	case "polygon":
		ok = c.readPolygon(s, css.SplitTop(inner, css.Comma))
	case "path":
		parts := css.SplitTop(inner, css.Comma)
		if len(parts) == 2 {
			k := kw(parts[0])
			if k != "nonzero" && k != "evenodd" {
				return nil, false
			}
			s.EvenOdd = k == "evenodd"
			parts = parts[1:]
		}
		if len(parts) != 1 {
			return nil, false
		}
		if p := css.TrimWS(parts[0]); len(p) == 1 && p[0].Kind == css.String {
			s.path, ok = parsePathData(p[0].Value)
			ok = ok && len(s.path) > 0
		}
	case "shape":
		ok = c.readShape(s, css.SplitTop(inner, css.Comma))
	}
	return s, ok
}

func (c *computer) readRect(s *Shape, ws [][]css.Token) bool {
	n := slices.IndexFunc(ws, func(w []css.Token) bool { return kw(w) == "round" })
	var round [][]css.Token
	if n >= 0 {
		if ws, round = ws[:n], ws[n+1:]; len(round) == 0 {
			return false
		}
	}
	if s.Kind == "inset" {
		if len(ws) < 1 || len(ws) > 4 {
			return false
		}
		ws = fourSides(ws)
	} else if len(ws) != 4 {
		return false
	}
	for i, w := range ws {
		if s.Kind == "rect" && kw(w) == "auto" {
			s.Sides[i] = ShapeArg{Length{Kind: Auto}, w}
			continue
		}
		o := allowPct | allowNeg
		if s.Kind == "xywh" && i >= 2 {
			o = allowPct
		}
		var ok bool
		if s.Sides[i], ok = c.shapeArg(w, o); !ok {
			return false
		}
	}
	axes := [2][][]css.Token{round, round}
	if i := slices.IndexFunc(round, func(w []css.Token) bool { return w[0].Is('/') }); i >= 0 {
		axes = [2][][]css.Token{round[:i], round[i+1:]}
	}
	zero := ShapeArg{said: []css.Token{{Kind: css.Number}}}
	for a, ws := range axes {
		if round == nil {
			s.Corners[a] = [4]ShapeArg{zero, zero, zero, zero}
			continue
		}
		if len(ws) < 1 || len(ws) > 4 {
			return false
		}
		for i, w := range fourSides(ws) {
			var ok bool
			if s.Corners[a][i], ok = c.shapeArg(w, allowPct); !ok {
				return false
			}
		}
	}
	return true
}

func (c *computer) readRound(s *Shape, ws [][]css.Token) bool {
	if i := slices.IndexFunc(ws, func(w []css.Token) bool { return kw(w) == "at" }); i >= 0 {
		var ok bool
		if s.At, ok = c.shapePos(ws[i+1:]); !ok {
			return false
		}
		s.HasAt, ws = true, ws[:i]
	}
	if !s.HasAt {
		s.At.X.Length, s.At.Y.Length = Pct(50), Pct(50)
	}
	n := 1
	if s.Kind == "ellipse" {
		n = 2
	}
	s.Side = [2]string{"closest-side", "closest-side"}
	if len(ws) == 0 {
		return true
	}
	if len(ws) != n {
		return false
	}
	for i, w := range ws {
		switch k := kw(w); k {
		case "closest-side", "farthest-side":
			s.Side[i] = k
		case "closest-corner", "farthest-corner":
			if !c.cornerSizes {
				return false
			}
			s.Side[i] = k
		default:
			var ok bool
			if s.R[i], ok = c.shapeArg(w, allowPct); !ok {
				return false
			}
			s.Side[i] = ""
		}
	}
	return true
}

func (c *computer) readPolygon(s *Shape, parts [][]css.Token) bool {
	s.Round = ShapeArg{said: []css.Token{{Kind: css.Number}}}
	if len(parts) == 0 {
		return false
	}
	ws := words(parts[0])
	first := len(ws)
	if len(ws) > 0 && (kw(ws[0]) == "nonzero" || kw(ws[0]) == "evenodd") {
		s.EvenOdd = kw(ws[0]) == "evenodd"
		ws = ws[1:]
	}
	if len(ws) == 2 && kw(ws[0]) == "round" {
		l, ok := c.shapeArg(ws[1], 0)
		if !ok {
			return false
		}
		s.Round, ws = l, nil
	}
	if len(ws) != first {
		if len(ws) != 0 {
			return false
		}
		parts = parts[1:]
	}
	for _, p := range parts {
		pt, ok := c.shapePair(words(p))
		if !ok {
			return false
		}
		s.Points = append(s.Points, pt)
	}
	return len(s.Points) > 0
}

func (c *computer) readShape(s *Shape, parts [][]css.Token) bool {
	if len(parts) < 2 {
		return false
	}
	ws := words(parts[0])
	if len(ws) > 0 && (kw(ws[0]) == "nonzero" || kw(ws[0]) == "evenodd") {
		s.EvenOdd = kw(ws[0]) == "evenodd"
		ws = ws[1:]
	}
	if len(ws) < 2 || kw(ws[0]) != "from" {
		return false
	}
	from, ok := c.shapePos(ws[1:])
	if !ok {
		return false
	}
	s.Points = []ShapePoint{from}
	for _, p := range parts[1:] {
		cmd, ok := c.shapeCmd(words(p))
		if !ok {
			return false
		}
		s.Cmds = append(s.Cmds, cmd)
	}
	return true
}

func (c *computer) shapeCmd(ws [][]css.Token) (m ShapeCmd, ok bool) {
	if len(ws) == 0 {
		return m, false
	}
	m.Op = kw(ws[0])
	if m.Op == "close" {
		return m, len(ws) == 1
	}
	if len(ws) < 3 || kw(ws[1]) != "by" && kw(ws[1]) != "to" {
		return m, false
	}
	m.By = kw(ws[1]) == "by"
	ws = ws[2:]
	// until is what's before the first of the words, and the rest from it.
	until := func(ks ...string) [][]css.Token {
		i := slices.IndexFunc(ws, func(w []css.Token) bool {
			return slices.Contains(ks, kw(w)) || len(w) == 1 && w[0].Is('/') && slices.Contains(ks, "/")
		})
		if i < 0 {
			i = len(ws)
		}
		out := ws[:i]
		ws = ws[i:]
		return out
	}
	point := func(w [][]css.Token) (ShapePoint, bool) {
		if m.By {
			return c.shapePair(w)
		}
		return c.shapePos(w)
	}
	switch m.Op {
	case "move", "line":
		m.To, ok = point(ws)
		return m, ok
	case "hline", "vline":
		if len(ws) != 1 {
			return m, false
		}
		low, high, at := "left", "right", &m.To.X
		if m.Op == "vline" {
			low, high, at = "top", "bottom", &m.To.Y
		}
		if m.By {
			*at, ok = c.shapeArg(ws[0], allowPct|allowNeg)
			return m, ok
		}
		l, ok := c.position1(ws[0], low, high)
		*at = ShapeArg{l, ws[0]}
		return m, ok
	case "curve", "smooth":
		if m.To, ok = point(until("with")); !ok {
			return m, false
		}
		if len(ws) == 0 {
			return m, m.Op == "smooth"
		}
		for ws = ws[1:]; ; ws = ws[1:] {
			if m.Ctl == 2 || m.Ctl == 1 && m.Op == "smooth" {
				return m, false
			}
			if m.C[m.Ctl], ok = point(until("from", "/")); !ok {
				return m, false
			}
			if len(ws) > 0 && kw(ws[0]) == "from" {
				if len(ws) < 2 {
					return m, false
				}
				switch k := kw(ws[1]); {
				case k != "start" && k != "end" && k != "origin":
					return m, false
				case m.By && k != "start" || !m.By && k != "origin":
					m.From[m.Ctl] = k
				}
				ws = ws[2:]
			}
			m.Ctl++
			if len(ws) == 0 {
				return m, true
			}
			if !ws[0][0].Is('/') {
				return m, false
			}
		}
	case "arc":
		if m.To, ok = point(until("of")); !ok || len(ws) < 2 {
			return m, false
		}
		ws = ws[1:]
		rs := until("cw", "ccw", "large", "small", "rotate")
		if len(rs) != 1 && len(rs) != 2 {
			return m, false
		}
		for i, w := range rs {
			if m.R[i], ok = c.shapeArg(w, allowPct|allowNeg); !ok {
				return m, false
			}
		}
		if m.One = len(rs) == 1; m.One {
			m.R[1] = m.R[0]
		}
		var sweep, size, turn bool
		for len(ws) > 0 {
			switch k := kw(ws[0]); k {
			case "cw", "ccw":
				if sweep {
					return m, false
				}
				sweep, m.Cw = true, k == "cw"
			case "large", "small":
				if size {
					return m, false
				}
				size, m.Large = true, k == "large"
			case "rotate":
				if turn || len(ws) < 2 {
					return m, false
				}
				turn = true
				if m.Rotate, ok = c.shapeAngle(ws[1]); !ok {
					return m, false
				}
				m.angle = ws[1]
				ws = ws[1:]
			default:
				return m, false
			}
			ws = ws[1:]
		}
		return m, true
	}
	return m, false
}

// shapeAngle is an angle, in degrees.
func (c *computer) shapeAngle(w []css.Token) (float64, bool) {
	if len(w) == 1 {
		return parseAngle(w[0])
	}
	w = c.worked(w)
	if len(w) != 1 || w[0].Kind != css.Dimension {
		return 0, false
	}
	return parseAngle(w[0])
}

// ------------------------------------------------------------- writing --

// shapeText is a length as shapes' computed values have it (a mix with
// 0% stays one).
func (l Length) shapeText() string {
	if l.Kind != Fixed || l.expr != nil {
		return l.String()
	}
	x, p := Num(float64(l.Px))+"px", Num(float64(l.Pct))+"%"
	switch {
	case !l.HasPct():
		return x
	case l.Px == 0:
		return p
	case l.Px < 0:
		return "calc(" + p + " - " + Num(-float64(l.Px)) + "px)"
	}
	return "calc(" + p + " + " + x + ")"
}

func (a ShapeArg) text(said bool) string {
	if said && a.said != nil {
		return shapeSaid(a.said)
	}
	return a.shapeText()
}

func (p ShapePoint) text(said bool) string {
	if said && p.said != "" {
		return p.said
	}
	return p.X.text(said) + " " + p.Y.text(said)
}

// four is four sides' or corners' values, in as few as say the same.
func four(as [4]ShapeArg, said bool) string {
	var v [4]string
	for i, a := range as {
		v[i] = a.text(said)
	}
	n := 4
	if v[3] == v[1] {
		if n = 3; v[2] == v[0] {
			if n = 2; v[1] == v[0] {
				n = 1
			}
		}
	}
	return strings.Join(v[:n], " ")
}

// text is the shape as specified (said), or computed.
func (s *Shape) text(said bool) string {
	out := s.own(said)
	if s.Box != "" {
		if out != "" {
			out += " "
		}
		return out + s.Box
	}
	if out == "" {
		return "border-box"
	}
	return out
}

func (s *Shape) own(said bool) string {
	switch s.Kind {
	case "rect", "xywh":
		if !said {
			return s.asInset().own(false)
		}
	case "box":
		return ""
	}
	var in []string
	switch s.Kind {
	case "inset", "rect", "xywh":
		if s.Kind == "inset" {
			in = append(in, four(s.Sides, said))
		} else {
			for _, a := range s.Sides {
				in = append(in, a.text(said))
			}
		}
		if x, y := four(s.Corners[0], said), four(s.Corners[1], said); x != y {
			in = append(in, "round", x, "/", y)
		} else if x != "0px" {
			in = append(in, "round", x)
		}
	case "circle", "ellipse":
		n := 1
		if s.Kind == "ellipse" {
			n = 2
		}
		if s.Side[0] != "closest-side" || n == 2 && s.Side[1] != "closest-side" {
			for i := range n {
				if s.Side[i] != "" {
					in = append(in, s.Side[i])
				} else {
					in = append(in, s.R[i].text(said))
				}
			}
		}
		if s.HasAt {
			in = append(in, "at", s.At.text(said))
		}
	case "polygon":
		var head, parts []string
		if s.EvenOdd {
			head = append(head, "evenodd")
		}
		if r := s.Round.text(said); r != "0px" {
			head = append(head, "round", r)
		}
		if head != nil {
			parts = append(parts, strings.Join(head, " "))
		}
		for _, p := range s.Points {
			parts = append(parts, p.text(said))
		}
		in = []string{strings.Join(parts, ", ")}
	case "path":
		cs := s.path
		if !said {
			cs = absolutePath(cs)
		}
		t := strings.TrimPrefix(pathText(cs), "path(")
		if s.EvenOdd {
			t = "evenodd, " + t
		}
		return "path(" + t
	case "shape":
		head := "from " + s.Points[0].text(said)
		if s.EvenOdd {
			head = "evenodd " + head
		}
		parts := []string{head}
		for i := range s.Cmds {
			parts = append(parts, s.Cmds[i].text(said))
		}
		in = []string{strings.Join(parts, ", ")}
	}
	return s.Kind + "(" + strings.Join(in, " ") + ")"
}

func (m *ShapeCmd) text(said bool) string {
	if m.Op == "close" {
		return m.Op
	}
	out := m.Op + " to "
	if m.By {
		out = m.Op + " by "
	}
	switch m.Op {
	case "hline":
		return out + m.To.X.text(said)
	case "vline":
		return out + m.To.Y.text(said)
	}
	out += m.To.text(said)
	for i := range m.Ctl {
		if i == 0 {
			out += " with "
		} else {
			out += " / "
		}
		out += m.C[i].text(said)
		if m.From[i] != "" {
			out += " from " + m.From[i]
		}
	}
	if m.Op != "arc" {
		return out
	}
	out += " of " + m.R[0].text(said)
	if !m.One {
		out += " " + m.R[1].text(said)
	}
	if m.Cw {
		out += " cw"
	}
	if m.Large {
		out += " large"
	}
	if m.Rotate != 0 {
		if said {
			return out + " rotate " + shapeSaid(m.angle)
		}
		out += " rotate " + Num(m.Rotate) + "deg"
	}
	return out
}

// fromFar is 100% less the lengths.
func fromFar(ls ...Length) Length {
	out := Pct(100)
	for _, l := range ls {
		if out.expr == nil && l.expr == nil {
			out = Length{Px: out.Px - l.Px, Pct: out.Pct - l.Pct, pct: true}
			continue
		}
		e := weighted(out.lengthExpr(), l.lengthExpr(), 1, -1)
		if v, ok := e.fold(); ok {
			out = Length{Px: float32(used(v.px, farthest)), Pct: float32(v.pct), pct: true}
		} else {
			out = Length{expr: e}
		}
	}
	return out
}

// asInset is a rect() or xywh() as the inset() it computes to.
func (s *Shape) asInset() *Shape {
	if s.Kind != "rect" && s.Kind != "xywh" {
		return s
	}
	o, a := *s, s.Sides
	o.Kind = "inset"
	if s.Kind == "xywh" {
		o.Sides = [4]ShapeArg{a[1], {Length: fromFar(a[0].Length, a[2].Length)}, {Length: fromFar(a[1].Length, a[3].Length)}, a[0]}
		return &o
	}
	for i := range 4 {
		switch {
		case a[i].Kind == Auto:
			o.Sides[i] = ShapeArg{Length: Pct(0)}
		case i == 1 || i == 2:
			o.Sides[i] = ShapeArg{Length: fromFar(a[i].Length)}
		}
	}
	return &o
}

// ------------------------------------------------------------ blending --

// blendShapes blends two computed clip-paths, if they're alike.
func blendShapes(a, b *Shape, t float64) (*Shape, bool) {
	a, b = a.asInset(), b.asInset()
	if a.Kind != b.Kind || a.Box != b.Box || a.EvenOdd != b.EvenOdd || a.Kind == "box" ||
		len(a.Points) != len(b.Points) || len(a.Cmds) != len(b.Cmds) || a.Side != b.Side {
		return nil, false
	}
	ok := true
	arg := func(x, y ShapeArg, pos bool) ShapeArg {
		l, good := blendLength(x.Length, y.Length, t)
		if ok = ok && good; pos {
			l = l.atLeast0()
		}
		return ShapeArg{Length: l}
	}
	pt := func(x, y ShapePoint) ShapePoint { return ShapePoint{X: arg(x.X, y.X, false), Y: arg(x.Y, y.Y, false)} }
	o := &Shape{Kind: a.Kind, Box: a.Box, EvenOdd: a.EvenOdd, Side: a.Side}
	switch a.Kind {
	case "inset":
		for i := range 4 {
			o.Sides[i] = arg(a.Sides[i], b.Sides[i], false)
			o.Corners[0][i], o.Corners[1][i] = arg(a.Corners[0][i], b.Corners[0][i], true), arg(a.Corners[1][i], b.Corners[1][i], true)
		}
	case "circle", "ellipse":
		if a.Side[0] != "" || a.Kind == "ellipse" && a.Side[1] != "" {
			return nil, false // (a side's distance doesn't blend)
		}
		o.R = [2]ShapeArg{arg(a.R[0], b.R[0], true), arg(a.R[1], b.R[1], true)}
		o.At, o.HasAt = pt(a.At, b.At), a.HasAt || b.HasAt
	case "path":
		if len(a.path) != len(b.path) {
			return nil, false
		}
		v, good := blendPaths(css.Tokenize(pathText(a.path)), css.Tokenize(pathText(b.path)), t)
		if !good {
			return nil, false
		}
		in, _ := css.Block(v, 0)
		o.path, ok = parsePathData(css.TrimWS(in)[0].Value)
	default:
		o.Round = arg(a.Round, b.Round, true)
		for i := range a.Points {
			o.Points = append(o.Points, pt(a.Points[i], b.Points[i]))
		}
		for i := range a.Cmds {
			x, y := &a.Cmds[i], &b.Cmds[i]
			if x.Op != y.Op || x.By != y.By || x.Ctl != y.Ctl || x.From != y.From {
				return nil, false
			}
			m := *x
			m.To = pt(x.To, y.To)
			for j := range m.Ctl {
				m.C[j] = pt(x.C[j], y.C[j])
			}
			if m.Op == "arc" {
				m.R = [2]ShapeArg{arg(x.R[0], y.R[0], false), arg(x.R[1], y.R[1], false)}
				m.One = x.One && y.One
				m.Rotate = mix(x.Rotate, y.Rotate, t)
				flag := func(p, q bool) bool {
					n := map[bool]float64{true: 1}
					return p == q && p || p != q && (math.IsInf(t, 0) || mix(n[p], n[q], t) > 0)
				}
				m.Cw, m.Large = flag(x.Cw, y.Cw), flag(x.Large, y.Large)
			}
			o.Cmds = append(o.Cmds, m)
		}
	}
	return o, ok
}

// asShape is a path() as the shape() that draws the same (z: the page's
// zoom), if it can be.
func (s *Shape) asShape(z float64) (*Shape, bool) {
	if s.Kind != "path" {
		return s, true
	}
	o := &Shape{Kind: "shape", Box: s.Box, EvenOdd: s.EvenOdd}
	at := func(c *pathCmd, i int) ShapePoint {
		return ShapePoint{X: ShapeArg{Length: Px(float32(c.a[i] * z))}, Y: ShapeArg{Length: Px(float32(c.a[i+1] * z))}}
	}
	for i := range s.path {
		c := &s.path[i]
		if i == 0 {
			if c.op|0x20 != 'm' {
				return nil, false
			}
			o.Points = []ShapePoint{at(c, 0)}
			continue
		}
		m := ShapeCmd{By: c.op >= 'a'}
		switch c.op | 0x20 {
		case 'z':
			m = ShapeCmd{Op: "close"}
		case 'm':
			m.Op, m.To = "move", at(c, 0)
		case 'l':
			m.Op, m.To = "line", at(c, 0)
		case 't':
			m.Op, m.To = "smooth", at(c, 0)
		case 'h':
			m.Op, m.To.X.Length = "hline", Px(float32(c.a[0]*z))
		case 'v':
			m.Op, m.To.Y.Length = "vline", Px(float32(c.a[0]*z))
		case 'q':
			m.Op, m.Ctl, m.C[0], m.To = "curve", 1, at(c, 0), at(c, 2)
		case 's':
			m.Op, m.Ctl, m.C[0], m.To = "smooth", 1, at(c, 0), at(c, 2)
		case 'c':
			m.Op, m.Ctl, m.C[0], m.C[1], m.To = "curve", 2, at(c, 0), at(c, 2), at(c, 4)
		case 'a':
			r := at(c, 0)
			m.Op, m.R, m.Rotate, m.Large, m.Cw, m.To = "arc", [2]ShapeArg{r.X, r.Y}, c.a[2], c.a[3] != 0, c.a[4] != 0, at(c, 5)
		}
		o.Cmds = append(o.Cmds, m)
	}
	return o, len(o.Points) > 0
}

func init() {
	blenders["clip-path"] = blender{func(s *Style) any { return textOf(s, "clip-path") }, func(dst, a, b *Style, t float64) bool {
		x, y, z := a.ClipShape, b.ClipShape, float64(dst.EffectiveZoom())
		if x == nil || y == nil {
			return false
		}
		if x.Kind != y.Kind && (x.Kind == "shape" || y.Kind == "shape") {
			var ok1, ok2 bool
			x, ok1 = x.asShape(z)
			y, ok2 = y.asShape(z)
			if !ok1 || !ok2 {
				return false
			}
		}
		sh, ok := blendShapes(x, y, t)
		if ok {
			dst.ClipShape, dst.ClipPath = sh, css.Tokenize(unzoom(sh.text(false), float32(z)))
		}
		return ok
	}}
}

// ParseClipPath reads a computed clip-path's basic shape or box.
func ParseClipPath(v []css.Token) (*Shape, bool) {
	c := &computer{s: &Style{}, parent: &Style{}, u: units{em: 16, rem: 16, zoom: 1}}
	sh, ok := c.clipPathOf(v)
	if !ok {
		return nil, false
	}
	return sh.asInset(), true
}

// String is the shape as a computed value.
func (s *Shape) String() string { return s.text(false) }

// ------------------------------------------------------------- outline --

// ellipseRadii are a circle's or ellipse's radii in a w×h box.
func (s *Shape) ellipseRadii(w, h float64) (rx, ry float64) {
	cx, cy := float64(s.At.X.Resolve(float32(w))), float64(s.At.Y.Resolve(float32(h)))
	near := [2]float64{min(math.Abs(cx), math.Abs(w-cx)), min(math.Abs(cy), math.Abs(h-cy))}
	far := [2]float64{max(math.Abs(cx), math.Abs(w-cx)), max(math.Abs(cy), math.Abs(h-cy))}
	nearest, furthest := math.Hypot(near[0], near[1]), math.Hypot(far[0], far[1]) // (corners, for both axes)
	base := [2]float64{w, h}
	if s.Kind == "circle" {
		near[0], far[0], base[0] = min(near[0], near[1]), max(far[0], far[1]), math.Hypot(w, h)/math.Sqrt2
	}
	var r [2]float64
	for i := range 2 {
		switch s.Side[i] {
		case "closest-corner":
			r[i] = nearest
		case "farthest-corner":
			r[i] = furthest
		case "closest-side":
			r[i] = near[i]
		case "farthest-side":
			r[i] = far[i]
		default:
			r[i] = float64(s.R[i].Resolve(float32(base[i])))
		}
	}
	if s.Kind == "circle" {
		r[1] = r[0]
	}
	return r[0], r[1]
}

// Radii are a circle's or ellipse's radii in a w×h box.
func (s *Shape) Radii(w, h float64) (rx, ry float64) { return s.ellipseRadii(w, h) }

// Path is the shape's outline in a w×h reference box, as SVG path data
// ("" encloses nothing). k scales a path()'s numbers (the page's zoom).
func (s *Shape) Path(w, h float32, k float64) string {
	var b strings.Builder
	put := func(op string, v ...float64) {
		b.WriteString(op)
		for _, x := range v {
			fmt.Fprintf(&b, " %.4f", x)
		}
		b.WriteByte(' ')
	}
	at := func(p ShapePoint) (float64, float64) { return float64(p.X.Resolve(w)), float64(p.Y.Resolve(h)) }
	switch s.Kind {
	case "inset", "rect", "xywh":
		s = s.asInset()
		t, r := s.Sides[0].Resolve(h), s.Sides[1].Resolve(w)
		x0, y0 := float64(s.Sides[3].Resolve(w)), float64(t)
		x1, y1 := float64(w-r), float64(h-s.Sides[2].Resolve(h))
		// (insets past each other meet in proportion)
		if x1 < x0 || y1 < y0 {
			return ""
		}
		var rs [4][2]float64
		f := 1.0
		for i := range 4 {
			rs[i] = [2]float64{max(0, float64(s.Corners[0][i].Resolve(w))), max(0, float64(s.Corners[1][i].Resolve(h)))}
			if rs[i][0] == 0 || rs[i][1] == 0 {
				rs[i] = [2]float64{}
			}
		}
		for _, e := range [4][2]float64{{rs[0][0] + rs[1][0], x1 - x0}, {rs[3][0] + rs[2][0], x1 - x0}, {rs[0][1] + rs[3][1], y1 - y0}, {rs[1][1] + rs[2][1], y1 - y0}} {
			if e[0] > e[1] {
				f = min(f, e[1]/e[0])
			}
		}
		for i := range rs {
			rs[i][0], rs[i][1] = rs[i][0]*f, rs[i][1]*f
		}
		corner := func(i int, x, y float64) {
			if rs[i][0] > 0 {
				put("A", rs[i][0], rs[i][1], 0)
				fmt.Fprintf(&b, "0 1 %.4f %.4f ", x, y)
			}
		}
		put("M", x0+rs[0][0], y0)
		put("L", x1-rs[1][0], y0)
		corner(1, x1, y0+rs[1][1])
		put("L", x1, y1-rs[2][1])
		corner(2, x1-rs[2][0], y1)
		put("L", x0+rs[3][0], y1)
		corner(3, x0, y1-rs[3][1])
		put("L", x0, y0+rs[0][1])
		corner(0, x0+rs[0][0], y0)
		put("Z")
	case "circle", "ellipse":
		cx, cy := at(s.At)
		rx, ry := s.ellipseRadii(float64(w), float64(h))
		if rx <= 0 || ry <= 0 {
			return ""
		}
		put("M", cx+rx, cy)
		for _, x := range []float64{cx - rx, cx + rx} {
			put("A", rx, ry, 0)
			fmt.Fprintf(&b, "0 1 %.4f %.4f ", x, cy)
		}
		put("Z")
	case "polygon":
		ps := make([][2]float64, len(s.Points))
		for i, p := range s.Points {
			ps[i][0], ps[i][1] = at(p)
		}
		roundedPolygon(put, ps, float64(s.Round.Resolve(0)))
	case "path":
		for _, c := range absolutePath(s.path) {
			for i := range pathArgs(c.op) {
				if c.op != 'A' || i < 2 || i > 4 {
					c.a[i] *= k
				}
			}
			if c.op == 'A' {
				fmt.Fprintf(&b, "A %.4f %.4f %.4f %.0f %.0f %.4f %.4f ", c.a[0], c.a[1], c.a[2], c.a[3], c.a[4], c.a[5], c.a[6])
				continue
			}
			put(string(c.op), c.a[:pathArgs(c.op)]...)
		}
	case "shape":
		x, y := at(s.Points[0])
		sx, sy := x, y
		put("M", x, y)
		for i := range s.Cmds {
			m := &s.Cmds[i]
			if m.Op == "close" {
				put("Z")
				x, y = sx, sy
				continue
			}
			tx, ty := at(m.To)
			if m.By || m.Op == "vline" {
				tx += x
			}
			if m.By || m.Op == "hline" {
				ty += y
			}
			var c [2][2]float64
			for j := range m.Ctl {
				cx, cy := at(m.C[j])
				switch from := m.From[j]; {
				case from == "end":
					cx, cy = cx+tx, cy+ty
				case from == "start" || from == "" && m.By:
					cx, cy = cx+x, cy+y
				}
				c[j] = [2]float64{cx, cy}
			}
			switch {
			case m.Op == "move":
				put("M", tx, ty)
				sx, sy = tx, ty
			case m.Op == "curve" && m.Ctl == 2:
				put("C", c[0][0], c[0][1], c[1][0], c[1][1], tx, ty)
			case m.Op == "curve":
				put("Q", c[0][0], c[0][1], tx, ty)
			case m.Op == "smooth" && m.Ctl == 1:
				put("S", c[0][0], c[0][1], tx, ty)
			case m.Op == "smooth":
				put("T", tx, ty)
			case m.Op == "arc":
				bw, bh := w, h
				if m.One {
					bw = float32(math.Hypot(float64(w), float64(h)) / math.Sqrt2)
					bh = bw
				}
				bit := map[bool]int{true: 1}
				fmt.Fprintf(&b, "A %.4f %.4f %.4f %d %d %.4f %.4f ", math.Abs(float64(m.R[0].Resolve(bw))), math.Abs(float64(m.R[1].Resolve(bh))),
					m.Rotate, bit[m.Large], bit[m.Cw], tx, ty)
			default:
				put("L", tx, ty)
			}
			x, y = tx, ty
		}
	}
	return b.String()
}

// roundedPolygon writes a polygon with its corners rounded to radius r (as
// far as its sides have room).
func roundedPolygon(put func(string, ...float64), ps [][2]float64, r float64) {
	n := len(ps)
	op := "M"
	for i, p := range ps {
		a, b := ps[(i+n-1)%n], ps[(i+1)%n]
		ax, ay, bx, by := a[0]-p[0], a[1]-p[1], b[0]-p[0], b[1]-p[1]
		la, lb := math.Hypot(ax, ay), math.Hypot(bx, by)
		if r <= 0 || la == 0 || lb == 0 {
			put(op, p[0], p[1])
			op = "L"
			continue
		}
		half := math.Acos(max(-1, min(1, (ax*bx+ay*by)/(la*lb)))) / 2
		d := min(r/math.Tan(max(half, 1e-6)), la/2, lb/2)
		put(op, p[0]+ax/la*d, p[1]+ay/la*d)
		op = "L"
		if half < math.Pi/2-1e-6 {
			// (the arc, near enough, as a cubic)
			t := 1 - 4.0/3*math.Tan((math.Pi/2-half)/2)*math.Tan(half)
			put("C", p[0]+ax/la*d*t, p[1]+ay/la*d*t, p[0]+bx/lb*d*t, p[1]+by/lb*d*t, p[0]+bx/lb*d, p[1]+by/lb*d)
		}
	}
	put("Z")
}

// ------------------------------------------------------------ the rest --

// clipSides are clip: rect()'s four values.
func (c *computer) clipSides(v []css.Token) (out [4]ShapeArg, ok bool) {
	v = css.TrimWS(v)
	if len(v) == 0 || v[0].Kind != css.Function || !strings.EqualFold(v[0].Value, "rect") {
		return out, false
	}
	inner, end := css.Block(v, 0)
	if end != len(v) {
		return out, false
	}
	parts := css.SplitTop(inner, css.Comma)
	if len(parts) == 1 {
		parts = words(parts[0])
	}
	if len(parts) != 4 {
		return out, false
	}
	for i, p := range parts {
		p = css.TrimWS(p)
		if len(words(p)) != 1 {
			return out, false
		}
		if kw(p) == "auto" {
			out[i] = ShapeArg{Length{Kind: Auto}, p}
			continue
		}
		if out[i], ok = c.shapeArg(p, allowNeg); !ok {
			return out, false
		}
	}
	return out, true
}

func clipText(as [4]ShapeArg, said bool) string {
	return "rect(" + as[0].text(said) + ", " + as[1].text(said) + ", " + as[2].text(said) + ", " + as[3].text(said) + ")"
}

func blendClip(a, b []css.Token, t float64) ([]css.Token, bool) {
	c := &computer{s: &Style{}, parent: &Style{}, u: units{em: 16, rem: 16, zoom: 1}}
	x, ok1 := c.clipSides(a)
	y, ok2 := c.clipSides(b)
	if !ok1 || !ok2 {
		return nil, false
	}
	for i := range x {
		if x[i].Kind == Auto && y[i].Kind == Auto {
			continue
		}
		l, ok := blendLength(x[i].Length, y[i].Length, t)
		if !ok {
			return nil, false
		}
		x[i].Length = l
	}
	return css.Tokenize(clipText(x, false)), true
}

// unzoomed is computed tokens with their pixels as written.
func (c *computer) unzoomed(text string) []css.Token {
	return css.Tokenize(unzoom(text, float32(c.u.z(1))))
}

// clips works out clip-path and clip.
func (c *computer) clips() {
	s := c.s
	s.ClipRect, s.ClipShape = nil, nil
	if v := css.TrimWS(s.ClipPath); len(v) > 0 {
		if u, ok := svgURL(c, v); ok {
			s.ClipPath = css.Tokenize(u)
		} else if sh, ok := c.clipPathOf(v); ok {
			s.ClipShape = sh.asInset()
			s.ClipPath = c.unzoomed(sh.text(false))
		}
	}
	if len(s.Clip) > 0 {
		if r, ok := c.clipSides(s.Clip); ok {
			s.Clip = c.unzoomed(clipText(r, false))
			if s.OutOfFlow() {
				s.ClipRect = &[4]Length{r[0].Length, r[1].Length, r[2].Length, r[3].Length}
			}
		}
	}
}

// strictly makes a property kept as tokens refuse what isn't one of its
// values, and write those as specified.
func strictly(name string, read func(c *computer, v []css.Token) (string, bool)) {
	p := props[name]
	set := p.apply
	p.apply = func(c *computer, v []css.Token) bool {
		if _, ok := read(c, css.TrimWS(v)); !ok {
			return false
		}
		return set(c, v)
	}
	canonical[name] = func(v []css.Token) (string, bool) {
		return read(&computer{s: &Style{}, parent: &Style{}, u: units{em: 16, rem: 16, zoom: 1}}, css.TrimWS(v))
	}
}

func init() {
	strictly("clip-path", func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "none" {
			return "none", true
		}
		if _, ok := svgURL(&computer{}, v); ok {
			return shapeSaid(v), true
		}
		sh, ok := c.clipPathOf(v)
		if !ok {
			return "", false
		}
		return sh.text(true), true
	})
	strictly("clip", func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "auto" {
			return "auto", true
		}
		r, ok := c.clipSides(v)
		if !ok {
			return "", false
		}
		return clipText(r, true), true
	})
	filter := func(c *computer, v []css.Token) (string, bool) {
		if kw(v) == "none" {
			return "none", true
		}
		if fs, ok := c.filters(v); !ok || len(fs) == 0 {
			return "", false
		}
		// (more than all of an effect that has an all: all of it)
		out := slices.Clone(v)
		for i, t := range v {
			if t.Kind != css.Function || !filterAll[strings.ToLower(t.Value)] {
				continue
			}
			in, end := css.Block(v, i)
			if in = css.TrimWS(in); len(in) == 1 {
				for j := i + 1; j < end; j++ {
					switch {
					case out[j].Kind == css.Number:
						out[j].Num = min(1, out[j].Num)
					case out[j].Kind == css.Percentage:
						out[j].Num = min(100, out[j].Num)
					}
				}
			}
		}
		n := normalizer{zero: true}
		n.tokens(out)
		return strings.TrimSpace(n.sb.String()), true
	}
	strictly("filter", filter)
	strictly("backdrop-filter", filter)
}

// filterAll are the filters whose amounts go no further than all.
var filterAll = map[string]bool{"grayscale": true, "invert": true, "opacity": true, "sepia": true}
