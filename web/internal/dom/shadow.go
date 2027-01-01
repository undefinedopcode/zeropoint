package dom

import (
	"slices"
	"strings"
)

// Shadow trees. A host element's shadow root is a FragmentNode whose Host
// is the element; the root isn't among the host's children, so walks of
// the document (Walk, Find, selectors) stay in their own tree. Rendering
// goes by the flat tree (FlatChildren): a host's children are its shadow
// root's, and a <slot> in it stands for the host's children assigned to
// it (or, if none, its own).

// ShadowRoot is what attachShadow, or a declarative <template
// shadowrootmode>, gives an element.
type ShadowRoot struct {
	Mode           string // "open" or "closed"
	DelegatesFocus bool
	Serializable   bool // getHTML({serializableShadowRoots}) writes it out
	// Internals: its host's ElementInternals may give it.
	Internals bool
	// Declarative: markup made it, and no attachShadow has taken it.
	Declarative bool
	Clonable    bool // cloneNode copies it with its host
	// Manual is slotAssignment "manual": slots have what slot.assign gave
	// them.
	Manual bool
	// RefTarget is referenceTarget: the id, in it, of what stands for its
	// host where others refer to that by its id (nil: the host itself).
	RefTarget *string
	// Seen is what each slot had assigned, as last looked at for slotchange.
	Seen map[*Node][]*Node
	// Adopted are adoptedStyleSheets, in order.
	Adopted []AdoptedSheet

	ver   uint64
	slots map[string]*Node // the first slot of each name ("" the default)
}

// RefTarget is what a reference to n by its id is to: n, or what its shadow
// root has stand for it (nil: it has nothing by that id).
func (n *Node) RefTarget() *Node {
	for n != nil && n.shadow != nil && n.shadow.sr.RefTarget != nil {
		id, r := *n.shadow.sr.RefTarget, n.shadow
		if n = nil; id != "" {
			n = r.Find(func(x *Node) bool { return x.ID() == id })
		}
	}
	return n
}

// SetRefTarget sets shadow root r's reference target (nil: none).
func (r *Node) SetRefTarget(id *string) {
	r.sr.RefTarget = id
	if d := r.doc; d != nil { // (forms' controls and labels may be others)
		d.Version++
		d.Shape++
		d.Names++
	}
}

// refTargetOf is what template t has for its shadow root's reference
// target.
func refTargetOf(t *Node) *string {
	if !t.HasAttr("shadowrootreferencetarget") {
		return nil
	}
	s := t.Attr("shadowrootreferencetarget")
	return &s
}

// WalkRefs walks what may refer to n by an id: its tree, and,
// while that's a shadow root with a reference target, the tree its host's in, in one
// order (what's in a host's shadow tree before its children).
func (n *Node) WalkRefs(f func(*Node)) {
	root := n.RootOf()
	in := map[*Node]bool{}
	for root.IsShadowRoot() && root.sr.RefTarget != nil {
		in[root.host] = true
		root = root.host.RootOf()
	}
	var walk func(x *Node)
	walk = func(x *Node) {
		f(x)
		if in[x] {
			walk(x.shadow)
		}
		for k := x.FirstChild; k != nil; k = k.Next {
			walk(k)
		}
	}
	walk(root)
}

// shadowHosts are the elements that may have a shadow root, besides
// custom elements.
var shadowHosts = map[string]bool{"article": true, "aside": true, "blockquote": true, "body": true, "div": true,
	"footer": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "header": true,
	"main": true, "nav": true, "p": true, "section": true, "span": true}

// ShadowHostOK says whether element n may have a shadow root (as
// attachShadow and declarative ones have it).
func ShadowHostOK(n *Node) bool {
	return n.Type == ElementNode && (shadowHosts[n.Tag] || n.Namespace == "" && CustomName(n.Tag)) // (of any namespace, in Chrome)
}

// Shadow is n's shadow root, or nil.
func (n *Node) Shadow() *Node { return n.shadow }

// Host is the element whose shadow root n is, or nil.
func (n *Node) Host() *Node { return n.host }

// ShadowInfo is a shadow root's details (nil for other nodes).
func (n *Node) ShadowInfo() *ShadowRoot { return n.sr }

// IsShadowRoot says whether n is a shadow root.
func (n *Node) IsShadowRoot() bool { return n.host != nil }

