package fontscan

func newRuneSet(runes ...rune) RuneSet {
	var rs RuneSet
	for _, r := range runes {
		rs.Add(r)
	}
	return rs
}
