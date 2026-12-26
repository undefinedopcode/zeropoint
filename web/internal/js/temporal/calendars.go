package temporal

// rd is the day 1970-01-01 is counted from the first of the year 1 (the
// Rata Die, which the calendars' epochs are known by).
const rd = 719163

func init() {
	add := func(c *Calendar, ids ...string) *Calendar {
		c.ID = ids[0]
		for _, id := range ids {
			calendars[id] = c
		}
		return c
	}
	// after is an era that goes on from a year 1, and the one before it.
	after := func(name, before string) func(Date, int) (string, int) {
		return func(_ Date, y int) (string, int) {
			if y > 0 || before == "" {
				return name, y
			}
			return before, 1 - y
		}
	}
	ISO = add(&Calendar{iso: true}, "iso8601")
	ce := []era{{name: "ce", alias: "ad"}, {name: "bce", alias: "bc", off: 1, back: true}}
	add(&Calendar{iso: true, eras: ce, eraOf: after("ce", "bce")}, "gregory", "gregorian")
	add(&Calendar{iso: true, yearsOff: 543, eras: []era{{name: "be"}}, eraOf: after("be", "")}, "buddhist")
	add(&Calendar{iso: true, yearsOff: -1911, eras: []era{{name: "roc"}, {name: "broc", off: 1, back: true}}, eraOf: after("roc", "broc")}, "roc")
	add(&Calendar{iso: true, midYear: true, eraOf: japaneseEra, eras: append([]era{{name: "reiwa", off: 2018}, {name: "heisei", off: 1988},
		{name: "showa", off: 1925}, {name: "taisho", off: 1911}, {name: "meiji", off: 1867}}, ce...)}, "japanese")

	m13 := []MonthCode{{13, false}}
	add(coptic(103605-rd, 0, m13, []era{{name: "am"}}, after("am", "")), "coptic")
	add(coptic(2796-rd, 5500, m13, []era{{name: "aa"}}, after("aa", "")), "ethioaa", "ethiopic-amete-alem")
	add(coptic(2796-rd, 0, m13, []era{{name: "am"}, {name: "aa", off: -5500}}, func(_ Date, y int) (string, int) {
		if y > 0 {
			return "am", y
		}
		return "aa", y + 5500
	}), "ethiopic")
	add(&Calendar{make: hebrewYear, guess: func(n int) int { return floorDiv((n+rd+1373427)*98496, 35975351) + 1 },
		special: []MonthCode{{5, true}}, eras: []era{{name: "am"}}, eraOf: after("am", "")}, "hebrew")
	add(&Calendar{make: indianYear, guess: func(n int) int { return FromEpochDays(n).Y - 78 }, eras: []era{{name: "shaka"}}, eraOf: after("shaka", "")}, "indian")
	add(&Calendar{make: persianYear, guess: func(n int) int { return FromEpochDays(n).Y - 621 }, eras: []era{{name: "ap"}}, eraOf: after("ap", "")}, "persian")

	ah := []era{{name: "ah"}, {name: "bh", off: 1, back: true}}
	islamic := func(make func(int) *year) *Calendar {
		return &Calendar{make: make, guess: func(n int) int { return floorDiv((n-civilEpoch)*30, 10631) + 1 }, eras: ah, eraOf: after("ah", "bh")}
	}
	add(islamic(func(y int) *year { return islamicYear(civilEpoch, y) }), "islamic-civil", "islamicc")
	add(islamic(func(y int) *year { return islamicYear(civilEpoch-1, y) }), "islamic-tbla")
	add(islamic(umalquraYear), "islamic-umalqura")

	leaps := make([]MonthCode, 12)
	for i := range leaps {
		leaps[i] = MonthCode{i + 1, true}
	}
	add(&Calendar{make: func(y int) *year { return lunarYear(y, chineseYears[:], 8*3600e3) }, guess: func(n int) int { return FromEpochDays(n).Y }, special: leaps}, "chinese")
	add(&Calendar{make: func(y int) *year { return lunarYear(y, dangiYears[:], 9*3600e3) }, guess: func(n int) int { return FromEpochDays(n).Y }, special: leaps}, "dangi")
}

