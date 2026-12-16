package web

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// styleDescriptors are the descriptors of the at-rules the engine takes
// (@font-face's) that aren't properties too: a CSSStyleDeclaration has
// attributes for them, as Blink's does, though a style ignores them.
var styleDescriptors = []string{"font-display", "src", "unicode-range"}

// styleNames are the CSS names a CSSStyleDeclaration has attributes for
// (sorted): the styler's properties, and those descriptors.
func styleNames() []string {
	styleNamesOnce.Do(func() {
		styleNameList = slices.Concat(style.Names(), styleDescriptors)
		slices.Sort(styleNameList)
		styleNameList = slices.Compact(styleNameList)
		styleNameSet = make(map[string]bool, len(styleNameList))
		for _, n := range styleNameList {
			styleNameSet[n] = true
		}
	})
	return styleNameList
}

var (
	styleNameList  []string
	styleNameSet   map[string]bool
	styleNamesOnce sync.Once
)

// styleKeys are a style's attribute names for its CSS names: each one's
// camel-cased name (webkitX for -webkit-x, cssFloat for float), and its
// CSS name when that has a hyphen, as Blink names them.
func styleKeys() []string {
	styleKeysOnce.Do(func() {
		for _, n := range styleNames() {
			switch {
			case n == "float":
				styleKeyList = append(styleKeyList, "cssFloat", "float")
			case strings.Contains(n, "-"):
				styleKeyList = append(styleKeyList, camel(strings.TrimPrefix(n, "-")), n)
			default:
				styleKeyList = append(styleKeyList, n)
			}
		}
	})
	return styleKeyList
}

var (
	styleKeyList  []string
	styleKeysOnce sync.Once
)

// styleProp is the CSS name a style's property k is an attribute for
// (backgroundColor, "background-color", cssFloat, webkitTransform), if
// it's one: not a custom property, nor a name the engine doesn't take
// (which, as in browsers, is an ordinary property of the object).
func styleProp(k string) (string, bool) {
	if k == "" || strings.HasPrefix(k, "--") {
		return "", false
	}
	p := k
	if !strings.Contains(k, "-") {
		p = propName(k)
	}
	styleNames()
	return p, styleNameSet[p]
}

// styleMethods are a style's own members but for its attributes.
func styleMethod(k string) bool {
	switch k {
	case "cssText", "length", "parentRule", "getPropertyValue", "getPropertyPriority", "setProperty",
		"removeProperty", "item", "toString":
		return true
	}
	return false
}

// styleIndex is k as an array index (a style's items), if it's one.
func styleIndex(k string) (int, bool) {
	if k == "" || len(k) > 9 || (k[0] == '0' && len(k) > 1) {
		return 0, false
	}
	n := 0
	for i := 0; i < len(k); i++ {
		if k[i] < '0' || k[i] > '9' {
			return 0, false
		}
		n = n*10 + int(k[i]-'0')
	}
	return n, true
}

// styleOwnKeys are a style's own keys: its n indices, then its extras'.
func styleOwnKeys[V any](n int, extra map[string]V) []string {
	out := make([]string, 0, n+len(extra))
	for i := range n {
		out = append(out, strconv.Itoa(i))
	}
	ks := make([]string, 0, len(extra))
	for k := range extra {
		ks = append(ks, k)
	}
	slices.Sort(ks) // (in order, if not the order they were set in)
	return append(out, ks...)
}

// borderUsed is a border side's used width (none if it doesn't draw a
// line: no style, or hidden).
func borderUsed(b style.BorderSide) float32 {
	if b.Style == "none" || b.Style == "hidden" || b.Style == "" {
		return 0
	}
	return b.Width
}
