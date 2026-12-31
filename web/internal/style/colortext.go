package style

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// How colours, gradients and image-set()s read back from a specified
// value.

// said is ts normalized, with plain zeros numbers.
func said(ts []css.Token) string {
	n := normalizer{unit: "-"}
	n.tokens(css.TrimWS(ts))
	return strings.TrimSpace(n.sb.String())
}

// later says whether ts has something in it that's only known later.
func later(ts []css.Token) bool {
	for _, t := range ts {
		if t.Kind == css.Function {
			switch strings.ToLower(t.Value) {
			case "var", "env", "attr", "if", "inherit":
				return true
			}
			if strings.HasPrefix(t.Value, "--") {
				return true
			}
		}
	}
	return false
}

// colorText is a colour function (all its tokens) as specified values
// have it: false if it isn't one, or isn't right.
func colorText(fn string, ts []css.Token) (string, bool) {
	switch fn {
	case "color-mix":
		if later(ts) {
			return "", false
		}
		return mixText(ts)
	case "color", "alpha":
	default:
		if _, ok := colorFuncs[fn]; !ok {
			return "", false
		}
	}
	if later(ts) {
		return "", false
	}
	inner, _ := css.Block(ts, 0)
	ws := words(css.TrimWS(inner))
	rel := len(ws) > 2 && kw(ws[0]) == "from"
	c, valid := parseColor(ts, colorCtx{})
	if !valid {
		return "", false
	}
	if !rel {
		calc, none, page := false, false, false
		for _, t := range inner {
			calc = calc || t.Kind == css.Function
			none = none || t.IsIdent("none")
			if t.Kind == css.Dimension {
				_, u := plainUnit(1, strings.ToLower(t.Unit))
				page = page || !settled(u)
			}
		}
		if calc && page {
			return partsText(fn, inner), true // (what it is, a page is to say)
		}
		s, wide := c.spaced()
		if s.old || !wide {
			switch {
			case !none:
				return c.String(), true
			case s.sp != spRGB:
				return s.String(), true
			}
			return c.String(), true
		}
		if !calc {
			return s.String(), true
		}
		return partsText(fn, inner), true
	}
	// The parts as said, in the modern way.
	name := fn
	if fn == "rgba" || fn == "hsla" {
		name = fn[:3]
	}
	out := name + "("
	for i, w := range ws {
		if i > 0 {
			out += " "
		}
		t := said(w)
		if t == "xyz" && fn == "color" {
			t = "xyz-d65"
		}
		out += t
	}
	return out + ")", true
}

// partsText is a colour function with calculations in it: those as said,
// the rest worked out, in the modern syntax.
func partsText(fn string, inner []css.Token) string {
	f := colorFuncs[fn]
	name := fn
	if fn == "rgba" || fn == "hsla" {
		name = fn[:3]
	}
	out := name + "("
	if fn == "color" {
		ws := words(css.TrimWS(inner))
		f.sp, _ = spaceOf(kw(ws[0]), false)
		f.full = [3]float64{1, 1, 1}
		out += spaceNames[f.sp] + " "
		inner = join(ws[1:])
	}
	scale := [3]float64{1, 1, 1}
	if name == "rgb" {
		scale = f.full
	}
	ch, at, _, _, _ := colorArgs(inner)
	for i, w := range ch {
		if i > 0 {
			out += " "
		}
		c, _ := component(w, nil, nil)
		switch {
		case w[0].Kind == css.Function:
			out += said(w)
			continue
		case c.none:
			out += "none"
			continue
		case c.unit == '%':
			c.n *= f.full[i] / 100
		}
		switch {
		case name == "rgb":
			c.n = max(0, min(255, c.n))
		case i == 0 && f.sp.hue() != 0:
			c.n = f.sp.limit(i, c.n/scale[i], false)
		case i == 1:
			c.n = f.sp.limit(i, c.n, false)
		}
		out += num(c.n)
	}
	if at != nil {
		out += " / "
		if at[0].Kind == css.Function || kw(at) == "none" {
			out += said(at)
		} else {
			var none uint8
			a, _ := alphaOf(at, nil, &none, nil)
			out += num(a)
		}
	}
	return out + ")"
}

// mixText is color-mix() as specified.
func mixText(ts []css.Token) (string, bool) {
	inner, _ := css.Block(ts, 0)
	sp, how, parts, ok := mixArgs(inner)
	if !ok {
		return "", false
	}
	out := "color-mix("
	if sp != spOklab {
		out += "in " + spaceNames[sp]
		if how != "shorter" {
			out += " " + how + " hue"
		}
		out += ", "
	}
	var pct [2]string
	calc := false
	for i, p := range parts {
		if p.pct {
			pct[i] = " " + said(p.share)
			calc = calc || p.share[0].Kind == css.Function
		}
	}
	a, b := parts[0], parts[1]
	if !calc && (a.pct || b.pct) {
		if !a.pct {
			a.n = 100 - b.n
		}
		if !b.pct {
			b.n = 100 - a.n
		}
		pct = [2]string{" " + num(a.n) + "%", " " + num(b.n) + "%"}
		if a.n == 50 && b.n == 50 {
			pct = [2]string{}
		}
	}
	return out + said(a.color) + pct[0] + ", " + said(b.color) + pct[1] + ")", true
}

