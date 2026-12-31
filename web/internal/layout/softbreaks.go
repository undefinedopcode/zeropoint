package layout

import (
	"slices"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/segmenter"
)

// Where lines may break, as Chrome has it: between ASCII characters by a
// table of its own; by UAX #14 where there's any other, with some of them
// taken for others as line-break and the language say (as ICU's rules for
// Chinese, Japanese and Korean do).

// asciiBreaks has, for each ASCII character, those a line may break before
// after it.
var asciiBreaks = func() (t [128][2]uint64) {
	const word = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	set := func(after, before string) {
		for _, a := range after {
			for _, b := range before {
				t[a][b>>6] |= 1 << (b & 63)
			}
		}
	}
	set("!\"#%&)*+,.:;=>\\]|}~", "(<[{")
	set("-", word+"\"#%&'(*+-<=>@[\\^_`{|~")
	set("?", word+"#$%&(*+-<=>@[\\^_`{|~")
	return
}()

// asciiBreak says whether a line may break between ASCII characters a and
// b, neither a space, with was before them (a number's minus sign stays
// with it, but not a hyphen).
func asciiBreak(was, a, b rune) bool {
	if a == '-' && b >= '0' && b <= '9' && !(was >= '0' && was <= '9' || was >= 'a' && was <= 'z' || was >= 'A' && was <= 'Z') {
		return false
	}
	return asciiBreaks[a][b>>6]&(1<<(b&63)) != 0
}

const (
	smallKana = "ぁぃぅぇぉっゃゅょゎゕゖァィゥェォッャュョヮヵヶーㇰㇱㇲㇳㇴㇵㇶㇷㇸㇹㇺㇻㇼㇽㇾㇿｧｨｩｪｫｬｭｮｯｰ"
	repeated  = "々〻ゝゞヽヾ"
	waves     = "〜゠"
	// Symbols and marks that lines break around in Chinese, Japanese and
	// Korean, with line-break: loose.
	// Those in units don't part from letters by them, nor do those in money
	// from a number before them.
	looseMarks = "‼⁇⁈⁉・！：；？･"
	money      = "€№﹩＄￡￥￦"
	units      = "¤±°‰′″‵℃℉﹪％￠"
	dashes     = "‐‒–"
	dots       = "․‥…⋯︙"
)

// standIn is the character r breaks lines as, in text with line-break lb
// in a language lang gives.
func standIn(r rune, lb string, lang func() string) rune {
	const ideograph = '一'
	in := func(s string) bool { return strings.ContainsRune(s, r) }
	cjk := func() string {
		l, _, _ := strings.Cut(lang(), "-")
		if l == "zh" || l == "ja" || l == "ko" {
			return l
		}
		return ""
	}
	switch {
	case r == '·':
		return 'a'
	case r == '﹑':
		return ideograph
	case in(smallKana):
		if lb != "strict" || cjk() == "ko" {
			return ideograph
		}
	case lb == "strict":
	case in(waves):
		if l := cjk(); l == "zh" || l != "" && lb != "auto" {
			return ideograph
		}
	case r == '“' || r == '”':
		if l := cjk(); l == "zh" || l != "" && lb != "auto" {
			if r == '“' {
				return '(' // (after letters, there's no break before it)
			}
			return '）'
		}
	case lb != "loose":
	case in(repeated), (in(looseMarks) || in(money)) && cjk() != "":
		return ideograph
	case in(units) && cjk() != "":
		return 'a'
	}
	return r
}

// broken is where lines may break in the text: before its runes.
func (it *ifc) broken() []bool {
	n := len(it.runes)
	out := make([]bool, n+1)
	rs := it.runes
	own, ascii := false, true
	for i, r := range it.runes {
		if r < 0x80 {
			ascii = ascii && (r >= ' ' && r < 0x7f || r == '\n' || r == '\t')
			continue
		}
		ascii = false
		if r < 0xb7 || r > 0xb7 && r < 0x2010 && r != 0xb0 {
			if r != 0xa4 && r != 0xb0 && r != 0xb1 {
				continue
			}
		}
		b := it.items[it.ritem[i]].box
		s := standIn(r, it.items[it.ritem[i]].s.SaidValue("line-break"), func() string { return langOf(b) })
		if s != r {
			if !own {
				rs, own = slices.Clone(rs), true
			}
			rs[i] = s
		}
	}
	if !ascii {
		var seg segmenter.Segmenter
		seg.Init(rs)
		for li := seg.LineIterator(); li.Next(); {
			ln := li.Line()
			if end := ln.Offset + len(ln.Text); end > 0 {
				out[end] = true
			}
		}
	}
	space := func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }
	for i := 1; i < n; i++ {
		a, b := it.runes[i-1], it.runes[i]
		switch {
		case a == '\n':
			out[i] = true
		case a == ' ' || a == '\t':
			// (a tab after a space is only parted from it by its box)
			out[i] = !space(b) || a == ' ' && b == '\t' && !it.items[it.ritem[i]].wrap
		case a < 0x80 && b < 0x80:
			was := ' '
			if i > 1 {
				was = it.runes[i-2]
			}
			out[i] = asciiBreak(was, a, b)
		case a < 0xa0 && b < 0xa0:
		default:
			it.looseBreak(out, rs, i)
		}
	}
	out[n] = false
	return out
}

// looseBreak corrects whether lines break before rune i, by what's either
// side of it; the text breaks as rs.
func (it *ifc) looseBreak(out []bool, rs []rune, i int) {
	a, b := it.runes[i-1], it.runes[i]
	is := func(r rune, set string) bool { return r >= 0xa4 && strings.ContainsRune(set, r) }
	// A dash that starts a word stays with it.
	if out[i] && is(a, dashes) && (i == 1 || out[i-1]) && unicode.IsLetter(b) && !wide(b) {
		out[i] = false
	}
	in := &it.items[it.ritem[i]]
	if in.s.SaidValue("line-break") != "loose" {
		return
	}
	digit := a >= '0' && a <= '9'
	switch {
	case is(a, dots) && is(b, dots):
		out[i] = true
	case is(b, dashes) && wide(rs[i-1]):
		switch l, _, _ := strings.Cut(langOf(in.box), "-"); l {
		case "zh", "ja", "ko":
			out[i] = true
		}
	case rs[i] == b: // (it's as in any text)
	case digit && is(b, money):
		out[i] = false
	case digit && is(b, units):
		out[i] = b > 0xff
	case is(a, units) && is(b, units):
		out[i] = true
	}
}

// wide says whether r is an ideograph, or one of the characters lines
// break around as they do those.
func wide(r rune) bool {
	return r >= 0x2e80 && r <= 0x9fff && (r > 0x303f || r < 0x3000) || r >= 0xf900 && r <= 0xfaff || r >= 0x20000 && r <= 0x3ffff
}
