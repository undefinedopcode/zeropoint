package style

import (
	"math"
	"strconv"
	"strings"
	"unique"

	zcss "github.com/undefinedopcode/zeropoint/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Color is a straight-alpha sRGB colour, components from 0 to 1.
type Color struct {
	R, G, B, A float32
	// wide is the colour in the space it was said in, for one that isn't
	// of the old syntaxes (names, #rgb, rgb(), hsl(), hwb()).
	wide unique.Handle[wide]
}

// Transparent is no colour.
var Transparent = Color{}

// RGB8 is a colour from 8-bit components.
func RGB8(r, g, b uint8) Color {
	return Color{R: float32(r) / 255, G: float32(g) / 255, B: float32(b) / 255, A: 1}
}

// Opaque says whether c covers what's under it.
func (c Color) Opaque() bool { return c.A >= 1 }

// Invisible says whether c draws nothing.
func (c Color) Invisible() bool { return c.A <= 0 }

// String writes c as CSS.
func (c Color) String() string {
	if w, ok := c.spaced(); ok {
		return w.String()
	}
	b := func(f float32) string {
		return strconv.Itoa(int(float64(clamp01(f))*255 + 0.5 + nudge))
	}
	a := math.Round(float64(clamp01(c.A)) * 255)
	if a >= 255 {
		return "rgb(" + b(c.R) + ", " + b(c.G) + ", " + b(c.B) + ")"
	}
	// (two digits, if they say which of the 256 it is)
	al := math.Round(a/255*100) / 100
	if math.Round(al*255) != a {
		al = math.Round(a/255*1000) / 1000
	}
	return "rgba(" + b(c.R) + ", " + b(c.G) + ", " + b(c.B) + ", " + strconv.FormatFloat(al, 'f', -1, 64) + ")"
}

// CanvasText is c as a canvas's fillStyle says it: #rrggbb for an opaque
// one of the old syntaxes.
func (c Color) CanvasText() string {
	if w, ok := c.spaced(); c.A < 1 || ok && !(w.old && w.none != 0) {
		return c.String()
	}
	const hex = "0123456789abcdef"
	out := []byte{'#'}
	for _, f := range []float32{c.R, c.G, c.B} {
		v := int(float64(clamp01(f))*255 + 0.5 + nudge)
		out = append(out, hex[v>>4], hex[v&15])
	}
	return string(out)
}

// nudge makes up for halves lost to float32.
const nudge = 2e-3

func clamp01(f float32) float32 { return max(0, min(1, f)) }

// colorCtx is what resolving a colour needs: currentcolor and the scheme.
type colorCtx struct {
	u       *units // (nil: none in particular)
	raw     bool   // to be mixed, or relative to: hsl() and hwb() as they are
	current Color
	dark    bool
	accent  *Color // what AccentColor is (nil: the system's)
}

// SystemColors are CSS system colours, light then dark.
var systemColors = map[string][2]Color{
	"canvas":           {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"canvastext":       {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"linktext":         {RGB8(0, 0, 238), RGB8(158, 158, 255)},
	"visitedtext":      {RGB8(85, 26, 139), RGB8(208, 173, 240)},
	"activetext":       {RGB8(255, 0, 0), RGB8(255, 158, 158)},
	"buttonface":       {RGB8(239, 239, 239), RGB8(107, 107, 107)},
	"buttontext":       {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"buttonborder":     {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"field":            {RGB8(255, 255, 255), RGB8(59, 59, 59)},
	"fieldtext":        {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"highlight":        {RGB8(181, 213, 255), RGB8(38, 79, 120)},
	"highlighttext":    {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"selecteditem":     {RGB8(0, 117, 255), RGB8(153, 200, 255)},
	"selecteditemtext": {RGB8(255, 255, 255), RGB8(59, 59, 59)},
	"mark":             {RGB8(255, 255, 0), RGB8(255, 255, 0)},
	"marktext":         {RGB8(0, 0, 0), RGB8(0, 0, 0)},
	"graytext":         {RGB8(109, 109, 109), RGB8(132, 132, 132)},
	"accentcolor":      {RGB8(0, 117, 255), RGB8(153, 200, 255)},
	"accentcolortext":  {RGB8(255, 255, 255), RGB8(0, 0, 0)},
	// Deprecated ones, still seen.
	"window":                        {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"windowtext":                    {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"buttonhighlight":               {RGB8(239, 239, 239), RGB8(107, 107, 107)},
	"buttonshadow":                  {RGB8(118, 118, 118), RGB8(107, 107, 107)},
	"threeddarkshadow":              {RGB8(118, 118, 118), RGB8(107, 107, 107)},
	"threedface":                    {RGB8(239, 239, 239), RGB8(107, 107, 107)},
	"threedhighlight":               {RGB8(118, 118, 118), RGB8(107, 107, 107)},
	"threedshadow":                  {RGB8(118, 118, 118), RGB8(107, 107, 107)},
	"infobackground":                {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"infotext":                      {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"menu":                          {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"menutext":                      {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"scrollbar":                     {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"background":                    {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"activeborder":                  {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"activecaption":                 {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"appworkspace":                  {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"captiontext":                   {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"inactiveborder":                {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"inactivecaption":               {RGB8(255, 255, 255), RGB8(18, 18, 18)},
	"inactivecaptiontext":           {RGB8(128, 128, 128), RGB8(128, 128, 128)},
	"windowframe":                   {RGB8(118, 118, 118), RGB8(107, 107, 107)},
	"-webkit-link":                  {RGB8(0, 0, 238), RGB8(158, 158, 255)},
	"-moz-default-color":            {RGB8(0, 0, 0), RGB8(255, 255, 255)},
	"-moz-default-background-color": {RGB8(255, 255, 255), RGB8(18, 18, 18)},
}

// inkOn is black or white, whichever is read better on c.
func inkOn(c Color) Color {
	lin := func(v float32) float64 {
		if v <= 0.03928 {
			return float64(v) / 12.92
		}
		return math.Pow((float64(v)+0.055)/1.055, 2.4)
	}
	if l := 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B); 1.05/(l+0.05) >= 3 {
		return RGB8(255, 255, 255)
	}
	return RGB8(0, 0, 0)
}

// ParseColor parses a CSS colour (system colours as in a light scheme;
// currentcolor as black).
func ParseColor(s string) (Color, bool) {
	return parseColor(css.Tokenize(s), colorCtx{current: RGB8(0, 0, 0)})
}

// parseColor reads a colour from a value's tokens.
func parseColor(ts []css.Token, cc colorCtx) (Color, bool) {
	ts = css.TrimWS(ts)
	if len(ts) == 0 {
		return Color{}, false
	}
	t := ts[0]
	if len(ts) == 1 {
		switch t.Kind {
		case css.Ident:
			kw := strings.ToLower(t.Value)
			if len(kw) != len(t.Value) {
				return Color{}, false // (a K that's Kelvin's isn't a k)
			}
			if kw == "currentcolor" {
				return cc.current, true
			}
			if cc.accent != nil {
				switch kw {
				case "accentcolor":
					return *cc.accent, true
				case "accentcolortext":
					return inkOn(*cc.accent), true
				}
			}
			if sc, ok := systemColors[kw]; ok {
				if cc.dark {
					return sc[1], true
				}
				return sc[0], true
			}
			c, ok := zcss.ParseColor(kw)
			return Color{R: c.R, G: c.G, B: c.B, A: c.A}, ok
		case css.Hash:
			c, ok := zcss.ParseColor("#" + t.Value)
			return Color{R: c.R, G: c.G, B: c.B, A: c.A}, ok
		}
		return Color{}, false
	}
	if t.Kind != css.Function {
		return Color{}, false
	}
	inner, next := css.Block(ts, 0)
	if len(css.TrimWS(ts[next:])) > 0 {
		return Color{}, false
	}
	switch t.Value {
	case "rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch", "color":
		return colorFunc(t.Value, inner, cc)
	case "alpha":
		return alphaFunc(inner, cc)
	case "color-mix":
		return colorMix(inner, cc)
	case "contrast-color":
		// White or black, whichever contrasts more with the colour
		// (WCAG 2.1 contrast ratio; white on a tie).
		c, ok := parseColor(css.TrimWS(inner), cc)
		if !ok {
			return Color{}, false
		}
		lin := func(v float32) float64 {
			x := float64(v)
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		y := 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
		if 1.05/(y+0.05) >= (y+0.05)/0.05 {
			return Color{R: 1, G: 1, B: 1, A: 1}, true
		}
		return Color{A: 1}, true
	case "light-dark":
		args := css.SplitTop(inner, css.Comma)
		if len(args) != 2 {
			return Color{}, false
		}
		if cc.dark {
			return parseColor(args[1], cc)
		}
		return parseColor(args[0], cc)
	}
	return Color{}, false
}

// colorArgs are a colour function's arguments: its components (each a
// token, or a function's), its alpha (nil: none said), and the origin
// colour of relative syntax (rgb(from x r g b)). commas: they were
// separated by commas, as the old syntax had them.
func colorArgs(inner []css.Token) (ch [][]css.Token, alpha, from []css.Token, commas, ok bool) {
	if parts := css.SplitTop(inner, css.Comma); len(parts) > 1 {
		for _, p := range parts {
			ws := words(p)
			if len(ws) != 1 {
				return nil, nil, nil, true, false
			}
			ch = append(ch, ws[0])
		}
		if len(ch) == 4 {
			ch, alpha = ch[:3], ch[3]
		}
		return ch, alpha, nil, true, len(ch) == 3
	}
	ws := words(inner)
	if len(ws) > 1 && kw(ws[0]) == "from" {
		from, ws = ws[1], ws[2:]
	}
	if n := len(ws); n == 5 && len(ws[3]) == 1 && ws[3][0].Is('/') {
		ws, alpha = ws[:3], ws[4]
	}
	return ws, alpha, from, false, len(ws) == 3
}

// component reads a colour's component: a number, a percentage (n of
// 100), an angle, or none; or one of vars, or a sum of them.
func component(w []css.Token, vars map[string]component1, u *units) (component1, bool) {
	t := w[0]
	if t.Kind == css.Function {
		if vars != nil {
			sub := append([]css.Token(nil), w...)
			for i, x := range sub {
				if x.Kind == css.Ident {
					if v, ok := vars[strings.ToLower(x.Value)]; ok {
						sub[i] = css.Token{Kind: css.Number, Num: v.n}
					}
				}
			}
			w = sub
		}
		own := units{em: 16, rem: 16, vw: 8, vh: 6, ch: 8, ex: 8, lh: 19.2, rlh: 19.2}
		if u != nil {
			own = *u
		}
		own.pctOwn = true
		e, ok := own.parseMath(w)
		if !ok {
			return component1{}, false
		}
		v, ok := e.fold()
		if math.IsNaN(v.n) {
			v.n = 0
		}
		switch {
		case !ok:
		case v.kind == kPercent:
			return component1{n: v.n, unit: '%'}, true
		case v.kind == kAngle:
			return component1{n: v.n, unit: 'd'}, true
		case v.kind == kNumber:
			return component1{n: v.n}, true
		}
		return component1{}, false
	}
	if len(w) != 1 {
		return component1{}, false
	}
	switch t.Kind {
	case css.Number:
		return component1{n: t.Num}, true
	case css.Percentage:
		return component1{n: t.Num, unit: '%'}, true
	case css.Dimension:
		a, ok := parseAngle(t)
		return component1{n: a, unit: 'd'}, ok
	case css.Ident:
		k := strings.ToLower(t.Value)
		if k == "none" {
			return component1{none: true}, true
		}
		v, ok := vars[k]
		return v, ok
	}
	return component1{}, false
}

// component1 is a component's value: its unit is '%', 'd' (degrees) or 0.
type component1 struct {
	n    float64
	unit byte
	none bool
}

// colorFuncs are the colour functions' spaces, their components' names
// and what 100% of each is.
var colorFuncs = map[string]struct {
	sp    space
	names string
	full  [3]float64
}{
	"rgb": {spRGB, "rgb", [3]float64{255, 255, 255}}, "rgba": {spRGB, "rgb", [3]float64{255, 255, 255}},
	"hsl": {spHSL, "hsl", [3]float64{0, 100, 100}}, "hsla": {spHSL, "hsl", [3]float64{0, 100, 100}},
	"hwb": {spHWB, "hwb", [3]float64{0, 100, 100}},
	"lab": {spLab, "lab", [3]float64{100, 125, 125}}, "oklab": {spOklab, "lab", [3]float64{1, 0.4, 0.4}},
	"lch": {spLCH, "lch", [3]float64{100, 150, 0}}, "oklch": {spOklch, "lch", [3]float64{1, 0.4, 0}},
}

// colorFunc reads one of the functions with components: rgb() to
// oklch(), and color().
func colorFunc(fn string, inner []css.Token, cc colorCtx) (Color, bool) {
	inner = css.TrimWS(inner)
	f := colorFuncs[fn]
	if fn == "color" {
		// color([from x] space c1 c2 c3 [/ a])
		ws := words(inner)
		at := 0
		if len(ws) > 2 && kw(ws[0]) == "from" {
			at = 2
		}
		if at >= len(ws) {
			return Color{}, false
		}
		sp, ok := spaceOf(kw(ws[at]), false)
		if !ok {
			return Color{}, false
		}
		f.sp, f.names, f.full = sp, "rgb", [3]float64{1, 1, 1}
		if sp == spXYZ50 || sp == spXYZ65 {
			f.names = "xyz"
		}
		inner = join(append(ws[:at:at], ws[at+1:]...))
	}
	ch, at, from, commas, ok := colorArgs(inner)
	if !ok || commas && f.sp != spRGB && f.sp != spHSL || commas && fn == "color" {
		return Color{}, false
	}
	old := f.sp == spHSL || f.sp == spHWB || fn == "rgb" || fn == "rgba"
	// How a component is said, of how it's kept.
	scale := [3]float64{1, 1, 1}
	switch {
	case fn == "rgb" || fn == "rgba":
		scale = [3]float64{255, 255, 255}
	case f.sp == spHSL || f.sp == spHWB:
		scale = [3]float64{1, 100, 100}
	}
	var vars map[string]component1
	if from != nil {
		cc := cc
		cc.raw = true
		base, ok := parseColor(from, cc)
		if !ok {
			return Color{}, false
		}
		b, _ := base.spaced()
		b = b.to(f.sp)
		vars = map[string]component1{"alpha": {n: b.a, none: b.none&alphaNone != 0}}
		for i := range 3 {
			vars[f.names[i:i+1]] = component1{n: b.v[i] * scale[i], none: b.none&(1<<i) != 0}
		}
	}
	s := spaced{sp: f.sp, a: 1, old: old}
	hue := f.sp.hue()
	unit := byte(1)
	for i, w := range ch {
		c, ok := component(w, vars, cc.u)
		switch {
		case !ok, commas && c.none, c.unit == 'd' && i != hue, c.unit == '%' && i == hue:
			return Color{}, false
		case commas && f.sp == spRGB:
			// (all numbers, or all percentages)
			if unit != 1 && c.unit != unit {
				return Color{}, false
			}
			unit = c.unit
		case commas && f.sp == spHSL && i > 0 && c.unit != '%':
			return Color{}, false
		}
		switch {
		case c.none:
			s.none |= 1 << i
			continue
		case c.unit == '%':
			c.n *= f.full[i] / 100
		}
		s.v[i] = f.sp.limit(i, c.n/scale[i], old && from == nil)
	}
	switch {
	case at != nil:
		if s.a, ok = alphaOf(at, vars, &s.none, cc.u); !ok || commas && s.none != 0 {
			return Color{}, false
		}
	case from != nil:
		if a := vars["alpha"]; a.none {
			s.none |= alphaNone
		} else {
			s.a = a.n
		}
	}
	switch {
	case old && s.none == 0 && from == nil && cc.raw && f.sp != spRGB:
		// (to be mixed, or taken from, as it is)
	case old && s.none == 0 && from == nil:
		return s.legacy(), true
	case old && s.none == 0:
		s = s.to(spRGB)
	}
	return s.color(), true
}

// limit is component i as a colour in s can have it. An old syntax's
// (clamp) are kept within sRGB.
func (s space) limit(i int, v float64, clamp bool) float64 {
	switch {
	case math.IsNaN(v):
		return 0
	case i == s.hue():
		if math.IsInf(v, 0) {
			return 0
		}
		return degrees(v)
	case i == 0 && (s == spLab || s == spLCH):
		return max(0, min(100, v))
	case i == 0 && (s == spOklab || s == spOklch):
		return max(0, min(1, v))
	case i == 1 && (s == spLCH || s == spOklch || s == spHSL && !clamp):
		return max(0, v)
	case clamp && s == spHWB:
		return max(0, v)
	case clamp:
		return max(0, min(1, v))
	}
	return v
}

// alphaOf reads an alpha: 0 to 1, its bit put in none if it's none.
func alphaOf(w []css.Token, vars map[string]component1, none *uint8, u *units) (float64, bool) {
	c, ok := component(w, vars, u)
	switch {
	case !ok || c.unit == 'd':
		return 0, false
	case c.none:
		*none |= alphaNone
		return 0, true
	case c.unit == '%':
		c.n /= 100
	}
	return max(0, min(1, c.n)), true
}

// alphaFunc is alpha(from <color> / alpha).
func alphaFunc(inner []css.Token, cc colorCtx) (Color, bool) {
	ws := words(inner)
	if len(ws) != 4 || len(ws[2]) != 1 || !ws[2][0].Is('/') || kw(ws[0]) != "from" {
		return Color{}, false
	}
	raw := cc
	raw.raw = true
	c, ok := parseColor(ws[1], raw)
	if !ok {
		return Color{}, false
	}
	s, _ := c.spaced()
	if s.none == 0 && (s.sp == spHSL || s.sp == spHWB) {
		s = s.to(spRGB)
	}
	vars := map[string]component1{"alpha": {n: s.a, none: s.none&alphaNone != 0}}
	s.none &^= alphaNone
	if s.a, ok = alphaOf(ws[3], vars, &s.none, cc.u); !ok {
		return Color{}, false
	}
	return s.color(), true
}

// mixMethod reads an interpolation method, "in <space> [<how> hue]".
func mixMethod(ws [][]css.Token) (sp space, how string, ok bool) {
	if len(ws) < 2 || kw(ws[0]) != "in" {
		return 0, "", false
	}
	if sp, ok = spaceOf(kw(ws[1]), true); !ok {
		return 0, "", false
	}
	switch len(ws) {
	case 2:
		return sp, "shorter", true
	case 4:
		switch how = kw(ws[2]); how {
		case "shorter", "longer", "increasing", "decreasing":
			return sp, how, sp.hue() >= 0 && kw(ws[3]) == "hue"
		}
	}
	return 0, "", false
}

// mixPart is one of color-mix()'s colours: its tokens, and how much of it
// (pct: said).
type mixPart struct {
	color []css.Token
	share []css.Token // its percentage as said
	n     float64
	pct   bool
}

// mixArgs reads color-mix()'s arguments.
func mixArgs(inner []css.Token) (sp space, how string, parts [2]mixPart, ok bool) {
	args := css.SplitTop(inner, css.Comma)
	sp, how = spOklab, "shorter"
	if len(args) == 3 {
		if sp, how, ok = mixMethod(words(args[0])); !ok {
			return
		}
		args = args[1:]
	}
	if len(args) != 2 {
		return sp, how, parts, false
	}
	for i, a := range args {
		ws, p := words(a), &parts[i]
		for j, w := range ws {
			if w[0].Kind != css.Percentage && !(w[0].Kind == css.Function && isMath(w[0].Value)) {
				continue
			}
			c, isPct := component(w, nil, nil)
			if !isPct || c.unit != '%' || c.n < 0 || c.n > 100 || len(ws) != 2 {
				return sp, how, parts, false
			}
			p.share, p.n, p.pct = w, c.n, true
			ws = [][]css.Token{ws[1-j]}
			break
		}
		if len(ws) != 1 {
			return sp, how, parts, false
		}
		p.color = ws[0]
	}
	return sp, how, parts, true
}

// colorMix handles color-mix([in <space>,] c1 [p1], c2 [p2]).
func colorMix(inner []css.Token, cc colorCtx) (Color, bool) {
	sp, how, parts, ok := mixArgs(inner)
	if !ok {
		return Color{}, false
	}
	cc.raw = true
	var cs [2]spaced
	for i, p := range parts {
		c, ok := parseColor(p.color, cc)
		if !ok {
			return Color{}, false
		}
		cs[i], _ = c.spaced()
	}
	a, b := parts[0], parts[1]
	switch {
	case !a.pct && !b.pct:
		a.n, b.n = 50, 50
	case !a.pct:
		a.n = 100 - b.n
	case !b.pct:
		b.n = 100 - a.n
	}
	total := a.n + b.n
	t := 0.5
	if total > 0 {
		t = b.n / total
	}
	s := lerpSpaced(cs[0], cs[1], t, sp, how)
	s.a *= min(total, 100) / 100
	if sp == spHSL || sp == spHWB {
		if s.old = true; s.none&^alphaNone == 0 {
			s = s.to(spRGB)
		}
	}
	return s.color(), true
}
