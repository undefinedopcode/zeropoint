package zeropoint

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// Accessibility: each window describes its elements to assistive
// technology (VoiceOver and Voice Control on macOS, Orca on Linux) once
// something asks: what each is, what it's called, its value and state,
// and where it is. The widgets say what they are; an element the toolkit
// can't place (an app's own control made of boxes) can say with Role and
// Label.
//
// The tree is built after each frame drawn while assistive technology is
// listening, from the elements as laid out: boxes that are only layout
// are left out, their children taking their place, and a control's
// label is the text inside it unless Label gives one.

// Role is what an element is, to assistive technology.
type Role uint8

const (
	// RoleAuto: what the toolkit makes of it (the default).
	RoleAuto Role = Role(platform.A11yNone)
	// RoleHidden leaves the element and everything in it out (decoration,
	// or what's said elsewhere).
	RoleHidden = Role(platform.A11yHidden)
	// RoleGroup keeps a box that would be left out, as a group (with a
	// Label, a named one).
	RoleGroup       = Role(platform.A11yGroup)
	RoleButton      = Role(platform.A11yButton)
	RoleLink        = Role(platform.A11yLink)
	RoleCheckbox    = Role(platform.A11yCheckbox)
	RoleSwitch      = Role(platform.A11ySwitch)
	RoleRadio       = Role(platform.A11yRadio)
	RoleRadioGroup  = Role(platform.A11yRadioGroup)
	RoleTextField   = Role(platform.A11yTextField)
	RoleTextArea    = Role(platform.A11yTextArea)
	RoleText        = Role(platform.A11yText)
	RoleImage       = Role(platform.A11yImage)
	RoleSlider      = Role(platform.A11ySlider)
	RoleProgress    = Role(platform.A11yProgress)
	RoleList        = Role(platform.A11yList)
	RoleListItem    = Role(platform.A11yListItem)
	RoleTable       = Role(platform.A11yTable)
	RoleRow         = Role(platform.A11yRow)
	RoleTabList     = Role(platform.A11yTabList)
	RoleTab         = Role(platform.A11yTab)
	RoleMenu        = Role(platform.A11yMenu)
	RoleMenuItem    = Role(platform.A11yMenuItem)
	RolePopUpButton = Role(platform.A11yPopUpButton)
	RoleComboBox    = Role(platform.A11yComboBox)
	RoleScrollArea  = Role(platform.A11yScrollArea)
	RoleToolbar     = Role(platform.A11yToolbar)
	RoleDialog      = Role(platform.A11yDialog)
	RoleAlert       = Role(platform.A11yAlert)
	RoleHeading     = Role(platform.A11yHeading)
	RoleTree        = Role(platform.A11yTree)
	RoleTreeItem    = Role(platform.A11yTreeItem)
	RoleTerminal    = Role(platform.A11yTerminal)
	RoleWebArea     = Role(platform.A11yWebArea)
	RoleSplitter    = Role(platform.A11ySplitter)
	RoleStepper     = Role(platform.A11yStepper)
	RoleDisclosure  = Role(platform.A11yDisclosure)
	RoleSeparator   = Role(platform.A11ySeparator)
	RoleLevel       = Role(platform.A11yLevel)
	// RoleStatus is a live region: what's shown in it changing is read
	// out (a status bar's message).
	RoleStatus = Role(platform.A11yStatus)
)

// a11ySpec is what an element says of itself to assistive technology.
type a11ySpec struct {
	role        Role
	label, desc string
	num, lo, hi float64 // a progress bar's or level's value
	hasNum      bool
	level       int // a heading's
}

func (e *El) ax() *a11ySpec {
	if e.a11y == nil {
		e.a11y = &a11ySpec{}
	}
	return e.a11y
}

// Role says what the element is, to assistive technology, where the
// toolkit can't tell (an app's own control) or should be told otherwise.
func (e *El) Role(r Role) *El { e.ax().role = r; return e }

// Label is what assistive technology calls the element, in place of the
// text inside it: an icon button's purpose, a field's name.
func (e *El) Label(s string) *El { e.ax().label = s; return e }

// Description says more about the element than its Label, to assistive
// technology (read after a pause). A Tooltip serves when there's none.
func (e *El) Description(s string) *El { e.ax().desc = s; return e }

