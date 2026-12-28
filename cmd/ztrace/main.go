// Ztrace says what's in a trace saved from the devtools (or a HAR file):
// what went wrong, what was slow, and how it differs from another one,
// such as Chrome's HAR of the same page.
//
//	ztrace site.zip              a summary
//	ztrace site.zip chrome.har   and what the other asked for that this didn't
//	ztrace -requests site.zip    every request, in order
//	ztrace -body app.js site.zip a response's body
package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

type about struct {
	Saved           time.Time
	App, Engine, OS string
	UserAgent       string
	URL, Title      string
	Width, Height   float32
	Scale           float32
	Dark, Scripts   bool
	SecretsKept     bool
}

type line struct {
	Time                       time.Time
	Level, Text, Source, Frame string
}

type refused struct {
	Decl  string   `json:"decl"`
	Count int      `json:"count"`
	Where []string `json:"where"`
}

type entry struct {
	Started time.Time `json:"startedDateTime"`
	Took    float64   `json:"time"`
	Request struct {
		Method, URL string
	}
	Response struct {
		Status   int
		BodySize int64
		Content  struct {
			Size                     int64
			MimeType, Text, Encoding string
		}
	}
	Timings struct {
		Wait, Receive float64
	}
	Type       string `json:"_resourceType"`
	Err        string `json:"_error"`
	Blocked    bool   `json:"_blocked"`
	Unfinished bool   `json:"_unfinished"`
	Cache      string `json:"_fromCache"`
}

type trace struct {
	about   *about
	lines   []line
	css     []refused
	entries []entry
	perf    *perf
	stored  []struct {
		Kind, Of, Name string
		Count, Bytes   int
	}
}

type perfEvent struct {
	Name, Cat, Ph string
	TS, Dur       int64
	TID           int
	Args          struct{ What string }
}

// perf is a recording, in the trace event format.
type perf struct {
	TookMs      float64
	TraceEvents []perfEvent
	Functions   []struct {
		Name, At        string
		SelfMs, TotalMs float64
	}
}

// most is as much of one part as is read.
const most = 1 << 30

func read(name string) (*trace, error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	tr := &trace{}
	if !bytes.HasPrefix(b, []byte("PK")) {
		return tr, tr.har(b)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	part := func(name string) []byte {
		f, err := zr.Open(name)
		if err != nil {
			return nil
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, most))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ztrace: %s: %v\n", name, err)
		}
		return b
	}
	head := part("trace.json")
	if head == nil {
		return nil, errors.New("not a trace: it has no trace.json")
	}
	tr.about = &about{}
	if err := json.Unmarshal(head, tr.about); err != nil {
		return nil, err
	}
	for l := range bytes.Lines(part("console.jsonl")) {
		var x line
		if json.Unmarshal(l, &x) == nil {
			tr.lines = append(tr.lines, x)
		}
	}
	if b := part("css.json"); b != nil {
		if err := json.Unmarshal(b, &tr.css); err != nil {
			return nil, err
		}
	}
	if b := part("performance.json"); b != nil {
		tr.perf = &perf{}
		if err := json.Unmarshal(b, tr.perf); err != nil {
			return nil, err
		}
	}
	if b := part("storage.json"); b != nil {
		if err := json.Unmarshal(b, &tr.stored); err != nil {
			return nil, err
		}
	}
	return tr, tr.har(part("network.har"))
}

func (tr *trace) har(b []byte) error {
	var h struct {
		Log struct{ Entries []entry }
	}
	if err := json.Unmarshal(b, &h); err != nil {
		return fmt.Errorf("the requests: %w", err)
	}
	tr.entries = h.Log.Entries
	slices.SortStableFunc(tr.entries, func(a, b entry) int { return a.Started.Compare(b.Started) })
	return nil
}

func (e *entry) failed() bool {
	return !e.Blocked && !e.Unfinished && (e.Err != "" || e.Response.Status >= 400 || e.Response.Status == 0)
}

func (e *entry) size() int64 { return max(e.Response.Content.Size, e.Response.BodySize, 0) }

func (e *entry) state() string {
	switch {
	case e.Blocked:
		return "blocked"
	case e.Err != "":
		return "error"
	case e.Unfinished:
		return "pending"
	}
	return fmt.Sprint(e.Response.Status)
}

// plain is s on one line, with nothing in it a terminal would act on.
func plain(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); most > 0 && len(r) > most {
		s = string(r[:most-1]) + "…"
	}
	return s
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f kB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func took(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f s", ms/1000)
	}
	return fmt.Sprintf("%.0f ms", ms)
}

