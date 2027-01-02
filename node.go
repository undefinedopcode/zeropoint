package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"math"
	"slices"
	"time"

	"github.com/go-text/typesetting/font"

	"github.com/undefinedopcode/zeropoint/internal/layout"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// node is the retained counterpart of an El: it survives across trees
// (matched by position and Key) and carries interaction, animation and
// widget state, the layout node and the last painted rectangle.
type node struct {
	flashing   bool       // a menu item whose flash is done: its click goes through
	termHidden bool       // a terminal that's hidden, or under a hidden element (syncTerms)
	sized      [2]float32 // the size last in Sized (ReportSize)
	scrolledTo string     // the ScrollStart key this scroll last jumped for
	el         *El
	kids       []*node
	fresh      bool // created by the last reconcile; Enter styles not yet applied
	foldOpen   bool // a Details is open
	foldInit   bool // foldOpen is set (from foldStart, when it was made)
	leaving    bool // left the tree: shown, inert and out of layout, while its Exit transition runs

	// A toast (toast.go): its timeout left, as of toastLast (zero while
	// paused); whether its dismissal was reported; what it was for.
	toastLeft  time.Duration
	toastLast  time.Time
	toastSent  bool
	toastStamp string

	// AnimateLayout: where the layout last put it (relative to its
	// parent, physical pixels), and the offset gliding from there.
	px, py float32
	placed bool
	fx, fy floatAnim

	hovered, active, focused bool
	focusIn                  bool // it or one of its own has the focus (markFocusIn)

	style Style       // effective: base + hover/active/focus, inherited text props
	block *text.Block // shaped text, for text and input nodes
	ln    *layout.Node
	abs   render.Rect // physical pixels, from the last paint

	bg, border, fg colorAnim
	bgTo           colorAnim // the background's bottom (Style.bottom)
	opacity        floatAnim
	shadows        shadowAnim
	bw, dim        floatAnim    // the border's drawn width, Dim
	sat, bright    floatAnim    // Saturation, Brightness
	xf             crossfade    // Crossfade (crossfade.go)
	radius         [4]floatAnim // as drawn
	effectRuns     []fxRun      // its Effects (effects.go)
	tx, ty         floatAnim
	scale          floatAnim
	lay            [6]dimAnim // Style.layoutDims, animated
	gap, grow      floatAnim

	// Split.
	ratio, elRatio float32
	// Scroll: offsets and extents in physical pixels.
	sx, sy       floatAnim
	contentW     float32
	contentH     float32
	viewW, viewH float32
	thumb        render.Rect // vertical scrollbar thumb, when shown
	thumbX       render.Rect // horizontal scrollbar thumb, when shown
	// Kinetic scrolling: velocity in physical pixels per second, decaying.
	kvx, kvy float32
	klast    time.Time
	ox, oy   stretch   // elastic overscroll (elastic.go)
	slast    time.Time // the springs' last step
	barAlpha floatAnim
	barHeld  bool
	autoDone bool // an AutoFocus element has taken focus
	viewDone bool // an InView element has been scrolled to
	// Input.
	edit    *textEdit
	term    *termState    // Terminal
	web     *webState     // WebView
	webGen  uint64        // its controls' generation, as built
	webOver []render.Rect // a WebView's control: what its page draws over it
	webClip render.Rect   // and the part of the window it's in (none: anywhere)
	preview *previewState // TerminalPreview
	// Popover: the attached overlay's tree.
	pop *node
	// Controls: a Select's menu; the value a slider or number input shows
	// ahead of the app's (numFrom: the app's when it was set).
	selOpen, selFocus bool
	nativeMenu        bool // its popover's shown as the platform's menu (nativemenu.go), till it closes
	// ContextMenu: open, where (logical, in the element), focus its first
	// item once shown (opened from the keyboard), and the menu last built
	// (kept to fade out).
	ctxOpen, ctxFocus bool
	rich              *richState // a RichText's, once painted
	subOpen, subFocus bool       // a SubMenu's menu shown; its first item to take the keyboard
	ctxX, ctxY        float32
	ctxEl             *El
	ctxClosed         time.Time
	ctxNew            bool       // opened since ctxEl was built
	comboOpen         bool       // a Combobox's suggestions are showing
	tblTop, tblView   float32    // a DataTable's body: scrolled to, and its height (logical), as painted
	tblFrom, tblTo    int        // and the rows built
	tblWide           float32    // an IconView's body: its width (logical), as painted
	tblCols           int        // and the items a row of it held, as built
	band              [4]float32 // an IconView's body: the rubber band being dragged (content, logical: x0 y0 x1 y1)
	bandOn            bool
	hcOpen            bool // HoverCard: showing; hcEl built, kept to fade out
	hcEl              *El
	hcClosed          time.Time
	typed             string // Select: typeahead so far
	typedAt           time.Time
	num, numFrom      float64
	numSet            bool
	// ListView: a selection made ahead of the app's answer.
	listSel, listFrom string
	listSet           bool
	// Reorderable: an item's drag offset (physical px), whether it's the
	// one being dragged; a container's dropped positions, until the app
	// answers.
	rdx, rdy   floatAnim
	rdxP, rdyP float32 // the offsets abs was painted with
	tabShown   string  // TabStrip: the active tab last scrolled to
	treeShown  string  // TreeView: the item last scrolled to (Tree.Show)
	// ColorPicker: hue (degrees), saturation, value; the color they were
	// set for.
	pickH, pickS, pickV float64
	pickFor             Color
	pickSet             bool
	lifted              bool
	settle              map[string]float32
	settleOrder         []string
	textX               float32 // physical x of the text origin (before scrolling)
	textY               float32 // and y of its first line's top
	a11yID              uint32  // to assistive technology (a11y.go)
}

// ----------------------------------------------------------- reconcile --

func sameSlot(n *node, e *El) bool {
	return n != nil && n.el.kind == e.kind && n.el.key == e.key && n.el.role == e.role
}

// reconcile returns the node for e, reusing old when it matches.
func reconcile(old *node, e *El) *node {
	n := old
	if !sameSlot(old, e) {
		n = &node{fresh: true}
	}
	n.el = e
	n.leaving = false
	n.syncControl(e)
	var keyed map[string]*node
	for _, k := range n.kids {
		if k.el.key != "" {
			if keyed == nil {
				keyed = map[string]*node{}
			}
			keyed[k.el.key] = k
		}
	}
	// Unkeyed children match by index among those still in the tree.
	live := n.kids
	if slices.ContainsFunc(live, func(k *node) bool { return k.leaving }) {
		live = slices.DeleteFunc(slices.Clone(live), func(k *node) bool { return k.leaving })
	}
	kids := make([]*node, len(e.kids))
	for i, ke := range e.kids {
		var prev *node
		if ke.key != "" {
			prev = keyed[ke.key]
		} else if i < len(live) && live[i].el.key == "" {
			prev = live[i]
		}
		kids[i] = reconcile(prev, ke)
	}
	// Keyed children that left, with an Exit and a Transition, stay as
	// they were until it ends, about where they were.
	for i, k := range n.kids {
		if k.el.key == "" || slices.Contains(kids, k) || len(k.el.exit) == 0 || k.style.Transition <= 0 {
			continue
		}
		k.leaving = true
		kids = slices.Insert(kids, min(i, len(kids)), k)
	}
	n.noteCrossfade(e, live, kids)
	n.kids = kids
	if e.popover != nil {
		n.pop = reconcile(n.pop, e.popover)
	} else {
		n.pop = nil
	}
	return n
}

// walk calls f on n and its descendants in tree order until f returns
// false for a node (whose children are then skipped).
// markFocusIn sets focusIn on focus and the nodes it's in, and clears it
// elsewhere; it reports whether focus is in n.
func (n *node) markFocusIn(focus *node) bool {
	in := n == focus
	for _, k := range n.kids {
		in = k.markFocusIn(focus) || in
	}
	if n.pop != nil {
		in = n.pop.markFocusIn(focus) || in
	}
	n.focusIn = in && focus != nil
	return n.focusIn
}