// Heading marks the element as a heading at level (1 the top), to
// assistive technology, which can move between headings.
func (e *El) Heading(level int) *El {
	a := e.ax()
	a.role, a.level = RoleHeading, max(level, 1)
	return e
}

// a11yValue gives an element a value in lo..hi, to assistive technology.
func (e *El) a11yValue(v, lo, hi float64) *El {
	a := e.ax()
	a.num, a.lo, a.hi, a.hasNum = v, lo, hi, true
	return e
}

// leafRoles are described whole: their children are their label, or
// parts of them.
var leafRoles = [platform.A11yRoles]bool{
	platform.A11yButton: true, platform.A11yLink: true, platform.A11yCheckbox: true,
	platform.A11ySwitch: true, platform.A11yRadio: true, platform.A11yTextField: true,
	platform.A11yTextArea: true, platform.A11yText: true, platform.A11yImage: true,
	platform.A11ySlider: true, platform.A11yProgress: true, platform.A11yMenuItem: true,
	platform.A11yTab: true, platform.A11yPopUpButton: true, platform.A11ySeparator: true,
	platform.A11yStepper: true, platform.A11yLevel: true, platform.A11yTerminal: true,
	platform.A11yDisclosure: true, platform.A11yHeading: true, platform.A11ySplitter: true,
}

// textLabelled are the roles whose label is the text inside them.
// tipShortcut splits a tooltip that ends in its shortcut, "Close tab
// (Ctrl+Shift+W)", into the name and the shortcut, which is read after it.
func tipShortcut(tip string) (string, string) {
	i := strings.LastIndex(tip, " (")
	if i <= 0 || !strings.HasSuffix(tip, ")") {
		return tip, ""
	}
	keys := tip[i+2 : len(tip)-1]
	if keys == "" || !strings.ContainsAny(keys, "+⌘⌥⌃⇧") && !(len(keys) <= 3 && keys[0] == 'F') {
		return tip, ""
	}
	return tip[:i], keys
}

// formRoles are the controls a row's text names, when they've no name of
// their own: "Font size [14 ▾]".
var formRoles = [platform.A11yRoles]bool{
	platform.A11yTextField: true, platform.A11yTextArea: true, platform.A11ySlider: true,
	platform.A11ySwitch: true, platform.A11yCheckbox: true, platform.A11yPopUpButton: true,
	platform.A11yComboBox: true, platform.A11yStepper: true, platform.A11yRadioGroup: true,
	platform.A11yProgress: true, platform.A11yLevel: true,
}

// rowLabel finds the text that names n: the nearest text before it, among
// its siblings or (a few levels up) its ancestors'. Its first line is the
// name; lines under it (help) are the description, if there's none yet.
func (b *a11yBuild) rowLabel(n *node, desc string) (string, string) {
	child := n
	for i := len(b.path) - 1; i >= 0 && i >= len(b.path)-3; i-- {
		p := b.path[i]
		at := slices.Index(p.kids, child)
		for j := at - 1; j >= 0; j-- {
			sib := p.kids[j]
			if sib.a11yGone() || sib.interactive() {
				break // another control's row
			}
			var lines []string
			sib.texts(&lines)
			if len(lines) > 0 {
				if desc == "" {
					desc = strings.Join(lines[1:], " ")
				}
				return lines[0], desc
			}
		}
		child = p
	}
	return "", desc
}

// interactive reports whether n or anything in it takes input.
func (n *node) interactive() bool {
	if n.el.focusable || n.el.id != "" && n.clickable() {
		return true
	}
	for _, k := range n.kids {
		if k.interactive() {
			return true
		}
	}
	return false
}

// texts gathers the text shown in n, a line for each Text.
func (n *node) texts(out *[]string) {
	if n.a11yGone() || n.el.a11y != nil && n.el.a11y.role == RoleHidden {
		return
	}
	if n.el.kind == kindText {
		if t := strings.TrimSpace(n.el.text); t != "" {
			*out = append(*out, t)
		}
		return
	}
	if a := n.el.a11y; a != nil && a.label != "" {
		*out = append(*out, a.label)
		return
	}
	for _, k := range n.kids {
		k.texts(out)
	}
}

