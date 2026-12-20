package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// scrollBench scrolls the page down and up for d, wheel steps of px
// pixels every 16ms, and prints the frame rates and the CPU time and
// memory of this process and its children (an engine's subprocesses).
func scrollBench(app *zp.App, win *zp.Window, x, y float32, page web.Engine, d time.Duration, px float32) {
	type counter interface {
		Frames() int64
		Painted() int64
	}
	c, _ := page.(counter)
	frames := func() (int64, int64) {
		if c == nil {
			return 0, 0
		}
		done := make(chan [2]int64)
		app.Post(func() { done <- [2]int64{c.Frames(), c.Painted()} })
		v := <-done
		return v[0], v[1]
	}
	// The wheel turned as the mouse turns it, over the page; how often
	// the page is painted meanwhile, and the longest it goes unpainted
	// (a stutter), by eighths.
	logged, _ := page.(interface{ LogPaints() []time.Time })
	if logged != nil {
		logged.LogPaints()
	}
	win.InjectPointer(x, y)
	f0, p0 := frames() // (once the pointer's there)
	cpu0 := treeCPU()
	start := time.Now()
	tick := time.NewTicker(16 * time.Millisecond)
	for now := range tick.C {
		el := now.Sub(start)
		if el >= d {
			break
		}
		dy := px // down, then back up
		if (el/(d/4))%2 == 1 {
			dy = -px
		}
		if px == 0 {
			continue // idle
		}
		win.InjectScroll(0, dy)
	}
	tick.Stop()
	if logged != nil {
		paints := logged.LogPaints()
		fmt.Println("page painted: from, paints, the longest without one")
		for w := time.Duration(0); w < d; w += d / 8 {
			from, to := start.Add(w), start.Add(w+d/8)
			n, last, gap := 0, from, time.Duration(0)
			for _, t := range paints {
				if t.Before(from) || !t.Before(to) {
					continue
				}
				n++
				gap, last = max(gap, t.Sub(last)), t
			}
			gap = max(gap, to.Sub(last))
			fmt.Printf("  %5.2fs  %4d  %8v\n", w.Seconds(), n, gap.Round(time.Millisecond))
		}
	}
	if y, ok := page.(interface{ Yields() (int, time.Duration) }); ok {
		done := make(chan string)
		app.Post(func() { n, t := y.Yields(); done <- fmt.Sprintf("%d, taking %v", n, t.Round(time.Millisecond)) })
		fmt.Println("long tasks yielded:", <-done)
	}
	el := time.Since(start).Seconds()
	f1, p1 := frames()
	cpu1 := treeCPU()
	rss, pss, procs := treeMem()
	if pt, ok := page.(interface{ PaintTime() time.Duration }); ok && p1 > 0 {
		done := make(chan time.Duration)
		app.Post(func() { done <- pt.PaintTime() })
		fmt.Printf("paint: %v a frame on average\n", (<-done)/time.Duration(p1))
	}
	fmt.Printf("scroll %.1fs: page frames %.1f/s, drawn %.1f/s, CPU %.0f%% of a core (all processes), RSS %d MB, PSS %d MB in %d processes\n",
		el, float64(f1-f0)/el, float64(p1-p0)/el, 100*(cpu1-cpu0)/el, rss>>20, pss>>20, procs)
}

// tree is this process and its descendants.
func tree() []int {
	parent := map[int]int{}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+2:]))
		if len(f) > 1 {
			parent[pid], _ = strconv.Atoi(f[1])
		}
	}
	in := map[int]bool{os.Getpid(): true}
	for changed := true; changed; {
		changed = false
		for pid, pp := range parent {
			if in[pp] && !in[pid] {
				in[pid], changed = true, true
			}
		}
	}
	out := make([]int, 0, len(in))
	for pid := range in {
		out = append(out, pid)
	}
	return out
}

// treeCPU is the CPU seconds the process tree has used (user + system).
func treeCPU() float64 {
	var t float64
	for _, pid := range tree() {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			continue
		}
		f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+2:]))
		if len(f) > 12 {
			u, _ := strconv.ParseFloat(f[11], 64)
			s, _ := strconv.ParseFloat(f[12], 64)
			t += (u + s) / 100 // clock ticks; USER_HZ is 100 on Linux
		}
	}
	return t
}

// treeMem is the tree's resident memory in bytes, as RSS (shared pages
// counted in each process) and PSS (shared pages split between them),
// and its process count.
func treeMem() (rss, pss int64, procs int) {
	pids := tree()
	for _, pid := range pids {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			switch f[0] {
			case "Rss:":
				rss += kb << 10
			case "Pss:":
				pss += kb << 10
			}
		}
	}
	return rss, pss, len(pids)
}

