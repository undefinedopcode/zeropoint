package web

import (
	"sync"
	"testing"
	"time"
)

// fakeClip is a clipboard other programs copy to.
type fakeClip struct {
	sync.Mutex
	types []string
	read  int
	looks int
}

func (c *fakeClip) Clipboard() (string, bool) { c.Lock(); c.read++; c.Unlock(); return "secret", true }
func (c *fakeClip) ClipboardData(string) ([]byte, bool) {
	c.Lock()
	c.read++
	c.Unlock()
	return nil, false
}
func (c *fakeClip) ClipboardTypes() []string {
	c.Lock()
	defer c.Unlock()
	c.looks++
	return c.types
}
func (c *fakeClip) put(types ...string) { c.Lock(); c.types = types; c.Unlock() }

// A page is told that the clipboard's changed, in kinds and never what: as it
// happens if it has the focus, once as it gets it if not, and only if it's
// been used.
func TestClipboardChange(t *testing.T) {
	const page = `<script>var L=[],ids=new Set;navigator.clipboard.onclipboardchange=e=>{ids.add(e.changeId);L.push(e.types.join("+")+[e.isTrusted,Object.isFrozen(e.types),e.types===e.types,typeof e.changeId,e.target===navigator.clipboard])}</script>`
	clip := &fakeClip{}
	with := func(o *ZeroOptions) { o.Clipboard = clip }
	s := &site{pages: map[string]string{"https://e.com/": page + `<iframe id=f src="/in"></iframe>`, "https://e.com/in": page + "<input id=i>"}}
	z, other := scripted(t, s, "https://e.com/", with), scripted(t, s, "https://e.com/", with)
	look := func(what string, z *Zero, src, want string) {
		t.Helper()
		got := ""
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
			z.Settle(testText, 800, 600, 30*time.Millisecond)
			if now := eval(t, z, src); now != "" {
				got = now
			}
			if got == want && want != "" {
				return
			}
			if want == "" && time.Until(end) < 2700*time.Millisecond {
				break
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	const ok = "true,true,true,bigint,true"
	copies := func(pairs ...[2]string) { // (and it's then on the clipboard)
		kinds := []string{}
		for _, p := range pairs {
			kinds = append(kinds, p[0])
		}
		clip.put(kinds...)
		z.copyPairs(pairs)
	}
	copies([2]string{"text/plain", "a"})
	look("a page not used", z, `L.join()`, "")
	z.userActivated()
	other.userActivated()
	other.SetActive(false)
	copies([2]string{"text/plain", "a"}, [2]string{"text/html", "b"}, [2]string{"web a/b", "c"})
	look("its own", z, `L.splice(0).join()`, "text/plain+text/html"+ok)
	look("out of sight", other, `L.join()`, "")
	copies([2]string{"text/plain", "d"})
	look("again", z, `L.splice(0).join()+ids.size`, "text/plain"+ok+"2")
	other.SetActive(true)
	look("seen at last, once", other, `L.splice(0).join()`, "text/plain"+ok)
	// another program's
	z.SetActive(false)
	waitUntil(t, func() bool { clip.Lock(); defer clip.Unlock(); return clip.looks >= 3 }) // (what's there is noted: other's leaving and coming, and this)
	clip.put("image/png", "text/rtf")
	z.SetActive(true)
	look("another program's", z, `L.splice(0).join()`, "image/png"+ok)
	if clip.read != 0 {
		t.Errorf("what's on the clipboard was read %d times", clip.read)
	}
}
