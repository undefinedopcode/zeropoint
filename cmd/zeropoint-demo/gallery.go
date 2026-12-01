package main

import "github.com/undefinedopcode/zeropoint"

// The widget gallery: the toolkit's smaller widgets, a section each.

// galleryState is the gallery's.
type galleryState struct {
	density string // the segmented control's
	view    string
	loading bool // the skeletons stand in for the cards
}

func newGalleryState() galleryState {
	return galleryState{density: "comfy", view: "grid", loading: true}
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
		gallerySection("Skeleton", "Placeholders while content loads; one light passes over them all.",
			zeropoint.Button(t, "gal.load", loadLabel).Self(zeropoint.Start),
			cards,
		),
	).Gap(28).Padding(20, 24)).Grow(1)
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
	case zeropoint.Click:
		if e.ID == "gal.load" {
			g.loading = !g.loading
			return true
		}
	}
	return false
}
