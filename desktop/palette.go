package desktop

import (
	"os"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"
	zp "github.com/undefinedopcode/zeropoint"
)

// The desktop's colors and fonts, read through the settings portal:
// Plasma's color scheme and fonts (its kdeglobals, which the portal
// publishes), or GNOME's fonts, for which the colors are Adwaita's in the
// desktop's light or dark and accent.

// Palette is a desktop's color scheme (Plasma's); zero colors where it
// has none.
type Palette struct {
	Window   zp.Color // the window's background
	Button   zp.Color // buttons' and raised panels'
	View     zp.Color // lists' and text fields'
	Titlebar zp.Color // the active window's title bar
	Text     zp.Color // the window's text
	TextDim  zp.Color // inactive text
	Negative zp.Color // errors, destructive actions
	// Selection is the selection's background, Accent the desktop's
	// accent color if one is set apart from the scheme's.
	Selection, Accent zp.Color
	// FrameContrast is how far frames are mixed from the background to
	// the text (Plasma's frameContrast); 0 means unset.
	FrameContrast float32
}

// Complete reports whether the palette has what a theme needs: a window
// background and its text.
func (p Palette) Complete() bool { return p.Window.A > 0 && p.Text.A > 0 }

// Font is a desktop's font.
type Font struct {
	Family string
	Points float32 // its size; 0 unknown
	Weight int     // CSS weight (400 regular, 700 bold); 0 unknown
}

// Px is the font's size in logical pixels (96 per inch); 0 unknown.
func (f Font) Px() float32 { return f.Points * 96 / 72 }

const (
	kdeNS          = "org.kde.kdeglobals."
	gnomeFont      = "org.gnome.desktop.interface/font-name"
	gnomeMonoFont  = "org.gnome.desktop.interface/monospace-font-name"
	desktopEnvName = "XDG_CURRENT_DESKTOP"
)

// readDesktop reads the palette and fonts into a.
func readDesktop(obj dbus.BusObject, a *Appearance) {
	readKDE(obj, a)
	for _, k := range []string{gnomeFont, gnomeMonoFont} {
		ns, key, _ := strings.Cut(k, "/")
		var v dbus.Variant
		if obj.Call("org.freedesktop.portal.Settings.ReadOne", 0, ns, key).Store(&v) == nil {
			a.apply(k, v)
		}
	}
}

// readKDE reads Plasma's settings (its palette, fonts, ...) into a.
func readKDE(obj dbus.BusObject, a *Appearance) bool {
	var all map[string]map[string]dbus.Variant
	if obj.Call("org.freedesktop.portal.Settings.ReadAll", 0, []string{kdeNS + "*"}).Store(&all) != nil {
		return false
	}
	a.applyKDEAll(all)
	return true
}

// applyKDEAll sets Plasma's settings from all of them (ReadAll's: by
// namespace, then key), its palette afresh: a color the scheme doesn't
// set is cleared.
func (a *Appearance) applyKDEAll(all map[string]map[string]dbus.Variant) {
	a.Palette = Palette{}
	for ns, kv := range all {
		for k, v := range kv {
			a.apply(ns+"/"+k, v)
		}
	}
}

// desktopName is the running desktop, as $XDG_CURRENT_DESKTOP names it:
// "KDE", "GNOME", ...; the first if it lists several.
func desktopName() string {
	d, _, _ := strings.Cut(os.Getenv(desktopEnvName), ":")
	return d
}

// applyDesktop sets a palette color or font from its key (namespace/key)
// and string value; it reports whether it knew the key.
func (a *Appearance) applyDesktop(key string, v dbus.Variant) bool {
	s, ok := v.Value().(string)
	if !ok {
		return false
	}
	if group, k, ok := strings.Cut(strings.TrimPrefix(key, kdeNS), "/"); ok && strings.HasPrefix(key, kdeNS) {
		return a.applyKDE(group, k, s)
	}
	switch key {
	case gnomeFont:
		if !a.kdeFont {
			a.Font, _ = parsePangoFont(s)
		}
		return true
	case gnomeMonoFont:
		if !a.kdeMono {
			a.Mono, _ = parsePangoFont(s)
		}
		return true
	}
	return false
}

