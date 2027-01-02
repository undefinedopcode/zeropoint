package zeropoint

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

// Toasts: short notices in a corner of the window, over the app. The app
// keeps the list (adding, updating by Key, removing when told); the
// Toaster owns how they come and go: they slide in from the corner's
// edge, close up as one leaves (Exit, AnimateLayout), time out (paused
// while the pointer is over them or the window isn't focused, so none is
// missed), and can be closed, swiped away toward the edge, or dismissed
// with Escape.

// ToastKind is what a toast is about: the colour of its edge.
type ToastKind uint8

const (
	ToastInfo ToastKind = iota
	ToastSuccess
	ToastWarning
	ToastError
)

// ToastButton is one of a toast's buttons; choosing it sends ToastAction.
type ToastButton struct {
	ID, Label string
	Primary   bool // the expected choice (and the one FocusToasts focuses)
}

// Toast is one notice.
type Toast struct {
	Key   string // stable: a toast with the same Key updates in place
	Title string
	Body  string // optional; up to three lines
	Icon  *IconImage
	// Media is shown instead of Icon: any element (a TerminalPreview, an
	// image), sized and clipped to a thumbnail.
	Media   *El
	Kind    ToastKind
	Buttons []ToastButton
	// Timeout dismisses it (ToastDismissed, ToastTimeout) after this long
	// shown; 0 keeps it until it's closed. A change to its title, body,
	// kind or timeout starts it again.
	Timeout time.Duration
	// Progress shows a bar from 0 to 1; NoProgress (or less) for none.
	Progress float64
	// Snack makes it a snackbar: one line in a pill of the text's colour
	// (dark on a light theme, light on a dark one), its icon in the
	// kind's colour, its buttons small pills ("Project saved · Undo").
	// Its Body, Media and Progress aren't shown.
	Snack bool
}

// NoProgress is a Toast without a progress bar.
const NoProgress = -1

// Corner is where a Toaster shows its toasts.
type Corner uint8

const (
	TopRight Corner = iota
	TopLeft
	BottomRight
	BottomLeft
	TopCenter
	BottomCenter
)

// ToasterSpec is how a Toaster lays its toasts out.
type ToasterSpec struct {
	Corner Corner
	Max    int     // shown at once (default 4); more say "+N more"
	Width  float32 // default 360
	Inset  Edges   // from the window's edges: clear a title bar or status bar
}

// ToastReason is why a toast was dismissed.
type ToastReason uint8

const (
	ToastTimedOut ToastReason = iota
	ToastClosed               // its close button, or Escape
	ToastSwiped               // dragged away toward the edge
)

// ToastAction reports a toast's button chosen.
type ToastAction struct {
	ID, Key, Action string // the Toaster's ID, the toast's Key, the button's ID
}

// ToastActivated reports a click on a toast (not on its buttons).
type ToastActivated struct{ ID, Key string }

// ToastDismissed reports a toast to remove: it timed out, or was closed or
// swiped away. Removing it from the list lets it leave.
type ToastDismissed struct {
	ID, Key string
	Reason  ToastReason
}

func (ToastAction) isEvent()    {}
func (ToastActivated) isEvent() {}
func (ToastDismissed) isEvent() {}

// toastMark is what makes an element part of a toast.
type toastMark struct {
	toaster, key string
	root         bool // the toast itself
	close        bool // its close button
	action       string
	primary      bool
	seq          int // root: its place in the list (newest highest)
	timeout      time.Duration
	stamp        string  // root: what restarts its timeout when it changes
	edge         float32 // root: the side it swipes away to (-1 left, 1 right, 0 either)
}

const toastMotion = 220 * time.Millisecond

