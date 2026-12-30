package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-text/typesetting/segmenter"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/js/zones"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

//go:embed zscript_intl.js
var scriptIntl string

// intlData is each locale's data (web/cmd/intlgen makes it from Chrome's
// Intl, which is ICU's CLDR data): names, patterns and symbols.
//
//go:embed intldata/*.json.gz intldata/calendars/*.json.gz intldata/locale/tags.json.gz
var intlData embed.FS

var intlLocales = sync.OnceValue(func() []string {
	ents, _ := intlData.ReadDir("intldata")
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		out = append(out, strings.TrimSuffix(e.Name(), ".json.gz"))
	}
	return out
})

var intlCache sync.Map // locale → map[string]string: section → JSON

// intlLocaleData is a section of loc's data (dates, numbers, relative,
// lists, names, info) as JSON, "" when there is none: scripts parse only
// what they use.
func intlLocaleData(loc, section string) string {
	if v, ok := intlCache.Load(loc); ok {
		return v.(map[string]string)[section]
	}
	j := intlFile(loc)
	var raw map[string]json.RawMessage
	if json.Unmarshal(j, &raw) != nil {
		return ""
	}
	m := map[string]string{}
	for k, v := range raw {
		m[k] = string(v)
	}
	intlCache.Store(loc, m)
	return m[section]
}

// intlFile is one of intlData's files, "" when there is none.
func intlFile(name string) []byte {
	b, err := intlData.ReadFile("intldata/" + name + ".json.gz")
	if err != nil {
		return nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	j, _ := io.ReadAll(zr)
	return j
}

// languages are the user's languages (navigator.languages' source).
func (e *scriptEnv) languages() []string {
	if nf := e.z.netFetcher(); nf != nil {
		return nf.languages()
	}
	return DefaultLanguages()
}

// setupIntl gives scripts Intl (the engine has none), in JS over these:
// __tz (a time's fields in a zone, "" the system's, from Go's zone
// database), __intl (a locale's data), __collator (x/text's collation)
// and __segment (UAX #29 grapheme and word boundaries).
func (e *scriptEnv) setupIntl() {
	vm := e.vm
	vm.Global().Set("__tz", vm.ToValue(func(ms float64, zone string) js.Value {
		loc, name := time.Local, localZone()
		if zone != "" {
			l, n, err := loadZone(zone)
			if err != nil {
				return js.Null
			}
			loc, name = l, n
		}
		if zone == "" {
			if n := zones.Primary(name); n != "" {
				name = n
			}
		}
		t := time.UnixMilli(int64(ms)).In(loc)
		abbr, off := t.Zone()
		return vm.ToValue([]any{t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), int(t.Weekday()), abbr, name, off / 60})
	}))
	native := vm.NewObject()
	native.Set("locales", vm.ToValue(intlLocales()))
	native.Set("languages", vm.ToValue(e.languages()))
	native.Set("data", vm.ToValue(func(loc, section string) js.Value {
		if j := intlLocaleData(loc, section); j != "" {
			return vm.ToValue(j)
		}
		return js.Null
	}))
	// calendars is a locale's data for the calendars it doesn't use by
	// default.
	native.Set("calendars", vm.ToValue(func(loc string) string { return string(intlFile("calendars/" + loc)) }))
	// tags is what locale tags are canonicalized to, and likely subtags.
	native.Set("tags", vm.ToValue(func() string { return string(intlFile("locale/tags")) }))
	// calendarDate is a day (from 1970-01-01) in a calendar: [era, its
	// year, year, month, day, the month's code (its number, "5L" a leap
	// month's, "6+" Adar in a leap year)].
	native.Set("calendarDate", vm.ToValue(func(cal string, day int) js.Value {
		switch cal {
		case "islamic", "islamic-rgsa":
			if y, m, d, ok := islamicDate(day); ok {
				return vm.ToValue([]any{"ah", y, y, m, d, strconv.Itoa(m)})
			}
			cal = "islamic-tbla"
		}
		d, ok := js.CalendarDate(cal, day)
		if !ok {
			return js.Null
		}
		code := strconv.Itoa(d.Code.N)
		if d.Code.Leap {
			code += "L"
		} else if cal == "hebrew" && d.Code.N == 6 && d.InLeapYear {
			code += "+"
		}
		return vm.ToValue([]any{d.Era, d.EraYear, d.Year, d.Month, d.Day, code})
	}))
	native.Set("collator", vm.ToValue(func(loc, sensitivity string, numeric bool, caseFirst string, ignorePunct bool, collation string) js.Value {
		return vm.ToValue(newCollator(loc, sensitivity, numeric, caseFirst, ignorePunct, collation))
	}))
	native.Set("zones", vm.ToValue(zonesOf))
	// temporal is [kind, time, calendar, zone, a duration's fields] of one
	// of Temporal's objects, or null.
	native.Set("temporal", vm.ToValue(func(v js.Value) js.Value {
		t, ok := js.TemporalInfoOf(v)
		if !ok {
			return js.Null
		}
		return vm.ToValue([]any{t.Kind, t.Ms, t.Calendar, t.Zone, t.Duration})
	}))
	native.Set("temporalLocale", vm.ToValue(vm.SetTemporalLocale))
	// combining is a character's canonical combining class.
	native.Set("combining", vm.ToValue(func(s string) int { return int(norm.NFD.PropertiesString(s).CCC()) }))
	native.Set("segment", vm.ToValue(func(s, granularity string) js.Value {
		return vm.ToValue(segmentUTF16(s, granularity))
	}))
	vm.Global().Set("__intl", native.Value())
	e.vm.MarkBuiltin("intl")
	e.builtin("intl", scriptIntl)
}

