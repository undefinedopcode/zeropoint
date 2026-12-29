package style

import "github.com/undefinedopcode/zeropoint/web/internal/css"

// Multi-column layout's properties but column-count, column-width and
// column-gap (props.go): how they're filled, column-span; and where content may break between columns (or
// pages): break-before, break-after, break-inside, and their page-break-*
// forerunners.

// Multicol is a multi-column container's filling, and a
// box's column-span.
type Multicol struct {
	Fill string // balance (""), auto or balance-all
	Span bool   // column-span: all
	Wrap string // column-wrap: "" (auto), wrap or nowrap
}

// Breaks are break-before, break-after and break-inside ("" for auto).
type Breaks struct {
	Before, After, Inside string
}

// breakValues are break-before's and break-after's values.
var breakValues = []string{"auto", "avoid", "always", "all", "avoid-page", "page", "left", "right", "recto", "verso",
	"avoid-column", "column", "avoid-region", "region"}

func init() {
	reg("column-fill", false, "balance", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "balance", "auto", "balance-all":
			c.s.Multicol.Fill = k
			if k == "balance" {
				c.s.Multicol.Fill = ""
			}
			return true
		}
		return false
	}, func(dst, src *Style) { dst.Multicol.Fill = src.Multicol.Fill })
	reg("column-wrap", false, "auto", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "auto":
			c.s.Multicol.Wrap = ""
		case "wrap", "nowrap":
			c.s.Multicol.Wrap = k
		default:
			return false
		}
		return true
	}, func(dst, src *Style) { dst.Multicol.Wrap = src.Multicol.Wrap })
	reg("column-span", false, "none", func(c *computer, v []css.Token) bool {
		switch kw(v) {
		case "none":
			c.s.Multicol.Span = false
		case "all":
			c.s.Multicol.Span = true
		default:
			return false
		}
		return true
	}, func(dst, src *Style) { dst.Multicol.Span = src.Multicol.Span })
	breakProp := func(name string, get func(*Breaks) *string, values ...string) {
		reg(name, false, "auto", func(c *computer, v []css.Token) bool {
			k := kw(v)
			if !contains(values, k) {
				return false
			}
			if k == "auto" {
				k = ""
			}
			*get(&c.s.Breaks) = k
			return true
		}, func(dst, src *Style) { *get(&dst.Breaks) = *get(&src.Breaks) })
	}
	breakProp("break-before", func(b *Breaks) *string { return &b.Before }, breakValues...)
	breakProp("break-after", func(b *Breaks) *string { return &b.After }, breakValues...)
	breakProp("break-inside", func(b *Breaks) *string { return &b.Inside }, "auto", "avoid", "avoid-page", "avoid-column", "avoid-region")

	// page-break-*: break-* with page's values (always is page).
	for _, side := range []string{"before", "after", "inside"} {
		side := side
		shorthands["page-break-"+side] = shorthand{fixed("break-" + side), func(v []css.Token, _ string) []longhand {
			switch k := kw(v); {
			case k == "auto" || k == "avoid":
			case side != "inside" && (k == "left" || k == "right"):
			case side != "inside" && k == "always":
				v = css.Tokenize("page")
			default:
				return nil
			}
			return []longhand{{"break-" + side, v}}
		}}
	}
}

// multicolValue is these properties' computed values.
func multicolValue(s *Style, p string) (string, bool) {
	if v, ok := gapRuleValue(s, p); ok {
		return v, true
	}
	switch p {
	case "column-fill":
		return orDefault(s.Multicol.Fill, "balance"), true
	case "column-wrap":
		return orDefault(s.Multicol.Wrap, "auto"), true
	case "column-height":
		return s.ColumnHeight.String(), true
	case "column-span":
		if s.Multicol.Span {
			return "all", true
		}
		return "none", true
	case "break-before":
		return orDefault(s.Breaks.Before, "auto"), true
	case "break-after":
		return orDefault(s.Breaks.After, "auto"), true
	case "break-inside":
		return orDefault(s.Breaks.Inside, "auto"), true
	case "page-break-before", "page-break-after", "page-break-inside":
		v, _ := multicolValue(s, p[len("page-"):])
		return LegacyBreak(v), true
	}
	return "", false
}

// LegacyBreak is a page-break-* shorthand's value for its break-*
// longhand's v ("" if it can't say it).
func LegacyBreak(v string) string {
	switch v {
	case "page":
		return "always"
	case "auto", "avoid", "left", "right":
		return v
	}
	return ""
}

// ColumnsText is columns' value: a width, a count and a height.
func ColumnsText(w, n, h string) string {
	switch {
	case w == "auto":
		w = n
	case n != "auto":
		w += " " + n
	}
	if h != "auto" {
		w += " / " + h
	}
	return w
}
