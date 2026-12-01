package desktop

import (
	"maps"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
	zp "github.com/undefinedopcode/zeropoint"
)

// Stored copies of color schemes' kdeglobals values, as the portal gives
// them (strings): Breeze Light and Dark (Plasma 6), and a Nord-like
// third-party scheme with an accent set apart and Qt 5 font weights.
var (
	breezeLight = map[string]string{
		"Colors:Window/BackgroundNormal":    "239,240,241",
		"Colors:Window/ForegroundNormal":    "35,38,41",
		"Colors:Window/ForegroundInactive":  "112,125,138",
		"Colors:Button/BackgroundNormal":    "252,252,252",
		"Colors:View/BackgroundNormal":      "255,255,255",
		"Colors:View/ForegroundNegative":    "218,68,83",
		"Colors:Selection/BackgroundNormal": "61,174,233",
		"WM/activeBackground":               "222,224,226",
		"General/font":                      "Noto Sans,10,-1,5,400,0,0,0,0,0,0,0,0,0,0,1",
		"General/fixed":                     "Hack,10,-1,5,400,0,0,0,0,0,0,0,0,0,0,1",
		"KDE/frameContrast":                 "0.2",
	}
	breezeDark = map[string]string{
		"Colors:Window/BackgroundNormal":    "32,35,38",
		"Colors:Window/ForegroundNormal":    "252,252,252",
		"Colors:Window/ForegroundInactive":  "161,169,177",
		"Colors:Button/BackgroundNormal":    "41,44,48",
		"Colors:View/BackgroundNormal":      "20,22,24",
		"Colors:View/ForegroundNegative":    "218,68,83",
		"Colors:Selection/BackgroundNormal": "61,174,233",
		"WM/activeBackground":               "39,44,49",
		"General/AccentColor":               "0,0,0,0", // none set apart
		"General/font":                      "Noto Sans,10,-1,5,400,0,0,0,0,0,0,0,0,0,0,1",
		"General/fixed":                     "Hack,10,-1,5,400,0,0,0,0,0,0,0,0,0,0,1",
	}
	nordLike = map[string]string{
		"Colors:Window/BackgroundNormal":    "46,52,64",
		"Colors:Window/ForegroundNormal":    "216,222,233",
		"Colors:Button/BackgroundNormal":    "59,66,82",
		"Colors:Selection/BackgroundNormal": "94,129,172",
		"General/AccentColor":               "136,192,208",
		"General/font":                      "Inter,11,-1,5,57,0,0,0,0,0",
		"General/fixed":                     "JetBrains Mono,-1,16,5,75,0,0,0,0,0",
		"KDE/frameContrast":                 "0.35",
	}
)

func fromKDE(t *testing.T, scheme map[string]string) Appearance {
	t.Helper()
	a := Appearance{Desktop: "KDE"}
	for k, v := range scheme {
		if !a.apply(kdeNS+k, dbus.MakeVariant(v)) {
			t.Fatalf("%s not taken", k)
		}
	}
	// GNOME's mirror of the fonts (Plasma writes it) doesn't win.
	a.apply(gnomeFont, dbus.MakeVariant("Cantarell 11"))
	return a
}

func TestBreezeLight(t *testing.T) {
	a := fromKDE(t, breezeLight)
	th := a.Theme(&zp.DarkTheme)
	want := map[string][2]string{
		"window":   {th.Window.Hex(), "#eff0f1"},
		"surface":  {th.Surface.Hex(), "#fcfcfc"},
		"titlebar": {th.Titlebar.Hex(), "#dee0e2"},
		"text":     {th.Text.Hex(), "#232629"},
		"dim":      {th.TextDim.Hex(), "#707d8a"},
		"accent":   {th.Accent.Hex(), "#3daee9"},
		"danger":   {th.Danger.Hex(), "#da4453"},
	}
	for k, w := range want {
		if w[0] != w[1] {
			t.Errorf("%s %s, want %s", k, w[0], w[1])
		}
	}
	if !th.IsLight() || th.Hover.R != 0 || th.Shadow.A > 0.25 {
		t.Errorf("not light: hover %v shadow %v", th.Hover, th.Shadow)
	}
	// Frames: 20% of the way to the text.
	if b := th.Border; b.Hex() != zp.Hex("#eff0f1").Mix(zp.Hex("#232629"), 0.2).Hex() {
		t.Errorf("border %s", b.Hex())
	}
	if th.Font != "Noto Sans" || th.FontSize < 13.3 || th.FontSize > 13.4 || th.Mono != "Hack" {
		t.Errorf("fonts %q %v %q", th.Font, th.FontSize, th.Mono)
	}
	if th.Radius != zp.DarkTheme.Radius || th.Transition != zp.DarkTheme.Transition {
		t.Error("geometry changed")
	}
	if c := th.Text.Contrast(th.Window); c < 7 {
		t.Errorf("text contrast %.1f", c)
	}
}

