package zeropoint

import (
	"math"
	"slices"
	"strings"
	"time"
)

type elKind uint8

const (
	kindBox elKind = iota
	kindText
)

// El is an element: a box with children, or a run of text. Trees of
// elements are values: build one, hand it to Window.Show, and build a new
// one for the next change. Don't modify an El after showing it.
//
// Constructors (Row, Col, Grid, Text, ...) make elements, and chained
// methods style them:
//
//	zeropoint.Row(
//		zeropoint.Text("Hello").Size(15).Bold(),
//		zeropoint.Spacer(),
//		zeropoint.Button(&zeropoint.DarkTheme, "ok", "OK"),
//	).Padding(8).Gap(6).Bg(zeropoint.Hex("#2b2f3a")).Radius(8)
type El struct {
	kind  elKind
	id    string
	key   string
	text  string
	style Style
	// base is the style the element's constructor gave it (a widget's
	// defaults); what the app sets afterwards is told apart by comparing.
	// The base* counts are how many state functions are the widget's.
	base                             Style
	// clipRoom is how far past its edges (across, and up and down) Clip
	// lets its children paint: for their shadows.
	clipRoom                         [2]float32
	baseHover, baseActive, baseFocus int
	classes                          []string
	hover                            []func(*Style)
	active                           []func(*Style)
	focus                            []func(*Style)
	focusIn                          []func(*Style) // FocusWithin's
	focusVis                         []func(*Style) // FocusVisible's
	inactive                         []func(*Style) // WindowInactive's
	focusShown                       []func(*Style) // FocusShownIn's
	enter                            []func(*Style)
	exit                             []func(*Style)
	// groupHover styles apply while the nearest HoverGroup around the
	// element (or it) is hovered.
	groupHover    []func(*Style)
	hoverGroup    bool
	keysToPage    bool
	toast         *toastMark // part of a Toaster's toast
	effects       []elEffect // Effect
	crossfade     time.Duration
	xfTrigger     *string // CrossfadeOn
	animateLayout time.Duration
	kids          []*El

	role                 role
	ratio                float32      // Split
	value                string       // TextInput
	placeholder          string       // TextInput
	typeset              *Typesetting // TextInput: Typeset
	atRest               bool         // TextInput: AtRest
	edition              uint64       // TextInput: Edition
	scrolledEd           uint64       // TextInput: ScrolledTo
	selectedEd           uint64       // TextInput: SelectedAt
	selectedAt           [2]int       // (anchor and caret)
	selectedShow         bool
	scrolledTo           [2]float32
	limit                func(before, put, after string) string
	restDots             bool   // and its ellipsis
	selBg, selFg         *Color // a text field's selection's (SelectionColors)
	caretCol             *Color // and its caret's (CaretColor)
	multiline            bool
	readOnly             bool          // an input that can't be edited
	code                 *codeOpts     // CodeEditor
	syntax               Syntax        // CodeEditor, TextArea
	syntaxColors         *SyntaxColors // with syntax
	focusable            bool
	draggable            bool
	dragOut              func() DragData // DragOut: dragged to other apps
	dragItem             *dragItem       // DragItem: carried to a DropTarget here
	dropItems            []string        // DropTarget: the item kinds it takes
	dragStep             [2]float32      // DragStep
	block                bool            // clicks inside don't reach ancestors
	trap                 bool            // keyboard focus stays inside
	inView               bool            // scrolled to when it appears
	autofocus            bool            // focused when its focus trap opens
	cancel               string          // a focus trap: Escape inside sends Click with this ID
	clickAs              string          // clicks report this ID in place of the element's
	listFor              string          // a Palette's field: its list; the list: its field
	titlebar             *El             // on a window's root: content for the title bar
	ownTitlebar          bool            // on a window's root: the app draws its title bar (chrome.go)
	dragsWindow          bool            // its empty space moves the window
	winctl               *winControls    // WindowControls: the window's buttons go in it
	frameTheme           *Theme          // on a window's root: the frame's colors (FrameTheme)
	popover              *El             // floats beside this element (see Popover)
	popOpen              bool
	menuLabel            string // a MenuItem's label and shortcut, for a native menu
	menuKeys             string
	popSide              Side
	tipSide              Side
	popAt                bool // PopoverAt: placed at (popX, popY) in the element
	popX, popY           float32
	ctxMenu              func() *El                   // ContextMenu, or DropdownMenu
	ctxOnClick           bool                         // DropdownMenu: a click opens it, below
	subMenu              *El                          // a SubMenu's menu
	rich                 *richSpec                    // RichText's spans
	anchor               string                       // Anchor's name
	linkURL              string                       // LinkURL's
	copyText             string                       // CopyOnClick's
	selScope             bool                         // SelectableText
	foldBox              bool                         // Details: it keeps whether it's open
	foldStart            bool                         // Details: open at first
	foldHead             bool                         // Details' header: a click toggles it
	foldShow             int8                         // in a Details: 1 shown only open, -1 only closed
	tokens               *tokenSpec                   // a TokenInput's field, or a token's remove button
	restAfter, restGrace time.Duration                // OnRest
	hoverCard            func() *El                   // HoverCard
	table                *tableSpec                   // a DataTable, its body, or a row
	cal                  *calSpec                     // a calendar's days
	clock                *timeSpec                    // a TimeInput's part
	tree                 *treeInfo                    // a TreeView's row
	treeMove             func(item, onto string) bool // a TreeView's Tree.Move
	treeShow             string                       // and its Tree.Show
	combo                *comboSpec                   // a Combobox's suggestions
	comboOf              string                       // a Combobox's suggestions' list: its field
	comboBtn             string                       // a Combobox's ▾: its field
	tooltip              string
	icon                 *IconImage
	image                *ImageData
	fit                  ImageFit
	canvas               func(*Painter)
	term                 TermEngine
	web                  WebContent  // WebView
	webPlace             *[4]float32 // a WebView's control: x, y, w, h in its page (logical)
	webKey               string      // and what the page calls it (WebControlPlace)
	masked               bool        // a password field
	termPreview          TermEngine  // TerminalPreview
	previewTail          int         // PreviewTail
	dropKinds            DropKinds
	termNoDrop           bool
	termBar              TermBar
	termBlink            TermBlink
	termFlash            bool // VisualBell
	termNoClip           bool // ClipboardWrite(false)
	termScheme           *ColorScheme
	termBoldBright       bool
	termTyping           bool // ReportTyping
	captureKeys          bool // CaptureKeys
	playKeys             bool // PlayKeys
	termNoItalic         bool // Italic(false)
	reportSize           bool // ReportSize
	termShape            TermCursorStyle
	termShapeSet         bool          // CursorShape
	termSilence          time.Duration // ReportSilence
	termGrid             [2]int        // Grid: a fixed size (0: as many as fit)
	termContrast         float64
	termOpacity          float32
	termFiles            bool              // FileLinks
	termFileExists       func(string) bool // and which bare names are files
	termOpacitySet       bool
	termSpacing          float32
	termNoMargin         bool
	termPasteTrim        bool
	termPasteAsk         bool
	submitAs             [2]string // Enter (and Shift+Enter) in a field: Click these
	scrollX              bool      // Scroll: which ways it scrolls
	scrollY              bool
	followEnd            bool    // FollowEnd: kept at the end as content grows
	scrollKey            string  // ScrollStart: the key it last jumped for
	scrollStart          float32 // and where to (logical pixels down)
	reorder              bool    // Reorderable
	color                Color   // ColorPicker's value; a swatch's
	swatches             []Color // ColorPicker
	hexOf                string  // a ColorPicker's hex field: the picker's ID
	selectAs             string  // a Select: the ID its Selected events carry
	fadePx               float32 // Scroll: edge fades this wide (logical px)
	fadeColor            Color
	// Controls (controls.go).
	on       bool      // Checkbox, Switch, a chosen radio option
	options  []Option  // Select
	optOf    string    // an option's (or step button's) control
	optValue string    // an option's value; a Select's chosen one
	theme    *Theme    // Select (for its menu), NumberInput
	num      *numSpec  // Slider, NumberInput's field
	numField *El       // NumberInput: its field
	stepDir  int       // a NumberInput's step button
	a11y     *a11ySpec // Role, Label, Description (a11y.go)
}

