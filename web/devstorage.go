package web

// The devtools' Storage panel: what the page and its frames have stored,
// by where it's kept, and each item of it, which can be taken out.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// devStore is the Storage panel's state.
type devStore struct {
	area  string // the one shown
	table zp.Table
	// filter narrows the items; side and ratio are the splits'.
	filter      zp.FilterState
	side, ratio float32
	closed      map[string]bool // the tree's items closed
	shown       []*StoreItem    // the table's rows
}

func newDevStore(id string) devStore {
	s := devStore{side: 0.3, ratio: 0.6}
	s.filter.ID = id + ".store.filter"
	s.table = zp.Table{ID: id + ".store", RowH: 24, Columns: []zp.Column{
		{Key: "name", Title: "Name", Width: 150, Sortable: true},
		{Key: "value", Title: "Value", Width: 140, Fill: true, Sortable: true},
		{Key: "size", Title: "Size", Width: 74, Numeric: true, Sortable: true},
	}}
	return s
}

// storeKinds are the areas' names.
var storeKinds = map[string]string{StoreCookies: "Cookies", StoreLocal: "Local storage", StoreSession: "Session storage",
	StoreDatabase: "Database", StoreCache: "Cache", StoreWorkers: "Service workers"}

// storeMayDrop says whether an area's items can be taken out here.
func storeMayDrop(kind string) bool {
	return kind == StoreCookies || kind == StoreLocal || kind == StoreSession
}

func (d *DevTools) storeEvent(z *Zero, ev zp.Event) bool {
	s, id := &d.store, d.ID+".store"
	if s.filter.Event(ev) {
		return true
	}
	if te, ok := (zp.Tree{ID: id + ".tree"}).Event(ev); ok {
		switch te.Kind {
		case zp.TreeSelect, zp.TreeActivate:
			if strings.Contains(te.Item, "|") && te.Item != s.area {
				s.area = te.Item
				s.table.Selected, s.table.Cursor = nil, ""
				if z != nil {
					z.storeLook(s.area, true)
				}
			}
		case zp.TreeOpen, zp.TreeClose:
			if s.closed == nil {
				s.closed = map[string]bool{}
			}
			s.closed[te.Item] = te.Kind == zp.TreeClose
		}
		return true
	}
	if te, ok := s.table.Event(ev); ok {
		s.table.Apply(te)
		return true
	}
	switch e := ev.(type) {
	case zp.SplitChanged:
		switch e.ID {
		case id + ".side":
			s.side = e.Ratio
			return true
		case id + ".split":
			s.ratio = e.Ratio
			return true
		}
	case zp.Click:
		if z == nil {
			return false
		}
		switch e.ID {
		case id + ".drop":
			if it := s.picked(); it != nil && it.Key != "" {
				z.storeRemove(s.area, it.Key)
				s.table.Selected, s.table.Cursor = nil, ""
			}
			return true
		case id + ".dropall":
			z.storeRemove(s.area, "")
			s.table.Selected, s.table.Cursor = nil, ""
			return true
		case id + ".copy":
			if it := s.picked(); it != nil && d.Copy != nil {
				d.Copy(it.Value)
			}
			return true
		}
	}
	return false
}

// picked is the item picked, if there's one.
func (s *devStore) picked() *StoreItem {
	for _, it := range s.shown {
		if s.table.Selected[it.Key] {
			return it
		}
	}
	return nil
}

func (d *DevTools) storePanel(t *zp.Theme, z *Zero) *zp.El {
	s, id := &d.store, d.ID+".store"
	if z == nil {
		return zp.Col(devNote(t, "No page.")).Grow(1)
	}
	areas := z.storeAreas()
	at := slices.IndexFunc(areas, func(a StoreArea) bool { return a.Key == s.area })
	if at < 0 && len(areas) > 0 { // (another page's: the same kind of its own)
		kind, _, _ := strings.Cut(s.area, "|")
		at = max(0, slices.IndexFunc(areas, func(a StoreArea) bool { return a.Kind == kind }))
		s.area = areas[at].Key
		s.table.Selected, s.table.Cursor = nil, ""
	}
	z.storeLook(s.area, false)
	if at < 0 {
		return zp.Col(devNote(t, "Nothing can be stored by this page.")).Grow(1)
	}
	tree := zp.TreeView(t, s.tree(id, areas)).Grow(1).H(zp.Px(0))
	return zp.Split(t, id+".side", false, s.side, zp.Col(tree).Grow(1).MinH(zp.Px(0)), d.storeItemsPanel(t, &areas[at])).Grow(1).MinH(zp.Px(0))
}

// tree is the areas, under whose they are.
func (s *devStore) tree(id string, areas []StoreArea) zp.Tree {
	tr := zp.Tree{ID: id + ".tree", Selected: s.area, Open: map[string]bool{}}
	for _, a := range areas {
		if n := len(tr.Items); n == 0 || tr.Items[n-1].ID != a.Of {
			tr.Items = append(tr.Items, zp.TreeItem{ID: a.Of, Label: a.Of})
			tr.Open[a.Of] = !s.closed[a.Of]
		}
		label := storeKinds[a.Kind]
		if a.Name != "" {
			label += ": " + a.Name
		}
		of := &tr.Items[len(tr.Items)-1]
		of.Kids = append(of.Kids, zp.TreeItem{ID: a.Key, Label: label, Badge: strconv.Itoa(a.Count)})
	}
	return tr
}