type report struct {
	w    io.Writer
	most int // rows in a list
	wide int
}

func (r report) head(s string, a ...any) { fmt.Fprintf(r.w, "\n"+s+"\n", a...) }

// rows prints up to r.most of n rows.
func (r report) rows(n int, f func(i int) string) {
	for i := range min(n, r.most) {
		fmt.Fprintln(r.w, "  "+f(i))
	}
	if n > r.most {
		fmt.Fprintf(r.w, "  … and %d more\n", n-r.most)
	}
}

func (r report) entry(e *entry) string {
	s := fmt.Sprintf("%-7s %-10s %8s %8s  %s %s", e.state(), plain(e.Type, 10), size(e.size()), took(e.Took), plain(e.Request.Method, 8), plain(e.Request.URL, r.wide))
	if e.Err != "" {
		s += "\n          " + plain(e.Err, r.wide)
	}
	return s
}

var numbers = regexp.MustCompile(`\d+`)

type group struct {
	line
	n int
}

// groups are the lines of the levels, those alike but for their numbers
// together, the most frequent first.
func (tr *trace) groups(levels ...string) []group {
	var out []group
	at := map[string]int{}
	for _, l := range tr.lines {
		if !slices.Contains(levels, l.Level) {
			continue
		}
		k := numbers.ReplaceAllString(l.Text, "0")
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, group{line: l})
		}
		out[i].n++
	}
	slices.SortStableFunc(out, func(a, b group) int { return b.n - a.n })
	return out
}

func (r report) summary(tr *trace) {
	if a := tr.about; a != nil {
		fmt.Fprintf(r.w, "%s\n%s\n", plain(a.Title, r.wide), plain(a.URL, r.wide))
		on := func(b bool, s string) string {
			if b {
				return s + " on"
			}
			return s + " off"
		}
		fmt.Fprintf(r.w, "%s %s, %s, saved %s\n%.4g × %.4g at %.3g×, %s, %s\n", plain(a.App, 40), plain(a.Engine, 60), plain(a.OS, 40), a.Saved.Format("2006-01-02 15:04:05"),
			a.Width, a.Height, a.Scale, on(a.Scripts, "scripts"), on(a.Dark, "dark"))
		if a.SecretsKept {
			fmt.Fprintln(r.w, "It has the cookies and tokens in it: don't pass it on.")
		}
	}

	for _, g := range []struct {
		name   string
		levels []string
	}{{"Errors", []string{"error"}}, {"Warnings", []string{"warn"}}} {
		gs := tr.groups(g.levels...)
		if len(gs) == 0 {
			continue
		}
		n := 0
		for _, x := range gs {
			n += x.n
		}
		r.head("%s in the console: %d", g.name, n)
		r.rows(len(gs), func(i int) string {
			s := plain(gs[i].Text, 2*r.wide)
			if gs[i].n > 1 {
				s = fmt.Sprintf("%d× %s", gs[i].n, s)
			}
			if at := cmp.Or(gs[i].Source, gs[i].Frame); at != "" {
				s += "\n      " + plain(at, r.wide)
			}
			return s
		})
	}

	if len(tr.css) > 0 {
		r.head("CSS the engine refused: %d declarations", len(tr.css))
		r.rows(len(tr.css), func(i int) string {
			c := tr.css[i]
			s := fmt.Sprintf("%4d× %s", c.Count, plain(c.Decl, r.wide))
			if len(c.Where) > 0 {
				s += "   " + plain(c.Where[0], 60)
			}
			return s
		})
	}
	r.requests(tr)
	if n := len(tr.stored); n > 0 {
		r.head("Stored: %d places", n)
		r.rows(n, func(i int) string {
			s := tr.stored[i]
			return fmt.Sprintf("%5d in %-9s %s  %s", s.Count, s.Kind, plain(s.Of, r.wide), plain(s.Name, r.wide))
		})
	}
	if tr.perf != nil {
		r.perf(tr.perf)
	}
}