// Toaster shows toasts (oldest first) in a corner, as the last layer of a
// Stack: only the toasts take clicks, the rest passes through to the app.
// Its events carry id: ToastAction, ToastActivated, ToastDismissed.
func Toaster(t *Theme, id string, toasts []Toast, spec ToasterSpec) *El {
	width := spec.Width
	if width <= 0 {
		width = 360
	}
	max := spec.Max
	if max <= 0 {
		max = 4
	}
	top := spec.Corner == TopRight || spec.Corner == TopLeft || spec.Corner == TopCenter
	x, edge := End, float32(1)
	switch spec.Corner {
	case TopLeft, BottomLeft:
		x, edge = Start, -1
	case TopCenter, BottomCenter:
		x, edge = Center, 0
	}
	y := End
	if top {
		y = Start
	}
	shown, extra := toasts, 0
	if len(toasts) > max {
		shown, extra = toasts[len(toasts)-max:], len(toasts)-max
	}
	first := len(toasts) - len(shown)
	items := make([]*El, 0, len(shown)+1)
	for i, ts := range shown {
		items = append(items, toastEl(t, id, ts, first+i, edge, top))
	}
	if top { // the newest nearest the corner
		for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
			items[i], items[j] = items[j], items[i]
		}
	}
	if extra > 0 {
		more := Row(Text(fmt.Sprintf("+%d more", extra)).Size(t.FontSize-1).Fg(t.TextDim)).Key("zeropoint:more").
			Padding(4, 10).Radius(99).Bg(t.Surface).Border(1, t.Border).Self(x)
		if t.spec().halo {
			haloRaise(t, more)
		}
		if top {
			items = append(items, more)
		} else {
			items = append([]*El{more}, items...)
		}
	}
	col := Col(items...).Gap(8).W(Px(width)).AnimateLayout(toastMotion)
	in := spec.Inset
	return Stack(col.Place(x, y).Margin(in.Top+12, in.Right+12, in.Bottom+12, in.Left+12)).Grow(1)
}

// toastEl is one toast.
func toastEl(t *Theme, id string, ts Toast, seq int, edge float32, top bool) *El {
	base := id + "/" + ts.Key
	accent := map[ToastKind]Color{ToastInfo: t.Accent, ToastSuccess: Hex("#3fb950"), ToastWarning: Hex("#d29922"),
		ToastError: t.Danger}[ts.Kind]
	if ts.Snack {
		return toastMotions(snackEl(t, base, id, ts, accent, edge), id, ts, seq, edge, top)
	}
	var lead *El
	switch {
	case ts.Media != nil:
		lead = Col(ts.Media.Grow(1)).W(Px(88)).H(Px(56)).Radius(6).Clip().Shrink(0).Border(1, t.Border)
	case ts.Icon != nil:
		lead = Icon(ts.Icon, 20).Fg(accent).Shrink(0).Margin(1, 0, 0, 0)
	}
	text := Col(Text(ts.Title).Bold().Ellipsis()).Gap(3).Grow(1).Shrink(1).MinW(Px(0))
	if ts.Body != "" {
		text.Kids(Text(ts.Body).Fg(t.TextDim).Size(t.FontSize - 1).MaxLines(3))
	}
	closeBtn := IconButton(t, base+"/close", IconClose).Size(11).Tooltip("Dismiss")
	closeBtn.toast = &toastMark{toaster: id, key: ts.Key, close: true}
	head := Row().Gap(10).Align(Start)
	if lead != nil {
		head.Kids(lead)
	}
	head.Kids(text, closeBtn)
	content := Col(head).Gap(10).Grow(1).MinW(Px(0))
	if ts.Progress >= 0 {
		content.Kids(ProgressBar(t, math.Min(ts.Progress, 1)))
	}
	if len(ts.Buttons) > 0 {
		row := Row(Spacer()).Gap(6)
		for _, b := range ts.Buttons {
			var e *El
			if b.Primary {
				e = PrimaryButton(t, base+"/a/"+b.ID, b.Label)
			} else {
				e = Button(t, base+"/a/"+b.ID, b.Label)
			}
			e.toast = &toastMark{toaster: id, key: ts.Key, action: b.ID, primary: b.Primary}
			row.Kids(e)
		}
		content.Kids(row)
	}
	stripe := Col().W(Px(3)).Radius(2).Bg(accent).Shrink(0)
	el := Row(stripe, content).Key(ts.Key).ID(base).Gap(10).Padding(12, 12, 12, 10).
		Bg(t.Surface).Radius(10).Border(1, t.Border).
		Cursor(CursorPointer).Transition(toastMotion).
		Hover(func(s *Style) { s.Background = t.Surface.Mix(t.Text, 0.04) })
	if t.spec().halo {
		haloPanel(t, el).Radius(16).Padding(14, 14, 14, 12).
			Hover(func(s *Style) { s.Background = haloPanelBg(t).Mix(t.Text, 0.04) })
	} else {
		el.Shadow(Shadow{Y: 6, Blur: 22, Color: Hex("#000000").WithAlpha(0.4)})
	}
	return toastMotions(el, id, ts, seq, edge, top)
}

