package web

// Inspecting a page, for devtools' Elements: its tree as far as it's
// opened (its frames' and shadow trees too), and of the element picked,
// its box, the rules that style it, its computed style and what listens
// on it. The page's thread makes a picture of it all (inspectView) that
// the devtools draw from; nothing of the page's is kept but the nodes in
// that, which go when the page does or the devtools close.

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

const (
	inspectKids = 400  // a node's children shown
	inspectAll  = 3000 // nodes shown
	inspectPace = 700 * time.Millisecond
)

// inspected is a node, and the engine whose page it's in.
type inspected struct {
	z *Zero
	n *dom.Node
}

// inspector is a tab's inspection (its top page's engine's).
type inspector struct {
	on      atomic.Bool
	picking atomic.Bool // the next press in the page picks what it's on
	hook    atomic.Pointer[func()]

	mu    sync.Mutex
	open  map[string]bool
	sel   string
	mark  bool // the one picked is marked on the page
	view  inspectView
	seq   uint64
	show  string // the one picked on the page, for the tree to scroll to
	busy  bool   // a new view's been asked for
	asked time.Time

	// the page's thread's:
	nodes map[string]inspected
	ids   map[*dom.Node]string
	next  int
	over  inspected // under the pointer, while picking
	menu  inspected // what the context menu was opened on
}

// inspectView is what's shown.
type inspectView struct {
	items []zp.TreeItem
	el    *inspectEl // the one picked (nil: none)
}

// inspectEl is what's known of the element picked.
type inspectEl struct {
	id, label  string
	path       string
	boxed      bool
	at         [4]float32 // its border box in the view (its frame's)
	m, b, p    [4]float32 // margins, borders, padding: top right bottom left
	rules      []inspectRules
	computed   [][2]string
	attrs      [][2]string
	listeners  [][2]string // the event, and where the function is
	html       string
	scriptless bool
}

// inspectRules are the rules for the element, one of its pseudo-elements,
// or what it inherits from an ancestor.
type inspectRules struct {
	title string
	rules []style.Explained
}

// inspect turns inspecting on or off. (Any goroutine.)
func (z *Zero) inspect(on bool) {
	in := &z.top().ins
	if in.on.Swap(on) == on {
		return
	}
	if on {
		z.inspectAgain()
		return
	}
	in.picking.Store(false)
	in.mu.Lock()
	in.view, in.sel, in.open = inspectView{}, "", nil
	in.seq++
	in.mu.Unlock()
	z.post(func() { in.forget() })
}

// forget lets go of the page's nodes. (Its thread.)
func (in *inspector) forget() {
	in.mu.Lock()
	in.open = nil
	in.mu.Unlock()
	in.nodes, in.ids = nil, nil
	in.over, in.menu = inspected{}, inspected{}
}

// forgetOf lets go of the nodes of z's pages. (Its thread.)
func (in *inspector) forgetOf(z *Zero) {
	if z.host == nil {
		in.forget()
		return
	}
	for id, at := range in.nodes {
		if at.z == z {
			delete(in.nodes, id)
			delete(in.ids, at.n)
		}
	}
	if in.over.z == z {
		in.over = inspected{}
	}
	if in.menu.z == z {
		in.menu = inspected{}
	}
}

// inspectAgain has the view made again, if it's not been asked for.
func (z *Zero) inspectAgain() {
	in := &z.top().ins
	in.mu.Lock()
	if in.busy {
		in.mu.Unlock()
		return
	}
	in.busy, in.asked = true, time.Now()
	in.mu.Unlock()
	z.top().postQuiet(func() { z.top().doInspect() })
}

// inspectStale asks for the view again if it's been a while (the page may
// have changed).
func (z *Zero) inspectStale() {
	in := &z.top().ins
	in.mu.Lock()
	old := time.Since(in.asked) > inspectPace
	in.mu.Unlock()
	if old && in.on.Load() {
		z.inspectAgain()
	}
}

func (z *Zero) inspectSeq() uint64 {
	in := &z.top().ins
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.seq
}

// inspected is what's to be shown: the tree, which of it's open, the one
// picked, and the last picked on the page.
func (z *Zero) inspected() (v inspectView, open map[string]bool, sel, show string) {
	in := &z.top().ins
	in.mu.Lock()
	defer in.mu.Unlock()
	open = map[string]bool{}
	for k, on := range in.open {
		open[k] = on
	}
	return in.view, open, in.sel, in.show
}

