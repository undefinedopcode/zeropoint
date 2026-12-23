package style

import (
	"math"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// border-image. Its source is an Image; the rest are said (said.go), as
// their computed values are, and read for painting by BorderImageParts.

// borderImageLongs are border-image's longhands, in the order it's
// written.
var borderImageLongs = []string{"border-image-source", "border-image-slice", "border-image-width", "border-image-outset", "border-image-repeat"}

// boxLongs are -webkit-mask-box-image's.
var boxLongs []string

func init() {
	reg("border-image-source", false, "none", func(c *computer, v []css.Token) bool {
		im, ok := c.image(v)
		if ok {
			c.s.BorderImage = im
		}
		return ok
	}, func(dst, src *Style) { dst.BorderImage = src.BorderImage })
	// Each of the others: 1 to 4 values, of one's kinds.
	sidesOf := func(one func(c *computer, w []css.Token) (string, bool)) func(c *computer, v []css.Token) (string, bool) {
		return func(c *computer, v []css.Token) (string, bool) {
			ws := words(v)
			if len(ws) == 0 || len(ws) > 4 {
				return "", false
			}
			out := make([]string, len(ws))
			for i, w := range ws {
				s, ok := one(c, w)
				if !ok {
					return "", false
				}
				out[i] = s
			}
			return shortest4(out), true
		}
	}
	number := func(c *computer, w []css.Token) (string, bool) {
		n, ok := c.u.parseNumber(w)
		if !ok || n < 0 && w[0].Kind == css.Number {
			return "", false
		}
		return fmtF(float32(max(0, n))), true
	}
	slices := sidesOf(func(c *computer, w []css.Token) (string, bool) {
		if n, ok := c.u.parseNumber(w); ok {
			if n < 0 && w[0].Kind == css.Number {
				return "", false
			}
			return fmtF(float32(math.Round(max(0, n)))), true
		}
		l, ok := c.u.parseLength(w, allowPct)
		if !ok || l.Kind != Fixed || !l.HasPct() || l.Px != 0 {
			return "", false
		}
		return l.String(), true
	})
	saidProp("border-image-slice", "100%", false, func(c *computer, v []css.Token) (string, bool) {
		v, fill, ok := sliceFill(v)
		if !ok {
			return "", false
		}
		s, ok := slices(c, v)
		return s + fill, ok
	})
	saidProp("border-image-width", "1", false, sidesOf(func(c *computer, w []css.Token) (string, bool) {
		if kw(w) == "auto" {
			return "auto", true
		}
		if s, ok := number(c, w); ok {
			return s, true
		}
		return c.saidLength(w, allowPct)
	}))
	saidProp("border-image-outset", "0", false, sidesOf(func(c *computer, w []css.Token) (string, bool) {
		if s, ok := number(c, w); ok {
			return s, true
		}
		return c.saidLength(w, 0)
	}))
	saidProp("border-image-repeat", "stretch", false, func(c *computer, v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) == 0 || len(ws) > 2 {
			return "", false
		}
		var out []string
		for _, w := range ws {
			switch k := kw(w); k {
			case "stretch", "repeat", "round", "space":
				out = append(out, k)
			default:
				return "", false
			}
		}
		if len(out) == 2 && out[0] == out[1] {
			out = out[:1]
		}
		return strings.Join(out, " "), true
	})
	// As specified: the fewest values that say it, fill last.
	written := func(v []css.Token) []string {
		var out []string
		for _, w := range words(v) {
			n := normalizer{}
			n.tokens(w)
			out = append(out, n.sb.String())
		}
		return out
	}
	canonical["border-image-slice"] = func(v []css.Token) (string, bool) {
		v, fill, ok := sliceFill(v)
		return shortest4(written(v)) + fill, ok
	}
	for _, p := range []string{"border-image-width", "border-image-outset"} {
		canonical[p] = func(v []css.Token) (string, bool) { return shortest4(written(v)), true }
	}
	canonical["border-image-repeat"] = func(v []css.Token) (string, bool) {
		ws := written(v)
		if len(ws) == 2 && ws[0] == ws[1] {
			ws = ws[:1]
		}
		return strings.Join(ws, " "), true
	}

	parse := func(legacy bool) func(v []css.Token, _ string) []longhand {
		return func(v []css.Token, _ string) []longhand {
			var got [5][][]css.Token
			ws := words(v)
			if len(ws) == 0 {
				return nil
			}
			slash := func(i int) bool {
				return i < len(ws) && len(ws[i]) == 1 && ws[i][0].Kind == css.Delim && ws[i][0].Value == "/"
			}
			size := func(w []css.Token) bool {
				switch w[0].Kind {
				case css.Number, css.Percentage, css.Dimension:
					return true
				case css.Function:
					return isLengthish(w) || mathName(w[0].Value)
				}
				return false
			}
			for i := 0; i < len(ws); {
				w := ws[i]
				switch k := kw(w); {
				case k == "stretch" || k == "repeat" || k == "round" || k == "space":
					if got[4] != nil {
						return nil
					}
					got[4] = [][]css.Token{w}
					if i++; i < len(ws) {
						switch kw(ws[i]) {
						case "stretch", "repeat", "round", "space":
							got[4] = append(got[4], ws[i])
							i++
						}
					}
				case k == "fill" || size(w):
					if got[1] != nil {
						return nil
					}
					for i < len(ws) && (kw(ws[i]) == "fill" || size(ws[i])) {
						got[1] = append(got[1], ws[i])
						i++
					}
					for p := 2; p < 4 && slash(i); p++ {
						i++
						for i < len(ws) && (p == 2 && kw(ws[i]) == "auto" || size(ws[i])) {
							got[p] = append(got[p], ws[i])
							i++
						}
						if got[p] == nil && (p == 3 || !slash(i)) {
							return nil
						}
					}
				default:
					if got[0] != nil {
						return nil
					}
					got[0] = [][]css.Token{w}
					i++
				}
			}
			if legacy && got[1] != nil {
				// (-webkit-border-image always fills)
				if _, fill, ok := sliceFill(join(got[1])); ok && fill == "" {
					got[1] = append(got[1], css.Tokenize("fill"))
				}
			}
			out := make([]longhand, 5)
			for i, p := range borderImageLongs {
				out[i] = longhand{p, initial(p)}
				if got[i] != nil {
					out[i].value = join(got[i])
				}
			}
			return out
		}
	}
	shorthands["border-image"] = shorthand{fixed(borderImageLongs...), parse(false)}
	shorthands["-webkit-border-image"] = shorthand{fixed(borderImageLongs...), parse(true)}
	canonical["border-image"] = func(v []css.Token) (string, bool) {
		at := map[string]string{}
		for _, l := range parse(false)(v, "") {
			at[l.name] = Normalize(l.name, l.value)
		}
		return borderImageText(func(l string) string { return at[l] }, true), len(at) > 0
	}
	canonical["-webkit-border-image"] = func(v []css.Token) (string, bool) {
		// (the parts there are)
		out := ""
		for i, l := range parse(true)(v, "") {
			if x := Normalize(l.name, l.value); x != serial(initial(l.name)) {
				switch {
				case i == 2:
					x = "/ " + x
				case i == 3 && !strings.Contains(out, " / "):
					x = "/ / " + x
				case i == 3:
					x = "/ " + x
				}
				out += " " + x
			}
		}
		if out == "" {
			out = " none"
		}
		return out[1:], true
	}

	// -webkit-mask-box-image's: said, not painted.
	const box = "-webkit-mask-box-image"
	initials := []string{"none", "0 fill", "auto", "0", "stretch"}
	for i, l := range borderImageLongs {
		p := strings.Replace(l, "border-image", box, 1)
		of := props[l]
		saidProp(p, initials[i], false, func(c *computer, v []css.Token) (string, bool) {
			if l == "border-image-source" {
				im, ok := c.image(v)
				return image(im), ok
			}
			t := &computer{s: &Style{}, u: c.u, cc: c.cc, base: c.base}
			if !of.apply(t, v) {
				return "", false
			}
			return t.s.SaidValue(l), true
		})
		if f := canonical[l]; f != nil {
			canonical[p] = f
		}
		boxLongs = append(boxLongs, p)
	}
	shorthands[box] = shorthand{fixed(boxLongs...), func(v []css.Token, _ string) []longhand {
		out := parse(true)(v, "")
		for i := range out {
			// (what it doesn't say is initial)
			if serial(out[i].value) == serial(initial(borderImageLongs[i])) {
				out[i].value = css.Tokenize("initial")
			}
			out[i].name = boxLongs[i]
		}
		return out
	}}
}

