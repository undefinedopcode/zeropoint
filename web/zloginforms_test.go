package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

type loginPromptOf struct {
	credPromptOf
	never string
}

func (p loginPromptOf) KeepLogin(origin string, s SavedPassword, changed bool, answer func(bool)) {
	p.c.note("keep " + origin + " " + s.ID + "/" + s.Password + map[bool]string{true: " changed"}[changed])
	answer(p.c.keep)
}

func (p loginPromptOf) NoLogins(origin string) bool { return origin == p.never }

type loginRig struct {
	*threadWindow
	c *testCreds
	t *testing.T
}

func loginPage(t *testing.T, never string, pages map[string]string) *loginRig {
	c := newTestCreds()
	z := NewZero(ZeroOptions{Scripts: true, Thread: true, Fetcher: &site{pages: pages}, Credentials: c, CredentialPrompt: loginPromptOf{credPromptOf{c}, never}})
	t.Cleanup(z.Close)
	w := &loginRig{&threadWindow{z: z, wakes: make(chan struct{}, 1)}, c, t}
	z.Resize(600, 400, 1)
	z.Load("https://e.com/")
	w.at("https://e.com/")
	return w
}

func (w *loginRig) at(u string) {
	w.t.Helper()
	w.until(w.t, 5*time.Second, "at "+u, func() (ok bool) {
		w.z.call(time.Second, func() {
			ok = w.z.js != nil && w.z.js.d == w.z.cur && !w.z.js.loading() && w.z.page != nil && w.z.pageURL().String() == u
		})
		return ok
	})
}

func (w *loginRig) do(f func(z *Zero)) {
	w.t.Helper()
	if !w.z.call(5*time.Second, func() { f(w.z) }) {
		w.t.Fatal("the page is busy")
	}
}

// field is the control's ID of the page's element id.
func (w *loginRig) field(id string) (out string) {
	w.t.Helper()
	w.do(func(z *Zero) {
		if f := z.fieldAt(z.cur.dom.ByID(id)); f != nil {
			out = f.id
		}
	})
	if out == "" {
		w.t.Fatal("no field " + id)
	}
	return out
}

func (w *loginRig) typeIn(id, text string) {
	w.t.Helper()
	w.z.ControlEvent(zp.TextChanged{ID: w.field(id), Text: text})
}

func (w *loginRig) asked() string {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	return strings.Join(w.c.asked, "|")
}

func (w *loginRig) js(src string) (out string) {
	w.t.Helper()
	w.do(func(z *Zero) { out = eval(w.t, z, src) })
	return out
}

const loginHTML = `<!doctype html><form action="/in" id=f><input id=u name=u><input id=p name=p type=password><button id=go>Log in</button></form>`

// A login that goes to a page without a password field is offered to be
// kept, once; one that comes back to a login form isn't.
func TestLoginKept(t *testing.T) {
	w := loginPage(t, "", map[string]string{"https://e.com/": loginHTML, "https://e.com/in?u=ann&p=pw1": "<p>Hello", "https://e.com/in?u=ann&p=bad": loginHTML,
		"https://e.com/in?u=ann&p=pw2": "<p>Hello"})
	w.typeIn("u", "ann")
	w.typeIn("p", "bad")
	w.z.ControlEvent(zp.Submit{ID: w.field("p")})
	w.at("https://e.com/in?u=ann&p=bad")
	time.Sleep(2 * time.Second)
	if got := w.asked(); got != "" {
		t.Fatalf("a login refused: %q", got)
	}
	w.typeIn("u", "ann")
	w.typeIn("p", "pw1")
	w.z.ControlEvent(zp.Submit{ID: w.field("p")})
	w.until(t, 8*time.Second, "asked", func() bool { return w.asked() != "" })
	if got := w.asked(); got != "keep https://e.com ann/pw1" {
		t.Errorf("asked %q", got)
	}
	w.until(t, 5*time.Second, "kept", func() bool { p, _ := w.c.Passwords("https://e.com"); return len(p) == 1 && p[0].Password == "pw1" })

	// The same again says nothing; another password asks to change it.
	for _, c := range [][2]string{{"pw1", ""}, {"pw2", "|keep https://e.com ann/pw2 changed"}} {
		w.z.Load("https://e.com/")
		w.at("https://e.com/")
		was := w.asked()
		w.typeIn("u", "ann")
		w.typeIn("p", c[0])
		w.z.ControlEvent(zp.Submit{ID: w.field("p")})
		if c[1] == "" {
			w.at("https://e.com/in?u=ann&p=pw1")
			time.Sleep(2 * time.Second)
		} else {
			w.until(t, 8*time.Second, "asked again", func() bool { return w.asked() != was })
		}
		if got := w.asked(); got != was+c[1] {
			t.Errorf("%s: asked %q", c[0], got)
		}
	}
}

