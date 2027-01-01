package zeropoint

import (
	"strconv"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Widgets are functions returning styled elements. Most are plain
// compositions app code could write itself; Split, Scroll, Stack and
// TextInput also carry behavior the toolkit implements.

// Button is a labelled push button reporting Click{ID: id}.
func Button(t *Theme, id, label string) *El {
	sp := t.spec()
	if sp.mac {
		return macButton(t, Row(Text(label)).ID(id)).widget("button")
	}
	b := Row(Text(label)).ID(id).Focusable().
		Padding(sp.buttonPad[0], sp.buttonPad[1]).Radius(t.ControlRadius).
		Bg(t.Surface).Border(1, t.Border).Justify(Center).Align(Center).
		Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background = t.Raise(t.Surface, 0.08) }).
		Active(func(s *Style) { s.Background = t.Raise(t.Surface, 0.16) }).
		FocusVisible(t.focusRing)
	switch {
	case sp.filled:
		b.Bg(t.fill(0.1)).Border(1, Transparent).
			Hover(func(s *Style) { s.Background = t.fill(0.15) }).
			Active(func(s *Style) { s.Background = t.fill(0.3) })
	case sp.halo:
		haloFace(t, b)
	}
	return b.widget("button")
}

// PrimaryButton is a Button in the accent color.
func PrimaryButton(t *Theme, id, label string) *El {
	if t.spec().mac {
		return macDefault(t, Button(t, id, label)).widget("primary")
	}
	if t.spec().halo { // the accent, deeper under the pointer
		return Button(t, id, label).Bg(t.Accent).Border(1, t.Accent).Fg(t.OnAccent()).
			Hover(func(s *Style) { s.Background = t.Accent.Mix(black, 0.12) }).
			Active(func(s *Style) { s.Background = t.Accent.Mix(black, 0.2) }).
			widget("primary")
	}
	return Button(t, id, label).Bg(t.Accent).Border(1, t.Accent.Mix(Hex("#ffffff"), 0.15)).
		Fg(t.OnAccent()).
		Hover(func(s *Style) { s.Background = t.Accent.Mix(Hex("#ffffff"), 0.12) }).
		Active(func(s *Style) { s.Background = t.Accent.Mix(Hex("#000000"), 0.12) }).
		FocusVisible(func(s *Style) {
			if !t.spec().ring {
				s.BorderColor = Hex("#ffffff").WithAlpha(0.8)
			}
		}).
		widget("primary")
}

// DangerButton is a Button for a destructive action, in the danger
// color.
func DangerButton(t *Theme, id, label string) *El {
	if t.spec().mac { // macOS: red words on a plain button
		return Button(t, id, label).Fg(t.Danger).widget("danger")
	}
	if t.spec().halo {
		red := Hex("#d02f35")
		return Button(t, id, label).Bg(red).Border(1, red).Fg(white).
			Hover(func(s *Style) { s.Background = red.Mix(black, 0.12) }).
			Active(func(s *Style) { s.Background = red.Mix(black, 0.2) }).
			widget("danger")
	}
	return Button(t, id, label).Bg(t.Danger).Border(1, t.Danger.Mix(Hex("#ffffff"), 0.15)).
		Fg(Hex("#ffffff")).
		Hover(func(s *Style) { s.Background = t.Danger.Mix(Hex("#ffffff"), 0.12) }).
		Active(func(s *Style) { s.Background = t.Danger.Mix(Hex("#000000"), 0.12) }).
		FocusVisible(func(s *Style) {
			if !t.spec().ring {
				s.BorderColor = Hex("#ffffff").WithAlpha(0.8)
			}
		}).
		widget("danger")
}

// Link is clickable text in the accent color, underlined under the
// pointer; it sends Click{ID: id}.
func Link(t *Theme, id, text string) *El {
	return Text(text).ID(id).Fg(t.Accent).Cursor(CursorPointer).
		Hover(func(s *Style) { s.Underline = true }).
		widget("link")
}

