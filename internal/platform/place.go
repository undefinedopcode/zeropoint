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
