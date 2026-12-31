package web

import (
	"slices"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// styleDescriptors are the descriptors of the at-rules the engine takes
// (@font-face's) that aren't properties too: a CSSStyleDeclaration has
// attributes for them, as Blink's does, though a style ignores them.
var styleDescriptors = []string{"all", "font-display", "page-orientation", "size", "src", "unicode-range"}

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

// styleKeys are the names a style lists for its CSS names, sorted: each
// one camel-cased (webkitX for -webkit-x). It answers to the CSS names
// too, but doesn't list them, as Blink's.
func styleKeys() []string {
	styleKeysOnce.Do(func() {
		for _, n := range styleNames() {
			if strings.Contains(n, "-") {
				n = camel(strings.TrimPrefix(n, "-"))
			}
			styleKeyList = append(styleKeyList, n)
		}
		slices.Sort(styleKeyList)
		styleKeyList = slices.Compact(styleKeyList)
	})
	return styleKeyList
}

var (
	styleKeyList  []string
	styleKeysOnce sync.Once
)

// styleProp is the CSS name a style's property k is an attribute for
// (backgroundColor, "background-color", webkitTransform; cssFloat is its
// prototype's), if
// it's one: not a custom property, nor a name the engine doesn't take
// (which, as in browsers, is an ordinary property of the object).
func styleProp(k string) (string, bool) {
	switch k {
	case "", "cssFloat", "cssText", "length", "parentRule", "setProperty", "getPropertyValue", "removeProperty":
		return "", false // (its prototype's: looked up on it first, often)
	}
	if strings.HasPrefix(k, "--") {
		return "", false
	}
	p := k
	if !strings.Contains(k, "-") {
		p = propName(k)
	}
	styleNames()
	return p, styleNameSet[p]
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

// borderUsed is a border side's used width (none if it doesn't draw a
// line: no style, or hidden).
func borderUsed(b style.BorderSide) float32 {
	if b.Style == "none" || b.Style == "hidden" || b.Style == "" {
		return 0
	}
	return b.Width
}
