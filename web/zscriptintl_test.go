package web

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestIntl(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	d := `new Date(Date.UTC(2024, 2, 5, 13, 2, 3, 45))`
	cases := []struct{ src, want string }{
		{`new Intl.DateTimeFormat("en-US", {timeZone: "UTC"}).format(` + d + `)`, "3/5/2024"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "UTC", dateStyle: "full", timeStyle: "long"}).format(` + d + `)`, "Tuesday, March 5, 2024 at 1:02:03 PM UTC"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "UTC", dateStyle: "medium"}).format(` + d + `)`, "Mar 5, 2024"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "UTC", dateStyle: "short", timeStyle: "short"}).format(` + d + `)`, "3/5/24, 1:02 PM"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "UTC", month: "short", day: "numeric"}).format(` + d + `)`, "Mar 5"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "UTC", month: "long", year: "numeric"}).format(` + d + `)`, "March 2024"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "UTC", hour: "numeric", minute: "2-digit", hour12: false}).format(` + d + `)`, "13:02"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "America/New_York", hour: "numeric", timeZoneName: "short"}).format(` + d + `)`, "8 AM EST"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "Asia/Kolkata", hour: "numeric", minute: "numeric", timeZoneName: "shortOffset"}).format(` + d + `)`, "6:32 PM GMT+5:30"},
		{`new Intl.DateTimeFormat("en", {timeZone: "UTC", weekday: "short"}).formatToParts(` + d + `)[0].value`, "Tue"},
		{`try { new Intl.DateTimeFormat("en", {timeZone: "Mars/Base"}) } catch (e) { e instanceof RangeError }`, "true"},
		{d + `.toLocaleDateString("en-US", {timeZone: "UTC", year: "numeric", month: "long", day: "numeric"})`, "March 5, 2024"},
		{d + `.toLocaleString("en-US", {timeZone: "UTC"})`, "3/5/2024, 1:02:03 PM"},
		{`new Intl.NumberFormat().format(1234567.891)`, "1,234,567.891"},
		{`new Intl.NumberFormat("en-US", {notation: "compact", maximumSignificantDigits: 3}).format(8819)`, "8.82K"},
		{`new Intl.NumberFormat("en-US", {notation: "compact", maximumFractionDigits: 1}).format(8819)`, "8.8K"},
		{`new Intl.NumberFormat("en-US", {maximumSignificantDigits: 2}).format(8.8)`, "8.8"},
		{`new Intl.NumberFormat("en-US", {maximumSignificantDigits: 3}).format(100)`, "100"},
		{`new Intl.NumberFormat("en-US", {maximumSignificantDigits: 2}).format(1.5e22)`, "15,000,000,000,000,000,000,000"},
		{`new Intl.NumberFormat("en-US", {maximumFractionDigits: 1}).format(-0.05)`, "-0.1"},
		{`new Intl.NumberFormat("en-US", {style: "currency", currency: "USD"}).format(-1234.5)`, "-$1,234.50"},
		{`new Intl.NumberFormat("en-US", {style: "currency", currency: "EUR"}).format(3)`, "€3.00"},
		{`new Intl.NumberFormat("en-US", {style: "percent"}).format(0.256)`, "26%"},
		{`[999, 1234, 15000, 999999, 1500000, 2.5e9].map(n => new Intl.NumberFormat("en", {notation: "compact"}).format(n)).join(" ")`, "999 1.2K 15K 1M 1.5M 2.5B"},
		{`new Intl.NumberFormat("en", {notation: "compact", compactDisplay: "long"}).format(1234)`, "1.2 thousand"},
		{`new Intl.NumberFormat("en", {minimumIntegerDigits: 2}).format(5)`, "05"},
		{`new Intl.NumberFormat("en", {style: "unit", unit: "kilobyte"}).format(12)`, "12 kB"},
		{`new Intl.NumberFormat("en", {signDisplay: "exceptZero"}).format(5)`, "+5"},
		{`(1234.5).toLocaleString()`, "1,234.5"},
		{`(1234.5).toLocaleString("en-US", {minimumFractionDigits: 2})`, "1,234.50"},
		{`new Intl.RelativeTimeFormat("en").format(-3, "days")`, "3 days ago"},
		{`new Intl.RelativeTimeFormat("en").format(1, "hour")`, "in 1 hour"},
		{`new Intl.RelativeTimeFormat("en", {numeric: "auto"}).format(-1, "day")`, "yesterday"},
		{`new Intl.RelativeTimeFormat("en", {numeric: "auto"}).format(0, "second")`, "now"},
		{`new Intl.RelativeTimeFormat("en", {style: "short"}).format(-2, "month")`, "2 mo. ago"},
		{`new Intl.PluralRules("en").select(1) + new Intl.PluralRules("en").select(2)`, "oneother"},
		{`[1, 2, 3, 4, 11, 22].map(n => new Intl.PluralRules("en", {type: "ordinal"}).select(n)).join()`, "one,two,few,other,other,two"},
		{`new Intl.ListFormat("en").format(["a", "b", "c"])`, "a, b, and c"},
		{`new Intl.ListFormat("en", {type: "disjunction"}).format(["a", "b"])`, "a or b"},
		{`["b", "a", "C", "item10", "item2"].sort(new Intl.Collator("en", {numeric: true}).compare).join()`, "a,b,C,item2,item10"},
		{`new Intl.Collator("en", {sensitivity: "base"}).compare("é", "E")`, "0"},
		{`Array.from(new Intl.Segmenter("en").segment("é👍🏽x")).length`, "3"},
		{`Array.from(new Intl.Segmenter("en", {granularity: "word"}).segment("Hi, there")).filter(s => s.isWordLike).map(s => s.segment).join("|")`, "Hi|there"},
		{`Array.from(new Intl.Segmenter("ja", {granularity: "word"}).segment("日本語の文章です。한국ab a.b 3.14 ไทยภาษา")).map(s => s.segment + (s.isWordLike ? "" : "-")).join("|")`, "日本語|の|文章|です|。-|한국|ab| -|a|.-|b| -|3.14| -|ไทยภาษา"},
		{`new Intl.Locale("en-us").baseName + " " + Intl.getCanonicalLocales("EN-gb")[0]`, "en-US en-GB"},
		{`typeof Intl.DateTimeFormat().resolvedOptions().timeZone`, "string"},
		{`new Intl.DateTimeFormat("en").format === new Intl.DateTimeFormat("en").format`, "false"},
		{`"a".localeCompare("b")`, "-1"},
	}
	for _, c := range cases {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// TestIntlChrome compares Intl with Chrome's, for the cases in
// cmd/intlgen/cases.js in a dozen locales (testdata/intl/chrome.json,
// made by intlgen -cases).
func TestIntlChrome(t *testing.T) {
	b, err := os.ReadFile("testdata/intl/chrome.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Locale, Expr, Want string }
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	have := map[string]bool{}
	for _, l := range intlLocales() {
		have[l] = true
	}
	failed, near, n := map[string]int{}, map[string]int{}, map[string]int{}
	for _, c := range cases {
		if _, ok := intlKnown[c.Locale+" "+c.Expr]; ok {
			continue
		}
		src := `(function (L) { try { return String(` + c.Expr + `); } catch (e) { return "throws " + e.name; } })(` + strconv.Quote(c.Locale) + `)`
		got := eval(t, z, src)
		if !have[c.Locale] {
			// Formatted with another locale's data: mostly the same.
			n[c.Locale]++
			if got != c.Want {
				near[c.Locale]++
			}
			continue
		}
		if got != c.Want {
			failed[c.Locale]++
			t.Errorf("%s: %s\n got %q\nwant %q", c.Locale, c.Expr, got, c.Want)
		}
	}
	if len(failed) > 0 {
		t.Logf("failures by locale: %v (of %d cases)", failed, len(cases))
	}
	for l, k := range n {
		t.Logf("%s (another's data): %d of %d differ", l, near[l], k)
	}
}

const hebrewCase = `[{}, {dateStyle: 'full'}, {dateStyle: 'long'}, {dateStyle: 'medium', timeStyle: 'short'}, {month: 'long'}, {month: 'short', day: 'numeric'}, {era: 'long', year: 'numeric'}].map(o => [Date.UTC(2024, 2, 5, 14, 7), Date.UTC(1995, 10, 24, 3, 7)].map(d => new Intl.DateTimeFormat(L, {calendar: 'hebrew', timeZone: 'UTC', ...o}).format(d)).join('; ')).join('; ')`

// intlKnown are cases where we differ from Chrome, and why.
var intlKnown = map[string]string{
	"nb-NO new Intl.NumberFormat(L).resolvedOptions().locale": "Chrome says nb: ICU's nb-NO is an alias",
	"he-IL " + hebrewCase: "its Hebrew dates are ICU's missing data's: 57840625 02:07 PM",
	"zh-CN Temporal.PlainDateTime.from('2024-03-05T14:07:09[u-ca=gregory]').toPlainDate().toPlainMonthDay().toLocaleString(L, {month: 'long', year: 'numeric'})": "its own pattern for Dates with a month is 三月",
}

func TestLanguagesFromEnv(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{}, "en-US"},
		{map[string]string{"LANG": "C.UTF-8"}, "en-US"},
		{map[string]string{"LANG": "en_CA.UTF-8"}, "en-CA"},
		{map[string]string{"LANG": "de_DE.UTF-8", "LC_MESSAGES": "fr_FR.UTF-8"}, "fr-FR"},
		{map[string]string{"LANG": "de_DE.UTF-8", "LC_ALL": "ja_JP.UTF-8", "LC_MESSAGES": "fr_FR"}, "ja-JP"},
		{map[string]string{"LANG": "pt_BR.UTF-8", "LANGUAGE": "pt_BR:pt:en"}, "pt-BR pt en"},
		{map[string]string{"LANGUAGE": "fr"}, "en-US"},
		{map[string]string{"LANG": "sr_RS@latin"}, "sr-Latn-RS"},
	} {
		got := strings.Join(envLanguages(func(k string) string { return c.env[k] }), " ")
		if got != c.want {
			t.Errorf("%v: got %q, want %q", c.env, got, c.want)
		}
	}
	if got := acceptLanguage([]string{"en-CA", "fr-CA"}); got != "en-CA,en;q=0.9,fr-CA;q=0.8,fr;q=0.7" {
		t.Errorf("Accept-Language %q", got)
	}
}