// inspectOpen opens or closes a node, inspectSelect picks one, and
// inspectMark has the one picked marked on the page, or not.
func (z *Zero) inspectOpen(id string, open bool) {
	in := &z.top().ins
	in.mu.Lock()
	if in.open == nil {
		in.open = map[string]bool{}
	}
	in.open[id] = open
	in.mu.Unlock()
	z.inspectAgain()
}

func (z *Zero) inspectSelect(id string) {
	in := &z.top().ins
	in.mu.Lock()
	in.sel = id
	in.mu.Unlock()
	z.inspectAgain()
}

func (z *Zero) inspectMark(on bool) {
	in := &z.top().ins
	in.mu.Lock()
	was := in.mark
	in.mark = on
	in.mu.Unlock()
	if was != on {
		z.top().redraw()
	}
}

// inspectShow scrolls the page to the one picked.
func (z *Zero) inspectShow() {
	top := z.top()
	top.post(func() {
		if at, ok := top.ins.nodes[top.ins.selected()]; ok && at.n.Connected() {
			at.z.intoView(at.n, layout.Aim{Block: "center", Inline: "nearest"})
			top.redraw()
		}
	})
}

func (in *inspector) selected() string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.sel
}

// inspectNode picks a node: its ancestors open to show it. (The page's
// thread.)
func (z *Zero) inspectNode(at inspected) {
	top := z.top()
	in := &top.ins
	if at.n = element(at.n); at.n == nil {
		return
	}
	id := in.id(at)
	in.mu.Lock()
	if in.open == nil {
		in.open = map[string]bool{}
	}
	in.sel, in.show = id, id
	in.mu.Unlock()
	for {
		p := at.n.Parent
		switch {
		case p == nil && at.n.IsShadowRoot():
			p = at.n.Host()
		case p == nil && at.z.host != nil:
			at = inspected{at.z.host.parent, at.z.host.el}
			p = at.n
		}
		if p == nil {
			break
		}
		at.n = p
		pid := in.id(at)
		in.mu.Lock()
		in.open[pid] = true
		in.mu.Unlock()
	}
	in.mu.Lock()
	in.busy = true
	in.mu.Unlock()
	top.doInspect()
}

// id names a node.
func (in *inspector) id(at inspected) string {
	if id, ok := in.ids[at.n]; ok {
		return id
	}
	if in.ids == nil {
		in.ids, in.nodes = map[*dom.Node]string{}, map[string]inspected{}
	}
	in.next++
	id := strconv.Itoa(in.next)
	in.ids[at.n], in.nodes[id] = id, at
	return id
}

// doInspect makes the view of the page as it is. (The page's thread, on
// the top engine.)
func (z *Zero) doInspect() {
	in := &z.ins
	if !in.on.Load() {
		in.forget()
		in.mu.Lock()
		in.busy = false
		in.mu.Unlock()
		return
	}
	in.mu.Lock()
	open, sel := map[string]bool{}, in.sel
	for k, on := range in.open {
		open[k] = on
	}
	first := in.open == nil
	in.mu.Unlock()

	was := in.nodes
	old := in.ids
	in.nodes, in.ids = map[string]inspected{}, map[*dom.Node]string{}
	idOf := func(at inspected) string {
		if id, ok := old[at.n]; ok {
			in.ids[at.n], in.nodes[id] = id, at
			return id
		}
		return in.id(at)
	}
	left := inspectAll
	var kids func(at inspected) []zp.TreeItem
	item := func(at inspected, depth int) (zp.TreeItem, bool) {
		n := at.n
		if n.Type == dom.TextNode && strings.TrimSpace(n.Data) == "" {
			return zp.TreeItem{}, false
		}
		left--
		it := zp.TreeItem{ID: idOf(at), Label: inspectLabel(n)}
		if first && depth < 3 && (n.Tag == "html" || n.Tag == "body") {
			open[it.ID] = true
		}
		has := inspectHas(at)
		if has && !(n.FirstChild != nil && n.FirstChild == n.LastChild && n.FirstChild.Type == dom.TextNode && n.Shadow() == nil && len(n.FirstChild.Data) < 80) {
			it.HasKids = true
			if open[it.ID] {
				it.Kids = kids(at)
			}
		}
		return it, true
	}
	depth := 0
	kids = func(at inspected) []zp.TreeItem {
		depth++
		defer func() { depth-- }()
		var out []zp.TreeItem
		add := func(at inspected, label string) {
			if it, ok := item(at, depth); ok {
				if label != "" {
					it.Label = label
				}
				out = append(out, it)
			}
		}
		if s := at.n.Shadow(); s != nil {
			add(inspected{at.z, s}, "#shadow-root")
		}
		if f := at.z.frames[at.n]; f != nil && f.child.cur != nil && f.child.cur.dom != nil {
			add(inspected{f.child, f.child.cur.dom.Root}, "#document")
			return out
		}
		more := false
		for k := at.n.FirstChild; k != nil; k = k.Next {
			if id := old[k]; (len(out) >= inspectKids || left <= 0) && (id == "" || id != sel && !open[id]) {
				more = true // (but what's picked is there, and what it's in)
				continue
			}
			add(inspected{at.z, k}, "")
		}
		if more {
			out = append(out, zp.TreeItem{ID: idOf(at) + "+", Label: "… more, not shown"})
		}
		return out
	}
	var v inspectView
	if z.cur != nil && z.cur.dom != nil {
		v.items = kids(inspected{z, z.cur.dom.Root})
	}
	if at, ok := was[sel]; ok && sel != "" && at.n.Connected() && at.z.cur != nil && at.n.Doc() == at.z.cur.dom {
		idOf(at) // (it may be in what's closed)
		v.el = at.describe(sel)
	} else {
		sel = ""
	}
	in.mu.Lock()
	in.busy = false
	in.open = map[string]bool{}
	for k, on := range open {
		if _, ok := in.nodes[k]; ok { // (those of a page left are forgotten)
			in.open[k] = on
		}
	}
	if in.sel != sel && sel == "" && was != nil {
		in.sel = ""
	}
	changed := !reflect.DeepEqual(v, in.view)
	if changed || first {
		in.view = v
		in.seq++
	}
	in.mu.Unlock()
	if changed {
		z.redraw()
	}
}