// AttachShadow gives n a shadow root (it hasn't one: callers check).
func (n *Node) AttachShadow(mode string, delegatesFocus bool) *Node {
	r := &Node{Type: FragmentNode, doc: n.doc, host: n, sr: &ShadowRoot{Mode: mode, DelegatesFocus: delegatesFocus}}
	if d := n.doc; d != nil {
		r.SetRegistry(d.Reg)
	}
	n.shadow = r
	// What the host showed is now the shadow tree's to place.
	n.MarkStyle(true)
	n.MarkLayout()
	if d := n.doc; d != nil {
		d.Version++
		d.Shape++
		if d.Changed != nil {
			d.Changed(n)
		}
	}
	return r
}

// RootOf is the root of n's tree: the document node, a shadow root, or
// the top of a detached tree.
func (n *Node) RootOf() *Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
}

// ShadowRootOf is the shadow root n is in, or nil (n in the document, or
// detached).
func ShadowRootOf(n *Node) *Node {
	if r := n.RootOf(); r.host != nil {
		return r
	}
	return nil
}

// HostParent is the node above n in the shadow-including tree: its parent,
// or for a shadow root its host.
func (n *Node) HostParent() *Node {
	if n.Parent != nil {
		return n.Parent
	}
	return n.host
}

// Connected says whether n is in its document, through shadow roots'
// hosts.
func (n *Node) Connected() bool {
	for p := n; p != nil; p = p.HostParent() {
		if p.Type == DocumentNode {
			return true
		}
	}
	return false
}

// SlotName is the slot a host's child asks for ("" the default slot).
func SlotName(n *Node) string {
	if n.Type == ElementNode {
		return n.Attr("slot")
	}
	return ""
}

// slottable says whether n can be assigned to a slot.
func slottable(n *Node) bool { return n.Type == ElementNode || n.Type == TextNode }

// isSlotEl says whether n is a <slot> element (in a shadow tree or not).
func isSlotEl(n *Node) bool { return n.Type == ElementNode && n.Tag == "slot" && n.Namespace == "" }

// slotsOf is root's slots by name, worked out again when the document
// changed.
func slotsOf(root *Node) map[string]*Node {
	sr := root.sr
	v := uint64(0)
	if root.doc != nil {
		v = root.doc.Version
	}
	if sr.slots != nil && sr.ver == v && v != 0 {
		return sr.slots
	}
	m := map[string]*Node{}
	var walk func(x *Node)
	walk = func(x *Node) {
		for c := x.FirstChild; c != nil; c = c.Next {
			if c.Type != ElementNode {
				continue
			}
			if isSlotEl(c) {
				name := c.Attr("name")
				if _, ok := m[name]; !ok {
					m[name] = c
				}
			}
			walk(c)
		}
	}
	walk(root)
	sr.slots, sr.ver = m, v
	return m
}

// Slots is the slots of shadow root root that can have nodes assigned
// (the first of each name), in no order.
func Slots(root *Node) []*Node {
	if root == nil || root.sr == nil {
		return nil
	}
	if root.sr.Manual {
		var out []*Node
		root.Walk(func(n *Node) bool {
			if isSlotEl(n) && len(given(n)) > 0 {
				out = append(out, n)
			}
			return true
		})
		return out
	}
	m := slotsOf(root)
	out := make([]*Node, 0, len(m))
	for _, s := range m {
		out = append(out, s)
	}
	return out
}

// AssignedSlot is the slot n (a host's child) is shown in, or nil.
func AssignedSlot(n *Node) *Node {
	p := n.Parent
	if p == nil || p.shadow == nil || !slottable(n) {
		return nil
	}
	if p.shadow.sr.Manual {
		if n.ce != nil && n.ce.slot != nil && n.ce.slot.RootOf() == p.shadow {
			return n.ce.slot
		}
		return nil
	}
	return slotsOf(p.shadow)[SlotName(n)]
}

// Assign gives slot s the nodes ns, taken from slots that had them
// (slot.assign): shown while s is in a shadow root with manual slots, and
// they're its host's children. It gives the slots that lost some.
func Assign(s *Node, ns []*Node) (lost []*Node) {
	for _, n := range given(s) {
		n.info().slot = nil
	}
	for _, n := range ns {
		if x := n.info().slot; x != nil && x != s {
			x.info().given = slices.DeleteFunc(slices.Clone(x.ce.given), func(y *Node) bool { return y == n })
			if !slices.Contains(lost, x) {
				lost = append(lost, x)
			}
		}
		n.info().slot = s
	}
	s.info().given = ns
	for _, x := range append([]*Node{s}, lost...) {
		r := ShadowRootOf(x)
		if r == nil || !r.sr.Manual {
			continue
		}
		x.MarkStyle(true)
		x.MarkLayout()
		r.host.MarkStyle(true)
		r.host.MarkLayout()
		if d := x.doc; d != nil {
			d.Version++
			d.Shape++
			if d.Changed != nil {
				d.Changed(r.host)
			}
		}
	}
	return lost
}

