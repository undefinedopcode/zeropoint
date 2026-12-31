package style

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Motion: transitions' and animations' properties, as they're written
// (lists, a comma between items), read by Transitions and Animations; the
// easing functions; and Interpolate, which blends two styles' values of a
// property for the engine to show a step of one.

// Motion is an element's transition-* and animation-* values.
type Motion struct {
	TransitionProperty, TransitionDuration, TransitionTimingFunction, TransitionDelay []css.Token

	AnimationName, AnimationDuration, AnimationTimingFunction, AnimationDelay,
	AnimationIterationCount, AnimationDirection, AnimationFillMode, AnimationPlayState []css.Token
}

var transitionParts = []string{"transition-property", "transition-duration", "transition-timing-function", "transition-delay", "transition-behavior"}

// (in the order Chrome has them)
var animationParts = []string{"animation-duration", "animation-timing-function", "animation-delay",
	"animation-iteration-count", "animation-direction", "animation-fill-mode", "animation-play-state", "animation-name"}

// (animationParts' places)
const (
	partDuration = iota
	partEase
	partDelay
	partCount
	partDirection
	partFill
	partPlay
	partName
)

func init() {
	m := func(s *Style) *Motion { return &s.Motion }
	fields := map[string]func(s *Style) *[]css.Token{
		"transition-property":        func(s *Style) *[]css.Token { return &m(s).TransitionProperty },
		"transition-duration":        func(s *Style) *[]css.Token { return &m(s).TransitionDuration },
		"transition-timing-function": func(s *Style) *[]css.Token { return &m(s).TransitionTimingFunction },
		"transition-delay":           func(s *Style) *[]css.Token { return &m(s).TransitionDelay },
		"animation-name":             func(s *Style) *[]css.Token { return &m(s).AnimationName },
		"animation-duration":         func(s *Style) *[]css.Token { return &m(s).AnimationDuration },
		"animation-timing-function":  func(s *Style) *[]css.Token { return &m(s).AnimationTimingFunction },
		"animation-delay":            func(s *Style) *[]css.Token { return &m(s).AnimationDelay },
		"animation-iteration-count":  func(s *Style) *[]css.Token { return &m(s).AnimationIterationCount },
		"animation-direction":        func(s *Style) *[]css.Token { return &m(s).AnimationDirection },
		"animation-fill-mode":        func(s *Style) *[]css.Token { return &m(s).AnimationFillMode },
		"animation-play-state":       func(s *Style) *[]css.Token { return &m(s).AnimationPlayState },
	}
	initial := map[string]string{"transition-property": "all", "transition-duration": "0s", "transition-timing-function": "ease",
		"transition-delay": "0s", "transition-behavior": "normal", "animation-name": "none", "animation-duration": "auto", "animation-timing-function": "ease",
		"animation-delay": "0s", "animation-iteration-count": "1", "animation-direction": "normal",
		"animation-fill-mode": "none", "animation-play-state": "running"}
	for name, get := range fields {
		set := tokens(get, false)
		if name == "animation-name" {
			whole := set
			set = func(c *computer, v []css.Token) bool { return whole(c, animationNames(v)) }
		}
		if name == "transition-property" || strings.HasSuffix(name, "timing-function") {
			whole := set
			set = func(c *computer, v []css.Token) bool {
				items := list(v)
				for _, it := range items {
					if name != "transition-property" {
						if !isEasing(it) {
							return false
						}
						continue
					}
					k := kw(it)
					if k == "" || len(items) > 1 && k == "none" || isWide(k) || k == "default" {
						return false
					}
				}
				return whole(c, v)
			}
		}
		if strings.HasSuffix(name, "duration") || strings.HasSuffix(name, "delay") || name == "animation-iteration-count" {
			whole := set
			set = func(c *computer, v []css.Token) bool {
				least := -math.MaxFloat64 // (calculated below what's allowed, it's that)
				if !strings.HasSuffix(name, "delay") {
					least = 0
				}
				v, ok := c.workedOut(v, least)
				return ok && whole(c, v)
			}
		}
		if ok := motionItem(name); ok != nil {
			whole := set
			set = func(c *computer, v []css.Token) bool {
				for _, it := range list(v) {
					if !ok(it) {
						return false
					}
				}
				return whole(c, v)
			}
		}
		reg(name, false, initial[name], set, field(get))
		aliases["-webkit-"+name] = name
	}
	for _, name := range []string{"transition-timing-function", "animation-timing-function"} {
		canonical[name] = func(v []css.Token) (string, bool) {
			var out []string
			for _, it := range list(v) {
				if !isEasing(it) {
					return "", false
				}
				out = append(out, easingText(it, false))
			}
			return strings.Join(out, ", "), true
		}
	}
	canonical["transition-property"] = func(v []css.Token) (string, bool) { return transitioned(v), true }
	shorthands["transition"] = shorthand{fixed(transitionParts...), func(v []css.Token, _ string) []longhand {
		return motionItems(v, transitionParts, initial, transitionWord)
	}}
	shorthands["animation"] = shorthand{fixed(append(slices.Clone(animationParts), "animation-timeline", "animation-range-start", "animation-range-end")...), func(v []css.Token, _ string) []longhand {
		ls := motionItems(v, animationParts, initial, animationWord)
		if ls == nil {
			return nil
		}
		// (what the shorthand can't say, it puts back)
		return append(ls, longhand{"animation-timeline", css.Tokenize("auto")},
			longhand{"animation-range-start", css.Tokenize("normal")}, longhand{"animation-range-end", css.Tokenize("normal")})
	}}
}

// motionItem says whether an item of property name's list is one (nil:
// that's seen to elsewhere).
func motionItem(name string) func(it []css.Token) bool {
	words := func(of ...string) func([]css.Token) bool {
		return func(it []css.Token) bool { return slices.Contains(of, kw(it)) }
	}
	switch name {
	case "animation-duration", "transition-duration", "animation-delay", "transition-delay":
		return func(it []css.Token) bool {
			if name == "animation-duration" && kw(it) == "auto" {
				return true
			}
			t, ok := timeOf(it)
			return ok && it[0].Kind != css.Number && (t >= 0 || strings.HasSuffix(name, "delay"))
		}
	case "animation-iteration-count":
		return func(it []css.Token) bool {
			return kw(it) == "infinite" || len(it) == 1 && it[0].Kind == css.Number && it[0].Num >= 0 ||
				len(it) > 0 && it[0].Kind == css.Function && isMath(strings.ToLower(it[0].Value))
		}
	case "animation-direction":
		return words("normal", "reverse", "alternate", "alternate-reverse")
	case "animation-fill-mode":
		return words("none", "forwards", "backwards", "both")
	case "animation-play-state":
		return words("running", "paused")
	case "animation-name":
		return func(it []css.Token) bool {
			if len(it) == 1 && it[0].Kind == css.String {
				return it[0].Value != ""
			}
			k := kw(it)
			return k != "" && k != "default" && !isWide(k)
		}
	}
	return nil
}

// animationNames is animation-name's v with the names given as strings as
// identifiers, but those that'd be keywords.
func animationNames(v []css.Token) []css.Token {
	if !slices.ContainsFunc(v, func(t css.Token) bool { return t.Kind == css.String || t.IsIdent("none") }) {
		return v
	}
	v = slices.Clone(v)
	for i, t := range v {
		if t.IsIdent("none") {
			v[i].Value = "none"
		}
		if k := strings.ToLower(t.Value); t.Kind == css.String && k != "" && k != "none" && k != "default" && !isWide(k) {
			v[i] = css.Token{Kind: css.Ident, Value: t.Value}
		}
	}
	return v
}

