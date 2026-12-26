package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// A select the page draws (appearance: base-select): its picker opens,
// chooses and closes by the mouse and by keys.
func TestSelectPicker(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>select, ::picker(select) { appearance: base-select }
option { height: 30px }</style>
<p id=out>x</p><select id=s><option id=a>one</option><option id=b disabled>two</option><option id=c>three</option></select>
<script>var log = []; for (const k of ["input", "change"]) s.addEventListener(k, () => log.push(k + ":" + s.value));
function mid(e) { var r = e.getBoundingClientRect(); return (r.x + r.width / 2) + "," + (r.y + r.height / 2) }
function st() { return s.matches(":open") + " " + s.value + " " + document.activeElement.id + " " + log.splice(0).join() }</script>`), "https://e.com/")
	is := func(what, want string) {
		t.Helper()
		if got := eval(t, z, `st()`); got != want {
			t.Errorf("%s: %s, not %s", what, got, want)
		}
	}
	click := func(id string) {
		t.Helper()
		var x, y float32
		if _, err := fmt.Sscanf(eval(t, z, `mid(`+id+`)`), "%f,%f", &x, &y); err != nil {
			t.Fatal(id, err)
		}
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
		z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
		z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	}
	key := func(k zp.Key, text string) {
		z.Key(zp.WebKey{Key: k, Text: text, Pressed: true})
		z.Key(zp.WebKey{Key: k})
	}
	is("at first", "false one  ")
	click("s")
	is("clicked", "true one a ")
	if got := eval(t, z, `var r = s.getBoundingClientRect(), o = a.getBoundingClientRect(); (o.top >= r.bottom) + " " + o.height`); got != "true 30" {
		t.Errorf("the first option: %s", got)
	}
	click("s")
	is("again", "false one s ")
	click("s")
	click("b")
	is("a disabled one", "true one a ")
	click("c")
	is("the third", "false three s input:three,change:three")
	click("s")
	click("out")
	is("outside", "false three  ")
	eval(t, z, `s.focus()`)
	key(zp.KeyDown, "")
	is("down", "true three c ")
	key(zp.KeyUp, "")
	is("up", "true three a ")
	key(zp.KeyEnter, "")
	is("enter", "false one s input:one,change:one")
	key(zp.Key(' '), " ")
	key(zp.Key('t'), "t")
	is("typed", "true one c ")
	key(zp.KeyEscape, "")
	is("escape", "false one s ")
}

// The same on a page that runs no scripts, with more options than the
// picker shows.
func TestSelectPickerPlain(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`<!doctype html><style>select, ::picker(select) { appearance: base-select } option { height: 30px }</style><select><button><b>x</b></button>`)
	for i := range 100 {
		fmt.Fprintf(&sb, "<option%s>o%d", map[bool]string{true: " selected"}[i == 50], i)
	}
	z := NewZero(ZeroOptions{Fetcher: onePage(sb.String())})
	defer z.Close()
	z.Load("https://e.com/")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 5*time.Second)
	sel := z.cur.dom.Root.Find(func(n *dom.Node) bool { return n.Is(atom.Select) })
	p, _ := z.page.PlaceOf(sel)
	press := func(x, y float32) {
		for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
			z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x, Y: y})
		}
		z.Settle(testText, 800, 600, 5*time.Second)
	}
	press(p.X+p.W/2, p.Y+p.H/2)
	o, ok := z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h).Rect(dom.SelectedOption(sel))
	if !ok || o[1] < p.Y+p.H || o[1]+o[3] > 600 {
		t.Fatalf("the selected option is at %v, %v; the select at %v", o, ok, p)
	}
	press(o[0]+5, o[1]+o[3]+5)
	if v := optionLabel(dom.SelectedOption(sel)); v != "o51" || sel.State&dom.PickerOpen != 0 {
		t.Errorf("chose %s", v)
	}
}

// What came of the picker that's not only a select's: as Chrome has it.
func TestSelectPickerFinds(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>option:disabled { color: gray } @keyframes f { to { opacity: 0 } } #i { animation: f 100s }
#w { width: 500px } #m { width: 100px; margin: auto }
#b { position: absolute; left: 300px; top: 300px; width: 100px; height: 40px; anchor-name: --a }
#p { position: fixed; position-anchor: --a; position-area: bottom span-right; top: anchor(top); width: 60px; height: 20px }</style>
<div id=w><div id=m><i id=i>x</i></div></div><div id=b></div><div id=p></div>
<select><optgroup id=g><option id=o>x</optgroup></select>`), "https://e.com/")
	for _, c := range [][2]string{
		{`var c = getComputedStyle(o).color; g.disabled = true; c + getComputedStyle(o).color`, "rgb(0, 0, 0)rgb(128, 128, 128)"},
		{`o.checkVisibility()`, "false"},
		{`getComputedStyle(m).margin`, "0px 200px"},
		{`p.getBoundingClientRect().top + " " + getComputedStyle(p).top`, "300 -40px"},
		{`var n = () => i.getAnimations().length; var a = i.getAnimations()[0], s = [n()]; w.style.display = "none"; s.push(n(), a.playState);
			w.style.display = ""; s.push(n(), i.getAnimations()[0] === a); s.join()`, "1,0,idle,1,false"},
		{`m.style.userSelect = "none"; getComputedStyle(i).userSelect`, "none"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
}
