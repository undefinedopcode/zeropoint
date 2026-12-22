package web

import (
	"context"
	"strings"
	"testing"
	"time"
)

// slowSite is a site whose URLs with "slow" in them take a while.
type slowSite struct{ *site }

func (s slowSite) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if strings.Contains(r.URL.Path, "slow") {
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	return s.site.Fetch(ctx, r)
}

// Scripts a script puts in with async set false run in the order they
// were put in, whichever comes first (as module loaders count on); those
// left async (a made script's is, till set) run as they come; async
// reads true on a made script till it's set.
func TestInsertedScriptOrder(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://o.test/": `<!doctype html><script>
window.order = [];
var forced = document.createElement("script").async;
function add(src, async) {
  var s = document.createElement("script");
  if (async !== undefined) s.async = async;
  s.src = src;
  document.head.appendChild(s);
}
add("/slow1.js", false); add("/fast2.js", false); add("/slow3.js", false); add("/fast4.js", false);
add("/slowA.js"); add("/fastB.js");
</script>`,
		"https://o.test/slow1.js": `order.push(1)`,
		"https://o.test/fast2.js": `order.push(2)`,
		"https://o.test/slow3.js": `order.push(3)`,
		"https://o.test/fast4.js": `order.push(4)`,
		"https://o.test/slowA.js": `order.push("A")`,
		"https://o.test/fastB.js": `order.push("B")`,
	}}
	z := NewZero(ZeroOptions{Fetcher: slowSite{s}, Scripts: true})
	defer z.Close()
	z.Load("https://o.test/")
	if !z.WaitLoaded(3 * time.Second) {
		t.Fatal("not loaded")
	}
	got := waitEval(t, z, `window.order && order.length == 6 ? order.join() + "," + forced : ""`)
	// the ordered four in order; B (async, quick) before A
	if got == "" {
		t.Fatalf("not all ran: %q", got)
	}
	nums := []string{}
	for _, p := range strings.Split(got, ",") {
		if strings.Contains("1234", p) && p != "" {
			nums = append(nums, p)
		}
	}
	if strings.Join(nums, "") != "1234" || strings.Index(got, "B") > strings.Index(got, "A") || !strings.HasSuffix(got, ",true") {
		t.Errorf("order %s (want 1,2,3,4 in turn, B before A, async forced true)", got)
	}
}

// :scope is the element a query's run on (not the root): Material lists
// leave out items of lists nested in theirs with
// querySelectorAll(":scope .list .item"), which took every item when it
// was the root.
func TestQueryScope(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><div class=x><ul id=u class=l><li class=i>a</li><li class=i id=b>b<ul class=l><li class=i>c</li></ul></li></ul></div>`}}
	z := scripted(t, s, "https://i.test/")
	got := eval(t, z, `var u = document.getElementById("u"), b = document.getElementById("b");
JSON.stringify([u.querySelectorAll(":scope .l .i").length, u.querySelectorAll(".l .i").length, u.querySelectorAll(":scope > .i").length,
  u.querySelector(":scope > .i").textContent, document.querySelectorAll(":scope .x").length, u.matches(":scope.l"), b.matches(":scope"),
  b.closest(":scope") === b, u.querySelectorAll(":scope").length])`)
	if want := `[1,3,2,"a",1,true,true,true,0]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
