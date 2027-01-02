package style

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// The font-variant-* properties, font-kerning, font-optical-sizing and
// the feature and variation settings: what OpenType features and axes
// text is shaped with.

// FontSetting is one of font-feature-settings' features or
// font-variation-settings' axes: a four-letter tag and its value.
type FontSetting struct {
	Tag   string
	Value float32
}

// variantGroups are each font-variant-* longhand's keywords, in groups of
// which a value takes one each (in the order they serialize), and the
// keywords that stand alone.
var variantGroups = map[string]struct {
	groups [][]string
	alone  []string
}{
	"font-variant-ligatures": {[][]string{{"common-ligatures", "no-common-ligatures"},
		{"discretionary-ligatures", "no-discretionary-ligatures"}, {"historical-ligatures", "no-historical-ligatures"},
		{"contextual", "no-contextual"}}, []string{"normal", "none"}},
	"font-variant-numeric": {[][]string{{"lining-nums", "oldstyle-nums"}, {"proportional-nums", "tabular-nums"},
		{"diagonal-fractions", "stacked-fractions"}, {"ordinal"}, {"slashed-zero"}}, []string{"normal"}},
	"font-variant-east-asian": {[][]string{{"jis78", "jis83", "jis90", "jis04", "simplified", "traditional"},
		{"full-width", "proportional-width"}, {"ruby"}}, []string{"normal"}},
	"font-variant-caps": {nil, []string{"normal", "small-caps", "all-small-caps", "petite-caps", "all-petite-caps",
		"unicase", "titling-caps"}},
	"font-variant-position":   {nil, []string{"normal", "sub", "super"}},
	"font-variant-alternates": {[][]string{{"historical-forms"}}, []string{"normal"}},
	"font-variant-emoji":      {nil, []string{"normal", "text", "emoji", "unicode"}},
}

// variantValue reads a font-variant-* longhand's value: its keywords in
// their canonical order ("" for normal).
func variantValue(name string, v []css.Token) (string, bool) {
	if name == "font-variant-alternates" {
		return alternatesValue(v)
	}
	g := variantGroups[name]
	ws := words(v)
	if len(ws) == 0 {
		return "", false
	}
	if len(ws) == 1 {
		k := kw(ws[0])
		for _, a := range g.alone {
			if k == a {
				if k == "normal" {
					return "", true
				}
				return k, true
			}
		}
	}
	got := make([]string, len(g.groups))
	for _, w := range ws {
		k := kw(w)
		found := false
		for i, grp := range g.groups {
			for _, x := range grp {
				if k == x {
					if got[i] != "" {
						return "", false // (one of each group)
					}
					got[i], found = x, true
				}
			}
		}
		if !found {
			return "", false
		}
	}
	var out []string
	for _, x := range got {
		if x != "" {
			out = append(out, x)
		}
	}
	return strings.Join(out, " "), true
}

// variantField is where a font-variant-* longhand's value is kept.
func variantField(s *Style, name string) *string {
	switch name {
	case "font-variant-ligatures":
		return &s.Font.Ligatures
	case "font-variant-numeric":
		return &s.Font.Numeric
	case "font-variant-east-asian":
		return &s.Font.EastAsian
	case "font-variant-caps":
		return &s.Font.Caps
	case "font-variant-position":
		return &s.Font.Position
	case "font-variant-alternates":
		return &s.Font.Alternates
	case "font-variant-emoji":
		return &s.Font.Emoji
	}
	return nil
}

// fontSettings reads font-feature-settings' (features: a value an integer,
// on or off, or none for 1) or font-variation-settings' (axes: a number)
// list.
func fontSettings(v []css.Token, features bool, u *units) ([]FontSetting, bool) {
	if kw(v) == "normal" {
		return nil, true
	}
	var out []FontSetting
	for _, item := range list(v) {
		ws := words(item)
		if len(ws) == 0 || len(ws) > 2 || len(ws[0]) != 1 || ws[0][0].Kind != css.String || !tagOK(ws[0][0].Value) {
			return nil, false
		}
		s := FontSetting{Tag: ws[0][0].Value, Value: 1}
		switch {
		case len(ws) == 1:
			if !features {
				return nil, false
			}
		case features && kw(ws[1]) == "on":
		case features && kw(ws[1]) == "off":
			s.Value = 0
		default:
			n, ok := u.parseNumber(ws[1])
			if features && len(ws[1]) > 1 {
				n = math.Floor(n + 0.5)
			}
			if !ok || features && (n != math.Trunc(n) || len(ws[1]) == 1 && !ws[1][0].Int) {
				return nil, false
			}
			s.Value = float32(n)
		}
		out = append(out, s)
	}
	if !features {
		// (an axis is at the last value said for it; in their order)
		slices.SortStableFunc(out, func(a, b FontSetting) int { return strings.Compare(a.Tag, b.Tag) })
		last := out[:0]
		for i, s := range out {
			if i+1 == len(out) || out[i+1].Tag != s.Tag {
				last = append(last, s)
			}
		}
		out = last
	}
	return out, true
}

