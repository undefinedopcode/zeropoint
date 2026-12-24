package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// The table box tree, made whole as CSS 2.1 §17.2.1 says: what a table,
// row group or row holds that doesn't belong there is wrapped in the
// anonymous rows and cells it needs, white space between them dropped,
// and table parts outside a table are wrapped in an anonymous one.

func dk(b *Box) style.DisplayKind {
	if b.Style == nil {
		return style.DisplayBlock
	}
	return b.Style.Display.Kind
}

func isRowGroup(k style.DisplayKind) bool {
	return k == style.DisplayTableRowGroup || k == style.DisplayTableHeaderGroup || k == style.DisplayTableFooterGroup
}

func isColumn(k style.DisplayKind) bool {
	return k == style.DisplayTableColumn || k == style.DisplayTableColumnGroup
}

// tablePart says whether b, in flow, is a table's internal box.
func tablePart(b *Box) bool {
	return b.Kind == Block && b.Style != nil && b.Style.Display.TableInternal() && !outOfFlow(b)
}

// spaceOnly says whether b is white-space text (dropped between table
// parts).
func spaceOnly(b *Box) bool {
	return b.Kind == Text && collapsible([]*Box{b})
}

// wrapRuns wraps the runs of children that ok rejects in anonymous boxes
// of display d (white space alone, where drop allows, dropped).
func wrapRuns(b *Box, ok func(*Box) bool, d style.DisplayKind, drop bool) {
	var out, run []*Box
	flush := func() {
		if len(run) == 0 {
			return
		}
		keep := false
		for _, c := range run {
			if !spaceOnly(c) {
				keep = true
			}
		}
		if keep || !drop {
			a := &Box{Kind: Block, Style: style.Anonymous(b.Style, d), Anonymous: true, Parent: b}
			a.Children = run
			for _, c := range run {
				c.Parent = a
			}
			out = append(out, a)
		}
		run = nil
	}
	for _, c := range b.Children {
		if ok(c) {
			flush()
			out = append(out, c)
			continue
		}
		run = append(run, c)
	}
	flush()
	b.Children = out
}

// tableFixup fixes up b's children for table layout.
func tableFixup(b *Box) {
	if b.Style == nil {
		return
	}
	switch k := dk(b); {
	case isTable(b):
		wrapRuns(b, func(c *Box) bool {
			ck := dk(c)
			return c.Kind == Block && (isRowGroup(ck) || ck == style.DisplayTableRow || ck == style.DisplayTableCaption || isColumn(ck)) ||
				isAbs(c) // (a float's no part of a table: it's in a cell made for it)
		}, style.DisplayTableRow, true)
	case isRowGroup(k):
		wrapRuns(b, func(c *Box) bool {
			return c.Kind == Block && dk(c) == style.DisplayTableRow
		}, style.DisplayTableRow, true)
	case k == style.DisplayTableRow:
		wrapRuns(b, func(c *Box) bool {
			return c.Kind == Block && dk(c) == style.DisplayTableCell
		}, style.DisplayTableCell, true)
	case k == style.DisplayTableColumnGroup:
		var keep []*Box
		for _, c := range b.Children {
			if dk(c) == style.DisplayTableColumn {
				keep = append(keep, c)
			}
		}
		b.Children = keep
	case k == style.DisplayTableColumn:
		b.Children = nil
	case k == style.DisplayTableCell || k == style.DisplayTableCaption:
		// a block container
	default:
		if b.Replaced != nil {
			return
		}
		// Table parts outside a table: an anonymous table round each run.
		any := false
		for _, c := range b.Children {
			if tablePart(c) {
				any = true
			}
		}
		if !any {
			return
		}
		var out, run []*Box
		flush := func() {
			// Trailing white space stays outside.
			end := len(run)
			for end > 0 && spaceOnly(run[end-1]) {
				end--
			}
			if end > 0 {
				d := style.DisplayTable
				if b.Kind == Inline || b.Style.Display.InlineLevel() && b.Kind != Block {
					d = style.DisplayInlineTable
				}
				t := &Box{Kind: Block, Style: style.Anonymous(b.Style, d), Anonymous: true, Parent: b}
				if d == style.DisplayInlineTable {
					t.Kind = Atomic
				}
				t.Children = run[:end]
				for _, c := range t.Children {
					c.Parent = t
				}
				out = append(out, t)
			}
			out = append(out, run[end:]...)
			run = nil
		}
		for _, c := range b.Children {
			switch {
			case tablePart(c):
				run = append(run, c)
			case len(run) > 0 && spaceOnly(c):
				run = append(run, c)
			default:
				flush()
				out = append(out, c)
			}
		}
		flush()
		b.Children = out
	}
}