// motionText is the transition or animation shorthand of its longhands'
// values as declared, as Chrome writes it: an animation's items whole, a
// transition's with what's initial left out; an item past the end of a
// list goes without that part. "" if they can't be said as one. That may
// say something else than vals, read back; if exact, it doesn't.
func motionText(name string, vals []string, exact bool) string {
	parts, whole := transitionParts, false
	if name == "animation" {
		if vals[len(animationParts)] != "auto" || vals[len(animationParts)+1] != "normal" || vals[len(animationParts)+2] != "normal" {
			return ""
		}
		parts, whole = animationParts, true
	}
	n := 0
	lists := make([][]string, len(parts))
	for i := range parts {
		lists[i] = splitList(vals[i])
		n = max(n, len(lists[i]))
	}
	if exact {
		for _, l := range lists {
			if len(l) != n {
				return ""
			}
		}
	}
	items := make([]string, n)
	for i := range items {
		var w []string
		for k, l := range lists {
			if i >= len(l) {
				continue
			}
			shown := whole || l[i] != initialOf(parts[k]) || exact && parts[k] == "transition-duration" && lists[k+2][i] != "0s"
			if shown {
				w = append(w, l[i])
			}
		}
		if w == nil {
			w = []string{"all"}
		}
		items[i] = strings.Join(w, " ")
	}
	return strings.Join(items, ", ")
}

// splitList is a serialized list's items (commas in functions and strings
// aren't between them).
func splitList(s string) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

// motionItems expands transition or animation: each comma-separated item's
// words sorted into the longhands by which (it gives the part's index,
// -1 for a word that fits none).
func motionItems(v []css.Token, parts []string, initial map[string]string, which func(w []css.Token, have []bool) int) []longhand {
	lists := make([][]css.Token, len(parts))
	for i, item := range css.SplitTop(v, css.Comma) {
		have := make([]bool, len(parts))
		vals := make([][]css.Token, len(parts))
		for _, w := range words(item) {
			p := which(w, have)
			if p == -2 {
				continue
			}
			if p < 0 || have[p] {
				return nil
			}
			have[p], vals[p] = true, w
		}
		for p := range parts {
			if i > 0 {
				lists[p] = append(lists[p], css.Token{Kind: css.Comma})
			}
			if vals[p] == nil {
				vals[p] = css.Tokenize(initial[parts[p]])
			}
			lists[p] = append(lists[p], vals[p]...)
		}
	}
	out := make([]longhand, len(parts))
	for p := range parts {
		out[p] = longhand{parts[p], lists[p]}
	}
	return out
}

// workedOut is v, a list of times or numbers, with its calculations done.
func (c *computer) workedOut(v []css.Token, least float64) ([]css.Token, bool) {
	if !slices.ContainsFunc(v, func(t css.Token) bool { return t.Kind == css.Function }) {
		return v, true
	}
	var out []css.Token
	for i, it := range css.SplitTop(v, css.Comma) {
		if i > 0 {
			out = append(out, css.Token{Kind: css.Comma})
		}
		it = css.TrimWS(it)
		if len(it) > 0 && it[0].Kind == css.Function {
			e, ok := c.u.parseMath(it)
			if !ok {
				return nil, false
			}
			switch n, ok := e.fold(); {
			case ok && n.kind == kTime:
				it = []css.Token{{Kind: css.Dimension, Num: max(used(n.n, math.MaxFloat32), least), Unit: "s"}}
			case ok && n.kind == kNumber:
				it = []css.Token{{Kind: css.Number, Num: max(used(n.n, math.MaxFloat32), least)}}
			default:
				return nil, false
			}
		}
		out = append(out, it...)
	}
	return out, true
}

// timeOf reads a time, or a calculation of one (a calculated one is never
// too small: it's taken to what's allowed).
func timeOf(w []css.Token) (float64, bool) {
	if len(w) == 1 {
		return parseTime(w[0])
	}
	if len(w) == 0 || w[0].Kind != css.Function || !isMath(strings.ToLower(w[0].Value)) {
		return 0, false
	}
	e, ok := (&units{zoom: 1}).parseMath(w)
	if !ok || e.kind() != kTime {
		return 0, false
	}
	return 0, true
}

func isTime(w []css.Token) bool {
	_, ok := timeOf(w)
	return ok && w[0].Kind != css.Number
}

// transitioned is transition-property as it's written: the properties
// there are in lower case, other names as they were given.
func transitioned(v []css.Token) string {
	var out []string
	for _, it := range list(v) {
		t := strings.TrimSpace(css.Serialize(it))
		if k := strings.ToLower(t); !strings.HasPrefix(k, "--") {
			_, long := props[k]
			_, short := shorthands[k]
			if long || short || k == "all" || k == "none" || aliases[k] != "" || isWide(k) {
				t = k
			}
		}
		out = append(out, t)
	}
	return strings.Join(out, ", ")
}

func isEasing(w []css.Token) bool {
	_, ok := parseEasing(w)
	return ok
}

func transitionWord(w []css.Token, have []bool) int {
	switch {
	case isTime(w):
		if t, _ := timeOf(w); !have[1] && t >= 0 {
			return 1
		}
		return 3
	case isEasing(w):
		return 2
	case len(w) == 1 && w[0].Kind == css.Ident:
		if strings.EqualFold(w[0].Value, "allow-discrete") || strings.EqualFold(w[0].Value, "normal") {
			return 4
		}
		if k := kw(w); isWide(k) || k == "default" {
			return -1
		}
		return 0
	}
	return -1
}

func animationWord(w []css.Token, have []bool) int {
	k := ""
	if len(w) == 1 && w[0].Kind == css.Ident {
		k = strings.ToLower(w[0].Value)
	}
	switch {
	case isTime(w), k == "auto" && !have[partDuration]:
		if t, _ := timeOf(w); !have[partDuration] && t >= 0 {
			return partDuration
		}
		return partDelay
	case isEasing(w) && !have[partEase]:
		return partEase
	case len(w) == 1 && w[0].Kind == css.Number || k == "infinite" && !have[partCount]:
		return partCount
	case (k == "normal" || k == "reverse" || k == "alternate" || k == "alternate-reverse") && !have[partDirection]:
		return partDirection
	case (k == "forwards" || k == "backwards" || k == "both" || k == "none") && !have[partFill]:
		return partFill
	case (k == "running" || k == "paused") && !have[partPlay]:
		return partPlay
	case k != "" || len(w) == 1 && w[0].Kind == css.String:
		return partName
	}
	return -1
}

// list is a motion longhand's items.
func list(v []css.Token) [][]css.Token {
	var out [][]css.Token
	for _, it := range css.SplitTop(v, css.Comma) {
		out = append(out, css.TrimWS(it))
	}
	return out
}

func at(l [][]css.Token, i int) []css.Token {
	if len(l) == 0 {
		return nil
	}
	return l[i%len(l)]
}

func seconds(v []css.Token) float64 {
	if len(v) == 1 {
		if s, ok := parseTime(v[0]); ok {
			return s
		}
	}
	return 0
}

// Moves says whether the style has transitions or animations.
func (s *Style) Moves() bool {
	m := &s.Motion
	zero := func(v []css.Token) bool {
		for _, t := range v {
			if t.Kind == css.Whitespace || t.Kind == css.Comma {
				continue
			}
			if d, ok := parseTime(t); !ok || d != 0 {
				return false
			}
		}
		return true
	}
	return kw(m.AnimationName) != "none" || !zero(m.TransitionDuration) || !zero(m.TransitionDelay)
}

