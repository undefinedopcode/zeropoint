package web

import (
	"strconv"
	"testing"
)

// Backgrounds, masks, prefixed names and calc-size(): the declaration
// block's text and the computed value, as Chrome 159 gives them ("":
// it's no value).
func TestBackgroundText(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><div style="width:500px;height:300px;font:20px/20px monospace"><div id=t></div></div>`), "https://e.com/")
	for _, c := range []struct{ name, value, text, computed string }{
		{`-webkit-background-clip`, `text`, `background-clip: text;`, `text`},
		{`background`, `red text`, `background: padding-box text red;`, `rgb(255, 0, 0) none repeat scroll 0% 0% / auto padding-box text`},
		{`background`, `url(a) center / 20px, blue border-area`, `background: url("a") center center / 20px auto, border-area blue;`, `url("a") repeat scroll 50% 50% / 20px auto padding-box border-box, rgb(0, 0, 255) none repeat scroll 0% 0% / auto border-box border-area`},
		{`background`, `url(a) no-repeat 1px 2px / auto 5px content-box padding-box fixed red`, `background: url("a") 1px 2px / auto 5px no-repeat fixed content-box padding-box red;`, `rgb(255, 0, 0) url("a") no-repeat fixed 1px 2px / auto 5px content-box padding-box`},
		{`background-size`, `20px`, `background-size: 20px auto;`, `20px auto`},
		{`background-size`, `initial`, `background-size: initial;`, `auto`},
		{`background-repeat`, `repeat no-repeat`, `background-repeat: repeat-x;`, `repeat-x`},
		{`background-clip`, `text, border-box`, `background-clip: text, border-box;`, `text, border-box`},
		{`background-position`, `center right 7%`, `background-position: right 7% center;`, `93% 50%`},
		{`-webkit-mask`, `url(a) no-repeat center / 20px`, `mask: url("a") center center / 20px auto no-repeat;`, `url("a") 50% 50% / 20px auto no-repeat`},
		{`mask`, `none`, `mask: none;`, `none`},
		{`mask`, `url(a) content-box no-clip exclude luminance, url(b)`, `mask: url("a") content-box no-clip exclude luminance, url("b");`, `url("a") content-box no-clip exclude luminance, url("b")`},
		{`mask-position`, `right 2px top`, ``, ``},
		{`mask`, `url(a) right 2px top`, `mask: url("a") right 2px top;`, `url("a") calc(100% - 2px) 0%`},
		{`mask`, `1px 2px 3px`, ``, ``},
		{`mask-clip`, `no-clip`, `mask-clip: no-clip;`, `no-clip`},
		{`mask-origin`, `no-clip`, ``, ``},
		{`-webkit-column-rule`, `1px solid red`, `column-rule: 1px solid red;`, `1px solid rgb(255, 0, 0)`},
		{`columns`, `3`, `columns: 3;`, `3`},
		{`-webkit-border-after`, `1px solid red`, `border-block-end: 1px solid red;`, `1px solid rgb(255, 0, 0)`},
		{`-webkit-print-color-adjust`, `exact`, `print-color-adjust: exact;`, `exact`},
		{`background-image`, `linear-gradient(to left left, red, blue)`, ``, ``},
		{`background-image`, `radial-gradient(circle 10%, red, blue)`, ``, ``},
		{`background-image`, `radial-gradient(ellipse 10px, red, blue)`, ``, ``},
		{`background-image`, `radial-gradient(circle 10px, red, blue)`, `background-image: radial-gradient(10px, red, blue);`, `radial-gradient(10px, rgb(255, 0, 0), rgb(0, 0, 255))`},
		{`background-image`, `radial-gradient(10px 20%, red, blue)`, `background-image: radial-gradient(10px 20%, red, blue);`, `radial-gradient(10px 20%, rgb(255, 0, 0), rgb(0, 0, 255))`},
		{`width`, `calc-size(content, size)`, ``, ``},
		{`flex-basis`, `calc-size(content, size)`, `flex-basis: calc-size(content, size);`, `calc-size(content, size)`},
		{`width`, `calc-size(0px, 0)`, ``, ``},
		{`width`, `calc-size(any, 30px)`, `width: calc-size(any, 30px);`, `30px`},
	} {
		n := strconv.Quote(c.name)
		text := eval(t, z, `t.style.cssText=""; t.style.setProperty(`+n+`, `+strconv.Quote(c.value)+`); t.style.cssText`)
		if text != c.text {
			t.Errorf("%s: %s: text %q, want %q", c.name, c.value, text, c.text)
		}
		if c.text == "" {
			continue
		}
		if v := eval(t, z, `getComputedStyle(t).getPropertyValue(`+n+`).replace(/https:[^"]*\//g, "")`); v != c.computed {
			t.Errorf("%s: %s: computed %q, want %q", c.name, c.value, v, c.computed)
		}
	}
}
