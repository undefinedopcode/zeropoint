package web

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"testing"
)

// testCreds keep credentials in memory, and answer prompts as the test
// says (noting what's asked).
type testCreds struct {
	mu        sync.Mutex
	passwords map[string][]SavedPassword
	passkeys  []Passkey
	keep      bool // SavePassword's and NewPasskey's answer
	pick      int  // PickPassword's and PickPasskey's
	verified  bool
	asked     []string
}

func newTestCreds() *testCreds {
	return &testCreds{passwords: map[string][]SavedPassword{}, keep: true, verified: true}
}

func (c *testCreds) note(s string) {
	c.mu.Lock()
	c.asked = append(c.asked, s)
	c.mu.Unlock()
}

func (c *testCreds) Passwords(origin string) ([]SavedPassword, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]SavedPassword(nil), c.passwords[origin]...), nil
}

func (c *testCreds) SavePassword(origin string, p SavedPassword) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.passwords[origin]
	for i := range l {
		if l[i].ID == p.ID {
			l[i] = p
			return nil
		}
	}
	c.passwords[origin] = append(l, p)
	return nil
}

func (c *testCreds) Passkeys(rpID string) (out []Passkey, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.passkeys {
		if p.RPID == rpID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (c *testCreds) SavePasskey(p Passkey) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.passkeys {
		if bytes.Equal(c.passkeys[i].ID, p.ID) {
			c.passkeys[i] = p
			return nil
		}
	}
	c.passkeys = append(c.passkeys, p)
	return nil
}

func (c *testCreds) DeletePasskey(rpID string, id []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.passkeys[:0]
	for _, p := range c.passkeys {
		if p.RPID != rpID || !bytes.Equal(p.ID, id) {
			out = append(out, p)
		}
	}
	c.passkeys = out
	return nil
}

type credPromptOf struct{ c *testCreds }

func (p credPromptOf) KeepPassword(origin string, s SavedPassword, answer func(bool)) {
	p.c.note("save " + origin + " " + s.ID)
	answer(p.c.keep)
}

func (p credPromptOf) PickPassword(origin string, choices []SavedPassword, answer func(int)) {
	var ids []string
	for _, c := range choices {
		ids = append(ids, c.ID+"/"+c.Password)
	}
	p.c.note("pick " + origin + " " + strings.Join(ids, ","))
	answer(p.c.pick)
}

func (p credPromptOf) NewPasskey(origin string, k Passkey, verify bool, answer func(bool, bool)) {
	p.c.note("new " + origin + " " + k.RPID + " " + k.UserName + "/" + k.DisplayName + " " + map[bool]string{true: "verify"}[verify] + " " + string(k.UserID))
	answer(p.c.keep, p.c.verified)
}

func (p credPromptOf) PickPasskey(origin, rpID string, choices []Passkey, verify bool, answer func(int, bool)) {
	var names []string
	for _, c := range choices {
		if c.Key != nil {
			names = append(names, "KEY SHOWN")
		}
		names = append(names, c.UserName)
	}
	p.c.note("pickkey " + origin + " " + rpID + " " + strings.Join(names, ","))
	answer(p.c.pick, p.c.verified)
}

func (p credPromptOf) Verifies() bool { return true }

func credPage(t *testing.T, c *testCreds, u string) *Zero {
	t.Helper()
	return scripted(t, &site{pages: map[string]string{u: `<!doctype html><script>var out = {};
function b64(buf) { var s = ""; new Uint8Array(buf).forEach(function (b) { s += String.fromCharCode(b); }); return btoa(s); }
function settle(p, k) { p.then(function (v) { out[k] = v; }, function (e) { out[k] = e.name + ": " + e.message; }); }
</script><form id=f><input autocomplete=username value=ann><input type=password autocomplete=current-password value=pw1><input autocomplete=nickname value=Annie></form>`}}, u,
		func(o *ZeroOptions) {
			if c != nil {
				o.Credentials, o.CredentialPrompt = c, credPromptOf{c}
			}
		})
}

// Passwords: a page's kept once the person says so, given back once
// they pick it (none without asking for mediation "silent", or none
// kept); a form's fields make one.
func TestPasswordCredentials(t *testing.T) {
	c := newTestCreds()
	z := credPage(t, c, "https://e.com/")
	eval(t, z, `settle(navigator.credentials.get({password: true}), "none");`)
	waitFor(t, z, `"none" in out`)
	eval(t, z, `var f = new PasswordCredential(document.getElementById("f"));
out.form = [f.id, f.password, f.name, f.type, f instanceof Credential].join();
settle(navigator.credentials.store(f), "stored");`)
	waitFor(t, z, `"stored" in out && "none" in out`)
	eval(t, z, `settle(navigator.credentials.get({password: true}).then(function (p) { return [p.id, p.password, p.name, p instanceof PasswordCredential].join(); }), "got");
settle(navigator.credentials.get({password: true, mediation: "silent"}), "silent");`)
	waitFor(t, z, `"got" in out && "silent" in out`)
	if got := eval(t, z, `[out.none, out.form, out.stored, out.got, out.silent].join(" ")`); got != " ann,pw1,Annie,password,true  ann,pw1,Annie,true " {
		t.Errorf("got %q", got)
	}
	c.mu.Lock()
	asked := strings.Join(c.asked, ";")
	c.mu.Unlock()
	if asked != "save https://e.com ann;pick https://e.com ann/" {
		t.Errorf("asked %q", asked)
	}
	if got := eval(t, z, `var o = [];
try { new PasswordCredential({id: "x"}); } catch (e) { o.push(e.name); }
try { new PasswordCredential({id: "x", password: "y", iconURL: "http://e.com/i.png"}); } catch (e) { o.push(e.name); }
var fc = new FederatedCredential({id: "u", provider: "https://idp.example/path"});
o.push(fc.provider, fc.type, typeof navigator.credentials.preventSilentAccess);
o.join();`); got != "TypeError,SecurityError,https://idp.example,federated,function" {
		t.Errorf("constructors: %s", got)
	}
}

// A passkey's made for the page's relying party (the person asked, and
// verified), its attestation's authenticator data and COSE key right;
// it signs in (the signature the key's, over the authenticator data and
// the client data); a relying party not the page's, or a public suffix,
// is a SecurityError; one already registered is an InvalidStateError;
// verification required and not had, or declining, NotAllowedError; an
// aborted request rejects with its reason.
func TestWebAuthn(t *testing.T) {
	c := newTestCreds()
	z := credPage(t, c, "https://login.e.com/")
	eval(t, z, `var opts = {publicKey: {rp: {id: "e.com", name: "E"}, user: {id: new TextEncoder().encode("user-1"), name: "ann@e.com", displayName: "Ann"},
  challenge: new Uint8Array([1, 2, 3, 4, 5, 6, 7, 8]), pubKeyCredParams: [{type: "public-key", alg: -257}, {type: "public-key", alg: -7}],
  authenticatorSelection: {userVerification: "required", residentKey: "required"}, extensions: {credProps: true}}};
settle(navigator.credentials.create(opts).then(function (cr) {
  var r = cr.response;
  window.cred = cr;
  return JSON.stringify({id: cr.id, raw: b64(cr.rawId), type: cr.type, att: cr.authenticatorAttachment, client: new TextDecoder().decode(r.clientDataJSON),
    attObj: b64(r.attestationObject), authData: b64(r.getAuthenticatorData()), spki: b64(r.getPublicKey()), alg: r.getPublicKeyAlgorithm(),
    transports: r.getTransports().join(), ext: JSON.stringify(cr.getClientExtensionResults()), json: Object.keys(cr.toJSON()).join(),
    isAtt: r instanceof AuthenticatorAttestationResponse});
}), "made");`)
	waitFor(t, z, `"made" in out`)
	var made struct {
		ID, Raw, Type, Att, Client, AttObj, AuthData, Spki, Transports, Ext, JSON string
		Alg                                                                       int
		IsAtt                                                                     bool
	}
	if err := json.Unmarshal([]byte(eval(t, z, `out.made`)), &made); err != nil {
		t.Fatalf("made: %v: %s", err, eval(t, z, `out.made`))
	}
	if made.Type != "public-key" || made.Att != "platform" || made.Alg != -7 || made.Transports != "internal" || made.Ext != `{"credProps":{"rk":true}}` || !made.IsAtt ||
		made.Client != `{"type":"webauthn.create","challenge":"AQIDBAUGBwg","origin":"https://login.e.com","crossOrigin":false}` ||
		made.JSON != "id,rawId,response,authenticatorAttachment,clientExtensionResults,type" {
		t.Errorf("made %+v", made)
	}
	authData := unb64(t, made.AuthData)
	rpHash := sha256.Sum256([]byte("e.com"))
	if len(authData) < 55 || !bytes.Equal(authData[:32], rpHash[:]) || authData[32] != 0x45 {
		t.Fatalf("authData %x", authData)
	}
	idLen := int(authData[53])<<8 | int(authData[54])
	credID := authData[55 : 55+idLen]
	if b64u.EncodeToString(credID) != made.ID || !bytes.Equal(unb64(t, made.Raw), credID) {
		t.Errorf("credential id %x, page's %s", credID, made.ID)
	}
	cose := authData[55+idLen:]
	pubAny, err := x509.ParsePKIXPublicKey(unb64(t, made.Spki))
	if err != nil {
		t.Fatal(err)
	}
	pub := pubAny.(*ecdsa.PublicKey)
	var x, y [32]byte
	pub.X.FillBytes(x[:])
	pub.Y.FillBytes(y[:])
	wantCOSE := append(append(append([]byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}, x[:]...), 0x22, 0x58, 0x20), y[:]...)
	if !bytes.Equal(cose, wantCOSE) {
		t.Errorf("COSE key %x", cose)
	}
	if att := unb64(t, made.AttObj); !bytes.HasPrefix(att, []byte("\xa3cfmtdnonegattStmt\xa0hauthData\x58")) || !bytes.HasSuffix(att, authData) {
		t.Errorf("attestation object %x", att)
	}

	// (signing in)
	eval(t, z, `settle(navigator.credentials.get({publicKey: {challenge: new Uint8Array([9, 9]), rpId: "e.com", allowCredentials: [{type: "public-key", id: cred.rawId}]}}).then(function (cr) {
  var r = cr.response;
  return JSON.stringify({id: cr.id, client: new TextDecoder().decode(r.clientDataJSON), authData: b64(r.authenticatorData), sig: b64(r.signature),
    user: new TextDecoder().decode(r.userHandle), isAssert: r instanceof AuthenticatorAssertionResponse});
}), "signed");`)
	waitFor(t, z, `"signed" in out`)
	var signed struct {
		ID, Client, AuthData, Sig, User string
		IsAssert                        bool
	}
	if err := json.Unmarshal([]byte(eval(t, z, `out.signed`)), &signed); err != nil {
		t.Fatalf("signed: %v: %s", err, eval(t, z, `out.signed`))
	}
	ad := unb64(t, signed.AuthData)
	h := sha256.Sum256([]byte(signed.Client))
	digest := sha256.Sum256(append(append([]byte(nil), ad...), h[:]...))
	if signed.ID != made.ID || signed.User != "user-1" || !signed.IsAssert || len(ad) != 37 || ad[32] != 0x05 || !bytes.Equal(ad[:32], rpHash[:]) ||
		signed.Client != `{"type":"webauthn.get","challenge":"CQk","origin":"https://login.e.com","crossOrigin":false}` ||
		!ecdsa.VerifyASN1(pub, digest[:], unb64(t, signed.Sig)) {
		t.Errorf("signed %+v", signed)
	}

	// (refusals)
	eval(t, z, `function tryCreate(k, f) { var o = JSON.parse(JSON.stringify({})); var p = Object.assign({}, opts.publicKey); f(p); settle(navigator.credentials.create({publicKey: p, signal: p.signal}), k); }
tryCreate("other", function (p) { p.rp = {id: "other.com", name: "O"}; });
tryCreate("suffix", function (p) { p.rp = {id: "com", name: "O"}; });
tryCreate("again", function (p) { p.excludeCredentials = [{type: "public-key", id: cred.rawId}]; });
tryCreate("alg", function (p) { p.pubKeyCredParams = [{type: "public-key", alg: -257}]; });
tryCreate("uid", function (p) { p.user = {id: new Uint8Array(65), name: "x", displayName: "x"}; });
var ac = new AbortController(); ac.abort(new Error("gone"));
settle(navigator.credentials.get({publicKey: {challenge: new Uint8Array(1)}, signal: ac.signal}), "aborted");`)
	waitFor(t, z, `["other", "suffix", "again", "alg", "uid", "aborted"].every(function (k) { return k in out; })`)
	if got := eval(t, z, `[out.other, out.suffix, out.again, out.alg, out.uid, out.aborted].map(function (s) { return String(s).split(":")[0]; }).join()`); got != "SecurityError,SecurityError,InvalidStateError,NotSupportedError,TypeError,Error" {
		t.Errorf("refused: %s", got)
	}
	c.mu.Lock()
	c.verified, c.pick = false, -1
	c.mu.Unlock()
	eval(t, z, `settle(navigator.credentials.create(opts), "unverified");
settle(navigator.credentials.get({publicKey: {challenge: new Uint8Array(1), rpId: "e.com"}}), "declined");`)
	waitFor(t, z, `"unverified" in out && "declined" in out`)
	if got := eval(t, z, `out.unverified.split(":")[0] + " " + out.declined.split(":")[0]`); got != "NotAllowedError NotAllowedError" {
		t.Errorf("unverified, declined: %s", got)
	}
	eval(t, z, `settle(PublicKeyCredential.signalUnknownCredential({rpId: "e.com", credentialId: cred.id}), "forgot");
settle(PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable(), "uvpaa");`)
	waitFor(t, z, `"forgot" in out && "uvpaa" in out`)
	c.mu.Lock()
	n := len(c.passkeys)
	asked := strings.Join(sorted(c.asked), ";")
	c.mu.Unlock()
	if n != 0 || eval(t, z, `String(out.uvpaa)`) != "true" {
		t.Errorf("after signalUnknownCredential: %d passkeys; uvpaa %s", n, eval(t, z, `String(out.uvpaa)`))
	}
	if asked != "new https://login.e.com e.com ann@e.com/Ann verify user-1;new https://login.e.com e.com ann@e.com/Ann verify user-1;pickkey https://login.e.com e.com ann@e.com;pickkey https://login.e.com e.com ann@e.com" {
		t.Errorf("asked %q", asked)
	}

	// (not offered: an insecure page, or nothing keeping credentials)
	z1 := credPage(t, c, "http://e.com/")
	z2 := credPage(t, nil, "https://e.com/")
	if got := eval(t, z1, `typeof navigator.credentials + typeof PublicKeyCredential`) + eval(t, z2, `typeof navigator.credentials + typeof PasswordCredential`); got != "undefinedundefinedundefinedundefined" {
		t.Errorf("offered: %s", got)
	}
}

func sorted(s []string) []string {
	s = append([]string(nil), s...)
	sort.Strings(s)
	return s
}

func unb64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return b
}
