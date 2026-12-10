package zeropoint

import (
	"fmt"
	"slices"
	"strings"
)

// A settings window's body, from the settings as data: pages listed
// beside the page shown, sections of labelled rows, a search across every
// page, and resetting a setting (or a page's) to its default. The app
// keeps the values; the controls send their usual events (Toggled,
// Selected, ValueChanged, TextChanged), and SettingsState.Event turns the
// scaffold's own (a page chosen, the search, a reset) into state and the
// controls' events to apply: a reset is the control's own event with its
// default, so the app's handlers take it as they take the user's.

// SettingsPage is a page of settings.
type SettingsPage struct {
	Key   string
	Label string
	Icon  *IconImage
	// Keywords find the page by search (what's on it besides settings: a
	// gallery, a list).
	Keywords []string
	// Top and Bottom are the page's own content, before and after its
	// settings (a gallery; a list and form of its own).
	Top, Bottom *El
}

// Setting is a setting: where it's shown, what it's called, and its
// control: a Switch (Value a bool), a Select or Segmented (a string, with
// Options), a
// TextInput (a string), a NumberInput or Slider (a float64), or the app's
// own Control.
type Setting struct {
	ID            string // its control's ID: its events carry it
	Page, Section string
	Label         string
	Description   string
	Keywords      []string // found by search besides its label and description

	Value, Default any // Default nil: no reset
	Options        []Option
	Min, Max, Step float64
	Slider         bool   // a float64 as a Slider, not a NumberInput
	Segmented      bool   // a string with a few short Options as a Segmented, not a Select
	Format         string // the slider's value as shown ("%.0f%%"); default "%g"
	Suffix         string // a NumberInput's unit
	Placeholder    string // a TextInput's
	Width          float32
	Disabled       bool
	// Control makes the app's own control in place of one from Value
	// (made only when the setting's shown); Reset are the events that put
	// it back to its default (none: no reset).
	Control func() *El
	Reset   []Event
	// Wide puts the control under the label and description, as wide as
	// the row: for a list or a table.
	Wide bool
}

// modified reports whether s is away from its default.
func (s Setting) modified() bool {
	if s.Control != nil {
		return len(s.Reset) > 0 && s.Default != nil && s.Value != s.Default
	}
	return s.Default != nil && s.Value != s.Default
}

// resetEvents are the events that put s back to its default.
func (s Setting) resetEvents() []Event {
	if s.Control != nil {
		return s.Reset
	}
	switch d := s.Default.(type) {
	case bool:
		return []Event{Toggled{ID: s.ID, On: d}}
	case float64:
		return []Event{ValueChanged{ID: s.ID, Value: d, Final: true}}
	case string:
		if s.Options != nil {
			return []Event{Selected{ID: s.ID, Value: d}}
		}
		return []Event{TextChanged{ID: s.ID, Text: d}}
	}
	return nil
}

// control is s's control, as its Value says.
func (s Setting) control(t *Theme) *El {
	var c *El
	switch v := s.Value.(type) {
	case bool:
		c = Switch(t, s.ID, "", v)
		if t.spec().mac {
			c = SmallSwitch(t, s.ID, "", v)
		}
	case float64:
		if s.Slider {
			f := s.Format
			if f == "" {
				f = "%g"
			}
			c = Row(Text(fmt.Sprintf(f, v)).Fg(t.TextDim).Size(t.FontSize-1).W(Px(44)),
				Slider(t, s.ID, v, s.Min, s.Max, s.Step).W(Px(180))).Align(Center).Gap(8)
		} else {
			c = NumberInput(t, s.ID, v, s.Min, s.Max, s.Step)
			if s.Suffix != "" {
				c.Suffix(s.Suffix)
			}
		}
	case string:
		if s.Options != nil && s.Segmented {
			c = Segmented(t, s.ID, s.Options, v)
		} else if s.Options != nil && t.spec().mac {
			c = PlainSelect(t, s.ID, s.Options, v)
		} else if s.Options != nil {
			c = Select(t, s.ID, s.Options, v).W(Px(240))
		} else {
			c = TextInput(t, s.ID, v).Placeholder(s.Placeholder).W(Px(240))
		}
	default:
		c = Text(fmt.Sprint(v)).Fg(t.TextDim)
	}
	if s.Control != nil {
		c = s.Control()
	}
	if s.Wide {
		c.W(Pct(100))
	} else if s.Width > 0 {
		c.W(Px(s.Width))
	}
	if s.Disabled {
		c.Inert(true).Opacity(0.45)
	}
	return c
}

