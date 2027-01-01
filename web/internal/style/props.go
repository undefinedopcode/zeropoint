package style

import (
	"cmp"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"

	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// computer computes one element's values.
type computer struct {
	cornerSizes bool // (shapes may be as big as their box's corners are far)
	s, parent   *Style
	u           units
	cc          colorCtx
	// base resolves the URLs of the declaration being applied.
	base *url.URL
	root bool
	// body is the <body>'s colour, for tables in quirks mode.
	body *Color
	// listIn and contentIn are the trees (nil: the document's) of the
	// rules list-style-type and content are from, if they're the page's:
	// the counter styles they name are looked for there.
	listIn, contentIn **dom.Node
}

// prop is a longhand property.
type prop struct {
	name      string
	inherited bool
	initial   []css.Token
	// apply sets the property from a value (not a CSS-wide keyword),
	// reporting false for one it doesn't accept.
	apply func(c *computer, v []css.Token) bool
	// copy copies the property from src to dst (for inherit on a reset
	// property).
	copy func(dst, src *Style)
}

var props = map[string]*prop{}

func reg(name string, inherited bool, initial string, apply func(c *computer, v []css.Token) bool, cp func(dst, src *Style)) {
	props[name] = &prop{name: name, inherited: inherited, initial: css.Tokenize(initial), apply: apply, copy: cp}
}

func field[T any](get func(*Style) *T) func(dst, src *Style) {
	return func(dst, src *Style) { *get(dst) = *get(src) }
}

// kw is a value's single keyword, lower case, or "".
func kw(v []css.Token) string {
	v = css.TrimWS(v)
	if len(v) == 1 && v[0].Kind == css.Ident {
		return strings.ToLower(v[0].Value)
	}
	return ""
}

// keywords reads one of the keywords into *dst.
func keywords(get func(*Style) *string, allowed ...string) func(c *computer, v []css.Token) bool {
	set := map[string]bool{}
	for _, a := range allowed {
		set[a] = true
	}
	return func(c *computer, v []css.Token) bool {
		k := kw(v)
		if !set[k] {
			return false
		}
		*get(c.s) = k
		return true
	}
}

func length(get func(*Style) *Length, o lengthOpts) func(c *computer, v []css.Token) bool {
	return func(c *computer, v []css.Token) bool {
		l, ok := c.u.parseLength(v, o)
		if ok {
			*get(c.s) = l
		}
		return ok
	}
}

func colorProp(get func(*Style) *Color) func(c *computer, v []css.Token) bool {
	return func(c *computer, v []css.Token) bool {
		col, ok := parseColor(v, c.cc)
		if ok {
			*get(c.s) = col
		}
		return ok
	}
}

func tokens(get func(*Style) *[]css.Token, none bool) func(c *computer, v []css.Token) bool {
	return func(c *computer, v []css.Token) bool {
		if none && (kw(v) == "none" || kw(v) == "auto" || kw(v) == "normal") {
			*get(c.s) = nil
			return true
		}
		*get(c.s) = append([]css.Token(nil), v...)
		return true
	}
}

// placedURLs is v with its url()s resolved against the style sheet it's
// in, which isn't known once it's kept (one of the document's own stays
// as it's written).
func (c *computer) placedURLs(v []css.Token) []css.Token {
	out := v
	for i, t := range v {
		in := t.Kind == css.String && i > 0 && v[i-1].Kind == css.Function && strings.EqualFold(v[i-1].Value, "url")
		if t.Kind != css.URL && !in || t.Value == "" || strings.HasPrefix(t.Value, "#") {
			continue
		}
		if &out[0] == &v[0] {
			out = append([]css.Token(nil), v...)
		}
		out[i].Value = c.resolveURL(t.Value)
	}
	return out
}

func (c *computer) resolveURL(s string) string {
	if c.base == nil {
		return s
	}
	u, err := wurl.Ref(c.base, strings.TrimSpace(s))
	if err != nil {
		return s
	}
	return u.String()
}

// urlImage is url(s)'s image.
func (c *computer) urlImage(s string) *Image {
	if id, ok := strings.CutPrefix(strings.TrimSpace(s), "#"); ok {
		return &Image{Ref: id, text: "url(" + quote("#"+id) + ")"}
	}
	return &Image{URL: c.resolveURL(s)}
}

// image reads an image value: url(), a gradient, or none (nil, true).
func (c *computer) image(v []css.Token) (*Image, bool) {
	v = css.TrimWS(v)
	if kw(v) == "none" {
		return nil, true
	}
	if len(v) == 0 {
		return nil, false
	}
	t := v[0]
	switch {
	case t.Kind == css.URL && len(v) == 1:
		return c.urlImage(t.Value), true
	case t.Kind == css.Function:
		inner, next := css.Block(v, 0)
		if len(css.TrimWS(v[next:])) > 0 {
			return nil, false
		}
		switch {
		case t.Value == "url" || t.Value == "src":
			u, mods, ok := css.URLArgs(inner)
			if !ok {
				return nil, false
			}
			im := c.urlImage(u)
			if mods != "" && im.Ref == "" {
				im.text = "url(" + quote(im.URL) + mods + ")"
			}
			return im, true
		case strings.HasSuffix(t.Value, "gradient"):
			text, _ := gradientText(v[:next], c)
			g := c.gradient(v[:next])
			if g == nil && !strings.HasPrefix(strings.ToLower(t.Value), "-") {
				return nil, false
			}
			return &Image{Gradient: append([]css.Token(nil), v[:next]...), Grad: g, text: text}, true
		case t.Value == "image":
			col, ok := parseColor(inner, c.cc)
			if !ok {
				return nil, false
			}
			return &Image{Gradient: append([]css.Token(nil), v[:next]...), text: "image(" + col.String() + ")",
				Grad: &Gradient{Kind: "linear", Stops: []Stop{{Color: col}, {Color: col}}}}, true
		case t.Value == "light-dark":
			if args := css.SplitTop(inner, css.Comma); len(args) == 2 {
				a, ok1 := c.image(css.TrimWS(args[0]))
				b, ok2 := c.image(css.TrimWS(args[1]))
				if !ok1 || !ok2 {
					return nil, false
				}
				if c.cc.dark {
					return b, true
				}
				return a, true
			}
		case t.Value == "image-set" || t.Value == "-webkit-image-set":
			text, ok := imageSetText(v[:next], c)
			if !ok {
				return nil, false
			}
			im := c.fromSet(css.SplitTop(inner, css.Comma))
			im.text = text
			return im, true
		}
	}
	return nil, false
}

// ----------------------------------------------------------- the table --

var sideNames = [4]string{"top", "right", "bottom", "left"}
var cornerNames = [4]string{"top-left", "top-right", "bottom-right", "bottom-left"}

var borderStyles = []string{"none", "hidden", "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset"}

// lineWidth reads a border width: thin, medium, thick or a length.
func (c *computer) lineWidth(v []css.Token) (float32, bool) {
	switch kw(v) {
	case "thin":
		return float32(math.Floor(c.u.z(1))), true
	case "medium":
		return float32(math.Floor(c.u.z(3))), true
	case "thick":
		return float32(math.Floor(c.u.z(5))), true
	}
	l, ok := c.u.parseLength(v, 0)
	if !ok || l.HasPct() {
		return 0, false
	}
	w := l.Px
	// Widths snap to device pixels, at least one if not zero.
	if w > 0 && w < 1 {
		w = 1
	}
	return float32(math.Floor(float64(w))), true
}

func init() {
	// Inherited text properties.
	color := colorProp(func(s *Style) *Color { return &s.Color })
	reg("color", true, "canvastext", func(c *computer, v []css.Token) bool {
		if c.body != nil && kw(v) == bodyInherit {
			c.s.Color = *c.body
			return true
		}
		return color(c, v)
	}, nil)
	reg("text-align", true, "start", keywords(func(s *Style) *string { return &s.TextAlign },
		"start", "end", "left", "right", "center", "justify", "-webkit-match-parent", "-webkit-left", "-webkit-right", "-webkit-center", "-internal-center", "-moz-left", "-moz-right", "-moz-center"), nil)
	reg("text-align-last", true, "auto", keywords(func(s *Style) *string { return &s.TextAlignLast },
		"auto", "start", "end", "left", "right", "center", "justify"), nil)
	reg("text-indent", true, "0", func(c *computer, v []css.Token) bool {
		w, hanging, each, ok := indentOf(v)
		if !ok {
			return false
		}
		l, ok := c.u.parseLength(w, allowPct|allowNeg)
		if ok {
			c.s.TextIndent, c.s.IndentHangs, c.s.IndentEach = l, hanging, each
		}
		return ok
	}, nil)
	reg("text-transform", true, "none", keywords(func(s *Style) *string { return &s.TextTransform },
		"none", "capitalize", "uppercase", "lowercase", "math-auto"), nil)
	reg("letter-spacing", true, "normal", func(c *computer, v []css.Token) bool {
		if kw(v) == "normal" {
			c.s.LetterSpacing, c.s.LetterPct = 0, Length{}
			return true
		}
		l, ok := c.u.parseLength(v, allowNeg|allowPct)
		if ok {
			c.s.LetterSpacing, c.s.LetterPct = l.Resolve(float32(c.u.em)), Length{}
			if l.HasPct() {
				c.s.LetterPct = l
			}
		}
		return ok
	}, nil)
	reg("word-spacing", true, "normal", func(c *computer, v []css.Token) bool {
		if kw(v) == "normal" {
			c.s.WordSpacing, c.s.WordPct = 0, Length{}
			return true
		}
		l, ok := c.u.parseLength(v, allowNeg|allowPct)
		if ok {
			c.s.WordSpacing, c.s.WordPct = l.Resolve(float32(c.u.em)), Length{}
			if l.HasPct() {
				c.s.WordPct = l
			}
		}
		return ok
	}, nil)
	reg("white-space-collapse", true, "collapse", keywords(func(s *Style) *string { return &s.WhiteSpaceCollapse },
		"collapse", "preserve", "preserve-breaks", "break-spaces"), nil)
	// TextWrap is the mode, or the style when that wraps and is balance
	// or pretty: either may come first.
	wrapOf := func(st *Style, mode string) {
		st.TextWrap = mode
		if mode != "nowrap" && (st.TextWrapStyle == "balance" || st.TextWrapStyle == "pretty") {
			st.TextWrap = st.TextWrapStyle
		}
	}
	reg("text-wrap-mode", true, "wrap", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "wrap", "nowrap":
			wrapOf(c.s, k)
			return true
		}
		return false
	}, nil)
	reg("text-wrap-style", true, "auto", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "auto", "stable", "balance", "pretty":
			c.s.TextWrapStyle = k
			if k == "auto" {
				c.s.TextWrapStyle = ""
			}
			mode := "wrap"
			if c.s.TextWrap == "nowrap" {
				mode = "nowrap"
			}
			wrapOf(c.s, mode)
			return true
		}
		return false
	}, nil)
	reg("word-break", true, "normal", keywords(func(s *Style) *string { return &s.WordBreak },
		"normal", "break-all", "keep-all", "break-word", "auto-phrase"), nil)
	reg("overflow-wrap", true, "normal", keywords(func(s *Style) *string { return &s.OverflowWrap },
		"normal", "anywhere", "break-word"), nil)
	reg("hyphens", true, "manual", keywords(func(s *Style) *string { return &s.Hyphens }, "none", "manual", "auto"), nil)
	reg("tab-size", true, "8", func(c *computer, v []css.Token) bool {
		if n, ok := c.u.numberFrom(v, 0); ok {
			c.s.TabSize, c.s.TabSizePx = float32(n), false
			return true
		}
		l, ok := c.u.parseLength(v, 0)
		if ok {
			c.s.TabSize, c.s.TabSizePx = l.Px, true
		}
		return ok
	}, nil)
	reg("direction", true, "ltr", keywords(func(s *Style) *string { return &s.Direction }, "ltr", "rtl"), nil)
	reg("unicode-bidi", false, "normal", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "normal", "embed", "isolate", "bidi-override", "isolate-override", "plaintext":
			c.s.UnicodeBidi = k
		case "-webkit-isolate", "-webkit-isolate-override", "-webkit-plaintext":
			c.s.UnicodeBidi = strings.TrimPrefix(k, "-webkit-")
		default:
			return false
		}
		return true
	}, func(dst, src *Style) { dst.UnicodeBidi = src.UnicodeBidi })
	reg("writing-mode", true, "horizontal-tb", keywords(func(s *Style) *string { return &s.WritingMode },
		"horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr", "lr", "lr-tb", "rl", "tb", "tb-rl"), nil)
	reg("text-shadow", true, "none", func(c *computer, v []css.Token) bool {
		sh, ok := c.shadows(v, false)
		if ok {
			c.s.TextShadow = sh
		}
		return ok
	}, nil)
	reg("text-underline-offset", true, "auto", length(func(s *Style) *Length { return &s.TextUnderlineOffset }, allowAuto|allowNeg|allowPct), nil)
	reg("text-underline-position", true, "auto", func(c *computer, v []css.Token) bool {
		p, ok := underlineWhere(v)
		if ok {
			c.s.TextUnderlinePosition = p
		}
		return ok
	}, nil)
	reg("visibility", true, "visible", keywords(func(s *Style) *string { return &s.Visibility }, "visible", "hidden", "collapse"), nil)
	reg("cursor", true, "auto", func(c *computer, v []css.Token) bool {
		// The last keyword, after any url() fallbacks.
		parts := css.SplitTop(v, css.Comma)
		k := kw(parts[len(parts)-1])
		if !cursors[k] {
			return false
		}
		var images strings.Builder
		var pics []CursorPic
		for _, p := range parts[:len(parts)-1] {
			ws := words(css.TrimWS(p))
			if len(ws) != 1 && len(ws) != 3 {
				return false
			}
			im, ok := c.image(ws[0])
			if !ok || im == nil || im.Grad != nil || im.Gradient != nil {
				return false
			}
			if im.text != "" {
				images.WriteString(im.text)
			} else {
				images.WriteString("url(" + quote(im.URL) + ")")
			}
			pic := CursorPic{Image: *im, Said: len(ws) > 1}
			for i, w := range ws[1:] { // (its hot spot)
				n, ok := c.u.parseNumber(w)
				if !ok {
					return false
				}
				*[]*float32{&pic.X, &pic.Y}[i] = float32(n)
				images.WriteString(" " + Num(n))
			}
			pics = append(pics, pic)
			images.WriteString(", ")
		}
		c.s.Cursor, c.s.CursorImages, c.s.CursorPics = k, images.String(), pics
		return true
	}, nil)
	reg("pointer-events", true, "auto", func(c *computer, v []css.Token) bool {
		k := kw(v)
		switch k {
		case "auto", "none", "visiblepainted", "visiblefill", "visiblestroke", "visible", "painted", "fill", "stroke", "all", "bounding-box":
		default:
			return false
		}
		c.s.PointerEvents = k
		return true
	}, nil)
	reg("list-style-type", true, "disc", func(c *computer, v []css.Token) bool {
		v = css.TrimWS(v)
		if len(v) == 1 && v[0].Kind == css.String {
			c.s.ListStyleType, c.s.ListStyleString = v[0].Value, true
			return true
		}
		if len(v) == 1 && v[0].Kind == css.Ident {
			c.s.ListStyleType, c.s.ListStyleString = counterName(v[0].Value), false
			return true
		}
		if _, name, ok := parseSymbols(v); ok {
			c.s.ListStyleType, c.s.ListStyleString = name, false
			return true
		}
		return false
	}, nil)
	reg("list-style-position", true, "outside", keywords(func(s *Style) *string { return &s.ListStylePosition }, "inside", "outside"), nil)
	reg("list-style-image", true, "none", func(c *computer, v []css.Token) bool {
		im, ok := c.image(v)
		if ok {
			c.s.ListStyleImage = im
		}
		return ok
	}, nil)
	reg("quotes", true, "auto", func(c *computer, v []css.Token) bool {
		switch kw(v) {
		case "auto":
			c.s.Quotes = nil
			return true
		case "none":
			c.s.Quotes = []string{}
			return true
		}
		var q []string
		for _, t := range v {
			switch t.Kind {
			case css.String:
				q = append(q, t.Value)
			case css.Whitespace:
			default:
				return false
			}
		}
		if len(q) == 0 || len(q)%2 != 0 {
			return false
		}
		c.s.Quotes = q
		return true
	}, nil)
	reg("border-collapse", true, "separate", func(c *computer, v []css.Token) bool {
		switch kw(v) {
		case "collapse":
			c.s.BorderCollapse = true
		case "separate":
			c.s.BorderCollapse = false
		default:
			return false
		}
		return true
	}, nil)
	reg("border-spacing", true, "0", func(c *computer, v []css.Token) bool {
		var ls []float32
		for _, w := range components(v) {
			l, ok := c.u.parseLength(w, 0)
			if !ok {
				return false
			}
			ls = append(ls, l.Px)
		}
		switch len(ls) {
		case 1:
			c.s.BorderSpacing = [2]float32{ls[0], ls[0]}
		case 2:
			c.s.BorderSpacing = [2]float32{ls[0], ls[1]}
		default:
			return false
		}
		return true
	}, nil)
	reg("caption-side", true, "top", keywords(func(s *Style) *string { return &s.CaptionSide }, "top", "bottom", "block-start", "block-end"), nil)
	reg("empty-cells", true, "show", keywords(func(s *Style) *string { return &s.EmptyCells }, "show", "hide"), nil)
	reg("color-scheme", true, "normal", func(c *computer, v []css.Token) bool {
		s, ok := parseScheme(v)
		if ok {
			c.s.ColorScheme = s
		}
		return ok
	}, nil)
	optColor := func(get func(*Style) **Color) func(c *computer, v []css.Token) bool {
		return func(c *computer, v []css.Token) bool {
			if kw(v) == "auto" {
				*get(c.s) = nil
				return true
			}
			col, ok := parseColor(v, c.cc)
			if ok {
				*get(c.s) = &col
			}
			return ok
		}
	}
	reg("accent-color", true, "auto", optColor(func(s *Style) **Color { return &s.AccentColor }), nil)
	reg("caret-color", true, "auto", optColor(func(s *Style) **Color { return &s.CaretColor }), nil)
	reg("-webkit-text-fill-color", true, "currentcolor", func(c *computer, v []css.Token) bool {
		if kw(v) == "currentcolor" {
			c.s.FillColor = nil
			return true
		}
		col, ok := parseColor(v, c.cc)
		if ok {
			c.s.FillColor = &col
		}
		return ok
	}, nil)

	// Fonts. font-family and font-size are applied first, apart (see
	// cascade.go); line-height after them.
	reg("font-family", true, "serif", func(c *computer, v []css.Token) bool {
		f, ok := parseFamilies(v)
		if ok {
			c.s.Font.Families = f
		}
		return ok
	}, nil)
	reg("font-size", true, "medium", func(c *computer, v []css.Token) bool { return c.fontSize(v) }, nil)
	reg("font-weight", true, "normal", func(c *computer, v []css.Token) bool {
		pw := c.parent.Font.Weight
		switch kw(v) {
		case "normal":
			c.s.Font.Weight = 400
		case "bold":
			c.s.Font.Weight = 700
		case "bolder":
			switch {
			case pw < 350:
				c.s.Font.Weight = 400
			case pw < 550:
				c.s.Font.Weight = 700
			default:
				c.s.Font.Weight = max(pw, 900)
			}
		case "lighter":
			switch {
			case pw < 550:
				c.s.Font.Weight = min(pw, 100)
			case pw < 750:
				c.s.Font.Weight = 400
			default:
				c.s.Font.Weight = 700
			}
		default:
			n, ok := c.u.parseNumber(v)
			if ok && v[0].Kind == css.Function {
				n = min(max(n, 1), 1000)
			}
			if !ok || n < 1 || n > 1000 {
				return false
			}
			c.s.Font.Weight = quarters(n)
		}
		return true
	}, nil)
	reg("font-style", true, "normal", func(c *computer, v []css.Token) bool {
		v = css.TrimWS(v)
		k, a, ok := c.slope(v)
		if ok {
			c.s.Font.Style, c.s.Font.Angle = k, a
		}
		return ok
	}, nil)
	canonical["font-style"] = func(v []css.Token) (string, bool) {
		// (oblique 0deg is normal)
		v = css.TrimWS(v)
		if len(v) > 1 && v[len(v)-1].Kind == css.Dimension && v[len(v)-1].Num == 0 && v[0].IsIdent("oblique") {
			return "normal", true
		}
		return "", false
	}
	reg("font-stretch", true, "normal", func(c *computer, v []css.Token) bool {
		named := map[string]float32{"ultra-condensed": 50, "extra-condensed": 62.5, "condensed": 75, "semi-condensed": 87.5,
			"normal": 100, "semi-expanded": 112.5, "expanded": 125, "extra-expanded": 150, "ultra-expanded": 200}
		if p, ok := named[kw(v)]; ok {
			c.s.Font.Stretch = p
			return true
		}
		v = css.TrimWS(v)
		if len(v) == 1 && v[0].Kind == css.Percentage && v[0].Num >= 0 {
			c.s.Font.Stretch = max(quarters(v[0].Num), 1e-6) // (0 is none given)
			return true
		}
		if len(v) > 0 && v[0].Kind == css.Function {
			if l, ok := c.u.parseLength(v, allowPct); ok && l.HasPct() {
				c.s.Font.Stretch = max(quarters(float64(l.Resolve(100))), 1e-6)
				return true
			}
		}
		return false
	}, nil)
	reg("line-height", true, "normal", func(c *computer, v []css.Token) bool {
		if kw(v) == "normal" {
			c.s.LineHeight = LineHeight{}
			return true
		}
		if n, ok := c.u.numberFrom(v, 0); ok {
			c.s.LineHeight = LineHeight{Kind: LineNumber, V: float32(n)}
			return true
		}
		l, ok := c.u.parseLength(v, allowPct)
		if !ok {
			return false
		}
		c.s.LineHeight = LineHeight{Kind: LinePx, V: l.Resolve(c.s.Font.Size)}
		return true
	}, nil)

	// Box properties.
	reg("display", false, "inline", func(c *computer, v []css.Token) bool {
		d, ok := parseDisplay(v)
		if ok {
			c.s.Display = d
		}
		return ok
	}, field(func(s *Style) *Display { return &s.Display }))
	reg("position", false, "static", keywords(func(s *Style) *string { return &s.Position },
		"static", "relative", "absolute", "fixed", "sticky", "-webkit-sticky"), field(func(s *Style) *string { return &s.Position }))
	reg("float", false, "none", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "none", "left", "right":
			c.s.Float = k
		case "inline-start", "inline-end":
			c.s.Float = logicalSide(k == "inline-start", c.s.Direction)
		default:
			return false
		}
		return true
	}, field(func(s *Style) *string { return &s.Float }))
	reg("clear", false, "none", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "none", "left", "right", "both":
			c.s.Clear = k
		case "inline-start", "inline-end":
			c.s.Clear = logicalSide(k == "inline-start", c.s.Direction)
		case "block-start", "block-end":
			c.s.Clear = "none"
		default:
			return false
		}
		return true
	}, field(func(s *Style) *string { return &s.Clear }))
	reg("box-sizing", false, "content-box", keywords(func(s *Style) *string { return &s.BoxSizing }, "content-box", "border-box"),
		field(func(s *Style) *string { return &s.BoxSizing }))
	for i, side := range sideNames {
		reg("margin-"+side, false, "0", length(func(s *Style) *Length { return &s.Margin[i] }, allowPct|allowAuto|allowNeg|allowAnchorSize),
			field(func(s *Style) *Length { return &s.Margin[i] }))
		reg("padding-"+side, false, "0", length(func(s *Style) *Length { return &s.Padding[i] }, allowPct),
			field(func(s *Style) *Length { return &s.Padding[i] }))
		reg(side, false, "auto", length(func(s *Style) *Length { return &s.Inset[i] }, allowPct|allowAuto|allowNeg|allowAnchor|allowAnchorSize),
			field(func(s *Style) *Length { return &s.Inset[i] }))
		reg("border-"+side+"-style", false, "none", keywords(func(s *Style) *string { return &s.Border[i].Style }, borderStyles...),
			field(func(s *Style) *string { return &s.Border[i].Style }))
		reg("border-"+side+"-width", false, "medium", func(c *computer, v []css.Token) bool {
			w, ok := c.lineWidth(v)
			if ok {
				c.s.Border[i].Width = w
			}
			return ok
		}, func(d, s *Style) {
			d.Border[i].Width, d.Border[i].Unused = max(s.Border[i].Width, s.Border[i].Unused), 0
		})
		reg("border-"+side+"-color", false, "currentcolor", func(c *computer, v []css.Token) bool {
			col, ok := parseColor(v, c.cc)
			if ok {
				c.s.Border[i].Color, c.s.Border[i].Own = col, kw(v) != "currentcolor"
			}
			return ok
		}, func(dst, src *Style) {
			dst.Border[i].Color, dst.Border[i].Own = src.Border[i].Color, src.Border[i].Own
		})
	}
	for i, corner := range cornerNames {
		reg("border-"+corner+"-radius", false, "0", func(c *computer, v []css.Token) bool {
			var ls []Length
			for _, w := range components(v) {
				l, ok := c.u.parseLength(w, allowPct)
				if !ok {
					return false
				}
				ls = append(ls, l)
			}
			switch len(ls) {
			case 1:
				c.s.Radius[i] = [2]Length{ls[0], ls[0]}
			case 2:
				c.s.Radius[i] = [2]Length{ls[0], ls[1]}
			default:
				// calc() and other functions as a single radius.
				l, ok := c.u.parseLength(v, allowPct)
				if !ok {
					return false
				}
				c.s.Radius[i] = [2]Length{l, l}
			}
			return true
		}, field(func(s *Style) *[2]Length { return &s.Radius[i] }))
	}
	sizes := []struct {
		name string
		get  func(*Style) *Length
		o    lengthOpts
		init string
	}{
		{"width", func(s *Style) *Length { return &s.Width }, allowPct | allowAuto | allowContent | allowAnchorSize, "auto"},
		{"height", func(s *Style) *Length { return &s.Height }, allowPct | allowAuto | allowContent | allowAnchorSize, "auto"},
		{"min-width", func(s *Style) *Length { return &s.MinWidth }, allowPct | allowAuto | allowContent | allowAnchorSize, "auto"},
		{"min-height", func(s *Style) *Length { return &s.MinHeight }, allowPct | allowAuto | allowContent | allowAnchorSize, "auto"},
		{"max-width", func(s *Style) *Length { return &s.MaxWidth }, allowPct | allowNone | allowContent | allowAnchorSize, "none"},
		{"max-height", func(s *Style) *Length { return &s.MaxHeight }, allowPct | allowNone | allowContent | allowAnchorSize, "none"},
	}
	for _, sz := range sizes {
		reg(sz.name, false, sz.init, length(sz.get, sz.o), field(sz.get))
	}
	reg("aspect-ratio", false, "auto", func(c *computer, v []css.Token) bool {
		auto, parts, ok := aspectParts(v)
		if !ok {
			return false
		}
		var nums []float64
		for _, p := range parts {
			n, ok := c.u.numberFrom(p, 0)
			if !ok {
				return false
			}
			nums = append(nums, n)
		}
		c.s.AspectRatio = 0
		switch {
		case len(nums) == 1:
			c.s.AspectRatio = float32(nums[0])
		case len(nums) == 2 && nums[1] != 0: // (n / 0 is as auto)
			c.s.AspectRatio = float32(nums[0] / nums[1])
		}
		c.s.AspectAuto = auto && len(nums) > 0
		// (as written, for getComputedStyle: "auto 16 / 9")
		c.s.AspectRatioText = ""
		if len(nums) > 0 {
			den := 1.0
			if len(nums) == 2 {
				den = nums[1]
			}
			c.s.AspectRatioText = Num(nums[0]) + " / " + Num(den)
			if auto {
				c.s.AspectRatioText = "auto " + c.s.AspectRatioText
			}
		}
		return true
	}, func(dst, src *Style) {
		dst.AspectRatio, dst.AspectAuto, dst.AspectRatioText = src.AspectRatio, src.AspectAuto, src.AspectRatioText
	})
	overflow := []string{"visible", "hidden", "clip", "scroll", "auto", "overlay", "-moz-hidden-unscrollable"}
	ov := func(get func(*Style) *string) func(c *computer, v []css.Token) bool {
		inner := keywords(get, overflow...)
		return func(c *computer, v []css.Token) bool {
			if !inner(c, v) {
				return false
			}
			switch *get(c.s) {
			case "overlay":
				*get(c.s) = "auto"
			case "-moz-hidden-unscrollable":
				*get(c.s) = "hidden"
			}
			return true
		}
	}
	reg("overflow-x", false, "visible", ov(func(s *Style) *string { return &s.OverflowX }), field(func(s *Style) *string { return &s.OverflowX }))
	reg("overflow-y", false, "visible", ov(func(s *Style) *string { return &s.OverflowY }), field(func(s *Style) *string { return &s.OverflowY }))
	reg("text-overflow", false, "clip", func(c *computer, v []css.Token) bool {
		k := kw(v)
		if v = css.TrimWS(v); len(v) == 1 && v[0].Kind == css.String {
			k = "\"" + v[0].Value // (a string, after a quote)
		} else if k != "clip" && k != "ellipsis" {
			return false
		}
		c.s.TextOverflow = k
		return true
	}, field(func(s *Style) *string { return &s.TextOverflow }))
	reg("-webkit-line-clamp", false, "none", func(c *computer, v []css.Token) bool {
		if kw(v) == "none" {
			c.s.LineClamp = 0
			return true
		}
		n, ok := c.u.integerFrom(v, 1)
		if !ok {
			return false
		}
		c.s.LineClamp = n
		return true
	}, field(func(s *Style) *int { return &s.LineClamp }))
	reg("z-index", false, "auto", func(c *computer, v []css.Token) bool {
		if kw(v) == "auto" {
			c.s.ZIndex, c.s.ZAuto = 0, true
			return true
		}
		n, ok := c.u.parseInteger(v)
		if !ok {
			return false
		}
		c.s.ZIndex, c.s.ZAuto = n, false
		return true
	}, func(d, s *Style) { d.ZIndex, d.ZAuto = s.ZIndex, s.ZAuto })
	reg("opacity", false, "1", func(c *computer, v []css.Token) bool {
		v = css.TrimWS(v)
		if len(v) == 1 && v[0].Kind == css.Percentage {
			c.s.Opacity = clamp01(float32(v[0].Num / 100))
			return true
		}
		n, ok := c.u.parseNumber(v)
		if !ok {
			// (calc(50%))
			if p, isPct := component(v, nil, &c.u); isPct && p.unit == '%' {
				n, ok = p.n/100, true
			}
		}
		if ok {
			c.s.Opacity = clamp01(float32(n))
		}
		return ok
	}, field(func(s *Style) *float32 { return &s.Opacity }))
	reg("vertical-align", false, "baseline", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "baseline", "sub", "super", "text-top", "text-bottom", "middle", "top", "bottom":
			c.s.VerticalAlign = VerticalAlign{Keyword: k}
			return true
		case "center":
			c.s.VerticalAlign = VerticalAlign{Keyword: "middle"}
			return true
		}
		l, ok := c.u.parseLength(v, allowPct|allowNeg)
		if !ok {
			return false
		}
		c.s.VerticalAlign = VerticalAlign{Length: l}
		return true
	}, field(func(s *Style) *VerticalAlign { return &s.VerticalAlign }))

	// Backgrounds.
	reg("background-color", false, "transparent", colorProp(func(s *Style) *Color { return &s.Background.Color }),
		field(func(s *Style) *Color { return &s.Background.Color }))
	for _, kind := range []struct {
		pre string
		get func(*Style) *[]BgLayer
	}{{"background", func(s *Style) *[]BgLayer { return &s.Background.Layers }}, {"mask", func(s *Style) *[]BgLayer { return &s.Mask }}} {
		pre, get := kind.pre, kind.get
		reg(pre+"-image", false, "none", func(c *computer, v []css.Token) bool {
			parts := css.SplitTop(v, css.Comma)
			layers := c.s.Background.layers(len(parts))
			if pre == "mask" {
				for i := range layers {
					layers[i].Origin = "border-box"
				}
			}
			for i, p := range parts {
				im, ok := c.image(p)
				if !ok {
					return false
				}
				if im == nil {
					layers[i].Image = Image{}
				} else {
					layers[i].Image = *im
				}
			}
			if *get(c.s) = trimLayers(layers); pre == "background" {
				c.s.Background.Images = len(parts)
			}
			return true
		}, field(get))
		bgList := func(name string, one func(c *computer, l *BgLayer, v []css.Token) bool) {
			slot := newSlot(name, false)
			bgSaid[name] = true
			part := strings.TrimPrefix(name, pre+"-")
			reg(name, false, bgFirst(name), func(c *computer, v []css.Token) bool {
				parts := css.SplitTop(v, css.Comma)
				if len(*get(c.s)) != len(parts) {
					// Not one for each image: the value's kept (as
					// getComputedStyle has it).
					var out []string
					for _, p := range parts {
						var l BgLayer
						if !one(c, &l, p) {
							return false
						}
						out = append(out, layers([]BgLayer{l}, part, name, ""))
					}
					c.s.Said[slot] = saidIntern(strings.Join(out, ", "))
				} else {
					c.s.Said[slot] = 0
				}
				if len(*get(c.s)) == 0 {
					return true
				}
				// A copy: the slice may be the parent's.
				ls := append([]BgLayer(nil), *get(c.s)...)
				for i := range ls {
					if !one(c, &ls[i], parts[i%len(parts)]) {
						return false
					}
				}
				*get(c.s) = ls
				return true
			}, func(dst, src *Style) { *get(dst) = *get(src); dst.Said[slot] = src.Said[slot] })
		}
		bgList(pre+"-position-x", func(c *computer, l *BgLayer, v []css.Token) bool {
			p, ok := c.position1(v, "left", "right")
			l.PosX = p
			return ok
		})
		bgList(pre+"-position-y", func(c *computer, l *BgLayer, v []css.Token) bool {
			p, ok := c.position1(v, "top", "bottom")
			l.PosY = p
			return ok
		})
		bgList(pre+"-size", func(c *computer, l *BgLayer, v []css.Token) bool {
			switch k := kw(v); k {
			case "cover", "contain":
				l.SizeKw = k
				return true
			}
			var ls []Length
			for _, w := range words(css.TrimWS(v)) {
				x, ok := c.u.parseLength(w, allowPct|allowAuto)
				if !ok {
					return false
				}
				ls = append(ls, x)
			}
			switch len(ls) {
			case 1:
				l.SizeKw, l.SizeW, l.SizeH = "", ls[0], Length{Kind: Auto}
			case 2:
				l.SizeKw, l.SizeW, l.SizeH = "", ls[0], ls[1]
			default:
				return false
			}
			if ls[0].IsAuto() && l.SizeH.IsAuto() {
				l.SizeKw = "auto"
			}
			return true
		})
		bgList(pre+"-repeat", func(c *computer, l *BgLayer, v []css.Token) bool {
			x, y, ok := bgRepeat(v)
			l.RepeatX, l.RepeatY = x, y
			return ok
		})
		if pre == "mask" {
			bgList("mask-origin", func(c *computer, l *BgLayer, v []css.Token) (ok bool) {
				l.Origin, ok = maskBox(v)
				return ok && l.Origin != "no-clip"
			})
			bgList("mask-clip", func(c *computer, l *BgLayer, v []css.Token) (ok bool) {
				l.Clip, ok = maskBox(v)
				return ok
			})
			continue
		}
		bgList("background-attachment", func(c *computer, l *BgLayer, v []css.Token) (ok bool) {
			l.Attachment, ok = bgAttachment(v)
			return ok
		})
		bgList("background-origin", func(c *computer, l *BgLayer, v []css.Token) (ok bool) {
			l.Origin, ok = bgOrigin(v)
			return ok
		})
		bgList("background-clip", func(c *computer, l *BgLayer, v []css.Token) (ok bool) {
			l.Clip, ok = bgClip(v)
			return ok
		})
		// (and the last says where the colour goes)
		clip := props["background-clip"]
		apply, cp := clip.apply, clip.copy
		clip.apply = func(c *computer, v []css.Token) bool {
			if !apply(c, v) {
				return false
			}
			parts := css.SplitTop(v, css.Comma)
			i := (max(c.s.Background.Images, 1) - 1) % len(parts)
			c.s.Background.Clip, _ = bgClip(parts[i])
			return true
		}
		clip.copy = func(dst, src *Style) { cp(dst, src); dst.Background.Clip = src.Background.Clip }
	}
	reg("box-shadow", false, "none", func(c *computer, v []css.Token) bool {
		sh, ok := c.shadows(v, true)
		if ok {
			c.s.BoxShadow = sh
		}
		return ok
	}, field(func(s *Style) *[]Shadow { return &s.BoxShadow }))
	reg("outline-style", false, "none", func(c *computer, v []css.Token) bool {
		k := kw(v)
		for _, b := range append(borderStyles[:len(borderStyles):len(borderStyles)], "auto") {
			if k == b && k != "hidden" {
				c.s.Outline.Style = k
				return true
			}
		}
		return false
	}, field(func(s *Style) *string { return &s.Outline.Style }))
	reg("outline-width", false, "medium", func(c *computer, v []css.Token) bool {
		w, ok := c.lineWidth(v)
		if ok {
			c.s.Outline.Width = w
		}
		return ok
	}, field(func(s *Style) *float32 { return &s.Outline.Width }))
	reg("outline-color", false, "currentcolor", func(c *computer, v []css.Token) bool {
		if kw(v) == "-webkit-focus-ring-color" { // (only here)
			c.s.Outline.Color = RGB8(16, 16, 16)
			if c.cc.dark {
				c.s.Outline.Color = RGB8(238, 238, 238)
			}
			return true
		}
		return colorProp(func(s *Style) *Color { return &s.Outline.Color })(c, v)
	}, field(func(s *Style) *Color { return &s.Outline.Color }))
	reg("outline-offset", false, "0", func(c *computer, v []css.Token) bool {
		l, ok := c.u.parseLength(v, allowNeg)
		if ok {
			c.s.OutlineOffset = l.Px
		}
		return ok
	}, field(func(s *Style) *float32 { return &s.OutlineOffset }))

	// Text decoration (not inherited: it propagates to inline content
	// through layout).
	reg("text-decoration-line", false, "none", func(c *computer, v []css.Token) bool {
		line, ok := decorationLine(v)
		if !ok {
			return false
		}
		d := &c.s.TextDecoration
		d.Underline = strings.Contains(line, "underline") || strings.HasSuffix(line, "-error")
		d.Overline, d.LineThrough = strings.Contains(line, "overline"), strings.Contains(line, "line-through")
		d.Line = line
		return true
	}, func(d, s *Style) {
		d.TextDecoration.Underline, d.TextDecoration.Overline, d.TextDecoration.LineThrough, d.TextDecoration.Line =
			s.TextDecoration.Underline, s.TextDecoration.Overline, s.TextDecoration.LineThrough, s.TextDecoration.Line
	})
	reg("text-decoration-style", false, "solid", keywords(func(s *Style) *string { return &s.TextDecoration.Style },
		"solid", "double", "dotted", "dashed", "wavy"), field(func(s *Style) *string { return &s.TextDecoration.Style }))
	reg("text-decoration-color", false, "currentcolor", colorProp(func(s *Style) *Color { return &s.TextDecoration.Color }),
		field(func(s *Style) *Color { return &s.TextDecoration.Color }))
	reg("text-decoration-thickness", false, "auto", func(c *computer, v []css.Token) bool {
		if kw(v) == "from-font" {
			c.s.TextDecoration.Thickness, c.s.TextDecoration.FromFont = Length{Kind: Auto}, true
			return true
		}
		l, ok := c.u.parseLength(v, allowAuto|allowPct|allowNeg)
		if ok {
			c.s.TextDecoration.Thickness, c.s.TextDecoration.FromFont = l, false
		}
		return ok
	}, func(d, s *Style) {
		d.TextDecoration.Thickness, d.TextDecoration.FromFont = s.TextDecoration.Thickness, s.TextDecoration.FromFont
	})

	// Flexbox and alignment.
	str := func(name, init string, get func(*Style) *string, allowed ...string) {
		reg(name, false, init, keywords(get, allowed...), field(get))
	}
	str("flex-direction", "row", func(s *Style) *string { return &s.FlexDirection }, "row", "row-reverse", "column", "column-reverse")
	reg("flex-wrap", false, "nowrap", func(c *computer, v []css.Token) bool {
		w, ok := wrapWords(v)
		if ok {
			c.s.FlexWrap = w
		}
		return ok
	}, field(func(s *Style) *string { return &s.FlexWrap }))
	reg("flex-line-count", false, "1", func(c *computer, v []css.Token) bool {
		n, ok := c.integer(v)
		if len(css.TrimWS(v)) == 1 && n < 1 || !ok {
			return false
		}
		c.s.FlexLineCount = max(1, n)
		return true
	}, field(func(s *Style) *int { return &s.FlexLineCount }))
	num := func(name, init string, get func(*Style) *float32) {
		reg(name, false, init, func(c *computer, v []css.Token) bool {
			n, ok := c.u.numberFrom(v, 0)
			if ok {
				*get(c.s) = float32(n)
			}
			return ok
		}, field(get))
	}
	num("flex-grow", "0", func(s *Style) *float32 { return &s.FlexGrow })
	num("flex-shrink", "1", func(s *Style) *float32 { return &s.FlexShrink })
	str("-webkit-box-orient", "horizontal", func(s *Style) *string { return &s.Box.Orient }, "horizontal", "vertical", "inline-axis", "block-axis")
	str("-webkit-box-direction", "normal", func(s *Style) *string { return &s.Box.Direction }, "normal", "reverse")
	str("-webkit-box-pack", "start", func(s *Style) *string { return &s.Box.Pack }, "start", "end", "center", "justify")
	str("-webkit-box-align", "stretch", func(s *Style) *string { return &s.Box.Align }, "stretch", "start", "end", "center", "baseline")
	num("-webkit-box-flex", "0", func(s *Style) *float32 { return &s.Box.Flex })
	reg("-webkit-box-ordinal-group", false, "1", func(c *computer, v []css.Token) bool {
		n, ok := c.u.integerFrom(v, 1)
		if ok {
			c.s.Box.Ordinal = n
		}
		return ok
	}, field(func(s *Style) *int { return &s.Box.Ordinal }))
	reg("flex-basis", false, "auto", func(c *computer, v []css.Token) bool {
		c.s.BasisContent = kw(v) == "content"
		if c.s.BasisContent {
			c.s.FlexBasis = Length{Kind: MaxContent}
			return true
		}
		return length(func(s *Style) *Length { return &s.FlexBasis }, allowPct|allowAuto|allowContent|allowBasis)(c, v)
	}, func(d, s *Style) { d.FlexBasis, d.BasisContent = s.FlexBasis, s.BasisContent })
	reg("order", false, "0", func(c *computer, v []css.Token) bool {
		n, ok := c.u.parseInteger(v)
		if ok {
			c.s.Order = n
		}
		return ok
	}, field(func(s *Style) *int { return &s.Order }))
	align := func(name, init string, get func(*Style) *string) {
		reg(name, false, init, func(c *computer, v []css.Token) bool {
			k, ok := alignValue(name, v)
			if !ok {
				return false
			}
			if k == "legacy" {
				k = "normal"
			}
			*get(c.s) = k
			return true
		}, field(get))
		canonical[name] = func(v []css.Token) (string, bool) {
			k, ok := alignValue(name, v)
			for _, t := range v {
				if strings.HasPrefix(kw([]css.Token{t}), "flow-") {
					k = strings.Replace(k, "flex-", "flow-", 1)
				}
			}
			return k, ok
		}
	}
	align("justify-content", "normal", func(s *Style) *string { return &s.JustifyContent })
	align("justify-items", "normal", func(s *Style) *string { return &s.JustifyItems })
	align("justify-self", "auto", func(s *Style) *string { return &s.JustifySelf })
	align("align-content", "normal", func(s *Style) *string { return &s.AlignContent })
	align("align-items", "normal", func(s *Style) *string { return &s.AlignItems })
	align("align-self", "auto", func(s *Style) *string { return &s.AlignSelf })
	reg("row-gap", false, "normal", length(func(s *Style) *Length { return &s.RowGap }, allowPct|allowNormal), field(func(s *Style) *Length { return &s.RowGap }))
	reg("column-gap", false, "normal", length(func(s *Style) *Length { return &s.ColumnGap }, allowPct|allowNormal), field(func(s *Style) *Length { return &s.ColumnGap }))

	// Grid: tokens.
	tok := func(name, init string, get func(*Style) *[]css.Token) {
		reg(name, false, init, tokens(get, true), field(get))
	}
	tracks := func(name string, get func(*Style) *[]css.Token) {
		set := tokens(get, true)
		reg(name, false, "none", func(c *computer, v []css.Token) bool {
			if v = c.plainTracks(v); !c.tracksOK(v) {
				return false
			}
			if kw(v) == "auto" { // (one auto track, not none)
				*get(c.s) = append([]css.Token(nil), v...)
				return true
			}
			return set(c, v)
		}, field(get))
	}
	tracks("grid-template-columns", func(s *Style) *[]css.Token { return &s.GridTemplateColumns })
	tracks("grid-template-rows", func(s *Style) *[]css.Token { return &s.GridTemplateRows })
	setAreas := tokens(func(s *Style) *[]css.Token { return &s.GridTemplateAreas }, true)
	reg("grid-template-areas", false, "none", func(c *computer, v []css.Token) bool {
		return areasOK(v) && setAreas(c, v)
	}, field(func(s *Style) *[]css.Token { return &s.GridTemplateAreas }))
	auto := func(name string, get func(*Style) *[]css.Token) {
		set := tokens(get, true)
		reg(name, false, "auto", func(c *computer, v []css.Token) bool {
			comps := components(v)
			for _, w := range comps {
				if _, ok := c.trackSize(w); !ok {
					return false
				}
			}
			return len(comps) > 0 && set(c, c.plainTracks(v))
		}, field(get))
	}
	auto("grid-auto-columns", func(s *Style) *[]css.Token { return &s.GridAutoColumns })
	auto("grid-auto-rows", func(s *Style) *[]css.Token { return &s.GridAutoRows })
	line := func(name string, get func(*Style) *[]css.Token) {
		set := tokens(get, true)
		reg(name, false, "auto", func(c *computer, v []css.Token) bool {
			return gridLineOK(v) && set(c, c.gridLineOf(v))
		}, field(get))
	}
	line("grid-column-start", func(s *Style) *[]css.Token { return &s.GridColumnStart })
	line("grid-column-end", func(s *Style) *[]css.Token { return &s.GridColumnEnd })
	line("grid-row-start", func(s *Style) *[]css.Token { return &s.GridRowStart })
	line("grid-row-end", func(s *Style) *[]css.Token { return &s.GridRowEnd })
	reg("grid-auto-flow", false, "row", func(c *computer, v []css.Token) bool {
		flow, ok := autoFlow(v)
		if ok {
			c.s.GridAutoFlow = flow
		}
		return ok
	}, field(func(s *Style) *string { return &s.GridAutoFlow }))
	reg("column-count", false, "auto", func(c *computer, v []css.Token) bool {
		if kw(v) == "auto" {
			c.s.ColumnCount = 0
			return true
		}
		n, ok := c.u.integerFrom(v, 1)
		if !ok {
			return false
		}
		c.s.ColumnCount = n
		return true
	}, field(func(s *Style) *int { return &s.ColumnCount }))
	reg("column-height", false, "auto", length(func(s *Style) *Length { return &s.ColumnHeight }, allowAuto),
		field(func(s *Style) *Length { return &s.ColumnHeight }))
	reg("column-width", false, "auto", length(func(s *Style) *Length { return &s.ColumnWidth }, allowAuto),
		field(func(s *Style) *Length { return &s.ColumnWidth }))
	str("table-layout", "auto", func(s *Style) *string { return &s.TableLayout }, "auto", "fixed")

	// Generated content.
	reg("content", false, "normal", func(c *computer, v []css.Token) bool { return c.content(v) },
		func(d, s *Style) {
			d.Content, d.ContentNone, d.ContentAlt, d.AltItems = s.Content, s.ContentNone, s.ContentAlt, s.AltItems
		})
	counters := func(name string, def int, get func(*Style) *[]Counter) {
		reg(name, false, "none", func(c *computer, v []css.Token) bool {
			if kw(v) == "none" {
				*get(c.s) = nil
				return true
			}
			var out []Counter
			valued := false // (the last one has its value)
			for i := 0; i < len(v); i++ {
				t := v[i]
				n, ok := 0, false
				switch t.Kind {
				case css.Whitespace:
					continue
				case css.Ident:
					name, ok := customName(v[i : i+1])
					if !ok {
						return false
					}
					out, valued = append(out, Counter{Name: name, Value: def}), false
					continue
				case css.Number:
					n, ok = c.integer(v[i : i+1])
				case css.Function:
					_, next := css.Block(v, i)
					n, ok = c.integer(v[i:next])
					i = next - 1
				}
				if !ok || len(out) == 0 || valued {
					return false
				}
				out[len(out)-1].Value, valued = n, true
			}
			*get(c.s) = out
			return true
		}, field(get))
	}
	for name, def := range map[string]string{"counter-reset": "0", "counter-increment": "1", "counter-set": "0"} {
		// (each with its value)
		canonical[name] = func(v []css.Token) (string, bool) {
			if _, ok := customName(v); !ok && len(v) == 1 {
				return kw(v), true
			}
			var out []string
			ws := words(v)
			for i, w := range ws {
				if len(w) == 1 && w[0].Kind == css.Ident {
					out = append(out, css.Serialize(w))
					if i+1 == len(ws) || ws[i+1][0].Kind == css.Ident {
						out = append(out, def)
					}
				} else {
					n := normalizer{}
					n.tokens(w)
					out = append(out, strings.TrimSpace(n.sb.String()))
				}
			}
			return strings.Join(out, " "), true
		}
	}
	canonical["content"] = canonicalContent
	canonical["display"] = func(v []css.Token) (string, bool) { // (math, whose words may be any way round)
		switch ws := words(v); {
		case len(ws) == 1:
			if kw(ws[0]) == "flow" {
				return "block", true
			}
			return "math", kw(ws[0]) == "math"
		case len(ws) == 2 && (kw(ws[0]) == "math" || kw(ws[1]) == "math"):
			if kw(ws[0]) == "block" || kw(ws[1]) == "block" {
				return "block math", true
			}
			return "math", true
		}
		if d, ok := parseDisplay(v); ok {
			return d.String(), true
		}
		return "", false
	}
	canonical["list-style"] = func(v []css.Token) (string, bool) {
		// (the position, the image and the marker's style: none is
		// whichever of these isn't there)
		var pos, img, typ string
		nones := 0
		for _, w := range words(v) {
			n := normalizer{keepCase: true}
			n.tokens(w)
			said := strings.TrimSpace(n.sb.String())
			switch k := kw(w); {
			case k == "none":
				nones++
			case (k == "inside" || k == "outside") && pos == "":
				pos = k
			case w[0].Kind == css.URL || w[0].Kind == css.Function && !strings.EqualFold(w[0].Value, "symbols"):
				img = said
			default:
				if t, ok := canonical["list-style-type"](w); ok {
					said = t
				}
				typ = said
			}
		}
		if nones > 0 && img == "" && (typ != "" || nones > 1) {
			img = "none"
			nones--
		}
		if nones > 0 && typ == "" {
			typ = "none"
		}
		return strings.Join(slices.DeleteFunc([]string{pos, img, typ}, func(s string) bool { return s == "" }), " "), true
	}
	canonical["quotes"] = func(v []css.Token) (string, bool) { return kw(v), kw(v) != "" }
	canonical["list-style-type"] = func(v []css.Token) (string, bool) {
		if len(v) == 1 && v[0].Kind == css.Ident {
			return css.Serialize([]css.Token{{Kind: css.Ident, Value: counterName(v[0].Value)}}), true
		}
		_, name, ok := parseSymbols(v)
		return name, ok
	}
	counters("counter-reset", 0, func(s *Style) *[]Counter { return &s.CounterReset })
	counters("counter-increment", 1, func(s *Style) *[]Counter { return &s.CounterIncrement })
	counters("counter-set", 0, func(s *Style) *[]Counter { return &s.CounterSet })

	str("object-fit", "fill", func(s *Style) *string { return &s.ObjectFit }, "fill", "contain", "cover", "none", "scale-down")
	reg("object-position", false, "50% 50%", func(c *computer, v []css.Token) bool {
		x, y, ok := c.exactly(v)
		if ok {
			c.s.ObjectPosition = &[2]Length{x, y}
		}
		return ok
	}, field(func(s *Style) **[2]Length { return &s.ObjectPosition }))

	reg("transform", false, "none", func(c *computer, v []css.Token) bool {
		if kw(v) != "none" && c.transforms(v) == nil {
			return false
		}
		c.s.TransformNone = kw(v) == "none"
		return tokens(func(s *Style) *[]css.Token { return &s.Transform }, true)(c, v)
	}, func(dst, src *Style) { dst.Transform, dst.TransformNone = src.Transform, src.TransformNone })
	reg("transform-origin", false, "50% 50%", func(c *computer, v []css.Token) bool {
		ws := words(css.TrimWS(v))
		if len(ws) == 3 {
			if z, ok := c.u.parseLength(ws[2], allowNeg); !ok || z.hasPct() {
				return false
			}
			ws = ws[:2]
		}
		if len(ws) == 0 || len(ws) > 2 {
			return false
		}
		if _, _, ok := c.position(join(ws)); !ok {
			return false
		}
		return tokens(func(s *Style) *[]css.Token { return &s.TransformOrigin }, true)(c, v)
	}, field(func(s *Style) *[]css.Token { return &s.TransformOrigin }))
	move := tokens(func(s *Style) *[]css.Token { return &s.Translate }, true)
	reg("translate", false, "none", func(c *computer, v []css.Token) bool {
		if hasRandom(v) {
			v = plainMath(&c.u, v)
		}
		return c.translates(v) && move(c, v)
	}, field(func(s *Style) *[]css.Token { return &s.Translate }))
	for name, get := range map[string]func(s *Style) *[]css.Token{
		"rotate": func(s *Style) *[]css.Token { return &s.Rotate },
		"scale":  func(s *Style) *[]css.Token { return &s.Scale },
	} {
		set := tokens(get, true)
		reg(name, false, "none", func(c *computer, v []css.Token) bool {
			if kw(v) != "none" && (c.individual(name, v) == nil || name == "rotate" && !rotates(v)) {
				return false
			}
			v = plainMath(&c.u, v)
			if name == "rotate" {
				v = inDegrees(v)
			} else if kw(v) != "none" {
				v = scales(v)
			}
			return set(c, v)
		}, field(get))
	}
	refs := func(name string, get func(*Style) *[]css.Token) {
		set := tokens(get, true)
		reg(name, false, "none", func(c *computer, v []css.Token) bool { return set(c, c.placedURLs(v)) }, field(get))
	}
	refs("filter", func(s *Style) *[]css.Token { return &s.Filter })
	refs("backdrop-filter", func(s *Style) *[]css.Token { return &s.BackdropFilter })
	refs("clip-path", func(s *Style) *[]css.Token { return &s.ClipPath })
	tok("clip", "auto", func(s *Style) *[]css.Token { return &s.Clip })
	kws := func(name, init string, get func(*Style) *string, others ...string) {
		reg(name, false, init, keywords(get, append(others, init)...), field(get))
	}
	mixBlend := field(func(s *Style) *string { return &s.MixBlendMode })
	reg("mix-blend-mode", false, "normal", func(c *computer, v []css.Token) bool {
		k, ok := bgBlend(v)
		if !ok {
			if k = kw(v); k != "plus-lighter" {
				return false
			}
		}
		if c.s.MixBlendMode = k; k != "normal" {
			Blends.Store(true)
		}
		return true
	}, mixBlend)
	reg("overlay", false, "none", func(c *computer, v []css.Token) bool {
		k := kw(v)
		return k == "auto" || k == "none" // (as good as !important in the UA's sheet: inTop)
	}, func(dst, src *Style) { dst.Overlay = src.Overlay })
	kws("isolation", "auto", func(s *Style) *string { return &s.Isolation }, "isolate")
	reg("user-select", true, "auto", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "auto", "none", "text", "all":
			c.s.UserSelect = k
			return true
		}
		return false
	}, field(func(s *Style) *string { return &s.UserSelect }))
	reg("appearance", false, "none", func(c *computer, v []css.Token) bool {
		k := kw(v)
		if !appearances[k] {
			return false
		}
		c.s.Appearance = k
		return true
	}, field(func(s *Style) *string { return &s.Appearance }))
	kws("resize", "none", func(s *Style) *string { return &s.Resize }, "both", "horizontal", "vertical", "block", "inline", "auto")
	kws("content-visibility", "visible", func(s *Style) *string { return &s.ContentVisibility }, "auto", "hidden")
	canonical["container-type"] = func(v []css.Token) (string, bool) {
		ws := strings.Fields(strings.ToLower(css.Serialize(v)))
		slices.SortStableFunc(ws, func(a, b string) int {
			return cmp.Compare(slices.Index(containerTypes, a), slices.Index(containerTypes, b))
		})
		return strings.Join(ws, " "), true
	}
	reg("container-type", false, "normal", func(c *computer, v []css.Token) bool {
		// normal | [size | inline-size] || scroll-state || anchored
		size, scroll, anchored := "", false, false
		for _, w := range words(css.TrimWS(v)) {
			switch k := kw(w); {
			case k == "normal" && len(words(css.TrimWS(v))) == 1:
				c.s.ContainerType = "normal"
				return true
			case (k == "size" || k == "inline-size") && size == "":
				size = k
			case k == "scroll-state" && !scroll:
				scroll = true
			case k == "anchored" && !anchored:
				anchored = true
			default:
				return false
			}
		}
		t := size
		if scroll {
			t += " scroll-state"
		}
		if anchored {
			t += " anchored"
		}
		c.s.ContainerType = strings.TrimSpace(t)
		return t != ""
	}, field(func(s *Style) *string { return &s.ContainerType }))
	// contain: kept as said (getComputedStyle); nothing goes by it yet.
	reg("contain", false, "none", func(c *computer, v []css.Token) bool {
		for _, w := range words(css.TrimWS(v)) {
			if len(w) != 1 || w[0].Kind != css.Ident {
				return false
			}
		}
		c.s.Contain = strings.ToLower(strings.TrimSpace(css.Serialize(css.TrimWS(v))))
		return true
	}, field(func(s *Style) *string { return &s.Contain }))
	canonical["touch-action"] = touchAction
	reg("touch-action", false, "auto", func(c *computer, v []css.Token) (ok bool) {
		c.s.TouchAction, ok = touchAction(v)
		return ok
	}, field(func(s *Style) *string { return &s.TouchAction }))
	kws("scroll-behavior", "auto", func(s *Style) *string { return &s.ScrollBehavior }, "smooth")
	reg("will-change", false, "auto", func(c *computer, v []css.Token) bool {
		c.s.WillChange = kw(v) != "auto"
		c.s.WillChangeText = strings.ToLower(css.Serialize(css.TrimWS(v)))
		return true
	}, func(dst, src *Style) { dst.WillChange, dst.WillChangeText = src.WillChange, src.WillChangeText })
}

