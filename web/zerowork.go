package web

import (
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Scripts' work, done before a frame is painted rather than while (the
// toolkit's zp.WebWorker): a task of a second or two (a framework
// rendering a page) lets the window go on now and then, scrolled with
// the wheel, with the page as it was last laid out.
//
// Once the toolkit has called Work, Paint runs no scripts: Work runs
// them, the page's and its frames'. A task running longer than
// yieldAfter yields every yieldEvery: between two of its instructions,
// the toolkit takes a turn (zp's yield), in which the page and its
// frames are painted (but not laid out) and scrolled, and the input
// that would run scripts waits for the task (the toolkit holds most of
// it; the engine what reaches it anyway).

var (
	yieldAfter = 50 * time.Millisecond
	yieldEvery = 16 * time.Millisecond
)

// Work runs the page's and its frames' scripts for the next frame
// (zp.WebWorker).
func (z *Zero) Work(yield func()) {
	if z.th != nil {
		return // (its own goroutine runs them)
	}
	z.hostWorks = true
	if z.yieldFn != nil {
		return // (not from its own yield)
	}
	z.yieldFn = yield
	z.work()
	z.yieldFn = nil
	later := z.later
	z.later = nil
	for _, f := range later {
		f()
	}
}

// work runs z's tasks, then its frames'.
func (z *Zero) work() {
	if d := z.cur; d != nil && z.viewTS != nil {
		z.pumpScripts(d, z.viewTS, z.viewW, z.viewH, z.lastImg)
	}
	z.workGesture()
	for _, f := range z.frames {
		f.child.work()
	}
}

// top is the Zero of the page z is a frame of, or z.
func (z *Zero) top() *Zero {
	for z.host != nil && z.host.parent != nil {
		z = z.host.parent
	}
	return z
}

// worksOutside says whether the toolkit runs the page's scripts (Work)
// rather than Paint.
func (z *Zero) worksOutside() bool { return z.top().hostWorks }

// inYield says whether a task of the page's (or a frame's) is yielding:
// no scripts run and nothing's laid out till it's back.
func (z *Zero) inYield() bool { return z.top().yielding }

// afterYield keeps f, input that reached the engine in a yield (the
// toolkit holds most of it), for when the work's done.
func (z *Zero) afterYield(f func()) {
	t := z.top()
	t.later = append(t.later, f)
}

// yieldTicks asks e's runtime to yield every yieldEvery from yieldAfter
// on, while scripts run in Work, until stop is called.
func (e *scriptEnv) yieldTicks() (stop func()) {
	if e.z.top().yieldFn == nil {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTimer(yieldAfter)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				e.vm.RequestYield()
				t.Reset(yieldEvery)
			}
		}
	}()
	return func() { close(done) }
}

// yielded is the runtime's yield: the toolkit's turn, the time it takes
// not counted in the task's limit (guardErr).
func (e *scriptEnv) yielded() {
	top := e.z.top()
	if top.yieldFn == nil || top.yielding {
		return
	}
	top.yielding = true
	t := time.Now()
	top.yieldFn()
	took := time.Since(t)
	e.yielding.Add(int64(took))
	top.yielding = false
	top.yieldTime += took
	top.yields++
}

// Yields is how many times the page's tasks have yielded, and the time
// the window's turns took (for benchmarks).
func (z *Zero) Yields() (int, time.Duration) { return z.yields, z.yieldTime }

// LogPaints starts keeping the times the page is painted at, and gives
// those kept so far (for benchmarks: a stutter's a gap). Safe from any
// goroutine.
func (z *Zero) LogPaints() []time.Time {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.logPaints = true
	return append([]time.Time(nil), z.paintLog...)
}

var _ zp.WebWorker = (*Zero)(nil)