// TestIntlObjects checks what Intl's objects are like, apart from what
// they format.
func TestIntlObjects(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`Reflect.ownKeys(new Intl.NumberFormat()).length`, "0"},
		{`String(new Intl.Collator()) + Object.keys(Intl.DateTimeFormat.prototype).length`, "[object Intl.Collator]0"},
		{`try { Intl.ListFormat.prototype.format.call({}) } catch (e) { e.message }`, "Method Intl.ListFormat.prototype.format called on incompatible receiver #<Object>"},
		{`"prototype" in Intl.DateTimeFormat.prototype.formatToParts`, "false"},
		{`new Intl.NumberFormat("en-u-nu-arab").format(-1234.5)`, "\u061c-\u0661\u066c\u0662\u0663\u0664\u066b\u0665"},
		{`new Intl.NumberFormat("en", {numberingSystem: "beng"}).format(12)`, "\u09e7\u09e8"},
		{`new Intl.DateTimeFormat("en-u-hc-h23-ca-bogus", {hour: "numeric"}).resolvedOptions().locale`, "en-u-hc-h23"},
		{`Object.prototype.type = "ordinal"; var r = new Intl.PluralRules("en").resolvedOptions().type; delete Object.prototype.type; r`, "cardinal"},
		{`["a.b", "ab"].sort(new Intl.Collator("en", {ignorePunctuation: true}).compare).join() + new Intl.Collator("th").compare("a", "b")`, "a.b,ab-1"},
		{`Object.prototype.style = "percent"; Object.defineProperty(Object.prototype, "locale", {set() { throw 1 }, configurable: true}); var r = new Intl.NumberFormat("en", {__proto__: null}).format(5) + (5).toLocaleString("en"); delete Object.prototype.style; delete Object.prototype.locale; r`, "55"},
		{`[1.005, 999.9995, 9999.995, -0, 0.995, 1e15].map(v => v.toLocaleString("en", {maximumFractionDigits: 2})).join(" ")`, "1.01 1,000 10,000 -0 1 1,000,000,000,000,000"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// TestIntlTags compares locale tags' canonical forms and likely subtags
// with Chrome's (testdata/intl/tags.js, tags.txt).
func TestIntlTags(t *testing.T) {
	src, err := os.ReadFile("testdata/intl/tags.js")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/intl/tags.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := strings.Split(eval(t, z, "(() => {"+string(src)+"\nreturn L.join('\\n')})()"), "\n")
	lines := strings.Split(strings.TrimSpace(string(want)), "\n")
	if len(got) != len(lines) {
		t.Fatalf("%d lines, want %d", len(got), len(lines))
	}
	for i, w := range lines {
		// (Chrome has posix, which becomes a keyword, for a variant too)
		if got[i] != w && !strings.Contains(w, "posix") {
			t.Errorf("got  %s\nwant %s", got[i], w)
		}
	}
}
