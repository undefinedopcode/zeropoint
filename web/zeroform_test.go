package web

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func formDoc(t *testing.T, src string) (*Zero, *zform) {
	t.Helper()
	z := NewZero(ZeroOptions{})
	u, _ := url.Parse("https://e.com/dir/page.html")
	d, err := z.parse(context.Background(), strings.NewReader(src), u, "text/html", "", 800, 600, false)
	if err != nil {
		t.Fatal(err)
	}
	z.cur = d
	z.form = parseForm(d)
	return z, z.form
}

func field(fm *zform, name string) *zfield {
	for _, f := range fm.fields {
		if f.name == name {
			return f
		}
	}
	return nil
}

const testForm = `<form id="f" action="search?old=1#frag">
<input name="q" value="go lang">
<input type="password" name="pw" value="s3">
<input type="checkbox" name="c1" checked><input type="checkbox" name="c2" value="yes">
<input type="radio" name="r" value="a" checked><input type="radio" name="r" value="b">
<select name="s"><option>One<option selected value="2">Two</select>
<select name="m" multiple><option selected>A<option>B<option selected>C</select>
<textarea name="t">
line one
line two</textarea>
<input type="hidden" name="h" value="hid">
<input type="range" name="rg" min="0" max="10">
<input name="dis" value="x" disabled>
<input type="submit" name="go" value="Go"><input type="submit" name="alt" value="Alt" formmethod="post">
<input type="reset">
</form><input name="outside" form="f" value="o"><input name="stray" value="no">`

func TestFormGet(t *testing.T) {
	_, fm := formDoc(t, testForm)
	u, post, ok := fm.submission(field(fm, "q"), nil)
	if !ok || post != nil {
		t.Fatalf("submission: %v %v", ok, post)
	}
	want := "q=go+lang&pw=s3&c1=on&r=a&s=2&m=A&m=C&t=line+one%0D%0Aline+two&h=hid&rg=5&go=Go&outside=o"
	if u.String() != "https://e.com/dir/search?"+want+"#frag" {
		t.Errorf("GET:\n got %s\nwant https://e.com/dir/search?%s#frag", u, want)
	}
	// Changed values; Enter's default button is the first.
	v := fm.value(field(fm, "q"))
	v.text = "a&b"
	field(fm, "c2").n.SetChecked(true)
	fm.fields[5].n.SetChecked(true) // radio b
	dom.PickOption(field(fm, "s").n, options(field(fm, "s").n)[0])
	u, _, _ = fm.submission(field(fm, "q"), nil)
	q := u.Query()
	if q.Get("q") != "a&b" || q.Get("c2") != "yes" || q.Get("r") != "b" || q.Get("s") != "One" {
		t.Errorf("changed values: %s", u.RawQuery)
	}
	fm.reset(field(fm, "q").form)
	if fm.value(field(fm, "q")).text != "go lang" {
		t.Error("reset")
	}
}

func TestFormPost(t *testing.T) {
	_, fm := formDoc(t, testForm)
	alt := field(fm, "alt")
	u, post, ok := fm.submission(field(fm, "q"), alt)
	if !ok || post == nil {
		t.Fatal("formmethod=post didn't post")
	}
	if u.RawQuery != "old=1" || u.Fragment != "frag" {
		t.Errorf("POST URL %s", u)
	}
	if post.ctype != "application/x-www-form-urlencoded" || !strings.Contains(string(post.body), "alt=Alt") ||
		strings.Contains(string(post.body), "go=Go") {
		t.Errorf("POST %s: %s", post.ctype, post.body)
	}
	_, fm = formDoc(t, `<form method=post enctype="multipart/form-data" action="/up"><input name="a" value="1"><textarea name="b">x
y</textarea></form>`)
	_, post, _ = fm.submission(field(fm, "a"), nil)
	_, params, err := mime.ParseMediaType(post.ctype)
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(strings.NewReader(string(post.body)), params["boundary"])
	got := map[string]string{}
	for {
		p, err := r.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p)
		got[p.FormName()] = string(b)
	}
	if got["a"] != "1" || got["b"] != "x\r\ny" {
		t.Errorf("multipart: %v", got)
	}
	_, fm = formDoc(t, `<form method=post enctype="text/plain"><input name="a" value="1 2"></form>`)
	_, post, _ = fm.submission(field(fm, "a"), nil)
	if string(post.body) != "a=1 2\r\n" || post.ctype != "text/plain" {
		t.Errorf("text/plain: %q", post.body)
	}
	// javascript: actions are scripts to run: nothing's sent.
	_, fm = formDoc(t, `<form action="javascript:void(0)"><input name="a"></form>`)
	if u, post, _ := fm.submission(field(fm, "a"), nil); u == nil || u.String() != "javascript:" || post != nil {
		t.Errorf("javascript: action submitted: %v %v", u, post)
	}
}

