package web

// The devtools' Performance panel: a recording made while the page does
// what's slow (or loads), and what it says: when the page's thread was
// busy and with what, the long stretches, what scripts' functions took,
// and which of them had the page laid out over and over.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// devPerf is the Performance panel's state.
type devPerf struct {
	at    int // the long stretch the picture's of, from 1 (0: all of it)
	of    *Recording
	long  []Stretch
	kinds []KindTime
	force []Forced
	reqs  []NetEntry
}

// perfColors are the groups', in perfGroups' order, and the requests'.
var perfColors = []zp.Color{zp.RGB(233, 185, 73), zp.RGB(148, 120, 224), zp.RGB(92, 178, 110), zp.RGB(96, 160, 230), zp.RGB(110, 130, 150)}

func (d *DevTools) perfEvent(z *Zero, ev zp.Event) bool {
	id := d.ID + ".perf"
	c, ok := ev.(zp.Click)
	if !ok || z == nil || !strings.HasPrefix(c.ID, id) {
		return false
	}
	switch c.ID {
	case id + ".rec":
		if _, on := z.Recording(); on {
			z.StopRecording()
		} else {
			z.StartRecording()
		}
	case id + ".load":
		z.StartRecording()
		z.Reload()
	case id + ".all":
		d.perf.at = 0
	default:
		n, err := strconv.Atoi(strings.TrimPrefix(c.ID, id+".long."))
		if err != nil {
			return false
		}
		d.perf.at = n
	}
	return true
}

// perfSeq changes as there's something else to show: each second of a
// recording, and when it's over.
func (z *Zero) perfSeq() uint64 {
	r := &z.top().rec
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.seq << 8
	if r.on {
		n += 1 + uint64(time.Since(r.start)/time.Second)
	}
	return n
}

func perfMS(d time.Duration) string {
	ms := float64(d.Microseconds()) / 1000
	switch {
	case ms >= 10000:
		return fmt.Sprintf("%.1f s", ms/1000)
	case ms >= 10:
		return fmt.Sprintf("%.0f ms", ms)
	}
	return fmt.Sprintf("%.1f ms", ms)
}

// perfWords is a kind of work, for people.
func perfWords(kind string) string {
	k, forced := strings.CutPrefix(kind, "forced ")
	switch k {
	case "task":
		k = "scripts: events, timers, answers"
	case "run":
		k = "scripts: starting"
	case "compile":
		k = "scripts: compiling"
	case "animation frame":
		k = "scripts: animation frames"
	case "restyle":
		k = "style (only what changed)"
	case "containers":
		k = "layout: container queries"
	case "event":
		k = "pointer and keys"
	}
	if forced {
		k += ", in the middle of a script"
	}
	return k
}

func (d *DevTools) perfPanel(t *zp.Theme, z *Zero) *zp.El {
	p, id := &d.perf, d.ID+".perf"
	if z == nil {
		return zp.Col(devNote(t, "No page.")).Grow(1)
	}
	since, on := z.Recording()
	bar := zp.Row().Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Wrap()
	if on {
		bar.Kids(zp.PrimaryButton(t, id+".rec", "Stop"),
			zp.Text(fmt.Sprintf("Recording… %d s", int(time.Since(since).Seconds()))).Fg(t.TextDim))
		return zp.Col(bar, devNote(t, "Do what's slow in the page, then press Stop. It stops by itself after a minute.")).Grow(1).MinH(zp.Px(0))
	}
	bar.Kids(zp.Button(t, id+".rec", "Record").Tooltip("Record what the page does, till you stop it"),
		zp.Button(t, id+".load", "Reload and record").Tooltip("Record the page as it loads"))
	r := z.LastRecording()
	if r == nil {
		return zp.Col(bar, devNote(t, "Record to see what the page spends its time on. The recording goes in a saved trace, too.")).Grow(1).MinH(zp.Px(0))
	}
	if p.of != r {
		*p = devPerf{of: r, long: r.Long(), kinds: r.Kinds(), force: r.ForcedLayouts()}
		end := r.Start.Add(r.Took)
		for _, e := range z.Requests() {
			if e.Start.Before(end) && (e.End.IsZero() || e.End.After(r.Start)) {
				p.reqs = append(p.reqs, e)
			}
		}
	}
	from, took := r.Start, r.Took
	if p.at > 0 && p.at <= len(p.long) {
		l := p.long[p.at-1]
		from, took = l.Start, l.Dur
		bar.Kids(zp.Spacer(), zp.Button(t, id+".all", "Show all of it"))
	}

	var busy time.Duration
	for _, k := range p.kinds {
		busy += k.Self
	}
	rows := []*zp.El{
		zp.Text(fmt.Sprintf("%s recorded, the page busy for %s of it (%d%%). Painted %d times.", perfMS(r.Took), perfMS(busy), int(100*busy/max(1, r.Took)), r.Frames())).
			Wrap().Padding(6, 8).Shrink(0),
		zp.Canvas(func(pt *zp.Painter) { perfPicture(pt, t, r, p.reqs, from, took) }).H(zp.Px(118)).Shrink(0).Margin(2, 8, 6, 8),
		perfKey(t),
	}
	if r.Full {
		rows = append(rows, devNote(t, "There was more than is kept: the end of it is missing."))
	}
	cell := func(s string, w float32, fg zp.Color) *zp.El {
		return zp.RichText(t, "", zp.Span{Text: s}).Mono().Size(t.FontSize - 1).Fg(fg).W(zp.Px(w)).Shrink(0)
	}
	line := func(cells ...*zp.El) *zp.El { return zp.Row(cells...).Gap(8).Padding(2, 8).Shrink(0) }
	last := func(s string, fg zp.Color) *zp.El {
		return zp.RichText(t, "", zp.Span{Text: s}).Mono().Size(t.FontSize - 1).Fg(fg).Wrap().Grow(1).MinW(zp.Px(0))
	}

	rows = append(rows, devHead(t, "Where the time went"))
	for _, k := range p.kinds {
		rows = append(rows, line(cell(perfMS(k.Self), 74, t.Text), last(fmt.Sprintf("%s  ×%d, the longest %s", perfWords(k.Kind), k.Count, perfMS(k.Longest)), t.Text)))
	}
	rows = append(rows, devHead(t, "Stretches over 50 ms, when nothing's answered"))
	if len(p.long) == 0 {
		rows = append(rows, devNote(t, "None."))
	}
	for i, l := range p.long[:min(len(p.long), 12)] {
		var in []string
		for _, k := range l.Parts[:min(3, len(l.Parts))] {
			in = append(in, perfWords(k.Kind)+" "+perfMS(k.Self))
		}
		rows = append(rows, zp.Row(zp.Button(t, id+".long."+strconv.Itoa(i+1), perfMS(l.Dur)).W(zp.Px(82)).Shrink(0),
			last(fmt.Sprintf("at %s: %s", perfMS(l.Start.Sub(r.Start)), strings.Join(in, "; ")), t.Text)).Gap(8).Align(zp.Center).Padding(1, 8).Shrink(0))
	}
	if len(p.force) > 0 {
		rows = append(rows, devHead(t, "Scripts that had the page laid out as they ran"))
		for _, f := range p.force[:min(len(p.force), 12)] {
			at := f.Where
			if at == "" {
				at = "(the browser, not a script)"
			}
			rows = append(rows, line(cell(perfMS(f.Total), 74, t.Text), last(fmt.Sprintf("×%d  %s", f.Count, shortSource(at)), t.Text)).Tooltip(at))
		}
	}
	rows = append(rows, devHead(t, "Functions (by themselves, and with what they call)"))
	switch {
	case r.Funcs == nil:
		rows = append(rows, devNote(t, "None seen, or another recording was under way."))
	default:
		for _, f := range r.Funcs[:min(len(r.Funcs), 40)] {
			at := f.place()
			rows = append(rows, line(cell(perfMS(f.Self), 74, t.Text), cell(perfMS(f.Total), 74, t.TextDim), last(f.Name+"  "+shortSource(at), t.Text)).Tooltip(at))
		}
	}
	return zp.Col(bar, zp.Scroll(rows...).Grow(1).H(zp.Px(0)).SelectableText().ID(id+".body")).Grow(1).MinH(zp.Px(0))
}

