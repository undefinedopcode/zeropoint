// Package style is the web engine's cascade: which declarations apply to
// each element, and the values they compute to, in CSS pixels. Layout
// reads the computed styles; features later stages lay out or paint
// (grid templates, transforms, gradients, animations) are kept as tokens
// for those stages to parse.
package style

import (
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Style is an element's (or pseudo-element's) computed style.
type Style struct {
	Inherited
	Reset
	// measured: a value went by a font's measures (FontsCame).
	measured bool
	saw      sight // what else its values went by (saw.go)
	refs     refs  // the custom properties they, and its pseudo-elements', read (refs.go)
}

// Inherited are the inherited properties: a child starts with its
// parent's.
type Inherited struct {
	// SaidInh are the inherited said properties' computed values
	// (said.go), interned.
	SaidInh        [nSaidInh]uint16
	Color          Color
	Font           Font
	ScrollbarColor ScrollbarColor
	// ImageRendering and SkipInk are image-rendering's and
	// text-decoration-skip-ink's.
	ImageRendering, SkipInk string
	// UserSelect is user-select ("": auto).
	UserSelect string
	// TextOrientation is text-orientation (kept as said).
	TextOrientation string
	// Standing is how text stands in a vertical line, where the layout
	// has it in one ("": it isn't, or it's all on its side; else
	// "mixed" or "upright").
	Standing string
	// InterpolateSize is interpolate-size ("": numeric-only).
	InterpolateSize string
	// ImageOrientation is image-orientation ("": from-image; "none": a
	// photo isn't turned as its EXIF says).
	ImageOrientation string
	// Zoom is the effective zoom (its own zoom times its parent's; 0 is
	// 1): lengths in absolute units and images' natural sizes are
	// multiplied by it.
	Zoom float32
	// LineHeight is normal, a number (times the font size) or a length.
	LineHeight LineHeight

	TextAlign     string // start end left right center justify match-parent
	TextAlignLast string
	TextIndent    Length
	IndentHangs   bool   // text-indent: hanging: all lines but those it says
	IndentEach    bool   // each-line: after forced breaks too
	TextTransform string // none capitalize uppercase lowercase full-width
	LetterSpacing float32
	WordSpacing   float32
	LetterPct     Length // the spacings with a percentage (of the font size)
	WordPct       Length
	// WhiteSpaceCollapse is collapse, preserve, preserve-breaks,
	// preserve-spaces or break-spaces; TextWrap wrap, nowrap, balance,
	// pretty or stable.
	WhiteSpaceCollapse string
	TextWrap           string
	// TextWrapStyle is text-wrap-style ("" auto); TextWrap has it too
	// when the mode wraps (balance, pretty).
	TextWrapStyle         string
	WordBreak             string // normal break-all keep-all break-word
	OverflowWrap          string // normal anywhere break-word
	Hyphens               string
	TabSize               float32 // in spaces (or px if TabSizePx)
	TabSizePx             bool
	Direction             string // ltr rtl
	WritingMode           string
	TextShadow            []Shadow
	TextUnderlineOffset   Length
	TextUnderlinePosition string

	Visibility    string // visible hidden collapse
	Cursor        string
	PointerEvents string // auto, none (or SVG's keywords, as auto)

	ListStyleType     string // a keyword, or a quoted string's text with ListStyleString
	ListStyleString   bool
	ListStyle         *CounterStyle // the keyword's (nil: none, or a string)
	ListStylePosition string
	ListStyleImage    *Image
	Quotes            []string // open, close pairs; nil for auto

	BorderCollapse bool
	BorderSpacing  [2]float32
	CaptionSide    string
	EmptyCells     string

	ColorScheme string // normal, light, dark, "light dark"
	Dark        bool   // the scheme it's in is the dark one
	AccentColor *Color
	// CursorImages is what comes before cursor's keyword, computed.
	CursorImages string
	// CursorPics are those pictures, the first that can be shown is.
	CursorPics []CursorPic
	CaretColor *Color
	// FillColor is -webkit-text-fill-color, when set.
	FillColor *Color
	// TextStroke and TextStrokeColor (nil: currentcolor) are
	// -webkit-text-stroke's.
	TextStroke      float32
	TextStrokeColor *Color
	Emphasis        Emphasis

	// Custom are the custom properties, var() already substituted.
	Custom *Customs
	// SVG are SVG's paint properties (fill, stroke…) where something set
	// them, by name, as CSS text: what an inline <svg> is drawn with. Not
	// changed in place: a change makes a new map.
	SVG map[string]string
}

