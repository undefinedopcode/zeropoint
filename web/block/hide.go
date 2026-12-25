package block

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Hiding is what isn't shown of a page.
type Hiding struct {
	classes, ids map[string]struct{}
	links        *linkRules
	shown        map[string]bool // selectors excepted here
	// Generic is a style sheet, the same for all pages (or nearly), and
	// Site one for this page's site.
	Generic, Site string
}

// Class says whether elements of a class are hidden.
func (h *Hiding) Class(name string) bool {
	_, ok := h.classes[name]
	return ok && (h.shown == nil || !h.shown["."+name])
}

// ID says whether elements with an ID are hidden.
func (h *Hiding) ID(name string) bool {
	_, ok := h.ids[name]
	return ok && (h.shown == nil || !h.shown["#"+name])
}

// Link says whether links to an address (as the page has it) are hidden.
func (h *Hiding) Link(href string) bool {
	return h.links != nil && href != "" && h.links.match(strings.ToLower(href), h.shown)
}

// linkRules are the rules a[href^="…"] and a[href*="…"], by a word of
// what they look for: there are hundreds, which as style rules would each
// be tried on each link.
type linkRules struct {
	words map[uint64][]*linkRule
	rest  []*linkRule
}

type linkRule struct {
	rule
	sel string
}

var linkSel = regexp.MustCompile(`^a?\[href([*^])=["']([^"'*^\\]{4,})["']\]$`)

func (l *linkRules) add(sel string) bool {
	m := linkSel.FindStringSubmatch(sel)
	if m == nil {
		return false
	}
	r := &linkRule{rule{pat: strings.ToLower(m[2]), start: m[1] == "^"}, sel}
	if w := r.tokenOf(); w != "" {
		k := hash(w)
		l.words[k] = append(l.words[k], r)
	} else {
		l.rest = append(l.rest, r)
	}
	return true
}

