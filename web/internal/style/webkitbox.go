package style

// WebkitBox is what the 2009 draft's flexbox properties say. As in
// Chrome they're properties of their own, that count only in a box with
// display: -webkit-box or -webkit-inline-box; one with display: flex goes
// by flex-direction and the others alone, whatever these say.
type WebkitBox struct {
	Orient, Direction, Pack, Align string
	Flex                           float32
	Ordinal                        int
}

func (b *WebkitBox) vertical() bool { return b.Orient == "vertical" || b.Orient == "block-axis" }

// FlexFlow is which way a flex container's items go: the direction they
// follow each other in, and whether they wrap.
func (s *Style) FlexFlow() (direction, wrap string) {
	if !s.Display.WebkitBox {
		return s.FlexDirection, s.FlexWrap
	}
	direction = "row"
	if s.Box.vertical() {
		direction = "column"
	}
	if s.Box.Direction == "reverse" {
		direction += "-reverse"
	}
	return direction, "nowrap"
}

// FlexAlign is a flex container's justify-content and align-items.
func (s *Style) FlexAlign() (justify, align string) {
	if !s.Display.WebkitBox {
		return s.JustifyContent, s.AlignItems
	}
	switch s.Box.Pack {
	case "end":
		justify = "flex-end"
	case "center":
		justify = "center"
	case "justify":
		justify = "space-between"
	default:
		justify = "flex-start"
	}
	switch s.Box.Align {
	case "start", "end":
		align = "flex-" + s.Box.Align
	case "center", "baseline":
		align = s.Box.Align
	default:
		align = "stretch"
	}
	return justify, align
}

// FlexIn is how an item of container in grows and shrinks.
func (s *Style) FlexIn(in *Style) (grow, shrink float32) {
	if in != nil && in.Display.WebkitBox {
		return s.Box.Flex, s.Box.Flex
	}
	return s.FlexGrow, s.FlexShrink
}

// OrderIn is an item's place among container in's.
func (s *Style) OrderIn(in *Style) int {
	if in != nil && in.Display.WebkitBox {
		return max(0, s.Box.Ordinal-1) // (an anonymous item has none)
	}
	return s.Order
}
