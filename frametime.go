package zeropoint

import (
	"log"
	"os"
	"time"
)

// frameTiming: with $ZEROPOINT_FRAMETIME set, each frame waits for the
// GPU to finish (glFinish) and the window logs how long frames took,
// building, drawing and finishing, every two seconds: for measuring what
// an effect costs. Waiting serialises the CPU and GPU, so it's for
// comparing, not for normal use.
var frameTiming = os.Getenv("ZEROPOINT_FRAMETIME") != ""

type frameTimes struct {
	since      time.Time
	n          int
	total, top time.Duration
	// building the list, and giving it to GL: what's left of total is
	// waiting for the GPU
	build, draw time.Duration
}

func (f *frameTimes) add(build, draw, d time.Duration) {
	now := time.Now()
	if f.since.IsZero() {
		f.since = now
	}
	f.n++
	f.total += d
	f.build += build
	f.draw += draw
	f.top = max(f.top, d)
	if now.Sub(f.since) >= 2*time.Second {
		mean := func(d time.Duration) float64 { return float64(d.Microseconds()) / float64(f.n) / 1000 }
		log.Printf("zeropoint: %d frames, mean %.2f ms (building %.2f, drawing %.2f, the GPU %.2f), worst %.2f ms", f.n,
			mean(f.total), mean(f.build), mean(f.draw), mean(f.total-f.build-f.draw), float64(f.top.Microseconds())/1000)
		*f = frameTimes{since: now}
	}
}