func TestFormEvents(t *testing.T) {
	z, fm := formDoc(t, testForm)
	ev := func(e zp.Event) { z.ControlEvent(e) }
	c2, s, m, pw := field(fm, "c2"), field(fm, "s"), field(fm, "m"), field(fm, "pw")
	gen := fm.gen
	ev(zp.Toggled{ID: c2.id, On: true})
	ev(zp.Selected{ID: s.id, Value: "0"})
	ev(zp.Selected{ID: m.id, Value: "1"})
	ev(zp.Selected{ID: m.id, Value: "0"})
	ev(zp.TextChanged{ID: pw.id, Text: "new"})
	ev(zp.Selected{ID: fm.fields[5].id, Value: "on"})
	if fm.gen == gen {
		t.Error("changes don't rebuild the controls")
	}
	ev(zp.TextChanged{ID: field(fm, "dis").id, Text: "typed"}) // disabled
	u, _, _ := fm.submission(c2, nil)
	q := u.Query()
	if q.Get("c2") != "yes" || q.Get("s") != "One" || strings.Join(q["m"], ",") != "B,C" || q.Get("pw") != "new" ||
		q.Get("r") != "b" || q.Has("dis") {
		t.Errorf("after events: %s", u.RawQuery)
	}
	// Disabled fields aren't sent, and the stray one outside isn't either.
	if q.Has("stray") {
		t.Error("a field outside the form was sent")
	}
}

// A checkbox with appearance: none is the page's to draw (a CSS toggle
// switch: its track, its ::before knob, both by :checked); a click on it,
// on its label, or Space on it ticks the field, and :checked follows the
// field (not the checked attribute). A plain checkbox is the toolkit's.
func TestFormToggleSwitch(t *testing.T) {
	z := laidOut(t, `<!doctype html><style>
.toggle input { appearance: none; position: relative; width: 40px; height: 24px; background: rgb(196, 196, 196) }
.toggle input::before { content: ""; position: absolute; top: 2px; left: 2px; width: 20px; height: 20px; background: white }
.toggle input:checked { background: rgb(47, 125, 50) }
.toggle input:checked::before { left: 18px }
.toggle input:focus-visible { outline: 2px solid blue }
#plain:checked { color: red }
</style><form action="/f"><label class="toggle" id="l"><input type="checkbox" id="t" name="sub" value="yes"> Subscribe</label>
<input type="checkbox" id="plain" name="p" checked></form>`)
	tg, plain := z.cur.dom.ByID("t"), z.cur.dom.ByID("plain")
	if _, ok := z.page.Controls[tg]; ok {
		t.Error("the toggle has the toolkit's control")
	}
	if z.page.Controls[plain] != layout.ControlBox {
		t.Error("a plain checkbox isn't the toolkit's control")
	}
	track := func() string { return style.Of(tg).Background.Color.String() }
	knob := func() float32 {
		b := z.page.BoxOf(tg)
		for _, c := range b.Children {
			if c.Pseudo == "before" {
				return c.X - b.X
			}
		}
		t.Fatal("no ::before box")
		return 0
	}
	sub := func() string {
		u, _, _ := z.form.submission(z.form.byNode[tg], nil)
		return u.RawQuery
	}
	check := func(when string, on bool) {
		t.Helper()
		z.relayout()
		wantTrack, wantKnob, wantQ := "rgb(196, 196, 196)", float32(2), "p=on"
		if on {
			wantTrack, wantKnob, wantQ = "rgb(47, 125, 50)", 18, "sub=yes&p=on"
		}
		if got := track(); got != wantTrack {
			t.Errorf("%s: track %s, want %s", when, got, wantTrack)
		}
		if got := knob(); got != wantKnob {
			t.Errorf("%s: knob at %v, want %v", when, got, wantKnob)
		}
		if got := sub(); got != wantQ {
			t.Errorf("%s: submits %q, want %q", when, got, wantQ)
		}
	}
	check("at first", false)
	click := func(x, y float32) {
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
		z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
		z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	}
	x, y := centre(t, z, "t")
	click(x, y)
	check("clicked", true)
	lp := z.page.Places()[z.cur.dom.ByID("l")]
	click(lp.X+lp.W-5, y+4) // the label's text (its centre is under the switch's)
	check("its label clicked", false)
	z.setFocus(tg, true)
	z.Key(zp.WebKey{Key: zp.Key(' '), Pressed: true})
	z.Key(zp.WebKey{Key: zp.Key(' ')})
	check("Space", true)
	if tg.State&dom.FocusVisible == 0 || style.Of(tg).Outline.Width != 2 {
		t.Error("no :focus-visible from the keyboard")
	}
	// The plain checkbox, unticked by its control, isn't :checked though
	// it has the attribute.
	plain.SetChecked(false)
	z.relayout()
	if style.Of(plain).Color.String() == "rgb(255, 0, 0)" {
		t.Error("an unticked checkbox with the checked attribute matches :checked")
	}
}

