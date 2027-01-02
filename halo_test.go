package zeropoint

import (
	"slices"
	"testing"
)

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

// over is a drawn on b.
func over(a, b Color) Color { return b.Mix(a.WithAlpha(1), a.A) }

// TestHaloReads: words read on every surface Halo draws, and each layer
// stands off the one under it, in its own colors and in others'.
func TestHaloReads(t *testing.T) {
	for name, th := range map[string]*Theme{"dark": &DarkTheme, "light": &LightTheme} {
		panel := over(haloPanelBg(th), th.Window)
		for what, c := range map[string][2]Color{
			"text, window": {th.Text, th.Window}, "text, button": {th.Text, haloRaised(th)}, "text, field": {th.Text, haloWell(th)},
			"text, panel": {th.Text, panel}, "dim, window": {th.TextDim, th.Window}, "dim, card": {th.TextDim, th.Surface},
			"dim, sidebar": {th.TextDim, th.Titlebar}, "dim, panel": {th.TextDim, panel}, "link, card": {haloOnTint(th), th.Surface},
			"selected, top": {haloOnTint(th), haloTint(th)}, "selected, bottom": {haloOnTint(th), haloTintTo(th)},
			"primary": {th.OnAccent(), th.Accent},
		} {
			if got := c[0].Contrast(c[1]); got < 4.5 {
				t.Errorf("%s: %s: contrast %.2f", name, what, got)
			}
		}
	}
	for name, th := range map[string]Theme{"dark": DarkTheme, "light": LightTheme,
		"classic dark": ClassicDarkTheme.WithLook(LookZeropoint), "gnome dark": LookGnome.Theme(true).WithLook(LookZeropoint)} {
		card, face := GroupBox(&th).style.Background, haloRaised(&th)
		if c := card.Contrast(th.Window); c < 1.05 {
			t.Errorf("%s: a card on the window: contrast %.3f", name, c)
		}
		if face.luminance() <= card.luminance() || haloWell(&th).luminance() >= card.luminance() {
			t.Errorf("%s: a button isn't lighter than its card, or a field not darker", name)
		}
	}
}

// TestGradientStates: a state style that changes only Background fills
// flat; one that changes both ends keeps the gradient, and both fade.
func TestGradientStates(t *testing.T) {
	th := DarkTheme
	red := Hex("#ff0000")
	h := newHarness(t, Col(Button(&th, "a", "A"), Button(&th, "b", "B").Hover(func(s *Style) { s.Background = red }), Button(&th, "c", "C").Bg(red)))
	if c := h.node("c"); c.style.BgGradient || c.style.Background != red {
		t.Fatalf("Bg left a gradient: %+v", c.style)
	}
	a, b := h.node("a"), h.node("b")
	h.over(a)
	h.paint()
	h.now = h.now.Add(th.Transition / 2)
	h.paint()
	rest, to := haloRaisedTo(&th), a.style.BackgroundTo
	if !a.style.BgGradient || to == rest || a.bgTo.cur == rest || a.bgTo.cur == to {
		t.Fatalf("half way to hovered: bottom %v, from %v to %v", a.bgTo.cur, rest, to)
	}
	h.frame()
	if a.bgTo.cur != to {
		t.Fatalf("hovered: bottom %v, want %v", a.bgTo.cur, to)
	}
	h.over(b)
	h.frame()
	if b.style.Background != red || b.bgTo.to != red {
		t.Fatalf("an app's hover: %v to %v, want red", b.style.Background, b.bgTo.to)
	}
}

// TestOnPaper: on a page, empty fields are white and the rest is as it was.
func TestOnPaper(t *testing.T) {
	th := LightTheme
	if e := OnPaper(&th, TextInput(&th, "i", "")); e.style.Background != white {
		t.Fatalf("field %v", e.style.Background)
	}
	if e := OnPaper(&th, Checkbox(&th, "c", "", false)); e.kids[0].style.Background != white {
		t.Fatalf("check box %v", e.kids[0].style.Background)
	}
	if e := OnPaper(&th, Checkbox(&th, "c", "", true)); !e.kids[0].style.BgGradient {
		t.Fatal("a ticked box lost its face")
	}
}

