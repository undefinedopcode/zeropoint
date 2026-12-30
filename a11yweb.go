package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/platform"

// Web pages, to assistive technology: a page describes its elements, and
// they take the WebView's place in the window's, the controls the toolkit
// has in the page among them where they go.

// WebAccessible is a WebContent that can describe its page's elements.
// Its methods are called on the UI thread.
type WebAccessible interface {
	// Accessible is the page as last described (nil: not yet). Being
	// asked, it's described from then on as it changes, waking the window.
	Accessible() *WebDescription
	// AccessibleAct does something with one of the elements.
	AccessibleAct(id uint32, a WebElementAct)
}

// WebDescription is a page's elements, in preorder, the page itself first.
type WebDescription struct {
	Elements []WebElement
	Focus    uint32 // the ID of the one with the focus (0: none)
}

// WebElement is one of a page's elements, where it is in the view (logical
// pixels).
type WebElement struct {
	Node platform.A11yNode
	// Control is the ID of the toolkit's control that it is, if it's one
	// (WebControls).
	Control string
}

// WebElementAct is what's asked of a page's element.
type WebElementAct uint8

const (
	WebElementPress WebElementAct = iota
	WebElementFocus
	WebElementShow // scrolled to
)

// a11yInPage is an element of a page: the WebView's node, and its ID there.
type a11yInPage struct {
	view *node
	id   uint32
}

// page describes the page in WebView n; false if it can't yet.
func (b *a11yBuild) page(n *node, parent int) bool {
	wa, ok := n.el.web.(WebAccessible)
	if !ok {
		return false
	}
	d := wa.Accessible()
	if d == nil || len(d.Elements) == 0 {
		return false
	}
	w := b.w
	sc := w.scale
	if sc == 0 {
		sc = 1
	}
	ctls := map[string]*node{}
	var find func(k *node)
	find = func(k *node) {
		if k.el.id != "" {
			ctls[k.el.id] = k
		}
		for _, c := range k.kids {
			find(c)
		}
	}
	for _, k := range n.kids {
		find(k)
	}
	if b.pages == nil {
		b.pages = map[uint32]a11yInPage{}
	}
	at := make([]int, len(d.Elements))
	placed := map[*node]bool{}
	b.path = append(b.path, n)
	defer func() { b.path = b.path[:len(b.path)-1] }()
	for i, e := range d.Elements {
		an := e.Node
		up := parent
		if an.Parent >= 0 && an.Parent < i {
			up = at[an.Parent]
		}
		at[i] = len(b.out)
		if i == 0 {
			// The view itself: its focus is the page's.
			v := b.describe(n, platform.A11yWebArea, parent)
			if an.Label != "" {
				v.Label = an.Label
			}
			b.out = append(b.out, v)
			continue
		}
		if c := ctls[e.Control]; c != nil && e.Control != "" && !c.a11yGone() && !placed[c] {
			// One of the toolkit's: as it describes it, but for its name.
			if r := b.role(c); r != platform.A11yNone && r != platform.A11yHidden {
				placed[c] = true
				v := b.describe(c, r, up)
				v.Label, v.Kind = an.Label, an.Kind
				if an.Desc != "" {
					v.Desc = an.Desc
				}
				v.State |= an.State & (platform.A11yDisabled | platform.A11yExpandable | platform.A11yExpanded | platform.A11yMixed | platform.A11yReadOnly)
				v.Actions |= 1 << platform.A11yScrollTo
				b.out = append(b.out, v)
				continue
			}
		}
		key := a11yInPage{n, an.ID}
		id := w.a11yWebID[key]
		if id == 0 {
			if w.a11yWebID == nil {
				w.a11yWebID = map[a11yInPage]uint32{}
			}
			w.a11yNext++
			id = w.a11yNext
			w.a11yWebID[key] = id
		}
		b.pages[id] = key
		if an.ID == d.Focus && w.focus == n {
			b.focus = id
		} else {
			an.State &^= platform.A11yFocused
		}
		an.ID, an.Parent = id, up
		an.X, an.Y = an.X+n.abs.X/sc, an.Y+n.abs.Y/sc
		b.out = append(b.out, an)
	}
	// What the toolkit has over the page that isn't of it (its find bar).
	for _, k := range n.kids {
		if !placed[k] && !b.inPage(k, placed) {
			b.walk(k, at[0])
		}
	}
	for key, id := range w.a11yWebID {
		if key.view == n {
			if _, ok := b.pages[id]; !ok {
				delete(w.a11yWebID, key) // (gone from the page)
			}
		}
	}
	return true
}

// inPage says whether a control in k has been put in its page.
func (b *a11yBuild) inPage(k *node, placed map[*node]bool) bool {
	for _, c := range k.kids {
		if placed[c] || b.inPage(c, placed) {
			return true
		}
	}
	return false
}

func (w *Window) a11yPageAction(at a11yInPage, e platform.A11yActionEvent) {
	wa, ok := at.view.el.web.(WebAccessible)
	if !ok || at.view.leaving || at.view.el.style.Inert {
		return
	}
	switch e.Action {
	case platform.A11yPress:
		w.setFocus(at.view)
		wa.AccessibleAct(at.id, WebElementPress)
	case platform.A11yFocus:
		w.setFocus(at.view)
		wa.AccessibleAct(at.id, WebElementFocus)
	case platform.A11yScrollTo:
		wa.AccessibleAct(at.id, WebElementShow)
	}
}