var textLabelled = [platform.A11yRoles]bool{
	platform.A11yButton: true, platform.A11yLink: true, platform.A11yCheckbox: true,
	platform.A11ySwitch: true, platform.A11yRadio: true, platform.A11yMenuItem: true,
	platform.A11yTab: true, platform.A11yDisclosure: true, platform.A11yHeading: true,
	platform.A11yListItem: true, platform.A11yTreeItem: true, platform.A11yRow: true,
}

// classRoles are the widgets' roles, by their style sheet classes.
var classRoles = map[string]platform.A11yRole{
	"button": platform.A11yButton, "icon-button": platform.A11yButton, "help-button": platform.A11yButton,
	"stepper-button": platform.A11yButton, "chip": platform.A11yButton, "crumb": platform.A11yButton,
	"link": platform.A11yLink,
	"menu": platform.A11yMenu, "select-menu": platform.A11yMenu, "combobox-menu": platform.A11yMenu,
	"menu-item": platform.A11yMenuItem, "menu-check": platform.A11yMenuItem,
	"menu-separator": platform.A11ySeparator, "divider": platform.A11ySeparator,
	"progress": platform.A11yProgress, "spinner": platform.A11yProgress,
	"level-indicator": platform.A11yLevel,
	"alert":           platform.A11yAlert, "message-box": platform.A11yAlert,
	"modal":         platform.A11yDialog,
	"toolbar-group": platform.A11yToolbar, "content-toolbar": platform.A11yToolbar, "overflow-toolbar": platform.A11yToolbar,
	"tree":              platform.A11yTree,
	"disclosure-header": platform.A11yDisclosure, "details-summary": platform.A11yDisclosure,
	"image":       platform.A11yImage,
	"radio-group": platform.A11yRadioGroup, "segmented": platform.A11yRadioGroup,
	"status-bar": platform.A11yStatus,
	"web-view":   platform.A11yWebArea,
	"tooltip":    platform.A11yHidden, "modal-backdrop": platform.A11yNone,
}

// a11yBuild describes the window's elements, in preorder; the focused
// element's ID is focus.
type a11yBuild struct {
	w     *Window
	out   []platform.A11yNode
	byID  map[uint32]*node
	focus uint32
	path  []*node // the ancestors of the node being described
	quiet int     // inside rows labelled by their text: it's left out
	pages map[uint32]a11yInPage
}

func (w *Window) buildA11y() ([]platform.A11yNode, uint32) {
	b := &a11yBuild{w: w, byID: make(map[uint32]*node, len(w.a11yByID))}
	if w.tree != nil {
		root := w.tree
		// A trap holding the focus (an open dialog): only it is there.
		if t := w.trapRoot(); t != nil {
			root = t
		}
		b.walk(root, -1)
	}
	for _, o := range w.overlays {
		if !o.tip && o.root != nil {
			b.walk(o.root, -1)
		}
	}
	w.a11yByID, w.a11yPages = b.byID, b.pages
	return b.out, b.focus
}

// trapRoot is the open focus trap holding the focus, if any.
func (w *Window) trapRoot() *node {
	var t *node
	w.tree.walk(func(n *node) bool {
		if t != nil || n.leaving || n.el.style.Hidden || n.el.style.Inert {
			return false
		}
		if n.el.trap && (w.focus == nil || contains(n, w.focus)) {
			t = n
			return false
		}
		return true
	})
	return t
}

func (n *node) a11yGone() bool {
	s := &n.el.style
	return n.leaving || s.Hidden || s.Invisible || n.ln == nil || n.style.Opacity <= 0.01
}

func (b *a11yBuild) walk(n *node, parent int) {
	if n.a11yGone() {
		return
	}
	r := b.role(n)
	if r == platform.A11yHidden {
		return
	}
	if r == platform.A11yScrollArea && parent >= 0 {
		switch b.out[parent].Role {
		case platform.A11yList, platform.A11yTree, platform.A11yTable, platform.A11yMenu:
			r = platform.A11yNone // a list's own scrolling: its items are its
		}
	}
	if r == platform.A11yText && b.quiet > 0 {
		return // part of its row's label
	}
	idx := parent
	quiet := false
	if n.el.web != nil && r == platform.A11yWebArea {
		if b.page(n, parent) {
			return
		}
	}
	if r != platform.A11yNone {
		idx = len(b.out)
		an := b.describe(n, r, parent)
		b.out = append(b.out, an)
		if leafRoles[r] {
			return
		}
		// A row labelled by its text keeps its controls, not the text.
		quiet = (r == platform.A11yListItem || r == platform.A11yTreeItem || r == platform.A11yRow) &&
			(n.el.a11y == nil || n.el.a11y.label == "")
	}
	if quiet {
		b.quiet++
	}
	b.path = append(b.path, n)
	for _, k := range n.kids {
		b.walk(k, idx)
	}
	b.path = b.path[:len(b.path)-1]
	if quiet {
		b.quiet--
	}
}

