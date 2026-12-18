//go:build !sobek

package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// The canvas past a short page's content is <html>'s, as in Chrome:
// elementFromPoint finds it, and a click there reaches document.
func TestCanvasHitsRoot(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><p style="margin:0;height:20px">hi</p>
<script>var got = []; document.addEventListener('click', e => got.push(e.target.nodeName))</script>`), "https://e.com/")
	z.Settle(testText, 400, 300, 2*time.Second)
	if got := eval(t, z, `document.elementFromPoint(100, 200).nodeName + ' ' + document.elementFromPoint(100, 10).nodeName + ' ' + document.elementFromPoint(500, 10)`); got != "HTML P null" {
		t.Errorf("elementFromPoint: %s", got)
	}
	for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
		z.doPointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: 100, Y: 200, Time: time.Now()})
	}
	if got := eval(t, z, `got.join()`); got != "HTML" {
		t.Errorf("a click on the canvas went to %q", got)
	}
}
