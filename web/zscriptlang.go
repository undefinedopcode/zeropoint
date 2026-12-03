package web

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// DefaultLanguages are the user's languages from the environment, as
// glibc reads them: $LANGUAGE's list, then $LC_ALL, $LC_MESSAGES or
// $LANG ("en_CA.UTF-8" is en-CA). Unset, or C or POSIX, is en-US.
var DefaultLanguages = sync.OnceValue(func() []string { return envLanguages(os.Getenv) })

func envLanguages(get func(string) string) []string {
	var out []string
	add := func(l string) {
		if t := posixTag(l); t != "" {
			for _, x := range out {
				if x == t {
					return
				}
			}
			out = append(out, t)
		}
	}
	loc := ""
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := get(k); v != "" {
			loc = v
			break
		}
	}
	// $LANGUAGE counts only with a locale set (as in glibc).
	if posixTag(loc) != "" {
		for _, l := range strings.Split(get("LANGUAGE"), ":") {
			add(l)
		}
	}
	add(loc)
	if len(out) == 0 {
		return []string{"en-US"}
	}
	return out
}

// posixTag is a POSIX locale name's BCP 47 tag: "en_CA.UTF-8" is
// "en-CA", "sr_RS@latin" "sr-Latn-RS"; "" for C, POSIX or nonsense.
func posixTag(l string) string {
	l, mod, _ := strings.Cut(l, "@")
	l, _, _ = strings.Cut(l, ".")
	if l == "" || l == "C" || l == "POSIX" {
		return ""
	}
	lang, region, _ := strings.Cut(l, "_")
	if len(lang) < 2 || len(lang) > 3 || strings.ToLower(lang) != lang {
		return ""
	}
	t := lang
	switch mod {
	case "latin":
		t += "-Latn"
	case "cyrillic":
		t += "-Cyrl"
	}
	if region != "" {
		t += "-" + strings.ToUpper(region)
	}
	return t
}

// languages are f's user's languages.
func (f *NetFetcher) languages() []string {
	if f != nil && len(f.Languages) > 0 {
		return f.Languages
	}
	return DefaultLanguages()
}

// navLanguages are navigator.languages for langs: each, and after a
// regional one its language, as Chrome lists them.
func navLanguages(langs []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, l := range langs {
		add(l)
		if base, _, ok := strings.Cut(l, "-"); ok {
			add(base)
		}
	}
	return out
}

// acceptLanguage is an Accept-Language header for langs.
func acceptLanguage(langs []string) string {
	nav := navLanguages(langs)
	var b strings.Builder
	for i, l := range nav {
		if i > 0 {
			q := 10 - i
			if q < 1 {
				q = 1
			}
			fmt.Fprintf(&b, ",%s;q=0.%d", l, q)
		} else {
			b.WriteString(l)
		}
	}
	return b.String()
}
