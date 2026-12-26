package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

func TestDateLocales(t *testing.T) {
	show := func(tag, typ string, secs int, value string) string {
		l := dateLocaleFor(tag)
		v := readDate(typ, value, l)
		out := ""
		for _, p := range l.parts(typ, secs) {
			if p.kind == 0 {
				out += p.lit
			} else if x, ok := v[p.kind]; ok {
				out += l.text(p.kind, x)
			} else {
				out += l.empty(p.kind, typ)
			}
		}
		return out
	}
	for _, c := range []struct {
		tag, typ string
		secs     int
		v, want  string
	}{
		{"en-US", "date", 0, "2027-01-05", "01/05/2027"}, {"en-US", "date", 0, "", "mm/dd/yyyy"},
		{"en-GB", "date", 0, "2027-01-05", "05/01/2027"}, {"en-CA", "date", 0, "2027-01-05", "2027-01-05"},
		{"de", "date", 0, "", "tt.mm.jjjj"}, {"de", "date", 0, "0033-12-05", "05.12.0033"},
		{"en-US", "time", 0, "00:05", "12:05 AM"}, {"en-US", "time", 0, "12:05", "12:05 PM"}, {"en-GB", "time", 0, "14:05", "14:05"},
		{"en-US", "time", 0, "", "--:-- --"}, {"en-US", "time", 2, "14:05:09.5", "02:05:09.500 PM"},
		{"en-GB", "datetime-local", 0, "2027-01-05T14:05", "05/01/2027, 14:05"},
		{"en-US", "month", 0, "2027-01", "January 2027"}, {"en-US", "month", 0, "", "--------- ----"}, {"ja", "month", 0, "2027-01", "2027年01月"},
		{"en-US", "week", 0, "2027-W02", "Week 02, 2027"}, {"en-US", "week", 0, "", "Week --, ----"},
		{"xx", "date", 0, "12027-01-05", "01/05/12027"},
	} {
		if got := show(c.tag, c.typ, c.secs, c.v); got != c.want {
			t.Errorf("%s %s %q: %q, want %q", c.tag, c.typ, c.v, got, c.want)
		}
	}
	for _, tag := range intlLocales() { // (all have what's needed)
		l := dateLocaleFor(tag)
		for typ, n := range map[string]int{"date": 3, "month": 2, "week": 2, "time": 2, "datetime-local": 5} {
			if l.h12 && strings.Contains(typ, "time") {
				n++
			}
			if got := len(editable(l.parts(typ, 0))); got != n {
				t.Errorf("%s %s: %d parts, want %d", tag, typ, got, n)
			}
		}
	}
}

// dateField is a page of one field, in locale tag, with the keyboard; what
// it tells the page is in log.
func dateField(t *testing.T, tag, attrs string) (z *Zero, f *zfield, keys func(string)) {
	t.Helper()
	z = scripted(t, onePage(`<!doctype html><form id=fm><input id=d `+attrs+`></form><input id=after><script>
var log = [];
for (const k of ["input", "change", "focus", "blur", "click"]) d.addEventListener(k, () => log.push(k + ":" + d.value));
fm.onsubmit = (e) => { e.preventDefault(); log.push("submit"); };
</script>`), "https://e.com/")
	z.form.dates = dateLocaleFor(tag)
	for _, x := range z.form.fields {
		if x.date != "" {
			f = x
		}
	}
	z.ControlEvent(zp.FocusMoved{ID: f.id})
	named := map[string]zp.WebKey{"<up>": {Key: zp.KeyUp}, "<down>": {Key: zp.KeyDown}, "<left>": {Key: zp.KeyLeft}, "<right>": {Key: zp.KeyRight},
		"<bs>": {Key: zp.KeyBackspace}, "<tab>": {Key: zp.KeyTab}, "<back>": {Key: zp.KeyTab, Mods: zp.ModShift}, "<enter>": {Key: zp.KeyEnter},
		"<esc>": {Key: zp.KeyEscape}, "<open>": {Key: zp.KeyDown, Mods: zp.ModAlt}}
	keys = func(s string) {
		for s != "" {
			k := zp.WebKey{Key: zp.Key(s[0]), Text: s[:1]}
			n := 1
			if s[0] == '<' {
				n = strings.IndexByte(s, '>') + 1
				k = named[s[:n]]
			}
			s = s[n:]
			k.Pressed = true
			z.ControlKey(f.id, k)
		}
	}
	return z, f, keys
}

