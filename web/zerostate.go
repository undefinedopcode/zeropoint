package web

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Interactive state: what the pointer is over (:hover), pressing
// (:active), and what has the focus (:focus, :focus-visible). Changes
// restyle only the elements the page's rules can reach, and when only
// paint changes, the laid-out page takes the new styles as it is.

// setState sets or clears s on n, marking what it reaches to restyle.
func (z *Zero) setState(n *dom.Node, s dom.State, on bool) {
	if z.cur == nil || n == nil {
		return
	}
	z.cur.styler.SetState(n, s, on)
}

// setChain sets s on n and its ancestors, clearing it from those of old
// that aren't among them. (What's in a select's picker is over the page:
// its chain ends there.)
func (z *Zero) setChain(old, n *dom.Node, s dom.State) {
	in := map[*dom.Node]bool{}
	for x := n; x != nil && x.Type == dom.ElementNode && !dom.IsPicker(x); x = dom.FlatParentElement(x) {
		if !dom.IsInner(x) {
			in[x] = true
		}
	}
	for x := old; x != nil && x.Type == dom.ElementNode; x = dom.FlatParentElement(x) {
		if !in[x] && !dom.IsInner(x) {
			z.setState(x, s, false)
		}
	}
	for x := range in {
		z.setState(x, s, true)
	}
}

// setActive has what the pointer's on pressed (:active).
func (z *Zero) setActive() {
	z.setChain(z.activeHit, z.hoverHit, dom.Active)
	z.activeEl, z.activeHit = z.hoverEl, z.hoverHit
	if z.activePart = z.pressable(z.hoverPart); z.activePart != nil {
		z.setState(z.activePart, dom.Active, true)
	}
}

// element is the element a hit node is (or is in), in the flat tree: a
// slotted text's is its slot, in the shadow tree (as a pointer event's
// target is, and :hover's chain); FlatParentElement goes on up, through
// slots to their hosts.
func element(n *dom.Node) *dom.Node {
	for n != nil && n.Type != dom.ElementNode {
		if p := dom.FlatParent(n); p != nil {
			n = p
		} else {
			n = n.Parent
		}
	}
	return n
}

// pointElement is the element a page's told is at a point where n was hit:
// text's is the one it's a child of, its host if that's a shadow tree, not
// the slot it's shown in.
func pointElement(n *dom.Node) *dom.Node {
	if n != nil && n.Type == dom.TextNode && n.Parent != nil {
		if n = n.Parent; n.IsShadowRoot() {
			n = n.Host()
		}
	}
	return element(n)
}

// pointElements are the elements a page's told are at a point where all
// were hit, as cur sees them (nil: the document): text's is that whose box
// it's in, but a slot's own.
func pointElements(all []*dom.Node, cur *dom.Node) []*dom.Node {
	var out []*dom.Node
	for _, h := range all {
		x := element(h)
		if h.Type == dom.TextNode && !h.Parent.Is(atom.Slot) {
			for x != nil && x.Is(atom.Slot) && (style.Of(x) == nil || style.Of(x).Display.Kind == style.DisplayContents) {
				x = dom.FlatParentElement(x)
			}
		}
		if x != nil {
			if x = retarget(x, cur); len(out) == 0 || out[len(out)-1] != x { // (again, for a pseudo-element apart from it)
				out = append(out, x)
			}
		}
	}
	return out
}

// pointArgs is the point method what of an iface was called with.
func (e *scriptEnv) pointArgs(c js.Call, what, iface string) (x, y float32) {
	said := "Failed to execute '" + what + "' on '" + iface + "': "
	if len(c.Args) < 2 {
		panic(e.vm.TypeError(fmt.Sprintf("%s2 arguments required, but only %d present.", said, len(c.Args))))
	}
	fx, fy := c.Arg(0).ToNumber(), c.Arg(1).ToNumber()
	if fx-fx != 0 || fy-fy != 0 {
		panic(e.vm.TypeError(said + "The provided double value is non-finite."))
	}
	return float32(fx), float32(fy)
}

