package web

import (
	"cmp"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// A Timeline records how a page loads, for tools (webshot -timing): the
// requests a NetFetcher made (when each started, got a turn at its host,
// had its headers and was done), and what an engine spent its UI thread
// on (styling, layout, painting, scripts' compiling, running and tasks),
// with the load's milestones. A nil *Timeline records nothing.
type Timeline struct {
	mu       sync.Mutex
	start    time.Time
	requests []*RequestTiming
	spans    []Span
	marks    []Mark
	idle     atomic.Bool // not recording now
	own      bool        // an engine's, for the devtools (perfrecord.go)
	full     bool        // spans were left out
	budget   int         // frames whose scripts ran out of time with tasks left
}

// RequestTiming is one request's.
type RequestTiming struct {
	URL, Dest, Proto  string
	Status            int
	Cached            bool
	Bytes             int64
	Err               string
	Start, Slot, Head time.Time // asked for, sent (its turn at the host), headers come
	End               time.Time // its body read or closed
}

// Span is time the engine spent on something (Kind: style, layout,
// restyle, paint, compile, run, task, modules…) named Name.
type Span struct {
	Kind, Name string
	Start      time.Time
	Dur        time.Duration
}

// Mark is a moment in the load (navigate, response, parsed…).
type Mark struct {
	Name string
	At   time.Time
}

// NewTimeline starts a timeline now.
func NewTimeline() *Timeline { return &Timeline{start: time.Now()} }

func (t *Timeline) request(r *RequestTiming) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.requests = append(t.requests, r)
	t.mu.Unlock()
}

// update changes r under the timeline's lock.
func (t *Timeline) update(f func()) {
	if t == nil {
		return
	}
	t.mu.Lock()
	f()
	t.mu.Unlock()
}

// span records time spent since start.
func (t *Timeline) span(kind, name string, start time.Time) {
	if !t.recording() {
		return
	}
	d := time.Since(start)
	t.mu.Lock()
	if t.own && (len(t.spans) >= perfSpans || start.Before(t.start)) {
		t.full = t.full || len(t.spans) >= perfSpans
		t.mu.Unlock()
		return
	}
	t.spans = append(t.spans, Span{kind, name, start, d})
	t.mu.Unlock()
}

// mark records a milestone, the first time it's reached (by name).
func (t *Timeline) mark(name string) {
	if !t.recording() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, m := range t.marks {
		if m.Name == name {
			return
		}
	}
	t.marks = append(t.marks, Mark{name, time.Now()})
}

func (t *Timeline) overBudget() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.budget++
	t.mu.Unlock()
}

