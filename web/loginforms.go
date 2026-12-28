package web

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// Ordinary login forms (a name and a password, no credential API): what
// was typed in one is offered to be kept once it seems to have worked,
// and what's kept is offered under its fields when the user presses
// them. Nothing's filled in before the user picks it: a page's scripts
// (its own, or one put in it) would have the password by just loading.

// LoginPrompt is a CredentialPrompt that has pages' ordinary login forms'
// passwords kept too (on pages with a thread, ZeroOptions.Thread).
type LoginPrompt interface {
	CredentialPrompt
	// KeepLogin asks whether to keep p, typed in a login form of
	// origin's; changed: in place of the password kept for its ID. It
	// answers once, on any goroutine. p.ID may be "" (a form with only a
	// password).
	KeepLogin(origin string, p SavedPassword, changed bool, answer func(ok bool))
	// NoLogins says never to ask for origin.
	NoLogins(origin string) bool
}

// KeptLogin is a password kept, without the password.
type KeptLogin struct{ Origin, ID string }

// PasswordKeeper is a CredentialStore whose passwords can be looked
// through and taken out (SystemCredentials' is one).
type PasswordKeeper interface {
	CredentialStore
	AllPasswords() ([]KeptLogin, error)
	DeletePassword(origin, id string) error
}

// loginState is a page's login forms' (a Zero's).
type loginState struct {
	// open is the field with the accounts kept under it, which it had
	// (used: its popover stays, closed, to fade).
	open, used *dom.Node
	origin     string
	kept       []SavedPassword // (without their passwords)
	asked      int             // the last look in the keyring
	want       *dom.Node       // the field it was for

	typed *dom.Node // the password field the user last typed in
	tried *loginTry
	// name is what was typed in the last step of a login that asks for
	// the name first, on its own.
	name, nameAt string
}

// loginTry is a login the page was given, till it's seen how it went.
type loginTry struct {
	origin string
	SavedPassword
	doc    *zeroDoc
	field  *dom.Node // the password's
	until  time.Time
	gone   int  // looks at the page without the field
	change bool // it's a new password
	sent   bool // by a submission, not just a button pressed
}

const (
	loginLook = 400 * time.Millisecond // between looks at how a login went
	loginWait = 90 * time.Second       // how long one's followed
)

// loginPrompt is what's asked about login forms, or nil: none are kept.
func (z *Zero) loginPrompt() LoginPrompt {
	if z.credStore == nil || z.top().th == nil {
		return nil
	}
	p, _ := z.credPrompt.(LoginPrompt)
	return p
}

// loginOrigin is the page's origin if its logins may be kept ("" if not:
// one that's not of a site, or in another site's page).
func (z *Zero) loginOrigin() string {
	u := z.pageURL()
	if u == nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" || z.sandboxed("allow-same-origin") {
		return ""
	}
	o := pageOrigin(z)
	for f := z; f.host != nil && f.host.parent != nil; f = f.host.parent {
		if pageOrigin(f.host.parent) != o {
			return ""
		}
	}
	return o
}

// hints says whether n's autocomplete attribute has hint.
func hints(n *dom.Node, hint string) bool {
	for _, w := range strings.Fields(strings.ToLower(n.Attr("autocomplete"))) {
		if w == hint {
			return true
		}
	}
	return false
}

// loginForm is a login form's fields: user may be nil.
type loginForm struct{ user, pass *zfield }