// role marks elements with behavior implemented by the toolkit.
type role uint8

const (
	roleNone role = iota
	roleSplit
	roleDivider
	roleScroll
	roleInput
	roleStack
	roleTerminal
	roleToggle // Checkbox, Switch
	roleOption // a RadioGroup's or Select menu's option
	roleTokenRemove
	roleTable
	roleTableHeader
	roleTableRow
	roleCalendar
	roleCalDay
	roleTimePart
	roleFieldBox
	roleSelect
	roleSlider
	roleStep // a NumberInput's step button
	roleStepper
	roleList
	roleListItem
	roleTabs
	roleTab
	roleTabClose
	roleTabDivider // a capsule tab's hairline (TabsCapsules)
	rolePicker
	roleColorArea
	roleHueBar
	roleSwatch
	roleSubmenu // a SubMenu's item
	roleStar    // a Rating's star
)

func box(column bool, kids []*El) *El {
	e := &El{kind: kindBox, style: newStyle(), kids: dropNil(kids)}
	e.style.Column = column
	return e.markBase()
}

// markBase records the style so far as the element's own (a widget's
// defaults), below a style sheet in the cascade.
func (e *El) markBase() *El {
	e.base = e.style
	e.baseHover, e.baseActive, e.baseFocus = len(e.hover), len(e.active), len(e.focus)
	return e
}