// Reset are the properties that aren't inherited: each element starts
// from their initial values.
type Reset struct {
	// ZoomOwn is zoom's value (0: normal).
	ZoomOwn float32
	// ScrollMargin and ScrollPadding are scroll-margin's and
	// scroll-padding's (top right bottom left; padding auto or a length
	// or percentage); SnapType, SnapAlign (block, inline: "" for none)
	// and SnapStop the scroll-snap properties'.
	ScrollMargin  [4]float32
	ScrollPadding [4]Length
	SnapType      SnapType
	SnapAlign     [2]string
	SnapStop      bool
	Multicol      Multicol
	Rules         *GapRules // gap decorations (nil: none)
	// ScrollbarWidth (auto, thin, none), ScrollbarGutter and Overscroll
	// (overscroll-behavior across and down) are those properties'.
	ScrollbarWidth, ScrollbarGutter string
	Overscroll                      [2]string
	Breaks                          Breaks
	Display                         Display
	// WasInline: an out-of-flow box's display was inline-level before
	// it was made a block, so its static position is on its line (a
	// block's starts a line of its own).
	WasInline   bool
	Position    string // static relative absolute fixed sticky
	UnicodeBidi string // normal embed isolate bidi-override isolate-override plaintext ("": normal)
	Float       string // none left right (inline-start, inline-end resolved)
	Clear       string // none left right both

	BoxSizing string // content-box border-box
	// Margin, Padding, Border and Inset are top, right, bottom, left.
	Margin  [4]Length
	Padding [4]Length
	Border  [4]BorderSide
	Inset   [4]Length
	// Radius are the top-left, top-right, bottom-right and bottom-left
	// corners' horizontal and vertical radii.
	Radius [4][2]Length

	Width, Height       Length
	MinWidth, MinHeight Length
	MaxWidth, MaxHeight Length
	AspectRatio         float32 // width/height; 0 for auto
	AspectAuto          bool    // "auto 16 / 9": a picture's own comes first, and it's of the content box

	OverflowX, OverflowY string // visible hidden clip scroll auto
	// OverflowClip marks the axes (bit 0 x, 1 y) whose clip is used as
	// hidden beside a scrolling one: it computes as clip.
	OverflowClip  uint8
	TextOverflow  string // clip, ellipsis, or a string after a quote
	LineClamp     int
	ZIndex        int
	ZAuto         bool
	Opacity       float32
	VerticalAlign VerticalAlign

	Background    Background
	BoxShadow     []Shadow
	Outline       BorderSide
	OutlineOffset float32

	TextDecoration TextDecoration

	// Flexbox and alignment.
	FlexDirection  string
	FlexWrap       string
	FlexLineCount  int
	FlexGrow       float32
	FlexShrink     float32
	FlexBasis      Length // auto, content (MaxContent), or a length
	BasisContent   bool   // flex-basis: content (FlexBasis is as max-content)
	Order          int
	JustifyContent string
	JustifyItems   string
	JustifySelf    string
	AlignContent   string
	AlignItems     string
	AlignSelf      string
	RowGap         Length // Normal or a length
	ColumnGap      Length
	// The old flexbox's properties, which only an old box (display:
	// -webkit-box) goes by, in place of the ones above.
	Box WebkitBox

	// Grid, kept as tokens for grid layout to read.
	GridTemplateColumns []css.Token
	GridTemplateRows    []css.Token
	GridTemplateAreas   []css.Token
	GridAutoColumns     []css.Token
	GridAutoRows        []css.Token
	GridAutoFlow        string
	GridColumnStart     []css.Token
	GridColumnEnd       []css.Token
	GridRowStart        []css.Token
	GridRowEnd          []css.Token
	// Grid is what they say, parsed (nil when all are initial).
	Grid *Grid

	// Multi-column.
	ColumnCount int // 0 for auto
	ColumnWidth Length
	// ColumnHeight is column-height (Auto: none).
	ColumnHeight Length

	TableLayout string // auto fixed

	// Content is generated content's: nil with ContentNone, or nil for
	// normal.
	Content          []ContentItem
	ContentNone      bool
	ContentAlt       string // its alternative text, as it's said (after a slash)
	AltItems         []ContentItem
	CounterReset     []Counter
	CounterIncrement []Counter
	CounterSet       []Counter

	ObjectFit      string
	ObjectPosition *[2]Length // (nil: 50% 50%)
	viewBox        *Shape     // object-view-box
	BorderShape    *BorderShape

	// Painting effects, parsed (nil: none) from the tokens below.
	// Mask is mask-image's layers (only position, size and repeat are
	// used; images' alpha masks the element).
	Mask       []BgLayer
	Transforms []TransformFn
	// VectorEffect is SVG's vector-effect.
	VectorEffect string
	Filters      []FilterFn
	Backdrops    []FilterFn // backdrop-filter's
	// ClipRect is clip: rect()'s sides, if it clips (from the border box's
	// top left; auto: the box's own edge).
	ClipRect *[4]Length
	// TransformOriginX, Y are transform-origin (in the border box), Z
	// its z offset (px).
	TransformOriginX, TransformOriginY Length
	TransformOriginZ                   float32
	// Perspective is perspective's distance (px; 0 for none), the
	// perspective its children's transforms are seen in from
	// PerspectiveOrigin (nil: the middle).
	Perspective       float32
	PerspectiveOrigin *[2]Length
	// Preserve3D is transform-style: preserve-3d (children share their
	// parent's 3D space); BackfaceHidden backface-visibility: hidden.
	Preserve3D, BackfaceHidden bool
	// TransformNone is that transform was said to be none: an SVG
	// element's transform attribute is passed over.
	TransformNone bool
	// TransformBox is transform-box ("": view-box, as it is for HTML).
	TransformBox string

	// Painting effects kept as tokens: later stages parse them.
	Transform       []css.Token
	TransformOrigin []css.Token
	Translate       []css.Token
	Rotate          []css.Token
	Scale           []css.Token
	Filter          []css.Token
	BackdropFilter  []css.Token
	Offset          *Offset  // the offset properties, nil as they are at first
	Outside         *Outside // shape-outside, nil for none
	OutsideMargin   Length   // shape-margin
	OutsideAlpha    float32  // shape-image-threshold
	ClipPath        []css.Token
	ClipShape       *Shape      // (computed from ClipPath, but for a url())
	Clip            []css.Token // clip: rect(), for absolutely positioned boxes
	MixBlendMode    string
	Isolation       string
	// Overlay is "auto" of what's in the top layer (it's not for a page
	// to set, only to transition).
	Overlay string

	Motion Motion
	// currentColors are the colour properties whose computed value is
	// currentcolor (a bit each, currentColorBit): their colour is the
	// element's color, and follows it without transitioning.
	currentColors uint32

	Appearance string
	// AuthorBox says the page styled the element's box itself: a
	// background, border or appearance of its own (not just on :hover
	// and the like). A form control the page styled keeps its look.
	AuthorBox         bool
	Resize            string
	ContentVisibility string
	ContainerType     string
	Contain           string
	TouchAction       string // (what it says: there's no touch scrolling to keep from)
	ScrollBehavior    string
	WillChange        bool
	// Raised: an animation or a transition of what makes a stacking
	// context (its opacity, say) makes it one, whatever it's at.
	Raised         bool
	WillChangeText string // what it says, for getComputedStyle

	// Anchor positioning (anchor.go), as computed values are written.
	AnchorName, AnchorScope, PositionAnchor, PositionArea      string
	PositionTryFallbacks, PositionTryOrder, PositionVisibility string
	// PositionTries are the element's style with each @position-try rule
	// its fallbacks name applied (by name; a name no rule has isn't
	// there).
	PositionTries map[string]*Style
	// View transitions' (viewtransition.go).
	ViewTransitionName, ViewTransitionClass string
	// AspectRatioText is aspect-ratio as it's written ("16 / 9"), or "".
	AspectRatioText string
	// Said are the said properties' computed values (said.go), interned.
	Said [nSaid]uint16
	// SVGOwn are SVG's properties that aren't inherited (svgprops.go), those
	// that are set; SVGSized says width (1) and height (2) are.
	SVGOwn   map[string]string
	SVGSized uint8
	// BorderImage is border-image-source (nil: none); the rest of
	// border-image is said (BorderImageParts).
	BorderImage *Image

	// TransformOwn is how many of Transforms are transform's own (the
	// last ones: translate, rotate and scale's come first).
	TransformOwn int
	// Individual are translate, rotate and scale as functions (nil: none).
	Individual [3]*TransformFn
}

