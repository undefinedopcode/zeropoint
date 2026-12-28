package web

// What text controls and inputs have beyond their value: selection
// (selectionStart and the rest, setRangeText), the numeric and date views
// of the value, stepping, labels, validation's answers, and the
// attributes they reflect. The selection is shared with the toolkit's
// control: where the user's caret is (SelectionChanged), or where a
// script put it (which moves the control's caret: SelectControl), else
// the end of the value.

import (
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	zp "github.com/undefinedopcode/zeropoint"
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
	switch inputType(n) {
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
		return &textSel{min(s.start, l), min(s.end, l), s.dir, false}
	}
	notSel := func(n *dom.Node, what string) {
		panic(e.domErr("InvalidStateError", "Failed to "+what+" on 'HTMLInputElement': The input element's type ('"+inputType(n)+"') does not support selection."))
	}
	setSel := func(n *dom.Node, start, end int, dir string) {
		v := value(n)
		l := u16len(v)
		end = max(0, min(end, l))
		start = max(0, min(start, end))
		if dir != "forward" && dir != "backward" {
			dir = noDirection
		}
		old := sel(n)
		e.textSels[n] = &textSel{start, end, dir, false}
		if old.start == start && old.end == end && old.dir == dir {
			return
		}
		e.selEvents(n, start != end)
		// The control's caret goes there too: the end, or the start for
		// a backward selection.
		if f := e.z.fieldAt(n); f != nil && e.z.form != nil {
			a, c := u16ToRunes(v, start), u16ToRunes(v, end)
			if dir == "backward" {
				a, c = c, a
			}
			e.z.form.selReq = &zp.SelectionChanged{ID: f.id, Anchor: a, Caret: c}
		}
	}
	e.fieldState = func(n *dom.Node) (string, int, int) {
		s := sel(n)
		return value(n), s.start, s.end
	}
	e.editField = func(n *dom.Node, v string, start, end int) {
		if v != value(n) {
			setValue(n, v)
			if e.edited == nil {
				e.edited = map[*dom.Node]bool{}
			}
			e.edited[n] = true // (its change comes as it loses the focus)
		}
		setSel(n, start, end, noDirection)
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
					x := int(v.ToInteger())
					setSel(n, x, max(x, s.end), s.dir)
				case "selectionEnd":
					setSel(n, s.start, int(v.ToInteger()), s.dir)
				default:
					setSel(n, s.start, s.end, v.String())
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
			setSel(n, int(c.Arg(0).ToInteger()), int(c.Arg(1).ToInteger()), dir)
			return js.Undefined
		})
		e.method(p, "select", func(n *dom.Node, _ js.Call) any {
			if selectable(n) {
				setSel(n, 0, u16len(value(n)), noDirection)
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
				start, end = int(c.Arg(1).ToInteger()), int(c.Arg(2).ToInteger())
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
			e.textSels[n] = &textSel{s.start, s.end, s.dir, false} // (where it was: what's told of is a change from that)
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
				fix := func(x int) int {
					switch {
					case x > end:
						return x + delta
					case x > start:
						return start
					}
					return x
				}
				ss, se = fix(ss), fix(se)
			}
			setSel(n, ss, se, s.dir)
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
			return e.wrap(c)
		}
		return nil
	}, nil)
	for _, k := range [][2]string{{"autocomplete", "autocomplete"}, {"dirName", "dirname"}} {
		k := k
		e.acc(ta, k[0], func(n *dom.Node) any { v, _ := attrValue(n, k[1]); return v },
			func(n *dom.Node, v js.Value) { n.SetAttr(k[1], v.String()) })
	}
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
		e.z.setState(n, dom.Indeterminate, v.Truthy())
	})
	e.acc(in, "list", func(n *dom.Node) any {
		id := n.Attr("list")
		if id == "" {
			return nil
		}
		if d := e.d.dom.Root.Find(func(x *dom.Node) bool { return x.ID() == id }); d != nil && d.Is(atom.Datalist) {
			return e.wrap(d)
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
		if _, ok := numericTypes[t]; !ok {
			panic(e.domErr("InvalidStateError", "Failed to set the 'valueAsNumber' property on 'HTMLInputElement': This input element does not support Number values."))
		}
		f := v.ToNumber()
		if math.IsNaN(f) || math.IsInf(f, 0) {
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
		if t != "date" && t != "month" && t != "week" && t != "time" {
			panic(e.domErr("InvalidStateError", "Failed to set the 'valueAsDate' property on 'HTMLInputElement': This input element does not support Date values."))
		}
		if v.IsNull() {
			setValue(n, "")
			return
		}
		o := v.Object()
		ok := o != nil
		if !ok {
			panic(vm.TypeError("Failed to set the 'valueAsDate' property on 'HTMLInputElement': The provided value is not a Date."))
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
			unit, ok := numericTypes[t]
			if !ok {
				panic(e.domErr("InvalidStateError", "Failed to execute 'stepUp' on 'HTMLInputElement': This form element is not steppable."))
			}
			by := 1.0
			if !c.Arg(0).IsUndefined() {
				by = float64(c.Arg(0).ToInteger())
			}
			s := unit
			if a := strings.TrimSpace(n.Attr("step")); a != "" {
				if strings.EqualFold(a, "any") {
					panic(e.domErr("InvalidStateError", "Failed to execute 'stepUp' on 'HTMLInputElement': This form element does not have an allowed value step."))
				}
				if x, err := strconv.ParseFloat(a, 64); err == nil && x > 0 {
					s = x * stepScale[t]
				}
			}
			x, ok := valueNumber(t, value(n))
			if !ok {
				x = 0
			}
			lo, hasLo := valueNumber(t, n.Attr("min"))
			hi, hasHi := valueNumber(t, n.Attr("max"))
			if hasLo && hasHi && hi < lo {
				return js.Undefined
			}
			// The step base: min, or the value attribute, or 0 (a week's
			// is a Monday).
			base := 0.0
			if t == "week" {
				base = -259200000
			}
			if hasLo {
				base = lo
			} else if v, ok := valueNumber(t, n.Attr("value")); ok {
				base = v
			}
			// A value off the steps goes to the next one in that direction
			// (by aside); one on them moves by steps.
			k := (x - base) / s
			if r := math.Round(k); math.Abs(k-r) > 1e-9 {
				if dir > 0 {
					x = base + math.Ceil(k)*s
				} else {
					x = base + math.Floor(k)*s
				}
			} else {
				x = base + (r+dir*by)*s
			}
			if hasLo && x < lo {
				x = base + math.Ceil((lo-base)/s-1e-9)*s
			}
			if hasHi && x > hi {
				x = base + math.Floor((hi-base)/s+1e-9)*s
			}
			setValue(n, numberValue(t, x))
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
	parse := func(layout string) (float64, bool) {
		d, err := time.Parse(layout, v)
		if err != nil {
			return math.NaN(), false
		}
		return float64(d.UnixMilli()), true
	}
	switch t {
	case "number", "range":
		x, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsInf(x, 0) {
			return math.NaN(), false
		}
		return x, true
	case "date":
		return parse("2006-01-02")
	case "datetime-local":
		for _, l := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02T15:04:05.999", "2006-01-02 15:04"} {
			if x, ok := parse(l); ok {
				return x, true
			}
		}
		return math.NaN(), false
	case "month":
		d, err := time.Parse("2006-01", v)
		if err != nil {
			return math.NaN(), false
		}
		return float64((d.Year()-1970)*12 + int(d.Month()) - 1), true
	case "week":
		var y, w int
		if _, err := fmtSscan(v, &y, &w); err != nil || w < 1 || w > 53 {
			return math.NaN(), false
		}
		// Monday of ISO week 1 is the Monday of the week with 4 January.
		jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, time.UTC)
		mon := jan4.AddDate(0, 0, -((int(jan4.Weekday()) + 6) % 7))
		return float64(mon.AddDate(0, 0, 7*(w-1)).UnixMilli()), true
	case "time":
		for _, l := range []string{"15:04", "15:04:05", "15:04:05.999"} {
			if d, err := time.Parse(l, v); err == nil {
				return float64(d.Hour()*3600000 + d.Minute()*60000 + d.Second()*1000 + d.Nanosecond()/1e6), true
			}
		}
	}
	return math.NaN(), false
}

// fmtSscan reads a week value, "2026-W49".
func fmtSscan(v string, y, w *int) (int, error) {
	i := strings.Index(v, "-W")
	if i != 4 {
		return 0, strconv.ErrSyntax
	}
	var err error
	if *y, err = strconv.Atoi(v[:4]); err != nil {
		return 0, err
	}
	if *w, err = strconv.Atoi(v[6:]); err != nil {
		return 1, err
	}
	return 2, nil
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
		if d.Nanosecond() != 0 {
			return d.Format("15:04:05.000")
		}
		if d.Second() != 0 {
			return d.Format("15:04:05")
		}
		return d.Format("15:04")
	case "datetime-local":
		if d.Second() != 0 || d.Nanosecond() != 0 {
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
	id := n.ID()
	var out []*dom.Node
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	root.Walk(func(x *dom.Node) bool {
		if !x.Is(atom.Label) {
			return true
		}
		if f, ok := attrValue(x, "for"); ok {
			if id != "" && f == id {
				out = append(out, x)
			}
			return true
		}
		if first := x.Find(func(c *dom.Node) bool { return c != x && labelable(c) }); first == n {
			out = append(out, x)
		}
		return true
	})
	return out
}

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
	if n.HasAttr("disabled") || n.HasAttr("readonly") && !n.Is(atom.Select) {
		return false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Is(atom.Datalist) {
			return false
		}
		if p.Is(atom.Fieldset) && p.HasAttr("disabled") {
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
		t := strings.ToLower(n.Attr("type"))
		return t != "reset" && t != "button"
	}
	return true
}
