package block

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

func at(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestCheck(t *testing.T) {
	const page = "https://news.example.com/a"
	for _, tc := range []struct {
		rules string
		url   string
		typ   Type
		page  string
		want  bool
	}{
		// hosts
		{"||ads.net^", "https://ads.net/x.js", Script, page, true},
		{"||ads.net^", "https://a.b.ads.net/x.js", Script, page, true},
		{"||ads.net^", "https://ads.net:8443/x.js", Script, page, true},
		{"||ads.net^", "https://bads.net/x.js", Script, page, false},
		{"||ads.net^", "https://ads.net.evil.org/x.js", Script, page, false},
		{"||ads.net^", "https://x.org/?u=ads.net/", Script, page, false},
		{"||ads.net^$third-party", "https://ads.net/x.js", Script, page, true},
		{"||ads.net^$third-party", "https://cdn.ads.net/x.js", Script, "https://www.ads.net/", false},
		{"||ads.net^$image", "https://ads.net/x.js", Script, page, false},
		{"||ads.net^$~image", "https://ads.net/x.js", Script, page, true},
		{"||ads.net^$~image", "https://ads.net/x.gif", Image, page, false},
		{"||ads.net^$popup", "https://ads.net/", Script, page, false},
		{"||ads.net^$popup", "https://ads.net/", Popup, page, true},
		{"||ads.net^", "https://ads.net/", Popup, page, false},
		{"||ads.net^$image\n||ads.net^$script", "https://ads.net/x.js", Script, page, true},
		{"||ads.net^$image\n||ads.net^$script", "https://ads.net/x.gif", Image, page, true},
		{"||example.co.uk^$3p", "https://b.example.co.uk/", XHR, "https://a.example.co.uk/", false},
		// patterns
		{"/banner/*/img^", "http://x.com/banner/foo/img", Image, page, true},
		{"/banner/*/img^", "http://x.com/banner/foo/bar/img?param", Image, page, true},
		{"/banner/*/img^", "http://x.com/banner/img", Image, page, false},
		{"/banner/*/img^", "http://x.com/banner/foo/imgraph", Image, page, false},
		{"|http://x.com/ad|", "http://x.com/ad", Image, page, true},
		{"|http://x.com/ad|", "http://x.com/ad2", Image, page, false},
		{"-ad-300x250.", "https://x.com/i/big-AD-300x250.png", Image, page, true},
		{"||x.com/ads/*.gif|", "https://www.x.com/ads/1/2.gif", Image, page, true},
		{"||x.com/ads/*.gif|", "https://www.x.com/ads/1/2.gif?x", Image, page, false},
		{"||x.com^*/pixel.", "https://x.com/a/b/pixel.png", Image, page, true},
		{"&ad_type=", "https://x.com/?a=1&ad_type=2", XHR, page, true},
		{"^promo^", "https://x.com/promo", XHR, page, true},
		{"^promo^", "https://x.com/promotion/", XHR, page, false},
		{`/^https?:\/\/[a-z]{8}\.top\//$script`, "https://abcdefgh.top/x", Script, page, true},
		{`/^https?:\/\/[a-z]{8}\.top\//$script`, "https://abcdefghi.top/x", Script, page, false},
		{"/AdFrame.$match-case", "https://x.com/adframe.html", Frame, page, false},
		{"/AdFrame.$match-case", "https://x.com/AdFrame.html", Frame, page, true},
		// pages
		{"/t.js$domain=example.com|foo.org", "https://x.com/t.js", Script, page, true},
		{"/t.js$domain=foo.org", "https://x.com/t.js", Script, page, false},
		{"/t.js$domain=example.com|~news.example.com", "https://x.com/t.js", Script, page, false},
		{"/t.js$domain=~foo.org", "https://x.com/t.js", Script, page, true},
		{"/t.js$domain=example.*", "https://x.com/t.js", Script, page, true},
		{"/t.js$domain=example.*", "https://x.com/t.js", Script, "https://example.co.uk/", true},
		{"*$script,3p,denyallow=good.com,domain=example.com", "https://cdn.good.com/t.js", Script, page, false},
		{"*$script,3p,denyallow=good.com,domain=example.com", "https://bad.com/t.js", Script, page, true},
		// exceptions
		{"||ads.net^\n@@||ads.net/ok.js", "https://ads.net/ok.js", Script, page, false},
		{"||ads.net^\n@@||ads.net/ok.js", "https://ads.net/no.js", Script, page, true},
		{"||ads.net^\n@@||ads.net^$domain=example.com", "https://ads.net/no.js", Script, page, false},
		{"||ads.net^\n@@||example.com^$document", "https://ads.net/no.js", Script, page, false},
		{"||ads.net^\n@@||other.com^$document", "https://ads.net/no.js", Script, page, true},
		{"||ads.net^$important\n@@||ads.net^", "https://ads.net/no.js", Script, page, true},
		{"||ads.net^$script\n||ads.net^$script,badfilter", "https://ads.net/no.js", Script, page, false},
		// what isn't known isn't used
		{"||ads.net^$removeparam=x", "https://ads.net/no.js", Script, page, false},
		{"||ads.net^$csp=script-src none", "https://ads.net/no.js", Script, page, false},
		{"! ||ads.net^\n[Adblock Plus 2.0]\n\n||a.net^", "https://ads.net/no.js", Script, page, false},
		{"||ads.net^", "data:text/plain,ads.net", Image, page, false},
	} {
		got := NewEngine(tc.rules).Check(&Request{URL: at(tc.url), Page: at(tc.page), Type: tc.typ}).Block
		if got != tc.want {
			t.Errorf("%q, %s (type %b) of %s: blocked %v", tc.rules, tc.url, tc.typ, tc.page, got)
		}
	}
	e := NewEngine("||ads.net^$script,redirect=noopjs\n||top.com^\n@@||home.org^$document")
	if v := e.Check(&Request{URL: at("https://ads.net/a.js"), Page: at(page), Type: Script}); v != (Verdict{true, "js"}) {
		t.Errorf("a stand-in: %+v", v)
	}
	if v := e.Check(&Request{URL: at("https://top.com/a.js"), Page: at(page), Top: at("https://home.org/"), Type: Script}); v.Block {
		t.Error("blocked in a frame of an excepted page")
	}
}

// hides says whether h hides a class or ID by itself.
func hides(h *Hiding, sel string) bool {
	if sel[0] == '.' {
		return h.Class(sel[1:])
	}
	return h.ID(sel[1:])
}

func TestHide(t *testing.T) {
	e := NewEngine(strings.Join([]string{
		"##.ad", "###banner", "##.ok", "##div[id^=\"gad\"]", "example.com##.promo > a", "~news.example.com,example.com##.not-news",
		"example.*##.anywhere", "example.com#@#.ok", "#@#.never", "##.never", "example.com##+js(x)", "example.com##.x:has-text(ad)",
		"example.com#?#.y", "~example.com##.others", "@@||quiet.org^$generichide", "quiet.org##.q", "@@||none.org^$elemhide",
		`##a[href*=".adclick.net/"]`, `##a[href^="/out/ad/"]`, `##[href*="://shown.net/"]`, `example.com#@#[href*="://shown.net/"]`, `##a[href*="?zone="]`,
	}, "\n"))
	h := e.Hide(at("https://news.example.com/"), nil)
	for sel, want := range map[string]bool{".ad": true, "#banner": true, "#ad": false, ".ok": false, ".never": false, ".others": false} {
		if hides(h, sel) != want {
			t.Errorf("%s hidden: %v", sel, !want)
		}
	}
	for href, want := range map[string]bool{"https://x.adclick.net/go?1": true, "https://adclick.network/": false, "/out/AD/1": true, "/a/out/ad/1": false,
		"https://shown.net/": false, "https://a.example.com/": false, "": false, "go.php?zone=5": true} {
		if h.Link(href) != want {
			t.Errorf("a link to %s hidden: %v", href, !want)
		}
	}
	if !strings.Contains(h.Generic, `div[id^="gad"]{`) {
		t.Errorf("generic: %s", h.Generic)
	}
	if want := ".promo > a{display:none!important}\n.anywhere{display:none!important}\n"; h.Site != want {
		t.Errorf("site: %s", h.Site)
	}
	if o := e.Hide(at("https://other.org/"), nil); !o.Class("ok") || !o.Class("others") || o.Site != "" {
		t.Error("on another site")
	}
	if q := e.Hide(at("https://quiet.org/"), nil); q.Class("ad") || q.Generic != "" || q.Site == "" {
		t.Errorf("without the generic ones: %+v", q)
	}
	if e.Hide(at("https://none.org/"), nil) != nil || e.Hide(at("file:///a.html"), nil) != nil {
		t.Error("hidden where nothing is")
	}
}

// Any list is read, and any address matched, without a crash.
func FuzzRules(f *testing.F) {
	f.Add("||a.b^$script,domain=x|~y", "https://a.b/c?d")
	f.Add("/a[/$x", "http://a/")
	f.Add("a##b\n*^*|", "wss://[::1]:3/")
	f.Fuzz(func(t *testing.T, rules, u string) {
		x, err := url.Parse(u)
		if err != nil {
			return
		}
		e := NewEngine(rules)
		e.Check(&Request{URL: x, Page: x, Type: Script})
		if h := e.Hide(x, x); h != nil {
			h.Class("a")
		}
	})
}

// BLOCK_LISTS="file file" times real ones.
func lists(b testing.TB) []string {
	var out []string
	for _, f := range strings.Fields(os.Getenv("BLOCK_LISTS")) {
		d, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		out = append(out, string(d))
	}
	if out == nil {
		b.Skip("no BLOCK_LISTS")
	}
	return out
}

func BenchmarkRead(b *testing.B) {
	l := lists(b)
	b.ReportAllocs()
	for b.Loop() {
		NewEngine(l...)
	}
}

func BenchmarkCheck(b *testing.B) {
	e := NewEngine(lists(b)...)
	b.Logf("%d rules; block: %d hosts, %d words, %d others; allow: %d hosts, %d words, %d others; %d pages", e.Rules(),
		len(e.block.hosts), len(e.block.words), len(e.block.rest), len(e.allow.hosts), len(e.allow.words), len(e.allow.rest), len(e.pages))
	page := at("https://www.theguardian.com/international")
	rs := []*Request{
		{at("https://assets.guim.co.uk/assets/graun.standalone.commercial.a1b2c3d4e5.js"), page, nil, Script},
		{at("https://i.guim.co.uk/img/media/0f3bb3c1/0_0_5000_3000/master/5000.jpg?width=465&dpr=1&s=none&crop=5%3A4"), page, nil, Image},
		{at("https://securepubads.g.doubleclick.net/tag/js/gpt.js"), page, nil, Script},
		{at("https://api.nextgen.guardianapis.com/email/form/footer"), page, nil, XHR},
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		e.Check(rs[i%len(rs)])
	}
}
