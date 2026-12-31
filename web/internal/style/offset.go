package style

import (
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Motion path: offset-path, -distance, -rotate, -position and -anchor. The
// path moves a box as one of its transforms, after its translate, rotate
// and scale and before its transform; layout works out where to
// (layout/offset.go).

// Offset is what the offset properties say (a Style's is nil with all of
// them as they are at first).
type Offset struct {
	// The path: a shape (its Kind path is one from the box's own corner), a
	// URL's, or a ray; none of them: there's none.
	Shape *Shape
	URL   string
	Ray   *Ray
	Box   string // the box it's in, of the containing block ("" border-box)

	Distance Length
	// Rotate is how far it's turned, in degrees; and, but for Fixed, with
	// the path.
	Rotate float64
	Fixed  bool
	// Position is where a ray or a round shape that doesn't say starts:
	// normal (""), auto, or at (At).
	Position string
	At       [2]Length
	Anchor   *[2]Length // nil: auto
}

// Ray is a ray().
type Ray struct {
	Angle   float64 // degrees, from upwards
	Size    string  // closest-side closest-corner farthest-side farthest-corner sides
	Contain bool
	At      *ShapePoint
	angle   []css.Token
}

// HasPath says whether o has a path to move along.
func (o *Offset) HasPath() bool { return o != nil && (o.Shape != nil || o.URL != "" || o.Ray != nil) }

// Upright says whether where o puts a box doesn't go by the box it's in: a
// path's its own coordinates.
func (o *Offset) Upright() bool {
	return !o.HasPath() || o.URL != "" || o.Shape != nil && o.Shape.Kind == "path"
}

var raySizes = []string{"closest-side", "closest-corner", "farthest-side", "farthest-corner", "sides"}

func (c *computer) ray(w []css.Token) (*Ray, bool) {
	inner, end := css.Block(w, 0)
	if end != len(w) {
		return nil, false
	}
	r := &Ray{}
	ws := words(css.TrimWS(inner))
	for i := 0; i < len(ws); i++ {
		switch k := kw(ws[i]); {
		case slices.Contains(raySizes, k):
			if r.Size != "" {
				return nil, false
			}
			r.Size = k
		case k == "contain":
			if r.Contain {
				return nil, false
			}
			r.Contain = true
		case k == "at":
			if r.At != nil {
				return nil, false
			}
			// As many words as make a position.
			for n := min(4, len(ws)-i-1); n > 0; n-- {
				if p, ok := c.shapePos(ws[i+1 : i+1+n]); ok {
					r.At = &p
					i += n
					break
				}
			}
			if r.At == nil {
				return nil, false
			}
		case k == "" && r.angle == nil:
			a, ok := c.shapeAngle(ws[i])
			if !ok || len(ws[i]) == 1 && ws[i][0].Kind != css.Dimension {
				return nil, false
			}
			r.Angle, r.angle = a, ws[i]
		default:
			return nil, false
		}
	}
	if r.Size == "" {
		r.Size = "closest-side"
	}
	return r, r.angle != nil
}

func (r *Ray) text(said bool) string {
	out := "ray(" + Num(r.Angle) + "deg"
	if said {
		out = "ray(" + shapeSaid(r.angle)
	}
	if r.Size != "closest-side" {
		out += " " + r.Size
	}
	if r.Contain {
		out += " contain"
	}
	if r.At != nil {
		out += " at " + r.At.text(said)
	}
	return out + ")"
}

// readPath reads offset-path into o; false if it isn't one.
func (c *computer) readPath(o *Offset, v []css.Token) bool {
	o.Shape, o.URL, o.Ray, o.Box = nil, "", nil, ""
	if kw(v) == "none" {
		return true
	}
	box := ""
	ws := words(v)
	for _, w := range ws {
		switch k := kw(w); {
		case k != "":
			if box != "" || !slices.Contains(shapeBoxes, k) || k == "margin-box" {
				return false
			}
			box = k
		case o.HasPath():
			return false
		case len(w) == 1 && w[0].Kind == css.URL:
			o.URL = w[0].Value
		case w[0].Kind == css.Function && strings.EqualFold(w[0].Value, "url"):
			in, end := css.Block(w, 0)
			if in = css.TrimWS(in); end != len(w) || len(in) != 1 || in[0].Kind != css.String {
				return false
			}
			o.URL = in[0].Value
		case w[0].Kind == css.Function && strings.EqualFold(w[0].Value, "ray"):
			r, ok := c.ray(w)
			if !ok {
				return false
			}
			o.Ray = r
		default:
			sh, ok := c.basicShape(w)
			if !ok {
				return false
			}
			if sh.Kind == "path" { // (which says nothing of filling)
				if in, _ := css.Block(w, 0); len(css.SplitTop(in, css.Comma)) != 1 {
					return false
				}
			}
			o.Shape = sh
		}
	}
	if len(ws) == 0 {
		return false
	}
	if !o.HasPath() {
		o.Shape = &Shape{Kind: "box"}
	}
	if o.Box = box; box == "border-box" {
		o.Box = ""
	}
	return true
}

func (o *Offset) pathText(said bool) string {
	out := ""
	switch {
	case !o.HasPath():
		return "none"
	case o.Ray != nil:
		out = o.Ray.text(said)
	case o.URL != "":
		out = "url(" + quote(o.URL) + ")"
	case o.Shape.Kind != "box":
		out = o.Shape.own(said)
	}
	switch {
	case out == "":
		return orDefault(o.Box, "border-box")
	case o.Box != "":
		return out + " " + o.Box
	}
	return out
}

// readRotate reads offset-rotate.
func (c *computer) readRotate(o *Offset, v []css.Token) (said string, ok bool) {
	o.Fixed, o.Rotate = true, 0
	turned := ""
	for _, w := range words(v) {
		switch k := kw(w); {
		case (k == "auto" || k == "reverse") && o.Fixed:
			o.Fixed, said = false, k
			if k == "reverse" {
				o.Rotate += 180
			}
		case k == "" && turned == "":
			a, ok := c.shapeAngle(w)
			if !ok || len(w) == 1 && w[0].Kind != css.Dimension {
				return "", false
			}
			o.Rotate += a
			turned = shapeSaid(w)
		default:
			return "", false
		}
	}
	return strings.TrimSpace(said + " " + turned), said != "" || turned != ""
}

func (o *Offset) rotateText() string {
	if o == nil {
		return "auto 0deg"
	}
	a := Num(o.Rotate) + "deg"
	if o.Fixed {
		return a
	}
	return "auto " + a
}

// PicturePlace is object-position.
func (s *Style) PicturePlace() [2]Length {
	if s.ObjectPosition == nil {
		return [2]Length{Pct(50), Pct(50)}
	}
	return *s.ObjectPosition
}

func twoLengths(p [2]Length) string { return p[0].String() + " " + p[1].String() }

// offsetValue is an offset property's computed value.
func offsetValue(s *Style, p string) (string, bool) {
	o := s.Offset
	if o == nil {
		o = &Offset{}
	}
	switch p {
	case "offset-path":
		return unzoom(o.pathText(false), s.EffectiveZoom()), true
	case "offset-distance":
		return orLen(o.Distance, "0px"), true
	case "offset-rotate":
		return o.rotateText(), true
	case "offset-position":
		if o.Position == "at" {
			return twoLengths(o.At), true
		}
		return orDefault(o.Position, "normal"), true
	case "offset-anchor":
		if o.Anchor == nil {
			return "auto", true
		}
		return twoLengths(*o.Anchor), true
	}
	return "", false
}

// offsetText is offset's value from its longhands'. As computed, the
// distance and the turning are always said.
func offsetText(get func(string) string, said bool) string {
	pos, path, dist, rot, anchor := get("offset-position"), get("offset-path"), get("offset-distance"), get("offset-rotate"), get("offset-anchor")
	var out []string
	if pos != "normal" {
		out = append(out, pos)
	}
	if path != "none" || !said || dist != "0px" || rot != "auto" {
		if out = append(out, path); !said || dist != "0px" {
			out = append(out, dist)
		}
		if !said || rot != "auto" && !(strings.HasPrefix(rot, "auto ") && turnedNone(rot[5:])) {
			out = append(out, rot)
		}
	}
	if len(out) == 0 {
		out = append(out, "normal")
	}
	if anchor != "auto" {
		out = append(out, "/", anchor)
	}
	return strings.Join(out, " ")
}

// turnedNone says whether an angle, as it's written, is none.
func turnedNone(s string) bool {
	t := css.Tokenize(s)
	return len(t) == 1 && t[0].Kind == css.Dimension && t[0].Num == 0
}

func init() {
	// (each has a copy of its own to set)
	own := func(s *Style) *Offset {
		o := Offset{}
		if s.Offset != nil {
			o = *s.Offset
		}
		s.Offset = &o
		return &o
	}
	prop := func(name, initial string, read func(c *computer, o *Offset, v []css.Token) (string, bool), cp func(d, s *Offset)) {
		reg(name, false, initial, func(c *computer, v []css.Token) bool {
			v = css.TrimWS(v)
			if c.s.Offset == nil && kw(v) == initial {
				return true
			}
			var o Offset
			if _, ok := read(c, &o, v); !ok {
				return false
			}
			cp(own(c.s), &o)
			return true
		}, func(d, s *Style) {
			if d.Offset == nil && s.Offset == nil {
				return
			}
			from := s.Offset
			if from == nil {
				from = &Offset{}
			}
			cp(own(d), from)
		})
		canonical[name] = func(v []css.Token) (string, bool) {
			var o Offset
			return read(&computer{s: &Style{}, parent: &Style{}, u: units{em: 16, rem: 16, zoom: 1}}, &o, css.TrimWS(v))
		}
	}
	prop("offset-path", "none", func(c *computer, o *Offset, v []css.Token) (string, bool) {
		if !c.readPath(o, v) {
			return "", false
		}
		said := o.pathText(true)
		if o.Shape != nil {
			o.Shape = o.Shape.asInset()
		}
		return said, true
	}, func(d, s *Offset) { d.Shape, d.URL, d.Ray, d.Box = s.Shape, s.URL, s.Ray, s.Box })
	prop("offset-distance", "0px", func(c *computer, o *Offset, v []css.Token) (string, bool) {
		l, ok := c.u.parseLength(v, allowPct|allowNeg)
		o.Distance = l
		return shapeSaid(v), ok
	}, func(d, s *Offset) { d.Distance = s.Distance })
	prop("offset-rotate", "auto", func(c *computer, o *Offset, v []css.Token) (string, bool) { return c.readRotate(o, v) },
		func(d, s *Offset) { d.Rotate, d.Fixed = s.Rotate, s.Fixed })
	prop("offset-position", "normal", func(c *computer, o *Offset, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "normal":
			return k, true
		case "auto":
			o.Position = k
			return k, true
		}
		p, ok := c.shapePos(words(v))
		o.Position, o.At = "at", [2]Length{p.X.Length, p.Y.Length}
		return p.said, ok
	}, func(d, s *Offset) { d.Position, d.At = s.Position, s.At })
	prop("offset-anchor", "auto", func(c *computer, o *Offset, v []css.Token) (string, bool) {
		if kw(v) == "auto" {
			return "auto", true
		}
		p, ok := c.shapePos(words(v))
		o.Anchor = &[2]Length{p.X.Length, p.Y.Length}
		return p.said, ok
	}, func(d, s *Offset) { d.Anchor = s.Anchor })

	longs := []string{"offset-position", "offset-path", "offset-distance", "offset-rotate", "offset-anchor"}
	shorthands["offset"] = shorthand{fixed(longs...), func(v []css.Token, _ string) []longhand { return offsetLonghands(css.TrimWS(v)) }}
	canonical["offset"] = func(v []css.Token) (string, bool) {
		ls := offsetLonghands(css.TrimWS(v))
		if ls == nil {
			return "", false
		}
		vals := map[string]string{}
		for _, l := range ls {
			said, ok := canonical[l.name](l.value)
			if !ok {
				return "", false
			}
			vals[l.name] = said
		}
		return offsetText(func(p string) string { return vals[p] }, true), true
	}
	blenders["offset-path"] = blender{func(s *Style) any { return textOf(s, "offset-path") }, func(dst, a, b *Style, t float64) bool {
		x, y := a.Offset, b.Offset
		if !x.HasPath() || !y.HasPath() || x.Box != y.Box {
			return false
		}
		o := own(dst)
		o.Shape, o.URL, o.Ray, o.Box = nil, "", nil, x.Box
		switch {
		case x.Shape != nil && y.Shape != nil:
			p, q, z := x.Shape, y.Shape, float64(dst.EffectiveZoom())
			if p.Kind != q.Kind && (p.Kind == "shape" || q.Kind == "shape") {
				var ok1, ok2 bool
				p, ok1 = p.asShape(z)
				q, ok2 = q.asShape(z)
				if !ok1 || !ok2 {
					return false
				}
			}
			var ok bool
			if o.Shape, ok = blendShapes(p, q, t); !ok {
				return false
			}
		case x.Ray != nil && y.Ray != nil:
			p, q := x.Ray, y.Ray
			if p.Size != q.Size || p.Contain != q.Contain || (p.At == nil) != (q.At == nil) {
				return false
			}
			r := *p
			r.Angle = mix(p.Angle, q.Angle, t)
			if p.At != nil {
				at := ShapePoint{X: ShapeArg{Length: blendLengths(p.At.X.Length, q.At.X.Length, t)}, Y: ShapeArg{Length: blendLengths(p.At.Y.Length, q.At.Y.Length, t)}}
				r.At = &at
			}
			o.Ray = &r
		default:
			return false
		}
		dst.joinTransforms()
		return true
	}}
}

