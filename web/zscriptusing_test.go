package web

import (
	"os"
	"strings"
	"testing"
	"time"
)

func usingFile(t *testing.T, name string) string {
	b, err := os.ReadFile("testdata/using/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func sameLines(t *testing.T, got, want string) {
	g, w := strings.Split(strings.TrimSpace(got), "\n"), strings.Split(strings.TrimSpace(want), "\n")
	if len(g) != len(w) {
		t.Errorf("%d lines, not %d", len(g), len(w))
	}
	for i := range min(len(g), len(w)) {
		if strings.TrimSpace(g[i]) != strings.TrimSpace(w[i]) {
			t.Errorf("%s\nnot %s", g[i], w[i])
		}
	}
}

// TestUsing is using, await using, DisposableStack, AsyncDisposableStack
// and SuppressedError, against Chrome: their properties, errors, stacks,
// and the order things happen in.
func TestUsing(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://example.com/api.html": usingFile(t, "api.html")}}, "https://example.com/api.html")
	waitJS(t, z, `window.done === true`)
	sameLines(t, eval(t, z, `o.textContent`), usingFile(t, "api.txt"))
}

// TestUsingRandom runs random functions with usings, against V8.
func TestUsingRandom(t *testing.T) {
	page := "<!doctype html><script>" + usingFile(t, "random.js") + "\nmain(7, 400).then(r => { window.res = r.join('\\n') })</script>"
	z := scripted(t, &site{pages: map[string]string{"https://example.com/": page}}, "https://example.com/")
	waitJS(t, z, `typeof window.res === "string"`)
	sameLines(t, eval(t, z, `window.res`), usingFile(t, "random.txt"))
}

// An await in an iframe that shares its parent's engine takes the turns
// it does anywhere, and import()'s errors are the frame's own.
func TestFrameRealmJobs(t *testing.T) {
	src := `var got = "";
(async function () {
  var log = [], end = (async function () { for (var i = 0; i < 3; i++) { await Promise.resolve(); log.push("a" + i); } })();
  (async function () { for (var i = 0; i < 6; i++) { await 0; log.push(i); } })();
  await end; await 0; await 0; await 0; await 0;
  var g = (async function* () { yield 1; yield 2; })(); for await (var x of g) log.push("g" + x);
  await import("bare").catch(function (e) { log.push(e instanceof TypeError); });
  await import("/none.js").catch(function (e) { log.push(e instanceof TypeError); });
  got = log.join();
})();`
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/":  `<body><iframe src="/f"></iframe><script>` + src + `</script>`,
		"https://e.com/f": `<body><script>` + src + `</script>`,
	}}, "https://e.com/")
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && eval(t, z, `!!(got && frames[0] && frames[0].got)`) != "true"; {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	top, in := eval(t, z, `got`), eval(t, z, `frames[0].got`)
	if want := "a0,0,a1,1,a2,2,3,4,5,g1,g2,true,true"; top != want || in != want {
		t.Errorf("got %s, in a frame %s, want %s", top, in, want)
	}
}
