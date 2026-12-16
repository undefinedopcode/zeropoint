package web

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"net"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// The WebAuthn client and a platform authenticator: passkeys are made
// and kept (CredentialStore) here, each a P-256 key (ES256), with "none"
// attestation, discoverable, their sign counts 0 (as synced passkeys'
// are), once the person says so (CredentialPrompt, which verifies them
// if it can).

// webauthnCreate is a page's PublicKeyCredentialCreationOptions, as its
// script has read them (binary as base64url).
type webauthnCreate struct {
	RPID        string   `json:"rpId"`
	HasRPID     bool     `json:"hasRpId"`
	RPName      string   `json:"rpName"`
	UserID      string   `json:"userId"`
	UserName    string   `json:"userName"`
	DisplayName string   `json:"displayName"`
	Challenge   string   `json:"challenge"`
	Algs        []int    `json:"algs"`
	Exclude     []string `json:"exclude"`
	UV          string   `json:"uv"`
	CredProps   bool     `json:"credProps"`
}

// webauthnGet is a page's PublicKeyCredentialRequestOptions.
type webauthnGet struct {
	RPID      string   `json:"rpId"`
	HasRPID   bool     `json:"hasRpId"`
	Challenge string   `json:"challenge"`
	Allow     []string `json:"allow"`
	UV        string   `json:"uv"`
}

// coseES256 is ES256's COSE algorithm number.
const coseES256 = -7

// webauthnRP is the relying party a page may use: rpID (a domain the
// page's host is, or is in, and not a public suffix), or by default its
// host; code is the error ("SecurityError: …") if it may not.
func (e *scriptEnv) webauthnRP(rpID string, given bool) (string, string) {
	u := e.z.pageURL()
	if u == nil || (u.Scheme != "https" && !(u.Scheme == "http" && isLocalhost(u.Hostname()))) {
		return "", credErr("NotAllowedError", "WebAuthn is not supported on sites without a secure origin.")
	}
	host := strings.ToLower(u.Hostname())
	if !given {
		return host, ""
	}
	rp := strings.ToLower(rpID)
	if rp == host {
		return rp, ""
	}
	if net.ParseIP(host) != nil || !strings.HasSuffix(host, "."+rp) {
		return "", credErr("SecurityError", "The relying party ID is not a registrable domain suffix of, nor equal to the current domain.")
	}
	if ps, _ := publicsuffix.PublicSuffix(rp); ps == rp {
		return "", credErr("SecurityError", "The relying party ID is a public suffix.")
	}
	return rp, ""
}

func isLocalhost(h string) bool {
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "127.0.0.1" || h == "::1"
}

// webauthnClientData is the client data JSON for a ceremony (type
// "webauthn.create" or "webauthn.get"), as the spec orders it.
func (e *scriptEnv) webauthnClientData(typ, challenge string) []byte {
	origin := e.captureOrigin()
	cross, top := false, ""
	for f := e.z; f != nil && f.host != nil; f = f.host.parent {
		if p := f.host.parent; p != nil {
			if po := pageOrigin(p); po != origin {
				cross = true
			}
			top = pageOrigin(p)
		}
	}
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	s := `{"type":` + q(typ) + `,"challenge":` + q(challenge) + `,"origin":` + q(origin) + `,"crossOrigin":`
	if cross {
		s += `true,"topOrigin":` + q(top) + `}`
	} else {
		s += `false}`
	}
	return []byte(s)
}

// pageOrigin is a frame's page's origin.
func pageOrigin(z *Zero) string {
	u := z.pageURL()
	if u == nil {
		return "null"
	}
	return u.Scheme + "://" + u.Host
}

// webauthnMake makes a passkey (op "create", arg the options as JSON) or
// signs in with one ("get"), once the person says so. What's done is
// told by credFire(id, ok, data): data the credential (JSON), or the
// error.
func (e *scriptEnv) webauthnMake(id float64, op, arg string) {
	feature := "publickey-credentials-" + op
	if !e.z.captureAllowed(feature) {
		e.credLater(id, false, credErr("NotAllowedError", "The '"+feature+"' feature is not enabled in this document."))
		return
	}
	if op == "create" {
		e.webauthnCreate(id, arg)
	} else {
		e.webauthnGet(id, arg)
	}
}

