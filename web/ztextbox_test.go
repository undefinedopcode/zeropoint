package web

import "testing"

// Trims asked for later, logical borders in vertical text, and inline boxes
// written across it.
func TestTextBoxLater(t *testing.T) {
	z := scripted(t, onePage(`<style>#a{font:50px/100px monospace}#a.t{text-box-trim:trim-both}#v{writing-mode:vertical-rl}
#v p{position:relative;border-block:2px solid;border-inline:5px solid;margin:0}#v p::before{content:'';position:absolute;inset:0;border-block:20px solid}</style>
<body><div id=a><p style="margin:0">x</p></div><div id=v><p>ab</p></div><div>x<span id=s style="writing-mode:vertical-lr">y</span></div>`), "https://e.com/")
	h := `document.getElementById("a").offsetHeight+""`
	if got := eval(t, z, h); got != "100" {
		t.Errorf("untrimmed: %s", got)
	}
	trimmed := eval(t, z, `a.className="t";`+h)
	if trimmed >= "70" || len(trimmed) != 2 {
		t.Errorf("trimmed: %s", trimmed)
	}
	if got := eval(t, z, `a.className="";`+h); got != "100" {
		t.Errorf("untrimmed again: %s", got)
	}
	for js, want := range map[string]string{
		`getComputedStyle(document.querySelector("#v p")).borderWidth`:                                                                       "5px 2px",
		`getComputedStyle(document.querySelector("#v p"),"::before").borderWidth`:                                                            "0px 20px",
		`getComputedStyle(document.getElementById("s")).display`:                                                                             "inline-block",
		`(()=>{const c=getComputedStyle(document.querySelector("#v p"),"::before");return ""+(parseFloat(c.width)<parseFloat(c.height))})()`: "true",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s: %s, want %s", js, got, want)
		}
	}
}
