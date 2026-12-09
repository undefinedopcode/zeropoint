package desktop

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	zp "github.com/undefinedopcode/zeropoint"
)

// Scheme is the desktop's light or dark preference.
type Scheme int

const (
	NoPreference Scheme = iota
	Dark
	Light
)

// Appearance is how the desktop looks: from the settings portal, or on
// macOS the system's own settings (light or dark, the accent, contrast
// and motion).
type Appearance struct {
	Scheme Scheme
	// Accent is the desktop's accent color; zero alpha if it has none.
	Accent zp.Color
	// HighContrast: the user asked for more contrast.
	HighContrast bool
	// ReducedMotion: the user turned animations off (GNOME's
	// enable-animations, KDE's animation speed at instant).
	ReducedMotion bool

	// Desktop is the desktop running ("KDE", "GNOME", ...: as
	// $XDG_CURRENT_DESKTOP says).
	Desktop string
	// Palette is the desktop's color scheme: Plasma's (see Complete).
	Palette Palette
	// Font is the desktop's UI font, Mono its monospace one: Plasma's
	// general and fixed fonts, or GNOME's font-name and
	// monospace-font-name.
	Font, Mono Font

	// ButtonLayout is which window buttons go on each side of a title
	// bar (GNOME's button-layout, which Plasma writes from its own), if
	// HasButtonLayout; see Buttons.
	ButtonLayout    zp.ButtonLayout
	HasButtonLayout bool

	kdeFont, kdeMono bool // Font and Mono are Plasma's (GNOME's are mirrors)
	mac              macColors
}

// macColors are the Mac's system colors as AppKit resolves them, opaque
// (over the window): zero where unknown.
type macColors struct {
	window, label, secondary, separator, accent, red, selection zp.Color
}

// Buttons is the desktop's window button layout, or zeropoint's default
// where it says none: for Window.SetButtonLayout.
func (a Appearance) Buttons() zp.ButtonLayout {
	if !a.HasButtonLayout {
		return zp.DefaultButtonLayout
	}
	return a.ButtonLayout
}

// Where desktops say whether to animate, read through the portal too.
const (
	gnomeAnimations = "org.gnome.desktop.interface/enable-animations"
	kdeAnimations   = "org.kde.kdeglobals.KDE/AnimationDurationFactor"
	gnomeButtons    = "org.gnome.desktop.wm.preferences/button-layout"
)

const appearanceNS = "org.freedesktop.appearance"

// ReadAppearance reads the desktop's appearance. Settings the portal
// doesn't have are left at their zero values.
func ReadAppearance() (Appearance, error) {
	if a, ok, err := nativeAppearance(); ok {
		return a, err
	}
	conn, err := session()
	if err != nil {
		return Appearance{}, err
	}
	obj := conn.Object(portalName, portalPath)
	var a Appearance
	read := func(key string) (dbus.Variant, bool) {
		var v dbus.Variant
		if err := obj.Call("org.freedesktop.portal.Settings.ReadOne", 0, appearanceNS, key).Store(&v); err != nil {
			return v, false
		}
		return v, true
	}
	if v, ok := read("color-scheme"); ok {
		a.apply("color-scheme", v)
	}
	if v, ok := read("accent-color"); ok {
		a.apply("accent-color", v)
	}
	if v, ok := read("contrast"); ok {
		a.apply("contrast", v)
	}
	a.Desktop = desktopName()
	readDesktop(obj, &a)
	for _, k := range []string{gnomeAnimations, kdeAnimations, gnomeButtons} {
		ns, key, _ := strings.Cut(k, "/")
		var v dbus.Variant
		if obj.Call("org.freedesktop.portal.Settings.ReadOne", 0, ns, key).Store(&v) == nil {
			a.apply(k, v)
		}
	}
	return a, nil
}

// apply sets the setting key from its value.
func (a *Appearance) apply(key string, v dbus.Variant) bool {
	// Values may come wrapped in another variant (older portals).
	if inner, ok := v.Value().(dbus.Variant); ok {
		v = inner
	}
	if a.applyDesktop(key, v) {
		return true
	}
	switch key {
	case "color-scheme":
		if n, ok := v.Value().(uint32); ok && n <= 2 {
			a.Scheme = Scheme(n)
			return true
		}
	case "contrast":
		if n, ok := v.Value().(uint32); ok {
			a.HighContrast = n == 1
			return true
		}
	case gnomeButtons:
		s, ok := v.Value().(string)
		if !ok {
			return false
		}
		a.ButtonLayout, a.HasButtonLayout = zp.ParseButtonLayout(s)
		return true
	case gnomeAnimations:
		if b, ok := v.Value().(bool); ok {
			a.ReducedMotion = !b
			return true
		}
	case kdeAnimations:
		var f float64
		switch x := v.Value().(type) {
		case float64:
			f = x
		case string:
			var err error
			if f, err = strconv.ParseFloat(strings.TrimSpace(x), 64); err != nil {
				return false
			}
		default:
			return false
		}
		a.ReducedMotion = f == 0
		return true
	case "accent-color":
		// (ddd), each 0..1; out of range means none.
		var rgb []any
		switch t := v.Value().(type) {
		case []any:
			rgb = t
		}
		if len(rgb) == 3 {
			var c [3]float64
			for i, x := range rgb {
				f, ok := x.(float64)
				if !ok {
					return false
				}
				c[i] = f
			}
			if c[0] < 0 || c[0] > 1 || c[1] < 0 || c[1] > 1 || c[2] < 0 || c[2] > 1 {
				a.Accent = zp.Color{}
			} else {
				a.Accent = zp.Color{R: float32(c[0]), G: float32(c[1]), B: float32(c[2]), A: 1}
			}
			return true
		}
	}
	return false
}

