package atspi

import (
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/godbus/dbus/v5"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// AT-SPI's roles, states and the rest (atspi-constants.h).
const (
	roleAlert       = 2
	roleCheckBox    = 7
	roleCheckMenu   = 8
	roleComboBox    = 11
	roleDialog      = 16
	roleFiller      = 20
	roleFrame       = 23
	roleImage       = 27
	roleLabel       = 29
	roleList        = 31
	roleListItem    = 32
	roleMenu        = 33
	roleMenuItem    = 35
	rolePageTab     = 37
	rolePageTabList = 38
	rolePanel       = 39
	rolePassword    = 40
	roleProgressBar = 42
	rolePushButton  = 43
	roleRadioButton = 44
	roleScrollPane  = 49
	roleSeparator   = 50
	roleSlider      = 51
	roleSpinButton  = 52
	roleSplitPane   = 53
	roleStatusBar   = 54
	roleTable       = 55
	roleTerminal    = 60
	roleToolBar     = 63
	roleTree        = 65
	roleApplication = 75
	roleEntry       = 79
	roleHeading     = 83
	roleLink        = 88
	roleTableRow    = 90
	roleTreeItem    = 91
	roleDocumentWeb = 95
	roleListBox     = 98
	roleGrouping    = 99
	roleLevelBar    = 103
	roleSwitch      = 130

	roleTableCell         = 56
	roleTableColumnHeader = 57
	roleTableRowHeader    = 58
	roleParagraph         = 73
	roleCaption           = 81
	roleForm              = 87
	roleBlockQuote        = 105
	roleArticle           = 109
	roleLandmark          = 110

	stateActive         = 1
	stateChecked        = 4
	stateCollapsed      = 5
	stateEditable       = 7
	stateEnabled        = 8
	stateExpandable     = 9
	stateExpanded       = 10
	stateFocusable      = 11
	stateFocused        = 12
	stateHorizontal     = 14
	stateModal          = 16
	stateMultiLine      = 17
	stateResizable      = 21
	stateSelectable     = 22
	stateSelected       = 23
	stateSensitive      = 24
	stateShowing        = 25
	stateSingleLine     = 26
	stateVertical       = 29
	stateVisible        = 30
	stateSelectableText = 38
	stateCheckable      = 41
	stateHasPopup       = 42
	stateReadOnly       = 43

	coordScreen = 0
	coordWindow = 1
	coordParent = 2

	layerWidget = 3
	layerWindow = 7
)

func atspiRole(n *platform.A11yNode) uint32 {
	switch n.Role {
	case platform.A11yButton:
		return rolePushButton
	case platform.A11yLink:
		return roleLink
	case platform.A11yCheckbox:
		return roleCheckBox
	case platform.A11ySwitch:
		return roleSwitch
	case platform.A11yRadio:
		return roleRadioButton
	case platform.A11yRadioGroup, platform.A11yGroup, platform.A11yWebArea:
		if n.Role == platform.A11yWebArea {
			return roleDocumentWeb
		}
		if n.Role == platform.A11yRadioGroup || n.Label != "" {
			return roleGrouping
		}
		return rolePanel
	case platform.A11yTextField:
		if n.State&platform.A11yProtected != 0 {
			return rolePassword
		}
		return roleEntry
	case platform.A11yTextArea:
		return roleEntry
	case platform.A11yText:
		return roleLabel
	case platform.A11yImage:
		return roleImage
	case platform.A11ySlider:
		return roleSlider
	case platform.A11yProgress:
		return roleProgressBar
	case platform.A11yList:
		return roleListBox
	case platform.A11yListItem:
		return roleListItem
	case platform.A11yTable:
		return roleTable
	case platform.A11yRow:
		return roleTableRow
	case platform.A11yTabList:
		return rolePageTabList
	case platform.A11yTab:
		return rolePageTab
	case platform.A11yMenu:
		return roleMenu
	case platform.A11yMenuItem:
		if n.State&platform.A11yChecked != 0 {
			return roleCheckMenu
		}
		return roleMenuItem
	case platform.A11yPopUpButton, platform.A11yComboBox:
		return roleComboBox
	case platform.A11yScrollArea:
		return roleScrollPane
	case platform.A11yToolbar:
		return roleToolBar
	case platform.A11yDialog:
		return roleDialog
	case platform.A11yAlert:
		return roleAlert
	case platform.A11yHeading:
		return roleHeading
	case platform.A11yTree:
		return roleTree
	case platform.A11yTreeItem:
		return roleTreeItem
	case platform.A11yTerminal:
		return roleTerminal
	case platform.A11ySplitter:
		return roleSplitPane
	case platform.A11yStepper:
		return roleSpinButton
	case platform.A11yDisclosure:
		return rolePushButton
	case platform.A11ySeparator:
		return roleSeparator
	case platform.A11yLevel:
		return roleLevelBar
	case platform.A11yStatus:
		return roleStatusBar
	case platform.A11yLandmark:
		if n.Kind == "form" {
			return roleForm
		}
		return roleLandmark
	case platform.A11yParagraph:
		return roleParagraph
	case platform.A11yQuote:
		return roleBlockQuote
	case platform.A11yCaption:
		return roleCaption
	case platform.A11yArticle:
		return roleArticle
	case platform.A11yItems:
		return roleList
	case platform.A11yCell:
		return roleTableCell
	case platform.A11yColumnHeader:
		return roleTableColumnHeader
	case platform.A11yRowHeader:
		return roleTableRowHeader
	}
	return roleFiller
}

var roleNames = map[uint32]string{
	roleAlert: "alert", roleCheckBox: "check box", roleCheckMenu: "check menu item", roleComboBox: "combo box",
	roleDialog: "dialog", roleFiller: "filler", roleFrame: "frame", roleImage: "image", roleLabel: "label",
	roleList: "list", roleListItem: "list item", roleMenu: "menu", roleMenuItem: "menu item", rolePageTab: "page tab",
	rolePageTabList: "page tab list", rolePanel: "panel", rolePassword: "password text", roleProgressBar: "progress bar",
	rolePushButton: "push button", roleRadioButton: "radio button", roleScrollPane: "scroll pane",
	roleSeparator: "separator", roleSlider: "slider", roleSpinButton: "spin button", roleSplitPane: "split pane",
	roleStatusBar: "status bar", roleTable: "table", roleTerminal: "terminal", roleToolBar: "tool bar",
	roleTree: "tree", roleApplication: "application", roleEntry: "entry", roleHeading: "heading", roleLink: "link",
	roleTableRow: "table row", roleTreeItem: "tree item", roleDocumentWeb: "document web", roleListBox: "list box",
	roleGrouping: "grouping", roleLevelBar: "level bar", roleSwitch: "switch", roleTableCell: "table cell",
	roleTableColumnHeader: "table column header", roleTableRowHeader: "table row header", roleParagraph: "paragraph",
	roleCaption: "caption", roleForm: "form", roleBlockQuote: "block quote", roleArticle: "article", roleLandmark: "landmark",
}

func (t target) role() uint32 {
	switch {
	case t.w == nil:
		return roleApplication
	case t.n < 0:
		return roleFrame
	}
	return atspiRole(t.node())
}

// states is the target's state set, as two words of bits.
func (t target) states() []uint32 {
	var s uint64
	set := func(bits ...uint) {
		for _, b := range bits {
			s |= 1 << b
		}
	}
	switch {
	case t.w == nil:
		set(stateEnabled, stateSensitive, stateVisible, stateShowing)
	case t.n < 0:
		set(stateEnabled, stateSensitive, stateVisible, stateShowing, stateResizable)
		if t.w.active {
			set(stateActive)
		}
	default:
		n := t.node()
		set(stateVisible, stateShowing)
		if n.State&platform.A11yDisabled == 0 {
			set(stateEnabled, stateSensitive)
		}
		if n.State&platform.A11yFocusable != 0 {
			set(stateFocusable)
		}
		if n.State&platform.A11yFocused != 0 {
			set(stateFocused)
		}
		switch n.Role {
		case platform.A11yCheckbox, platform.A11ySwitch, platform.A11yRadio:
			set(stateCheckable)
		case platform.A11yListItem, platform.A11yTreeItem, platform.A11yTab, platform.A11yRow:
			set(stateSelectable)
		}
		if n.State&platform.A11yChecked != 0 {
			set(stateChecked)
		}
		if n.State&platform.A11ySelected != 0 {
			set(stateSelected)
		}
		if n.State&platform.A11yExpandable != 0 {
			set(stateExpandable)
			if n.State&platform.A11yExpanded != 0 {
				set(stateExpanded)
			} else {
				set(stateCollapsed)
			}
		}
		if n.State&platform.A11yEditable != 0 {
			set(stateEditable)
		}
		if hasText(n) {
			set(stateSelectableText)
			if n.State&platform.A11yMultiline != 0 {
				set(stateMultiLine)
			} else {
				set(stateSingleLine)
			}
		}
		if n.State&platform.A11yReadOnly != 0 {
			set(stateReadOnly)
		}
		if n.State&platform.A11yHasPopup != 0 {
			set(stateHasPopup)
		}
		if n.State&platform.A11yModal != 0 {
			set(stateModal)
		}
		if n.Role == platform.A11ySlider || n.Role == platform.A11ySplitter {
			if n.State&platform.A11yVertical != 0 {
				set(stateVertical)
			} else {
				set(stateHorizontal)
			}
		}
	}
	return []uint32{uint32(s), uint32(s >> 32)}
}

// hasText reports whether n has text to read through the Text interface.
func hasText(n *platform.A11yNode) bool {
	switch n.Role {
	case platform.A11yTextField, platform.A11yTextArea, platform.A11yComboBox, platform.A11yTerminal, platform.A11yText:
		return true
	}
	return false
}

// textOf is n's text: a field's value, a label's words.
func textOf(n platform.A11yNode) string {
	if n.Role == platform.A11yText {
		return n.Label
	}
	if n.State&platform.A11yProtected != 0 {
		return strings.Repeat("•", len([]rune(n.Value)))
	}
	return n.Value
}

// runeOffset turns a UTF-16 offset into s into a rune one.
func runeOffset(s string, u int) int {
	i, k := 0, 0
	for _, r := range s {
		if k >= u {
			break
		}
		k += utf16.RuneLen(r)
		i++
	}
	return i
}

func caretOf(n platform.A11yNode) int { return runeOffset(n.Value, n.SelStart+n.SelLen) }

func (t target) interfaces() []string {
	out := []string{ifAccessible}
	switch {
	case t.w == nil:
		return append(out, ifApp)
	case t.n < 0:
		return append(out, ifComponent)
	}
	out = append(out, ifComponent)
	n := t.node()
	if n.Actions&(1<<platform.A11yPress|1<<platform.A11yShowMenu|1<<platform.A11yIncrement) != 0 {
		out = append(out, ifAction)
	}
	if n.HasNum {
		out = append(out, ifValue)
	}
	if hasText(n) {
		out = append(out, ifText)
		if n.State&platform.A11yEditable != 0 && n.Role != platform.A11yTerminal {
			out = append(out, ifEditable)
		}
	}
	return out
}

// actions are the target's actions, in order: their AT-SPI names and the
// requests they make.
func (t target) actions() []platform.A11yAction {
	n := t.node()
	if n == nil {
		return nil
	}
	var out []platform.A11yAction
	for _, a := range []platform.A11yAction{platform.A11yPress, platform.A11yShowMenu, platform.A11yIncrement, platform.A11yDecrement} {
		if n.Actions&(1<<a) != 0 {
			out = append(out, a)
		}
	}
	return out
}

var actionNames = map[platform.A11yAction][2]string{
	platform.A11yPress:     {"click", "Click"},
	platform.A11yShowMenu:  {"menu", "Show the menu"},
	platform.A11yIncrement: {"increment", "Increase"},
	platform.A11yDecrement: {"decrement", "Decrease"},
}

// extents are the target's bounds: in the window, or (with no way to know
// where the window is, as on Wayland) the same on the screen.
func (t target) extents(coord uint32) (int32, int32, int32, int32) {
	n := t.node()
	if n == nil {
		return 0, 0, 0, 0
	}
	x, y := n.X, n.Y
	if coord == coordParent {
		if p := t.parent().node(); p != nil {
			x, y = x-p.X, y-p.Y
		}
	}
	return int32(x), int32(y), int32(n.W), int32(n.H)
}

// ---------------------------------------------------------- Accessible --

type accessible struct{ object }

func (o accessible) GetChildAtIndex(m dbus.Message, i int32) (Ref, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return Ref{}, err
	}
	defer t.done()
	kids := t.children()
	if i < 0 || int(i) >= len(kids) {
		return Ref{t.b.name, nullPath}, nil
	}
	return kids[i].ref(), nil
}