// Transition is one property's transition.
type Transition struct {
	Property        string // a longhand, a shorthand or all
	Duration, Delay float64
	Ease            Easing
	Discrete        bool // transition-behavior: allow-discrete
}

// Transitions are the element's transitions, in order: those that
// don't run (their duration and delay add up to no time) too, as a
// later one for a property takes the place of an earlier one.
func (s *Style) Transitions() []Transition {
	m := &s.Motion
	props := list(m.TransitionProperty)
	durs, eases, delays := list(m.TransitionDuration), list(m.TransitionTimingFunction), list(m.TransitionDelay)
	behaviors := strings.Split(s.SaidValue("transition-behavior"), ", ")
	var out []Transition
	for i, p := range props {
		if len(p) != 1 || p[0].Kind != css.Ident || strings.EqualFold(p[0].Value, "none") {
			continue
		}
		name := p[0].Value
		if !strings.HasPrefix(name, "--") {
			name = strings.ToLower(name)
		}
		t := Transition{Property: name, Duration: max(0, seconds(at(durs, i))), Delay: seconds(at(delays, i))}
		t.Ease, _ = parseEasing(at(eases, i))
		t.Discrete = behaviors[i%len(behaviors)] == "allow-discrete"
		out = append(out, t)
	}
	return out
}

// Animation is one of an element's animations.
type Animation struct {
	Name            string
	Duration, Delay float64
	Ease            Easing
	Iterations      float64 // +Inf for infinite
	Direction       string  // normal reverse alternate alternate-reverse
	Fill            string  // none forwards backwards both
	Paused          bool
	Comp            Composite
	// AutoDuration: its duration is auto. Timeline is its
	// animation-timeline (auto: the document's), RangeStart and RangeEnd
	// its animation-range.
	AutoDuration                   bool
	Timeline, RangeStart, RangeEnd string
}

// Animations are the element's animations, by name.
func (s *Style) Animations() []Animation {
	m := &s.Motion
	names := list(m.AnimationName)
	comps := strings.Split(s.SaidValue("animation-composition"), ", ")
	said := func(p, initial string) func(i int) string {
		l := strings.Split(s.SaidValue(p), ", ")
		return func(i int) string { return orDefault(l[i%len(l)], initial) }
	}
	timelines, starts, ends := said("animation-timeline", "auto"), said("animation-range-start", "normal"), said("animation-range-end", "normal")
	var out []Animation
	for i, n := range names {
		if len(n) != 1 || n[0].Kind != css.Ident && n[0].Kind != css.String || n[0].Kind == css.Ident && strings.EqualFold(n[0].Value, "none") {
			continue
		}
		a := Animation{Name: n[0].Value, Duration: max(0, seconds(at(list(m.AnimationDuration), i))),
			Delay: seconds(at(list(m.AnimationDelay), i)), Iterations: 1, Direction: "normal", Fill: "none"}
		a.Ease, _ = parseEasing(at(list(m.AnimationTimingFunction), i))
		if it := at(list(m.AnimationIterationCount), i); len(it) == 1 {
			switch {
			case it[0].IsIdent("infinite"):
				a.Iterations = math.Inf(1)
			case it[0].Kind == css.Number && it[0].Num >= 0:
				a.Iterations = it[0].Num
			}
		}
		if d := kw(at(list(m.AnimationDirection), i)); d == "reverse" || d == "alternate" || d == "alternate-reverse" {
			a.Direction = d
		}
		if f := kw(at(list(m.AnimationFillMode), i)); f == "forwards" || f == "backwards" || f == "both" {
			a.Fill = f
		}
		a.Comp = CompositeOf(comps[i%len(comps)])
		a.Paused = kw(at(list(m.AnimationPlayState), i)) == "paused"
		if d := at(list(m.AnimationDuration), i); len(d) == 0 || kw(d) == "auto" {
			a.AutoDuration = true
		}
		a.Timeline, a.RangeStart, a.RangeEnd = timelines(i), starts(i), ends(i)
		out = append(out, a)
	}
	return out
}

// ------------------------------------------------------------- easing --

// Easing is a timing function.
type Easing struct {
	bezier         bool  // written as a cubic-bezier(), if one of the keywords'
	kind           uint8 // 0 cubic bezier, 1 steps, 2 linear()
	x1, y1, x2, y2 float64
	steps          int
	jump           string       // start end none both
	pts            [][2]float64 // linear(): input, output
}

var easeKeywords = map[string][4]float64{"ease": {0.25, 0.1, 0.25, 1}, "linear": {0, 0, 1, 1},
	"ease-in": {0.42, 0, 1, 1}, "ease-out": {0, 0, 0.58, 1}, "ease-in-out": {0.42, 0, 0.58, 1}}

// ParseEasing reads a timing function, as CSS gives one.
func ParseEasing(v string) (Easing, bool) { return parseEasing(css.Tokenize(v)) }

// Linear is the linear timing function.
var Linear = Easing{x1: 0, y1: 0, x2: 1, y2: 1}

// easingText is a timing function as declared (computed: as computed, the
// step keywords being functions by then).
func easingText(w []css.Token, computed bool) string {
	w = css.TrimWS(w)
	if k := kw(w); k != "" && !(computed && strings.HasPrefix(k, "step-")) {
		return k
	}
	e, ok := parseEasing(w)
	if !ok || !computed && e.kind == 1 && len(w) > 1 && w[1].Kind == css.Function {
		return written(w)
	}
	if e.kind == 1 && slices.ContainsFunc(w, func(t css.Token) bool { return t.IsIdent("jump-start") }) {
		return "steps(" + strconv.Itoa(e.steps) + ", jump-start)"
	}
	return e.String()
}

// parseEasing reads a timing function (ease if there's none).
func parseEasing(w []css.Token) (Easing, bool) {
	ease := Easing{x1: 0.25, y1: 0.1, x2: 0.25, y2: 1}
	w = css.TrimWS(w)
	if len(w) == 0 {
		return ease, false
	}
	if len(w) == 1 && w[0].Kind == css.Ident {
		k := strings.ToLower(w[0].Value)
		if c, ok := easeKeywords[k]; ok {
			return Easing{x1: c[0], y1: c[1], x2: c[2], y2: c[3]}, true
		}
		switch k {
		case "step-start":
			return Easing{kind: 1, steps: 1, jump: "start"}, true
		case "step-end":
			return Easing{kind: 1, steps: 1, jump: "end"}, true
		}
		return ease, false
	}
	if w[0].Kind != css.Function {
		return ease, false
	}
	inner, end := css.Block(w, 0)
	if end != len(w) {
		return ease, false
	}
	args := css.SplitTop(inner, css.Comma)
	for i := range args {
		args[i] = css.TrimWS(args[i])
	}
	num := func(a []css.Token) (float64, bool) {
		return (&units{zoom: 1}).parseNumber(a)
	}
	switch strings.ToLower(w[0].Value) {
	case "cubic-bezier":
		if len(args) != 4 {
			return ease, false
		}
		var v [4]float64
		for i := range v {
			n, ok := num(args[i])
			if !ok {
				return ease, false
			}
			v[i] = n
		}
		if v[0] < 0 || v[0] > 1 || v[2] < 0 || v[2] > 1 {
			return ease, false
		}
		return Easing{x1: v[0], y1: v[1], x2: v[2], y2: v[3], bezier: true}, true
	case "steps":
		if len(args) < 1 || len(args) > 2 {
			return ease, false
		}
		n, ok := num(args[0])
		if len(args[0]) > 1 {
			n = math.Floor(n + 0.5) // (calculated)
		}
		if !ok || n < 1 || n != math.Trunc(n) || len(args[0]) == 1 && !args[0][0].Int {
			return ease, false
		}
		e := Easing{kind: 1, steps: int(n), jump: "end"}
		if len(args) == 2 {
			switch kw(args[1]) {
			case "start", "jump-start":
				e.jump = "start"
			case "end", "jump-end":
			case "jump-none":
				e.jump = "none"
				if n < 2 {
					return ease, false
				}
			case "jump-both":
				e.jump = "both"
			default:
				return ease, false
			}
		}
		return e, true
	case "linear":
		e := Easing{kind: 2}
		for _, a := range args {
			if len(a) == 0 || a[0].Kind != css.Number {
				return ease, false
			}
			out := a[0].Num
			var ins []float64
			for _, t := range a[1:] {
				if t.Kind == css.Percentage {
					ins = append(ins, t.Num/100)
				} else if t.Kind != css.Whitespace {
					return ease, false
				}
			}
			if len(ins) == 0 {
				e.pts = append(e.pts, [2]float64{math.NaN(), out})
			}
			for _, in := range ins {
				e.pts = append(e.pts, [2]float64{in, out})
			}
		}
		if len(e.pts) < 2 {
			return ease, false
		}
		e.fillLinear()
		return e, true
	}
	return ease, false
}

