// Package wordseg finds the words in text as Chrome does: UAX #29's, with the
// changes ICU's rules make to them.
package wordseg

import (
	"unicode"

	"github.com/go-text/typesetting/segmenter"
)

// Seg is a piece of text: runes From to To, a word or what's between words
// (a run of spaces, or a character).
type Seg struct {
	From, To int
	Word     bool
}

// Split is all of rs in words and what's between them.
func Split(rs []rune) []Seg {
	var out []Seg
	add := func(i int, word bool) {
		if n := len(out); n > 0 {
			out[n-1].To = i
		}
		out = append(out, Seg{i, len(rs), word})
	}
	// on says the character at i is still the word before's
	on := func(i int) bool { return len(out) > 0 && out[len(out)-1].Word && i > 0 && goesOn(rs, i) }
	gaps := func(from, to int) {
		for i := from; i < to; {
			j := i + 1
			switch {
			case unicode.IsLetter(rs[i]): // (what's written without spaces)
				if !on(i) {
					add(i, true)
				}
				for j < to && (unicode.Is(unicode.M, rs[j]) || goesOn(rs, j)) {
					j++
				}
				i = j
				continue
			case unicode.IsSpace(rs[i]):
				for j < to && unicode.IsSpace(rs[j]) {
					j++
				}
			default:
				for j < to && isExtend(rs[j]) {
					j++
				}
			}
			add(i, false)
			i = j
		}
	}
	var seg segmenter.Segmenter
	seg.Init(rs)
	at := 0
	it := seg.WordIterator()
	for it.Next() {
		w := it.Word()
		gaps(at, w.Offset)
		at = w.Offset + len(w.Text)
		for i := w.Offset; i < at; i++ {
			switch {
			case i > w.Offset && splits(rs[:at], i):
				add(i, false)
				if i++; i < at {
					add(i, true)
				}
			case i == w.Offset && !on(i) || i > w.Offset && ends(rs[i-1], rs[i]):
				add(i, true)
			}
		}
	}
	gaps(at, len(rs))
	return out
}

// At is the piece the character at i is in.
func At(rs []rune, i int) Seg {
	for _, s := range Split(rs) {
		if i < s.To {
			return s
		}
	}
	return Seg{len(rs), len(rs), false}
}

// Stops are where the caret stops, moving by words: the pieces but spaces,
// with punctuation written together as one.
func Stops(rs []rune) []Seg {
	var out []Seg
	for _, s := range Split(rs) {
		switch n := len(out); {
		case !s.Word && unicode.IsSpace(rs[s.From]):
		case !s.Word && n > 0 && !out[n-1].Word && out[n-1].To == s.From:
			out[n-1].To = s.To
		default:
			out = append(out, s)
		}
	}
	return out
}

// Right is where the caret goes from i to the end of a word, and Left back
// to the start of one; a line's end is a stop too.
func Right(rs []rune, i int) int {
	if i >= len(rs) {
		return len(rs)
	}
	if rs[i] == '\n' {
		return i + 1
	}
	to := i
	for to < len(rs) && rs[to] != '\n' {
		to++
	}
	from := i
	for from > 0 && rs[from-1] != '\n' {
		from--
	}
	for _, s := range Stops(rs[from:to]) {
		if from+s.To > i {
			return from + s.To
		}
	}
	return to
}

func Left(rs []rune, i int) int {
	if i <= 0 {
		return 0
	}
	if rs[i-1] == '\n' {
		return i - 1
	}
	from, to := i, i
	for from > 0 && rs[from-1] != '\n' {
		from--
	}
	for to < len(rs) && rs[to] != '\n' {
		to++
	}
	at := from
	for _, s := range Stops(rs[from:to]) {
		if from+s.From < i {
			at = from + s.From
		}
	}
	return at
}

// splits says the character at i is between words in Chrome's rules
// where UAX #29 has it in one: a full stop or colon, but in numbers.
func splits(rs []rune, i int) bool {
	switch rs[i] {
	case '.', ':', '\u2024', '\ufe52', '\uff0e':
		return i+1 >= len(rs) || !unicode.IsDigit(rs[i-1]) || !unicode.IsDigit(rs[i+1])
	}
	return false
}

// ends says a word ends between a and b though they're both letters:
// Korean by another script.
func ends(a, b rune) bool {
	h := unicode.Is(unicode.Hangul, a)
	return h != unicode.Is(unicode.Hangul, b) && unicode.IsLetter(a) && unicode.IsLetter(b)
}

// goesOn says the word at i goes on from the one before. Chrome looks
// words up for what's written without spaces; we have the script to go by:
// Thai, Lao, Khmer and Burmese run on, as do hiragana, and Han characters
// where there's kana by them (Japanese).
func goesOn(rs []rune, i int) bool {
	a, b := rs[i-1], rs[i]
	for j := i - 1; j > 0 && unicode.Is(unicode.M, a); j-- {
		a = rs[j-1]
	}
	if unicode.In(b, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) {
		return unicode.In(a, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
	}
	if unicode.Is(unicode.Hiragana, b) {
		return unicode.Is(unicode.Hiragana, a)
	}
	if !unicode.Is(unicode.Han, b) || !unicode.Is(unicode.Han, a) {
		return false
	}
	for j := i; j < len(rs) && unicode.In(rs[j], unicode.Han, unicode.Hiragana, unicode.Katakana); j++ {
		if !unicode.Is(unicode.Han, rs[j]) {
			return true
		}
	}
	for j := i - 1; j >= 0 && unicode.In(rs[j], unicode.Han, unicode.Hiragana, unicode.Katakana); j-- {
		if !unicode.Is(unicode.Han, rs[j]) {
			return true
		}
	}
	return false
}

// isExtend is a rune that joins what's before it (combining marks, zero
// width joiners, variation selectors, skin tones).
func isExtend(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me) || r == 0x200d || (r >= 0xfe00 && r <= 0xfe0f) || (r >= 0x1f3fb && r <= 0x1f3ff)
}