// interact clicks at "x,y" in the view (if click isn't ""), then types
// text and presses Enter (if text isn't ""), as the WebView would pass
// them on.
// noEnter: -type types without pressing Enter.
var noEnter bool

func interact(app *zp.App, page web.Engine, click, text string) {
	do := func(f func()) {
		done := make(chan struct{})
		app.Post(func() { f(); close(done) })
		<-done
		time.Sleep(30 * time.Millisecond)
	}
	do(func() { page.Focus(true) })
	if click != "" {
		var x, y float32
		fmt.Sscanf(click, "%g,%g", &x, &y)
		do(func() { page.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y}) })
		do(func() { page.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y}) })
		do(func() { page.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y}) })
	}
	// A field with the focus types as the toolkit's control would: each
	// key offered to the page first, the text as the control's, and an
	// Enter nobody took submitting.
	if z, ok := page.(*web.Zero); ok && text != "" {
		var field string
		do(func() { field = z.FocusedField() })
		if field != "" {
			typed := ""
			for _, r := range text {
				k := zp.Key(r)
				do(func() {
					if !z.ControlKey(field, zp.WebKey{Key: k, Text: string(r), Pressed: true}) {
						typed += string(r)
						z.ControlEvent(zp.TextChanged{ID: field, Text: typed})
					}
				})
				do(func() { z.ControlKey(field, zp.WebKey{Key: k}) })
				time.Sleep(150 * time.Millisecond) // as a person types: the page answers in between
				var now string
				do(func() { now = z.FocusedField() })
				if now != field {
					fmt.Fprintf(os.Stderr, "webshot: after %q the field lost the focus (now %q)\n", typed, now)
					field = now
					if field == "" {
						return
					}
				}
			}
			if noEnter {
				return
			}
			do(func() {
				if !z.ControlKey(field, zp.WebKey{Key: zp.KeyEnter, Pressed: true}) {
					z.ControlEvent(zp.Submit{ID: field})
				}
			})
			do(func() { z.ControlKey(field, zp.WebKey{Key: zp.KeyEnter}) })
			return
		}
	}
	if text != "" {
		for _, r := range text {
			k := zp.Key(r)
			do(func() { page.Key(zp.WebKey{Key: k, Text: string(r), Pressed: true}) })
			do(func() { page.Key(zp.WebKey{Key: k}) })
		}
		do(func() { page.Key(zp.WebKey{Key: zp.KeyEnter, Pressed: true}) })
		do(func() { page.Key(zp.WebKey{Key: zp.KeyEnter}) })
	}
}

// look finds text, selects all, and moves the pointer, as asked.
func look(app *zp.App, page web.Engine, find, hover string, all, reader bool, eval string) {
	do := func(f func()) {
		done := make(chan struct{})
		app.Post(func() { f(); close(done) })
		<-done
		time.Sleep(30 * time.Millisecond)
	}
	// The pointer moves first, so -eval sees what hovering did (after
	// HOVERWAIT, default a second, for what it loaded).
	if hover != "" {
		var x, y float32
		fmt.Sscanf(hover, "%g,%g", &x, &y)
		do(func() { page.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y}) })
		if eval != "" {
			d, err := time.ParseDuration(os.Getenv("HOVERWAIT"))
			if err != nil {
				d = time.Second
			}
			time.Sleep(d)
		}
	}
	if z, ok := page.(*web.Zero); ok {
		if reader {
			do(func() { fmt.Println("readable:", z.CanRead()); z.SetReader(true) })
			time.Sleep(200 * time.Millisecond)
		}
		if all {
			do(z.SelectAll)
		}
		if find != "" {
			do(func() { z.ShowFind(find); fmt.Println("found:", z.Marks()) })
		}
		if eval != "" {
			do(func() {
				v, err := z.EvalScript(eval)
				if err != nil {
					fmt.Println("eval:", err)
					return
				}
				fmt.Println("eval:", v)
			})
		}
	}
}

// timeLayout lays the page out n times again and prints how long it took.
func timeLayout(app *zp.App, page web.Engine, n int) {
	z, ok := page.(*web.Zero)
	if !ok {
		return
	}
	done := make(chan web.LayoutTimes)
	app.Post(func() { done <- z.TimeLayout(n) })
	t := <-done
	fmt.Printf("layout x%d: style %v, build %v, layout %v (%d boxes)\n", n, t.Style.Round(time.Microsecond),
		t.Build.Round(time.Microsecond), t.Layout.Round(time.Microsecond), t.Boxes)
}
