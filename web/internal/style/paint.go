package style

import (
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Painting values parsed for painting: gradients, transforms, filters
// and clip-path, with their lengths in px (percentages kept, for the box
// they're of).

// Gradient is a parsed gradient image.
type Gradient struct {
	Kind      string // linear radial conic
	Repeating bool
	// Linear: the angle (radians, 0 up, clockwise), or with Corner a
	// side or corner ("to right": {1, 0}; "to top left": {-1, -1}).
	Angle  float64
	Corner [2]int
	// Radial: a circle or an ellipse, sized by a keyword
	// (closest-side, closest-corner, farthest-side, farthest-corner) or
	// by RX, RY; centred at PosX, PosY. Conic: from Angle round PosX,
	// PosY.
	Circle     bool
	Size       string
	RX, RY     Length
	PosX, PosY Length
	Stops      []Stop
	// The space it's blended in, and which way hues go (method: said).
	space  space
	hue    string
	method bool
}

// Legacy says whether g is blended in sRGB, as gradients of the old
// colour syntaxes are unless they say otherwise.
func (g *Gradient) Legacy() bool {
	if g.method {
		return g.space == spRGB
	}
	for _, s := range g.Stops {
		if _, wide := s.Color.spaced(); wide && !s.Hint {
			return false
		}
	}
	return true
}

// Mix is t of the way from a to b, as g blends them.
func (g *Gradient) Mix(a, b Color, t float64) Color {
	sp, how := g.space, g.hue
	if !g.method {
		sp = spOklab
	}
	p, _ := a.spaced()
	q, _ := b.spaced()
	return lerpSpaced(p, q, t, sp, how).legacy()
}

// angle reads an angle: a dimension, a plain 0 or a calculation.
func (c *computer) angle(w []css.Token) (float64, bool) {
	if len(w) == 1 {
		return parseAngle(w[0])
	}
	if len(w) == 0 || w[0].Kind != css.Function {
		return 0, false
	}
	e, ok := c.u.parseMath(w)
	if !ok || e.kind() != kAngle {
		return 0, false
	}
	v, ok := e.fold()
	return turn(v.n), ok
}

// Stop is a colour stop: a colour and maybe where it is (along the
// gradient line; for conic gradients a percentage of a turn), or a
// colour hint (Hint: where the midpoint between two stops is).
type Stop struct {
	Color  Color
	Pos    Length
	HasPos bool
	Hint   bool
}

// gradient parses a gradient function's tokens.
func (c *computer) gradient(v []css.Token) *Gradient {
	if len(v) == 0 || v[0].Kind != css.Function {
		return nil
	}
	name := strings.ToLower(v[0].Value)
	name = strings.TrimPrefix(name, "-webkit-")
	g := &Gradient{PosX: Pct(50), PosY: Pct(50), Size: "farthest-corner"}
	if strings.HasPrefix(name, "repeating-") {
		g.Repeating, name = true, strings.TrimPrefix(name, "repeating-")
	}
	switch name {
	case "linear-gradient":
		g.Kind, g.Angle = "linear", math.Pi
	case "radial-gradient":
		g.Kind = "radial"
	case "conic-gradient":
		g.Kind = "conic"
	default:
		return nil
	}
	inner, _ := css.Block(v, 0)
	parts := css.SplitTop(inner, css.Comma)
	if len(parts) == 0 {
		return nil
	}
	first := words(css.TrimWS(parts[0]))
	if c.gradientShape(g, first, v[0].Value) {
		parts = parts[1:]
	}
	for _, p := range parts {
		ws := words(css.TrimWS(p))
		if len(ws) == 0 {
			return nil
		}
		// A hint: a lone position.
		if len(ws) == 1 {
			if l, ok := c.stopPos(ws[0], g.Kind); ok {
				g.Stops = append(g.Stops, Stop{Pos: l, HasPos: true, Hint: true})
				continue
			}
		}
		var col Color
		var poss []Length
		found := false
		for _, w := range ws {
			if l, ok := c.stopPos(w, g.Kind); ok {
				poss = append(poss, l)
				continue
			}
			cl, ok := parseColor(w, c.cc)
			if !ok || found {
				return nil
			}
			col, found = cl, true
		}
		if !found || len(poss) > 2 {
			return nil
		}
		if len(poss) == 0 {
			g.Stops = append(g.Stops, Stop{Color: col})
		}
		for _, l := range poss {
			g.Stops = append(g.Stops, Stop{Color: col, Pos: l, HasPos: true})
		}
	}
	// (a hint goes between two colours)
	n := len(g.Stops)
	if n == 0 || g.Stops[0].Hint || g.Stops[n-1].Hint {
		return nil
	}
	for i := 1; i < n; i++ {
		if g.Stops[i].Hint && g.Stops[i-1].Hint {
			return nil
		}
	}
	return g
}

// stopPos reads a colour stop's position: a length or percentage (or for
// conic gradients an angle, as a percentage of a turn).
func (c *computer) stopPos(w []css.Token, kind string) (Length, bool) {
	if kind == "conic" {
		turns := *c
		turns.u.pctTurn = true
		if a, ok := turns.angle(w); ok {
			return Pct(float32(a / 360 * 100)), true
		}
	}
	return c.u.parseLength(w, allowPct|allowNeg)
}

// gradientShape reads a gradient's first argument when it isn't a colour
// stop: its direction, or shape and position. fn is the function's name
// as written (-webkit- gradients' angles go the other way).
func (c *computer) gradientShape(g *Gradient, ws [][]css.Token, fn string) bool {
	if len(ws) == 0 {
		return false
	}
	legacy := strings.HasPrefix(strings.ToLower(fn), "-webkit-")
	// Its interpolation method, before or after the rest.
	for i, w := range ws {
		if kw(w) != "in" || legacy {
			continue
		}
		n := min(2, len(ws)-i)
		if i+3 < len(ws) && kw(ws[i+3]) == "hue" {
			n = 4
		}
		sp, how, ok := mixMethod(ws[i : i+n])
		if !ok || i > 0 && i+n < len(ws) {
			return false
		}
		g.space, g.hue, g.method = sp, how, true
		ws = append(ws[:i:i], ws[i+n:]...)
		if len(ws) == 0 {
			return true
		}
		break
	}
	switch g.Kind {
	case "linear":
		if len(ws) == 1 {
			if a, ok := c.angle(ws[0]); ok {
				if legacy {
					a = 90 - a
				}
				g.Angle = a * math.Pi / 180
				return true
			}
		}
		i := 0
		if ws[0][0].IsIdent("to") {
			i = 1
		} else if !legacy {
			return false
		}
		var dx, dy int
		for _, w := range ws[i:] {
			if len(w) != 1 || w[0].Kind != css.Ident {
				return false
			}
			k := strings.ToLower(w[0].Value)
			if across := k == "left" || k == "right"; across && dx != 0 || !across && dy != 0 {
				return false
			}
			switch k {
			case "left":
				dx = -1
			case "right":
				dx = 1
			case "top":
				dy = -1
			case "bottom":
				dy = 1
			default:
				return false
			}
		}
		if legacy { // -webkit-linear-gradient(left, ...) starts there
			dx, dy = -dx, -dy
		}
		if dx == 0 && dy == 0 {
			return false
		}
		g.Corner = [2]int{dx, dy}
		return true
	case "conic":
		ok := false
		for i := 0; i < len(ws); i++ {
			switch {
			case ws[i][0].IsIdent("from") && i+1 < len(ws):
				a, good := c.angle(ws[i+1])
				if !good {
					return false
				}
				g.Angle, ok = a*math.Pi/180, true
				i++
			case ws[i][0].IsIdent("at"):
				x, y, good := c.exactly(joinWords(ws[i+1:]))
				if !good {
					return false
				}
				g.PosX, g.PosY, ok = x, y, true
				i = len(ws)
			default:
				return false
			}
		}
		return ok
	}
	// Radial: [shape || size] [at position].
	ok := false
	explicit := 0
	ellipse, named, pct := false, false, false
	// A circle has one radius (not a percentage), an ellipse two.
	fits := func() bool {
		return !(explicit > 0 && named || explicit > 2 || g.Circle && (explicit > 1 || pct) || explicit == 1 && (ellipse || pct))
	}
	for i := 0; i < len(ws); i++ {
		w := ws[i]
		if len(w) == 1 && w[0].Kind == css.Ident {
			switch k := strings.ToLower(w[0].Value); k {
			case "circle":
				g.Circle, ok = true, true
				continue
			case "ellipse":
				ellipse, ok = true, true
				continue
			case "closest-side", "closest-corner", "farthest-side", "farthest-corner", "contain", "cover":
				switch k {
				case "contain":
					k = "closest-side"
				case "cover":
					k = "farthest-corner"
				}
				g.Size, ok, named = k, true, true
				continue
			case "at":
				x, y, good := c.exactly(joinWords(ws[i+1:]))
				if !good {
					return false
				}
				if !fits() {
					return false
				}
				if explicit == 1 {
					g.Circle = true
				}
				g.PosX, g.PosY = x, y
				return true
			}
		}
		l, good := c.u.parseLength(w, allowPct)
		if !good {
			if legacy && i == 0 {
				// -webkit-radial-gradient(position, shape size, ...).
				x, y, good := c.position(w)
				if good {
					g.PosX, g.PosY, ok = x, y, true
					continue
				}
			}
			return false
		}
		pct = pct || l.HasPct()
		if l.Kind == Fixed && !l.HasPct() {
			l.Px = max(0, l.Px) // (a calc()'s)
		}
		if explicit == 0 {
			g.RX, g.RY = l, l
		} else {
			g.RY = l
		}
		explicit++
		g.Size, ok = "", true
	}
	if !fits() {
		return false
	}
	if explicit == 1 && !g.Circle {
		g.Circle = true
	}
	return ok
}

func joinWords(ws [][]css.Token) []css.Token {
	return join(ws)
}

// TransformFn is one transform function, with its arguments: lengths
// (translations, which may be percentages of the box) and numbers
// (angles in radians, scales, a matrix's values):
//   - translate: L x, y; N[0] z (px)
//   - scale: N x, y, z
//   - rotate: N[0] (about z)
//   - rotate3d: N[0:3] the axis, N[3] the angle
//   - skew: N x, y
//   - matrix: N[0:6]; matrix3d: N[0:16] (by columns)
//   - perspective: N[0] the distance (px; 0 for none)
type TransformFn struct {
	Name string
	L    [2]Length
	N    [16]float64
	// Skew is skewx or skewy for those (which don't interpolate with
	// each other, nor with skew()).
	Skew string
	// In3D: it's one of the 3D functions (translateZ(), rotateX()…), if
	// only to say so.
	In3D bool
}

// transformArgs are the most arguments each takes.
var transformArgs = map[string]int{
	"translate": 2, "translatex": 1, "translatey": 1, "translatez": 1, "translate3d": 3,
	"scale": 2, "scalex": 1, "scaley": 1, "scalez": 1, "scale3d": 3,
	"rotate": 1, "rotatex": 1, "rotatey": 1, "rotatez": 1, "rotate3d": 4,
	"skew": 2, "skewx": 1, "skewy": 1, "matrix": 6, "matrix3d": 16, "perspective": 1,
}

// transforms parses transform's functions (nil for none, or any it
// doesn't know).
func (c *computer) transforms(v []css.Token) []TransformFn {
	if len(v) == 0 || kw(v) == "none" {
		return nil
	}
	var out []TransformFn
	for _, w := range words(css.TrimWS(v)) {
		if w[0].Kind != css.Function {
			return nil
		}
		inner, _ := css.Block(w, 0)
		args := css.SplitTop(inner, css.Comma)
		for i := range args {
			args[i] = css.TrimWS(args[i])
		}
		if n := transformArgs[strings.ToLower(w[0].Value)]; len(args) > n || len(args) == 0 || slices.ContainsFunc(args, func(a []css.Token) bool { return len(a) == 0 }) {
			return nil
		}
		num := func(i int, def float64) (float64, bool) {
			if i >= len(args) {
				return def, true
			}
			if len(args[i]) == 1 && args[i][0].Kind == css.Percentage {
				return args[i][0].Num / 100, true
			}
			if n, ok := c.u.parseNumber(args[i]); ok {
				return n, true
			}
			if l, ok := c.u.parseLength(args[i], allowPct|allowNeg); ok && l.HasPct() && l.Px == 0 && l.expr == nil {
				return float64(l.Pct) / 100, true // (a percentage, calculated)
			}
			return 0, false
		}
		ang := func(i int) (float64, bool) {
			if i >= len(args) {
				return 0, true
			}
			a, ok := c.angle(args[i])
			return a * math.Pi / 180, ok
		}
		ln := func(i int) (Length, bool) {
			if i >= len(args) {
				return Px(0), true
			}
			return c.u.parseLength(args[i], allowPct|allowNeg)
		}
		f, name := TransformFn{}, strings.ToLower(w[0].Value)
		switch name {
		case "translatez", "translate3d", "scalez", "scale3d", "rotatex", "rotatey", "rotate3d", "matrix3d", "perspective":
			f.In3D = true
		}
		ok := true
		switch name {
		case "translate", "translatex", "translatey", "translate3d":
			f.Name = "translate"
			var a, b Length
			var ok1, ok2 bool
			switch name {
			case "translatey":
				a, ok1 = Px(0), true
				b, ok2 = ln(0)
			default:
				a, ok1 = ln(0)
				b, ok2 = ln(1)
				if name == "translatex" {
					b = Px(0)
				}
			}
			f.L, ok = [2]Length{a, b}, ok1 && ok2
			if name == "translate3d" {
				z, ok3 := c.u.parseLength(args[min(2, len(args)-1)], allowNeg)
				f.N[0], ok = float64(z.Resolve(0)), ok && ok3 && len(args) == 3 && !z.hasPct()
			}
		case "translatez":
			f.Name = "translate"
			z, ok1 := ln(0)
			f.L, f.N[0], ok = [2]Length{Px(0), Px(0)}, float64(z.Resolve(0)), ok1 && !z.hasPct() && len(args) == 1
		case "scale", "scalex", "scaley", "scale3d", "scalez":
			f.Name = "scale"
			x, ok1 := num(0, 1)
			y, ok2 := num(1, x)
			z := 1.0
			switch name {
			case "scalex":
				y = 1
			case "scaley":
				x, y = 1, x
			case "scalez":
				x, y, z = 1, 1, x
			case "scale3d":
				z, ok = num(2, 1)
				ok1 = ok1 && ok && len(args) == 3
			}
			f.N[0], f.N[1], f.N[2], ok = x, y, z, ok1 && ok2
		case "rotatex", "rotatey", "rotate3d":
			f.Name = "rotate3d"
			switch name {
			case "rotatex":
				f.N[0] = 1
				f.N[3], ok = ang(0)
			case "rotatey":
				f.N[1] = 1
				f.N[3], ok = ang(0)
			default:
				if len(args) != 4 {
					return nil
				}
				for i := range 3 {
					if f.N[i], ok = num(i, 0); !ok {
						return nil
					}
				}
				f.N[3], ok = ang(3)
			}
		case "perspective":
			f.Name = "perspective"
			if len(args) == 1 && kw(args[0]) == "none" {
				break
			}
			d, ok1 := ln(0)
			f.N[0], ok = float64(d.Resolve(0)), ok1 && !d.hasPct() && d.Resolve(0) >= 0 && len(args) == 1
		case "matrix3d":
			f.Name = "matrix3d"
			if len(args) != 16 {
				return nil
			}
			for i := range 16 {
				if f.N[i], ok = num(i, 0); !ok {
					return nil
				}
			}
		case "rotate", "rotatez":
			f.Name = "rotate"
			f.N[0], ok = ang(0)
		case "skew", "skewx", "skewy":
			f.Name, f.Skew = "skew", strings.TrimPrefix(name, "skew")
			x, ok1 := ang(0)
			y, ok2 := ang(1)
			switch name {
			case "skewx":
				y = 0
			case "skewy":
				x, y = 0, x
			}
			f.N[0], f.N[1], ok = x, y, ok1 && ok2
		case "matrix":
			f.Name = "matrix"
			if len(args) != 6 {
				return nil
			}
			for i := range 6 {
				f.N[i], ok = num(i, 0)
				if !ok {
					break
				}
			}
		default:
			return nil
		}
		if !ok {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// FilterFn is one filter function: an amount (1: as it is, for the
// colour ones), a blur in px, or a drop shadow.
type FilterFn struct {
	Name   string // brightness contrast grayscale invert opacity saturate sepia hue-rotate blur drop-shadow
	Amount float64
	Shadow Shadow
}

func (c *computer) filters(v []css.Token) []FilterFn {
	if len(v) == 0 || kw(v) == "none" {
		return nil
	}
	var out []FilterFn
	for _, w := range words(css.TrimWS(v)) {
		if w[0].Kind != css.Function {
			return nil // url() filters: none
		}
		inner, _ := css.Block(w, 0)
		inner = css.TrimWS(inner)
		f := FilterFn{Name: strings.ToLower(w[0].Value), Amount: 1}
		switch f.Name {
		case "brightness", "contrast", "grayscale", "invert", "opacity", "saturate", "sepia":
			if len(inner) == 1 && inner[0].Kind == css.Percentage {
				f.Amount = inner[0].Num / 100
			} else if len(inner) > 0 {
				n, ok := c.u.parseNumber(inner)
				if !ok {
					return nil
				}
				f.Amount = n
			}
		case "hue-rotate":
			f.Amount = 0
			if len(inner) == 1 {
				a, ok := parseAngle(inner[0])
				if !ok {
					return nil
				}
				f.Amount = a * math.Pi / 180
			}
		case "blur":
			f.Amount = 0
			if len(inner) > 0 {
				l, ok := c.u.parseLength(inner, 0)
				if !ok {
					return nil
				}
				f.Amount = float64(l.Resolve(0))
			}
		case "drop-shadow":
			sh, ok := c.shadows(inner, false)
			if !ok || len(sh) != 1 {
				return nil
			}
			f.Shadow = sh[0]
		default:
			return nil
		}
		out = append(out, f)
	}
	return out
}

// ClipInset is clip-path: inset(): each side's inset and the corners'
// radii, of the border box.
type ClipInset struct {
	Inset  [4]Length
	Radius [4][2]Length
}

// ClipShape is clip-path's polygon(), circle() or ellipse(), in the
// border box: Points a polygon's (x, y pairs), or the centre and radii.
type ClipShape struct {
	Kind    string // polygon circle ellipse
	Points  [][2]Length
	EvenOdd bool
	// Centre and radii (circle: Radius[0] alone; a percentage of the
	// box's diagonal over √2). Side, for closest-side and farthest-side
	// (as radii), "" for a length.
	At     [2]Length
	Radius [2]Length
	Side   [2]string
}

// clipShape parses clip-path's basic shapes other than inset().
func (c *computer) clipShape(v []css.Token) *ClipShape {
	ws := words(css.TrimWS(v))
	if len(ws) == 0 || ws[0][0].Kind != css.Function {
		return nil
	}
	name := strings.ToLower(ws[0][0].Value)
	inner, _ := css.Block(ws[0], 0)
	switch name {
	case "polygon":
		cs := &ClipShape{Kind: name}
		for i, part := range css.SplitTop(css.TrimWS(inner), css.Comma) {
			pw := words(css.TrimWS(part))
			if i == 0 && len(pw) == 1 && (pw[0][0].IsIdent("evenodd") || pw[0][0].IsIdent("nonzero")) {
				cs.EvenOdd = pw[0][0].IsIdent("evenodd")
				continue
			}
			if len(pw) != 2 {
				return nil
			}
			x, ok1 := c.u.parseLength(pw[0], allowPct|allowNeg)
			y, ok2 := c.u.parseLength(pw[1], allowPct|allowNeg)
			if !ok1 || !ok2 {
				return nil
			}
			cs.Points = append(cs.Points, [2]Length{x, y})
		}
		if len(cs.Points) < 3 {
			return nil
		}
		return cs
	case "circle", "ellipse":
		cs := &ClipShape{Kind: name, At: [2]Length{Pct(50), Pct(50)}}
		pw := words(css.TrimWS(inner))
		n := 0
		for len(pw) > 0 && !pw[0][0].IsIdent("at") {
			if n == 2 || name == "circle" && n == 1 {
				return nil
			}
			switch {
			case pw[0][0].IsIdent("closest-side") || pw[0][0].IsIdent("farthest-side"):
				cs.Side[n] = strings.ToLower(pw[0][0].Value)
			default:
				l, ok := c.u.parseLength(pw[0], allowPct)
				if !ok {
					return nil
				}
				cs.Radius[n] = l
			}
			n++
			pw = pw[1:]
		}
		if n == 0 {
			cs.Side = [2]string{"closest-side", "closest-side"}
		} else if name == "ellipse" && n != 2 {
			return nil
		}
		if name == "circle" {
			cs.Side[1], cs.Radius[1] = cs.Side[0], cs.Radius[0]
		}
		if len(pw) > 0 {
			x, y, ok := c.position(join(pw[1:]))
			if !ok {
				return nil
			}
			cs.At = [2]Length{x, y}
		}
		return cs
	}
	return nil
}

// clipRect is clip: rect(top, right, bottom, left) as an inset of the
// border box: right and bottom are from its left and top edges, and auto
// is the edge itself. "Visually hidden" text (skip links) is clipped to
// nothing so.
func (c *computer) clipRect(v []css.Token) *ClipInset {
	ws := words(css.TrimWS(v))
	if len(ws) != 1 || ws[0][0].Kind != css.Function || !strings.EqualFold(ws[0][0].Value, "rect") {
		return nil
	}
	inner, _ := css.Block(ws[0], 0)
	// Its values, by commas or (as older pages write them) spaces.
	var parts [][]css.Token
	for _, w := range words(css.TrimWS(inner)) {
		var cur []css.Token
		for _, t := range w {
			if t.Kind == css.Comma {
				if len(cur) > 0 {
					parts, cur = append(parts, cur), nil
				}
				continue
			}
			cur = append(cur, t)
		}
		if len(cur) > 0 {
			parts = append(parts, cur)
		}
	}
	if len(parts) != 4 {
		return nil
	}
	ci := &ClipInset{}
	for i, p := range parts {
		if p[0].IsIdent("auto") {
			continue // the edge: no inset
		}
		l, ok := c.u.parseLength(p, allowNeg)
		if !ok {
			return nil
		}
		switch i {
		case 0, 3: // top, left: an inset already
			ci.Inset[i] = l
		case 1, 2: // right, bottom: from the left or top edge
			ci.Inset[i] = Length{Px: -l.Px, Pct: 100}
		}
	}
	return ci
}

func (c *computer) clipInset(v []css.Token) *ClipInset {
	ws := words(css.TrimWS(v))
	if len(ws) == 0 || ws[0][0].Kind != css.Function {
		return nil
	}
	name := strings.ToLower(ws[0][0].Value)
	if name != "inset" {
		return nil
	}
	inner, _ := css.Block(ws[0], 0)
	parts := words(css.TrimWS(inner))
	var ins []Length
	var rad [][]css.Token
	for i, p := range parts {
		if p[0].IsIdent("round") {
			rad = parts[i+1:]
			break
		}
		l, ok := c.u.parseLength(p, allowPct|allowNeg)
		if !ok {
			return nil
		}
		ins = append(ins, l)
	}
	if len(ins) == 0 || len(ins) > 4 {
		return nil
	}
	ci := &ClipInset{}
	switch len(ins) {
	case 1:
		ci.Inset = [4]Length{ins[0], ins[0], ins[0], ins[0]}
	case 2:
		ci.Inset = [4]Length{ins[0], ins[1], ins[0], ins[1]}
	case 3:
		ci.Inset = [4]Length{ins[0], ins[1], ins[2], ins[1]}
	case 4:
		ci.Inset = [4]Length{ins[0], ins[1], ins[2], ins[3]}
	}
	if len(rad) > 0 {
		var rs []Length
		for _, p := range rad {
			if p[0].Is('/') {
				break // elliptical radii: the horizontal ones for both
			}
			l, ok := c.u.parseLength(p, allowPct)
			if !ok {
				return nil
			}
			rs = append(rs, l)
		}
		var four [4]Length
		switch len(rs) {
		case 1:
			four = [4]Length{rs[0], rs[0], rs[0], rs[0]}
		case 2:
			four = [4]Length{rs[0], rs[1], rs[0], rs[1]}
		case 3:
			four = [4]Length{rs[0], rs[1], rs[2], rs[1]}
		case 4:
			four = [4]Length{rs[0], rs[1], rs[2], rs[3]}
		default:
			return nil
		}
		for i := range 4 {
			ci.Radius[i] = [2]Length{four[i], four[i]}
		}
	}
	return ci
}

// clips parses clip-path (and clip).
func (c *computer) clips() {
	s := c.s
	s.ClipInset, s.ClipShape = nil, nil
	if len(s.ClipPath) > 0 {
		s.ClipInset = c.clipInset(s.ClipPath)
		if s.ClipInset == nil {
			s.ClipShape = c.clipShape(s.ClipPath)
		}
	}
	if s.ClipInset == nil && len(s.Clip) > 0 && s.OutOfFlow() {
		s.ClipInset = c.clipRect(s.Clip)
	}
}

// paintValues parses the painting effects kept as tokens.
func (c *computer) paintValues() {
	s := c.s
	s.Rotate, s.Scale = c.worked(s.Rotate), c.worked(s.Scale)
	s.Translate, s.Filter, s.BackdropFilter, s.ClipPath = c.absolute(s.Translate), c.absolute(s.Filter), c.absolute(s.BackdropFilter), c.absolute(s.ClipPath)
	s.Individual = [3]*TransformFn{c.individual("translate", s.Translate), c.individual("rotate", s.Rotate), c.individual("scale", s.Scale)}
	s.setOwnTransforms(c.transforms(s.Transform))
	s.Filters = c.filters(s.Filter)
	c.clips()
	s.TransformOriginX, s.TransformOriginY = Pct(50), Pct(50)
	if len(s.TransformOrigin) > 0 {
		ws := words(css.TrimWS(s.TransformOrigin))
		s.TransformOriginZ = 0
		if len(ws) == 3 {
			if z, ok := c.u.parseLength(ws[2], allowNeg); ok && !z.hasPct() {
				s.TransformOriginZ = z.Resolve(0)
			}
			ws = ws[:2]
		}
		if x, y, ok := c.position(join(ws)); ok {
			s.TransformOriginX, s.TransformOriginY = x, y
		}
	}
}

// commas puts commas between a value's words: "10px 20px" as
// translate()'s arguments.
func commas(v []css.Token) []css.Token {
	var out []css.Token
	for i, w := range words(css.TrimWS(v)) {
		if i > 0 {
			out = append(out, css.Token{Kind: css.Comma})
		}
		out = append(out, w...)
	}
	return out
}
