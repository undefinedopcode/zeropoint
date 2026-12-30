package platform

// Accessibility: the toolkit describes each window's elements to the
// platform as a flat tree of A11yNodes, and the platform shows them to
// assistive technology (VoiceOver, Orca, Voice Control) and passes their
// requests back as A11yActionEvents.

// A11yRole is what an element is (zeropoint's Role, the same values).
type A11yRole uint8

const (
	A11yNone   A11yRole = iota // left out: its children take its place
	A11yHidden                 // left out with its children
	A11yGroup
	A11yButton
	A11yLink
	A11yCheckbox
	A11ySwitch
	A11yRadio
	A11yRadioGroup
	A11yTextField
	A11yTextArea
	A11yText
	A11yImage
	A11ySlider
	A11yProgress
	A11yList
	A11yListItem
	A11yTable
	A11yRow
	A11yTabList
	A11yTab
	A11yMenu
	A11yMenuItem
	A11yPopUpButton
	A11yComboBox
	A11yScrollArea
	A11yToolbar
	A11yDialog
	A11yAlert
	A11yHeading
	A11yTree
	A11yTreeItem
	A11yTerminal
	A11yWebArea
	A11ySplitter
	A11yStepper
	A11yDisclosure
	A11ySeparator
	A11yLevel
	A11yStatus
	// Those of web pages (Kind says more of some).
	A11yLandmark // a part of the page to go to: Kind says which
	A11yParagraph
	A11yQuote
	A11yCaption
	A11yArticle
	A11yItems // a list to read, not to pick from
	A11yCell
	A11yColumnHeader
	A11yRowHeader
	A11yRoles // the count
)

// A11yNode State flags.
const (
	A11yFocusable uint32 = 1 << iota
	A11yFocused
	A11yDisabled
	A11yChecked
	A11yMixed
	A11ySelected
	A11yExpandable // Expanded says which
	A11yExpanded
	A11yEditable
	A11yMultiline
	A11yProtected // a password: its value isn't given
	A11yReadOnly
	A11yHasPopup
	A11yModal
	A11yVertical
)

// A11yAction is what assistive technology asks of an element; an
// A11yNode's Actions has bit 1<<action for each it takes.
type A11yAction uint8

const (
	A11yPress A11yAction = iota
	A11yFocus
	A11yIncrement
	A11yDecrement
	A11yShowMenu
	A11ySetValue // to Value (text), or Num
	A11yScrollTo
	A11yRefresh // not an element's: the platform wants the tree (again)
)

// A11yNode is one element, in a window's flat tree: in preorder, each
// after its parent (Parent: its index; -1 for the window's own).
type A11yNode struct {
	ID     uint32 // stable while the element lives; never 0
	Parent int
	Role   A11yRole
	Kind   string // its ARIA role, in a web page
	State  uint32
	// Actions are the A11yActions it takes, as bits.
	Actions uint32
	// X, Y, W, H are its bounds in the window surface's logical pixels
	// (as pointer events'), from the top left.
	X, Y, W, H float32
	Label      string // what it's called
	Desc       string // more about it (a tooltip)
	Value      string // a field's text, a select's choice, a terminal's screen
	// Num, Min and Max are a slider's, progress bar's or stepper's value
	// and range (HasNum).
	Num, Min, Max float64
	HasNum        bool
	// SelStart and SelLen are a text field's selection (or caret, with
	// length 0), in UTF-16 code units of Value.
	SelStart, SelLen int
	Level            int // a heading's or tree item's level, from 1
}

// AccessibleWindow is a Window that shows its elements to assistive
// technology.
type AccessibleWindow interface {
	// A11yWanted reports whether anything has asked about the window's
	// elements: until then the toolkit needn't describe them.
	A11yWanted() bool
	// SetA11y replaces the window's elements; focus is the focused one's
	// ID, or 0.
	SetA11y(nodes []A11yNode, focus uint32)
}

// A11yActionEvent is assistive technology's request of element ID.
type A11yActionEvent struct {
	ID     uint32
	Action A11yAction
	Value  string
	Num    float64
}

func (A11yActionEvent) isEvent() {}
