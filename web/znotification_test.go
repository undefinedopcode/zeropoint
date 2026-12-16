package web

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"sync"
	"testing"
)

// testNotifier keeps what pages show, as a desktop would.
type testNotifier struct {
	mu     sync.Mutex
	shown  []Notification
	closed []string
}

func (n *testNotifier) Show(x Notification) {
	n.mu.Lock()
	n.shown = append(n.shown, x)
	n.mu.Unlock()
}

func (n *testNotifier) Close(id string) {
	n.mu.Lock()
	n.closed = append(n.closed, id)
	n.mu.Unlock()
}

func notePage(t *testing.T, perms Permissions, nt Notifier, u string) *Zero {
	t.Helper()
	return scripted(t, &site{pages: map[string]string{u: `<!doctype html><script>var log = [], out = {};</script>`}}, u,
		func(o *ZeroOptions) { o.Permissions, o.Notifier = perms, nt })
}

// A page asks to show notifications, shows one (its icon loaded and
// given to the app), hears it shown, clicked and closed; one with the
// same tag replaces it; closing one goes to the app. Without the say of
// the app, or over http, it's denied.
func TestNotifications(t *testing.T) {
	perms := &testPerms{states: map[string]string{}, answer: true}
	nt := &testNotifier{}
	z := notePage(t, perms, nt, "https://e.com/")
	var buf bytes.Buffer
	im := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	im.Set(1, 1, color.NRGBA{255, 0, 0, 255})
	png.Encode(&buf, im)
	icon := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	eval(t, z, `out.before = Notification.permission;
navigator.permissions.query({name: "notifications"}).then(function (s) { out.query = s.state; });
Notification.requestPermission(function (s) { log.push("cb:" + s); }).then(function (s) {
  log.push("asked:" + s + ":" + Notification.permission);
  var n = new Notification("Hi", {body: "there", tag: "t", lang: "en-GB", icon: "`+icon+`", data: {a: [1]}, requireInteraction: true});
  out.n = n;
  out.attrs = [n.title, n.body, n.tag, n.lang, n.dir, n.data.a[0], n.requireInteraction, n.silent, n.icon.slice(0, 10), n.actions.length].join();
  n.onshow = function (e) { log.push("show:" + e.type); };
  n.addEventListener("click", function (e) { log.push("click:" + e.cancelable); });
  n.onclose = function () { log.push("close1"); };
});`)
	waitFor(t, z, "log.indexOf('show:show') >= 0")
	if got := eval(t, z, `out.before + "|" + out.query + "|" + log.join() + "|" + out.attrs`); got != "default|prompt|cb:granted,asked:granted:granted,show:show|Hi,there,t,en-GB,auto,1,true,,data:image,0" {
		t.Fatalf("got %s", got)
	}
	nt.mu.Lock()
	if len(nt.shown) != 1 {
		t.Fatalf("shown %+v", nt.shown)
	}
	n1 := nt.shown[0]
	nt.mu.Unlock()
	if n1.Title != "Hi" || n1.Body != "there" || n1.Origin != "https://e.com" || !n1.RequireInteraction || n1.Icon == nil || n1.Icon.Bounds().Dx() != 4 {
		t.Fatalf("shown %+v", n1)
	}
	if r, _, _, _ := n1.Icon.At(1, 1).RGBA(); r>>8 != 255 {
		t.Error("icon's pixels")
	}
	z.NotificationClicked(n1.ID)
	waitFor(t, z, "log.indexOf('click:true') >= 0")
	// The same tag: it replaces the first, which closes.
	eval(t, z, `var n2 = new Notification("Again", {tag: "t"}); n2.onshow = function () { log.push("show2"); }; n2.onclose = function () { log.push("close2"); };`)
	waitFor(t, z, "log.indexOf('show2') >= 0 && log.indexOf('close1') >= 0")
	nt.mu.Lock()
	n2 := nt.shown[len(nt.shown)-1]
	nt.mu.Unlock()
	if n2.Replaces != n1.ID || n2.Icon != nil {
		t.Fatalf("second %+v", n2)
	}
	// The app says it's gone: the page hears close.
	z.NotificationClosed(n2.ID)
	waitFor(t, z, "log.indexOf('close2') >= 0")
	// The page closes one: the app's told.
	eval(t, z, `var n3 = new Notification("Three"); n3.onshow = function () { n3.close(); }; n3.onclose = function () { log.push("close3"); };`)
	waitFor(t, z, "log.indexOf('close3') >= 0")
	nt.mu.Lock()
	if len(nt.closed) != 1 || nt.closed[0] != nt.shown[len(nt.shown)-1].ID {
		t.Errorf("closed %v", nt.closed)
	}
	nt.mu.Unlock()
	// Errors: bad arguments throw; a lang that isn't one is "".
	if got := eval(t, z, `var r = [];
try { new Notification(); } catch (e) { r.push(e.name); }
try { Notification("x"); } catch (e) { r.push(e.name); }
try { new Notification("x", {dir: "up"}); } catch (e) { r.push(e.name); }
try { new Notification("x", {renotify: true}); } catch (e) { r.push(e.name); }
try { new Notification("x", {silent: true, vibrate: [1]}); } catch (e) { r.push(e.name); }
var q = new Notification("x", {lang: "en-"}); r.push(JSON.stringify(q.lang)); q.close();
r.join()`); got != `TypeError,TypeError,TypeError,TypeError,TypeError,""` {
		t.Errorf("errors: %s", got)
	}

	// Denied: the page hears error, the app sees nothing.
	perms2 := &testPerms{states: map[string]string{"notifications": "denied"}}
	nt2 := &testNotifier{}
	z2 := notePage(t, perms2, nt2, "https://e.com/")
	eval(t, z2, `out.p = Notification.permission; var d = new Notification("No"); d.onerror = function (e) { log.push("error:" + e.type); };`)
	waitFor(t, z2, "log.length > 0")
	if got := eval(t, z2, "out.p + '|' + log.join()"); got != "denied|error:error" || len(nt2.shown) != 0 {
		t.Errorf("denied: %s %v", got, nt2.shown)
	}
	// Not a secure context, or no notifier: denied, without asking.
	for _, c := range []struct {
		u  string
		nt Notifier
	}{{"http://e.com/", &testNotifier{}}, {"https://e.com/", nil}} {
		p := &testPerms{states: map[string]string{}, answer: true}
		z3 := notePage(t, p, c.nt, c.u)
		eval(t, z3, `Notification.requestPermission().then(function (s) { log.push(s); });`)
		waitFor(t, z3, "log.length > 0")
		if got := eval(t, z3, "log.join()"); got != "denied" || len(p.asked) != 0 {
			t.Errorf("%s: %s, asked %v", c.u, got, p.asked)
		}
	}
}
