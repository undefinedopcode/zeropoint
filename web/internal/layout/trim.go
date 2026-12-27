package layout

import (
	"sort"
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Chinese and Japanese punctuation's spacing (text-spacing-trim): a
// fullwidth mark is half empty, and next to another's empty half its own
// goes, as Blink has it.

// trims are an ifc's marks that can lose half their width.
type trims struct {
	kind []markKind // per rune
	cut  []bool     // it's lost beside its neighbour, wherever they are on a line
}

type markKind uint8

const (
	mkOther      markKind = iota
	mkOpen                // fullwidth, its left half empty
	mkClose               // fullwidth, its right half empty
	mkMiddle              // fullwidth, with room at both sides
	mkOpenNarrow          // others' brackets
	mkCloseNarrow
)

const (
	wideOpens  = "「『（〈《【〔〖〘〚［｛｟〝"
	wideCloses = "」』）〉》】〕〗〙〛］｝｠〞〟"
	wideDots   = "、。，．：；" // where in it their ink is depends on the font
	middles    = "・　"
)

// trimmable says whether r may be one of the marks.
func trimmable(r rune) bool {
	return r >= 0x2018 && r <= 0x201d || r >= 0x3000 && r <= 0x301f || r == '・' || r >= 0xff08 && r <= 0xff60
}

// markOfRune is what kind of mark rune i of text item in (its n'th) is.
func (l *Layout) markOfRune(in *item, r rune, i int) markKind {
	side := func() text.InkSide {
		if in.line == nil {
			return text.InkNone
		}
		gs := in.line.Glyphs
		k := sort.Search(len(gs), func(k int) bool { return gs[k].Cluster >= i })
		if k == len(gs) || gs[k].Cluster != i {
			return text.InkNone
		}
		return l.Text.Side(gs[k])
	}
	switch {
	case r < 0x80:
		switch r {
		case '(', '[', '{':
			return mkOpenNarrow
		case ')', ']', '}':
			return mkCloseNarrow
		}
	case r == '“' || r == '‘' || r == '”' || r == '’':
		open := r == '“' || r == '‘'
		switch wide := side() != text.InkNone; {
		case wide && open:
			return mkOpen
		case wide:
			return mkClose
		case open:
			return mkOpenNarrow
		}
		return mkCloseNarrow
	case strings.ContainsRune(middles, r):
		return mkMiddle
	case strings.ContainsRune(wideOpens, r):
		if side() != text.InkNone {
			return mkOpen
		}
	case strings.ContainsRune(wideCloses, r):
		if side() != text.InkNone {
			return mkClose
		}
	case strings.ContainsRune(wideDots, r):
		switch side() {
		case text.InkLeft:
			return mkClose
		case text.InkMiddle:
			return mkMiddle
		}
	case unicode.Is(unicode.Ps, r):
		return mkOpenNarrow
	case unicode.Is(unicode.Pe, r):
		return mkCloseNarrow
	}
	return mkOther
}

// spacesMarks says whether text of style s has its marks' spacing trimmed:
// not if that's said, or its font features set their widths.
func spacesMarks(s *style.Style) bool {
	if s.SaidValue("text-spacing-trim") == "space-all" {
		return false
	}
	f := s.Font.OpenTypeFeatures()
	for _, t := range []string{"halt", "palt", "vhal", "vpal", "pwid", "hwid", "twid", "qwid", "chws", "vchw"} {
		if strings.Contains(f, t) && !strings.Contains(f, t+" 0") {
			return false
		}
	}
	return true
}

// trimMarks finds it's marks, and takes half of those beside others.
func (l *Layout) trimMarks(it *ifc) {
	found := false
	for _, r := range it.runes {
		if r >= 0x2018 && trimmable(r) {
			found = true
			break
		}
	}
	if !found {
		return
	}
	t := &trims{kind: make([]markKind, len(it.runes)), cut: make([]bool, len(it.runes))}
	last := -1 // the rune before, on the line
	on := map[*style.Style]bool{}
	for _, un := range it.units {
		if un.kind == uBreak {
			last = -1
		}
		if un.kind != uRune {
			continue
		}
		r, in := int(un.r), &it.items[un.it]
		before := last
		last = r
		if in.kind != itText || in.rtl {
			continue
		}
		ok, known := on[in.s]
		if !known {
			ok = spacesMarks(in.s)
			on[in.s] = ok
		}
		if !ok {
			continue
		}
		k := l.markOfRune(in, it.runes[r], r-in.from)
		t.kind[r] = k
		if before < 0 {
			continue
		}
		switch was := t.kind[before]; {
		case k == mkOpen && (was == mkOpen || was == mkMiddle || was == mkClose || was == mkOpenNarrow):
			t.cut[r] = true
			in.adv[r-in.from] -= in.s.Font.Size / 2
		case was == mkClose && (k == mkClose || k == mkMiddle || k == mkCloseNarrow):
			t.cut[before] = true
			p := &it.items[it.ritem[before]]
			p.adv[before-p.from] -= p.s.Font.Size / 2
		}
	}
	it.trims = t
}

// atStart is how much wider rune r is at a line's start than in it: an
// opening mark is whole there, unless it's to be trimmed (trim-start).
func (it *ifc) atStart(r int) float32 {
	if it.trims == nil || it.trims.kind[r] != mkOpen {
		return 0
	}
	s := it.items[it.ritem[r]].s
	switch trim := s.SaidValue("text-spacing-trim") == "trim-start"; {
	case trim && !it.trims.cut[r]:
		return -s.Font.Size / 2
	case !trim && it.trims.cut[r]:
		return s.Font.Size / 2
	}
	return 0
}

// atEnd is how much narrower a line ending before unit u can be made: by
// half a closing mark, if one ends it.
func (it *ifc) atEnd(from, u int) float32 {
	if it.trims == nil {
		return 0
	}
	for u--; u >= from; u-- {
		un := it.units[u]
		if un.kind != uRune {
			continue
		}
		r := int(un.r)
		if it.trims.kind[r] != mkClose || it.trims.cut[r] || r > 0 && it.trims.cut[r-1] {
			return 0
		}
		s := it.items[un.it].s
		if s.SaidValue("text-spacing-trim") == "space-first" {
			return 0
		}
		return s.Font.Size / 2
	}
	return 0
}