// TestAura: a Shell's wash and floating sidebar come separately, in Halo
// only, and words read on them.
func TestAura(t *testing.T) {
	shell := func(th *Theme, wash, float bool) *El {
		n := Nav{ID: "nav", Selected: "a", Items: []NavItem{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}
		return Shell(th, n, ShellOpts{State: &SidebarState{ID: "s", Open: true, Width: 200}, Wash: wash, FloatSidebar: float}, Col())
	}
	var has func(e *El, class string) bool
	has = func(e *El, class string) bool {
		return e != nil && (slices.Contains(e.classes, class) || slices.ContainsFunc(e.kids, func(k *El) bool { return has(k, class) }))
	}
	tahoe := LookTahoe.Theme(true)
	for _, c := range []struct {
		th                     *Theme
		wash, float            bool
		wantWash, wantFloating bool
	}{{&DarkTheme, false, false, false, false}, {&DarkTheme, true, false, true, false}, {&LightTheme, false, true, false, true}, {&tahoe, true, true, false, false}} {
		e := shell(c.th, c.wash, c.float)
		if w, f := has(e, "wash"), has(e, "sidebar-panel"); w != c.wantWash || f != c.wantFloating {
			t.Errorf("%v wash %v float %v: washed %v, floating %v", c.th.Look, c.wash, c.float, w, f)
		}
	}
	// The wash isn't in the way of the sidebar's rows.
	h := newHarness(t, shell(&DarkTheme, true, true))
	h.click(h.node("b"))
	if got := only[Selected](h.events()); len(got) != 1 || got[0].Value != "b" {
		t.Errorf("clicked a row: %+v", got)
	}
	if p := h.node("b"); p.abs.X < haloFloatGap+8 {
		t.Errorf("row at %v, want inside the panel", p.abs.X)
	}
	for name, th := range map[string]*Theme{"dark": &DarkTheme, "light": &LightTheme} {
		top := haloWash(th)
		for what, c := range map[string][2]Color{"text": {th.Text, top}, "dim": {th.TextDim, top},
			"dim, sidebar": {th.TextDim, over(haloSideFill(th), top)}} {
			if got := c[0].Contrast(c[1]); got < 4.5 {
				t.Errorf("%s: %s on the wash: contrast %.2f", name, what, got)
			}
		}
	}
}

// TestRimStates: a button's lit edge gives way to a state's own border
// color, as its focus's.
func TestRimStates(t *testing.T) {
	for name, b := range map[string]*El{"plain": Button(&DarkTheme, "b", "B"), "primary": PrimaryButton(&DarkTheme, "b", "B")} {
		s := b.style
		if s.BorderStopN != 3 {
			t.Fatalf("%s: %d border stops", name, s.BorderStopN)
		}
		s.apply(func(s *Style) { s.Background = white })
		if s.BorderStopN != 3 {
			t.Errorf("%s: the rim went with the background", name)
		}
		s.apply(func(s *Style) { s.BorderColor = white })
		if s.BorderStopN != 0 || s.BorderColor != white {
			t.Errorf("%s: the rim stays over a state's border", name)
		}
	}
}

// TestHaloSelections: what's chosen looks the same in a sidebar, a list and
// a table, and a Card has a lit edge.
func TestHaloSelections(t *testing.T) {
	th := &DarkTheme
	row := ListView(th, "l", "b", Row().Key("a"), Row().Key("b"))
	h := newHarness(t, row)
	if s := h.node("l\x00b").el.style; !s.BgGradient || s.Background != haloTint(th) {
		t.Errorf("a list's selection: %v", s.Background)
	}
	if c := Card(th, Col()); c.style.BorderStopN != 3 || c.style.Radius[0] != haloCardR {
		t.Errorf("card: %+v", c.style)
	}
	if c := Card(&ClassicDarkTheme, Col()); c.style.Background != ClassicDarkTheme.Surface || len(c.style.Shadows) != 0 {
		t.Errorf("classic card: %+v", c.style)
	}
}

// A page's control is in its own theme's colors, whatever it's put in.
func TestOnPaperText(t *testing.T) {
	for _, th := range []Theme{LightTheme, DarkTheme, LookMac.Theme(true)} {
		if e := OnPaper(&th, TextInput(&th, "a", "x")); e.style.Foreground != th.Text {
			t.Errorf("%v: text %v, want %v", th.Look, e.style.Foreground, th.Text)
		}
		own := Hex("#ff0000")
		if e := OnPaper(&th, TextInput(&th, "a", "x").Fg(own)); e.style.Foreground != own {
			t.Errorf("%v: the page's own color is lost", th.Look)
		}
	}
}

// A bare control draws no box of its own, in any look: what it's in does.
func TestBareDrawsNothing(t *testing.T) {
	for _, look := range Looks {
		for _, dark := range []bool{false, true} {
			th := look.Theme(dark)
			for name, e := range map[string]*El{
				"field":  TextInput(&th, "a", "x").Bare(),
				"select": Select(&th, "a", []Option{{Value: "1", Label: "One"}}, "1").SelectFace(false, ""),
				"list":   ListView(&th, "a", "").Bare(),
			} {
				if s := e.style; s.BgGradient || s.Background.A > 0 || s.BorderStopN > 0 || s.BorderWidth > 0 || len(s.Shadows) > 0 || e.hover != nil || e.active != nil {
					t.Errorf("%v dark %v: a bare %s has a box: %+v", look, dark, name, s)
				}
			}
		}
	}
}