// fillLinear gives linear()'s points without an input theirs: the ends 0
// and 1, the others spread evenly between their neighbours.
func (e *Easing) fillLinear() {
	p := e.pts
	if math.IsNaN(p[0][0]) {
		p[0][0] = 0
	}
	if math.IsNaN(p[len(p)-1][0]) {
		p[len(p)-1][0] = 1
	}
	for i := 1; i < len(p); i++ {
		if !math.IsNaN(p[i][0]) {
			p[i][0] = max(p[i][0], p[i-1][0])
			continue
		}
		j := i
		for math.IsNaN(p[j][0]) {
			j++
		}
		for k := i; k < j; k++ {
			p[k][0] = p[i-1][0] + (p[j][0]-p[i-1][0])*float64(k-i+1)/float64(j-i+1)
		}
	}
}

// At is the eased progress at t (0 to 1; before and after for fill).
func (e Easing) At(t float64) float64 {
	switch e.kind {
	case 1:
		n := float64(e.steps)
		step := math.Floor(t * n)
		switch e.jump {
		case "start":
			step++
		case "both":
			step++
			n++
		case "none":
			n--
		}
		if t >= 0 && step < 0 {
			step = 0
		}
		if t <= 1 && step > n {
			step = n
		}
		return step / n
	case 2:
		p := e.pts
		if t <= p[0][0] {
			return p[0][1]
		}
		for i := 1; i < len(p); i++ {
			if t <= p[i][0] {
				if p[i][0] == p[i-1][0] {
					return p[i][1]
				}
				f := (t - p[i-1][0]) / (p[i][0] - p[i-1][0])
				return p[i-1][1] + (p[i][1]-p[i-1][1])*f
			}
		}
		return p[len(p)-1][1]
	}
	if e.x1 == e.y1 && e.x2 == e.y2 {
		return t // linear
	}
	if t <= 0 || t >= 1 {
		return t
	}
	// Solve x(u) = t for u, then y(u): with the steps and sums Chrome does
	// it by, so what comes of it is the same to the last digit.
	coef := func(p1, p2 float64) (a, b, c float64) {
		c = 3 * p1
		b = 3*(p2-p1) - c
		return 1 - c - b, b, c
	}
	ax, bx, cx := coef(e.x1, e.x2)
	ay, by, cy := coef(e.y1, e.y2)
	x := func(u float64) float64 { return ((ax*u+bx)*u + cx) * u }
	y := func(u float64) float64 { return ((ay*u+by)*u + cy) * u }
	const pieces, near = 10, 1e-7
	lo, hi, u := 0.0, 1.0, t
	was := 0.0
	for i := 1; i <= pieces; i++ {
		at := x(float64(i) / pieces)
		if t <= at {
			hi = float64(i) / pieces
			lo = hi - 1.0/pieces
			u = lo + (hi-lo)*(t-was)/(at-was)
			break
		}
		was = at
	}
	for range 4 { // Newton's method, falling back to bisection
		off := x(u) - t
		if math.Abs(off) < near {
			return y(u)
		}
		d := (3*ax*u+2*bx)*u + cx
		if math.Abs(d) < 1e-6 {
			break
		}
		u -= off / d
	}
	if math.Abs(x(u)-t) < near {
		return y(u)
	}
	for range 60 {
		u = (lo + hi) / 2
		off := x(u) - t
		if math.Abs(off) < near {
			break
		}
		if off < 0 {
			lo = u
		} else {
			hi = u
		}
	}
	return y(u)
}

// ------------------------------------------------------- interpolation --

type blender struct {
	val func(s *Style) any
	// blend sets dst to a step t between a and b, false if it can't
	// (then the value switches halfway).
	blend func(dst, a, b *Style, t float64) bool
}

var blenders = map[string]blender{}

func lerp32(a, b float32, t float64) float32 {
	if t == adding {
		return a + b
	}
	return a + float32(t)*(b-a)
}

func blendLength(a, b Length, t float64) (Length, bool) {
	if a.Kind != Fixed || b.Kind != Fixed || a.HasAnchor() || b.HasAnchor() {
		return b, false
	}
	if a.expr != nil || b.expr != nil {
		return blendLengths(a, b, t), true
	}
	return Length{Px: lerp32(a.Px, b.Px, t), Pct: lerp32(a.Pct, b.Pct, t), pct: a.hasPct() || b.hasPct()}, true
}

func blendColor(a, b Color, t float64) Color {
	if p, wa := a.spaced(); true {
		if q, wb := b.spaced(); wa || wb {
			// (not both of the old syntaxes: in Oklab)
			if t != adding {
				return lerpSpaced(p, q, t, spOklab, "").color()
			}
			p, q = p.to(spOklab), q.to(spOklab)
			for i := range p.v {
				p.v[i] += q.v[i]
			}
			p.a = min(1, p.a+q.a)
			return p.color()
		}
	}
	// In premultiplied alpha: from transparent, only the alpha changes.
	al := min(1, lerp32(a.A, b.A, t))
	if al <= 0 {
		return Color{}
	}
	c := func(x, y float32) float32 { return lerp32(x*a.A, y*b.A, t) / al }
	return Color{R: c(a.R, b.R), G: c(a.G, b.G), B: c(a.B, b.B), A: al}
}

func blendShadows(a, b []Shadow, t float64) ([]Shadow, bool) {
	n := max(len(a), len(b))
	out := make([]Shadow, n)
	for i := range n {
		var x, y Shadow
		switch {
		case i < len(a) && i < len(b):
			x, y = a[i], b[i]
		case i < len(a):
			x = a[i]
			y = Shadow{Inset: x.Inset}
		default:
			y = b[i]
			x = Shadow{Inset: y.Inset}
		}
		if x.Inset != y.Inset {
			return nil, false
		}
		out[i] = Shadow{X: lerp32(x.X, y.X, t), Y: lerp32(x.Y, y.Y, t), Blur: max(0, lerp32(x.Blur, y.Blur, t)),
			Spread: lerp32(x.Spread, y.Spread, t), Color: blendColor(x.Color, y.Color, t), Inset: x.Inset}
	}
	return out, true
}