// SplitButton is a toolbar button with an attached ▾ that opens a menu of
// variants: content (an icon, a label) sends Click{ID: id}; the ▾ sends
// Click{ID: id + ".menu"}, and menu is its popover while open (Dismiss
// carries id + ".menu").
func SplitButton(t *Theme, id string, content *El, open bool, menu *El) *El {
	main := Row(content).ID(id).H(Px(24)).Padding(0, 6).Justify(Center).Align(Center).
		Radius(t.ControlRadius).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
		Active(func(s *Style) { s.Background = t.Pressed })
	arrow := Row(Icon(IconChevronDown, 12)).ID(id+".menu").W(Px(16)).H(Px(24)).Justify(Center).Align(Center).
		Radius(t.ControlRadius).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
		Active(func(s *Style) { s.Background = t.Pressed }).
		Popover(open, menu).Label("Options")
	if open {
		arrow.Bg(t.Pressed).Fg(t.Text)
	}
	return Row(main, arrow).Gap(1).Align(Center).widget("split-button")
}

// SplitPushButton is a push button joined to a ⌄ that opens a menu of
// variants ("Export" and its formats): the label sends Click{ID: id}; the
// ⌄ sends Click{ID: id + ".menu"}, and menu is its popover while open
// (Dismiss carries id + ".menu"). SplitButton is the toolbar's kind.
func SplitPushButton(t *Theme, id, label string, open bool, menu *El) *El {
	sp := t.spec()
	r := t.ControlRadius
	face := t.Surface
	if sp.halo {
		face = haloRaised(t)
	}
	part := func(e *El, tl, bl, tr, br float32) *El {
		return e.Justify(Center).Align(Center).Radii(tl, tr, br, bl).Focusable().
			Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background = face.Mix(t.Text, 0.05) }).
			Active(func(s *Style) { s.Background = face.Mix(t.Text, 0.1) }).
			FocusVisible(t.focusRing)
	}
	main := part(Row(Text(label)).ID(id).Padding(sp.buttonPad[0], sp.buttonPad[1]-2, sp.buttonPad[0], sp.buttonPad[1]), r, r, 0, 0)
	arrow := part(Row(Icon(IconChevronDown, 14)).ID(id+".menu").W(Px(30)), 0, 0, r, r)
	if menu != nil {
		arrow.Popover(open, menu)
	}
	if open {
		arrow.Bg(t.Pressed)
	}
	line := t.Border
	if sp.halo {
		line = haloEdge(t)
	}
	div := Col().W(Px(1)).Bg(line).Margin(7, 0).Shrink(0)
	e := Row(main, div, arrow).Align(Stretch).Shrink(0).Radius(r).Bg(face).Border(1, t.Border)
	if sp.halo {
		e.Border(1, haloEdge(t)).Shadow(haloLift(t))
	} else if sp.filled {
		e.Bg(t.fill(0.1)).Border(1, Transparent)
	}
	return e.widget("split-push-button")
}

