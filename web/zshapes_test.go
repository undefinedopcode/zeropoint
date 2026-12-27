package web

import (
	_ "embed"
	"encoding/json"
	"strings"
	"testing"
)

// Property, value, what Chrome 159 has it as specified ("": refused) and
// as computed, in an element of colour rgb(0, 255, 0) and font size 20px.
//
//go:embed testdata/shapes.txt
var shapesAsChrome string

// clip-path, clip and filter values are taken, refused and written as in
// Chrome.
func TestShapeValues(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0;color:rgb(0,255,0);font:20px sans-serif"><div id=t></div>`), "https://e.com/")
	for l := range strings.Lines(shapesAsChrome) {
		f := strings.Split(strings.TrimSuffix(l, "\n"), "\t")
		in, _ := json.Marshal(f[:2])
		got := eval(t, z, `(([p, v]) => { t.style.cssText = ""; t.style.setProperty(p, v); return t.style.getPropertyValue(p) + "\t" + (t.style.length ? getComputedStyle(t).getPropertyValue(p) : ""); })(`+string(in)+`)`)
		if want := f[2] + "\t" + f[3]; got != want {
			t.Errorf("%s: %s:\n  got  %s\n  want %s", f[0], f[1], got, want)
		}
	}
}