func (o accessible) GetChildren(m dbus.Message) ([]Ref, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return nil, err
	}
	defer t.done()
	out := []Ref{}
	for _, k := range t.children() {
		out = append(out, k.ref())
	}
	return out, nil
}

func (o accessible) GetIndexInParent(m dbus.Message) (int32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return -1, err
	}
	defer t.done()
	return t.indexInParent(), nil
}

func (o accessible) GetRelationSet(m dbus.Message) ([]struct {
	Type    uint32
	Targets []Ref
}, *dbus.Error) {
	return []struct {
		Type    uint32
		Targets []Ref
	}{}, nil
}

func (o accessible) GetRole(m dbus.Message) (uint32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return 0, err
	}
	defer t.done()
	return t.role(), nil
}

func (o accessible) GetRoleName(m dbus.Message) (string, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return "", err
	}
	defer t.done()
	return roleNames[t.role()], nil
}

func (o accessible) GetLocalizedRoleName(m dbus.Message) (string, *dbus.Error) {
	return o.GetRoleName(m)
}

func (o accessible) GetState(m dbus.Message) ([]uint32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return nil, err
	}
	defer t.done()
	return t.states(), nil
}

func (o accessible) GetAttributes(m dbus.Message) (map[string]string, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return nil, err
	}
	defer t.done()
	a := map[string]string{"toolkit": "zeropoint"}
	if n := t.node(); n != nil {
		if n.Level > 0 {
			a["level"] = itoa(n.Level)
		}
		if n.Kind != "" {
			a["xml-roles"] = n.Kind
		}
		if n.Role == platform.A11yStatus {
			a["container-live"], a["live"] = "polite", "polite"
		}
	}
	return a, nil
}

