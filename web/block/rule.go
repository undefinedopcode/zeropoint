// Package block matches what pages ask for against ad and tracker filter
// lists (EasyList's syntax, and what's common of uBlock Origin's), and
// keeps the lists.
//
// What isn't done: scriptlets, procedural hiding rules, and changing
// requests or answers. A rule with an option that isn't known is dropped
// whole, since without it it might block too much.
package block

import (
	"regexp"
	"strings"
)

// Type is what a request is for.
type Type uint32

// Types, as filter lists name them.
const (
	Other Type = 1 << iota
	Script
	Image
	Style
	Object
	XHR
	Frame
	Ping
	WebSocket
	Media
	Font
	Popup    // a window a script opens: only by rules that say so
	document // (exceptions': the whole page)
	genericHide
	elemHide

	usual = Other | Script | Image | Style | Object | XHR | Frame | Ping | WebSocket | Media | Font
)

var typeNames = map[string]Type{
	"other": Other, "script": Script, "image": Image, "stylesheet": Style, "css": Style, "object": Object,
	"object-subrequest": Object, "xmlhttprequest": XHR, "xhr": XHR, "subdocument": Frame, "frame": Frame,
	"ping": Ping, "beacon": Ping, "websocket": WebSocket, "media": Media, "font": Font,
	"popup": Popup, "popunder": Popup, "document": document, "doc": document, "all": usual | Popup,
	"generichide": genericHide, "ghide": genericHide, "elemhide": elemHide, "ehide": elemHide,
}

// opts are a rule's options but for its domains.
type opts struct {
	types     Type
	third     int8 // 1: third-party requests only, -1: first-party only
	important bool
	as        string // what it's answered with (Verdict.As)
}

// rule is a network rule that isn't just a host.
type rule struct {
	opts
	pat        string // lower case, but for matchCase
	host       bool   // || : from the start of the host or of a label of it
	start, end bool   // | at its ends
	re         *regexp.Regexp
	matchCase  bool
	on, notOn  []string // domain=: the pages'
	to         []string // denyallow=: not requests to these
}

// standIns are what the lists' names for harmless answers come to.
var standIns = map[string]string{
	"noopjs": "js", "noop.js": "js", "blank-js": "js", "abp-resource:blank-js": "js",
	"nooptext": "text", "noop.txt": "text", "noop.css": "css", "noopcss": "css", "blank-css": "css", "abp-resource:blank-css": "css",
	"empty": "text", "blank-text": "text", "abp-resource:blank-text": "text",
	"noopframe": "html", "noop.html": "html", "blank-html": "html", "abp-resource:blank-html": "html",
	"1x1.gif": "gif", "1x1-transparent.gif": "gif", "1x1-transparent-gif": "gif", "abp-resource:1x1-transparent-gif": "gif",
	"none": "",
}

// parseNet reads a network rule (after any @@); ok is false for one
// that's not to be used. bad says it takes back another (badfilter), key
// being what they share.
func parseNet(s string) (r rule, key string, bad, ok bool) {
	key = s
	pat, o := s, ""
	regex := strings.HasPrefix(s, "/") && regexEnd(s) > 0
	if regex {
		e := regexEnd(s)
		pat, o = s[:e+1], strings.TrimPrefix(s[e+1:], "$")
	} else if i := strings.LastIndexByte(s, '$'); i >= 0 && i+1 < len(s) && s[i+1] != '/' {
		pat, o = s[:i], s[i+1:]
	}
	if o != "" {
		var not Type
		var kept []string
		for _, f := range strings.Split(o, ",") {
			name, val, has := strings.Cut(strings.TrimSpace(f), "=")
			if name != "badfilter" {
				kept = append(kept, f)
			}
			neg := strings.HasPrefix(name, "~")
			name = strings.TrimPrefix(name, "~")
			if t, is := typeNames[name]; is && !has {
				if neg {
					not |= t
				} else {
					r.types |= t
				}
				continue
			}
			switch name {
			case "third-party", "3p":
				r.third = 1
				if neg {
					r.third = -1
				}
			case "first-party", "1p":
				r.third = -1
				if neg {
					r.third = 1
				}
			case "domain", "from":
				if val == "" || neg {
					return r, key, false, false
				}
				for _, d := range strings.Split(strings.ToLower(val), "|") {
					if strings.HasPrefix(d, "/") {
						return r, key, false, false // (a regular expression)
					}
					if n, isNot := strings.CutPrefix(d, "~"); isNot {
						r.notOn = append(r.notOn, n)
					} else {
						r.on = append(r.on, d)
					}
				}
			case "denyallow":
				r.to = strings.Split(strings.ToLower(val), "|")
			case "important":
				r.important = true
			case "match-case":
				r.matchCase = true
			case "badfilter":
				bad = true
			case "redirect", "rewrite":
				v, _, _ := strings.Cut(val, ":") // (its priority)
				if val2, abp := strings.CutPrefix(val, "abp-resource:"); abp {
					v = val2
				}
				as, known := standIns[v]
				if !known {
					return r, key, false, false
				}
				r.as = as
			case "_", "":
			default:
				return r, key, false, false
			}
		}
		if bad {
			key = pat
			if len(kept) > 0 {
				key += "$" + strings.Join(kept, ",")
			}
		}
		if not != 0 {
			if r.types == 0 {
				r.types = usual
			}
			r.types &^= not
		}
	}
	if r.types == 0 {
		r.types = usual
	}
	if regex {
		src := pat[1 : len(pat)-1]
		if !r.matchCase {
			src = "(?i)" + src
		}
		re, err := regexp.Compile(src)
		if err != nil {
			return r, key, bad, bad
		}
		r.re = re
		return r, key, bad, true
	}
	if p, is := strings.CutPrefix(pat, "||"); is {
		r.host, pat = true, p
	} else if p, is := strings.CutPrefix(pat, "|"); is {
		r.start, pat = true, p
	}
	if p, is := strings.CutSuffix(pat, "|"); is {
		r.end, pat = true, p
	}
	if !r.host && !r.start {
		pat = strings.TrimLeft(pat, "*")
	}
	if !r.end {
		pat = strings.TrimRight(pat, "*")
	}
	if !r.matchCase {
		pat = strings.ToLower(pat)
	}
	r.pat = pat
	// (so short that it's a mistake, unless it's for some pages only)
	if len(pat) < 3 && len(r.on) == 0 && !bad {
		return r, key, bad, false
	}
	return r, key, bad, true
}

