package zeropoint

import (
	"testing"
	"time"
)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestCalendar(t *testing.T) {
	th := &DarkTheme
	c := &Calendar{ID: "cal", Today: date(2026, 12, 1), Min: date(2026, 11, 20), Max: date(2027, 2, 10), WeekStart: time.Monday}
	h := newHarness(t, Col(CalendarView(th, c)))
	feed := func() {
		for _, ev := range h.events() {
			if e, ok := c.Event(ev); ok {
				c.Apply(e)
			}
		}
		h.show(Col(CalendarView(th, c)))
	}
	// December 2026 starts on a Tuesday: Monday 30 November comes first.
	g := h.node("cal")
	if first := g.kids[7].el.key; first != "2026-11-30" {
		t.Fatalf("first day %s", first)
	}
	if h.has("cal\x002026-11-19") || !h.has("cal\x002026-11-30") {
		t.Fatal("before Min pickable, or the days in the month before not")
	}
	h.click(h.node("cal\x002026-12-15"))
	feed()
	if !sameDay(c.Value, date(2026, 12, 15)) || h.w.focus != h.node("cal") {
		t.Fatalf("click: %v", c.Value)
	}
	// Keys: → a day, ↓ a week, Page Down a month, Home/End the week's
	// ends, Enter picks.
	for _, k := range []Key{KeyRight, KeyDown, KeyPageDown} {
		h.key(k, "", 0)
		feed()
	}
	if !sameDay(c.Focus, date(2027, 1, 23)) || c.Month.Month() != time.January {
		t.Fatalf("keys: focus %v month %v", c.Focus, c.Month)
	}
	h.key(KeyHome, "", 0)
	feed()
	if !sameDay(c.Focus, date(2027, 1, 18)) || c.Focus.Weekday() != time.Monday {
		t.Fatalf("home: %v", c.Focus)
	}
	h.key(KeyEnd, "", 0)
	feed()
	if c.Focus.Weekday() != time.Sunday {
		t.Fatalf("end: %v", c.Focus)
	}
	h.key(KeyPageDown, "", 0) // past Max: stops there
	feed()
	if !sameDay(c.Focus, date(2027, 2, 10)) {
		t.Fatalf("max: %v", c.Focus)
	}
	h.key(KeyEnter, "", 0)
	feed()
	if !sameDay(c.Value, date(2027, 2, 10)) {
		t.Fatalf("enter: %v", c.Value)
	}
	// The month buttons.
	h.click(h.node("cal.prev"))
	feed()
	if c.Month.Month() != time.January || c.Focus.Month() != time.January {
		t.Fatalf("prev: %v %v", c.Month, c.Focus)
	}
	// Sunday-first weeks.
	c.WeekStart = time.Sunday
	h.show(Col(CalendarView(th, c)))
	if first := h.node("cal").kids[7].el.key; first != "2026-12-27" {
		t.Fatalf("sunday first: %s", first)
	}
}

func TestDatePicker(t *testing.T) {
	th := &DarkTheme
	c := &Calendar{ID: "due", Today: date(2026, 12, 1)}
	view := func() *El { return Col(DatePicker(th, c, "", "Pick a day")) }
	h := newHarness(t, view())
	feed := func() {
		for _, ev := range h.events() {
			if e, ok := c.Event(ev); ok {
				c.Apply(e)
			}
		}
		h.show(view())
	}
	h.click(h.node("due.field"))
	feed()
	if !c.Open || h.w.focus == nil || h.w.focus.el.id != "due" {
		t.Fatalf("open %v, focus %v", c.Open, h.w.focus)
	}
	h.key(KeyRight, "", 0)
	feed()
	h.key(KeyEnter, "", 0)
	feed()
	if c.Open || !sameDay(c.Value, date(2026, 12, 2)) {
		t.Fatalf("picked: open %v, %v", c.Open, c.Value)
	}
	h.click(h.node("due.field"))
	feed()
	h.key(KeyEscape, "", 0)
	feed()
	if c.Open {
		t.Fatal("Escape")
	}
}