// perf says what a recording has: the longest things the page's thread
// did, the scripts that had it laid out as they ran, and the functions.
func (r report) perf(p *perf) {
	r.head("Recorded: %s", took(p.TookMs))
	type place struct {
		where string
		n     int
		ms    float64
	}
	var forced []place
	evs := slices.Clone(p.TraceEvents)
	evs = slices.DeleteFunc(evs, func(e perfEvent) bool { return e.Ph != "X" || e.TID != 1 })
	for _, e := range evs {
		if !strings.HasPrefix(e.Name, "forced ") {
			continue
		}
		i := slices.IndexFunc(forced, func(p place) bool { return p.where == e.Args.What })
		if i < 0 {
			i = len(forced)
			forced = append(forced, place{where: e.Args.What})
		}
		forced[i].n++
		forced[i].ms += float64(e.Dur) / 1000
	}
	slices.SortStableFunc(evs, func(a, b perfEvent) int { return cmp.Compare(b.Dur, a.Dur) })
	r.head("The longest things the page did")
	r.rows(min(len(evs), 12), func(i int) string {
		return fmt.Sprintf("%8s  at %-8s %s %s", took(float64(evs[i].Dur)/1000), took(float64(evs[i].TS)/1000), plain(evs[i].Name, 30), plain(evs[i].Args.What, r.wide))
	})
	if len(forced) > 0 {
		slices.SortStableFunc(forced, func(a, b place) int { return cmp.Compare(b.ms, a.ms) })
		r.head("Scripts that had the page styled or laid out as they ran: %d", len(forced))
		r.rows(len(forced), func(i int) string {
			return fmt.Sprintf("%8s %6d×  %s", took(forced[i].ms), forced[i].n, plain(cmp.Or(forced[i].where, "(the browser, not a script)"), r.wide))
		})
	}
	if len(p.Functions) > 0 {
		r.head("Functions (by themselves, and with what they call)")
		r.rows(len(p.Functions), func(i int) string {
			f := p.Functions[i]
			return fmt.Sprintf("%8s %8s  %s  %s", took(f.SelfMs), took(f.TotalMs), plain(f.Name, 40), plain(f.At, r.wide))
		})
	}
}

func (r report) requests(tr *trace) {
	if len(tr.entries) == 0 {
		r.head("No requests.")
		return
	}
	type sum struct {
		kind string
		n    int
		size int64
	}
	var kinds []sum
	var bad, pending, blocked, slow []*entry
	var all int64
	from, to := tr.entries[0].Started, tr.entries[0].Started
	cached := 0
	for i := range tr.entries {
		e := &tr.entries[i]
		k := slices.IndexFunc(kinds, func(s sum) bool { return s.kind == e.Type })
		if k < 0 {
			k = len(kinds)
			kinds = append(kinds, sum{kind: e.Type})
		}
		kinds[k].n++
		kinds[k].size += e.size()
		all += e.size()
		if end := e.Started.Add(time.Duration(e.Took * float64(time.Millisecond))); end.After(to) {
			to = end
		}
		if e.Cache != "" {
			cached++
		}
		switch {
		case e.Blocked:
			blocked = append(blocked, e)
		case e.failed():
			bad = append(bad, e)
		case e.Unfinished:
			pending = append(pending, e)
		case e.Type != "websocket" && e.Type != "eventsource":
			slow = append(slow, e)
		}
	}
	slices.SortStableFunc(kinds, func(a, b sum) int { return cmp.Compare(b.size, a.size) })
	r.head("Requests: %d, %s, over %s (%d cached, %d blocked, %d failed, %d unfinished)", len(tr.entries), size(all),
		took(float64(to.Sub(from).Milliseconds())), cached, len(blocked), len(bad), len(pending))
	r.rows(len(kinds), func(i int) string {
		return fmt.Sprintf("%-12s %4d %9s", plain(cmp.Or(kinds[i].kind, "?"), 12), kinds[i].n, size(kinds[i].size))
	})
	list := func(name string, es []*entry) {
		if len(es) > 0 {
			r.head("%s: %d", name, len(es))
			r.rows(len(es), func(i int) string { return r.entry(es[i]) })
		}
	}
	list("Failed", bad)
	list("Unfinished", pending)
	slices.SortStableFunc(slow, func(a, b *entry) int { return cmp.Compare(b.Took, a.Took) })
	r.head("Slowest")
	rs := r
	rs.most = min(r.most, 8)
	rs.rows(min(len(slow), 8), func(i int) string { return r.entry(slow[i]) })
	if len(blocked) > 0 {
		hosts := map[string]int{}
		for _, e := range blocked {
			hosts[host(e.Request.URL)]++
		}
		var names []string
		for h := range hosts {
			names = append(names, h)
		}
		slices.SortFunc(names, func(a, b string) int { return cmp.Or(hosts[b]-hosts[a], strings.Compare(a, b)) })
		r.head("Blocked: %d", len(blocked))
		r.rows(len(names), func(i int) string { return fmt.Sprintf("%4d× %s", hosts[names[i]], plain(names[i], r.wide)) })
	}
}

