package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Scroll-driven animations' properties, as the engine that steps them
// reads them: animation-timeline, animation-range, scroll-timeline and
// view-timeline.

// TimelineRange is a place along a timeline: At through the range Name
// ("": the whole of it).
type TimelineRange struct {
	Name   string
	At     Length
	Normal bool
}

// rangeNames are a view timeline's named ranges.
var rangeNames = map[string]bool{"cover": true, "contain": true, "entry": true, "exit": true,
	"entry-crossing": true, "exit-crossing": true, "scroll": true}

// ParseTimelineRange reads one side of an animation-range (end: the end's:
// a name alone is where its range ends).
func ParseTimelineRange(v string, end bool) (TimelineRange, bool) {
	r := TimelineRange{}
	if end {
		r.At = Pct(100)
	} else {
		r.At = Pct(0)
	}
	ws := words(css.TrimWS(css.Tokenize(v)))
	if len(ws) == 0 {
		return r, false
	}
	if len(ws) == 1 && kw(ws[0]) == "normal" {
		r.Normal = true
		return r, true
	}
	if k := kw(ws[0]); rangeNames[k] {
		r.Name, ws = k, ws[1:]
	}
	if len(ws) > 1 || len(ws) == 0 && r.Name == "" {
		return r, false
	}
	if len(ws) == 1 {
		u := units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19.2, rlh: 19.2, vw: 8, vh: 6}
		l, ok := u.parseLength(ws[0], allowPct|allowNeg)
		if !ok {
			return r, false
		}
		r.At = l
	}
	return r, true
}

// ParseTimelineInset reads a view-timeline-inset.
func ParseTimelineInset(v string) (in [2]Length, ok bool) {
	ws := words(css.TrimWS(css.Tokenize(v)))
	if len(ws) < 1 || len(ws) > 2 {
		return in, false
	}
	u := units{em: 16, rem: 16, ch: 8, ex: 8, lh: 19.2, rlh: 19.2, vw: 8, vh: 6}
	for i, w := range ws {
		if in[i], ok = u.parseLength(w, allowPct|allowAuto|allowNeg); !ok {
			return in, false
		}
	}
	if len(ws) == 1 {
		in[1] = in[0]
	}
	return in, true
}

// DeclaredTimeline is a scroll-timeline or view-timeline an element
// declares.
type DeclaredTimeline struct {
	View        bool
	Axis, Inset string
}

// Timeline is the timeline s's element declares as name: of two, a
// scroll-timeline, and the last of those in the list.
func (s *Style) Timeline(name string) (DeclaredTimeline, bool) {
	for _, kind := range []string{"scroll-timeline", "view-timeline"} {
		v := s.SaidValue(kind + "-name")
		if v == "" || v == "none" {
			continue
		}
		names := strings.Split(v, ", ")
		for i := len(names) - 1; i >= 0; i-- {
			if names[i] != name {
				continue
			}
			nth := func(p, initial string) string {
				l := strings.Split(s.SaidValue(p), ", ")
				if l[0] == "" {
					return initial
				}
				return l[i%len(l)]
			}
			d := DeclaredTimeline{View: kind == "view-timeline", Axis: nth(kind+"-axis", "block"), Inset: "auto"}
			if d.View {
				d.Inset = nth("view-timeline-inset", "auto")
			}
			return d, true
		}
	}
	return DeclaredTimeline{}, false
}

// ScopesTimeline says whether s's timeline-scope takes in name.
func (s *Style) ScopesTimeline(name string) bool {
	v := s.SaidValue("timeline-scope")
	if v == "" || v == "none" {
		return false
	}
	if v == "all" {
		return true
	}
	for _, n := range strings.Split(v, ", ") {
		if n == name {
			return true
		}
	}
	return false
}

// rangeLists are animation-range's value's longhands.
func rangeLists(v []css.Token) []longhand {
	var out [2][]css.Token
	for i, item := range css.SplitTop(v, css.Comma) {
		ws := words(item)
		split := len(ws)
		for j := 1; j < len(ws); j++ {
			if kw(ws[j]) != "" || j == 1 && kw(ws[0]) == "" || j == 1 && kw(ws[0]) == "normal" || j == 2 {
				split = j
				break
			}
		}
		if len(ws) == 0 || split > 2 {
			return nil
		}
		start, end := join(ws[:split]), join(ws[split:])
		if len(end) == 0 {
			end = css.Tokenize("normal")
			if k := kw(ws[0]); rangeNames[k] {
				end = ws[0]
			}
		}
		if i > 0 {
			out[0], out[1] = append(out[0], css.Token{Kind: css.Comma}), append(out[1], css.Token{Kind: css.Comma})
		}
		out[0], out[1] = append(out[0], start...), append(out[1], end...)
	}
	return []longhand{{"animation-range-start", out[0]}, {"animation-range-end", out[1]}}
}