// widget names a widget's element for style sheets and marks its style as
// the widget's defaults.
func (e *El) widget(classes ...string) *El {
	for _, c := range classes {
		if !slices.Contains(e.classes, c) {
			e.classes = append(e.classes, c)
		}
	}
	return e.markBase()
}

// Class adds style sheet classes (space separated).
func (e *El) Class(names string) *El {
	for _, c := range strings.Fields(names) {
		if !slices.Contains(e.classes, c) {
			e.classes = append(e.classes, c)
		}
	}
	return e
}

// Row lays out its children horizontally (a flex row).
func Row(kids ...*El) *El { return box(false, kids) }

// Col lays out its children vertically (a flex column).
func Col(kids ...*El) *El { return box(true, kids) }

// Grid places children in the given columns, wrapping into rows.
func Grid(columns []Track, kids ...*El) *El {
	e := box(false, kids)
	e.style.Grid = true
	e.style.Columns = columns
	return e
}

// Text is a run of text; '\n' starts a new line.
func Text(s string) *El {
	return (&El{kind: kindText, text: s, style: newStyle()}).markBase()
}

// Spacer is an empty element that takes up free space.
func Spacer() *El { return Row().Grow(1) }

// Kids appends children.
// A nil child is left out (nothing there), for children only sometimes
// wanted.
func (e *El) Kids(kids ...*El) *El { e.kids = append(e.kids, dropNil(kids)...); return e }

func dropNil(kids []*El) []*El {
	if !slices.Contains(kids, nil) {
		return kids
	}
	return slices.DeleteFunc(slices.Clone(kids), func(k *El) bool { return k == nil })
}

// ID makes the element interactive: clicks on it are reported as Click
// events carrying this ID. IDs starting with "zeropoint:" are reserved.
func (e *El) ID(id string) *El { e.id = id; return e }

// Key identifies an element among its siblings across trees, so state such
// as running transitions follows it when siblings are added or removed.
func (e *El) Key(k string) *El { e.key = k; return e }

// Style replaces the element's style wholesale.
func (e *El) Style(s Style) *El { e.style = s; return e }

// With applies f to the element's style.
func (e *El) With(f func(*Style)) *El { f(&e.style); return e }