func (o accessible) GetApplication(m dbus.Message) (Ref, *dbus.Error) {
	return o.b.ref(rootPath), nil
}

func (o accessible) GetInterfaces(m dbus.Message) ([]string, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return nil, err
	}
	defer t.done()
	return t.interfaces(), nil
}

// --------------------------------------------------------------- Cache --

// cache answers libatspi's question for everything at once (at
// /org/a11y/atspi/cache) with nothing: it asks each object instead.
type cache struct{ object }

type cacheItem struct {
	Obj, App, Parent  Ref
	Index, ChildCount int32
	Ifaces            []string
	Name              string
	Role              uint32
	Desc              string
	States            []uint32
}

func (o cache) GetItems() ([]cacheItem, *dbus.Error) { return []cacheItem{}, nil }

// --------------------------------------------------------- Application --

type application struct{ object }

func (o application) GetLocale(m dbus.Message, kind uint32) (string, *dbus.Error) {
	return locale(), nil
}

// GetApplicationBusAddress: there's no bus of the app's own to talk to it
// on directly.
func (o application) GetApplicationBusAddress(m dbus.Message) (string, *dbus.Error) { return "", nil }

// ----------------------------------------------------------- Component --

type component struct{ object }

func (o component) Contains(m dbus.Message, x, y int32, coord uint32) (bool, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return false, err
	}
	defer t.done()
	ex, ey, ew, eh := t.extents(coord)
	return x >= ex && y >= ey && x < ex+ew && y < ey+eh, nil
}

