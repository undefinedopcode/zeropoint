package zeropoint

import (
	"strings"
	"time"
)

// A filter: a small search icon that opens sideways into a field, for
// narrowing a list as you type (a sidebar's items, say), and closes again
// when it's cleared, Escape is pressed, or focus leaves it empty.

// FilterState is a filter's: open or not, and its text. The app keeps it
// and passes it events.
type FilterState struct {
	ID    string // the field's; the icon is ID+".open", the clear button ID+".clear"
	Open  bool
	Query string
}

// Active reports whether the filter has words to filter by.
func (f *FilterState) Active() bool { return strings.TrimSpace(f.Query) != "" }

// Matches reports whether every word of the query is in one of texts
// (ignoring case); with no query, everything matches.
func (f *FilterState) Matches(texts ...string) bool {
	all := strings.ToLower(strings.Join(texts, "\n"))
	for _, w := range strings.Fields(strings.ToLower(f.Query)) {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return true
}

// Event updates f: the icon opens it (the field takes the keyboard), the
// field's text is the query, and the clear button or Escape clears and
// closes it. Focus leaving it empty closes it too, but that FocusMoved is
// the app's as well: Event doesn't take it.
func (f *FilterState) Event(ev Event) bool {
	switch e := ev.(type) {
	case Click:
		switch e.ID {
		case f.ID + ".open":
			f.Open = true
		case f.ID + ".clear":
			f.Open, f.Query = false, ""
		default:
			return false
		}
		return true
	case TextChanged:
		if e.ID != f.ID {
			return false
		}
		f.Query = e.Text
		return true
	case FocusMoved:
		if f.Open && e.ID != f.ID && !f.Active() {
			f.Open = false
		}
	}
	return false
}

// FilterField is f as an icon, or open, a field (with its icon and a
// clear button) that grows to fill the room beside it (taking a Spacer's
// too): it slides between the two.
func FilterField(t *Theme, f *FilterState, placeholder string) *El {
	const d = 160 * time.Millisecond
	if !f.Open && !f.Active() {
		return Row(IconButton(t, f.ID+".open", IconSearch).Tooltip(placeholder)).
			Key(f.ID + ".box").W(Px(28)).Shrink(0).LayoutTransition(d).widget("filter")
	}
	field := TextInput(t, f.ID, f.Query).Placeholder(placeholder).AutoFocus().W(Px(40)).Grow(1).
		bare().Padding(3, 2).
		Focused(unringed)
	box := Row(
		Icon(IconSearch, 13).Fg(t.TextDim).Shrink(0),
		field,
		IconButton(t, f.ID+".clear", IconClose).Size(11).W(Px(20)).H(Px(20)).Shrink(0).Tooltip("Clear (Escape)"),
	).Key(f.ID+".box").Gap(4).Align(Center).H(Px(28)).Padding(0, 4, 0, 8).Grow(100).Shrink(1).MinW(Px(0)).
		Bg(t.Surface).Border(1, t.Border).Radius(t.ControlRadius).FocusWithin(t.focusRing).LayoutTransition(d)
	if t.spec().halo {
		haloField(t, box)
	}
	if t.spec().mac {
		box.focusIn = nil // macSearch's, not the ring
		macSearch(t, box)
	}
	box.cancel = f.ID + ".clear"
	return box.widget("filter", "filter-open")
}

// FilterNav is n with only the items f matches, by the text text gives
// for each (its label, say, and what else a row shows). While filtering,
// sections are unfolded and items can't be dragged (they'd move among
// those shown).
func FilterNav(n Nav, f *FilterState, text func(NavItem) string) Nav {
	if !f.Active() {
		return n
	}
	out := n
	out.Items = nil
	for _, it := range n.Items {
		if f.Matches(text(it)) {
			out.Items = append(out.Items, it)
		}
	}
	out.Sections = append([]NavSection(nil), n.Sections...)
	for i := range out.Sections {
		out.Sections[i].Collapsed = false
	}
	out.Reorderable = false
	return out
}
