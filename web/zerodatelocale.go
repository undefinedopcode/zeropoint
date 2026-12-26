package web

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"
)

// How dates and times are written where the user is, for the date and
// time fields (zerodate.go): from the same CLDR data as scripts' Intl.

// datePart is a part of a date or time field: a number (or name) of its
// own, or, kind 0, what's between two.
type datePart struct {
	kind datePartKind
	lit  string
}

type datePartKind byte

const (
	partYear      datePartKind = 'y'
	partMonth     datePartKind = 'M'
	partMonthName datePartKind = 'N'
	partDay       datePartKind = 'd'
	partWeek      datePartKind = 'w'
	partHour      datePartKind = 'h'
	partMinute    datePartKind = 'm'
	partSecond    datePartKind = 's'
	partMillis    datePartKind = 'S'
	partHalf      datePartKind = 'a' // a.m. or p.m.
)

// dateLocale is a locale's way of writing them.
type dateLocale struct {
	date, month, time []datePart
	h12               bool
	ampm              [2]string
	months, monthsMid []string
	weekdays          []string // from Sunday
	weekStart         time.Weekday
	week              string // before a week's number
	letters           map[datePartKind]string
}

// dateLetters are what stands for the year, month and day not given yet,
// by language, as Chrome's strings have them ("dd/mm/yyyy" where none).
var dateLetters = map[string][3]string{
	"de": {"jjjj", "mm", "tt"}, "fr": {"aaaa", "mm", "jj"}, "es": {"aaaa", "mm", "dd"}, "it": {"aaaa", "mm", "gg"},
	"pt": {"aaaa", "mm", "dd"}, "nl": {"jjjj", "mm", "dd"}, "sv": {"åååå", "mm", "dd"}, "da": {"åååå", "mm", "dd"},
	"nb": {"åååå", "mm", "dd"}, "fi": {"vvvv", "kk", "pp"}, "pl": {"rrrr", "mm", "dd"}, "cs": {"rrrr", "mm", "dd"},
	"tr": {"yyyy", "aa", "gg"}, "ru": {"гггг", "мм", "дд"}, "uk": {"рррр", "мм", "дд"},
	"ja": {"年", "月", "日"}, "zh": {"年", "月", "日"}, "ko": {"연도", "월", "일"},
}

var weekWords = map[string]string{"de": "Woche ", "fr": "Semaine ", "es": "Semana ", "it": "Settimana ", "pt": "Semana ", "nl": "Week "}

var dateLocales sync.Map // tag → *dateLocale

// dateLocale is how z's user writes dates.
func (z *Zero) dateLocale() *dateLocale {
	langs := DefaultLanguages()
	if nf := z.netFetcher(); nf != nil {
		langs = nf.languages()
	}
	tag := "en-US"
	if len(langs) > 0 {
		tag = langs[0]
	}
	return dateLocaleFor(tag)
}

func dateLocaleFor(tag string) *dateLocale {
	if l, ok := dateLocales.Load(tag); ok {
		return l.(*dateLocale)
	}
	l := readDateLocale(intlTag(tag))
	dateLocales.Store(tag, l)
	return l
}

// intlTag is the locale of those there's data for that's nearest tag.
func intlTag(tag string) string {
	lang, _, _ := strings.Cut(tag, "-")
	lang = strings.ToLower(lang)
	first := ""
	for _, l := range intlLocales() {
		switch {
		case strings.EqualFold(l, tag):
			return l
		case lang == "en":
		case l == lang+"-"+strings.ToUpper(lang), first == "" && strings.HasPrefix(l, lang+"-"):
			first = l
		}
	}
	if first == "" {
		return "en-US"
	}
	return first
}