// identity is a transform function that does nothing, of f's kind.
func identity(f TransformFn) TransformFn {
	id := TransformFn{Name: f.Name, Skew: f.Skew, In3D: f.In3D}
	switch f.Name {
	case "scale":
		id.N[0], id.N[1], id.N[2] = 1, 1, 1
	case "matrix":
		id.N[0], id.N[3] = 1, 1
	case "matrix3d":
		id.N[0], id.N[5], id.N[10], id.N[15] = 1, 1, 1, 1
	case "rotate3d":
		id.N[0], id.N[1], id.N[2] = f.N[0], f.N[1], f.N[2] // (no turn, about the same axis)
	}
	return id
}

func blendTransforms(a, b []TransformFn, t float64) ([]TransformFn, bool) {
	if len(a) == 0 && len(b) == 0 {
		return nil, true
	}
	if len(a) == 0 {
		a = make([]TransformFn, len(b))
		for i, f := range b {
			a[i] = identity(f)
		}
	}
	if len(b) == 0 {
		b = make([]TransformFn, len(a))
		for i, f := range a {
			b[i] = identity(f)
		}
	}
	// Those that pair up blend by their arguments; the rest of the lists,
	// as matrices.
	n := 0
	for n < min(len(a), len(b)) && pairs(a[n], b[n]) {
		n++
	}
	if n == min(len(a), len(b)) && len(a) != len(b) {
		// One the other's start: it goes on with nothing turning.
		for len(a) < len(b) {
			a = append(a, identity(b[len(a)]))
		}
		for len(b) < len(a) {
			b = append(b, identity(a[len(b)]))
		}
		n = len(a)
	}
	out := make([]TransformFn, n, n+1)
	if n < len(a) || n < len(b) {
		m, ok := blendMatrices(a[n:], b[n:], t)
		if !ok {
			return nil, false
		}
		out = append(out, m)
	}
	for i := range n {
		f := TransformFn{Name: a[i].Name, Skew: a[i].Skew, In3D: a[i].In3D || b[i].In3D}
		for j := range 2 {
			l, ok := blendLength(a[i].L[j], b[i].L[j], t)
			if !ok {
				return nil, false
			}
			f.L[j] = l
		}
		for j := range 16 {
			f.N[j] = mix(a[i].N[j], b[i].N[j], t)
		}
		if f.Name == "perspective" {
			// By how much nearer it brings things: 0, at no distance.
			far := func(d float64) float64 {
				if d == 0 {
					return 0
				}
				return 1 / max(d, 1)
			}
			if f.N[0] = mix(far(a[i].N[0]), far(b[i].N[0]), t); f.N[0] > 0 {
				f.N[0] = 1 / f.N[0]
			} else {
				f.N[0] = 0
			}
		}
		out[i] = f
	}
	return out, true
}

func blendFilters(a, b []FilterFn, t float64) ([]FilterFn, bool) {
	for i := range min(len(a), len(b)) {
		if a[i].Name != b[i].Name {
			return nil, false
		}
	}
	for _, f := range slices.Concat(a, b) {
		if f.Name == "url" {
			return nil, false
		}
	}
	// The longer list's last ones blend with doing nothing.
	n := max(len(a), len(b))
	out := make([]FilterFn, n)
	for i := range n {
		var x, y FilterFn
		switch {
		case i >= len(a):
			x, y = filterNone(b[i]), b[i]
		case i >= len(b):
			x, y = a[i], filterNone(a[i])
		default:
			x, y = a[i], b[i]
		}
		s, _ := blendShadows([]Shadow{x.Shadow}, []Shadow{y.Shadow}, t)
		f := FilterFn{Name: x.Name, Amount: mix(x.Amount, y.Amount, t), Shadow: s[0]}
		switch {
		case t == adding: // (not kept in range till it's blended)
			f.Amount -= filterNone(x).Amount
		default:
			if f.Name != "hue-rotate" {
				f.Amount = max(0, f.Amount)
			}
			if filterAll[f.Name] {
				f.Amount = min(1, f.Amount)
			}
		}
		out[i] = f
	}
	return out, true
}

