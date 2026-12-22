package style

import (
	"math"
	"strings"

	zcss "github.com/undefinedopcode/zeropoint/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Color is a straight-alpha sRGB colour, components from 0 to 1.
type Color struct{ R, G, B, A float32 }

// Transparent is no colour.
var Transparent = Color{}

// RGB8 is a colour from 8-bit components.
func RGB8(r, g, b uint8) Color {
	return Color{float32(r) / 255, float32(g) / 255, float32(b) / 255, 1}
}

// Opaque says whether c covers what's under it.
func (c Color) Opaque() bool { return c.A >= 1 }

// Invisible says whether c draws nothing.
func (c Color) Invisible() bool { return c.A <= 0 }

// String writes c as CSS.
func (c Color) String() string {
	b := func(f float32) string {
		return fmtF(float32(math.Round(float64(clamp01(f)) * 255)))
	}
	if c.A >= 1 {
		return "rgb(" + b(c.R) + ", " + b(c.G) + ", " + b(c.B) + ")"
	}
	return "rgba(" + b(c.R) + ", " + b(c.G) + ", " + b(c.B) + ", " + fmtF(float32(math.Round(float64(c.A)*1000)/1000)) + ")"
}

func clamp01(f float32) float32 { return max(0, min(1, f)) }

// colorCtx is what resolving a colour needs: currentcolor and the scheme.
type colorCtx struct {
	current Color
	dark    bool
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
	"buttonborder":     {RGB8(118, 118, 118), RGB8(107, 107, 107)},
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
			if kw == "currentcolor" {
				return cc.current, true
			}
			if sc, ok := systemColors[kw]; ok {
				if cc.dark {
					return sc[1], true
				}
				return sc[0], true
			}
			c, ok := zcss.ParseColor(kw)
			return Color(c), ok
		case css.Hash:
			c, ok := zcss.ParseColor("#" + t.Value)
			return Color(c), ok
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
	case "rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch":
		return colorFunc(t.Value, inner, cc)
	case "color":
		return colorSpace(inner, cc)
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

// colorArgs splits a colour function's arguments: three channels and an
// alpha, comma or space separated (with / before the alpha). from is the
// origin colour of relative syntax (rgb(from x r g b)), or nil.
func colorArgs(inner []css.Token) (chans []css.Token, alpha *css.Token, from []css.Token, ok bool) {
	var toks []css.Token
	inner = css.TrimWS(inner)
	if len(inner) > 0 && inner[0].IsIdent("from") {
		// from <color> then channels: take the colour's tokens up to the
		// channel keywords' start; good enough for a single-token or a
		// function colour.
		i := 1
		for i < len(inner) && inner[i].Kind == css.Whitespace {
			i++
		}
		if i >= len(inner) {
			return nil, nil, nil, false
		}
		end := i + 1
		if inner[i].Kind == css.Function {
			_, end = css.Block(inner, i)
		}
		from = inner[i:end]
		inner = inner[end:]
	}
	commas := false
	for _, x := range inner {
		if x.Kind == css.Comma {
			commas = true
		}
	}
	slash := -1
	for _, x := range inner {
		switch {
		case x.Kind == css.Whitespace:
		case x.Kind == css.Comma:
		case x.Is('/'):
			slash = len(toks)
		default:
			toks = append(toks, x)
		}
	}
	switch {
	case len(toks) == 3:
	case len(toks) == 4 && (commas || slash == 3):
		alpha = &toks[3]
	default:
		return nil, nil, nil, false
	}
	return toks[:3], alpha, from, true
}

// channel reads a channel: a number, scaled by full for percentages (a
// percentage of pct), or none.
func channel(t css.Token, full float64) (float64, bool) {
	switch t.Kind {
	case css.Number:
		return t.Num, true
	case css.Percentage:
		return t.Num / 100 * full, true
	case css.Ident:
		if t.IsIdent("none") {
			return 0, true
		}
	}
	return 0, false
}

func hue(t css.Token) (float64, bool) {
	if t.Kind == css.Number {
		return t.Num, true
	}
	if t.IsIdent("none") {
		return 0, true
	}
	return parseAngle(t)
}

func alphaOf(t *css.Token) (float32, bool) {
	if t == nil {
		return 1, true
	}
	a, ok := channel(*t, 1)
	return clamp01(float32(a)), ok
}

func colorFunc(fn string, inner []css.Token, cc colorCtx) (Color, bool) {
	ch, at, from, ok := colorArgs(inner)
	if !ok {
		return Color{}, false
	}
	if from != nil {
		return relativeColor(fn, from, ch, at, cc)
	}
	a, ok := alphaOf(at)
	if !ok {
		return Color{}, false
	}
	var c Color
	switch fn {
	case "rgb", "rgba":
		var v [3]float64
		for i, t := range ch {
			x, ok := channel(t, 255)
			if !ok {
				return Color{}, false
			}
			v[i] = x / 255
		}
		c = Color{float32(v[0]), float32(v[1]), float32(v[2]), a}
	case "hsl", "hsla":
		h, ok1 := hue(ch[0])
		s, ok2 := channel(ch[1], 100)
		l, ok3 := channel(ch[2], 100)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		r, g, b := hslRGB(h, s/100, l/100)
		c = Color{float32(r), float32(g), float32(b), a}
	case "hwb":
		h, ok1 := hue(ch[0])
		w, ok2 := channel(ch[1], 100)
		bk, ok3 := channel(ch[2], 100)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		w, bk = w/100, bk/100
		if w+bk >= 1 {
			g := w / (w + bk)
			c = Color{float32(g), float32(g), float32(g), a}
			break
		}
		r, g, b := hslRGB(h, 1, 0.5)
		f := func(x float64) float32 { return float32(x*(1-w-bk) + w) }
		c = Color{f(r), f(g), f(b), a}
	case "lab", "oklab":
		lmax := 100.0
		abmax := 125.0
		if fn == "oklab" {
			lmax, abmax = 1, 0.4
		}
		l, ok1 := channel(ch[0], lmax)
		x, ok2 := channel(ch[1], abmax)
		y, ok3 := channel(ch[2], abmax)
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		c = labColor(fn == "oklab", l, x, y, a)
	case "lch", "oklch":
		lmax, cmax := 100.0, 150.0
		if fn == "oklch" {
			lmax, cmax = 1, 0.4
		}
		l, ok1 := channel(ch[0], lmax)
		chroma, ok2 := channel(ch[1], cmax)
		h, ok3 := hue(ch[2])
		if !ok1 || !ok2 || !ok3 {
			return Color{}, false
		}
		hr := h * math.Pi / 180
		c = labColor(fn == "oklch", l, chroma*math.Cos(hr), chroma*math.Sin(hr), a)
	}
	c.R, c.G, c.B = clamp01(c.R), clamp01(c.G), clamp01(c.B)
	return c, true
}

// relativeColor handles rgb(from <color> r g b) and the like, for rgb
// and hsl with channel keywords or numbers.
func relativeColor(fn string, from, ch []css.Token, at *css.Token, cc colorCtx) (Color, bool) {
	base, ok := parseColor(from, cc)
	if !ok {
		return Color{}, false
	}
	vars := map[string]float64{"alpha": float64(base.A)}
	switch fn {
	case "rgb", "rgba":
		vars["r"], vars["g"], vars["b"] = float64(base.R)*255, float64(base.G)*255, float64(base.B)*255
	case "hsl", "hsla":
		h, s, l := rgbHSL(float64(base.R), float64(base.G), float64(base.B))
		vars["h"], vars["s"], vars["l"] = h, s*100, l*100
	default:
		return Color{}, false
	}
	sub := func(t css.Token) css.Token {
		if t.Kind == css.Ident {
			if v, ok := vars[strings.ToLower(t.Value)]; ok {
				return css.Token{Kind: css.Number, Num: v}
			}
		}
		return t
	}
	var toks []css.Token
	for i, t := range ch {
		if i > 0 {
			toks = append(toks, css.Token{Kind: css.Whitespace})
		}
		toks = append(toks, sub(t))
	}
	if at != nil {
		toks = append(toks, css.Token{Kind: css.Delim, Value: "/"}, sub(*at))
	} else {
		toks = append(toks, css.Token{Kind: css.Delim, Value: "/"}, css.Token{Kind: css.Number, Num: vars["alpha"]})
	}
	return colorFunc(fn, toks, cc)
}

func hslRGB(h, s, l float64) (float64, float64, float64) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s, l = math.Max(0, math.Min(1, s)), math.Max(0, math.Min(1, l))
	f := func(n float64) float64 {
		k := math.Mod(n+h/30, 12)
		a := s * math.Min(l, 1-l)
		return l - a*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))
	}
	return f(0), f(8), f(4)
}

