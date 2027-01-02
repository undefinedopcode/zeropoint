package zeropoint

import "time"

// Hover cards: richer tooltips, made of elements, that the pointer can
// move into (to click a link in one, say).

const (
	hoverCardDelay = 600 * time.Millisecond // resting on the element before it shows
	hoverCardGrace = 250 * time.Millisecond // off both it and the card before it goes
)

// HoverCard gives e a card (any elements: a preview, details, links)
// shown below it once the pointer has rested on it a moment, and kept
// while the pointer is on e or the card. card is called only while it's
// shown. Escape or a press elsewhere closes it. e needs an ID; a
// Tooltip on it as well isn't shown.
func (e *El) HoverCard(card func() *El) *El { e.hoverCard = card; return e }

// hoverCardState is the window's: the element the pointer rests on, and
// since when; the card open; and when the pointer left it.
type hoverCardState struct {
	pending *node
	since   time.Time
	open    *node
	leftAt  time.Time
	shut    *node // closed by Escape or a press: not again till the pointer's been off it
}

// hoverCardHolder is the nearest element on path with a hover card.
func hoverCardHolder(path []*node) *node {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i].el.hoverCard != nil && path[i].el.id != "" {
			return path[i]
		}
	}
	return nil
}

// updateHoverCard opens and closes hover cards as the pointer rests and
// leaves, asking for a frame when one is due. The window calls it as the
// pointer moves and each frame.
func (w *Window) updateHoverCard(now time.Time) {
	hc := &w.hover
	if a := hc.open; a != nil {
		if !a.hcOpen { // closed otherwise (Escape, a press)
			hc.open = nil
		} else if w.within(a, w.hoverPath) {
			hc.leftAt = time.Time{}
			return
		} else if hc.leftAt.IsZero() {
			hc.leftAt = now
			w.wakeBy(now.Add(hoverCardGrace))
			return
		} else if now.Sub(hc.leftAt) < hoverCardGrace {
			w.wakeBy(hc.leftAt.Add(hoverCardGrace))
			return
		} else {
			w.closeHoverCard(a)
			hc.shut = nil // left it: back on it, it opens again
		}
	}
	h := hoverCardHolder(w.hoverPath)
	if h != hc.shut {
		hc.shut = nil
	}
	if h != hc.pending {
		hc.pending, hc.since = h, now
	}
	if h == nil || h == hc.shut || h.ctxOpen || w.pressed != nil {
		return
	}
	if due := hc.since.Add(hoverCardDelay); now.Before(due) {
		w.wakeBy(due)
		return
	}
	h.hcOpen, h.hcClosed = true, time.Time{}
	hc.open, hc.pending, hc.leftAt = h, nil, time.Time{}
	w.hideTooltip()
	w.treeDirty, w.dirty = true, true
}

// closeHoverCard closes a's card.
func (w *Window) closeHoverCard(a *node) {
	a.hcOpen, a.hcClosed = false, time.Now()
	if w.hover.open == a {
		w.hover.open = nil
	}
	w.hover.shut = a
	w.treeDirty, w.dirty = true, true
}

// syncHoverCard attaches n's hover card while it's open, and for a moment
// after, to fade out.
func (n *node) syncHoverCard(e *El) {
	if e.hoverCard == nil || n.ctxOpen {
		n.hcEl = nil
		return
	}
	if n.hcOpen {
		n.hcEl = e.hoverCard()
	}
	if n.hcEl != nil {
		e.Popover(n.hcOpen, n.hcEl)
		if !n.hcOpen && time.Since(n.hcClosed) > 300*time.Millisecond {
			n.hcEl = nil
		}
	}
}

// HoverCardPanel is the usual look for a hover card's content: a
// surface with a border, a shadow and room inside.
func HoverCardPanel(t *Theme, kids ...*El) *El {
	if t.spec().halo {
		return haloPanel(t, Col(kids...).Gap(6).Padding(12).MaxW(Px(360))).Radius(12).widget("hover-card")
	}
	return Col(kids...).Gap(6).Padding(12).MaxW(Px(360)).Bg(t.Surface).Border(1, t.Border).Radius(10).
		Shadow(Shadow{Y: 8, Blur: 28, Color: Hex("#000000").WithAlpha(0.45)}).widget("hover-card")
}