// HoverGroup makes the element a hover group: while the pointer's over
// it, its descendants' GroupHover styles apply (a title bar's buttons all
// showing their symbols with the pointer over any of them, say).
func (e *El) HoverGroup() *El { e.hoverGroup = true; return e }

// GroupHover styles the element while its hover group (see HoverGroup)
// is hovered.
func (e *El) GroupHover(f func(*Style)) *El { e.groupHover = append(e.groupHover, f); return e }

// Hover applies f to the style while the pointer is over the element.
func (e *El) Hover(f func(*Style)) *El { e.hover = append(e.hover, f); return e }

// Active applies f to the style while the element is pressed.
func (e *El) Active(f func(*Style)) *El { e.active = append(e.active, f); return e }

// Focused applies f to the style while the element has keyboard focus.
func (e *El) Focused(f func(*Style)) *El { e.focus = append(e.focus, f); return e }

// FocusWithin styles the element while it or anything in it has the
// keyboard focus: a box around a borderless field shows the focus there.
func (e *El) FocusWithin(f func(*Style)) *El { e.focusIn = append(e.focusIn, f); return e }

// FocusVisible applies f while the element has keyboard focus and the
// focus should show: the keyboard moved it there, or a key was pressed
// since the pointer last did. Clicking a button doesn't ring it; tabbing
// to it does (CSS's :focus-visible). For fields, which show the focus
// either way, use Focused.
func (e *El) FocusVisible(f func(*Style)) *El { e.focusVis = append(e.focusVis, f); return e }

// FocusShownIn applies f while the element, or one it's in, has the
// focus and it shows (FocusVisible): a check box's box rings when its
// row has the focus.
func (e *El) FocusShownIn(f func(*Style)) *El { e.focusShown = append(e.focusShown, f); return e }

// WindowInactive applies f while the element's window isn't the active
// one: macOS greys the accent, list selections and the default button.
func (e *El) WindowInactive(f func(*Style)) *El { e.inactive = append(e.inactive, f); return e }

// Enter applies f to the style the element starts from when it first
// appears; with a Transition, it animates from there to its normal style.
// (To animate an element out, keep it in the tree and change its style,
// e.g. Opacity(0) and Inert().)
func (e *El) Enter(f func(*Style)) *El { e.enter = append(e.enter, f); return e }

// Exit applies f to the style a keyed element (Key) animates to as it
// leaves the tree: with a Transition, it stays where it was drawn, out of
// the layout and inert (no clicks, no focus), until the transition ends.
// It comes back, from where it's got to, if its key returns meanwhile.
// Without a Transition (or with reduced motion) it goes at once.
func (e *El) Exit(f func(*Style)) *El { e.exit = append(e.exit, f); return e }

// AnimateLayout makes the element's keyed children glide to their new
// places when they move (one arrived or left before them, the order
// changed, the container resized), over d, instead of jumping there.
// New children appear in place (use Enter for them).
func (e *El) AnimateLayout(d time.Duration) *El { e.animateLayout = d; return e }

// Focusable lets the element take keyboard focus (Tab moves between
// focusable elements); Enter or Space on it is reported as a Click.
func (e *El) Focusable() *El { e.focusable = true; return e }

// Draggable reports pointer drags that start on the element as Drag
// events (instead of a Click). The element needs an ID. With a
// DropdownMenu, a click (a press let go in place) opens the menu.
func (e *El) Draggable() *El { e.draggable = true; return e }

// BlockClicks stops clicks inside the element from reaching its
// ancestors' IDs, e.g. a dialog over a backdrop that closes on click.
func (e *El) BlockClicks() *El { e.block = true; return e }

// TrapFocus keeps keyboard focus inside the element while it's in the
// tree (and not Inert), as for a modal dialog.
func (e *El) TrapFocus(on bool) *El { e.trap = on; return e }

// AutoFocus marks the element to take focus when it appears (a search
// bar's field), and when the focus trap it's in (a Modal's dialog) opens,
// in place of the trap's first focusable.
func (e *El) AutoFocus() *El { e.autofocus = true; return e }