// inspectHas says whether there's anything in a node.
func inspectHas(at inspected) bool {
	return at.n.FirstChild != nil || at.n.Shadow() != nil || at.z.frames[at.n] != nil
}

// inspectLabel is a node as the tree shows it.
func inspectLabel(n *dom.Node) string {
	short := func(s string, most int) string {
		s = strings.Join(strings.Fields(s), " ")
		if r := []rune(s); len(r) > most {
			return string(r[:most]) + "…"
		}
		return s
	}
	switch n.Type {
	case dom.TextNode:
		return strconv.Quote(short(n.Data, 120))
	case dom.CommentNode:
		return "<!-- " + short(n.Data, 80) + " -->"
	case dom.DoctypeNode:
		return "<!DOCTYPE " + n.Data + ">"
	case dom.ElementNode:
	default:
		return nodeSummary(n)
	}
	var sb strings.Builder
	sb.WriteString("<" + n.Tag)
	for i, a := range n.Attrs {
		if i == 8 {
			sb.WriteString(" …")
			break
		}
		sb.WriteString(" " + a.Name)
		if a.Value != "" {
			sb.WriteString(`="` + short(a.Value, 60) + `"`)
		}
	}
	sb.WriteString(">")
	if k := n.FirstChild; k != nil && k == n.LastChild && k.Type == dom.TextNode && len(k.Data) < 80 {
		sb.WriteString(short(k.Data, 80) + "</" + n.Tag + ">")
	}
	return sb.String()
}

// rect is where the node's border box is in its page's view.
func (at inspected) rect() ([4]float32, bool) {
	z := at.z
	if z.page == nil {
		return [4]float32{}, false
	}
	if z.js != nil && !z.js.closed && z.js.d == z.cur {
		return z.js.viewRect(at.n)
	}
	r, ok := z.page.RectOf(at.n)
	r[0], r[1] = r[0]-z.scrollX, r[1]-z.scrollY
	return r, ok
}