// Stepper is a value between lo and hi with − and + buttons either side,
// on a tinted track: the arrow keys step it too. It sends ValueChanged
// (Final); step 0 is 1.
func Stepper(t *Theme, id string, value, lo, hi, step float64) *El {
	spec := &numSpec{value: value, lo: lo, hi: hi, step: step}
	btn := func(dir int, ic *IconImage, on bool) *El {
		b := Row(Icon(ic, 14)).ID(id + "\x00" + strconv.Itoa(dir)).W(Px(26)).H(Px(26)).Radius(t.ControlRadius - 2).
			Justify(Center).Align(Center).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
			Active(func(s *Style) { s.Background = t.Pressed }).widget("stepper-button")
		if !on {
			b.Opacity(0.35).Inert(true)
		}
		b.role, b.optOf, b.stepDir = roleStep, id, dir
		return b.Label(map[int]string{1: "Increase", -1: "Decrease"}[dir])
	}
	num := Text(spec.format(value)).Bold().TextCenter().MinW(Px(28)).Padding(0, 2)
	if t.spec().mac { // the value, and beside it macOS's stepper
		up, down := btn(1, IconChevronUp, value < hi), btn(-1, IconChevronDown, value > lo)
		num.style.Bold = false
		e := Row(num, macStepper(t, up, down)).ID(id).Focusable().Gap(4).Align(Center).Shrink(0).Self(Start).
			FocusVisible(t.focusRing).Radius(macM(t).btnR)
		e.role, e.num = roleStepper, spec
		return e.widget("stepper")
	}
	e := Row(btn(-1, IconMinus, value > lo), num, btn(1, IconPlus, value < hi)).ID(id).Focusable().
		Gap(2).Align(Center).Padding(3).Radius(t.ControlRadius + 1).Shrink(0).Self(Start).
		Transition(t.Transition).FocusVisible(t.focusRing)
	if t.spec().halo {
		e.Bg(haloTrack(t)).Border(1, Transparent)
	} else {
		e.Bg(t.Sunken()).Border(1, t.Border)
	}
	e.role, e.num = roleStepper, spec
	return e.widget("stepper")
}

// HelpButton is the round "?" button that opens help for what's around
// it (a settings pane, a dialog): clicking it sends Click{ID: id}.
func HelpButton(t *Theme, id string) *El {
	h := float32(28)
	if t.spec().mac {
		h = macM(t).btnH
	}
	b := Button(t, id, "?").W(Px(h)).H(Px(h)).MinH(Px(h)).Padding(0).Radius(h / 2).Tooltip("Help")
	return b.widget("help-button")
}

// IconButton is a small square button showing an icon.
func IconButton(t *Theme, id string, img *IconImage) *El {
	return toolButton(t, id, Icon(img, 16))
}

// SymbolButton is IconButton with a text symbol (an emoji or a character
// from the font) in place of the icon.
func SymbolButton(t *Theme, id, symbol string) *El {
	return toolButton(t, id, Text(symbol).Size(t.FontSize+1))
}

func toolButton(t *Theme, id string, content *El) *El {
	h, r := float32(24), t.ControlRadius
	if t.spec().halo {
		h, r = 28, 8
	}
	return Row(content).ID(id).
		W(Px(28)).H(Px(h)).Radius(r).Justify(Center).Align(Center).
		Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
		Active(func(s *Style) { s.Background = t.Pressed }).
		widget("icon-button")
}

// Split shows a and b side by side (or stacked, if vertical) with a
// draggable divider between them. ratio (0..1) is a's share of the space;
// after a drag, the toolkit keeps the new ratio and reports it in a
// SplitChanged event. Passing a different ratio later moves the divider.
// The divider (class "divider") is 7px; a style sheet can change its
// size and color, as the gap between panes.
func Split(t *Theme, id string, vertical bool, ratio float32, a, b *El) *El {
	pane := func(e *El) *El {
		c := *e // a copy: the app's El is left alone
		c.style.Grow = max(c.style.Grow, 1)
		return box(true, []*El{&c}).Basis(Px(0)).MinW(Px(0)).MinH(Px(0))
	}
	div := Col().Fg(t.Border).Transition(t.Transition).Shrink(0).
		Hover(func(s *Style) { s.Foreground = t.Accent }).
		Active(func(s *Style) { s.Foreground = t.Accent })
	div.role = roleDivider
	if vertical {
		div.H(Px(7)).Cursor(CursorResizeRow)
	} else {
		div.W(Px(7)).Cursor(CursorResizeCol)
	}
	div.widget("divider")
	e := box(vertical, []*El{pane(a), div, pane(b)}).ID(id)
	e.role = roleSplit
	e.ratio = max(0, min(ratio, 1))
	if vertical {
		e.widget("vertical") // for style sheets: .split.vertical > .divider
	}
	return e.widget("split")
}

