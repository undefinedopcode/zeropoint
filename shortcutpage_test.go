package zeropoint

import (
	"reflect"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// shortcutWeb is a page that keeps the shortcuts it's asked about, or not.
type shortcutWeb struct {
	fakeWeb
	keeps bool
	asked []WebKey
}

func (s *shortcutWeb) ShortcutKey(id string, k WebKey) bool {
	s.asked = append(s.asked, k)
	if !s.keeps {
		s.effects = append(s.effects, WebShortcutUnused{Key: k.Key, Mods: k.Mods})
	}
	return true
}

// TestShortcutPageFirst: a page with the focus is asked about a PageFirst
// shortcut, and no other; the window does what it doesn't keep.
func TestShortcutPageFirst(t *testing.T) {
	f := &shortcutWeb{}
	h := newHarness(t, Col(Button(&DarkTheme, "b", "B"), WebView(&DarkTheme, "web", f).W(Px(300)).H(Px(200))))
	h.w.SetShortcuts([]Shortcut{{ID: "save", Key: 's', Mods: ModCtrl, PageFirst: true}, {ID: "close", Key: 'w', Mods: ModCtrl}})
	pressed := func(k Key) (ids []string) {
		h.events()
		h.key(k, "", ModCtrl)
		h.frame()
		for _, e := range h.events() {
			if s, ok := e.(ShortcutPressed); ok {
				ids = append(ids, s.ID)
			}
		}
		return ids
	}
	for _, c := range []struct {
		focus string
		keeps bool
		key   Key
		asked int
		want  []string
	}{{"web", false, 's', 1, []string{"save"}}, {"web", true, 's', 1, nil}, {"web", true, 'w', 0, []string{"close"}}, {"b", true, 's', 0, []string{"save"}}} {
		h.w.setFocus(h.node(c.focus))
		f.keeps, f.asked = c.keeps, nil
		if got := pressed(c.key); !reflect.DeepEqual(got, c.want) || len(f.asked) != c.asked {
			t.Errorf("%+v: got %v, the page asked %d times", c, got, len(f.asked))
		}
	}
}

// TestPageKey: a page hears which key it was, and a modifier key's own
// modifier as held from its press on.
func TestPageKey(t *testing.T) {
	if k := plainKey(0xff96); k != KeyLeft {
		t.Errorf("the number pad's 4 with Num Lock off: %x", k)
	}
	f := &fakeWeb{useKeys: true}
	h := newHarness(t, Col(WebView(&DarkTheme, "web", f).W(Px(300)).H(Px(200))))
	h.w.setFocus(h.node("web"))
	h.key(keyShiftL, "", 0)
	h.key(keyKPEnter, "\r", 0)
	if len(f.keys) != 2 || f.keys[0].Mods != ModShift || f.keys[1].Key != KeyEnter {
		t.Errorf("%+v", f.keys)
	}
}

// radioPage has a radio button of its own drawn by the toolkit.
type radioPage struct {
	fakeWeb
	got []string
}

func (r *radioPage) Controls(t *Theme) ([]WebControl, uint64) {
	return []WebControl{{El: RadioGroup(t, "r", []Option{{Value: "on"}}, "").KeysToPage(), X: 10, Y: 10, W: 30, H: 30}}, 1
}
func (r *radioPage) ControlsGen() uint64 { return 1 }
func (r *radioPage) ControlEvent(e Event) {
	if f, ok := e.(FocusMoved); ok {
		r.got = append(r.got, "focus "+f.ID)
	} else {
		r.got = append(r.got, "did something")
	}
}
func (r *radioPage) ControlKey(id string, e WebKey) bool {
	if e.Pressed {
		r.got = append(r.got, "key "+id)
	}
	return false
}
func (r *radioPage) ControlsOffset() (x, y float32) { return 0, 0 }

// TestKeysToPage: a page's radio button has the focus by its own ID, and
// leaves its keys to the page.
func TestKeysToPage(t *testing.T) {
	r := &radioPage{}
	h := newHarness(t, Col(WebView(&DarkTheme, "web", r).W(Px(300)).H(Px(200))))
	h.frame()
	h.w.focusTo, h.w.focusPending = "r", true
	h.w.applyFocus()
	for _, k := range []Key{' ', KeyEnter, KeyDown} {
		h.key(k, "", 0)
	}
	if want := []string{"focus r", "key r", "key r", "key r"}; !reflect.DeepEqual(r.got, want) {
		t.Errorf("got %q, want %q", r.got, want)
	}
}

// TestSideButton: Back and Forward press nothing; the app hears of them,
// after a page they're over.
func TestSideButton(t *testing.T) {
	f := &shortcutWeb{}
	h := newHarness(t, Col(Button(&DarkTheme, "b", "B"), WebView(&DarkTheme, "web", f).W(Px(300)).H(Px(200))))
	for _, c := range []struct {
		over string
		want []Event
		page int
	}{{"b", []Event{SideButton{Forward: true}}, 0}, {"web", nil, 2}} {
		h.over(h.node(c.over))
		h.events()
		f.pointers = nil
		h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonExtra})
		h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonExtra})
		n := 0
		for _, p := range f.pointers {
			if p.Button == ButtonForward {
				n++
			}
		}
		if got := h.events(); !reflect.DeepEqual(got, c.want) || n != c.page {
			t.Errorf("over %s: %v, and the page heard %d", c.over, got, n)
		}
	}
}

// tabPage is a page Tab goes through.
type tabPage struct {
	radioPage
	in []bool
}

func (p *tabPage) TabIn(back bool) { p.in = append(p.in, back) }

// TestTabThroughPage: Tab goes to the page, not to the controls in it, and
// on from it once the page is done.
func TestTabThroughPage(t *testing.T) {
	p := &tabPage{}
	p.useKeys = true
	h := newHarness(t, Col(Button(&DarkTheme, "a", "A"), WebView(&DarkTheme, "web", p).W(Px(300)).H(Px(200)), Button(&DarkTheme, "b", "B")))
	at := func(want string) {
		t.Helper()
		if got := h.w.focus.el.id; got != want {
			t.Errorf("the focus is at %q, want %q", got, want)
		}
	}
	h.w.setFocus(h.node("a"))
	h.key(KeyTab, "", 0)
	at("web")
	p.effects = append(p.effects, WebTabbedOut{})
	h.frame()
	at("b")
	h.key(KeyTab, "", ModShift)
	at("web")
	h.w.focusTo, h.w.focusPending = "r", true
	h.w.applyFocus()
	p.effects = append(p.effects, WebTabbedOut{Back: true})
	h.frame()
	at("a")
	p.effects = append(p.effects, WebTabbedOut{}) // (the focus has gone elsewhere since)
	h.frame()
	at("a")
	if !reflect.DeepEqual(p.in, []bool{false, true}) {
		t.Errorf("come to: %v", p.in)
	}
}