// SettingsState is a settings window's: the page shown, the search, and
// whether it's narrow (the pages a list of their own, a page with a back
// button). The app keeps it; Event updates it.
type SettingsState struct {
	ID     string // its elements' prefix
	Page   string // the page shown ("" in a narrow window: the list)
	Query  string // the search
	Narrow bool
}

// SettingsResult is what a scaffold event asks of the app: Changes to
// apply (as if from their controls: a reset's), and an element to Focus
// (the search, for SettingsFind).
type SettingsResult struct {
	Changes []Event
	Focus   string
}

// SettingsFind is Ctrl+F, to search the settings in state id.
func SettingsFind(id string) Shortcut {
	return Shortcut{ID: id + ".find", Key: Key('f'), Mods: ModCtrl}
}

// Event updates st from ev (a page chosen, the search typed or cleared,
// back, Ctrl+F) and turns resets into the controls' events, in the
// result. It reports whether ev was the scaffold's.
func (st *SettingsState) Event(ev Event, settings []Setting) (SettingsResult, bool) {
	var r SettingsResult
	switch e := ev.(type) {
	case Selected:
		if e.ID != st.ID+".page" {
			return r, false
		}
		st.Page = e.Value
	case TextChanged:
		if e.ID != st.ID+".search" {
			return r, false
		}
		st.Query = e.Text
	case ShortcutPressed:
		if e.ID != st.ID+".find" {
			return r, false
		}
		r.Focus = st.ID + ".search"
	case Click:
		switch {
		case e.ID == st.ID+".back":
			st.Page = ""
		case e.ID == st.ID+".clear":
			st.Query = ""
			r.Focus = st.ID + ".search"
		case e.ID == st.ID+".resetpage":
			for _, s := range settings {
				if s.Page == st.Page && s.modified() {
					r.Changes = append(r.Changes, s.resetEvents()...)
				}
			}
		case strings.HasPrefix(e.ID, st.ID+".goto."):
			st.Page, st.Query = strings.TrimPrefix(e.ID, st.ID+".goto."), ""
		case strings.HasSuffix(e.ID, ".reset"):
			id := strings.TrimSuffix(e.ID, ".reset")
			i := slices.IndexFunc(settings, func(s Setting) bool { return s.ID == id })
			if i < 0 {
				return r, false
			}
			r.Changes = settings[i].resetEvents()
		default:
			return r, false
		}
	default:
		return r, false
	}
	return r, true
}

// words are a search's words, lower-cased.
func words(q string) []string { return strings.Fields(strings.ToLower(q)) }

