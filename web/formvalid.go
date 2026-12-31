package web

// Form controls' values and constraints as HTML has them, for both
// script engines: each input type's value sanitization algorithm, and
// what ValidityState reports (a value the type can't hold, out of range,
// off the step, not the pattern's, a custom error).

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	jsatom "github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	jsre "github.com/undefinedopcode/zeropoint/web/internal/js/regexp"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
	"golang.org/x/net/html/atom"
)

var (
	reDate  = regexp.MustCompile(`^(\d{4,})-(\d\d)-(\d\d)$`)
	reMonth = regexp.MustCompile(`^(\d{4,})-(\d\d)$`)
	reWeek  = regexp.MustCompile(`^(\d{4,})-W(\d\d)$`)
	reTime  = regexp.MustCompile(`^(\d\d):(\d\d)(?::(\d\d)(?:\.(\d{1,3}))?)?$`)
	reFloat = regexp.MustCompile(`^-?(?:\d+(?:\.\d+)?|\.\d+)(?:[eE][-+]?\d+)?$`)
	reColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	reEmail = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$")
)

// maxYear is the last year a date can be in.
const maxYear = 275760

func atoi(s string) int { i, _ := strconv.Atoi(s); return i }

// validDate says whether s is a valid date string ("2026-12-15").
func validDate(s string) bool {
	m := reDate.FindStringSubmatch(s)
	return m != nil && dayOK(atoi(m[1]), atoi(m[2]), atoi(m[3]))
}

func dayOK(y, m, d int) bool {
	if y < 1 || m < 1 || m > 12 || d < 1 || y > maxYear || y == maxYear && (m > 9 || m == 9 && d > 13) {
		return false // (the last a script's Date can be: 13 September 275760)
	}
	return d <= time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func validMonth(s string) bool {
	m := reMonth.FindStringSubmatch(s)
	return m != nil && atoi(m[1]) > 0 && atoi(m[2]) >= 1 && atoi(m[2]) <= 12 &&
		(atoi(m[1]) < maxYear || atoi(m[1]) == maxYear && atoi(m[2]) <= 9)
}

func validWeek(s string) bool {
	m := reWeek.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	y, w := atoi(m[1]), atoi(m[2])
	// (28 December is always in a year's last week)
	_, last := time.Date(y, 12, 28, 0, 0, 0, 0, time.UTC).ISOWeek()
	return y > 0 && w >= 1 && w <= last && (y < maxYear || y == maxYear && w <= 37)
}

// normTime is a valid time string's shortest form ("10:00", "10:00:01",
// "10:00:01.5"), and whether s is one.
func normTime(s string) (string, bool) {
	m := reTime.FindStringSubmatch(s)
	if m == nil || atoi(m[1]) > 23 || atoi(m[2]) > 59 || m[3] != "" && atoi(m[3]) > 59 {
		return "", false
	}
	out := m[1] + ":" + m[2]
	frac := strings.TrimRight(m[4], "0")
	if m[3] != "" && (m[3] != "00" || frac != "") {
		out += ":" + m[3]
		if frac != "" {
			out += "." + frac
		}
	}
	return out, true
}

// normDateTime is a valid local date and time string's normalized form
// ("2026-12-15T10:00"), and whether s is one.
func normDateTime(s string) (string, bool) {
	i := strings.IndexAny(s, "T ")
	if i < 0 || !validDate(s[:i]) {
		return "", false
	}
	t, ok := normTime(s[i+1:])
	if !ok {
		return "", false
	}
	return s[:i] + "T" + t, true
}

// validFloat says whether s is a valid floating-point number (and a
// finite one).
func validFloat(s string) bool {
	if !reFloat.MatchString(s) {
		return false
	}
	x, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsInf(x, 0)
}

func stripNewlines(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

func trimASCIISpace(s string) string { return strings.Trim(s, " \t\n\f\r") }

// valueSanitized says whether t's value goes through a sanitization
// algorithm (the types in the "value" value mode).
func valueSanitized(t string) bool {
	switch t {
	case "text", "search", "tel", "password", "url", "email", "number", "range", "date", "month", "week", "time",
		"datetime-local", "color":
		return true
	}
	return false
}

// sanitizeValue is v as input n of type t holds it: newlines dropped
// from text, a date, time or number that isn't one dropped, a range's
// value within its range and on its step, a color's in lower case.
func sanitizeValue(n *dom.Node, t, v string) string {
	switch t {
	case "text", "search", "tel", "password":
		return stripNewlines(v)
	case "url":
		return trimASCIISpace(stripNewlines(v))
	case "email":
		v = stripNewlines(v)
		if !n.HasAttr("multiple") {
			return asciiEmail(trimASCIISpace(v))
		}
		parts := strings.Split(v, ",")
		for i, p := range parts {
			parts[i] = asciiEmail(trimASCIISpace(p))
		}
		return strings.Join(parts, ",")
	case "number":
		if !validFloat(v) {
			return ""
		}
	case "range":
		return rangeValue(n, v)
	case "date":
		if !validDate(v) {
			return ""
		}
	case "month":
		if !validMonth(v) {
			return ""
		}
	case "week":
		if !validWeek(v) {
			return ""
		}
	case "time":
		// (kept as written: only datetime-local's is normalized)
		if _, ok := normTime(v); !ok {
			return ""
		}
	case "datetime-local":
		s, ok := normDateTime(v)
		if !ok {
			return ""
		}
		return s
	case "color":
		if reColor.MatchString(v) {
			return strings.ToLower(v)
		}
		// (any CSS colour, as browsers now take, in hex without alpha)
		if c, ok := style.ParseColor(strings.TrimSpace(v)); ok && !strings.EqualFold(strings.TrimSpace(v), "currentcolor") {
			b := func(x float32) int { return int(math.Round(float64(min(max(x, 0), 1)) * 255)) }
			return fmt.Sprintf("#%02x%02x%02x", b(c.R), b(c.G), b(c.B))
		}
		return "#000000"
	}
	return v
}

// asciiEmail is email address s with its domain in ASCII (Punycode), as
// scripts and servers have it.
func asciiEmail(s string) string {
	who, at, ok := strings.Cut(s, "@")
	if !ok || strings.IndexFunc(at, func(r rune) bool { return r >= 0x80 }) < 0 {
		return s
	}
	if a, ok := wurl.DomainToASCII(at); ok {
		return who + "@" + a
	}
	return s
}

// floatAttr is n's attribute a as a number, if it's a valid one.
func floatAttr(n *dom.Node, a string) (float64, bool) {
	s, ok := attrValue(n, a)
	if !ok || !validFloat(s) {
		return 0, false
	}
	x, _ := strconv.ParseFloat(s, 64)
	return x, true
}

// tidy rounds away the binary noise of step arithmetic (0.1*3).
func tidy(x float64) float64 {
	y, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'g', 15, 64), 64)
	return y
}

