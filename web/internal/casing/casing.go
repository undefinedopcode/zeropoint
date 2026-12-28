// Package casing changes text's case as text-transform does: by Unicode's
// full mappings (ß is SS in capitals), and the rules some languages have
// of their own, keeping where each character came from.
package casing

import (
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// Marks are characters that aren't part of the text (places noted in it):
// nothing goes by them.
const Marks = "\x01\x02"

// full are the characters whose capital, or capital at a word's start, is
// more than one.
var full = sync.OnceValue(func() (m struct{ upper, title map[rune][]rune }) {
	m.upper, m.title = map[rune][]rune{}, map[rune][]rune{}
	up, title := cases.Upper(language.Und), cases.Title(language.Und, cases.NoLower)
	for _, r := range [][2]rune{{0xdf, 0xdf}, {0x149, 0x149}, {0x1f0, 0x1f0}, {0x390, 0x390}, {0x3b0, 0x3b0}, {0x587, 0x587},
		{0x1e96, 0x1e9a}, {0x1f50, 0x1ffc}, {0xfb00, 0xfb17}} {
		for c := r[0]; c <= r[1]; c++ {
			if u := []rune(up.String(string(c))); len(u) > 1 {
				m.upper[c] = u
			}
			if t := []rune(title.String(string(c))); len(t) > 1 {
				m.title[c] = t
			}
		}
	}
	return m
})

// Transform is rs, text of language lang ("" if that isn't known), with
// its case changed as text-transform: how does (uppercase, lowercase,
// capitalize), and which of rs each character is of. before is the
// character before rs, for a word that goes on (0 or a space if none).
func Transform(rs []rune, how, lang string, before rune) (out []rune, from []int) {
	lang = strings.ToLower(lang)
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	t := &text{rs: rs, out: make([]rune, 0, len(rs)), from: make([]int, 0, len(rs))}
	switch how {
	case "uppercase":
		if lang == "el" {
			t.greek()
			break
		}
		for i, r := range rs {
			t.put(i, t.upper(i, r, lang)...)
		}
	case "lowercase":
		for i, r := range rs {
			t.put(i, t.lower(i, r, lang)...)
		}
	case "capitalize":
		t.capitalize(lang, before)
	default:
		for i, r := range rs {
			t.put(i, r)
		}
	}
	return t.out, t.from
}

type text struct {
	rs, out []rune
	from    []int
	one     [1]rune
}

func (t *text) put(i int, rs ...rune) {
	for _, r := range rs {
		t.out, t.from = append(t.out, r), append(t.from, i)
	}
}

func (t *text) just(r rune) []rune {
	t.one[0] = r
	return t.one[:]
}

const dotAbove = 0x307

func (t *text) upper(i int, r rune, lang string) []rune {
	switch {
	case r < 0x80 && r != 'i':
		return t.just(unicode.ToUpper(r))
	case r == 'i' && (lang == "tr" || lang == "az"):
		return t.just('İ')
	case r == dotAbove && lang == "lt" && t.dotted(i):
		return nil
	}
	if u := full().upper[r]; u != nil {
		return u
	}
	return t.just(unicode.ToUpper(r))
}

// dotted says whether what's before i, past marks not above it, is a letter
// with a dot of its own.
func (t *text) dotted(i int) bool {
	for i--; i >= 0; i-- {
		switch c := above(t.rs[i]); {
		case c == 230:
			return false
		case c == 0:
			return unicode.Is(unicode.Soft_Dotted, t.rs[i])
		}
	}
	return false
}

// above is r's combining class: 230 for a mark above what it's on.
func above(r rune) uint8 {
	if r < 0x300 {
		return 0
	}
	return norm.NFD.PropertiesString(string(r)).CCC()
}

// followed says whether there's a mark above on the character at i (just a
// dot, if dot).
func (t *text) followed(i int, dot bool) bool {
	for _, r := range t.rs[i+1:] {
		switch c := above(r); {
		case dot && r == dotAbove:
			return true
		case c == 230:
			return !dot
		case c == 0:
			return false
		}
	}
	return false
}

func (t *text) lower(i int, r rune, lang string) []rune {
	turkic := lang == "tr" || lang == "az"
	switch r {
	case 'Σ':
		if t.cased(i, -1) && !t.cased(i, 1) {
			return t.just('ς')
		}
	case 'İ':
		if turkic {
			return t.just('i')
		}
		return []rune{'i', dotAbove}
	case dotAbove:
		if turkic && i > 0 && t.rs[i-1] == 'I' {
			return nil
		}
	case 'I':
		if turkic && !t.followed(i, true) {
			return t.just('ı')
		}
	}
	if lang == "lt" {
		switch r {
		case 'Ì':
			return []rune{'i', dotAbove, 0x300}
		case 'Í':
			return []rune{'i', dotAbove, 0x301}
		case 'Ĩ':
			return []rune{'i', dotAbove, 0x303}
		case 'I', 'J', 'Į':
			if t.followed(i, false) {
				return []rune{unicode.ToLower(r), dotAbove}
			}
		}
	}
	return t.just(unicode.ToLower(r))
}

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) || unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

// passed says whether r is passed over looking for a letter with a case.
func passed(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) || strings.ContainsRune("'.:·\u055f\u05f4\u2018\u2019\u2024\u2027"+Marks, r)
}

// cased says whether the first letter before (way -1) or after i has a
// case.
func (t *text) cased(i, way int) bool {
	for i += way; i >= 0 && i < len(t.rs); i += way {
		if r := t.rs[i]; !passed(r) {
			return isCased(r)
		}
	}
	return false
}