// describe is what's known of an element. (The page's thread.)
func (at inspected) describe(id string) *inspectEl {
	n, z := at.n, at.z
	el := &inspectEl{id: id, label: nodeSummary(n)}
	if n.Type != dom.ElementNode {
		el.html = n.Data
		return el
	}
	el.path = cssPath(n)
	for _, a := range n.Attrs {
		el.attrs = append(el.attrs, [2]string{a.Name, a.Value})
	}
	if r, ok := at.rect(); ok {
		el.at, el.boxed = r, true
		if b := z.page.BoxOf(n); b != nil {
			el.m, el.b, el.p = b.M, b.B, b.P
		}
	}
	const most = 64 << 10
	if el.html = n.HTML(true); len(el.html) > most {
		el.html = strings.ToValidUTF8(el.html[:most], "") + "\n… (more)"
	}
	if z.cur == nil || z.cur.styler == nil {
		return el
	}
	st := z.cur.styler
	el.rules = append(el.rules, inspectRules{"", st.Explain(n, "")})
	c := style.Of(n)
	if c == nil {
		return el
	}
	for _, p := range []struct {
		name string
		s    *style.Style
	}{{"before", c.Before}, {"after", c.After}, {"marker", c.Marker}, {"first-letter", c.Letter}, {"first-line", c.Line}} {
		if p.s != nil {
			if rs := st.Explain(n, p.name); len(rs) > 0 {
				el.rules = append(el.rules, inspectRules{"::" + p.name, rs})
			}
		}
	}
	set := map[string]bool{} // what's been given a value nearer
	note := func(rs []style.Explained) {
		for _, r := range rs {
			for _, d := range r.Decls {
				if d.Inherits && !d.Refused {
					set[d.Name] = true
				}
			}
		}
	}
	note(el.rules[0].rules)
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		var rs []style.Explained
		for _, r := range st.Explain(p, "") {
			if r.Origin == style.UA {
				continue
			}
			r.Decls = slices.DeleteFunc(slices.Clone(r.Decls), func(d style.ExplainedDecl) bool {
				return !d.Inherits || strings.HasPrefix(d.Name, "--")
			})
			for i := range r.Decls {
				r.Decls[i].Over = r.Decls[i].Over || set[r.Decls[i].Name]
			}
			if len(r.Decls) > 0 {
				rs = append(rs, r)
			}
		}
		note(rs)
		if len(rs) > 0 {
			el.rules = append(el.rules, inspectRules{"Inherited from " + nodeSummary(p), rs})
		}
	}
	for _, p := range style.ComputedNames() {
		if v, ok := style.ValueIn(c.Style, p, el.at[2], el.at[3], el.boxed); ok {
			el.computed = append(el.computed, [2]string{p, v})
		}
	}
	e := z.scriptsOn()
	if e == nil {
		el.scriptless = true
		return el
	}
	where := func(fn js.Value) string {
		o := fn.Object()
		if o == nil {
			return ""
		}
		file, name, _ := o.FunctionPlace()
		if name == "" {
			name = "(anonymous)"
		}
		return strings.TrimSpace(name + "  " + shortSource(file))
	}
	for typ, ls := range e.listeners[n] {
		for _, l := range ls {
			if !l.removed {
				s := where(l.fn)
				for _, x := range []struct {
					on   bool
					name string
				}{{l.capture, "capture"}, {l.once, "once"}, {l.passive, "passive"}} {
					if x.on {
						s += " · " + x.name
					}
				}
				el.listeners = append(el.listeners, [2]string{typ, s})
			}
		}
	}
	for typ, fn := range e.handlers[n] {
		if s := where(fn); s != "" {
			el.listeners = append(el.listeners, [2]string{typ, s + " · handler"})
		}
	}
	slices.SortFunc(el.listeners, func(a, b [2]string) int { return strings.Compare(a[0]+a[1], b[0]+b[1]) })
	return el
}

// cssPath is a selector for n alone, as far as its nearest ID.
func cssPath(n *dom.Node) string {
	var parts []string
	for ; n != nil && n.Type == dom.ElementNode; n = n.Parent {
		if id := n.ID(); id != "" && !strings.ContainsAny(id, " .:#[]()/\\\"'") && (id[0] > '9' || id[0] < '0') {
			parts = append(parts, "#"+id)
			break
		}
		s, i, same := n.Tag, 1, false
		if n.Parent != nil {
			for k := n.Parent.FirstChild; k != nil; k = k.Next {
				if k.Type == dom.ElementNode && k.Tag == n.Tag && k != n {
					same = true
				}
			}
			for k := n.Prev; k != nil; k = k.Prev {
				if k.Type == dom.ElementNode && k.Tag == n.Tag {
					i++
				}
			}
		}
		if same {
			s += ":nth-of-type(" + strconv.Itoa(i) + ")"
		}
		parts = append(parts, s)
	}
	slices.Reverse(parts)
	return strings.Join(parts, " > ")
}

// inspectAt is what's at a point of the view, in the frame it's in.
func (z *Zero) inspectAt(x, y float32) inspected {
	if z.page == nil {
		return inspected{}
	}
	if f := z.frameAt(x, y); f != nil && f.child.page != nil {
		if at := f.child.inspectAt((x-f.vx)/f.zoomOr1(), (y-f.vy)/f.zoomOr1()); at.n != nil {
			return at
		}
	}
	n, _ := z.hitAt(x, y)
	return inspected{z, element(n)}
}

