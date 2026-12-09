package desktop

import zp "github.com/undefinedopcode/zeropoint"

// An app's default: to look as the desktop does, and follow it.
//
//	a, _ := desktop.ReadAppearance()
//	t := a.AppTheme()
//	win := app.NewWindow(zp.WindowOptions{Theme: &t, NativeButtons: runtime.GOOS == "darwin"})
//	a.Apply(win)
//	desktop.WatchAppearance(func(a desktop.Appearance) {
//		a.Apply(win) // then rebuild what was built in the old theme
//	})
//
// On macOS 26 that's Tahoe, in AppKit's own colors read live, light or
// dark as the Mac is; a Shell in it is tinted by the wallpaper, as
// native windows are. On Plasma it's Breeze in its color scheme, on
// GNOME Adwaita's, elsewhere zeropoint's own in the desktop's accent;
// the desktop's fonts in each.

// Dark reports whether the desktop is dark: as it says, else as its
// color scheme is; with neither (or unread), yes.
func (a Appearance) Dark() bool {
	switch {
	case a.Scheme != NoPreference:
		return a.Scheme == Dark
	case a.Palette.Complete():
		t := a.Theme(&zp.DarkTheme)
		return !t.IsLight()
	}
	return true
}

// AppTheme is the theme of an app that looks as the desktop does: its
// nearest look (Look), light or dark as it is (Dark), in its colors
// and fonts (Theme).
func (a Appearance) AppTheme() zp.Theme {
	look := a.Look()
	base := look.Theme(a.Dark())
	return a.Theme(&base).WithLook(look)
}

// Apply gives windows the desktop's appearance: its AppTheme, its
// reduced motion, and its window buttons' layout. Elements built in the
// old theme keep its colors until rebuilt.
func (a Appearance) Apply(wins ...*zp.Window) {
	t := a.AppTheme()
	for _, w := range wins {
		if w == nil {
			continue
		}
		w.SetTheme(&t)
		w.SetReducedMotion(a.ReducedMotion)
		w.SetButtonLayout(a.Buttons())
	}
}

// DefaultTheme is the desktop's AppTheme as it is now: where its
// appearance can't be read, the platform's look, dark.
func DefaultTheme() zp.Theme {
	a, err := ReadAppearance()
	if err != nil {
		return zp.PlatformLook().Theme(true)
	}
	return a.AppTheme()
}
