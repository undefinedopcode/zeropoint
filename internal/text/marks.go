package text

import (
	"unicode"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/text/unicode/norm"
)

// remark keeps marks with the letters they're on: fonts are picked for
// each character, and an accent of its own (e and U+0301) whose letter's
// font doesn't have it would be drawn, from another, beside the letter.
// If the letter's font has the two as one (é), they're in that; if the
// mark's font has the letter, in that one.
func remark(runs []shaping.Input, text []rune) []shaping.Input {
	any := false
	for _, r := range runs[min(1, len(runs)):] {
		any = any || r.RunStart < r.RunEnd && isMark(text[r.RunStart])
	}
	if !any {
		return runs
	}
	out := make([]shaping.Input, 0, len(runs))
	for _, run := range runs {
		if len(out) == 0 || run.RunStart >= run.RunEnd {
			out = append(out, run)
			continue
		}
		prev := &out[len(out)-1]
		if prev.RunEnd != run.RunStart || prev.Direction != run.Direction || prev.Face == nil || run.Face == nil {
			out = append(out, run)
			continue
		}
		if prev.Face != run.Face && isMark(text[run.RunStart]) {
			from, to := run.RunStart-1, run.RunStart+1
			for from > prev.RunStart && isMark(text[from]) {
				from--
			}
			for to < run.RunEnd && isMark(text[to]) {
				to++
			}
			both := text[from:to]
			one := []rune(norm.NFC.String(string(both)))
			switch {
			case hasAll(prev.Face, one):
				prev.RunEnd, run.RunStart = to, to
			case hasAll(run.Face, one) || hasAll(run.Face, both):
				prev.RunEnd, run.RunStart = from, from
				if prev.RunStart == prev.RunEnd {
					out = out[:len(out)-1]
				}
			}
			if run.RunStart == run.RunEnd {
				continue
			}
		}
		if n := len(out); n > 0 && out[n-1].Face == run.Face && out[n-1].Script == run.Script && out[n-1].RunEnd == run.RunStart {
			out[n-1].RunEnd = run.RunEnd
			continue
		}
		out = append(out, run)
	}
	return out
}

func isMark(r rune) bool { return r >= 0x300 && unicode.Is(unicode.Mn, r) }

func hasAll(f *font.Face, rs []rune) bool {
	for _, r := range rs {
		if _, ok := f.NominalGlyph(r); !ok {
			return false
		}
	}
	return true
}