// islamicMonths are the lengths of the Islamic calendar's months as the
// moon has them ("islamic", and "islamic-rgsa"), as Chrome's Intl (ICU)
// works them out: a bit each, set for 30 days, else 29. The first is
// Safar 1297, which starts on islamicFirst; the last ends in 2124.
var islamicMonths, _ = base64.StdEncoding.DecodeString("1qltStpV0m6S7JbUrqltStaVtJukuyW5K6lbSraVbSrpLsluSupW0q2VWqq2S7JbkrqV1KulWqq1VWqW1K6ldSbpNsqtVVqltSupXUm6TdJdVNqptUtqVtJu" +
	"kvSXZLalbUralbSrpL0l2S2pXUrWlW0raTdJdktyV1K2lWqq2k2yXZLcldStpVsqtVVql2S3JXUraVdKtVVqptUtqV1J6k3SbZVaqrVLaldStpN0m2S6pbVL" +
	"WpXUraTdJekuqW1K2pW1K2k3SXpLsltStpWtKtlW0m6S7JbUrqVtKtVVqptkuyW5K6lbSrVVaqrVLqltSupW0m6VaqrVTapbUrqTtJuk2qa1VWqW1K6k7Sbp" +
	"LsltS1qWtSupW0m6S9JdUtqVtStpVtJukvSXZLalbSrVVbKrpLsl2S2pXUrWVaqrVTbJdktqV1K2lWqq1U2qXVLaldSdpNqq1VVqm1S2pXUXaLdJtUtqltSt" +
	"qV1J2i3RXVLalrUraVdStot0UA==")

const (
	islamicFirst = -32861 // days from 1970-01-01
	islamicCount = 3029
)

var islamicStarts = sync.OnceValue(func() []int {
	out := make([]int, islamicCount+1)
	out[0] = islamicFirst
	for i := range islamicCount {
		out[i+1] = out[i] + 29 + int(islamicMonths[i/8]>>(7-i%8)&1)
	}
	return out
})

// islamicDate is a day in that calendar, if it's among those months.
func islamicDate(day int) (y, m, d int, ok bool) {
	st := islamicStarts()
	if day < st[0] || day >= st[islamicCount] {
		return 0, 0, 0, false
	}
	i := sort.SearchInts(st, day+1) - 1
	n := i + 1 // months from Muharram 1297
	return 1297 + n/12, n%12 + 1, day - st[i] + 1, true
}

// newCollator is a comparison as Intl.Collator's options ask, for loc
// (caseFirst "": the locale's; collation "": its usual one).
func newCollator(loc, sensitivity string, numeric bool, caseFirst string, ignorePunct bool, collation string) func(a, b string) int {
	cmp := collator(loc, sensitivity, numeric, caseFirst, collation)
	if !ignorePunct {
		return cmp
	}
	// (x/text's -ka-shifted finds everything equal)
	strip := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsPunct(r) || unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)
	}
	return func(a, b string) int { return cmp(strip(a), strip(b)) }
}