// loginFields finds a login form's fields among those of form (nil: in no
// form): the password's, and the name's before it. filled: as they're
// sent (a form to change or choose a password has the new one, change);
// else as they're to be filled (such a form isn't one).
func (z *Zero) loginFields(form *dom.Node, filled bool) (l loginForm, change bool) {
	fm := z.form
	if fm == nil {
		return l, false
	}
	var pass []*zfield
	var name, near *zfield
	for _, f := range fm.fields {
		if f.form != form || f.disabled || f.date != "" {
			continue
		}
		switch {
		case f.kind == fieldPassword || f.kind == fieldText && f.n == z.logins.typed: // (shown as typed)
			if hints(f.n, "one-time-code") || hints(f.n, "cc-csc") || !rendered(f.n) || filled && fm.value(f).text == "" {
				continue
			}
			pass = append(pass, f)
		case f.kind == fieldText || f.kind == fieldHidden && hints(f.n, "username"):
			if filled && z.fieldText(f) == "" {
				continue
			}
			switch t := inputType(f.n); {
			case hints(f.n, "username"):
				name = f
			case len(pass) == 0 && (t == "text" || t == "email" || t == "tel") && rendered(f.n):
				near = f
			}
		}
	}
	if l.user = name; name == nil {
		l.user = near
	}
	switch {
	case len(pass) == 0:
		return loginForm{user: l.user}, false
	case len(pass) == 1:
		l.pass, change = pass[0], hints(pass[0].n, "new-password")
	default:
		change = true
		l.pass = pass[1] // (the old one, the new one, the new one again; or the new one twice)
		for _, f := range pass {
			if hints(f.n, "new-password") {
				l.pass = f
				break
			}
		}
	}
	if change && !filled {
		return loginForm{}, true
	}
	return l, change
}

func (z *Zero) fieldText(f *zfield) string {
	if f.kind == fieldHidden {
		return f.n.Attr("value")
	}
	return z.form.value(f).text
}

// ------------------------------------------------------------ keeping --

// loginSent notes what form (nil: the fields in none) has, as it's being
// sent, for loginWent to say how that went.
func (z *Zero) loginSent(form *dom.Node, submit bool) {
	p := z.loginPrompt()
	if p == nil || z.cur == nil || z.form == nil {
		return
	}
	origin := z.loginOrigin()
	if origin == "" {
		return
	}
	l, change := z.loginFields(form, true)
	name := ""
	if l.user != nil {
		name = strings.TrimSpace(z.fieldText(l.user))
	}
	if l.pass == nil {
		if l.user != nil && (hints(l.user.n, "username") || inputType(l.user.n) == "email") {
			z.logins.name, z.logins.nameAt = name, origin
		}
		return
	}
	if name == "" && z.logins.nameAt == origin {
		name = z.logins.name
	}
	if t := z.logins.tried; t != nil && t.field == l.pass.n && t.doc == z.cur { // (again, or its other event)
		t.sent = t.sent || submit
		t.ID, t.Password, t.until = name, z.form.value(l.pass).text, time.Now().Add(loginWait)
		return
	}
	if p.NoLogins(origin) {
		return
	}
	t := &loginTry{origin: origin, SavedPassword: SavedPassword{ID: name, Password: z.form.value(l.pass).text},
		doc: z.cur, field: l.pass.n, until: time.Now().Add(loginWait), change: change, sent: submit}
	z.logins.tried = t
	z.loginLook(t)
}

// inLink says whether n is in a link.
func inLink(n *dom.Node) bool {
	for ; n != nil && n.Type == dom.ElementNode; n = dom.FlatParentElement(n) {
		if n.Is(atom.A) && n.HasAttr("href") {
			return true
		}
	}
	return false
}

// loginPressed is the user pressing n (a click, or Enter in it): a button
// may send what's typed in fields without a submit event.
func (z *Zero) loginPressed(n *dom.Node, enter bool) {
	if t := z.logins.tried; t != nil && !t.sent && !enter && inLink(n) {
		z.logins.tried = nil // (gone by a link, not by logging in)
	}
	pw := z.logins.typed
	if pw == nil || !pw.Connected() || z.fieldAt(pw) == nil {
		return
	}
	if !enter {
		b := n
		for ; b != nil && b.Type == dom.ElementNode; b = dom.FlatParentElement(b) {
			if b.Is(atom.Button) || b.Is(atom.Input) && z.fieldAt(b) != nil && z.fieldAt(b).kind == fieldButton || b.Attr("role") == "button" {
				break
			}
		}
		if b == nil || b.Type != dom.ElementNode {
			return
		}
	}
	z.loginSent(z.fieldAt(pw).form, false)
}