// Report writes a summary: the milestones, the requests (how many, how
// big, how many at once, how long they waited for a turn, the slowest),
// and the UI thread's time by kind with the longest of each.
func (t *Timeline) Report(w io.Writer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ms := func(d time.Duration) string { return fmt.Sprintf("%.0fms", float64(d.Microseconds())/1000) }
	// Times are from the first navigation (what came before, the tool's
	// setup, is said apart).
	zero := t.start
	for _, m := range t.marks {
		if m.Name == "navigate" {
			zero = m.At
			fmt.Fprintf(w, "(setup before the first navigation: %s)\n\n", ms(m.At.Sub(t.start)))
			break
		}
	}
	at := func(x time.Time) string { return ms(x.Sub(zero)) }

	fmt.Fprintln(w, "== Milestones (from the navigation)")
	for _, m := range t.marks {
		fmt.Fprintf(w, "  %-28s %8s\n", m.Name, at(m.At))
	}

	fmt.Fprintln(w, "\n== Requests")
	var done []*RequestTiming
	var bytes int64
	byDest, byHost, byProto := map[string][2]int64{}, map[string]int{}, map[string]int{}
	cached, failed := 0, 0
	for _, r := range t.requests {
		if r.Cached {
			cached++
		}
		if r.Err != "" {
			failed++
		}
		bytes += r.Bytes
		d := cmp.Or(r.Dest, "fetch")
		v := byDest[d]
		byDest[d] = [2]int64{v[0] + 1, v[1] + r.Bytes}
		if u, err := url.Parse(r.URL); err == nil {
			byHost[u.Host]++
		}
		if r.Proto != "" {
			byProto[r.Proto]++
		}
		if !r.End.IsZero() {
			done = append(done, r)
		}
	}
	fmt.Fprintf(w, "  %d requests (%d cached, %d failed, %d unfinished), %.1f MB\n", len(t.requests), cached, failed,
		len(t.requests)-len(done), float64(bytes)/(1<<20))
	fmt.Fprintf(w, "  by type:")
	for _, d := range sortedKeys(byDest, func(a, b [2]int64) bool { return a[0] > b[0] }) {
		fmt.Fprintf(w, " %s %d (%.0f KB);", d, byDest[d][0], float64(byDest[d][1])/1024)
	}
	fmt.Fprintf(w, "\n  by protocol:")
	for _, p := range sortedKeys(byProto, func(a, b int) bool { return a > b }) {
		fmt.Fprintf(w, " %s %d;", p, byProto[p])
	}
	fmt.Fprintf(w, "\n  hosts (%d), most asked:", len(byHost))
	for i, h := range sortedKeys(byHost, func(a, b int) bool { return a > b }) {
		if i == 8 {
			break
		}
		fmt.Fprintf(w, " %s %d;", h, byHost[h])
	}
	fmt.Fprintln(w)
	// How many were in flight at once (sent, not yet done), and how long
	// they waited for a turn at their host.
	type ev struct {
		at time.Time
		d  int
	}
	var evs []ev
	var queued []time.Duration
	var lat, total []time.Duration
	for _, r := range done {
		if r.Cached || r.Slot.IsZero() {
			continue
		}
		evs = append(evs, ev{r.Slot, 1}, ev{r.End, -1})
		queued = append(queued, r.Slot.Sub(r.Start))
		if !r.Head.IsZero() {
			lat = append(lat, r.Head.Sub(r.Slot))
		}
		total = append(total, r.End.Sub(r.Start))
	}
	slices.SortFunc(evs, func(a, b ev) int { return cmp.Or(a.at.Compare(b.at), a.d-b.d) })
	n, most := 0, 0
	for _, e := range evs {
		n += e.d
		most = max(most, n)
	}
	waited, sumWait := 0, time.Duration(0)
	for _, q := range queued {
		if q > time.Millisecond {
			waited++
			sumWait += q
		}
	}
	fmt.Fprintf(w, "  in flight at once: at most %d\n", most)
	fmt.Fprintf(w, "  waited for a turn at their host: %d, %s in all, at most %s\n", waited, ms(sumWait), ms(maxOf(queued)))
	fmt.Fprintf(w, "  to headers (once sent): median %s, p95 %s, at most %s\n", ms(pct(lat, 50)), ms(pct(lat, 95)), ms(maxOf(lat)))
	fmt.Fprintf(w, "  whole (asked to done):  median %s, p95 %s, at most %s\n", ms(pct(total, 50)), ms(pct(total, 95)), ms(maxOf(total)))
	slices.SortFunc(done, func(a, b *RequestTiming) int { return cmp.Compare(b.End.Sub(b.Start), a.End.Sub(a.Start)) })
	fmt.Fprintln(w, "  slowest (asked at, waited for a turn, to headers, whole):")
	for i, r := range done {
		if i == 10 {
			break
		}
		var turn, head time.Duration
		if !r.Slot.IsZero() {
			turn = r.Slot.Sub(r.Start)
			if !r.Head.IsZero() {
				head = r.Head.Sub(r.Slot)
			}
		}
		fmt.Fprintf(w, "    %7s %6s %6s %7s  %-6s %s\n", at(r.Start), ms(turn), ms(head), ms(r.End.Sub(r.Start)), cmp.Or(r.Dest, "fetch"), shortURL(r.URL))
	}

	fmt.Fprintln(w, "\n== UI thread")
	type agg struct {
		n     int
		sum   time.Duration
		spans []Span
	}
	kinds := map[string]*agg{}
	var all time.Duration
	for _, s := range t.spans {
		a := kinds[s.Kind]
		if a == nil {
			a = &agg{}
			kinds[s.Kind] = a
		}
		a.n++
		a.sum += s.Dur
		a.spans = append(a.spans, s)
		if notOwn[s.Kind] == "" {
			all += s.Dur
		}
	}
	fmt.Fprintf(w, "  busy %s in all; frames where scripts ran out of time with tasks waiting: %d\n", ms(all), t.budget)
	for _, k := range sortedKeys(kinds, func(a, b *agg) bool { return a.sum > b.sum }) {
		a := kinds[k]
		slices.SortFunc(a.spans, func(x, y Span) int { return cmp.Compare(y.Dur, x.Dur) })
		label := k
		if n := notOwn[k]; n != "" {
			label += " (" + n + ")"
		}
		fmt.Fprintf(w, "  %-34s %5d× %8s  longest:", label, a.n, ms(a.sum))
		for i, s := range a.spans {
			if i == 3 {
				break
			}
			fmt.Fprintf(w, " %s at %s", ms(s.Dur), at(s.Start))
			if s.Name != "" {
				fmt.Fprintf(w, " (%s)", shortURL(s.Name))
			}
			fmt.Fprint(w, ";")
		}
		fmt.Fprintln(w)
	}
	// What the longest tasks spent their time on: the forced layouts (a
	// script reading where something is) in them, and the rest, scripts.
	if a := kinds["task"]; a != nil {
		fmt.Fprintln(w, "  the longest tasks held:")
		for i, task := range a.spans {
			if i == 3 || task.Dur < 50*time.Millisecond {
				break
			}
			end := task.Start.Add(task.Dur)
			in := map[string][2]int64{}
			var inside time.Duration
			for _, s := range t.spans {
				if s.Kind == "task" || s.Kind == "run" || s.Kind == "compile" || notOwn[s.Kind] != "" ||
					s.Start.Before(task.Start) || s.Start.After(end) {
					continue
				}
				v := in[s.Kind]
				in[s.Kind] = [2]int64{v[0] + 1, v[1] + int64(s.Dur)}
				inside += s.Dur
			}
			fmt.Fprintf(w, "    %s at %s", ms(task.Dur), at(task.Start))
			if task.Name != "" {
				fmt.Fprintf(w, " (%s)", shortURL(task.Name))
			}
			fmt.Fprint(w, ":")
			for _, k := range sortedKeys(in, func(a, b [2]int64) bool { return a[1] > b[1] }) {
				fmt.Fprintf(w, " %s %d× %s;", k, in[k][0], ms(time.Duration(in[k][1])))
			}
			fmt.Fprintf(w, " scripts' own %s\n", ms(task.Dur-inside))
		}
	}
}