func rgbHSL(r, g, b float64) (h, s, l float64) {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	d := mx - mn
	if d == 0 {
		return 0, 0, l
	}
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

// labColor converts CIE Lab (D50) or Oklab to sRGB.
func labColor(ok bool, l, a, b float64, alpha float32) Color {
	var lr, lg, lb float64 // linear sRGB
	if ok {
		l_ := l + 0.3963377774*a + 0.2158037573*b
		m_ := l - 0.1055613458*a - 0.0638541728*b
		s_ := l - 0.0894841775*a - 1.2914855480*b
		L, M, S := l_*l_*l_, m_*m_*m_, s_*s_*s_
		lr = 4.0767416621*L - 3.3077115913*M + 0.2309699292*S
		lg = -1.2684380046*L + 2.6097574011*M - 0.3413193965*S
		lb = -0.0041960863*L - 0.7034186147*M + 1.7076147010*S
	} else {
		const k, e = 24389.0 / 27, 216.0 / 24389
		fy := (l + 16) / 116
		fx := fy + a/500
		fz := fy - b/200
		inv := func(f float64) float64 {
			if f*f*f > e {
				return f * f * f
			}
			return (116*f - 16) / k
		}
		x, y, z := inv(fx)*0.3457/0.3585, inv(fy), inv(fz)*(1-0.3457-0.3585)/0.3585
		if l <= k*e {
			y = l / k
		}
		// D50 XYZ to linear sRGB (with Bradford adaptation to D65).
		lr = 3.1341359569958707*x - 1.6173863321612538*y - 0.4906619460083532*z
		lg = -0.978795502912089*x + 1.916254567259524*y + 0.03344273116131949*z
		lb = 0.07195537988411677*x - 0.2289768264158322*y + 1.405386058324125*z
	}
	return Color{gammaEncode(lr), gammaEncode(lg), gammaEncode(lb), alpha}
}

func gammaEncode(v float64) float32 {
	s := 1.0
	if v < 0 {
		s, v = -1, -v
	}
	if v <= 0.0031308 {
		return clamp01(float32(s * 12.92 * v))
	}
	return clamp01(float32(s * (1.055*math.Pow(v, 1/2.4) - 0.055)))
}

func gammaDecode(v float32) float64 {
	f := float64(v)
	if f <= 0.04045 {
		return f / 12.92
	}
	return math.Pow((f+0.055)/1.055, 2.4)
}

// colorSpace handles color(<space> c1 c2 c3 [/ a]) for the sRGB family.
func colorSpace(inner []css.Token, cc colorCtx) (Color, bool) {
	inner = css.TrimWS(inner)
	if len(inner) == 0 || inner[0].Kind != css.Ident {
		return Color{}, false
	}
	space := strings.ToLower(inner[0].Value)
	ch, at, _, ok := colorArgs(inner[1:])
	if !ok {
		return Color{}, false
	}
	a, ok := alphaOf(at)
	if !ok {
		return Color{}, false
	}
	var v [3]float64
	for i, t := range ch {
		x, ok := channel(t, 1)
		if !ok {
			return Color{}, false
		}
		v[i] = x
	}
	switch space {
	case "srgb", "display-p3", "a98-rgb", "prophoto-rgb", "rec2020":
		// Wide-gamut spaces are shown as if sRGB: close for in-gamut
		// colours, which is what pages use.
		return Color{clamp01(float32(v[0])), clamp01(float32(v[1])), clamp01(float32(v[2])), a}, true
	case "srgb-linear":
		return Color{gammaEncode(v[0]), gammaEncode(v[1]), gammaEncode(v[2]), a}, true
	case "xyz", "xyz-d65":
		r := 3.2409699419045226*v[0] - 1.537383177570094*v[1] - 0.4986107602930034*v[2]
		g := -0.9692436362808796*v[0] + 1.8759675015077202*v[1] + 0.04155505740717559*v[2]
		b := 0.05563007969699366*v[0] - 0.20397695888897652*v[1] + 1.0569715142428786*v[2]
		return Color{gammaEncode(r), gammaEncode(g), gammaEncode(b), a}, true
	}
	return Color{}, false
}

// colorMix handles color-mix(in <space>, c1 [p1], c2 [p2]), mixing in
// sRGB, linear sRGB or Oklab (other spaces mix as Oklab).
func colorMix(inner []css.Token, cc colorCtx) (Color, bool) {
	args := css.SplitTop(inner, css.Comma)
	if len(args) != 3 {
		return Color{}, false
	}
	method := css.TrimWS(args[0])
	if len(method) < 3 || !method[0].IsIdent("in") {
		return Color{}, false
	}
	space := ""
	for _, t := range method[1:] {
		if t.Kind == css.Ident {
			space = strings.ToLower(t.Value)
			break
		}
	}
	type part struct {
		c   Color
		pct float64
		set bool
	}
	read := func(ts []css.Token) (part, bool) {
		ts = css.TrimWS(ts)
		var p part
		// The percentage may be before or after the colour.
		if n := len(ts); n > 0 && ts[n-1].Kind == css.Percentage {
			p.pct, p.set = ts[n-1].Num, true
			ts = ts[:n-1]
		} else if n > 0 && ts[0].Kind == css.Percentage {
			p.pct, p.set = ts[0].Num, true
			ts = ts[1:]
		}
		c, ok := parseColor(ts, cc)
		p.c = c
		return p, ok
	}
	a, ok1 := read(args[1])
	b, ok2 := read(args[2])
	if !ok1 || !ok2 {
		return Color{}, false
	}
	switch {
	case !a.set && !b.set:
		a.pct, b.pct = 50, 50
	case !a.set:
		a.pct = 100 - b.pct
	case !b.set:
		b.pct = 100 - a.pct
	}
	total := a.pct + b.pct
	if total <= 0 {
		return Color{}, false
	}
	alphaMul := math.Min(total, 100) / 100
	wa, wb := a.pct/total, b.pct/total
	// Premultiplied interpolation.
	aa, ab := float64(a.c.A), float64(b.c.A)
	alpha := aa*wa + ab*wb
	mix := func(x, y float64) float64 {
		if alpha == 0 {
			return 0
		}
		return (x*aa*wa + y*ab*wb) / alpha
	}
	var out Color
	switch space {
	case "srgb":
		out = Color{float32(mix(float64(a.c.R), float64(b.c.R))), float32(mix(float64(a.c.G), float64(b.c.G))), float32(mix(float64(a.c.B), float64(b.c.B))), 0}
	case "srgb-linear":
		out = Color{gammaEncode(mix(gammaDecode(a.c.R), gammaDecode(b.c.R))), gammaEncode(mix(gammaDecode(a.c.G), gammaDecode(b.c.G))), gammaEncode(mix(gammaDecode(a.c.B), gammaDecode(b.c.B))), 0}
	default: // oklab, oklch, lab, lch, xyz…: Oklab
		la, xa, ya := toOklab(a.c)
		lb, xb, yb := toOklab(b.c)
		out = labColor(true, mix(la, lb), mix(xa, xb), mix(ya, yb), 0)
	}
	out.A = float32(alpha * alphaMul)
	return out, true
}

func toOklab(c Color) (float64, float64, float64) {
	r, g, b := gammaDecode(c.R), gammaDecode(c.G), gammaDecode(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s
}
