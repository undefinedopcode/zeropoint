package zeropoint

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Dates and times: a month calendar, a field that opens one, and an
// hour-and-minute field.

var (
	IconCalendar = line("M6 5h12a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z", "M4 10h16M8 3v4M16 3v4")
	IconClock    = line("M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18z", "M12 7v5l3 2")
)

// Calendar is a month calendar's state, kept by the app: give it to
// CalendarView (or DatePicker) each frame, and its events to Event, then
// Apply.
type Calendar struct {
	ID        string
	Value     time.Time    // the day picked (zero: none)
	Month     time.Time    // the month shown (zero: Value's, or today's)
	Focus     time.Time    // the day the keyboard's on (zero: Value, or today)
	Min, Max  time.Time    // the first and last days that can be picked (zero: no limit)
	WeekStart time.Weekday // see LocaleWeekStart
	Today     time.Time    // zero: now
	Open      bool         // a DatePicker's calendar is showing

	// Allow, if set, says whether a day can be picked, of those between
	// Min and Max.
	Allow func(day time.Time) bool
	// AutoFocus gives the days the keyboard when the calendar appears.
	AutoFocus bool
	// Weeks picks whole weeks: the one Value's in is marked.
	Weeks bool
	// Title makes the month's name a button (Click with ID+".title"), for
	// the app to offer months and years.
	Title bool
	// MonthName and WeekdayName are a month's name in the heading and a
	// weekday's in the columns ("January 2006" and "Mo" if nil).
	MonthName   func(month time.Time) string
	WeekdayName func(d time.Weekday) string
}

// DateEventKind is what a DateEvent says.
type DateEventKind uint8

const (
	DatePick  DateEventKind = iota // Date was picked
	DateFocus                      // the keyboard moved to Date (perhaps in another month)
	DateMonth                      // show Date's month
	DateOpen                       // a DatePicker opens (Open) or closes
)

// DateEvent is a Calendar's.
type DateEvent struct {
	ID   string
	Kind DateEventKind
	Date time.Time
	Open bool
}

func (DateEvent) isEvent() {}

// day is t's date, at midnight in its location.
func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func monthOf(t time.Time) time.Time {
	y, m, _ := t.Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, t.Location())
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// today is c's today.
func (c *Calendar) today() time.Time {
	if c.Today.IsZero() {
		return day(time.Now())
	}
	return day(c.Today)
}

// shown is the month c shows, and the day its keyboard's on.
func (c *Calendar) shown() (month, focus time.Time) {
	focus = c.Focus
	if focus.IsZero() {
		focus = c.Value
	}
	if focus.IsZero() {
		focus = c.today()
	}
	month = c.Month
	if month.IsZero() {
		month = focus
	}
	return monthOf(month), day(focus)
}

// allowed reports whether d is within c's limits.
func (c *Calendar) allowed(d time.Time) bool {
	return (c.Min.IsZero() || !d.Before(day(c.Min))) && (c.Max.IsZero() || !d.After(day(c.Max))) && (c.Allow == nil || c.Allow(d))
}

// weekOf is the first day of d's week.
func (c *Calendar) weekOf(d time.Time) time.Time {
	return day(d).AddDate(0, 0, -((int(d.Weekday()) - int(c.WeekStart) + 7) % 7))
}

// calSpec is what the toolkit needs of a Calendar, for its keys.
type calSpec struct {
	cal   Calendar
	focus time.Time
}

const dateKey = "2006-01-02"

