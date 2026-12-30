package web

import "strings"

// supportedTokens are what DOMTokenList.supports says a rel or sandbox
// attribute takes, as Chrome does (scripts ask before using one: rel
// "prefetch", say).
var supportedTokens = map[string]map[string]bool{
	"rel": set("alternate", "apple-touch-icon", "apple-touch-icon-precomposed", "canonical", "compression-dictionary", "dns-prefetch",
		"icon", "manifest", "modulepreload", "next", "preconnect", "prefetch", "preload", "prerender", "stylesheet"),
	"blocking":     set("render"),
	"controlslist": set("nodownload", "nofullscreen", "noplaybackrate", "noremoteplayback"),
	"sandbox": set("allow-downloads", "allow-forms", "allow-modals", "allow-orientation-lock", "allow-pointer-lock",
		"allow-popups", "allow-popups-to-escape-sandbox", "allow-presentation", "allow-same-origin", "allow-scripts",
		"allow-storage-access-by-user-activation", "allow-top-navigation", "allow-top-navigation-by-user-activation"),
}

// goRelTokens are a link's, or a form's: what it takes about where it goes.
var goRelTokens = set("noopener", "noreferrer", "opener")

func set(ss ...string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}

// datasetAttr is the data- attribute a DOMStringMap's property name is
// for: each ASCII capital letter becomes - and its lower case. It's not
// a property of the map's (ok false) when a - comes before an ASCII
// lower-case letter, as no attribute's name converts back to it.
func datasetAttr(k string) (string, bool) {
	var sb strings.Builder
	sb.WriteString("data-")
	for i := 0; i < len(k); i++ {
		c := k[i]
		switch {
		case c == '-' && i+1 < len(k) && k[i+1] >= 'a' && k[i+1] <= 'z':
			return "", false
		case c >= 'A' && c <= 'Z':
			sb.WriteByte('-')
			c += 'a' - 'A'
		}
		sb.WriteByte(c)
	}
	return sb.String(), true
}
