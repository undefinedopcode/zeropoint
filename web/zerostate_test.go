package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

var testText = text.New(1024, nil)

// laidOut is a Zero showing src, laid out in an 800×600 view.
func laidOut(t *testing.T, src string) *Zero {
	t.Helper()
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{"file:///d/a.html": src})})
	z.Load("file:///d/a.html")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.layoutIn(testText, 800, 600)
	return z
}

func (z *Zero) relayout() { z.layoutIn(testText, 800, 600) }

// centre is the middle of an element's first box, in the view.
func centre(t *testing.T, z *Zero, id string) (float32, float32) {
	t.Helper()
	p, ok := z.page.Places()[z.cur.dom.ByID(id)]
	if !ok {
		t.Fatalf("%s isn't laid out", id)
	}
	return p.X + p.W/2, p.Y + p.H/2 - z.scrollY
}

func TestZeroHoverFocus(t *testing.T) {
	z := laidOut(t, `<!doctype html><style>
a:hover { color: red } p:hover { padding-left: 20px } a:focus-visible { background: yellow }
button:active { color: blue } .x { cursor: move }
</style><p id="p">para <a id="a" href="b.html">link</a> <span class="x" id="x">move</span></p>
<button id="b">B</button><a id="a2" href="c.html">two</a><input id="i" tabindex="-1">`)
	page := z.page
	x, y := centre(t, z, "a")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	a := z.cur.dom.ByID("a")
	if a.State&dom.Hover == 0 || z.cur.dom.ByID("p").State&dom.Hover == 0 {
		t.Fatal("hover chain")
	}
	if s := zupdate(z); s.Cursor != zp.CursorPointer {
		t.Errorf("cursor over a link: %v", s.Cursor)
	}
	// p:hover pads: laid out again. Then a move within the link changes
	// nothing.
	z.relayout()
	if z.page == page {
		t.Error("padding on hover didn't lay out again")
	}
	page = z.page
	if c := style.Of(a).Color.String(); c != "rgb(255, 0, 0)" {
		t.Errorf("a:hover colour %s", c)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x + 1, Y: y})
	z.relayout()
	if z.page != page {
		t.Error("moving within the link laid out again")
	}
	x, y = centre(t, z, "x")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	if s := zupdate(z); s.Cursor != zp.CursorMove {
		t.Errorf("cursor: move: %v", s.Cursor)
	}
	// :active while pressed, on the button.
	x, y = centre(t, z, "b")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.relayout()
	b := z.cur.dom.ByID("b")
	if b.State&dom.Active == 0 || style.Of(b).Color.String() != "rgb(0, 0, 255)" {
		t.Error("button:active")
	}
	if z.focusEl != b || b.State&dom.FocusVisible != 0 {
		t.Error("a click focuses the button, without the ring")
	}
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	if b.State&dom.Active != 0 {
		t.Error("released: still active")
	}
	// Tab: a, b, a2 (the input's tabindex is -1), then out.
	z.setFocus(nil, false)
	var order []string
	for range 4 {
		if !z.Key(zp.WebKey{Key: zp.KeyTab, Pressed: true}) {
			order = append(order, "out")
			break
		}
		order = append(order, z.focusEl.ID())
	}
	if got := strings.Join(order, " "); got != "a b a2 out" {
		t.Errorf("tab order %q", got)
	}
	z.Key(zp.WebKey{Key: zp.KeyTab, Pressed: true})
	z.relayout()
	if a.State&dom.FocusVisible == 0 || style.Of(a).Background.Color.String() != "rgb(255, 255, 0)" {
		t.Error("a:focus-visible from the keyboard")
	}
	// Enter follows the focused link.
	z.followFn = func(string) bool { return false }
	z.Key(zp.WebKey{Key: zp.KeyEnter, Pressed: true})
	found := false
	for _, e := range zupdate(z).Effects {
		found = found || e == (zp.WebOpenRequested{URL: "file:///d/b.html"})
	}
	if !found {
		t.Error("Enter on a focused link")
	}
}

