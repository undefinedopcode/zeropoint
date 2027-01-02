package zeropoint

import (
	"time"

	"github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Overlays are content painted above the window's tree: popovers
// (including menus) attached to elements, and tooltips. An overlay is laid
// out on its own, sized to its content, and placed beside its anchor
// element: below it, or above when there's no room below, and shifted to
// stay inside the window. Overlays are painted after the tree, outside any
// clip, and hit-tested before it.

// Side is where an overlay goes relative to its anchor.
type Side uint8

const (
	SideBelow Side = iota
	SideAbove
	SideRight // beside, top-aligned: for submenus
	SideLeft
)

const (
	popoverGap   = 4 // logical pixels between the anchor and the overlay
	tooltipDelay = 600 * time.Millisecond
	tooltipWarm  = 500 * time.Millisecond // after one hides, the next shows at once
)

// Popover attaches content that floats beside e while open is set: below
// it by default (see PopoverSide). It fades in and out. A press outside
// both e and the popover, or Escape, sends Dismiss with e's ID; the app
// closes the popover by passing open = false. Up and Down move focus
// through the popover's focusable elements.
func (e *El) Popover(open bool, content *El) *El {
	op, ty := float32(1), float32(0)
	if !open {
		op, ty = 0, -4
	}
	if content.style.Transition == 0 {
		content.style.Transition = 120 * time.Millisecond
	}
	content.Opacity(op).Translate(0, ty).Inert(!open).BlockClicks().
		Enter(func(s *Style) { s.Opacity, s.TranslateY = 0, -4 })
	e.popover, e.popOpen = content, open
	return e
}

// PopoverAt is Popover placed at a point (x, y) in e, in logical pixels
// from its top left, rather than beside it: a context menu, opened where
// a Click{Button: ButtonRight} reports it was. The popover's top left goes
// at the point, flipped or slid to fit. A press anywhere but in the
// popover, e included, sends Dismiss.
func (e *El) PopoverAt(open bool, x, y float32, content *El) *El {
	e.Popover(open, content)
	e.popAt, e.popX, e.popY = true, x, y
	return e
}

// anchorRect is where a's popover is placed beside (physical pixels): a
// itself, or its PopoverAt point (an empty rectangle).
func anchorRect(a *node, scale float32) render.Rect {
	if a.el.popAt {
		return render.Rect{X: a.abs.X + a.el.popX*scale, Y: a.abs.Y + a.el.popY*scale}
	}
	if a.el.role == roleSubmenu { // its first item level with it
		r := a.abs
		r.Y -= subMenuPad * scale
		return r
	}
	return a.abs
}

// popGap is the space between a popover and what it's placed beside.
func popGap(a *node) float32 {
	if a.el.popAt {
		return 0
	}
	if a.el.role == roleSubmenu { // against its menu's edge
		return subMenuPad
	}
	return popoverGap
}

// PopoverSide sets which side of e its popover appears on.
func (e *El) PopoverSide(s Side) *El { e.popSide = s; return e }

// Tooltip shows s in a small floating label after the pointer rests on e.
func (e *El) Tooltip(s string) *El { e.tooltip = s; return e }

// TooltipSide sets which side of e its tooltip appears on (below it, by
// default): beside a column of icons, where it hides none of them.
func (e *El) TooltipSide(s Side) *El { e.tipSide = s; return e }

// Menu is a panel of MenuItems (and MenuSeparators), for use as popover
// content.
func Menu(t *Theme, items ...*El) *El {
	if t.spec().mac {
		return macMenu(t, Col(items...)).widget("menu")
	}
	if t.spec().halo {
		return haloPanel(t, Col(items...).Padding(5).Gap(1).MinW(Px(180))).Radius(12).widget("menu")
	}
	return Col(items...).Padding(4).Gap(1).MinW(Px(180)).
		Bg(t.Surface).Border(1, t.Border).Radius(8).
		Shadow(Shadow{Y: 6, Blur: 24, Color: Hex("#000000").WithAlpha(0.4)}).
		widget("menu")
}

// MenuItem is a menu entry; choosing it sends Click with its id. Shortcut
// is shown dimmed on the right ("" for none).
func MenuItem(t *Theme, id, label, shortcut string) *El {
	row := Row(Text(label), Spacer())
	row.menuLabel, row.menuKeys = label, shortcut // (for a native menu)
	if t.spec().mac {
		if shortcut != "" {
			row.Kids(macShortcut(t, chordText(ChordLabel(shortcut), t.FontSize, macLabel3(t)).Margin(0, 0, 0, 24)))
		}
		return macMenuItem(t, row.ID(id)).widget("menu-item")
	}
	if shortcut != "" {
		row.Kids(chordText(ChordLabel(shortcut), t.FontSize-1, t.TextDim).Margin(0, 0, 0, 24))
	}
	pv, r := float32(5), float32(5)
	if t.spec().halo {
		pv, r = 7, 8
	}
	return row.ID(id).Focusable().Align(Center).Padding(pv, 10).Radius(r).
		Cursor(CursorPointer).Transition(t.Transition / 2).
		Hover(func(s *Style) { s.Background = t.Hover }).
		Focused(func(s *Style) { s.Background = t.Accent.WithAlpha(0.25) }).
		widget("menu-item")
}

// tickColor is a menu's tick's color: the accent, as Halo has it on a
// surface.
func tickColor(t *Theme) Color {
	if t.spec().halo {
		return haloOnTint(t)
	}
	return t.Accent
}

// MenuCheck is a MenuItem with a tick shown while checked: a toggle in a
// menu (sends Click; the app flips it). Radio-style groups are MenuChecks
// with one checked.
func MenuCheck(t *Theme, id, label, shortcut string, checked bool) *El {
	if t.spec().mac { // the tick in the items' left margin, in the label's color
		e := MenuItem(t, id, label, shortcut)
		e.kids = append([]*El{macTick(checked)}, e.kids...)
		e.on = checked
		return e.Gap(3).Padding(0, 9, 0, 6).widget("menu-check")
	}
	tick := Icon(IconCheck, 14).Fg(tickColor(t))
	if !checked {
		tick.Opacity(0)
	}
	e := MenuItem(t, id, label, shortcut)
	e.kids = append([]*El{tick}, e.kids...)
	e.on = checked
	return e.Gap(6).Padding(5, 10, 5, 6).widget("menu-check")
}

// MenuSeparator is a thin rule between groups of menu items.
func MenuSeparator(t *Theme) *El {
	if t.spec().mac {
		return Col().H(Px(1)).Bg(macSeparator(t)).Margin(5, 9).widget("menu-separator")
	}
	return Col().H(Px(1)).Bg(t.Border).Margin(4, 6).widget("menu-separator")
}

// tipBg is a tooltip's background: darker than the surface in a dark
// theme; the surface in a light one.
func tipBg(t *Theme) Color {
	if t.IsLight() {
		return t.Surface
	}
	return t.Surface.Mix(Hex("#000000"), 0.25)
}

func tooltipEl(t *Theme, s string) *El {
	if t.spec().mac { // small, a hairline, a light shadow
		bg := Hex("#fbfbfb")
		if !t.IsLight() {
			bg = Hex("#3a3a3c")
		}
		return Col(Text(s).Size(11)).Padding(2, 6).Bg(bg).Border(0.5, macSeparator(t)).Radius(4).
			Shadow(Shadow{Y: 2, Blur: 7, Color: black.WithAlpha(0.18)}).
			Transition(100 * time.Millisecond).
			Enter(func(s *Style) { s.Opacity = 0 }).
			widget("tooltip")
	}
	if t.spec().halo { // (solid: it's small, and over words)
		e := Col(Text(s).Size(max(10, t.FontSize-1))).Padding(5, 9).Radius(7).
			Transition(100 * time.Millisecond).
			Enter(func(s *Style) { s.Opacity = 0 })
		return haloRaise(t, e).widget("tooltip")
	}
	return Col(Text(s).Size(max(10, t.FontSize-1))).Padding(4, 8).
		Bg(tipBg(t)).Border(1, t.Border).Radius(5).
		Shadow(Shadow{Y: 3, Blur: 10, Color: Hex("#000000").WithAlpha(0.35)}).
		Transition(100 * time.Millisecond).
		Enter(func(s *Style) { s.Opacity = 0 }).
		widget("tooltip")
}

// overlay is one overlay painted this frame.
type overlay struct {
	anchor *node // nil for the tooltip
	root   *node
	tip    bool
	popup  *popupSurf // the popup surface it's shown in, if any
}

// layoutOverlay sizes an overlay's tree to its content.
func layoutOverlay(n *node, c *frameCtx, maxW, maxH float32) {
	root := n.buildLayout(c, false)
	layout.Compute(root, maxW, maxH)
}

// placeOverlay positions an overlay of size (w, h) beside the anchor
// rectangle a, inside bounds (all physical pixels).
func placeOverlay(a render.Rect, w, h float32, side Side, gap float32, center bool, bounds render.Rect) (float32, float32) {
	var x, y float32
	switch side {
	case SideBelow, SideAbove:
		x = a.X
		if center {
			x = a.X + (a.W-w)/2
		}
		below, above := a.Y+a.H+gap, a.Y-gap-h
		fitsBelow, fitsAbove := below+h <= bounds.Y+bounds.H, above >= bounds.Y
		y = below
		if (side == SideAbove && (fitsAbove || !fitsBelow)) || (side == SideBelow && !fitsBelow && fitsAbove) {
			y = above
		}
	case SideRight, SideLeft:
		y = a.Y
		if center {
			y = a.Y + (a.H-h)/2
		}
		right, left := a.X+a.W+gap, a.X-gap-w
		fitsRight, fitsLeft := right+w <= bounds.X+bounds.W, left >= bounds.X
		x = right
		if (side == SideLeft && (fitsLeft || !fitsRight)) || (side == SideRight && !fitsRight && fitsLeft) {
			x = left
		}
	}
	x = max(bounds.X, min(x, bounds.X+bounds.W-w))
	y = max(bounds.Y, min(y, bounds.Y+bounds.H-h))
	return float32(int(x + 0.5)), float32(int(y + 0.5))
}

// contentBounds is the window's frame in physical pixels: overlays stay
// inside it.
func (w *Window) contentBounds(scale float32) render.Rect {
	m := float32(w.margin())
	return render.Rect{X: m * scale, Y: m * scale, W: float32(w.width) * scale, H: float32(w.height) * scale}
}

// paintOverlays lays out and paints the popovers whose anchors were
// painted this frame (c.anchors, in paint order; popovers inside
// popovers add to it as they paint), then the tooltip.
func (w *Window) paintOverlays(l *render.List, c *frameCtx, now time.Time) {
	w.updateHoverCard(now) // one due opens or closes next frame
	w.updateRest(now)
	w.updateSubmenus(now)
	bounds := w.contentBounds(c.scale)
	w.overlays = w.overlays[:0]
	for i := 0; i < len(c.anchors); i++ {
		a := c.anchors[i]
		if w.nativePopup(a) {
			continue // the platform shows it
		}
		p := a.pop
		if !w.noPopups {
			// Popovers go in popup surfaces; a closing one just goes.
			if a.el.popOpen {
				w.paintPopup(a, c, w.popupOf(a))
			}
			continue
		}
		if p.ln == nil || c.relayout {
			layoutOverlay(p, c, bounds.W, bounds.H)
		}
		lay := p.ln.Layout
		x, y := placeOverlay(anchorRect(a, c.scale), lay.W, lay.H, a.el.popSide, popGap(a)*c.scale, false, bounds)
		p.paint(l, c, x-lay.X, y-lay.Y, 1)
		w.overlays = append(w.overlays, overlay{anchor: a, root: p})
	}
	if t := w.tip; t.anchor != nil && !t.suppressed {
		due := t.since.Add(t.delay)
		if now.Before(due) {
			if w.wakeAt.IsZero() || due.Before(w.wakeAt) {
				w.wakeAt = due
			}
			return
		}
		if w.tip.root == nil || w.tip.root.el.kids[0].text != t.anchor.el.tooltip {
			w.tip.root = reconcile(nil, tooltipEl(w.theme, t.anchor.el.tooltip))
			w.tip.shownAt = now
		}
		r := w.tip.root
		r.restyle(c, c.rootIn)
		var relayout bool // laid out every frame anyway
		w.animating = r.animate(now, &relayout) || w.animating
		layoutOverlay(r, c, bounds.W, bounds.H)
		lay := r.ln.Layout
		x, y := placeOverlay(t.anchor.abs, lay.W, lay.H, t.anchor.el.tipSide, (popoverGap+2)*c.scale, true, bounds)
		r.paint(l, c, x-lay.X, y-lay.Y, 1)
		w.overlays = append(w.overlays, overlay{root: r, tip: true})
		w.tip.visible = true
	}
}

// overlayHit is the hover path through the topmost overlay under the
// physical point (x, y), or nil. Tooltips don't take the pointer.
func (w *Window) overlayHit(x, y float32) []*node {
	for i := len(w.overlays) - 1; i >= 0; i-- {
		o := w.overlays[i]
		if o.tip {
			continue
		}
		if p := o.root.hitPath(x, y, nil); len(p) > 0 {
			return p
		}
	}
	return nil
}

// openPopovers are the anchors of the popovers open this frame,
// innermost last.
func (w *Window) openPopovers() []*node {
	var out []*node
	for _, o := range w.overlays {
		if o.anchor != nil && o.anchor.el.popOpen {
			out = append(out, o.anchor)
		}
	}
	return out
}

func contains(root, n *node) bool {
	found := false
	root.walk(func(m *node) bool {
		found = found || m == n
		return !found
	})
	return found
}

// within reports whether the hover path is on anchor a or inside its
// popover, counting popovers opened from inside a's popover (submenus).
func (w *Window) within(a *node, path []*node) bool {
	for _, n := range path {
		if (n == a && !a.el.popAt) || n == a.pop {
			return true
		}
	}
	if len(path) == 0 {
		return false
	}
	for o := w.overlayContaining(path[0]); o != nil && o.anchor != nil; o = w.overlayContaining(o.anchor) {
		if contains(a.pop, o.anchor) {
			return true
		}
	}
	return false
}

// overlayContaining is the overlay whose tree holds n, or nil.
func (w *Window) overlayContaining(n *node) *overlay {
	// The innermost: a menu's tree holds its submenus' too, and in popups
	// a menu's overlay comes before its submenu's.
	var in *overlay
	for i := range w.overlays {
		if o := &w.overlays[i]; !o.tip && contains(o.root, n) && (in == nil || contains(in.root, o.root)) {
			in = o
		}
	}
	return in
}

// dismissOutside sends Dismiss for each open popover the press at the
// current hover path is outside of. It reports whether the press should be
// swallowed: it landed outside every open popover.
func (w *Window) dismissOutside() bool {
	open := w.openPopovers()
	if len(open) == 0 {
		return false
	}
	dismissed, insideAny := false, false
	for i := len(open) - 1; i >= 0; i-- {
		a := open[i]
		if w.within(a, w.hoverPath) {
			insideAny = true
			continue
		}
		if !w.dismissSelect(a) {
			w.emit(Dismiss{ID: a.el.id})
		}
		dismissed = true
	}
	return dismissed && !insideAny
}

// popoverKey handles Escape and arrow keys while a popover is open.
func (w *Window) popoverKey(k Key, mods Mods) bool {
	open := w.openPopovers()
	if len(open) == 0 || mods&(ModCtrl|ModAlt|ModSuper) != 0 {
		return false
	}
	a := open[len(open)-1]
	switch k {
	case KeyEscape:
		if c := a.el.popover; c != nil && c.cancel != "" { // a coachmark: its own
			w.emit(Click{ID: c.cancel, Button: ButtonLeft, Count: 1})
			return true
		}
		if !w.dismissSelect(a) {
			w.emit(Dismiss{ID: a.el.id})
		}
		if w.focus != nil && contains(a.pop, w.focus) && a.el.focusable {
			w.setFocus(a)
		}
		return true
	case KeyRight:
		if f := w.focus; f != nil && f.el.role == roleSubmenu {
			w.setSubOpen(f, true, true)
			return true
		}
		return false
	case KeyLeft:
		if a.el.role != roleSubmenu {
			return false
		}
		w.setSubOpen(a, false, false)
		w.setFocus(a)
		return true
	case KeyUp, KeyDown:
		fs := w.focusables(a.pop)
		if len(fs) == 0 {
			return false
		}
		i := -1
		for j, n := range fs {
			if n == w.focus {
				i = j
			}
		}
		switch {
		case i < 0 && k == KeyUp:
			i = len(fs) - 1
		case i < 0:
			i = 0
		case k == KeyUp:
			i = (i - 1 + len(fs)) % len(fs)
		default:
			i = (i + 1) % len(fs)
		}
		w.setFocus(fs[i])
		return true
	}
	return false
}

// tooltip state: the element the pointer rests on and when it got there.
type tooltipState struct {
	anchor     *node
	since      time.Time
	delay      time.Duration
	suppressed bool // a press or key hid it until the pointer moves on
	visible    bool
	shownAt    time.Time
	hiddenAt   time.Time
	root       *node
}

// updateTooltip follows the hover path.
func (w *Window) updateTooltip() {
	var a *node
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		if w.hoverPath[i].el.hoverCard != nil {
			break // its card stands in for a tooltip
		}
		if w.hoverPath[i].el.tooltip != "" {
			a = w.hoverPath[i]
			break
		}
	}
	if a == w.tip.anchor {
		return
	}
	now := time.Now()
	if w.tip.visible {
		w.tip.hiddenAt = now
	}
	delay := tooltipDelay
	if w.theme.spec().mac {
		delay = 900 * time.Millisecond // macOS's are slow to come
	}
	if now.Sub(w.tip.hiddenAt) < tooltipWarm {
		delay = 0
	}
	w.tip = tooltipState{anchor: a, since: now, delay: delay, hiddenAt: w.tip.hiddenAt}
	w.dirty = true
}

// hideTooltip hides the tooltip until the pointer moves to another element.
func (w *Window) hideTooltip() {
	if w.tip.anchor == nil || w.tip.suppressed {
		return
	}
	if w.tip.visible {
		w.tip.hiddenAt = time.Now()
	}
	w.tip.suppressed, w.tip.visible, w.tip.root = true, false, nil
	w.dirty = true
}
