package zeropoint

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// The window's chrome, in pieces an app can place itself: the window's
// buttons (WindowControls) wherever suits its layout (a sidebar's header,
// the end of a row of tabs), and elements that move the window when
// dragged (DragsWindow). With OwnTitlebar on its root, the window draws no
// title bar of its own, only the frame around the app's content. Which
// buttons go on which side is the desktop's (SetButtonLayout).

// WindowButton is one of a window's buttons.
type WindowButton int

const (
	ButtonMinimize WindowButton = iota
	ButtonMaximize
	ButtonClose
)

// ControlSide is a side of a title bar: the leading (left) or trailing
// (right) one.
type ControlSide int

const (
	Leading ControlSide = iota
	Trailing
)

// ButtonLayout is which window buttons go on each side of the title bar,
// in order.
type ButtonLayout struct {
	Leading, Trailing []WindowButton
}

// DefaultButtonLayout is minimize, maximize and close on the trailing
// side: the usual on Linux desktops, where none is said.
var DefaultButtonLayout = ButtonLayout{Trailing: []WindowButton{ButtonMinimize, ButtonMaximize, ButtonClose}}

// ParseButtonLayout reads GNOME's button-layout ("icon:minimize,maximize,
// close": the leading side's, a colon, the trailing side's), which Plasma
// also writes from its own. Names it doesn't draw (icon, appmenu,
// spacer, ...) are left out; ok is false for a string with no colon.
func ParseButtonLayout(s string) (l ButtonLayout, ok bool) {
	lead, trail, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return ButtonLayout{}, false
	}
	side := func(s string) []WindowButton {
		var out []WindowButton
		for _, name := range strings.Split(s, ",") {
			var b WindowButton
			switch strings.TrimSpace(name) {
			case "minimize":
				b = ButtonMinimize
			case "maximize":
				b = ButtonMaximize
			case "close":
				b = ButtonClose
			default:
				continue
			}
			out = append(out, b)
		}
		return out
	}
	return ButtonLayout{Leading: side(lead), Trailing: side(trail)}, true
}

// Side is the buttons on side s.
func (l ButtonLayout) Side(s ControlSide) []WindowButton {
	if s == Leading {
		return l.Leading
	}
	return l.Trailing
}

// SetButtonLayout sets which window buttons go on each side: the
// desktop's (desktop.Appearance's ButtonLayout), or the app's own (the
// close button leading, as macOS has it). The window's title bar and
// WindowControls follow it.
func (w *Window) SetButtonLayout(l ButtonLayout) {
	w.mu.Lock()
	w.buttons, w.buttonsSet, w.buttonsDirty = l, true, true
	w.mu.Unlock()
	w.app.sys.Wake()
}

// ButtonLayout is the window buttons' layout in use: for an app placing
// WindowControls, which side has which.
func (w *Window) ButtonLayout() ButtonLayout {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buttonLayout()
}

// buttonLayout is the layout set, or the default (under mu).
func (w *Window) buttonLayout() ButtonLayout {
	if !w.buttonsSet {
		return DefaultButtonLayout
	}
	return w.buttons
}

// winControls is a WindowControls element's: the side, and the theme
// its buttons are drawn in.
type winControls struct {
	side  ControlSide
	theme *Theme
}

// WindowControls is the window's buttons on one side of the title bar,
// as the button layout has them (none, if it puts none there), drawn in
// t's colors: to place in an app's own title bar (see OwnTitlebar), a
// sidebar's header or a row of tabs. They show nothing while the
// compositor draws the window's frame (it has its own buttons).
func WindowControls(t *Theme, side ControlSide) *El {
	e := Row().Gap(2).Align(Center).Shrink(0).widget("window-controls")
	e.winctl = &winControls{side: side, theme: t}
	return e
}

// DragsWindow makes the element's empty space (and its children that
// take no clicks) move the window when dragged, as a title bar does:
// double-clicking it maximizes the window, and right-clicking it opens
// the window menu. Its children that take clicks still get them.
func (e *El) DragsWindow() *El { e.dragsWindow = true; return e }

// OwnTitlebar, on the root given to Window.Show, has the window draw no
// title bar of its own: the app draws one (with WindowControls and
// DragsWindow), and its content fills the frame, inside the border,
// rounded corners and shadow. It does nothing while the compositor draws
// the frame (the compositor's title bar is there instead).
func (e *El) OwnTitlebar(on bool) *El { e.ownTitlebar = on; return e }

// fillControls gives the WindowControls elements in e (and the title
// bar, popovers and the rest under it) their buttons, as the window is
// now: maximized or not, and drawn by the compositor or not.
func (w *Window) fillControls(e *El, buttons ButtonLayout) {
	if e == nil {
		return
	}
	if c := e.winctl; c != nil {
		e.kids = nil
		if w.csd() {
			for _, b := range buttons.Side(c.side) {
				e.kids = append(e.kids, w.windowButton(c.theme, b))
			}
		}
		return
	}
	for _, k := range e.kids {
		w.fillControls(k, buttons)
	}
	w.fillControls(e.titlebar, buttons)
	w.fillControls(e.popover, buttons)
}

func (w *Window) windowButton(t *Theme, b WindowButton) *El {
	switch b {
	case ButtonMinimize:
		return IconButton(t, "zeropoint:minimize", iconWinMin).widget("window-button")
	case ButtonMaximize:
		icon := iconWinMax
		if w.state&platform.StateMaximized != 0 {
			icon = iconWinRestore
		}
		return IconButton(t, "zeropoint:maximize", icon).widget("window-button")
	}
	return IconButton(t, "zeropoint:close", iconWinClose).Hover(func(s *Style) {
		s.Background, s.Foreground = t.Danger, Hex("#ffffff")
	}).widget("window-button", "window-close")
}
