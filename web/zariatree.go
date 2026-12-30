package web

// The page for the window's screen reader: its elements as zeropoint's own
// are described (zp.WebAccessible), once something's asked, and again as it
// changes, at a pace.

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

const (
	ariaPace = 250 * time.Millisecond
	ariaMost = 20000 // elements described at most
)

// ariaView is the tab's description (its top engine's).
type ariaView struct {
	on atomic.Bool // something wants it

	mu    sync.Mutex
	got   *zp.WebDescription
	busy  bool // it's being made again, or will be
	made  time.Time
	took  time.Duration
	again *time.Timer

	// the page's thread's:
	nodes map[uint32]inspected
	ids   map[*dom.Node]uint32
	next  uint32
}

// Accessible is the page as last described (zp.WebAccessible).
func (z *Zero) Accessible() *zp.WebDescription {
	v := &z.ariaView
	first := !v.on.Swap(true)
	if first || z.th == nil {
		z.ariaStale()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.got
}

// ariaStale has the description made again, if it's wanted: now, or once
// it's been a while since the last.
func (z *Zero) ariaStale() {
	z = z.top()
	v := &z.ariaView
	if !v.on.Load() {
		return
	}
	v.mu.Lock()
	if v.busy {
		v.mu.Unlock()
		return
	}
	wait := max(ariaPace, 10*v.took) - time.Since(v.made)
	if v.made.IsZero() {
		wait = 0
	}
	if z.th == nil && wait > 0 {
		// (The window's thread is the page's: it's asked again there.)
		if v.again != nil {
			v.again.Stop()
		}
		v.again = time.AfterFunc(wait, func() {
			z.mu.Lock()
			wake := z.wake
			z.mu.Unlock()
			if wake != nil {
				wake()
			}
		})
		v.mu.Unlock()
		return
	}
	v.busy = true
	if wait > 0 {
		v.again = time.AfterFunc(wait, func() { z.postQuiet(z.describe) })
		v.mu.Unlock()
		return
	}
	v.mu.Unlock()
	z.postQuiet(z.describe)
}

// forgetAria lets go of the nodes of z's pages. (Their thread.)
func (z *Zero) forgetAria() {
	v := &z.top().ariaView
	if z.host == nil {
		v.nodes, v.ids = nil, nil
		return
	}
	for id, at := range v.nodes {
		if at.z == z {
			delete(v.nodes, id)
			delete(v.ids, at.n)
		}
	}
}

// describe makes the description of the page as it is. (The page's
// thread, on the top engine.)
func (z *Zero) describe() {
	v := &z.ariaView
	t0 := time.Now()
	b := &ariaBuild{v: v, was: v.ids}
	v.nodes, v.ids = map[uint32]inspected{}, map[*dom.Node]uint32{}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	b.page(z, -1, 0, 0, k)
	d := &zp.WebDescription{Elements: b.out, Focus: b.focus}
	v.mu.Lock()
	v.busy, v.made, v.took = false, time.Now(), time.Since(t0)
	old := v.got
	same := old != nil && old.Focus == d.Focus && slices.Equal(old.Elements, d.Elements)
	if !same {
		v.got = d
	}
	v.mu.Unlock()
	if !same && z.th != nil {
		z.th.wakeWindow()
	}
}

// ariaBuild gathers the elements of a page and its frames, in preorder.
type ariaBuild struct {
	v     *ariaView
	was   map[*dom.Node]uint32
	out   []zp.WebElement
	focus uint32
}

func (b *ariaBuild) id(z *Zero, n *dom.Node) uint32 {
	id, ok := b.was[n]
	if !ok {
		b.v.next++
		id = b.v.next
	}
	b.v.ids[n], b.v.nodes[id] = id, inspected{z, n}
	return id
}

// ariaPage is one engine's page, being described.
type ariaPage struct {
	*ariaBuild
	z      *Zero
	t      *ariaTree
	view   *layout.View
	x, y   float32 // where its view is in the top one's, by k
	k      float32
	focus  *dom.Node
	owned  map[*dom.Node]bool // those aria-owns moved, as they're put
	run    int                // the text element being added to (-1: none)
	runEnd bool               // it ends with white space
}

// page describes z's page, its view at x, y, in element parent.
func (b *ariaBuild) page(z *Zero, parent int, x, y, k float32) {
	if z.page == nil || z.cur == nil {
		return
	}
	p := &ariaPage{ariaBuild: b, z: z, t: z.newAria(), x: x, y: y, k: k, focus: z.focusEl, owned: map[*dom.Node]bool{}, run: -1}
	p.view = z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h)
	if f := p.focus; f != nil {
		if xs := ariaRefs(f, "activedescendant"); len(xs) > 0 && !p.t.hidden(xs[0]) {
			p.focus = xs[0]
		}
	}
	html := z.cur.dom.Root.FirstElement()
	if html == nil {
		return
	}
	if parent < 0 {
		b.out = append(b.out, zp.WebElement{Node: platform.A11yNode{ID: b.id(z, html), Parent: -1, Role: platform.A11yWebArea,
			Label: p.t.name(html), W: z.viewed.w * k, H: z.viewed.h * k}})
		parent = len(b.out) - 1
	}
	p.kids(html, parent)
}

