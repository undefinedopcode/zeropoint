package zeropoint

import "time"

// Theme holds the colors and metrics zeropoint's own chrome and widgets use.
type Theme struct {
	Window        Color // window background
	Surface       Color // raised panels
	Titlebar      Color
	Border        Color
	Text          Color
	TextDim       Color
	Accent        Color
	Hover         Color // overlay for hovered controls
	Pressed       Color
	Danger        Color
	Shadow        Color
	Radius        float32 // window corners
	ControlRadius float32
	Font          string // UI font family: a name, or "sans-serif" (the default)
	FontSize      float32
	// Mono is the monospace family terminals use unless given a Font
	// ("" or "monospace": fontconfig's), MonoSize their size (0: theirs).
	Mono       string
	MonoSize   float32
	Transition time.Duration
	// Look is the controls' and chrome's shapes (see WithLook, which sets
	// the radii to match).
	Look Look
	// Tabs is how TabStrip and NavTabs draw their tabs: TabsDefault is
	// the look's own (underlined in Halo, buttons in the others).
	Tabs TabStyle
}

// DarkTheme is the default: Halo's dark colors, graphite stepping up from
// the sidebar to the window to cards, with an indigo accent.
var DarkTheme = Theme{
	Window:        Hex("#1f2027"),
	Surface:       Hex("#2a2c35"),
	Titlebar:      Hex("#191a20"),
	Border:        Hex("#3b3d47"),
	Text:          Hex("#eceef4"),
	TextDim:       Hex("#abafbd"),
	Accent:        Hex("#5b5bf7"),
	Hover:         Hex("#ffffff").WithAlpha(0.09),
	Pressed:       Hex("#ffffff").WithAlpha(0.15),
	Danger:        Hex("#ff6268"),
	Shadow:        Hex("#000000").WithAlpha(0.6),
	Radius:        16,
	ControlRadius: 10,
	Font:          "sans-serif",
	FontSize:      13,
	Transition:    150 * time.Millisecond,
}

// LightTheme is DarkTheme's light counterpart: cool greys, near white
// only on what's raised.
var LightTheme = Theme{
	Window:        Hex("#e4e6ee"),
	Surface:       Hex("#f3f4f9"),
	Titlebar:      Hex("#d9dce7"),
	Border:        Hex("#c9ccd7"),
	Text:          Hex("#1d1f28"),
	TextDim:       Hex("#545969"),
	Accent:        Hex("#5b5bf7"),
	Hover:         Hex("#1d1f28").WithAlpha(0.08),
	Pressed:       Hex("#1d1f28").WithAlpha(0.13),
	Danger:        Hex("#d02f35"),
	Shadow:        Hex("#1d1f28").WithAlpha(0.24),
	Radius:        16,
	ControlRadius: 10,
	Font:          "sans-serif",
	FontSize:      13,
	Transition:    150 * time.Millisecond,
}

// ClassicDarkTheme is zeropoint's earlier default, in LookClassic: a
// muted slate with a pink accent.
var ClassicDarkTheme = Theme{
	Window:        Hex("#262a33"),
	Surface:       Hex("#2e333d"),
	Titlebar:      Hex("#22262e"),
	Border:        Hex("#3b414d"),
	Text:          Hex("#e4e7ec"),
	TextDim:       Hex("#8b93a1"),
	Accent:        Hex("#e0719e"),
	Hover:         Hex("#ffffff").WithAlpha(0.07),
	Pressed:       Hex("#ffffff").WithAlpha(0.13),
	Danger:        Hex("#d9534f"),
	Shadow:        Hex("#000000").WithAlpha(0.5),
	Radius:        10,
	ControlRadius: 6,
	Font:          "sans-serif",
	FontSize:      13,
	Transition:    120 * time.Millisecond,
	Look:          LookClassic,
}

// ClassicLightTheme is ClassicDarkTheme's light counterpart.
var ClassicLightTheme = Theme{
	Window:        Hex("#eef0f3"),
	Surface:       Hex("#ffffff"),
	Titlebar:      Hex("#e4e7ec"),
	Border:        Hex("#cdd2da"),
	Text:          Hex("#1f2329"),
	TextDim:       Hex("#646c79"),
	Accent:        Hex("#c94f82"),
	Hover:         Hex("#000000").WithAlpha(0.05),
	Pressed:       Hex("#000000").WithAlpha(0.1),
	Danger:        Hex("#c9302c"),
	Shadow:        Hex("#000000").WithAlpha(0.18),
	Radius:        10,
	ControlRadius: 6,
	Font:          "sans-serif",
	FontSize:      13,
	Transition:    120 * time.Millisecond,
	Look:          LookClassic,
}

// IsLight reports whether t is a light theme (dark text on a light
// window).
func (t *Theme) IsLight() bool { return t.Window.luminance() > 0.35 }

// Raise is c moved amount of the way toward more contrast with the
// window: toward white in a dark theme, black in a light one. For hover
// and pressed tints of surfaces and borders.
func (t *Theme) Raise(c Color, amount float32) Color {
	if t.IsLight() {
		return c.Mix(Hex("#000000"), amount)
	}
	return c.Mix(Hex("#ffffff"), amount)
}

// Sunken is the background of a field set into the window (a text box, a
// check box): darker than the window in a dark theme, white-ish in a
// light one.
func (t *Theme) Sunken() Color {
	if t.IsLight() {
		return t.Window.Mix(Hex("#ffffff"), 0.7)
	}
	return t.Window.Mix(Hex("#000000"), 0.15)
}

// TermBg is a terminal's own background in the theme: a little darker
// than the window in a dark theme, near white in a light one.
func (t *Theme) TermBg() Color {
	if t.IsLight() {
		return t.Window.Mix(Hex("#ffffff"), 0.75)
	}
	return t.Window.Mix(Hex("#000000"), 0.2)
}

// OnAccent is the color for text and marks drawn on the accent: white,
// unless the accent is too light for it.
func (t *Theme) OnAccent() Color {
	white, black := Hex("#ffffff"), Hex("#000000")
	if t.Accent.Contrast(white) < 2.2 && t.Accent.Contrast(black) > t.Accent.Contrast(white) {
		return black
	}
	return white
}

// Overlays are a theme's Hover and Pressed and Shadow for its window's
// lightness: for themes made from a desktop's colors.
func (t *Theme) Overlays() {
	if t.IsLight() {
		t.Hover, t.Pressed, t.Shadow = Hex("#000000").WithAlpha(0.05), Hex("#000000").WithAlpha(0.1), Hex("#000000").WithAlpha(0.18)
		return
	}
	t.Hover, t.Pressed, t.Shadow = Hex("#ffffff").WithAlpha(0.07), Hex("#ffffff").WithAlpha(0.13), Hex("#000000").WithAlpha(0.5)
}