func readDateLocale(tag string) *dateLocale {
	type widths struct{ Long, Short, Narrow []string }
	var d struct {
		AMPM        []string
		HourCycle   string
		MonthsAlone widths
		DaysAlone   widths
		Patterns    map[string]struct{ T []json.RawMessage }
	}
	json.Unmarshal([]byte(intlLocaleData(tag, "dates")), &d)
	var info struct{ Week struct{ FirstDay int } }
	json.Unmarshal([]byte(intlLocaleData(tag, "info")), &info)
	lang, _, _ := strings.Cut(tag, "-")

	l := &dateLocale{ampm: [2]string{"AM", "PM"}, h12: d.HourCycle == "h12" || d.HourCycle == "h11",
		months: d.MonthsAlone.Long, monthsMid: d.MonthsAlone.Short, weekdays: d.DaysAlone.Short,
		weekStart: time.Weekday(info.Week.FirstDay % 7), week: "Week ", letters: map[datePartKind]string{}}
	if len(d.AMPM) == 2 {
		l.ampm = [2]string(d.AMPM)
	}
	if w, ok := weekWords[lang]; ok {
		l.week = w
	}
	ymd, ok := dateLetters[lang]
	if !ok {
		ymd = [3]string{"yyyy", "mm", "dd"}
	}
	l.letters[partYear], l.letters[partMonth], l.letters[partDay] = ymd[0], ymd[1], ymd[2]

	// (what's in a pattern: strings, and fields as ["MM"] or ["MMM","long"])
	pattern := func(key string) (out []datePart) {
		for _, raw := range d.Patterns[key].T {
			var s string
			if json.Unmarshal(raw, &s) == nil {
				s = strings.Map(func(r rune) rune {
					if r == '\u200f' || r == '\u200e' {
						return -1
					}
					if r == '\u00a0' || r == '\u202f' {
						return ' '
					}
					return r
				}, s)
				out = append(out, datePart{lit: s})
				continue
			}
			var f []string
			if json.Unmarshal(raw, &f) != nil || len(f) == 0 || f[0] == "" {
				continue
			}
			k := datePartKind(f[0][0])
			switch k {
			case 'L', 'M':
				k = partMonth
				if len(f) > 1 {
					k = partMonthName
				}
			case 'H', 'K', 'k':
				k = partHour
			}
			out = append(out, datePart{kind: k})
		}
		return out
	}
	has := func(ps []datePart, kinds ...datePartKind) bool {
		n := 0
		for _, p := range ps {
			for _, k := range kinds {
				if p.kind == k {
					n++
				}
			}
			if p.kind == partMonthName && len(l.months) != 12 {
				return false
			}
		}
		return n == len(kinds)
	}
	if l.date = pattern("dateStyle=short"); !has(l.date, partYear, partMonth, partDay) {
		l.date = []datePart{{kind: partMonth}, {lit: "/"}, {kind: partDay}, {lit: "/"}, {kind: partYear}}
	}
	if l.month = pattern("year=numeric,month=long"); !has(l.month, partYear, partMonthName) && !has(l.month, partYear, partMonth) {
		l.month = []datePart{{kind: partYear}, {lit: "-"}, {kind: partMonth}}
	}
	if l.time = pattern("timeStyle=short"); !has(l.time, partHour, partMinute) || l.h12 && !has(l.time, partHalf) {
		l.time, l.h12 = []datePart{{kind: partHour}, {lit: ":"}, {kind: partMinute}}, false
	}
	if len(l.monthsMid) != 12 {
		l.monthsMid = nil
		for m := time.January; m <= time.December; m++ {
			l.monthsMid = append(l.monthsMid, m.String()[:3])
		}
	}
	return l
}

// parts are the parts of an input of type t; secs is 1 for seconds too,
// 2 for thousandths.
func (l *dateLocale) parts(t string, secs int) []datePart {
	switch t {
	case "date":
		return l.date
	case "month":
		return l.month
	case "week":
		return []datePart{{lit: l.week}, {kind: partWeek}, {lit: ", "}, {kind: partYear}}
	case "time":
		var out []datePart
		sep := ":"
		for i, p := range l.time {
			if p.kind == 0 && i > 0 && l.time[i-1].kind == partHour && p.lit == "." {
				sep = "."
			}
			out = append(out, p)
			if p.kind == partMinute && secs > 0 {
				out = append(out, datePart{lit: sep}, datePart{kind: partSecond})
				if secs > 1 {
					out = append(out, datePart{lit: "."}, datePart{kind: partMillis})
				}
			}
		}
		return out
	case "datetime-local":
		out := append([]datePart(nil), l.date...)
		return append(append(out, datePart{lit: ", "}), l.parts("time", secs)...)
	}
	return nil
}

// empty is what stands for a part not given yet.
func (l *dateLocale) empty(k datePartKind, t string) string {
	switch k {
	case partYear:
		if t == "week" || t == "month" {
			return "----"
		}
		return l.letters[k]
	case partMonth, partDay:
		return l.letters[k]
	case partMonthName:
		most := 0
		for _, m := range l.months {
			most = max(most, len([]rune(m)))
		}
		return strings.Repeat("-", most)
	case partMillis:
		return "---"
	}
	return "--"
}

// text is part k showing v.
func (l *dateLocale) text(k datePartKind, v int) string {
	switch k {
	case partYear:
		return padInt(v, 4)
	case partMillis:
		return padInt(v, 3)
	case partMonthName:
		if v >= 1 && v <= len(l.months) {
			return l.months[v-1]
		}
	case partHalf:
		return l.ampm[v&1]
	}
	return padInt(v, 2)
}

func padInt(v, n int) string {
	s := strconv.Itoa(v)
	return strings.Repeat("0", max(0, n-len(s))) + s
}