// gradientText is a gradient as said, or computed (if c isn't nil), as
// Chrome writes it; false for one it can't read (as written, then).
func gradientText(ts []css.Token, c *computer) (string, bool) {
	fn := strings.ToLower(ts[0].Value)
	kind := strings.TrimPrefix(fn, "repeating-")
	switch kind {
	case "linear-gradient", "radial-gradient", "conic-gradient":
	default:
		if c == nil {
			return "", false
		}
		return c.recoloured(ts), true
	}
	if later(ts) {
		return "", false
	}
	word := func(w []css.Token) string { return said(w) }
	length := func(w []css.Token) string {
		if len(w) == 1 && w[0].Kind == css.Number && w[0].Num == 0 {
			return "0px"
		}
		if c != nil {
			if l, ok := c.u.parseLength(w, allowPct|allowNeg); ok {
				return l.String()
			}
		}
		return said(w)
	}
	angle := func(w []css.Token) string {
		if len(w) == 1 && w[0].Kind == css.Number && w[0].Num == 0 {
			return "0deg"
		}
		if c != nil {
			if a, ok := c.angle(w); ok {
				return num(a) + "deg"
			}
		}
		return said(w)
	}
	color := func(w []css.Token) string {
		if c != nil {
			if col, ok := parseColor(w, c.cc); ok {
				return col.String()
			}
		}
		return word(w)
	}
	inner, _ := css.Block(ts, 0)
	parts := css.SplitTop(inner, css.Comma)
	var out []string
	first := words(css.TrimWS(parts[0]))
	g := &Gradient{Kind: strings.TrimSuffix(kind, "-gradient")}
	rc := c
	if rc == nil {
		rc = &computer{u: units{zoom: 1}}
	}
	if rc.gradientShape(g, first, ts[0].Value) {
		parts = parts[1:]
		// The interpolation method goes last.
		var shape, method [][]css.Token
		for i := 0; i < len(first); i++ {
			if kw(first[i]) == "in" {
				n := 2
				if i+3 < len(first) && kw(first[i+3]) == "hue" {
					n = 4
				}
				method = first[i : i+n]
				i += n - 1
				continue
			}
			shape = append(shape, first[i])
		}
		at := -1
		for i, w := range shape {
			if kw(w) == "at" {
				at = i
				break
			}
		}
		var pos string
		if at >= 0 {
			if c != nil {
				x, y, _ := c.position(joinWords(shape[at+1:]))
				pos = x.String() + " " + y.String()
			} else {
				pos = positionText(shape[at+1:])
			}
			shape = shape[:at]
			if pos == "50% 50%" && c != nil || pos == "center center" {
				pos = ""
			}
		}
		var ps []string
		switch g.Kind {
		case "linear":
			switch {
			case len(shape) == 0:
			case kw(shape[0]) == "to":
				x, y := "", ""
				for _, w := range shape[1:] {
					switch k := kw(w); k {
					case "left", "right":
						x = k
					default:
						y = k
					}
				}
				if x != "" || y != "bottom" {
					ps = append(ps, strings.TrimSpace("to "+x+" "+y))
					ps[0] = strings.Join(strings.Fields(ps[0]), " ")
				}
			default:
				if a, ok := rc.angle(shape[0]); !ok || a != 180 {
					ps = append(ps, angle(shape[0]))
				}
			}
		case "radial":
			var sizes []string
			for _, w := range shape {
				switch k := kw(w); k {
				case "circle", "ellipse", "farthest-corner", "":
					if k == "" {
						size := length(w)
						if c != nil && strings.HasPrefix(size, "-") {
							size = "0px" // (a calc()'s)
						}
						sizes = append(sizes, size)
					}
				default:
					sizes = append(sizes, k)
				}
			}
			if g.Circle && len(sizes) != 1 || g.Circle && g.Size != "" {
				ps = append(ps, "circle")
			}
			ps = append(ps, sizes...)
		case "conic":
			if len(shape) == 2 {
				if a, ok := rc.angle(shape[1]); !ok || a != 0 {
					ps = append(ps, "from "+angle(shape[1]))
				}
			}
		}
		if pos != "" {
			ps = append(ps, "at "+pos)
		}
		if len(method) > 0 {
			if sp, how, ok := mixMethod(method); ok && !g.usual(sp, parts, rc) {
				m := "in " + spaceNames[sp]
				if how != "shorter" {
					m += " " + how + " hue"
				}
				ps = append(ps, m)
			}
		}
		if len(ps) > 0 {
			out = append(out, strings.Join(ps, " "))
		}
	}
	for _, p := range parts {
		ws := words(css.TrimWS(p))
		var col []css.Token
		var poss []string
		for _, w := range ws {
			if _, ok := rc.stopPos(w, g.Kind); !ok {
				if col != nil {
					return "", false
				}
				col = w
				continue
			}
			if g.Kind == "conic" {
				if _, ok := rc.angle(w); ok {
					poss = append(poss, angle(w))
					continue
				}
			}
			poss = append(poss, length(w))
		}
		switch {
		case col == nil && len(poss) == 1:
			out = append(out, poss[0])
		case col == nil || len(poss) > 2:
			return "", false
		case len(poss) == 0:
			out = append(out, color(col))
		default:
			for _, q := range poss {
				out = append(out, color(col)+" "+q)
			}
		}
	}
	return fn + "(" + strings.Join(out, ", ") + ")", true
}

