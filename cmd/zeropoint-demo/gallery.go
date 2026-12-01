package main

import (
	"strings"

	"github.com/undefinedopcode/zeropoint"
)

// The widget gallery: the toolkit's smaller widgets, a section each.

// galleryState is the gallery's.
type galleryState struct {
	density string // the segmented control's
	view    string
	loading bool   // the skeletons stand in for the cards
	chose   string // what the context menus last did
	pinned  map[string]bool
}

func newGalleryState() galleryState {
	return galleryState{density: "comfy", view: "grid", loading: true, chose: "Nothing yet.", pinned: map[string]bool{}}
}

func gallerySection(title, about string, body ...*zeropoint.El) *zeropoint.El {
	return zeropoint.Col(
		zeropoint.Text(title).Bold().Size(t.FontSize+2),
		zeropoint.Text(about).Fg(t.TextDim),
		zeropoint.Col(body...).Gap(12).Margin(6, 0, 0, 0),
	).Gap(4)
}

func gallery(s *state) *zeropoint.El {
	g := &s.gal
	cards := zeropoint.Row().Gap(12).Wrap()
	for i := range 3 {
		var body *zeropoint.El
		if g.loading {
			body = zeropoint.Col(
				zeropoint.Row(zeropoint.Skeleton(t).W(zeropoint.Px(32)).H(zeropoint.Px(32)).Radius(16),
					zeropoint.Col(zeropoint.Skeleton(t).W(zeropoint.Px(110)).H(zeropoint.Px(12)),
						zeropoint.Skeleton(t).W(zeropoint.Px(70)).H(zeropoint.Px(10))).Gap(6)).Gap(10).Align(zeropoint.Center),
				zeropoint.SkeletonText(t, 3),
			).Gap(14)
		} else {
			m := messages[i]
			body = zeropoint.Col(
				zeropoint.Text(m.subject).Bold(),
				zeropoint.Text(m.from).Fg(t.TextDim).Size(12),
				zeropoint.Text(m.body).MaxLines(3),
			).Gap(6)
		}
		cards.Kids(body.W(zeropoint.Px(240)).H(zeropoint.Px(130)).Padding(14).Radius(10).Bg(t.Surface).Border(1, t.Border).Key(messages[i].id))
	}
	loadLabel := "Load"
	if !g.loading {
		loadLabel = "Unload"
	}
	return zeropoint.Scroll(zeropoint.Col(
		gallerySection("Segmented control", "Equal-width choices; the highlight glides. Arrows move it when focused.",
			zeropoint.Segmented(t, "gal.density", []zeropoint.Option{
				{Value: "compact", Label: "Compact"}, {Value: "comfy", Label: "Comfortable"}, {Value: "roomy", Label: "Roomy"},
			}, g.density),
			zeropoint.Segmented(t, "gal.view", []zeropoint.Option{
				{Value: "list", Icon: zeropoint.IconRows, Detail: "List"},
				{Value: "grid", Icon: zeropoint.IconColumns, Detail: "Grid"},
				{Value: "split", Icon: zeropoint.IconSidebar, Detail: "Split"},
			}, g.view),
		),
		gallerySection("Spinner", "Working, length unknown. With reduced motion it breathes instead of turning.",
			zeropoint.Row(zeropoint.Spinner(t, 14, ""), zeropoint.Spinner(t, 20, ""), zeropoint.Spinner(t, 32, ""),
				zeropoint.Spinner(t, 16, "Connecting to pallid-owl…")).Gap(20).Align(zeropoint.Center),
		),
		gallerySection("Context menu", "Right-click a file, or focus one and press Shift+F10 or the Menu key.",
			galleryFiles(s),
			zeropoint.Text(g.chose).Fg(t.TextDim),
		),
		gallerySection("Skeleton", "Placeholders while content loads; one light passes over them all.",
			zeropoint.Button(t, "gal.load", loadLabel).Self(zeropoint.Start),
			cards,
		),
	).Gap(28).Padding(20, 24)).Grow(1)
}

var galleryFileNames = []string{"notes.md", "build.log", "main.go"}

// galleryFiles are rows with a context menu each.
func galleryFiles(s *state) *zeropoint.El {
	g := &s.gal
	col := zeropoint.Col().Gap(2).W(zeropoint.Px(360)).Padding(4).Radius(8).Bg(t.Surface).Border(1, t.Border)
	for _, f := range galleryFileNames {
		pin := "Pin"
		if g.pinned[f] {
			pin = "Unpin"
		}
		row := zeropoint.Row(zeropoint.Icon(zeropoint.IconColumns, 14).Fg(t.TextDim), zeropoint.Text(f))
		if g.pinned[f] {
			row.Kids(zeropoint.Spacer(), zeropoint.Badge(t, "pinned", t.Accent))
		}
		col.Kids(row.ID("file."+f).Focusable().Gap(8).Align(zeropoint.Center).Padding(6, 10).Radius(5).
			Hover(func(st *zeropoint.Style) { st.Background = t.Hover }).
			Focused(func(st *zeropoint.Style) { st.Background = t.Accent.WithAlpha(0.15) }).
			ContextMenu(func() *zeropoint.El {
				return zeropoint.Menu(t,
					zeropoint.MenuItem(t, "fm.open."+f, "Open", "Enter"),
					zeropoint.MenuItem(t, "fm.rename."+f, "Rename…", "F2"),
					zeropoint.MenuItem(t, "fm.pin."+f, pin, ""),
					zeropoint.MenuSeparator(t),
					zeropoint.MenuItem(t, "fm.delete."+f, "Move to Trash", "Delete"),
				)
			}))
	}
	return col
}

// galleryEvent handles the gallery's events.
func galleryEvent(s *state, ev zeropoint.Event) bool {
	g := &s.gal
	switch e := ev.(type) {
	case zeropoint.Selected:
		switch e.ID {
		case "gal.density":
			g.density = e.Value
		case "gal.view":
			g.view = e.Value
		default:
			return false
		}
		return true
	case zeropoint.ContextMenuOpened:
		if strings.HasPrefix(e.ID, "file.") {
			g.chose = "Menu opened for " + strings.TrimPrefix(e.ID, "file.") + "."
			return true
		}
	case zeropoint.Click:
		if e.ID == "gal.load" {
			g.loading = !g.loading
			return true
		}
		if rest, ok := strings.CutPrefix(e.ID, "fm."); ok {
			what, f, _ := strings.Cut(rest, ".")
			if what == "pin" {
				g.pinned[f] = !g.pinned[f]
			}
			g.chose = map[string]string{"open": "Opened ", "rename": "Renaming ", "pin": "Toggled the pin on ", "delete": "Moved to the trash: "}[what] + f
			return true
		}
	}
	return false
}
