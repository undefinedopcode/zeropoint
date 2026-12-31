package web

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A page may ask to be left for another after a time, or loaded again: by
// its Refresh header, or a <meta http-equiv=refresh>, one a script puts in
// too. The one with the least time to go counts, and the time is from the
// page's load event.

// docRefresh is what a page asked for.
type docRefresh struct {
	secs float64
	to   string
}

// isRefresh says whether n is a <meta> that asks for one.
func isRefresh(n *dom.Node) bool {
	return n.Pragma("refresh")
}

// scheduleRefresh notes what d, all here, asks for; without scripts there's
// no load event to wait for (z.mu held).
func (z *Zero) scheduleRefresh(d *zeroDoc) {
	d.refresh = nil
	if d.refreshHead != "" {
		z.noteRefresh(d, d.refreshHead)
	}
	d.dom.Root.Walk(func(n *dom.Node) bool {
		if isRefresh(n) {
			z.noteRefresh(d, n.Attr("content"))
		}
		return true
	})
	if !z.scripts || !scriptable(d) || d.loadOver {
		z.startRefresh(d)
	}
}

// noteRefresh takes in what d asks for with content (z.mu held).
func (z *Zero) noteRefresh(d *zeroDoc, content string) {
	secs, target, ok := parseRefresh(content)
	if !ok || d.refresh != nil && d.refresh.secs < secs || z.sandboxed("allow-scripts") {
		return
	}
	to := d.url
	if target != "" {
		base := d.base
		if base == nil {
			base = d.url
		}
		u, err := refURL(base, target)
		if err != nil {
			return
		}
		to = u
	}
	if strings.EqualFold(to.Scheme, "javascript") {
		return
	}
	d.refresh = &docRefresh{secs, to.String()}
}

// startRefresh has the time d asked for begin (z.mu held).
func (z *Zero) startRefresh(d *zeroDoc) {
	r := d.refresh
	if r == nil || z.doc != d {
		return
	}
	z.refreshTo, z.refreshAt = r.to, time.Now().Add(time.Duration(r.secs*float64(time.Second)))
	z.refreshQuick = r.secs <= 1
	gen := z.gen
	z.waits.after(time.Until(z.refreshAt), func() {
		z.mu.Lock()
		if z.gen == gen {
			z.notify() // the UI thread goes there
		}
		z.mu.Unlock()
	})
}

// noRefresh forgets what the page asked for (z.mu held).
func (z *Zero) noRefresh() {
	z.refreshTo = ""
	if z.doc != nil {
		z.doc.refresh = nil
	}
}

// loadOver is the page's load event done with: its refresh's time begins.
func (e *scriptEnv) loadOver() {
	e.loadTold = true
	e.z.mu.Lock()
	e.d.loadOver = true
	e.z.startRefresh(e.d)
	e.z.mu.Unlock()
}