func (p *ariaPage) kids(n *dom.Node, parent int) {
	if skipsIn(n) {
		return
	}
	if s, _ := madeText(p.t.marks[n]); strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
		p.text(n, n, s, parent) // (an item's number: a bullet says nothing)
	}
	p.made(n, 0, parent)
	dom.FlatChildren(n, func(c *dom.Node) {
		if o := p.t.owner[c]; o != nil {
			return
		}
		p.node(c, n, parent)
	})
	for _, c := range ariaRefs(n, "owns") {
		if p.t.owner[c] == n && !p.owned[c] {
			p.owned[c] = true
			p.node(c, n, parent)
		}
	}
	p.made(n, 1, parent)
}

// made adds n's generated text.
func (p *ariaPage) made(n *dom.Node, i, parent int) {
	if s, _ := madeText(p.t.made[n][i]); strings.TrimSpace(s) != "" {
		p.text(n, n, s, parent)
	}
}

func (p *ariaPage) node(c, in *dom.Node, parent int) {
	if len(p.out) >= ariaMost {
		return
	}
	switch c.Type {
	case dom.TextNode:
		if !unseen(in) {
			p.text(c, in, c.Data, parent)
		}
	case dom.ElementNode:
		p.element(c, parent)
	}
}

// text adds s, text (node n's) in element in: to the text it goes on from,
// if nothing came between.
func (p *ariaPage) text(n, in *dom.Node, s string, parent int) {
	pre := false
	if c := style.Of(in); c != nil {
		pre = c.PreservesSpaces()
		if n.Type == dom.TextNode {
			s = transformText(s, in, c.TextTransform, ' ')
		}
	}
	lead := s != "" && strings.ContainsRune(" \t\n\r\f", rune(s[0]))
	trail := s != "" && strings.ContainsRune(" \t\n\r\f", rune(s[len(s)-1]))
	if !pre {
		s = squash(s)
	}
	if strings.TrimSpace(s) == "" {
		p.runEnd = p.runEnd || lead
		return
	}
	r := p.rect(in)
	if p.run >= 0 && p.out[p.run].Node.Parent == parent {
		e := &p.out[p.run].Node
		if p.runEnd || lead && !pre {
			e.Label += " "
		}
		e.Label += s
		e.X, e.Y, e.W, e.H = union([4]float32{e.X, e.Y, e.W, e.H}, r)
	} else {
		p.run = len(p.out)
		p.out = append(p.out, zp.WebElement{Node: platform.A11yNode{ID: p.id(p.z, n), Parent: parent, Role: platform.A11yText,
			Label: s, X: r[0], Y: r[1], W: r[2], H: r[3], Actions: 1 << platform.A11yScrollTo}})
	}
	p.runEnd = trail && !pre
}