// pointSeen says whether there's a page and (x, y) is in the view of it:
// nothing's said to be past its edges.
func (z *Zero) pointSeen(x, y float32) bool {
	return z.page != nil && x >= 0 && y >= 0 && x <= z.page.W && y <= z.page.H
}

// commonElement is the nearest element both a and b are in, or nil.
func commonElement(a, b *dom.Node) *dom.Node {
	if a == nil || b == nil || !a.Connected() || !b.Connected() {
		return nil
	}
	in := map[*dom.Node]bool{}
	for ; a != nil; a = dom.FlatParentElement(a) {
		in[a] = true
	}
	for ; b != nil; b = dom.FlatParentElement(b) {
		if in[b] {
			return b
		}
	}
	return nil
}

// hoverOn is hoverAt for the pointer being over frame element n, whose own
// page has the cursor.
func (z *Zero) hoverOn(n *dom.Node) {
	z.keepHits(false)
	if z.hoverPart != nil {
		z.setPartHover(z.hoverPart, false)
		z.hoverPart = nil
		z.restyled()
	}
	if n != z.hoverHit {
		z.setChain(z.hoverHit, n, dom.Hover)
		z.hoverHit, z.hoverEl = n, n
		z.wakeForWork()
	}
	z.hovered(n, 0)
	z.curAt = curAt{}
}

// hoverAt moves :hover to what's at (x, y), and the cursor with it.
func (z *Zero) hoverAt(x, y float32, leave bool) {
	var n *dom.Node
	var b *layout.Box
	if !leave && z.page != nil && z.cur != nil {
		n, b = z.hitAt(x, y)
		n = element(n)
	}
	if n == nil && !leave && (z.held != 0 || z.edging) && z.cur != nil {
		n = z.cur.dom.DocumentElement() // (dragged out of the view)
	}
	if had := z.capturing(); had != nil {
		n = had // (wherever it is)
	}
	z.hoverFor, z.hoverGone = n, nil
	if n != nil && dom.IsPicker(n) {
		z.hoverFor = n.Pseudo.Of
	}
	z.keepHits(false) // (scripts may run now)
	part := layout.PartAt(b)
	if part != z.hoverPart {
		z.setPartHover(z.hoverPart, false)
		z.setPartHover(part, true)
		z.hoverPart = part
		z.restyled()
	}
	if n != z.hoverHit {
		z.setChain(z.hoverHit, n, dom.Hover)
		z.hoverHit = n
		if n != nil && dom.IsPicker(n) {
			n = n.Pseudo.Of // (whose events they are)
		}
		z.hoverEl = n
		// (restyled where a :hover rule reaches, which says so)
		z.wakeForWork()
	}
	z.hovered(z.hoverEl, 0)
	z.curAt = curAt{on: !leave, n: n, b: b, x: x, y: y}
	z.setCursor()
}

// restyled asks for a frame after a state change.
func (z *Zero) restyled() {
	z.mu.Lock()
	wake := z.wake
	z.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// focusable says whether n takes the focus, and its tabindex (whether
// Tab reaches it: an index below 0 doesn't).
func focusable(n *dom.Node) (ok bool, index int) {
	if n == nil || n.Type != dom.ElementNode || dom.Inert(n) {
		return false, 0
	}
	if n.Namespace == "svg" {
		// (nor is what's never drawn)
		for p := n; p != nil && p.Namespace == "svg"; p = p.Parent {
			if !svgRendered(p.Tag) {
				return false, 0
			}
			if c := style.Of(p); c != nil && c.Display.Kind == style.DisplayNone {
				return false, 0
			}
		}
	}
	if n.HasAttr("tabindex") {
		v := n.Attr("tabindex")
		if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return !dom.Disabled(n), i
		}
	}
	if n.IsSVG("a") {
		return n.IsLink(), 0
	}
	if n.IsSVG("svg") && n.Parent != nil && n.Parent.Type == dom.DocumentNode {
		return true, -1 // (an SVG document's root)
	}
	switch n.Atom {
	case atom.Option:
		return !dom.OptionDisabled(n) && dom.PickerIn(n) != nil, -1
	case atom.A, atom.Area:
		return n.HasAttr("href"), 0
	case atom.Input:
		if strings.EqualFold(n.Attr("type"), "hidden") {
			return false, 0
		}
		return !dom.Disabled(n), 0
	case atom.Select, atom.Textarea, atom.Button:
		if p := n.Parent; n.Is(atom.Button) && p != nil && p.Is(atom.Select) && dom.SelectButton(p) == n {
			return false, 0 // (its select's face)
		}
		return !dom.Disabled(n), 0
	case atom.Audio, atom.Video:
		if n.HasAttr("controls") {
			return true, 0
		}
	case atom.Summary:
		if summaryDetails(n) != nil {
			return true, 0
		}
	}
	if n.EditContext != nil || n.HasAttr("contenteditable") && !strings.EqualFold(n.Attr("contenteditable"), "false") {
		return true, 0
	}
	if n.Is(atom.Dialog) {
		return n.HasAttr("open") || n.State&dom.PopoverOpen != 0, -1
	}
	return false, 0
}