func (o component) GetAccessibleAtPoint(m dbus.Message, x, y int32, coord uint32) (Ref, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return Ref{}, err
	}
	defer t.done()
	if t.w == nil {
		return Ref{t.b.name, nullPath}, nil
	}
	// The last in preorder (frontmost, innermost) under t that holds it.
	found := Ref{t.b.name, nullPath}
	var walk func(k target)
	walk = func(k target) {
		for _, c := range k.children() {
			cx, cy, cw, ch := c.extents(coordWindow)
			if x >= cx && y >= cy && x < cx+cw && y < cy+ch {
				found = c.ref()
			}
			walk(c)
		}
	}
	walk(t)
	return found, nil
}

func (o component) GetExtents(m dbus.Message, coord uint32) (struct{ X, Y, W, H int32 }, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return struct{ X, Y, W, H int32 }{}, err
	}
	defer t.done()
	x, y, w, h := t.extents(coord)
	return struct{ X, Y, W, H int32 }{x, y, w, h}, nil
}

func (o component) GetPosition(m dbus.Message, coord uint32) (int32, int32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return 0, 0, err
	}
	defer t.done()
	x, y, _, _ := t.extents(coord)
	return x, y, nil
}

func (o component) GetSize(m dbus.Message) (int32, int32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return 0, 0, err
	}
	defer t.done()
	_, _, w, h := t.extents(coordWindow)
	return w, h, nil
}

