package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"testing"
	"time"
)

func toastApp(toasts []Toast, spec ToasterSpec) *El {
	behind := Col(Button(&DarkTheme, "behind", "Behind").W(Px(780)).H(Px(580))).Padding(10)
	return Stack(behind, Toaster(&DarkTheme, "toasts", toasts, spec))
}

// Toasts in the top right: the newest nearest the corner, a "+N more"
// beyond Max, and clicks outside them going through to the app.
func TestToasterLayout(t *testing.T) {
	var ts []Toast
	for _, k := range []string{"a", "b", "c", "d", "e", "f"} {
		ts = append(ts, Toast{Key: k, Title: "Toast " + k, Progress: NoProgress})
	}
	h := newHarness(t, toastApp(ts, ToasterSpec{Max: 4}))
	f, c := h.node("toasts/f"), h.node("toasts/c")
	if findNode(h, "toasts/a") != nil || findNode(h, "toasts/b") != nil {
		t.Fatal("more than Max shown")
	}
	if f.abs.Y >= c.abs.Y || f.abs.X+f.abs.W < 780 {
		t.Fatalf("f at %v, c at %v", f.abs, c.abs)
	}
	more := false
	h.w.tree.walk(func(n *node) bool {
		if n.el.kind == kindText && n.el.text == "+2 more" {
			more = true
		}
		return true
	})
	if !more {
		t.Fatal("no +2 more")
	}
	h.at(100, 300)
	h.press()
	h.release()
	if cl := only[Click](h.events()); len(cl) != 1 || cl[0].ID != "behind" {
		t.Fatalf("behind: %+v", cl)
	}
}

// A toast's parts: its body, its buttons, its close button.
func TestToastEvents(t *testing.T) {
	ts := []Toast{{Key: "k", Title: "Waiting", Body: "for input", Progress: NoProgress,
		Buttons: []ToastButton{{ID: "show", Label: "Show", Primary: true}}}}
	h := newHarness(t, toastApp(ts, ToasterSpec{}))
	h.click(h.node("toasts/k/a/show"))
	h.click(h.node("toasts/k/close"))
	root := h.node("toasts/k")
	h.at((root.abs.X+30)/h.w.scale, (root.abs.Y+14)/h.w.scale)
	h.press()
	h.release()
	evs := h.events()
	if a := only[ToastAction](evs); len(a) != 1 || a[0] != (ToastAction{"toasts", "k", "show"}) {
		t.Fatalf("action: %+v", evs)
	}
	if d := only[ToastDismissed](evs); len(d) != 1 || d[0] != (ToastDismissed{"toasts", "k", ToastClosed}) {
		t.Fatalf("dismissed: %+v", evs)
	}
	if a := only[ToastActivated](evs); len(a) != 1 || a[0] != (ToastActivated{"toasts", "k"}) {
		t.Fatalf("activated: %+v", evs)
	}
	if len(only[Click](evs)) != 0 {
		t.Fatalf("plain clicks: %+v", evs)
	}
	// Removed, it leaves (Exit), then it's gone.
	step(h, toastApp(nil, ToasterSpec{}), time.Millisecond)
	if n := findNode(h, "toasts/k"); n == nil || !n.leaving {
		t.Fatal("not leaving")
	}
	h.frame()
	if findNode(h, "toasts/k") != nil {
		t.Fatal("still there")
	}
}

// A timeout runs only while the toast can be seen: paused under the
// pointer and while the window isn't focused; a change starts it again.
func TestToastTimeout(t *testing.T) {
	toast := func(title string) []Toast {
		return []Toast{{Key: "k", Title: title, Timeout: 2 * time.Second, Progress: NoProgress}}
	}
	h := newHarness(t, toastApp(toast("one"), ToasterSpec{})) // 1 s of frames
	h.at(100, 300)
	step(h, nil, 500*time.Millisecond)
	if len(only[ToastDismissed](h.events())) != 0 {
		t.Fatal("early")
	}
	// Under the pointer: paused.
	h.over(h.node("toasts/k"))
	step(h, nil, 10*time.Second)
	// Unfocused: paused.
	h.at(100, 300)
	h.w.handle(platform.FocusEvent{Focused: false})
	step(h, nil, 10*time.Second)
	if len(only[ToastDismissed](h.events())) != 0 {
		t.Fatal("ran while paused")
	}
	h.w.handle(platform.FocusEvent{Focused: true})
	step(h, nil, 0) // resumes from here
	// Changed: starts again (2 s), so 1.5 s later it's still there.
	step(h, toastApp(toast("two"), ToasterSpec{}), 0)
	step(h, nil, 1500*time.Millisecond)
	if len(only[ToastDismissed](h.events())) != 0 {
		t.Fatal("not started again")
	}
	if h.w.wakeAt.IsZero() {
		t.Fatal("no wake-up for it")
	}
	step(h, nil, time.Second)
	if d := only[ToastDismissed](h.events()); len(d) != 1 || d[0].Reason != ToastTimedOut {
		t.Fatalf("timed out: %+v", d)
	}
	step(h, nil, time.Second)
	if len(only[ToastDismissed](h.events())) != 0 {
		t.Fatal("told twice")
	}
}

// The keyboard: FocusToasts focuses the newest's primary button; Escape
// dismisses it.
func TestToastKeyboard(t *testing.T) {
	ts := []Toast{
		{Key: "old", Title: "Old", Progress: NoProgress, Buttons: []ToastButton{{ID: "x", Label: "X"}}},
		{Key: "new", Title: "New", Progress: NoProgress, Buttons: []ToastButton{{ID: "later", Label: "Later"}, {ID: "show", Label: "Show", Primary: true}}},
	}
	h := newHarness(t, toastApp(ts, ToasterSpec{Corner: BottomLeft}))
	if !h.w.FocusToasts() || h.w.focus != h.node("toasts/new/a/show") {
		t.Fatalf("focus %v", h.w.focus)
	}
	h.key(KeyEscape, "", 0)
	if d := only[ToastDismissed](h.events()); len(d) != 1 || d[0] != (ToastDismissed{"toasts", "new", ToastClosed}) {
		t.Fatalf("escape: %+v", d)
	}
}

// Swiped toward its edge far enough, it's dismissed from where it was let
// go; not far enough, it springs back.
func TestToastSwipe(t *testing.T) {
	ts := []Toast{{Key: "k", Title: "Swipe me", Progress: NoProgress}}
	h := newHarness(t, toastApp(ts, ToasterSpec{}))
	n := h.node("toasts/k")
	x, y := (n.abs.X+40)/h.w.scale, (n.abs.Y+n.abs.H/2)/h.w.scale
	h.at(x, y)
	h.press()
	h.at(x+30, y)
	h.release()
	h.frame()
	if len(h.events()) != 0 || n.rdx.cur != 0 {
		t.Fatalf("a short swipe: rdx %v", n.rdx.cur)
	}
	h.at(x, y)
	h.press()
	h.at(x+60, y)
	h.at(x+200, y)
	h.release()
	evs := h.events()
	if d := only[ToastDismissed](evs); len(d) != 1 || d[0].Reason != ToastSwiped || len(only[ToastActivated](evs)) != 0 {
		t.Fatalf("swiped: %+v", evs)
	}
	if n.rdx.cur < 150 {
		t.Fatalf("not where it was let go: %v", n.rdx.cur)
	}
}