// rangeText is animation-range from its longhands' lists.
func rangeText(start, end string) string {
	ss, es := strings.Split(start, ", "), strings.Split(end, ", ")
	if len(ss) != len(es) {
		return ""
	}
	out := make([]string, len(ss))
	for i, s := range ss {
		s, e := strings.TrimSuffix(s, " 0%"), strings.TrimSuffix(es[i], " 100%")
		if e == "100%" {
			e = "normal" // (the same)
		}
		// (the end that a start alone has is left out)
		implied := "normal"
		if n, _, _ := strings.Cut(s, " "); rangeNames[n] {
			implied = n
		}
		if out[i] = s; e != implied {
			if e == "normal" && implied != "normal" {
				e = es[i]
			}
			out[i] += " " + e
		}
	}
	return strings.Join(out, ", ")
}

// timelineFunc is scroll() or view() as Chrome writes it: the scroller
// before the axis, and what's by default left out. length writes an
// inset.
func timelineFunc(v []css.Token, length func(w []css.Token) (string, bool)) (string, bool) {
	args, end := css.Block(v, 0)
	if end < len(v) {
		return "", false
	}
	name := strings.ToLower(v[0].Value)
	axis, scroller := "", ""
	var insets []string
	insetDone := false
	for _, w := range words(args) {
		k := kw(w)
		if a, ok := axisOf(w); ok {
			if axis != "" {
				return "", false
			}
			axis, insetDone = a, len(insets) > 0
			continue
		}
		switch {
		case name == "scroll" && (k == "nearest" || k == "root" || k == "self"):
			if scroller != "" {
				return "", false
			}
			scroller = k
		case name == "view":
			t, ok := length(w)
			if !ok || insetDone || len(insets) == 2 {
				return "", false
			}
			insets = append(insets, t)
		default:
			return "", false
		}
	}
	var out []string
	if scroller != "" && scroller != "nearest" {
		out = append(out, scroller)
	}
	if axis != "" && axis != "block" {
		out = append(out, axis)
	}
	if len(insets) == 2 && insets[0] == insets[1] {
		insets = insets[:1]
	}
	if len(insets) == 1 && insets[0] == "auto" {
		insets = nil
	}
	return name + "(" + strings.Join(append(out, insets...), " ") + ")", name == "scroll" || name == "view"
}

func init() {
	length := func(w []css.Token) (string, bool) {
		n := normalizer{zero: true}
		n.tokens(w)
		return strings.TrimSpace(n.sb.String()), true
	}
	list := func(one func(v []css.Token) (string, bool)) func(v []css.Token) (string, bool) {
		return func(v []css.Token) (string, bool) {
			var out []string
			for _, it := range css.SplitTop(v, css.Comma) {
				s, ok := one(css.TrimWS(it))
				if !ok {
					return "", false
				}
				out = append(out, s)
			}
			return strings.Join(out, ", "), true
		}
	}
	canonical["animation-timeline"] = list(func(v []css.Token) (string, bool) {
		if len(v) > 0 && v[0].Kind == css.Function {
			return timelineFunc(v, length)
		}
		n := normalizer{keepCase: true}
		n.tokens(v)
		return n.sb.String(), kw(v) == ""
	})
	inset := func(ws [][]css.Token) string {
		var in []string
		for _, w := range ws {
			t, _ := length(w)
			in = append(in, t)
		}
		if len(in) == 2 && in[0] == in[1] {
			in = in[:1]
		}
		return strings.Join(in, " ")
	}
	canonical["view-timeline-inset"] = list(func(v []css.Token) (string, bool) { return inset(words(v)), true })
	for _, p := range []string{"scroll-timeline", "view-timeline"} {
		canonical[p] = list(func(v []css.Token) (string, bool) {
			name, axis := "", ""
			var rest [][]css.Token
			for i, w := range words(v) {
				if a, ok := axisOf(w); ok && i > 0 {
					if a != "block" {
						axis = " " + a
					}
					continue
				}
				if i == 0 {
					name = css.Serialize(w)
					if k := kw(w); k == "none" {
						name = k
					}
					continue
				}
				rest = append(rest, w)
			}
			if in := inset(rest); in != "" && in != "auto" {
				axis += " " + in
			}
			return name + axis, name != ""
		})
	}
	canonical["animation-range"] = func(v []css.Token) (string, bool) {
		ls := rangeLists(v)
		if ls == nil {
			return "", false
		}
		each := list(length)
		start, _ := each(ls[0].value)
		end, _ := each(ls[1].value)
		return rangeText(start, end), true
	}
	for p, whole := range map[string]string{"animation-range-start": " 0%", "animation-range-end": " 100%"} {
		canonical[p] = list(func(v []css.Token) (string, bool) {
			t, ok := length(v)
			return strings.TrimSuffix(t, whole), ok
		})
	}
}
