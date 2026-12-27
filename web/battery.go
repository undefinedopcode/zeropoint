package web

import (
	_ "embed"
	"math"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/battery"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// The Battery Status API: navigator.getBattery() says what the system's
// battery does (web/internal/battery), as Chrome gives it: to secure
// contexts the battery feature is allowed in, the level to a hundredth.

// scriptMore is zscript_more.js: getBattery's script, and other members'.
//
//go:embed zscript_more.js
var scriptMore string

// batteryEvery is how often a page that has asked is told of changes.
var batteryEvery = 15 * time.Second

// readBattery is the system's battery now (a test's own, in tests).
var readBattery = battery.Read

func batteryValue(s battery.Status) []any {
	secs := func(d time.Duration) float64 {
		if d < 0 {
			return math.Inf(1)
		}
		// (as coarse as estimates are)
		return math.Round(d.Minutes()) * 60
	}
	return []any{s.Charging, secs(s.ToFull), secs(s.ToEmpty), math.Round(s.Level*100) / 100}
}

// setupMore runs scriptMore, with what it needs of the engine.
func (e *scriptEnv) setupMore() {
	vm, o := e.vm, e.hostObj
	if o == nil {
		return
	}
	var hook js.Value
	started := false
	o.Set("batteryHook", vm.ToValue(func(c js.Call) js.Value {
		hook = c.Arg(0)
		return js.Undefined
	}))
	// battery(f) calls f with the battery's state, then the hook as it
	// changes; false if the page may not know.
	o.Set("battery", vm.ToValue(func(c js.Call) js.Value {
		if !e.z.featureAllowed("battery", true) {
			return js.Bool(false)
		}
		if started {
			return js.Bool(true)
		}
		started = true
		f := c.Arg(0)
		done := e.ctx.Done()
		go func() {
			last := readBattery()
			e.post(func() { e.call(f, js.Undefined, vm.ToValue(batteryValue(last))) })
			t := time.NewTicker(batteryEvery)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
				}
				if s := readBattery(); s != last {
					last = s
					e.post(func() { e.call(hook, js.Undefined, vm.ToValue(batteryValue(s))) })
				}
			}
		}()
		return js.Bool(true)
	}))
	e.hostBuiltin("more", scriptMore)
}