// role is what n is.
func (b *a11yBuild) role(n *node) platform.A11yRole {
	e := n.el
	if a := e.a11y; a != nil && a.role != RoleAuto {
		return platform.A11yRole(a.role)
	}
	switch e.role {
	case roleInput:
		if n.edit != nil && n.edit.multiline {
			return platform.A11yTextArea
		}
		if e.combo != nil {
			return platform.A11yComboBox
		}
		return platform.A11yTextField
	case roleToggle:
		switch {
		case e.hasClass("disclosure-header"), e.hasClass("details-summary"):
			return platform.A11yDisclosure
		case e.hasClass("switch"):
			return platform.A11ySwitch
		}
		return platform.A11yCheckbox
	case roleOption:
		if e.hasClass("radio") {
			return platform.A11yRadio
		}
		return platform.A11yMenuItem
	case roleSelect:
		return platform.A11yPopUpButton
	case roleSlider:
		return platform.A11ySlider
	case roleStepper:
		return platform.A11yStepper
	case roleList:
		if e.hasClass("tree") {
			return platform.A11yTree
		}
		return platform.A11yList
	case roleListItem:
		if e.tree != nil {
			return platform.A11yTreeItem
		}
		return platform.A11yListItem
	case roleTabs:
		return platform.A11yTabList
	case roleTab:
		return platform.A11yTab
	case roleTabClose, roleStep, roleTokenRemove, roleSwatch, roleStar, roleCalDay:
		return platform.A11yButton
	case roleTabDivider:
		return platform.A11yHidden
	case roleScroll:
		return platform.A11yScrollArea
	case roleTable:
		return platform.A11yTable
	case roleTableRow:
		return platform.A11yRow
	case roleTerminal:
		return platform.A11yTerminal
	case roleDivider:
		return platform.A11ySplitter
	case roleSubmenu:
		return platform.A11yMenuItem
	}
	for _, c := range e.classes {
		if r, ok := classRoles[c]; ok {
			return r
		}
	}
	if e.kind == kindText {
		if e.text == "" {
			return platform.A11yNone
		}
		if e.id != "" && e.linkURL == "" && n.clickable() {
			return platform.A11yButton
		}
		return platform.A11yText
	}
	if e.web != nil {
		return platform.A11yWebArea
	}
	if e.id == "zeropoint:titlebar" || e.dragsWindow {
		return platform.A11yNone // the window says its title
	}
	if e.id != "" && n.clickable() || strings.HasPrefix(e.id, "zeropoint:") { // and the window's own buttons
		return platform.A11yButton
	}
	if (e.icon != nil || e.image != nil) && (e.tooltip != "" || e.a11y != nil && e.a11y.label != "") {
		return platform.A11yImage
	}
	if e.a11y != nil && e.a11y.label != "" {
		return platform.A11yGroup
	}
	return platform.A11yNone
}

// clickable reports whether n looks like something to press: it takes
// the keyboard, or shows it's pressable under the pointer.
func (n *node) clickable() bool {
	e := n.el
	return e.focusable || e.style.CursorOn && e.style.Cursor == CursorPointer || len(e.active) > 0 || e.ctxOnClick
}

func (e *El) hasClass(c string) bool {
	for _, k := range e.classes {
		if k == c {
			return true
		}
	}
	return false
}

// a11yID is n's ID to assistive technology, made the first time it's
// asked for.
func (w *Window) a11yID(n *node) uint32 {
	if n.a11yID == 0 {
		w.a11yNext++
		n.a11yID = w.a11yNext
	}
	return n.a11yID
}