// Scroll is a column that scrolls when its children don't fit, with an
// overlay scrollbar that shows while the pointer is over it. Give it a
// bounded size (Grow in a sized parent, or H).
func Scroll(kids ...*El) *El {
	// The content is at least as wide as the view, so rows fill it; with
	// ScrollAxes(true, ...) it grows past it for wide content, which then
	// scrolls sideways.
	inner := Col(kids...).Shrink(0).Self(Start).MinW(Pct(100)).widget("scroll-content")
	e := Col(inner).MinH(Px(0)).MinW(Px(0))
	e.role = roleScroll
	e.scrollY = true
	return e.widget("scroll")
}

// Stack layers its children on top of each other, each filling the stack
// (or placed with Self). Later children are drawn over earlier ones.
func Stack(kids ...*El) *El {
	e := box(false, kids).MinW(Px(0)).MinH(Px(0))
	e.role = roleStack
	return e.widget("stack")
}

// Modal is a dialog over a dimmed backdrop, for the last layer of a
// Stack. Keep it in the tree and toggle open, so it fades and grows in,
// and fades and shrinks out. Clicks on the backdrop, and Escape, are
// reported as Click{ID: id} (to close it); keyboard focus stays inside the
// dialog while it's open, starting on its first focusable element or the
// one marked AutoFocus.
func Modal(t *Theme, id string, open bool, dialog *El) *El {
	const d = 180 * time.Millisecond
	ty, op, k := float32(0), float32(1), float32(1)
	if !open {
		ty, op, k = 8, 0, 0.96
	}
	box := Col(dialog).Bg(t.Surface).Border(1, t.Border).Radius(12).Padding(20).Gap(12)
	veil, blur := Hex("#000000").WithAlpha(0.45), float32(4)
	switch {
	case t.spec().tahoe: // macOS 26's sheet: a rounded panel over a light veil
		fill, edge := t.Window.Mix(black, 0.066), black.WithAlpha(0.3)
		veil = black.WithAlpha(0.2)
		if !t.IsLight() {
			fill, edge = t.Window.Mix(white, 0.01), black.WithAlpha(0.9)
			veil = black.WithAlpha(0.3)
		}
		blur = 0
		box.Bg(fill).Border(1, edge).Radius(22).Padding(20, 16, 16, 16).
			Shadow(Shadow{Y: 10, Blur: 36, Color: black.WithAlpha(0.25)})
	case t.spec().halo:
		box.Border(1, haloEdge(t)).Radius(16).Shadow(haloPop(t))
	default:
		box.Shadow(Shadow{Y: 12, Blur: 40, Color: Hex("#000000").WithAlpha(0.45)})
	}
	box.
		BlockClicks().TrapFocus(open).Translate(0, ty).Scale(k).Transition(d).
		Enter(func(s *Style) { s.TranslateY, s.Scale = 8, 0.96 }).
		widget("modal")
	box.cancel = id
	return Col(box).ID(id).Justify(Center).Align(Center).
		Bg(veil).BackdropBlur(blur).Opacity(op).Inert(!open).Transition(d).
		Enter(func(s *Style) { s.Opacity = 0 }).
		widget("modal-backdrop")
}

// Alert is a Modal's contents asking a question: a title, a message
// (or none), and the buttons (the default, a PrimaryButton, last). In
// the Tahoe look, as macOS 26's alerts: left-aligned words over large
// capsule buttons sharing the width; elsewhere the buttons at the right.
func Alert(t *Theme, title, message string, buttons ...*El) *El {
	words := Col(Text(title).Bold().Wrap()).Gap(6)
	if message != "" {
		words.Kids(Text(message).Wrap())
	}
	row := Row(buttons...).Gap(8)
	if t.spec().tahoe {
		for _, b := range buttons {
			b.Large().Grow(1).Basis(Px(0))
		}
		return Col(words, row).Gap(16).W(Px(228)).widget("alert")
	}
	return Col(words, row.Justify(End)).Gap(16).MaxW(Px(420)).widget("alert")
}