func (n *node) walk(f func(*node) bool) {
	if !f(n) {
		return
	}
	for _, k := range n.kids {
		k.walk(f)
	}
	if n.pop != nil {
		n.pop.walk(f)
	}
}

// ----------------------------------------------------------- animation --

func easeOut(t float32) float32 { t = 1 - t; return 1 - t*t*t }

type colorAnim struct {
	from, to, cur Color
	start         time.Time
	dur           time.Duration
	init          bool
}

// target moves the animation toward c over d.
func (a *colorAnim) target(c Color, d time.Duration, now time.Time) {
	if !a.init || d <= 0 {
		a.from, a.to, a.cur, a.init, a.dur = c, c, c, true, 0
		return
	}
	if c != a.to {
		a.from, a.to, a.start, a.dur = a.cur, c, now, d
	}
}

func (a *colorAnim) step(now time.Time) bool {
	if a.cur == a.to {
		return false
	}
	t := float32(now.Sub(a.start)) / float32(a.dur)
	if t >= 1 {
		a.cur = a.to
		return false
	}
	a.cur = a.from.Mix(a.to, easeOut(t))
	return true
}

type floatAnim struct {
	from, to, cur float32
	start         time.Time
	dur           time.Duration
	init          bool
}

// dimAnim animates a length while its unit stays the same.
type dimAnim struct {
	kind layout.DimKind
	a    floatAnim
}

func (d *dimAnim) target(v Dim, dur time.Duration, now time.Time) {
	if v.kind != d.kind || v.kind == layout.DimAuto || !d.a.init {
		d.kind = v.kind
		d.a.jump(v.v)
		return
	}
	d.a.target(v.v, dur, now)
}

// moved steps a; it reports whether the value changed.
func moved(a *floatAnim, now time.Time) bool {
	before := a.cur
	a.step(now)
	return a.cur != before
}

func (a *floatAnim) target(v float32, d time.Duration, now time.Time) {
	if !a.init || d <= 0 {
		a.from, a.to, a.cur, a.init, a.dur = v, v, v, true, 0
		return
	}
	if v != a.to {
		a.from, a.to, a.start, a.dur = a.cur, v, now, d
	}
}

// jump sets the value with no animation.
func (a *floatAnim) jump(v float32) { a.from, a.to, a.cur, a.init, a.dur = v, v, v, true, 0 }

func (a *floatAnim) step(now time.Time) bool {
	if a.cur == a.to {
		return false
	}
	t := float32(now.Sub(a.start)) / float32(a.dur)
	if t >= 1 {
		a.cur = a.to
		return false
	}
	a.cur = a.from + (a.to-a.from)*easeOut(t)
	return true
}

// ------------------------------------------------------------- restyle --

type inherited struct {
	fg    Color
	font  string
	size  float32
	bold  bool
	group bool // in a hovered HoverGroup
	shown bool // in an element whose focus shows (El.FocusShownIn)
	fold  int8 // in a Details: 1 open, -1 closed
}

type frameCtx struct {
	text  *text.System
	theme *Theme
	scale float32
	now   time.Time
	// Caret blink: whether the caret is drawn this frame.
	caretOn bool
	// Reduced motion: transitions and glides are instant.
	reduced bool
	// The toasts painted, for their timeouts.
	toasts []*node
	// ghost: painting content that has left (a Crossfade's last frame):
	// draw only, report nothing.
	ghost bool

	rootIn   inherited // what the window's root inherits: overlays start from it
	relayout bool      // styles changed this frame: overlays need new layouts
	anchors  []*node   // elements with popovers, as painted this frame

	wantFrame bool // a canvas asked to paint again next frame
	// focusVisible: the focus shows (FocusVisible); inactive: the window
	// isn't the active one (WindowInactive).
	focusVisible, inactive bool
	win                    *Window // nil in some tests
	// glass: the window's system blurs behind El.Glass elements, painted
	// into glassList (the window's own list, not a popup's).
	glass     bool
	glassList *render.List
	// popup: painting into a popup's own surface, where there's nothing
	// behind to blur (El.BackdropBlur).
	popup bool

	sheet   *compiledSheet // the window's style sheet, if any
	anc     []*node        // ancestors of the node being restyled, root first
	matched []*compiledRule
}

func (n *node) textStyle(c *frameCtx) text.Style {
	w := font.WeightNormal
	if n.style.Bold {
		w = font.WeightBold
	}
	return text.Style{Family: n.style.Font, Weight: w, Size: n.style.FontSize * c.scale}
}