func (e *scriptEnv) webauthnCreate(id float64, arg string) {
	var o webauthnCreate
	if json.Unmarshal([]byte(arg), &o) != nil {
		e.credLater(id, false, credErr("TypeError", "The options are not valid."))
		return
	}
	rp, bad := e.webauthnRP(o.RPID, o.HasRPID)
	if bad != "" {
		e.credLater(id, false, bad)
		return
	}
	alg := 0
	for _, a := range o.Algs {
		if a == coseES256 {
			alg = a
		}
	}
	if len(o.Algs) == 0 {
		alg = coseES256
	}
	if alg == 0 {
		e.credLater(id, false, credErr("NotSupportedError", "The user agent does not support public key credentials of any of the requested algorithms."))
		return
	}
	uid, err := b64u.DecodeString(o.UserID)
	if err != nil {
		e.credLater(id, false, credErr("TypeError", "The user's id is not valid."))
		return
	}
	origin := e.captureOrigin()
	clientData := e.webauthnClientData("webauthn.create", o.Challenge)
	store, prompt := e.z.credStore, e.z.credPrompt
	go func() {
		kept, err := store.Passkeys(rp)
		if err != nil {
			e.credLater(id, false, credErr("NotAllowedError", "The passkeys could not be read."))
			return
		}
		for _, x := range o.Exclude {
			for _, k := range kept {
				if b64u.EncodeToString(k.ID) == x {
					e.credLater(id, false, credErr("InvalidStateError", "The user attempted to register an authenticator that contains one of the credentials already registered with the relying party."))
					return
				}
			}
		}
		p := Passkey{RPID: rp, UserID: uid, UserName: o.UserName, DisplayName: o.DisplayName, Created: time.Now()}
		prompt.NewPasskey(origin, p, o.UV != "discouraged", func(ok, verified bool) {
			if !ok || o.UV == "required" && !verified {
				e.credLater(id, false, credErr("NotAllowedError", "The operation either timed out or was not allowed."))
				return
			}
			e.post(func() {
				if e.credAborted[id] { // (not kept, for a page that's stopped waiting)
					delete(e.credAborted, id)
					return
				}
				go e.webauthnMade(id, p, clientData, verified, o.CredProps)
			})
		})
	}()
}

// webauthnMade makes p's key and keeps it, and gives the page its
// credential.
func (e *scriptEnv) webauthnMade(id float64, p Passkey, clientData []byte, verified, credProps bool) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err == nil {
		p.Key, err = x509.MarshalPKCS8PrivateKey(key)
	}
	if err != nil {
		e.credLater(id, false, credErr("UnknownError", "The key could not be made."))
		return
	}
	p.ID = make([]byte, 16)
	rand.Read(p.ID)
	if err := e.z.credStore.SavePasskey(p); err != nil {
		e.credLater(id, false, credErr("NotAllowedError", "The passkey could not be kept."))
		return
	}
	authData := webauthnAuthData(p.RPID, verified, p.ID, &key.PublicKey)
	att := cborMap(
		cborText("fmt"), cborText("none"),
		cborText("attStmt"), cborMap(),
		cborText("authData"), cborBytes(authData))
	spki, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	out := map[string]any{
		"id": b64u.EncodeToString(p.ID), "clientDataJSON": b64u.EncodeToString(clientData),
		"attestationObject": b64u.EncodeToString(att), "authenticatorData": b64u.EncodeToString(authData),
		"publicKey": b64u.EncodeToString(spki), "alg": coseES256,
	}
	if credProps {
		out["credProps"] = true
	}
	b, _ := json.Marshal(out)
	e.credLater(id, true, string(b))
}

func (e *scriptEnv) webauthnGet(id float64, arg string) {
	var o webauthnGet
	if json.Unmarshal([]byte(arg), &o) != nil {
		e.credLater(id, false, credErr("TypeError", "The options are not valid."))
		return
	}
	rp, bad := e.webauthnRP(o.RPID, o.HasRPID)
	if bad != "" {
		e.credLater(id, false, bad)
		return
	}
	origin := e.captureOrigin()
	clientData := e.webauthnClientData("webauthn.get", o.Challenge)
	store, prompt := e.z.credStore, e.z.credPrompt
	go func() {
		kept, err := store.Passkeys(rp)
		if err != nil {
			e.credLater(id, false, credErr("NotAllowedError", "The passkeys could not be read."))
			return
		}
		var choices []Passkey
		for _, k := range kept {
			ok := len(o.Allow) == 0
			for _, a := range o.Allow {
				ok = ok || a == b64u.EncodeToString(k.ID)
			}
			if ok {
				choices = append(choices, k)
			}
		}
		shown := make([]Passkey, len(choices))
		for i, k := range choices {
			shown[i] = k
			shown[i].Key = nil
		}
		prompt.PickPasskey(origin, rp, shown, o.UV != "discouraged", func(i int, verified bool) {
			if i < 0 || i >= len(choices) || o.UV == "required" && !verified {
				e.credLater(id, false, credErr("NotAllowedError", "The operation either timed out or was not allowed."))
				return
			}
			k := choices[i]
			priv, err := x509.ParsePKCS8PrivateKey(k.Key)
			key, ok := priv.(*ecdsa.PrivateKey)
			if err != nil || !ok {
				e.credLater(id, false, credErr("UnknownError", "The passkey's key could not be read."))
				return
			}
			authData := webauthnAuthData(rp, verified, nil, nil)
			h := sha256.Sum256(clientData)
			signed := sha256.Sum256(append(append([]byte(nil), authData...), h[:]...))
			sig, err := ecdsa.SignASN1(rand.Reader, key, signed[:])
			if err != nil {
				e.credLater(id, false, credErr("UnknownError", "The passkey could not sign."))
				return
			}
			b, _ := json.Marshal(map[string]any{
				"id": b64u.EncodeToString(k.ID), "clientDataJSON": b64u.EncodeToString(clientData),
				"authenticatorData": b64u.EncodeToString(authData), "signature": b64u.EncodeToString(sig),
				"userHandle": b64u.EncodeToString(k.UserID),
			})
			e.credLater(id, true, string(b))
		})
	}()
}

