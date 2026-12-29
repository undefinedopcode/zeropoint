package web

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// Date and time inputs (date, month, week, time, datetime-local), as
// Chrome has them: the value in parts, each typed or stepped by itself,
// in the order the user's locale writes them, with a button that opens a
// calendar (or lists of hours and minutes). The value the page sees is
// ISO's, and "" till every part's given and they make a real date.
//
// The field is one control (zp.FieldBox): which part has the keyboard is
// kept here, and the keys are handled here (dateKey).

// dateState is what a date field has beside its value (zvalue.date).
type dateState struct {
	from  string               // the value vals were read from
	vals  map[datePartKind]int // the parts given
	at    int                  // which part has the keyboard, counting those that take it
	typed string               // the digits typed into it so far
	when  time.Time            // the last one

	open  bool // the picker's showing
	used  bool // it has been
	view  dateView
	month time.Time // the month it shows (zero: the value's)
	focus time.Time // the day its keyboard's on
}

type dateView uint8

const (
	viewDays dateView = iota
	viewMonths
	viewYears
)

// dateInput says whether an input of type t is a date or time field.
func dateInput(t string) bool {
	switch t {
	case "date", "month", "week", "time", "datetime-local":
		return true
	}
	return false
}

// fieldID is the ID of the field that control id is in (its own, or its
// picker's part's: "field.cal.next"), and what follows it.
func fieldID(id string) (field, sub string) {
	if i := strings.IndexByte(id, '.'); i >= 0 && strings.HasPrefix(id, "\x00zero-field\x00") {
		return id[:i], id[i:]
	}
	return id, ""
}

// dateOf is f's state, its parts its value's.
func (fm *zform) dateOf(f *zfield) *dateState {
	v := fm.value(f)
	if v.date == nil {
		v.date = &dateState{from: "\x00"}
	}
	st := v.date
	if st.from != v.text {
		st.from, st.typed = v.text, ""
		st.vals = readDate(f.date, sanitizeValue(f.n, f.date, v.text), fm.dates)
	}
	return st
}

// readDate is a value's parts.
func readDate(t, v string, l *dateLocale) map[datePartKind]int {
	out := map[datePartKind]int{}
	if v == "" {
		return out
	}
	day, clock := v, ""
	switch t {
	case "time":
		day, clock = "", v
	case "datetime-local":
		day, clock, _ = strings.Cut(v, "T")
	case "week":
		y, w, _ := strings.Cut(v, "-W")
		out[partYear], out[partWeek] = atoi(y), atoi(w)
		return out
	}
	if p := strings.Split(day, "-"); len(p) >= 2 {
		out[partYear], out[partMonth], out[partMonthName] = atoi(p[0]), atoi(p[1]), atoi(p[1])
		if len(p) > 2 {
			out[partDay] = atoi(p[2])
		}
	}
	if clock != "" {
		p := strings.Split(clock, ":")
		h := atoi(p[0])
		out[partHalf], out[partHour], out[partMinute] = h/12, h, atoi(p[1])
		if l.h12 {
			out[partHour] = (h+11)%12 + 1
		}
		out[partSecond], out[partMillis] = 0, 0
		if len(p) > 2 {
			s, frac, _ := strings.Cut(p[2], ".")
			out[partSecond], out[partMillis] = atoi(s), atoi((frac + "000")[:3])
		}
	}
	return out
}

// dateSecs says how fine f's time is: 1 with seconds, 2 with thousandths
// (its step or its value has them).
func dateSecs(n *dom.Node, t, value string) int {
	if t != "time" && t != "datetime-local" {
		return 0
	}
	fine := func(ms float64) int {
		switch {
		case math.Mod(ms, 1000) != 0:
			return 2
		case math.Mod(ms, 60000) != 0:
			return 1
		}
		return 0
	}
	secs := 0
	if s, ok := allowedStep(n, t); ok {
		secs = fine(s)
	}
	for _, s := range []string{value, n.Attr("min")} {
		if x, ok := typedNumber(t, s); ok {
			secs = max(secs, fine(x))
		}
	}
	return secs
}

// dateParts are f's parts as it's shown.
func (fm *zform) dateParts(f *zfield) []datePart {
	return fm.dates.parts(f.date, dateSecs(f.n, f.date, fm.value(f).text))
}

// editable are the parts that take the keyboard.
func editable(ps []datePart) (out []datePartKind) {
	for _, p := range ps {
		if p.kind != 0 {
			out = append(out, p.kind)
		}
	}
	return out
}