// rangeValue is a range input's value: v if it's a number within the
// range and on its step, else the nearest one that is (the middle of the
// range for none).
func rangeValue(n *dom.Node, v string) string {
	lo, hi := 0.0, 100.0
	if x, ok := floatAttr(n, "min"); ok {
		lo = x
	}
	if x, ok := floatAttr(n, "max"); ok {
		hi = x
	}
	var x float64
	if validFloat(v) {
		x, _ = strconv.ParseFloat(v, 64)
	} else if hi < lo {
		x = lo
	} else {
		x = lo + (hi-lo)/2
	}
	if step, ok := allowedStep(n, "range"); ok {
		base := stepBase(n, "range")
		k := math.Floor((x-base)/step + 0.5) // (ties go up)
		x = tidy(base + k*step)
		if hi >= lo && x > hi {
			x = tidy(base + math.Floor((hi-base)/step)*step)
		}
		if x < lo {
			x = tidy(base + math.Ceil((lo-base)/step)*step)
		}
	}
	if x < lo {
		x = lo
	} else if hi >= lo && x > hi {
		x = hi
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

// allowedStep is t's step in its numbers' units, and false for none
// (step="any").
func allowedStep(n *dom.Node, t string) (float64, bool) {
	def, ok := numericTypes[t]
	if !ok {
		return 0, false
	}
	s, has := attrValue(n, "step")
	if !has {
		return def, true
	}
	if strings.EqualFold(trimASCIISpace(s), "any") {
		return 0, false
	}
	x, err := strconv.ParseFloat(trimASCIISpace(s), 64)
	if err != nil || !(x > 0) || math.IsInf(x, 0) {
		return def, true
	}
	x *= stepScale[t]
	switch t {
	case "date", "month", "week":
		// (a whole number of days, months or weeks, at least one)
		u := stepScale[t]
		x = max(math.Round(x/u), 1) * u
	}
	return x, true
}

// stepBase is where t's steps are counted from: its min, else its
// default value, else the type's own.
func stepBase(n *dom.Node, t string) float64 {
	for _, a := range []string{"min", "value"} {
		if s, ok := attrValue(n, a); ok {
			if x, ok := typedNumber(t, s); ok {
				return x
			}
		}
	}
	if t == "week" {
		return -259200000
	}
	return 0
}

// typedNumber is s as t's number, if s is a valid value of t.
func typedNumber(t, s string) (float64, bool) {
	switch t {
	case "number", "range":
		if !validFloat(s) {
			return 0, false
		}
	case "date":
		if !validDate(s) {
			return 0, false
		}
	case "month":
		if !validMonth(s) {
			return 0, false
		}
	case "week":
		if !validWeek(s) {
			return 0, false
		}
	case "time":
		if _, ok := normTime(s); !ok {
			return 0, false
		}
	case "datetime-local":
		if _, ok := normDateTime(s); !ok {
			return 0, false
		}
	default:
		return 0, false
	}
	return valueNumber(t, s)
}

// validityFlags are a control's ValidityState.
type validityFlags struct {
	valueMissing, typeMismatch, patternMismatch, tooLong, tooShort, rangeUnderflow, rangeOverflow, stepMismatch, badInput, customError bool
}

func (f validityFlags) valid() bool { return f == validityFlags{} }

// set sets the flag named k.
func (f *validityFlags) set(k string) {
	switch k {
	case "valueMissing":
		f.valueMissing = true
	case "typeMismatch":
		f.typeMismatch = true
	case "patternMismatch":
		f.patternMismatch = true
	case "tooLong":
		f.tooLong = true
	case "tooShort":
		f.tooShort = true
	case "rangeUnderflow":
		f.rangeUnderflow = true
	case "rangeOverflow":
		f.rangeOverflow = true
	case "stepMismatch":
		f.stepMismatch = true
	case "badInput":
		f.badInput = true
	case "customError":
		f.customError = true
	}
}

func (f validityFlags) get(k string) bool {
	switch k {
	case "valueMissing":
		return f.valueMissing
	case "typeMismatch":
		return f.typeMismatch
	case "patternMismatch":
		return f.patternMismatch
	case "tooLong":
		return f.tooLong
	case "tooShort":
		return f.tooShort
	case "rangeUnderflow":
		return f.rangeUnderflow
	case "rangeOverflow":
		return f.rangeOverflow
	case "stepMismatch":
		return f.stepMismatch
	case "badInput":
		return f.badInput
	case "customError":
		return f.customError
	case "valid":
		return f.valid()
	}
	return false
}

// inputConstraints sets f's flags for input n of type t holding value v
// (sanitized). matches says whether a value matches a pattern (true when
// the pattern doesn't compile). (tooLong and tooShort are only for what
// the user typed, which maxlength already holds to.)
func inputConstraints(f *validityFlags, n *dom.Node, t, v string, matches func(pattern, v string) bool) {
	if v == "" {
		return
	}
	values := []string{v}
	if t == "email" && n.HasAttr("multiple") {
		values = strings.Split(v, ",")
	}
	switch t {
	case "email":
		for _, x := range values {
			if !reEmail.MatchString(x) {
				f.typeMismatch = true
			}
		}
	case "url":
		if _, err := wurl.Parse(v, nil); err != nil {
			f.typeMismatch = true
		}
	}
	switch t {
	case "text", "search", "url", "tel", "email", "password":
		if p, ok := attrValue(n, "pattern"); ok {
			for _, x := range values {
				if !matches(p, x) {
					f.patternMismatch = true
				}
			}
		}
	}
	x, ok := typedNumber(t, v)
	if !ok {
		return
	}
	lo, hasLo := typedNumber(t, n.Attr("min"))
	hi, hasHi := typedNumber(t, n.Attr("max"))
	if t == "time" && hasLo && hasHi && lo > hi {
		// (a reversed range wraps past midnight)
		if x < lo && x > hi {
			f.rangeUnderflow, f.rangeOverflow = true, true
		}
	} else {
		f.rangeUnderflow = hasLo && x < lo
		f.rangeOverflow = hasHi && x > hi
	}
	if step, ok := allowedStep(n, t); ok {
		f.stepMismatch = offStep(x-stepBase(n, t), step)
	}
}

// offStep says whether x isn't a whole number of steps, but for what
// fractions can't say exactly (in decimal, as they're written).
func offStep(x, step float64) bool {
	dec := func(f float64) *big.Rat {
		r, _ := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
		return r
	}
	s := dec(step)
	q := new(big.Rat).Quo(dec(math.Abs(x)), s)
	whole := new(big.Int).Quo(q.Num(), q.Denom())
	part, _ := new(big.Rat).Sub(q, new(big.Rat).SetInt(whole)).Float64()
	const slack = 1.0 / (1 << 24) // (a float's precision, as Chrome allows)
	return part > slack && part < 1-slack
}

// validationMessage is what a control that's invalid for f says why.
func validationMessage(n *dom.Node, f validityFlags, custom string) string {
	t := ""
	if n.Is(atom.Input) {
		t = inputType(n)
	}
	switch {
	case f.customError:
		return custom
	case f.valueMissing:
		switch {
		case t == "checkbox":
			return "Please check this box if you want to proceed."
		case t == "radio":
			return "Please select one of these options."
		case t == "file":
			return "Please select a file."
		case n.Is(atom.Select):
			return "Please select an item in the list."
		}
		return "Please fill out this field."
	case f.typeMismatch:
		if t == "email" {
			return "Please enter an email address."
		}
		return "Please enter a URL."
	case f.patternMismatch:
		return "Please match the requested format."
	case f.rangeUnderflow:
		if t == "number" || t == "range" {
			return "Value must be greater than or equal to " + n.Attr("min") + "."
		}
		return "Value must be " + n.Attr("min") + " or later."
	case f.rangeOverflow:
		if t == "number" || t == "range" {
			return "Value must be less than or equal to " + n.Attr("max") + "."
		}
		return "Value must be " + n.Attr("max") + " or earlier."
	case f.stepMismatch, f.badInput:
		return "Please enter a valid value."
	}
	return ""
}

// selectorValidity is a control's validity as selectors see it (the
// document's Validity): from what the engine has (its value, its
// checkedness), running none of the page's script.
func (e *scriptEnv) selectorValidity(n *dom.Node) (candidate, valid bool, rng int) {
	if n.State&dom.FormAssociated != 0 && n.Type == dom.ElementNode {
		return willValidate(n), e.faceBad[n].valid(), 0
	}
	if n.Type != dom.ElementNode || n.Namespace != "" ||
		!(n.Is(atom.Input) || n.Is(atom.Select) || n.Is(atom.Textarea) || n.Is(atom.Button)) || !willValidate(n) {
		return false, false, 0
	}
	var f validityFlags
	f.customError = e.custom[n] != ""
	v, _ := e.rawValue(n).(string)
	t := ""
	if n.Is(atom.Input) {
		t = inputType(n)
		if valueSanitized(t) {
			v = sanitizeValue(n, t, v)
		}
	}
	f.valueMissing = e.valueMissing(n)
	if n.Is(atom.Input) {
		inputConstraints(&f, n, t, v, e.patternMatches)
		f.badInput = v == "" && e.z.dateBad(n)
		switch t {
		case "range":
			rng = 1
		case "number", "date", "month", "week", "time", "datetime-local":
			_, lo := typedNumber(t, n.Attr("min"))
			_, hi := typedNumber(t, n.Attr("max"))
			if lo || hi {
				rng = 1
			}
		}
		if rng != 0 && (f.rangeUnderflow || f.rangeOverflow) {
			rng = -1
		}
	}
	return true, f.valid(), rng
}

// nothingChosen says whether select n has nothing selected, or its
// placeholder: a drop-down's first option, if it has no value and is in
// no optgroup.
func nothingChosen(n *dom.Node) bool {
	o := dom.SelectedOption(n)
	return o == nil || !dom.ListBox(n) && optionValue(o) == "" && dom.OptionGroup(o) == nil && options(n)[0] == o
}

// validityChanged restyles what a control's validity reaches: it, the
// forms and fieldsets it's in, and :has() anchors over them.
func validityChanged(n *dom.Node) { n.ValidityChanged() }

// patternMatches says whether all of v matches pattern p, as HTML's
// pattern attribute has it (compiled with the v flag; a pattern that
// doesn't compile matches anything). It's matched in Go, not through
// the page's RegExp (which its scripts may have replaced), and a match
// that runs too long (catastrophic backtracking) is no match, so
// styling never hangs on one.
func (e *scriptEnv) patternMatches(p, v string) bool {
	// (the pattern must compile on its own: "a)(b" doesn't escape the group)
	if _, err := jsre.Compile(p, "v"); err != nil {
		return true
	}
	rx, err := jsre.Compile("^(?:"+p+")$", "v")
	if err != nil {
		return true
	}
	m, err := jsre.NewMatcher(rx.Bounded(patternTimeout)).Exec(jsatom.New(v), 0, false)
	return err == nil && m != nil
}

const patternTimeout = 100 * time.Millisecond