// restyle computes effective styles top-down, sets animation targets,
// adopts widget values from the tree and shapes text.
func (n *node) restyle(c *frameCtx, in inherited) {
	var s Style
	if c.sheet != nil {
		c.matched = c.sheet.match(n, c.anc, c.matched)
	}
	if c.sheet != nil && len(c.matched) > 0 {
		s = n.cascade(c.matched)
	} else {
		s = n.el.style
		if n.hovered {
			for _, f := range n.el.hover {
				s.apply(f)
			}
		}
		if n.active {
			for _, f := range n.el.active {
				s.apply(f)
			}
		}
		if n.focused {
			for _, f := range n.el.focus {
				s.apply(f)
			}
		}
	}
	if n.focusIn {
		for _, f := range n.el.focusIn {
			s.apply(f)
		}
	}
	if n.focused && c.focusVisible {
		for _, f := range n.el.focusVis {
			s.apply(f)
		}
	}
	if c.inactive {
		for _, f := range n.el.inactive {
			s.apply(f)
		}
	}
	shown := in.shown || n.focused && c.focusVisible
	if shown {
		for _, f := range n.el.focusShown {
			s.apply(f)
		}
	}
	group := in.group
	if n.el.hoverGroup {
		group = n.hovered
	}
	if group {
		for _, f := range n.el.groupHover {
			s.apply(f)
		}
	}
	if s.Foreground.A == 0 {
		s.Foreground = in.fg
	}
	if s.Font == "" {
		s.Font = in.font
	}
	if s.FontSize == 0 {
		s.FontSize = in.size
	}
	s.Bold = s.Bold || in.bold
	if n.leaving {
		for _, f := range n.el.exit {
			f(&s)
		}
		s.Inert = true
	}
	if c.reduced {
		s.Transition, s.LayoutTransition = 0, 0
	}
	if f := n.el.foldShow; f != 0 && in.fold != 0 && f != in.fold {
		s.Hidden = true // a Details' part for the other state
	}
	n.style = s

	if n.fresh && len(n.el.enter) > 0 {
		// Start from the Enter style, then transition to the real one.
		e := s
		for _, f := range n.el.enter {
			f(&e)
		}
		n.bg.target(e.Background, 0, c.now)
		n.bgTo.target(e.bottom(), 0, c.now)
		n.border.target(e.BorderColor, 0, c.now)
		n.fg.target(e.Foreground, 0, c.now)
		n.opacity.target(e.Opacity, 0, c.now)
		n.shadows.target(e.Shadows, 0, c.now)
		n.bw.target(e.BorderWidth, 0, c.now)
		n.dim.target(e.Dim, 0, c.now)
		n.sat.target(e.Saturation, 0, c.now)
		n.bright.target(e.Brightness, 0, c.now)
		for i := range n.radius {
			n.radius[i].target(e.Radius[i], 0, c.now)
		}
		n.tx.target(e.TranslateX, 0, c.now)
		n.ty.target(e.TranslateY, 0, c.now)
		n.scale.target(e.Scale, 0, c.now)
		for i, d := range e.layoutDims() {
			n.lay[i].target(*d, 0, c.now)
		}
		n.gap.target(e.Gap, 0, c.now)
		n.grow.target(e.Grow, 0, c.now)
	}
	n.startEffects(c, n.fresh)
	if n.xf.old != nil && (c.effectsStrength() == 0 || c.reduced) {
		n.xf.old = nil // no crossfade
	}
	n.fresh = false
	n.bg.target(s.Background, s.Transition, c.now)
	n.bgTo.target(s.bottom(), s.Transition, c.now)
	n.shadows.target(s.Shadows, s.Transition, c.now)
	n.bw.target(s.BorderWidth, s.Transition, c.now)
	n.dim.target(s.Dim, s.Transition, c.now)
	n.sat.target(s.Saturation, s.Transition, c.now)
	n.bright.target(s.Brightness, s.Transition, c.now)
	for i := range n.radius {
		n.radius[i].target(s.Radius[i], s.Transition, c.now)
	}
	n.border.target(s.BorderColor, s.Transition, c.now)
	n.fg.target(s.Foreground, s.Transition, c.now)
	n.opacity.target(s.Opacity, s.Transition, c.now)
	n.tx.target(s.TranslateX, s.Transition, c.now)
	n.ty.target(s.TranslateY, s.Transition, c.now)
	n.scale.target(s.Scale, s.Transition, c.now)
	for i, d := range s.layoutDims() {
		n.lay[i].target(*d, s.LayoutTransition, c.now)
	}
	n.gap.target(s.Gap, s.LayoutTransition, c.now)
	n.grow.target(s.Grow, s.LayoutTransition, c.now)

	switch n.el.role {
	case roleSplit:
		if n.el.ratio != n.elRatio {
			n.ratio, n.elRatio = n.el.ratio, n.el.ratio
		}
	case roleScroll:
		show := float32(0)
		if n.hovered || n.barHeld {
			show = 1
		}
		n.barAlpha.target(show, 200*time.Millisecond, c.now)
	case roleInput:
		if n.edit == nil {
			n.edit = &textEdit{multiline: n.el.multiline, code: n.el.code != nil}
			n.edit.set(n.el.value)
			n.edit.elValue = n.el.value
			if n.el.atRest {
				n.edit.caret, n.edit.anchor = 0, 0
			}
			n.edit.undo = n.edit.undo[:0] // the initial value isn't an edit
		}
		n.edit.multiline = n.el.multiline
		n.edit.readOnly = n.el.readOnly
		n.edit.masked = n.el.masked
		st, ts := n.textStyle(c), c.text
		if co := n.el.code; co != nil {
			n.edit.code, n.edit.indent, n.edit.tabWidth = true, co.indent, co.tabWidth
			st.Tab = co.tabWidth
		} else {
			n.edit.code = false
		}
		if n.el.multiline && n.el.code == nil {
			st.Tab = 4 // (rather than a tab shown as a space)
		}
		n.edit.shape = func(s string) *text.Block { return ts.Shape(s, st) }
		n.edit.wrap = n.el.multiline && n.el.code == nil && n.el.style.Wrap
		n.edit.laid.use(n.el.typeset, ts, c.scale)
		n.edit.shapeWrap = func(s string, w float32) *text.Block { return ts.ShapeWrap(s, st, text.Wrap{MaxWidth: w}) }
		n.edit.limit = n.el.limit
		n.edit.adoptEdition(n.el.value, n.el.edition)
		if n.el.scrolledEd != n.edit.scrollEd {
			n.edit.scrollEd, n.edit.put = n.el.scrolledEd, true
		}
		if n.el.selectedEd != n.edit.selEd {
			n.selectAt(c.win)
		}
		if co := n.el.code; co != nil && co.goLine != n.edit.wentLine {
			n.edit.wentLine, n.edit.goLine, n.edit.markLine = co.goLine, co.goLine, co.goLine
		}
		n.block = n.edit.summary()
	}
	if n.el.kind == kindText {
		n.block = n.shapeText(c, text.Wrap{Leading: n.style.LineHeight})
	}
	kin := inherited{fg: s.Foreground, font: s.Font, size: s.FontSize, bold: s.Bold, group: group, shown: shown, fold: in.fold}
	if n.el.foldBox {
		if !n.foldInit {
			n.foldInit, n.foldOpen = true, n.el.foldStart
		}
		kin.fold = -1
		if n.foldOpen {
			kin.fold = 1
		}
	}
	c.anc = append(c.anc, n)
	for _, k := range n.kids {
		k.restyle(c, kin)
	}
	c.anc = c.anc[:len(c.anc)-1]
	if n.pop != nil {
		n.pop.restyle(c, c.rootIn)
	}
}

// animate advances transitions; it reports whether any are running.
// animate advances transitions; it reports whether any are running, and
// sets *relayout if a layout value changed.
func (n *node) animate(now time.Time, relayout *bool) bool {
	running := false
	if n.style.LayoutTransition > 0 || n.grow.cur != n.grow.to || n.gap.cur != n.gap.to {
		for i := range n.lay {
			if moved(&n.lay[i].a, now) {
				*relayout = true
			}
			running = running || n.lay[i].a.cur != n.lay[i].a.to
		}
		for _, a := range []*floatAnim{&n.gap, &n.grow} {
			if moved(a, now) {
				*relayout = true
			}
			running = running || a.cur != a.to
		}
	}
	running = n.bg.step(now) || running
	running = n.bgTo.step(now) || running
	running = n.border.step(now) || running
	running = n.fg.step(now) || running
	running = n.opacity.step(now) || running
	running = n.shadows.step(now) || running
	running = n.bw.step(now) || running
	running = n.dim.step(now) || running
	running = n.sat.step(now) || running
	running = n.bright.step(now) || running
	running = n.xf.running(now) || running
	for i := range n.radius {
		running = n.radius[i].step(now) || running
	}
	running = n.stepEffects(now) || running
	running = n.tx.step(now) || running
	running = n.ty.step(now) || running
	running = n.scale.step(now) || running
	running = n.rdx.step(now) || running
	running = n.rdy.step(now) || running
	running = n.fx.step(now) || running
	running = n.fy.step(now) || running
	if n.el.role == roleScroll {
		running = n.kinetic(now) || running
		running = n.springs(now) || running
		running = n.sx.step(now) || running
		running = n.sy.step(now) || running
		running = n.barAlpha.step(now) || running
	}
	var done []*node
	for _, k := range n.kids {
		r := k.animate(now, relayout)
		running = r || running
		if k.leaving && !r { // its exit ended
			done = append(done, k)
		}
	}
	if len(done) > 0 {
		n.kids = slices.DeleteFunc(n.kids, func(k *node) bool { return slices.Contains(done, k) })
	}
	if n.pop != nil {
		running = n.pop.animate(now, relayout) || running
	}
	return running
}

// glide starts the AnimateLayout children's glides from where they were
// to where the layout just put them; it reports whether any started.
func (n *node) glide(now time.Time, reduced bool) bool {
	started := false
	d := n.el.animateLayout
	for _, k := range n.kids {
		if k.leaving || k.ln == nil {
			continue
		}
		if d > 0 {
			x, y := k.ln.Layout.X, k.ln.Layout.Y
			if k.placed && !reduced && (x != k.px || y != k.py) {
				// From where it's shown now (its old place and any glide
				// under way) to the new place.
				k.fx.jump(k.px + k.fx.cur - x)
				k.fy.jump(k.py + k.fy.cur - y)
				k.fx.target(0, d, now)
				k.fy.target(0, d, now)
				started = true
			}
			k.px, k.py, k.placed = x, y, true
		} else {
			k.placed = false
		}
		started = k.glide(now, reduced) || started
	}
	return started
}

// -------------------------------------------------------------- layout --