// inspectPointer takes the pointer while an element's being picked: it
// reports whether it did.
func (z *Zero) inspectPointer(e zp.WebPointer) bool {
	in := &z.ins
	if !in.picking.Load() {
		return false
	}
	switch e.Action {
	case zp.WebMove:
		if at := z.inspectAt(e.X, e.Y); at != in.over {
			in.over = at
			z.redraw()
		}
	case zp.WebPress:
		at := z.inspectAt(e.X, e.Y)
		in.over = inspected{}
		in.picking.Store(false)
		z.inspectNode(at)
		in.mu.Lock()
		in.seq++
		in.mu.Unlock()
		z.redraw()
	case zp.WebLeave:
		in.over = inspected{}
		z.redraw()
	}
	return true
}

// The marked box's parts' colours, as browsers' devtools have them.
var (
	inspectContent = zp.RGB(111, 168, 220).WithAlpha(0.5)
	inspectPadding = zp.RGB(147, 196, 125).WithAlpha(0.5)
	inspectBorder  = zp.RGB(255, 229, 153).WithAlpha(0.6)
	inspectMargin  = zp.RGB(246, 178, 107).WithAlpha(0.5)
)

// paintInspected marks the element under the pointer (picking one) or
// the one picked: its margins, borders, padding and content, and its
// name and size.
func (z *Zero) paintInspected(p *zp.Painter) {
	in := &z.ins
	if !in.on.Load() {
		return
	}
	at := in.over
	if at.n == nil {
		in.mu.Lock()
		on, sel := in.mark, in.sel
		in.mu.Unlock()
		if !on || in.picking.Load() {
			return
		}
		at = in.nodes[sel]
	}
	if at.n = element(at.n); at.n == nil || !at.n.Connected() || at.z.page == nil {
		return
	}
	r, ok := at.rect()
	if !ok {
		return
	}
	var m, b, pd [4]float32
	if bx := at.z.page.BoxOf(at.n); bx != nil {
		m, b, pd = bx.M, bx.B, bx.P
	}
	size := fmt.Sprintf("%s  %.4g × %.4g", inspectName(at.n), r[2], r[3])
	k := float32(1)
	for o := at.z; o.host != nil && o.host.parent != nil; o = o.host.parent { // (out of its frames)
		f := o.host.parent.frames[o.host.el]
		if f == nil {
			return
		}
		fk := f.zoomOr1()
		r = [4]float32{f.vx + r[0]*fk, f.vy + r[1]*fk, r[2] * fk, r[3] * fk}
		k *= fk
	}
	for i := range 4 {
		m[i], b[i], pd[i] = max(0, m[i]*k), b[i]*k, pd[i]*k
	}
	// ring fills between a box and the one w in from it.
	ring := func(r, w [4]float32, c zp.Color) [4]float32 {
		in := [4]float32{r[0] + w[3], r[1] + w[0], max(0, r[2]-w[1]-w[3]), max(0, r[3]-w[0]-w[2])}
		for _, s := range [][4]float32{{r[0], r[1], r[2], w[0]}, {r[0], r[1] + r[3] - w[2], r[2], w[2]},
			{r[0], in[1], w[3], in[3]}, {r[0] + r[2] - w[1], in[1], w[1], in[3]}} {
			if s[2] > 0 && s[3] > 0 {
				p.Rect(s[0], s[1], s[2], s[3], c)
			}
		}
		return in
	}
	ring([4]float32{r[0] - m[3], r[1] - m[0], r[2] + m[1] + m[3], r[3] + m[0] + m[2]}, m, inspectMargin)
	c := ring(ring(r, b, inspectBorder), pd, inspectPadding)
	p.Rect(c[0], c[1], c[2], c[3], inspectContent)

	w, h := p.Size()
	st := zp.TextStyle{Color: zp.RGB(255, 255, 255), Size: 12}
	tw, th := p.MeasureText(size, st)
	y := r[1] - m[0] - th - 10
	if y < 0 {
		y = min(r[1]+r[3]+m[2]+4, h-th-8)
	}
	y = max(2, y)
	x := max(2, min(r[0], w-tw-18))
	p.Box(x, y, tw+14, th+6, zp.BoxStyle{Fill: zp.RGB(40, 42, 54), Radius: [4]float32{4, 4, 4, 4}})
	p.Text(x+7, y+3, size, st)
}

// inspectName is an element's tag, ID and classes, as a selector.
func inspectName(n *dom.Node) string {
	s := n.Tag
	if id := n.ID(); id != "" {
		s += "#" + id
	}
	for i, c := range n.Classes() {
		if i == 3 {
			s += "…"
			break
		}
		s += "." + c
	}
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60]) + "…"
	}
	return s
}