// CalendarView is c's month: its name with buttons to the months either
// side, the weekdays (from c.WeekStart), and its days, today ringed and
// the one picked filled; days outside Min and Max can't be picked. Click
// a day to pick it. The grid is one tab stop: the arrows move a day or a
// week (into the next month as need be), Page Up and Down a month,
// Home and End to the week's ends, and Enter or Space pick.
func CalendarView(t *Theme, c *Calendar) *El {
	month, focus := c.shown()
	prev := IconButton(t, c.ID+".prev", IconChevronLeft).Size(14).Tooltip("Previous month")
	next := IconButton(t, c.ID+".next", IconChevronRight).Size(14).Tooltip("Next month")
	name := month.Format("January 2006")
	if c.MonthName != nil {
		name = c.MonthName(month)
	}
	title := Text(name).Bold()
	if c.Title {
		title = Row(title, Icon(IconChevronDown, 11).Fg(t.TextDim)).ID(c.ID+".title").Focusable().Gap(4).Align(Center).
			Padding(3, 6).Margin(0, 0, 0, -6).Radius(t.ControlRadius).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background = t.Hover }).FocusVisible(t.focusRing)
	}
	head := Row(title, Spacer(), prev, next).Align(Center).Gap(2)

	grid := Grid([]Track{Fr(1), Fr(1), Fr(1), Fr(1), Fr(1), Fr(1), Fr(1)}).Gap(2).ID(c.ID).Focusable().
		Padding(2).Radius(t.ControlRadius).Border(1, Transparent).Transition(t.Transition).
		Focused(func(s *Style) { s.BorderColor = t.Accent.WithAlpha(0.5) }).widget("calendar-grid")
	for i := range 7 {
		wd := time.Weekday((int(c.WeekStart) + i) % 7)
		wn := wd.String()[:2]
		if c.WeekdayName != nil {
			wn = c.WeekdayName(wd)
		}
		grid.Kids(Text(wn).Size(t.FontSize-2).Fg(t.TextDim).Self(Center).Padding(2, 0))
	}
	start := month.AddDate(0, 0, -((int(month.Weekday()) - int(c.WeekStart) + 7) % 7))
	today := c.today()
	for i := range 42 {
		d := start.AddDate(0, 0, i)
		cell := Row(Text(fmt.Sprint(d.Day()))).Justify(Center).Align(Center).H(Px(30)).Radius(15).
			Key(d.Format(dateKey)).Transition(t.Transition)
		other := d.Month() != month.Month()
		switch {
		case !c.Value.IsZero() && sameDay(d, c.Value):
			cell.Bg(t.Accent).Fg(t.OnAccent()).Bold()
			if t.spec().halo {
				haloLit(cell, t.Accent)
			}
		case c.Weeks && !c.Value.IsZero() && sameDay(c.weekOf(d), c.weekOf(c.Value)):
			cell.Bg(t.Accent.WithAlpha(0.3))
			if t.spec().halo {
				haloSelect(t, cell)
			}
		case other:
			cell.Fg(t.TextDim.WithAlpha(0.55))
		}
		if sameDay(d, today) && cell.style.BorderStopN == 0 {
			cell.Border(1, t.Accent)
		}
		if sameDay(d, focus) {
			cell.Class("calendar-focus")
			if c.Value.IsZero() || !sameDay(d, c.Value) {
				cell.Bg(t.Accent.WithAlpha(0.18))
			}
		}
		if c.allowed(d) {
			cell.ID(c.ID + "\x00" + d.Format(dateKey)).Cursor(CursorPointer).
				Hover(func(s *Style) {
					if s.Background.A == 0 {
						s.Background = t.Hover
					}
				})
			cell.role, cell.optOf, cell.optValue = roleCalDay, c.ID, d.Format(dateKey)
		} else {
			cell.Opacity(0.3)
		}
		grid.Kids(cell.widget("calendar-day"))
	}
	if c.AutoFocus {
		grid.AutoFocus()
	}
	grid.role, grid.cal = roleCalendar, &calSpec{cal: *c, focus: focus}
	return Col(head, grid).Gap(6).W(Px(260)).widget("calendar")
}