// dateText is the value f's parts make: "" if some aren't given, or
// there's no such date.
func (fm *zform) dateText(f *zfield) string {
	st := fm.value(f).date
	for _, k := range editable(fm.dateParts(f)) {
		if _, ok := st.vals[k]; !ok {
			return ""
		}
	}
	v := st.vals
	month := v[partMonth]
	for _, p := range fm.dates.parts(f.date, 0) {
		if p.kind == partMonthName {
			month = v[partMonthName]
		}
	}
	day := padInt(v[partYear], 4) + "-" + pad2(month)
	clock := ""
	if f.date == "time" || f.date == "datetime-local" {
		h := v[partHour]
		if fm.dates.h12 {
			h = h%12 + 12*v[partHalf]
			if v[partHour] < 1 {
				return ""
			}
		}
		clock = pad2(h) + ":" + pad2(v[partMinute])
		secs := dateSecs(f.n, f.date, "")
		if secs > 0 || v[partSecond]+v[partMillis] > 0 {
			clock += ":" + pad2(v[partSecond])
		}
		if secs > 1 || v[partMillis] > 0 {
			clock += "." + padInt(v[partMillis], 3)
		}
	}
	out, ok := "", false
	switch f.date {
	case "date":
		out = day + "-" + pad2(v[partDay])
		ok = validDate(out)
	case "month":
		out, ok = day, validMonth(day)
	case "week":
		out = padInt(v[partYear], 4) + "-W" + pad2(v[partWeek])
		ok = validWeek(out)
	case "time":
		out = clock
		_, ok = normTime(out)
	case "datetime-local":
		out = day + "-" + pad2(v[partDay]) + "T" + clock
		_, ok = normDateTime(out)
	}
	if !ok {
		return ""
	}
	return sanitizeValue(f.n, f.date, out)
}

// dateBad says whether date field n has parts given that make no date
// (its validity's badInput).
func (z *Zero) dateBad(n *dom.Node) bool {
	f := z.fieldAt(n)
	if f == nil || f.date == "" {
		return false
	}
	v := z.form.value(f)
	if v.date == nil || v.text != "" {
		return false
	}
	st := z.form.dateOf(f)
	for _, k := range editable(z.form.dateParts(f)) {
		if _, ok := st.vals[k]; ok {
			return true
		}
	}
	return false
}

// dateEdited has the parts of f, changed by the user, make its value,
// telling the page.
func (z *Zero) dateEdited(f *zfield) {
	fm := z.form
	v := fm.value(f)
	text := fm.dateText(f)
	v.date.from = text
	fm.gen++
	z.restyled()
	if text == v.text {
		validityChanged(f.n)
		return
	}
	v.setText(text)
	z.valueMoved(f.n)
	z.fieldChanged(f)
}

// partRange is what part k may be.
func (l *dateLocale) partRange(k datePartKind) (lo, hi int) {
	switch k {
	case partYear:
		return 1, 275760
	case partMonth, partMonthName:
		return 1, 12
	case partDay:
		return 1, 31
	case partWeek:
		return 1, 53
	case partHour:
		if l.h12 {
			return 1, 12
		}
		return 0, 23
	case partMinute, partSecond:
		return 0, 59
	case partMillis:
		return 0, 999
	}
	return 0, 1
}

// partStep is how far an arrow moves part k of f: a time's by its step.
func partStep(f *zfield, k datePartKind) int {
	unit := map[datePartKind]float64{partHour: 3600000, partMinute: 60000, partSecond: 1000, partMillis: 1}[k]
	s, ok := allowedStep(f.n, f.date)
	if unit == 0 || !ok {
		return 1
	}
	whole := map[datePartKind]float64{partHour: 24, partMinute: 60, partSecond: 60, partMillis: 1000}[k]
	if q := s / unit; q == math.Trunc(q) && q >= 1 && q < whole && math.Mod(whole, q) == 0 {
		return int(q)
	}
	return 1
}

