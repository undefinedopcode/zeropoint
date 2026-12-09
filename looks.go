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
	// LookZeropoint is zeropoint's own, Halo: soft, rounded controls
	// raised on hairline edges and light shadows, a glow round the
	// focused one, tinted selections, round window buttons and underlined
	// tabs.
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
	// LookTahoe is like macOS 26 (Tahoe): LookMac's controls, rounder:
	// capsule buttons, larger corners, flat accents, plain pop-up
	// chevrons.
	LookTahoe
	// LookClassic is zeropoint's earlier look: rounded, bordered controls;
	// square window buttons; tabs as buttons.
	LookClassic
)

// Looks are the stock looks, in order.
var Looks = []Look{LookZeropoint, LookClassic, LookMac, LookTahoe, LookWindows, LookGnome, LookBreeze}

var lookNames = [...]string{"zeropoint", "mac", "windows", "gnome", "breeze", "tahoe", "classic"}

var lookLabels = [...]string{"Halo", "macOS-like (Sequoia)", "Windows-like", "GNOME-like", "Breeze-like", "macOS-like (Tahoe)", "Zeropoint classic"}

// String is the look's name: "zeropoint" (Halo), "classic", "mac",
// "tahoe", "windows", "gnome", "breeze" (for settings files and flags;
// see ParseLook).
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

// ParseLook is the look named name (as String writes it, or "halo"; any
// case); ok is false for none.
func ParseLook(name string) (Look, bool) {
	if strings.EqualFold(name, "halo") {
		return LookZeropoint, true
	}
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
	winRound                   // round icon buttons; close red under the pointer
)

// lookSpec is a look's metrics.
type lookSpec struct {
	radius, controlRadius float32
	titleH                float32
	// toolbarH is a toolbar's height, standing in for the title bar
	// (0: titleH): Tahoe's toolbars are taller than its title bars.
	toolbarH    float32
	titleCenter bool
	titleBold   bool
	win         winStyle
	winGap      float32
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
	// mac: controls drawn as macOS's (macctl.go): push buttons with no
	// hover, hairline edges and soft shadows, the accent's default button.
	// tahoe: macOS 26's (macMetrics).
	mac, tahoe bool
	// halo: Halo's controls (halo.go): raised faces on hairline edges,
	// tinted tracks, a glow round the focused control.
	halo bool
}