// regexEnd is where the / that ends regular expression rule s is (0: it
// isn't one, but a path).
func regexEnd(s string) int {
	i := strings.LastIndexByte(s, '/')
	if i <= 0 || i+1 < len(s) && s[i+1] != '$' {
		return 0
	}
	if strings.ContainsAny(s[1:i], `\[(^$+|{`) || i+1 == len(s) && strings.HasSuffix(s, "*/") {
		return i
	}
	if i+1 == len(s) || s[i+1] == '$' {
		// (/ads/ is a regular expression, by the syntax)
		return i
	}
	return 0
}

// plainHost is the host a rule is all of (||host^), or "".
func (r *rule) plainHost() string {
	if !r.host || r.end || r.re != nil || len(r.on)+len(r.notOn)+len(r.to) > 0 {
		return ""
	}
	h, ok := strings.CutSuffix(r.pat, "^")
	if !ok || h == "" {
		return ""
	}
	for i := 0; i < len(h); i++ {
		if c := h[i]; !wordy(c) && c != '.' && c != '-' {
			return ""
		}
	}
	return h
}

func wordy(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c == '_' || c >= 0x80
}

// separator says whether ^ matches c.
func separator(c byte) bool { return !wordy(c) && c != '.' && c != '-' && c != '%' }

// tokenOf is the word of the pattern that a URL it matches must have, as
// a whole word: the longest ("": it has none).
func (r *rule) tokenOf() string {
	if r.re != nil || r.matchCase {
		return ""
	}
	best := ""
	p := r.pat
	for i := 0; i < len(p); {
		if !wordy(p[i]) {
			i++
			continue
		}
		j := i
		for j < len(p) && wordy(p[j]) {
			j++
		}
		// (whole: what's beside it isn't a * or the pattern's open end)
		left := i > 0 && p[i-1] != '*' || i == 0 && (r.host || r.start)
		right := j < len(p) && p[j] != '*' || j == len(p) && r.end
		if left && right && j-i > len(best) && !commonWord[p[i:j]] {
			best = p[i:j]
		}
		i = j
	}
	return best
}

var commonWord = map[string]bool{"http": true, "https": true, "www": true, "com": true, "net": true, "org": true, "js": true}

// matchURL says whether the rule's pattern matches u (low is it in lower
// case; its host is low[h0:h1]).
func (r *rule) matchURL(u, low string, h0, h1 int) bool {
	if r.re != nil {
		return r.re.MatchString(u)
	}
	if !r.matchCase {
		u = low
	}
	switch {
	case r.start:
		return r.at(u, 0)
	case r.host:
		for i := h0; i < h1; i++ {
			if (i == h0 || u[i-1] == '.') && r.at(u, i) {
				return true
			}
		}
		return false
	}
	first := r.pat
	if first == "" {
		return true
	}
	if c := first[0]; c != '^' && c != '*' {
		for i := 0; ; i++ {
			j := strings.IndexByte(u[i:], c)
			if j < 0 {
				return false
			}
			if i += j; r.at(u, i) {
				return true
			}
		}
	}
	for i := 0; i <= len(u); i++ {
		if r.at(u, i) {
			return true
		}
	}
	return false
}

// at matches the pattern from u[i].
func (r *rule) at(u string, i int) bool {
	p := r.pat
	k, star, back := 0, -1, 0
	for {
		if k == len(p) {
			if !r.end || i == len(u) {
				return true
			}
		} else if p[k] == '*' {
			k++
			star, back = k, i
			continue
		} else if i < len(u) && (p[k] == u[i] || p[k] == '^' && separator(u[i])) {
			k++
			i++
			continue
		} else if i == len(u) && p[k] == '^' {
			k++ // (the end's a separator too)
			continue
		}
		if star < 0 || back >= len(u) {
			return false
		}
		back++
		k, i = star, back
	}
}