func init() {
	length := func(get func(*Style) *Length) blender {
		return blender{func(s *Style) any { return *get(s) }, func(dst, a, b *Style, t float64) bool {
			l, ok := blendLength(*get(a), *get(b), t)
			*get(dst) = l
			return ok
		}}
	}
	color := func(get func(*Style) *Color) blender {
		return blender{func(s *Style) any { return *get(s) }, func(dst, a, b *Style, t float64) bool {
			*get(dst) = blendColor(*get(a), *get(b), t)
			return true
		}}
	}
	float := func(get func(*Style) *float32, low float32) blender {
		return blender{func(s *Style) any { return *get(s) }, func(dst, a, b *Style, t float64) bool {
			*get(dst) = max(low, lerp32(*get(a), *get(b), t))
			return true
		}}
	}
	// Borders' widths are whole pixels, at least one if any.
	line := func(get func(*Style) *float32, low float32) blender {
		return blender{func(s *Style) any { return *get(s) }, func(dst, a, b *Style, t float64) bool {
			w := max(low, lerp32(*get(a), *get(b), t))
			if w > 0 && w < 1 {
				w = 1
			}
			// (a hair over: 6.9999995 is 7 rounded wrong)
			*get(dst) = float32(math.Trunc(float64(w) + math.Copysign(1e-4, float64(w))))
			return true
		}}
	}
	for i, side := range sideNames {
		blenders["margin-"+side] = length(func(s *Style) *Length { return &s.Margin[i] })
		blenders["padding-"+side] = length(func(s *Style) *Length { return &s.Padding[i] })
		blenders[side] = length(func(s *Style) *Length { return &s.Inset[i] })
		blenders["border-"+side+"-color"] = color(func(s *Style) *Color { return &s.Border[i].Color })
		blenders["border-"+side+"-width"] = line(func(s *Style) *float32 { return &s.Border[i].Width }, 0)
	}
	for i, corner := range cornerNames {
		blenders["border-"+corner+"-radius"] = blender{func(s *Style) any { return s.Radius[i] }, func(dst, a, b *Style, t float64) bool {
			x, ok1 := blendLength(a.Radius[i][0], b.Radius[i][0], t)
			y, ok2 := blendLength(a.Radius[i][1], b.Radius[i][1], t)
			dst.Radius[i] = [2]Length{x, y}
			return ok1 && ok2
		}}
	}
	for name, get := range map[string]func(*Style) *Length{"width": func(s *Style) *Length { return &s.Width },
		"height": func(s *Style) *Length { return &s.Height }, "min-width": func(s *Style) *Length { return &s.MinWidth },
		"min-height": func(s *Style) *Length { return &s.MinHeight }, "max-width": func(s *Style) *Length { return &s.MaxWidth },
		"max-height": func(s *Style) *Length { return &s.MaxHeight }, "flex-basis": func(s *Style) *Length { return &s.FlexBasis },
		"row-gap": func(s *Style) *Length { return &s.RowGap }, "column-gap": func(s *Style) *Length { return &s.ColumnGap },
		"text-underline-offset": func(s *Style) *Length { return &s.TextUnderlineOffset },
	} {
		blenders[name] = length(get)
		if name == "flex-basis" || strings.HasSuffix(name, "width") || strings.HasSuffix(name, "height") {
			blenders[name] = blender{func(s *Style) any { return *get(s) }, func(dst, a, b *Style, t float64) bool {
				l, ok := blendSize(*get(a), *get(b), t, dst.InterpolateSize == "allow-keywords")
				if l.Kind == Fixed && l.expr == nil && !l.HasPct() && l.Px < 0 {
					l.Px = 0
				}
				*get(dst) = l
				return ok
			}}
		}
	}
	blenders["text-indent"] = blender{func(s *Style) any { return [3]any{s.TextIndent, s.IndentHangs, s.IndentEach} }, func(dst, a, b *Style, t float64) bool {
		if a.IndentHangs != b.IndentHangs || a.IndentEach != b.IndentEach {
			return false
		}
		l, ok := blendLength(a.TextIndent, b.TextIndent, t)
		if ok {
			dst.TextIndent, dst.IndentHangs, dst.IndentEach = l, a.IndentHangs, a.IndentEach
		}
		return ok
	}}
	blenders["color"] = color(func(s *Style) *Color { return &s.Color })
	blenders["background-color"] = color(func(s *Style) *Color { return &s.Background.Color })
	blenders["outline-color"] = color(func(s *Style) *Color { return &s.Outline.Color })
	blenders["text-decoration-color"] = color(func(s *Style) *Color { return &s.TextDecoration.Color })
	blenders["opacity"] = blender{func(s *Style) any { return s.Opacity }, func(dst, a, b *Style, t float64) bool {
		dst.Opacity = min(1, max(0, lerp32(a.Opacity, b.Opacity, t)))
		return true
	}}
	blenders["outline-width"] = line(func(s *Style) *float32 { return &s.Outline.Width }, 0)
	blenders["outline-offset"] = line(func(s *Style) *float32 { return &s.OutlineOffset }, -1e9)
	// (pct: its value, if there's a percentage in it; px is what that is)
	spacing := func(px func(*Style) *float32, pct func(*Style) *Length) blender {
		of := func(s *Style) Length {
			if l := *pct(s); l != (Length{}) {
				return l
			}
			return Px(*px(s))
		}
		return blender{func(s *Style) any { return of(s) }, func(dst, a, b *Style, t float64) bool {
			l, ok := blendLength(of(a), of(b), t)
			if *pct(dst) = (Length{}); l.HasPct() {
				*pct(dst) = l
			}
			*px(dst) = l.Resolve(dst.Font.Size)
			return ok
		}}
	}
	blenders["letter-spacing"] = spacing(func(s *Style) *float32 { return &s.LetterSpacing }, func(s *Style) *Length { return &s.LetterPct })
	blenders["word-spacing"] = spacing(func(s *Style) *float32 { return &s.WordSpacing }, func(s *Style) *Length { return &s.WordPct })
	blenders["flex-grow"] = float(func(s *Style) *float32 { return &s.FlexGrow }, 0)
	blenders["flex-shrink"] = float(func(s *Style) *float32 { return &s.FlexShrink }, 0)
	blenders["font-size"] = float(func(s *Style) *float32 { return &s.Font.Size }, 0)
	blenders["font-weight"] = blender{func(s *Style) any { return s.Font.Weight }, func(dst, a, b *Style, t float64) bool {
		dst.Font.Weight = quarters(min(1000, max(1, mixed(a.Font.Weight, b.Font.Weight, t))))
		return true
	}}
	blenders["z-index"] = blender{func(s *Style) any { return [2]any{s.ZIndex, s.ZAuto} }, func(dst, a, b *Style, t float64) bool {
		if a.ZAuto || b.ZAuto {
			return false
		}
		dst.ZAuto = false
		dst.ZIndex = int(math.Floor(mix(float64(a.ZIndex), float64(b.ZIndex), t) + 0.5))
		return true
	}}
	blenders["line-height"] = blender{func(s *Style) any { return s.LineHeight }, func(dst, a, b *Style, t float64) bool {
		if a.LineHeight.Kind != b.LineHeight.Kind || a.LineHeight.Kind == LineNormal {
			return false
		}
		dst.LineHeight = a.LineHeight
		dst.LineHeight.V = lerp32(a.LineHeight.V, b.LineHeight.V, t)
		return true
	}}
	blenders["visibility"] = blender{func(s *Style) any { return s.Visibility }, func(dst, a, b *Style, t float64) bool {
		// Visible all the way when either end is.
		if t == adding || a.Visibility != "visible" && b.Visibility != "visible" {
			return false
		}
		switch {
		case t <= 0:
			dst.Visibility = a.Visibility
		case t >= 1:
			dst.Visibility = b.Visibility
		default:
			dst.Visibility = "visible"
		}
		return true
	}}
	blenders["box-shadow"] = blender{func(s *Style) any { return s.BoxShadow }, func(dst, a, b *Style, t float64) bool {
		sh, ok := blendShadows(a.BoxShadow, b.BoxShadow, t)
		dst.BoxShadow = sh
		return ok
	}}
	blenders["text-shadow"] = blender{func(s *Style) any { return s.TextShadow }, func(dst, a, b *Style, t float64) bool {
		sh, ok := blendShadows(a.TextShadow, b.TextShadow, t)
		dst.TextShadow = sh
		return ok
	}}
	blenders["transform"] = blender{func(s *Style) any { return s.ownTransforms() }, func(dst, a, b *Style, t float64) bool {
		tf, ok := blendTransforms(a.ownTransforms(), b.ownTransforms(), t)
		if !ok {
			return false
		}
		dst.Transform = a.Transform // (as the nearer end has it, for what isn't modelled)
		if t >= 0.5 {
			dst.Transform = b.Transform
		}
		dst.setOwnTransforms(tf)
		return true
	}}
	blenders["transform-origin"] = blender{func(s *Style) any { return [2]Length{s.TransformOriginX, s.TransformOriginY} },
		func(dst, a, b *Style, t float64) bool {
			x, ok1 := blendLength(a.TransformOriginX, b.TransformOriginX, t)
			y, ok2 := blendLength(a.TransformOriginY, b.TransformOriginY, t)
			dst.TransformOriginX, dst.TransformOriginY = x, y
			return ok1 && ok2
		}}
	for _, p := range []string{"filter", "backdrop-filter"} {
		blenders[p] = blender{func(s *Style) any { return *filtersOf(s, p) }, func(dst, a, b *Style, t float64) bool {
			f, ok := blendFilters(*filtersOf(a, p), *filtersOf(b, p), t)
			if ok {
				setFilters(dst, p, f)
			}
			return ok
		}}
	}
	blenders["-webkit-text-fill-color"] = blender{func(s *Style) any { return s.FillColor }, func(dst, a, b *Style, t float64) bool {
		if a.FillColor == nil || b.FillColor == nil {
			return false
		}
		c := blendColor(*a.FillColor, *b.FillColor, t)
		dst.FillColor = &c
		return true
	}}
}

// Expand is the longhands property p sets (itself if it is one), as
// they're named in computed styles (translate, rotate and scale too).
func Expand(p string) []string {
	p = strings.ToLower(p)
	if strings.HasPrefix(p, "--") {
		return []string{p}
	}
	if a, ok := aliases[p]; ok {
		p = a
	}
	if sh, ok := shorthands[p]; ok {
		return sh.longhands("ltr")
	}
	if _, ok := props[p]; ok {
		return []string{p}
	}
	if _, ok := props[Physical(p, "ltr")]; ok {
		return []string{p} // (a logical property)
	}
	return nil
}