func TestDateTyping(t *testing.T) {
	for _, c := range []struct{ tag, attrs, keys, want string }{
		{"en-US", `type=date`, "01052027", "2027-01-05"},
		{"en-US", `type=date`, "1/5/2027", "2027-01-05"},
		{"en-US", `type=date`, "452027", "2027-04-05"}, // (4 and 5 start no longer number)
		{"en-GB", `type=date`, "05012027", "2027-01-05"},
		{"en-CA", `type=date max=2030-01-01`, "20270105", "2027-01-05"},
		{"en-CA", `type=date`, "2027-0105", "2027-01-05"},
		{"en-US", `type=date`, "0230", ""},
		{"en-US", `type=date`, "02302027", ""}, // no such day
		{"en-US", `type=date value=2027-01-31`, "<up>", ""},
		{"en-US", `type=date value=2027-01-31`, "<down>", "2027-12-31"},
		{"en-US", `type=date value=2027-01-05`, "<right><up><up>", "2027-01-07"},
		{"en-US", `type=date value=2027-01-05`, "<right><bs>", ""},
		{"en-US", `type=date value=2027-01-05`, "<right><bs>9", "2027-01-09"},
		{"en-US", `type=date value=2027-01-05 readonly`, "<up>12", "2027-01-05"},
		{"en-US", `type=time`, "0205p", "14:05"},
		{"en-US", `type=time`, "1205a", "00:05"},
		{"en-GB", `type=time`, "1405", "14:05"},
		{"en-GB", `type=time`, "9:5", "09:05"},
		{"en-GB", `type=time step=1`, "140500", "14:05:00"},
		{"en-GB", `type=time step=900 value=10:15`, "<tab><up>", "10:30"},
		{"en-GB", `type=time step=900 value=10:15`, "<tab><down><down>", "10:45"},
		{"en-GB", `type=time value=23:15`, "<up>", "00:15"},
		{"en-GB", `type=time value=10:15:07.250`, "<up>", "11:15:07.250"},
		{"en-US", `type=month`, "ju<right>2027", "2027-06"},
		{"en-US", `type=month`, "jj<right>2027", "2027-06"},
		{"en-US", `type=month`, "7<right>2027", "2027-07"},
		{"en-US", `type=week`, "522027", "2027-W52"},
		{"en-US", `type=week`, "532027", ""},
		{"en-GB", `type=datetime-local`, "0501<right>", ""},
		{"en-GB", `type=datetime-local max=2030-01-01T00:00`, "050120271405", "2027-01-05T14:05"},
	} {
		z, _, keys := dateField(t, c.tag, c.attrs)
		keys(c.keys)
		if got := eval(t, z, `d.value`); got != c.want {
			t.Errorf("%s %s, %s: %q, want %q", c.tag, c.attrs, c.keys, got, c.want)
		}
	}
}

func TestDateEvents(t *testing.T) {
	z, f, keys := dateField(t, "en-US", `type=date name=d required`)
	eval(t, z, `log.length = 0`)
	keys("0105")
	if got := eval(t, z, `log + "|" + d.validity.badInput + d.validity.valueMissing + d.matches(":invalid")`); got != "|truetruetrue" {
		t.Errorf("half typed: %s", got)
	}
	keys("20")
	want := "input:0002-01-05,change:0002-01-05,input:0020-01-05,change:0020-01-05"
	if got := eval(t, z, `log + "|" + d.validity.valid`); got != want+"|true" {
		t.Errorf("typed: %s\nwant %s", got, want)
	}
	keys("<enter>")
	if got := eval(t, z, `log[log.length - 1]`); got != "submit" {
		t.Errorf("Enter: %s", got)
	}
	// A script's value shows, and "" empties what's half typed.
	eval(t, z, `d.value = "2030-02-03"; 0`)
	if v := z.form.dateOf(f).vals; v[partYear] != 2030 || v[partDay] != 3 {
		t.Errorf("set by a script: %v", v)
	}
	keys("<bs>")
	eval(t, z, `d.value = ""; 0`)
	if v := z.form.dateOf(f).vals; len(v) != 0 {
		t.Errorf("emptied by a script: %v", v)
	}
	// Tab goes through the parts, then on; back again to the last.
	z.form.dateOf(f).at = 0
	keys("<tab><tab>")
	if eval(t, z, `document.activeElement.id`) != "d" || z.form.dateOf(f).at != 2 {
		t.Error("Tab left early")
	}
	keys("<tab>")
	if got := eval(t, z, `document.activeElement.id`); got != "after" {
		t.Errorf("Tab from the last part: %s", got)
	}
	z.tab(true)
	if eval(t, z, `document.activeElement.id`) != "d" || z.form.dateOf(f).at != 2 {
		t.Error("back to the last part")
	}
}

