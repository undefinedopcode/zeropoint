package style

import (
	"fmt"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Quirks mode's values: lengths without a unit, and colours without their
// #, for the properties that had them (the quirks standard's lists, and
// mask-position, as Chrome has it). They're read as if written in full.

var quirkLengths = map[string]bool{
	"background-position": true, "mask-position": true, "-webkit-mask-position": true,
	"border-spacing": true, "border-width": true,
	"border-top-width": true, "border-right-width": true, "border-bottom-width": true, "border-left-width": true,
	"top": true, "right": true, "bottom": true, "left": true, "clip": true,
	"width": true, "height": true, "min-width": true, "min-height": true, "max-width": true, "max-height": true,
	"margin": true, "margin-top": true, "margin-right": true, "margin-bottom": true, "margin-left": true,
	"padding": true, "padding-top": true, "padding-right": true, "padding-bottom": true, "padding-left": true,
	"font-size": true, "letter-spacing": true, "word-spacing": true, "text-indent": true, "vertical-align": true,
}

var quirkColors = map[string]bool{
	"color": true, "background-color": true, "border-color": true,
	"border-top-color": true, "border-right-color": true, "border-bottom-color": true, "border-left-color": true,
}

// quirked is ts, a value of property name in a page in quirks mode, as it's
// written in full.
func quirked(name string, ts []css.Token) []css.Token {
	lengths := quirkLengths[name]
	if !lengths && !quirkColors[name] {
		return ts
	}
	out, own, depth := ts, false, 0
	put := func(i int, t css.Token) {
		if !own {
			out, own = append([]css.Token(nil), ts...), true
		}
		out[i] = t
	}
	for i, t := range ts {
		switch t.Kind {
		case css.Function, css.LParen:
			if depth++; name == "clip" && depth == 1 && strings.EqualFold(t.Value, "rect") {
				depth = 0
			}
			continue
		case css.RParen:
			depth = max(0, depth-1)
			continue
		}
		if depth > 0 {
			continue
		}
		if lengths {
			if t.Kind == css.Number {
				put(i, css.Token{Kind: css.Dimension, Num: t.Num, Int: t.Int, Sign: t.Sign, Unit: "px"})
			}
			continue
		}
		if h := bareHex(t); h != "" {
			put(i, css.Token{Kind: css.Hash, Value: h})
		}
	}
	return out
}

// bareHex is t as a colour's three or six digits, if it can be: a number
// with fewer than six has zeros before it.
func bareHex(t css.Token) string {
	h := ""
	switch {
	case t.Kind == css.Ident:
		h = t.Value
	case t.Kind == css.Number && t.Int && t.Num >= 0 && !math.Signbit(t.Num):
		h = fmt.Sprintf("%06d", int64(t.Num))
	case t.Kind == css.Dimension && t.Int && t.Num >= 0 && !math.Signbit(t.Num):
		h = fmt.Sprintf("%d%s", int64(t.Num), t.Unit)
		if len(h) < 6 {
			h = strings.Repeat("0", 6-len(h)) + h
		}
	}
	if (len(h) == 3 || len(h) == 6) && allHex(h) {
		return h
	}
	return ""
}

func allHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i] | 0x20; !('0' <= s[i] && s[i] <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// bodyInherit is the colour quirks.css gives tables: the <body>'s, whatever
// they're in.
const bodyInherit = "-internal-quirk-inherit"

// bodyColor is what bodyInherit is in n's document.
func (st *Styler) bodyColor(n *dom.Node) *Color {
	c := &st.initial.Color
	if d := n.Doc(); d != nil {
		if body := d.Body(); body != nil { // (a script may have taken it out)
			if b := Of(body); b != nil {
				c = &b.Color
			}
		}
	}
	return c
}