// InView scrolls what the element's in to show it when it appears: the
// row picked, in a list that opens.
func (e *El) InView() *El { e.inView = true; return e }

// Titlebar puts el in the window's title bar, between the title and the
// window buttons. Set it on the root given to Window.Show. Parts of el
// without an ID still move the window when dragged. When the compositor
// draws the frame (ServerDecorations), el goes in a bar above the content.
func (e *El) Titlebar(el *El) *El { e.titlebar = el; return e }

// FrameTheme draws the window's frame (the title bar, its buttons, the
// border and the background behind the content) in t's colors instead of
// the window's theme, as an app whose content has colors of its own (a
// terminal's scheme) may want; nil for the window's. Set it on the root
// given to Window.Show. Menus, tooltips and dialogs keep the window's
// theme. It does nothing while the compositor draws the frame.
func (e *El) FrameTheme(t *Theme) *El { e.frameTheme = t; return e }

// Inert takes the element and its children out of hit testing and focus.
func (e *El) Inert(on bool) *El { e.style.Inert = on; return e }

// Translate offsets the element (and its children) from where layout put
// it, without affecting layout. It animates with Transition.
// BackdropBlur blurs whatever is behind the element (standard deviation
// px, logical pixels) inside its rounded box; give it a translucent
// background to see through it.
func (e *El) BackdropBlur(px float32) *El { e.style.BackdropBlur = px; return e }

// Glass has the windowing system show what's behind the window, blurred,
// under the element's rounded box: a sidebar of frosted glass, say. It
// clears what the element's ancestors drew there (the window's own
// background too); the element's background is drawn over the blur as
// its tint, so give it a translucent one (Theme.Window at 0.5, say).
//
// Where the system can't (Window.GlassSupported: a compositor without
// ext-background-effect-v1 or with blur off, macOS with Reduce
// Transparency on), nothing is cleared, and that translucent background
// is drawn over the ancestors' as usual. BackdropBlur is the other kind:
// it blurs what the window itself drew behind the element.
func (e *El) Glass(m Material) *El { e.style.Glass = m; return e }

// GlassFallback is the background a Glass element draws instead of its
// own where there's no glass (see Glass): a solid one, for an element
// whose glass tint is clear (a window's background, say).
func (e *El) GlassFallback(c Color) *El { e.style.GlassFallback = c; return e }

// Scale draws the element (and its children) scaled about its centre,
// without changing its layout. Hit testing uses the unscaled boxes, so
// it's for transitions (a dialog growing in), not for resting states.
func (e *El) Scale(k float32) *El { e.style.Scale = k; return e }

func (e *El) Translate(x, y float32) *El { e.style.TranslateX, e.style.TranslateY = x, y; return e }

// Self aligns the element within its parent's cell, overriding the
// parent's Align (and, in a Grid or Stack, horizontally too).
func (e *El) Self(a Alignment) *El { e.style.Self, e.style.SelfSet = a, true; return e }

// Place puts the element in its Grid or Stack cell at x across and y
// down: Place(End, Start) for a bar floating at a stack's top right.
func (e *El) Place(x, y Alignment) *El {
	e.style.Self, e.style.SelfSet = y, true
	e.style.SelfX, e.style.SelfXSet = x, true
	return e
}

func (e *El) Gap(px float32) *El   { e.style.Gap = px; return e }
func (e *El) Grow(f float32) *El   { e.style.Grow = f; return e }
func (e *El) Shrink(f float32) *El { e.style.Shrink = f; return e }

