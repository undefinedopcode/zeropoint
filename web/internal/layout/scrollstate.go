package layout

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// StateContainers are the elements with boxes that are containers of
// scroll states (container-type: scroll-state).
func (pg *Page) StateContainers() (out []*dom.Node) {
	seen := map[*dom.Node]bool{}
	pg.eachBox(func(b *Box) bool {
		if b.Node != nil && !b.Anonymous && b.Pseudo == "" && b.Kind != Text && b.Style != nil && !seen[b.Node] && strings.Contains(b.Style.ContainerType, "scroll-state") {
			seen[b.Node] = true
			out = append(out, b.Node)
		}
		return true
	})
	return out
}

// ScrollableBy is how far element n's box can be scrolled by its reader
// (see ScrollRange).
func (pg *Page) ScrollableBy(n *dom.Node) [2]float32 {
	b := pg.BoxOf(n)
	if b == nil {
		return [2]float32{}
	}
	x, y := pg.ScrollRange(b)
	return [2]float32{x, y}
}

// ScrollsView says the viewport has body's overflow, and body none.
func (pg *Page) ScrollsView() bool {
	if pg.Root == nil {
		return false
	}
	s := pg.rootStyle()
	return s != nil && s.OverflowX == "visible" && s.OverflowY == "visible"
}
