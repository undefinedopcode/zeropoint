package zeropoint

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Color is a straight-alpha sRGB color with components from 0 to 1.
type Color struct{ R, G, B, A float32 }

// RGB makes an opaque color from 0..255 components.
func RGB(r, g, b uint8) Color { return Color{float32(r) / 255, float32(g) / 255, float32(b) / 255, 1} }

// RGBA makes a color from 0..255 components and an alpha from 0 to 1.
func RGBA(r, g, b uint8, a float32) Color {
	c := RGB(r, g, b)
	c.A = a
	return c
}

// Hex parses "#rgb", "#rrggbb" or "#rrggbbaa"; it panics on malformed
// input, as colors are almost always constants.
func Hex(s string) Color {
	h := strings.TrimPrefix(s, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) == 6 {
		h += "ff"
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if len(h) != 8 || err != nil {
		panic(fmt.Sprintf("zeropoint: bad color %q", s))
	}
	return RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), float32(v&0xff)/255)
}

// WithAlpha is c with alpha a.
func (c Color) WithAlpha(a float32) Color { c.A = a; return c }

// Mix is c moved fraction t of the way to o.
func (c Color) Mix(o Color, t float32) Color {
	return Color{c.R + (o.R-c.R)*t, c.G + (o.G-c.G)*t, c.B + (o.B-c.B)*t, c.A + (o.A-c.A)*t}
}

func (c Color) r() render.Color { return render.Color(c) }

// Transparent is no color.
var Transparent = Color{}

// Dim is a length: Auto, Px or Pct.
type Dim struct {
	kind layout.DimKind
	v    float32
}

// Auto sizes to content or stretches, as CSS's auto.
var Auto = Dim{}

// Px is a length in logical pixels.
func Px(v float32) Dim { return Dim{layout.DimLength, v} }

// Pct is a percentage (0..100) of the parent's size.
func Pct(v float32) Dim { return Dim{layout.DimPercent, v / 100} }

// layoutDims are the animatable sizes, in a fixed order.
func (s *Style) layoutDims() [6]*Dim {
	return [6]*Dim{&s.Width, &s.Height, &s.MinW, &s.MinH, &s.MaxW, &s.MaxH}
}

func (d Dim) layout(scale float32) layout.Dimension {
	if d.kind == layout.DimLength {
		return layout.Length(d.v * scale)
	}
	return layout.Dimension{Kind: d.kind, Value: d.v}
}

// Track sizes a grid row or column: Fr, TrackPx, TrackPct or TrackAuto.
type Track struct {
	kind layout.TrackKind
	v    float32
}

func Fr(v float32) Track       { return Track{layout.TrackFr, v} }
func TrackPx(v float32) Track  { return Track{layout.TrackLength, v} }
func TrackPct(v float32) Track { return Track{layout.TrackPercent, v / 100} }

var TrackAuto = Track{kind: layout.TrackAuto}

// Edges are per-side sizes in logical pixels.
type Edges struct{ Top, Right, Bottom, Left float32 }

// edges follows CSS shorthand: 1 value for all sides, 2 for vertical and
// horizontal, 4 for top, right, bottom, left.
func edges(v []float32) Edges {
	switch len(v) {
	case 1:
		return Edges{v[0], v[0], v[0], v[0]}
	case 2:
		return Edges{v[0], v[1], v[0], v[1]}
	case 4:
		return Edges{v[0], v[1], v[2], v[3]}
	}
	return Edges{}
}

func (e Edges) layout(scale, extra float32) layout.Edges {
	return layout.Edges{
		Left: (e.Left + extra) * scale, Right: (e.Right + extra) * scale,
		Top: (e.Top + extra) * scale, Bottom: (e.Bottom + extra) * scale,
	}
}

// Shadow is a CSS-style box shadow.
type Shadow struct {
	X, Y   float32 // offset
	Blur   float32 // blur radius (twice the gaussian's standard deviation)
	Spread float32
	Color  Color
	// Inset casts it inside the box, from its edges (CSS's inset): a
	// field's sunken top, an inner highlight. It's drawn over the
	// background, under the content.
	Inset bool
}