func japaneseEra(d Date, y int) (string, int) {
	for _, e := range [...]struct {
		from Date
		name string
		off  int
	}{{Date{2019, 5, 1}, "reiwa", 2018}, {Date{1989, 1, 8}, "heisei", 1988}, {Date{1926, 12, 25}, "showa", 1925},
		{Date{1912, 7, 30}, "taisho", 1911}, {Date{1873, 1, 1}, "meiji", 1867}} {
		if d.Cmp(e.from) >= 0 {
			return e.name, y - e.off
		}
	}
	if y > 0 {
		return "ce", y
	}
	return "bce", 1 - y
}

// coptic is the Coptic calendar and those of its kind: twelve months of
// 30 days and one of 5, or 6 every fourth year.
func coptic(epoch, off int, special []MonthCode, eras []era, eraOf func(Date, int) (string, int)) *Calendar {
	return &Calendar{special: special, eras: eras, eraOf: eraOf,
		guess: func(n int) int { return floorDiv((n-epoch)*4+1463, 1461) + off },
		make: func(y int) *year {
			y -= off
			p := &year{start: epoch + 365*(y-1) + floorDiv(y, 4), n: 13, leapYear: floorMod(y, 4) == 3}
			for m := range 12 {
				p.lens[m] = 30
			}
			p.lens[12] = 5
			if p.leapYear {
				p.lens[12] = 6
			}
			return p
		}}
}

// hebrewYear is a year of the Hebrew calendar, from Tishri.
func hebrewYear(y int) *year {
	elapsed := func(y int) int {
		months := floorDiv(235*y-234, 19)
		day := 29*months + floorDiv(12084+13753*months, 25920)
		if floorMod(3*(day+1), 7) < 3 {
			day++
		}
		return day
	}
	start := func(y int) int {
		a, b, c := elapsed(y-1), elapsed(y), elapsed(y+1)
		switch {
		case c-b == 356:
			b += 2
		case b-a == 382:
			b++
		}
		return b - 1373427 - rd
	}
	p := &year{start: start(y), n: 12, lens: [13]uint8{30, 29, 30, 29, 30, 29, 30, 29, 30, 29, 30, 29}}
	if floorMod(7*y+1, 19) < 7 {
		p.n, p.leap, p.leapYear = 13, 6, true
		p.lens = [13]uint8{30, 29, 30, 29, 30, 30, 29, 30, 29, 30, 29, 30, 29}
	}
	switch (start(y+1) - p.start) % 10 {
	case 3:
		p.lens[2] = 29 // (a short Kislev)
	case 5:
		p.lens[1] = 30 // (a long Heshvan)
	}
	return p
}

func indianYear(y int) *year {
	p := &year{start: epochDays(y+78, 3, 22), n: 12, lens: [13]uint8{30, 31, 31, 31, 31, 31, 30, 30, 30, 30, 30, 30}}
	if leapYear(y + 78) {
		p.start--
		p.lens[0], p.leapYear = 31, true
	}
	return p
}

// persianShifted are the years that would be leap years by the 33-year
// rule, but the equinox makes the year after one.
var persianShifted = map[int]bool{}

func init() {
	for _, y := range [...]int{1502, 1601, 1634, 1667, 1700, 1733, 1766, 1799, 1832, 1865, 1898, 1931, 1964, 1997, 2030, 2059, 2063, 2096, 2129,
		2158, 2162, 2191, 2195, 2224, 2228, 2257, 2261, 2290, 2294, 2323, 2327, 2356, 2360, 2389, 2393, 2422, 2426, 2455, 2459, 2488, 2492, 2521,
		2525, 2554, 2558, 2587, 2591, 2620, 2624, 2653, 2657, 2686, 2690, 2719, 2723, 2748, 2752, 2756, 2781, 2785, 2789, 2818, 2822, 2847, 2851,
		2855, 2880, 2884, 2888, 2913, 2917, 2921, 2946, 2950, 2954, 2979, 2983, 2987} {
		persianShifted[y] = true
	}
}