// touchAction is a touch-action value: one of its keywords, or a way
// across, a way up or down, and pinch-zoom, in that order.
func touchAction(v []css.Token) (string, bool) {
	if k := kw(v); k == "auto" || k == "none" || k == "manipulation" {
		return k, true
	}
	var parts [3]string
	for _, w := range words(css.TrimWS(v)) {
		i := 0
		switch k := kw(w); k {
		case "pan-x", "pan-left", "pan-right":
		case "pan-y", "pan-up", "pan-down":
			i = 1
		case "pinch-zoom":
			i = 2
		default:
			return "", false
		}
		if parts[i] != "" {
			return "", false
		}
		parts[i] = kw(w)
	}
	s := strings.Join(strings.Fields(strings.Join(parts[:], " ")), " ")
	return s, s != ""
}

var bgInitial = map[string]string{
	"background-position-x": "0%", "background-position-y": "0%", "background-size": "auto",
	"background-repeat": "repeat", "background-attachment": "scroll", "background-origin": "padding-box",
	"background-clip": "border-box",
}

// layers is the background's layers, n of them, copied so the parent's
// (or the initial style's) aren't changed.
func (b *Background) layers(n int) []BgLayer {
	out := make([]BgLayer, n)
	for i := range out {
		out[i] = BgLayer{PosX: Pct(0), PosY: Pct(0), SizeKw: "auto", SizeW: Length{Kind: Auto}, SizeH: Length{Kind: Auto},
			RepeatX: "repeat", RepeatY: "repeat",
			Attachment: "scroll", Origin: "padding-box", Clip: "border-box"}
	}
	return out
}

