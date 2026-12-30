package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/icon"

// IconImage is a monochrome vector icon, drawn in the element's
// foreground colour at whatever size it's given. Make one from SVG
// (SVGIcon) or path data (PathIcon), once, and reuse it: icons are cached
// per IconImage and pixel size.
type IconImage struct{ ic *icon.Icon }

// SVGIcon reads a monochrome SVG icon: path, circle, ellipse, rect, line,
// polyline and polygon elements, with fill, stroke, stroke-width,
// stroke-linecap and fill-rule. Colours are ignored (the icon takes the
// element's foreground), and so are transforms. Line icon sets' SVGs
// (stroked, 24×24) can be pasted in as they are.
func SVGIcon(svg string) (*IconImage, error) {
	ic, err := icon.ParseSVG(svg)
	if err != nil {
		return nil, err
	}
	return &IconImage{ic}, nil
}

// PathIcon makes an icon from SVG path data in a size×size view box:
// stroked with round caps and joins if stroke > 0, else filled.
func PathIcon(size, stroke float64, d ...string) (*IconImage, error) {
	ic, err := icon.Paths(size, stroke, d...)
	if err != nil {
		return nil, err
	}
	return &IconImage{ic}, nil
}

// MustIcon panics if err isn't nil; for icons defined in package
// variables.
func MustIcon(ic *IconImage, err error) *IconImage {
	if err != nil {
		panic(err)
	}
	return ic
}

// Icon is an element showing img, size logical pixels square, in the
// foreground colour.
func Icon(img *IconImage, size float32) *El {
	e := box(false, nil).W(Px(size)).H(Px(size)).Shrink(0)
	e.icon = img
	return e
}

func line(d ...string) *IconImage { return MustIcon(PathIcon(24, 2, d...)) }

// Built-in icons: 24×24, 2px strokes.
var (
	IconClose = line("M6 6l12 12M18 6L6 18")
	// IconShift is the Shift key's hollow arrow, as macOS draws ⇧ (which
	// fonts draw thin): chords' labels show it in its place.
	IconShift = line("M8 20v-7H4l8-9 8 9h-4v7z")
	IconMenu  = line("M4 7h16M4 12h16M4 17h16")
	// IconSpeaker is a speaker sounding; IconMuted one struck through.
	IconSpeaker      = line("M4 9h4l5-4v14l-5-4H4z", "M16.5 8.5a5 5 0 0 1 0 7", "M19 6a8.5 8.5 0 0 1 0 12")
	IconMuted        = line("M4 9h4l5-4v14l-5-4H4z", "M16 9l6 6M22 9l-6 6")
	IconPin          = line("M9 4h6l-1 6 3 3v2H7v-2l3-3-1-6z", "M12 15v5")
	IconPlus         = line("M12 5v14M5 12h14")
	IconMinus        = line("M5 12h14")
	IconCheck        = line("M5 12.5l4.5 4.5L19 7.5")
	IconChevronLeft  = line("M15 6l-6 6 6 6")
	IconChevronRight = line("M9 6l6 6-6 6")
	IconChevronUp    = line("M6 15l6-6 6 6")
	IconChevronDown  = line("M6 9l6 6 6-6")
	// IconUpDown is a pop-up's indicator on macOS: a chevron up over one down.
	IconUpDown    = line("M8 9.5l4-4 4 4", "M8 14.5l4 4 4-4")
	IconSearch    = line("M10.5 4a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13z", "M20 20l-4.8-4.8")
	IconSidebar   = line("M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "M9 4v16")
	IconColumns   = line("M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "M12 4v16")
	IconReset     = line("M3 12a9 9 0 1 0 2.6-6.4L3 8", "M3 3v5h5")
	IconInspector = line("M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "M15 4v16")
	IconMore      = line("M5 10.8a1.2 1.2 0 1 1 0 2.4 1.2 1.2 0 0 1 0-2.4z", "M12 10.8a1.2 1.2 0 1 1 0 2.4 1.2 1.2 0 0 1 0-2.4z", "M19 10.8a1.2 1.2 0 1 1 0 2.4 1.2 1.2 0 0 1 0-2.4z")
	IconInfo      = line("M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18z", "M12 11v6", "M12 7.5v.5")
	IconWarning   = line("M10.3 4.2L2.6 18a2 2 0 0 0 1.7 3h15.4a2 2 0 0 0 1.7-3L13.7 4.2a2 2 0 0 0-3.4 0z", "M12 9.5v4.5", "M12 17.5v.5")
	IconRows      = line("M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "M3 12h18")
	IconFolder    = line("M4 5h5l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 1-2z")
	IconFile      = line("M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z", "M14 3v5h5")
	IconCopy      = line("M9 9h9a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H11a2 2 0 0 1-2-2z", "M5 15a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2")

	// Window controls: thinner, as title bars draw them.
	iconWinMin     = MustIcon(PathIcon(24, 1.5, "M6 12h12"))
	iconWinMax     = MustIcon(PathIcon(24, 1.5, "M6.5 6.5h11v11h-11z"))
	iconWinRestore = MustIcon(PathIcon(24, 1.5, "M6.5 9.5h8v8h-8z", "M9.5 9.5v-3h8v8h-3"))
	iconWinClose   = MustIcon(PathIcon(24, 1.5, "M7 7l10 10M17 7L7 17"))
)