var lookSpecs = [...]lookSpec{
	LookZeropoint: {
		radius: 16, controlRadius: 10, titleH: 44, titleCenter: true, titleBold: true, win: winRound, winGap: 4,
		buttonPad: [2]float32{8, 14}, fieldPad: [2]float32{9, 12}, ring: true, halo: true,
		check: 18, checkRadius: 6, switchW: 38, switchH: 22, knob: 18,
	},
	LookMac: {
		radius: 10, controlRadius: 6, titleH: 32, titleCenter: true, win: winTraffic, winGap: 8,
		buttons:   &ButtonLayout{Leading: []WindowButton{ButtonClose, ButtonMinimize, ButtonMaximize}},
		buttonPad: [2]float32{4, 14}, fieldPad: [2]float32{3, 6}, ring: true, mac: true,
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
	LookTahoe: {
		radius: 16, controlRadius: 8, titleH: 32, toolbarH: 52, titleCenter: true, win: winTraffic, winGap: 8,
		buttons:   &ButtonLayout{Leading: []WindowButton{ButtonClose, ButtonMinimize, ButtonMaximize}},
		buttonPad: [2]float32{4, 14}, fieldPad: [2]float32{4, 7}, ring: true, mac: true, tahoe: true,
		check: 14, checkRadius: 4, switchW: 38, switchH: 22, knob: 20,
	},
	LookClassic: {
		radius: 10, controlRadius: 6, titleH: 38, win: winIcons, winGap: 2,
		buttonPad: [2]float32{5, 12}, fieldPad: [2]float32{6, 9},
		check: 16, checkRadius: 4, switchW: 32, switchH: 18, knob: 14,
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

// ToolbarHeight is a toolbar's height in t's look, where it stands in for
// the title bar (ContentToolbar, a Shell's): Tahoe's are 52, its items
// glass; elsewhere the title bar's.
func (t *Theme) ToolbarHeight() float32 {
	if sp := t.spec(); sp.toolbarH > 0 {
		return sp.toolbarH
	}
	return t.spec().titleH
}

// focusRing styles a focused control in t's look: an accent border, or
// a glow round it. (Filled looks' controls are see-through, so a glow
// behind them would tint them: an accent border there.)
func (t *Theme) focusRing(s *Style) {
	sp := t.spec()
	if sp.halo { // an accent edge, and a glow round it
		s.BorderColor = t.Accent
		s.Shadows = append(s.Shadows[:len(s.Shadows):len(s.Shadows)], haloGlow(t))
		return
	}
	if !sp.ring || sp.filled {
		s.BorderColor = t.Accent
		return
	}
	s.Shadows = append(s.Shadows[:len(s.Shadows):len(s.Shadows)], Shadow{Spread: 3.5, Color: t.Accent.WithAlpha(0.5)})
}

// unringed takes focusRing away again, for a field inside another box
// (which shows the focus, or needn't): with no background of its own, a
// ring's shadow showed through it as a fill.
func unringed(s *Style) {
	s.BorderColor = Transparent
	s.Shadows = nil
}

// fill is a filled look's tint for a control's background: the text's
// color, faint (a bit more under the pointer, more pressed).
func (t *Theme) fill(amount float32) Color { return t.Text.WithAlpha(amount) }

// lookColors are a look's stock colors, light and dark: the platform's
// own (macOS's system colors, Windows 11's, libadwaita's, Breeze's).
// Borders are the window mixed toward the text by border.
type lookColors struct {
	window, surface, titlebar, text, dim, accent, danger string
	border                                               float32
}

var lookPaletteMac = [2]lookColors{
	{window: "#ececec", surface: "#ffffff", titlebar: "#e3e3e3", text: "#262626", dim: "#86868b", accent: "#007aff", danger: "#ff3b30", border: 0.16},
	{window: "#262626", surface: "#323232", titlebar: "#303030", text: "#e5e5e5", dim: "#8e8e93", accent: "#0a84ff", danger: "#ff453a", border: 0.14},
}

// lookPaletteTahoe is macOS 26's: a white window (#1e1e1e in the dark),
// labels black or white at 85% and 50–55%, separators at 10%.
var lookPaletteTahoe = [2]lookColors{
	{window: "#ffffff", surface: "#ffffff", titlebar: "#ffffff", text: "#262626", dim: "#808080", accent: "#007aff", danger: "#ff383c", border: 0.1},
	{window: "#1e1e1e", surface: "#282828", titlebar: "#1e1e1e", text: "#dddddd", dim: "#9a9a9a", accent: "#007aff", danger: "#ff4245", border: 0.12},
}

var lookPalettes = [...][2]lookColors{ // [light, dark]
	LookMac: lookPaletteMac,
	LookWindows: {
		{window: "#f3f3f3", surface: "#fbfbfb", titlebar: "#eeeeee", text: "#1b1b1b", dim: "#616161", accent: "#005fb8", danger: "#c42b1c", border: 0.13},
		{window: "#202020", surface: "#2d2d2d", titlebar: "#1c1c1c", text: "#ffffff", dim: "#a0a0a0", accent: "#60cdff", danger: "#c42b1c", border: 0.1},
	},
	LookGnome: {
		{window: "#fafafb", surface: "#ffffff", titlebar: "#ebebed", text: "#333338", dim: "#79797c", accent: "#3584e4", danger: "#e01b24", border: 0.15},
		{window: "#222226", surface: "#2e2e32", titlebar: "#2e2e32", text: "#ffffff", dim: "#a1a1a3", accent: "#3584e4", danger: "#c01c28", border: 0.12},
	},
	LookBreeze: {
		{window: "#eff0f1", surface: "#fcfcfc", titlebar: "#dee0e2", text: "#232629", dim: "#707d8a", accent: "#3daee9", danger: "#da4453", border: 0.2},
		{window: "#202326", surface: "#292c30", titlebar: "#272c31", text: "#fcfcfc", dim: "#a1a9b1", accent: "#3daee9", danger: "#da4453", border: 0.2},
	},
	LookTahoe: lookPaletteTahoe,
}

// Theme is the look in its platform's own colors, light or dark: macOS's,
// Windows 11's, libadwaita's, Breeze's (zeropoint's: DarkTheme and
// LightTheme; classic's, ClassicDarkTheme and ClassicLightTheme). Fonts
// and the rest are DarkTheme's.
func (l Look) Theme(dark bool) Theme {
	if l == LookClassic {
		if dark {
			return ClassicDarkTheme
		}
		return ClassicLightTheme
	}
	if l == LookZeropoint || int(l) >= len(lookPalettes) {
		if dark {
			return DarkTheme
		}
		return LightTheme
	}
	c := lookPalettes[l][0]
	if dark {
		c = lookPalettes[l][1]
	}
	t := DarkTheme
	t.Window, t.Surface, t.Titlebar = Hex(c.window), Hex(c.surface), Hex(c.titlebar)
	t.Text, t.TextDim, t.Accent, t.Danger = Hex(c.text), Hex(c.dim), Hex(c.accent), Hex(c.danger)
	t.Border = t.Window.Mix(t.Text, c.border)
	t.Overlays()
	return t.WithLook(l)
}

// macLookFor is the look for macOS version v ("26.1"): Tahoe from 26.
func macLookFor(v string) Look {
	major, _, _ := strings.Cut(v, ".")
	n := 0
	for _, c := range major {
		if c < '0' || c > '9' {
			return LookMac
		}
		n = n*10 + int(c-'0')
	}
	if n >= 26 {
		return LookTahoe
	}
	return LookMac
}