// offsetLonghands is offset's: [ position? [ path [ distance || rotate ]? ]? ]!
// [ / anchor ]?
func offsetLonghands(v []css.Token) []longhand {
	val := func(name string) []css.Token { return css.Tokenize(initialOf(name)) }
	anchor := val("offset-anchor")
	for i := 0; i < len(v); i++ {
		if v[i].Kind == css.Function {
			_, end := css.Block(v, i)
			i = end - 1
			continue
		}
		if v[i].Kind == css.Delim && v[i].Value == "/" {
			anchor = css.TrimWS(v[i+1:])
			v = css.TrimWS(v[:i])
			if len(anchor) == 0 {
				return nil
			}
			break
		}
	}
	c := &computer{s: &Style{}, parent: &Style{}, u: units{em: 16, rem: 16, zoom: 1}}
	ws := words(v)
	if len(ws) == 0 {
		return nil
	}
	pos, path, dist, rot := val("offset-position"), val("offset-path"), val("offset-distance"), val("offset-rotate")
	// The position's what's before the path (or all there is).
	at := 0
	starts := func(i int) bool {
		var o Offset
		return i < len(ws) && c.readPath(&o, ws[i])
	}
	for at < len(ws) && !starts(at) {
		at++
	}
	if at > 0 {
		pos = join(ws[:at])
		if k := kw(pos); k != "auto" && k != "normal" {
			if _, ok := c.shapePos(ws[:at]); !ok {
				return nil
			}
		}
	}
	if at < len(ws) {
		end := at + 1
		if end < len(ws) {
			var o Offset
			if c.readPath(&o, join(ws[at:end+1])) {
				end++
			}
		}
		path = join(ws[at:end])
		var turn [][]css.Token
		far := false
		for i := end; i < len(ws); i++ {
			if _, ok := c.u.parseLength(ws[i], allowPct|allowNeg); ok && kw(ws[i]) == "" {
				if far || len(turn) > 0 && i < len(ws)-1 {
					return nil
				}
				dist, far = ws[i], true
				continue
			}
			turn = append(turn, ws[i])
		}
		if len(turn) > 0 {
			var o Offset
			if rot = join(turn); len(turn) > 2 {
				return nil
			}
			if _, ok := c.readRotate(&o, rot); !ok {
				return nil
			}
		}
	}
	return []longhand{{"offset-position", pos}, {"offset-path", path}, {"offset-distance", dist}, {"offset-rotate", rot}, {"offset-anchor", anchor}}
}

// offsetTurn is an offset as the matrix it comes to: moving what's at (ax, ay) to
// (x, y), and turning it there by angle (radians), from the transform's
// origin.
func offsetTurn(x, y, ax, ay, angle float64) TransformFn {
	c, s := math.Cos(angle), math.Sin(angle)
	if q := angle / (math.Pi / 2); math.Abs(q-math.Round(q)) < 1e-9 {
		c, s = math.Round(c), math.Round(s)
	}
	return TransformFn{Name: "matrix", N: [16]float64{c, s, -s, c, x - c*ax + s*ay, y - s*ax - c*ay}}
}