func (o component) GetLayer(m dbus.Message) (uint32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return 0, err
	}
	defer t.done()
	if t.n < 0 {
		return layerWindow, nil
	}
	return layerWidget, nil
}

func (o component) GetMDIZOrder(m dbus.Message) (int16, *dbus.Error) { return 0, nil }
func (o component) GetAlpha(m dbus.Message) (float64, *dbus.Error)   { return 1, nil }

func (o component) GrabFocus(m dbus.Message) (bool, *dbus.Error) {
	return o.request(m, platform.A11yFocus, "", 0)
}

func (o component) ScrollTo(m dbus.Message, kind uint32) (bool, *dbus.Error) {
	return o.request(m, platform.A11yScrollTo, "", 0)
}

func (o component) ScrollToPoint(m dbus.Message, coord uint32, x, y int32) (bool, *dbus.Error) {
	return o.request(m, platform.A11yScrollTo, "", 0)
}

// request makes a request of the toolkit, outside the lock.
func (o object) request(m dbus.Message, a platform.A11yAction, value string, num float64) (bool, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return false, err
	}
	n := t.node()
	if n == nil {
		t.done()
		return false, nil
	}
	w, id := t.w, n.ID
	t.done()
	if o.b.act == nil {
		return false, nil
	}
	o.b.act(w, platform.A11yActionEvent{ID: id, Action: a, Value: value, Num: num})
	return true, nil
}

// -------------------------------------------------------------- Action --

type action struct{ object }

func (o action) names(m dbus.Message) ([]platform.A11yAction, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return nil, err
	}
	defer t.done()
	return t.actions(), nil
}

func (o action) GetName(m dbus.Message, i int32) (string, *dbus.Error) {
	as, err := o.names(m)
	if err != nil || i < 0 || int(i) >= len(as) {
		return "", err
	}
	return actionNames[as[i]][0], nil
}

func (o action) GetLocalizedName(m dbus.Message, i int32) (string, *dbus.Error) {
	return o.GetName(m, i)
}