// trimLayers drops a list of only "none" images.
func trimLayers(ls []BgLayer) []BgLayer {
	for _, l := range ls {
		if l.Image.URL != "" || l.Image.Gradient != nil || l.Image.text != "" {
			return ls
		}
	}
	return nil
}

func logicalSide(start bool, dir string) string {
	if d, _ := splitDir(dir); start == (d != "rtl") {
		return "left"
	}
	return "right"
}

// appearances are the values of appearance (Chrome's).
var appearances = map[string]bool{"none": true, "auto": true, "base-select": true, "checkbox": true, "radio": true, "button": true,
	"listbox": true, "menulist": true, "menulist-button": true, "meter": true, "progress-bar": true, "slider-vertical": true,
	"searchfield": true, "textfield": true, "textarea": true}

// familiesText is a list of font families as Chrome writes it: names that
// are single identifiers bare, the rest quoted.
func familiesText(fams []string) string {
	out := make([]string, len(fams))
	for i, n := range fams {
		if len(n) > 2 && n[0] == '"' && n[len(n)-1] == '"' && Generic(n[1:len(n)-1]) {
			out[i] = n // (a family of that name: parseFamilies)
			continue
		}
		if out[i] = n; !Generic(n) && !strings.HasPrefix(n, "generic(") && !bareFamily(n) {
			out[i] = quote(n)
		}
	}
	return strings.Join(out, ", ")
}

