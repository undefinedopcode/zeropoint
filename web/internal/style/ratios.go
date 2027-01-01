package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// aspectParts reads an aspect-ratio: auto, and the ratio's one or two
// numbers, as written.
func aspectParts(v []css.Token) (auto bool, parts [][]css.Token, ok bool) {
	slash, open := false, false // (open: the ratio's just been read, and may go on)
	for i := 0; i < len(v); {
		t, end := v[i], i+1
		switch {
		case t.Kind == css.Whitespace:
			i++
			continue
		case t.IsIdent("auto") && !auto && !(slash && len(parts) < 2):
			auto, open = true, false
		case t.Is('/') && open && len(parts) == 1:
			slash = true
		case t.Kind == css.Function && isMath(strings.ToLower(t.Value)):
			_, end = css.Block(v, i)
			fallthrough
		case t.Kind == css.Number:
			if len(parts) > 0 && !(slash && open && len(parts) == 1) {
				return false, nil, false
			}
			parts, open = append(parts, v[i:end]), true
		default:
			return false, nil, false
		}
		i = end
	}
	return auto, parts, (auto || len(parts) > 0) && !(slash && len(parts) < 2)
}

// scales is scale's value with its percentages as numbers, and without
// what goes without saying.
func scales(v []css.Token) []css.Token {
	ws := words(v)
	for i, w := range ws {
		if len(w) == 1 && w[0].Kind == css.Percentage {
			ws[i] = []css.Token{{Kind: css.Number, Num: w[0].Num / 100}}
		}
	}
	if len(ws) == 3 && css.Serialize(ws[2]) == "1" {
		ws = ws[:2]
	}
	if len(ws) == 2 && css.Serialize(ws[0]) == css.Serialize(ws[1]) {
		ws = ws[:1]
	}
	return join(ws)
}

// plainTracks is a track list with its lengths worked out. (Zoomed,
// they're left: they're worked out again to be laid out.)
func (c *computer) plainTracks(v []css.Token) []css.Token {
	zoomed := c.u.z(1) != 1
	var out []css.Token
	for i := 0; i < len(v); {
		t, end := v[i], i+1
		calc := t.Kind == css.Function && isMath(strings.ToLower(t.Value))
		if calc {
			_, end = css.Block(v, i)
		}
		if calc && len(out) > 0 && out[len(out)-1].Kind == css.Function && strings.EqualFold(out[len(out)-1].Value, "repeat") {
			if n, ok := c.u.integerFrom(v[i:end], 1); ok {
				out = append(out, numToks(float64(n), "")...)
				i = end
				continue
			}
		}
		if !zoomed && (calc || t.Kind == css.Dimension && !strings.EqualFold(t.Unit, "fr")) {
			if l, ok := c.u.parseLength(v[i:end], allowPct); ok && l.Kind == Fixed && l.expr == nil {
				out = append(out, css.Tokenize(l.String())...)
				i = end
				continue
			}
		}
		out = append(out, v[i:end]...)
		i = end
	}
	return out
}

func init() {
	canonical["scale"] = func(v []css.Token) (string, bool) {
		if kw(v) != "" {
			return "", false
		}
		n := normalizer{}
		n.tokens(scales(v))
		return strings.TrimSpace(n.sb.String()), true
	}
	canonical["aspect-ratio"] = func(v []css.Token) (string, bool) {
		auto, parts, ok := aspectParts(v)
		if !ok || len(parts) == 0 {
			return "auto", ok
		}
		text := func(p []css.Token) string {
			n := normalizer{}
			n.tokens(p)
			return strings.TrimSpace(n.sb.String())
		}
		out := text(parts[0]) + " / "
		if len(parts) > 1 {
			out += text(parts[1])
		} else {
			out += "1"
		}
		if auto {
			out = "auto " + out
		}
		return out, true
	}
	saidProp("speak", "normal", true, oneOf("none", "normal", "spell-out", "digits", "literal-punctuation", "no-punctuation"))
	saidProp("page", "auto", false, func(_ *computer, v []css.Token) (string, bool) {
		v = css.TrimWS(v)
		if len(v) != 1 || v[0].Kind != css.Ident || isWide(strings.ToLower(v[0].Value)) || v[0].IsIdent("default") {
			return "", false
		}
		if v[0].IsIdent("auto") {
			return "auto", true
		}
		return css.Serialize(v), true
	})
	caseKept["page"] = true
}