// focusIn is the focusable element n is (or is in), or nil.
func focusIn(n *dom.Node) *dom.Node {
	for x := element(n); x != nil && x.Type == dom.ElementNode && !dom.IsPicker(x); x = dom.FlatParentElement(x) {
		if ok, _ := focusable(x); ok {
			return x
		}
	}
	return nil
}

// setFocus moves the focus to n (nil: none); visible says the focus
// ring shows (the keyboard moved it, or it's a text field).
func (z *Zero) setFocus(n *dom.Node, visible bool) {
	if n != nil && (n.Is(atom.Textarea) || (n.Is(atom.Input) && textual(n.Attr("type")))) {
		visible = true
	}
	part := z.focusGive
	z.focusGive = nil
	if n == z.focusEl && part == z.focusPart {
		if h := z.focusHolder(); h != nil && visible != (h.State&dom.FocusVisible != 0) {
			z.setState(h, dom.FocusVisible, visible)
			z.restyled()
		}
		return
	}
	if n != nil && z.frames[n] == nil {
		z.takeFocus()
	}
	z.focusSeen = visible
	if fm := z.form; fm != nil && fm.focusBack {
		fm.focusBack, fm.focusReq = false, "" // (it's not to go back, then)
	}
	z.keyUnheld()
	old, was := z.focusEl, z.focusPart
	z.focusMoves++
	if h := z.focusHolder(); h != nil {
		z.setState(h, dom.Focus, false)
		z.setState(h, dom.FocusVisible, false)
	}
	z.focusEl, z.focusPart = n, part
	if h := z.focusHolder(); h != nil && z.active() {
		z.setState(h, dom.Focus, true)
		z.setState(h, dom.FocusVisible, visible)
	}
	z.holdFocus(part)
	z.restyled()
	z.leftField(old)
	z.focusMoved(old, n, was, part)
}

// setFocusShow is setFocus with n scrolled into view: as :focus has it, and
// before it's told, as in Chrome.
func (z *Zero) setFocusShow(n *dom.Node, visible bool) {
	z.focusShow = n
	z.setFocus(n, visible)
	z.showFocused()
}

// showFocused scrolls to what setFocusShow gave the focus, if it has it
// and wasn't yet.
func (z *Zero) showFocused() {
	if n := z.focusShow; n != nil && n == z.focusEl {
		z.scriptStyled()
		if f := z.fieldAt(n); f.typedIn() {
			z.scriptLayout()
			z.showCaret(f)
		}
		z.reveal(n)
	}
	z.focusShow = nil
}

// textual says whether an input type is typed into.
func textual(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "", "text", "search", "url", "tel", "email", "password", "number":
		return true
	}
	return false
}