// tagOK says whether t is an OpenType tag: four printable ASCII
// characters.
func tagOK(t string) bool {
	if len(t) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		if t[i] < 0x20 || t[i] > 0x7e {
			return false
		}
	}
	return true
}

// settingsValue serializes font-feature-settings or
// font-variation-settings, as Chrome does: a feature's value left out
// when it's 1.
func settingsValue(ss []FontSetting, features bool) string {
	if len(ss) == 0 {
		return "normal"
	}
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = quote(s.Tag)
		if !features || s.Value != 1 {
			out[i] += " " + Num(float64(s.Value))
		}
	}
	return strings.Join(out, ", ")
}

func init() {
	for name := range variantGroups {
		reg(name, true, "normal", func(c *computer, v []css.Token) bool {
			k, ok := variantValue(name, v)
			if ok {
				*variantField(c.s, name) = k
			}
			return ok
		}, func(dst, src *Style) { *variantField(dst, name) = *variantField(src, name) })
	}
	reg("font-feature-settings", true, "normal", func(c *computer, v []css.Token) bool {
		ss, ok := fontSettings(v, true, &c.u)
		if ok {
			c.s.Font.Features = ss
		}
		return ok
	}, field(func(s *Style) *[]FontSetting { return &s.Font.Features }))
	reg("font-variation-settings", true, "normal", func(c *computer, v []css.Token) bool {
		ss, ok := fontSettings(v, false, &c.u)
		if ok {
			c.s.Font.Variations = ss
		}
		return ok
	}, field(func(s *Style) *[]FontSetting { return &s.Font.Variations }))
	reg("font-kerning", true, "auto", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "auto", "normal", "none":
			c.s.Font.Kerning = k
			if k == "auto" {
				c.s.Font.Kerning = ""
			}
			return true
		}
		return false
	}, field(func(s *Style) *string { return &s.Font.Kerning }))
	reg("font-optical-sizing", true, "auto", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "auto", "none":
			c.s.Font.NoOpticalSizing = k == "none"
			return true
		}
		return false
	}, field(func(s *Style) *bool { return &s.Font.NoOpticalSizing }))

	// font-variant: its longhands' keywords together (or normal, or none
	// for no ligatures).
	shorthands["font-variant"] = shorthand{fixed(variantLonghands...), func(v []css.Token, _ string) []longhand {
		normal := func() []css.Token { return css.Tokenize("normal") }
		out := make([]longhand, len(variantLonghands))
		for i, n := range variantLonghands {
			out[i] = longhand{n, normal()}
		}
		switch kw(v) {
		case "normal":
			return out
		case "none":
			out[0].value = css.Tokenize("none")
			return out
		}
		kws := make([][]string, len(variantLonghands))
		const alternates = 2 // (their place among the longhands)
		for _, w := range words(v) {
			if w[0].Kind == css.Function {
				kws[alternates] = append(kws[alternates], css.Serialize(w))
				continue
			}
			k := kw(w)
			i := variantOwner(k)
			if i < 0 || k == "normal" || k == "none" {
				return nil
			}
			kws[i] = append(kws[i], k)
		}
		for i, ks := range kws {
			if len(ks) == 0 {
				continue
			}
			val := css.Tokenize(strings.Join(ks, " "))
			if _, ok := variantValue(variantLonghands[i], val); !ok {
				return nil
			}
			out[i].value = val
		}
		return out
	}}
}

func init() {
	canonical["font-variant-alternates"] = func(v []css.Token) (string, bool) {
		s, ok := alternatesValue(v)
		return s, ok && s != ""
	}
	canonical["font-variant"] = func(v []css.Token) (string, bool) {
		ls := shorthands["font-variant"].expand(v, "")
		if ls == nil {
			return "", false
		}
		vals := make([]string, len(ls))
		for i, l := range ls {
			vals[i] = Normalize(l.name, l.value)
		}
		return variantShorthandValue(vals), true
	}
}

// variantLonghands are font-variant's longhands, in Chrome's order.
var variantLonghands = []string{"font-variant-ligatures", "font-variant-caps", "font-variant-alternates",
	"font-variant-numeric", "font-variant-east-asian", "font-variant-position", "font-variant-emoji"}

// variantOwner is the font-variant longhand keyword k is one of (its
// index in variantLonghands), or -1.
func variantOwner(k string) int {
	for i, n := range variantLonghands {
		g := variantGroups[n]
		for _, a := range g.alone {
			if a == k {
				return i
			}
		}
		for _, grp := range g.groups {
			for _, x := range grp {
				if x == k {
					return i
				}
			}
		}
	}
	return -1
}

