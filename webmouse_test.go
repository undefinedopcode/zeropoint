package zeropoint_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// The mouse on a page's controls, which the toolkit works, reaches the
// page as it does on the page itself: in Chrome's order, clicks counted.
// A page that cancels contextmenu has no menu of ours.
func TestWebMouse(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	z := web.NewZero(web.ZeroOptions{Scripts: true})
	page := func(cancel bool) {
		z.LoadHTML(fmt.Sprintf(`<!doctype html><title>-</title><body style="margin:0"><style>body>*{display:block;margin:10px;height:30px;width:200px}</style>
<input id=t><select id=s><option>1<option>2</select><textarea id=a></textarea><input type=range id=r><input type=date id=d><input type=file id=f><input type=checkbox id=c><button id=b>B</button>
<script>var L=[];"mouseenter mousedown mouseup click dblclick contextmenu auxclick".split(" ").forEach(function(k){
document.addEventListener(k,function(e){if(%v&&k==="contextmenu")e.preventDefault();if(e.target.id){L.push(e.target.id+":"+k+e.detail);document.title=L.join(" ")}},true)})</script>`, cancel), "https://e.com/")
		if !z.WaitLoaded(2 * time.Second) {
			t.Fatal("not loaded")
		}
	}
	page(false)
	th := zp.LightTheme
	h := zp.NewHarness(t, zp.Col(zp.WebView(&th, "page", z).W(zp.Px(800)).H(zp.Px(600))))
	title := func() string {
		h.Frame()
		h.Frame()
		last := ""
		for _, e := range h.Events() {
			if x, ok := e.(zp.WebTitleChanged); ok {
				last = x.Title
			}
		}
		return last
	}
	for range 3 {
		h.Frame()
	}

	for _, id := range h.Kids("page") {
		if id == "" {
			continue
		}

		h.Click(id)
		h.Click(id)
	}
	got := title()
	for _, el := range strings.Fields("t s a r d f") {
		var its []string
		for _, e := range strings.Fields(got) {
			if s, ok := strings.CutPrefix(e, el+":"); ok {
				its = append(its, s)
			}
		}
		const want = "mouseenter0 mousedown1 mouseup1 click1 mousedown2 mouseup2 click2 dblclick2"
		if s := strings.Join(its, " "); s != want {
			t.Errorf("%s: %s\nnot %s", el, s, want)
		}
	}

	for _, cancel := range []bool{true, false} {
		page(cancel)
		for range 3 {
			h.Frame()
		}
		title()
		h.RightClick("page")
		if h.MenuOpen("page") == cancel {
			t.Errorf("contextmenu cancelled: %v; the menu's open: %v", cancel, cancel)
		}
	}
	h.Key(zp.KeyEscape, "") // (shut the menu)
	ids := h.Kids("page")
	h.RightClick(ids[0])
	if got := title(); !strings.Contains(got, "t:contextmenu0") {
		t.Errorf("a right click on a field: %s", got)
	}
}