// apply has f, a state's style or a style sheet's, change s. A gradient's
// Background changed alone is a flat fill of the new color: what set it
// needn't know there was a gradient. A gradient border's BorderColor, too.
func (s *Style) apply(f func(*Style)) {
	bg, to := s.Background, s.BackgroundTo
	border, stops := s.BorderColor, s.BorderStops
	f(s)
	if s.BorderStopN > 0 && s.BorderColor != border && s.BorderStops == stops {
		s.BorderStopN = 0
	}
	if s.BgGradient && s.Background != bg && s.BackgroundTo == to {
		s.BackgroundTo = s.Background
	}
}

// bottom is the background's color at the bottom: BackgroundTo, or with
// no gradient, Background.
func (s *Style) bottom() Color {
	if s.BgGradient {
		return s.BackgroundTo
	}
	return s.Background
}

// Alignment, as CSS align-items / justify-content.
type Alignment uint8

const (
	Start Alignment = iota
	Center
	End
	Stretch
	SpaceBetween
	SpaceAround
	SpaceEvenly
)

// Cursor is a pointer shape.
type Cursor uint32

const (
	CursorDefault Cursor = iota
	CursorPointer
	CursorText
	CursorMove
	CursorResizeCol
	CursorResizeRow
	CursorResizeNWSE // a corner's: top left to bottom right
	CursorResizeNESW // top right to bottom left
	CursorContextMenu
	CursorHelp
	CursorProgress
	CursorWait
	CursorCell
	CursorCrosshair
	CursorVerticalText
	CursorAlias
	CursorCopy
	CursorNoDrop
	CursorNotAllowed
	CursorGrab
	CursorGrabbing
	CursorAllScroll
	CursorZoomIn
	CursorZoomOut
	CursorResizeEW
	CursorResizeNS
	CursorResizeN
	CursorResizeS
	CursorResizeE
	CursorResizeW
	CursorResizeNE
	CursorResizeNW
	CursorResizeSE
	CursorResizeSW
	CursorNone // hidden
)

// Style is an element's appearance and layout. Elements are styled with
// El's chained methods; Hover and Active take functions that adjust a
// copy of the style.
type Style struct {
	// Layout.
	Column    bool // flex direction: column instead of row
	Grid      bool
	Wrap      bool
	Gap       float32
	Align     Alignment // cross axis (align-items); Stretch by default
	Justify   Alignment // main axis (justify-content)
	Grow      float32
	Shrink    float32
	Basis     Dim
	Width     Dim
	Height    Dim
	MinW      Dim
	MinH      Dim
	MaxW      Dim
	MaxH      Dim
	Padding   Edges
	Margin    Edges
	Columns   []Track
	Rows      []Track
	ColSpan   int
	RowSpan   int
	Hidden    bool
	Collapse  int  // the order it goes in when its row hasn't room (El.Collapse)
	Invisible bool // laid out but not drawn, and inert (see El.Invisible)
	Clip      bool // clip children to the (rounded) padding box
	Inert     bool // no hit testing or focus for the element and its children
	Self      Alignment
	SelfSet   bool
	SelfX     Alignment // horizontally in a Grid or Stack, if SelfXSet
	SelfXSet  bool
	Cursor    Cursor
	CursorOn  bool

	// Paint.
	Background  Color
	BorderWidth float32
	BorderColor Color
	Radius      [4]float32 // top left, top right, bottom right, bottom left
	// A gradient border (BorderGradient): BorderStopN colors, at
	// BorderAngle (radians); BorderColor is the first.
	BorderStops [3]Color
	BorderStopN uint8
	BorderAngle float32
	// A gradient background (BgGradient): Background at the top to
	// BackgroundTo at the bottom.
	BackgroundTo Color
	BgGradient   bool
	// Dim darkens the element's content with DimColor (black by default)
	// at this alpha, over its children.
	Dim      float32
	DimColor Color
	// Saturation and Brightness change the element and its content's
	// colors, 1 as they are (Saturation 0 is grey). Anything else draws it
	// in an offscreen layer every frame it changes: a full pass, so use
	// them where it's worth it.
	Saturation, Brightness float32
	Shadows                []Shadow
	Opacity                float32 // 1 is opaque; elements start at 1
	TranslateX             float32 // offsets from the laid-out position
	TranslateY             float32
	Scale                  float32 // drawn scaled about the centre; 1 is natural size
	// BackdropBlur blurs what's behind the element (by this standard
	// deviation, logical pixels), for frosted translucent surfaces.
	BackdropBlur float32
	// Glass has the windowing system blur what's behind the window under
	// the element (El.Glass).
	Glass Material
	// GlassFallback is drawn as the background where there's no glass.
	GlassFallback Color
	// Fade fades the background (not the border or content) out linearly
	// to transparent at a side: 0 for none, else the Side plus one.
	Fade uint8

	// Text, inherited by descendants when unset (zero).
	Foreground Color
	Font       string // family; "sans-serif", "monospace", or a name
	FontSize   float32
	Bold       bool
	// Text wrapping: text wraps to its box by default. NoWrap keeps each
	// line whole; Ellipsis cuts a NoWrap line that doesn't fit with "…";
	// MaxLines keeps at most that many lines (with Ellipsis, the last ends
	// in "…").
	NoWrap     bool
	Ellipsis   bool
	MaxLines   int
	Underline  bool    // a line under the text
	TextCenter bool    // each line centred in the box
	LineHeight float32 // lines spaced this many times their height (0: as the fonts say)

	// Transition animates Background, BorderColor, Foreground, Opacity
	// and Translate changes (from hover, active, focus, Enter or a new
	// tree) over this duration.
	Transition time.Duration
	// LayoutTransition animates changes to W, H, MinW, MinH, MaxW, MaxH,
	// Gap and Grow, laying out again each frame so the element and its
	// neighbours move smoothly. A size animates only between values of the
	// same unit (Px to Px, Pct to Pct); others change at once. The window
	// resizing doesn't animate anything: only the style values do.
	LayoutTransition time.Duration
}