// bareFamily says whether family name n can be written as an identifier.
func bareFamily(n string) bool {
	if _, ok := customIdent([]css.Token{{Kind: css.Ident, Value: n}}); !ok {
		return false
	}
	for i, r := range strings.TrimPrefix(n, "-") {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r >= 0x80:
		case i > 0 && (r >= '0' && r <= '9' || r == '-'):
		default:
			return false
		}
	}
	return n != "" && n != "-"
}

func init() {
	canonical["font-family"] = func(v []css.Token) (string, bool) {
		f, ok := parseFamilies(v)
		return familiesText(f), ok
	}
}

// parseFamilies reads font-family's list.
func parseFamilies(v []css.Token) ([]string, bool) {
	var out []string
	for _, part := range css.SplitTop(v, css.Comma) {
		part = css.TrimWS(part)
		if len(part) == 0 {
			return nil, false
		}
		if len(part) == 1 && part[0].Kind == css.String {
			name := part[0].Value
			if Generic(name) {
				name = `"` + name + `"` // (a family of that name, not the generic one)
			}
			out = append(out, name)
			continue
		}
		if part[0].Kind == css.Function && strings.EqualFold(part[0].Value, "generic") {
			// generic(kai) and such: a script's own generic family.
			in, end := css.Block(part, 0)
			if g := strings.ToLower(kw(css.TrimWS(in))); end == len(part) && (g == "fangsong" || g == "kai" || g == "khmer-mul" || g == "nastaliq") {
				out = append(out, "generic("+g+")")
				continue
			}
			return nil, false
		}
		var words []string
		for _, t := range part {
			switch t.Kind {
			case css.Ident:
				words = append(words, t.Value)
			case css.Whitespace:
			default:
				return nil, false
			}
		}
		if len(words) == 1 {
			if _, ok := customIdent(part); !ok {
				return nil, false
			}
		}
		name := strings.Join(words, " ")
		if g := strings.ToLower(name); genericFamilies[g] && len(words) == 1 && g != "blinkmacsystemfont" { // (a name, said as written)
			name = g
		}
		out = append(out, name)
	}
	return out, len(out) > 0
}

