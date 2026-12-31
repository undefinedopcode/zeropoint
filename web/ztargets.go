package web

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Scroll markers (CSS Overflow 5): the links of an element with
// scroll-target-group: auto and the ::scroll-markers in a
// ::scroll-marker-group, one of them :target-current, by what of what
// they go to shows. (What pressing the markers does is in zcarousel.go.)

// markState is what's been worked out of a page's scroll markers, and what
// it was from.
type markState struct {
	d       *zeroDoc
	version uint64
	laid    *layout.Page
	view    [2]float32
	scrolls map[*dom.Node][2]float32
	marked  map[*dom.Node]dom.State
}

const targetStates = dom.TargetCurrent | dom.TargetBefore | dom.TargetAfter

// nearTargets brings what's :target-current up to date with where things
// are and are scrolled to: once a frame.
func (z *Zero) nearTargets() {
	d, m := z.cur, &z.marks
	if !style.TargetsSaid.Load() && !style.CarouselSaid.Load() || d == nil || z.page == nil || d.needs.has(dueTree|dueLayout) {
		return
	}
	if m.d != d {
		*m = markState{d: d}
	}
	at := map[*dom.Node][2]float32{}
	for n := range z.scrolls {
		at[n] = z.bound(n)
	}
	view := z.bound(nil)
	if m.laid == z.page && m.version == d.dom.Version && m.view == view && maps.Equal(m.scrolls, at) {
		return
	}
	changed := z.buttonsOff()
	var show []*dom.Node
	now := map[*dom.Node]dom.State{}
	groups := z.page.MarkGroups()
	if style.TargetsSaid.Load() {
		groups = append(groups, z.targetGroups()...)
	}
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		var all, links []*dom.Node // (all: those of what isn't shown too)
		var targets []layout.Mark
		for _, l := range g {
			if n := z.markedBy(l); n.El != nil {
				all = append(all, l)
				if _, ok := z.page.ScrollersOf(n); ok {
					links, targets = append(links, l), append(targets, n)
				}
			}
		}
		is := -1
		if dom.IsCarousel(g[0]) {
			is = z.heldMark(z.page.GroupOf(g[0]), links)
		}
		if is < 0 {
			is = z.currentOf(targets)
		}
		if is < 0 {
			continue
		}
		s := dom.TargetBefore
		for _, l := range all {
			if now[l] = s; l == links[is] {
				now[l], s = dom.TargetCurrent, dom.TargetAfter
			}
		}
	}
	for n := range m.marked {
		if now[n] == 0 {
			now[n] = 0
		}
	}
	for n, s := range now {
		if n.State&targetStates == s {
			continue
		}
		if changed = true; s == dom.TargetCurrent && dom.IsCarousel(n) {
			show = append(show, n)
		}
		for _, x := range [...]dom.State{dom.TargetCurrent, dom.TargetBefore, dom.TargetAfter} {
			d.styler.SetState(n, x, x == s)
		}
	}
	z.focusFollows(m.marked, now)
	maps.DeleteFunc(now, func(_ *dom.Node, s dom.State) bool { return s == 0 })
	m.marked = now
	m.laid, m.version, m.view, m.scrolls = z.page, d.dom.Version, view, at
	if changed {
		z.restyled()
	}
	for _, n := range show {
		z.showCurrent(n)
	}
}

// targetGroups are the links in each element with scroll-target-group: auto,
// but those in another in it.
func (z *Zero) targetGroups() (out [][]*dom.Node) {
	var walk func(n *dom.Node, g int)
	walk = func(n *dom.Node, g int) {
		if n.Type == dom.ElementNode {
			c := style.Of(n)
			if c == nil || c.Display.Kind == style.DisplayNone {
				return
			}
			if g >= 0 && n.IsLink() {
				out[g] = append(out[g], n)
			}
			if c.SaidValue("scroll-target-group") == "auto" {
				g = len(out)
				out = append(out, nil)
			}
		}
		dom.FlatChildren(n, func(c *dom.Node) { walk(c, g) })
	}
	walk(z.cur.dom.Root, -1)
	return out
}

// markedBy is the element link (or scroll marker) l goes to, in its own document.
func (z *Zero) markedBy(l *dom.Node) layout.Mark {
	if dom.IsCarousel(l) {
		return layout.Mark{El: l.Pseudo.Of, Col: l.Pseudo.Col}
	}
	href, _ := l.Link()
	href = strings.TrimSpace(href)
	to, frag, ok := strings.Cut(href, "#")
	if !ok || frag == "" {
		return layout.Mark{}
	}
	if to != "" || z.cur.base != nil && z.cur.url != nil && noFragment(z.cur.base) != noFragment(z.cur.url) {
		u, err := z.cur.ref(href)
		if err != nil || z.cur.url == nil || noFragment(u) != noFragment(z.cur.url) {
			return layout.Mark{}
		}
	}
	return layout.Mark{El: fragmentElement(z.cur, frag)}
}

// currentOf is which of ns is the one that shows, in the scroll containers
// they're in: from the innermost that has them all inwards. (-1: none.)
func (z *Zero) currentOf(ns []layout.Mark) int {
	if len(ns) == 0 {
		return -1
	}
	in := make([][]*dom.Node, len(ns)) // the containers of each, the outermost first
	for i, n := range ns {
		cs, _ := z.page.ScrollersOf(n)
		slices.Reverse(cs)
		in[i] = cs
	}
	k := 0 // how deep the one looked in is
	for !slices.ContainsFunc(in, func(cs []*dom.Node) bool { return len(cs) <= k+1 || cs[k+1] != in[0][k+1] }) {
		k++
	}
	left := make([]int, len(ns))
	for i := range left {
		left[i] = i
	}
	for {
		s := in[left[0]][k]
		var items []layout.Mark
		var of [][]int
		for _, i := range left {
			x := ns[i]
			if len(in[i]) > k+1 {
				x = layout.Mark{El: in[i][k+1]} // (what it's in, in turn)
				if j := slices.Index(items, x); j >= 0 {
					of[j] = append(of[j], i)
					continue
				}
			}
			items, of = append(items, x), append(of, []int{i})
		}
		inf := float32(math.Inf(1))
		is := z.page.CurrentIn(layout.Scroller{El: s, At: z.bound(s), Lo: z.inReach(s, [2]float32{-inf, -inf}, true),
			Hi: z.inReach(s, [2]float32{inf, inf}, true), View: [2]float32{z.scrollX, z.scrollY}}, items)
		if is < 0 {
			return -1
		}
		left = of[is]
		if len(in[left[0]]) <= k+1 {
			return left[0]
		}
		k++
	}
}
