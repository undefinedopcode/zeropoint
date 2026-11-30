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
	Transition    time.Duration
}

// DarkTheme is the default: a muted slate with a pink accent.
var DarkTheme = Theme{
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
}