func (o action) GetDescription(m dbus.Message, i int32) (string, *dbus.Error) {
	as, err := o.names(m)
	if err != nil || i < 0 || int(i) >= len(as) {
		return "", err
	}
	return actionNames[as[i]][1], nil
}

func (o action) GetKeyBinding(m dbus.Message, i int32) (string, *dbus.Error) { return "", nil }

func (o action) GetActions(m dbus.Message) ([]struct{ Name, Desc, Keys string }, *dbus.Error) {
	as, err := o.names(m)
	if err != nil {
		return nil, err
	}
	out := []struct{ Name, Desc, Keys string }{}
	for _, a := range as {
		out = append(out, struct{ Name, Desc, Keys string }{actionNames[a][0], actionNames[a][1], ""})
	}
	return out, nil
}

func (o action) DoAction(m dbus.Message, i int32) (bool, *dbus.Error) {
	as, err := o.names(m)
	if err != nil || i < 0 || int(i) >= len(as) {
		return false, err
	}
	return o.request(m, as[i], "", 0)
}

// ---------------------------------------------------------------- Text --

type text struct{ object }

// with calls f with the target's text and caret, under the lock.
func (o text) with(m dbus.Message, f func(s []rune, caret int)) *dbus.Error {
	t, err := o.at(m)
	if err != nil {
		return err
	}
	defer t.done()
	n := t.node()
	if n == nil {
		f(nil, 0)
		return nil
	}
	f([]rune(textOf(*n)), caretOf(*n))
	return nil
}

func clampRange(s []rune, start, end int32) (int, int) {
	a, b := int(start), int(end)
	if b < 0 || b > len(s) {
		b = len(s)
	}
	a = max(0, min(a, b))
	return a, b
}

func (o text) GetText(m dbus.Message, start, end int32) (string, *dbus.Error) {
	var out string
	err := o.with(m, func(s []rune, _ int) {
		a, b := clampRange(s, start, end)
		out = string(s[a:b])
	})
	return out, err
}

func (o text) GetCharacterAtOffset(m dbus.Message, off int32) (int32, *dbus.Error) {
	var r int32
	err := o.with(m, func(s []rune, _ int) {
		if off >= 0 && int(off) < len(s) {
			r = s[off]
		}
	})
	return r, err
}

// span is the run of s holding off at granularity g (char, word,
// sentence, line, paragraph).
func span(s []rune, off, g int) (int, int) {
	off = max(0, min(off, len(s)))
	switch g {
	case 0: // a character
		return off, min(off+1, len(s))
	case 1: // a word, and the space after it
		a := off
		for a > 0 && !unicode.IsSpace(s[a-1]) {
			a--
		}
		b := off
		for b < len(s) && !unicode.IsSpace(s[b]) {
			b++
		}
		for b < len(s) && unicode.IsSpace(s[b]) && s[b] != '\n' {
			b++
		}
		return a, b
	case 2: // a sentence
		a := off
		for a > 0 && !strings.ContainsRune(".!?\n", s[a-1]) {
			a--
		}
		b := off
		for b < len(s) && !strings.ContainsRune(".!?\n", s[b]) {
			b++
		}
		return a, min(b+1, len(s))
	}
	// a line or paragraph, and its newline
	a := off
	for a > 0 && s[a-1] != '\n' {
		a--
	}
	b := off
	for b < len(s) && s[b] != '\n' {
		b++
	}
	return a, min(b+1, len(s))
}

func (o text) GetStringAtOffset(m dbus.Message, off int32, g uint32) (string, int32, int32, *dbus.Error) {
	var out string
	var a, b int
	err := o.with(m, func(s []rune, _ int) {
		a, b = span(s, int(off), int(g))
		out = string(s[a:b])
	})
	return out, int32(a), int32(b), err
}

// boundary turns a boundary type (char, word start/end, sentence
// start/end, line start/end) into a granularity.
func boundary(t uint32) int {
	switch t {
	case 0:
		return 0
	case 1, 2:
		return 1
	case 3, 4:
		return 2
	}
	return 3
}