// tabOrder is the elements Tab visits, in order: positive tabindexes
// first (in order of index, then document), then the rest in document
// order. Only those laid out (with a box) count.
func (z *Zero) tabOrder() []*dom.Node {
	if z.cur == nil || z.page == nil {
		return nil
	}
	type ent struct {
		n   *dom.Node
		idx int
	}
	var pos, zero []ent
	z.cur.dom.Root.WalkShadow(func(x *dom.Node) bool {
		if x.Type != dom.ElementNode {
			return true
		}
		at := x
		if x.Is(atom.Area) && x.IsLink() {
			if at = x.AreaImage(); at == nil {
				return true
			}
		}
		if c := style.Of(at); c != nil && c.Display.Kind == style.DisplayNone {
			return false
		}
		for _, p := range z.partStops(x) {
			zero = append(zero, ent{p, 0})
		}
		ok, i := focusable(x)
		if f := z.frames[x]; f != nil && f.child != nil && !ok {
			ok, i = true, 0 // (Tab goes into it)
		}
		if !ok || i < 0 {
			return true
		}
		if c := style.Of(at); c == nil || c.Visibility != "visible" && c.Visibility != "" {
			return true
		}
		if _, laid := z.page.PlaceOf(at); !laid {
			return true
		}
		if i > 0 {
			pos = append(pos, ent{x, i})
		} else {
			zero = append(zero, ent{x, 0})
		}
		return true
	})
	// Stable by index.
	for i := 1; i < len(pos); i++ {
		for j := i; j > 0 && pos[j].idx < pos[j-1].idx; j-- {
			pos[j], pos[j-1] = pos[j-1], pos[j]
		}
	}
	out := make([]*dom.Node, 0, len(pos)+len(zero))
	for _, e := range append(pos, zero...) {
		out = append(out, e.n)
	}
	return z.popoversTabbed(out)
}

// popoversTabbed is order with what's in each popover that something
// showed right after that.
func (z *Zero) popoversTabbed(order []*dom.Node) []*dom.Node {
	e := z.scriptsOn()
	if e == nil || len(e.pop.source) == 0 {
		return order
	}
	in := map[*dom.Node][]*dom.Node{} // by what showed the popover it's in
	var out []*dom.Node
	listed := map[*dom.Node]bool{}
	for _, n := range order {
		listed[n] = true
	}
	for _, n := range order {
		var by *dom.Node
		for x := n; x != nil && by == nil; x = dom.FlatParentElement(x) {
			if s := e.implicitAnchor(x); s != nil && listed[s] && !flatIn(x, s) {
				by = s
			}
		}
		if by != nil {
			in[by] = append(in[by], n)
		} else {
			out = append(out, n)
		}
	}
	if len(in) == 0 {
		return order
	}
	all := make([]*dom.Node, 0, len(order))
	var add func(n *dom.Node)
	add = func(n *dom.Node) {
		all = append(all, n)
		next := in[n]
		delete(in, n)
		for _, x := range next {
			add(x)
		}
	}
	for _, n := range out {
		add(n)
	}
	if len(in) > 0 {
		return order // (two popovers that show each other)
	}
	return all
}

// tab moves the focus to the next (or previous) element in tab order;
// it reports false when it would leave the page (past either end).
func (z *Zero) tab(back bool) bool { return z.tabOn(z.focusHolder(), back) }

// tabInto is tab for a frame Tab goes into: to its first or last stop. It
// has the focus itself if it has none.
func (z *Zero) tabInto(f *zframe, back bool) {
	z.setFocus(nil, false)
	z.reveal(f.el)
	if e := z.scriptsOn(); e != nil {
		e.interestFocus(nil)
	}
	f.child.target.from = nil
	f.child.setFocus(nil, false)
	z.frameFocusTo(f)
	z.framesFocused()
	z.focusSettle()
	f.child.tab(back)
}

// tabOut goes on from frame f, past its last stop (or its first).
func (z *Zero) tabOut(f *zframe, back bool) bool {
	z.setFrameFocus(nil)
	return z.tabOn(f.el, back)
}