func (b *a11yBuild) describe(n *node, r platform.A11yRole, parent int) platform.A11yNode {
	w, e := b.w, n.el
	sc := w.scale
	if sc == 0 {
		sc = 1
	}
	an := platform.A11yNode{
		ID: w.a11yID(n), Parent: parent, Role: r,
		X: n.abs.X / sc, Y: n.abs.Y / sc, W: n.abs.W / sc, H: n.abs.H / sc,
	}
	b.byID[an.ID] = n
	a := e.a11y
	if a != nil {
		an.Label, an.Desc, an.Level = a.label, a.desc, a.level
		if a.hasNum {
			an.Num, an.Min, an.Max, an.HasNum = a.num, a.lo, a.hi, true
		}
	}
	if an.Desc == "" {
		an.Desc = e.tooltip
	}
	if an.Label == "" {
		switch {
		case r == platform.A11yText:
			an.Label = e.text
		case textLabelled[r]:
			an.Label = labelOf(n)
		}
		if an.Label == "" && e.tooltip != "" {
			an.Label, an.Desc = tipShortcut(e.tooltip)
		}
		if an.Label == "" && (r == platform.A11yDialog || r == platform.A11yAlert) {
			var lines []string // its title: the first thing in it
			n.texts(&lines)
			if len(lines) > 0 && len([]rune(lines[0])) <= 60 {
				an.Label = lines[0]
			}
		}
		if an.Label == "" && formRoles[r] {
			an.Label, an.Desc = b.rowLabel(n, an.Desc)
		}
		if an.Label == "" && e.placeholder != "" {
			an.Label = e.placeholder
		}
	}
	if an.Label == "" {
		switch e.id {
		case "zeropoint:close":
			an.Label = "Close"
		case "zeropoint:minimize":
			an.Label = "Minimize"
		case "zeropoint:maximize":
			an.Label = "Zoom"
		}
		if e.role == roleTabClose {
			an.Label = "Close"
		}
	}

	// State.
	if e.focusable {
		an.State |= platform.A11yFocusable
		an.Actions |= 1 << platform.A11yFocus
	}
	if n == w.focus {
		an.State |= platform.A11yFocused
		b.focus = an.ID
	}
	if e.style.Inert || b.inert() {
		an.State |= platform.A11yDisabled
	}
	switch r {
	case platform.A11yCheckbox, platform.A11ySwitch, platform.A11yRadio:
		if e.on {
			an.State |= platform.A11yChecked
		}
	case platform.A11yMenuItem:
		if e.on {
			an.State |= platform.A11yChecked
		}
		if e.role == roleSubmenu {
			an.State |= platform.A11yHasPopup
		}
	case platform.A11yDisclosure:
		an.State |= platform.A11yExpandable
		if e.on || n.foldOpen {
			an.State |= platform.A11yExpanded
		}
	case platform.A11yTab, platform.A11yListItem, platform.A11yTreeItem:
		if b.chosen(n) {
			an.State |= platform.A11ySelected
		}
		if t := e.tree; t != nil {
			an.Level = t.depth + 1
			if t.openable {
				an.State |= platform.A11yExpandable
				if t.open {
					an.State |= platform.A11yExpanded
				}
			}
		}
	case platform.A11yPopUpButton:
		an.State |= platform.A11yHasPopup
		for _, o := range e.options {
			if o.Value == e.optValue {
				an.Value = o.Label
			}
		}
	case platform.A11yTextField, platform.A11yTextArea, platform.A11yComboBox:
		b.text(n, &an)
	case platform.A11ySlider, platform.A11yStepper, platform.A11yLevel:
		if r == platform.A11yLevel && (e.num == nil || e.id == "") {
			break // it only shows
		}
		if s := e.num; s != nil {
			an.Num, an.Min, an.Max, an.HasNum = n.numValue(), s.lo, s.hi, true
			if s.vertical {
				an.State |= platform.A11yVertical
			}
		}
		an.Actions |= 1<<platform.A11yIncrement | 1<<platform.A11yDecrement | 1<<platform.A11ySetValue
	case platform.A11yTerminal:
		b.terminal(n, &an)
	case platform.A11yStatus:
		an.Value = labelOf(n) // read out as it changes
	case platform.A11yDialog, platform.A11yAlert:
		if e.trap {
			an.State |= platform.A11yModal
		}
	}
	if e.ctxMenu != nil {
		an.Actions |= 1 << platform.A11yShowMenu
		if e.ctxOnClick {
			an.State |= platform.A11yHasPopup
		}
	}
	if e.popover != nil {
		an.State |= platform.A11yHasPopup
	}
	switch r {
	case platform.A11yButton, platform.A11yLink, platform.A11yCheckbox, platform.A11ySwitch, platform.A11yRadio,
		platform.A11yMenuItem, platform.A11yTab, platform.A11yPopUpButton, platform.A11yListItem,
		platform.A11yTreeItem, platform.A11yDisclosure, platform.A11yRow:
		an.Actions |= 1 << platform.A11yPress
	}
	if b.scrolled() {
		an.Actions |= 1 << platform.A11yScrollTo
	}
	return an
}

