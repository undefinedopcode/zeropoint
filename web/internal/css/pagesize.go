package css

import "strings"

// paperNames are the page sizes @page's size has names for.
var paperNames = map[string]bool{"a5": true, "a4": true, "a3": true, "b5": true, "b4": true, "jis-b5": true, "jis-b4": true, "letter": true, "legal": true, "ledger": true}

// PageDescriptorOK says whether v is a value of name, one of @page's own
// descriptors: size or page-orientation.
func PageDescriptorOK(name string, v []Token) bool {
	var ws []Token
	for _, t := range v {
		if t.Kind != Whitespace {
			ws = append(ws, t)
		}
	}
	if len(ws) == 1 && ws[0].Kind == Ident {
		switch strings.ToLower(ws[0].Value) {
		case "initial", "inherit", "unset", "revert", "revert-layer":
			return true
		}
	}
	if name == "page-orientation" {
		return len(ws) == 1 && (ws[0].IsIdent("upright") || ws[0].IsIdent("rotate-left") || ws[0].IsIdent("rotate-right"))
	}
	if len(ws) == 0 || len(ws) > 2 {
		return false
	}
	if ws[0].Kind != Ident {
		for _, t := range ws {
			if t.Kind != Dimension && !(t.Kind == Number && t.Num == 0) || t.Num < 0 {
				return false
			}
		}
		return true
	}
	paper, way := 0, 0
	for _, t := range ws {
		switch {
		case t.Kind != Ident:
			return false
		case t.IsIdent("auto"):
			return len(ws) == 1
		case t.IsIdent("portrait"), t.IsIdent("landscape"):
			way++
		case paperNames[strings.ToLower(t.Value)]:
			paper++
		default:
			return false
		}
	}
	return paper <= 1 && way <= 1
}