// perfKey says which colour is which.
func perfKey(t *zp.Theme) *zp.El {
	row := zp.Row().Gap(12).Padding(0, 8, 4, 8).Shrink(0).Wrap()
	for i, g := range append(slices.Clone(perfGroups), "Requests") {
		row.Kids(zp.Row(zp.Col().W(zp.Px(9)).H(zp.Px(9)).Radius(2).Bg(perfColors[i]), zp.Text(g).Size(t.FontSize-2).Fg(t.TextDim)).Gap(5).Align(zp.Center))
	}
	return row
}

// perfPicture draws took of the recording, from from: a lane for each
// group of work, and one for the requests, over a scale.
func perfPicture(p *zp.Painter, t *zp.Theme, r *Recording, reqs []NetEntry, from time.Time, took time.Duration) {
	w, h := p.Size()
	if w <= 0 || took <= 0 {
		return
	}
	const lane, gap, scale = 17, 3, 16
	x := func(at time.Time) float32 { return float32(float64(at.Sub(from)) / float64(took) * float64(w)) }
	st := zp.TextStyle{Color: t.TextDim, Size: t.FontSize - 3}
	step := perfStep(took, int(w/80))
	for at := time.Duration(0); at <= took; at += step {
		px := x(from.Add(at))
		p.Rect(px, 0, 1, h, t.Border.WithAlpha(0.5))
		p.Text(px+3, 0, perfMS(from.Sub(r.Start)+at), st)
	}
	bar := func(i int, a, b time.Time, c zp.Color) {
		x0, x1 := max(0, x(a)), min(w, x(b))
		if x1 < 0 || x0 > w {
			return
		}
		p.Rect(x0, scale+float32(i)*(lane+gap), max(1, x1-x0), lane, c)
	}
	for i := range perfColors {
		p.Rect(0, scale+float32(i)*(lane+gap), w, lane, perfColors[i].WithAlpha(0.07))
	}
	// (A lane's spans a pixel or less apart are one: thousands of them.)
	for i, g := range perfGroups {
		var a, b time.Time
		near := took / time.Duration(max(1, w))
		for j, s := range r.Spans {
			if r.depth[j] < 0 || spanGroup(s.Kind) != g {
				continue
			}
			end := s.Start.Add(s.Dur)
			if !a.IsZero() && s.Start.Sub(b) <= near {
				if end.After(b) {
					b = end
				}
				continue
			}
			if !a.IsZero() {
				bar(i, a, b, perfColors[i])
			}
			a, b = s.Start, end
		}
		if !a.IsZero() {
			bar(i, a, b, perfColors[i])
		}
	}
	for _, e := range reqs {
		end := e.End
		if end.IsZero() {
			end = r.Start.Add(r.Took)
		}
		bar(len(perfGroups), e.Start, end, perfColors[len(perfGroups)].WithAlpha(0.35))
	}
}

// perfStep is the time between a scale's marks, n of them at most.
func perfStep(took time.Duration, n int) time.Duration {
	for s := time.Millisecond; ; s *= 10 {
		for _, k := range []time.Duration{1, 2, 5} {
			if took/(s*k) < time.Duration(max(2, n)) {
				return s * k
			}
		}
	}
}