// inert reports whether an ancestor of the node being described is inert.
func (b *a11yBuild) inert() bool {
	for _, p := range b.path {
		if p.el.style.Inert {
			return true
		}
	}
	return false
}

// scrolled reports whether the node being described is in a scroll area.
func (b *a11yBuild) scrolled() bool {
	for _, p := range b.path {
		if p.el.role == roleScroll {
			return true
		}
	}
	return false
}

// chosen reports whether n (a tab, a list's item) is its control's
// choice.
func (b *a11yBuild) chosen(n *node) bool {
	e := n.el
	if e.optOf == "" {
		return false
	}
	for i := len(b.path) - 1; i >= 0; i-- {
		p := b.path[i].el
		if p.id == e.optOf || p.role == roleTabs && p.optOf == e.optOf {
			if b.path[i].listSet { // a selection ahead of the app's
				return b.path[i].listSel == e.optValue
			}
			return p.optValue == e.optValue
		}
	}
	return false
}

// text describes a field's text and selection.
func (b *a11yBuild) text(n *node, an *platform.A11yNode) {
	e, ed := n.el, n.edit
	an.Actions |= 1 << platform.A11ySetValue
	if ed == nil {
		an.Value = e.value
		return
	}
	if ed.multiline {
		an.State |= platform.A11yMultiline
	}
	if ed.readOnly {
		an.State |= platform.A11yReadOnly
	} else {
		an.State |= platform.A11yEditable
	}
	if ed.masked {
		an.State |= platform.A11yProtected
		return
	}
	an.Value = string(ed.text)
	lo, hi := min(ed.caret, ed.anchor), max(ed.caret, ed.anchor)
	lo, hi = max(0, min(lo, len(ed.text))), max(0, min(hi, len(ed.text)))
	an.SelStart = utf16Len(ed.text[:lo])
	an.SelLen = utf16Len(ed.text[lo:hi])
}

func utf16Len(rs []rune) int {
	n := 0
	for _, r := range rs {
		n += utf16.RuneLen(r)
	}
	return n
}

// terminal describes a terminal: its title, and the screen's text.
func (b *a11yBuild) terminal(n *node, an *platform.A11yNode) {
	an.State |= platform.A11yMultiline | platform.A11yEditable
	ts := n.term
	if ts == nil {
		return
	}
	s := &ts.screen
	if an.Label == "" {
		an.Label = s.Title
	}
	if an.Label == "" {
		an.Label = "Terminal"
	}
	var sb strings.Builder
	caret := -1
	for y := 0; y < s.Rows; y++ {
		var line strings.Builder
		for x := 0; x < s.Cols && y*s.Cols+x < len(s.Cells); x++ {
			if y == s.Cursor.Y && x == s.Cursor.X {
				caret = utf16Count(sb.String()) + utf16Count(line.String())
			}
			t := s.Cells[y*s.Cols+x].Text
			if t == "" {
				t = " "
			}
			line.WriteString(t)
		}
		sb.WriteString(strings.TrimRight(line.String(), " "))
		if y < s.Rows-1 {
			sb.WriteByte('\n')
		}
	}
	an.Value = strings.TrimRight(sb.String(), "\n")
	if caret >= 0 {
		an.SelStart = min(caret, utf16Count(an.Value))
	}
}

