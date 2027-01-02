package zeropoint

import (
	"math"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Popovers can live in popup surfaces (xdg_popup on Wayland) rather than
// in the window: the compositor places them beside their anchor, so they
// can extend past the window's edges, and dismisses them when the user
// clicks another application.
//
// The toolkit keeps one coordinate space. A popup's tree is laid out and
// hit-tested where the compositor put the popup, in the window's own
// (physical, surface) coordinates, and painted into the popup's draw list,
// shifted to the popup surface's origin. Pointer events from the popup are
// shifted the other way before the window handles them. Focus, hover,
// clicks and keys then work exactly as for in-window popovers.

// popupMargin is the least transparent room around a popup's content for
// its shadow, in logical pixels; popupMarginMax the most.
const popupMargin, popupMarginMax = 32, 96

// shadowRoom is the room the shadows round a box need, in logical pixels.
func shadowRoom(shadows []Shadow) int {
	room := float32(popupMargin)
	for _, s := range shadows {
		if !s.Inset && s.Color.A > 0 {
			off := float32(math.Max(math.Abs(float64(s.X)), math.Abs(float64(s.Y))))
			room = max(room, off+1.25*s.Blur+s.Spread) // (a blur's tail is long)
		}
	}
	return min(popupMarginMax, int(math.Ceil(float64(room))))
}

// maxPopup is the largest a popup is laid out (logical pixels): far
// beyond any screen, but its surface's buffer stays within what GPUs
// allocate (a popover sized by a very long line of text used to ask
// for one 14,000 pixels wide, and the swap crashed in the driver).
const maxPopup = 4096

// popupSurf is a popover shown in its own surface.
type popupSurf struct {
	native     platform.Popup
	anchor     *node
	parent     *popupSurf // for popovers opened from inside another popup
	place      platform.PopupPlacement
	configured bool
	serial     uint32 // configure to ack in the next frame
	x, y       int    // geometry position relative to the window's geometry (logical)
	w, h       int    // geometry size (logical)
	room       int    // round the content, for its shadow (shadowRoom)
	list       render.List
	painted    bool // list holds a frame for the current configure
}

// origin is the popup surface's top left in the window's surface
// coordinates (logical pixels).
func (p *popupSurf) origin(m int) (float32, float32) {
	return float32(m + p.x - p.room), float32(m + p.y - p.room)
}

// wantPopup records that anchor a's popover should be in a popup placed
// as described; syncPopups makes it so.
type popupWant struct {
	place  platform.PopupPlacement
	parent *popupSurf
}

// paintPopup lays out an open popover as a popup. Once the compositor has
// placed it, its tree is painted into the popup's list and joins the
// overlays; until then nothing is drawn.
func (w *Window) paintPopup(a *node, c *frameCtx, parent *popupSurf) {
	sc := c.scale
	p := a.pop
	if p.ln == nil || c.relayout {
		layoutOverlay(p, c, maxPopup*sc, maxPopup*sc) // a popup isn't limited by the window
	}
	lay := p.ln.Layout
	m := float32(w.margin())
	r := anchorRect(a, sc)
	ax, ay := r.X/sc-m, r.Y/sc-m
	if parent != nil { // relative to the parent popup's geometry
		ax, ay = ax-float32(parent.x), ay-float32(parent.y)
	}
	place := platform.PopupPlacement{
		Anchor: [4]int{int(math.Round(float64(ax))), int(math.Round(float64(ay))),
			int(math.Round(float64(r.W / sc))), int(math.Round(float64(r.H / sc)))},
		W:    min(maxPopup, int(math.Ceil(float64(lay.W/sc)))),
		H:    min(maxPopup, int(math.Ceil(float64(lay.H/sc)))),
		Side: int(a.el.popSide), Gap: int(popGap(a)), Grab: true,
	}
	w.popupWant[a] = popupWant{place: place, parent: parent}
	ps := w.popups[a]
	if ps == nil || !ps.configured {
		return
	}
	ps.room = shadowRoom(p.style.Shadows)
	// Whole-pixel shift between the window's space and the popup's, so
	// glyphs stay on the pixel grid.
	ox, oy := ps.origin(w.margin())
	tx, ty := float32(math.Round(float64(ox*sc))), float32(math.Round(float64(oy*sc)))
	in := float32(math.Round(float64(ps.room) * float64(sc)))
	ps.list.Reset()
	c.popup = true
	p.paint(&ps.list, c, tx+in-lay.X, ty+in-lay.Y, 1)
	c.popup = false
	ps.list.Translate(-tx, -ty)
	ps.painted = true
	w.overlays = append(w.overlays, overlay{anchor: a, root: p, popup: ps})
}

// popupOf is the popup a node is painted in, if any.
func (w *Window) popupOf(n *node) *popupSurf {
	for i := range w.overlays {
		if o := &w.overlays[i]; o.popup != nil && contains(o.root, n) {
			return o.popup
		}
	}
	return nil
}

// syncPopups creates, moves and destroys popup surfaces to match what the
// last frame wanted. A platform without popups turns them off for the
// window: popovers then stay inside it.
func (w *Window) syncPopups() {
	for a, want := range w.popupWant {
		ps := w.popups[a]
		if ps != nil && ps.place == want.place {
			continue
		}
		if ps != nil && ps.native.Reposition(want.place) {
			ps.place = want.place
			continue
		}
		if ps != nil {
			ps.native.Destroy()
		}
		var parent interface {
			NewPopup(platform.PopupPlacement) (platform.Popup, error)
		} = w.native
		if want.parent != nil {
			pp, ok := want.parent.native.(interface {
				NewPopup(platform.PopupPlacement) (platform.Popup, error)
			})
			if !ok {
				w.noPopups, w.dirty = true, true
				continue
			}
			parent = pp
		}
		native, err := parent.NewPopup(want.place)
		if err != nil {
			w.noPopups, w.dirty = true, true
			w.destroyPopups()
			return
		}
		w.popups[a] = &popupSurf{native: native, anchor: a, parent: want.parent, place: want.place, room: popupMargin}
	}
	for a, ps := range w.popups {
		if _, ok := w.popupWant[a]; !ok {
			w.destroyPopup(a, ps)
		}
	}
	clear(w.popupWant)
}

func (w *Window) destroyPopup(a *node, ps *popupSurf) {
	ps.native.Destroy()
	delete(w.popups, a)
	if w.ptrPopup == ps {
		w.ptrPopup = nil
	}
	if w.kbdPopup == ps {
		// It still had the keyboard, so the compositor returns it to the
		// window (had the user clicked another app, the popup would have
		// lost it first).
		w.kbdPopup, w.mainFocused = nil, true
		w.focusChanged()
	}
	w.dirty = true
}

func (w *Window) destroyPopups() {
	for a, ps := range w.popups {
		w.destroyPopup(a, ps)
	}
}

// renderPopups draws the popups that have a fresh frame.
func (w *Window) renderPopups(scale float32, intScale int) error {
	a := w.app
	for _, ps := range w.popups {
		if !ps.configured || !ps.painted {
			continue
		}
		ps.painted = false
		surfW, surfH := ps.w+2*ps.room, ps.h+2*ps.room
		f := platform.Frame{
			Serial:   ps.serial,
			SurfaceW: surfW, SurfaceH: surfH,
			IntScale: intScale,
			Geometry: [4]int{ps.room, ps.room, ps.w, ps.h},
			Input:    [4]int{ps.room, ps.room, ps.w, ps.h},
		}
		if w.intScale {
			f.BufferW, f.BufferH = surfW*intScale, surfH*intScale
		} else {
			f.BufferW = int(math.Round(float64(float32(surfW) * scale)))
			f.BufferH = int(math.Round(float64(float32(surfH) * scale)))
		}
		if err := ps.native.Prepare(f); err != nil {
			return err
		}
		if err := a.draw(ps.native, &ps.list, f.BufferW, f.BufferH, true); err != nil {
			return err
		}
		a.present()
		if err := ps.native.Present(); err != nil {
			return err
		}
		ps.serial = 0
	}
	return nil
}

// popupEvent handles an event from one of the window's popups.
func (w *Window) popupEvent(e platform.PopupEvent) {
	var ps *popupSurf
	for _, p := range w.popups {
		if p.native == e.Popup {
			ps = p
		}
	}
	if ps == nil {
		return // already destroyed
	}
	switch ev := e.Event.(type) {
	case platform.PopupConfigureEvent:
		ps.x, ps.y, ps.serial, ps.configured = ev.X, ev.Y, ev.Serial, true
		if ev.W > 0 && ev.H > 0 {
			ps.w, ps.h = min(ev.W, maxPopup), min(ev.H, maxPopup)
		} else {
			ps.w, ps.h = ps.place.W, ps.place.H
		}
		if ps.parent != nil { // relative to the parent popup: make it the window's
			ps.x, ps.y = ps.x+ps.parent.x, ps.y+ps.parent.y
		}
		w.needRender, w.styleDirty = true, true
	case platform.PopupDoneEvent:
		// The user clicked another application (or the compositor closed
		// it). A press on the anchor that may follow mustn't reopen it.
		w.dismissedAnchor, w.dismissedAt = ps.anchor, time.Now()
		w.emit(Dismiss{ID: ps.anchor.el.id})
		w.destroyPopup(ps.anchor, ps)
	case platform.PointerEvent:
		ox, oy := ps.origin(w.margin())
		switch ev.Kind {
		case platform.PointerEnter, platform.PointerMove:
			w.ptrPopup = ps
		case platform.PointerLeave:
			if w.ptrPopup == ps {
				w.ptrPopup = nil
			}
		}
		ev.X, ev.Y = ev.X+ox, ev.Y+oy
		w.pointer(ev)
	case platform.FocusEvent:
		if ev.Focused {
			w.kbdPopup = ps
		} else if w.kbdPopup == ps {
			w.kbdPopup = nil
		}
		w.focusChanged()
	case platform.KeyEvent:
		w.handle(ev)
	}
}

// focusChanged recomputes whether the window has the keyboard: its own
// surface or one of its popups.
func (w *Window) focusChanged() {
	f := w.mainFocused || w.kbdPopup != nil
	if f != w.windowFocused {
		w.windowFocused = f
		w.blinkStart = time.Now()
		w.dirty, w.styleDirty = true, true // WindowInactive styles
	}
}

// inactive: the window has been told it lost the keyboard, to another
// window (El.WindowInactive). Before it hears either way, it's active.
func (w *Window) inactive() bool { return w.focusSeen && !w.windowFocused }

// showFocus sets whether the focus shows (El.FocusVisible): keys show it,
// the pointer hides it.
func (w *Window) showFocus(on bool) {
	if w.focusVisible != on {
		w.focusVisible, w.styleDirty = on, true
	}
}

// flushFocus reports a change of keyboard focus to the app once the
// events that came together are handled: moving focus between the window
// and its popup (a leave and an enter) isn't a change.
func (w *Window) flushFocus() {
	w.syncWebActive()
	if w.focusSeen && (!w.focusSent || w.windowFocused != w.focusReported) {
		w.focusSent, w.focusReported = true, w.windowFocused
		w.emit(Focus{Focused: w.windowFocused})
	}
}
