package zeropoint

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// fakeWeb records what a WebView passes it.
type fakeWeb struct {
	wake     func()
	w, h     float32
	painted  int
	pointers []WebPointer
	wheel    float32
	keys     []WebKey
	focused  bool
	effects  []WebEffect
	cursor   Cursor
	useKeys  bool
}

func (f *fakeWeb) Notify(wake func())         { f.wake = wake }
func (f *fakeWeb) Resize(w, h, scale float32) { f.w, f.h = w, h }
func (f *fakeWeb) Paint(p *Painter) {
	f.painted++
	w, h := p.Size()
	p.Rect(0, 0, w, h, RGB(255, 255, 255))
}
func (f *fakeWeb) Update(s *WebState) {
	s.Title, s.Cursor = "Fake", f.cursor
	s.Effects = append(s.Effects, f.effects...)
	f.effects = nil
}
func (f *fakeWeb) Pointer(e WebPointer) { f.pointers = append(f.pointers, e) }
func (f *fakeWeb) Wheel(dx, dy float32, mods Mods) bool {
	f.wheel += dy
	return true
}
func (f *fakeWeb) Key(e WebKey) bool {
	f.keys = append(f.keys, e)
	return f.useKeys
}
func (f *fakeWeb) Focus(focused bool) { f.focused = focused }

func TestWebView(t *testing.T) {
	th := DarkTheme
	f := &fakeWeb{useKeys: true}
	h := newHarness(t, Col(
		Button(&th, "before", "Before"),
		WebView(&th, "web", f).W(Px(300)).H(Px(200)).Padding(10),
	).Padding(20))
	if f.wake == nil || f.painted == 0 || f.w != 280 || f.h != 180 {
		t.Fatalf("shown: wake %v, painted %d, size %vx%v (want 280x180, inside its padding)", f.wake != nil, f.painted, f.w, f.h)
	}
	n := h.node("web")

	// A press takes the focus and goes to the page, in its coordinates;
	// so do the drag and the release, and no Click is sent.
	h.at((n.abs.X)/h.w.scale+15, (n.abs.Y)/h.w.scale+25)
	h.press()
	h.at((n.abs.X)/h.w.scale+40, (n.abs.Y)/h.w.scale+25)
	h.release()
	if !f.focused || h.w.focus != n {
		t.Fatal("pressed: not focused")
	}
	var press *WebPointer
	for i := range f.pointers {
		if f.pointers[i].Action == WebPress {
			press = &f.pointers[i]
			break
		}
	}
	if press == nil || press.X != 5 || press.Y != 15 || press.Button != ButtonLeft {
		t.Fatalf("pointer %+v", f.pointers)
	}
	var moved, released bool
	for _, p := range f.pointers {
		moved = moved || p.Action == WebMove && p.Held && p.X == 30
		released = released || p.Action == WebRelease
	}
	if !moved || !released {
		t.Fatalf("drag: moved %v, released %v (%+v)", moved, released, f.pointers)
	}
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "web" {
			t.Fatal("a press on the page sent a Click")
		}
	}

	// Keys go to it while focused: one it takes doesn't move the focus.
	h.key(KeyTab, "", 0)
	if len(f.keys) == 0 || f.keys[0].Key != KeyTab || h.w.focus != n {
		t.Fatalf("Tab, taken: keys %v, focus moved %v", f.keys, h.w.focus != n)
	}
	f.useKeys = false
	h.key(KeyTab, "", 0)
	if h.w.focus == n || f.focused {
		t.Fatal("Tab, not taken: the focus stayed")
	}

	// The wheel over it.
	h.over(n)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: 40, Source: platform.SourceWheel})
	if f.wheel != 40*webWheelScale {
		t.Fatalf("wheel %v", f.wheel)
	}

	// Its effects come as events with its ID, once.
	f.effects = []WebEffect{WebTitleChanged{Title: "Hello"}, WebLinkHovered{URL: "https://e.com/"}}
	f.wake()
	h.frame()
	var got []Event
	for _, e := range h.events() {
		switch e.(type) {
		case WebTitleChanged, WebLinkHovered:
			got = append(got, e)
		}
	}
	if len(got) != 2 || got[0] != (WebTitleChanged{ID: "web", Title: "Hello"}) || got[1] != (WebLinkHovered{ID: "web", URL: "https://e.com/"}) {
		t.Fatalf("events %v", got)
	}
	h.frame()
	for _, e := range h.events() {
		if _, ok := e.(WebTitleChanged); ok {
			t.Fatal("an effect sent twice")
		}
	}

	// Moving off it tells it the pointer left.
	f.pointers = nil
	h.over(h.node("before"))
	h.w.handle(platform.PointerEvent{Kind: platform.PointerMove, X: h.w.ptrX, Y: h.w.ptrY})
	if len(f.pointers) == 0 || f.pointers[len(f.pointers)-1].Action != WebLeave {
		t.Fatalf("left it: %+v", f.pointers)
	}
}