func TestDatePicker(t *testing.T) {
	z, f, keys := dateField(t, "en-US", `type=date value=2027-01-05 min=2027-01-03 max=2028-06-10`)
	st := func() *dateState { return z.form.dateOf(f) }
	click := func(sub string) { z.ControlEvent(zp.Click{ID: f.id + sub}) }
	click(".p2")
	if st().at != 2 || st().open {
		t.Error("a part clicked")
	}
	click(".open")
	z.ControlEvent(zp.FocusMoved{ID: f.id + ".cal"}) // (the calendar has the keyboard: the field's still the page's focus)
	if !st().open || eval(t, z, `document.activeElement.id + log.includes("blur:2027-01-05")`) != "dfalse" {
		t.Error("the button")
	}
	c := z.form.calendar(f)
	if d := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC); c.Allow(d) || !c.Allow(d.AddDate(0, 0, 1)) {
		t.Error("min")
	}
	click(".cal.next")
	click(".cal.title")
	click(".cal.title")
	click(".cal.Y2028")
	click(".cal.M4")
	if m := st().month; st().view != viewDays || m.Year() != 2028 || m.Month() != 4 {
		t.Errorf("at %v, %v", m, st().view)
	}
	z.ControlEvent(zp.DateEvent{ID: f.id + ".cal", Kind: zp.DatePick, Date: time.Date(2028, 4, 9, 0, 0, 0, 0, time.UTC)})
	if got := eval(t, z, `d.value + log.slice(-2)`); got != "2028-04-09input:2028-04-09,change:2028-04-09" || st().open {
		t.Errorf("picked: %s", got)
	}
	keys("<open>")
	z.ControlEvent(zp.Dismiss{ID: f.id})
	if st().open {
		t.Error("dismissed")
	}
	click(".open")
	click(".clear")
	if got := eval(t, z, `d.value`); got != "" || st().open {
		t.Errorf("cleared: %s", got)
	}

	z, f, _ = dateField(t, "en-US", `type=datetime-local step=900`)
	click(".open")
	z.ControlEvent(zp.DateEvent{ID: f.id + ".cal", Kind: zp.DatePick, Date: time.Date(2028, 4, 9, 0, 0, 0, 0, time.UTC)})
	z.ControlEvent(zp.Selected{ID: f.id + ".th", Value: "2"})
	z.ControlEvent(zp.Selected{ID: f.id + ".tm", Value: "45"})
	z.ControlEvent(zp.Selected{ID: f.id + ".ta", Value: "1"})
	if got := eval(t, z, `d.value`); got != "2028-04-09T14:45" || !st().open {
		t.Errorf("a day and time: %s", got)
	}
	for typ, want := range map[string]string{"week": "2028-W14", "month": "2028-04"} {
		z, f, _ = dateField(t, "en-US", `type=`+typ+` value=`+map[string]string{"week": "2028-W02", "month": "2028-01"}[typ])
		click(".open")
		if typ == "month" {
			click(".cal.M4")
		} else {
			z.ControlEvent(zp.DateEvent{ID: f.id + ".cal", Kind: zp.DatePick, Date: time.Date(2028, 4, 9, 0, 0, 0, 0, time.UTC)})
		}
		if got := eval(t, z, `d.value`); got != want {
			t.Errorf("%s: %s, want %s", typ, got, want)
		}
	}
}

// A script opens the picker, but only as the user presses something; and
// a page's own button (its indicator stretched over the field) does.
func TestShowPicker(t *testing.T) {
	z, f, _ := dateField(t, "en-US", `type=date`)
	z.activeUntil = time.Time{}
	if got := eval(t, z, `try { d.showPicker(); "ran" } catch (e) { e.name }`); got != "NotAllowedError" || z.form.dateOf(f).open {
		t.Errorf("unasked: %s", got)
	}
	z.userActivated()
	if got := eval(t, z, `try { d.showPicker(); "ran" } catch (e) { e.name }`); got != "ran" || !z.form.dateOf(f).open {
		t.Errorf("asked: %s", got)
	}
	z = scripted(t, onePage(`<!doctype html><style>#d::-webkit-calendar-picker-indicator { position: absolute; inset: 0; opacity: 0 }
#e::-webkit-calendar-picker-indicator { display: none }</style><input id=d type=date><input id=e type=date>`), "https://e.com/")
	f = z.form.fields[0]
	z.ControlEvent(zp.Click{ID: f.id + ".p1"})
	if !z.form.dateOf(f).open {
		t.Error("stretched")
	}
	if !indicatorOf(z.form.fields[1].n).none {
		t.Error("none")
	}
}