func (n *node) buildLayout(c *frameCtx, inStack bool) *layout.Node {
	scale := c.scale
	st := &n.style
	if st.LayoutTransition > 0 { // lay out at the animated values
		cur := n.style
		for i, d := range cur.layoutDims() {
			*d = Dim{n.lay[i].kind, n.lay[i].a.cur}
		}
		cur.Gap, cur.Grow = n.gap.cur, n.grow.cur
		st = &cur
	}
	ln := &layout.Node{Style: st.layout(scale)}
	if inStack {
		ln.Style.Column, ln.Style.Row = layout.Placement{Start: 1}, layout.Placement{Start: 1}
		// As CSS's min-width/min-height: 0, so the stack's single 1fr
		// cell is the stack's size rather than growing to fit content.
		for i := range 2 {
			if ln.Style.MinSize[i].Kind == layout.DimAuto {
				ln.Style.MinSize[i] = layout.Length(0)
			}
		}
	}
	switch n.el.role {
	case roleStack:
		ln.Style.Display = layout.Grid
		ln.Style.Columns = []layout.Track{{Kind: layout.TrackFr, Value: 1}}
		ln.Style.Rows = []layout.Track{{Kind: layout.TrackFr, Value: 1}}
		if n.style.Hidden {
			ln.Style.Display = layout.None
		}
	case roleScroll:
		ln.Style.Overflow = [2]layout.Overflow{layout.Hidden, layout.Hidden}
		if n.el.scrollX {
			ln.Style.Overflow[0] = layout.Scroll
		}
		if n.el.scrollY {
			ln.Style.Overflow[1] = layout.Scroll
		}
		ln.Style.ScrolledMinContent = true
	}
	if b := n.block; b != nil {
		if n.el.role == roleInput {
			ln.Measure = func(known [2]float32, avail [2]layout.AvailableSpace) [2]float32 {
				return [2]float32{0, b.LineHeight} // sized by its style; the text scrolls inside
			}
		} else {
			ln.Measure = n.measureText(c)
		}
	}
	if n.el.image != nil {
		ln.Measure = n.measureImage(scale)
	}
	if n.el.web != nil {
		// A WebView's controls are laid out on their own, each at its
		// place in the page: they aren't part of the view's size.
		for _, k := range n.kids {
			if p := k.el.webPlace; p != nil {
				kl := k.buildLayout(c, false)
				kl.Style.Size = [2]layout.Dimension{layout.Length(p[2] * scale), layout.Length(p[3] * scale)}
				kl.Style.MinSize, kl.Style.MaxSize = [2]layout.Dimension{}, [2]layout.Dimension{}
				kl.Style.Margin = layout.Edges{}
				layout.Compute(kl, p[2]*scale, p[3]*scale)
				kl.Layout.X, kl.Layout.Y = p[0]*scale, p[1]*scale
			}
		}
		n.ln = ln
		return ln
	}
	ln.Children = make([]*layout.Node, 0, len(n.kids))
	for _, k := range n.kids {
		if k.leaving { // keeps the layout it last had
			continue
		}
		ln.Children = append(ln.Children, k.buildLayout(c, n.el.role == roleStack))
	}
	if n.el.role == roleScroll && !n.el.scrollX && len(ln.Children) == 1 {
		// Not scrolling sideways: the content is exactly as wide as the
		// view, so text wraps or ellipsizes to it.
		k := ln.Children[0]
		k.Style.AlignSelf = layout.AlignStretch
		k.Style.MinSize[0] = layout.Dimension{}
		k.Style.MaxSize[0] = layout.Percent(1)
	}
	if n.el.role == roleSplit && len(ln.Children) == 3 {
		ln.Children[0].Style.Grow = n.ratio
		ln.Children[2].Style.Grow = 1 - n.ratio
	}
	n.ln = ln
	return ln
}

// textWrap is how a text element lays out in a box width wide (physical
// pixels; +Inf for no limit).
func (n *node) textWrap(width float32) text.Wrap {
	s := &n.style
	w := text.Wrap{NoWrap: s.NoWrap, MaxLines: s.MaxLines, Ellipsis: s.Ellipsis, Leading: s.LineHeight}
	if !math.IsInf(float64(width), 1) {
		w.MaxWidth = max(width, 0.01)
	}
	return w
}

// measureText sizes a text element for layout. Wrapping text is as wide
// as its longest word at min-content, its longest line at max-content,
// and wraps to a definite width; Ellipsis text can shrink to nothing.
func (n *node) measureText(c *frameCtx) layout.MeasureFunc {
	ts, st, str := c.text, n.textStyle(c), n.el.text
	var runs []text.Run
	if n.el.rich != nil {
		runs = n.richRuns(c)
	}
	full := n.block // unwrapped
	return func(known [2]float32, avail [2]layout.AvailableSpace) [2]float32 {
		s := &n.style
		width := float32(math.Inf(1))
		minContent := false
		switch {
		case !math.IsNaN(float64(known[0])):
			width = known[0]
		case avail[0].IsDefinite():
			width = avail[0].Value()
		case avail[0].IsMinContent():
			minContent = true
		}
		if s.NoWrap && (!s.Ellipsis || math.IsInf(float64(width), 1) && !minContent) {
			return [2]float32{float32(math.Ceil(float64(full.Width))), full.Height}
		}
		if s.NoWrap { // Ellipsis
			w := float32(0)
			if !minContent {
				w = min(width, float32(math.Ceil(float64(full.Width))))
			}
			return [2]float32{w, full.LineHeight}
		}
		var b *text.Block
		switch {
		case minContent && runs != nil:
			b = ts.MinContentRich(str, runs)
		case minContent:
			b = ts.MinContent(str, st)
		case runs != nil:
			b = ts.ShapeRich(str, runs, n.textWrap(width))
		default:
			b = ts.ShapeWrap(str, st, n.textWrap(width))
		}
		w := float32(math.Ceil(float64(b.Width)))
		if !math.IsNaN(float64(known[0])) {
			w = known[0]
		}
		return [2]float32{w, b.Height}
	}
}

// --------------------------------------------------------------- paint --

func scaled(r [4]float32, s float32) render.Radii {
	return render.Radii{r[0] * s, r[1] * s, r[2] * s, r[3] * s}
}

func (n *node) paint(l *render.List, c *frameCtx, ox, oy, opacity float32) {
	k := n.scale.cur * n.effectScale(c)
	if k == 1 || k <= 0 {
		n.paintBox(l, c, ox, oy, opacity)
		return
	}
	m := l.Mark()
	n.paintBox(l, c, ox, oy, opacity)
	r := n.abs
	l.ScaleSince(m, r.X+r.W/2, r.Y+r.H/2, k)
}

