// Package bidi finds text's embedding levels by the Unicode
// Bidirectional Algorithm (UAX #9, up to rule I2), and orders runs of
// levels for display (rule L2). The Go packages for it give only runs'
// directions, which isn't enough to order nested ones.
package bidi

import (
	"slices"

	"golang.org/x/text/unicode/bidi"
)

// The explicit formatting characters, for text that needs embedding.
const (
	LRE = '\u202a'
	RLE = '\u202b'
	PDF = '\u202c'
	LRO = '\u202d'
	RLO = '\u202e'
	LRI = '\u2066'
	RLI = '\u2067'
	FSI = '\u2068'
	PDI = '\u2069'
)

// Auto is a paragraph's level taken from its first strong character
// (rules P2 and P3).
const Auto = -1

const maxDepth = 125

// Class is r's bidi class.
func Class(r rune) bidi.Class {
	p, _ := bidi.LookupRune(r)
	return p.Class()
}

// RTL says whether r is strongly right to left, or makes text so.
func RTL(r rune) bool {
	if r < 0x590 {
		return false
	}
	switch Class(r) {
	case bidi.R, bidi.AL, bidi.AN, bidi.RLE, bidi.RLO, bidi.RLI, bidi.FSI:
		return true
	}
	return false
}

// First is the direction of text's first strong character, isolates
// skipped: 0 left to right, 1 right to left, Auto if it has none.
func First(text []rune) int {
	return firstStrong(classes(text), 0, len(text), nil)
}

// FirstOf is First over all of text's lines, not its first only: what
// dir=auto goes by (markup's text mostly begins with a line break).
func FirstOf(text []rune) int {
	for i := 0; i < len(text); i++ {
		j := i
		for j < len(text) && Class(text[j]) != bidi.B {
			j++
		}
		if d := First(text[i:j]); d != Auto {
			return d
		}
		i = j
	}
	return Auto
}

func classes(text []rune) []bidi.Class {
	cs := make([]bidi.Class, len(text))
	for i, r := range text {
		cs[i] = Class(r)
	}
	return cs
}

// firstStrong is the direction of the first strong class in cs[from:to];
// with match, it stops at the PDI that ends the isolate from is in.
func firstStrong(cs []bidi.Class, from, to int, match []int) int {
	depth := 0
	for i := from; i < to; i++ {
		switch cs[i] {
		case bidi.L:
			if depth == 0 {
				return 0
			}
		case bidi.R, bidi.AL:
			if depth == 0 {
				return 1
			}
		case bidi.LRI, bidi.RLI, bidi.FSI:
			depth++
		case bidi.PDI:
			if depth > 0 {
				depth--
			} else if match != nil {
				return Auto
			}
		case bidi.B:
			return Auto
		}
	}
	return Auto
}

// removed says whether rule X9 takes a class out.
func removed(c bidi.Class) bool {
	switch c {
	case bidi.LRE, bidi.RLE, bidi.LRO, bidi.RLO, bidi.PDF, bidi.BN:
		return true
	}
	return false
}

func isolate(c bidi.Class) bool { return c == bidi.LRI || c == bidi.RLI || c == bidi.FSI }

func neutral(c bidi.Class) bool {
	switch c {
	case bidi.B, bidi.S, bidi.WS, bidi.ON, bidi.LRI, bidi.RLI, bidi.FSI, bidi.PDI:
		return true
	}
	return false
}

// Levels are the embedding levels of a paragraph's text whose own level
// is base (0, 1 or Auto), and that level. Characters rule X9 removes have
// the level of what's before them.
func Levels(text []rune, base int) ([]int8, int) {
	return levels(classes(text), text, base)
}