func union(a, b [4]float32) (x, y, w, h float32) {
	if a[2] <= 0 && a[3] <= 0 {
		return b[0], b[1], b[2], b[3]
	}
	if b[2] <= 0 && b[3] <= 0 {
		return a[0], a[1], a[2], a[3]
	}
	x, y = min(a[0], b[0]), min(a[1], b[1])
	return x, y, max(a[0]+a[2], b[0]+b[2]) - x, max(a[1]+a[3], b[1]+b[3]) - y
}

// rect is where n is in the top page's view.
func (p *ariaPage) rect(n *dom.Node) [4]float32 {
	if n.Is(atom.Area) {
		if im := n.AreaImage(); im != nil {
			n = im
		}
	}
	r, ok := p.view.Rect(n)
	for f := n; !ok && f != nil; { // (one without a box: what's in it, near enough)
		if f = dom.FlatParentElement(f); f != nil {
			r, ok = p.view.Rect(f)
		}
	}
	return [4]float32{p.x + r[0]*p.k, p.y + r[1]*p.k, r[2] * p.k, r[3] * p.k}
}

// webRoles are the roles as zeropoint has them. Those left out are what's
// in them.
var webRoles = map[string]platform.A11yRole{
	"alert": platform.A11yAlert, "alertdialog": platform.A11yDialog, "application": platform.A11yGroup, "article": platform.A11yArticle,
	"banner": platform.A11yLandmark, "blockquote": platform.A11yQuote, "button": platform.A11yButton, "caption": platform.A11yCaption,
	"cell": platform.A11yCell, "checkbox": platform.A11yCheckbox, "columnheader": platform.A11yColumnHeader,
	"combobox": platform.A11yComboBox, "complementary": platform.A11yLandmark, "contentinfo": platform.A11yLandmark,
	"definition": platform.A11yParagraph, "dialog": platform.A11yDialog, "document": platform.A11yGroup, "feed": platform.A11yGroup,
	"figure": platform.A11yGroup, "form": platform.A11yLandmark, "grid": platform.A11yTable, "gridcell": platform.A11yCell,
	"group": platform.A11yGroup, "heading": platform.A11yHeading, "image": platform.A11yImage, "link": platform.A11yLink,
	"list": platform.A11yItems, "listbox": platform.A11yList, "listitem": platform.A11yListItem, "log": platform.A11yStatus,
	"main": platform.A11yLandmark, "marquee": platform.A11yGroup, "math": platform.A11yGroup, "menu": platform.A11yMenu,
	"menubar": platform.A11yMenu, "menuitem": platform.A11yMenuItem, "menuitemcheckbox": platform.A11yMenuItem,
	"menuitemradio": platform.A11yMenuItem, "meter": platform.A11yLevel, "navigation": platform.A11yLandmark,
	"note": platform.A11yGroup, "option": platform.A11yListItem, "paragraph": platform.A11yParagraph,
	"progressbar": platform.A11yProgress, "radio": platform.A11yRadio, "radiogroup": platform.A11yRadioGroup,
	"region": platform.A11yLandmark, "row": platform.A11yRow, "rowheader": platform.A11yRowHeader,
	"search": platform.A11yLandmark, "searchbox": platform.A11yTextField, "separator": platform.A11ySeparator,
	"slider": platform.A11ySlider, "spinbutton": platform.A11yStepper, "status": platform.A11yStatus, "switch": platform.A11ySwitch,
	"tab": platform.A11yTab, "table": platform.A11yTable, "tablist": platform.A11yTabList, "tabpanel": platform.A11yGroup,
	"term": platform.A11yParagraph, "textbox": platform.A11yTextField, "timer": platform.A11yGroup, "toolbar": platform.A11yToolbar,
	"tooltip": platform.A11yGroup, "tree": platform.A11yTree, "treegrid": platform.A11yTable, "treeitem": platform.A11yTreeItem,
	"video": platform.A11yGroup, "audio": platform.A11yGroup, "canvas": platform.A11yImage, "iframe": platform.A11yWebArea,
}