// Basis sets the flex basis: Px(0) with Grow shares space evenly.
func (e *El) Basis(d Dim) *El          { e.style.Basis = d; return e }
func (e *El) Wrap() *El                { e.style.Wrap = true; return e }
func (e *El) Align(a Alignment) *El    { e.style.Align = a; return e }
func (e *El) Justify(a Alignment) *El  { e.style.Justify = a; return e }
func (e *El) W(d Dim) *El              { e.style.Width = d; return e }
func (e *El) H(d Dim) *El              { e.style.Height = d; return e }
func (e *El) MinW(d Dim) *El           { e.style.MinW = d; return e }
func (e *El) MinH(d Dim) *El           { e.style.MinH = d; return e }
func (e *El) MaxW(d Dim) *El           { e.style.MaxW = d; return e }
func (e *El) MaxH(d Dim) *El           { e.style.MaxH = d; return e }
func (e *El) Rows(tracks ...Track) *El { e.style.Rows = tracks; return e }
func (e *El) Span(cols, rows int) *El  { e.style.ColSpan, e.style.RowSpan = cols, rows; return e }
func (e *El) Hidden(h bool) *El        { e.style.Hidden = h; return e }

// Collapse lets the element go when its row (or column) hasn't room for
// everything in it at their smallest: those with the lowest order go
// first, the later of equals first, until the rest fit. It's then laid
// out, drawn and focused as if Hidden, and comes back when there's room.
// Order 0, the default, never goes. Give a toolbar's least needed
// controls the lowest orders; a row that wraps never leaves anything
// out.
func (e *El) Collapse(order int) *El { e.style.Collapse = max(order, 0); return e }

// Invisible keeps the element in the layout, taking its space, but
// doesn't draw it, and makes it inert (no hit testing or focus). Unlike
// Hidden, terminals inside it keep the size they'd have if shown, so a
// background tab's programs lay out for it, and it can be previewed at
// that size; they count as hidden for TerminalActivity. Overlap it with
// what is shown (a Stack's layers).
func (e *El) Invisible(on bool) *El {
	e.style.Invisible = on
	if on {
		e.style.Inert = true
	}
	return e
}
func (e *El) Clip() *El      { e.style.Clip = true; return e }

// clipShadows is Clip for a row of buttons: it cuts off what overflows
// at its ends, and leaves room for their shadows.
func (e *El) clipShadows() *El {
	e.clipRoom = [2]float32{4, 16}
	return e.Clip()
}
func (e *El) Bg(c Color) *El {
	e.style.Background, e.style.BgGradient = c, false
	return e
}
func (e *El) Fg(c Color) *El { e.style.Foreground = c; return e }

// Opacity fades the element. An element with children fades as a group
// (drawn offscreen, then composited), as CSS opacity does, so its parts
// don't show through each other.
func (e *El) Opacity(o float32) *El  { e.style.Opacity = o; return e }
func (e *El) Font(family string) *El { e.style.Font = family; return e }
func (e *El) Mono() *El              { e.style.Font = "monospace"; return e }
func (e *El) Size(px float32) *El    { e.style.FontSize = px; return e }
func (e *El) Bold() *El              { e.style.Bold = true; return e }

// NoWrap keeps text on one line per paragraph (text wraps by default).
func (e *El) NoWrap() *El { e.style.NoWrap = true; return e }

// TextCenter centres each line of e's text in its box (an alert's
// message); give the text a width, or let it stretch, so lines have
// room to centre in.
func (e *El) TextCenter() *El { e.style.TextCenter = true; return e }

// LineHeight spaces e's lines of text k times their height (1.5 for
// reading), the extra split above and below each line.
func (e *El) LineHeight(k float32) *El { e.style.LineHeight = k; return e }

// Ellipsis keeps text on one line, cut with "…" when it doesn't fit; the
// element can then shrink below the text's width.
// FadeToward makes e's background fade out linearly, from opaque at the
// opposite side to transparent at side s: layered over another color, a
// gradient.
func (e *El) FadeToward(s Side) *El { e.style.Fade = uint8(s) + 1; return e }

// Underline draws a line under the text.
func (e *El) Underline() *El { e.style.Underline = true; return e }

func (e *El) Ellipsis() *El { e.style.NoWrap, e.style.Ellipsis = true, true; return e }

// MaxLines wraps text to at most n lines, the last ending in "…" if cut.
func (e *El) MaxLines(n int) *El             { e.style.MaxLines, e.style.Ellipsis = n, true; return e }
func (e *El) Transition(d time.Duration) *El { e.style.Transition = d; return e }

