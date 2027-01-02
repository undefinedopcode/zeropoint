package web

import (
	"testing"
	"time"
)

// A run of text is as wide as its letters, rounded up to a 64th of a pixel
// (as Chrome's LayoutUnit), and a box that wide holds it on one line.
func TestTextWidthsRoundUp(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><body style="margin:0;font:14px/20px sans-serif"><span id=a></span><div id=d></div>`}}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	if v := eval(t, z, `var bad = [];
		for (const s of ["a", "longer text that goes", "Two Words", "aaaaaaaaaaaaaaaaaaaa", "office, AV To"]) {
			a.textContent = s; const w = a.getBoundingClientRect().width;
			if (w * 64 % 1) bad.push(s + " " + w);
			d.textContent = s;
			d.style.width = w + "px"; if (d.offsetHeight != 20) bad.push(s + " broke in its own width");
			d.style.width = w - 1 / 32 + "px"; if (s.includes(" ") && d.offsetHeight == 20) bad.push(s + " fits in less");
			d.style.width = "min-content"; if (!s.includes(" ") && d.offsetHeight != 20) bad.push(s + " broke in min-content");
			d.style.width = "max-content"; if (d.offsetHeight != 20) bad.push(s + " broke in max-content");
		} bad.join("; ")`); v != "" {
		t.Error(v)
	}
}