// tabOn is tab from element from (nil: where it was left).
func (z *Zero) tabOn(from *dom.Node, back bool) bool {
	order := z.tabOrder()
	if len(order) == 0 {
		return false
	}
	at := -1
	for i, n := range order {
		if n == from {
			at = i
		}
	}
	if at < 0 {
		if from != nil {
			z.target.from = from
		}
		at = z.tabFrom(order, back)
	}
	switch {
	case back:
		at--
	default:
		at++
	}
	for at >= 0 && at < len(order) && tabSkips(order[at], from) {
		if back {
			at--
		} else {
			at++
		}
	}
	if at < 0 || at >= len(order) {
		z.setFocus(nil, false)
		if fm := z.form; fm != nil && fm.focused != nil {
			fm.focusReq = zp.WebFocusView // (nor does its control keep it)
		}
		return false
	}
	if f := z.frames[order[at]]; f != nil && f.child != nil {
		z.tabInto(f, back)
		return true
	}
	if dom.IsCarousel(order[at]) {
		z.setPartFocus(order[at], true)
		return true
	}
	z.selectField(z.fieldAt(order[at]))
	z.setFocusShow(order[at], true)
	if z.focusEl != order[at] {
		return true // (a handler moved it on)
	}
	if f := z.fieldAt(order[at]); f != nil && z.page.Controls[f.n] != 0 {
		z.form.focusReq = f.id
		if f.date != "" {
			z.dateFocused(f, back)
		}
	}
	return true
}

// reveal scrolls the page, and what n's in, so n is in view: to their
// middle if it's out of it, no further than it takes if it's partly in.
func (z *Zero) reveal(n *dom.Node) {
	if z.page == nil {
		return
	}
	z.scrolling(nil, "", func() {
		aim := layout.Aim{Block: "needed", Inline: "needed"}
		if r, ok := z.caretArea(n); ok {
			z.toShow(aim, func(at [2]float32) ([2]float32, [4]float32, bool) {
				return z.page.InnerIntoView(n, r, aim, at)
			})
			return
		}
		z.intoView(n, aim)
	})
}

// caretArea is where the caret is in n, from its content box's corner, if
// it's what's typed in: focused, that's what's shown of it, however big it is.
func (z *Zero) caretArea(n *dom.Node) (r [4]float32, ok bool) {
	b := z.page.BoxOf(n)
	if b == nil {
		return r, false
	}
	x, y, w, h := b.ContentBox()
	if f := z.fieldAt(n); f != nil && f.kind == fieldTextArea {
		if _, cy, ch, ok := z.caretIn(f); ok {
			return [4]float32{0, max(0, cy-z.fieldScrolledTo(f)[1]), w, min(h, ch)}, true
		}
		if s := style.Of(n); s != nil {
			h = min(h, s.LineHeight.Px(s.Font.Size)) // (its first line)
		}
		return [4]float32{0, 0, w, h}, true
	}
	e, host := z.editing()
	if e == nil || host != n {
		return r, false
	}
	cx, cy, ch, ok := z.caretPlace(host, e.ed.sel.EC, e.ed.sel.EO)
	return [4]float32{cx - x, cy - y, 1, ch}, ok
}

// restyle brings the laid-out page up to date with state changes: it
// reports whether that was enough (or nothing changed), false when the
// page needs laying out again.
func (z *Zero) restyle(d *zeroDoc) bool {
	st := d.styler
	if d.dom.Root.Dirty&dom.ChildStyleDirty == 0 && len(st.Changes) == 0 {
		return true
	}
	// st.Changes may hold restyling scripts asked for (scriptStyled).
	st.Track = true
	st.Compute(d.dom)
	st.Track = false
	z.vtStyle(d)
	ok := z.page.Restyle(st.Changes)
	if !ok {
		z.steadyNote(st.Changes)
	} else {
		z.snapRestyled(d, st.Changes)
	}
	clear(st.Changes)
	st.Changes = st.Changes[:0]
	return ok
}

// userActivated notes the user pressing something: transient activation, as
// browsers have it (what a click lets a page do, and Sec-Fetch-User).
func (z *Zero) userActivated() {
	z.activeUntil = time.Now().Add(activationSpan)
	if z.cur != nil {
		z.cur.sticky = true
		z.cur.acts++
	}
	z.hist.joint.touch()
}

// stickyActivated says the user has interacted with the page's document
// (HTML's sticky activation: what lets its media play with sound).
func (z *Zero) stickyActivated() bool { return z.cur != nil && z.cur.sticky }

// activated says whether the user pressed something lately.
func (z *Zero) activated() bool { return time.Now().Before(z.activeUntil) }

// activationSpan is how long a press counts as the user's doing.
const activationSpan = 5 * time.Second