func host(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

// key is what a request is told by: its method and URL, without the
// query, which often has times and random numbers in it.
func key(e *entry) string {
	u, _, _ := strings.Cut(e.Request.URL, "?")
	u, _, _ = strings.Cut(u, "#")
	return e.Request.Method + " " + u
}

// compare says which requests only one of the two made, and which went
// differently.
func (r report) compare(a, b *trace, an, bn string) {
	index := func(tr *trace) map[string][]*entry {
		m := map[string][]*entry{}
		for i := range tr.entries {
			e := &tr.entries[i]
			if !strings.HasPrefix(e.Request.URL, "http") {
				continue
			}
			m[key(e)] = append(m[key(e)], e)
		}
		return m
	}
	am, bm := index(a), index(b)
	only := func(tr *trace, other map[string][]*entry) (out []*entry) {
		seen := map[string]bool{}
		for i := range tr.entries {
			e := &tr.entries[i]
			if k := key(e); other[k] == nil && !seen[k] && strings.HasPrefix(e.Request.URL, "http") {
				seen[k] = true
				out = append(out, e)
			}
		}
		return out
	}
	list := func(name string, es []*entry) {
		r.head("Only in %s: %d", name, len(es))
		r.rows(len(es), func(i int) string { return r.entry(es[i]) })
	}
	list(plain(bn, 60), only(b, am))
	list(plain(an, 60), only(a, bm))
	var diff []string
	for i := range a.entries {
		e := &a.entries[i]
		k := key(e)
		o := bm[k]
		if o == nil || am[k][0] != e {
			continue
		}
		s, t := e.state(), o[0].state()
		same := s == t || s == "304" && t == "200" || s == "200" && t == "304"
		if !same {
			diff = append(diff, fmt.Sprintf("%s, not %s  %s", s, t, plain(k, r.wide)))
		} else if x, y := e.Response.Content.MimeType, o[0].Response.Content.MimeType; x != "" && y != "" && mime(x) != mime(y) {
			diff = append(diff, fmt.Sprintf("%s, not %s  %s", plain(mime(x), 40), plain(mime(y), 40), plain(k, r.wide)))
		}
	}
	r.head("Answered differently: %d", len(diff))
	r.rows(len(diff), func(i int) string { return diff[i] })
}

func mime(s string) string {
	s, _, _ = strings.Cut(strings.ToLower(s), ";")
	return strings.TrimSpace(s)
}

func run(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("ztrace", flag.ContinueOnError)
	all := fs.Bool("all", false, "whole lists, not their first rows")
	each := fs.Bool("requests", false, "list every request, in order")
	body := fs.String("body", "", "print the body of the first response whose URL has this in it")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "ztrace [flags] trace.zip|file.har [other.zip|other.har]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		fs.Usage()
		return errors.New("one trace, or two to compare")
	}
	tr, err := read(fs.Arg(0))
	if err != nil {
		return fmt.Errorf("%s: %w", fs.Arg(0), err)
	}
	r := report{w: w, most: 12, wide: 110}
	if *all {
		r.most, r.wide = 1<<30, 0
	}
	if *body != "" {
		for i := range tr.entries {
			e := &tr.entries[i]
			if !strings.Contains(e.Request.URL, *body) {
				continue
			}
			c := e.Response.Content
			if c.Text == "" {
				return fmt.Errorf("%s: its body isn't in the trace", plain(e.Request.URL, 200))
			}
			b := []byte(c.Text)
			if c.Encoding == "base64" {
				if b, err = base64.StdEncoding.DecodeString(c.Text); err != nil {
					return err
				}
			}
			_, err := w.Write(b)
			return err
		}
		return fmt.Errorf("no request with %q in its URL", *body)
	}
	if *each {
		for i := range tr.entries {
			e := &tr.entries[i]
			fmt.Fprintf(w, "%7.0f  %s\n", float64(e.Started.Sub(tr.entries[0].Started).Milliseconds()), r.entry(e))
		}
		return nil
	}
	r.summary(tr)
	if fs.NArg() == 2 {
		o, err := read(fs.Arg(1))
		if err != nil {
			return fmt.Errorf("%s: %w", fs.Arg(1), err)
		}
		an, bn := filepath.Base(fs.Arg(0)), filepath.Base(fs.Arg(1))
		r.compare(tr, o, an, bn)
	}
	return nil
}

func main() {
	if err := run(os.Stdout, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ztrace:", err)
		os.Exit(1)
	}
}
