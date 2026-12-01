package zeropoint

import "strings"

// Looks: the shape of a theme's controls and window chrome, apart from
// its colors. A look sets the radii, how big buttons, fields, check boxes
// and switches are and how they're drawn, the title bar's height and
// where its title sits, and the window buttons' style (and for some, their
// order). Any look goes with any colors: Theme.WithLook.

// Look is a stock look.
type Look uint8

const (
	// LookZeropoint is zeropoint's own: rounded, bordered controls; square
	// window buttons.
	LookZeropoint Look = iota
	// LookMac is macOS-like: rounder controls, a glow round the focused
	// one, a slim title bar with the title centered and the traffic
	// lights on the leading side.
	LookMac
	// LookWindows is Windows-like (11): small radii; caption buttons
	// across the title bar's corner, minimize, maximize and close.
	LookWindows
	// LookGnome is GNOME-like (libadwaita): filled controls with no
	// borders, a tall header bar with a bold centered title, round window
	// buttons.
	LookGnome
	// LookBreeze is Breeze-like (KDE Plasma): small radii, a centered
	// title, round window buttons that fill under the pointer.
	LookBreeze
)

// Looks are the stock looks, in order.
var Looks = []Look{LookZeropoint, LookMac, LookWindows, LookGnome, LookBreeze}

var lookNames = [...]string{"zeropoint", "mac", "windows", "gnome", "breeze"}

var lookLabels = [...]string{"Zeropoint", "macOS-like", "Windows-like", "GNOME-like", "Breeze-like"}

// String is the look's name: "zeropoint", "mac", "windows", "gnome",
// "breeze" (for settings files and flags; see ParseLook).
func (l Look) String() string {
	if int(l) < len(lookNames) {
		return lookNames[l]
	}
	return lookNames[0]
}

// Label is the look's name for people: "macOS-like".
func (l Look) Label() string {
	if int(l) < len(lookLabels) {
		return lookLabels[l]
	}
	return lookLabels[0]
}

// ParseLook is the look named name (as String writes it, any case); ok
// is false for none.
func ParseLook(name string) (Look, bool) {
	for i, n := range lookNames {
		if strings.EqualFold(name, n) {
			return Look(i), true
		}
	}
	return LookZeropoint, false
}

// winStyle is how a look draws the window buttons.
type winStyle uint8

const (
	winIcons   winStyle = iota // icon buttons; close red under the pointer
	winTraffic                 // colored dots, symbols with the pointer over the group
	winCaption                 // wide flat buttons filling the bar's height, at its edge
	winCircle                  // grey discs
	winBreeze                  // symbols that fill to discs under the pointer
)

// lookSpec is a look's metrics.
type lookSpec struct {
	radius, controlRadius float32
	titleH                float32
	titleCenter           bool
	titleBold             bool
	win                   winStyle
	winGap                float32
	// buttons is the look's own window button order, nil to keep the
	// desktop's.
	buttons *ButtonLayout
	// Push buttons' and fields' padding (vertical, horizontal).
	buttonPad, fieldPad [2]float32
	// filled: buttons and fields are tinted, with no borders (libadwaita).
	filled bool
	// ring: the focused control has a glow round it, not an accent border
	// (not for filled looks).
	ring bool
	// A check box's size and corner radius.
	check, checkRadius float32
	// A switch's track and knob; hollowOff: off, it's an outline with a
	// smaller dark knob (Fluent).
	switchW, switchH, knob float32
	hollowOff              bool
}

var lookSpecs = [...]lookSpec{
	LookZeropoint: {
		radius: 10, controlRadius: 6, titleH: 38, win: winIcons, winGap: 2,
		buttonPad: [2]float32{5, 12}, fieldPad: [2]float32{6, 9},
		check: 16, checkRadius: 4, switchW: 32, switchH: 18, knob: 14,
	},
	LookMac: {
		radius: 12, controlRadius: 8, titleH: 32, titleCenter: true, win: winTraffic, winGap: 8,
		buttons:   &ButtonLayout{Leading: []WindowButton{ButtonClose, ButtonMinimize, ButtonMaximize}},
		buttonPad: [2]float32{4, 14}, fieldPad: [2]float32{5, 8}, ring: true,
		check: 15, checkRadius: 4, switchW: 38, switchH: 22, knob: 20,
	},
	LookWindows: {
		radius: 8, controlRadius: 4, titleH: 32, win: winCaption,
		buttons:   &ButtonLayout{Trailing: []WindowButton{ButtonMinimize, ButtonMaximize, ButtonClose}},
		buttonPad: [2]float32{6, 12}, fieldPad: [2]float32{6, 10},
		check: 18, checkRadius: 4, switchW: 40, switchH: 20, knob: 12, hollowOff: true,
	},
	LookGnome: {
		radius: 12, controlRadius: 9, titleH: 46, titleCenter: true, titleBold: true, win: winCircle, winGap: 12,
		buttonPad: [2]float32{8, 16}, fieldPad: [2]float32{8, 10}, filled: true,
		check: 16, checkRadius: 5, switchW: 46, switchH: 26, knob: 22,
	},
	LookBreeze: {
		radius: 6, controlRadius: 4, titleH: 32, titleCenter: true, win: winBreeze, winGap: 6,
		buttonPad: [2]float32{5, 10}, fieldPad: [2]float32{5, 7},
		check: 16, checkRadius: 3, switchW: 36, switchH: 18, knob: 18,
	},
}

// WithLook is t in look l: its radii the look's, and the controls and
// chrome built with it in the look's shapes. Its colors stay t's.
func (t Theme) WithLook(l Look) Theme {
	if int(l) >= len(lookSpecs) {
		l = LookZeropoint
	}
	sp := &lookSpecs[l]
	t.Look, t.Radius, t.ControlRadius = l, sp.radius, sp.controlRadius
	return t
}

// spec is t's look's metrics.
func (t *Theme) spec() *lookSpec {
	if t == nil || int(t.Look) >= len(lookSpecs) {
		return &lookSpecs[0]
	}
	return &lookSpecs[t.Look]
}

// TitleHeight is the title bar's height in t's look: for an app's own
// title bar or a toolbar standing in for one.
func (t *Theme) TitleHeight() float32 { return t.spec().titleH }

// focusRing styles a focused control in t's look: an accent border, or
// a glow round it. (Filled looks' controls are see-through, so a glow
// behind them would tint them: an accent border there.)
func (t *Theme) focusRing(s *Style) {
	if sp := t.spec(); !sp.ring || sp.filled {
		s.BorderColor = t.Accent
		return
	}
	s.Shadows = append(s.Shadows[:len(s.Shadows):len(s.Shadows)], Shadow{Spread: 3, Color: t.Accent.WithAlpha(0.45)})
}

// fill is a filled look's tint for a control's background: the text's
// color, faint (a bit more under the pointer, more pressed).
func (t *Theme) fill(amount float32) Color { return t.Text.WithAlpha(amount) }
