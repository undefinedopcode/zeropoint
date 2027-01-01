package web

import (
	"strings"
	"testing"
)

// Grids' tracks, as Chrome 159 sizes them, and what their styles read back
// as.
func TestGridTracks(t *testing.T) {
	bars := func(ws ...string) string {
		var b strings.Builder
		for i, w := range ws {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(`<i style="width:` + w + `px"></i>`)
		}
		return b.String()
	}
	item := func(at, more, in string) string {
		return `<div style="grid-column:` + at + `;` + more + `">` + in + `</div>`
	}
	for _, c := range []struct{ style, in, want string }{
		// fit-content()'s limit holds for items across several tracks too
		{"width:max-content;grid-template-columns:fit-content(50px) fit-content(50px)", item("1/span 2", "", bars("10", "30", "60", "40")), "50px 50px"},
		{"width:300px;grid-template-columns:20px fit-content(30px)", item("1/span 1", "", bars("10", "20", "60", "40")) + item("1/span 2", "padding-left:7px", bars("10", "10", "60", "20")), "20px 47px"},
		// what's wider than the tracks goes to one sized by its content
		{"width:60px;grid-template-columns:minmax(30px,min-content) max-content auto", item("1/span 3", "", bars("40", "30", "40", "10")) + item("2/span 2", "", bars("30")) + item("1/span 3", "", bars("30", "20", "60")), "30px 75px 15px"},
		{"width:min-content;grid-template-columns:fit-content(20px) fit-content(50px)", item("1/span 2", "margin:0 5px", bars("20", "20", "60")), "35px 35px"},
		// an item's least is no more than a fixed track has room for
		{"width:200px;justify-content:start;grid-template-columns:minmax(auto,30px)", item("1", "margin:0 5px", bars("40", "10", "30")), "30px"},
		{"width:min-content;grid-template-columns:2fr minmax(min-content,1fr)", item("2", "padding-left:7px", bars("10", "60")) + item("1/span 2", "", bars("60")), "0px 67px"},
		{"grid-template-columns:repeat(calc(1 + 1),10px) [a]", "", "10px 10px [a]"},
		{"grid-template-columns:subgrid [a]", "", "none"},
		{"width:100px;justify-content:start;grid-template-columns:5px [a]", `<div style="grid-column:auto/1;width:10px"></div>`, "10px 5px [a]"},
	} {
		z := scripted(t, onePage(`<style>body{font-size:0}#g{display:grid}i{display:inline-block;height:5px}</style><div id=g style="`+c.style+`">`+c.in+`</div>`), "https://e.com/")
		if got := eval(t, z, `getComputedStyle(g).gridTemplateColumns`); got != c.want {
			t.Errorf("%s: %s, want %s", c.style, got, c.want)
		}
	}
	z := scripted(t, onePage(`<div style="display:grid;grid-template-columns:100px;width:500px"><p id=p style="margin:0;padding-left:50%"></p></div><div id=d></div>`), "https://e.com/")
	if got := eval(t, z, `getComputedStyle(p).paddingLeft`); got != "50px" {
		t.Errorf("padding of its area: %s", got)
	}
	for _, c := range [][3]string{
		{"grid-row-start", "2 i SPAN", "span 2 i"}, {"grid-row-start", "span 1 i", "span i"}, {"grid-column-end", "AuTo", "auto"}, {"grid-row-end", "z -4", "-4 z"},
		{"grid-auto-flow", "dense row", "dense"}, {"grid-auto-flow", "dense column", "column dense"}, {"grid-auto-flow", "row column", ""}, {"grid", "10px", ""},
		{"grid", "10px / 5px", "10px / 5px"}, {"grid-area", "auto / auto", "auto"},
	} {
		if got := eval(t, z, `d.style.cssText="";d.style.setProperty("`+c[0]+`","`+c[1]+`");d.style.getPropertyValue("`+c[0]+`")`); got != c[2] {
			t.Errorf("%s: %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
	// Tracks blend one by one; those that can't change halfway.
	for _, c := range [][4]string{
		{"1fr [a] 1fr", "2fr [b] auto", "0.4", "1.4fr [a] 1fr"}, {"1fr [a] 1fr", "2fr [b] auto", "0.6", "1.6fr [b] auto"},
		{"fit-content(10px)", "fit-content(20px)", "0.5", "fit-content(15px)"}, {"minmax(10px,1fr)", "minmax(20px,auto)", "0.4", "minmax(14px, 1fr)"},
		{"1fr repeat(2,2fr auto)", "2fr repeat(2,3fr 30px)", "0.4", "1.4fr repeat(2, 2.4fr auto)"}, {"10px", "10px 20px", "0.4", "10px"},
	} {
		got := eval(t, z, `var a=d.animate([{gridTemplateRows:"`+c[0]+`"},{gridTemplateRows:"`+c[1]+`"}],{duration:1000});a.pause();a.currentTime=1000*`+c[2]+`;var v=getComputedStyle(d).gridTemplateRows;a.cancel();v`)
		if got != c[3] {
			t.Errorf("%s to %s at %s: %s, want %s", c[0], c[1], c[2], got, c[3])
		}
	}
}

// Items of a grid aligned by their baselines across it, and a vertical
// grid's: as wide as its tracks, its rows side by side.
func TestGridBaselinesAcross(t *testing.T) {
	const css = `<style>body{margin:0}.g{display:grid;position:relative;justify-content:start}.g>*{font:20px/20px monospace;height:20px}</style>`
	z := scripted(t, onePage(css+`<div class=g style="justify-items:baseline;grid-template-columns:auto">
<div id=a style="writing-mode:vertical-lr;padding-left:30px">x</div><div id=b style="width:10px"></div><div id=c style="writing-mode:vertical-rl">x</div></div>
<div class=g id=v style="writing-mode:vertical-rl;align-items:baseline;grid-template-columns:20px 20px"><div id=e style="width:20px;margin-right:30px"></div><div id=f style="width:20px"></div></div>`), "https://e.com/")
	if got := eval(t, z, `[a,b,c].map(x=>x.offsetLeft).join()`); got != "0,40,30" {
		t.Errorf("across: %s", got)
	}
	if got := eval(t, z, `[v.offsetWidth, e.offsetLeft, f.offsetLeft, f.offsetTop-e.offsetTop].join()`); got != "50,0,0,20" {
		t.Errorf("vertical: %s", got)
	}
	z = scripted(t, onePage(`<style>.g{display:grid;position:relative;width:20px;height:20px;grid-template:20px/20px}.g>*{width:10px;height:10px}</style>
<div class=g><p style="margin:0;writing-mode:vertical-rl;direction:rtl;align-self:self-start;justify-self:self-start"></p></div>
<div class=g style="align-items:self-end"><p style="margin:0;writing-mode:vertical-lr;direction:rtl;justify-self:self-end"></p></div>`), "https://e.com/")
	if got := eval(t, z, `[...document.querySelectorAll("p")].map(p=>p.offsetLeft+","+p.offsetTop).join(" ")`); got != "10,10 10,0" {
		t.Errorf("self-start: %s", got)
	}
}

// Positioned vertical text is as wide as its lines take in the height its
// insets leave.
func TestVerticalPositionedWidth(t *testing.T) {
	z := scripted(t, onePage(`<style>.c{position:relative;width:300px;height:100px}.g{display:grid;grid:100px/300px}.c>*{writing-mode:vertical-lr;position:absolute;top:15px;bottom:20px;font:16px/18px serif}</style>
<div class=c><p style="margin:0">Fourth item</p></div><div class="c g"><p style="margin:0">Fourth item</p></div><div class=c><p style="margin:0;bottom:auto;height:65px">Fourth item</p></div><div class=c><p style="margin:0;bottom:auto">Fourth item</p></div>`), "https://e.com/")
	if got := eval(t, z, `[...document.querySelectorAll("p")].map(p=>p.offsetWidth).join()`); got != "36,36,36,18" {
		t.Errorf("widths: %s", got)
	}
}