// snackEl is a Snack toast: a pill in the text's colour.
func snackEl(t *Theme, base, id string, ts Toast, accent Color, edge float32) *El {
	bg, fg := t.Text, t.Window
	el := Row().Key(ts.Key).ID(base).Gap(10).Align(Center).H(Px(40)).Padding(0, 6, 0, 14).Radius(20).
		Bg(bg).Fg(fg).Cursor(CursorPointer).Transition(toastMotion).Shrink(0).MaxW(Pct(100))
	if t.spec().halo {
		el.style.Shadows = haloPop(t)
	} else {
		el.Shadow(Shadow{Y: 6, Blur: 22, Color: Hex("#000000").WithAlpha(0.4)})
	}
	switch {
	case edge > 0:
		el.Self(End)
	case edge < 0:
		el.Self(Start)
	default:
		el.Self(Center)
	}
	if ts.Kind == ToastSuccess { // a green that reads on the pill
		accent = Hex("#1f9d55")
		if t.IsLight() {
			accent = Hex("#3ccf7a")
		}
	}
	if ts.Icon != nil {
		el.Kids(Icon(ts.Icon, 16).Fg(accent).Shrink(0))
	}
	el.Kids(Text(ts.Title).Bold().Ellipsis().Shrink(1).MinW(Px(0)))
	for _, b := range ts.Buttons {
		btn := Row(Text(b.Label).Size(t.FontSize-1).Bold()).ID(base+"/a/"+b.ID).H(Px(28)).Padding(0, 12).Radius(14).
			Align(Center).Bg(fg.WithAlpha(0.16)).Fg(fg).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background = fg.WithAlpha(0.26) }).
			Active(func(s *Style) { s.Background = fg.WithAlpha(0.34) }).
			FocusVisible(func(s *Style) { s.Shadows = []Shadow{{Spread: 2, Color: t.Accent}} }).
			Focusable().Shrink(0).widget("button")
		btn.toast = &toastMark{toaster: id, key: ts.Key, action: b.ID, primary: b.Primary}
		el.Kids(btn)
	}
	closeBtn := Row(Icon(IconClose, 11)).ID(base + "/close").W(Px(28)).H(Px(28)).Radius(14).
		Justify(Center).Align(Center).Fg(fg.WithAlpha(0.7)).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground = fg.WithAlpha(0.16), fg }).
		Tooltip("Dismiss").Shrink(0).widget("icon-button")
	closeBtn.toast = &toastMark{toaster: id, key: ts.Key, close: true}
	return el.Kids(closeBtn)
}

// toastMotions gives a toast el its entrance and exit, and marks it as
// the toast's root.
func toastMotions(el *El, id string, ts Toast, seq int, edge float32, top bool) *El {
	// In from the corner's edge, and out the same way.
	from := func(s *Style) {
		s.Opacity = 0
		switch {
		case edge != 0:
			s.TranslateX = 40 * edge
		case top:
			s.TranslateY = -24
		default:
			s.TranslateY = 24
		}
	}
	el.Enter(from).Exit(from)
	el.toast = &toastMark{toaster: id, key: ts.Key, root: true, seq: seq, timeout: ts.Timeout, edge: edge,
		stamp: ts.Title + "\x00" + ts.Body + "\x00" + strconv.Itoa(int(ts.Kind)) + "\x00" + ts.Timeout.String()}
	return el
}

// ------------------------------------------------------------- window --

// toastClick turns a click on a toast into its event; it reports whether
// n was part of one.
func (w *Window) toastClick(n *node) bool {
	m := n.el.toast
	if m == nil {
		return false
	}
	switch {
	case m.close:
		w.dismissToast(n, ToastClosed)
	case m.action != "":
		w.emit(ToastAction{ID: m.toaster, Key: m.key, Action: m.action})
	case m.root:
		w.emit(ToastActivated{ID: m.toaster, Key: m.key})
	}
	return true
}