// LayoutTransition animates changes to the element's size, gap and grow
// over d (see Style.LayoutTransition): a panel whose W changes slides open
// or closed, its neighbours following.
func (e *El) LayoutTransition(d time.Duration) *El { e.style.LayoutTransition = d; return e }

// Cursor sets the pointer shape over the element.
func (e *El) Cursor(c Cursor) *El { e.style.Cursor, e.style.CursorOn = c, true; return e }

// Padding takes 1, 2 or 4 values, as in CSS.
func (e *El) Padding(v ...float32) *El { e.style.Padding = edges(v); return e }

// Margin takes 1, 2 or 4 values, as in CSS.
func (e *El) Margin(v ...float32) *El { e.style.Margin = edges(v); return e }

// Border draws a border of width px inside the element's edge.
func (e *El) Border(px float32, c Color) *El {
	e.style.BorderWidth, e.style.BorderColor = px, c
	return e
}

// Radius rounds all corners.
func (e *El) Radius(r float32) *El { e.style.Radius = [4]float32{r, r, r, r}; return e }

// Radii rounds each corner: top left, top right, bottom right, bottom left.
func (e *El) Radii(tl, tr, br, bl float32) *El { e.style.Radius = [4]float32{tl, tr, br, bl}; return e }

// Shadow adds a box shadow.
// BgGradient fills the background with a gradient from top to bottom:
// a control lit from above. Background is top and BackgroundTo bottom: a
// state style that changes both keeps the gradient; one that changes only
// Background fills with that color alone, as Bg does.
func (e *El) BgGradient(top, bottom Color) *El {
	e.style.Background, e.style.BackgroundTo, e.style.BgGradient = top, bottom, true
	return e
}

// BorderGradient draws the border as a gradient of two or three colors
// across the box, at angle degrees (0 left to right, 90 top to bottom).
func (e *El) BorderGradient(angle float32, stops ...Color) *El {
	n := copy(e.style.BorderStops[:], stops)
	if n < 2 {
		return e
	}
	e.style.BorderStopN, e.style.BorderAngle, e.style.BorderColor = uint8(n), angle*math.Pi/180, stops[0]
	return e
}

// Dim darkens the element's content (over its children) by v, 0 to 1;
// with Transition, it fades.
func (e *El) Dim(v float32) *El { e.style.Dim = v; return e }

// Saturation sets the element's color saturation (0 grey, 1 as it is,
// more vivid above); animated with Transition. Not 1, it costs a layer.
func (e *El) Saturation(v float32) *El { e.style.Saturation = v; return e }

// Brightness scales the element's colors (0 black, 1 as they are);
// animated with Transition. Not 1, it costs a layer.
func (e *El) Brightness(v float32) *El { e.style.Brightness = v; return e }

// Crossfade fades between this container's content when it changes:
// when its first child's Key changes, the old content's last frame is
// kept as a texture and the new fades in over it for d, then the texture
// is freed. Nothing is kept between changes.
func (e *El) Crossfade(d time.Duration) *El { e.crossfade = d; return e }

// CrossfadeOn fades between this container's content each time trigger
// changes (not the first time it's seen): the children that were
// showing are kept as a texture and the content as it is now fades in
// over it, for d. For pages that stay in the tree, shown one at a time
// with Invisible (a stack of tabs, say, with the shown tab's ID as the
// trigger): the page just hidden is the old content.
func (e *El) CrossfadeOn(trigger string, d time.Duration) *El {
	e.crossfade, e.xfTrigger = d, &trigger
	return e
}

func (e *El) Shadow(s Shadow) *El { e.style.Shadows = append(e.style.Shadows, s); return e }

// bare takes away a field's box (its background, border and shadows), for
// a field inside another box that draws one.
func (e *El) bare() *El {
	e.style.Background, e.style.BorderWidth, e.style.BorderColor = Transparent, 0, Transparent
	e.style.Shadows, e.style.BgGradient = nil, false
	return e
}