// calendarKey moves a focused calendar's day.
func (w *Window) calendarKey(f *node, k Key, mods Mods) bool {
	sp := f.el.cal
	if sp == nil || mods&(ModCtrl|ModAlt|ModSuper) != 0 {
		return false
	}
	c, d := &sp.cal, sp.focus
	to := d
	switch k {
	case KeyLeft:
		to = d.AddDate(0, 0, -1)
	case KeyRight:
		to = d.AddDate(0, 0, 1)
	case KeyUp:
		to = d.AddDate(0, 0, -7)
	case KeyDown:
		to = d.AddDate(0, 0, 7)
	case KeyPageUp:
		to = d.AddDate(0, -1, 0)
		if mods&ModShift != 0 {
			to = d.AddDate(-1, 0, 0)
		}
	case KeyPageDown:
		to = d.AddDate(0, 1, 0)
		if mods&ModShift != 0 {
			to = d.AddDate(1, 0, 0)
		}
	case KeyHome:
		to = d.AddDate(0, 0, -((int(d.Weekday()) - int(c.WeekStart) + 7) % 7))
	case KeyEnd:
		to = d.AddDate(0, 0, 6-(int(d.Weekday())-int(c.WeekStart)+7)%7)
	case KeyEnter, keyKPEnter, keySpace:
		if c.allowed(d) {
			w.emit(DateEvent{ID: c.ID, Kind: DatePick, Date: d})
		}
		return true
	default:
		return false
	}
	// Not past the limits.
	if !c.Min.IsZero() && to.Before(day(c.Min)) {
		to = day(c.Min)
	}
	if !c.Max.IsZero() && to.After(day(c.Max)) {
		to = day(c.Max)
	}
	if !sameDay(to, d) {
		sp.focus = to
		w.emit(DateEvent{ID: c.ID, Kind: DateFocus, Date: to})
	}
	return true
}

// Event reads ev as c's, if it is: a day clicked, the month buttons, a
// DatePicker's field clicked, or its calendar dismissed.
func (c *Calendar) Event(ev Event) (DateEvent, bool) {
	switch e := ev.(type) {
	case DateEvent:
		return e, e.ID == c.ID
	case Click:
		month, _ := c.shown()
		switch e.ID {
		case c.ID + ".prev":
			return DateEvent{ID: c.ID, Kind: DateMonth, Date: month.AddDate(0, -1, 0)}, true
		case c.ID + ".next":
			return DateEvent{ID: c.ID, Kind: DateMonth, Date: month.AddDate(0, 1, 0)}, true
		case c.ID + ".field":
			return DateEvent{ID: c.ID, Kind: DateOpen, Open: !c.Open}, true
		}
	case Dismiss:
		if e.ID == c.ID+".field" && c.Open {
			return DateEvent{ID: c.ID, Kind: DateOpen}, true
		}
	}
	return DateEvent{}, false
}

// Apply updates c as e says. Picking a day closes a DatePicker's calendar.
func (c *Calendar) Apply(e DateEvent) {
	switch e.Kind {
	case DatePick:
		c.Value, c.Focus, c.Month, c.Open = e.Date, e.Date, monthOf(e.Date), false
	case DateFocus:
		c.Focus, c.Month = e.Date, monthOf(e.Date)
	case DateMonth:
		c.Month = monthOf(e.Date)
		_, f := c.shown()
		// The keyboard's day comes along: the same day of that month.
		d := min(f.Day(), daysIn(c.Month))
		c.Focus = time.Date(c.Month.Year(), c.Month.Month(), d, 0, 0, 0, 0, c.Month.Location())
	case DateOpen:
		c.Open = e.Open
		if e.Open { // shows the value's month
			c.Month, c.Focus = time.Time{}, time.Time{}
		}
	}
}

func daysIn(month time.Time) int {
	return monthOf(month).AddDate(0, 1, -1).Day()
}