func (l *linkRules) match(href string, shown map[string]bool) bool {
	try := func(rs []*linkRule) bool {
		for _, r := range rs {
			if (shown == nil || !shown[r.sel]) && r.matchURL(href, href, 0, 0) {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(href); {
		if !wordy(href[i]) {
			i++
			continue
		}
		j := i
		for j < len(href) && wordy(href[j]) {
			j++
		}
		if rs := l.words[hash(href[i:j])]; rs != nil && try(rs) {
			return true
		}
		i = j
	}
	return try(l.rest)
}

// hideRules are the lists' hiding rules.
type hideRules struct {
	// Everywhere: a class or an ID alone; and other selectors.
	classes, ids map[string]struct{}
	links        linkRules
	generic      []string
	once         sync.Once
	sheet        string
	site         map[string][]*hideRule // by a domain they're for
	except       map[string][]string    // #@# rules, by domain
	never        map[string]bool        // (those for everywhere)
}

type hideRule struct {
	sel   string
	notOn []string
}

func (h *hideRules) init() {
	h.classes, h.ids = map[string]struct{}{}, map[string]struct{}{}
	h.links.words = map[uint64][]*linkRule{}
	h.site, h.except, h.never = map[string][]*hideRule{}, map[string][]string{}, map[string]bool{}
}

// procedural are what selectors have that isn't CSS.
var procedural = []string{":has-text(", ":-abp-", ":contains(", ":xpath(", ":upward(", ":remove(", ":style(", ":matches-",
	":min-text-length(", ":watch-attr(", ":others(", ":nth-ancestor(", ":if(", ":if-not(", ":remove-", ":matches(", ":not-matches"}

// add reads rule s, whose first # is at i: is says it's a hiding rule (or
// a kind of one that isn't done), used that it's kept.
func (h *hideRules) add(s string, i int) (is, used bool) {
	rest := s[i:]
	except := false
	var sel string
	switch {
	case strings.HasPrefix(rest, "##"):
		sel = rest[2:]
	case strings.HasPrefix(rest, "#@#"):
		sel, except = rest[3:], true
	case strings.HasPrefix(rest, "#?#"), strings.HasPrefix(rest, "#$#"), strings.HasPrefix(rest, "#%#"), strings.HasPrefix(rest, "#@?#"),
		strings.HasPrefix(rest, "#@$#"), strings.HasPrefix(rest, "#@%#"), strings.HasPrefix(rest, "#$?#"), strings.HasPrefix(rest, "#@$?#"):
		return true, false
	default:
		return false, false
	}
	if sel = strings.TrimSpace(sel); sel == "" || sel[0] == '+' || sel[0] == '^' || strings.ContainsAny(sel, "{}") {
		return true, false
	}
	for _, p := range procedural {
		if strings.Contains(sel, p) {
			return true, false
		}
	}
	sel = strings.Clone(sel)
	var on, notOn []string
	if i > 0 {
		for _, d := range strings.Split(strings.ToLower(s[:i]), ",") {
			if d = strings.TrimSpace(d); strings.HasPrefix(d, "/") {
				return true, false
			}
			if n, not := strings.CutPrefix(d, "~"); not {
				notOn = append(notOn, strings.Clone(n))
			} else if d != "" {
				on = append(on, strings.Clone(d))
			}
		}
	}
	switch {
	case except && len(on) == 0:
		h.never[sel] = true
	case except:
		for _, d := range on {
			h.except[d] = append(h.except[d], sel)
		}
	case len(on) == 0: // (everywhere, but in notOn)
		switch {
		case h.links.add(sel):
		case !simple(sel):
			h.generic = append(h.generic, sel)
		case sel[0] == '.':
			h.classes[sel[1:]] = struct{}{}
		default:
			h.ids[sel[1:]] = struct{}{}
		}
		for _, d := range notOn {
			h.except[d] = append(h.except[d], sel)
		}
	default:
		r := &hideRule{sel: sel, notOn: notOn}
		for _, d := range on {
			h.site[d] = append(h.site[d], r)
		}
	}
	return true, true
}

// simple says whether sel is a class or an ID alone.
func simple(sel string) bool {
	if len(sel) < 2 || sel[0] != '.' && sel[0] != '#' {
		return false
	}
	for i := 1; i < len(sel); i++ {
		if !wordy(sel[i]) && sel[i] != '-' {
			return false
		}
	}
	return true
}

func sheetOf(sels []string, not func(string) bool) string {
	var b strings.Builder
	for _, s := range sels {
		if !not(s) {
			b.WriteString(s)
			b.WriteString("{display:none!important}\n") // (each its own: one that's wrong spoils no other)
		}
	}
	return b.String()
}

// Hide is what the lists hide in page.
func (e *Engine) Hide(page, top *url.URL) *Hiding {
	if page == nil || page.Scheme != "http" && page.Scheme != "https" {
		return nil
	}
	but := e.pageAllowed(page)
	if top != nil && top != page {
		but |= e.pageAllowed(top) & document
	}
	if but&(document|elemHide) != 0 {
		return nil
	}
	h, host := &e.hide, hostOf(page)
	out := &Hiding{}
	for _, d := range host.all {
		for _, s := range h.except[d] {
			if out.shown == nil {
				out.shown = map[string]bool{}
			}
			out.shown[s] = true
		}
	}
	not := func(s string) bool { return out.shown[s] || h.never[s] }
	var site []string
	for _, d := range host.all {
		for _, r := range h.site[d] {
			if !host.in(r.notOn) {
				site = append(site, r.sel)
			}
		}
	}
	out.Site = sheetOf(site, not)
	if but&genericHide != 0 {
		return out
	}
	h.once.Do(func() {
		drop := func(r *linkRule) bool { return h.never[r.sel] }
		for k, rs := range h.links.words {
			h.links.words[k] = slices.DeleteFunc(rs, drop)
		}
		h.links.rest = slices.DeleteFunc(h.links.rest, drop)
		for s := range h.never {
			switch s[0] {
			case '.':
				delete(h.classes, s[1:])
			case '#':
				delete(h.ids, s[1:])
			}
		}
		h.sheet = sheetOf(h.generic, func(s string) bool { return h.never[s] })
	})
	out.classes, out.ids, out.links, out.Generic = h.classes, h.ids, &h.links, h.sheet
	for _, s := range h.generic {
		if out.shown[s] {
			out.Generic = sheetOf(h.generic, not)
			break
		}
	}
	return out
}