// fakeControls is a page with a text field and a check box of the
// toolkit's in it.
type fakeControls struct {
	fakeWeb
	gen     uint64
	scrollY float32
	got     []Event
	keyIDs  []string
	text    string
	checked bool
	focus   string
	sel     [2]int // its selection, as the page put it
	selEd   uint64
	at      float32 // where its text's scrolled to
	atEd    uint64
}

func (f *fakeControls) Controls(t *Theme) ([]WebControl, uint64) {
	return []WebControl{
		{El: TextInput(t, "\x00f\x00q", f.text).AtRest(false).ScrolledTo(f.atEd, f.at, 0).SelectedAt(f.selEd, f.sel[0], f.sel[1], true), X: 10, Y: 50, W: 120, H: 24},
		{El: Checkbox(t, "\x00f\x00c", "", f.checked), X: 10, Y: 400, W: 20, H: 20},
	}, f.gen
}
func (f *fakeControls) ControlsGen() uint64            { return f.gen }
func (f *fakeControls) ControlsOffset() (x, y float32) { return 0, f.scrollY }
func (f *fakeControls) ControlEvent(e Event) {
	f.got = append(f.got, e)
	if t, ok := e.(Toggled); ok {
		f.checked = t.On
		f.gen++
	}
}
func (f *fakeControls) ControlKey(id string, e WebKey) bool {
	f.keyIDs = append(f.keyIDs, id)
	return false
}
func (f *fakeControls) Update(s *WebState) {
	f.fakeWeb.Update(s)
	s.FocusControl, f.focus = f.focus, ""
}

func TestWebControls(t *testing.T) {
	th := LightTheme
	f := &fakeControls{}
	h := newHarness(t, Col(WebView(&th, "web", f).W(Px(400)).H(Px(300))).Padding(20))
	web, q := h.node("web"), h.node("\x00f\x00q")
	sc := h.w.scale
	if q.abs.X != web.abs.X+10*sc || q.abs.Y != web.abs.Y+50*sc || q.abs.W != 120*sc || q.abs.H != 24*sc {
		t.Fatalf("field at %+v, view at %+v", q.abs, web.abs)
	}
	if web.abs.W != 400*sc || web.abs.H != 300*sc {
		t.Fatalf("the controls changed the view's size: %+v", web.abs)
	}
	// Typing goes to the field; its events go to the page, not the app.
	h.click(q)
	if h.w.focus != q {
		t.Fatal("the field didn't take the focus")
	}
	h.typeText("hi")
	for _, e := range h.events() {
		if c, ok := e.(TextChanged); ok && c.ID == "\x00f\x00q" {
			t.Fatal("a control's event reached the app")
		}
	}
	var text string
	var focused bool
	for _, e := range f.got {
		switch e := e.(type) {
		case TextChanged:
			text = e.Text
		case FocusMoved:
			focused = focused || e.ID == "\x00f\x00q"
		}
	}
	if text != "hi" || !focused {
		t.Fatalf("page got %v", f.got)
	}
	if len(f.keyIDs) == 0 || f.keyIDs[0] != "\x00f\x00q" {
		t.Fatalf("keys offered: %q", f.keyIDs)
	}
	// Scrolling the page moves them without asking for them again.
	f.scrollY = 30
	h.w.dirty = true
	h.frame()
	if q = h.node("\x00f\x00q"); q.abs.Y != web.abs.Y+20*sc {
		t.Fatalf("scrolled: field at %v", q.abs.Y)
	}
	// A new generation builds them again; the page can move the focus.
	f.scrollY = 380
	f.focus = "\x00f\x00c"
	h.w.dirty = true
	h.frame()
	c := h.node("\x00f\x00c")
	if h.w.focus != c {
		t.Fatal("FocusControl didn't move the focus")
	}
	h.key(' ', " ", 0)
	if !f.checked {
		t.Fatal("Space on the check box")
	}
	f.focus = WebFocusView
	h.w.dirty = true
	h.frame()
	if h.w.focus != web {
		t.Fatal("WebFocusView")
	}
	n := len(f.got)
	if n == 0 || f.got[n-1] != (FocusMoved{}) {
		t.Fatalf("leaving the controls: %v", f.got[max(0, n-2):])
	}
}

