package platform

// PlacePopup is where a popup's geometry goes, as Wayland's compositors
// place xdg_popups: beside the anchor on p.Side at p.Gap, flipped to the
// other side when it doesn't fit there and fits better on that side,
// then slid to stay in the screen. All in the parent's geometry
// coordinates; screen is the usable area (x, y, w, h). For backends
// whose windowing system leaves placing popups to the app (Cocoa).
func PlacePopup(p PopupPlacement, screen [4]int) (x, y int) {
	ax, ay, aw, ah := p.Anchor[0], p.Anchor[1], p.Anchor[2], p.Anchor[3]
	sx, sy, sw, sh := screen[0], screen[1], screen[2], screen[3]
	// at is the position on a side; room how much of the popup fits there.
	vertical := p.Side == SideBelow || p.Side == SideAbove
	at := func(side int) int {
		switch side {
		case SideBelow:
			return ay + ah + p.Gap
		case SideAbove:
			return ay - p.Gap - p.H
		case SideRight:
			return ax + aw + p.Gap
		default: // left
			return ax - p.Gap - p.W
		}
	}
	room := func(pos, size, lo, span int) int {
		return min(pos+size, lo+span) - max(pos, lo)
	}
	opposite := map[int]int{
		SideBelow: SideAbove, SideAbove: SideBelow,
		SideRight: SideLeft, SideLeft: SideRight,
	}[p.Side]
	if vertical {
		x, y = ax, at(p.Side)
		if y < sy || y+p.H > sy+sh {
			if alt := at(opposite); room(alt, p.H, sy, sh) > room(y, p.H, sy, sh) {
				y = alt
			}
		}
	} else {
		x, y = at(p.Side), ay
		if x < sx || x+p.W > sx+sw {
			if alt := at(opposite); room(alt, p.W, sx, sw) > room(x, p.W, sx, sw) {
				x = alt
			}
		}
	}
	return slide(x, p.W, sx, sw), slide(y, p.H, sy, sh)
}

// slide moves pos (of size) into lo..lo+span, the start winning when it
// can't fit.
func slide(pos, size, lo, span int) int {
	if pos+size > lo+span {
		pos = lo + span - size
	}
	return max(pos, lo)
}

// Monitor is a monitor's place and size among them all, in logical pixels
// (the part windows may use, where the system says).
type Monitor struct {
	Name       string
	X, Y, W, H int
}

// Spot is where a window's to open: where the one called Name was left,
// for a compositor that keeps that itself, or at X, Y (with Known).
type Spot struct {
	Name  string
	X, Y  int
	Known bool
}

// PlaceKeeper is a Display whose windows can open where they were left.
type PlaceKeeper interface {
	Monitors() []Monitor
	// OpenSession goes on with the session id ("": a new one), before the
	// first window; SessionID is what to pass next time. They do nothing
	// where the system doesn't keep windows' places.
	OpenSession(id string)
	SessionID() string
	NewWindowAt(w, h int, appID string, at Spot) (Window, error)
}

// PlacedWindow is a PlaceKeeper's. Leave, just before Destroy, says where
// the window is (false: the system keeps that itself, as name's).
type PlacedWindow interface {
	Leave(name string) (Spot, bool)
}

// OntoMonitors is x, y for a window w x h so that it's on a monitor: moved
// no further than it needs to be into the one it's most on, or the first.
func OntoMonitors(x, y, w, h int, ms []Monitor) (int, int) {
	if len(ms) == 0 {
		return x, y
	}
	best, most := ms[0], 0
	for _, m := range ms {
		ow, oh := min(x+w, m.X+m.W)-max(x, m.X), min(y+h, m.Y+m.H)-max(y, m.Y)
		if ow > 0 && oh > 0 && ow*oh > most {
			best, most = m, ow*oh
		}
	}
	return slide(x, w, best.X, best.W), slide(y, h, best.Y, best.H)
}