// dateKey takes a key pressed in f; it reports whether it was f's.
func (z *Zero) dateKey(f *zfield, e zp.WebKey) bool {
	fm := z.form
	st, l := fm.dateOf(f), fm.dates
	parts := fm.dateParts(f)
	kinds := editable(parts)
	if len(kinds) == 0 || f.disabled {
		return false
	}
	st.at = max(0, min(st.at, len(kinds)-1))
	k := kinds[st.at]
	move := func(by int) bool {
		if to := st.at + by; to >= 0 && to < len(kinds) {
			st.at, st.typed = to, ""
			fm.gen++
			z.restyled()
			return true
		}
		return false
	}
	const f4 = zp.Key(0xffc1)
	if e.Key == zp.KeyDown && e.Mods == zp.ModAlt || e.Key == f4 && e.Mods == 0 || e.Text == " " && e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0 {
		z.openPicker(f, !st.open)
		return true
	}
	if e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
		return false
	}
	switch e.Key {
	case zp.KeyTab:
		if e.Mods&zp.ModShift != 0 {
			return move(-1)
		}
		return move(1)
	case zp.KeyLeft:
		move(-1)
		return true
	case zp.KeyRight:
		move(1)
		return true
	case zp.KeyEnter:
		z.submit(f, nil)
		return true
	case zp.KeyEscape:
		if st.open {
			z.openPicker(f, false)
			return true
		}
		return false
	}
	if f.readOnly {
		return true
	}
	lo, hi := l.partRange(k)
	set := func(v int) { st.set(k, v) }
	switch e.Key {
	case zp.KeyUp, zp.KeyDown:
		st.typed = ""
		v, given := st.vals[k]
		by := partStep(f, k)
		switch {
		case !given && k == partYear:
			v = time.Now().Year()
		case !given && e.Key == zp.KeyUp:
			v = lo
		case !given:
			v = lo + (hi-lo)/by*by
		case e.Key == zp.KeyUp:
			if v = (v/by + 1) * by; v > hi {
				v = lo
			}
		default:
			if v = (v+by-1)/by*by - by; v < lo {
				v = lo + (hi-lo)/by*by
			}
		}
		set(v)
		z.dateEdited(f)
		return true
	case zp.KeyBackspace, zp.KeyDelete:
		st.typed = ""
		if _, given := st.vals[k]; given {
			st.clear(k)
			z.dateEdited(f)
		}
		return true
	}
	r := []rune(e.Text)
	if len(r) != 1 {
		return true
	}
	if time.Since(st.when) > 1500*time.Millisecond {
		st.typed = ""
	}
	digit := r[0] >= '0' && r[0] <= '9'
	switch {
	case k == partHalf:
		for i, s := range l.ampm {
			other := l.ampm[1-i]
			// (by the first letter they differ in)
			a, b := []rune(strings.ToLower(s)), []rune(strings.ToLower(other))
			for j := 0; j < len(a) && j < len(b); j++ {
				if a[j] != b[j] {
					if unicode.ToLower(r[0]) == a[j] {
						set(i)
						z.dateEdited(f)
						return true
					}
					break
				}
			}
		}
	case k == partMonthName && !digit:
		st.when = time.Now()
		find := func(typed string) bool {
			from := st.vals[k]
			for i := range l.months {
				m := (from + i) % 12
				if len([]rune(typed)) > 1 {
					m = (from + 11 + i) % 12 // (the one it's on still fits)
				}
				if strings.HasPrefix(strings.ToLower(l.months[m]), typed) {
					st.typed = typed
					set(m + 1)
					z.dateEdited(f)
					return true
				}
			}
			return false
		}
		if c := strings.ToLower(e.Text); !find(st.typed + c) {
			find(c)
		}
	case digit:
		st.when = time.Now()
		most := 2
		switch k {
		case partYear:
			most = 6
			if m := n4year(f); m {
				most = 4
			}
		case partMillis:
			most = 3
		}
		if len(st.typed) >= most {
			st.typed = ""
		}
		st.typed += e.Text
		v := atoi(st.typed)
		done := len(st.typed) >= most || v > 0 && v*10 > hi
		set(min(v, hi))
		z.dateEdited(f)
		if done && z.form == fm {
			move(1)
		}
	default:
		// What's written after the part goes on to the next.
		at := -1
		for i, p := range parts {
			if p.kind != 0 {
				at++
			} else if at == st.at && i > 0 && strings.HasPrefix(strings.TrimSpace(p.lit), e.Text) {
				move(1)
				break
			}
		}
	}
	return true
}

// n4year says whether f's years have four digits at most (its max does):
// the fourth typed goes on to the next part.
func n4year(f *zfield) bool {
	y, _, ok := strings.Cut(f.n.Attr("max"), "-")
	return ok && len(y) == 4
}

func (st *dateState) set(k datePartKind, v int) {
	st.vals[k] = v
	switch k {
	case partMonth:
		st.vals[partMonthName] = v
	case partMonthName:
		st.vals[partMonth] = v
	}
}