// The page hears where the caret is in its text control: before each
// key it's offered and each TextChanged, and when the caret moves; its
// script can put the caret somewhere (SelectedAt).
func TestWebControlSelection(t *testing.T) {
	th := LightTheme
	f := &fakeControls{}
	h := newHarness(t, Col(WebView(&th, "web", f).W(Px(400)).H(Px(300))).Padding(20))
	q := h.node("\x00f\x00q")
	h.click(q)
	f.got = nil
	h.typeText("héllo")
	last := func() (SelectionChanged, int) {
		for i := len(f.got) - 1; i >= 0; i-- {
			if s, ok := f.got[i].(SelectionChanged); ok {
				return s, i
			}
		}
		return SelectionChanged{}, -1
	}
	// The caret after "héll" reached the page before the TextChanged of "héllo".
	var sawBefore bool
	for i, e := range f.got {
		if c, ok := e.(TextChanged); ok && c.Text == "héllo" && i > 0 {
			s, ok := f.got[i-1].(SelectionChanged)
			sawBefore = ok && s.Caret == 5 && s.Anchor == 5
		}
	}
	if !sawBefore {
		t.Fatalf("no caret before the last edit: %v", f.got)
	}
	// Shift+Left twice: a backward selection of "lo".
	h.key(KeyLeft, "", ModShift)
	h.key(KeyLeft, "", ModShift)
	if s, _ := last(); s != (SelectionChanged{ID: "\x00f\x00q", Anchor: 5, Caret: 3}) {
		t.Fatalf("selection: %+v", s)
	}
	// Nothing moved: nothing more is said.
	_, i := last()
	h.w.dirty = true
	h.frame()
	if _, j := last(); j != i {
		t.Fatal("the same selection was reported again")
	}
	// The page's script selects "él".
	f.text, f.sel, f.selEd = "héllo", [2]int{1, 3}, 1
	f.gen++
	h.w.dirty = true
	h.frame()
	h.frame()
	if ed := q.edit; ed.anchor != 1 || ed.caret != 3 {
		t.Fatalf("SelectedAt: anchor %d caret %d", ed.anchor, ed.caret)
	}
	if _, j := last(); j != i {
		t.Fatal("the page's own selection was echoed back")
	}
	h.typeText("X")
	if string(q.edit.text) != "hXlo" {
		t.Fatalf("typed over the page's selection: %q", string(q.edit.text))
	}
}

// A page scrolls its field's text, which stays there; it hears when the
// field's user moves it, and not of its own.
func TestWebInputScrolled(t *testing.T) {
	th := LightTheme
	f := &fakeControls{text: strings.Repeat("long ", 40)}
	h := newHarness(t, Col(WebView(&th, "web", f).W(Px(400)).H(Px(300))).Padding(20))
	q := h.node("\x00f\x00q")
	told := func() (n int, last InputScrolled) {
		for _, e := range f.got {
			if s, ok := e.(InputScrolled); ok {
				n, last = n+1, s
			}
		}
		return
	}
	f.at, f.atEd, f.gen = 50, 1, f.gen+1
	h.w.dirty = true
	h.frame()
	h.frame()
	if at := q.edit.scrollX / h.w.scale; at != 50 {
		t.Fatalf("scrolled to %v; want 50", at)
	}
	if n, s := told(); n != 0 {
		t.Fatalf("the page heard of its own scrolling: %+v", s)
	}
	h.click(q)
	h.key(KeyEnd, "", 0)
	h.frame()
	n, s := told()
	if n == 0 || s.X <= 50 || s.Edition != 1 {
		t.Fatalf("End: told %d times, last %+v", n, s)
	}
	h.w.dirty = true
	h.frame()
	if again, _ := told(); again != n {
		t.Fatal("told again of the same")
	}
}

// fakeWorker is a page whose Work yields once, recording what it had
// been given by then.
type fakeWorker struct {
	fakeWeb
	works       int
	wheelInWork float32
	keysInWork  int
}

func (f *fakeWorker) Work(yield func()) {
	f.works++
	yield()
	f.wheelInWork, f.keysInWork = f.wheel, len(f.keys)
}

