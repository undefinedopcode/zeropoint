package style

import (
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Text properties whose values are several keywords, in any order, that
// CSSOM writes in one.

// inOrder is a value's keywords, each of groups' at most once, in the
// groups' order ("", false for any other word, or two of a group).
func inOrder(v []css.Token, groups ...[]string) ([]string, bool) {
	got := make([]string, len(groups))
	n := 0
next:
	for _, w := range words(v) {
		k := kw(w)
		for i, g := range groups {
			if slices.Contains(g, k) {
				if got[i] != "" {
					return nil, false
				}
				got[i] = k
				n++
				continue next
			}
		}
		return nil, false
	}
	return got, n > 0
}

func keywordText(parts []string) string {
	return strings.Join(slices.DeleteFunc(slices.Clone(parts), func(s string) bool { return s == "" }), " ")
}

// decorationLine is a text-decoration-line.
func decorationLine(v []css.Token) (string, bool) {
	switch k := kw(v); k {
	case "none", "spelling-error", "grammar-error":
		return k, true
	}
	p, ok := inOrder(v, []string{"underline"}, []string{"overline"}, []string{"line-through"}, []string{"blink"})
	return keywordText(p), ok
}

// underlineWhere is a text-underline-position.
func underlineWhere(v []css.Token) (string, bool) {
	if kw(v) == "auto" {
		return "auto", true
	}
	p, ok := inOrder(v, []string{"from-font", "under"}, []string{"left", "right"})
	return keywordText(p), ok
}

// indentOf splits a text-indent into its length and what else it says.
func indentOf(v []css.Token) (length []css.Token, hanging, eachLine, ok bool) {
	for _, w := range words(v) {
		switch k := kw(w); {
		case k == "hanging" && !hanging:
			hanging = true
		case k == "each-line" && !eachLine:
			eachLine = true
		case length == nil:
			length = w
		default:
			return nil, false, false, false
		}
	}
	return length, hanging, eachLine, length != nil
}

func indentText(length string, hanging, eachLine bool) string {
	if hanging {
		length += " hanging"
	}
	if eachLine {
		length += " each-line"
	}
	return length
}

// decorationShorthand splits a text-decoration into its parts, each given
// once at most (nil: it isn't one).
func decorationShorthand(v []css.Token) []longhand {
	var lines [][]css.Token
	var style, color, thick []css.Token
	closed := false // the lines are together
	for _, w := range words(v) {
		k := kw(w)
		switch k {
		case "none", "underline", "overline", "line-through", "blink", "spelling-error", "grammar-error":
			if closed {
				return nil
			}
			lines = append(lines, w)
			continue
		}
		closed = lines != nil
		to := &color
		switch {
		case k == "solid" || k == "double" || k == "dotted" || k == "dashed" || k == "wavy":
			to = &style
		case k == "auto" || k == "from-font" || isLengthish(w):
			to = &thick
		}
		if *to != nil {
			return nil
		}
		*to = w
	}
	line := initial("text-decoration-line")
	if lines != nil {
		if line = join(lines); !later(line) {
			if _, ok := decorationLine(line); !ok {
				return nil
			}
		}
	}
	or := func(v []css.Token, name string) []css.Token {
		if v == nil {
			return initial(name)
		}
		return v
	}
	return []longhand{{"text-decoration-line", line}, {"text-decoration-thickness", or(thick, "text-decoration-thickness")},
		{"text-decoration-style", or(style, "text-decoration-style")}, {"text-decoration-color", or(color, "text-decoration-color")}}
}

// decorationText is a text-decoration from its parts, what's initial left
// out.
func decorationText(line, thick, style, color string) string {
	var p []string
	for _, x := range [][2]string{{line, "none"}, {thick, "auto"}, {style, "solid"}, {color, "currentcolor"}} {
		if x[0] != x[1] {
			p = append(p, x[0])
		}
	}
	if p == nil {
		return "none"
	}
	return strings.Join(p, " ")
}

// whiteSpaceText is a white-space from its parts: the name they have
// together, if there is one.
func whiteSpaceText(collapse string, wraps bool) string {
	switch {
	case collapse == "collapse" && wraps:
		return "normal"
	case collapse == "collapse":
		return "nowrap"
	case collapse == "preserve" && !wraps:
		return "pre"
	case collapse == "preserve":
		return "pre-wrap"
	case collapse == "preserve-breaks" && wraps:
		return "pre-line"
	case wraps:
		return collapse
	}
	return collapse + " nowrap"
}

func textWrapText(mode, sty string) string {
	switch {
	case sty == "auto":
		return mode
	case mode == "wrap":
		return sty
	}
	return mode + " " + sty
}

func init() {
	keyword := func(name string, f func([]css.Token) (string, bool)) { canonical[name] = f }
	keyword("text-decoration-line", decorationLine)
	keyword("text-underline-position", underlineWhere)
	keyword("flex-wrap", wrapWords)
	canonical["text-indent"] = func(v []css.Token) (string, bool) {
		l, hanging, each, ok := indentOf(v)
		if !ok || !hanging && !each {
			return "", false
		}
		n := normalizer{zero: true}
		n.tokens(l)
		return indentText(strings.TrimSpace(n.sb.String()), hanging, each), true
	}
	canonical["initial-letter"] = func(v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) != 2 || kw(ws[0]) != "drop" && kw(ws[0]) != "raise" {
			return "", false
		}
		return serial(ws[1]) + " " + kw(ws[0]), true
	}
	canonical["text-box-edge"] = func(v []css.Token) (string, bool) { return textBoxEdge(words(v)) }
	canonical["ruby-overhang"] = func(v []css.Token) (string, bool) { return "spaces", kw(v) == "none" }
	canonical["text-justify"] = func(v []css.Token) (string, bool) { return "inter-character", kw(v) == "distribute" }

	// Shorthands, written from their parts.
	for _, name := range []string{"text-decoration", "white-space", "text-wrap", "text-box"} {
		canonical[name] = func(v []css.Token) (string, bool) {
			ls := expand(name, v, "ltr")
			if ls == nil {
				return "", false
			}
			return ShorthandValue(name, "ltr", func(l string) string {
				for _, x := range ls {
					if x.name == l {
						return Normalize(l, x.value)
					}
				}
				return ""
			})
		}
	}

	saidProp("text-size-adjust", "auto", true, func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k { // (for phones: it changes nothing here)
		case "auto":
			return k, true
		case "none":
			return "100%", true
		}
		l, ok := c.u.parseLength(v, allowPct)
		if !ok || !l.HasPct() {
			return "", false
		}
		return l.String(), true
	})
	reg("text-decoration-inset", false, "0px", func(c *computer, v []css.Token) bool {
		d := &c.s.TextDecoration
		if kw(v) == "auto" {
			d.InsetAuto, d.Inset = true, [2]Length{Px(0.5), Px(0.5)}
			return true
		}
		ws := words(v)
		if len(ws) < 1 || len(ws) > 2 {
			return false
		}
		a, ok := c.u.parseLength(ws[0], allowPct|allowNeg)
		b, ok2 := c.u.parseLength(ws[len(ws)-1], allowPct|allowNeg)
		if !ok || !ok2 {
			return false
		}
		d.InsetAuto, d.Inset = false, [2]Length{a, b}
		return true
	}, func(d, s *Style) {
		d.TextDecoration.InsetAuto, d.TextDecoration.Inset = s.TextDecoration.InsetAuto, s.TextDecoration.Inset
	})
	canonical["text-decoration-inset"] = func(v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) != 2 {
			return "", false
		}
		a, b := Normalize("text-indent", ws[0]), Normalize("text-indent", ws[1])
		if a == b {
			return a, true
		}
		return a + " " + b, true
	}

	saidProp("text-justify", "auto", true, func(c *computer, v []css.Token) (string, bool) {
		switch k := kw(v); k {
		case "auto", "none", "inter-word", "inter-character":
			return k, true
		case "distribute":
			return "inter-character", true
		}
		return "", false
	})
	saidProp("hyphenate-limit-chars", "auto", true, func(c *computer, v []css.Token) (string, bool) {
		ws := words(v)
		if len(ws) < 1 || len(ws) > 3 {
			return "", false
		}
		var out []string
		for _, w := range ws {
			if kw(w) == "auto" {
				out = append(out, "auto")
				continue
			}
			n, ok := c.u.parseInteger(w)
			if !ok || n < 1 {
				return "", false
			}
			out = append(out, strconv.Itoa(n))
		}
		for len(out) > 1 && out[len(out)-1] == "auto" {
			out = out[:len(out)-1]
		}
		return strings.Join(out, " "), true
	})
}

// wrapWords is a flex-wrap: nowrap, or which way the lines go and whether
// they're balanced, in any order.
func wrapWords(v []css.Token) (string, bool) {
	way, balance := "", false
	for _, w := range words(v) {
		switch k := kw(w); {
		case k == "nowrap" && len(words(v)) == 1:
			return k, true
		case (k == "wrap" || k == "wrap-reverse") && way == "":
			way = k
		case k == "balance" && !balance:
			balance = true
		default:
			return "", false
		}
	}
	switch {
	case !balance:
		return way, way != ""
	case way == "wrap-reverse":
		return "wrap-reverse balance", true
	}
	return "balance", true
}
