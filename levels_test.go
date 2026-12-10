package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// A level indicator is green under its warning level, yellow from it,
// red from its critical one; in cells, a cell lights when it's full.
func TestLevelIndicator(t *testing.T) {
	th := LookTahoe.Theme(false)
	tt := &th
	ok, warn, crit := levelColors(tt)
	for _, c := range []struct {
		v    float64
		want Color
	}{{5, ok}, {8, warn}, {9.5, crit}} {
		bar := LevelIndicator(tt, c.v, 10, 7, 9, false)
		if got := bar.kids[0].style.Background; got != c.want {
			t.Errorf("%v: %+v, want %+v", c.v, got, c.want)
		}
		cells := LevelIndicator(tt, c.v, 10, 7, 9, true)
		lit := 0
		for _, k := range cells.kids {
			if k.style.Background == c.want {
				lit++
			}
		}
		if want := int(c.v); lit != want || len(cells.kids) != 10 {
			t.Errorf("%v: %d of %d cells lit, want %d of 10", c.v, lit, len(cells.kids), want)
		}
	}
	if c := LevelIndicator(tt, 5, 10, 0, 0, false).kids[0].style.Background; c != ok {
		t.Error("with no warning level it isn't green")
	}
}

// Clicking a star sends the rating it sets; clicking the last lit one
// clears it.
func TestRating(t *testing.T) {
	th := LookTahoe.Theme(false)
	h := newHarness(t, Col(Rating(&th, "stars", 3, 5)).W(Px(200)).H(Px(40)))
	h.click(h.node("stars\x00star5"))
	h.click(h.node("stars\x00star3"))
	evs := only[ValueChanged](h.events())
	if len(evs) != 2 || evs[0] != (ValueChanged{ID: "stars", Value: 5, Final: true}) || evs[1].Value != 0 {
		t.Errorf("got %+v", evs)
	}
	if r := Rating(&th, "", 2, 5); len(r.kids) != 5 || r.kids[0].role != roleNone {
		t.Error("a rating without an id takes clicks")
	}
}

// The control sizes, as Tahoe's: mini 16, small 20, regular 24, large
// 28, extra large 36, the larger two capsules.
func TestControlSizes(t *testing.T) {
	th := LookTahoe.Theme(false)
	tt := &th
	for _, c := range []struct {
		e       *El
		h       float32
		capsule bool
	}{
		{Button(tt, "b", "B").Mini(), 16, false},
		{Button(tt, "b", "B").Small(), 20, false},
		{Button(tt, "b", "B").Large(), 28, true},
		{Button(tt, "b", "B").ExtraLarge(), 36, true},
		{Select(tt, "s", nil, "").ExtraLarge(), 36, true},
	} {
		if c.e.style.Height.v != c.h {
			t.Errorf("%v: %v tall", c.h, c.e.style.Height.v)
		}
		if got := c.e.style.Radius[0] == c.h/2; got != c.capsule {
			t.Errorf("%v: radius %v", c.h, c.e.style.Radius[0])
		}
	}
	if Button(tt, "b", "B").Mini().style.FontSize >= Button(tt, "b", "B").Small().style.FontSize {
		t.Error("a mini button's words aren't smaller than a small one's")
	}
	sq := LookMac.Theme(false)
	if h := Button(&sq, "b", "B").Small().style.Height.v; h != 19 {
		t.Errorf("Sequoia's small button is %v tall", h)
	}
}

// In Tahoe an alert's buttons are large capsules sharing its width.
func TestAlert(t *testing.T) {
	th := LookTahoe.Theme(false)
	ok, cancel := PrimaryButton(&th, "ok", "OK"), Button(&th, "cancel", "Cancel")
	h := newHarness(t, Modal(&th, "m", true, Alert(&th, "Delete?", "It's moved to the Trash.", cancel, ok)).W(Px(600)).H(Px(400)))
	a, b := h.node("ok"), h.node("cancel")
	if a.abs.H != 28 || a.abs.W != b.abs.W {
		t.Errorf("the buttons are %v×%v and %v wide", a.abs.W, a.abs.H, b.abs.W)
	}
}

// A rating takes the keyboard, and is a level to assistive technology.
func TestRatingKeysAndA11y(t *testing.T) {
	th := LookTahoe.Theme(false)
	h := newHarness(t, Col(Rating(&th, "stars", 3, 5).Label("Rating"), LevelIndicator(&th, 7, 10, 8, 9, false).Label("Disk")).W(Px(200)).H(Px(60)))
	nodes, _ := h.w.buildA11y()
	r := a11yFind(t, nodes, platform.A11yLevel, "Rating")
	if !r.HasNum || r.Num != 3 || r.Max != 5 || r.Actions&(1<<platform.A11yIncrement) == 0 {
		t.Errorf("rating: %+v", r)
	}
	if d := a11yFind(t, nodes, platform.A11yLevel, "Disk"); !d.HasNum || d.Num != 7 || d.Max != 10 || d.Actions&(1<<platform.A11ySetValue) != 0 {
		t.Errorf("level: %+v", d)
	}
	h.w.setFocus(h.node("stars"))
	h.key(KeyRight, "", 0)
	h.key(KeyHome, "", 0)
	h.key(KeyEnd, "", 0)
	evs := only[ValueChanged](h.events())
	if len(evs) != 3 || evs[0].Value != 4 || evs[1].Value != 0 || evs[2].Value != 5 || !evs[2].Final {
		t.Errorf("keys: %+v", evs)
	}
}
