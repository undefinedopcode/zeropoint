package web

// What text controls and inputs have beyond their value: selection
// (selectionStart and the rest, setRangeText), the numeric and date views
// of the value, stepping, labels, validation's answers, and the
// attributes they reflect. The selection is shared with the toolkit's
// control: where the user's caret is (SelectionChanged), or where a
// script put it (which moves the control's caret: selectIn), else
// the end of the value.

import (
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// textSel is a control's selection, in UTF-16 units (as scripts count),
// or in runes when the user made it (runes: the toolkit counts so, and
// its text may reach the page after its caret does).
type textSel struct {
	start, end int
	dir        string
	runes      bool
}

// runesToU16 is where rune offset i in s is in UTF-16 units.
func runesToU16(s string, i int) int {
	n := 0
	for _, r := range s {
		if i <= 0 {
			break
		}
		i--
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// u16ToRunes is where UTF-16 offset i in s is in runes.
func u16ToRunes(s string, i int) int {
	n := 0
	for _, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if i < w {
			break
		}
		i -= w
		n++
	}
	return n
}

// userSelected notes the user's caret and selection in a field's control
// (runes), and tells the page as browsers do: selectionchange, and select
// for a new selection of something.
func (e *scriptEnv) userSelected(n *dom.Node, anchor, caret int) {
	if e.textSels == nil {
		e.textSels = map[*dom.Node]*textSel{}
	}
	start, end, dir := min(anchor, caret), max(anchor, caret), "forward"
	if caret < anchor {
		dir = "backward"
	} else if caret == anchor {
		dir = noDirection
	}
	old := e.textSels[n]
	if old != nil && old.runes && old.start == start && old.end == end && old.dir == dir {
		return
	}
	e.textSels[n] = &textSel{start, end, dir, true}
	e.selEvents(n, start != end && (old == nil || old.start != start || old.end != end))
}

// selEvents queues select at a text control if something new is
// selected, and selectionchange unless one is already on its way (they
// coalesce, as in browsers).
func (e *scriptEnv) selEvents(n *dom.Node, selected bool) {
	if selected {
		e.post(func() { e.uiEvent(n, "Event", "select", true, false, nil) })
	}
	if o := e.envOf(n); n.RootOf().IsShadowRoot() {
		o.selectionChanged() // (the document's told)
		return
	}
	if e.selChanging == nil {
		e.selChanging = map[*dom.Node]bool{}
	}
	if e.selChanging[n] {
		return
	}
	e.selChanging[n] = true
	e.post(func() {
		delete(e.selChanging, n)
		e.uiEvent(n, "Event", "selectionchange", true, false, nil)
	})
}

// selectable says whether n has a text selection (selectionStart is null
// for the rest).
func selectable(n *dom.Node) bool {
	if n.Is(atom.Textarea) {
		return true
	}
	if !n.Is(atom.Input) {
		return false
	}
	return selectableType(inputType(n))
}

func selectableType(t string) bool {
	switch t {
	case "text", "search", "url", "tel", "password":
		return true
	}
	return false
}

// inputType is an <input>'s type, as its type property gives it.
func inputType(n *dom.Node) string {
	t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	switch t {
	case "hidden", "text", "search", "tel", "url", "email", "password", "date", "month", "week", "time",
		"datetime-local", "number", "range", "color", "checkbox", "radio", "file", "submit", "image", "reset", "button":
		return t
	}
	return "text"
}

// noDirection is the direction of a selection that has none: Chrome's are
// all forward or backward but on a Mac.
var noDirection = map[bool]string{true: "none", false: "forward"}[runtime.GOOS == "darwin"]

// wrappedText is textarea n's value as its form sends it: broken into
// lines no longer than its cols, if it wraps hard.
func wrappedText(n *dom.Node, v string) string {
	if dom.LowerASCII(n.Attr("wrap")) != "hard" {
		return v
	}
	cols := 20
	if i, ok := parseHTMLInt(n.Attr("cols")); ok && i > 0 {
		cols = int(i)
	}
	lines := strings.Split(v, "\n")
	for i, l := range lines {
		var out []string
		rest := []rune(l)
		for {
			at, end := 0, 0 // where it may break, and does
			for k, r := range rest {
				if r == ' ' {
					at = k + 1 // (after the spaces, which may hang over)
				} else if k >= cols {
					if end = at; end == 0 {
						end = cols // (a word longer than the line)
					}
					break
				}
			}
			if end == 0 {
				break
			}
			out, rest = append(out, string(rest[:end])), rest[end:]
		}
		lines[i] = strings.Join(append(out, string(rest)), "\n")
	}
	return strings.Join(lines, "\n")
}

// ulong is v as WebIDL's unsigned long (-1 is the largest).
func ulong(v js.Value) int { return int(uint32(toInt32(v.ToNumber()))) }

func u16len(s string) int { return len(utf16.Encode([]rune(s))) }

func (e *scriptEnv) setupInput() {
	vm := e.vm
	in, ta := e.protos["HTMLInputElement"], e.protos["HTMLTextAreaElement"]
	if in == nil || ta == nil {
		return
	}
	if e.textSels == nil {
		e.textSels = map[*dom.Node]*textSel{}
	}
	value := func(n *dom.Node) string { return e.fieldValue(n) }
	setValue := func(n *dom.Node, s string) { e.setFieldText(n, s) }
	sel := func(n *dom.Node) *textSel {
		v := value(n)
		l := u16len(v)
		s := e.textSels[n]
		if s == nil {
			return &textSel{0, 0, noDirection, false} // (the value it came with)
		}
		if s.runes {
			return &textSel{min(runesToU16(v, s.start), l), min(runesToU16(v, s.end), l), s.dir, false}
		}
		s.start, s.end = min(s.start, l), min(s.end, l) // (for good: it's shorter now, if it gets longer again)
		return &textSel{s.start, s.end, s.dir, false}
	}
	notSel := func(n *dom.Node, what string) {
		panic(e.domErr("InvalidStateError", "Failed to "+what+" on 'HTMLInputElement': The input element's type ('"+inputType(n)+"') does not support selection."))
	}
	setSel := func(n *dom.Node, start, end int, dir string, typed bool) {
		v := value(n)
		l := u16len(v)
		end = max(0, min(end, l))
		start = max(0, min(start, end))
		if dir != "forward" && dir != "backward" {
			dir = noDirection
		}
		old := sel(n)
		e.textSels[n] = &textSel{start, end, dir, false}
		if o := e.envOf(n); o.z.focusEl == n {
			o.fieldSelection(n)
		}
		if old.start == start && old.end == end && old.dir == dir {
			return
		}
		e.selEvents(n, start != end || !typed)
		// The control's caret goes there too: the end, or the start for
		// a backward selection.
		e.envOf(n).z.tellSelection(n, typed)
	}
	e.fieldSel = func(n *dom.Node) (anchor, caret int) {
		v, s := value(n), sel(n)
		anchor, caret = u16ToRunes(v, s.start), u16ToRunes(v, s.end)
		if s.dir == "backward" {
			anchor, caret = caret, anchor
		}
		return anchor, caret
	}
	e.fieldState = func(n *dom.Node) (string, int, int) {
		s := sel(n)
		return value(n), s.start, s.end
	}
	e.editField = func(n *dom.Node, v string, start, end int) {
		if was := value(n); v != was {
			setValue(n, v)
			if len(e.opaque) > 0 {
				e.opaqueEdited(n, diffEdit(was, v, u16ToRunes(v, end)))
			}
			if e.edited == nil {
				e.edited = map[*dom.Node]bool{}
			}
			e.edited[n] = true // (its change comes as it loses the focus)
		}
		setSel(n, start, end, noDirection, true)
	}
	for _, p := range []*js.Object{in, ta} {
		for _, k := range []string{"selectionStart", "selectionEnd", "selectionDirection"} {
			k := k
			e.acc(p, k, func(n *dom.Node) any {
				if !selectable(n) {
					return nil
				}
				s := sel(n)
				switch k {
				case "selectionStart":
					return s.start
				case "selectionEnd":
					return s.end
				}
				return s.dir
			}, func(n *dom.Node, v js.Value) {
				if !selectable(n) {
					notSel(n, "set the '"+k+"' property")
				}
				s := sel(n)
				switch k {
				case "selectionStart":
					x := ulong(v)
					setSel(n, x, max(x, s.end), s.dir, false)
				case "selectionEnd":
					setSel(n, s.start, ulong(v), s.dir, false)
				default:
					setSel(n, s.start, s.end, v.String(), false)
				}
			})
		}
		e.method(p, "setSelectionRange", func(n *dom.Node, c js.Call) any {
			if !selectable(n) {
				notSel(n, "execute 'setSelectionRange'")
			}
			dir := noDirection
			if !c.Arg(2).IsUndefined() {
				dir = c.Arg(2).String()
			}
			setSel(n, ulong(c.Arg(0)), ulong(c.Arg(1)), dir, false)
			return js.Undefined
		})
		e.method(p, "select", func(n *dom.Node, _ js.Call) any {
			if selectable(n) {
				setSel(n, 0, u16len(value(n)), noDirection, false)
				if ok, _ := focusable(n); ok && n.Connected() { // (browsers focus it too)
					e.envOf(n).z.scriptFocus(n)
				}
			}
			return js.Undefined
		})
		e.method(p, "setRangeText", func(n *dom.Node, c js.Call) any {
			if !selectable(n) {
				notSel(n, "execute 'setRangeText'")
			}
			repl := utf16.Encode([]rune(c.Arg(0).String()))
			v := utf16.Encode([]rune(value(n)))
			s := sel(n)
			start, end, mode := s.start, s.end, "preserve"
			if len(c.Args) >= 3 {
				start, end = ulong(c.Arg(1)), ulong(c.Arg(2))
				if start > end {
					panic(e.domErr("IndexSizeError", "Failed to execute 'setRangeText' on 'HTMLInputElement': The provided start value ("+
						strconv.Itoa(start)+") is larger than the provided end value ("+strconv.Itoa(end)+")."))
				}
				if !c.Arg(3).IsUndefined() {
					mode = c.Arg(3).String()
				}
			}
			start, end = min(max(start, 0), len(v)), min(max(end, 0), len(v))
			out := append(append(append([]uint16{}, v[:start]...), repl...), v[end:]...)
			setValue(n, string(utf16.Decode(out)))
			e.envOf(n).opaqueEdited(n, &valueEdit{start, end - start, len(repl)})
			e.textSels[n] = &textSel{s.start, s.end, s.dir, false} // (where it was: what's told of is a change from that)
			e.envOf(n).z.tellSelection(n, false)
			newEnd := start + len(repl)
			ss, se := s.start, s.end
			switch mode {
			case "select":
				ss, se = start, newEnd
			case "start":
				ss, se = start, start
			case "end":
				ss, se = newEnd, newEnd
			default: // preserve
				delta := len(repl) - (end - start)
				fix := func(x, at int) int {
					switch {
					case x > end:
						return x + delta
					case x > start:
						return at
					}
					return x
				}
				ss, se = fix(ss, start), fix(se, newEnd)
			}
			setSel(n, ss, se, s.dir, false)
			return js.Undefined
		})
		e.acc(p, "labels", func(n *dom.Node) any {
			if n.Is(atom.Input) && inputType(n) == "hidden" {
				return nil
			}
			return e.live(n, "NodeList", "labels", false, labelsOf)
		}, nil)
		e.acc(p, "willValidate", func(n *dom.Node) any { return willValidate(n) }, nil)
		e.acc(p, "validationMessage", func(n *dom.Node) any {
			if !willValidate(n) {
				return ""
			}
			return validationMessage(n, e.validity(n), e.custom[n])
		}, nil)
	}
	html := e.protos["HTMLElement"]
	e.acc(html, "translate", func(n *dom.Node) any { return inheritedFlag(n, "translate", "yes", "no", true) },
		func(n *dom.Node, v js.Value) {
			if v.Truthy() {
				n.SetAttr("translate", "yes")
			} else {
				n.SetAttr("translate", "no")
			}
		})
	e.acc(html, "spellcheck", func(n *dom.Node) any { return inheritedFlag(n, "spellcheck", "true", "false", true) },
		func(n *dom.Node, v js.Value) {
			if v.Truthy() {
				n.SetAttr("spellcheck", "true")
			} else {
				n.SetAttr("spellcheck", "false")
			}
		})
	e.acc(html, "accessKeyLabel", func(n *dom.Node) any { return accessKeyLabel(n) }, nil)
	e.acc(e.protos["HTMLLabelElement"], "control", func(n *dom.Node) any {
		if c := labelControl(n); c != nil {
			c = retarget(c, n)
			return e.wrap(c)
		}
		return nil
	}, nil)
	for _, p := range []*js.Object{in, ta, e.protos["HTMLSelectElement"]} {
		e.acc(p, "autocomplete", func(n *dom.Node) any { return autofill(n) }, func(n *dom.Node, v js.Value) { n.SetAttr("autocomplete", v.String()) })
	}
	e.acc(ta, "dirName", func(n *dom.Node) any { v, _ := attrValue(n, "dirname"); return v },
		func(n *dom.Node, v js.Value) { n.SetAttr("dirname", v.String()) })
	e.acc(ta, "textLength", func(n *dom.Node) any { return u16len(value(n)) }, nil)

	reflect := func(prop, attr string) {
		e.acc(in, prop, func(n *dom.Node) any { v, _ := attrValue(n, attr); return v },
			func(n *dom.Node, v js.Value) { n.SetAttr(attr, v.String()) })
	}
	for _, a := range []string{"min", "max", "step", "accept"} {
		reflect(a, a)
	}
	reflect("dirName", "dirname")
	for _, k := range []string{"formTarget"} {
		reflect(k, strings.ToLower(k))
	}
	for _, k := range []string{"webkitdirectory", "incremental"} {
		k := k
		e.acc(in, k, func(n *dom.Node) any { return n.HasAttr(k) }, func(n *dom.Node, v js.Value) {
			if v.Truthy() {
				n.SetAttr(k, "")
			} else {
				n.RemoveAttr(k)
			}
		})
	}
	// indeterminate is a state of the element's own, not an attribute.
	e.acc(in, "indeterminate", func(n *dom.Node) any { return n.State&dom.Indeterminate != 0 }, func(n *dom.Node, v js.Value) {
		n.SetIndeterminate(v.Truthy())
	})
	e.acc(in, "list", func(n *dom.Node) any {
		id := n.Attr("list")
		if id == "" {
			return nil
		}
		if d := n.RootOf().Find(func(x *dom.Node) bool { return x.ID() == id }).RefTarget(); d != nil && d.Is(atom.Datalist) {
			return e.wrap(retarget(d, n))
		}
		return nil
	}, nil)

	// The value as a number or a date (number, range and the date and
	// time types; NaN and null for the rest).
	e.acc(in, "valueAsNumber", func(n *dom.Node) any {
		x, _ := valueNumber(inputType(n), value(n))
		return x
	}, func(n *dom.Node, v js.Value) {
		t := inputType(n)
		if math.IsInf(v.ToNumber(), 0) {
			panic(vm.TypeError("Failed to set the 'valueAsNumber' property on 'HTMLInputElement': The value provided is infinite."))
		}
		if _, ok := numericTypes[t]; !ok {
			panic(e.domErr("InvalidStateError", "Failed to set the 'valueAsNumber' property on 'HTMLInputElement': This input element does not support Number values."))
		}
		f := v.ToNumber()
		if math.IsNaN(f) {
			setValue(n, "")
			return
		}
		setValue(n, numberValue(t, f))
	})
	e.acc(in, "valueAsDate", func(n *dom.Node) any {
		t := inputType(n)
		if t != "date" && t != "month" && t != "week" && t != "time" {
			return nil
		}
		x, ok := valueNumber(t, value(n))
		if !ok || t == "month" {
			if !ok {
				return nil
			}
			y, m := int(x)/12+1970, int(x)%12
			x = float64(time.Date(y, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC).UnixMilli())
		}
		d, err := vm.Construct(vm.Global().Get("Date"), vm.ToValue(x))
		if err != nil {
			return nil
		}
		return d
	}, func(n *dom.Node, v js.Value) {
		t := inputType(n)
		o := v.Object()
		if !v.IsNull() && (o == nil || o.Class() != "Date") {
			panic(vm.TypeError("Failed to set the 'valueAsDate' property on 'HTMLInputElement': The provided value is not a Date."))
		}
		if t != "date" && t != "month" && t != "week" && t != "time" {
			panic(e.domErr("InvalidStateError", "Failed to set the 'valueAsDate' property on 'HTMLInputElement': This input element does not support Date values."))
		}
		if v.IsNull() {
			setValue(n, "")
			return
		}
		ms := math.NaN()
		if f, ok := assertFunction(o.Get("getTime")); ok {
			if r, err := f(o.Value()); err == nil {
				ms = r.ToNumber()
			}
		}
		if math.IsNaN(ms) {
			setValue(n, "")
			return
		}
		setValue(n, dateValue(t, ms))
	})
	step := func(dir float64) func(n *dom.Node, c js.Call) any {
		return func(n *dom.Node, c js.Call) any {
			t := inputType(n)
			if _, ok := numericTypes[t]; !ok {
				panic(e.domErr("InvalidStateError", "Failed to execute 'stepUp' on 'HTMLInputElement': This form element is not steppable."))
			}
			by := 1.0
			if !c.Arg(0).IsUndefined() {
				by = float64(c.Arg(0).ToInteger())
			}
			if strings.EqualFold(strings.TrimSpace(n.Attr("step")), "any") {
				panic(e.domErr("InvalidStateError", "Failed to execute 'stepUp' on 'HTMLInputElement': This form element does not have an allowed value step."))
			}
			if to, ok := stepped(n, value(n), dir, by); ok {
				setValue(n, to)
			}
			return js.Undefined
		}
	}
	e.method(in, "stepUp", step(1))
	e.method(in, "stepDown", step(-1))
}

// numericTypes are the input types with a number view, and their default
// step in their number's units; stepScale turns a step attribute into
// those units.
var numericTypes = map[string]float64{"number": 1, "range": 1, "date": 86400000, "month": 1, "week": 604800000,
	"time": 60000, "datetime-local": 60000}
var stepScale = map[string]float64{"number": 1, "range": 1, "date": 86400000, "month": 1, "week": 604800000,
	"time": 1000, "datetime-local": 1000}

// valueNumber is an input's value as its type's number: the number, or
// for dates milliseconds since the epoch (UTC), months since 1970 for a
// month, milliseconds since midnight for a time.
func valueNumber(t, v string) (float64, bool) {
	v = strings.TrimSpace(v)
	date := func(y, m, d string) float64 {
		return float64(time.Date(atoi(y), time.Month(atoi(m)), atoi(d), 0, 0, 0, 0, time.UTC).UnixMilli())
	}
	clock := func(m []string) float64 { // (reTime's)
		return float64(atoi(m[1])*3600000 + atoi(m[2])*60000 + atoi(m[3])*1000 + atoi((m[4] + "000")[:3]))
	}
	switch t {
	case "number", "range":
		x, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsInf(x, 0) {
			return math.NaN(), false
		}
		return x, true
	case "date":
		if validDate(v) {
			m := reDate.FindStringSubmatch(v)
			return date(m[1], m[2], m[3]), true
		}
	case "datetime-local":
		if i := strings.IndexAny(v, "T "); i > 0 && validDate(v[:i]) {
			if _, ok := normTime(v[i+1:]); ok {
				m := reDate.FindStringSubmatch(v[:i])
				return date(m[1], m[2], m[3]) + clock(reTime.FindStringSubmatch(v[i+1:])), true
			}
		}
	case "month":
		if validMonth(v) {
			m := reMonth.FindStringSubmatch(v)
			return float64((atoi(m[1])-1970)*12 + atoi(m[2]) - 1), true
		}
	case "week":
		if !validWeek(v) {
			break
		}
		// Monday of ISO week 1 is the Monday of the week with 4 January.
		m := reWeek.FindStringSubmatch(v)
		jan4 := time.Date(atoi(m[1]), 1, 4, 0, 0, 0, 0, time.UTC)
		mon := jan4.AddDate(0, 0, -((int(jan4.Weekday()) + 6) % 7))
		return float64(mon.AddDate(0, 0, 7*(atoi(m[2])-1)).UnixMilli()), true
	case "time":
		if _, ok := normTime(v); ok {
			return clock(reTime.FindStringSubmatch(v)), true
		}
	}
	return math.NaN(), false
}

// numberValue is the value for x in type t's terms (valueNumber's inverse).
func numberValue(t string, x float64) string {
	switch t {
	case "number", "range":
		return strconv.FormatFloat(x, 'f', -1, 64)
	case "month":
		m := int(math.Floor(x))
		return time.Date(1970+m/12, time.Month(m%12+1), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
	}
	return dateValue(t, x)
}

// dateValue is the value for ms (since the epoch, or midnight for a time).
func dateValue(t string, ms float64) string {
	d := time.UnixMilli(int64(ms)).UTC()
	switch t {
	case "date":
		return d.Format("2006-01-02")
	case "month":
		return d.Format("2006-01")
	case "week":
		y, w := d.ISOWeek()
		return strconv.Itoa(y) + "-W" + pad2(w)
	case "time":
		d = time.UnixMilli(int64(math.Mod(ms, 86400000))).UTC() // (however many days it's said to be)
		if d.Nanosecond() != 0 {
			return d.Format("15:04:05.000")
		}
		if d.Second() != 0 {
			return d.Format("15:04:05")
		}
		return d.Format("15:04")
	case "datetime-local":
		if d.Nanosecond() != 0 {
			return d.Format("2006-01-02T15:04:05.000")
		}
		if d.Second() != 0 {
			return d.Format("2006-01-02T15:04:05")
		}
		return d.Format("2006-01-02T15:04")
	}
	return ""
}

func pad2(i int) string {
	if i < 10 {
		return "0" + strconv.Itoa(i)
	}
	return strconv.Itoa(i)
}

// labelsOf are the <label>s for n: those naming its id, and the one it's
// in (the first labelable element in it), in document order.
func labelsOf(n *dom.Node) []*dom.Node {
	var out []*dom.Node
	if !labelable(n) {
		return out
	}
	n.WalkRefs(func(x *dom.Node) {
		if x.Is(atom.Label) && labelControl(x) == n {
			out = append(out, x)
		}
	})
	return out
}

// autofill is n's autocomplete property: its attribute if that's what the
// Standard has it say, tidied, or nothing.
func autofill(n *dom.Node) string {
	ts := strings.Fields(dom.LowerASCII(n.Attr("autocomplete")))
	i := len(ts) - 1
	if i < 0 {
		return ""
	}
	f := ts[i]
	if f == "on" || f == "off" {
		if i > 0 || n.Is(atom.Input) && inputType(n) == "hidden" {
			return ""
		}
		return f
	}
	most := map[string]int{"webauthn": 5}
	for _, k := range autofillNames {
		most[k] = 3
	}
	for _, k := range autofillContact {
		most[k] = 4
	}
	if most[f] == 0 || len(ts) > most[f] {
		return ""
	}
	out := f
	take := func(k string) { out, i = k+" "+out, i-1 }
	i--
	if f == "webauthn" && i >= 0 {
		if f = ts[i]; most[f] != 3 && most[f] != 4 {
			return ""
		}
		take(f)
	}
	if i >= 0 && most[f] == 4 && slices.Contains([]string{"home", "work", "mobile", "fax", "pager"}, ts[i]) {
		take(ts[i])
	}
	if i >= 0 && (ts[i] == "shipping" || ts[i] == "billing") {
		take(ts[i])
	}
	if i >= 0 && strings.HasPrefix(ts[i], "section-") {
		take(ts[i])
	}
	if i >= 0 {
		return ""
	}
	return out
}

var autofillNames = strings.Fields(`name honorific-prefix given-name additional-name family-name honorific-suffix nickname
	username new-password current-password one-time-code organization-title organization street-address address-line1
	address-line2 address-line3 address-level4 address-level3 address-level2 address-level1 country country-name postal-code
	cc-name cc-given-name cc-additional-name cc-family-name cc-number cc-exp cc-exp-month cc-exp-year cc-csc cc-type
	transaction-currency transaction-amount language bday bday-day bday-month bday-year sex url photo`)

var autofillContact = strings.Fields(`tel tel-country-code tel-national tel-area-code tel-local tel-local-prefix
	tel-local-suffix tel-extension email impp`)

func labelable(n *dom.Node) bool {
	switch {
	case n.Is(atom.Input):
		return inputType(n) != "hidden"
	case n.Is(atom.Button), n.Is(atom.Meter), n.Is(atom.Output), n.Is(atom.Progress), n.Is(atom.Select), n.Is(atom.Textarea):
		return true
	}
	return n.State&dom.FormAssociated != 0
}

// willValidate says whether n is a candidate for constraint validation.
func willValidate(n *dom.Node) bool {
	if n.Is(atom.Output) || n.Is(atom.Fieldset) || n.Is(atom.Object) {
		return false
	}
	if dom.Disabled(n) || n.HasAttr("readonly") && !n.Is(atom.Select) && !n.Is(atom.Button) {
		return false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Is(atom.Datalist) {
			return false
		}
	}
	if n.Is(atom.Input) {
		switch inputType(n) {
		case "hidden", "reset", "button":
			return false
		}
	}
	if n.Is(atom.Button) {
		return buttonType(n) == "submit"
	}
	return true
}