// Generic says whether a family, as Font.Families has it, is a generic one
// (which no @font-face is of; a quoted name, a family's, keeps its quotes).
func Generic(name string) bool {
	switch g := strings.ToLower(name); g {
	case "emoji", "fangsong", "-apple-system", "blinkmacsystemfont":
		return false // (names, as far as pages can tell)
	default:
		return genericFamilies[g] || strings.HasPrefix(g, "generic(")
	}
}

var genericFamilies = map[string]bool{
	"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "system-ui": true,
	"ui-serif": true, "ui-sans-serif": true, "ui-monospace": true, "ui-rounded": true, "math": true, "emoji": true,
	"fangsong": true, "-apple-system": true, "blinkmacsystemfont": true,
}

var fontSizeKeywords = map[string]float32{
	"xx-small": 9.0 / 16, "x-small": 10.0 / 16, "small": 13.0 / 16, "medium": 1, "large": 18.0 / 16,
	"x-large": 24.0 / 16, "xx-large": 32.0 / 16, "xxx-large": 48.0 / 16,
}

// medium is the medium font size for the families: smaller for
// monospace alone, as browsers have it.
func medium(f []string) float32 {
	if len(f) == 1 && f[0] == "monospace" {
		return 13
	}
	return 16
}

func (c *computer) fontSize(v []css.Token) bool {
	p := &c.parent.Font
	f := &c.s.Font
	if m, ok := fontSizeKeywords[kw(v)]; ok {
		f.kw, f.Size = m, m*medium(f.Families)*float32(c.u.z(1))
		return true
	}
	switch kw(v) {
	case "larger", "smaller":
		r := float32(1.2)
		if kw(v) == "smaller" {
			r = 1 / r
		}
		if p.kw > 0 {
			f.kw = p.kw * r
			f.Size = f.kw * medium(f.Families) * float32(c.u.z(1))
		} else {
			f.kw, f.Size = 0, p.Size*r
		}
		return true
	case "math":
		f.kw, f.Size = p.kw, p.Size
		if k := c.mathScale(); k != 1 {
			f.kw, f.Size = f.kw*k, f.Size*k
		}
		return true
	}
	t := css.TrimWS(v)
	if len(t) == 1 && (t[0].Kind == css.Percentage || t[0].Kind == css.Dimension && t[0].Unit == "em") {
		n := float32(t[0].Num)
		if t[0].Kind == css.Percentage {
			n /= 100
		}
		if n < 0 {
			return false
		}
		if p.kw > 0 {
			f.kw = p.kw * n
			f.Size = f.kw * medium(f.Families) * float32(c.u.z(1))
			// (what's relative to the user's own size doesn't get smaller
			// than this, but for none at all)
			if least := 6 * float32(c.u.z(1)); f.Size > 0 && f.Size < least {
				f.kw, f.Size = 0, least
			}
		} else {
			f.kw, f.Size = 0, p.Size*n
		}
		return true
	}
	l, ok := c.u.parseLength(v, allowPct)
	if !ok {
		return false
	}
	f.kw, f.Size = 0, l.Resolve(p.Size)
	return true
}

