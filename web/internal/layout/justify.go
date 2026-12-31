package layout

import "unicode"

// Justified lines (text-align: justify): where what's left of a line is
// shared out, by text-justify. Between words, and on both sides of
// ideographs and kana, which have no words between spaces; anywhere
// between characters if inter-character.

// firstRune is the first rune on a line, or after it if there's none.
func (it *ifc) firstRune(lr lineRange) int {
	for u := lr.from; u < lr.to; u++ {
		if it.units[u].kind == uRune {
			return int(it.units[u].r)
		}
	}
	return 0
}

// justify counts the gaps after each of a line's runes, from its first,
// and all of them (hung: its units that take no room).
func (it *ifc) justify(lr lineRange, hung map[int]bool) (gaps []uint8, all int) {
	how := it.root.Style.SaidValue("text-justify")
	if how == "none" {
		return nil, 0
	}
	first, last := it.firstRune(lr), -1
	after := true // there's a gap before what's next already, or it's the line's start
	for u := lr.from; u < lr.to; u++ {
		un := it.units[u]
		if un.kind != uRune || hung[u] {
			continue
		}
		r := int(un.r)
		for len(gaps) <= r-first {
			gaps = append(gaps, 0)
		}
		in := &it.items[un.it]
		if in.kind != itText || it.inCol(r) {
			after, last = false, -1
			continue
		}
		c := it.runes[r]
		switch {
		case c == ' ' || c == '\u00a0':
			gaps[r-first]++
			after = true
		case unicode.Is(unicode.M, c):
			if last >= 0 { // (the gap's after it)
				gaps[r-first], gaps[last-first] = gaps[last-first], 0
			}
		case how == "inter-character":
			gaps[r-first]++
			after = true
		case how != "inter-word" && ideograph(c):
			if !after && last >= 0 {
				gaps[last-first]++
			}
			gaps[r-first]++
			after = true
		default:
			after = false
		}
		last = r
	}
	if last >= 0 && after && gaps[last-first] > 0 { // (nothing's after it)
		gaps[last-first]--
	}
	for _, g := range gaps {
		all += int(g)
	}
	return gaps, all
}

// ideograph says whether r is a character of Chinese or Japanese text, or
// its punctuation.
func ideograph(r rune) bool {
	return noInk(r) && !unicode.Is(unicode.Hangul, r)
}

// meets says whether an ideograph and a letter or number of another script
// are either side of the end of rune i (text-autospace).
func (it *ifc) meets(i int) bool {
	if it.whole != nil {
		it = it.whole
	}
	j := i + 1
	for j < len(it.runes) && unicode.Is(unicode.M, it.runes[j]) {
		j++
	}
	if j >= len(it.runes) || unicode.Is(unicode.M, it.runes[i]) {
		return false
	}
	// (not beside one that's many combined, or stands in a vertical line)
	a, b := it.runes[i], it.runes[j]
	for _, k := range [2]int{i, j} {
		if in := &it.items[it.ritem[k]]; in.whole || in.s != nil && in.s.Standing == "upright" && western(it.runes[k]) {
			return false
		}
	}
	return han(a) && western(b) || western(a) && han(b)
}

func han(r rune) bool {
	return ideograph(r) && (unicode.IsLetter(r) || unicode.Is(unicode.Nl, r)) && !(r >= 0xff00 && r <= 0xff5e)
}

func western(r rune) bool {
	return !noInk(r) && (unicode.IsLetter(r) || unicode.IsNumber(r))
}