func collator(loc, sensitivity string, numeric bool, caseFirst, collation string) func(a, b string) int {
	tag, err := language.Parse(loc)
	if err != nil {
		tag = language.Und
	}
	// Norwegian sorts as Danish (x/text has no Norwegian), and Danish
	// puts capitals first.
	switch base, _ := tag.Base(); base.String() {
	case "nb", "no", "nn":
		tag = language.Danish
	case "da":
		if caseFirst == "" {
			caseFirst = "upper"
		}
	}
	ext := ""
	if collation != "" {
		ext += "-co-" + collation
	}
	if ext != "" {
		if t, err := language.Parse(tag.String() + "-u" + ext); err == nil {
			tag = t
		}
	}
	var opts []collate.Option
	switch sensitivity {
	case "base":
		opts = append(opts, collate.IgnoreCase, collate.IgnoreDiacritics)
	case "accent":
		opts = append(opts, collate.IgnoreCase)
	case "case":
		opts = append(opts, collate.IgnoreDiacritics)
	}
	if numeric {
		opts = append(opts, collate.Numeric)
	}
	c := collate.New(tag, opts...)
	if caseFirst != "upper" || sensitivity == "base" || sensitivity == "accent" {
		return func(a, b string) int { return c.CompareString(a, b) }
	}
	// Capitals first: where only case tells them apart, the other way.
	nocase := collate.New(tag, append(opts, collate.IgnoreCase)...)
	return func(a, b string) int {
		if nocase.CompareString(a, b) == 0 {
			return -c.CompareString(a, b)
		}
		return c.CompareString(a, b)
	}
}

// segmentUTF16 is s's segments' starts (UTF-16 offsets, as JS indexes):
// grapheme clusters, or for "word" words (UAX #29) and what's between them,
// each start followed by 1 for a word, 0 for anything else.
func segmentUTF16(s, granularity string) []int {
	rs := []rune(s)
	u16 := make([]int, len(rs)+1) // rune index → UTF-16 offset
	for i, r := range rs {
		n := 1
		if r >= 0x10000 {
			n = 2
		}
		u16[i+1] = u16[i] + n
	}
	var seg segmenter.Segmenter
	seg.Init(rs)
	var out []int
	if granularity != "word" {
		it := seg.GraphemeIterator()
		for it.Next() {
			i := it.Grapheme().Offset
			if i > 0 && rs[i-1] == 0x200d && rs[i] >= 0x1f9b0 && rs[i] <= 0x1f9b3 {
				continue // (hair, joined to a person: go-text parts them)
			}
			out = append(out, u16[i])
		}
		return out
	}
	// Words; between them, a run of spaces is one segment and anything
	// else a grapheme each.
	gaps := func(from, to int) {
		for i := from; i < to; {
			j, word := i+1, 0
			if unicode.IsLetter(rs[i]) { // (what's written without spaces)
				word = 1
				if i > 0 && len(out) > 0 && out[len(out)-1] == 1 && wordGoesOn(rs, i) {
					i = j
					continue
				}
				for j < to && (unicode.Is(unicode.M, rs[j]) || wordGoesOn(rs, j)) {
					j++
				}
			} else if unicode.IsSpace(rs[i]) {
				for j < to && unicode.IsSpace(rs[j]) {
					j++
				}
			} else {
				for j < to && isExtend(rs[j]) {
					j++
				}
			}
			out = append(out, u16[i], word)
			i = j
		}
	}
	at := 0
	it := seg.WordIterator()
	for it.Next() {
		w := it.Word()
		gaps(at, w.Offset)
		at = w.Offset + len(w.Text)
		for i := w.Offset; i < at; i++ {
			switch {
			case i > w.Offset && splitsWord(rs[:at], i):
				out = append(out, u16[i], 0)
				if i++; i < at {
					out = append(out, u16[i], 1)
				}
			case i == w.Offset && i > 0 && len(out) > 0 && out[len(out)-1] == 1 && wordGoesOn(rs, i):
			case i == w.Offset || wordEnds(rs[i-1], rs[i]):
				out = append(out, u16[i], 1)
			}
		}
	}
	gaps(at, len(rs))
	return out
}

// splitsWord says the character at i is between words in Chrome's rules
// where UAX #29 has it in one: a full stop or colon, but in numbers.
func splitsWord(rs []rune, i int) bool {
	switch rs[i] {
	case '.', ':', '\u2024', '\ufe52', '\uff0e':
		return i+1 >= len(rs) || !unicode.IsDigit(rs[i-1]) || !unicode.IsDigit(rs[i+1])
	}
	return false
}

// wordEnds says a word ends between a and b though they're both letters:
// Korean by another script.
func wordEnds(a, b rune) bool {
	h := unicode.Is(unicode.Hangul, a)
	return h != unicode.Is(unicode.Hangul, b) && unicode.IsLetter(a) && unicode.IsLetter(b)
}

// wordGoesOn says the word at i goes on from the one before. Chrome looks
// words up for what's written without spaces; we have the script to go by:
// Thai, Lao, Khmer and Burmese run on, as do hiragana, and Han characters
// where there's kana by them (Japanese).
func wordGoesOn(rs []rune, i int) bool {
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

// localZone is the system's time zone's IANA name.
func localZone() string { return zones.Local() }
