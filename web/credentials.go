package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/fprint"
	"github.com/undefinedopcode/zeropoint/web/internal/secrets"
)

//go:embed zscript_credentials.js
var scriptCredentials string

// SavedPassword is a password kept for a site (the Credential Management
// API's PasswordCredential): ID is the account's name, as the site has
// it; Name and IconURL what's shown of it.
type SavedPassword struct {
	ID, Password, Name, IconURL string
}

// Passkey is a WebAuthn credential kept here (a platform authenticator's
// discoverable credential): its ID, the relying party it's for, the
// account it signs in to, and its private key (PKCS #8, P-256).
type Passkey struct {
	ID          []byte
	RPID        string
	UserID      []byte
	UserName    string
	DisplayName string
	Key         []byte
	Created     time.Time
}

// CredentialStore keeps pages' saved passwords (by origin) and passkeys
// (by relying party). SystemCredentials is the desktop keyring's.
type CredentialStore interface {
	Passwords(origin string) ([]SavedPassword, error)
	// SavePassword keeps p, in place of one with its ID.
	SavePassword(origin string, p SavedPassword) error
	Passkeys(rpID string) ([]Passkey, error)
	// SavePasskey keeps p, in place of one with its ID.
	SavePasskey(p Passkey) error
	DeletePasskey(rpID string, id []byte) error
}

// CredentialPrompt asks the person before a page's credential is kept
// or used. Each method answers once, on any goroutine; the passkeys it's
// shown have no keys.
type CredentialPrompt interface {
	// KeepPassword asks whether to keep a password the page gave.
	KeepPassword(origin string, p SavedPassword, answer func(ok bool))
	// PickPassword asks which password (if any: -1) to give the page.
	PickPassword(origin string, choices []SavedPassword, answer func(i int))
	// NewPasskey asks whether to make a passkey for the page's relying
	// party and account; PickPasskey which passkey (if any: -1) to sign
	// in with (there may be none to pick). verify says the page wants
	// the person verified (their fingerprint, say); verified says they
	// were.
	NewPasskey(origin string, p Passkey, verify bool, answer func(ok, verified bool))
	PickPasskey(origin, rpID string, choices []Passkey, verify bool, answer func(i int, verified bool))
	// Verifies says whether it can verify the person.
	Verifies() bool
}

// Fingerprint checks the person's fingerprint (SystemFingerprint's is
// fprintd's reader).
type Fingerprint interface {
	// Verify waits for a finger on the reader: matched says it's one of
	// the person's. status hears how it's going ("verify-retry-scan"…).
	Verify(ctx context.Context, status func(string)) (matched bool, err error)
}

// SystemFingerprint is the system's fingerprint reader (fprintd's, with
// a finger enrolled), or nil.
func SystemFingerprint() Fingerprint {
	r, err := fprint.Open()
	if err != nil {
		return nil
	}
	r.Close()
	return sysFingerprint{}
}

type sysFingerprint struct{}

func (sysFingerprint) Verify(ctx context.Context, status func(string)) (bool, error) {
	r, err := fprint.Open()
	if err != nil {
		return false, err
	}
	defer r.Close()
	return r.Verify(ctx, 3, status)
}

// SystemCredentials keeps credentials in the desktop's keyring (the
// Secret Service), or is nil when there's none.
func SystemCredentials() CredentialStore {
	if !secrets.Available() {
		return nil
	}
	return &keyringStore{}
}

// keyringStore keeps credentials as keyring items: a password's secret
// is its password, a passkey's its account and key (JSON); what finds
// them (the site, the account) is in their attributes.
type keyringStore struct {
	mu sync.Mutex
	k  *secrets.Keyring
}

const (
	passwordSchema = "dev.zeropoint.Password"
	passkeySchema  = "dev.zeropoint.Passkey"
)

// with runs f with the keyring (opened once; again after an error).
func (s *keyringStore) with(f func(k *secrets.Keyring) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.k == nil {
		k, err := secrets.Open()
		if err != nil {
			return err
		}
		s.k = k
	}
	err := f(s.k)
	if err != nil && !errors.Is(err, secrets.ErrDismissed) {
		s.k.Close()
		s.k = nil
	}
	return err
}

type keptPassword struct {
	Password string `json:"password"`
	Name     string `json:"name,omitempty"`
	Icon     string `json:"icon,omitempty"`
}

func (s *keyringStore) Passwords(origin string) (out []SavedPassword, err error) {
	err = s.with(func(k *secrets.Keyring) error {
		items, err := k.Search(map[string]string{"xdg:schema": passwordSchema, "origin": origin})
		for _, it := range items {
			var p keptPassword
			if json.Unmarshal(it.Secret, &p) == nil {
				out = append(out, SavedPassword{ID: it.Attributes["id"], Password: p.Password, Name: p.Name, IconURL: p.Icon})
			}
		}
		return err
	})
	return out, err
}

func (s *keyringStore) SavePassword(origin string, p SavedPassword) error {
	b, _ := json.Marshal(keptPassword{Password: p.Password, Name: p.Name, Icon: p.IconURL})
	host := origin
	if u, err := url.Parse(origin); err == nil && u.Host != "" {
		host = u.Host
	}
	return s.with(func(k *secrets.Keyring) error {
		return k.Store(secrets.Item{Label: "Password for " + p.ID + " on " + host,
			Attributes: map[string]string{"xdg:schema": passwordSchema, "origin": origin, "id": p.ID}, Secret: b})
	})
}