// Font is the font properties.
type Font struct {
	// Families are family names in order; generic families (serif,
	// sans-serif, monospace, system-ui…) are lower case.
	Families []string
	Size     float32 // px
	Weight   float32 // 1 to 1000
	Style    string  // normal italic oblique
	Angle    float32 // oblique's, in degrees, if it gives one
	Stretch  float32 // percent
	// The font-variant-* longhands' keywords ("" for normal; Ligatures
	// may be none).
	Caps, Ligatures, Numeric, EastAsian, Position, Alternates, Emoji string
	Kerning                                                          string // "" (auto), normal, none
	NoOpticalSizing                                                  bool
	// Named are the features Alternates' functions turn on ("tag value"
	// pairs), as @font-feature-values rules have them.
	Named string
	// Features and Variations are font-feature-settings' and
	// font-variation-settings'.
	Features, Variations []FontSetting
	// SizeAdjust is font-size-adjust's; NoSynth font-synthesis' (bits
	// for what it doesn't let be synthesized).
	SizeAdjust SizeAdjust
	NoSynth    uint8
	// kw is the size as a multiple of the medium keyword when it came
	// from a keyword (or em and % of one), else 0: monospace's medium is
	// smaller, as in browsers.
	kw float32
}

// LineHeightKind is what a LineHeight is.
type LineHeightKind uint8