// Longhands are the properties a transition-property or keyframe
// property names, as Interpolate takes them: all is every one it blends.
func Longhands(p string) []string {
	if strings.HasPrefix(p, "--") {
		return []string{p}
	}
	p = strings.ToLower(p)
	if p == "all" {
		blendersOnce.Do(func() { blenderNames = slices.Sorted(maps.Keys(blenders)) })
		return blenderNames
	}
	if a, ok := aliases[p]; ok {
		p = a
	}
	if p == "background" {
		return []string{"background-color", "background-position-x", "background-position-y", "background-size"}
	}
	if sh, ok := shorthands[p]; ok {
		var out []string
		for _, l := range sh.longhands("ltr") {
			if !strings.HasPrefix(l, "transition") && !strings.HasPrefix(l, "animation") {
				out = append(out, l)
			}
		}
		return out
	}
	if _, ok := props[p]; ok || blenders[p].val != nil {
		return []string{p}
	}
	if ph := Physical(p, "ltr"); ph != p && (props[ph] != nil || blenders[ph].val != nil) {
		return []string{ph} // (a logical property: its physical one, in horizontal text)
	}
	return nil
}

// Discretes are the longhands transition-property p names, with
// transition-behavior: allow-discrete: those that don't blend too.
func Discretes(p string) []string {
	if p != "all" {
		if strings.HasPrefix(p, "animation") || strings.HasPrefix(p, "transition") {
			return nil
		}
		if p == "overlay" {
			return []string{p}
		}
		return slices.DeleteFunc(slices.Clone(Longhands(p)), func(l string) bool { return undirected[l] })
	}
	discretesOnce.Do(func() {
		for n := range props {
			if _, short := shorthands[n]; !short && !strings.HasPrefix(n, "animation") && !strings.HasPrefix(n, "transition") && !undirected[n] {
				discretes = append(discretes, n)
			}
		}
		sort.Strings(discretes)
	})
	return discretes
}

var (
	blenderNames  []string // the properties that blend
	blendersOnce  sync.Once
	discretes     []string
	discretesOnce sync.Once
	// undirected are the properties not animatable at all.
	undirected = map[string]bool{"will-change": true, "direction": true, "unicode-bidi": true, "writing-mode": true, "contain": true,
		"container-type": true, "container-name": true, "position-try-fallbacks": true, "view-transition-name": true,
		"overlay": true, "interpolate-size": true, "-webkit-text-stroke-width": true, "-webkit-text-stroke-color": true}
)

// Same says whether two styles have the same value of p.
func Same(a, b *Style, p string) bool {
	if strings.HasPrefix(p, "--") {
		return sameCustom(a.Custom, b.Custom, p)
	}
	if bl, ok := blenders[p]; ok {
		return reflect.DeepEqual(bl.val(a), bl.val(b))
	}
	if pr, ok := props[p]; ok {
		x, y := *a, *b
		if pr.copy == nil {
			return textOf(a, p) == textOf(b, p)
		}
		var cx, cy Style
		pr.copy(&cx, &x)
		pr.copy(&cy, &y)
		return reflect.DeepEqual(cx, cy)
	}
	return true
}

// SameStyle says whether two styles are the same in every property (nil
// only as nil).
func SameStyle(a, b *Style) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a == b {
		return true
	}
	x, y := *a, *b
	x.measured, x.saw, x.refs = false, 0, refs{}
	y.measured, y.saw, y.refs = false, 0, refs{}
	return reflect.DeepEqual(&x, &y)
}

// Interpolable says whether p blends, rather than switching halfway (a
// transition of one that doesn't isn't run).
func Interpolable(s *Style, p string) bool {
	if strings.HasPrefix(p, "--") {
		r := s.Custom.registered()[p]
		return r != nil && r.syntax != nil
	}
	_, ok := blenders[p]
	return ok
}

// Blendable says whether p's values in a and b blend (a transition
// between values that don't doesn't run).
func Blendable(a, b *Style, p string) bool {
	if strings.HasPrefix(p, "--") {
		_, ok := blendCustom(a.Custom, b.Custom, p, 0.5)
		return ok
	}
	bl, ok := blenders[p]
	if !ok {
		return false
	}
	var dst Style
	dst = *b
	return bl.blend(&dst, a, b, 0.5)
}

// Interpolate sets dst's p to a step t (0 to 1, eased: it may go past
// either) from a's to b's.
func Interpolate(dst, a, b *Style, p string, t float64) {
	if strings.HasPrefix(p, "--") {
		stepCustom(dst, a, b, p, t)
		return
	}
	if bl, ok := blenders[p]; ok && bl.blend(dst, a, b, t) {
		return
	}
	src := a
	if t >= 0.5 {
		src = b
	}
	switch p {
	case "transform":
		dst.Transform = src.Transform
		dst.setOwnTransforms(src.ownTransforms())
	case "display":
		// Shown all the way, if either end is.
		switch none := a.Display.Kind == DisplayNone; {
		case t <= 0:
			src = a
		case t >= 1:
			src = b
		case none != (b.Display.Kind == DisplayNone):
			if src = a; none {
				src = b
			}
		}
		dst.Display = src.Display
	case "overlay":
		// (in the top layer all the way, as display)
		switch top := a.Overlay == "auto"; {
		case t <= 0:
			src = a
		case t >= 1:
			src = b
		case top != (b.Overlay == "auto"):
			if src = b; top {
				src = a
			}
		}
		dst.Overlay = src.Overlay
	case "content-visibility":
		switch hid := a.ContentVisibility == "hidden"; {
		case t <= 0:
			src = a
		case t >= 1:
			src = b
		case hid != (b.ContentVisibility == "hidden"):
			if src = a; hid {
				src = b
			}
		}
		dst.ContentVisibility = src.ContentVisibility
	case "filter":
		dst.Filters, dst.Filter = src.Filters, src.Filter
	case "backdrop-filter":
		dst.Backdrops, dst.BackdropFilter = src.Backdrops, src.BackdropFilter
	default:
		if bl, ok := blenders[p]; ok && bl.blend(dst, src, src, 0) {
			return
		}
		if pr, ok := props[p]; ok {
			if pr.copy != nil {
				pr.copy(dst, src)
			} else {
				reapply(dst, src, p) // (an inherited property: no copy of its own)
			}
		}
	}
}

// reapply sets dst's property p to src's computed value.
func reapply(dst, src *Style, p string) {
	pr := props[p]
	if pr == nil || pr.apply == nil {
		return
	}
	v, ok := ValueIn(src, p, 0, 0, false)
	if !ok {
		return
	}
	setText(dst, p, css.Tokenize(v))
}

// ---------------------------------------------------------- keyframes --

// Frames are a @keyframes rule's declarations, checked, for Keyframe.
type Frames struct {
	tree    *dom.Node // the shadow tree they're from (nil: the document)
	Offsets [][]float64
	// Named are those along a view timeline (HasNamed: there are some).
	Named    [][]css.NamedOffset
	HasNamed bool
	// Ease are the frames' own timing functions (to the next frame), nil
	// for the animation's.
	Ease []*Easing
	// Comp are the frames' own animation-composition, nil for the
	// animation's.
	Comp  []*Composite
	decls [][]decl
	// Props are the longhands each frame sets.
	Props [][]string
	// inherits: a frame sets a property to inherit (its parent's
	// whole style, not only what's inherited, goes into it).
	inherits bool
}