// TextInput is a single-line text field. As the user edits, the toolkit
// keeps the text and reports it in TextChanged events, and Enter sends
// Submit. The value replaces the text when it differs from the value
// passed last time: an app that keeps the text from TextChanged and passes
// it back can clear the field by passing "" (echoes, even late ones, never
// clobber typing). An app that always passes the same value never resets
// the field.
func TextInput(t *Theme, id, value string) *El {
	e := fieldBox(t, id).Cursor(CursorText)
	e.role = roleInput
	e.value = value
	return e.widget("input")
}

// FieldBox is a TextInput's box with the app's own content in place of
// the text: one tab stop, whose keys the app handles (the window does
// nothing with them but Tab and Escape), as a date typed in parts. Bare
// drops the box.
func FieldBox(t *Theme, id string, kids ...*El) *El {
	e := fieldBox(t, id).Kids(kids...).Align(Center)
	e.role = roleFieldBox
	return e.widget("field-box")
}

func fieldBox(t *Theme, id string) *El {
	sp := t.spec()
	e := Row().ID(id).Focusable().W(Px(220)).
		Padding(sp.fieldPad[0], sp.fieldPad[1]).Radius(t.ControlRadius).Bg(t.Sunken()).Border(1, t.Border).
		Transition(t.Transition)
	switch {
	case sp.mac:
		macField(t, &e.style)
		e.Radius(macM(t).fieldR).Focused(func(s *Style) { macFieldFocus(t, s) })
	case sp.filled:
		e.Bg(t.fill(0.08)).Border(1, Transparent)
		e.Focused(t.focusRing)
	default:
		e.Hover(func(s *Style) { s.BorderColor = t.Raise(t.Border, 0.15) })
		e.Focused(t.focusRing)
	}
	return e
}

// TextArea is a multi-line text field: Enter starts a new line and
// Ctrl+Enter sends Submit. Its lines wrap at its width (the arrow keys,
// Home and End going by the rows they wrap to), and it scrolls when the
// text outgrows it. Values work as in TextInput.
func TextArea(t *Theme, id, value string) *El {
	e := TextInput(t, id, value).W(Px(320)).H(Px(120)).Wrap()
	e.multiline = true
	return e.widget("textarea")
}

// ScrollAxes sets which ways a Scroll scrolls. It scrolls only vertically
// by default, so its content wraps (or is cut with an ellipsis) to the
// view's width; with x, content wider than the view scrolls sideways.
func (e *El) ScrollAxes(x, y bool) *El {
	e.scrollX, e.scrollY = x, y
	return e
}

// FollowEnd keeps a Scroll at the end of its content as the content
// grows, while it's there (a log, a console): scrolled up, it stays put
// until scrolled back down.
func (e *El) FollowEnd() *El {
	e.followEnd = true
	return e
}

// ScrollStart puts a Scroll at y (logical pixels down its content) the
// first time it's laid out with this key, and again whenever the key
// changes: a timeline opening at the current hour, a page at its anchor.
// Scrolling after that is the user's.
func (e *El) ScrollStart(key string, y float32) *El {
	e.scrollKey, e.scrollStart = key, y
	return e
}

// EdgeFade fades a Scroll's content out over px at each edge with more
// content beyond it, into c (the background behind the Scroll), so the
// cut-off reads as "more this way". The fade grows in over the first px
// of scrolling.
func (e *El) EdgeFade(px float32, c Color) *El {
	e.fadePx, e.fadeColor = px, c
	return e
}

// Placeholder is shown, dimmed, while a TextInput is empty.
func (e *El) Placeholder(s string) *El { e.placeholder = s; return e }

// Edition numbers a TextInput's value: when it changes, the value is taken
// whatever has been typed. (Without it, a value the input itself reported
// lately is taken for an echo, and typing since then stands.) For apps
// that refuse edits by giving the old value back.
func (e *El) Edition(n uint64) *El { e.edition = n; return e }