// A checkbox the page hides (clipped to nothing beside a label drawn as a
// switch; opacity 0 over a button that opens a menu by :checked ~) has no
// control of its own showing: clicking the label, or where the hidden box
// is, ticks it, and what :checked styles follows.
func TestFormHiddenCheckbox(t *testing.T) {
	z := laidOut(t, `<!doctype html><style>
.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0, 0, 0, 0); margin: -1px }
#menu { position: relative; width: 32px; height: 32px }
#menu input { opacity: 0; position: absolute; inset: 0; width: 32px; height: 32px; margin: 0 }
#menu .content { display: none }
#menu input:checked ~ .content { display: block }
</style><div><input type="checkbox" class="sr" id="s"><label for="s" id="l">Search only here</label></div>
<div id="menu"><input type="checkbox" id="m"><span>☰</span><div class="content" id="c">items</div></div>`)
	s, m := z.cur.dom.ByID("s"), z.cur.dom.ByID("m")
	for _, n := range []*dom.Node{s, m} {
		if _, ok := z.page.Controls[n]; ok {
			t.Errorf("hidden %s has a control", n.Attr("id"))
		}
	}
	click := func(x, y float32) {
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
		z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
		z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
		z.relayout()
	}
	click(centre(t, z, "l"))
	if !s.IsChecked() {
		t.Error("its label didn't tick the clipped checkbox")
	}
	click(centre(t, z, "m"))
	if _, ok := z.page.Places()[z.cur.dom.ByID("c")]; !ok {
		t.Error("clicking the transparent checkbox didn't open its menu")
	}
	click(centre(t, z, "m"))
	if _, ok := z.page.Places()[z.cur.dom.ByID("c")]; ok {
		t.Error("clicking it again didn't close its menu")
	}
}

// A layout a script asks for (reading a box), between frames, leaves the
// page's controls where they were painted till it's painted: left out,
// the toolkit dropped the one typed into, and its focus (the next key
// went nowhere).
func TestControlsKeptOverScriptLayout(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><textarea id=q name=q style="display:block;width:200px;height:20px;border:0"></textarea><p id=m>m</p><script>
window.measure = function () {
  document.getElementById("m").appendChild(document.createElement("i"));
  return document.getElementById("m").getBoundingClientRect().width;
};
</script>`), "https://e.com/")
	z.relayout()
	q := z.cur.dom.ByID("q")
	painted := layout.Placed{X: 0, Y: 0, W: 200, H: 20, CX: 0, CY: 0, CW: 200, CH: 20, Clip: [4]float32{0, 0, 800, 600}}
	z.page.Placed = map[*dom.Node]layout.Placed{q: painted} // (tests have no painter)
	if ctls, _ := z.Controls(&zp.LightTheme); len(ctls) != 1 {
		t.Fatalf("%d controls", len(ctls))
	}
	pg := z.page
	eval(t, z, `measure()`)
	if z.page == pg {
		t.Fatal("no layout for the script")
	}
	ctls, _ := z.Controls(&zp.LightTheme)
	if len(ctls) != 1 || ctls[0].W != 200 {
		t.Errorf("controls after a script's layout, before a paint: %+v", ctls)
	}
}
