// Package dom is the web engine's document tree: elements, text and
// comments, parsed from HTML and changed only through methods that mark
// what a change invalidates, so styles and layout are recomputed only as
// far as it reaches. Scripts (later) change the page through the same
// methods.
package dom

import (
	"io"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"weak"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// NodeType is what a Node is.
type NodeType uint8

const (
	DocumentNode NodeType = iota
	ElementNode
	TextNode
	CommentNode
	DoctypeNode
	// FragmentNode is a DocumentFragment: inserted, its children go in
	// its place.
	FragmentNode
	// ProcessingInstructionNode is <?target data?>: Tag is its target.
	// (Scripts make them; the HTML parser makes comments of them.)
	ProcessingInstructionNode
	// AttributeNode stands for an attribute as scripts have it, an Attr:
	// in no tree, its element's Attrs having what it says.
	AttributeNode
)

// IsCharacterData says n is a CharacterData: text, a comment or a
// processing instruction, whose content is Data.
func (n *Node) IsCharacterData() bool {
	return n.Type == TextNode || n.Type == CommentNode || n.Type == ProcessingInstructionNode
}

// Attr is an attribute. Names are lower case (HTML's) and may carry a
// namespace prefix for foreign content ("xlink:href").
type Attr struct {
	// Name is the qualified name (prefix:local when it has a prefix).
	Name, Value string
	// NS is the attribute's namespace URI, "" for none.
	NS string
}

// Dirty marks what a node needs recomputed.
type Dirty uint8

const (
	// StyleDirty: the node's own computed style.
	StyleDirty Dirty = 1 << iota
	// ChildStyleDirty: something below has StyleDirty.
	ChildStyleDirty
	// LayoutDirty: the node's box needs laying out again.
	LayoutDirty
	// ChildLayoutDirty: something below has LayoutDirty.
	ChildLayoutDirty
	// BoxDirty: the node's box, or one below it, isn't what the node and
	// its style would make now (layout keeps the others from one layout
	// to the next). What has it has it on all its ancestors.
	BoxDirty
)

// Node is a node in a document.
type Node struct {
	Type NodeType
	// CDATA is set for a text node that's a CDATASection (in an XML
	// document: shown as text, written as <![CDATA[...]]>).
	CDATA bool
	// Atom and Tag are an element's name (Atom 0 for one HTML doesn't
	// know); Namespace is "" for HTML, "svg" or "math" for foreign
	// content, NoNS or another's URI for elements scripts made (see
	// ns.go); Prefix is its namespace prefix, if any. Data is a text or comment node's text, or the doctype's
	// name.
	Atom      atom.Atom
	Tag       string
	Namespace string
	Prefix    string
	Data      string
	Attrs     []Attr

	Parent, FirstChild, LastChild, Prev, Next *Node

	doc   *Document
	Dirty Dirty

	// State is an element's interactive state, for :hover and the like.
	State State

	// Style and Box hold what the style and layout passes made of the
	// node; dom doesn't look inside them.
	Style any
	Box   any
	// Spot is where it was when its page was last painted, if that's
	// watched (layout shifts; copies have none).
	Spot *Spot
	// Anim is what SVG's animations make of it for now (smil.go).
	Anim *Anim
	// Redraw is that Anim has changed since n was last drawn.
	Redraw bool
	// Observers holds scripts' MutationObserver registrations on the
	// node; dom doesn't look inside.
	Observers any
	// Pseudo is set on a node that stands for a pseudo-element.
	Pseudo *PseudoElement
	// Script is the script engine's object for the node (it lives as
	// long as the node); dom doesn't look inside.
	Script any
	// ForceAsync is a <script>'s "force async": one a script made (not
	// the parser) runs as soon as it's fetched, unless its async was set
	// false, when the document's ordered ones run in the order they were
	// put in.
	ForceAsync bool
	// Started is a <script>'s "already started" (for an <img>, that its
	// load has begun, which copies don't keep): one that ran, or that
	// came from markup parsed as a fragment (innerHTML and the like) or
	// for a document without a window, never runs. Cloning keeps it.
	Started bool
	// Near is that an <img loading=lazy>'s image isn't (or no longer) held
	// back till it's near what shows (Document.Held).
	Near bool
	// EditContext is an element's EditContext, the script engine's object:
	// what's typed in it goes there. (Copies have none.)
	EditContext any
	// opt is an <option>'s selectedness, sel a settled <select>'s
	// (select.go).
	opt optBits
	sel *selectInfo
	// inner is a <select>'s ::picker(select), or a <details>'
	// ::details-content (inner.go).
	inner *Node
	// Shown is the image an <img> or image button shows, once one's come
	// (or couldn't): it stays while another that its attributes ask for by
	// now is on its way. (Copies have none.)
	Shown *ShownImage
	// AutoW is an <img sizes=auto>'s width in the layout, once AutoLaid.
	AutoW    float32
	AutoLaid bool
	// Was is the size an element with contain-intrinsic-size: auto last had
	// with what's in it showing (nil: none known): along its lines and
	// across them, each NaN if it isn't known.
	Was *[2]float32

	classes []string // cached split of the class attribute
	clsSrc  string

	// shadow is a host's shadow root; host and sr a shadow root's host
	// and details (shadow.go).
	shadow, host *Node
	sr           *ShadowRoot
	ce           *ceInfo // custom elements' (registry.go)
	// content is a <template>'s contents, or for those the template
	// (template.go).
	content *Node
}

// State is an element's interactive state.
type State uint32

const (
	Hover State = 1 << iota
	Active
	Focus
	FocusVisible
	Checked
	Visited
	Target
	// Custom marks a custom element that's been upgraded (defined).
	Custom
	// CheckedSet says Checked is the input's checkedness: it's no longer
	// just whether it has a checked attribute (see checked.go).
	CheckedSet
	// Fullscreen is the Fullscreen API's fullscreen flag (:fullscreen).
	Fullscreen
	// PictureInPicture marks a video in a window of its own
	// (:picture-in-picture).
	PictureInPicture
	// PopoverOpen is a popover's "showing" (:popover-open).
	PopoverOpen
	// Modal is a dialog's "is modal" (:modal): shown by showModal, in the
	// top layer, the rest of the document inert.
	Modal
	// FormAssociated marks a form-associated custom element (its class's
	// static formAssociated), upgraded: one of its form's controls.
	FormAssociated
	// ActiveViewTransition marks a view transition's root while it runs
	// (:active-view-transition); its types are the document's
	// ViewTransitionTypes.
	ActiveViewTransition
	// Indeterminate is a checkbox's indeterminate property.
	Indeterminate
	// PickerOpen is a select's whose picker is open (:open).
	PickerOpen
	// BaseSelect is a select's with appearance: base-select, and
	// BasePicker one's whose options are so styled: its picker has it, or
	// it's a list box and has it itself. Styling sets them.
	BaseSelect
	BasePicker
	// TopLeaving is what's no longer to be in the top layer, but still
	// is: its overlay transitions. (Styling takes it from what doesn't.)
	TopLeaving
	// InterestSource and InterestTarget are what has interestfor and is
	// being pointed at (or has the focus), and what that shows.
	InterestSource
	InterestTarget
	// Playing, Seeking, Buffering and Muted are a media element's
	// (:playing…), once MediaTold: it's said what it does.
	Playing
	Seeking
	Buffering
	Muted
	MediaTold
	// CheckDirty says an input's checkedness was set (or cloned so): its
	// checked attribute no longer changes it.
	CheckDirty
	// TargetCurrent is the scroll marker of what's shown, among those of its
	// group, and TargetBefore and TargetAfter those before and after it.
	TargetCurrent
	TargetBefore
	TargetAfter
)

// InTop are the states of what's in the top layer.
const InTop = Modal | PopoverOpen | Fullscreen | TopLeaving

// Document is a document: its tree, and indexes into it.
type Document struct {
	// InPx, set as the page is laid out, is a length in an <svg>'s attribute
	// that goes by n's font or the viewport, in px.
	InPx func(n *Node, v string) string
	// FrameEl is the iframe it's shown in (nil: none), of another
	// document.
	FrameEl *Node
	// animations are the SVG animation elements made for it (smil.go);
	// AnimationsGen changes when there's another.
	animations []weak.Pointer[Node]
	carousels  map[*Node]*Carousel // (carousel.go)
	// FocusPart is the scroll marker or button that has the focus, and
	// FocusPartIn the scroll container it's of.
	FocusPart, FocusPartIn *Node
	AnimationsGen          int
	// Reg is the document's custom element registry (nil: none).
	Reg *Registry
	// ceAttrs: markup parsed had customelementregistry attributes.
	ceAttrs bool
	// What an XML declaration said (XMLVersion is "" for HTML).
	XMLVersion, XMLEncoding string
	XMLStandalone           bool
	// XMLDeclared: there was one; XMLNotAlone: it said standalone="no".
	XMLDeclared, XMLNotAlone bool
	// AttrNS is the namespace of the attribute AttrChanged is told of.
	// AttrForeign: it's in one, and has the name of one that isn't.
	AttrNS      string
	AttrForeign bool
	inert       *Document // see Inert

	// lang is what its <meta http-equiv=content-language>s say (langKnown:
	// they were looked at).
	lang      string
	langKnown bool
	// LinkSheet is the address of the sheet each <link> a script put in or
	// changed styles with, till the one it asks for now has come ("": none
	// yet).
	LinkSheet map[*Node]string
	// LinksOn are the links whose disabled attribute was taken away: their
	// sheets apply even if they're alternate ones.
	LinksOn map[*Node]bool
	// Clearing, while Removed runs: the rest of the children are going too.
	Clearing bool
	// StyleData is called as the text of a style element's child is set.
	StyleData func(style *Node)

	// RemovedNext is, while Removed runs, what came after the node.
	RemovedNext *Node

	// HoldLazy: layout holds back images with loading=lazy, but for those
	// that are Near; Held are those it did.
	HoldLazy bool
	// ImageWidth, if set, is told how wide the image at url, of an <img>
	// being laid out, is to be (0: not said).
	ImageWidth func(url string, w float64)
	Held       map[*Node]bool
	// Shapes are the natural sizes of the <object>s and <embed>s showing an
	// SVG file: its width and height, and its ratio (0: none).
	Shapes map[*Node][3]float32
	// Naturals are the sizes of what's in the <iframe>s whose documents let
	// them be sized by it (frame-sizing).
	Naturals map[*Node][2]float32
	// Fallback are the <object>s and <embed>s whose resource couldn't be
	// had, and what it was (EmbedKey).
	Fallback map[*Node]string
	// EmbedOK, if not nil, says whether an <object> or <embed> may show
	// what it's to.
	// Address is the URL of the page it is, as it is now; nil: no window
	// shows it.
	Address func() string
	EmbedOK func(n *Node) bool
	// customStates are custom elements' custom state sets.
	customStates map[*Node]map[string]bool
	// aria is what scripts have said of elements (aria.go).
	aria map[*Node]*ariaSaid
	// Modal is the topmost modal dialog (nil: none): what isn't in it
	// is inert (Inert).
	Modal *Node
	// ViewTransitionTypes are the active view transition's types
	// (:active-view-transition-type()).
	ViewTransitionTypes []string
	// ScriptPos is where each inline script's text starts in the
	// document's source (line, column from 1), for where its code is.
	ScriptPos map[*Node][2]int
	// ranges are the live ranges kept up to date as the tree changes
	// (ranges.go), held weakly.
	ranges     []weak.Pointer[Range]
	rangesLive int
	// iters are the NodeIterators (iters.go), held weakly.
	iters     []weak.Pointer[Iterator]
	itersLive int
	Root      *Node // the document node
	// Adopted are document.adoptedStyleSheets, in order.
	Adopted []AdoptedSheet
	// Registered are the custom properties CSS.registerProperty
	// registered.
	Registered []Property
	// CSSOM are <style> elements' sheets as scripts changed them
	// (insertRule…): what the element's text was then, and the sheet's.
	// The sheet's text is used while the element's is unchanged.
	CSSOM map[*Node][2]string
	// NoStyle are the styles the page's Content Security Policy refuses:
	// a <style>'s text, a <link>'s href or a style attribute, as it was;
	// StyleOK those allowed as they are (set by CSSOM).
	NoStyle, StyleOK map[StyleOf]string
	// SheetOK says whether what a stylesheet <link> loaded, src from u, is
	// for it (its integrity); nil: all is.
	SheetOK func(link *Node, u *url.URL, src string) bool
	// BaseOK says whether <base> b's address, u, may be the document's
	// base URL (nil: it may).
	BaseOK func(b *Node, u *url.URL) bool
	// Nonces are the nonces scripts gave elements, which their attribute
	// doesn't show: a nonce, and the attribute it stood in for.
	Nonces map[*Node][2]string
	// HideNonces: a policy came with the page: its elements' nonces are
	// taken out of their attributes as they go in it, where a style sheet
	// (or what's injected) could read them.
	HideNonces bool
	// KeptStyle is the style an element whose attribute is refused has:
	// what it had before.
	KeptStyle map[*Node]string
	// Version counts changes, for caches; Shape the ones that may change
	// the boxes the tree makes (nodes added, removed or with new text,
	// attributes other than those styles and scripts alone read), not
	// classes and states, which restyling takes care of.
	Version uint64
	Shape   uint64
	texts   uint64 // the changes in Shape that Elements leaves out
	// Names counts changes to ids and name attributes (with Shape, for
	// the indexes of named things).
	Names uint64
	// AutoDirs is set once an element styled takes its direction from its
	// text (dir=auto, <bdi>): only then need changes look for one.
	AutoDirs atomic.Bool
	// DesignMode is document.designMode: the whole document is editable.
	DesignMode bool
	// Quirks is set for documents without a doctype (or an old one),
	// which browsers lay out in quirks mode.
	Quirks bool
	// Shadows: what's written to it may have shadow roots (one with a
	// window, or cloned from such).
	Shadows bool
	// SheetSet is the title of the style sheets that apply, of those with
	// one: the first to be found's, for good ("": none yet).
	SheetSet string
	// MetasDue are <meta>s (and titled style sheets) in it that aren't to
	// act yet: a script's putting them in with others, each in its turn.
	MetasDue map[*Node]bool
	// Gone: its window's closed. Nothing in it hears events.
	Gone bool
	// FieldText, if set, is what a text control holds (false: what its
	// markup says).
	FieldText func(n *Node) (string, bool)
	// IsXML is set for an XML document (not an HTML one); ContentType is
	// the document's type, "" for text/html.
	IsXML       bool
	ContentType string
	// Charset is the document's encoding's name, as htmlindex has it
	// (shift_jis); "" is UTF-8.
	Charset string
	// Plain is set for an XML document DOMParser made: a Document, not
	// an XMLDocument.
	Plain bool
	// URL, if set, is the document's URL (about:blank for one
	// createDocument made), for one no window shows.
	URL string

	ids    map[string]*Node
	dupIDs bool // several have had the same id: one moved may not be the first
	// noID are ids no element had when Version was noIDAt.
	noID   map[string]bool
	noIDAt uint64
	// Validity, if set, is a form control's constraint validation, as
	// :valid, :invalid, :in-range and :out-of-range have it: whether
	// it's a candidate for it, whether it's valid, and its range (0: it
	// has none; 1: it's in it; -1: it's out of it).
	Validity func(n *Node) (candidate, valid bool, rng int)
	// Changed, if set, is called when the tree changes (after the marks
	// are made).
	Changed func(n *Node)
	// Inserted and Removed, if set, are called when a node is put in a
	// parent and taken out of one (moved: both); AttrChanged when an
	// element's attribute is set or removed (had: it was there before).
	// Each after the change.
	Inserted func(n *Node)
	Removed  func(n, from *Node)
	// Removing, if set, is called before a node in the tree is taken out
	// (it may change the tree itself).
	Removing    func(n *Node)
	AttrChanged func(n *Node, name, old string, had bool)
	// Observe, if set, is told of each change as MutationObserver sees
	// it, before the hooks above.
	Observe func(m Mutation)
	apart   bool // a parser is putting things in: each is a change of its own
	// Left is called for a node (and what's in it) that another document
	// has taken, once it's where it's going.
	Left func(n *Node, to *Document)
	// Styles, if set, marks what changes can restyle (see Invalidator).
	Styles Invalidator
	// SelectChanged, if set, is told when what's selected in a <select>
	// changes; QueueSelect runs f in a microtask (nil: at once).
	SelectChanged func(sel *Node)
	QueueSelect   func(f func())
	// CheckMoved, if set, is told of an input's checkedness changing.
	CheckMoved func(n *Node)
	formAttrs  bool    // something has had a form attribute
	inputs     []*Node // the page's inputs, as of inputsAt (inputsOf)
	inputsAt   uint64
	focused    *Node // what last had State Focus
	// Make makes a custom element the parser's to put in parent, in place
	// of n, as it was parsed (nil: n isn't one); Making counts those being
	// made, while scripts can't write in the document.
	Make    func(parent, n *Node) *Node
	Making  int
	Placing *Node // what the parser's putting in, a DOM operation of its own
	// Outputs are the default values of <output>s given values by scripts.
	Outputs map[*Node]string
	// NoShadow says an element's class refuses shadow roots (nil: none does).
	NoShadow func(*Node) bool
	// Moving: moveBefore is at work.
	Moving bool
	owned  bool // some control's a form's by the parser's doing
	// parsing: a parser's putting nodes in; selectedContents: there have
	// been <selectedcontent>s.
	parsing, selectedContents bool
	// Autofocus and Inerts: there have been elements with the autofocus
	// attribute, or with inert.
	Autofocus, Inerts bool
	// Interests: there have been elements with interestfor.
	Interests bool
	// Script is the script engine's record for the document (the
	// window it's of, or that made it); dom doesn't look inside, but
	// gives it to a node that leaves for another document before the
	// engine has an object for it (a node's realm is its first
	// document's).
	Script any
}

// MutKind is what a Mutation changed.
type MutKind uint8

const (
	MutChildren MutKind = iota // a child added or removed
	MutAttr                    // an attribute set or removed
	MutData                    // a text, comment or other character data's text
)

// Mutation is one change to the tree, as MutationObserver sees it. For
// MutChildren, Node was added to (Added) or removed from Target, between
// Prev and Next; for MutAttr, Target's attribute Name changed from Old
// (Had: it was there); for MutData, Target's text changed from Old.
type Mutation struct {
	Kind         MutKind
	Target, Node *Node
	Prev, Next   *Node
	Added        bool
	Name, Old    string
	Had          bool
	// NS is an attribute's namespace ("" none); Name its qualified name.
	NS string
	// Apart: it's a change of its own, whatever came before (a parser's).
	Apart bool
}

func (n *Node) observe(m Mutation) {
	if d := n.doc; d != nil && d.Observe != nil {
		m.Apart = d.apart
		d.Observe(m)
	}
}

// AdoptedSheet is one of adoptedStyleSheets: its text, and what its
// addresses are relative to ("": the document's base).
type AdoptedSheet struct{ Text, Base string }

// Doc is the document n belongs to.
func (n *Node) Doc() *Document { return n.doc }

// ------------------------------------------------------------ parsing --

// Parse reads an HTML document.
func Parse(r io.Reader) (*Document, error) { return ParseScripting(r, false) }

// ParseScripting reads an HTML document as a browser does with scripts
// on or off: with them on, <noscript>'s content is text (left unshown);
// off, it's markup and shown.
func ParseScripting(r io.Reader, scripting bool) (*Document, error) {
	d, b := NewBuilder()
	if err := ParseStream(r, scripting, b.Add); err != nil {
		return nil, err
	}
	return d, nil
}

// ParsePlain is ParseString with <template shadowrootmode>s left templates.
func ParsePlain(s string) (*Document, error) {
	d, b := NewBuilder()
	b.plain = true
	if err := ParseStream(strings.NewReader(s), false, b.Add); err != nil {
		return nil, err
	}
	return d, nil
}

// MaxDepth is how deep elements are nested in a document parsed (and
// how deep the engine goes in one scripts make).
const MaxDepth = 512

// ParseString reads an HTML document from a string.
func ParseString(s string) (*Document, error) { return Parse(strings.NewReader(s)) }

func (d *Document) convert(h *html.Node) *Node {
	n := &Node{doc: d, Dirty: StyleDirty | LayoutDirty}
	switch h.Type {
	case html.DocumentNode:
		n.Type = DocumentNode
	case html.ElementNode:
		n.Type = ElementNode
		n.Atom, n.Tag, n.Namespace = h.DataAtom, LowerASCII(h.Data), h.Namespace
		if n.Namespace != "" {
			n.Tag = h.Data // SVG keeps its case: foreignObject
		}
		n.Attrs = make([]Attr, len(h.Attr))
		for i, a := range h.Attr {
			name, ns := a.Key, ""
			if a.Namespace != "" {
				name = a.Namespace + ":" + a.Key
				switch a.Namespace {
				case "xlink":
					ns = NSXLink
				case "xml":
					ns = NSXML
				case "xmlns":
					ns = NSXMLNS
				}
			} else if a.Key == "is" && n.Namespace == "" {
				n.SetIsValue(a.Val)
			} else if a.Key == "customelementregistry" {
				d.ceAttrs = true
			} else if a.Key == "xmlns" && n.Namespace != "" {
				ns = NSXMLNS
			}
			n.Attrs[i] = Attr{Name: name, Value: a.Val, NS: ns}
		}
		if id := n.Attr("id"); id != "" {
			if _, dup := d.ids[id]; !dup {
				d.ids[id] = n
			}
		}
	case html.TextNode:
		n.Type, n.Data = TextNode, h.Data
	case html.CommentNode:
		n.Type, n.Data = CommentNode, h.Data
		if t, rest, ok := markedPI(h.Data); ok {
			n.Type, n.Tag, n.Data = ProcessingInstructionNode, t, rest
		}
	case html.DoctypeNode:
		n.Type, n.Data = DoctypeNode, h.Data
		for _, a := range h.Attr { // its public and system identifiers
			n.Attrs = append(n.Attrs, Attr{Name: a.Key, Value: a.Val})
		}
	default:
		n.Type = CommentNode
	}
	in, id := n, d
	if h.FirstChild != nil && isTemplate(n) {
		in, id = n.Content(), d.Inert()
	}
	for k := h.FirstChild; k != nil; k = k.NextSibling {
		in.appendRaw(id.convert(k))
	}
	if id.ceAttrs {
		d.ceAttrs = true
	}
	if n.FirstChild != nil {
		n.Dirty |= ChildStyleDirty | ChildLayoutDirty
	}
	d.selectMade(n)
	if n.Is(atom.Select) {
		parsedSelects([]*Node{n})
	}
	d.animationMade(n)
	return n
}

func (n *Node) appendRaw(c *Node) {
	c.Parent = n
	if n.LastChild == nil {
		n.FirstChild, n.LastChild = c, c
		return
	}
	c.Prev = n.LastChild
	n.LastChild.Next = c
	n.LastChild = c
}

// ------------------------------------------------------------ queries --

// AttrName is how an attribute name given n is stored: lowercased for
// an HTML element in an HTML document, as given otherwise (SVG's
// viewBox).
func (n *Node) AttrName(name string) string {
	if n.Namespace != "" || !n.IsHTMLDoc() {
		return name
	}
	for i := 0; i < len(name); i++ {
		if c := name[i]; c >= 'A' && c <= 'Z' {
			b := []byte(name)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return name
}

// Attr is the element's attribute, "" if it has none. One in a namespace,
// without a prefix, isn't it, though it's of that name (and nor do
// HasAttr, SetAttr or RemoveAttr have to do with it).
func (n *Node) Attr(name string) string {
	for i := range n.Attrs {
		if a := &n.Attrs[i]; a.Name == name && !a.foreign() {
			return a.Value
		}
	}
	return ""
}

// HasAttr says whether the element has the attribute.
func (n *Node) HasAttr(name string) bool {
	for i := range n.Attrs {
		if n.Attrs[i].Name == name && !n.Attrs[i].foreign() {
			return true
		}
	}
	return false
}

// ID is the element's id attribute.
func (n *Node) ID() string { return n.Attr("id") }

// Classes are the element's classes.
func (n *Node) Classes() []string {
	c := n.AttrNow("class")
	if c != n.clsSrc || (c != "" && n.classes == nil) {
		n.clsSrc, n.classes = c, ASCIIFields(c)
	}
	return n.classes
}

// HasClass says whether the element has the class.
func (n *Node) HasClass(c string) bool {
	for _, x := range n.Classes() {
		if x == c {
			return true
		}
	}
	return false
}

// IsElement says whether n is an element.
func (n *Node) IsElement() bool { return n.Type == ElementNode }

// Is says whether n is the HTML element a.
func (n *Node) Is(a atom.Atom) bool {
	return n != nil && n.Type == ElementNode && n.Atom == a && n.Namespace == ""
}

// ParentElement is the element n is in, or nil.
func (n *Node) ParentElement() *Node {
	if p := n.Parent; p != nil && p.Type == ElementNode {
		return p
	}
	return nil
}

// PrevElement and NextElement are the element siblings before and after n.
func (n *Node) PrevElement() *Node {
	for s := n.Prev; s != nil; s = s.Prev {
		if s.Type == ElementNode {
			return s
		}
	}
	return nil
}

func (n *Node) NextElement() *Node {
	for s := n.Next; s != nil; s = s.Next {
		if s.Type == ElementNode {
			return s
		}
	}
	return nil
}

// FirstElement is n's first child element.
func (n *Node) FirstElement() *Node {
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type == ElementNode {
			return c
		}
	}
	return nil
}

// DocumentElement is the <html> element.
func (d *Document) DocumentElement() *Node { return d.Root.FirstElement() }

// Find is the first element under n (n included) that f accepts.
func (n *Node) Find(f func(*Node) bool) *Node {
	var found *Node
	n.Walk(func(x *Node) bool {
		if found != nil {
			return false
		}
		if x.Type == ElementNode && f(x) {
			found = x
			return false
		}
		return true
	})
	return found
}

// Walk visits n and what's under it in document order; f returning false
// skips a node's children.
func (n *Node) Walk(f func(*Node) bool) {
	if !f(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		c.Walk(f)
	}
}

// Body is the <body> element, or nil.
func (d *Document) Body() *Node {
	if h := d.DocumentElement(); h != nil && h.Is(atom.Html) {
		for c := h.FirstChild; c != nil; c = c.Next {
			if c.Is(atom.Body) {
				return c
			}
		}
	}
	return nil
}

// Head is the <head> element, or nil.
func (d *Document) Head() *Node {
	if h := d.DocumentElement(); h != nil && h.Is(atom.Html) {
		for c := h.FirstChild; c != nil; c = c.Next {
			if c.Is(atom.Head) {
				return c
			}
		}
	}
	return nil
}

// idsIn takes in the ids in c, just inserted: one another element has is
// whichever's first in the tree.
func (d *Document) idsIn(c *Node) {
	if len(d.ids) == 0 || c.Type != ElementNode {
		return
	}
	c.Walk(func(x *Node) bool {
		if x.Type == ElementNode && len(x.Attrs) > 0 {
			if id := x.ID(); id != "" {
				if o := d.ids[id]; o != nil && (o != x || d.dupIDs) {
					d.dupIDs = true
					delete(d.ids, id)
				}
			}
		}
		return true
	})
}

// ByID is the first element with the id, or nil.
func (d *Document) ByID(id string) *Node {
	if id == "" {
		return nil
	}
	if n, ok := d.ids[id]; ok && n.doc == d && n.attached() && n.ID() == id {
		return n
	}
	if d.noIDAt != d.Version {
		clear(d.noID)
		d.noIDAt = d.Version
	}
	if d.noID[id] {
		return nil
	}
	// The index went stale (an id changed or moved): look.
	n := d.Root.Find(func(x *Node) bool { return x.ID() == id })
	if n != nil {
		d.ids[id] = n
	} else {
		if d.noID == nil {
			d.noID = map[string]bool{}
		}
		d.noID[id] = true
	}
	return n
}

func (n *Node) attached() bool {
	for p := n; p != nil; p = p.Parent {
		if p.Type == DocumentNode {
			return true
		}
	}
	return false
}

// Title is the document's title.
func (d *Document) Title() string {
	t := d.TitleElement()
	if t == nil {
		return ""
	}
	return strings.Join(ASCIIFields(t.ChildText()), " ")
}

// TitleElement is the element whose text is the document's title, or nil:
// the first <title>, or an SVG document's root's.
func (d *Document) TitleElement() *Node {
	if r := d.DocumentElement(); r != nil && r.IsSVG("svg") {
		for c := r.FirstChild; c != nil; c = c.Next {
			if c.IsSVG("title") {
				return c
			}
		}
		return nil
	}
	return d.Root.Find(func(x *Node) bool { return x.Is(atom.Title) })
}

// ChildText is the text of n's own text nodes, not of elements in it: a
// script's source.
func (n *Node) ChildText() string {
	c := n.FirstChild
	if c != nil && c.Next == nil && c.Type == TextNode {
		return c.Data
	}
	var b strings.Builder
	for ; c != nil; c = c.Next {
		if c.Type == TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// TextContent is the text under n.
func (n *Node) TextContent() string {
	if n.IsCharacterData() {
		return n.Data
	}
	var sb strings.Builder
	n.Walk(func(x *Node) bool {
		if x.Type == TextNode {
			sb.WriteString(x.Data)
		}
		return true
	})
	return sb.String()
}

// ---------------------------------------------------------- mutation --

// MarkStyle marks n's style (and, with subtree, everything under it) for
// recomputing, and its ancestors as having work below.
func (n *Node) MarkStyle(subtree bool) {
	n.Dirty |= StyleDirty | LayoutDirty | BoxDirty
	if subtree {
		// Shadow trees too (:host() rules), and slots (what they show).
		n.WalkShadow(func(x *Node) bool {
			x.Dirty |= StyleDirty | LayoutDirty | BoxDirty
			if x.FirstChild != nil || x.shadow != nil || isSlotEl(x) {
				x.Dirty |= ChildStyleDirty | ChildLayoutDirty
			}
			return true
		})
	}
	markUp(n, ChildStyleDirty|ChildLayoutDirty, BoxDirty)
}

// MarkBox marks n's box for making again: its style's another, or
// something else its box is made of.
func (n *Node) MarkBox() {
	n.Dirty |= BoxDirty
	markUp(n, BoxDirty, 0)
}

// ClearBoxes clears the BoxDirty marks in and under n, telling f of each
// node that had one.
func (n *Node) ClearBoxes(f func(*Node)) {
	n.WalkShadow(func(x *Node) bool {
		if x.Dirty&BoxDirty == 0 {
			return x.host != nil // (a shadow root isn't marked for what's in it)
		}
		x.Dirty &^= BoxDirty
		f(x)
		if p := x.inner; p != nil && p.Dirty&BoxDirty != 0 {
			p.Dirty &^= BoxDirty
			f(p)
		}
		return true
	})
}

// markUp marks n's ancestors with bits (and extra), stopping at one that
// has them: those in its tree and, past a shadow root, its host's; and
// those in the flat tree (a host's child's slot), which is what's styled
// and laid out.
func markUp(n *Node, bits, extra Dirty) {
	for p := n; ; {
		up := p.Parent
		if p.Parent != nil && p.Parent.shadow != nil {
			if s := AssignedSlot(p); s != nil && s.Dirty&(bits|extra) != bits|extra {
				s.Dirty |= bits | extra // its slot shows it: up that path too
				markUp(s, bits, extra)
			}
		}
		if up != nil && up.host != nil {
			up = up.host // shadow roots aren't styled or laid out: no marks
		} else if up == nil {
			return
		}
		if up.Dirty&(bits|extra) == bits|extra {
			return
		}
		up.Dirty |= bits | extra
		p = up
	}
}

// ShownImage is an image an element shows: its address, and its pixels
// per CSS pixel.
type ShownImage struct {
	URL     string
	Density float64
}

// MarkLayout marks n's box for laying out again.
func (n *Node) MarkLayout() {
	n.Dirty |= LayoutDirty | BoxDirty
	markUp(n, ChildLayoutDirty, LayoutDirty|BoxDirty)
}

// changed records a change to the tree at n: its own style and what
// follows it (sibling selectors), and tells the document.
func (n *Node) changed(subtree bool) {
	n.MarkStyle(subtree)
	for s := n.Next; s != nil; s = s.Next {
		if s.Type == ElementNode {
			s.MarkStyle(true) // + and ~ may match differently
		}
	}
	if d := n.doc; d != nil {
		d.Version++
		if d.Changed != nil {
			d.Changed(n)
		}
	}
}

// SetAttr sets an attribute.
func (n *Node) SetAttr(name, value string) {
	name = n.AttrName(name)
	for i := range n.Attrs {
		if n.Attrs[i].Name == name && !n.Attrs[i].foreign() {
			if n.Attrs[i].Value == value {
				n.attrHook(name, n.Attrs[i].NS, value, true) // set, if not changed
				return
			}
			old := n.Attrs[i].Value
			n.Attrs[i].Value = value
			n.attrChanged(name, old, value)
			n.attrHook(name, n.Attrs[i].NS, old, true)
			return
		}
	}
	n.Attrs = append(n.Attrs, Attr{Name: name, Value: value})
	n.attrChanged(name, "", value)
	n.attrHook(name, "", "", false)
}

func (n *Node) attrHook(name, ns, old string, had bool) {
	foreign := (&Attr{Name: name, NS: ns}).foreign()
	if !foreign {
		defer n.selectAttr(name, had)
		defer n.checkAttr(name, had)
		if name == "id" && n.doc != nil && n.doc.formAttrs && n.Is(atom.Form) {
			defer n.RootOf().radiosOwned(old, n.ID())
		}
	}
	if name == "form" && !foreign && !n.Is(atom.Img) {
		n.disown()
	}
	if n.doc != nil {
		n.doc.noteAttr(name)
	}
	n.observe(Mutation{Kind: MutAttr, Target: n, Name: name, Old: old, Had: had, NS: ns})
	if d := n.doc; d != nil && d.AttrChanged != nil {
		d.AttrNS, d.AttrForeign = ns, foreign
		d.AttrChanged(n, name, old, had)
	}
}

// RemoveAttr removes an attribute.
func (n *Node) RemoveAttr(name string) {
	name = n.AttrName(name)
	for i := range n.Attrs {
		if n.Attrs[i].Name == name && !n.Attrs[i].foreign() {
			old, ns := n.Attrs[i].Value, n.Attrs[i].NS
			n.Attrs = append(n.Attrs[:i], n.Attrs[i+1:]...)
			n.attrChanged(name, old, "")
			n.attrHook(name, ns, old, true)
			return
		}
	}
}

func (n *Node) attrChanged(name, old, value string) {
	if shapes(name) && n.doc != nil {
		n.doc.Shape++
	}
	if (name == "id" || name == "name") && n.doc != nil {
		n.doc.Names++
	}
	if name == "id" && n.doc != nil {
		if id := n.ID(); id != "" {
			if o := n.doc.ids[id]; o != nil && o != n {
				n.doc.dupIDs = true
				delete(n.doc.ids, id) // (whichever's first)
			} else if !n.doc.dupIDs && n.attached() {
				n.doc.ids[id] = n
			}
		}
	}
	n.attrStyled(name, old, value)
}

// Framed says whether n shows a document of its own: an <iframe>, or an
// <embed> or <object> that isn't for a picture.
func (n *Node) Framed() bool {
	if n.Type != ElementNode || n.Namespace != "" {
		return false
	}
	return n.IsFrame() || n.Embeds() == EmbedsFrame
}

// IsFrame says whether n is an <iframe>, or a frameset's <frame>.
func (n *Node) IsFrame() bool {
	return n != nil && n.Type == ElementNode && n.Namespace == "" && (n.Is(atom.Iframe) || n.Is(atom.Frame))
}

// Embedded is what an <object> or <embed> shows.
type Embedded uint8

const (
	EmbedsNone  Embedded = iota // nothing there's a use for: an <object>'s own content
	EmbedsImage                 // a picture
	EmbedsFrame                 // a document: a page, a PDF, an SVG file
)

// Embeds is what n, an <object> or <embed>, shows: by the type it's said to
// be, or else its URL's ending. (Neither, a document is made of it.)
func (n *Node) Embeds() Embedded {
	if n.Type != ElementNode || n.Namespace != "" || !n.Is(atom.Object) && !n.Is(atom.Embed) {
		return EmbedsNone
	}
	if d := n.Doc(); d != nil && len(d.Fallback) > 0 && d.Fallback[n] == n.EmbedKey() {
		return EmbedsNone // (it couldn't be had)
	}
	k := embedded(n)
	if k != EmbedsNone {
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Namespace == "" && (p.Is(atom.Object) && p.Embeds() != EmbedsNone || p.Is(atom.Video) || p.Is(atom.Audio)) {
				return EmbedsNone // (in the place of what is shown)
			}
		}
		if d := n.Doc(); d != nil && d.EmbedOK != nil && !d.EmbedOK(n) {
			return EmbedsNone
		}
	}
	return k
}

// EmbedURL is the URL of what an <object> or <embed> shows, as written.
func (n *Node) EmbedURL() string {
	if n.Is(atom.Object) {
		return strings.TrimSpace(n.Attr("data"))
	}
	return strings.TrimSpace(n.Attr("src"))
}

// EmbedKey says what an <object> or <embed> is to show.
func (n *Node) EmbedKey() string { return n.Attr("type") + "\n" + n.EmbedURL() }

func embedded(n *Node) Embedded {
	if n.Is(atom.Object) && strings.TrimSpace(n.Attr("classid")) != "" {
		return EmbedsNone
	}
	u := n.EmbedURL()
	t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	if t == "" {
		if len(u) > 5 && strings.EqualFold(u[:5], "data:") {
			t, _, _ = strings.Cut(strings.ToLower(u[5:]), ",")
			if t == "" {
				t = "text/plain"
			}
		} else if u != "" {
			u, _, _ = strings.Cut(u, "#")
			u, _, _ = strings.Cut(u, "?")
			switch strings.ToLower(path.Ext(u)) {
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".bmp", ".ico", ".jxl", ".apng":
				return EmbedsImage
			case ".swf":
				return EmbedsNone
			}
			return EmbedsFrame
		}
	}
	t, _, _ = strings.Cut(t, ";")
	switch t = strings.TrimSpace(t); {
	case t == "image/svg+xml", t == "application/pdf", t == "text/pdf", t == "application/xml", t == "application/xhtml+xml", strings.HasPrefix(t, "text/"):
		if u == "" && t != "text/html" {
			return EmbedsNone
		}
		return EmbedsFrame
	case strings.HasPrefix(t, "image/") && u != "":
		return EmbedsImage
	}
	return EmbedsNone
}

// SetState sets or clears interactive state (hover, focus…).
func (n *Node) SetState(s State, on bool) {
	old := n.State
	if on {
		n.State |= s
	} else {
		n.State &^= s
	}
	if n.State != old {
		n.changed(true)
	}
}

// SetStateReach sets or clears state s as SetState does, but marks for
// restyling only the styles the change can reach (style.StateReach): the
// element's own (self), its descendants' (desc), its later siblings' and
// theirs (sib), its own and its ancestors' (up: :focus-within), or every element's
// (all).
func (n *Node) SetStateReach(s State, on, self, desc, sib, up, all bool) {
	old := n.State
	if on {
		n.State |= s
	} else {
		n.State &^= s
	}
	if n.State == old {
		return
	}
	switch {
	case all:
		if r := n.doc; r != nil && r.Root != nil {
			r.Root.MarkStyle(true)
		}
	default:
		if self || desc {
			n.MarkStyle(desc)
		}
		if sib {
			for x := n.Next; x != nil; x = x.Next {
				if x.Type == ElementNode {
					x.MarkStyle(true)
				}
			}
		}
		if up {
			// (it, what it's in, and the hosts of the shadow trees it's in)
			for p := n; p != nil; p = p.HostParent() {
				if p.Type == ElementNode {
					p.MarkStyle(false)
				}
			}
		}
	}
	if d := n.doc; d != nil {
		d.Version++
	}
}

// Elements counts the changes in Shape but for those of text alone (that's
// in no <textarea>, <select> or <option>): while it's the same, so are the
// elements, and what form controls say.
func (d *Document) Elements() uint64 { return d.Shape - d.texts }

// shaped counts a change of n, in p, in Shape.
func (d *Document) shaped(n, p *Node) {
	if d == nil {
		return
	}
	d.Shape++
	if n.Type != TextNode && n.Type != CommentNode {
		return
	}
	for ; p != nil; p = p.Parent {
		switch p.Atom {
		case atom.Textarea, atom.Select, atom.Option:
			return
		}
	}
	d.texts++
}

// SetData sets a text or comment node's text (the DOM's replace data,
// of all of it).
func (n *Node) SetData(s string) {
	n.setData(s, 0, Len16(n.Data), Len16(s))
}

// setData sets n's text, count units at off having become add.
func (n *Node) setData(s string, off, count, add int) {
	n.rangesReplaced(off, count, add)
	old := n.Data
	n.observe(Mutation{Kind: MutData, Target: n, Old: old, Had: true}) // even when the same
	if p := n.Parent; p != nil && p.doc != nil && p.doc.StyleData != nil && p.IsStyle() {
		defer p.doc.StyleData(p)
	}
	if old == s {
		return
	}
	n.Data = s
	n.doc.shaped(n, n.Parent)
	if p := n.Parent; p != nil {
		if p.styles() != nil {
			p.childrenChanged(n.Prev, n.Next, nil, false) // :empty
		} else {
			p.changed(false) // :empty, and its text's layout
		}
		p.MarkLayout()
		n.Dirty |= LayoutDirty // the text itself changed
		p.Dirty |= ChildLayoutDirty
	}
}

// AppendChild adds c as n's last child (moving it from where it was).
func (n *Node) AppendChild(c *Node) { n.InsertBefore(c, nil) }

// InsertBefore adds c to n before ref (nil: at the end). A fragment's
// children go in its place, leaving it empty.
func (n *Node) InsertBefore(c, ref *Node) {
	if ref == c {
		ref = c.Next // (before itself: where it is, as the DOM has it)
	}
	if c.Type == FragmentNode {
		for k := c.FirstChild; k != nil; k = c.FirstChild {
			n.InsertBefore(k, ref)
		}
		return
	}
	if c.Parent != nil {
		c.Parent.RemoveChild(c)
	}
	sel := n.selectInserting(c)
	c.Parent = n
	from := c.doc
	if from != n.doc {
		c.setDoc(n.doc)
	}
	if ref == nil {
		c.Prev = n.LastChild
		if n.LastChild != nil {
			n.LastChild.Next = c
		} else {
			n.FirstChild = c
		}
		n.LastChild = c
	} else {
		c.Prev, c.Next = ref.Prev, ref
		if ref.Prev != nil {
			ref.Prev.Next = c
		} else {
			n.FirstChild = c
		}
		ref.Prev = c
	}
	if n.doc != nil {
		n.doc.shaped(c, n)
		n.doc.idsIn(c)
	}
	n.rangesInserted(c)
	n.childrenChanged(c.Prev, c.Next, c, true)
	n.observe(Mutation{Kind: MutChildren, Target: n, Node: c, Prev: c.Prev, Next: c.Next, Added: true})
	if from != nil && from != n.doc && from.Left != nil {
		from.Left(c, n.doc)
	}
	if d := n.doc; d != nil {
		if d.HideNonces && !d.Moving {
			d.HideNoncesIn(c)
		}
		if d.Inserted != nil {
			d.Inserted(c)
		}
	}
	if sel == nil || c.Parent != nil && c.selectAbove0() == sel {
		c.selectInserted(sel)
	}
	c.radiosIn()
}

// RemoveChild takes c out of n. It says false if what Removing did had c
// moved first (it's left where that put it).
func (n *Node) RemoveChild(c *Node) bool {
	if c.Parent != n {
		return true
	}
	if d := n.doc; d != nil && d.Removing != nil {
		if d.Removing(c); c.Parent != n {
			return false
		}
	}
	sel := n.selectInserting(c)
	n.rangesRemoving(c)
	n.itersRemoving(c)
	prev, next := c.Prev, c.Next
	if c.Prev != nil {
		c.Prev.Next = c.Next
	} else {
		n.FirstChild = c.Next
	}
	if c.Next != nil {
		c.Next.Prev = c.Prev
	} else {
		n.LastChild = c.Prev
	}
	c.Parent, c.Prev, c.Next = nil, nil, nil
	if n.doc != nil && n.doc.owned {
		c.ownersRemoved()
	}
	n.doc.shaped(c, n)
	n.childrenChanged(prev, next, c, false)
	n.observe(Mutation{Kind: MutChildren, Target: n, Node: c, Prev: prev, Next: next})
	if d := n.doc; d != nil && d.Removed != nil {
		d.RemovedNext = next
		d.Removed(c, n)
		d.RemovedNext = nil
	}
	if sel != nil {
		sel.selectRemoved()
	}
	c.radiosOwned()
	return true
}

// Shapes says whether an attribute's change may change boxes (beyond
// their style).
func Shapes(name string) bool { return shapes(name) }

// shapes says whether an attribute's change may change boxes (beyond
// their style): not class, style, id and the like.
func shapes(name string) bool {
	switch name {
	case "class", "style", "id", "title", "role", "tabindex", "lang", "dir", "slot":
		return false
	}
	return !strings.HasPrefix(name, "data-") && !strings.HasPrefix(name, "aria-") && !strings.HasPrefix(name, "on")
}

// setDoc makes n, and what's in it (its shadow trees too), d's.
func (n *Node) setDoc(d *Document) {
	n.WalkShadow(func(x *Node) bool {
		from := x.doc
		if from == d {
			return true
		}
		if x.content != nil && x.Type == ElementNode && d != nil {
			x.content.setDoc(d.Inert())
		}
		if x.Script == nil && from != nil {
			x.Script = from.Script // (see Document.Script)
		}
		x.doc = d
		if from != nil && from.owned && d != nil {
			d.owned = true
		}
		d.selectMade(x)
		d.animationMade(x)
		if from != nil && d != nil {
			x.adoptRegistry(from, d, x == n)
		}
		return true
	})
}

// LowerASCII is s with A-Z lowered and nothing else (HTML's names are
// case-insensitive in ASCII only: <dØdd> is dØdd).
func LowerASCII(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// NewElement is a new HTML element, not yet in the tree.
func (d *Document) NewElement(tag string) *Node {
	tag = LowerASCII(tag)
	n := &Node{Type: ElementNode, Atom: atom.Lookup([]byte(tag)), Tag: tag, doc: d, Dirty: StyleDirty | LayoutDirty}
	if d.Reg != nil && d.Reg.Scoped {
		n.SetRegistry(d.Reg)
	}
	d.selectMade(n)
	return n
}

// NewText is a new text node.
func (d *Document) NewText(s string) *Node {
	return &Node{Type: TextNode, Data: s, doc: d, Dirty: StyleDirty | LayoutDirty}
}

// ClearDirty clears the marks under n.
func (n *Node) ClearDirty(mask Dirty) {
	n.Walk(func(x *Node) bool {
		x.Dirty &^= mask
		return true
	})
}

// LayoutChanged are the nodes marked LayoutDirty in and under n (shadow
// trees too) since ClearLayout, following the ChildLayoutDirty marks; ok
// is false when there are more than limit.
func (n *Node) LayoutChanged(limit int) (out []*Node, ok bool) {
	ok = true
	n.WalkShadow(func(x *Node) bool {
		if !ok || x.Dirty&(LayoutDirty|ChildLayoutDirty) == 0 {
			return false
		}
		if x.Dirty&LayoutDirty != 0 {
			if out = append(out, x); len(out) > limit {
				ok = false
				return false
			}
		}
		return x.Dirty&ChildLayoutDirty != 0
	})
	return out, ok
}

// ClearLayout clears the layout marks in and under n (once it's been laid
// out), following the ChildLayoutDirty marks.
func (n *Node) ClearLayout() {
	n.WalkShadow(func(x *Node) bool {
		if x.Dirty&(LayoutDirty|ChildLayoutDirty) == 0 {
			return false
		}
		below := x.Dirty&ChildLayoutDirty != 0
		x.Dirty &^= LayoutDirty | ChildLayoutDirty
		if x.inner != nil {
			x.inner.Dirty &^= LayoutDirty | ChildLayoutDirty
		}
		return below
	})
}

// ASCIIFields is s split at runs of ASCII white space (tab, LF, FF, CR
// and space): class names, ~= values and a title's words, which no
// other space separates.
func ASCIIFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r' })
}

// StyleOf is an element's style attribute (Attr), or the sheet it is.
type StyleOf struct {
	Node *Node
	Attr bool
}

// InlineStyle is what an element's style attribute gives it: what it says,
// unless the page's policy refuses it.
func (n *Node) InlineStyle() string {
	s := n.Attr("style")
	if s != "" && n.doc.Refused(n, true, s) {
		return n.doc.KeptStyle[n]
	}
	return s
}

// Refused says whether n's style attribute (attr) or sheet, v, is refused
// (NoStyle).
func (d *Document) Refused(n *Node, attr bool, v string) bool {
	if d == nil || len(d.NoStyle) == 0 {
		return false
	}
	x, ok := d.NoStyle[StyleOf{n, attr}]
	return ok && x == v
}

// Nonce is element n's nonce: its attribute's, or what a script made it
// since.
func (n *Node) Nonce() string {
	v := n.Attr("nonce")
	if d := n.Doc(); d != nil {
		if x, ok := d.Nonces[n]; ok && x[1] == v {
			return x[0]
		}
	}
	return v
}

// SetNonce makes element n's nonce v, its attribute left as it is.
func (n *Node) SetNonce(v string) {
	d := n.Doc()
	if d == nil {
		n.SetAttr("nonce", v)
		return
	}
	if d.Nonces == nil {
		d.Nonces = map[*Node][2]string{}
	}
	d.Nonces[n] = [2]string{v, n.Attr("nonce")}
}

// HideNoncesIn hides the nonces of n and what's in it.
func (d *Document) HideNoncesIn(n *Node) {
	if !d.HideNonces || n.Type != ElementNode && n.Type != DocumentNode || !n.Connected() {
		return
	}
	n.WalkShadow(func(c *Node) bool {
		if c.Type != ElementNode || len(c.Attrs) == 0 {
			return true
		}
		if v := c.Attr("nonce"); v != "" {
			// (noted first: what hears of the attribute asks for it)
			if d.Nonces == nil {
				d.Nonces = map[*Node][2]string{}
			}
			d.Nonces[c] = [2]string{c.Nonce(), ""}
			c.SetAttr("nonce", "")
		}
		return true
	})
}

// Property is a custom property's registration.
type Property struct {
	Name, Syntax string
	Inherits     bool
	Initial      *string
}

// Spot is where a node was in the document when a frame was painted: its
// box or text, and where that starts.
type Spot struct {
	// Seen is the last frame it was there, and Looked the last it was gone
	// into: since then nothing in it has moved.
	Seen, Looked uint32
	Counts       bool  // At is one to compare with
	Fixed        bool  // to the view
	In           *Node // its parent then
	At, Ext      [4]float32
	Start, Slid  [2]float32 // Slid: how far what's in it has gone with it since Looked
	Corner       [2]float32 // its box's own
	Loose        bool       // something in it may be seen past Ext
	Moved        [2]float32 // Moved: by a transform, or sticking
	// Read and Drawn are its text, and its picture, told of as content
	// (largest contentful paint), and Loaded when that came.
	Read   bool
	Drawn  string
	Loaded float64
	Parts  map[string]*Spot // its pseudo-elements' and what they say
}