// AllPasswords and DeletePassword make it a PasswordKeeper.
func (s *keyringStore) AllPasswords() (out []KeptLogin, err error) {
	err = s.with(func(k *secrets.Keyring) error {
		items, err := k.Search(map[string]string{"xdg:schema": passwordSchema})
		for _, it := range items {
			out = append(out, KeptLogin{Origin: it.Attributes["origin"], ID: it.Attributes["id"]})
		}
		return err
	})
	return out, err
}

func (s *keyringStore) DeletePassword(origin, id string) error {
	return s.with(func(k *secrets.Keyring) error {
		return k.Delete(map[string]string{"xdg:schema": passwordSchema, "origin": origin, "id": id})
	})
}

type keptPasskey struct {
	UserID      string    `json:"userID"`
	UserName    string    `json:"userName"`
	DisplayName string    `json:"displayName,omitempty"`
	Key         string    `json:"key"`
	Created     time.Time `json:"created"`
}

func (s *keyringStore) Passkeys(rpID string) (out []Passkey, err error) {
	err = s.with(func(k *secrets.Keyring) error {
		items, err := k.Search(map[string]string{"xdg:schema": passkeySchema, "rp": rpID})
		for _, it := range items {
			var p keptPasskey
			if json.Unmarshal(it.Secret, &p) != nil {
				continue
			}
			id, err1 := b64u.DecodeString(it.Attributes["credential"])
			uid, err2 := b64u.DecodeString(p.UserID)
			key, err3 := b64u.DecodeString(p.Key)
			if err1 == nil && err2 == nil && err3 == nil {
				out = append(out, Passkey{ID: id, RPID: rpID, UserID: uid, UserName: p.UserName, DisplayName: p.DisplayName, Key: key, Created: p.Created})
			}
		}
		return err
	})
	return out, err
}

func (s *keyringStore) SavePasskey(p Passkey) error {
	b, _ := json.Marshal(keptPasskey{UserID: b64u.EncodeToString(p.UserID), UserName: p.UserName, DisplayName: p.DisplayName,
		Key: b64u.EncodeToString(p.Key), Created: p.Created})
	return s.with(func(k *secrets.Keyring) error {
		return k.Store(secrets.Item{Label: "Passkey for " + p.UserName + " on " + p.RPID,
			Attributes: map[string]string{"xdg:schema": passkeySchema, "rp": p.RPID, "credential": b64u.EncodeToString(p.ID)}, Secret: b})
	})
}

func (s *keyringStore) DeletePasskey(rpID string, id []byte) error {
	return s.with(func(k *secrets.Keyring) error {
		return k.Delete(map[string]string{"xdg:schema": passkeySchema, "rp": rpID, "credential": b64u.EncodeToString(id)})
	})
}

// credOn says whether the page may use credentials: the app keeps them
// and asks about them, and the page's in a secure context.
func (e *scriptEnv) credOn() bool {
	return e.z.credStore != nil && e.z.credPrompt != nil
}

// credPassword keeps or gives passwords: op "store" keeps arg (a
// SavedPassword, JSON) once the person says so; "get" gives one the
// person picks (none for mediation "silent", or none kept). What's
// done is told by credFire(id, ok, data).
func (e *scriptEnv) credPassword(id float64, op, arg, mediation string) {
	origin := e.captureOrigin()
	store, prompt := e.z.credStore, e.z.credPrompt
	if !e.sameOriginAncestors() {
		e.credLater(id, false, credErr("NotAllowedError", "Passwords are only for documents same-origin with their ancestors."))
		return
	}
	switch op {
	case "store":
		var p SavedPassword
		if json.Unmarshal([]byte(arg), &p) != nil || p.ID == "" {
			e.credLater(id, false, "SyntaxError: the credential is not valid")
			return
		}
		prompt.KeepPassword(origin, p, func(ok bool) {
			if !ok {
				e.credLater(id, true, "")
				return
			}
			go func() {
				err := store.SavePassword(origin, p)
				if err != nil {
					e.credLater(id, false, "NotAllowedError: the password could not be kept")
					return
				}
				e.credLater(id, true, "")
			}()
		})
	case "get":
		if mediation == "silent" {
			e.credLater(id, true, "null")
			return
		}
		go func() {
			ps, err := store.Passwords(origin)
			ps = slices.DeleteFunc(ps, func(p SavedPassword) bool { return p.ID == "" }) // (a login form's, with no name)
			if err != nil || len(ps) == 0 {
				e.credLater(id, true, "null")
				return
			}
			shown := make([]SavedPassword, len(ps))
			for i, p := range ps {
				shown[i] = SavedPassword{ID: p.ID, Name: p.Name, IconURL: p.IconURL}
			}
			prompt.PickPassword(origin, shown, func(i int) {
				if i < 0 || i >= len(ps) {
					e.credLater(id, true, "null")
					return
				}
				b, _ := json.Marshal(ps[i])
				e.credLater(id, true, string(b))
			})
		}()
	}
}

// credLater tells the scripts, on the page's goroutine, what's become
// of request id.
func (e *scriptEnv) credLater(id float64, ok bool, data string) {
	e.post(func() {
		if e.credAborted[id] {
			delete(e.credAborted, id)
			return
		}
		e.credFire(id, ok, data)
	})
}

// credAbort: the page no longer wants request id's answer (its signal
// aborted, or it timed out).
func (e *scriptEnv) credAbort(id float64) {
	if e.credAborted == nil {
		e.credAborted = map[float64]bool{}
	}
	e.credAborted[id] = true
}

// credErr is an error's name and message, as the scripts throw them.
func credErr(name, msg string) string { return name + ": " + msg }
