package layout

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// langQuotes are the quotation marks of quotes: auto by language, as Chrome
// has them (recorded; those that aren't here have English's): the outer
// pair, then the one in it, and in that.
var langQuotes = map[string][4]string{
	"am":      {"«", "»", "‹", "›"},
	"ar":      {"”", "“", "’", "‘"},
	"bg":      {"„", "“", "„", "“"},
	"ca":      {"«", "»", "“", "”"},
	"cs":      {"„", "“", "‚", "‘"},
	"de":      {"„", "“", "‚", "‘"},
	"el":      {"«", "»", "“", "”"},
	"et":      {"„", "“", "‚", "‘"},
	"fa":      {"«", "»", "‹", "›"},
	"fi":      {"”", "”", "’", "’"},
	"fr":      {"«", "»", "«", "»"},
	"fr-ca":   {"«", "»", "”", "“"},
	"fr-ch":   {"«", "»", "‹", "›"},
	"he":      {"”", "”", "’", "’"},
	"hr":      {"„", "“", "‚", "‘"},
	"hu":      {"„", "”", "»", "«"},
	"it":      {"«", "»", "“", "”"},
	"ja":      {"「", "」", "『", "』"},
	"lt":      {"„", "“", "„", "“"},
	"nb":      {"«", "»", "‘", "’"},
	"nl":      {"‘", "’", "‘", "’"},
	"nn":      {"«", "»", "‘", "’"},
	"no":      {"«", "»", "‘", "’"},
	"pl":      {"„", "”", "«", "»"},
	"pt-pt":   {"«", "»", "“", "”"},
	"ro":      {"„", "”", "«", "»"},
	"ru":      {"«", "»", "„", "“"},
	"sk":      {"„", "“", "‚", "‘"},
	"sl":      {"„", "“", "‚", "‘"},
	"sr":      {"„", "”", "’", "’"},
	"sv":      {"”", "”", "’", "’"},
	"uk":      {"«", "»", "„", "“"},
	"ur":      {"”", "“", "’", "‘"},
	"zh-hant": {"「", "」", "『", "』"},
}

// quote is the quotation mark that opens or closes, depth quotes deep, in
// a box of n's styled s.
func quote(n *dom.Node, s *style.Style, depth int, open bool) string {
	i := 1
	if open {
		i = 0
	}
	if s.Quotes != nil {
		if len(s.Quotes) == 0 {
			return ""
		}
		return s.Quotes[2*min(depth, len(s.Quotes)/2-1)+i]
	}
	q := [4]string{"“", "”", "‘", "’"}
	for l := langOf(&Box{Node: n}); l != ""; {
		if x, ok := langQuotes[l]; ok {
			q = x
			break
		}
		at := strings.LastIndexByte(l, '-')
		if at < 0 {
			break
		}
		l = l[:at]
	}
	return q[2*min(depth, 1)+i]
}
