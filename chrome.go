package zeropoint

import (
	"math"
	"slices"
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
// WindowControls, which side has which. It's the theme's look's, for a
// look with its own (macOS-like, Windows-like), else SetButtonLayout's.
func (w *Window) ButtonLayout() ButtonLayout {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buttonLayout()
}

// buttonLayout is the theme's look's order if it has one, else the
// layout set, or the default (under mu).
func (w *Window) buttonLayout() ButtonLayout {
	if w.nativeControls { // the system's, where it puts them
		return ButtonLayout{Leading: []WindowButton{ButtonClose, ButtonMinimize, ButtonMaximize}}
	}
	if own := lookSpecs[min(int(w.look), len(lookSpecs)-1)].buttons; own != nil {
		return *own
	}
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
		if w.decoration == platform.DecorationControls {
			w.nativeRoom(e, c)
			return
		}
		if w.csd() {
			for _, b := range buttons.Side(c.side) {
				e.kids = append(e.kids, w.windowButton(c.theme, b))
			}
		}
		sp := c.theme.spec()
		e.Gap(sp.winGap)
		switch {
		case sp.win == winTraffic && len(e.kids) > 0:
			e.HoverGroup().Padding(0, 6)
		case sp.win == winCaption && len(e.kids) > 0:
			// Across the bar's corner: its full height, past its padding.
			e.Self(Stretch)
			if c.side == Trailing {
				e.Margin(0, -6, 0, 0)
			} else {
				e.Margin(0, 0, 0, -6)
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
	maximized := w.state&platform.StateMaximized != 0
	id, icon := "zeropoint:close", iconWinClose
	switch b {
	case ButtonMinimize:
		id, icon = "zeropoint:minimize", iconWinMin
	case ButtonMaximize:
		id, icon = "zeropoint:maximize", iconWinMax
		if maximized {
			icon = iconWinRestore
		}
	}
	classes := []string{"window-button"}
	if b == ButtonClose {
		classes = append(classes, "window-close")
	}
	var e *El
	switch t.spec().win {
	case winTraffic:
		e = trafficLight(t, id, b, w.state&platform.StateActivated != 0)
	case winCaption:
		e = Row(Icon(icon, 16)).ID(id).W(Px(46)).Self(Stretch).Justify(Center).Align(Center).
			Fg(t.Text).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background = t.Hover }).
			Active(func(s *Style) { s.Background = t.Pressed })
		if b == ButtonClose {
			e.Hover(func(s *Style) { s.Background, s.Foreground = Hex("#c42b1c"), Hex("#ffffff") }).
				Active(func(s *Style) { s.Background = Hex("#c42b1c").Mix(Hex("#ffffff"), 0.15) })
		}
	case winCircle:
		e = Row(Icon(icon, 16)).ID(id).W(Px(24)).H(Px(24)).Radius(12).Justify(Center).Align(Center).
			Bg(t.fill(0.1)).Fg(t.Text).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background = t.fill(0.15) }).
			Active(func(s *Style) { s.Background = t.fill(0.3) })
	case winRound:
		e = Row(Icon(icon, 16)).ID(id).W(Px(28)).H(Px(28)).Radius(14).Justify(Center).Align(Center).
			Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
			Active(func(s *Style) { s.Background = t.Pressed })
		if b == ButtonClose {
			e.Hover(func(s *Style) { s.Background, s.Foreground = Hex("#d02f35"), white })
		}
	case winBreeze:
		if b != ButtonClose {
			icon = IconChevronDown
			if b == ButtonMaximize {
				icon = IconChevronUp
				if maximized {
					icon = iconWinRestore
				}
			}
		}
		e = Row(Icon(icon, 14)).ID(id).W(Px(18)).H(Px(18)).Radius(9).Justify(Center).Align(Center).
			Fg(t.Text).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background, s.Foreground = t.Text, t.Window }).
			Active(func(s *Style) { s.Background, s.Foreground = t.TextDim, t.Window })
		if b == ButtonClose {
			e.Hover(func(s *Style) { s.Background, s.Foreground = Hex("#da4453"), Hex("#ffffff") })
		}
	default:
		e = IconButton(t, id, icon)
		if b == ButtonClose {
			e.Hover(func(s *Style) { s.Background, s.Foreground = t.Danger, Hex("#ffffff") })
		}
	}
	return e.widget(classes...)
}

