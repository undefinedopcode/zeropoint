package schemes

import (
	"bytes"
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

func TestBuiltin(t *testing.T) {
	all := Builtin()
	if len(all) != 21 {
		t.Fatalf("%d built in", len(all))
	}
	for _, cs := range all {
		if cs.Name == "" || cs.Background == cs.Foreground {
			t.Errorf("%+v", cs)
		}
	}
	tn, ok := Named("TokyoNight")
	if !ok || tn.Name != "Tokyo Night" || tn.Background.Hex() != "#1a1b26" {
		t.Fatalf("Tokyo Night: %v %+v (bg %s)", ok, tn.Name, tn.Background.Hex())
	}
	if _, ok := Named("catppuccin mocha"); !ok {
		t.Fatal("no Catppuccin Mocha")
	}
}

func TestKonsoleRoundTrip(t *testing.T) {
	cs, _ := Named("Nord")
	var b bytes.Buffer
	if err := WriteKonsole(&b, cs); err != nil {
		t.Fatal(err)
	}
	back, err := Parse(b.Bytes(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if back.Name != "Nord" || back.Background.Hex() != cs.Background.Hex() || back.Palette[12].Hex() != cs.Palette[12].Hex() {
		t.Fatalf("round trip %+v", back)
	}
}

func TestGhostty(t *testing.T) {
	theme := `# a theme
palette = 0=#1d1f21
palette = 9=cc6666
palette = 200=#ffffff
background = "#101010"
foreground = #ddd
cursor-color = #ff00ff
selection-background = #333333
font-size = 12
palette = x=oops
`
	cs, err := Parse([]byte(theme), "Mine")
	if err != nil {
		t.Fatal(err)
	}
	if cs.Name != "Mine" || cs.Palette[0].Hex() != "#1d1f21" || cs.Palette[9].Hex() != "#cc6666" ||
		cs.Background.Hex() != "#101010" || cs.Foreground.Hex() != "#dddddd" || cs.Cursor.Hex() != "#ff00ff" || cs.Selection.Hex() != "#333333" {
		t.Fatalf("%+v", cs)
	}
	if cs.Palette[1] != konsoleDefault.Palette[1] {
		t.Fatal("an unset color isn't the default")
	}
	if _, err := Parse([]byte("font-size = 12\n"), "x"); err == nil || !strings.Contains(err.Error(), "no colors") {
		t.Fatalf("err %v", err)
	}
}

func TestSystem(t *testing.T) {
	light := zp.DarkTheme
	light.Window, light.Text, light.Accent = zp.Hex("#fafafa"), zp.Hex("#333333"), zp.Hex("#3b82f6")
	for _, th := range []*zp.Theme{&zp.DarkTheme, &light} {
		cs := System(th)
		if r := cs.Foreground.Contrast(cs.Background); r < 7 {
			t.Errorf("text contrast %v", r)
		}
		for i := 1; i <= 6; i++ {
			if r := cs.Palette[i].Contrast(cs.Background); r < 4.5 {
				t.Errorf("color %d contrast %v (%s on %s)", i, r, cs.Palette[i].Hex(), cs.Background.Hex())
			}
		}
		// The background: below a dark window, above a light one (not
		// a murky grey).
		if l := th.IsLight(); l != (cs.Background.Contrast(zp.Hex("#ffffff")) < th.Window.Contrast(zp.Hex("#ffffff"))) {
			t.Errorf("background %s for window %s", cs.Background.Hex(), th.Window.Hex())
		}
		// Red is reddish, blue bluish.
		if r := cs.Palette[1]; r.R <= r.B || r.R <= r.G {
			t.Errorf("red %s", r.Hex())
		}
		if b := cs.Palette[4]; b.B <= b.R {
			t.Errorf("blue %s", b.Hex())
		}
	}
}