// variantShorthandValue is font-variant's value from its longhands'.
func variantShorthandValue(vals []string) string {
	var out []string
	for i, v := range vals {
		switch {
		case v == "normal":
		case i == 0 && v == "none":
			for _, w := range vals[1:] {
				if w != "normal" {
					return "" // (none can't be said with others)
				}
			}
			return "none"
		default:
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return "normal"
	}
	return strings.Join(out, " ")
}

// fontValueMore are the computed values of the properties here.
func fontValueMore(s *Style, p string) (string, bool) {
	if f := variantField(s, p); f != nil {
		return orDefault(*f, "normal"), true
	}
	switch p {
	case "font-feature-settings":
		return settingsValue(s.Font.Features, true), true
	case "font-variation-settings":
		return settingsValue(s.Font.Variations, false), true
	case "font-kerning":
		return orDefault(s.Font.Kerning, "auto"), true
	case "font-optical-sizing":
		if s.Font.NoOpticalSizing {
			return "none", true
		}
		return "auto", true
	}
	return "", false
}

// OpenTypeFeatures are the features text in font f is shaped with, from
// its font-variant-*, font-kerning and font-feature-settings (which have
// the last word), as "tag value" pairs ("liga 0"), comma-separated; ""
// for the font's defaults.
func (f *Font) OpenTypeFeatures() string { return f.features(false) }

// SpacedFeatures is OpenTypeFeatures for text whose letters are spaced:
// without the ligatures that are only for looks, unless
// font-feature-settings asks for them.
func (f *Font) SpacedFeatures() string { return f.features(true) }

// featureTags are the OpenType features the font-variant values turn on.
var featureTags = map[string][]string{"lining-nums": {"lnum"}, "oldstyle-nums": {"onum"}, "proportional-nums": {"pnum"},
	"tabular-nums": {"tnum"}, "diagonal-fractions": {"frac"}, "stacked-fractions": {"afrc"}, "ordinal": {"ordn"},
	"slashed-zero": {"zero"}, "jis78": {"jp78"}, "jis83": {"jp83"}, "jis90": {"jp90"}, "jis04": {"jp04"},
	"simplified": {"smpl"}, "traditional": {"trad"}, "full-width": {"fwid"}, "proportional-width": {"pwid"},
	"ruby": {"ruby"}, "small-caps": {"smcp"}, "all-small-caps": {"smcp", "c2sc"}, "petite-caps": {"pcap"},
	"all-petite-caps": {"pcap", "c2pc"}, "unicase": {"unic"}, "titling-caps": {"titl"}, "sub": {"subs"},
	"super": {"sups"}, "historical-forms": {"hist"}}

func (f *Font) features(spaced bool) string {
	var out []string
	add := func(tag string, on bool) {
		v := "0"
		if on {
			v = "1"
		}
		out = append(out, tag+" "+v)
	}
	for _, k := range strings.Fields(f.Ligatures) {
		switch k {
		case "none":
			for _, t := range []string{"liga", "clig", "dlig", "hlig", "calt"} {
				add(t, false)
			}
		case "common-ligatures", "no-common-ligatures":
			add("liga", k[0] != 'n')
			add("clig", k[0] != 'n')
		case "discretionary-ligatures", "no-discretionary-ligatures":
			add("dlig", k[0] != 'n')
		case "historical-ligatures", "no-historical-ligatures":
			add("hlig", k[0] != 'n')
		case "contextual", "no-contextual":
			add("calt", k[0] != 'n')
		}
	}
	if spaced {
		add("liga", false)
		add("clig", false)
	}
	for _, v := range []string{f.Numeric, f.EastAsian, f.Caps, f.Position, f.Alternates} {
		for _, k := range strings.Fields(v) {
			for _, t := range featureTags[k] {
				add(t, true)
			}
		}
	}
	if f.Named != "" {
		out = append(out, f.Named)
	}
	switch f.Kerning {
	case "none":
		add("kern", false)
	case "normal":
		add("kern", true) // (and, for CJK, palt: the text system's)
	}
	for _, s := range f.Features {
		out = append(out, s.Tag+" "+strconv.Itoa(int(s.Value)))
	}
	return strings.Join(out, ",")
}

// OpenTypeVariations are the axes text in font f is set at, from
// font-variation-settings, as "tag value" pairs, comma-separated; and
// the optical size font-optical-sizing gives (0 for none).
func (f *Font) OpenTypeVariations() (string, float32) {
	var out []string
	opsz := f.Size
	if f.NoOpticalSizing {
		opsz = 0
	}
	for _, s := range f.Variations {
		out = append(out, s.Tag+" "+Num(float64(s.Value)))
	}
	return strings.Join(out, ","), opsz
}

// fontResets are the longhands font resets to their initial values
// besides those it sets.
var fontResets = []string{"font-variant-ligatures", "font-variant-alternates", "font-variant-numeric",
	"font-variant-east-asian", "font-variant-position", "font-variant-emoji", "font-kerning", "font-optical-sizing",
	"font-feature-settings", "font-variation-settings", "font-size-adjust", "font-language-override"}

func fontResetInitial(n string) string {
	switch n {
	case "font-kerning", "font-optical-sizing":
		return "auto"
	case "font-size-adjust":
		return "none"
	}
	return "normal"
}