// WatchAppearance calls f with the new appearance whenever the desktop's
// changes (on its own goroutine), until stop is called.
//
// Plasma's portal says when its color scheme changes (its name) but not
// the colors that change with it, so on that, or Plasma's "palette
// changed", the palette's read afresh.
func WatchAppearance(f func(Appearance)) (stop func(), err error) {
	if stop, ok, err := watchNative(f); ok {
		return stop, err
	}
	a, err := ReadAppearance()
	if err != nil {
		return nil, err
	}
	conn, err := session()
	if err != nil {
		return nil, err
	}
	obj := conn.Object(portalName, portalPath)
	var mu sync.Mutex // a: the signals' goroutine's, and a timer's
	reread := func() {
		mu.Lock()
		defer mu.Unlock()
		before := a.Palette
		if readKDE(obj, &a) && a.Palette != before {
			f(a)
		}
	}
	return signalsOf([][]dbus.MatchOption{{
		dbus.WithMatchInterface("org.freedesktop.portal.Settings"),
		dbus.WithMatchMember("SettingChanged"),
		dbus.WithMatchObjectPath(portalPath),
	}, {
		dbus.WithMatchInterface(kdeGlobalSettings),
		dbus.WithMatchMember("notifyChange"),
	}}, func(s *dbus.Signal) {
		if paletteChanged(s) {
			// Plasma says so before the portal's read the new scheme.
			time.AfterFunc(paletteSettle, reread)
			return
		}
		if s.Name != "org.freedesktop.portal.Settings.SettingChanged" || len(s.Body) != 3 {
			return
		}
		ns, _ := s.Body[0].(string)
		key, _ := s.Body[1].(string)
		v, ok := s.Body[2].(dbus.Variant)
		if !ok {
			return
		}
		if ns != appearanceNS {
			key = ns + "/" + key // apply's other namespaces
		}
		if key == kdeColorScheme {
			reread()
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if a.apply(key, v) {
			f(a)
		}
	})
}

// Plasma's color scheme's name (the portal says when it changes), and
// its "palette changed" (KGlobalSettings.notifyChange, change type 0),
// sent when a scheme's applied or the one in use is edited.
const (
	kdeColorScheme    = kdeNS + "General/ColorScheme"
	kdeGlobalSettings = "org.kde.KGlobalSettings"
	paletteSettle     = 300 * time.Millisecond
)

// paletteChanged reports whether s is Plasma's "palette changed".
func paletteChanged(s *dbus.Signal) bool {
	if s.Name != kdeGlobalSettings+".notifyChange" || len(s.Body) < 1 {
		return false
	}
	kind, ok := s.Body[0].(int32)
	return ok && kind == 0
}

// Theme is base in the desktop's colors and fonts, where it has them:
// Plasma's color scheme; on GNOME, Adwaita's colors in its light or dark;
// on macOS, the Mac look's (its version's) in its light or dark;
// elsewhere base's colors with the desktop's accent. The fonts are the
// desktop's UI and monospace ones (Theme.Font and Theme.Mono, with their
// sizes); radii, metrics and transitions stay base's.
func (a Appearance) Theme(base *zp.Theme) zp.Theme {
	var t zp.Theme
	switch {
	case a.Palette.Complete():
		t = themeFrom(base, a.Palette, a.Accent)
	case strings.EqualFold(a.Desktop, "GNOME"):
		t = themeFrom(base, adwaita(a.Scheme == Dark), a.Accent)
	case a.Desktop == "macOS":
		t = macTheme(base, a.Scheme == Dark, a.Accent, a.mac)
	default:
		t = *base
		if a.Accent.A > 0 {
			t.Accent = a.Accent
		}
	}
	if a.Font.Family != "" {
		t.Font = a.Font.Family
		if px := a.Font.Px(); px > 0 {
			t.FontSize = px
		}
	}
	if a.Mono.Family != "" {
		t.Mono = a.Mono.Family
		if px := a.Mono.Px(); px > 0 {
			t.MonoSize = px
		}
	}
	return t
}

// Look is the stock look nearest the desktop's: Breeze-like on Plasma,
// GNOME-like on GNOME, on macOS its version's (zp.PlatformLook),
// zeropoint's own elsewhere. For a Theme's WithLook, when the app's
// asked to look like the desktop.
func (a Appearance) Look() zp.Look {
	switch strings.ToUpper(a.Desktop) {
	case "KDE":
		return zp.LookBreeze
	case "GNOME":
		return zp.LookGnome
	case "MACOS":
		return zp.PlatformLook()
	}
	return zp.LookZeropoint
}
