package web

// The devtools' Elements panel: the page's tree, and of the element
// picked, the rules that style it, its box and computed style, and what
// listens on it.

import (
	"fmt"
	"strconv"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// devElements is the Elements panel's state.
type devElements struct {
	part   string // styles, computed, box, html
	filter zp.FilterState
	ratio  float32
	noMark bool // the one picked isn't marked on the page
	uaToo  bool // the browser's own rules are shown
}

func newDevElements(id string) devElements {
	e := devElements{part: "styles", ratio: 0.5}
	e.filter.ID = id + ".el.filter"
	return e
}

// elementsEvent updates the Elements panel from ev, if it's one of its.
func (d *DevTools) elementsEvent(z *Zero, ev zp.Event) bool {
	el, id := &d.els, d.ID+".el"
	if el.filter.Event(ev) {
		return true
	}
	if z == nil {
		return false
	}
	if te, ok := (zp.Tree{ID: id + ".tree"}).Event(ev); ok {
		switch te.Kind {
		case zp.TreeSelect:
			z.inspectSelect(te.Item)
		case zp.TreeOpen, zp.TreeClose:
			z.inspectOpen(te.Item, te.Kind == zp.TreeOpen)
		case zp.TreeActivate:
			z.inspectSelect(te.Item)
			z.inspectShow()
		}
		return true
	}
	switch e := ev.(type) {
	case zp.Selected:
		if e.ID == id+".part" {
			el.part = e.Value
			return true
		}
	case zp.SplitChanged:
		if e.ID == id+".split" {
			el.ratio = e.Ratio
			return true
		}
	case zp.Toggled:
		switch e.ID {
		case id + ".mark":
			el.noMark = !e.On
			return true
		case id + ".ua":
			el.uaToo = e.On
			return true
		}
	case zp.Click:
		switch e.ID {
		case id + ".pick":
			z.ins.picking.Store(!z.ins.picking.Load())
			return true
		case id + ".show":
			z.inspectShow()
			return true
		case id + ".copypath", id + ".copyhtml", id + ".copystyles":
			v, _, _, _ := z.inspected()
			if v.el == nil || d.Copy == nil {
				return true
			}
			switch e.ID {
			case id + ".copypath":
				d.Copy(v.el.path)
			case id + ".copyhtml":
				d.Copy(v.el.html)
			default:
				d.Copy(rulesText(v.el, el.uaToo))
			}
			return true
		}
	}
	return false
}

// elementsPanel is the Elements panel.
func (d *DevTools) elementsPanel(t *zp.Theme, z *Zero) *zp.El {
	el, id := &d.els, d.ID+".el"
	if z == nil {
		return zp.Col(devNote(t, "No page.")).Grow(1)
	}
	v, open, sel, show := z.inspected()
	z.inspectMark(!el.noMark)
	pick := zp.Button(t, id+".pick", "Pick").Tooltip("Pick an element by clicking on it in the page")
	if z.ins.picking.Load() {
		pick = zp.PrimaryButton(t, id+".pick", "Pick").Tooltip("Click an element in the page")
	}
	bar := zp.Row(pick,
		zp.Chip(t, zp.ChipSpec{ID: id + ".mark", Label: "Highlight", Toggle: true, On: !el.noMark}).ID(id+".mark"),
		zp.Spacer()).Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Wrap()
	if v.el != nil {
		bar.Kids(zp.Button(t, id+".show", "Scroll to").Tooltip("Scroll the page to it"))
		if d.Copy != nil {
			bar.Kids(zp.Button(t, id+".copypath", "Copy selector"), zp.Button(t, id+".copyhtml", "Copy HTML"))
		}
	}
	tree := zp.TreeView(t, zp.Tree{ID: id + ".tree", Items: v.items, Selected: sel, Open: open, Show: show}).Grow(1).H(zp.Px(0))
	if len(v.items) == 0 {
		tree = devNote(t, "Nothing yet.")
	}
	top := zp.Col(bar, tree).Grow(1).MinH(zp.Px(0))
	if v.el == nil {
		return zp.Col(top, devNote(t, "Pick an element to see what styles it. It's $0 in the console then.")).Grow(1).MinH(zp.Px(0))
	}
	return zp.Split(t, id+".split", true, el.ratio, top, d.elementDetail(t, v.el)).Grow(1).MinH(zp.Px(0))
}

func (d *DevTools) elementDetail(t *zp.Theme, x *inspectEl) *zp.El {
	el, id := &d.els, d.ID+".el"
	bar := zp.Row(zp.Segmented(t, id+".part", []zp.Option{{Value: "styles", Label: "Styles"}, {Value: "computed", Label: "Computed"},
		{Value: "box", Label: "Box"}, {Value: "events", Label: "Events"}, {Value: "html", Label: "HTML"}}, el.part).Shrink(0)).
		Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Wrap()
	var rows []*zp.El
	switch el.part {
	case "computed":
		bar.Kids(zp.FilterField(t, &el.filter, "Filter"))
		for _, p := range x.computed {
			if el.filter.Active() && !el.filter.Matches(p[0], p[1]) {
				continue
			}
			rows = append(rows, devPair(t, p[0], p[1], t.Text).Key(p[0]))
		}
	case "box":
		rows = boxRows(t, x)
	case "events":
		for i, l := range x.listeners {
			rows = append(rows, devPair(t, l[0], l[1], t.Text).Key(strconv.Itoa(i)))
		}
		if len(rows) == 0 {
			s := "Nothing listens on it itself. (What it's in may.)"
			if x.scriptless {
				s = "The page has no scripts running."
			}
			rows = append(rows, devNote(t, s))
		}
	case "html":
		return zp.Col(bar, zp.CodeView(t, id+".html."+x.id, x.html).Grow(1).H(zp.Px(0))).Grow(1).MinH(zp.Px(0))
	default:
		bar.Kids(zp.FilterField(t, &el.filter, "Filter"),
			zp.Chip(t, zp.ChipSpec{ID: id + ".ua", Label: "Browser's own", Toggle: true, On: el.uaToo}).ID(id+".ua"))
		if d.Copy != nil {
			bar.Kids(zp.Spacer(), zp.IconButton(t, id+".copystyles", zp.IconCopy).Tooltip("Copy the rules"))
		}
		rows = d.ruleRows(t, x)
	}
	return zp.Col(bar, zp.Scroll(rows...).Grow(1).H(zp.Px(0)).SelectableText().ID(id+"."+el.part+"."+x.id)).Grow(1).MinH(zp.Px(0))
}

// ruleRows are the rules that style the element, what wins first.
func (d *DevTools) ruleRows(t *zp.Theme, x *inspectEl) []*zp.El {
	el := &d.els
	var rows []*zp.El
	words := func(spans ...zp.Span) *zp.El {
		return zp.RichText(t, "", spans...).Mono().Size(t.FontSize - 1).Wrap().Grow(1).MinW(zp.Px(0))
	}
	for _, g := range x.rules {
		var out []*zp.El
		for _, r := range g.rules {
			if r.Origin == style.UA && !el.uaToo {
				continue
			}
			if el.filter.Active() && !ruleMatches(&el.filter, r) {
				continue
			}
			name, src := ruleName(r)
			head := zp.Row(words(zp.Span{Text: name + " {"}).Fg(t.Accent)).Gap(8).Padding(4, 8, 1, 8).Shrink(0)
			if src != "" {
				head.Kids(zp.RichText(t, "", zp.Span{Text: src}).Fg(t.TextDim).Size(t.FontSize - 2).Ellipsis().Shrink(1).MaxW(zp.Pct(40)).MinW(zp.Px(0)).Tooltip(r.Source))
			}
			for _, u := range r.Under {
				out = append(out, zp.Row(words(zp.Span{Text: u}).Fg(t.TextDim)).Padding(4, 8, 0, 8).Shrink(0))
			}
			out = append(out, head)
			for _, dc := range r.Decls {
				s := dc.Name + ": " + dc.Value
				if dc.Important {
					s += " !important"
				}
				fg, tip := t.Text, ""
				line := zp.Span{Text: s + ";"}
				switch {
				case dc.Refused:
					fg, tip = devWarnFg, "The engine doesn't know this property, or takes no such value"
					line.Text = "⚠ " + line.Text
				case dc.Over:
					fg, line.Strike = t.TextDim, true
				}
				e := zp.Row(words(line).Fg(fg)).Padding(1, 8, 1, 24).Shrink(0)
				if tip != "" {
					e.Tooltip(tip)
				}
				out = append(out, e)
			}
			out = append(out, zp.Row(words(zp.Span{Text: "}"}).Fg(t.Accent)).Padding(0, 8, 4, 8).Shrink(0))
		}
		if len(out) > 0 && g.title != "" {
			out = append([]*zp.El{devHead(t, g.title)}, out...)
		}
		rows = append(rows, out...)
	}
	if len(rows) == 0 {
		rows = append(rows, devNote(t, "No rules but the browser's own."))
	}
	return rows
}

func ruleMatches(f *zp.FilterState, r style.Explained) bool {
	texts := []string{r.Selector, r.Source}
	for _, d := range r.Decls {
		texts = append(texts, d.Name+": "+d.Value)
	}
	return f.Matches(texts...)
}

func ruleName(r style.Explained) (name, source string) {
	switch r.Kind {
	case "style":
		return "element.style", ""
	case "attributes":
		return "its attributes", ""
	case "hidden":
		return "hidden by a filter list", ""
	}
	switch r.Origin {
	case style.UA:
		return r.Selector, "the browser's"
	case style.User:
		return r.Selector, "the user's"
	}
	return r.Selector, shortSource(r.Source)
}

// rulesText is the rules as text, those that don't count marked.
func rulesText(x *inspectEl, ua bool) string {
	var sb strings.Builder
	for _, g := range x.rules {
		if g.title != "" {
			fmt.Fprintf(&sb, "/* %s */\n", g.title)
		}
		for _, r := range g.rules {
			if r.Origin == style.UA && !ua {
				continue
			}
			name, _ := ruleName(r)
			for _, u := range r.Under {
				fmt.Fprintf(&sb, "/* %s */ ", u)
			}
			fmt.Fprintf(&sb, "%s { /* %s */\n", name, r.Source)
			for _, d := range r.Decls {
				s := d.Name + ": " + d.Value
				if d.Important {
					s += " !important"
				}
				switch {
				case d.Refused:
					s = "/* refused: " + s + " */"
				case d.Over:
					s = "/* overridden: " + s + " */"
				default:
					s += ";"
				}
				sb.WriteString("  " + s + "\n")
			}
			sb.WriteString("}\n")
		}
	}
	return sb.String()
}

// boxRows are the element's box: where it is, and what it's made of.
func boxRows(t *zp.Theme, x *inspectEl) []*zp.El {
	if !x.boxed {
		return []*zp.El{devNote(t, "It has no box: it isn't laid out (display: none, or in something that isn't).")}
	}
	num := func(v float32) string {
		if v == 0 {
			return "–"
		}
		s := fmt.Sprintf("%.2f", v)
		return strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	small := func(s string) *zp.El { return zp.Text(s).Mono().Size(t.FontSize - 2).Fg(zp.RGB(20, 20, 20)) }
	wrap := func(name string, w [4]float32, c zp.Color, in *zp.El) *zp.El {
		return zp.Col(
			zp.Row(small(name), zp.Spacer(), small(num(w[0])), zp.Spacer(), small(name).Opacity(0)),
			zp.Row(small(num(w[3])), in, small(num(w[1]))).Gap(6).Align(zp.Center),
			zp.Row(small(num(w[2]))).Justify(zp.Center),
		).Gap(3).Padding(3, 6).Bg(c)
	}
	w := x.at[2] - x.b[1] - x.b[3] - x.p[1] - x.p[3]
	h := x.at[3] - x.b[0] - x.b[2] - x.p[0] - x.p[2]
	core := zp.Row(small(num(w)+" × "+num(h))).Padding(6, 24).Justify(zp.Center).Bg(zp.RGB(140, 182, 192))
	pic := wrap("margin", x.m, zp.RGB(249, 204, 157), wrap("border", x.b, zp.RGB(253, 221, 155), wrap("padding", x.p, zp.RGB(195, 208, 139), core)))
	rows := []*zp.El{zp.Row(pic).Justify(zp.Center).Padding(10).Shrink(0),
		devPair(t, "Position in the view", num(x.at[0])+", "+num(x.at[1]), t.Text),
		devPair(t, "Size", num(x.at[2])+" × "+num(x.at[3]), t.Text)}
	want := map[string]bool{"display": true, "position": true, "box-sizing": true, "float": true, "z-index": true, "overflow-x": true, "overflow-y": true}
	for _, p := range x.computed {
		if want[p[0]] {
			rows = append(rows, devPair(t, p[0], p[1], t.Text))
		}
	}
	return rows
}