// A scheme whose buttons stand well out from the window (WhiteSur
// Dark's: 101 grey on 54) doesn't make dialogs and menus a glare: their
// surface stays near the window.
func TestLoudButtons(t *testing.T) {
	a := fromKDE(t, map[string]string{
		"Colors:Window/BackgroundNormal": "54,54,54",
		"Colors:Window/ForegroundNormal": "252,252,252",
		"Colors:Button/BackgroundNormal": "101,101,101",
		"Colors:View/BackgroundNormal":   "36,36,36",
	})
	th := a.Theme(&zp.DarkTheme)
	if c := th.Surface.Contrast(th.Window); c > 1.4 || th.Surface == th.Window || th.IsLight() {
		t.Fatalf("surface %s on window %s (contrast %.2f)", th.Surface.Hex(), th.Window.Hex(), c)
	}
}

func TestBreezeDark(t *testing.T) {
	a := fromKDE(t, breezeDark)
	th := a.Theme(&zp.LightTheme)
	if th.Window.Hex() != "#202326" || th.Surface.Hex() != "#292c30" || th.Accent.Hex() != "#3daee9" || th.IsLight() {
		t.Errorf("window %s surface %s accent %s", th.Window.Hex(), th.Surface.Hex(), th.Accent.Hex())
	}
	if th.Hover.R != 1 || th.Shadow.A < 0.4 {
		t.Errorf("overlays %v %v", th.Hover, th.Shadow)
	}
	if th.OnAccent().Hex() != "#ffffff" {
		t.Errorf("on accent %s", th.OnAccent().Hex())
	}
}

// A third-party scheme: its accent set apart wins over the selection,
// a missing inactive text is derived, Qt 5 weights and a pixel size are
// read.
func TestThirdPartyScheme(t *testing.T) {
	a := fromKDE(t, nordLike)
	th := a.Theme(&zp.DarkTheme)
	if th.Accent.Hex() != "#88c0d0" || th.TextDim.A == 0 || th.Danger != zp.DarkTheme.Danger || th.Titlebar.Hex() != "#2e3440" {
		t.Errorf("accent %s dim %v danger %v titlebar %s", th.Accent.Hex(), th.TextDim, th.Danger, th.Titlebar.Hex())
	}
	if a.Font.Weight != 500 || a.Mono.Weight != 700 || a.Mono.Px() != 16 || th.MonoSize != 16 {
		t.Errorf("fonts %+v %+v", a.Font, a.Mono)
	}
	if th.OnAccent().Hex() != "#000000" { // a light accent
		t.Errorf("on accent %s", th.OnAccent().Hex())
	}
}

// GNOME: Adwaita's colors in the desktop's scheme and accent, its fonts.
func TestGNOME(t *testing.T) {
	a := Appearance{Desktop: "GNOME", Scheme: Dark, Accent: zp.Hex("#c061cb")}
	a.apply(gnomeFont, dbus.MakeVariant("Cantarell 11"))
	a.apply(gnomeMonoFont, dbus.MakeVariant("Source Code Pro Medium 10"))
	th := a.Theme(&zp.DarkTheme)
	if th.Window.Hex() != "#222226" || th.Accent.Hex() != "#c061cb" || th.Font != "Cantarell" || th.Mono != "Source Code Pro" || a.Mono.Weight != 500 {
		t.Errorf("window %s accent %s fonts %q %q %+v", th.Window.Hex(), th.Accent.Hex(), th.Font, th.Mono, a.Mono)
	}
	a.Scheme = Light
	if th := a.Theme(&zp.DarkTheme); !th.IsLight() || th.Accent.Hex() != "#c061cb" {
		t.Error("light")
	}
}

