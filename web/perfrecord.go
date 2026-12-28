package web

// Recording what a page does, for the devtools' Performance panel and
// trace files: what its thread spent its time on, stretch by stretch,
// and which of its scripts' functions ran. A tab's engine has a Timeline
// that records nothing till it's asked to.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/pprof/profile"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

const (
	perfSpans = 200_000          // spans kept in a recording
	perfMost  = 60 * time.Second // and how long it goes on, if it's not stopped
	longSpan  = 50 * time.Millisecond
)

// Recording is what a page did for a while.
type Recording struct {
	Start time.Time
	Took  time.Duration
	Spans []Span // in order of their start; those inside others after them
	Marks []Mark
	Funcs []FuncTime // what scripts ran, the most time first (nil: another recording was sampling)
	Full  bool       // there was more than is kept

	depth []int           // each span's: 0, on its own; -1, not the page's thread's
	self  []time.Duration // and its time less what's inside it
}

// perfRecorder is a tab's.
type perfRecorder struct {
	mu    sync.Mutex
	on    bool
	start time.Time
	prof  *bytes.Buffer // the script profile's (nil: something else has it)
	last  *Recording
	seq   uint64
}

// FuncTime is a script function's time in a recording (sampled every
// 10ms, in all pages at once).
type FuncTime struct {
	Name, File  string
	Line        int
	Self, Total time.Duration
}

// idleTimeline is one that records when it's told to.
func idleTimeline() *Timeline {
	t := &Timeline{start: time.Now(), own: true}
	t.idle.Store(true)
	return t
}

// given is t if it's the app's, for what's not of its page.
func (t *Timeline) given() *Timeline {
	if t != nil && t.own {
		return nil
	}
	return t
}

// recording says whether t takes anything down.
func (t *Timeline) recording() bool { return t != nil && !t.idle.Load() }

// StartRecording starts recording what z's page does, till
// StopRecording (or a minute on).
func (z *Zero) StartRecording() {
	z = z.top()
	r := &z.rec
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.on || z.tl == nil {
		return
	}
	r.on, r.start, r.prof = true, time.Now(), nil
	var b bytes.Buffer
	if js.StartProfile(&b) == nil {
		r.prof = &b
	}
	z.tl.restart(r.start)
	start := r.start
	time.AfterFunc(perfMost, func() {
		r.mu.Lock()
		same := r.on && r.start.Equal(start)
		r.mu.Unlock()
		if same {
			z.StopRecording()
		}
	})
}

// StopRecording ends the recording: LastRecording is it.
func (z *Zero) StopRecording() {
	z = z.top()
	r := &z.rec
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on {
		return
	}
	r.on = false
	rec := z.tl.stop()
	rec.Start, rec.Took = r.start, time.Since(r.start)
	if r.prof != nil {
		js.StopProfile()
		rec.Funcs = funcTimes(r.prof.Bytes())
		r.prof = nil
	}
	rec.nest()
	r.last = rec
	r.seq++
}

// Recording says whether one's being made, and since when; LastRecording
// is the last made (nil: none).
func (z *Zero) Recording() (since time.Time, on bool) {
	r := &z.top().rec
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.start, r.on
}