// cursors are cursor's keywords.
var cursors = map[string]bool{"auto": true, "default": true, "none": true, "context-menu": true, "help": true, "pointer": true,
	"progress": true, "wait": true, "cell": true, "crosshair": true, "text": true, "vertical-text": true, "alias": true, "copy": true,
	"move": true, "no-drop": true, "not-allowed": true, "grab": true, "grabbing": true, "e-resize": true, "n-resize": true,
	"ne-resize": true, "nw-resize": true, "s-resize": true, "se-resize": true, "sw-resize": true, "w-resize": true, "ew-resize": true,
	"ns-resize": true, "nesw-resize": true, "nwse-resize": true, "col-resize": true, "row-resize": true, "all-scroll": true,
	"zoom-in": true, "zoom-out": true, "-webkit-grab": true, "-webkit-grabbing": true, "-webkit-zoom-in": true, "-webkit-zoom-out": true}

// display parsing.
func parseDisplay(v []css.Token) (Display, bool) {
	var ks []string
	for _, t := range v {
		switch t.Kind {
		case css.Ident:
			ks = append(ks, strings.ToLower(t.Value))
		case css.Whitespace:
		default:
			return Display{}, false
		}
	}
	k := strings.Join(ks, " ")
	single := map[string]DisplayKind{
		"inline": DisplayInline, "block": DisplayBlock, "none": DisplayNone, "contents": DisplayContents,
		"flow-root": DisplayFlowRoot, "inline-block": DisplayInlineBlock, "list-item": DisplayListItem,
		"flex": DisplayFlex, "inline-flex": DisplayInlineFlex, "grid": DisplayGrid, "inline-grid": DisplayInlineGrid,
		"table": DisplayTable, "inline-table": DisplayInlineTable, "table-row-group": DisplayTableRowGroup,
		"table-header-group": DisplayTableHeaderGroup, "table-footer-group": DisplayTableFooterGroup,
		"table-row": DisplayTableRow, "table-cell": DisplayTableCell, "table-column-group": DisplayTableColumnGroup,
		"table-column": DisplayTableColumn, "table-caption": DisplayTableCaption, "ruby": DisplayRuby,
		"ruby-text": DisplayRubyText, "run-in": DisplayBlock,
		"-webkit-box": DisplayFlex, "-webkit-flex": DisplayFlex, "-ms-flexbox": DisplayFlex, "-moz-box": DisplayFlex,
		"-webkit-inline-box": DisplayInlineFlex, "-webkit-inline-flex": DisplayInlineFlex, "-ms-inline-flexbox": DisplayInlineFlex,
		"-ms-grid": DisplayGrid, "-ms-inline-grid": DisplayInlineGrid,
		// Two-value syntax.
		"block flow": DisplayBlock, "inline flow": DisplayInline, "block flow-root": DisplayFlowRoot,
		"inline flow-root": DisplayInlineBlock, "block flex": DisplayFlex, "inline flex": DisplayInlineFlex,
		"block grid": DisplayGrid, "inline grid": DisplayInlineGrid, "block table": DisplayTable, "inline table": DisplayInlineTable,
		"inline ruby": DisplayRuby, "flow": DisplayBlock,
		// (what isn't MathML has no other way to lay it out)
		"math": DisplayInline, "inline math": DisplayInline, "math inline": DisplayInline,
		"block math": DisplayBlock, "math block": DisplayBlock,
	}
	if d, ok := single[k]; ok {
		return Display{Kind: d, ListItem: d == DisplayListItem, WebkitBox: k == "-webkit-box" || k == "-webkit-inline-box",
			Math: strings.HasSuffix(k, "math") || strings.HasPrefix(k, "math")}, true
	}
	// Its words in any order, list-item among them.
	var out, in, item string
	for _, w := range ks {
		at := &in
		switch w {
		case "block", "inline":
			at = &out
		case "list-item":
			at = &item
		case "flow", "flow-root":
		case "flex", "grid", "table", "ruby", "math":
			if len(ks) > 2 {
				return Display{}, false
			}
		default:
			return Display{}, false
		}
		if *at != "" {
			return Display{}, false
		}
		*at = w
	}
	if item == "" {
		d, ok := single[out+" "+in]
		return Display{Kind: d}, ok
	}
	d := Display{Kind: DisplayListItem, ListItem: true}
	switch {
	case in != "" && in != "flow" && in != "flow-root":
		return Display{}, false
	case out == "inline" && in == "flow-root":
		d.Kind = DisplayInlineBlock
	case out == "inline":
		d.Kind = DisplayInline
	case in == "flow-root":
		d.Kind = DisplayFlowRoot
	}
	return d, true
}