func (d *DevTools) storeItemsPanel(t *zp.Theme, a *StoreArea) *zp.El {
	s, id := &d.store, d.ID+".store"
	s.shown = nil
	for i := range a.Items {
		it := &a.Items[i]
		if !s.filter.Active() || s.filter.Matches(it.Name, it.Value) {
			s.shown = append(s.shown, it)
		}
	}
	if col := s.table.Sort; col != "" {
		slices.SortStableFunc(s.shown, func(x, y *StoreItem) int {
			c := 0
			switch col {
			case "name":
				c = cmp.Compare(x.Name, y.Name)
			case "value":
				c = cmp.Compare(x.Value, y.Value)
			case "size":
				c = cmp.Compare(x.Size, y.Size)
			}
			if s.table.Desc {
				return -c
			}
			return c
		})
	}
	s.table.Keys = make([]string, len(s.shown))
	for i, it := range s.shown {
		s.table.Keys[i] = it.Key
	}
	rows := s.shown
	s.table.Cell = func(row, col int) *zp.El {
		it := rows[row]
		text := it.Name
		switch s.table.Columns[col].Key {
		case "value":
			text = oneLine(it.Value, 200)
		case "size":
			text = netSize(int64(it.Size))
		}
		return zp.Text(text).Size(t.FontSize - 1).Ellipsis()
	}
	bar := zp.Row(zp.FilterField(t, &s.filter, "Filter"), zp.Spacer()).Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Wrap()
	it := s.picked()
	if storeMayDrop(a.Kind) {
		if it != nil {
			bar.Kids(zp.Button(t, id+".drop", "Delete").Tooltip("Delete the one picked"))
		}
		if a.Count > 0 {
			bar.Kids(zp.Button(t, id+".dropall", "Delete all").Tooltip("Delete all that's in this list"))
		}
	}
	table := zp.DataTable(t, &s.table).Grow(1).H(zp.Px(0))
	if len(s.shown) == 0 {
		table = devNote(t, "Nothing stored.").Grow(1)
		if len(a.Items) > 0 {
			table = devNote(t, "Nothing matches.").Grow(1)
		}
	}
	top := zp.Col(bar, table).Grow(1).MinH(zp.Px(0))
	if a.Count > len(a.Items) && len(a.Items) > 0 {
		top.Kids(devNote(t, "The first "+strconv.Itoa(len(a.Items))+" of "+strconv.Itoa(a.Count)+"."))
	}
	if it == nil {
		return top
	}
	return zp.Split(t, id+".split", true, s.ratio, top, d.storeDetail(t, it)).Grow(1).MinH(zp.Px(0))
}

func (d *DevTools) storeDetail(t *zp.Theme, it *StoreItem) *zp.El {
	rows := []*zp.El{devPair(t, "Name", it.Name, t.Text)}
	for _, kv := range it.Info {
		rows = append(rows, devPair(t, kv[0], kv[1], t.Text))
	}
	if it.Value != "" {
		head := zp.Row(devHead(t, "Value"), zp.Spacer()).Align(zp.Center).Shrink(0)
		if d.Copy != nil {
			head.Kids(zp.Button(t, d.ID+".store.copy", "Copy"))
		}
		text := it.Value
		if c := text[0]; c == '{' || c == '[' {
			var b bytes.Buffer
			if json.Indent(&b, []byte(text), "", "  ") == nil {
				text = b.String()
			}
		}
		rows = append(rows, head, zp.RichText(t, "", zp.Span{Text: text}).Mono().Size(t.FontSize-1).Wrap().Padding(2, 8).Shrink(0))
	}
	return zp.Scroll(rows...).Grow(1).H(zp.Px(0)).SelectableText().ID(d.ID + ".store.detail")
}

// oneLine is s's start, on one line.
func oneLine(s string, n int) string {
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "") + "…"
	}
	return strings.Join(strings.Fields(s), " ")
}

// storageJSON is what's stored, for a trace: the values only if secrets
// are wanted (they're what signs the user in).
func (z *Zero) storageJSON(secrets bool) []byte {
	got := make(chan []StoreArea, 1)
	z.postQuiet(func() { got <- z.stored(func(*StoreArea) bool { return true }) })
	var areas []StoreArea
	select {
	case areas = <-got:
	case <-time.After(5 * time.Second):
		return nil
	}
	areas = slices.DeleteFunc(areas, func(a StoreArea) bool { return a.Count == 0 })
	if !secrets {
		for i := range areas {
			for j := range areas[i].Items {
				it := &areas[i].Items[j]
				it.Key, it.Value = "", ""
				if areas[i].Kind == StoreDatabase {
					it.Name = "" // (a record's key is as likely to be one)
				}
				it.Name = cleanText(it.Name)
				for k := range it.Info {
					it.Info[k][1] = cleanText(it.Info[k][1])
				}
				if areas[i].Kind == StoreCache {
					it.Info = it.Info[:min(2, len(it.Info))]
				}
			}
		}
	}
	if len(areas) == 0 {
		return nil
	}
	b, _ := json.MarshalIndent(areas, "", " ")
	return b
}