const (
	LineNormal LineHeightKind = iota
	LineNumber
	LinePx
)

// LineHeight is a computed line-height.
type LineHeight struct {
	Kind LineHeightKind
	V    float32
}

// Px is the line height in pixels for a font size, with normal as 1.2
// (layout uses the font's own metrics for normal).
func (l LineHeight) Px(fontSize float32) float32 {
	switch l.Kind {
	case LineNumber:
		return l.V * fontSize
	case LinePx:
		return l.V
	}
	return 1.2 * fontSize
}

// BorderSide is one side's border (or the outline).
type BorderSide struct {
	Style string // none hidden solid dashed dotted double groove ridge inset outset
	Width float32
	// Unused is the width it'd have, if its style is none (Width is 0).
	Unused float32
	Color  Color
	// Own: its colour is one it was given, not the text's (currentcolor).
	Own bool
}

// Visible says whether the side draws.
func (b BorderSide) Visible() bool {
	return b.Width > 0 && b.Style != "none" && b.Style != "hidden" && !b.Color.Invisible()
}

// Outlined says whether s has an outline to draw (auto's has its own
// width).
func (s *Style) Outlined() bool {
	return s.Outline.Visible() || s.Outline.Style == "auto" && !s.Outline.Color.Invisible()
}

// Shadow is a box or text shadow.
type Shadow struct {
	X, Y, Blur, Spread float32
	Color              Color
	Inset              bool
	Current            bool // its colour's currentcolor
}

// VerticalAlign is vertical-align: a keyword (baseline sub super
// text-top text-bottom middle top bottom), or a length (Keyword "").
type VerticalAlign struct {
	Keyword string
	Length  Length
}

// TextDecoration is text-decoration's parts.
type TextDecoration struct {
	Underline, Overline, LineThrough bool
	Style                            string
	Color                            Color
	Thickness                        Length    // Auto, or a length
	FromFont                         bool      // the font's thickness
	Inset                            [2]Length // text-decoration-inset: how much shorter lines are at their text's start and end
	InsetAuto                        bool
	Line                             string // text-decoration-line as computed ("": as the lines are)
}