// metaPut takes in the <meta>s in n, which a script put in the page (one the
// parser did is met there, or with the rest: scheduleRefresh).
func (e *scriptEnv) metaPut(n *dom.Node) {
	var ms []*dom.Node
	n.Walk(func(x *dom.Node) bool {
		if x.Is(atom.Meta) && x.Namespace == "" && e.d.dom.Root.Contains(x) { // (not in a shadow tree)
			ms = append(ms, x)
		} else if e.d.dom.SheetSet == "" && (x.IsStyle() || x.Is(atom.Link)) && x.HasAttr("title") && e.d.dom.Root.Contains(x) {
			e.sheetSet(x) // (the first put in, wherever that is)
		}
		return true
	})
	if ms == nil {
		return
	}
	z := e.z
	for _, x := range ms {
		if !e.metasWait {
			e.referrerSaid(x)
			e.langSaid(x)
			continue
		}
		if e.d.dom.MetasDue == nil {
			e.d.dom.MetasDue = map[*dom.Node]bool{}
		}
		e.d.dom.MetasDue[x] = true
	}
	if e.d.coming.Load() {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	was := e.d.refresh
	for _, x := range ms {
		if isRefresh(x) {
			z.noteRefresh(e.d, x.Attr("content"))
		}
	}
	if e.loadTold && e.d.refresh != was {
		z.startRefresh(e.d)
	}
}

// metaTurn has <meta> x, that a script put in with others, act: those before
// it have, those after it haven't.
func (e *scriptEnv) metaTurn(x *dom.Node) {
	if e.d.dom.SheetSet == "" && style.NamesSet(x) != "" {
		e.sheetSet(x)
		e.d.needs.add(dueSheets)
		e.z.restyled()
	}
	delete(e.d.dom.MetasDue, x)
	e.referrerSaid(x)
	e.langSaid(x)
}

// sheetSet has x, just put in, say which style sheets with titles apply, if
// none there before does.
func (e *scriptEnv) sheetSet(x *dom.Node) {
	d := e.d.dom
	if d.MetasDue == nil {
		d.MetasDue = map[*dom.Node]bool{}
	}
	due := d.MetasDue[x]
	d.MetasDue[x] = true
	if style.SheetSet(d) == "" {
		d.SheetSet = style.NamesSet(x)
	}
	if !due {
		delete(d.MetasDue, x)
	}
}

// referrerSaid takes the page's referrer policy from <meta name=referrer> n.
// langSaid takes in a <meta http-equiv=content-language>'s, met, put in or
// changed.
func (e *scriptEnv) langSaid(n *dom.Node) {
	e.sizingSaid(n)
	if n.Doc() == e.d.dom && n.LangSaid() {
		e.z.restyled()
	}
}

func (e *scriptEnv) referrerSaid(n *dom.Node) {
	if n.Is(atom.Meta) && n.Namespace == "" && strings.EqualFold(n.Attr("name"), "referrer") && e.d.dom.Root.Contains(n) && e.z.cur == e.d {
		if p := parseReferrerPolicy([]string{n.Attr("content")}); p != "" {
			e.z.setPolicy(p)
		}
	}
}

// parseRefresh reads a refresh's content: "5", "0; url=page.html".
func parseRefresh(s string) (secs float64, target string, ok bool) {
	const space = " \t\n\f\r"
	digits := func(s string) int { return len(s) - len(strings.TrimLeft(s, "0123456789")) }
	s = strings.TrimLeft(s, space)
	n := digits(s)
	if n == 0 && !strings.HasPrefix(s, ".") {
		return 0, "", false
	}
	num := "0" + s[:n]
	if strings.HasPrefix(s[n:], ".") {
		num += "." + s[n+1:][:digits(s[n+1:])]
	}
	secs, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, "", false
	}
	s = strings.TrimLeft(s, "0123456789.")
	if s == "" {
		return secs, "", true
	}
	if !strings.ContainsRune(";,"+space, rune(s[0])) {
		return 0, "", false
	}
	s = strings.TrimLeft(s, space)
	if s != "" && (s[0] == ';' || s[0] == ',') {
		s = strings.TrimLeft(s[1:], space)
	}
	if len(s) >= 3 && strings.EqualFold(s[:3], "url") {
		if t := strings.TrimLeft(s[3:], space); strings.HasPrefix(t, "=") {
			s = strings.TrimLeft(t[1:], space)
		}
	}
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		q := s[:1]
		s, _, _ = strings.Cut(s[1:], q)
	}
	return secs, strings.TrimSpace(s), true
}

// byteText is a header's bytes as text, each a character.
func byteText(s string) string {
	for i := range len(s) {
		if s[i] >= 0x80 {
			r := make([]rune, len(s))
			for i := range len(s) {
				r[i] = rune(s[i])
			}
			return string(r)
		}
	}
	return s
}

// refreshDue goes where the page asked, once it's time (UI thread).
func (z *Zero) refreshDue() {
	z.mu.Lock()
	to, at, quick := z.refreshTo, z.refreshAt, z.refreshQuick
	due := to != "" && !time.Now().Before(at)
	if due {
		z.noRefresh()
	}
	cur, _ := z.hist.Current()
	z.mu.Unlock()
	if !due {
		return
	}
	u, err := url.Parse(to)
	if err != nil {
		return
	}
	again := cur != nil && cur.URL == to
	kind := "push"
	switch {
	case again:
		kind = "reload"
	case quick || z.stillLoading():
		kind = "replace"
	}
	if z.navFire(navEv{kind: kind, url: to}) != "" {
		return
	}
	if e := z.liveScripts(); e != nil && !again && strings.Contains(to, "#") && e.fragmentNavigate(to, quick) {
		return // (a place in the page)
	}
	if !z.mayLeave(again) {
		return
	}
	if again {
		// A refresh of the page itself: as Reload.
		z.navigate(u, "", false, navOpts{reload: true, from: z.refURL(), restore: z.scrollKept(), restoreSet: true})
		return
	}
	// A quick redirect replaces the page in the history.
	z.planFor(to, quick)
	z.navigate(u, "", false, navOpts{from: z.refURL()})
}