func (st *dateState) clear(k datePartKind) {
	delete(st.vals, k)
	switch k {
	case partMonth:
		delete(st.vals, partMonthName)
	case partMonthName:
		delete(st.vals, partMonth)
	}
}

// dateFocused has f's first part take the keyboard as the focus comes to
// it, or its last, coming backwards.
func (z *Zero) dateFocused(f *zfield, back bool) {
	st := z.form.dateOf(f)
	st.at, st.typed = 0, ""
	if back {
		st.at = max(0, len(editable(z.form.dateParts(f)))-1)
	}
	z.form.gen++
}

// openPicker shows or hides f's picker.
func (z *Zero) openPicker(f *zfield, open bool) {
	fm := z.form
	st := fm.dateOf(f)
	if open && (f.readOnly || f.disabled) || open == st.open {
		return
	}
	if open {
		for _, o := range fm.fields { // (one at a time)
			if v := fm.vals[o]; v != nil && v.date != nil {
				v.date.open = false
			}
		}
		st.view, st.month, st.focus, st.used = viewDays, time.Time{}, time.Time{}, true
		if f.date == "month" {
			st.view = viewMonths
		}
	}
	st.open = open
	fm.gen++
	z.restyled()
}

// showPicker is a script's showPicker() on n.
func (z *Zero) showPicker(n *dom.Node) {
	if n.Is(atom.Select) {
		z.scriptStyled()
		z.openSelect(n, false)
		return
	}
	if isFileInput(n) {
		z.chooseFiles(n)
		return
	}
	f := z.fieldAt(n)
	switch {
	case f == nil:
	case f.date != "":
		z.openPicker(f, true)
	case f.kind == fieldColor && !f.disabled:
		z.form.colorOpen = f
		z.form.gen++
		z.restyled()
	}
}

// ------------------------------------------------------------- picker --

// pickerNow is now, as pickers have times: the clock's, called UTC.
func pickerNow() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), n.Hour(), n.Minute(), n.Second(), 0, time.UTC)
}

// dayAllowed says whether a calendar may pick d for f (its min, max and
// step).
func dayAllowed(f *zfield, d time.Time) bool {
	t := f.date
	x := float64(d.UnixMilli())
	switch t {
	case "week":
		x = float64(d.AddDate(0, 0, -(int(d.Weekday())+6)%7).UnixMilli())
	case "month":
		x = float64((d.Year()-1970)*12 + int(d.Month()) - 1)
	}
	lo, hasLo := typedNumber(t, f.n.Attr("min"))
	hi, hasHi := typedNumber(t, f.n.Attr("max"))
	if t == "datetime-local" {
		// (some of the day)
		return !(hasLo && x+86400000 <= lo) && !(hasHi && x > hi)
	}
	if hasLo && x < lo || hasHi && x > hi {
		return false
	}
	if s, ok := allowedStep(f.n, t); ok {
		q := (x - stepBase(f.n, t)) / s
		return math.Abs(q-math.Round(q)) < 1e-9*max(1, math.Abs(q))
	}
	return true
}

// calendar is f's calendar's state for the toolkit's.
func (fm *zform) calendar(f *zfield) *zp.Calendar {
	st, l := fm.dateOf(f), fm.dates
	c := &zp.Calendar{ID: f.id + ".cal", Month: st.month, Focus: st.focus, Today: pickerNow(), WeekStart: l.weekStart,
		Allow: func(d time.Time) bool { return dayAllowed(f, d) }, Title: true, AutoFocus: st.open, Weeks: f.date == "week"}
	if c.Weeks {
		c.WeekStart = time.Monday
	}
	c.MonthName = func(m time.Time) string {
		if len(l.months) != 12 {
			return m.Format("January 2006")
		}
		out := ""
		for _, p := range l.month {
			if p.kind == 0 {
				out += p.lit
			} else if p.kind == partYear {
				out += strconv.Itoa(m.Year())
			} else if p.kind == partMonth {
				out += strconv.Itoa(int(m.Month()))
			} else {
				out += l.months[m.Month()-1]
			}
		}
		return out
	}
	if len(l.weekdays) == 7 {
		c.WeekdayName = func(d time.Weekday) string {
			r := []rune(strings.TrimSuffix(l.weekdays[d], "."))
			return string(r[:min(2, len(r))])
		}
	}
	y, m, d := st.vals[partYear], st.vals[partMonth], st.vals[partDay]
	switch {
	case f.date == "week":
		if x, ok := typedNumber("week", fm.value(f).text); ok {
			c.Value = time.UnixMilli(int64(x)).UTC()
		}
	case f.date == "month":
		if y > 0 && m > 0 {
			c.Value = time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		}
	case dayOK(y, m, d):
		c.Value = time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	case c.Month.IsZero() && y > 0 && m > 0:
		c.Month = time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	}
	return c
}