func (o text) GetTextAtOffset(m dbus.Message, off int32, t uint32) (string, int32, int32, *dbus.Error) {
	return o.GetStringAtOffset(m, off, uint32(boundary(t)))
}

func (o text) GetTextBeforeOffset(m dbus.Message, off int32, t uint32) (string, int32, int32, *dbus.Error) {
	var out string
	var a, b int
	err := o.with(m, func(s []rune, _ int) {
		a, _ = span(s, int(off), boundary(t))
		if a == 0 {
			return
		}
		a, b = span(s, a-1, boundary(t))
		out = string(s[a:b])
	})
	return out, int32(a), int32(b), err
}

func (o text) GetTextAfterOffset(m dbus.Message, off int32, t uint32) (string, int32, int32, *dbus.Error) {
	var out string
	var a, b int
	err := o.with(m, func(s []rune, _ int) {
		_, e := span(s, int(off), boundary(t))
		if e >= len(s) {
			a, b = len(s), len(s)
			return
		}
		a, b = span(s, e, boundary(t))
		out = string(s[a:b])
	})
	return out, int32(a), int32(b), err
}

func (o text) SetCaretOffset(m dbus.Message, off int32) (bool, *dbus.Error) { return false, nil }

func (o text) GetNSelections(m dbus.Message) (int32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return 0, err
	}
	defer t.done()
	if n := t.node(); n != nil && n.SelLen > 0 {
		return 1, nil
	}
	return 0, nil
}

func (o text) GetSelection(m dbus.Message, i int32) (int32, int32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return 0, 0, err
	}
	defer t.done()
	n := t.node()
	if n == nil || i != 0 || n.SelLen == 0 {
		return 0, 0, nil
	}
	return int32(runeOffset(n.Value, n.SelStart)), int32(runeOffset(n.Value, n.SelStart+n.SelLen)), nil
}

func (o text) AddSelection(m dbus.Message, a, b int32) (bool, *dbus.Error)    { return false, nil }
func (o text) RemoveSelection(m dbus.Message, i int32) (bool, *dbus.Error)    { return false, nil }
func (o text) SetSelection(m dbus.Message, i, a, b int32) (bool, *dbus.Error) { return false, nil }
func (o text) GetOffsetAtPoint(m dbus.Message, x, y int32, c uint32) (int32, *dbus.Error) {
	return -1, nil
}

func (o text) GetCharacterExtents(m dbus.Message, off int32, coord uint32) (int32, int32, int32, int32, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	defer t.done()
	x, y, w, h := t.extents(coord)
	return x, y, w, h, nil
}

func (o text) GetRangeExtents(m dbus.Message, a, b int32, coord uint32) (int32, int32, int32, int32, *dbus.Error) {
	return o.GetCharacterExtents(m, a, coord)
}

func (o text) GetAttributeRun(m dbus.Message, off int32, defaults bool) (map[string]string, int32, int32, *dbus.Error) {
	var n int
	err := o.with(m, func(s []rune, _ int) { n = len(s) })
	return map[string]string{}, 0, int32(n), err
}

func (o text) GetAttributes(m dbus.Message, off int32) (map[string]string, int32, int32, *dbus.Error) {
	return o.GetAttributeRun(m, off, false)
}

func (o text) GetAttributeValue(m dbus.Message, off int32, name string) (string, *dbus.Error) {
	return "", nil
}

func (o text) GetDefaultAttributes(m dbus.Message) (map[string]string, *dbus.Error) {
	return map[string]string{}, nil
}

func (o text) GetDefaultAttributeSet(m dbus.Message) (map[string]string, *dbus.Error) {
	return map[string]string{}, nil
}

// -------------------------------------------------------- EditableText --

type editable struct{ object }

func (o editable) SetTextContents(m dbus.Message, s string) (bool, *dbus.Error) {
	return o.request(m, platform.A11ySetValue, s, 0)
}