// levels is Levels for classes; text (nil: none) is for its brackets.
func levels(cs []bidi.Class, text []rune, base int) ([]int8, int) {
	n := len(cs)
	if base == Auto {
		base = max(0, firstStrong(cs, 0, n, nil))
	}
	lv := make([]int8, n)
	orig := cs
	cs = slices.Clone(cs)

	// Isolates and what ends them (BD9).
	match := make([]int, n) // an initiator's PDI (n: none), a PDI's initiator (-1: none)
	var open []int
	for i, c := range cs {
		match[i] = -1
		switch {
		case isolate(c):
			match[i] = n
			open = append(open, i)
		case c == bidi.PDI && len(open) > 0:
			k := open[len(open)-1]
			open = open[:len(open)-1]
			match[k], match[i] = i, k
		}
	}

	// Explicit levels (X1 to X8).
	type status struct {
		level    int
		override bidi.Class // ON: none
		isolate  bool
	}
	stack := []status{{base, bidi.ON, false}}
	overIso, overEmb, validIso := 0, 0, 0
	for i, c := range orig {
		top := stack[len(stack)-1]
		next := func(rtl bool) int {
			if rtl {
				return (top.level + 1) | 1
			}
			return (top.level + 2) &^ 1
		}
		switch c {
		case bidi.RLE, bidi.LRE, bidi.RLO, bidi.LRO:
			lv[i] = int8(top.level)
			nl := next(c == bidi.RLE || c == bidi.RLO)
			if nl <= maxDepth && overIso == 0 && overEmb == 0 {
				o := bidi.Class(bidi.ON)
				if c == bidi.RLO {
					o = bidi.R
				} else if c == bidi.LRO {
					o = bidi.L
				}
				stack = append(stack, status{nl, o, false})
			} else if overIso == 0 {
				overEmb++
			}
		case bidi.RLI, bidi.LRI, bidi.FSI:
			rtl := c == bidi.RLI
			if c == bidi.FSI {
				rtl = firstStrong(orig, i+1, match[i], match) == 1
			}
			lv[i] = int8(top.level)
			if top.override != bidi.ON {
				cs[i] = top.override
			}
			nl := next(rtl)
			if nl <= maxDepth && overIso == 0 && overEmb == 0 {
				validIso++
				stack = append(stack, status{nl, bidi.ON, true})
			} else {
				overIso++
			}
		case bidi.PDI:
			if overIso > 0 {
				overIso--
			} else if validIso > 0 {
				overEmb = 0
				for !stack[len(stack)-1].isolate {
					stack = stack[:len(stack)-1]
				}
				stack = stack[:len(stack)-1]
				validIso--
			}
			top = stack[len(stack)-1]
			lv[i] = int8(top.level)
			if top.override != bidi.ON {
				cs[i] = top.override
			}
		case bidi.PDF:
			if overIso > 0 {
			} else if overEmb > 0 {
				overEmb--
			} else if !top.isolate && len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			lv[i] = int8(stack[len(stack)-1].level)
		case bidi.B:
			lv[i] = int8(base)
		case bidi.BN:
			lv[i] = int8(top.level)
		default:
			lv[i] = int8(top.level)
			if top.override != bidi.ON {
				cs[i] = top.override
			}
		}
	}

	// Isolating run sequences (X10), each resolved on its own.
	var kept []int // what X9 leaves
	for i, c := range orig {
		if !removed(c) {
			kept = append(kept, i)
		}
	}
	runOf := map[int]int{} // a level run's first character → its number
	var runs [][]int
	for k := 0; k < len(kept); {
		j := k + 1
		for j < len(kept) && lv[kept[j]] == lv[kept[k]] {
			j++
		}
		runOf[kept[k]] = len(runs)
		runs = append(runs, kept[k:j])
		k = j
	}
	// The level before and after a place, for sos and eos.
	before := make([]int8, n+1)
	last := int8(base)
	for i := range n {
		before[i] = last
		if !removed(orig[i]) {
			last = lv[i]
		}
	}
	after := make([]int8, n+1)
	last = int8(base)
	for i := n - 1; i >= 0; i-- {
		after[i] = last
		if !removed(orig[i]) {
			last = lv[i]
		}
	}
	explicit := slices.Clone(lv)
	for _, run := range runs {
		if f := run[0]; orig[f] == bidi.PDI && match[f] >= 0 {
			continue // (in its initiator's sequence)
		}
		seq := slices.Clone(run)
		for {
			l := seq[len(seq)-1]
			if !isolate(orig[l]) || match[l] >= n {
				break
			}
			seq = append(seq, runs[runOf[match[l]]]...)
		}
		level := explicit[seq[0]]
		dir := func(l int8) bidi.Class {
			if max(l, level)%2 == 1 {
				return bidi.R
			}
			return bidi.L
		}
		sos := dir(before[seq[0]])
		l := seq[len(seq)-1]
		eos := dir(after[l])
		if isolate(orig[l]) {
			eos = dir(int8(base)) // (no PDI matches it)
		}
		resolve(seq, cs, orig, text, lv, level, sos, eos)
	}
	// What X9 removed.
	last = int8(base)
	for i, c := range orig {
		if removed(c) {
			lv[i] = last
		}
		last = lv[i]
	}
	return lv, base
}