func utf16Count(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// labelOf is the text inside n, joined by spaces: a control's label.
func labelOf(n *node) string {
	var parts []string
	var add func(*node)
	add = func(n *node) {
		if n.a11yGone() {
			return
		}
		e := n.el
		if a := e.a11y; a != nil && a.role == RoleHidden {
			return
		}
		if a := e.a11y; a != nil && a.label != "" {
			parts = append(parts, a.label)
			return
		}
		if e.kind == kindText && strings.TrimSpace(e.text) != "" {
			parts = append(parts, strings.TrimSpace(e.text))
		}
		if e.role == roleTabClose {
			return
		}
		for _, k := range n.kids {
			add(k)
		}
	}
	add(n)
	return strings.Join(parts, " ")
}

// syncA11y gives the platform the window's elements, when something's
// listening and they've changed.
func (w *Window) syncA11y() {
	aw, ok := w.native.(platform.AccessibleWindow)
	if !ok || !aw.A11yWanted() {
		if a11yAudit {
			nodes, _ := w.buildA11y()
			w.auditA11y(nodes)
		}
		return
	}
	nodes, focus := w.buildA11y()
	if a11yAudit {
		w.auditA11y(nodes)
	}
	if focus == w.a11yFocus && slicesEqual(nodes, w.a11yLast) {
		return
	}
	w.a11yLast, w.a11yFocus = nodes, focus
	aw.SetA11y(nodes, focus)
}

func slicesEqual(a, b []platform.A11yNode) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// a11yAction does what assistive technology asked of an element.
func (w *Window) a11yAction(e platform.A11yActionEvent) {
	w.dirty = true
	if e.Action == platform.A11yRefresh {
		w.a11yLast = nil // send it all again
		return
	}
	if at, ok := w.a11yPages[e.ID]; ok {
		w.a11yPageAction(at, e)
		return
	}
	n := w.a11yByID[e.ID]
	if n == nil || n.leaving || n.el.style.Inert {
		return
	}
	switch e.Action {
	case platform.A11yPress:
		if n.el.focusable {
			w.setFocus(n)
		}
		w.click(n, ButtonLeft, false)
	case platform.A11yFocus:
		w.setFocus(n)
		w.reveal(n)
	case platform.A11yIncrement, platform.A11yDecrement:
		k := KeyUp
		if e.Action == platform.A11yDecrement {
			k = KeyDown
		}
		w.setFocus(n)
		w.controlKey(n, k, "", 0)
	case platform.A11yShowMenu:
		w.openContext(n, false)
	case platform.A11yScrollTo:
		w.reveal(n)
	case platform.A11ySetValue:
		switch {
		case n.el.num != nil && (n.el.role == roleSlider || n.el.role == roleStepper):
			w.setNum(n, n.el.num.clamp(e.Num), true)
		case n.edit != nil && !n.edit.readOnly:
			n.edit.set(e.Value)
			w.emit(TextChanged{ID: n.el.id, Text: n.edit.changed()})
			w.styleDirty = true
		}
	}
}

// a11yAudit (ZEROPOINT_A11Y_AUDIT=1) logs the controls that have no name,
// as they're first shown: what a screen reader would call just "button".
var a11yAudit = os.Getenv("ZEROPOINT_A11Y_AUDIT") == "1"

var a11yRoleNames = [platform.A11yRoles]string{
	platform.A11yButton: "button", platform.A11yLink: "link", platform.A11yCheckbox: "checkbox",
	platform.A11ySwitch: "switch", platform.A11yRadio: "radio", platform.A11yTextField: "text field",
	platform.A11yTextArea: "text area", platform.A11ySlider: "slider", platform.A11yPopUpButton: "pop-up button",
	platform.A11yComboBox: "combo box", platform.A11yTab: "tab", platform.A11yMenuItem: "menu item",
	platform.A11yStepper: "stepper", platform.A11yDisclosure: "disclosure", platform.A11yImage: "image",
	platform.A11yListItem: "list item", platform.A11yTreeItem: "tree item", platform.A11yProgress: "progress",
	platform.A11yLevel: "level",
}

func (w *Window) auditA11y(nodes []platform.A11yNode) {
	for _, an := range nodes {
		name := a11yRoleNames[an.Role]
		if name == "" || an.Label != "" {
			continue
		}
		n := w.a11yByID[an.ID]
		id := ""
		if n != nil {
			id = n.el.id
		}
		k := fmt.Sprintf("%s %s %.0fx%.0f", name, id, an.W, an.H)
		if w.a11yAudited == nil {
			w.a11yAudited = map[string]bool{}
		}
		if !w.a11yAudited[k] {
			w.a11yAudited[k] = true
			fmt.Fprintf(os.Stderr, "zeropoint a11y: unnamed %s %q at %.0f,%.0f %.0fx%.0f\n", name, id, an.X, an.Y, an.W, an.H)
		}
	}
}
