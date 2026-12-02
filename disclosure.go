package zeropoint

import (
	"strings"
	"time"
)

// Disclosures, accordions and breadcrumbs.

// disclosureMotion is how long a disclosure takes to open or close.
const disclosureMotion = 160 * time.Millisecond

// Disclosure is a section that folds: a header (a chevron and title),
// and body below it while open. Clicking the header, or Space or Enter
// on it, sends Toggled{ID: id, On}; the app keeps open. The body fades
// and slides in and out; put disclosures in a container with
// AnimateLayout for what's below to glide (Accordion does).
func Disclosure(t *Theme, id, title string, open bool, body *El) *El {
	right, down := float32(1), float32(0)
	if open {
		right, down = 0, 1
	}
	chev := Stack(
		Icon(IconChevronRight, 13).Fg(t.TextDim).Opacity(right).Transition(disclosureMotion),
		Icon(IconChevronDown, 13).Fg(t.TextDim).Opacity(down).Transition(disclosureMotion),
	).W(Px(13)).H(Px(13)).Shrink(0)
	head := Row(chev, Text(title).Bold().Grow(1).MinW(Px(0))).ID(id).Focusable().Gap(8).Align(Center).
		Padding(7, 8).Radius(t.ControlRadius).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background = t.Hover }).
		FocusVisible(func(s *Style) { s.Background = t.Accent.WithAlpha(0.15) }).widget("disclosure-header")
	head.role, head.on = roleToggle, open
	col := Col(head).Key(id).widget("disclosure")
	if open && body != nil {
		col.Kids(Col(body).Key(id+".body").Padding(2, 8, 8, 29).Transition(disclosureMotion).
			Enter(func(s *Style) { s.Opacity, s.TranslateY = 0, -6 }).
			Exit(func(s *Style) { s.Opacity, s.TranslateY = 0, -6 }).
			widget("disclosure-body"))
	}
	return col.AnimateLayout(disclosureMotion)
}

// AccordionSection is one of an Accordion's.
type AccordionSection struct {
	Key   string
	Title string
	Body  *El
}

// Accordion is Disclosures one above another with at most one open (the
// section whose Key is open), the rest gliding to make room. Read its
// events with AccordionEvent.
func Accordion(t *Theme, id, open string, sections ...AccordionSection) *El {
	col := Col().ID(id).Gap(2).AnimateLayout(disclosureMotion)
	for _, s := range sections {
		col.Kids(Disclosure(t, id+"\x00"+s.Key, s.Title, s.Key == open, s.Body))
	}
	return col.widget("accordion")
}

// AccordionEvent reads ev as the accordion id's: the section to open
// (the one opened, or "" for all closed).
func AccordionEvent(id string, ev Event) (open string, ok bool) {
	e, isToggle := ev.(Toggled)
	if !isToggle {
		return "", false
	}
	key, ok := strings.CutPrefix(e.ID, id+"\x00")
	if !ok {
		return "", false
	}
	if !e.On {
		key = ""
	}
	return key, true
}

// Crumb is one of a Breadcrumb's places.
type Crumb struct {
	Key   string
	Label string
	Icon  *IconImage
}

// Breadcrumb is a path of places, the last the current one: the others
// are links, sending Click{ID: id + "\x00" + Key} (read with CrumbOf).
// With more than most (0: no limit), the middle ones are in a "…" menu.
func Breadcrumb(t *Theme, id string, crumbs []Crumb, most int) *El {
	row := Row().ID(id).Gap(2).Align(Center).MinW(Px(0)).widget("breadcrumb")
	sep := func() *El { return Icon(IconChevronRight, 12).Fg(t.TextDim).Margin(0, 2) }
	crumb := func(c Crumb, last bool) *El {
		e := Row().Gap(5).Align(Center).Padding(2, 6).Radius(t.ControlRadius).MinW(Px(0)).Shrink(1)
		if c.Icon != nil {
			e.Kids(Icon(c.Icon, 14).Fg(t.TextDim))
		}
		label := Text(c.Label).Ellipsis().MinW(Px(0))
		if last {
			return e.Kids(label.Bold()).Shrink(0).widget("crumb", "crumb-current")
		}
		e.Kids(label.Fg(t.TextDim))
		return e.ID(id + "\x00" + c.Key).Focusable().Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
			FocusVisible(func(s *Style) { s.Background = t.Accent.WithAlpha(0.15) }).widget("crumb")
	}
	shown := crumbs
	var hidden []Crumb
	if most > 1 && len(crumbs) > most {
		// The first, "…", and the last most-1.
		hidden = crumbs[1 : len(crumbs)-(most-1)]
		shown = append([]Crumb{crumbs[0]}, crumbs[len(crumbs)-(most-1):]...)
	}
	for i, c := range shown {
		if i > 0 {
			row.Kids(sep())
		}
		row.Kids(crumb(c, i == len(shown)-1))
		if i == 0 && len(hidden) > 0 {
			more := IconButton(t, id+".more", IconMore).Size(14).W(Px(24)).H(Px(22)).Tooltip("More of the path")
			more.DropdownMenu(func() *El {
				var items []*El
				for _, h := range hidden {
					items = append(items, MenuItem(t, id+"\x00"+h.Key, h.Label, ""))
				}
				return Menu(t, items...)
			})
			row.Kids(sep(), more)
		}
	}
	return row
}

// CrumbOf reads ev as a click on one of breadcrumb id's places: its Key.
func CrumbOf(id string, ev Event) (key string, ok bool) {
	c, isClick := ev.(Click)
	if !isClick || c.Button != ButtonLeft {
		return "", false
	}
	return strings.CutPrefix(c.ID, id+"\x00")
}
