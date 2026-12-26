package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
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
//go:embed intldata/*.json.gz
var intlData embed.FS

var intlLocales = sync.OnceValue(func() []string {
	ents, _ := intlData.ReadDir("intldata")
	var out []string
	for _, e := range ents {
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
	b, err := intlData.ReadFile("intldata/" + loc + ".json.gz")
	if err != nil {
		return ""
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return ""
	}
	j, err := io.ReadAll(zr)
	if err != nil {
		return ""
	}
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
			j := i + 1
			if unicode.IsSpace(rs[i]) {
				for j < to && unicode.IsSpace(rs[j]) {
					j++
				}
			} else {
				for j < to && isExtend(rs[j]) {
					j++
				}
			}
			out = append(out, u16[i], 0)
			i = j
		}
	}
	at := 0
	it := seg.WordIterator()
	for it.Next() {
		w := it.Word()
		gaps(at, w.Offset)
		out = append(out, u16[w.Offset], 1)
		at = w.Offset + len(w.Text)
	}
	gaps(at, len(rs))
	return out
}

// isExtend is a rune that joins what's before it (combining marks, zero
// width joiners, variation selectors, skin tones).
func isExtend(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me) || r == 0x200d || (r >= 0xfe00 && r <= 0xfe0f) || (r >= 0x1f3fb && r <= 0x1f3ff)
}

// localZone is the system's time zone's IANA name.
func localZone() string { return zones.Local() }
