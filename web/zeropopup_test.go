package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// NoWindows: the app's asked, and the page has no window of it, a frame's
// neither.
func TestNoWindows(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><iframe id=f srcdoc="x"></iframe>`), "https://e.com/", func(o *ZeroOptions) { o.NoWindows = true })
	if v := eval(t, z, `[window.open("/a"), window.open("/b", "n"), window.open(), f.contentWindow.open("https://o.com/c")].map(String).join()`); v != "null,null,null,null" {
		t.Error(v)
	}
	var st zp.WebState
	z.Update(&st)
	got := ""
	for _, ev := range st.Effects {
		if o, ok := ev.(zp.WebOpenRequested); ok {
			got += o.URL + " "
			if o.Page != nil || !o.NewWindow {
				t.Errorf("%+v", o)
			}
		}
	}
	if got != "https://e.com/a https://e.com/b https://o.com/c " || len(z.popups) != 0 {
		t.Errorf("%s, %d windows", got, len(z.popups))
	}
}
