package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// What's being read stays where it is when what's above it grows, as
// Chrome's scroll anchoring has it.
func TestScrollAnchoring(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body{margin:0}div{height:300px}#s{height:200px;overflow:auto}</style>
<div id=a></div><div id=s><div id=p></div><div id=q></div><div></div></div><div id=b></div><div></div><div></div><div></div><div></div><div></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`scrollTo(0,0);a.style.height="400px";scrollY`, "0"}, // (at the start: nothing to keep)
		{`a.style.height="300px";scrollTo(0,600);a.style.height="450px";scrollY`, "750"},
		{`a.style.height="300px";scrollY`, "600"},
		{`document.documentElement.style.overflowAnchor="none";a.style.height="350px";scrollY`, "600"},
		{`document.documentElement.style.overflowAnchor="";a.style.height="300px";scrollTo(0,0);s.scrollTop=350;p.style.height="340px";s.scrollTop`, "390"},
		{`s.style.overflowAnchor="none";p.style.height="300px";s.scrollTop`, "390"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}

// A script's selection in an editor focuses it.
func TestSelectionFocusesEditor(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><p id=p>out</p><div id=d contenteditable>text</div>`), "https://e.com/")
	if got := eval(t, z, `getSelection().collapse(p.firstChild,1);var x=document.activeElement.tagName;getSelection().collapse(d.firstChild,2);x+" "+document.activeElement.id`); got != "BODY d" {
		t.Error(got)
	}
}

// Quirks mode takes lengths without units and colours without #, for the
// properties that had them.
func TestQuirkValues(t *testing.T) {
	src := `<style>#a{width:50;color:123456;border-radius:5}</style><div id=a></div><div id=b style="height:20;margin:1 2;background-color:abc"></div>`
	js := `[getComputedStyle(a).width!="50px",getComputedStyle(a).color,b.style.cssText,(b.style.left="7",b.style.left),(b.style.gap="7",b.style.gap),(b.style.color="123",b.style.color),CSS.supports("width","5")].join("|")`
	for _, c := range [][2]string{
		{"", "false|rgb(18, 52, 86)|height: 20px; margin: 1px 2px; background-color: rgb(170, 187, 204);|7px||rgb(17, 34, 51)|false"},
		{"<!DOCTYPE html>", "true|rgb(0, 0, 0)|||||false"},
	} {
		z := scripted(t, onePage(c[0]+src), "https://e.com/")
		if got := eval(t, z, js); got != c[1] {
			t.Errorf("%q: %s\nwant %s", c[0], got, c[1])
		}
	}
}