// notOwn are the kinds of span that aren't more of the UI thread's time:
// inside tasks, or on other goroutines.
var notOwn = map[string]string{"compile": "scripts", "run": "scripts", "parse": "off the UI thread",
	"modules": "off the UI thread", "scripts wait": "off the UI thread"}

func sortedKeys[V any](m map[string]V, before func(a, b V) bool) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.SortFunc(ks, func(a, b string) int {
		switch {
		case before(m[a], m[b]):
			return -1
		case before(m[b], m[a]):
			return 1
		}
		return strings.Compare(a, b)
	})
	return ks
}

func pct(ds []time.Duration, p int) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[min(len(s)-1, len(s)*p/100)]
}

func maxOf(ds []time.Duration) time.Duration {
	var m time.Duration
	for _, d := range ds {
		m = max(m, d)
	}
	return m
}

// shortURL is u without its query, its middle elided if it's long.
func shortURL(u string) string {
	if i := strings.IndexAny(u, "?#"); i > 0 {
		u = u[:i] + "?…"
	}
	if len(u) > 90 {
		u = u[:50] + "…" + u[len(u)-38:]
	}
	return u
}

// StartJSProfile samples what pages' scripts run (every 10ms, in pprof's
// form: their functions, with file and line), until StopJSProfile, which
// writes it to w.
func StartJSProfile(w io.Writer) error { return js.StartProfile(w) }

// StopJSProfile ends StartJSProfile's sampling and writes the profile.
func StopJSProfile() { js.StopProfile() }