func mathName(f string) bool {
	switch strings.ToLower(f) {
	case "calc", "min", "max", "clamp", "round", "mod", "rem", "abs", "sign", "sqrt", "pow", "hypot", "exp", "log":
		return true
	}
	return false
}

// sliceFill takes fill, first or last in v, out of a border-image-slice
// (" fill" if it's there).
func sliceFill(v []css.Token) ([]css.Token, string, bool) {
	ws := words(v)
	fill := ""
	switch n := len(ws); {
	case n > 1 && kw(ws[0]) == "fill":
		ws, fill = ws[1:], " fill"
	case n > 1 && kw(ws[n-1]) == "fill":
		ws, fill = ws[:n-1], " fill"
	}
	return join(ws), fill, len(ws) > 0
}

// shortest4 is 1 to 4 values of the sides in as few as say it.
func shortest4(v []string) string {
	if len(v) == 4 && v[3] == v[1] {
		v = v[:3]
	}
	if len(v) == 3 && v[2] == v[0] {
		v = v[:2]
	}
	if len(v) == 2 && v[1] == v[0] {
		v = v[:1]
	}
	return strings.Join(v, " ")
}

// borderImageText is border-image from its longhands (short: without
// those at their initial values, if they all are but its source).
func borderImageText(get func(string) string, short bool) string {
	src, slice, width, outset, repeat := get(borderImageLongs[0]), get(borderImageLongs[1]), get(borderImageLongs[2]), get(borderImageLongs[3]), get(borderImageLongs[4])
	if short && slice == "100%" && width == "1" && outset == "0" && repeat == "stretch" {
		return src
	}
	return src + " " + slice + " / " + width + " / " + outset + " " + repeat
}