func (n *node) paintBox(l *render.List, c *frameCtx, ox, oy, opacity float32) {
	lay := n.ln.Layout
	sc := c.scale
	r := render.Rect{X: ox + lay.X + n.tx.cur*sc + n.rdx.cur + n.fx.cur, Y: oy + lay.Y + n.ty.cur*sc + n.rdy.cur + n.fy.cur, W: lay.W, H: lay.H}
	n.abs, n.rdxP, n.rdyP = r, n.rdx.cur, n.rdy.cur
	if n.gone() {
		return
	}
	if m := n.el.toast; m != nil && m.root && !n.leaving && !c.ghost {
		c.toasts = append(c.toasts, n)
	}
	if n.el.table != nil && n.el.role == roleScroll && !c.ghost {
		n.checkTable(c)
	}
	if n.el.reportSize && n.el.id != "" && c.win != nil && !c.ghost {
		if size := [2]float32{lay.W / sc, lay.H / sc}; size != n.sized {
			n.sized = size
			c.win.emit(Sized{ID: n.el.id, W: size[0], H: size[1]})
		}
	}
	if n.style.Invisible {
		n.sizeTerms(c, r.X, r.Y)
		return
	}
	op := opacity * n.opacity.cur
	if op <= 0.001 || l.Clipped(render.Rect{X: r.X - 64, Y: r.Y - 64, W: r.W + 128, H: r.H + 128}) {
		return
	}
	if n.pop != nil {
		c.anchors = append(c.anchors, n)
	}
	// The backdrop blur reads what's behind the element, so it comes
	// before the element's own layer.
	if b := n.style.BackdropBlur; b > 0 {
		l.AddBackdrop(render.Backdrop{Rect: r, Radii: scaled(n.style.Radius, sc), Sigma: b * sc, Opacity: op})
	}
	s := &n.style
	radii := render.Radii{n.radius[0].cur * sc, n.radius[1].cur * sc, n.radius[2].cur * sc, n.radius[3].cur * sc}
	if !n.radius[0].init {
		radii = scaled(s.Radius, sc)
	}
	// Glass clears what's behind it, so it comes before the element's
	// layer too.
	n.paintGlass(l, c, r, radii)
	// A translucent element with children fades as a group: drawn into a
	// layer at full opacity, composited at op. (Like CSS, a group is the
	// limit of its members' backdrop blurs.)
	layer := -1
	var layerMark render.Mark
	colored := n.sat.init && (n.sat.cur != 1 || n.bright.cur != 1)
	if n.opacity.cur < 1 && len(n.kids) > 0 || colored {
		layer = l.BeginLayer(render.Rect{})
		layerMark = l.Mark()
		op = 1
	}
	n.paintEffects(l, c, r, op, fxUnder)
	for _, sh := range n.shadows.cur {
		if sh.Inset {
			continue // over the background, below
		}
		sp := sh.Spread * sc
		l.AddShadow(render.Shadow{
			Rect:    render.Rect{X: r.X + sh.X*sc - sp, Y: r.Y + sh.Y*sc - sp, W: r.W + 2*sp, H: r.H + 2*sp},
			Corners: render.Round(max(radii[0], radii[1]) + sp),
			Color:   sh.Color.r(),
			Sigma:   sh.Blur * sc / 2,
			Opacity: op,
			Box:     r, BoxCorners: render.Round(max(radii[0], radii[1])), // not under the box
		})
	}
	bw := s.BorderWidth * sc
	dbw := bw // as drawn: animated (layout keeps the real width)
	if n.bw.init {
		dbw = n.bw.cur * sc
	}
	if n.bg.cur.A > 0 || s.BgGradient || (dbw > 0 && n.border.cur.A > 0) || (s.Glass != GlassNone && s.GlassFallback.A > 0) {
		fill := n.bg.cur
		if s.Glass != GlassNone && s.GlassFallback.A > 0 && !(c.glass && l == c.glassList && !c.ghost) {
			fill = s.GlassFallback // (no glass: solid)
		}
		if c.popup && s.BackdropBlur > 0 && fill.A > 0 && c.win != nil && c.win.theme.spec().halo {
			fill.A = 1 // what's behind would show through sharp
		}
		if n.term != nil && n.el.termOpacitySet {
			fill.A = 0 // the terminal draws its default background itself, at its opacity (BgOpacity)
		}
		q := render.Quad{
			Rect: r, Radii: radii, Fill: fill.r(),
			Border: n.border.cur.r(), BorderWidth: dbw, Opacity: op, Fade: fadeOf(s.Fade),
		}
		if s.BorderStopN >= 2 {
			q.Border, q.Border2, q.Border3 = s.BorderStops[0].r(), s.BorderStops[1].r(), s.BorderStops[2].r()
			q.BorderStops, q.BorderAngle = s.BorderStopN, s.BorderAngle
		}
		if s.BgGradient || n.bgTo.cur != n.bg.cur { // (fading to or from one, too)
			q.Fill2, q.FillGrad = n.bgTo.cur.r(), true
		}
		l.AddQuad(q)
	}
	for _, sh := range n.shadows.cur {
		if !sh.Inset {
			continue
		}
		// The hole the shadow's cast around: the box moved and shrunk.
		sp, br := sh.Spread*sc, max(radii[0], radii[1])
		hole := render.Rect{X: r.X + sh.X*sc + sp, Y: r.Y + sh.Y*sc + sp, W: max(r.W-2*sp, 0), H: max(r.H-2*sp, 0)}
		if sh.Blur == 0 {
			// Sharp: no shade where the hole reaches the box's edge (an
			// underline's sides), as the drawn edge's half-pixel softening
			// would leave a faint line there.
			const out = 4
			if hole.X <= r.X {
				hole.X, hole.W = hole.X-out, hole.W+out
			}
			if hole.Y <= r.Y {
				hole.Y, hole.H = hole.Y-out, hole.H+out
			}
			if hole.X+hole.W >= r.X+r.W {
				hole.W += out
			}
			if hole.Y+hole.H >= r.Y+r.H {
				hole.H += out
			}
		}
		l.AddShadow(render.Shadow{
			Rect:    hole,
			Corners: render.Round(br - sp), Color: sh.Color.r(), Sigma: max(sh.Blur*sc/2, 0.5), Opacity: op,
			Inset: true, Box: r, BoxCorners: render.Round(br),
		})
	}
	n.paintEffects(l, c, r, op, fxOverBg)
	p := s.Padding
	content := render.Rect{
		X: r.X + (p.Left+s.BorderWidth)*sc, Y: r.Y + (p.Top+s.BorderWidth)*sc,
		W: r.W - (p.Left+p.Right+2*s.BorderWidth)*sc, H: r.H - (p.Top+p.Bottom+2*s.BorderWidth)*sc,
	}
	var webMark render.Mark
	switch {
	case n.el.image != nil:
		n.paintImage(l, content, radii, op)
	case n.el.icon != nil:
		// Rasterized at its physical size, on whole pixels: crisp at any
		// scale.
		size := int(math.Round(float64(min(content.W, content.H))))
		x := float32(math.Round(float64(content.X + (content.W-float32(size))/2)))
		y := float32(math.Round(float64(content.Y + (content.H-float32(size))/2)))
		ic := n.el.icon.ic
		c.text.DrawMask(l, n.el.icon, x, y, size, size, func() []byte { return icon.Rasterize(ic, size, size) },
			n.fg.cur.r(), op)
	case n.el.kind == kindText:
		b := n.block
		if s.Ellipsis || !s.NoWrap {
			// Lay out again in the width the layout settled on (half a pixel
			// spare for rounding).
			b = n.shapeText(c, n.textWrap(content.W+0.5))
		}
		if n.el.rich != nil {
			n.paintRich(l, c, b, content, op)
			break
		}
		if s.TextCenter {
			for i, line := range b.Lines {
				c.text.DrawLine(l, line, content.X+max(0, (content.W-line.Width)/2), content.Y+b.Lead+float32(i)*b.LineHeight, nil, n.fg.cur.r(), op)
			}
		} else {
			c.text.Draw(l, b, content.X, content.Y, n.fg.cur.r(), op)
		}
		if s.Underline {
			th := max(1, float32(math.Round(float64(c.scale))))
			for i, line := range b.Lines {
				base := float32(math.Round(float64(content.Y + b.Lead + float32(i)*b.LineHeight + line.Ascent)))
				off := max(th, float32(math.Round(float64(line.Descent*0.35))))
				l.AddQuad(render.Quad{Rect: render.Rect{X: content.X, Y: base + off, W: line.Width, H: th}, Fill: n.fg.cur.r(), Opacity: op})
			}
		}
	case n.el.role == roleDivider:
		// A hairline centered in the (wider) grab area, in the foreground
		// color so Hover and Active can light it up.
		line := render.Rect{X: r.X + float32(math.Floor(float64(r.W/2))), Y: r.Y, W: max(1, float32(math.Round(float64(sc)))), H: r.H}
		if r.H < r.W {
			line = render.Rect{X: r.X, Y: r.Y + float32(math.Floor(float64(r.H/2))), W: r.W, H: max(1, float32(math.Round(float64(sc))))}
		}
		l.AddQuad(render.Quad{Rect: line, Fill: n.fg.cur.r(), Opacity: op})
	case n.el.role == roleInput:
		n.paintInput(l, c, content, op)
		if n.el.canvas != nil {
			n.paintCanvas(l, c, content, render.Rect{X: r.X + bw, Y: r.Y + bw, W: r.W - 2*bw, H: r.H - 2*bw}, op)
		}
	case n.el.role == roleTerminal:
		n.paintTerminal(l, c, content, render.Rect{X: r.X + bw, Y: r.Y + bw, W: r.W - 2*bw, H: r.H - 2*bw}, op)
	case n.el.termPreview != nil:
		n.paintPreview(l, c, content, render.Rect{X: r.X + bw, Y: r.Y + bw, W: r.W - 2*bw, H: r.H - 2*bw}, op)
	case n.el.web != nil:
		webMark = l.Mark()
		n.paintWeb(l, c, content, render.Rect{X: r.X + bw, Y: r.Y + bw, W: r.W - 2*bw, H: r.H - 2*bw}, op)
	case n.el.canvas != nil:
		n.paintCanvas(l, c, content, render.Rect{X: r.X + bw, Y: r.Y + bw, W: r.W - 2*bw, H: r.H - 2*bw}, op)
	}

	clip := s.Clip || n.el.role == roleScroll
	if clip {
		mx, my := n.el.clipRoom[0]*sc-bw, n.el.clipRoom[1]*sc-bw
		l.PushClip(render.Clip{
			Rect:   render.Rect{X: r.X - mx, Y: r.Y - my, W: r.W + 2*mx, H: r.H + 2*my},
			Radius: max(0, max(radii[0], radii[1])-bw),
		})
	}
	kx, ky := r.X, r.Y
	if wc, ok := n.el.web.(WebControls); ok && len(n.kids) > 0 {
		ox, oy := wc.ControlsOffset()
		// (Not rounded: the page's own boxes aren't, and a control has to
		// land where its box does.)
		kx -= ox * sc
		ky -= oy * sc
	}
	if n.el.role == roleScroll {
		n.measureScroll(r, sc)
		kx, ky = r.X-float32(math.Round(float64(n.sx.cur+n.ox.off))), r.Y-float32(math.Round(float64(n.sy.cur+n.oy.off)))
	}
	kidsLayer, kidsMark, kidsOp := n.xf.begin(l, c, r, kx, ky, op)
	var lifted *node
	var slotted map[*node]bool
	if n.el.web != nil && kidsLayer < 0 && op > 0.99 {
		slotted = n.fillWebSlots(l, c, webMark, kx, ky, op)
	}
	for _, k := range n.kids {
		if slotted[k] {
			continue
		}
		if k.lifted {
			lifted = k // over its siblings
			continue
		}
		k.paint(l, c, kx, ky, op)
	}
	if lifted != nil {
		lifted.paint(l, c, kx, ky, op)
	}
	if kidsLayer >= 0 {
		l.Layers[kidsLayer].Rect = l.Bounds(kidsMark)
		l.EndLayer(kidsLayer, kidsOp)
	}
	if n.el.role == roleScroll {
		n.paintEdgeFades(l, c, r, op)
		n.paintBand(l, c, r, op)
		n.paintScrollbar(l, c, r, op)
	}
	if d := n.dim.cur; d > 0 {
		dc := s.DimColor
		if dc.A == 0 {
			dc = Hex("#000000")
		}
		l.AddQuad(render.Quad{Rect: r, Radii: radii, Fill: dc.WithAlpha(dc.A * min(d, 1)).r(), Opacity: op})
	}
	if clip {
		l.PopClip()
	}
	n.paintEffects(l, c, r, op, fxOver)
	if layer >= 0 {
		l.Layers[layer].Rect = l.Bounds(layerMark)
		if colored {
			l.Layers[layer].Saturation, l.Layers[layer].Brightness = max(0, n.sat.cur), max(0, n.bright.cur)
		}
		l.EndLayer(layer, opacity*n.opacity.cur)
	}
}