func (a *Appearance) applyKDE(group, key, s string) bool {
	p := &a.Palette
	color := func(dst *zp.Color) bool {
		if c, ok := parseKDEColor(s); ok {
			*dst = c
		} else {
			*dst = zp.Color{}
		}
		return true
	}
	switch group + "/" + key {
	case "Colors:Window/BackgroundNormal":
		return color(&p.Window)
	case "Colors:Window/ForegroundNormal":
		return color(&p.Text)
	case "Colors:Window/ForegroundInactive":
		return color(&p.TextDim)
	case "Colors:Button/BackgroundNormal":
		return color(&p.Button)
	case "Colors:View/BackgroundNormal":
		return color(&p.View)
	case "Colors:View/ForegroundNegative":
		return color(&p.Negative)
	case "Colors:Selection/BackgroundNormal":
		return color(&p.Selection)
	case "WM/activeBackground":
		return color(&p.Titlebar)
	case "General/AccentColor":
		return color(&p.Accent)
	case "KDE/frameContrast":
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 32); err == nil {
			p.FrameContrast = float32(f)
		}
		return true
	case "General/font":
		a.Font, a.kdeFont = parseKDEFont(s)
		return true
	case "General/fixed":
		a.Mono, a.kdeMono = parseKDEFont(s)
		return true
	}
	return false
}

// parseKDEColor reads "r,g,b" or "r,g,b,a" (0..255); alpha 0 is no color
// (Plasma's "no accent set apart").
func parseKDEColor(s string) (zp.Color, bool) {
	parts := strings.Split(strings.TrimSpace(s), ",")
	if len(parts) != 3 && len(parts) != 4 {
		return zp.Color{}, false
	}
	var n [4]int
	n[3] = 255
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || v < 0 || v > 255 {
			return zp.Color{}, false
		}
		n[i] = v
	}
	if n[3] == 0 {
		return zp.Color{}, false
	}
	return zp.RGBA(uint8(n[0]), uint8(n[1]), uint8(n[2]), float32(n[3])/255), true
}

// parseKDEFont reads Qt's font string: family, point size, pixel size,
// style hint, weight, ... The weight is CSS's in Qt 6, 0..99 in Qt 5.
func parseKDEFont(s string) (Font, bool) {
	f := strings.Split(s, ",")
	if len(f) < 2 || strings.TrimSpace(f[0]) == "" {
		return Font{}, false
	}
	font := Font{Family: strings.TrimSpace(f[0])}
	if pt, err := strconv.ParseFloat(f[1], 32); err == nil && pt > 0 {
		font.Points = float32(pt)
	} else if len(f) > 2 {
		if px, err := strconv.ParseFloat(f[2], 32); err == nil && px > 0 {
			font.Points = float32(px) * 72 / 96
		}
	}
	if len(f) > 4 {
		if w, err := strconv.Atoi(f[4]); err == nil && w > 0 {
			font.Weight = cssWeight(w)
		}
	}
	return font, true
}

