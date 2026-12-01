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
}

func (f *frameTimes) add(d time.Duration) {
	now := time.Now()
	if f.since.IsZero() {
		f.since = now
	}
	f.n++
	f.total += d
	f.top = max(f.top, d)
	if now.Sub(f.since) >= 2*time.Second {
		log.Printf("zeropoint: %d frames, mean %.2f ms, worst %.2f ms", f.n,
			float64(f.total.Microseconds())/float64(f.n)/1000, float64(f.top.Microseconds())/1000)
		*f = frameTimes{since: now}
	}
}