// webLeaves are said whole, by their names: what's in them isn't gone
// into.
var webLeaves = roleSet(`button checkbox image link menuitem menuitemcheckbox menuitemradio meter option progressbar radio
	separator slider spinbutton switch tab textbox searchbox math`)

func (p *ariaPage) element(n *dom.Node, parent int) {
	if n.IsScript() || n.IsStyle() || n.Is(atom.Template) || n.Is(atom.Head) || gone(n) || n.HasAttr("inert") {
		return
	}
	if n.Is(atom.Br) {
		p.runEnd = true
		return
	}
	if unseen(n) {
		p.kids(n, parent)
		return
	}
	block := apartIn(n)
	if block {
		p.run = -1
	}
	defer func() {
		if block {
			p.run = -1
		}
	}()
	r := p.t.roleOf(n)
	role := webRoles[r]
	live := dom.LowerASCII(ariaAttr(n, "live"))
	if (live == "polite" || live == "assertive") && (role == platform.A11yNone || role == platform.A11yGroup || role == platform.A11yParagraph) {
		role = platform.A11yStatus
	}
	focus, _ := focusable(n)
	name, titled := "", false
	if role != platform.A11yNone || focus || n.HasAttr("aria-label") || n.HasAttr("aria-labelledby") {
		name, titled = p.t.nameFrom(n)
	}
	if role == platform.A11yNone && (focus && !n.Is(atom.Body) && !n.Is(atom.Html) || name != "") {
		role = platform.A11yGroup // (somewhere the focus stops, or a name to say)
	}
	switch {
	case role == platform.A11yNone:
		p.kids(n, parent)
		return
	case r == "separator" && !focus, r == "document":
		// (a line says nothing worth stopping at)
		if r == "document" {
			p.kids(n, parent)
			return
		}
	case r == "summary":
	}
	p.run = -1
	defer func() { p.run = -1 }()
	at := p.rect(n)
	an := platform.A11yNode{ID: p.id(p.z, n), Parent: parent, Role: role, Kind: r, Label: name, Desc: p.said(n, titled),
		X: at[0], Y: at[1], W: at[2], H: at[3], Actions: 1 << platform.A11yScrollTo}
	e := zp.WebElement{Node: an}
	p.states(n, r, focus, &e)
	if n == p.focus {
		p.ariaBuild.focus = an.ID
		e.Node.State |= platform.A11yFocused
	}
	i := len(p.out)
	p.out = append(p.out, e)
	if r == "iframe" {
		p.frame(n, i)
		return
	}
	if webLeaves[r] || e.Node.Role == platform.A11yPopUpButton || n.Is(atom.Select) || n.Is(atom.Input) || n.Is(atom.Summary) {
		return
	}
	if r == "heading" && !p.livelyIn(n) {
		return
	}
	if e.Node.Role == platform.A11yStatus {
		p.out[i].Node.Value = squash(p.t.contents(n, naming{seen: map[*dom.Node]bool{}, in: true}))
	}
	p.kids(n, i)
}

// livelyIn says whether something in n takes the focus.
func (p *ariaPage) livelyIn(n *dom.Node) bool {
	return n.Find(func(x *dom.Node) bool {
		ok, _ := focusable(x)
		return x != n && ok
	}) != nil
}

// said is what more there is to say of n.
func (p *ariaPage) said(n *dom.Node, titled bool) string {
	var out []string
	for _, x := range ariaRefs(n, "describedby") {
		if s := squash(p.t.textOf(x, naming{seen: map[*dom.Node]bool{}, refs: true, all: p.t.hidden(x)})); s != "" {
			out = append(out, s)
		}
	}
	if len(out) > 0 {
		return strings.Join(out, " ")
	}
	if s := squash(ariaAttr(n, "description")); s != "" {
		return s
	}
	if !titled {
		return squash(n.Attr("title"))
	}
	return ""
}