// given are what slot.assign gave s.
func given(s *Node) []*Node {
	if s.ce == nil {
		return nil
	}
	return s.ce.given
}

// IsSlot says whether n is a <slot> in a shadow tree.
func IsSlot(n *Node) bool { return isSlotEl(n) && ShadowRootOf(n) != nil }

// Assigned is what's assigned to slot s: its host's children that ask
// for it, in order.
func Assigned(s *Node) []*Node {
	r := ShadowRootOf(s)
	if r == nil {
		return nil
	}
	var out []*Node
	if r.sr.Manual {
		for _, n := range given(s) {
			if n.Parent == r.host && slottable(n) {
				out = append(out, n)
			}
		}
		return out
	}
	name := s.Attr("name")
	if slotsOf(r)[name] != s {
		return nil
	}
	for c := r.host.FirstChild; c != nil; c = c.Next {
		if slottable(c) && SlotName(c) == name {
			out = append(out, c)
		}
	}
	return out
}

// AssignedFlat is Assigned with slots in it replaced by what's assigned to
// them (assignedNodes({flatten: true})), or the slot's own children
// without any.
func AssignedFlat(s *Node) []*Node {
	in := Assigned(s)
	if len(in) == 0 {
		for c := s.FirstChild; c != nil; c = c.Next {
			in = append(in, c)
		}
	}
	var out []*Node
	for _, c := range in {
		if IsSlot(c) {
			out = append(out, AssignedFlat(c)...)
		} else {
			out = append(out, c)
		}
	}
	return out
}

// FlatChildren calls f with n's children in the flat tree, the one that's
// rendered: a host's are its shadow root's; a slot's what's assigned to
// it, or its own without any.
func FlatChildren(n *Node, f func(c *Node)) {
	if n.shadow != nil {
		n = n.shadow
	} else if isSlotEl(n) {
		if as := Assigned(n); len(as) > 0 {
			for _, c := range as {
				f(c)
			}
			return
		}
	} else if n.inner != nil {
		if b := apart(n); b != nil {
			f(b)
		}
		f(n.inner)
		return
	} else if IsInner(n) {
		b := apart(n.Pseudo.Of)
		for c := n.Pseudo.Of.FirstChild; c != nil; c = c.Next {
			if c != b {
				f(c)
			}
		}
		return
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		f(c)
	}
}

// FlatParent is n's parent in the flat tree: a host's child's is its
// slot (nil if it hasn't one: not rendered); a shadow root's top's the
// host.
func FlatParent(n *Node) *Node {
	p := n.Parent
	if p == nil {
		return nil
	}
	if n.Pseudo != nil {
		return p // (its originating element's, whatever's in its shadow)
	}
	if p.shadow != nil {
		return AssignedSlot(n)
	}
	if p.host != nil {
		return p.host
	}
	if p.inner != nil && n != apart(p) {
		return p.inner
	}
	if isSlotEl(p) && len(Assigned(p)) > 0 {
		return nil // fallback content, not shown
	}
	return p
}

// FlatParentElement is FlatParent if it's an element.
func FlatParentElement(n *Node) *Node {
	if p := FlatParent(n); p != nil && p.Type == ElementNode {
		return p
	}
	return nil
}

// WalkShadow is Walk, into shadow roots (a host's shadow root before its
// children).
func (n *Node) WalkShadow(f func(*Node) bool) {
	if !f(n) {
		return
	}
	if n.shadow != nil {
		n.shadow.WalkShadow(f)
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		c.WalkShadow(f)
	}
}

// ShadowRoots are the shadow roots in or under n, outermost first.
func (n *Node) ShadowRoots() []*Node {
	var out []*Node
	n.WalkShadow(func(x *Node) bool {
		if x.shadow != nil {
			out = append(out, x.shadow)
		}
		return true
	})
	return out
}

// Declarative attaches the shadow roots of <template shadowrootmode>
// elements under n, a fragment setHTMLUnsafe parsed (n's own children
// aren't given to it: they have no host there), but for the templates in
// not, which stay templates.
func (d *Document) Declarative(n *Node, not map[*Node]bool) { d.declarative(n, not) }