// webauthnSignal hears what a relying party (the page's own) says of
// its passkeys: "unknown" (arg the credential's ID) that it doesn't know
// one, which is forgotten; "user" (arg {userId, name, displayName}) an
// account's names now, which its passkeys take; "accepted" (arg
// {userId, ids}) the ones it does know, a hint nothing's forgotten for.
func (e *scriptEnv) webauthnSignal(id float64, kind, rpID, arg string) {
	rp, bad := e.webauthnRP(rpID, true)
	if bad != "" {
		e.credLater(id, false, bad)
		return
	}
	var a struct {
		UserID      string   `json:"userId"`
		Name        string   `json:"name"`
		DisplayName string   `json:"displayName"`
		IDs         []string `json:"ids"`
	}
	var cid, uid []byte
	var err error
	if kind == "unknown" {
		cid, err = b64u.DecodeString(arg)
	} else if err = json.Unmarshal([]byte(arg), &a); err == nil {
		uid, err = b64u.DecodeString(a.UserID)
		for _, s := range a.IDs {
			if _, e := b64u.DecodeString(s); e != nil {
				err = e
			}
		}
	}
	if err != nil {
		e.credLater(id, false, credErr("TypeError", "An ID is not base64url."))
		return
	}
	store := e.z.credStore
	go func() {
		switch kind {
		case "unknown":
			store.DeletePasskey(rp, cid)
		case "user":
			kept, _ := store.Passkeys(rp)
			for _, k := range kept {
				if bytes.Equal(k.UserID, uid) && (k.UserName != a.Name || k.DisplayName != a.DisplayName) {
					k.UserName, k.DisplayName = a.Name, a.DisplayName
					store.SavePasskey(k)
				}
			}
		}
		e.credLater(id, true, "")
	}()
}

// sameOriginAncestors says whether the page's origin is each of its
// frames' ancestors'.
func (e *scriptEnv) sameOriginAncestors() bool {
	origin := e.captureOrigin()
	for f := e.z; f != nil && f.host != nil; f = f.host.parent {
		if p := f.host.parent; p != nil && pageOrigin(p) != origin {
			return false
		}
	}
	return true
}

// webauthnAuthData is the authenticator data: the relying party's hash,
// the flags (the person present; verified; with a new credential, its
// data), a sign count of 0, and a new credential's AAGUID (zeros), ID
// and public key (COSE).
func webauthnAuthData(rpID string, verified bool, credID []byte, pub *ecdsa.PublicKey) []byte {
	h := sha256.Sum256([]byte(rpID))
	out := append([]byte(nil), h[:]...)
	flags := byte(0x01)
	if verified {
		flags |= 0x04
	}
	if pub != nil {
		flags |= 0x40
	}
	out = append(out, flags, 0, 0, 0, 0)
	if pub != nil {
		out = append(out, make([]byte, 16)...)
		out = binary.BigEndian.AppendUint16(out, uint16(len(credID)))
		out = append(out, credID...)
		var x, y [32]byte
		pub.X.FillBytes(x[:])
		pub.Y.FillBytes(y[:])
		out = append(out, cborMap(
			cborInt(1), cborInt(2), // kty: EC2
			cborInt(3), cborInt(coseES256), // alg
			cborInt(-1), cborInt(1), // crv: P-256
			cborInt(-2), cborBytes(x[:]),
			cborInt(-3), cborBytes(y[:]))...)
	}
	return out
}

// CBOR, as much as WebAuthn's structures need (in canonical order, as
// they're written).

func cborHead(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{major<<5 | byte(n)}
	case n < 1<<8:
		return []byte{major<<5 | 24, byte(n)}
	case n < 1<<16:
		return binary.BigEndian.AppendUint16([]byte{major<<5 | 25}, uint16(n))
	case n < 1<<32:
		return binary.BigEndian.AppendUint32([]byte{major<<5 | 26}, uint32(n))
	}
	return binary.BigEndian.AppendUint64([]byte{major<<5 | 27}, n)
}

func cborInt(v int) []byte {
	if v < 0 {
		return cborHead(1, uint64(-1-v))
	}
	return cborHead(0, uint64(v))
}

func cborBytes(b []byte) []byte { return append(cborHead(2, uint64(len(b))), b...) }

func cborText(s string) []byte { return append(cborHead(3, uint64(len(s))), s...) }

// cborMap is a map of kv's keys and values, in turn.
func cborMap(kv ...[]byte) []byte {
	out := cborHead(5, uint64(len(kv)/2))
	for _, b := range kv {
		out = append(out, b...)
	}
	return out
}
