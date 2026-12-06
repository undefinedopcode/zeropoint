package zeropoint

import "testing"

// TestStepper: − and + step the value and send it; the arrow keys too;
// at an end, its button's inert.
func TestStepper(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(Stepper(th, "n", 3, 0, 5, 1)))
	h.click(h.node("n\x001"))
	h.click(h.node("n"))
	h.key(KeyDown, "", 0)
	evs := only[ValueChanged](h.events())
	if len(evs) != 2 || evs[0].Value != 4 || evs[1].Value != 3 || evs[0].ID != "n" {
		t.Fatalf("steps %+v", evs)
	}
	h.show(Col(Stepper(th, "n", 5, 0, 5, 1)))
	if !h.node("n\x001").el.style.Inert {
		t.Fatal("+ live at the top")
	}
}

// TestSplitPushButton: the label and the ⌄ are each a button.
func TestSplitPushButton(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(SplitPushButton(th, "ex", "Export", false, nil)))
	h.click(h.node("ex"))
	h.click(h.node("ex.menu"))
	evs := only[Click](h.events())
	if len(evs) != 2 || evs[0].ID != "ex" || evs[1].ID != "ex.menu" {
		t.Fatalf("clicks %+v", evs)
	}
	if b := h.node("ex"); b.abs.H < 30 {
		t.Fatalf("split button %v tall", b.abs.H)
	}
}

// TestSnack: a snackbar toast is a pill in the text's colour whose
// buttons and close still work.
func TestSnack(t *testing.T) {
	ts := []Toast{{Key: "s", Title: "Project saved", Snack: true, Kind: ToastSuccess, Progress: NoProgress,
		Buttons: []ToastButton{{ID: "undo", Label: "Undo"}}}}
	h := newHarness(t, toastApp(ts, ToasterSpec{}))
	if s := h.node("toasts/s"); s.el.style.Background != DarkTheme.Text {
		t.Fatalf("snack's background %+v", s.el.style.Background)
	}
	h.click(h.node("toasts/s/a/undo"))
	h.click(h.node("toasts/s/close"))
	evs := h.events()
	if a := only[ToastAction](evs); len(a) != 1 || a[0] != (ToastAction{"toasts", "s", "undo"}) {
		t.Fatalf("action: %+v", evs)
	}
	if d := only[ToastDismissed](evs); len(d) != 1 {
		t.Fatalf("dismissed: %+v", evs)
	}
}

// TestHaloChip: on, a chip's tinted with the accent.
func TestHaloChip(t *testing.T) {
	th := &DarkTheme
	if c := Chip(th, ChipSpec{ID: "c", Label: "Shaders", Toggle: true, On: true}); c.style.Background != haloTint(th) || c.style.Foreground != haloOnTint(th) {
		t.Fatalf("on chip %+v", c.style)
	}
	if c := Chip(&ClassicDarkTheme, ChipSpec{ID: "c", Label: "x", On: true}); c.style.Background != ClassicDarkTheme.Accent.WithAlpha(0.22) {
		t.Fatal("classic chip changed")
	}
}