// edit changes the text and sets it whole.
func (o editable) edit(m dbus.Message, f func(s []rune) []rune) (bool, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return false, err
	}
	n := t.node()
	if n == nil || n.State&platform.A11yEditable == 0 {
		t.done()
		return false, nil
	}
	s := string(f([]rune(n.Value)))
	t.done()
	return o.request(m, platform.A11ySetValue, s, 0)
}

func (o editable) InsertText(m dbus.Message, pos int32, s string, length int32) (bool, *dbus.Error) {
	return o.edit(m, func(r []rune) []rune {
		p := max(0, min(int(pos), len(r)))
		ins := []rune(s)
		if length >= 0 && int(length) < len(ins) {
			ins = ins[:length]
		}
		return append(append(append([]rune{}, r[:p]...), ins...), r[p:]...)
	})
}

func (o editable) DeleteText(m dbus.Message, start, end int32) (bool, *dbus.Error) {
	return o.edit(m, func(r []rune) []rune {
		a, b := clampRange(r, start, end)
		return append(append([]rune{}, r[:a]...), r[b:]...)
	})
}

func (o editable) CopyText(m dbus.Message, start, end int32) *dbus.Error { return nil }

func (o editable) CutText(m dbus.Message, start, end int32) (bool, *dbus.Error) {
	return o.DeleteText(m, start, end)
}

func (o editable) PasteText(m dbus.Message, pos int32) (bool, *dbus.Error) { return false, nil }

// ---------------------------------------------------------- Properties --

type properties struct{ object }

func (o properties) Get(m dbus.Message, iface, name string) (dbus.Variant, *dbus.Error) {
	all, err := o.GetAll(m, iface)
	if err != nil {
		return dbus.Variant{}, err
	}
	v, ok := all[name]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{name})
	}
	return v, nil
}

func (o properties) GetAll(m dbus.Message, iface string) (map[string]dbus.Variant, *dbus.Error) {
	t, err := o.at(m)
	if err != nil {
		return nil, err
	}
	defer t.done()
	v := dbus.MakeVariant
	out := map[string]dbus.Variant{}
	switch iface {
	case ifAccessible:
		out["Name"] = v(t.name())
		out["Description"] = v(t.desc())
		out["Parent"] = v(t.parentRef())
		out["ChildCount"] = v(int32(len(t.children())))
		out["Locale"] = v(locale())
		out["AccessibleId"] = v("")
		out["HelpText"] = v(t.desc())
	case ifApp:
		out["ToolkitName"] = v("zeropoint")
		out["Version"] = v("1")
		out["AtspiVersion"] = v("2.1")
		out["Id"] = v(t.b.id)
	case ifAction:
		out["NActions"] = v(int32(len(t.actions())))
	case ifValue:
		if n := t.node(); n != nil {
			out["MinimumValue"] = v(n.Min)
			out["MaximumValue"] = v(n.Max)
			out["MinimumIncrement"] = v(float64(0))
			out["CurrentValue"] = v(n.Num)
			out["Text"] = v("")
		}
	case ifText:
		if n := t.node(); n != nil {
			out["CharacterCount"] = v(int32(len([]rune(textOf(*n)))))
			out["CaretOffset"] = v(int32(caretOf(*n)))
		}
	}
	return out, nil
}

func (o properties) Set(m dbus.Message, iface, name string, val dbus.Variant) *dbus.Error {
	switch {
	case iface == ifApp && name == "Id":
		id, _ := val.Value().(int32)
		o.b.mu.Lock()
		o.b.id = id
		o.b.mu.Unlock()
	case iface == ifValue && name == "CurrentValue":
		f, _ := val.Value().(float64)
		o.request(m, platform.A11ySetValue, "", f)
	}
	return nil
}

func locale() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if l := os.Getenv(k); l != "" {
			return l
		}
	}
	return "C"
}

func itoa(i int) string { return strconv.Itoa(i) }