// dismissToast reports a toast to remove (once), from it or a part of it.
func (w *Window) dismissToast(n *node, why ToastReason) {
	m := n.el.toast
	for _, p := range pathTo(w.tree, n) { // its root, from a button
		if p.el.toast != nil && p.el.toast.root && p.el.toast.key == m.key {
			if p.toastSent {
				return
			}
			p.toastSent = true
		}
	}
	w.emit(ToastDismissed{ID: m.toaster, Key: m.key, Reason: why})
}

// tickToasts runs the shown toasts' timeouts: paused while the pointer's
// over a toast of the same Toaster, or the window isn't focused.
func (w *Window) tickToasts(roots []*node, now time.Time) {
	hovered := map[string]bool{}
	for _, n := range roots {
		if n.hovered || (w.drag.kind == dragSwipe && w.drag.node == n) {
			hovered[n.el.toast.toaster] = true
		}
	}
	for _, n := range roots {
		m := n.el.toast
		if m.stamp != n.toastStamp {
			n.toastStamp, n.toastLeft, n.toastLast, n.toastSent = m.stamp, m.timeout, time.Time{}, false
		}
		if m.timeout <= 0 || n.toastSent || n.leaving {
			continue
		}
		if hovered[m.toaster] || !w.windowFocused {
			n.toastLast = time.Time{}
			continue
		}
		if !n.toastLast.IsZero() {
			n.toastLeft -= now.Sub(n.toastLast)
		}
		n.toastLast = now
		if n.toastLeft <= 0 {
			n.toastSent = true
			w.emit(ToastDismissed{ID: m.toaster, Key: m.key, Reason: ToastTimedOut})
			continue
		}
		w.wakeBy(now.Add(n.toastLeft))
	}
}

// FocusToasts gives the keyboard to the newest toast: its primary button,
// else its first, else its close button (an app's shortcut, say). It
// reports whether there was one.
func (w *Window) FocusToasts() bool {
	var newest *node
	w.tree.walk(func(n *node) bool {
		if n.leaving || n.el.style.Hidden {
			return false
		}
		if m := n.el.toast; m != nil && m.root && (newest == nil || m.seq > newest.el.toast.seq) {
			newest = n
		}
		return true
	})
	if newest == nil {
		return false
	}
	var primary, first, closeBtn *node
	newest.walk(func(n *node) bool {
		if m := n.el.toast; m != nil && !m.root {
			switch {
			case m.close:
				closeBtn = n
			case m.primary && primary == nil:
				primary = n
			case first == nil:
				first = n
			}
		}
		return true
	})
	for _, n := range []*node{primary, first, closeBtn} {
		if n != nil {
			w.setFocus(n)
			w.dirty = true
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- swipe --

// toastRoot is the toast under the pointer, if any.
func (w *Window) toastRoot() *node {
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if m := w.hoverPath[i].el.toast; m != nil && m.root {
			return w.hoverPath[i]
		}
	}
	return nil
}

// maybeSwipe arms a swipe for a left press on a toast.
func (w *Window) maybeSwipe() {
	if w.drag.kind != dragNone {
		return
	}
	if n := w.toastRoot(); n != nil && !n.toastSent {
		w.drag = dragState{kind: dragSwipe, node: n, startX: w.ptrX, startY: w.ptrY}
	}
}

// swipeMove follows the pointer sideways, toward the toast's edge (or
// either way, for a centred one), with resistance the other way.
func (w *Window) swipeMove(d *dragState) {
	dx := w.ptrX - d.startX
	if !d.started {
		if math.Abs(float64(dx)) < dragThreshold {
			return
		}
		d.started = true
	}
	e := d.node.el.toast.edge
	if e != 0 && dx*e < 0 {
		dx /= 4
	}
	d.node.rdx.jump(dx * w.scale)
	d.node.toastLast = time.Time{}
	w.dirty = true
}

// swipeEnd dismisses a toast swiped far enough, else lets it spring back;
// it reports whether the release still counts as a click.
func (w *Window) swipeEnd(d dragState) bool {
	n := d.node
	if !d.started {
		return true
	}
	dx := n.rdx.cur
	e := n.el.toast.edge
	far := math.Abs(float64(dx)) > float64(n.abs.W)*0.3
	if far && (e == 0 || dx*e > 0) {
		w.dismissToast(n, ToastSwiped) // it leaves from where it was let go
	} else {
		n.rdx.target(0, 160*time.Millisecond, time.Now())
	}
	w.dirty = true
	return false
}
