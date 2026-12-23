package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// alignValue is box alignment property name's (align- or justify- and
// -content, -items or -self) value v, if it is one: "baseline" for first
// baseline, legacy first, and flex-start and -end for flow-start and
// -end, which are the same thing.
func alignValue(name string, v []css.Token) (string, bool) {
	ks, ok := alignWords(name, v)
	if !ok {
		return "", false
	}
	if len(ks) == 2 && ks[1] == "legacy" {
		ks[0], ks[1] = ks[1], ks[0]
	}
	if ks[0] == "first" {
		ks = ks[1:]
	}
	return strings.Replace(strings.Join(ks, " "), "flow-", "flex-", 1), true
}

// alignText is an alignment property's value as computed style has it.
func alignText(v string) string {
	if v == "safe anchor-center" || v == "unsafe anchor-center" {
		return "anchor-center"
	}
	return strings.Replace(v, "flex-", "flow-", 1)
}

// alignWords are the keywords of box alignment property name's value v,
// if it is one.
func alignWords(name string, v []css.Token) ([]string, bool) {
	var ks []string
	for _, w := range words(v) {
		k := kw(w)
		if k == "" {
			return nil, false
		}
		ks = append(ks, k)
	}
	axis, what, _ := strings.Cut(name, "-")
	return ks, len(ks) > 0 && alignValid(name, axis == "justify", what, ks)
}

func alignValid(name string, inline bool, what string, ks []string) bool {
	content := what == "content"
	position := func(k string) bool {
		switch k {
		case "center", "start", "end", "flex-start", "flex-end", "flow-start", "flow-end":
			return true
		case "self-start", "self-end":
			return !content
		case "anchor-center":
			return what == "self"
		case "left", "right":
			return inline
		}
		return false
	}
	switch len(ks) {
	case 1:
		switch ks[0] {
		case "auto":
			return what == "self"
		case "normal", "stretch":
			return true
		case "baseline":
			return !(inline && content)
		case "space-between", "space-around", "space-evenly":
			return content
		case "legacy":
			return name == "justify-items"
		}
		return position(ks[0])
	case 2:
		switch {
		case (ks[0] == "first" || ks[0] == "last") && ks[1] == "baseline":
			return !content || !inline && ks[0] == "first"
		case ks[0] == "safe" || ks[0] == "unsafe":
			return position(ks[1])
		case name == "justify-items" && (ks[0] == "legacy" || ks[1] == "legacy"):
			switch ks[0] + ks[1] {
			case "legacyleft", "legacyright", "legacycenter", "leftlegacy", "rightlegacy", "centerlegacy":
				return true
			}
		}
	}
	return false
}
