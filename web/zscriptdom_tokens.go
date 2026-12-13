package web

// supportedTokens are what DOMTokenList.supports says a rel or sandbox
// attribute takes, as Chrome does (scripts ask before using one: rel
// "prefetch", say).
var supportedTokens = map[string]map[string]bool{
	"rel": set("alternate", "dns-prefetch", "expect", "icon", "manifest", "modulepreload", "next", "noopener", "noreferrer",
		"opener", "pingback", "preconnect", "prefetch", "preload", "search", "stylesheet", "compression-dictionary"),
	"sandbox": set("allow-downloads", "allow-forms", "allow-modals", "allow-orientation-lock", "allow-pointer-lock",
		"allow-popups", "allow-popups-to-escape-sandbox", "allow-presentation", "allow-same-origin", "allow-scripts",
		"allow-storage-access-by-user-activation", "allow-top-navigation", "allow-top-navigation-by-user-activation",
		"allow-top-navigation-to-custom-protocols"),
}

func set(ss ...string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}