// SameParent says whether f's keyframes' styles, made over a parent
// styled a, stand over one styled b: they take of it only what's
// inherited, its display (a flex or grid item's is blockified) and what
// they inherit explicitly. (An animated parent is styled anew each
// frame, mostly in what isn't inherited: transforms, opacity.)
func (f *Frames) SameParent(a, b *Style) bool {
	if a == nil || b == nil || f.inherits {
		return SameStyle(a, b)
	}
	return a == b || a.Display == b.Display && inheritedSame(&a.Inherited, &b.Inherited) && customsSame(a.Custom, b.Custom)
}

// Frames checks a @keyframes rule's declarations (those of animation and
// transition aren't animated, nor !important ones).
func (st *Styler) Frames(k css.Keyframes) *Frames {
	f := &Frames{}
	for _, kf := range k.Frames {
		var ds []css.Decl
		var ps []string
		var ease *Easing
		var comp *Composite
		for _, d := range kf.Decls {
			n := d.Name
			if !strings.HasPrefix(n, "--") {
				n = strings.ToLower(n)
			}
			if n == "animation-timing-function" || n == "-webkit-animation-timing-function" {
				if e, ok := ParseEasing(css.Serialize(css.TrimWS(d.Value))); ok {
					ease = &e
				}
			}
			if n == "animation-composition" {
				if k := kw(d.Value); k == "replace" || k == "add" || k == "accumulate" {
					x := CompositeOf(k)
					comp = &x
				}
			}
			if d.Important || strings.HasPrefix(n, "animation") || strings.HasPrefix(n, "transition") || n == "interpolate-size" || n == "overlay" {
				continue
			}
			ds = append(ds, d)
			for _, t := range d.Value {
				if t.IsIdent("inherit") {
					f.inherits = true
				}
			}
			for _, l := range Longhands(n) {
				ps = append(ps, l)
			}
		}
		f.Offsets = append(f.Offsets, kf.Offsets)
		f.Named = append(f.Named, kf.Named)
		f.HasNamed = f.HasNamed || len(kf.Named) > 0
		f.decls = append(f.decls, st.prepare(ds))
		f.Props = append(f.Props, ps)
		f.Ease = append(f.Ease, ease)
		f.Comp = append(f.Comp, comp)
	}
	return f
}

// Keyframe is n's style with frame i of f's declarations over the cascade
// (as animations are: above authors' normal declarations, below
// important ones).
// kfMatched is the rules n matches, for its keyframes: matched once
// for its style (an animation's frames, each its own, would otherwise
// match them again and again). The slice is the caller's to append to.
func (st *Styler) kfMatched(n *dom.Node) []entry {
	c := Of(n)
	if m, ok := st.kfm[n]; ok && c != nil && m.c == c {
		return append(make([]entry, 0, len(m.es)+8), m.es...)
	}
	seen := st.seesApart(n)
	es := st.matched(n, "")
	seen()
	if c != nil {
		if st.kfm == nil || len(st.kfm) > 4096 {
			st.kfm = map[*dom.Node]kfMatch{}
		}
		st.kfm[n] = kfMatch{c, append([]entry(nil), es...)}
	}
	return es
}

type kfMatch struct {
	c  *Computed
	es []entry
}

func (st *Styler) Keyframe(n *dom.Node, f *Frames, i int) *Style {
	es := st.kfMatched(n)
	for j := range f.decls[i] {
		es = append(es, entry{d: &f.decls[i][j], origin: Author, rank: 3, tree: f.tree, layer: 1 << 20, order: 1<<30 + j})
	}
	sort.SliceStable(es, func(a, b int) bool { return less(&es[a], &es[b]) })
	return st.over(n, es)
}

// WithMotion is n's style with custom properties cs and a font of size
// size, not its cascade's (it animates them: what else goes by them goes
// along).
func (st *Styler) WithMotion(n *dom.Node, cs *Customs, size float32) *Style {
	st.forced, st.forcedSize, st.forcing = cs, size, true
	defer func() { st.forced, st.forcing = nil, false }()
	return st.over(n, st.kfMatched(n))
}

// Starting is the style n, not shown before, starts its transitions
// from: its own with the @starting-style rules (nil: there are none).
func (st *Styler) Starting(n *dom.Node) *Style {
	if !st.starts || n.Pseudo != nil && !dom.IsInner(n) {
		return nil
	}
	st.starting = true
	defer func() { st.starting = false }()
	defer st.seesApart(n)()
	es := append([]entry(nil), st.matched(n, "")...)
	for i := range es {
		if es[i].start {
			return st.over(n, es)
		}
	}
	return nil
}

// Pseudos gives c, n's, its generated boxes' styles over its style s (its
// marker's stays).
func (st *Styler) Pseudos(n *dom.Node, c *Computed, s *Style) {
	defer st.seesApart(n)()
	c.Before, c.After = st.pseudoStyle(n, "before", s), st.pseudoStyle(n, "after", s)
	if c.Check != nil {
		c.Check = st.pseudoStyle(n, "checkmark", s)
	}
	if c.Icon != nil {
		c.Icon = st.pseudoStyle(n, "picker-icon", s)
	}
	if c.Backdrop != nil {
		c.Backdrop = st.pseudoStyle(n, "backdrop", s)
	}
	if c.Extras != nil {
		c.Extras = st.extras(n, s, n.Parent != nil && n.Parent.Type == dom.DocumentNode)
	}
	if c.Letter != nil {
		c.Letter = st.pseudoStyle(n, "first-letter", s)
	}
	if c.Line != nil {
		c.Line = st.pseudoStyle(n, "first-line", s)
	}
}

// over is n's style of es over its parent's.
func (st *Styler) over(n *dom.Node, es []entry) *Style {
	parent := st.initial
	var parentEl *Computed
	if fp := dom.FlatParentElement(n); fp != nil {
		if p, ok := fp.Style.(*Computed); ok {
			parent, parentEl = p.Style, p
		}
	}
	root := n.Parent != nil && n.Parent.Type == dom.DocumentNode
	defer st.seesApart(n)()
	s := st.compute(n, es, parent, root)
	if parentEl != nil && blockifies(parentEl.Display) {
		s.Display = s.Display.blockify()
	}
	s.saw |= st.saw
	return s
}

// String is the timing function as CSS serializes it (a keyword where one
// names it; steps(1) for step-end).
func (e Easing) String() string {
	switch e.kind {
	case 1:
		switch e.jump {
		case "end":
			return "steps(" + strconv.Itoa(e.steps) + ")"
		case "start":
			return "steps(" + strconv.Itoa(e.steps) + ", start)"
		}
		return "steps(" + strconv.Itoa(e.steps) + ", jump-" + e.jump + ")"
	case 2:
		var parts []string
		for _, p := range e.pts {
			s := Num(p[1])
			if !math.IsNaN(p[0]) {
				s += " " + Num(p[0]*100) + "%"
			}
			parts = append(parts, s)
		}
		return "linear(" + strings.Join(parts, ", ") + ")"
	}
	for _, k := range []string{"linear", "ease", "ease-in", "ease-out", "ease-in-out"} {
		if e.bezier {
			break // (it was written so)
		}
		if c := easeKeywords[k]; c == [4]float64{e.x1, e.y1, e.x2, e.y2} {
			return k
		}
	}
	return "cubic-bezier(" + Num(e.x1) + ", " + Num(e.y1) + ", " + Num(e.x2) + ", " + Num(e.y2) + ")"
}

// Exact is e's text with all the digits its curve has (String has six).
func (e Easing) Exact() string {
	t := e.String()
	if !strings.HasPrefix(t, "cubic-bezier(") {
		return t
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return "cubic-bezier(" + f(e.x1) + ", " + f(e.y1) + ", " + f(e.x2) + ", " + f(e.y2) + ")"
}
