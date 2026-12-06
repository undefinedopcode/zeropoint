package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Run by the toolkit (Work), a long task yields: in its turns the page
// scrolls, but isn't laid out, and no script runs (the scroll event and
// a pointer move come after the task); the time the turns take isn't
// the task's, for its limit.
func TestWorkYields(t *testing.T) {
	old := scriptTaskLimit
	scriptTaskLimit = 250 * time.Millisecond
	defer func() { scriptTaskLimit = old }()
	z := scripted(t, onePage(`<!doctype html><body style="height: 5000px; margin: 0"><script>
var log = [], inTask = false;
addEventListener("scroll", function () { log.push("scroll:" + inTask); });
addEventListener("mousemove", function () { log.push("move:" + inTask); });
function long() {
	inTask = true;
	document.body.appendChild(document.createElement("p")).textContent = "added";
	var t = Date.now(); while (Date.now() - t < 150) {}
	inTask = false;
	log.push("done");
}
</script>`), "https://e.com/")
	eval(t, z, `setTimeout(long, 0)`)
	yields, laid, scrolled := 0, false, float32(0)
	yield := func() {
		yields++
		if yields > 2 {
			return
		}
		time.Sleep(100 * time.Millisecond) // a slow frame: 200ms, the task's 150 over its limit
		if yields == 1 {
			before := z.page
			z.Wheel(0, 100, 0)
			z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 10, Y: 10})
			z.layoutIn(testText, 800, 600) // as painting a frame does
			laid, scrolled = z.page != before, z.scrollY
		}
	}
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Work(yield)
		if strings.Contains(eval(t, z, `log.join()`), "scroll") {
			break
		}
	}
	if yields == 0 {
		t.Fatal("the task didn't yield")
	}
	if laid {
		t.Error("laid out in a yield")
	}
	if scrolled != 100 {
		t.Errorf("scrolled to %v in a yield", scrolled)
	}
	if got := eval(t, z, `log.join()`); got != "done,move:false,scroll:false" {
		t.Errorf("log %s", got)
	}
	for _, l := range z.Console() {
		if strings.Contains(l, "too long") {
			t.Errorf("stopped: %s", l)
		}
	}
	// Painted from here on, the page's scripts are Work's: Paint runs none.
	eval(t, z, `setTimeout(function () { log.push("ran") }, 0)`)
	time.Sleep(50 * time.Millisecond)
	z.layoutIn(testText, 800, 600)
	if got := eval(t, z, `log.join()`); strings.Contains(got, "ran") {
		t.Errorf("a task ran in a paint: %s", got)
	}
	z.Work(func() {})
	if got := eval(t, z, `log.join()`); !strings.Contains(got, "ran") {
		t.Errorf("Work didn't run the task: %s", got)
	}
}