// SelectedAt puts a TextInput's caret, and the other end of its selection
// (anchor, the same for none), at these runes when edition changes; show
// scrolls the caret into view, else the text stays where it is. (A web
// page's scripts select in its fields.)
func (e *El) SelectedAt(edition uint64, anchor, caret int, show bool) *El {
	e.selectedEd, e.selectedAt, e.selectedShow = edition, [2]int{anchor, caret}, show
	return e
}

// ScrolledTo scrolls a TextInput's text to x and y (logical pixels from
// its start) when edition changes, and leaves it there until the caret
// moves or the text changes. (A web page's scripts scroll its fields.)
func (e *El) ScrolledTo(edition uint64, x, y float32) *El {
	e.scrolledEd, e.scrolledTo = edition, [2]float32{x, y}
	return e
}

// Limit has f say what of a text put into a TextInput (typed, pasted) goes
// in, between the text before and after it: "" for none.
func (e *El) Limit(f func(before, put, after string) string) *El { e.limit = f; return e }

// AtRest shows a TextInput's text as web pages' fields do while it hasn't
// the focus: from its start, wherever the caret is, which starts there
// too. With ellipsis, text that's too long ends in "…" then, and a
// placeholder that is always does.
func (e *El) AtRest(ellipsis bool) *El { e.atRest, e.restDots = true, ellipsis; return e }

// Typesetting lays out a text field's text in place of the toolkit: a web
// page's, in its element's styles.
type Typesetting struct {
	// Key is the same as long as the same text is laid out the same.
	Key any
	// Rows lays out a line of the text (what's between two new lines;
	// first: its first), scale device pixels to the logical one.
	Rows func(ts *text.System, line string, first bool, scale float32) []text.Row
	// Rest is Rows for a field of one line that hasn't the focus, if
	// that's different (cut short with an ellipsis).
	Rest func(ts *text.System, line string, first bool, scale float32) []text.Row
	// Placeholder is Rows for the placeholder, in PlaceholderColor.
	Placeholder      func(ts *text.System, line string, first bool, scale float32) []text.Row
	PlaceholderColor Color
	// Bleed is how far past the field's edges the text shows as it
	// scrolls or is too tall: top, right, bottom, left.
	Bleed [4]float32
	// Caret is its caret's shape: a bar, unless it's "block" (over the
	// next character) or "underscore"; at the end as wide as CaretEnd.
	// Steady: it doesn't blink.
	Caret    string
	CaretEnd float32
	Steady   bool
	// InOrder has the left and right arrows go through the text in its
	// order, as browsers do, not by where it is on screen; RTL: it's a
	// paragraph written right to left, so left goes on.
	InOrder, RTL bool
}

// Typeset has a TextInput's or TextArea's text, and its placeholder,
// laid out by t: its fonts, its lines and where they break.
func (e *El) Typeset(t *Typesetting) *El { e.typeset = t; return e }

// Masked makes a TextInput a password field: its text shows as dots, and
// can't be copied or cut.
func (e *El) Masked() *El { e.masked = true; return e }

// SelectionColors are what a text field's selected text is drawn on and
// in (nil: the theme's, and the text's own).
func (e *El) SelectionColors(bg, fg *Color) *El {
	e.selBg, e.selFg = bg, fg
	return e
}

// CaretColor is what a text field's caret is drawn in, in place of the
// theme's accent.
func (e *El) CaretColor(c Color) *El {
	e.caretCol = &c
	return e
}

// Bare drops a text field's own box: no background, border, padding,
// rounding or focus ring, for a field drawn inside a box of something
// else's (a web page's styled input).
func (e *El) Bare() *El {
	e.style.Background, e.style.BorderWidth, e.style.Padding, e.style.Radius = Transparent, 0, Edges{}, [4]float32{}
	e.style.Shadows = nil
	e.hover, e.focus = nil, nil
	return e
}