// BorderImageSize is one of border-image's sizes: a number (of the
// border's width, or the image's pixels), a length or percentage, or
// auto.
type BorderImageSize struct {
	N      float32
	Len    Length // if IsLen
	IsLen  bool
	IsAuto bool
}

// BorderImageParts is border-image, but its source, for painting: sides
// from the top.
type BorderImageParts struct {
	Slice, Width, Outset [4]BorderImageSize
	Fill                 bool
	Repeat               [2]string // across, down
}

var borderImageCache sync.Map // [4]uint16 → *BorderImageParts

// BorderImageParts is s's.
func (s *Style) BorderImageParts() *BorderImageParts {
	key := [4]uint16{*s.slot("border-image-slice"), *s.slot("border-image-width"), *s.slot("border-image-outset"), *s.slot("border-image-repeat")}
	if v, ok := borderImageCache.Load(key); ok {
		return v.(*BorderImageParts)
	}
	b := &BorderImageParts{}
	read := func(v, def string) (out [4]BorderImageSize) {
		if v == "" {
			v = def
		}
		ws := fourSides(words(css.Tokenize(v)))
		for i, w := range ws {
			switch u := (&units{zoom: 1}); {
			case kw(w) == "auto":
				out[i].IsAuto = true
			case w[0].Kind == css.Number:
				out[i].N = float32(w[0].Num)
			default:
				out[i].Len, _ = u.parseLength(w, allowPct|allowNeg)
				out[i].IsLen = true
			}
		}
		return out
	}
	v, fill := strings.CutSuffix(saidText(key[0]), " fill")
	b.Fill = fill
	b.Slice, b.Width, b.Outset = read(v, "100%"), read(saidText(key[1]), "1"), read(saidText(key[2]), "0")
	x, y, two := strings.Cut(saidText(key[3]), " ")
	if x == "" {
		x = "stretch"
	}
	if !two {
		y = x
	}
	b.Repeat = [2]string{x, y}
	borderImageCache.Store(key, b)
	return b
}