// matches reports whether every word is in one of texts.
func matches(ws []string, texts ...string) bool {
	all := strings.ToLower(strings.Join(texts, "\n"))
	for _, w := range ws {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return len(ws) > 0
}

// SettingsMatches are the settings a search finds: every word in the
// label, description, keywords, section or page.
func SettingsMatches(query string, pages []SettingsPage, settings []Setting) []Setting {
	ws := words(query)
	var out []Setting
	for _, s := range settings {
		page := ""
		if i := slices.IndexFunc(pages, func(p SettingsPage) bool { return p.Key == s.Page }); i >= 0 {
			page = pages[i].Label
		}
		if matches(ws, append([]string{s.Label, s.Description, s.Section, page}, s.Keywords...)...) {
			out = append(out, s)
		}
	}
	return out
}

// SettingsView is the settings' body for st: the search and the pages
// beside the page shown (or the search's results, by page), each setting
// a row with its label, description, control and reset. Narrow, the
// pages are a list of their own, and a page has a back button.
func SettingsView(t *Theme, st *SettingsState, pages []SettingsPage, settings []Setting) *El {
	if st.Page == "" && !st.Narrow && len(pages) > 0 {
		st.Page = pages[0].Key
	}
	// The field's in the same row with the search or without (the clear
	// button comes and goes beside it), so it keeps the keyboard as the
	// first letter's typed.
	search := Row(TextInput(t, st.ID+".search", st.Query).Placeholder("Search settings").Grow(1).MinW(Px(0))).
		Gap(4).Align(Center)
	if st.Query != "" {
		search.Kids(IconButton(t, st.ID+".clear", IconClose).Tooltip("Clear the search"))
	}
	var items []*El
	for _, p := range pages {
		r := Row().Key(p.Key).Gap(10).Align(Center).Padding(7, 10)
		if p.Icon != nil {
			r.Kids(Icon(p.Icon, 16).Fg(t.TextDim))
		}
		items = append(items, r.Kids(Text(p.Label).Ellipsis().Shrink(1).MinW(Px(0))))
	}
	selected := st.Page
	if st.Query != "" {
		selected = ""
	}
	pageList := ListView(t, st.ID+".page", selected, items...).Grow(1)

	// Narrow, the search's results are under the field, in the list; a
	// page shows by itself, with a back button.
	var body *El
	switch {
	case st.Query != "" && st.Narrow:
		pageList = settingsResults(t, st, pages, settings)
	case st.Query != "":
		body = settingsResults(t, st, pages, settings)
	case st.Page != "":
		body = settingsPage(t, st, pages, settings)
	}
	title := ""
	if i := slices.IndexFunc(pages, func(p SettingsPage) bool { return p.Key == st.Page }); i >= 0 {
		title = pages[i].Label
	}
	list := Col(search, pageList).Gap(8).MinH(Px(0))
	return MasterDetail(t, MasterDetailOpts{ID: st.ID, Narrow: st.Narrow, Showing: body != nil, Title: title,
		ListW: 190, NoDivider: true}, list, body).widget("settings")
}

// settingsPage is the page shown: its own content, its settings by
// section, and Reset Page when any is away from its default.
func settingsPage(t *Theme, st *SettingsState, pages []SettingsPage, settings []Setting) *El {
	i := slices.IndexFunc(pages, func(p SettingsPage) bool { return p.Key == st.Page })
	if i < 0 {
		return Col()
	}
	p := pages[i]
	col := Col(p.Top)
	var mine []Setting
	for _, s := range settings {
		if s.Page == p.Key {
			mine = append(mine, s)
		}
	}
	col.Kids(settingSections(t, mine, nil)...)
	col.Kids(p.Bottom)
	if slices.ContainsFunc(mine, Setting.modified) {
		col.Kids(Row(Spacer(), Button(t, st.ID+".resetpage", "Reset Page to Defaults").
			Tooltip("Put this page's settings back as they came")).Margin(14, 0, 4, 0))
	}
	return Scroll(col.Padding(0, 14, 0, 4)).Grow(1).MinH(Px(0))
}

// settingsResults are the search's: settings found, by page (named, to
// go to), and pages found by their own words.
func settingsResults(t *Theme, st *SettingsState, pages []SettingsPage, settings []Setting) *El {
	ws := words(st.Query)
	found := SettingsMatches(st.Query, pages, settings)
	col := Col()
	n := 0
	for _, p := range pages {
		var mine []Setting
		for _, s := range found {
			if s.Page == p.Key {
				mine = append(mine, s)
			}
		}
		pageHit := matches(ws, append([]string{p.Label}, p.Keywords...)...)
		if len(mine) == 0 && !pageHit {
			continue
		}
		n++
		head := Row(Icon(IconChevronRight, 12).Fg(t.TextDim), Text(p.Label).Bold()).ID(st.ID+".goto."+p.Key).
			Gap(6).Align(Center).Padding(4, 6).Radius(t.ControlRadius).Cursor(CursorPointer).Margin(10, 0, 0, 0).
			Hover(func(s *Style) { s.Background = t.Hover }).Tooltip("Go to " + p.Label)
		col.Kids(head)
		col.Kids(settingSections(t, mine, ws)...)
	}
	if n == 0 {
		col.Kids(Text("No settings match “"+st.Query+"”").Fg(t.TextDim).Padding(20, 0))
	}
	return Scroll(col.Padding(0, 14, 0, 4)).Grow(1).MinH(Px(0))
}

// settingSections are settings under their sections' headings, in order
// of first appearance; ws, a search's words to mark in the labels.
func settingSections(t *Theme, settings []Setting, ws []string) []*El {
	var order []string
	by := map[string][]*El{}
	for _, s := range settings {
		if _, ok := by[s.Section]; !ok {
			order = append(order, s.Section)
		}
		by[s.Section] = append(by[s.Section], settingRow(t, s, ws))
	}
	var out []*El
	for _, sec := range order {
		c := Col()
		if sec != "" {
			c.Kids(Text(sec).Bold().Fg(t.TextDim).Size(t.FontSize-1).Margin(10, 0, 2, 0))
		}
		if t.spec().mac { // System Settings' rounded groups of rows
			c.Kids(GroupedRows(t, by[sec]...).Margin(4, 0, 0, 0))
		} else {
			c.Kids(by[sec]...)
		}
		out = append(out, c)
	}
	return out
}

// settingRow is a setting's row: its label (the search's words marked)
// and description, its control, and reset when it's away from its
// default (a slot kept either way, so the controls line up).
func settingRow(t *Theme, s Setting, ws []string) *El {
	text := Col(marked(t, s.Label, ws)).Gap(2).Grow(1).Shrink(1).MinW(Px(0))
	if s.Description != "" {
		text.Kids(Text(s.Description).Size(t.FontSize - 1).Fg(t.TextDim))
	}
	reset := Col().W(Px(26)).Shrink(0)
	if s.modified() {
		reset = IconButton(t, s.ID+".reset", IconReset).Size(13).W(Px(26)).Shrink(0).Tooltip("Reset to the default").Label("Reset " + s.Label)
	}
	if s.Wide {
		return Col(Row(text, reset).W(Pct(100)).Align(Start).Gap(12), s.control(t)).Key(s.ID).Gap(8).Padding(6, 0).widget("setting")
	}
	return Row(text, s.control(t).Shrink(0), reset).Key(s.ID).Align(Center).Gap(12).Padding(6, 0).widget("setting")
}

// marked is a label with the first place each word is found in it
// highlighted.
func marked(t *Theme, label string, ws []string) *El {
	low := strings.ToLower(label)
	hit := make([]bool, len(label))
	for _, w := range ws {
		if i := strings.Index(low, w); i >= 0 && len(low) == len(label) {
			for j := i; j < i+len(w); j++ {
				hit[j] = true
			}
		}
	}
	if !slices.Contains(hit, true) {
		return Text(label)
	}
	row := Row().Align(Center)
	for i := 0; i < len(label); {
		j := i
		for j < len(label) && hit[j] == hit[i] {
			j++
		}
		part := Text(label[i:j]).NoWrap()
		if hit[i] {
			part.Bg(t.Accent.WithAlpha(0.3)).Radius(3)
		}
		row.Kids(part)
		i = j
	}
	return row.Wrap().Label(label) // read whole, not in its pieces
}