// Logins without a submission (a button's script, the form taken away),
// and ones that aren't: a link followed, or a site never to be asked for.
func TestLoginScripted(t *testing.T) {
	t.Parallel()
	const page = `<!doctype html><div id=box><input id=u type=email><input id=p type=password><button id=go onclick="setTimeout(() => { p.value = ''; box.remove() }, 100)">Go</button></div><a id=a href="/other">Forgot it?</a>`
	pages := map[string]string{"https://e.com/": page, "https://e.com/other": "<p>Other"}
	for _, c := range []struct{ never, click, want string }{
		{"", "go", "keep https://e.com ann@x/pw1"},
		{"", "a", ""},
		{"https://e.com", "go", ""},
	} {
		w := loginPage(t, c.never, pages)
		w.typeIn("u", "ann@x")
		w.typeIn("p", "pw1")
		w.do(func(z *Zero) {
			n := z.cur.dom.ByID(c.click)
			z.mouse(n, "click", 5, 5, zp.ButtonLeft, 0)
			if c.click == "a" {
				z.js.navigate("/other", false)
			}
		})
		if c.want != "" {
			w.until(t, 8*time.Second, "asked", func() bool { return w.asked() != "" })
		} else {
			time.Sleep(2500 * time.Millisecond)
		}
		if got := w.asked(); got != c.want {
			t.Errorf("%+v: asked %q", c, got)
		}
	}
}

// A form's fields are told for what they are.
func TestLoginFields(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]string{
		{`<input id=u value=ann><input id=p type=password value=1>`, "u p", "u p"},
		{`<input id=s type=search value=x><input id=e type=email value=ann><input id=p type=password value=1><input id=after value=z>`, "e p", "e p"},
		{`<input id=n autocomplete=username value=ann><input id=x value=y><input id=p type=password value=1>`, "n p", "n p"},
		{`<input id=u value=ann><input id=p type=password value=1><input id=q type=password value=1>`, "u q changed", " "},
		{`<input id=o type=password value=0><input id=p type=password value=1><input id=q type=password value=1>`, " p changed", " "},
		{`<input id=u value=ann><input id=p type=password autocomplete=new-password value=1>`, "u p changed", " "},
		{`<input id=u value=ann><input id=c type=password autocomplete=one-time-code value=1>`, "u ", "u "},
		{`<input id=h style="display:none" value=trap><input id=u value=ann><input id=p type=password value=1>`, "u p", "u p"},
	} {
		w := loginPage(t, "", map[string]string{"https://e.com/": "<!doctype html><script></script><form id=f>" + c[0] + "</form>"})
		w.do(func(z *Zero) {
			for i, filled := range []bool{true, false} {
				l, change := z.loginFields(z.cur.dom.ByID("f"), filled)
				got := ""
				if l.user != nil {
					got = l.user.n.ID()
				}
				got += " "
				if l.pass != nil {
					got += l.pass.n.ID()
				}
				if change && filled {
					got += " changed"
				}
				if got != c[1+i] {
					t.Errorf("%s filled %v: %q, not %q", c[0], filled, got, c[1+i])
				}
			}
		})
	}
}

// What's kept is shown under a login's fields when they're pressed, not
// before, and fills them when it's picked: the page gets nothing till
// then.
func TestLoginFilled(t *testing.T) {
	t.Parallel()
	w := loginPage(t, "", map[string]string{"https://e.com/": loginHTML + `<input id=other><script>
		var log = [];
		for (const e of ["input", "change"]) addEventListener(e, x => log.push(e + " " + x.target.id + " " + x.isTrusted));
		Object.defineProperty(p, "value", {get() { return "hidden" }, set() { log.push("set") }});
	</script>`})
	w.c.SavePassword("https://e.com", SavedPassword{ID: "ann", Password: "pw1"})
	w.c.SavePassword("https://e.com", SavedPassword{ID: "bob", Password: "pw2"})
	w.c.SavePassword("https://other.com", SavedPassword{ID: "eve", Password: "pw3"})
	raw := `u.value + "," + Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").get.call(p)`
	press := func(id string) {
		w.do(func(z *Zero) {
			var n *dom.Node = z.cur.dom.ByID(id)
			z.loginOffer(z.fieldAt(n))
		})
	}
	shown := func() (out string) {
		w.do(func(z *Zero) {
			if z.logins.open != nil {
				out = z.logins.open.ID()
				for _, k := range z.logins.kept {
					out += " " + k.ID + "/" + k.Password
				}
			}
		})
		return out
	}
	if got := w.js(raw); got != "," || shown() != "" {
		t.Errorf("before anything's pressed: %q %q", got, shown())
	}
	press("other")
	time.Sleep(100 * time.Millisecond)
	if got := shown(); got != "" {
		t.Errorf("under another field: %q", got)
	}
	press("p")
	w.until(t, 3*time.Second, "shown", func() bool { return shown() != "" })
	if got := shown(); got != "p ann/ bob/" {
		t.Errorf("shown %q", got)
	}
	id := w.field("p")
	if c, _ := w.z.Controls(&zp.LightTheme); len(c) == 0 {
		t.Error("no controls")
	}
	w.z.ControlEvent(zp.Click{ID: id + ".login1"})
	w.until(t, 3*time.Second, "filled", func() bool { return w.js(raw) == "bob,pw2" })
	if got := w.js(`log.join()`); got != "input u true,change u true,input p true,change p true" {
		t.Errorf("events %q", got)
	}
	if got := shown(); got != "" {
		t.Errorf("still shown: %q", got)
	}
	// (Picked with nothing shown: nothing.)
	w.js(`u.value = ""; 0`)
	w.z.ControlEvent(zp.Click{ID: id + ".login0"})
	time.Sleep(100 * time.Millisecond)
	if got := w.js(raw); got != ",pw2" {
		t.Errorf("filled unasked: %q", got)
	}
	// Typing takes them away.
	press("u")
	w.until(t, 3*time.Second, "shown", func() bool { return shown() != "" })
	w.typeIn("u", "x")
	if got := shown(); got != "" {
		t.Errorf("shown while typing: %q", got)
	}
}