// DatePicker is a field showing c's day (in layout's form, "Mon 2 Jan
// 2006" if ""), or placeholder; clicking it opens c in a popover, its
// days taking the keyboard. Picking one, Escape or a press elsewhere
// closes it. Its events are c's.
func DatePicker(t *Theme, c *Calendar, layout, placeholder string) *El {
	if layout == "" {
		layout = "Mon 2 Jan 2006"
	}
	label := Text(placeholder).Fg(t.TextDim)
	if !c.Value.IsZero() {
		label = Text(c.Value.Format(layout))
	}
	field := Row(Icon(IconCalendar, 15).Fg(t.TextDim), label.Grow(1).MinW(Px(0)).Ellipsis(), Icon(IconChevronDown, 12).Fg(t.TextDim)).
		ID(c.ID+".field").Focusable().Gap(8).Align(Center).H(Px(32)).Padding(0, 10).W(Px(220)).
		Radius(t.ControlRadius).Bg(t.Surface).Border(1, t.Border).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.BorderColor = t.Accent.WithAlpha(0.6) }).
		Focused(func(s *Style) { s.BorderColor = t.Accent }).widget("date-picker")
	if t.spec().halo {
		haloFace(t, field).Focused(t.focusRing)
	}
	cal := CalendarView(t, c)
	cal.kids[1].AutoFocus() // the days take the keyboard
	if t.spec().halo {
		return field.Popover(c.Open, haloPanel(t, Col(cal).Padding(12)).Radius(12))
	}
	return field.Popover(c.Open, Col(cal).Padding(12).Bg(t.Surface).Border(1, t.Border).Radius(10).
		Shadow(Shadow{Y: 8, Blur: 28, Color: Hex("#000000").WithAlpha(0.45)}))
}

// LocaleWeekStart is the day weeks start on where the locale ($LC_ALL,
// $LC_TIME or $LANG) is, as the Unicode CLDR has it: Sunday in the US,
// Canada, Japan, China, Israel and others, Saturday in parts of the
// Middle East, Monday elsewhere (ISO).
func LocaleWeekStart() time.Weekday {
	for _, v := range []string{"LC_ALL", "LC_TIME", "LANG"} {
		if l := os.Getenv(v); l != "" {
			return weekStartFor(l)
		}
	}
	return time.Monday
}

// weekStartFor is the week start for a locale such as "en_US.UTF-8".
func weekStartFor(locale string) time.Weekday {
	locale, _, _ = strings.Cut(locale, ".")
	locale, _, _ = strings.Cut(locale, "@")
	_, region, _ := strings.Cut(locale, "_")
	switch region {
	case "US", "CA", "MX", "BR", "JP", "KR", "TW", "HK", "IL", "PH", "IN", "ZA", "AU", "SA", "PE", "CO", "VE", "CN", "PT", "SG", "GT", "HN", "PA", "PR", "DO", "SV", "NI", "TH", "ID", "PK", "KE":
		return time.Sunday
	case "AE", "AF", "BH", "DZ", "EG", "IQ", "IR", "JO", "KW", "LY", "OM", "QA", "SD", "SY":
		return time.Saturday
	}
	return time.Monday
}

// TimeChanged reports a TimeInput's new time.
type TimeChanged struct {
	ID     string
	Hour   int
	Minute int
}

func (TimeChanged) isEvent() {}

// timeSpec is a TimeInput's time, for its keys.
type timeSpec struct {
	id   string
	h, m int
	step int // minutes
}