// Values said wrongly are refused, as pages ask to find what's there.
func TestStrictValues(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><div id=d></div>`), "https://e.com/")
	for _, c := range [][3]string{
		{"grid-template-columns", "masonry", ""}, {"grid-template-columns", "1fr 2", ""}, {"grid-template-columns", "repeat(auto-fill,1fr)", ""},
		{"grid-template-columns", "[a] repeat(auto-fill,minmax(5px,1fr)) 5px", "[a] repeat(auto-fill, minmax(5px, 1fr)) 5px"},
		{"grid-template-columns", "subgrid [a] repeat(2,[b])", "subgrid [a] repeat(2, [b])"},
		{"translate", "red", ""}, {"translate", "5", ""}, {"translate", "1px 0 0", "1px"}, {"rotate", "0", ""}, {"rotate", "5deg z", "5deg"},
		{"outline", "red solid 5px", "5px solid red"}, {"outline", "solid solid", ""}, {"background", "red red", ""}, {"columns", "0", "0px"},
	} {
		if got := eval(t, z, `d.style.cssText="";d.style.setProperty("`+c[0]+`","`+c[1]+`");d.style.getPropertyValue("`+c[0]+`")`); got != c[2] {
			t.Errorf("%s: %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// Tables in quirks mode have the body's colour, whatever they're in; a
// line isn't made taller by padding above and below; nowrap keeps a cell's
// width.
func TestQuirkTables(t *testing.T) {
	src := `<style>@supports (width:5){#s{width:5}}</style><body text=green><font color=red><table id=t style="width:8px"><tr><td id=c nowrap width=30></table></font><div id=l style="font:10px/normal Arial"><span style="font-size:40px;padding:1px 0"><b style="font-size:10px">x</b></span></div><div id=s></div>`
	js := `[getComputedStyle(t).color,(document.body.style.color="blue",getComputedStyle(t).color),c.offsetWidth>30,l.offsetHeight<20,s.offsetWidth].join("|")`
	for _, c := range [][2]string{
		{"", "rgb(0, 128, 0)|rgb(0, 0, 255)|true|true|5"},
		{"<!DOCTYPE html>", "rgb(255, 0, 0)|rgb(255, 0, 0)|false|false|784"},
	} {
		z := scripted(t, onePage(c[0]+src), "https://e.com/")
		if got := eval(t, z, js); got != c[1] {
			t.Errorf("%q: %s\nwant %s", c[0], got, c[1])
		}
	}
}

// Pages hear of a selection beginning, and may refuse it, as Chrome has it
// (at the text that's pressed on, where the caret is, or what's selected
// whole).
func TestSelectStart(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>body{margin:0;font:16px/20px monospace}div,input{display:block;height:20px;margin:0;border:0;padding:0}</style><div id=t>one two three</div><div id=u style="user-select:none">one two three</div><div id=e contenteditable>one two three</div>
<script>var L=[],stop=0;document.addEventListener("selectstart",function(v){var n=v.target;L.push(n.nodeType==3?"#"+n.parentNode.id:n.id||n.nodeName);if(stop)v.preventDefault()});function took(){var s=getSelection(),r=L.join()+" "+s;L=[];return r}</script>`), "https://e.com/")
	now := time.Now()
	at := func(a zp.WebPointerAction, x, y float32) {
		now = now.Add(time.Second)
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x, Y: y, Held: a == zp.WebMove, Time: now})
	}
	drag := func(y float32) string {
		at(zp.WebPress, 2, y)
		at(zp.WebMove, 60, y)
		at(zp.WebRelease, 60, y)
		return eval(t, z, "took()")
	}
	for _, c := range []struct{ got, want string }{
		{drag(30), " "},
		{drag(10), "#t one tw"},
		{drag(50), "#e one tw"},
		{eval(t, z, `getSelection().collapse(e.firstChild,2);took()`), " "},
		{eval(t, z, `document.execCommand("selectAll");took().split(" ")[0]`), "e"},
		{eval(t, z, `getSelection().removeAllRanges();stop=1;took()`), " "},
		{drag(10), "#t "},
	} {
		if !strings.HasPrefix(c.got, c.want) || c.want == " " && c.got != " " || strings.HasSuffix(c.want, " ") && c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// A grid's rows are said with its areas, each the size after it, and read
// back as they're written.
func TestGridTemplateShorthand(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><div id=d></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`"a" "b" 100px`, `auto 100px|"a" "b"|"a" "b" 100px`},
		{`[x] ".a..." [y] [z] "b c d" 1fr [w] / auto 1fr`, `[x] auto [y z] 1fr [w]|". a ." "b c d"|[x] ". a ." [y z] "b c d" 1fr [w] / auto 1fr`},
		{`"a" "b c"`, `||`}, {`"a b" "b a"`, `||`}, {`"a" / repeat(2, 1px)`, `||`}, {`none / 5px`, `none|none|none / 5px`},
	} {
		if got := eval(t, z, "d.style.cssText='';d.style.gridTemplate=`"+c[0]+"`;[d.style.gridTemplateRows,d.style.gridTemplateAreas,d.style.gridTemplate].join('|')"); got != c[1] {
			t.Errorf("%s: %s\nwant %s", c[0], got, c[1])
		}
	}
}