// The traffic lights' colors: close, minimize, maximize.
var trafficColors = map[WindowButton]Color{
	ButtonClose: Hex("#ff5f57"), ButtonMinimize: Hex("#febc2e"), ButtonMaximize: Hex("#28c840"),
}

var (
	iconTrafficClose = MustIcon(PathIcon(24, 3.5, "M7 7l10 10M17 7L7 17"))
	iconTrafficMin   = MustIcon(PathIcon(24, 3.5, "M5.5 12h13"))
	iconTrafficMax   = MustIcon(PathIcon(24, 3.5, "M12 5.5v13M5.5 12h13"))
)

// trafficLight is a macOS-like window button: a colored dot (grey while
// the window's inactive) whose symbol shows with the pointer over any of
// them.
func trafficLight(t *Theme, id string, b WindowButton, active bool) *El {
	c := trafficColors[b]
	if !active {
		c = t.TextDim.WithAlpha(0.45)
	}
	glyph := map[WindowButton]*IconImage{ButtonClose: iconTrafficClose, ButtonMinimize: iconTrafficMin, ButtonMaximize: iconTrafficMax}[b]
	sym := Icon(glyph, 8).Fg(Hex("#000000").WithAlpha(0.55)).Opacity(0).Transition(t.Transition).
		GroupHover(func(s *Style) { s.Opacity = 1 })
	return Row(sym).ID(id).W(Px(12)).H(Px(12)).Shrink(0).Radius(6).Justify(Center).Align(Center).
		Bg(c).Border(0.5, Hex("#000000").WithAlpha(0.18)).Cursor(CursorPointer).Transition(t.Transition).
		GroupHover(func(s *Style) { s.Background = trafficColors[b] }).
		Active(func(s *Style) { s.Background = trafficColors[b].Mix(Hex("#000000"), 0.2) })
}

// nativeRoom makes a WindowControls element room for the system's
// buttons (on the leading side; none on the trailing). In full screen
// the system shows them in a bar of its own: no room.
func (w *Window) nativeRoom(e *El, c *winControls) {
	cw, ch := 0, 0
	if c.side == Leading && w.state&platform.StateFullscreen == 0 {
		if w.ctlSize == [2]int{} {
			if nc, ok := w.native.(platform.NativeControls); ok {
				w.ctlSize[0], w.ctlSize[1] = nc.ControlsSize()
			}
		}
		cw, ch = w.ctlSize[0], w.ctlSize[1]
	}
	e.W(Px(float32(cw))).H(Px(float32(ch)))
	if cw > 0 {
		e.Margin(0, 6)
	}
}

// syncControls puts the system's buttons where the first leading
// WindowControls laid out (zeropoint's title bar's, or the app's), or
// hides them if there's none.
func (w *Window) syncControls() {
	nc, ok := w.native.(platform.NativeControls)
	if !ok || w.decoration != platform.DecorationControls || w.state&platform.StateFullscreen != 0 || w.tree == nil {
		return
	}
	var at *node
	w.tree.walk(func(n *node) bool {
		if c := n.el.winctl; c != nil && c.side == Leading && n.abs.W > 0 {
			at = n
		}
		return at == nil
	})
	want := [3]int{}
	if at != nil {
		sc := w.scale
		want = [3]int{int(math.Round(float64(at.abs.X / sc))), int(math.Round(float64(at.abs.Y / sc))), 1}
	}
	if want != w.ctlPlaced {
		w.ctlPlaced = want
		nc.PlaceControls(want[0], want[1], want[2] == 1)
	}
	w.syncToolbar()
}

// syncToolbar gives the native window a toolbar while a Tahoe window shows
// one of its own (a ContentToolbar at its top), for the corners macOS 26
// gives windows with toolbars.
func (w *Window) syncToolbar() {
	tw, ok := w.native.(platform.ToolbarWindow)
	if !ok || w.tree == nil {
		return
	}
	want := 1
	if w.theme != nil && w.theme.spec().tahoe {
		w.tree.walk(func(n *node) bool {
			if n.abs.Y < 1 && n.abs.H > 0 && slices.Contains(n.el.classes, "content-toolbar") {
				want = 2
			}
			return want == 1
		})
	}
	if want != w.toolbarSet {
		w.toolbarSet = want
		tw.SetToolbar(want == 2)
	}
}