// None says whether no lines are drawn.
func (t TextDecoration) None() bool { return !t.Underline && !t.Overline && !t.LineThrough }

// Image is an image value: a URL, or a gradient (its function's tokens,
// for painting to parse).
type Image struct {
	URL      string
	Gradient []css.Token
	Grad     *Gradient // parsed (nil if it couldn't be)
	Ref      string    // the id of a url(#id): an element of the page (a <mask>), and URL isn't given
	Density  float32   // its pixels to a CSS px, as an image-set() says (0: 1)
	text     string    // as computed, for one that isn't just its URL
}

// CursorPic is one of cursor's pictures, and its hot spot, if it's Said.
type CursorPic struct {
	Image Image
	X, Y  float32
	Said  bool
}

// Background is the background properties.
type Background struct {
	Color  Color
	Layers []BgLayer // first is on top; nil for no images
	Images int       // how many it was given, none among them (0: as 1)
	Clip   string    // of the bottom layer, where the colour is painted
}

// BgLayer is one background image and how it's placed.
type BgLayer struct {
	Image      Image
	PosX, PosY Length
	// Size is auto, cover, contain or lengths (SizeKw "").
	SizeKw           string
	SizeW, SizeH     Length
	RepeatX, RepeatY string // repeat no-repeat space round
	Attachment       string
	Origin           string
	Clip             string
}

// ContentItem is one part of generated content.
type ContentItem struct {
	Kind  string // text image counter counters open-quote close-quote no-open-quote no-close-quote
	Text  string // text, or counters()'s separator
	Name  string // counter name
	Style string // counter list style
	// Counter is the counter style that is, in the element's tree.
	Counter *CounterStyle
	Image   *Image
}

// Counter is a counter name with a value.
type Counter struct {
	Name  string
	Value int
}

// DisplayKind is a display value.
type DisplayKind uint8

const (
	DisplayInline DisplayKind = iota
	DisplayBlock
	DisplayNone
	DisplayContents
	DisplayFlowRoot
	DisplayInlineBlock
	DisplayListItem
	DisplayFlex
	DisplayInlineFlex
	DisplayGrid
	DisplayInlineGrid
	DisplayTable
	DisplayInlineTable
	DisplayTableRowGroup
	DisplayTableHeaderGroup
	DisplayTableFooterGroup
	DisplayTableRow
	DisplayTableCell
	DisplayTableColumnGroup
	DisplayTableColumn
	DisplayTableCaption
	DisplayRuby
	DisplayRubyText // (in a ruby; elsewhere it's inline)
)

// Display is a computed display.
type Display struct {
	Kind DisplayKind
	// ListItem marks a list item whose box is Kind (inline list-item,
	// flex list-item).
	ListItem bool
	// WebkitBox marks -webkit-box and -webkit-inline-box: flex, except
	// that a vertical one with -webkit-line-clamp is a block (Kind block
	// flow, as Blink lays it out) whose lines are clamped.
	WebkitBox bool
	// Math marks a formula's part, laid out by its element (MathML): Kind
	// is block or inline-block.
	Math bool
	// Inlined marks a control's inline-block that was said to be inline: it's
	// decorated as inline text is.
	Inlined bool
}

var displayNames = map[DisplayKind]string{
	DisplayInline: "inline", DisplayBlock: "block", DisplayNone: "none", DisplayContents: "contents",
	DisplayFlowRoot: "flow-root", DisplayInlineBlock: "inline-block", DisplayListItem: "list-item",
	DisplayFlex: "flex", DisplayInlineFlex: "inline-flex", DisplayGrid: "grid", DisplayInlineGrid: "inline-grid",
	DisplayTable: "table", DisplayInlineTable: "inline-table", DisplayTableRowGroup: "table-row-group",
	DisplayTableHeaderGroup: "table-header-group", DisplayTableFooterGroup: "table-footer-group",
	DisplayTableRow: "table-row", DisplayTableCell: "table-cell", DisplayTableColumnGroup: "table-column-group",
	DisplayTableColumn: "table-column", DisplayTableCaption: "table-caption", DisplayRuby: "ruby", DisplayRubyText: "ruby-text",
}