func (p *ariaPage) states(n *dom.Node, r string, focus bool, e *zp.WebElement) {
	an := &e.Node
	set := func(on bool, bit uint32) {
		if on {
			an.State |= bit
		}
	}
	act := func(as ...platform.A11yAction) {
		for _, a := range as {
			an.Actions |= 1 << a
		}
	}
	off := ariaTrue(n, "disabled")
	if f := p.z.fieldAt(n); f != nil {
		e.Control, off = f.id, off || f.disabled
	} else if n.HasAttr("disabled") && (n.Is(atom.Button) || n.Is(atom.Fieldset) || n.Is(atom.Optgroup)) || n.Is(atom.Option) && dom.OptionDisabled(n) {
		off = true
	}
	set(off, platform.A11yDisabled)
	set(focus, platform.A11yFocusable)
	if focus {
		act(platform.A11yFocus)
	}
	if x := dom.LowerASCII(ariaAttr(n, "expanded")); x == "true" || x == "false" {
		set(true, platform.A11yExpandable)
		set(x == "true", platform.A11yExpanded)
	}
	if x := dom.LowerASCII(ariaAttr(n, "haspopup")); x != "" && x != "false" {
		set(true, platform.A11yHasPopup)
	}
	set(ariaTrue(n, "readonly") || n.HasAttr("readonly") && (n.Is(atom.Input) || n.Is(atom.Textarea)), platform.A11yReadOnly)
	set(ariaTrue(n, "modal") || n.Is(atom.Dialog) && n.Doc() != nil && n.Doc().Modal == n, platform.A11yModal)
	set(ariaTrue(n, "selected") || n.Is(atom.Option) && dom.Selected(n), platform.A11ySelected)
	set(dom.LowerASCII(ariaAttr(n, "orientation")) == "vertical", platform.A11yVertical)
	switch r {
	case "button", "link", "menuitem", "menuitemcheckbox", "menuitemradio", "tab", "option", "treeitem", "checkbox", "radio", "switch":
		if !off {
			act(platform.A11yPress)
		}
	}
	switch r {
	case "button":
		if n.Is(atom.Summary) {
			an.Role = platform.A11yDisclosure
			set(true, platform.A11yExpandable)
			set(n.Parent != nil && n.Parent.HasAttr("open"), platform.A11yExpanded)
		}
		if x := dom.LowerASCII(ariaAttr(n, "pressed")); x == "true" || x == "false" || x == "mixed" {
			an.Role = platform.A11ySwitch
			set(x == "true", platform.A11yChecked)
			set(x == "mixed", platform.A11yMixed)
		}
	case "checkbox", "radio", "switch", "menuitemcheckbox", "menuitemradio":
		x := dom.LowerASCII(ariaAttr(n, "checked"))
		if f := p.z.fieldAt(n); f != nil && n.Is(atom.Input) {
			set(p.z.form.value(f).checked, platform.A11yChecked)
			set(n.State&dom.Indeterminate != 0, platform.A11yMixed)
			break
		}
		set(x == "true", platform.A11yChecked)
		set(x == "mixed", platform.A11yMixed)
	case "heading":
		an.Level = 2
		if len(n.Tag) == 2 && n.Tag[0] == 'h' && n.Tag[1] >= '1' && n.Tag[1] <= '6' && n.Namespace == "" {
			an.Level = int(n.Tag[1] - '0')
		}
		if v, ok := style.HTMLInteger(ariaAttr(n, "level")); ok && v > 0 {
			an.Level = v
		}
	case "treeitem", "listitem", "row":
		if v, ok := style.HTMLInteger(ariaAttr(n, "level")); ok && v > 0 {
			an.Level = v
		}
	case "combobox":
		if n.Is(atom.Select) {
			an.Role = platform.A11yPopUpButton
		}
		an.Value, _ = p.t.holds(n, r, naming{seen: map[*dom.Node]bool{n: true}})
	case "textbox", "searchbox":
		if n.Is(atom.Input) && inputType(n) == "password" {
			set(true, platform.A11yProtected)
		}
		if n.Is(atom.Textarea) || ariaTrue(n, "multiline") || !n.Is(atom.Input) {
			an.Role = platform.A11yTextArea
			set(true, platform.A11yMultiline)
		}
		an.Value, _ = p.t.holds(n, r, naming{seen: map[*dom.Node]bool{n: true}})
	case "slider", "spinbutton", "scrollbar", "progressbar", "meter":
		p.number(n, an)
	}
}