func (z *Zero) LastRecording() *Recording {
	r := &z.top().rec
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// restart has t record afresh.
func (t *Timeline) restart(now time.Time) {
	t.mu.Lock()
	t.start, t.spans, t.marks, t.requests, t.budget, t.full = now, nil, nil, nil, 0, false
	t.mu.Unlock()
	t.idle.Store(false)
}

// stop ends it, and gives what it has.
func (t *Timeline) stop() *Recording {
	if t.own {
		t.idle.Store(true)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	r := &Recording{Spans: slices.Clone(t.spans), Marks: slices.Clone(t.marks), Full: t.full}
	if t.own {
		t.spans, t.marks = nil, nil
	}
	return r
}

// spanGroup is the group a kind of span is shown in: "" for those that
// aren't the page's thread's work (its waits, and what others do).
func spanGroup(kind string) string {
	switch strings.TrimPrefix(kind, "forced ") {
	case "task", "animation frame", "run", "compile":
		return "Scripts"
	case "style", "restyle", "containers", "layout":
		return "Style and layout"
	case "paint":
		return "Paint"
	case "event":
		return "Input"
	}
	return ""
}

// perfGroups are the groups, in the order they're shown.
var perfGroups = []string{"Scripts", "Style and layout", "Paint", "Input"}

// nest puts the spans in order, and works out which are in which.
func (r *Recording) nest() {
	slices.SortStableFunc(r.Spans, func(a, b Span) int {
		return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(b.Dur, a.Dur))
	})
	r.depth, r.self = make([]int, len(r.Spans)), make([]time.Duration, len(r.Spans))
	var in []int
	for i, s := range r.Spans {
		r.self[i] = s.Dur
		if spanGroup(s.Kind) == "" {
			r.depth[i] = -1
			continue
		}
		for len(in) > 0 {
			o := r.Spans[in[len(in)-1]]
			if s.Start.Before(o.Start.Add(o.Dur)) {
				break
			}
			in = in[:len(in)-1]
		}
		if len(in) > 0 {
			o := in[len(in)-1]
			r.self[o] = max(0, r.self[o]-s.Dur)
		}
		r.depth[i] = len(in)
		in = append(in, i)
	}
}

// KindTime is what a recording has of one kind of work.
type KindTime struct {
	Kind          string
	Self, Longest time.Duration // (Self: less what's inside it)
	Count         int
}

// Kinds are the kinds of work the page's thread did, the most time first.
func (r *Recording) Kinds() []KindTime {
	var out []KindTime
	for i, s := range r.Spans {
		if r.depth[i] < 0 {
			continue
		}
		j := slices.IndexFunc(out, func(k KindTime) bool { return k.Kind == s.Kind })
		if j < 0 {
			j = len(out)
			out = append(out, KindTime{Kind: s.Kind})
		}
		out[j].Self += r.self[i]
		out[j].Longest = max(out[j].Longest, s.Dur)
		out[j].Count++
	}
	slices.SortStableFunc(out, func(a, b KindTime) int { return cmp.Compare(b.Self, a.Self) })
	return out
}

// Stretch is a time the page's thread was busy without a break, so that
// nothing the user did was answered.
type Stretch struct {
	Start time.Time
	Dur   time.Duration
	Parts []KindTime // what was done in it
}

// Long are the stretches over 50ms, the longest first.
func (r *Recording) Long() []Stretch {
	var out []Stretch
	from, to := -1, 0
	var end time.Time
	flush := func() {
		if from < 0 {
			return
		}
		if start := r.Spans[from].Start; end.Sub(start) >= longSpan {
			part := &Recording{Spans: r.Spans[from:to], depth: r.depth[from:to], self: r.self[from:to]}
			out = append(out, Stretch{start, end.Sub(start), part.Kinds()})
		}
		from = -1
	}
	for i, s := range r.Spans {
		if r.depth[i] < 0 {
			continue
		}
		if from >= 0 && s.Start.Sub(end) > time.Millisecond {
			flush()
		}
		if from < 0 {
			from, end = i, s.Start
		}
		if e := s.Start.Add(s.Dur); e.After(end) {
			end = e
		}
		to = i + 1
	}
	flush()
	slices.SortStableFunc(out, func(a, b Stretch) int { return cmp.Compare(b.Dur, a.Dur) })
	return out
}

// Forced is a place in a script that had the page styled or laid out
// again in the middle of it (it asked for a size, say, after a change).
type Forced struct {
	Where string
	Count int
	Total time.Duration
}

// ForcedLayouts are those, the most time first.
func (r *Recording) ForcedLayouts() []Forced {
	var out []Forced
	for _, s := range r.Spans {
		if !strings.HasPrefix(s.Kind, "forced ") {
			continue
		}
		j := slices.IndexFunc(out, func(f Forced) bool { return f.Where == s.Name })
		if j < 0 {
			j = len(out)
			out = append(out, Forced{Where: s.Name})
		}
		out[j].Total += s.Dur
		if s.Kind != "forced layout" { // (which comes with a style)
			out[j].Count++
		}
	}
	slices.SortStableFunc(out, func(a, b Forced) int { return cmp.Compare(b.Total, a.Total) })
	return out
}

// Frames are how many times the page was painted.
func (r *Recording) Frames() int {
	n := 0
	for _, s := range r.Spans {
		if s.Kind == "paint" {
			n++
		}
	}
	return n
}

// funcTimes are a script profile's functions.
func funcTimes(b []byte) []FuncTime {
	p, err := profile.ParseData(b)
	if err != nil {
		return nil
	}
	type key struct{ name, file string }
	at := map[key]int{}
	var out []FuncTime
	for _, s := range p.Sample {
		d := time.Duration(s.Value[1])
		seen := map[key]bool{}
		for i, l := range s.Location {
			if len(l.Line) == 0 || l.Line[0].Function == nil {
				continue
			}
			f := l.Line[0].Function
			k := key{f.Name, f.Filename}
			j, ok := at[k]
			if !ok {
				j = len(out)
				at[k] = j
				out = append(out, FuncTime{Name: f.Name, File: f.Filename, Line: int(l.Line[0].Line)})
			}
			if i == 0 {
				out[j].Self += d
			}
			if !seen[k] {
				seen[k] = true
				out[j].Total += d
			}
		}
	}
	slices.SortStableFunc(out, func(a, b FuncTime) int {
		return cmp.Or(cmp.Compare(b.Self, a.Self), cmp.Compare(b.Total, a.Total))
	})
	return out
}

// cleaned is r with its texts as clean has them.
func (r *Recording) cleaned(clean func(string) string) *Recording {
	c := *r
	c.Spans, c.Funcs = slices.Clone(r.Spans), slices.Clone(r.Funcs)
	for i := range c.Spans {
		c.Spans[i].Name = clean(c.Spans[i].Name)
	}
	for i := range c.Funcs {
		c.Funcs[i].File = clean(c.Funcs[i].File)
	}
	return &c
}

// MarshalJSON is the recording in the trace event format, which Chrome's
// devtools and Perfetto open, with the functions as "functions".
func (r *Recording) MarshalJSON() ([]byte, error) {
	type event struct {
		Name string            `json:"name"`
		Cat  string            `json:"cat"`
		Ph   string            `json:"ph"`
		TS   int64             `json:"ts"`
		Dur  int64             `json:"dur,omitempty"`
		PID  int               `json:"pid"`
		TID  int               `json:"tid"`
		S    string            `json:"s,omitempty"`
		Args map[string]string `json:"args,omitempty"`
	}
	type fn struct {
		Name  string  `json:"name"`
		At    string  `json:"at"`
		Self  float64 `json:"selfMs"`
		Total float64 `json:"totalMs"`
	}
	us := func(t time.Time) int64 { return t.Sub(r.Start).Microseconds() }
	evs := []event{{Name: "thread_name", Ph: "M", PID: 1, TID: 1, Args: map[string]string{"name": "Page"}},
		{Name: "thread_name", Ph: "M", PID: 1, TID: 2, Args: map[string]string{"name": "Loading"}}}
	for i, s := range r.Spans {
		e := event{Name: s.Kind, Cat: cmp.Or(spanGroup(s.Kind), "Loading"), Ph: "X", TS: us(s.Start), Dur: max(1, s.Dur.Microseconds()), PID: 1, TID: 1}
		if r.depth[i] < 0 {
			e.TID = 2
		}
		if s.Name != "" {
			e.Args = map[string]string{"what": s.Name}
		}
		evs = append(evs, e)
	}
	for _, m := range r.Marks {
		evs = append(evs, event{Name: m.Name, Cat: "Load", Ph: "i", TS: us(m.At), PID: 1, TID: 1, S: "p"})
	}
	var fns []fn
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	for _, f := range r.Funcs {
		fns = append(fns, fn{f.Name, f.place(), ms(f.Self), ms(f.Total)})
	}
	return json.Marshal(map[string]any{"traceEvents": evs, "displayTimeUnit": "ms", "startedDateTime": r.Start, "tookMs": ms(r.Took), "functions": fns})
}

func (f *FuncTime) place() string {
	if !strings.Contains(f.File, ":") { // (its preludes; a page's are URLs)
		return "the browser's own (" + f.File + ":" + strconv.Itoa(f.Line) + ")"
	}
	return f.File + ":" + strconv.Itoa(f.Line)
}