func persianYear(y int) *year {
	p := &year{start: epochDays(622, 3, 21) + 365*(y-1) + floorDiv(8*y+21, 33), n: 12, lens: [13]uint8{31, 31, 31, 31, 31, 31, 30, 30, 30, 30, 30, 29}}
	p.leapYear = floorMod(25*y+11, 33) < 8
	if persianShifted[y] {
		p.leapYear = false
	} else if persianShifted[y-1] {
		p.leapYear = true
		p.start--
	}
	if p.leapYear {
		p.lens[11] = 30
	}
	return p
}

// civilEpoch is the first day of the Islamic calendar, as the civil one
// has it (16 July 622, Julian).
var civilEpoch = epochDays(622, 7, 19)

func islamicYear(epoch, y int) *year {
	p := &year{start: epoch + (y-1)*354 + floorDiv(3+11*y, 30), n: 12, lens: [13]uint8{30, 29, 30, 29, 30, 29, 30, 29, 30, 29, 30, 29}}
	if floorMod(14+11*y, 30) < 11 {
		p.lens[11], p.leapYear = 30, true
	}
	return p
}

func umalquraYear(y int) *year {
	p := islamicYear(civilEpoch, y)
	if i := y - 1300; i >= 0 && i < len(umalquraYears) {
		v := umalquraYears[i]
		p.start += int(v>>12) - 4
		days := 0
		for m := range 12 {
			p.lens[m] = uint8(29 + v>>m&1)
			days += int(p.lens[m])
		}
		p.leapYear = days == 355
	}
	return p
}

// lunarYear is a year of the Chinese calendar or the Korean: published
// from 1900 (table), and otherwise by the mean moon and sun as seen from
// Beijing or zone (milliseconds ahead of UTC). A month starts with the
// new moon; the one with the winter solstice is the 11th, and when there
// are thirteen from one of those to the next, the first the sun enters
// no sign in is a leap month.
func lunarYear(y int, table []uint32, zone int) *year {
	p := &year{n: 12}
	if i := y - 1900; i >= 0 && i < len(table) {
		v := table[i]
		p.start = epochDays(y, 1, 1) + int(v>>17)
		if p.leap = int(v >> 13 & 15); p.leap != 0 {
			p.n, p.leapYear = 13, true
		}
		for m := range p.n {
			p.lens[m] = uint8(29 + v>>m&1)
		}
		return p
	}
	if y < 1900 {
		zone = 27940e3 // Beijing's own time
	}
	const (
		day   = 86400e3
		lunar = 2551442876 // a month
		term  = 2629746000 // the sun in a sign: a twelfth of 365.2425 days
	)
	moon0 := 10962*day + (18*60+14)*60e3 + zone                 // the new moon of 2000-01-06
	sun0 := epochDays(1999, 12, 22)*day + (7*60+44)*60e3 + zone // the solstice of 1999
	newMoon := func(k int) int { return floorDiv(moon0+k*lunar, day) }
	sign := func(y, i int) int { return floorDiv(sun0+((y-1999)*12+i)*term, day) }
	at := func(n int) int { return floorDiv((n+1)*day-1-moon0, lunar) } // the month day n is in
	// months lists those from a solstice's to the next's
	type month struct {
		k, n int
		leap bool
	}
	months := func(y int) (ms []month) {
		from, to := at(sign(y, 0)), at(sign(y+1, 0))
		leap := to-from == 13
		n := 11
		for i, k := 0, from; k < to; k++ {
			if k > from {
				for sign(y, i) < newMoon(k) {
					i++
				}
				if leap && sign(y, i) >= newMoon(k+1) {
					leap = false
					ms = append(ms, month{k, n, true})
					continue
				}
				n = n%12 + 1
			}
			ms = append(ms, month{k, n, false})
		}
		return
	}
	var ms []month
	for i, l := range [2][]month{months(y - 1), months(y)} {
		for _, m := range l {
			if i == 0 && len(ms) == 0 && m.n != 1 {
				continue
			}
			if i == 1 && m.n == 1 {
				break
			}
			ms = append(ms, m)
		}
	}
	p.start, p.n = newMoon(ms[0].k), len(ms)
	for i, m := range ms {
		p.lens[i] = uint8(newMoon(m.k+1) - newMoon(m.k))
		if m.leap {
			p.leap, p.leapYear = i+1, true
		}
	}
	return p
}