// shownMonth is the month f's picker shows.
func shownMonth(c *zp.Calendar) time.Time {
	m := c.Month
	for _, t := range []time.Time{c.Focus, c.Value, c.Today} {
		if m.IsZero() {
			m = t
		}
	}
	return time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, time.UTC)
}

const yearsShown = 20

// picker is what opens from f.
func (fm *zform) picker(t *zp.Theme, f *zfield) *zp.El {
	st := fm.dateOf(f)
	var body []*zp.El
	if f.date != "time" {
		c := fm.calendar(f)
		if st.view == viewDays {
			body = append(body, zp.CalendarView(t, c))
		} else {
			body = append(body, fm.monthsOrYears(t, f, c))
		}
	}
	if f.date == "time" || f.date == "datetime-local" {
		body = append(body, fm.timeLists(t, f))
	}
	foot := zp.Row().Gap(6).Align(zp.Center)
	if !f.n.HasAttr("required") {
		foot.Kids(zp.Button(t, f.id+".clear", "Clear"))
	}
	foot.Kids(zp.Spacer())
	if now := pickerNow(); f.date == "time" {
		foot.Kids(zp.Button(t, f.id+".now", "Now"))
	} else if dayAllowed(f, time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)) {
		foot.Kids(zp.Button(t, f.id+".now", map[string]string{"date": "Today", "month": "This month", "week": "This week", "datetime-local": "Now"}[f.date]))
	}
	return zp.Col(zp.Row(body...).Gap(12), foot).Gap(10).Padding(12).Bg(t.Surface).Border(1, t.Border).Radius(10).
		Shadow(zp.Shadow{Y: 8, Blur: 28, Color: zp.Hex("#000000").WithAlpha(0.45)})
}

// monthsOrYears is the picker's year of months, or page of years.
func (fm *zform) monthsOrYears(t *zp.Theme, f *zfield, c *zp.Calendar) *zp.El {
	st, l := fm.dateOf(f), fm.dates
	shown := shownMonth(c)
	id := c.ID
	title := strconv.Itoa(shown.Year())
	first := shown.Year() - shown.Year()%yearsShown
	if st.view == viewYears {
		title = strconv.Itoa(first) + " – " + strconv.Itoa(first+yearsShown-1)
	}
	head := zp.Row(zp.Text(title).Bold()).Padding(3, 6).Margin(0, 0, 0, -6).Radius(t.ControlRadius)
	if st.view == viewMonths {
		head.Kids(zp.Icon(zp.IconChevronDown, 11).Fg(t.TextDim)).Gap(4).Align(zp.Center).ID(id + ".title").Focusable().
			Cursor(zp.CursorPointer).Hover(func(s *zp.Style) { s.Background = t.Hover })
	}
	cell := func(key, label string, picked, now, ok, first bool) *zp.El {
		e := zp.Row(zp.Text(label)).Justify(zp.Center).Align(zp.Center).H(zp.Px(34)).Radius(8).Transition(t.Transition)
		if picked {
			e.Bg(t.Accent).Fg(t.OnAccent()).Bold()
		}
		if now {
			e.Border(1, t.Accent)
		}
		if !ok {
			return e.Opacity(0.3)
		}
		e.ID(id + key).Focusable().Cursor(zp.CursorPointer).FocusVisible(func(s *zp.Style) { s.BorderWidth, s.BorderColor = 1, t.Text })
		if !picked {
			e.Hover(func(s *zp.Style) { s.Background = t.Hover })
		}
		if first && st.open {
			e.AutoFocus()
		}
		return e
	}
	now := pickerNow()
	in := func(from, to time.Time) bool { // something from from up to to may be picked
		lo, hi := dateLimits(f)
		return (lo.IsZero() || to.After(lo)) && (hi.IsZero() || !from.After(hi))
	}
	var grid *zp.El
	if st.view == viewMonths {
		grid = zp.Grid([]zp.Track{zp.Fr(1), zp.Fr(1), zp.Fr(1)}).Gap(6)
		for m := time.January; m <= time.December; m++ {
			d := time.Date(shown.Year(), m, 1, 0, 0, 0, 0, time.UTC)
			ok := in(d, d.AddDate(0, 1, 0))
			if f.date == "month" {
				ok = dayAllowed(f, d)
			}
			picked := !c.Value.IsZero() && c.Value.Year() == d.Year() && c.Value.Month() == m
			grid.Kids(cell(".M"+strconv.Itoa(int(m)), l.monthsMid[m-1], picked, now.Year() == d.Year() && now.Month() == m, ok, m == shown.Month()))
		}
	} else {
		grid = zp.Grid([]zp.Track{zp.Fr(1), zp.Fr(1), zp.Fr(1), zp.Fr(1)}).Gap(6)
		for y := first; y < first+yearsShown; y++ {
			d := time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
			grid.Kids(cell(".Y"+strconv.Itoa(y), strconv.Itoa(y), !c.Value.IsZero() && c.Value.Year() == y, now.Year() == y, y > 0 && in(d, d.AddDate(1, 0, 0)), y == shown.Year()))
		}
	}
	prev := zp.IconButton(t, id+".prev", zp.IconChevronLeft).Size(14)
	next := zp.IconButton(t, id+".next", zp.IconChevronRight).Size(14)
	return zp.Col(zp.Row(head, zp.Spacer(), prev, next).Align(zp.Center).Gap(2), grid).Gap(8).W(zp.Px(260))
}