func (d Display) String() string {
	if d.Math {
		if d.InlineLevel() {
			return "math"
		}
		return "block math"
	}
	if d.WebkitBox {
		if d.InlineLevel() {
			return "-webkit-inline-box"
		}
		return "-webkit-box"
	}
	if d.ListItem {
		switch d.Kind {
		case DisplayInline, DisplayFlowRoot:
			return displayNames[d.Kind] + " list-item"
		case DisplayInlineBlock:
			return "inline flow-root list-item"
		}
	}
	return displayNames[d.Kind]
}

// Clamped says whether s's lines are clamped (-webkit-line-clamp on a
// vertical -webkit-box).
func (s *Style) Clamped() bool {
	return s.Display.WebkitBox && s.LineClamp > 0 && s.Display.Kind != DisplayFlex && s.Display.Kind != DisplayInlineFlex
}

// InlineLevel says whether the box sits in a line.
func (d Display) InlineLevel() bool {
	switch d.Kind {
	case DisplayInline, DisplayInlineBlock, DisplayInlineFlex, DisplayInlineGrid, DisplayInlineTable, DisplayRuby, DisplayRubyText:
		return true
	}
	return false
}

// TableInternal says whether d is a table's part (row, cell…).
func (d Display) TableInternal() bool {
	return d.Kind >= DisplayTableRowGroup && d.Kind <= DisplayTableCaption
}

// blockify is d as a block-level box: for floats, absolute positioning,
// flex and grid items, and the root.
func (d Display) blockify() Display {
	if d.ListItem && (d.Kind == DisplayInline || d.Kind == DisplayInlineBlock) {
		d.Kind = DisplayListItem
		return d
	}
	switch d.Kind {
	case DisplayInline, DisplayRuby, DisplayRubyText:
		d.Kind = DisplayBlock
	case DisplayInlineBlock:
		// "block flow-root", which browsers report as block: a float, an
		// absolute box or a flex item makes its own context anyway.
		d.Kind = DisplayBlock
	case DisplayInlineFlex:
		d.Kind = DisplayFlex
	case DisplayInlineGrid:
		d.Kind = DisplayGrid
	case DisplayInlineTable:
		d.Kind = DisplayTable
	case DisplayTableRowGroup, DisplayTableHeaderGroup, DisplayTableFooterGroup, DisplayTableRow,
		DisplayTableCell, DisplayTableColumnGroup, DisplayTableColumn, DisplayTableCaption:
		d.Kind = DisplayBlock
	}
	return d
}

// Hidden says whether the element's box isn't drawn (visibility).
func (s *Style) Hidden() bool { return s.Visibility != "visible" }

// Preserves says whether spaces aren't collapsed.
func (s *Style) PreservesSpaces() bool {
	switch s.WhiteSpaceCollapse {
	case "preserve", "break-spaces", "preserve-spaces":
		return true
	}
	return false
}

// PreservesBreaks says whether newlines break lines.
func (s *Style) PreservesBreaks() bool {
	switch s.WhiteSpaceCollapse {
	case "preserve", "break-spaces", "preserve-breaks":
		return true
	}
	return false
}

// Wraps says whether lines wrap.
func (s *Style) Wraps() bool { return s.TextWrap != "nowrap" }

// LineHeightPx is the line height in pixels.
func (s *Style) LineHeightPx() float32 { return s.LineHeight.Px(s.Font.Size) }

// Positioned says whether the box is positioned (not static).
func (s *Style) Positioned() bool { return s.Position != "static" }

// OutOfFlow says whether the box is absolutely positioned.
func (s *Style) OutOfFlow() bool { return s.Position == "absolute" || s.Position == "fixed" }

var initialOnce = sync.OnceValue(initialStyle)

// Anonymous is the style of an anonymous box inside parent's: parent's
// inherited properties, the rest initial, with display d.
func Anonymous(parent *Style, d DisplayKind) *Style {
	s := &Style{Inherited: parent.Inherited, Reset: initialOnce().Reset}
	s.Custom = s.Custom.inherited()
	s.Display = Display{Kind: d}
	return s
}

// EffectiveZoom is s's effective zoom (1 if none).
func (s *Style) EffectiveZoom() float32 {
	if s.Zoom <= 0 {
		return 1
	}
	return s.Zoom
}
