package web

import (
	"strings"
	"testing"
)

// Text properties as Chrome 159 writes them, set and computed.
func TestTextPropertyText(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{font:20px sans-serif}</style><div id=d></div>`), "https://e.com/")
	for _, c := range [][4]string{ // property, value, cssText ("": not taken), computed
		{"text-decoration-line", "line-through blink underline", "underline line-through blink", "underline line-through blink"},
		{"text-decoration-line", "underline none", "", "none"},
		{"text-decoration-line", "spelling-error", "spelling-error", "spelling-error"},
		{"text-decoration", "red dotted 2px underline", "underline 2px dotted red", "underline 2px dotted rgb(255, 0, 0)"},
		{"text-decoration", "underline solid currentcolor", "underline", "underline"},
		{"text-decoration", "none solid", "none", "none"},
		{"text-decoration", "red blue", "", "none"},
		{"text-decoration-thickness", "10%", "10%", "10%"},
		{"text-underline-position", "right under", "under right", "under right"},
		{"text-underline-position", "under from-font", "", "auto"},
		{"text-indent", "each-line 1px hanging", "1px hanging each-line", "1px hanging each-line"},
		{"text-emphasis", "dot open red", "open dot red", "open dot rgb(255, 0, 0)"},
		{"white-space", "preserve nowrap", "pre", "pre"},
		{"white-space", "nowrap preserve-breaks", "preserve-breaks nowrap", "preserve-breaks nowrap"},
		{"text-wrap", "balance nowrap", "nowrap balance", "nowrap balance"},
		{"text-box", "trim-both cap alphabetic", "cap alphabetic", "cap alphabetic"},
		{"text-justify", "distribute", "inter-character", "inter-character"},
		{"hyphenate-limit-chars", "5 auto", "5 auto", "5"},
		{"letter-spacing", "10%", "10%", "10%"},
		{"text-align", "match-parent", "", "start"},
		{"text-decoration-inset", "2px 2px", "2px", "2px"},
		{"text-decoration-inset", "1px auto", "", "0px"},
		{"text-size-adjust", "none", "none", "100%"},
		{"text-combine-upright", "digits", "", "none"},
		{"initial-letter", "raise 2", "2 raise", "2 raise"},
	} {
		want := "|" + c[3]
		if c[2] != "" {
			want = c[0] + ": " + c[2] + ";" + want
		}
		got := eval(t, z, `(()=>{d.style.cssText="";d.style.setProperty("`+c[0]+`","`+c[1]+`");return d.style.cssText+"|"+getComputedStyle(d).getPropertyValue("`+c[0]+`")})()`)
		if got != want {
			t.Errorf("%s: %s: %s, want %s", c[0], c[1], got, want)
		}
	}
}

// Hanging and each-line indents, and where a justified line's room goes.
func TestIndentAndJustify(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/20px monospace}div{width:200px}i{display:inline-block;width:20px;height:10px}b{display:inline-block;width:100px;height:10px}</style>
<div class=v style="text-indent:20px hanging"><b></b> <b></b><br><b></b> <b></b></div>
<div class=v style="text-indent:20px each-line"><b></b> <b></b><br><b></b> <b></b></div>
<div class=v style="text-indent:20px hanging each-line"><b></b> <b></b><br><b></b> <b></b></div>`), "https://e.com/")
	if got, want := eval(t, z, `[...document.querySelectorAll(".v")].map(v=>[...v.querySelectorAll("b")].map(b=>b.getBoundingClientRect().x).join()).join(" ")`), "0,20,20,20 20,0,20,0 0,20,0,20"; got != want {
		t.Errorf("indents: %s, want %s", got, want)
	}
	needsFont(t, "Noto Sans CJK JP")
	z = scripted(t, onePage(`<!doctype html><style>body{margin:0;font:20px/30px 'Noto Sans CJK JP'}div{width:110px;text-align:justify}</style>
<div class=v>漢字漢字漢字</div><div class=v style="text-justify:none">漢字漢字漢字</div><div class=v style="text-justify:inter-word">漢字漢字漢字</div><div class=v style="text-justify:inter-character">漢字漢字漢字</div>`), "https://e.com/")
	got := eval(t, z, `[...document.querySelectorAll(".v")].map(v=>{const o=[];for(let i=0;i<5;i++){const r=document.createRange();r.setStart(v.firstChild,i);r.setEnd(v.firstChild,i+1);o.push(r.getBoundingClientRect().x)}return o.join()}).join(" ")`)
	if want := "0,22.5,45,67.5,90 0,20,40,60,80 0,20,40,60,80 0,22.5,45,67.5,90"; strings.TrimSpace(got) != want {
		t.Errorf("justified: %s, want %s", got, want)
	}
}

// Combined digits take an em of a vertical line, however many there are.
func TestTextCombine(t *testing.T) {
	needsFont(t, "Noto Sans CJK JP")
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0}div{writing-mode:vertical-rl;font:24px/36px 'Noto Sans CJK JP'}span{text-combine-upright:all}</style><div>平<span>31</span>年<span>4</span>月<span> 2026 </span>日</div>`), "https://e.com/")
	if got, want := eval(t, z, `[...document.querySelectorAll("span")].map(s=>{const r=s.getBoundingClientRect();return r.y+"+"+r.height}).join()`), "24+24,72+24,120+24"; got != want {
		t.Errorf("spans at %s, want %s", got, want)
	}
}