// yieldDisplay gives its events to the first Wait.
type yieldDisplay struct {
	platform.Display
	ds []platform.Delivery
}

func (d *yieldDisplay) Wait(time.Duration) ([]platform.Delivery, error) {
	ds := d.ds
	d.ds = nil
	return ds, nil
}

// A WebWorker's Work is called before the window paints; in its yield
// the wheel (the mouse's, and an injected one) reaches the page, and
// the rest of the input is held, in order, for the loop after.
func TestWebWorkerYield(t *testing.T) {
	th := DarkTheme
	f := &fakeWorker{fakeWeb: fakeWeb{useKeys: true}}
	h := newHarness(t, Col(WebView(&th, "web", f).W(Px(300)).H(Px(200))))
	n := h.node("web")
	h.at(n.abs.X/h.w.scale+50, n.abs.Y/h.w.scale+50)
	a := h.w.app
	a.windows = []*Window{h.w}
	key := platform.KeyEvent{Keysym: 'a', Text: "a", Pressed: true}
	move := platform.PointerEvent{Kind: platform.PointerMove, X: 60, Y: 60}
	d := &yieldDisplay{ds: []platform.Delivery{
		{Window: h.w.native, Event: key},
		{Window: h.w.native, Event: platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: 40, Source: platform.SourceWheel}},
		{Window: h.w.native, Event: move},
	}}
	a.disp = d
	h.w.InjectScroll(0, 25)
	h.w.frameWait, h.w.needRender, h.w.frameAt = true, false, time.Now() // (no GPU: nothing drawn)
	h.w.work()
	if f.works != 1 || f.wheelInWork != (40+25)*webWheelScale || f.keysInWork != 0 {
		t.Errorf("in Work: %d works, wheel %v, %d keys", f.works, f.wheelInWork, f.keysInWork)
	}
	if len(a.held) != 2 || a.held[0].Event != key || a.held[1].Event != move {
		t.Errorf("held %v", a.held)
	}
	if !a.scrolled {
		t.Error("the scroll's frame not wanted")
	}
}

// With a page's context menu open, keys are the menu's, not the page's.
func TestWebMenuKeys(t *testing.T) {
	th := &DarkTheme
	f := &fakeWeb{useKeys: true}
	view := func() *El {
		return Col(WebView(th, "web", f).W(Px(300)).H(Px(200)).ContextMenu(func() *El {
			return Menu(th, MenuItem(th, "m.one", "One", ""), MenuItem(th, "m.two", "Two", ""))
		}))
	}
	h := newHarness(t, view())
	n := h.node("web")
	h.click(n)
	rightClick(h, n)
	h.show(view())
	if !n.ctxOpen || h.w.focus != n {
		t.Fatal("no menu, or the page lost the keyboard to it")
	}
	h.events()
	code := uint32(100)
	tap := func(k Key) {
		code++
		for _, down := range []bool{true, false} {
			h.w.handle(platform.KeyEvent{Keysym: uint32(k), Code: code, Pressed: down})
		}
		h.frame()
	}
	f.keys = nil
	tap(KeyDown)
	tap(KeyDown)
	if h.w.focus != h.node("m.two") {
		t.Fatal("Down twice: not on the second item")
	}
	tap(KeyEnter)
	if c := only[Click](h.events()); len(c) != 1 || c[0].ID != "m.two" {
		t.Fatalf("Enter: %+v", c)
	}
	h.show(view())
	if n.ctxOpen || h.w.focus != n || len(f.keys) != 0 {
		t.Fatalf("after: open %v, focus back %v, the page got %v", n.ctxOpen, h.w.focus == n, f.keys)
	}
	if tap(KeyDown); len(f.keys) != 2 {
		t.Fatalf("closed: the page got %v", f.keys)
	}
}

// composeWeb is a page with text of its own that's being edited.
type composeWeb struct {
	fakeWeb
	in   WebTextInput
	seen []WebComposition
}

func (f *composeWeb) Update(s *WebState)       { s.Editing = f.in }
func (f *composeWeb) Compose(c WebComposition) { f.seen = append(f.seen, c) }