// positionText is a position as said: both its parts, across first.
func positionText(ws [][]css.Token) string {
	if len(ws) == 1 {
		switch k := kw(ws[0]); k {
		case "top", "bottom":
			return "center " + k
		}
		return zeroPx(ws[0]) + " center"
	}
	if len(ws) == 2 {
		a, b := kw(ws[0]), kw(ws[1])
		if a == "top" || a == "bottom" || b == "left" || b == "right" {
			ws = [][]css.Token{ws[1], ws[0]}
		}
	}
	var out []string
	for _, w := range ws {
		out = append(out, zeroPx(w))
	}
	return strings.Join(out, " ")
}

func zeroPx(w []css.Token) string {
	if len(w) == 1 && w[0].Kind == css.Number && w[0].Num == 0 {
		return "0px"
	}
	return said(w)
}

// imageSetText is image-set() as said, or computed (c not nil); false if
// it isn't right.
func imageSetText(ts []css.Token, c *computer) (string, bool) {
	if later(ts) {
		return "", false
	}
	inner, _ := css.Block(ts, 0)
	var out []string
	for _, p := range css.SplitTop(inner, css.Comma) {
		ws := words(css.TrimWS(p))
		if len(ws) == 0 {
			return "", false
		}
		img, res, typ := "", "", ""
		switch t := ws[0][0]; {
		case t.Kind == css.String:
			u := t.Value
			if c != nil {
				u = c.resolveURL(u)
			}
			img = "url(" + quote(u) + ")"
		case kw(ws[0]) != "" || t.Kind != css.URL && t.Kind != css.Function || strings.HasSuffix(strings.ToLower(t.Value), "image-set") && t.Kind == css.Function:
			return "", false
		case c != nil:
			im, ok := c.image(ws[0])
			if !ok {
				return "", false
			}
			img = image(im)
		default:
			img = said(ws[0])
		}
		for _, w := range ws[1:] {
			t := w[0]
			if t.Kind == css.Function && strings.EqualFold(t.Value, "type") {
				in, _ := css.Block(w, 0)
				if in = css.TrimWS(in); typ != "" || len(in) != 1 || in[0].Kind != css.String {
					return "", false
				}
				typ = " type(" + quote(in[0].Value) + ")"
				continue
			}
			var n float64
			unit := ""
			if t.Kind == css.Dimension {
				n, unit = plainUnit(t.Num, strings.ToLower(t.Unit))
				res = " " + said(w)
			} else if t.Kind == css.Function && isMath(t.Value) {
				if e := (&mparser{ts: w}).function(); e != nil && e.op == 'n' {
					n, unit = max(0, e.n), e.unit
				} else if e != nil && e.op == '*' && c == nil && slices.ContainsFunc(e.args, func(a *mnode) bool { return a.op == 'n' && a.unit == "dppx" }) {
					unit = "dppx" // (by a number only known later)
				}
				res = " " + said(w)
			}
			if unit != "dppx" || n < 0 {
				return "", false
			}
			if c != nil {
				res = " " + num(n) + unit
			}
		}
		if res == "" {
			if res = " 1x"; c != nil {
				res = " 1dppx"
			}
		}
		out = append(out, img+res+typ)
	}
	return "image-set(" + strings.Join(out, ", ") + ")", true
}

// usual says whether sp is what a gradient of these stops is blended in
// anyway.
func (g *Gradient) usual(sp space, stops [][]css.Token, c *computer) bool {
	want := spRGB
	for _, p := range stops {
		for _, w := range words(css.TrimWS(p)) {
			if col, ok := parseColor(w, c.cc); ok {
				if _, wide := col.spaced(); wide {
					want = spOklab
				}
			}
		}
	}
	return sp == want && g.hue == "shorter"
}

// recoloured is a -webkit- gradient's tokens with its colours computed.
func (c *computer) recoloured(ts []css.Token) string {
	inner, _ := css.Block(ts, 0)
	var out []string
	for _, p := range css.SplitTop(inner, css.Comma) {
		var ws []string
		for _, w := range words(css.TrimWS(p)) {
			t := w[0]
			if col, ok := parseColor(w, c.cc); ok {
				ws = append(ws, col.String())
			} else if t.Kind == css.Function && (t.Value == "from" || t.Value == "to" || t.Value == "color-stop") {
				ws = append(ws, c.recoloured(w))
			} else {
				ws = append(ws, said(w))
			}
		}
		out = append(out, strings.Join(ws, " "))
	}
	return strings.ToLower(ts[0].Value) + "(" + strings.Join(out, ", ") + ")"
}