// loginLook looks at how t went, now and then.
func (z *Zero) loginLook(t *loginTry) {
	z.waits.after(loginLook, func() {
		z.top().postQuiet(func() {
			if z.logins.tried != t {
				return
			}
			switch z.loginWent(t) {
			case loginOK:
				z.logins.tried = nil
				z.keepLogin(t)
			case loginNo:
				z.logins.tried = nil
			default:
				z.loginLook(t)
			}
		})
	})
}

const (
	loginYet = iota
	loginOK
	loginNo
)

// loginWent says how login t seems to have gone: well once the page, or
// the one that's come since, has no password field; not if it asks again.
func (z *Zero) loginWent(t *loginTry) int {
	if time.Now().After(t.until) {
		return loginNo
	}
	z.mu.Lock()
	loading := z.loading
	z.mu.Unlock()
	if z.cur == nil || loading || z.form == nil {
		t.gone = 0
		return loginYet
	}
	asks := false
	for _, f := range z.form.fields {
		if (f.kind == fieldPassword || f.n == t.field) && rendered(f.n) {
			asks = true
		}
	}
	switch {
	case !asks:
		if t.gone++; t.gone < 3 { // (between one view and the next, it may)
			return loginYet
		}
		return loginOK
	case z.cur != t.doc:
		return loginNo
	}
	t.gone = 0
	return loginYet
}

// keepLogin asks whether to keep t, if it isn't.
func (z *Zero) keepLogin(t *loginTry) {
	store, prompt := z.credStore, z.loginPrompt()
	if prompt == nil {
		return
	}
	go func() {
		kept, err := store.Passwords(t.origin)
		if err != nil {
			return
		}
		changed := false
		for _, k := range kept {
			if k.Password == t.Password && (k.ID == t.ID || t.ID == "") {
				return
			}
			changed = changed || k.ID == t.ID
		}
		p := t.SavedPassword
		if p.ID == "" && t.change && len(kept) == 1 { // (its password changed: whose needs no saying)
			p.ID, changed = kept[0].ID, true
		}
		for _, k := range kept {
			if k.ID == p.ID {
				p.Name, p.IconURL = k.Name, k.IconURL
			}
		}
		prompt.KeepLogin(t.origin, p, changed, func(ok bool) {
			if ok {
				go store.SavePassword(t.origin, p)
			}
		})
	}()
}

// ------------------------------------------------------------ filling --

// loginOffer shows the accounts kept for the page under field f, if it's
// one of a login form's.
func (z *Zero) loginOffer(f *zfield) {
	if f == nil || f.readOnly || f.disabled || f.kind != fieldText && f.kind != fieldPassword || z.loginPrompt() == nil {
		return
	}
	origin := z.loginOrigin()
	if origin == "" || z.logins.open == f.n {
		return
	}
	if l, _ := z.loginFields(f.form, false); f != l.pass && (f != l.user || l.pass == nil && !hints(f.n, "username")) {
		return
	}
	z.logins.asked++
	z.logins.want = f.n
	asked, store, d := z.logins.asked, z.credStore, z.cur
	go func() {
		kept, err := store.Passwords(origin)
		if err != nil || len(kept) == 0 {
			return
		}
		for i := range kept {
			kept[i].Password = ""
		}
		z.top().post(func() {
			if z.logins.asked != asked || z.cur != d || z.form == nil {
				return
			}
			z.logins.open, z.logins.used, z.logins.origin, z.logins.kept = f.n, f.n, origin, kept
			z.form.gen++
			z.restyled()
		})
	}()
}

// loginClose takes the accounts away.
func (z *Zero) loginClose() {
	z.logins.asked++
	z.logins.want = nil
	if z.logins.open != nil {
		z.logins.open = nil
		if z.form != nil {
			z.form.gen++
		}
		z.restyled()
	}
}