func newStyle() Style {
	return Style{Shrink: 1, Opacity: 1, Scale: 1, Align: Stretch, Saturation: 1, Brightness: 1}
}

func align(a Alignment) layout.Align {
	switch a {
	case Center:
		return layout.AlignCenter
	case End:
		return layout.AlignFlexEnd
	case Stretch:
		return layout.AlignStretch
	}
	return layout.AlignFlexStart
}

func justify(a Alignment) layout.Content {
	switch a {
	case Center:
		return layout.ContentCenter
	case End:
		return layout.ContentFlexEnd
	case Stretch:
		return layout.ContentStretch
	case SpaceBetween:
		return layout.ContentSpaceBetween
	case SpaceAround:
		return layout.ContentSpaceAround
	case SpaceEvenly:
		return layout.ContentSpaceEvenly
	}
	return layout.ContentFlexStart
}

func tracks(ts []Track, scale float32) []layout.Track {
	out := make([]layout.Track, len(ts))
	for i, t := range ts {
		v := t.v
		if t.kind == layout.TrackLength {
			v *= scale
		}
		out[i] = layout.Track{Kind: t.kind, Value: v}
	}
	return out
}

// layout converts to the layout engine's style in physical pixels. The
// border is laid out as extra padding.
func (s *Style) layout(scale float32) layout.Style {
	l := layout.NewStyle()
	if s.Column {
		l.Direction = layout.Column
	}
	if s.Grid {
		l.Display = layout.Grid
		l.Columns, l.Rows = tracks(s.Columns, scale), tracks(s.Rows, scale)
	}
	if s.Hidden {
		l.Display = layout.None
	}
	l.Collapse = s.Collapse
	l.Wrap = s.Wrap
	l.Gap = [2]float32{s.Gap * scale, s.Gap * scale}
	l.AlignItems = align(s.Align)
	l.JustifyContent = justify(s.Justify)
	l.Grow, l.Shrink = s.Grow, s.Shrink
	l.Basis = s.Basis.layout(scale)
	l.Size = [2]layout.Dimension{s.Width.layout(scale), s.Height.layout(scale)}
	l.MinSize = [2]layout.Dimension{s.MinW.layout(scale), s.MinH.layout(scale)}
	l.MaxSize = [2]layout.Dimension{s.MaxW.layout(scale), s.MaxH.layout(scale)}
	l.Padding = s.Padding.layout(scale, s.BorderWidth)
	l.Margin = s.Margin.layout(scale, 0)
	if s.ColSpan > 1 {
		l.Column.Span = s.ColSpan
	}
	if s.RowSpan > 1 {
		l.Row.Span = s.RowSpan
	}
	if s.Clip {
		l.Overflow = [2]layout.Overflow{layout.Hidden, layout.Hidden}
	}
	if s.SelfSet {
		l.AlignSelf, l.JustifySelf = align(s.Self), align(s.Self)
	}
	if s.SelfXSet {
		l.JustifySelf = align(s.SelfX)
	}
	return l
}