// measureScroll finds the content's extent and clamps the offsets.
func (n *node) measureScroll(r render.Rect, sc float32) {
	s := &n.style
	var w, h float32
	for _, k := range n.kids {
		if k.gone() {
			continue
		}
		kl := k.ln.Layout
		w = max(w, kl.X+kl.W+k.style.Margin.Right*sc)
		h = max(h, kl.Y+kl.H+k.style.Margin.Bottom*sc)
	}
	oldEnd := max(0, n.contentH-n.viewH)
	atEnd := n.sy.to >= oldEnd-1
	n.contentW = w + (s.Padding.Right+s.BorderWidth)*sc
	n.contentH = h + (s.Padding.Bottom+s.BorderWidth)*sc
	n.viewW, n.viewH = r.W, r.H
	if n.el.followEnd && n.el.scrollY && atEnd {
		if end := max(0, n.contentH-n.viewH); end != n.sy.to {
			n.sy.jump(end)
		}
	}
	// An axis that doesn't scroll clips whatever overflows it.
	if !n.el.scrollX {
		n.contentW = n.viewW
	}
	if !n.el.scrollY {
		n.contentH = n.viewH
	}
	if k := n.el.scrollKey; k != "" && k != n.scrolledTo && n.el.scrollY && n.viewH > 0 {
		n.scrolledTo = k
		n.sy.jump(max(0, min(n.el.scrollStart*sc, n.contentH-n.viewH)))
	}
	clampAnim(&n.sx, max(0, n.contentW-n.viewW))
	clampAnim(&n.sy, max(0, n.contentH-n.viewH))
}

func clampAnim(a *floatAnim, hi float32) {
	if a.to > hi || a.to < 0 || a.cur > hi || a.cur < 0 {
		a.jump(max(0, min(a.to, hi)))
	}
}

const (
	scrollbarWidth = 6
	scrollbarInset = 2
	thumbMin       = 24
)

// paintEdgeFades draws a Scroll's EdgeFades over its content.
func (n *node) paintEdgeFades(l *render.List, c *frameCtx, r render.Rect, op float32) {
	px := n.el.fadePx * c.scale
	if px <= 0 {
		return
	}
	col := n.el.fadeColor.r()
	edge := func(hidden float32, rect render.Rect, f render.Fade) {
		if a := min(1, hidden/px); a > 0.01 {
			l.AddQuad(render.Quad{Rect: rect, Fill: col, Opacity: op * a, Fade: f})
		}
	}
	// Each reaches a pixel past its edge (the clip trims it), so content
	// can't show through the antialiased rim.
	w, h, e := min(px, r.W/2), min(px, r.H/2), c.scale
	edge(n.sx.cur, render.Rect{X: r.X - e, Y: r.Y, W: w + e, H: r.H}, render.FadeRight)
	edge(n.contentW-n.viewW-n.sx.cur, render.Rect{X: r.X + r.W - w, Y: r.Y, W: w + e, H: r.H}, render.FadeLeft)
	edge(n.sy.cur, render.Rect{X: r.X, Y: r.Y - e, W: r.W, H: h + e}, render.FadeDown)
	edge(n.contentH-n.viewH-n.sy.cur, render.Rect{X: r.X, Y: r.Y + r.H - h, W: r.W, H: h + e}, render.FadeUp)
}

func (n *node) paintScrollbar(l *render.List, c *frameCtx, r render.Rect, op float32) {
	n.thumb, n.thumbX = render.Rect{}, render.Rect{}
	sc := c.scale
	vert, horiz := n.contentH > n.viewH+0.5, n.contentW > n.viewW+0.5
	trackV, trackH := n.tracks(sc)
	if vert {
		track := trackV
		length := max(thumbMin*sc, track*n.viewH/n.contentH)
		pos := (n.sy.cur / (n.contentH - n.viewH)) * (track - length)
		length, pos = squash(length, pos, track, n.oy.off, n.viewH, sc)
		n.thumb = render.Rect{
			X: r.X + r.W - (scrollbarWidth+scrollbarInset)*sc, Y: r.Y + scrollbarInset*sc + pos,
			W: scrollbarWidth * sc, H: length,
		}
	}
	if horiz {
		track := trackH
		length := max(thumbMin*sc, track*n.viewW/n.contentW)
		pos := (n.sx.cur / (n.contentW - n.viewW)) * (track - length)
		length, pos = squash(length, pos, track, n.ox.off, n.viewW, sc)
		n.thumbX = render.Rect{
			X: r.X + scrollbarInset*sc + pos, Y: r.Y + r.H - (scrollbarWidth+scrollbarInset)*sc,
			W: length, H: scrollbarWidth * sc,
		}
	}
	a := n.barAlpha.cur
	if a <= 0.001 {
		return
	}
	col := c.theme.TextDim.WithAlpha(0.45)
	if n.barHeld {
		col = c.theme.TextDim.WithAlpha(0.75)
	}
	if c.theme.spec().mac { // macOS's overlay scroller: black on light, white on dark
		col = black.WithAlpha(0.4)
		if !c.theme.IsLight() {
			col = white.WithAlpha(0.42)
		}
		if n.barHeld {
			col = col.WithAlpha(col.A + 0.2)
		}
	}
	rad := 3 * sc // a capsule
	for _, t := range []render.Rect{n.thumb, n.thumbX} {
		if t.Empty() {
			continue
		}
		l.AddQuad(render.Quad{
			Rect: t, Radii: render.Radii{rad, rad, rad, rad},
			Fill: col.r(), Opacity: op * a,
		})
	}
}