// declarative attaches the shadow roots of <template shadowrootmode>
// elements under n (in parsed markup): the template's content becomes
// its parent's shadow root, and the template goes.
func (d *Document) declarative(n *Node, not map[*Node]bool) {
	for c := n.FirstChild; c != nil; {
		next := c.Next
		if c.Type == ElementNode {
			d.declarative(c, not)
			if c.content != nil {
				c.content.doc.declarative(c.content, not)
			}
			if c.Tag == "template" && c.Namespace == "" && ShadowHostOK(n) && n.shadow == nil && !not[c] {
				if mode := strings.ToLower(c.Attr("shadowrootmode")); (mode == "open" || mode == "closed") && (d.NoShadow == nil || !d.NoShadow(n)) {
					r := &Node{Type: FragmentNode, doc: d, host: n,
						sr: &ShadowRoot{Mode: mode, Manual: LowerASCII(c.Attr("shadowrootslotassignment")) == "manual", RefTarget: refTargetOf(c), DelegatesFocus: c.HasAttr("shadowrootdelegatesfocus"),
							Serializable: c.HasAttr("shadowrootserializable"), Clonable: c.HasAttr("shadowrootclonable"), Internals: true, Declarative: true}}
					n.shadow = r
					if in := c.Content(); in != nil {
						for k := in.FirstChild; k != nil; {
							kn := k.Next
							k.Parent, k.Prev, k.Next = nil, nil, nil
							k.setDoc(d)
							r.appendRaw(k)
							k = kn
						}
						in.FirstChild, in.LastChild = nil, nil
					}
					if c.HasAttr("shadowrootcustomelementregistry") {
						r.SetKeepsNull(true)
						r.info().reg, r.ce.own = nil, true
					} else {
						r.SetRegistry(d.Reg)
					}
					if r.ce != nil || c.ce != nil {
						r.parsedRegistries()
					}
					n.unlink(c)
				}
			}
		}
		c = next
	}
}

// unlink takes c out of n's children (no hooks: parsing).
func (n *Node) unlink(c *Node) {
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
}

// StyledInert says whether n's style has it inert (interactivity), as the
// style package, which sets it, has it.
var StyledInert = func(n *Node) bool { return false }

// InertSelf says whether n is itself what's inert, by its attribute or its
// style.
func (n *Node) InertSelf() bool {
	return n.Type == ElementNode && (n.Namespace == "" && n.HasAttr("inert") || StyledInert(n))
}

// Inert says whether n is inert: in an element that is (whatever the
// interactivity of what's between, as Chrome has it), or (a modal dialog
// open) outside the topmost one.
func Inert(n *Node) bool {
	var d *Document
	if n != nil {
		d = n.doc
	}
	for x := n; x != nil; x = FlatParentElement(x) {
		if x.InertSelf() {
			return true
		}
		if d != nil && x == d.Modal {
			return false
		}
	}
	return d != nil && d.Modal != nil && d.Modal.Connected()
}

// HasCustomState says whether custom element n's custom state set
// (ElementInternals.states, :state()) has s.
func (n *Node) HasCustomState(s string) bool {
	d := n.doc
	return d != nil && d.customStates[n][s]
}

// SetCustomState adds s to n's custom state set, or takes it out.
func (n *Node) SetCustomState(s string, on bool) {
	d := n.doc
	if d == nil || d.customStates[n][s] == on {
		return
	}
	if d.customStates == nil {
		d.customStates = map[*Node]map[string]bool{}
	}
	m := d.customStates[n]
	if m == nil {
		m = map[string]bool{}
		d.customStates[n] = m
	}
	if on {
		m[s] = true
	} else {
		delete(m, s)
	}
	if d.Root != nil {
		d.Root.MarkStyle(true) // (:state() in any selector)
	}
	d.Version++
}

// SetFocused notes that n is what has the focus in its document.
func (n *Node) SetFocused() {
	if n.doc != nil {
		n.doc.focused = n
	}
}

// HostsFocus says whether what has the focus is in n's shadow tree, or in
// one in that.
func (n *Node) HostsFocus() bool {
	if n.Shadow() == nil || n.doc == nil {
		return false
	}
	f := n.doc.focused
	if f == nil || f.State&Focus == 0 {
		return false
	}
	for r := ShadowRootOf(f); r != nil; r = ShadowRootOf(r.Host()) {
		if r.Host() == n {
			return true
		}
	}
	return false
}
