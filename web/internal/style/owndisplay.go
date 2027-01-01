package style

import (
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// ownDisplay has s's display be one n can have: controls are blocks,
// in a line or not, whatever else they're said to be; what draws itself
// can't be its contents alone; a legend is a block, and framesets and
// frames are, whatever.
func ownDisplay(n *dom.Node, s *Style) {
	if n.Pseudo != nil {
		return
	}
	switch n.Namespace {
	case "":
	case "svg", "math":
		if s.Display.Kind == DisplayContents && (n.Namespace == "math" || n.Tag == "svg" && (n.Parent == nil || n.Parent.Namespace != n.Namespace)) {
			s.Display.Kind = DisplayNone
		}
		if s.Display.Math {
			switch n.Tag { // (tables are laid out as tables)
			case "mtable":
				s.Display = Display{Kind: map[bool]DisplayKind{true: DisplayInlineTable, false: DisplayTable}[s.Display.InlineLevel()]}
			case "mtr":
				s.Display = Display{Kind: DisplayTableRow}
			case "mtd":
				s.Display = Display{Kind: DisplayTableCell}
			default:
				if s.Display.Kind == DisplayInline {
					s.Display.Kind = DisplayInlineBlock
				}
			}
		}
		return
	default:
		return
	}
	control := false
	switch n.Atom {
	case atom.Frameset, atom.Frame:
		s.Display = Display{Kind: DisplayBlock}
		return
	case atom.Legend:
		s.Display = s.Display.blockify()
		return
	case atom.Button:
		control = true
	case atom.Input:
		t := n.Attr("type")
		control = !strings.EqualFold(t, "image") && !strings.EqualFold(t, "file")
		fallthrough
	case atom.Img, atom.Canvas, atom.Video, atom.Audio, atom.Iframe, atom.Object, atom.Embed, atom.Br, atom.Wbr,
		atom.Select, atom.Textarea, atom.Meter, atom.Progress:
		if s.Display.Kind == DisplayContents {
			s.Display.Kind = DisplayNone
			return
		}
		switch n.Atom {
		case atom.Select, atom.Textarea, atom.Meter, atom.Progress:
			control = true
		}
	}
	if !control {
		return
	}
	switch k := s.Display.Kind; {
	case k == DisplayTable || k == DisplayListItem:
		s.Display = Display{Kind: DisplayBlock}
	case k == DisplayInline && !s.Display.ListItem || k == DisplayInlineTable || s.Display.TableInternal():
		s.Display = Display{Kind: DisplayInlineBlock, Inlined: k == DisplayInline}
	}
}

// displaysOwn says whether ownDisplay may change n's display.
func displaysOwn(n *dom.Node) bool {
	switch n.Atom {
	case atom.Frameset, atom.Frame, atom.Legend, atom.Button, atom.Input, atom.Img, atom.Canvas, atom.Video, atom.Audio, atom.Iframe,
		atom.Object, atom.Embed, atom.Br, atom.Wbr, atom.Select, atom.Textarea, atom.Meter, atom.Progress:
		return true
	}
	return n.Namespace == "svg" || n.Namespace == "math"
}