// dateLimits are the first and last days f may be (zero: none).
func dateLimits(f *zfield) (lo, hi time.Time) {
	at := func(a string) time.Time {
		x, ok := typedNumber(f.date, f.n.Attr(a))
		switch {
		case !ok:
			return time.Time{}
		case f.date == "month":
			return time.Date(1970, time.Month(int(x)+1), 1, 0, 0, 0, 0, time.UTC)
		}
		return time.UnixMilli(int64(x)).UTC()
	}
	return at("min"), at("max")
}

// timeLists are the picker's lists of hours, minutes and what else the
// time has.
func (fm *zform) timeLists(t *zp.Theme, f *zfield) *zp.El {
	st, l := fm.dateOf(f), fm.dates
	out := zp.Row().Gap(2).H(zp.Px(250))
	first := f.date == "time" && st.open
	for _, k := range editable(l.parts("time", dateSecs(f.n, f.date, fm.value(f).text))) {
		if k == partMillis {
			continue // (typed: a thousand's too long a list)
		}
		lo, hi := l.partRange(k)
		var vs []int
		for v := lo; v <= hi; v += partStep(f, k) {
			vs = append(vs, v)
		}
		if k == partHour && l.h12 { // 12, 1, 2…
			vs = append([]int{12}, vs[:len(vs)-1]...)
			if vs[len(vs)-1] == 12 {
				vs = vs[:len(vs)-1]
			}
		}
		picked := ""
		cur, given := st.vals[k]
		var rows []*zp.El
		for _, v := range vs {
			r := zp.Row(zp.Text(l.text(k, v))).Justify(zp.Center).Padding(5, 8).Key(strconv.Itoa(v))
			if given && v == cur {
				picked = strconv.Itoa(v)
				r.InView()
			}
			rows = append(rows, r)
		}
		list := zp.ListView(t, f.id+".t"+string(k), picked, rows...).W(zp.Px(64))
		if first {
			list.AutoFocus()
			first = false
		}
		out.Kids(list)
	}
	return out
}

