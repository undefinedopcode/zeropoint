package text

// BackspaceRunes is how many of the runes of a grapheme cluster Backspace
// takes, before its end: as in Chrome, all of an emoji, a flag, a keycap or
// a line's end, and otherwise only the last character, so that a wrong
// accent, vowel sign or tone mark can be typed again.
func BackspaceRunes(cluster []rune) int {
	n := len(cluster)
	if n < 2 {
		return n
	}
	last := cluster[n-1]
	switch {
	case cluster[0] == '\r' && last == '\n',
		last == 0x20e3,                     // keycap
		last >= 0x1f3fb && last <= 0x1f3ff, // skin
		last >= 0x1f1e6 && last <= 0x1f1ff, // flags
		last >= 0xe0020 && last <= 0xe007f: // flags by tags
		return n
	case variation(last):
		// (with what it's a form of, and what that's joined to)
		if n > 2 && hasJoiner(cluster) {
			return n
		}
		return 2
	case hasJoiner(cluster) && last >= 0x2190: // (several joined; not a script's letters)
		return n
	}
	return 1
}

func variation(r rune) bool {
	return r >= 0xfe00 && r <= 0xfe0f || r >= 0xe0100 && r <= 0xe01ef
}

func hasJoiner(rs []rune) bool {
	for _, r := range rs {
		if r == 0x200d {
			return true
		}
	}
	return false
}