// tracks are the lengths the vertical and horizontal thumbs move along.
// With both bars, each track stops short of the corner the other uses.
func (n *node) tracks(sc float32) (float32, float32) {
	corner := float32(0)
	if n.contentH > n.viewH+0.5 && n.contentW > n.viewW+0.5 {
		corner = (scrollbarWidth + scrollbarInset) * sc
	}
	return n.viewH - 2*scrollbarInset*sc - corner, n.viewW - 2*scrollbarInset*sc - corner
}

const (
	kineticTau    = 0.325 // seconds for the velocity to fall to 1/e
	kineticTauMac = 0.5   // macOS's (0.998 a millisecond)
	kineticMin    = 20    // logical pixels per second: below this, stop
)

// fling starts kinetic scrolling at (vx, vy) physical pixels per second.
func (n *node) fling(vx, vy float32, now time.Time) {
	n.kvx, n.kvy, n.klast = vx, vy, now
	n.sx.jump(n.sx.to)
	n.sy.jump(n.sy.to)
}

func (n *node) stopKinetic() { n.kvx, n.kvy = 0, 0 }

// kinetic advances kinetic scrolling: the velocity decays exponentially
// (the distance is integrated exactly, so it doesn't depend on the frame
// rate) and stops at the ends. It reports whether it's still moving.
func (n *node) kinetic(now time.Time) bool {
	if n.kvx == 0 && n.kvy == 0 {
		return false
	}
	dt := float32(now.Sub(n.klast).Seconds())
	n.klast = now
	if dt <= 0 {
		return true
	}
	tau := float32(kineticTau)
	if elasticScroll { // macOS's longer glide
		tau = kineticTauMac
	}
	decay := float32(math.Exp(float64(-dt / tau)))
	for _, ax := range []struct {
		a         *floatAnim
		v         *float32
		span, dim float32
		s         *stretch
	}{{&n.sx, &n.kvx, n.contentW - n.viewW, n.viewW, &n.ox}, {&n.sy, &n.kvy, n.contentH - n.viewH, n.viewH, &n.oy}} {
		if *ax.v == 0 {
			continue
		}
		to := ax.a.cur + *ax.v*tau*(1-decay)
		if to <= 0 || to >= ax.span {
			if elasticScroll && ax.span > 0 { // it reaches the end at its speed then
				ax.s.bounce(*ax.v*decay, ax.dim)
				n.slast = now
			}
			to, *ax.v = max(0, min(to, ax.span)), 0
		}
		ax.a.jump(to)
		*ax.v *= decay
		if math.Abs(float64(*ax.v)) < kineticMin {
			*ax.v = 0
		}
	}
	return n.kvx != 0 || n.kvy != 0
}

// scrollBy moves the offsets by (dx, dy) physical pixels; with smooth,
// larger (wheel-sized) steps are animated. It reports whether anything
// moved.
func (n *node) scrollBy(dx, dy float32, sc float32, smooth bool, now time.Time) bool {
	moved := false
	for _, ax := range []struct {
		a       *floatAnim
		d, span float32
	}{{&n.sx, dx, n.contentW - n.viewW}, {&n.sy, dy, n.contentH - n.viewH}} {
		if ax.d == 0 || ax.span <= 0 {
			continue
		}
		to := max(0, min(ax.a.to+ax.d, ax.span))
		if to == ax.a.to {
			continue
		}
		moved = true
		if smooth && math.Abs(float64(ax.d)) >= 10*float64(sc) {
			ax.a.target(to, 90*time.Millisecond, now)
		} else {
			ax.a.jump(to) // touchpads send many small steps: follow them directly
		}
	}
	return moved
}

func (n *node) canScroll(dx, dy float32) bool {
	return (dy < 0 && n.sy.to > 0) || (dy > 0 && n.sy.to < n.contentH-n.viewH) ||
		(dx < 0 && n.sx.to > 0) || (dx > 0 && n.sx.to < n.contentW-n.viewW)
}

func (n *node) paintInput(l *render.List, c *frameCtx, content render.Rect, op float32) {
	e := n.edit
	if e.code {
		n.paintCode(l, c, content, op)
		return
	}
	if e.wrap {
		e.wrapW = max(1, content.W-2*c.scale) // (room for the caret at a row's end)
	}
	e.syntax = n.el.syntax
	if e.masked {
		e.syntax = nil
	}
	b := e.summary()
	n.block = b
	sc, lh := c.scale, b.LineHeight
	caretLine, caretX, _ := e.caretPos()
	resting := n.el.atRest && !n.focused
	moved := e.caret != e.seenCaret || e.version != e.seenVersion
	now := [4]int{e.caret, e.version, 0, e.anchor}
	if n.focused {
		now[2] = 1
	}
	if e.put {
		e.scrollX, e.scrollY = n.el.scrolledTo[0]*sc, n.el.scrolledTo[1]*sc
		e.held, e.heldAt, e.seenCaret, e.seenVersion, moved = true, now, e.caret, e.version, false
	}
	if e.still {
		e.held, e.heldAt, e.seenCaret, e.seenVersion, moved, e.still = true, now, e.caret, e.version, false, false
	}
	// (getting the focus doesn't move it: who gave it says what's shown)
	e.held = e.held && (now == e.heldAt || now == [4]int{e.heldAt[0], e.heldAt[1], 1, e.heldAt[3]})
	switch {
	case e.held: // (where the app scrolled it)
	case resting && !(e.typeset() && e.multiline):
		e.scrollX = 0
	case e.typeset() && e.multiline && (resting || !moved): // (where the wheel put it)
	default: // Keep the caret in view.
		if caretX-e.scrollX > content.W-2*sc {
			e.scrollX = caretX - content.W + 2*sc
		}
		if caretX-e.scrollX < 0 {
			e.scrollX = caretX
		}
	}
	room := 2 * sc // (for the caret at its end)
	if e.typeset() && b.Width <= content.W {
		room = 0
	}
	e.scrollX = max(e.left(), min(e.scrollX, max(0, b.Width-content.W+room)))
	n.textX = content.X - e.scrollX
	var ty float32
	if e.multiline {
		e.viewH, e.viewW = content.H, content.W
		// Follow the caret when it moved or the text changed; otherwise
		// leave the view where the wheel put it.
		if !resting && moved {
			e.seenCaret, e.seenVersion = e.caret, e.version
			cy, lh := e.rowTop(caretLine), e.rowH(caretLine)
			if cy+lh-e.scrollY > content.H {
				e.scrollY = cy + lh - content.H
			}
			if cy < e.scrollY {
				e.scrollY = cy
			}
		}
		e.scrollY = max(0, min(e.scrollY, max(0, b.Height-content.H)))
		ty = content.Y - e.scrollY
	} else {
		ty = content.Y + (content.H-lh)/2
	}
	n.textY = ty
	if c.win != nil {
		c.win.webInputAt(n, [2]float32{e.scrollX / sc, e.scrollY / sc})
	}

	// The lines in view.
	first, last := 0, 0
	if e.multiline {
		first = max(0, min(e.rowAt(content.Y-ty), e.lineCount()-1))
		last = max(first, min(e.lineCount()-1, e.rowAt(content.Y+content.H-ty)))
	}
	clip := render.Rect{X: content.X - 1, Y: r0(content.Y), W: content.W + 2, H: content.H}
	if e.typeset() {
		b := n.el.typeset.Bleed
		for i := range b {
			b[i] = r0(b[i]*sc + 0.5)
		}
		clip.X, clip.W = clip.X-max(0, b[3]-1), clip.W+max(0, b[3]-1)+max(0, b[1]-1)
		clip.Y, clip.H = clip.Y-b[0], clip.H+b[0]+b[2]
		if e.multiline {
			first = max(0, min(first, e.rowAt(clip.Y-ty)))
			last = max(last, min(e.lineCount()-1, e.rowAt(clip.Y+clip.H-ty)))
		}
	}
	l.PushClip(render.Clip{Rect: clip})
	selFill := c.theme.Accent.WithAlpha(0.35)
	if n.el.selBg != nil {
		selFill = *n.el.selBg
	}
	if n.focused && e.hasSelection() {
		a, z := e.selection()
		start := e.lineStartOf(first)
		for k := first; k <= last; k++ {
			line := e.line(k)
			end := start + line.Runes
			if a <= end && z >= start {
				// In mixed-direction text a range can be several pieces.
				spans := line.Spans(max(a, start)-start, min(z, end)-start)
				if z > end { // the selection runs past this line's newline
					x := line.CaretX(line.Runes)
					spans = append(spans, [2]float32{x, x + e.rowH(k)/3})
				}
				for _, sp := range spans {
					q := render.Quad{
						Rect:    render.Rect{X: n.textX + sp[0], Y: ty + e.rowTop(k), W: sp[1] - sp[0], H: e.rowH(k)},
						Fill:    selFill.r(),
						Opacity: op,
					}
					if n.el.selBg == nil {
						q.Radii = render.Radii{2 * sc, 2 * sc, 2 * sc, 2 * sc}
					}
					l.AddQuad(q)
				}
			}
			start = e.lineStartOf(k + 1)
		}
	}
	short := text.Wrap{MaxWidth: content.W, NoWrap: true, Ellipsis: true}
	block := e.typeset() && n.el.typeset.Caret == "block"
	if block {
		n.paintCaret(l, c, content, ty, op) // (under the text)
	}
	if len(e.text) == 0 && n.el.placeholder != "" && e.typeset() && len(e.preedit) == 0 {
		n.drawLaid(l, c, n.el.typeset.Placeholder, n.el.placeholder, ty, n.el.typeset.PlaceholderColor, op)
	} else if resting && e.typeset() && n.el.typeset.Rest != nil && !e.multiline && b.Width > content.W {
		n.drawLaid(l, c, n.el.typeset.Rest, e.dispLine(0), ty, n.fg.cur, op)
	} else if len(e.text) == 0 && n.el.placeholder != "" {
		ph := c.text.Shape(n.el.placeholder, n.textStyle(c))
		if n.el.restDots && !e.multiline && ph.Width > content.W {
			ph = c.text.ShapeWrap(n.el.placeholder, n.textStyle(c), short)
		}
		c.text.Draw(l, ph, content.X, ty, c.theme.TextDim.r(), op)
	} else if resting && n.el.restDots && !e.multiline && !e.masked && b.Width > content.W {
		c.text.Draw(l, c.text.ShapeWrap(string(e.text), n.textStyle(c), short), content.X, ty, n.fg.cur.r(), op)
	} else {
		n.drawProse(l, c, first, last, ty, op)
	}
	if line, x0, x1, ok := e.preeditSpan(); ok && n.focused {
		// The composition is underlined, as input methods expect.
		th := max(1, float32(math.Round(float64(sc))))
		l.AddQuad(render.Quad{
			Rect:    render.Rect{X: n.textX + x0, Y: r0(ty + e.rowTop(line+1) - 2*th), W: x1 - x0, H: th},
			Fill:    n.fg.cur.r(),
			Opacity: op,
		})
	}
	if !block {
		n.paintCaret(l, c, content, ty, op)
	}
	l.PopClip()
}