// pickerEvent acts on an event from f's field or picker; sub is what of
// it (fieldID).
func (z *Zero) pickerEvent(f *zfield, sub string, e zp.Event) {
	fm := z.form
	st := fm.dateOf(f)
	again := func() {
		fm.gen++
		z.restyled()
	}
	switch e := e.(type) {
	case zp.Dismiss:
		z.openPicker(f, false)
		return
	case zp.Selected: // a time's list
		if k, ok := strings.CutPrefix(sub, ".t"); ok && len(k) == 1 && !f.readOnly {
			st.set(datePartKind(k[0]), atoi(e.Value))
			z.fillTime(f, 0, 0, 0)
			z.dateEdited(f)
		}
		return
	case zp.Click:
		if !strings.HasPrefix(sub, ".cal") && sub != ".clear" && sub != ".now" {
			z.dateClick(f, sub)
			return
		}
	}
	if f.readOnly {
		return
	}
	now := pickerNow()
	switch sub {
	case ".clear":
		st.vals = map[datePartKind]int{}
		z.openPicker(f, false)
		z.dateEdited(f)
		return
	case ".now":
		st.setDay(f, now)
		if f.date == "time" || f.date == "datetime-local" {
			z.fillNow(f, now)
		}
		z.openPicker(f, false)
		z.dateEdited(f)
		return
	}
	c := fm.calendar(f)
	shown := shownMonth(c)
	if key, ok := strings.CutPrefix(sub, ".cal"); ok && (st.view != viewDays || key == ".title") {
		if _, click := e.(zp.Click); !click {
			return
		}
		years := 1
		if st.view == viewYears {
			years = yearsShown
		}
		st.focus = time.Time{}
		switch {
		case key == ".title":
			st.view = min(st.view+1, viewYears)
		case key == ".prev":
			st.month = shown.AddDate(-years, 0, 0)
		case key == ".next":
			st.month = shown.AddDate(years, 0, 0)
		case strings.HasPrefix(key, ".Y"):
			st.month, st.view = time.Date(atoi(key[2:]), shown.Month(), 1, 0, 0, 0, 0, time.UTC), viewMonths
		case strings.HasPrefix(key, ".M"):
			st.month = time.Date(shown.Year(), time.Month(atoi(key[2:])), 1, 0, 0, 0, 0, time.UTC)
			if f.date == "month" {
				st.setDay(f, st.month)
				z.openPicker(f, false)
				z.dateEdited(f)
				return
			}
			st.view = viewDays
		}
		if st.month.Year() < 1 {
			st.month = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		again()
		return
	}
	ev, ok := c.Event(e)
	if !ok {
		return
	}
	if ev.Kind != zp.DatePick {
		c.Apply(ev)
		st.month, st.focus = c.Month, c.Focus
		again()
		return
	}
	st.setDay(f, ev.Date)
	st.month, st.focus = time.Time{}, time.Time{}
	if f.date == "datetime-local" { // it stays, for the time
		z.fillTime(f, now.Hour(), now.Minute(), 0)
	} else {
		z.openPicker(f, false)
	}
	z.dateEdited(f)
}

// setDay gives f the day d, or its month or week.
func (st *dateState) setDay(f *zfield, d time.Time) {
	switch f.date {
	case "time":
		return
	case "week":
		y, w := d.ISOWeek()
		st.vals[partYear], st.vals[partWeek] = y, w
		return
	}
	st.vals[partYear], st.vals[partDay] = d.Year(), d.Day()
	st.set(partMonth, int(d.Month()))
}

// fillTime gives the parts of f's time not given yet h:m:s's.
func (z *Zero) fillTime(f *zfield, h, m, s int) {
	st, l := z.form.dateOf(f), z.form.dates
	fill := func(k datePartKind, v int) {
		if _, ok := st.vals[k]; !ok {
			st.vals[k] = v
		}
	}
	fill(partHalf, h/12)
	if l.h12 {
		h = (h+11)%12 + 1
	}
	fill(partHour, h)
	fill(partMinute, m/partStep(f, partMinute)*partStep(f, partMinute))
	fill(partSecond, s)
	fill(partMillis, 0)
}

// fillNow gives f the time now is.
func (z *Zero) fillNow(f *zfield, now time.Time) {
	st := z.form.dateOf(f)
	for _, k := range []datePartKind{partHour, partHalf, partMinute, partSecond, partMillis} {
		delete(st.vals, k)
	}
	z.fillTime(f, now.Hour(), now.Minute(), 0)
}

// dateClick is a click on f itself: on a part (".p1") that takes the
// keyboard, on its button (".open"), or beside them.
func (z *Zero) dateClick(f *zfield, sub string) {
	st := z.form.dateOf(f)
	st.typed = ""
	if i, ok := strings.CutPrefix(sub, ".p"); ok {
		st.at = atoi(i)
	}
	open := sub == ".open" && !st.open || indicatorOf(f.n).whole
	z.openPicker(f, open)
	z.form.gen++
	z.restyled()
}

// ------------------------------------------------------------ control --

// dateIndicator is how the page has a date field's button
// (::-webkit-calendar-picker-indicator).
type dateIndicator struct {
	none  bool // it has none
	whole bool // it's stretched over the field: a click anywhere opens it
	fade  float32
	light bool // its icon's white
}

func indicatorOf(n *dom.Node) dateIndicator {
	c := style.Of(n)
	if c == nil {
		return dateIndicator{fade: 1}
	}
	s := c.GeneratedStyle("-webkit-calendar-picker-indicator")
	out := dateIndicator{none: s.Display.Kind == style.DisplayNone, whole: s.OutOfFlow(), fade: s.Opacity, light: c.UsedDark()}
	for _, f := range s.Filters {
		if f.Name == "invert" && f.Amount > 0.5 {
			out.light = !out.light
		}
	}
	return out
}

// dateControl is f's control.
func (fm *zform) dateControl(t *zp.Theme, f *zfield, mode layout.ControlMode) *zp.El {
	st, l := fm.dateOf(f), fm.dates
	zoom := fm.zoomed()
	c := style.Of(f.n)
	if c == nil {
		return nil
	}
	size, family, fg := c.Font.Size*zoom, layout.FontFamily(c.Style), t.Text
	if mode == layout.ControlContent {
		fg = zpColor(c.Color)
	}
	line := zp.Row().Align(zp.Center).Grow(1).MinW(zp.Px(0)).Clip()
	switch c.TextAlign {
	case "right", "end", "-webkit-right":
		line.Justify(zp.End)
	case "center", "-webkit-center":
		line.Justify(zp.Center)
	}
	word := func(s string) *zp.El { return zp.Text(s).NoWrap().Font(family).Size(size).Shrink(0) }
	i := 0
	for _, p := range fm.dateParts(f) {
		if p.kind == 0 {
			line.Kids(word(p.lit).Fg(fg))
			continue
		}
		s := l.empty(p.kind, f.date)
		if v, ok := st.vals[p.kind]; ok {
			s = l.text(p.kind, v)
		}
		e := word(s).Fg(fg).Padding(0, zoom).Radius(2)
		if !f.disabled {
			e.ID(f.id + ".p" + strconv.Itoa(i))
			if fm.focused == f && st.at == i {
				e.Bg(t.Accent).Fg(t.OnAccent())
			}
		}
		line.Kids(e)
		i++
	}
	e := zp.FieldBox(t, f.id, line).Padding(0, 3*zoom).Gap(4 * zoom)
	if mode == layout.ControlContent {
		e.Bare()
	}
	if f.disabled {
		if mode == layout.ControlBox {
			e.Opacity(0.5)
		}
		return e
	}
	if ind := indicatorOf(f.n); !ind.none && !f.readOnly {
		img := zp.IconCalendar
		if f.date == "time" {
			img = zp.IconClock
		}
		col := t.Text
		if mode == layout.ControlContent {
			col = zp.Hex("#000000")
			if ind.light {
				col = zp.Hex("#ffffff")
			}
		}
		e.Kids(zp.Row(zp.Icon(img, size*1.1).Fg(col).Opacity(ind.fade)).ID(f.id + ".open").Shrink(0).Cursor(zp.CursorDefault))
	}
	if st.used {
		e.Popover(st.open, fm.picker(t, f))
	}
	return e
}

// dateWidth is how wide a date field's content is, measuring its text
// with measure: as Chrome sizes them, by its parts at their widest and
// room for its button. (em is its font's size.)
func (z *Zero) dateWidth(n *dom.Node, em float32, measure func(string) float32) float32 {
	t := inputType(n)
	v, _ := attrValue(n, "value")
	if f := z.fieldAt(n); f != nil {
		v = z.form.value(f).text
	}
	l := z.dateLocale()
	z.laidSecs(n, dateSecs(n, t, v))
	var w float32
	for _, p := range l.parts(t, dateSecs(n, t, v)) {
		if p.kind == 0 {
			w += measure(p.lit)
			continue
		}
		most := measure(l.empty(p.kind, t))
		switch p.kind {
		case partMonthName:
			for _, m := range l.months {
				most = max(most, measure(m))
			}
		case partHalf:
			most = max(most, measure(l.ampm[0]), measure(l.ampm[1]))
		case partYear:
			most = max(most, measure("0000"))
		case partMillis:
			most = max(most, measure("000"))
		default:
			most = max(most, measure("00"))
		}
		w += most + 2
	}
	switch {
	case indicatorOf(n).none:
		return w
	case t == "time":
		return w + 1.05*em + 14
	}
	return w + em + 2*measure("0") + 4
}

// laidSecs keeps how fine a time field was laid out for (dateSecsMoved).
func (z *Zero) laidSecs(n *dom.Node, secs int) {
	if f := z.fieldAt(n); f != nil {
		f.secs = secs
	}
}

// dateSecsMoved says whether n's a time field whose value has seconds
// now, or none, unlike when it was laid out.
func (z *Zero) dateSecsMoved(n *dom.Node) bool {
	f := z.fieldAt(n)
	return f != nil && f.date != "" && dateSecs(n, f.date, z.form.value(f).text) != f.secs
}
