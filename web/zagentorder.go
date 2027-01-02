package web

import (
	"sync/atomic"
	"time"
)

// A page and its frames each have a queue of tasks of their own, but run
// them in the order they were queued, whichever it was in: what a page
// posts to a frame comes before what it does later, and a frame's
// hashchange before the page's next step back.

// queuedTask is a task and its place among all there have been.
type queuedTask struct {
	f func()
	n uint64
}

var taskCount atomic.Uint64

func newTask(f func()) queuedTask { return queuedTask{f, taskCount.Add(1)} }

// older is the window of e's page whose next task was queued before e's
// own, the first of them (nil: e's is next).
func (e *scriptEnv) older() *scriptEnv {
	if e.z == nil || e.d == nil || e.z.host == nil && len(e.z.frames) == 0 {
		return nil
	}
	n, urgent, ok := e.next()
	if !ok || urgent {
		return nil
	}
	var first *scriptEnv
	var look func(z *Zero)
	look = func(z *Zero) {
		if x := z.scriptsOn(); x != nil && x != e && !x.frame.inTask {
			if m, _, ok := x.next(); ok && m < n {
				first, n = x, m
			}
		}
		for _, f := range z.frames {
			if f.child != nil {
				look(f.child)
			}
		}
	}
	look(e.z.topEngine())
	return first
}

// next is the place of the next task in e's queue, and whether it goes
// before others.
func (e *scriptEnv) next() (n uint64, urgent, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || len(e.queue) == 0 {
		return 0, false, false
	}
	return e.queue[0].n, e.urgent > 0, true
}

// jobsLeft runs the promise jobs a task that's over left: those of
// promises the engine itself settled, no script having run since (a
// worker with nothing else to do would never have got to them).
func (e *scriptEnv) jobsLeft() {
	if !e.closed && e.vm != nil && e.depth == 0 && e.agent.depth == 0 && !e.vm.Running() && e.vm.PendingJobs() > 0 {
		e.guardFor(e.taskLimit, "a microtask", e.vm.RunJobs)
	}
}

// runTask runs f, one of e's tasks.
func (e *scriptEnv) runTask(f func()) {
	t := time.Now()
	had := e.z.turnNow
	e.z.turnNow = t
	e.frame.inTask = true
	defer e.z.holdArrivals()()
	f()
	e.jobsLeft()
	e.frame.inTask = false
	e.rejections()
	e.afterTask()
	e.z.turnNow = had
	e.longTask(t)
	e.frameTask(t)
	e.z.tl.span("task", e.z.frameName(), t)
}