// paintCaret draws a text field's caret, its text's top at ty.
func (n *node) paintCaret(l *render.List, c *frameCtx, content render.Rect, ty, op float32) {
	e, sc := n.edit, c.scale
	line, cx, shown := e.caretPos()
	if !n.focused || !shown || !c.caretOn && !(e.typeset() && n.el.typeset.Steady) {
		return
	}
	col := c.theme.Accent
	if n.el.caretCol != nil {
		col = *n.el.caretCol
	}
	w := max(1, float32(math.Round(float64(1.5*sc))))
	r := render.Rect{X: float32(math.Round(float64(n.textX + cx))), Y: ty + e.rowTop(line), W: w, H: e.rowH(line)}
	if e.typeset() { // (as tall as its font, and in sight at either end)
		row := e.typesetRows()[line]
		r.X = max(r0(content.X), min(r.X, r0(content.X+content.W-w)+1))
		r.Y, r.H = r0(r.Y+row.CaretTop), row.CaretHeight
		if t := n.el.typeset; t.Caret == "block" || t.Caret == "underscore" {
			to := cx + t.CaretEnd*sc
			_, start := e.lineOf(e.caret)
			if len(e.preedit) == 0 && e.caret < e.lineEnd(start) {
				col := e.caret - start
				to = cx
				for _, s := range row.Line.Spans(col, e.nextBoundary(e.caret)-start) {
					cx, to = min(cx, s[0]), max(to, s[1])
				}
			}
			r.X, r.W = n.textX+cx, to-cx
			if t.Caret == "underscore" {
				h := max(1, r0(sc))
				r.Y, r.H = r.Y+r.H-h, h
			}
		}
	}
	l.AddQuad(render.Quad{Rect: r, Fill: col.r(), Opacity: op})
}

// inputIndex is the caret position in an input nearest the point (px, py).
func (n *node) inputIndex(px, py float32) int {
	line := 0
	if n.edit.multiline && n.block != nil && n.block.LineHeight > 0 {
		line = n.edit.rowAt(py - n.textY)
	}
	return n.edit.at(line, px-n.textX)
}

func r0(v float32) float32 { return float32(math.Floor(float64(v))) }

// ----------------------------------------------------------- hit test --

func (n *node) contains(x, y float32) bool {
	a := n.abs
	return x >= a.X && y >= a.Y && x < a.X+a.W && y < a.Y+a.H
}

// gone is whether the node is out of sight: hidden, or collapsed for
// want of room (El.Collapse).
func (n *node) gone() bool { return n.style.Hidden || n.collapsed() }

// collapsed is whether the last layout left the node out for want of
// room.
func (n *node) collapsed() bool { return n.ln != nil && n.ln.Layout.Collapsed }

// hitPath is the chain of nodes from n down to the topmost one under
// (x, y), in physical pixels.
func (n *node) hitPath(x, y float32, path []*node) []*node {
	if n.gone() || n.style.Inert || n.leaving || !n.contains(x, y) || n.webHidden(x, y) {
		return path
	}
	path = append(path, n)
	for i := len(n.kids) - 1; i >= 0; i-- {
		k := n.kids[i]
		p := k.hitPath(x, y, path)
		if len(p) <= len(path) {
			continue
		}
		// A Stack's layer that's only a container, with nothing of its own
		// under the pointer, lets it through to the layers below: a group of
		// closed dialogs over an app mustn't take its clicks.
		if n.el.role == roleStack && len(p) == len(path)+1 && k.passThrough() {
			continue
		}
		return p
	}
	return path
}

// passThrough is a node that's only a container: nothing drawn, nothing
// to click or point at.
func (n *node) passThrough() bool {
	e, s := n.el, &n.style
	return e.id == "" && !e.focusable && !e.block && !e.draggable && e.role == roleStack &&
		s.Background.A == 0 && (s.BorderWidth == 0 || s.BorderColor.A == 0) && len(s.Shadows) == 0 && len(n.el.effects) == 0 && !s.CursorOn
}

// fadeOf maps Style.Fade (a Side plus one) to a linear quad fade.
func fadeOf(f uint8) render.Fade {
	switch f {
	case uint8(SideBelow) + 1:
		return render.FadeDown + render.FadeLinear
	case uint8(SideAbove) + 1:
		return render.FadeUp + render.FadeLinear
	case uint8(SideRight) + 1:
		return render.FadeRight + render.FadeLinear
	case uint8(SideLeft) + 1:
		return render.FadeLeft + render.FadeLinear
	}
	return render.FadeNone
}
