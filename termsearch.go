package zeropoint

import "fmt"

// SearchBar is a find bar for a terminal (or anything searchable): a
// query field, how many matches and which is selected, a case toggle,
// previous and next, and close. The app keeps the query (TextChanged
// {ID: id+".query"}) and runs the search. Enter in the field and the
// down arrow send Click{ID: id+".next"} (back into the history);
// Shift+Enter and the up arrow id+".prev"; the toggle id+".case"; the
// close button and Escape id+".close".
func SearchBar(t *Theme, id, query string, st TermSearch, caseSensitive bool) *El {
	field := TextInput(t, id+".query", query).AutoFocus().W(Px(200)).Grow(1).Shrink(1).MinW(Px(80))
	field.submitAs = [2]string{id + ".next", id + ".prev"}
	count := ""
	switch {
	case query == "":
	case st.Count == 0 && st.Done:
		count = "No matches"
	case st.Index >= 0:
		count = fmt.Sprintf("%d of %d", st.Index+1, st.Count)
	default:
		count = fmt.Sprint(st.Count)
	}
	label := Text(count).Fg(t.TextDim).Size(t.FontSize - 1).Shrink(0).MinW(Px(64)).Justify(End)
	if count == "No matches" {
		label.Fg(t.Danger)
	}
	toggle := SymbolButton(t, id+".case", "Aa").Tooltip("Match case")
	if caseSensitive {
		toggle.Bg(t.Accent.WithAlpha(0.25)).Fg(t.Text)
		if t.spec().halo {
			haloSelect(t, toggle).Fg(haloOnTint(t))
		}
	}
	bar := Row(
		Icon(IconSearch, 15).Fg(t.TextDim).Shrink(0),
		field,
		label,
		toggle,
		IconButton(t, id+".prev", IconChevronUp).Tooltip("Previous (Shift+Enter)"),
		IconButton(t, id+".next", IconChevronDown).Tooltip("Next (Enter)"),
		IconButton(t, id+".close", IconClose).Tooltip("Close (Escape)"),
	).Gap(6).Align(Center).Padding(6, 8, 6, 12).Bg(t.Surface).Border(1, t.Border).Radius(10).
		Shadow(Shadow{Y: 4, Blur: 16, Color: Hex("#000000").WithAlpha(0.35)})
	if t.spec().halo {
		haloPanel(t, bar).Radius(12)
	}
	bar.cancel = id + ".close"
	return bar.widget("search-bar")
}