// resolve does an isolating run sequence's weak and neutral types and
// implicit levels (W1 to I2).
func resolve(seq []int, cs, orig []bidi.Class, text []rune, lv []int8, level int8, sos, eos bidi.Class) {
	n := len(seq)
	t := make([]bidi.Class, n)
	for k, i := range seq {
		t[k] = cs[i]
	}
	// W1: marks take what they're on.
	prev := sos
	for k := range t {
		if t[k] == bidi.NSM {
			t[k] = prev
		}
		prev = t[k]
		if isolate(prev) || prev == bidi.PDI {
			prev = bidi.ON
		}
	}
	// W2, W3: European numbers after Arabic letters; Arabic letters.
	strong := sos
	for k := range t {
		switch t[k] {
		case bidi.L, bidi.R, bidi.AL:
			strong = t[k]
		case bidi.EN:
			if strong == bidi.AL {
				t[k] = bidi.AN
			}
		}
	}
	for k := range t {
		if t[k] == bidi.AL {
			t[k] = bidi.R
		}
	}
	// W4: a separator between two numbers.
	for k := 1; k+1 < n; k++ {
		if a, b := t[k-1], t[k+1]; a == b && (t[k] == bidi.ES && a == bidi.EN || t[k] == bidi.CS && (a == bidi.EN || a == bidi.AN)) {
			t[k] = a
		}
	}
	// W5, W6: terminators by European numbers; the rest are neutral.
	for k := 0; k < n; {
		if t[k] != bidi.ET {
			k++
			continue
		}
		j := k
		for j < n && t[j] == bidi.ET {
			j++
		}
		if k > 0 && t[k-1] == bidi.EN || j < n && t[j] == bidi.EN {
			for ; k < j; k++ {
				t[k] = bidi.EN
			}
		}
		k = j
	}
	for k := range t {
		if t[k] == bidi.ET || t[k] == bidi.ES || t[k] == bidi.CS {
			t[k] = bidi.ON
		}
	}
	// W7: European numbers after left-to-right text.
	strong = sos
	for k := range t {
		switch t[k] {
		case bidi.L, bidi.R:
			strong = t[k]
		case bidi.EN:
			if strong == bidi.L {
				t[k] = bidi.L
			}
		}
	}
	embed := bidi.Class(bidi.L)
	if level%2 == 1 {
		embed = bidi.R
	}
	if text != nil {
		brackets(seq, t, orig, text, embed, sos)
	}
	// N1, N2: neutrals between two of a direction take it, others the
	// embedding's.
	side := func(c bidi.Class) bidi.Class {
		if c == bidi.EN || c == bidi.AN {
			return bidi.R
		}
		return c
	}
	for k := 0; k < n; {
		if !neutral(t[k]) {
			k++
			continue
		}
		j := k
		for j < n && neutral(t[j]) {
			j++
		}
		a, b := sos, eos
		if k > 0 {
			a = side(t[k-1])
		}
		if j < n {
			b = side(t[j])
		}
		if a != b {
			a = embed
		}
		for ; k < j; k++ {
			t[k] = a
		}
	}
	// I1, I2.
	for k, i := range seq {
		switch {
		case level%2 == 0 && t[k] == bidi.R:
			lv[i] = level + 1
		case level%2 == 0 && (t[k] == bidi.AN || t[k] == bidi.EN):
			lv[i] = level + 2
		case level%2 == 1 && t[k] != bidi.R:
			lv[i] = level + 1
		default:
			lv[i] = level
		}
	}
}

// brackets gives paired brackets the direction of what's in them (N0).
func brackets(seq []int, t, orig []bidi.Class, text []rune, embed, sos bidi.Class) {
	type opener struct {
		close rune
		at    int
	}
	var stack []opener
	var pairs [][2]int
	for k, i := range seq {
		if t[k] != bidi.ON {
			continue
		}
		p, _ := bidi.LookupRune(text[i])
		if !p.IsBracket() {
			continue
		}
		if p.IsOpeningBracket() {
			if len(stack) == 63 {
				pairs = nil // (BD16: give up)
				break
			}
			stack = append(stack, opener{canonical(closing(text[i])), k})
			continue
		}
		c := canonical(text[i])
		for s := len(stack) - 1; s >= 0; s-- {
			if stack[s].close == c {
				pairs = append(pairs, [2]int{stack[s].at, k})
				stack = stack[:s]
				break
			}
		}
	}
	slices.SortFunc(pairs, func(a, b [2]int) int { return a[0] - b[0] })
	strong := func(c bidi.Class) bidi.Class {
		switch c {
		case bidi.L:
			return bidi.L
		case bidi.R, bidi.EN, bidi.AN:
			return bidi.R
		}
		return bidi.ON
	}
	for _, p := range pairs {
		found := bidi.Class(bidi.ON)
		for k := p[0] + 1; k < p[1]; k++ {
			if s := strong(t[k]); s == embed {
				found = embed
				break
			} else if s != bidi.ON {
				found = s
			}
		}
		if found == bidi.ON {
			continue
		}
		if found != embed {
			// The other direction: if that's what comes before.
			ctx := sos
			for k := p[0] - 1; k >= 0; k-- {
				if s := strong(t[k]); s != bidi.ON {
					ctx = s
					break
				}
			}
			if ctx != found {
				found = embed
			}
		}
		for _, k := range p {
			t[k] = found
			for m := k + 1; m < len(seq) && orig[seq[m]] == bidi.NSM; m++ {
				t[m] = found // (its marks)
			}
		}
	}
}

// closing is the bracket that closes o.
func closing(o rune) rune {
	switch o {
	case '[', '{':
		return o + 2
	case '\u298d':
		return '\u2990'
	case '\u298f':
		return '\u298e'
	}
	return o + 1
}

// canonical is a closing bracket's canonical equivalent.
func canonical(c rune) rune {
	if c == '\u232a' {
		return '\u3009'
	}
	return c
}

// Order is the display order, left to right, of runs with the given
// levels, as indices of them (rule L2).
func Order(lv []int8) []int {
	n := len(lv)
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	if n == 0 {
		return idx
	}
	for l := slices.Max(lv); l > 0; l-- {
		for k := 0; k < n; {
			if lv[k] < l {
				k++
				continue
			}
			j := k
			for j < n && lv[j] >= l {
				j++
			}
			slices.Reverse(idx[k:j])
			k = j
		}
	}
	return idx
}
