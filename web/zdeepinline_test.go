package web

import (
	"strings"
	"testing"
	"time"
)

// Inline-blocks deep in each other don't have what looks through the page
// (snapping, remembered sizes, containers) go through them over and over.
func TestDeepInlineBlocks(t *testing.T) {
	deep := strings.Repeat(`<span style="display:inline-block">`, 60)
	z := scripted(t, onePage(`<!doctype html><body><div id=s style="height:100px;overflow:auto;scroll-snap-type:y mandatory;contain-intrinsic-size:auto 5px">
<div style="height:90px;scroll-snap-align:start">`+deep+`x`+strings.Repeat(`</span>`, 60)+`</div><div style="height:90px;scroll-snap-align:start"></div></div>
<div style="content-visibility:auto">x</div>`), "https://e.com/")
	t0 := time.Now()
	if got := eval(t, z, `s.scrollTop = 80; String(s.scrollTop)`); got != "80" && got != "90" {
		t.Errorf("snapped to %s", got)
	}
	z.Settle(testText, 400, 300, 100*time.Millisecond)
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}
