package interp

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"github.com/google/pprof/profile"
)

// A sampling profiler of JS code, for all runtimes at once (as Go's CPU
// profiler is for the process): every period, each runtime running
// script code records its stack at its next interrupt check (a call or a
// loop's back edge). The profile is pprof's, of JS functions and lines.

const (
	profBit    = 4 // in the interrupt flags: a sample is due
	profPeriod = 10 * time.Millisecond
)

var prof struct {
	mu       sync.Mutex
	runtimes []weak.Pointer[Runtime]
	on       *profiler
}

type profiler struct {
	mu      sync.Mutex
	w       io.Writer
	stop    chan struct{}
	done    chan struct{}
	start   time.Time
	samples map[string]*profSample // by stack
}

type profSample struct {
	frames []StackFrame
	n      int64
}

// register makes rt one the profiler samples.
func (rt *Runtime) register() {
	prof.mu.Lock()
	defer prof.mu.Unlock()
	live := prof.runtimes[:0]
	for _, p := range prof.runtimes {
		if p.Value() != nil {
			live = append(live, p)
		}
	}
	prof.runtimes = append(live, weak.Make(rt))
}

// StartProfile starts profiling JS code in every runtime, writing the
// profile (pprof's format) to w when StopProfile is called. It's an
// error if a profile is already being taken.
func StartProfile(w io.Writer) error {
	prof.mu.Lock()
	defer prof.mu.Unlock()
	if prof.on != nil {
		return errors.New("js: a profile is already being taken")
	}
	p := &profiler{w: w, stop: make(chan struct{}), done: make(chan struct{}), start: time.Now(), samples: map[string]*profSample{}}
	prof.on = p
	go p.loop()
	return nil
}

// StopProfile stops the profile StartProfile started and writes it.
func StopProfile() {
	prof.mu.Lock()
	p := prof.on
	prof.on = nil
	prof.mu.Unlock()
	if p == nil {
		return
	}
	close(p.stop)
	<-p.done
	p.write()
}

func (p *profiler) loop() {
	defer close(p.done)
	t := time.NewTicker(profPeriod)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
		}
		prof.mu.Lock()
		for _, wp := range prof.runtimes {
			if rt := wp.Value(); rt != nil {
				rt.profiler.Store(p)
				atomic.OrUint32(&rt.interrupted, profBit)
			}
		}
		prof.mu.Unlock()
	}
}

// sample records rt's stack, on its goroutine.
func (rt *Runtime) sample() {
	p := rt.profiler.Swap(nil)
	if p == nil || len(rt.frames) == 0 {
		return
	}
	frames := rt.CaptureStack(64)
	var key []byte
	for _, f := range frames {
		key = append(key, f.String()...)
		key = append(key, '\n')
	}
	p.mu.Lock()
	s := p.samples[string(key)]
	if s == nil {
		s = &profSample{frames: frames}
		p.samples[string(key)] = s
	}
	s.n++
	p.mu.Unlock()
}

func (p *profiler) write() {
	pr := &profile.Profile{
		SampleType:    []*profile.ValueType{{Type: "samples", Unit: "count"}, {Type: "cpu", Unit: "nanoseconds"}},
		PeriodType:    &profile.ValueType{Type: "cpu", Unit: "nanoseconds"},
		Period:        int64(profPeriod),
		TimeNanos:     p.start.UnixNano(),
		DurationNanos: int64(time.Since(p.start)),
	}
	funcs := map[[2]string]*profile.Function{}
	locs := map[StackFrame]*profile.Location{}
	for _, s := range p.samples {
		var ls []*profile.Location
		for _, f := range s.frames {
			loc := locs[f]
			if loc == nil {
				name := f.Func
				if name == "" {
					name = "<anonymous>"
				}
				fk := [2]string{name, f.File}
				fn := funcs[fk]
				if fn == nil {
					fn = &profile.Function{ID: uint64(len(funcs) + 1), Name: name, SystemName: name, Filename: f.File}
					funcs[fk] = fn
					pr.Function = append(pr.Function, fn)
				}
				loc = &profile.Location{ID: uint64(len(locs) + 1), Line: []profile.Line{{Function: fn, Line: int64(f.Line)}}}
				locs[f] = loc
				pr.Location = append(pr.Location, loc)
			}
			ls = append(ls, loc)
		}
		pr.Sample = append(pr.Sample, &profile.Sample{Location: ls, Value: []int64{s.n, s.n * int64(profPeriod)}})
	}
	_ = pr.Write(p.w)
}