// greek puts Greek in capitals: they have no accents, but a word that's
// just ή keeps its; and where an accent kept two vowels apart a dialytika
// does.
func (t *text) greek() {
	after := false // an accented vowel
	for i := 0; i < len(t.rs); {
		r := t.rs[i]
		if r < 0x370 || r > 0x3ff && r < 0x1f00 || r > 0x1fff {
			if after = after && strings.ContainsRune(Marks, r); above(r) == 0 || len(t.out) == 0 {
				t.put(i, t.upper(i, r, "el")...)
			} else {
				t.put(i, r)
			}
			i++
			continue
		}
		var accent, parted bool
		iotas := 0
		mark := func(m rune) bool {
			switch m {
			case 0x300, 0x301, 0x303, 0x311, 0x342:
				accent = true
			case 0x308:
				parted = true
			case 0x344:
				accent, parted = true, true
			case 0x345:
				iotas++
			case 0x304, 0x306, 0x313, 0x314, 0x343:
			default:
				return false
			}
			return true
		}
		ds := []rune(norm.NFD.String(string(r)))
		base := ds[0]
		for _, m := range ds[1:] {
			mark(m)
		}
		if above(base) != 0 || !unicode.IsLetter(base) {
			t.put(i, r)
			after = false
			i++
			continue
		}
		next := i + 1
		for next < len(t.rs) && mark(t.rs[next]) {
			next++
		}
		up := unicode.ToUpper(base)
		vowel := strings.ContainsRune("ΑΕΗΙΟΥΩ", up)
		if after && (up == 'Ι' || up == 'Υ') {
			parted = true
		}
		switch {
		case up == 'Η' && accent && iotas == 0 && !t.cased(i, -1) && !t.cased(next-1, 1):
			up = 'Ή'
		case parted && up == 'Ι':
			up, parted = 'Ϊ', false
		case parted && up == 'Υ':
			up, parted = 'Ϋ', false
		}
		t.put(i, up)
		if parted {
			t.put(i, 0x308)
		}
		for ; iotas > 0; iotas-- {
			t.put(i, 'Ι')
		}
		after = vowel && accent
		i = next
	}
}

// inWord says whether r is a letter of a word that spaces or punctuation
// end (not one of Chinese, Japanese or Korean), or a digit.
func inWord(r rune) bool {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
		return false
	}
	return unicode.In(r, unicode.L, unicode.Nl, unicode.Nd) || r >= 0x24b6 && r <= 0x24e9
}

// joins says whether r, in a word, neither ends it nor is of it.
func joins(r rune) bool {
	return r != '\u200b' && (unicode.In(r, unicode.M, unicode.Cf) || strings.ContainsRune(Marks, r))
}

func (t *text) capitalize(lang string, before rune) {
	in := inWord(before)
	for i := 0; i < len(t.rs); i++ {
		r := t.rs[i]
		switch {
		case joins(r):
			t.put(i, r)
			continue
		case r == '_', r == '\'', r == '’', r == '·':
			t.put(i, r)
			if r != '_' { // (don't: but not at a word's end)
				in = in && i+1 < len(t.rs) && inWord(t.rs[i+1])
			}
			continue
		case !inWord(r):
			in = false
			t.put(i, r)
			continue
		case in:
			t.put(i, r)
			continue
		}
		in = true
		switch lead := unicode.ToLower(r); {
		case lead == 'i' && (lang == "tr" || lang == "az") && r == 'i':
			t.put(i, 'İ')
		case lang == "nl" && (lead == 'i' || lead == 'í'):
			t.put(i, unicode.ToUpper(r))
			// (ij is one letter, its accents on both)
			acute, k := lead == 'í', i+1
			if k < len(t.rs) && t.rs[k] == 0x301 && !acute {
				acute, k = true, k+1
			}
			if k < len(t.rs) && (t.rs[k] == 'j' || t.rs[k] == 'J') && (!acute || k+1 < len(t.rs) && t.rs[k+1] == 0x301) {
				if k > i+1 {
					t.put(i+1, 0x301)
				}
				t.put(k, 'J')
				i = k
			}
		case full().title[r] != nil:
			t.put(i, full().title[r]...)
		default:
			t.put(i, unicode.ToTitle(r))
		}
	}
}

// Last is the last character of rs, for Transform's before (or before
// itself, if there's none).
func Last(rs []rune, before rune) rune {
	for i := len(rs) - 1; i >= 0; i-- {
		if !joins(rs[i]) {
			return rs[i]
		}
	}
	return before
}

// Math is the italic a letter alone has in mathematics (text-transform:
// math-auto), or r.
func Math(r rune) rune {
	switch {
	case r == 'h':
		return 0x210e
	case r >= 'A' && r <= 'Z':
		return r - 'A' + 0x1d434
	case r >= 'a' && r <= 'z':
		return r - 'a' + 0x1d44e
	case r == 'ı':
		return 0x1d6a4
	case r == 'ȷ':
		return 0x1d6a5
	case r >= 'Α' && r <= 'Ω' && r != 0x3a2:
		return r - 'Α' + 0x1d6e2
	case r == 'ϴ':
		return 0x1d6f3
	case r == '∇':
		return 0x1d6fb
	case r >= 'α' && r <= 'ω':
		return r - 'α' + 0x1d6fc
	}
	if i := strings.IndexRune("∂ϵϑϰϕϱϖ", r); i >= 0 {
		return 0x1d715 + rune(len([]rune("∂ϵϑϰϕϱϖ"[:i])))
	}
	return r
}