// loginMenu puts the accounts under e, f's control.
func (fm *zform) loginMenu(t *zp.Theme, f *zfield, e *zp.El) {
	z := fm.logins
	if z == nil || z.used != f.n {
		return
	}
	var rows []*zp.El
	for i, k := range z.kept {
		name := k.ID
		if name == "" {
			name = "Password only"
		}
		text := zp.Col(zp.Text(name).Fg(t.Text).Ellipsis()).Grow(1).MinW(zp.Px(0))
		if k.Name != "" {
			text.Kids(zp.Text(k.Name).Size(t.FontSize - 2).Fg(t.TextDim).Ellipsis())
		}
		rows = append(rows, zp.Row(text, zp.Text("••••••").Size(t.FontSize-2).Fg(t.TextDim)).ID(f.id+".login"+strconv.Itoa(i)).Focusable().
			Gap(16).Align(zp.Center).Padding(6, 10).Radius(6).Cursor(zp.CursorPointer).
			Hover(func(s *zp.Style) { s.Background = t.Hover }).FocusVisible(func(s *zp.Style) { s.Background = t.Hover }))
	}
	host := z.origin
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		host = u.Host
	}
	rows = append(rows, zp.Text("Saved for "+host).Size(t.FontSize-3).Fg(t.TextDim).Padding(4, 10).Ellipsis())
	e.Popover(z.open == f.n, zp.Menu(t, rows...).MinW(zp.Px(220)).MaxW(zp.Px(420)))
}

// loginPick fills f's form in with the i'th account shown.
func (z *Zero) loginPick(f *zfield, i int) {
	kept, origin, d := z.logins.kept, z.logins.origin, z.cur
	open := z.logins.open == f.n
	z.loginClose()
	if !open || i < 0 || i >= len(kept) || origin != z.loginOrigin() {
		return
	}
	id, store := kept[i].ID, z.credStore
	go func() {
		all, err := store.Passwords(origin)
		if err != nil {
			return
		}
		for _, k := range all {
			if k.ID != id {
				continue
			}
			z.top().post(func() {
				if z.cur != d || z.form == nil || z.loginOrigin() != origin {
					return
				}
				l, _ := z.loginFields(f.form, false)
				if l.pass == nil { // (a name only: the password's asked for next)
					l.user = f
				}
				if l.user != nil && k.ID != "" && !l.user.readOnly {
					z.fillField(l.user, k.ID)
				}
				if l.pass != nil && !l.pass.readOnly {
					z.fillField(l.pass, k.Password)
				}
				if z.form != nil {
					z.form.gen++
				}
				z.restyled()
			})
			return
		}
	}()
}

// fillField has f's value be s, as if the user had put it in.
func (z *Zero) fillField(f *zfield, s string) {
	e := z.scriptsOn()
	if e == nil || e.editField == nil || f.kind == fieldHidden {
		if f.kind != fieldHidden {
			setFieldValue(z.form, f, s)
			z.valueMoved(f.n)
		}
		return
	}
	if e.fieldValue(f.n) == s {
		return
	}
	n := u16len(s)
	e.editField(f.n, s, n, n)
	delete(e.edited, f.n)
	e.uiEvent(f.n, "InputEvent", "input", true, false, map[string]any{"inputType": "insertReplacementText", "data": s})
	e.uiEvent(f.n, "Event", "change", true, false, nil)
}

// loginControl handles an event of the accounts' under f; it reports
// whether it was one.
func (z *Zero) loginControl(f *zfield, sub string, e zp.Event) bool {
	if i, ok := strings.CutPrefix(sub, ".login"); ok {
		if _, click := e.(zp.Click); click {
			n, _ := strconv.Atoi(i)
			z.userActivated()
			z.loginPick(f, n)
		}
		return true
	}
	if z.logins.open != nil {
		switch e.(type) {
		case zp.Dismiss:
			z.loginClose()
			return true
		case zp.TextChanged:
			z.loginClose()
		}
	}
	if _, ok := e.(zp.TextChanged); ok && f.kind == fieldPassword {
		z.logins.typed = f.n
	}
	return false
}