// cssWeight is a Qt weight as CSS's: Qt 5's 0..99 scale mapped to the
// nearest, Qt 6's (already CSS's) as it is.
func cssWeight(w int) int {
	if w >= 100 {
		return w
	}
	qt5 := []struct{ qt, css int }{{0, 100}, {12, 200}, {25, 300}, {50, 400}, {57, 500}, {63, 600}, {75, 700}, {81, 800}, {87, 900}}
	best := qt5[0]
	for _, q := range qt5 {
		if abs(q.qt-w) < abs(best.qt-w) {
			best = q
		}
	}
	return best.css
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// parsePangoFont reads GNOME's font names: "Family [Style...] Size", as
// "Cantarell 11" or "Noto Sans Bold 10".
func parsePangoFont(s string) (Font, bool) {
	words := strings.Fields(s)
	if len(words) == 0 {
		return Font{}, false
	}
	var font Font
	if pt, err := strconv.ParseFloat(strings.TrimSuffix(words[len(words)-1], "px"), 32); err == nil {
		font.Points = float32(pt)
		if strings.HasSuffix(words[len(words)-1], "px") {
			font.Points *= 72.0 / 96
		}
		words = words[:len(words)-1]
	}
	styles := map[string]int{"thin": 100, "ultra-light": 200, "extra-light": 200, "light": 300, "regular": 400,
		"book": 400, "medium": 500, "semi-bold": 600, "demi-bold": 600, "bold": 700, "extra-bold": 800,
		"ultra-bold": 800, "heavy": 900, "black": 900, "italic": -1, "oblique": -1, "condensed": -1}
	for len(words) > 1 {
		w, ok := styles[strings.ToLower(words[len(words)-1])]
		if !ok {
			break
		}
		if w > 0 && font.Weight == 0 {
			font.Weight = w
		}
		words = words[:len(words)-1]
	}
	font.Family = strings.Join(words, " ")
	return font, font.Family != ""
}

// adwaita is GNOME's palette (libadwaita's), light or dark.
func adwaita(dark bool) Palette {
	if dark {
		return Palette{Window: zp.Hex("#222226"), Button: zp.Hex("#2e2e32"), View: zp.Hex("#1d1d20"),
			Titlebar: zp.Hex("#2e2e32"), Text: zp.Hex("#ffffff"), TextDim: zp.Hex("#a1a1a3"),
			Negative: zp.Hex("#c01c28"), Selection: zp.Hex("#3584e4"), FrameContrast: 0.15}
	}
	return Palette{Window: zp.Hex("#fafafb"), Button: zp.Hex("#ffffff"), View: zp.Hex("#ffffff"),
		Titlebar: zp.Hex("#ebebed"), Text: zp.Hex("#333336"), TextDim: zp.Hex("#79797c"),
		Negative: zp.Hex("#e01b24"), Selection: zp.Hex("#3584e4"), FrameContrast: 0.15}
}

// themeFrom is base in the palette's colors: the window, raised panels
// (buttons'), the title bar, text, frames (the background mixed toward
// the text, as Plasma draws them), the accent (the one set apart, else
// the selection's) and danger; hover, pressed and shadows to suit its
// lightness. Geometry and the rest stay base's.
func themeFrom(base *zp.Theme, p Palette, accent zp.Color) zp.Theme {
	t := *base
	t.Window, t.Text = p.Window, p.Text
	t.Surface = surface(p)
	t.Titlebar = first(p.Titlebar, p.Window)
	t.TextDim = first(p.TextDim, p.Text.Mix(p.Window, 0.4))
	fc := p.FrameContrast
	if fc <= 0 {
		fc = 0.2
	}
	t.Border = p.Window.Mix(p.Text, min(fc, 0.5))
	if c := first(p.Accent, accent, p.Selection); c.A > 0 {
		t.Accent = c
	}
	if p.Negative.A > 0 {
		t.Danger = p.Negative
	}
	t.Overlays()
	return t
}

// surface is the raised panels' color: the buttons', as Plasma's own
// schemes have it a step from the window. Some schemes (WhiteSur's) make
// buttons stand well out from the window, which on dialogs and menus
// would be a glare: those take a step toward it instead.
func surface(p Palette) zp.Color {
	b := first(p.Button, p.View, p.Window)
	if b.Contrast(p.Window) > 1.4 {
		return p.Window.Mix(b, 0.3)
	}
	return b
}

func first(cs ...zp.Color) zp.Color {
	for _, c := range cs {
		if c.A > 0 {
			return c
		}
	}
	return zp.Color{}
}

// macTheme is base in the colours of the Mac's look (zp.PlatformLook:
// Tahoe's from macOS 26), light or dark, in the system's accent.
func macTheme(base *zp.Theme, dark bool, accent zp.Color, sys macColors) zp.Theme {
	l := zp.PlatformLook().Theme(dark)
	t := *base
	t.Window, t.Surface, t.Titlebar = l.Window, l.Surface, l.Titlebar
	t.Text, t.TextDim, t.Border, t.Danger = l.Text, l.TextDim, l.Border, l.Danger
	t.Accent = l.Accent
	if accent.A > 0 {
		t.Accent = accent
	}
	// The system's own, as AppKit has them now, where it said.
	set := func(to *zp.Color, c zp.Color) {
		if c.A > 0 {
			*to = c
		}
	}
	set(&t.Text, sys.label)
	set(&t.TextDim, sys.secondary)
	set(&t.Border, sys.separator)
	set(&t.Danger, sys.red)
	t.Overlays()
	return t
}
