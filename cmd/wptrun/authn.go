package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"sync"

	"github.com/undefinedopcode/zeropoint/web"
)

// testAuthn is WebDriver's virtual authenticator, as testdriver makes
// it (add_virtual_authenticator…): while there's one, it agrees to what
// pages ask (making passkeys, signing in with the first that fits,
// keeping and giving passwords), verifying the person as it's set to;
// without one, it never answers (as a browser waits for a touch). Its
// credentials are kept in memory.
type testAuthn struct {
	mu        sync.Mutex
	present   bool
	hasUV     bool
	verified  bool
	passkeys  []web.Passkey
	passwords map[string][]web.SavedPassword
}

var b64u = base64.RawURLEncoding

// webdriverCredential is a WebDriver Credential.
type webdriverCredential struct {
	CredentialID         string `json:"credentialId"`
	IsResidentCredential bool   `json:"isResidentCredential"`
	RPID                 string `json:"rpId"`
	PrivateKey           string `json:"privateKey"`
	UserHandle           string `json:"userHandle,omitempty"`
	UserName             string `json:"userName,omitempty"`
	UserDisplayName      string `json:"userDisplayName,omitempty"`
	SignCount            int    `json:"signCount"`
}

// do does testdriver's op (its argument JSON), answering JSON.
func (a *testAuthn) do(op, arg string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch op {
	case "add":
		var c struct {
			HasUserVerification bool `json:"hasUserVerification"`
			IsUserVerified      bool `json:"isUserVerified"`
		}
		json.Unmarshal([]byte(arg), &c)
		a.present, a.hasUV, a.verified = true, c.HasUserVerification, c.IsUserVerified
		a.passkeys = nil
		return `"zp-authenticator"`, true
	case "remove":
		a.present, a.passkeys = false, nil
	case "uv":
		var c struct {
			IsUserVerified bool `json:"isUserVerified"`
		}
		json.Unmarshal([]byte(arg), &c)
		a.verified = c.IsUserVerified
	case "addcred":
		var c webdriverCredential
		if json.Unmarshal([]byte(arg), &c) != nil {
			return "null", false
		}
		id, err1 := b64u.DecodeString(c.CredentialID)
		key, err2 := b64u.DecodeString(c.PrivateKey)
		uid, err3 := b64u.DecodeString(c.UserHandle)
		if err1 != nil || err2 != nil || err3 != nil || !a.present {
			return "null", false
		}
		a.passkeys = append(a.passkeys, web.Passkey{ID: id, RPID: c.RPID, UserID: uid, Key: key, UserName: c.UserName, DisplayName: c.UserDisplayName})
	case "getcreds":
		out := []webdriverCredential{}
		for _, p := range a.passkeys {
			out = append(out, webdriverCredential{CredentialID: b64u.EncodeToString(p.ID), IsResidentCredential: true, RPID: p.RPID,
				PrivateKey: b64u.EncodeToString(p.Key), UserHandle: b64u.EncodeToString(p.UserID),
				UserName: p.UserName, UserDisplayName: p.DisplayName})
		}
		b, _ := json.Marshal(out)
		return string(b), true
	case "removecred":
		var cid string
		json.Unmarshal([]byte(arg), &cid)
		id, _ := b64u.DecodeString(cid)
		a.drop("", id)
	case "removeall":
		a.passkeys = nil
	default:
		return "null", false
	}
	return "null", true
}

// drop forgets the passkey id (for rpID, if it's given).
func (a *testAuthn) drop(rpID string, id []byte) {
	out := a.passkeys[:0]
	for _, p := range a.passkeys {
		if !bytes.Equal(p.ID, id) || rpID != "" && p.RPID != rpID {
			out = append(out, p)
		}
	}
	a.passkeys = out
}

func (a *testAuthn) Passwords(origin string) ([]web.SavedPassword, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]web.SavedPassword(nil), a.passwords[origin]...), nil
}

func (a *testAuthn) SavePassword(origin string, p web.SavedPassword) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.passwords == nil {
		a.passwords = map[string][]web.SavedPassword{}
	}
	a.passwords[origin] = append(a.passwords[origin], p)
	return nil
}

func (a *testAuthn) Passkeys(rpID string) (out []web.Passkey, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.passkeys {
		if p.RPID == rpID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (a *testAuthn) SavePasskey(p web.Passkey) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.passkeys {
		if bytes.Equal(a.passkeys[i].ID, p.ID) {
			a.passkeys[i] = p
			return nil
		}
	}
	a.passkeys = append(a.passkeys, p)
	return nil
}

func (a *testAuthn) DeletePasskey(rpID string, id []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.drop(rpID, id)
	return nil
}

// (passwords are kept and given without an authenticator)
func (a *testAuthn) KeepPassword(origin string, p web.SavedPassword, answer func(bool)) { answer(true) }

func (a *testAuthn) PickPassword(origin string, choices []web.SavedPassword, answer func(int)) {
	answer(0)
}

// (the prompt)

func (a *testAuthn) state() (present, uv bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.present, a.hasUV && a.verified
}

func (a *testAuthn) Verifies() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.present && a.hasUV
}

func (a *testAuthn) NewPasskey(origin string, p web.Passkey, verify bool, answer func(ok, verified bool)) {
	if present, uv := a.state(); present {
		answer(true, uv)
	}
}

func (a *testAuthn) PickPasskey(origin, rpID string, choices []web.Passkey, verify bool, answer func(int, bool)) {
	if present, uv := a.state(); present {
		if len(choices) == 0 {
			answer(-1, false)
		} else {
			answer(0, uv)
		}
	}
}