func TestWebCompose(t *testing.T) {
	web := &composeWeb{in: WebTextInput{On: true, Text: "ab", Cursor: 1, Anchor: 1, Caret: [4]float32{10, 20, 1, 16}}}
	h := newHarness(t, Col(WebView(&DarkTheme, "w", web).W(Px(200)).H(Px(100))).Padding(20))
	h.click(h.node("w"))
	h.w.handle(platform.TextInputFocusEvent{In: true})
	h.frame()
	last := func() platform.TextInputState { return h.native.ime[len(h.native.ime)-1] }
	at := h.node("w").web.at // (where the view is)
	if st := last(); !st.Enabled || st.Text != "ab" || st.Cursor != 1 || at[0] < 20 || st.Caret != [4]int{int(at[0]/h.w.scale) + 10, int(at[1]/h.w.scale) + 20, 1, 16} {
		t.Fatalf("told %+v", st)
	}
	h.w.handle(platform.IMEEvent{Preedit: "に", PreeditCursor: 3})
	if len(web.seen) != 1 || web.seen[0] != (WebComposition{Preedit: "に", Cursor: 3}) {
		t.Fatalf("composed %+v", web.seen)
	}
	// The page ends it: the input method's told to begin again.
	n := len(h.native.ime)
	web.in.Ended++
	h.w.dirty = true
	h.frame()
	if got := h.native.ime[n:]; len(got) != 2 || got[0].Enabled || !got[1].Enabled {
		t.Fatalf("after the page ended it: %+v", got)
	}
}

// A page hears of what an input method composes in its fields, which take
// it out again if the page does.
func TestWebControlComposing(t *testing.T) {
	th := LightTheme
	f := &fakeControls{}
	h := newHarness(t, Col(WebView(&th, "web", f).W(Px(400)).H(Px(300))).Padding(20))
	q := h.node("\x00f\x00q")
	h.click(q)
	h.typeText("ab")
	h.key(KeyLeft, "", ModShift)
	f.got = nil
	h.w.ime(platform.IMEEvent{Preedit: "k", PreeditCursor: 1})
	h.w.ime(platform.IMEEvent{Commit: "か", Preedit: "n", PreeditCursor: -1})
	var got []TextChanged
	for _, e := range f.got {
		if c, ok := e.(TextChanged); ok {
			got = append(got, c)
		}
	}
	want := []struct {
		text string
		edit TextEdit
	}{
		{"a", TextEdit{Was: "ab", Anchor: 2, Caret: 1, Compose: &WebComposition{Preedit: "k", Cursor: 1}}},
		{"aか", TextEdit{Was: "a", Anchor: 1, Caret: 1, Compose: &WebComposition{Commit: "か"}}},
		{"aか", TextEdit{Was: "aか", Anchor: 2, Caret: 2, Compose: &WebComposition{Preedit: "n", Cursor: -1}}},
	}
	if len(got) != len(want) {
		t.Fatalf("%d edits: %+v", len(got), got)
	}
	for i, w := range want {
		if e := got[i].Edit; got[i].Text != w.text || e == nil || e.Was != w.edit.Was || e.Anchor != w.edit.Anchor || e.Caret != w.edit.Caret || *e.Compose != *w.edit.Compose {
			t.Errorf("%d: %q %+v, want %q %+v", i, got[i].Text, e, w.text, w.edit)
		}
	}
	q.edit.adoptEdition("zz", 7)
	if len(q.edit.preedit) != 0 || !q.edit.dropped {
		t.Error("still composing in a value of the page's")
	}
}

// activeWeb is content that's told whether it has the keyboard.
type activeWeb struct {
	fakeControls
	told []bool
}

func (a *activeWeb) SetActive(on bool) { a.told = append(a.told, on) }

// A page is told as the focus leaves it for the app's own controls, or
// the window, and as it's back; not for moving among its own.
func TestWebActive(t *testing.T) {
	th := LightTheme
	f := &activeWeb{}
	h := newHarness(t, Col(TextInput(&th, "addr", ""), WebView(&th, "web", f).W(Px(400)).H(Px(300))).Padding(20))
	step := func(what string, want ...bool) {
		t.Helper()
		if !slices.Equal(f.told, want) {
			t.Errorf("%s: told %v, want %v", what, f.told, want)
		}
		f.told = nil
	}
	h.click(h.node("\x00f\x00q"))
	step("its field", true)
	h.w.setFocus(h.node("web"))
	step("the page")
	h.w.setFocus(nil)
	step("nothing")
	h.click(h.node("addr"))
	step("the address", false)
	h.click(h.node("web"))
	step("back", true)
	h.w.focusSeen, h.w.windowFocused = true, false
	h.w.flushFocus()
	step("another window", false)
	h.w.windowFocused = true
	h.w.flushFocus()
	step("this one", true)
}