func TestTimeInput(t *testing.T) {
	th := &DarkTheme
	hr, mn := 9, 30
	view := func() *El { return Col(TimeInput(th, "at", hr, mn, 5)) }
	h := newHarness(t, view())
	feed := func() {
		for _, ev := range h.events() {
			if e, ok := ev.(TimeChanged); ok {
				hr, mn = e.Hour, e.Minute
			}
		}
		h.show(view())
	}
	h.click(h.node("at.h"))
	h.key(KeyUp, "", 0)
	feed()
	if hr != 10 {
		t.Fatalf("up: %d", hr)
	}
	hr = 23
	h.show(view())
	h.key(KeyUp, "", 0) // wraps
	feed()
	if hr != 0 {
		t.Fatalf("wrap: %d", hr)
	}
	// Typing "1" "4": 14, and on to the minutes; "7" alone there: 07.
	h.key(Key('1'), "1", 0)
	h.key(Key('4'), "4", 0)
	feed()
	if hr != 14 || h.w.focus.el.id != "at.m" {
		t.Fatalf("typed: %d, focus %s", hr, h.w.focus.el.id)
	}
	h.key(Key('7'), "7", 0)
	feed()
	if mn != 7 {
		t.Fatalf("minutes: %d", mn)
	}
	// Minutes step by 5, from 07 to 10 and back to 05.
	h.key(KeyUp, "", 0)
	feed()
	if mn != 10 {
		t.Fatalf("step: %d", mn)
	}
	h.key(KeyDown, "", 0)
	h.key(KeyDown, "", 0)
	feed()
	if mn != 0 {
		t.Fatalf("down: %d", mn)
	}
	h.key(KeyDown, "", 0)
	feed()
	if mn != 55 {
		t.Fatalf("wrap down: %d", mn)
	}
	h.key(KeyLeft, "", 0)
	if h.w.focus.el.id != "at.h" {
		t.Fatal("left")
	}
	// "3" for hours can't start 30+: 03 at once.
	h.key(Key('3'), "3", 0)
	feed()
	if hr != 3 || h.w.focus.el.id != "at.m" {
		t.Fatalf("3: %d", hr)
	}
}

func TestWeekStart(t *testing.T) {
	for loc, want := range map[string]time.Weekday{"en_US.UTF-8": time.Sunday, "en_GB.UTF-8": time.Monday, "de_DE": time.Monday, "ja_JP.UTF-8": time.Sunday, "ar_EG.UTF-8": time.Saturday, "C": time.Monday, "en_AU.UTF-8@euro": time.Sunday} {
		if got := weekStartFor(loc); got != want {
			t.Errorf("%s: %v", loc, got)
		}
	}
}

// A FieldBox is one tab stop: a press on something in it gives it the
// keyboard, and its keys are the app's.
func TestFieldBox(t *testing.T) {
	th, open := &DarkTheme, false
	view := func() *El {
		return Col(FieldBox(th, "f", Text("05").ID("f.d"), Text("/"), Text("2027").ID("f.y")).
			Popover(open, Col(CalendarView(th, &Calendar{ID: "f.cal", Today: date(2026, 12, 1), Title: true, AutoFocus: open})).Padding(20).Bg(th.Surface)))
	}
	h := newHarness(t, view())
	h.click(h.node("f.y"))
	if f := h.w.focus; f == nil || f.el.id != "f" {
		t.Fatalf("focus %v", f)
	}
	clicks := 0
	count := func() {
		for _, ev := range h.events() {
			switch e := ev.(type) {
			case Click:
				if e.ID != "f.y" {
					t.Errorf("click on %s", e.ID)
				}
				clicks++
			case KeyPress:
				t.Errorf("a key went on: %v", e)
			}
		}
	}
	count()
	h.key(KeyEnter, "", 0)
	h.key(Key(' '), " ", 0)
	h.key(KeyDown, "", 0)
	if count(); clicks != 1 {
		t.Errorf("%d clicks", clicks)
	}
	// Its popover's: a day pressed gives the calendar the keyboard, and
	// closed it's the field's again.
	open = true
	h.show(view())
	h.click(h.node("f.cal\x002026-12-15"))
	if f := h.w.focus; f == nil || f.el.id != "f.cal" {
		t.Errorf("focus after a day: %v", f)
	}
	open = false
	h.show(view())
	if f := h.w.focus; f == nil || f.el.id != "f" {
		t.Errorf("focus after it closed: %v", f)
	}
}