// shadows reads a box-shadow or text-shadow list.
func (c *computer) shadows(v []css.Token, box bool) ([]Shadow, bool) {
	if kw(v) == "none" {
		return nil, true
	}
	var out []Shadow
	for _, part := range css.SplitTop(v, css.Comma) {
		sh := Shadow{Color: c.s.Color, Current: true}
		var ls []float32
		colorSet, after := false, false // (after: something's followed the lengths, which are together)
		part = css.TrimWS(part)
		for i := 0; i < len(part); i++ {
			t := part[i]
			switch {
			case t.Kind == css.Whitespace:
			case t.IsIdent("inset") && box:
				if sh.Inset {
					return nil, false
				}
				sh.Inset, after = true, len(ls) > 0
			case t.Kind == css.Dimension || t.Kind == css.Number && t.Num == 0 || t.Kind == css.Function && isMathFn(t.Value):
				end := i + 1
				if t.Kind == css.Function {
					_, end = css.Block(part, i)
				}
				l, ok := c.u.parseLength(part[i:end], allowNeg)
				if !ok || after {
					return nil, false
				}
				if t.Kind == css.Function && len(ls) == 2 {
					l.Px = max(0, l.Px) // (a calculated blur's kept in range)
				}
				ls = append(ls, l.Px)
				i = end - 1
			default:
				end := i + 1
				if t.Kind == css.Function {
					_, end = css.Block(part, i)
				}
				col, ok := parseColor(part[i:end], c.cc)
				if !ok || colorSet {
					return nil, false
				}
				sh.Color, sh.Current, colorSet, after = col, kw(part[i:end]) == "currentcolor", true, len(ls) > 0
				i = end - 1
			}
		}
		if len(ls) < 2 || len(ls) > 4 || !box && len(ls) > 3 {
			return nil, false
		}
		sh.X, sh.Y = ls[0], ls[1]
		if len(ls) > 2 {
			if ls[2] < 0 {
				return nil, false
			}
			sh.Blur = ls[2]
		}
		if len(ls) > 3 {
			sh.Spread = ls[3]
		}
		out = append(out, sh)
	}
	return out, true
}