// TimeInput is an hour and minute (24-hour) as two parts, each one tab
// stop: ↑↓ (and a mouse wheel over it) step it, wrapping; typing digits
// sets it (two, or one that can't start a two-digit one, moving on to
// the minutes); ← → and : move between them. Changes send TimeChanged
// for the app to keep. Minutes step by step (1 if 0).
func TimeInput(t *Theme, id string, hour, minute, step int) *El {
	if step <= 0 {
		step = 1
	}
	sp := &timeSpec{id: id, h: hour, m: minute, step: step}
	seg := func(part string, v int) *El {
		e := Text(fmt.Sprintf("%02d", v)).Mono().ID(id+"."+part).Focusable().Padding(2, 4).Radius(4).
			Transition(t.Transition).
			Hover(func(s *Style) { s.Background = t.Hover }).
			Focused(func(s *Style) { s.Background, s.Foreground = t.Accent.WithAlpha(0.35), t.Text }).widget("time-part")
		e.role, e.optOf, e.optValue, e.clock = roleTimePart, id, part, sp
		return e
	}
	e := Row(Icon(IconClock, 15).Fg(t.TextDim).Margin(0, 6, 0, 0), seg("h", hour), Text(":").Fg(t.TextDim), seg("m", minute)).
		ID(id).Align(Center).H(Px(32)).Padding(0, 8).Radius(t.ControlRadius).Bg(t.Surface).Border(1, t.Border).
		Shrink(0).Self(Start).widget("time-input")
	if t.spec().halo {
		haloField(t, e)
	}
	return e
}

// timeKey handles a TimeInput part's keys.
func (w *Window) timeKey(f *node, k Key, text string, mods Mods) bool {
	sp := f.el.clock
	if sp == nil || mods&(ModCtrl|ModAlt|ModSuper) != 0 {
		return false
	}
	hourPart := f.el.optValue == "h"
	other := func() *node {
		p := "m"
		if !hourPart {
			p = "h"
		}
		return w.byID(sp.id + "." + p)
	}
	switch {
	case k == KeyUp || k == KeyDown:
		dir := 1
		if k == KeyDown {
			dir = -1
		}
		w.timeStep(f, dir)
		return true
	case k == KeyLeft || k == KeyRight || text == ":" || text == ".":
		if o := other(); o != nil && (k != KeyLeft || !hourPart) && (k != KeyRight || hourPart) && (text == "" || hourPart) {
			w.setFocus(o)
		}
		return true
	case len(text) == 1 && text[0] >= '0' && text[0] <= '9':
		dgt := int(text[0] - '0')
		now := time.Now()
		limit := 23
		if !hourPart {
			limit = 59
		}
		v := dgt
		second := f.typed != "" && now.Sub(f.typedAt) < 1500*time.Millisecond
		if second {
			v = (int(f.typed[0]-'0'))*10 + dgt
			if v > limit {
				v = dgt
				second = false
			}
		}
		f.typed, f.typedAt = text, now
		done := second || dgt*10 > limit // no two-digit value starts with it
		if done {
			f.typed = ""
		}
		w.timeSet(sp, hourPart, v)
		if done && hourPart {
			if o := other(); o != nil {
				w.setFocus(o)
			}
		}
		return true
	}
	return false
}

// timeStep steps part f by dir (minutes by the step), wrapping.
func (w *Window) timeStep(f *node, dir int) {
	sp := f.el.clock
	f.typed = ""
	if f.el.optValue == "h" {
		w.timeSet(sp, true, (sp.h+dir+24)%24)
		return
	}
	m := (sp.m/sp.step)*sp.step + dir*sp.step
	if sp.m%sp.step != 0 && dir < 0 {
		m += sp.step
	}
	w.timeSet(sp, false, (m+60)%60)
}

func (w *Window) timeSet(sp *timeSpec, hour bool, v int) {
	if hour {
		sp.h = v
	} else {
		sp.m = v
	}
	w.emit(TimeChanged{ID: sp.id, Hour: sp.h, Minute: sp.m})
}

// wheelTime steps the TimeInput part under the pointer; it reports
// whether there was one.
func (w *Window) wheelTime(dy float32) bool {
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if n := w.hoverPath[i]; n.el.role == roleTimePart && n.el.clock != nil {
			dir := 1
			if dy > 0 {
				dir = -1
			}
			w.timeStep(n, dir)
			return true
		}
	}
	return false
}