// number is a slider's, or a gauge's, value.
func (p *ariaPage) number(n *dom.Node, an *platform.A11yNode) {
	get := func(name string, or float64) float64 {
		if v, ok := dom.ParseFloat(ariaAttr(n, name)); ok && !math.IsNaN(v) {
			return v
		}
		return or
	}
	an.Min, an.Max = 0, 100
	switch {
	case n.Is(atom.Meter):
		an.Num, an.Min, an.Max, an.HasNum = dom.MeterValue(n, "value"), dom.MeterValue(n, "min"), dom.MeterValue(n, "max"), true
	case n.Is(atom.Progress):
		if full, ok := dom.GaugeFull(n); ok {
			an.Num, an.Max, an.HasNum = full, 1, true
		}
	case n.Is(atom.Input):
		if v, err := strconv.ParseFloat(p.t.value(n), 64); err == nil {
			an.Num, an.HasNum = v, true
		}
		if v, ok := dom.ParseFloat(n.Attr("min")); ok {
			an.Min = v
		}
		if v, ok := dom.ParseFloat(n.Attr("max")); ok {
			an.Max = v
		}
	default:
		if ariaAttr(n, "valuenow") != "" {
			an.Min, an.Max = get("valuemin", 0), get("valuemax", 100)
			an.Num, an.HasNum = get("valuenow", 0), true
		}
	}
	an.Value = ariaAttr(n, "valuetext")
}

// frame describes the page in n, a frame, in element i.
func (p *ariaPage) frame(n *dom.Node, i int) {
	f := p.z.frames[n]
	if f == nil || f.child == nil {
		return
	}
	at := p.rect(n)
	c := style.Of(n)
	bx, by := float32(0), float32(0)
	if c != nil {
		bx, by = c.Border[3].Width, c.Border[0].Width
	}
	f.child.mu.Lock()
	k := f.child.zoomed()
	f.child.mu.Unlock()
	run := p.run
	p.page(f.child, i, at[0]+bx*p.k, at[1]+by*p.k, p.k*k)
	p.run = run
}

// AccessibleAct does what assistive technology asked of element id
// (zp.WebAccessible).
func (z *Zero) AccessibleAct(id uint32, a zp.WebElementAct) {
	z.post(func() {
		at, ok := z.ariaView.nodes[id]
		if !ok || !at.n.Connected() {
			return
		}
		n := at.n
		if n.Type != dom.ElementNode {
			n = n.ParentElement()
		}
		if n == nil {
			return
		}
		switch a {
		case zp.WebElementPress:
			if ok, _ := focusable(n); ok {
				at.z.setFocus(n, true)
			}
			at.z.keyClick(n)
		case zp.WebElementFocus:
			at.z.intoView(n, layout.Aim{Block: "nearest", Inline: "nearest"})
			if ok, _ := focusable(n); ok {
				at.z.setFocus(n, true)
			}
		case zp.WebElementShow:
			at.z.intoView(n, layout.Aim{Block: "nearest", Inline: "nearest"})
		}
	})
}