func TestZeroSelectFindCopy(t *testing.T) {
	z := laidOut(t, `<!doctype html><body style="font:16px Arial">
<p id="p">The quick brown fox jumps</p><p id="q">over the lazy dog, the end</p><a id="a" href="x.html">a link</a>`)
	x, y := centre(t, z, "p")
	pl := z.page.Places()[z.cur.dom.ByID("p")]
	// A drag from the paragraph's start to past the end of the next one.
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: pl.X + 1, Y: y, Time: time.Now()})
	_, qy := centre(t, z, "q")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, Held: true, Button: zp.ButtonLeft, X: 790, Y: qy})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: 790, Y: qy})
	if got := z.SelectedText(); got != "The quick brown fox jumps\n\nover the lazy dog, the end" {
		t.Errorf("dragged: %q", got)
	}
	if !z.Key(zp.WebKey{Key: zp.Key('c'), Mods: zp.ModCtrl, Pressed: true}) {
		t.Fatal("Ctrl+C with a selection")
	}
	var copied string
	for _, e := range zupdate(z).Effects {
		if c, ok := e.(zp.WebCopied); ok {
			copied = c.Text
		}
	}
	if !strings.HasPrefix(copied, "The quick") {
		t.Errorf("copied %q", copied)
	}
	// A double click selects a word.
	now := time.Now()
	for i := range 2 {
		z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y, Time: now.Add(time.Duration(i) * 100 * time.Millisecond)})
		z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	}
	if got := z.SelectedText(); strings.Contains(got, " ") || got == "" {
		t.Errorf("double click: %q", got)
	}
	// Find.
	if n := z.Find("THE"); n != 3 {
		t.Errorf("find: %d", n)
	}
	if c, n := z.FindNext(false); c != 1 || n != 3 {
		t.Errorf("next: %d of %d", c, n)
	}
	if c, _ := z.FindNext(true); c != 0 {
		t.Errorf("back: %d", c)
	}
	z.Find("")
	if len(z.page.Marks) != 0 {
		t.Error("an empty find leaves marks")
	}
	// The find bar: Ctrl+F opens it, its field takes the focus, typing
	// finds, Escape closes it and clears the marks.
	z.Key(zp.WebKey{Key: zp.Key('f'), Mods: zp.ModCtrl, Pressed: true})
	field := z.menuPrefix() + findField
	if s := zupdate(z); s.FocusControl != field {
		t.Fatalf("Ctrl+F: focus to %q", s.FocusControl)
	}
	ctls, _ := z.Controls(&zp.LightTheme)
	if len(ctls) != 1 || ctls[0].Y != z.scrollY+8 {
		t.Fatalf("find bar: %+v", ctls)
	}
	z.ControlEvent(zp.TextChanged{ID: field, Text: "lazy"})
	if len(z.page.Marks) != 1 {
		t.Errorf("typed in the find bar: %d marks", len(z.page.Marks))
	}
	if !z.ControlKey(field, zp.WebKey{Key: zp.KeyEscape, Pressed: true}) || z.finding || len(z.page.Marks) != 0 {
		t.Error("Escape in the find bar")
	}
	if ctls, _ := z.Controls(&zp.LightTheme); len(ctls) != 0 {
		t.Error("closed find bar still there")
	}
	// The menu: on a link, Copy Link copies its address.
	ax, ay := centre(t, z, "a")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: ax, Y: ay})
	menu := z.ContextMenu(&zp.LightTheme)
	if menu == nil || z.menuLink != "file:///d/x.html" {
		t.Fatalf("menu on a link: %q", z.menuLink)
	}
	zupdate(z)
	z.ControlEvent(zp.Click{ID: z.menuPrefix() + menuCopyLink})
	copied = ""
	for _, e := range zupdate(z).Effects {
		if c, ok := e.(zp.WebCopied); ok {
			copied = c.Text
		}
	}
	if copied != "file:///d/x.html" {
		t.Errorf("Copy Link: %q", copied)
	}
}

func TestZeroLabelsAndButtons(t *testing.T) {
	z := laidOut(t, `<!doctype html><form action="go"><label id="l" for="c">Tick</label>
<input type="checkbox" id="c" name="c"><label id="l2">Pick <input type="radio" name="r" value="v"></label>
<input name="q" value="x"><button id="b">Send</button></form>`)
	fm := z.form
	x, y := centre(t, z, "l")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	if !fm.value(field(fm, "c")).checked {
		t.Error("clicking a label for a check box")
	}
	x, y = centre(t, z, "l2")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x - 10, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x - 10, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x - 10, Y: y})
	if !fm.value(field(fm, "r")).checked {
		t.Error("clicking a label round a radio button")
	}
	// The <button> submits.
	z.followFn = func(string) bool { return false }
	x, y = centre(t, z, "b")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	z.mu.Lock()
	e, _ := z.hist.Current()
	z.mu.Unlock()
	if e.URL != "file:///d/go?c=on&r=v&q=x" {
		t.Errorf("submitted to %q", e.URL)
	}
}
