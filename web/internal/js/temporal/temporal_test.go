package temporal

import (
	_ "embed"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

//go:embed testdata/calendars.txt
var chromes string

func isoOf(t *testing.T, s string) Date {
	r, err := Parse(s, FormatDateTime)
	if err != nil {
		t.Fatal(err)
	}
	return r.Date
}

// TestCalendars compares with what Chrome says (testdata/calendars.html).
func TestCalendars(t *testing.T) {
	bad := map[string]int{}
	fail := func(line, got string) {
		k := strings.Join(strings.Fields(line)[:2], " ")
		if bad[k]++; bad[k] <= 4 {
			t.Errorf("%s\n  got %s", line, got)
		}
	}
	orErr := func(d Date, err error) string {
		if err != nil {
			return "RangeError"
		}
		return string(d.Append(nil))
	}
	for line := range strings.SplitSeq(strings.TrimSpace(chromes), "\n") {
		f := strings.Fields(line)
		c, err := FindCalendar(f[1])
		if err != nil {
			t.Fatal(err)
		}
		n := func(i int) int { v, _ := strconv.Atoi(f[i]); return v }
		switch f[0] {
		case "f":
			d := c.Of(isoOf(t, f[2]))
			era, ey := "-", "-"
			if d.Era != "" {
				era, ey = d.Era, strconv.Itoa(d.EraYear)
			}
			got := fmt.Sprint(d.Year, " ", d.Month, " ", d.Code, " ", d.Day, " ", era, " ", ey, " ", d.DayOfYear, " ", d.DaysInMonth, " ", d.DaysInYear, " ", d.MonthsInYear, " ", d.InLeapYear)
			if got != strings.Join(f[3:], " ") {
				fail(line, got)
			}
		case "u":
			a, b := isoOf(t, f[2]), isoOf(t, f[3])
			var got []string
			for _, u := range []Unit{Year, Month, Week} {
				d, err := InternalDuration{DateDuration: c.Until(a, b, u)}.Duration(Day)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, string(d.Append(nil, PrecAuto)))
			}
			s := 1
			if f[7] == "-" {
				s = -1
			}
			got = append(got, orErr(c.Add(a, DateDuration{Years: s * n(8), Months: s * n(9), Days: s * n(10)}, f[11] == "reject")))
			if strings.Join(got, " ") != strings.Join([]string{f[4], f[5], f[6], f[12]}, " ") {
				fail(line, strings.Join(got, " "))
			}
		case "m":
			var got []string
			for _, reject := range []bool{false, true} {
				k, err := ParseMonthCode(f[2])
				if err != nil {
					t.Fatal(err)
				}
				fs := &Fields{Has: Set(FDay, FMonthCode), Code: k}
				fs.N[FDay] = n(3)
				got = append(got, orErr(c.MonthDayFrom(fs, reject)))
			}
			if strings.Join(got, " ") != strings.Join(f[4:], " ") {
				fail(line, strings.Join(got, " "))
			}
		}
	}
	if len(bad) > 0 {
		t.Log(bad)
	}
}

// TestYears is $CAL_TXT: whole ranges of years, by hand.
func TestYears(t *testing.T) {
	data, err := os.ReadFile(os.Getenv("CAL_TXT"))
	if err != nil {
		t.Skip()
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		name, rest, _ := strings.Cut(line, " ")
		c := calendars[name]
		if c == nil || !strings.Contains(rest, ";") {
			continue
		}
		bad := 0
		for e := range strings.SplitSeq(rest, ";") {
			y, want, _ := strings.Cut(e, ":")
			yn, _ := strconv.Atoi(y)
			p := c.year(yn)
			bits := 0
			for m := range p.n {
				bits |= int(p.lens[m]-29) << m
			}
			got := fmt.Sprintf("%s,%d,%d,%d", FromEpochDays(p.start).Append(nil), p.n, p.leap, bits)
			if got != want && strings.Count(want, ",") == 3 {
				if bad++; bad < 5 {
					t.Errorf("%s %s: %s, want %s", name, y, got, want)
				}
			}
		}
		t.Log(name, len(rest), "bad", bad)
	}
}
