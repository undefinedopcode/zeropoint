package zeropoint

import (
	"path/filepath"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// A window's place is kept for each arrangement of monitors; on one not
// seen before it's the last size, made to fit.
func TestWindowPlaces(t *testing.T) {
	desk := []platform.Monitor{{Name: "DP-1", W: 2560, H: 1440}, {Name: "HDMI-1", X: 2560, W: 1920, H: 1080}}
	lap := []platform.Monitor{{Name: "eDP-1", W: 1440, H: 900}}
	p := &windowPlaces{file: filepath.Join(t.TempDir(), "in", "w.json"), Windows: map[string]*windowPlace{}}
	if _, _, ok := p.spot("1", desk); ok {
		t.Error("known before it's been")
	}
	p.left("1", desk, windowSpot{W: 1800, H: 1000, At: &[2]int{2600, 40}, Used: 1})
	if s, exact, ok := p.spot("1", []platform.Monitor{desk[1], desk[0]}); !ok || !exact || s.W != 1800 || s.At == nil {
		t.Errorf("same monitors, another order: %+v %v %v", s, exact, ok)
	}
	s, exact, ok := p.spot("1", lap)
	if !ok || exact || s.At != nil {
		t.Errorf("other monitors: %+v %v %v", s, exact, ok)
	}
	if w, h := fitMonitors(s.W, s.H, lap); w > 1440 || h > 900 {
		t.Errorf("%v x %v doesn't fit", w, h)
	}
	p.left("1", lap, windowSpot{W: 1000, H: 700, Maximized: true, Used: 2})
	if s, _, _ := p.spot("1", desk); s.W != 1800 || s.Maximized {
		t.Errorf("the desk's changed with the laptop's: %+v", s)
	}
	for i := range 40 {
		p.left("1", []platform.Monitor{{W: 100 + i, H: 100}}, windowSpot{W: 90, H: 90, Used: int64(3 + i)})
	}
	if n := len(p.Windows["1"].On); n != maxArrangements {
		t.Errorf("%d arrangements kept", n)
	}
	if err := p.save(); err != nil {
		t.Error(err)
	}
}

// OnRest: once it's rested, and once it's been away; a button held keeps it.
func TestOnRest(t *testing.T) {
	h := newHarness(t, Row(
		Col(Text("in").ID("in").ContextMenu(func() *El { return Menu(&DarkTheme, MenuItem(&DarkTheme, "do", "Do", "")) })).ID("rail").W(Px(50)).H(Px(200)).OnRest(1, 1),
		Text("away").ID("away"),
	).W(Px(400)).H(Px(200)))
	h.events()
	settle := func() []Rested {
		for range 3 {
			h.frame()
		}
		return only[Rested](h.events())
	}
	h.over(h.node("in"))
	if e := settle(); len(e) != 1 || !e[0].On || e[0].ID != "rail" {
		t.Fatalf("resting: %+v", e)
	}
	h.press()
	h.over(h.node("away"))
	if e := settle(); len(e) != 0 {
		t.Fatalf("gone with the button held: %+v", e)
	}
	h.release()
	if e := settle(); len(e) != 1 || e[0].On {
		t.Fatalf("away: %+v", e)
	}
	// A menu opened from in it keeps it, till that's gone.
	h.over(h.node("in"))
	settle()
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	h.frame()
	h.over(h.node("do"))
	if e := settle(); len(e) != 0 {
		t.Fatalf("gone with its menu open: %+v", e)
	}
	h.key(KeyEscape, "", 0)
	h.over(h.node("away"))
	if e := settle(); len(e) != 1 || e[0].On {
		t.Fatalf("after its menu: %+v", e)
	}
}
