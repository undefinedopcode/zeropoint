package web

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

// verifyFrames ($ZP_VERIFY_FRAMES) records the page whenever a frame
// isn't recorded (nothing marked it changed), and reports when that
// recording differs from the one shown: a change that didn't say so.
var verifyFrames = os.Getenv("ZP_VERIFY_FRAMES") != ""

// verifyMisses counts the changes verifyFrame found unsaid (tests).
var verifyMisses atomic.Int64

func (z *Zero) verifyFrame(ts *text.System) {
	th := z.th
	th.frameMu.Lock()
	last := th.latest
	th.frameMu.Unlock()
	// (animating: the window asks for the next frame, at its time)
	if last == nil || last.pageFrame == nil || last.animate {
		return
	}
	z.mu.Lock()
	w, h, scale := z.w, z.h, z.scale
	z.mu.Unlock()
	if w <= 0 || h <= 0 {
		return
	}
	// (the frame's time as the last's, so motion doesn't step)
	if th.verify == nil {
		th.verify = &pageFrame{} // (not a frame the window may be showing)
	}
	f := th.verify
	th.mu.Lock()
	reduced := th.reduced
	th.mu.Unlock()
	z.recordInto(f, ts, w, h, max(scale, 1), time.Now(), reduced)
	a, b := &last.list, &f.list
	same := eqList(a.Quads, b.Quads) && eqList(a.Glyphs, b.Glyphs) && eqList(a.Images, b.Images) &&
		eqList(a.Layers, b.Layers) && eqList(a.Shadows, b.Shadows) && eqList(a.Kepts, b.Kepts) &&
		eqList(a.Customs, b.Customs) && eqList(a.Backdrops, b.Backdrops)
	if same {
		return
	}
	verifyMisses.Add(1)
	fmt.Fprintf(os.Stderr, "zeropoint: verify: %s changed without saying so (%d quads, %d glyphs: were %d, %d)\n",
		z.pageURL(), len(b.Quads), len(b.Glyphs), len(a.Quads), len(a.Glyphs))
	for i := range min(len(a.Quads), len(b.Quads)) {
		if !reflect.DeepEqual(a.Quads[i], b.Quads[i]) {
			fmt.Fprintf(os.Stderr, "  quad %d: %+v\n    now %+v\n", i, a.Quads[i], b.Quads[i])
			break
		}
	}
	for i := range min(len(a.Glyphs), len(b.Glyphs)) {
		if !reflect.DeepEqual(a.Glyphs[i], b.Glyphs[i]) {
			fmt.Fprintf(os.Stderr, "  glyph %d: %+v\n    now %+v\n", i, a.Glyphs[i], b.Glyphs[i])
			break
		}
	}
	for i := range min(len(a.Images), len(b.Images)) {
		x, y := a.Images[i], b.Images[i]
		if !reflect.DeepEqual(x, y) {
			fmt.Fprintf(os.Stderr, "  image %d: %+v src %d v%d %dx%d live=%v\n    now %+v src %d v%d %dx%d\n", i,
				x.Rect, x.Src.ID, x.Src.Version, x.Src.W, x.Src.H, x.Src.Live, y.Rect, y.Src.ID, y.Src.Version, y.Src.W, y.Src.H)
			break
		}
	}
	for i := range min(len(a.Layers), len(b.Layers)) {
		if !reflect.DeepEqual(a.Layers[i], b.Layers[i]) {
			fmt.Fprintf(os.Stderr, "  layer %d/%d: %+v\n    now %+v\n", i, len(a.Layers), a.Layers[i], b.Layers[i])
			break
		}
	}
	for name, eq := range map[string]bool{"layers": eqList(a.Layers, b.Layers), "shadows": eqList(a.Shadows, b.Shadows),
		"kepts": eqList(a.Kepts, b.Kepts), "customs": eqList(a.Customs, b.Customs), "backdrops": eqList(a.Backdrops, b.Backdrops)} {
		if !eq {
			fmt.Fprintf(os.Stderr, "  %s differ\n", name)
		}
	}
	z.mu.Lock()
	fmt.Fprintf(os.Stderr, "  loading=%v scrollY=%v doc=%p\n", z.loading, z.scrollY, z.cur)
	z.mu.Unlock()
	if os.Getenv("ZP_VERIFY_FRAMES") == "stack" {
		buf := make([]byte, 1<<14)
		fmt.Fprintf(os.Stderr, "%s\n", buf[:runtime.Stack(buf, false)])
	}
	th.mu.Lock()
	th.dirty = true // (shown now)
	th.mu.Unlock()
}

// eqList: the same drawing (nil and empty alike).
func eqList[T any](a, b []T) bool {
	return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b)
}