// Elsewhere: base's colors, the accent if any.
func TestOtherDesktop(t *testing.T) {
	a := Appearance{Desktop: "sway", Accent: zp.Hex("#40a060")}
	th := a.Theme(&zp.DarkTheme)
	if th.Window != zp.DarkTheme.Window || th.Accent.Hex() != "#40a060" || th.Font != zp.DarkTheme.Font {
		t.Error("changed base")
	}
}

func TestFontParsing(t *testing.T) {
	for s, want := range map[string]Font{
		"Cantarell 11":            {"Cantarell", 11, 0},
		"SF Pro Text  11":         {"SF Pro Text", 11, 0},
		"Noto Sans Bold Italic 9": {"Noto Sans", 9, 700},
		"Bold 12":                 {"Bold", 12, 0},
	} {
		if f, _ := parsePangoFont(s); f != want {
			t.Errorf("%q: %+v, want %+v", s, f, want)
		}
	}
	if f, ok := parseKDEFont("SF Pro Text,11,-1,5,400,0,0,0,0,0,0,0,0,0,0,1"); !ok || f != (Font{"SF Pro Text", 11, 400}) {
		t.Errorf("kde %+v", f)
	}
	if _, ok := parseKDEColor("1,2"); ok {
		t.Error("bad color read")
	}
}

// The window buttons' layout, as the portal gives it (Plasma mirrors its
// own into GNOME's key); none said, the default.
func TestButtonLayout(t *testing.T) {
	var a Appearance
	if b := a.Buttons(); len(b.Trailing) != 3 || len(b.Leading) != 0 {
		t.Errorf("default %+v", b)
	}
	if !a.apply(gnomeButtons, dbus.MakeVariant("close,minimize:appmenu")) {
		t.Fatal("not taken")
	}
	if b := a.Buttons(); !a.HasButtonLayout || len(b.Leading) != 2 || b.Leading[0] != zp.ButtonClose || len(b.Trailing) != 0 {
		t.Errorf("leading %+v", b)
	}
	// Wrapped in another variant (older portals).
	a.apply(gnomeButtons, dbus.MakeVariant(dbus.MakeVariant("icon:minimize,maximize,close")))
	if b := a.Buttons(); len(b.Trailing) != 3 || b.Trailing[2] != zp.ButtonClose {
		t.Errorf("trailing %+v", b)
	}
}

// asReadAll is a scheme's values as the portal's ReadAll gives them: by
// namespace, then key.
func asReadAll(scheme map[string]string) map[string]map[string]dbus.Variant {
	all := map[string]map[string]dbus.Variant{}
	for k, v := range scheme {
		group, key, _ := strings.Cut(k, "/")
		ns := kdeNS + group
		if all[ns] == nil {
			all[ns] = map[string]dbus.Variant{}
		}
		all[ns][key] = dbus.MakeVariant(v)
	}
	return all
}

// A scheme read afresh (the scheme switched) is that scheme's palette,
// with no color left from the one before.
func TestSchemeSwitch(t *testing.T) {
	var a Appearance
	light := maps.Clone(breezeLight)
	light["General/AccentColor"] = "61,174,233"
	a.applyKDEAll(asReadAll(light))
	if a.Palette.Window.Hex() != "#eff0f1" || a.Palette.Accent.A == 0 {
		t.Fatalf("light: %+v", a.Palette)
	}
	a.applyKDEAll(asReadAll(breezeDark))
	if a.Palette.Window.Hex() != "#202326" || a.Palette.Accent.A != 0 {
		t.Fatalf("dark: window %s, accent %+v (left from light)", a.Palette.Window.Hex(), a.Palette.Accent)
	}
}

func TestPaletteChanged(t *testing.T) {
	sig := func(name string, body ...any) *dbus.Signal { return &dbus.Signal{Name: name, Body: body} }
	for _, c := range []struct {
		s    *dbus.Signal
		want bool
	}{
		{sig("org.kde.KGlobalSettings.notifyChange", int32(0), int32(0)), true},
		{sig("org.kde.KGlobalSettings.notifyChange", int32(2), int32(0)), false}, // fonts, styles...
		{sig("org.kde.KGlobalSettings.notifyChange"), false},
		{sig("org.freedesktop.portal.Settings.SettingChanged", int32(0)), false},
	} {
		if got := paletteChanged(c.s); got != c.want {
			t.Errorf("%s %v: %v", c.s.Name, c.s.Body, got)
		}
	}
}
