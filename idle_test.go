package zeropoint

import (
	"testing"
	"time"
)

type fakeIdleSys struct {
	fakeSys
	f       func(bool)
	after   time.Duration
	stopped bool
}

func (f *fakeIdleSys) WatchIdle(after time.Duration, cb func(bool)) (func(), bool) {
	f.f, f.after = cb, after
	return func() { f.stopped = true }, true
}

func TestWatchIdle(t *testing.T) {
	sys := &fakeIdleSys{}
	a := &App{sys: sys}
	got := make(chan bool, 4)
	w := a.WatchIdle(10*time.Minute, func(idle bool) { got <- idle })
	runPosted(a)
	if sys.after != 10*time.Minute || sys.f == nil {
		t.Fatalf("watching %v", sys.after)
	}
	sys.f(true)
	sys.f(false)
	if a, b := wait(t, got, "idle"), wait(t, got, "back"); !a || b {
		t.Fatalf("got %v then %v", a, b)
	}
	w.Stop()
	runPosted(a)
	if !sys.stopped {
		t.Fatal("not stopped")
	}
}