func isMathFn(name string) bool {
	switch name {
	case "calc", "min", "max", "clamp", "-webkit-calc", "-moz-calc", "round", "mod", "rem", "abs", "sign":
		return true
	}
	return false
}

// position1 reads one axis of a position: a length or percentage, or a
// keyword (low, high or center) maybe with an offset.
func (c *computer) position1(v []css.Token, low, high string) (Length, bool) {
	var parts [][]css.Token
	for i := 0; i < len(v); i++ {
		if v[i].Kind == css.Whitespace {
			continue
		}
		end := i + 1
		if v[i].Kind == css.Function {
			_, end = css.Block(v, i)
		}
		parts = append(parts, v[i:end])
		i = end - 1
	}
	if len(parts) == 0 || len(parts) > 2 {
		return Length{}, false
	}
	k := kw(parts[0])
	switch {
	case k == "x-start" && low == "left", k == "y-start" && low == "top":
		k = low
	case k == "x-end" && low == "left", k == "y-end" && low == "top":
		k = high
	}
	off := Pct(0) // (a keyword alone: 0%, or 100%)
	if len(parts) == 2 {
		l, ok := c.u.parseLength(parts[1], allowPct|allowNeg)
		if !ok {
			return Length{}, false
		}
		off = l
	}
	switch k {
	case low:
		return off, true
	case high:
		// From the far edge: 100% - offset.
		return Length{Px: -off.Px, Pct: 100 - off.Pct}, true
	case "center":
		return Pct(50), len(parts) == 1
	case "":
		if len(parts) != 1 {
			return Length{}, false
		}
		return c.u.parseLength(parts[0], allowPct|allowNeg)
	}
	return Length{}, false
}

// exactly is position for a <position>: three values are only the
// background's.
func (c *computer) exactly(v []css.Token) (Length, Length, bool) {
	if ws := words(css.TrimWS(v)); len(ws) == 3 || len(ws) > 4 ||
		len(ws) == 4 && (kw(ws[0]) == "center" || kw(ws[2]) == "center" || kw(ws[1]) != "" || kw(ws[3]) != "" || (kw(ws[0]) == "left" || kw(ws[0]) == "right") == (kw(ws[2]) == "left" || kw(ws[2]) == "right")) {
		return Length{}, Length{}, false
	}
	return c.position(v)
}

// position reads a two-axis position (background-position,
// object-position).
func (c *computer) position(v []css.Token) (Length, Length, bool) {
	var parts [][]css.Token
	for i := 0; i < len(v); i++ {
		if v[i].Kind == css.Whitespace {
			continue
		}
		end := i + 1
		if v[i].Kind == css.Function {
			_, end = css.Block(v, i)
		}
		parts = append(parts, v[i:end])
		i = end - 1
	}
	isX := func(k string) bool { return k == "left" || k == "right" }
	isY := func(k string) bool { return k == "top" || k == "bottom" }
	center := Pct(50)
	switch len(parts) {
	case 1:
		k := kw(parts[0])
		switch {
		case isX(k):
			x, _ := c.position1(parts[0], "left", "right")
			return x, center, true
		case isY(k):
			y, _ := c.position1(parts[0], "top", "bottom")
			return center, y, true
		case k == "center":
			return center, center, true
		}
		x, ok := c.u.parseLength(parts[0], allowPct|allowNeg)
		return x, center, ok
	case 2:
		a, b := kw(parts[0]), kw(parts[1])
		if isY(a) && b == "" || isX(b) && a == "" {
			return Length{}, Length{}, false // (a length first is across)
		}
		if isY(a) || isX(b) {
			parts[0], parts[1] = parts[1], parts[0]
		}
		x, ok1 := c.position1(parts[0], "left", "right")
		y, ok2 := c.position1(parts[1], "top", "bottom")
		return x, y, ok1 && ok2
	case 3, 4:
		// Keyword-offset pairs: "right 10px bottom 20%" or 3-value forms.
		var x, y Length
		xSet, ySet := false, false
		for i := 0; i < len(parts); i++ {
			k := kw(parts[i])
			var group []css.Token
			group = append(group, parts[i]...)
			if i+1 < len(parts) && kw(parts[i+1]) == "" {
				group = append(group, css.Token{Kind: css.Whitespace})
				group = append(group, parts[i+1]...)
				i++
			}
			switch {
			case isX(k):
				l, ok := c.position1(group, "left", "right")
				if !ok {
					return Length{}, Length{}, false
				}
				x, xSet = l, true
			case isY(k):
				l, ok := c.position1(group, "top", "bottom")
				if !ok {
					return Length{}, Length{}, false
				}
				y, ySet = l, true
			case k == "center":
				if !xSet {
					x, xSet = center, true
				} else {
					y, ySet = center, true
				}
			default:
				return Length{}, Length{}, false
			}
		}
		if !xSet {
			x = center
		}
		if !ySet {
			y = center
		}
		return x, y, true
	}
	return Length{}, Length{}, false
}

// content reads the content property.
func (c *computer) content(v []css.Token) bool {
	switch kw(v) {
	case "normal":
		c.s.Content, c.s.ContentNone = nil, false
		return true
	case "none":
		c.s.Content, c.s.ContentNone = nil, true
		return true
	}
	// Alt text after a slash is only kept as said.
	var alt []ContentItem
	for i, t := range v {
		if t.Is('/') {
			var ok bool
			if alt, ok = c.contentItems(v[i+1:], true); !ok {
				return false
			}
			v = v[:i]
			break
		}
	}
	items, ok := c.contentItems(v, false)
	if !ok {
		return false
	}
	said, _ := contentText(alt)
	c.s.Content, c.s.ContentNone, c.s.ContentAlt, c.s.AltItems = items, false, said, alt
	return true
}

// contentItems is a list of content's items; alt text has only strings,
// counters and attributes.
func (c *computer) contentItems(v []css.Token, alt bool) (items []ContentItem, ok bool) {
	for i := 0; i < len(v); i++ {
		t := v[i]
		switch t.Kind {
		case css.Whitespace:
		case css.String:
			items = append(items, ContentItem{Kind: "text", Text: t.Value})
		case css.URL:
			if alt {
				return nil, false
			}
			items = append(items, ContentItem{Kind: "image", Image: &Image{URL: c.resolveURL(t.Value)}})
		case css.Ident:
			switch k := strings.ToLower(t.Value); k {
			case "open-quote", "close-quote", "no-open-quote", "no-close-quote":
				if alt {
					return nil, false
				}
				items = append(items, ContentItem{Kind: k})
			default:
				return nil, false
			}
		case css.Function:
			inner, next := css.Block(v, i)
			args := css.SplitTop(inner, css.Comma)
			switch strings.ToLower(t.Value) {
			case "counter", "counters":
				it, ok := counterItem(strings.ToLower(t.Value), args)
				if !ok {
					return nil, false
				}
				items = append(items, it)
			case "attr":
				// attr(name): the element's attribute, filled in by the
				// cascade (it knows the element).
				a := css.TrimWS(inner)
				if len(args) > 0 {
					a = css.TrimWS(args[0])
				}
				if len(a) == 0 || a[0].Kind != css.Ident {
					return nil, false
				}
				items = append(items, ContentItem{Kind: "attr", Name: strings.ToLower(a[0].Value)})
			default:
				if alt {
					return nil, false
				}
				if im, ok := c.image(v[i:next]); ok && im != nil {
					items = append(items, ContentItem{Kind: "image", Image: im})
				} else {
					return nil, false
				}
			}
			i = next - 1
		default:
			return nil, false
		}
	}
	return items, len(items) > 0
}

// counterItem is fn, counter() or counters(), of args.
func counterItem(fn string, args [][]css.Token) (it ContentItem, ok bool) {
	it = ContentItem{Kind: fn, Style: "decimal"}
	if len(args) == 0 {
		return it, false
	}
	if it.Name, ok = customName(args[0]); !ok {
		return it, false
	}
	args = args[1:]
	if fn == "counters" {
		if len(args) == 0 {
			return it, false
		}
		sep := css.TrimWS(args[0])
		if len(sep) != 1 || sep[0].Kind != css.String {
			return it, false
		}
		it.Text, args = sep[0].Value, args[1:]
	}
	switch len(args) {
	case 0:
		return it, true
	case 1:
		if name, ok := customName(args[0]); ok {
			it.Style = counterName(name)
			return it, true
		}
		_, it.Style, ok = parseSymbols(css.TrimWS(args[0]))
		return it, ok
	}
	return it, false
}

// canonicalContent is content's value v with its counters as CSSOM writes
// them: without the style that goes without saying.
func canonicalContent(v []css.Token) (string, bool) {
	if k := kw(v); k != "" {
		return k, true
	}
	var out []css.Token
	for i := 0; i < len(v); i++ {
		t := v[i]
		if t.Kind == css.Ident {
			t.Value = strings.ToLower(t.Value)
		}
		if t.Kind != css.Function {
			out = append(out, t)
			continue
		}
		inner, next := css.Block(v, i)
		it, ok := counterItem(strings.ToLower(t.Value), css.SplitTop(inner, css.Comma))
		if k := strings.ToLower(t.Value); ok && (k == "counter" || k == "counters") {
			s, _ := contentText([]ContentItem{it})
			out = append(out, css.Tokenize(s)...)
		} else {
			out = append(out, v[i:next]...)
		}
		i = next - 1
	}
	n := normalizer{keepCase: true}
	n.tokens(out)
	return strings.TrimSpace(n.sb.String()), true
}

// customName is the name v is: any but none and the keywords every
// property has.
func customName(v []css.Token) (string, bool) {
	if v = css.TrimWS(v); len(v) != 1 || v[0].Kind != css.Ident {
		return "", false
	}
	switch strings.ToLower(v[0].Value) {
	case "none", "default", "initial", "inherit", "unset", "revert", "revert-layer":
		return "", false
	}
	return v[0].Value, true
}

// inDegrees is v with its angles in deg, as they're computed.
func inDegrees(v []css.Token) []css.Token {
	out := v
	for i, t := range v {
		if t.Kind == css.Dimension && angleUnit(t.Unit) && !strings.EqualFold(t.Unit, "deg") {
			if &out[0] == &v[0] {
				out = append([]css.Token(nil), v...)
			}
			if d, ok := parseAngle(t); ok {
				out[i].Num, out[i].Unit = d, "deg"
			}
		}
	}
	return out
}
