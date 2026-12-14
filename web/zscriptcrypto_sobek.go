//go:build sobek

package web

// Web Crypto's SubtleCrypto, done in Go: zscript_prelude.js wraps
// host.subtle in promises and CryptoKey objects. Sign-in libraries
// (MSAL, Auth0, oidc-client) make their PKCE challenges with it, and
// won't start without it.

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha1"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// cryptoKey is a CryptoKey's material.
type cryptoKey struct {
	typ    string // secret, public, private
	name   string // its algorithm's name, as Web Crypto spells it
	hash   string // HMAC's and RSA's
	curve  string // EC's
	secret []byte
	rsaPub *rsa.PublicKey
	rsaKey *rsa.PrivateKey
	ecPub  *ecdsa.PublicKey
	ecKey  *ecdsa.PrivateKey
	edPub  ed25519.PublicKey
	edKey  ed25519.PrivateKey
}

// cryptoErr rejects an operation with a DOMException of that name.
type cryptoErr struct{ name, msg string }

func cfail(name, f string, a ...any) { panic(&cryptoErr{name, fmt.Sprintf(f, a...)}) }

func notSupported(what string) { cfail("NotSupportedError", "%s is not supported", what) }

var b64u = base64.RawURLEncoding

var cryptoHashes = map[string]crypto.Hash{"SHA-1": crypto.SHA1, "SHA-256": crypto.SHA256, "SHA-384": crypto.SHA384, "SHA-512": crypto.SHA512}

var algNames = func() map[string]string {
	m := map[string]string{}
	for _, n := range []string{"SHA-1", "SHA-256", "SHA-384", "SHA-512", "HMAC", "AES-GCM", "AES-CBC", "AES-CTR",
		"RSASSA-PKCS1-v1_5", "RSA-PSS", "RSA-OAEP", "ECDSA", "ECDH", "Ed25519", "HKDF", "PBKDF2"} {
		m[strings.ToUpper(n)] = n
	}
	return m
}()

// algParams is an algorithm, as the prelude passes it.
type algParams map[string]any

func (a algParams) name() string {
	s, _ := a["name"].(string)
	if n, ok := algNames[strings.ToUpper(s)]; ok {
		return n
	}
	notSupported("the algorithm " + s)
	return ""
}

func (a algParams) hash() (string, crypto.Hash) {
	s, _ := a["hash"].(string)
	h, ok := cryptoHashes[strings.ToUpper(s)]
	if !ok {
		notSupported("the hash " + s)
	}
	return strings.ToUpper(s), h
}

func (a algParams) bytes(k string) []byte {
	b, ok := bytesOf(a[k])
	if !ok && a[k] != nil {
		cfail("TypeError", "%s is not a BufferSource", k)
	}
	return b
}

func (a algParams) num(k string) (int, bool) {
	switch v := a[k].(type) {
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	}
	return 0, false
}

func bytesOf(v any) ([]byte, bool) {
	switch b := v.(type) {
	case sobek.ArrayBuffer:
		return append([]byte(nil), b.Bytes()...), true
	case []byte:
		return append([]byte(nil), b...), true
	}
	return nil, false
}

func curveOf(name string) elliptic.Curve {
	switch name {
	case "P-256":
		return elliptic.P256()
	case "P-384":
		return elliptic.P384()
	case "P-521":
		return elliptic.P521()
	}
	notSupported("the curve " + name)
	return nil
}

func curveName(c elliptic.Curve) string { return c.Params().Name }

func (e *scriptEnv) setupCrypto(host *sobek.Object) {
	vm := e.vm
	// codec("new", format, compress): an id, or -1 for no such format;
	// codec("push", id, bytes) and codec("end", id): [ArrayBuffer, error].
	codecs := map[int]codec{}
	codecSeq := 0
	host.Set("codec", func(c sobek.FunctionCall) sobek.Value {
		id := int(c.Argument(1).ToInteger())
		answer := func(b []byte, err error) sobek.Value {
			if err != nil {
				delete(codecs, id)
				return vm.ToValue([]any{vm.NewArrayBuffer(b), err.Error()})
			}
			return vm.ToValue([]any{vm.NewArrayBuffer(b), nil})
		}
		switch c.Argument(0).String() {
		case "new":
			k := newCodec(c.Argument(1).String(), c.Argument(2).ToBoolean())
			if k == nil {
				return vm.ToValue(-1)
			}
			codecSeq++
			codecs[codecSeq] = k
			return vm.ToValue(codecSeq)
		case "push":
			k := codecs[id]
			if k == nil {
				return answer(nil, errors.New("closed"))
			}
			var b []byte
			if ab, ok := c.Argument(2).Export().(sobek.ArrayBuffer); ok {
				b = ab.Bytes()
			}
			return answer(k.push(b))
		case "stop":
			if k := codecs[id]; k != nil {
				k.stop()
				delete(codecs, id)
			}
		case "end":
			k := codecs[id]
			delete(codecs, id)
			if k == nil {
				return answer(nil, errors.New("closed"))
			}
			return answer(k.end())
		}
		return sobek.Undefined()
	})
	// site(host): its registrable domain, or itself (Origin.isSameSite).
	host.Set("site", func(h string) string { return originSite(h) })
	host.Set("random", func(n int) sobek.Value {
		b := make([]byte, max(0, n))
		rand.Read(b)
		return vm.ToValue(vm.NewArrayBuffer(b))
	})
	host.Set("subtle", func(c sobek.FunctionCall) (ret sobek.Value) {
		defer func() {
			if x := recover(); x != nil {
				ce, ok := x.(*cryptoErr)
				if !ok {
					panic(x)
				}
				o := vm.NewObject()
				o.Set("e", ce.name)
				o.Set("m", ce.msg)
				ret = o
			}
		}()
		arg := func(i int) any { return c.Argument(i).Export() }
		alg := func(i int) algParams {
			m, _ := arg(i).(map[string]any)
			if m == nil {
				cfail("TypeError", "not an algorithm")
			}
			return m
		}
		key := func(i int) *cryptoKey {
			k, _ := arg(i).(*cryptoKey)
			if k == nil {
				cfail("TypeError", "not a CryptoKey")
			}
			return k
		}
		data := func(i int) []byte {
			b, ok := bytesOf(arg(i))
			if !ok {
				cfail("TypeError", "not a BufferSource")
			}
			return b
		}
		buf := func(b []byte) any { return vm.NewArrayBuffer(b) }
		var v any
		switch op := c.Argument(0).String(); op {
		case "digest":
			a := alg(1)
			h, ok := cryptoHashes[a.name()]
			if !ok {
				notSupported("digest with " + a.name())
			}
			hh := h.New()
			hh.Write(data(2))
			v = buf(hh.Sum(nil))
		case "generateKey":
			ks := generateKey(alg(1))
			if len(ks) == 2 {
				v = []any{e.keyObject(ks[0]), e.keyObject(ks[1])}
			} else {
				v = e.keyObject(ks[0])
			}
		case "importKey":
			format := c.Argument(1).String()
			var k *cryptoKey
			if format == "jwk" {
				m, _ := arg(2).(map[string]any)
				k = importJWK(m, alg(3))
			} else {
				k = importKey(format, data(2), alg(3))
			}
			v = e.keyObject(k)
		case "exportKey":
			format := c.Argument(1).String()
			if format == "jwk" {
				v = exportJWK(key(2))
			} else {
				v = buf(exportKey(format, key(2)))
			}
		case "sign":
			v = buf(sign(alg(1), key(2), data(3)))
		case "verify":
			v = verify(alg(1), key(2), data(3), data(4))
		case "encrypt", "decrypt":
			v = buf(cipherOp(op == "encrypt", alg(1), key(2), data(3)))
		case "deriveBits":
			n := -1
			if !sobek.IsNull(c.Argument(3)) && !sobek.IsUndefined(c.Argument(3)) {
				n = int(c.Argument(3).ToInteger())
			}
			v = buf(deriveBits(alg(1), key(2), n))
		default:
			notSupported(op)
		}
		o := vm.NewObject()
		o.Set("v", v)
		return o
	})
}

// keyObject is what the prelude makes a CryptoKey of: its handle, type
// and algorithm.
func (e *scriptEnv) keyObject(k *cryptoKey) *sobek.Object {
	vm := e.vm
	a := vm.NewObject()
	a.Set("name", k.name)
	switch {
	case k.name == "HMAC":
		a.Set("hash", k.hash)
		a.Set("length", len(k.secret)*8)
	case strings.HasPrefix(k.name, "AES"):
		a.Set("length", len(k.secret)*8)
	case strings.HasPrefix(k.name, "RSA"):
		pub := k.rsaPub
		a.Set("hash", k.hash)
		a.Set("modulusLength", pub.N.BitLen())
		a.Set("publicExponent", vm.NewArrayBuffer(big.NewInt(int64(pub.E)).Bytes()))
	case k.name == "ECDSA" || k.name == "ECDH":
		a.Set("namedCurve", k.curve)
	}
	o := vm.NewObject()
	o.Set("h", k)
	o.Set("type", k.typ)
	o.Set("algorithm", a)
	return o
}

func checkKey(k *cryptoKey, name, typ string) {
	if k.name != name {
		cfail("InvalidAccessError", "the key is for %s, not %s", k.name, name)
	}
	if typ != "" && k.typ != typ {
		cfail("InvalidAccessError", "the key is a %s key, not a %s one", k.typ, typ)
	}
}

func hmacLength(hash string) int {
	if hash == "SHA-384" || hash == "SHA-512" {
		return 1024
	}
	return 512
}

func aesLength(n int) {
	if n != 128 && n != 192 && n != 256 {
		cfail("OperationError", "AES keys are 128, 192 or 256 bits, not %d", n)
	}
}

func generateKey(a algParams) []*cryptoKey {
	name := a.name()
	switch name {
	case "HMAC":
		hn, _ := a.hash()
		n, ok := a.num("length")
		if !ok {
			n = hmacLength(hn)
		}
		if n <= 0 || n%8 != 0 {
			cfail("OperationError", "bad HMAC key length %d", n)
		}
		b := make([]byte, n/8)
		rand.Read(b)
		return []*cryptoKey{{typ: "secret", name: name, hash: hn, secret: b}}
	case "AES-GCM", "AES-CBC", "AES-CTR":
		n, _ := a.num("length")
		aesLength(n)
		b := make([]byte, n/8)
		rand.Read(b)
		return []*cryptoKey{{typ: "secret", name: name, secret: b}}
	case "RSASSA-PKCS1-v1_5", "RSA-PSS", "RSA-OAEP":
		hn, _ := a.hash()
		bits, _ := a.num("modulusLength")
		if e := a.bytes("publicExponent"); new(big.Int).SetBytes(e).Int64() != 65537 {
			notSupported("a public exponent other than 65537")
		}
		if bits < 1024 || bits > 8192 {
			cfail("OperationError", "bad modulus length %d", bits)
		}
		k, err := rsa.GenerateKey(rand.Reader, bits)
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		return []*cryptoKey{{typ: "public", name: name, hash: hn, rsaPub: &k.PublicKey},
			{typ: "private", name: name, hash: hn, rsaPub: &k.PublicKey, rsaKey: k}}
	case "ECDSA", "ECDH":
		cn, _ := a["namedCurve"].(string)
		k, err := ecdsa.GenerateKey(curveOf(cn), rand.Reader)
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		return []*cryptoKey{{typ: "public", name: name, curve: cn, ecPub: &k.PublicKey},
			{typ: "private", name: name, curve: cn, ecPub: &k.PublicKey, ecKey: k}}
	case "Ed25519":
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		return []*cryptoKey{{typ: "public", name: name, edPub: pub}, {typ: "private", name: name, edPub: pub, edKey: priv}}
	}
	notSupported("generateKey for " + name)
	return nil
}

func importKey(format string, b []byte, a algParams) *cryptoKey {
	name := a.name()
	switch format {
	case "raw":
		switch name {
		case "HMAC":
			hn, _ := a.hash()
			if len(b) == 0 {
				cfail("DataError", "an empty HMAC key")
			}
			return &cryptoKey{typ: "secret", name: name, hash: hn, secret: b}
		case "AES-GCM", "AES-CBC", "AES-CTR":
			aesLength(len(b) * 8)
			return &cryptoKey{typ: "secret", name: name, secret: b}
		case "HKDF", "PBKDF2":
			return &cryptoKey{typ: "secret", name: name, secret: b}
		case "ECDSA", "ECDH":
			cn, _ := a["namedCurve"].(string)
			pub, err := ecdsa.ParseUncompressedPublicKey(curveOf(cn), b)
			if err != nil {
				cfail("DataError", "%v", err)
			}
			return &cryptoKey{typ: "public", name: name, curve: cn, ecPub: pub}
		case "Ed25519":
			if len(b) != ed25519.PublicKeySize {
				cfail("DataError", "an Ed25519 public key is 32 bytes")
			}
			return &cryptoKey{typ: "public", name: name, edPub: ed25519.PublicKey(b)}
		}
	case "spki":
		pub, err := x509.ParsePKIXPublicKey(b)
		if err != nil {
			cfail("DataError", "%v", err)
		}
		return asymmetric(name, a, pub, nil)
	case "pkcs8":
		priv, err := x509.ParsePKCS8PrivateKey(b)
		if err != nil {
			cfail("DataError", "%v", err)
		}
		return asymmetric(name, a, nil, priv)
	}
	notSupported(format + " keys for " + name)
	return nil
}

// asymmetric makes a key of a parsed public or private key, which must
// suit the algorithm.
func asymmetric(name string, a algParams, pub, priv any) *cryptoKey {
	k := &cryptoKey{typ: "public", name: name}
	if priv != nil {
		k.typ = "private"
	}
	switch name {
	case "RSASSA-PKCS1-v1_5", "RSA-PSS", "RSA-OAEP":
		k.hash, _ = a.hash()
		if p, ok := priv.(*rsa.PrivateKey); ok {
			k.rsaKey, k.rsaPub = p, &p.PublicKey
		} else if p, ok := pub.(*rsa.PublicKey); ok {
			k.rsaPub = p
		}
		if k.rsaPub != nil {
			return k
		}
	case "ECDSA", "ECDH":
		k.curve, _ = a["namedCurve"].(string)
		if p, ok := priv.(*ecdsa.PrivateKey); ok {
			k.ecKey, k.ecPub = p, &p.PublicKey
		} else if p, ok := pub.(*ecdsa.PublicKey); ok {
			k.ecPub = p
		}
		if k.ecPub != nil {
			if curveName(k.ecPub.Curve) != k.curve {
				cfail("DataError", "the key's curve is %s, not %s", curveName(k.ecPub.Curve), k.curve)
			}
			return k
		}
	case "Ed25519":
		if p, ok := priv.(ed25519.PrivateKey); ok {
			k.edKey, k.edPub = p, p.Public().(ed25519.PublicKey)
		} else if p, ok := pub.(ed25519.PublicKey); ok {
			k.edPub = p
		}
		if k.edPub != nil {
			return k
		}
	default:
		notSupported("keys like that for " + name)
	}
	cfail("DataError", "the key isn't one for %s", name)
	return nil
}

func exportKey(format string, k *cryptoKey) []byte {
	switch format {
	case "raw":
		switch {
		case k.typ == "secret":
			return append([]byte(nil), k.secret...)
		case k.ecPub != nil && k.typ == "public":
			b, err := k.ecPub.Bytes()
			if err != nil {
				cfail("OperationError", "%v", err)
			}
			return b
		case k.edPub != nil && k.typ == "public":
			return append([]byte(nil), k.edPub...)
		}
	case "spki":
		if k.typ == "public" {
			var pub any = k.rsaPub
			if k.ecPub != nil {
				pub = k.ecPub
			} else if k.edPub != nil {
				pub = k.edPub
			}
			b, err := x509.MarshalPKIXPublicKey(pub)
			if err != nil {
				cfail("OperationError", "%v", err)
			}
			return b
		}
	case "pkcs8":
		if k.typ == "private" {
			var priv any = k.rsaKey
			if k.ecKey != nil {
				priv = k.ecKey
			} else if k.edKey != nil {
				priv = k.edKey
			}
			b, err := x509.MarshalPKCS8PrivateKey(priv)
			if err != nil {
				cfail("OperationError", "%v", err)
			}
			return b
		}
	}
	cfail("InvalidAccessError", "a %s %s key can't be exported as %s", k.typ, k.name, format)
	return nil
}

func jwkAlg(k *cryptoKey) string {
	bits := func(h string) string { return strings.TrimPrefix(h, "SHA-") }
	switch k.name {
	case "HMAC":
		return "HS" + bits(k.hash)
	case "AES-GCM", "AES-CBC", "AES-CTR":
		return fmt.Sprintf("A%d%s", len(k.secret)*8, strings.TrimPrefix(k.name, "AES-"))
	case "RSASSA-PKCS1-v1_5":
		return "RS" + bits(k.hash)
	case "RSA-PSS":
		return "PS" + bits(k.hash)
	case "RSA-OAEP":
		if k.hash == "SHA-1" {
			return "RSA-OAEP"
		}
		return "RSA-OAEP-" + bits(k.hash)
	case "Ed25519":
		return "Ed25519"
	}
	return ""
}

func exportJWK(k *cryptoKey) map[string]any {
	j := map[string]any{}
	if a := jwkAlg(k); a != "" {
		j["alg"] = a
	}
	big64 := func(n *big.Int) string { return b64u.EncodeToString(n.Bytes()) }
	switch {
	case k.typ == "secret":
		if k.name == "HKDF" || k.name == "PBKDF2" {
			break
		}
		j["kty"], j["k"] = "oct", b64u.EncodeToString(k.secret)
		return j
	case k.rsaPub != nil:
		j["kty"], j["n"], j["e"] = "RSA", big64(k.rsaPub.N), big64(big.NewInt(int64(k.rsaPub.E)))
		if p := k.rsaKey; p != nil && len(p.Primes) == 2 {
			p.Precompute()
			j["d"], j["p"], j["q"] = big64(p.D), big64(p.Primes[0]), big64(p.Primes[1])
			j["dp"], j["dq"], j["qi"] = big64(p.Precomputed.Dp), big64(p.Precomputed.Dq), big64(p.Precomputed.Qinv)
		}
		return j
	case k.ecPub != nil:
		pt, _ := k.ecPub.Bytes()
		n := (len(pt) - 1) / 2
		j["kty"], j["crv"], j["x"], j["y"] = "EC", k.curve, b64u.EncodeToString(pt[1:1+n]), b64u.EncodeToString(pt[1+n:])
		if k.ecKey != nil {
			d, _ := k.ecKey.Bytes()
			j["d"] = b64u.EncodeToString(d)
		}
		return j
	case k.edPub != nil:
		j["kty"], j["crv"], j["x"] = "OKP", "Ed25519", b64u.EncodeToString(k.edPub)
		if k.edKey != nil {
			j["d"] = b64u.EncodeToString(k.edKey.Seed())
		}
		return j
	}
	cfail("InvalidAccessError", "a %s key can't be exported as a JWK", k.name)
	return nil
}

func importJWK(j map[string]any, a algParams) *cryptoKey {
	if j == nil {
		cfail("DataError", "not a JWK")
	}
	field := func(k string) []byte {
		s, _ := j[k].(string)
		if s == "" {
			return nil
		}
		b, err := b64u.DecodeString(strings.TrimRight(s, "="))
		if err != nil {
			cfail("DataError", "the JWK's %s isn't base64url", k)
		}
		return b
	}
	need := func(k string) []byte {
		b := field(k)
		if b == nil {
			cfail("DataError", "the JWK has no %s", k)
		}
		return b
	}
	num := func(k string) *big.Int { return new(big.Int).SetBytes(need(k)) }
	name := a.name()
	kty, _ := j["kty"].(string)
	switch kty {
	case "oct":
		return importKey("raw", need("k"), a)
	case "RSA":
		e := num("e")
		if !e.IsInt64() || e.Int64() > math.MaxInt32 {
			cfail("DataError", "bad RSA exponent")
		}
		pub := &rsa.PublicKey{N: num("n"), E: int(e.Int64())}
		if field("d") == nil {
			return asymmetric(name, a, pub, nil)
		}
		priv := &rsa.PrivateKey{PublicKey: *pub, D: num("d"), Primes: []*big.Int{num("p"), num("q")}}
		if err := priv.Validate(); err != nil {
			cfail("DataError", "%v", err)
		}
		priv.Precompute()
		return asymmetric(name, a, nil, priv)
	case "EC":
		crv, _ := j["crv"].(string)
		c := curveOf(crv)
		pt := append(append([]byte{4}, need("x")...), need("y")...)
		pub, err := ecdsa.ParseUncompressedPublicKey(c, pt)
		if err != nil {
			cfail("DataError", "%v", err)
		}
		if d := field("d"); d != nil {
			priv, err := ecdsa.ParseRawPrivateKey(c, d)
			if err != nil {
				cfail("DataError", "%v", err)
			}
			return asymmetric(name, a, nil, priv)
		}
		return asymmetric(name, a, pub, nil)
	case "OKP":
		if crv, _ := j["crv"].(string); crv != "Ed25519" {
			notSupported("the curve " + crv)
		}
		if d := field("d"); d != nil {
			if len(d) != ed25519.SeedSize {
				cfail("DataError", "bad Ed25519 key")
			}
			return asymmetric(name, a, nil, ed25519.NewKeyFromSeed(d))
		}
		x := need("x")
		if len(x) != ed25519.PublicKeySize {
			cfail("DataError", "bad Ed25519 key")
		}
		return asymmetric(name, a, ed25519.PublicKey(x), nil)
	}
	cfail("DataError", "the JWK's kty %q isn't one that's known", kty)
	return nil
}

func hashed(h crypto.Hash, data []byte) []byte {
	hh := h.New()
	hh.Write(data)
	return hh.Sum(nil)
}

func sign(a algParams, k *cryptoKey, data []byte) []byte {
	name := a.name()
	switch name {
	case "HMAC":
		checkKey(k, name, "secret")
		m := hmac.New(cryptoHashes[k.hash].New, k.secret)
		m.Write(data)
		return m.Sum(nil)
	case "RSASSA-PKCS1-v1_5", "RSA-PSS":
		checkKey(k, name, "private")
		h := cryptoHashes[k.hash]
		var sig []byte
		var err error
		if name == "RSA-PSS" {
			salt, _ := a.num("saltLength")
			sig, err = rsa.SignPSS(rand.Reader, k.rsaKey, h, hashed(h, data), &rsa.PSSOptions{SaltLength: salt})
		} else {
			sig, err = rsa.SignPKCS1v15(nil, k.rsaKey, h, hashed(h, data))
		}
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		return sig
	case "ECDSA":
		checkKey(k, name, "private")
		_, h := a.hash()
		r, s, err := ecdsa.Sign(rand.Reader, k.ecKey, hashed(h, data))
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		n := (k.ecKey.Curve.Params().BitSize + 7) / 8
		sig := make([]byte, 2*n) // IEEE P1363: r then s
		r.FillBytes(sig[:n])
		s.FillBytes(sig[n:])
		return sig
	case "Ed25519":
		checkKey(k, name, "private")
		return ed25519.Sign(k.edKey, data)
	}
	notSupported("sign with " + name)
	return nil
}

func verify(a algParams, k *cryptoKey, sig, data []byte) bool {
	name := a.name()
	switch name {
	case "HMAC":
		return subtle.ConstantTimeCompare(sign(a, k, data), sig) == 1
	case "RSASSA-PKCS1-v1_5", "RSA-PSS":
		checkKey(k, name, "public")
		h := cryptoHashes[k.hash]
		if name == "RSA-PSS" {
			salt, _ := a.num("saltLength")
			return rsa.VerifyPSS(k.rsaPub, h, hashed(h, data), sig, &rsa.PSSOptions{SaltLength: salt}) == nil
		}
		return rsa.VerifyPKCS1v15(k.rsaPub, h, hashed(h, data), sig) == nil
	case "ECDSA":
		checkKey(k, name, "public")
		_, h := a.hash()
		n := (k.ecPub.Curve.Params().BitSize + 7) / 8
		if len(sig) != 2*n {
			return false
		}
		r, s := new(big.Int).SetBytes(sig[:n]), new(big.Int).SetBytes(sig[n:])
		return ecdsa.Verify(k.ecPub, hashed(h, data), r, s)
	case "Ed25519":
		checkKey(k, name, "public")
		return ed25519.Verify(k.edPub, data, sig)
	}
	notSupported("verify with " + name)
	return false
}

func cipherOp(enc bool, a algParams, k *cryptoKey, data []byte) []byte {
	name := a.name()
	fail := func(err error) {
		cfail("OperationError", "%v", err)
	}
	switch name {
	case "AES-GCM", "AES-CBC", "AES-CTR":
		checkKey(k, name, "secret")
		block, err := aes.NewCipher(k.secret)
		if err != nil {
			fail(err)
		}
		switch name {
		case "AES-GCM":
			iv := a.bytes("iv")
			tag, ok := a.num("tagLength")
			if !ok {
				tag = 128
			}
			var g cipher.AEAD
			switch {
			case len(iv) == 12:
				g, err = cipher.NewGCMWithTagSize(block, tag/8)
			case tag == 128 && len(iv) > 0:
				g, err = cipher.NewGCMWithNonceSize(block, len(iv))
			default:
				notSupported(fmt.Sprintf("AES-GCM with a %d-byte iv and a %d-bit tag", len(iv), tag))
			}
			if err != nil {
				fail(err)
			}
			ad := a.bytes("additionalData")
			if enc {
				return g.Seal(nil, iv, data, ad)
			}
			out, err := g.Open(nil, iv, data, ad)
			if err != nil {
				fail(err)
			}
			return out
		case "AES-CBC":
			iv := a.bytes("iv")
			if len(iv) != aes.BlockSize {
				cfail("OperationError", "AES-CBC's iv is 16 bytes")
			}
			if enc {
				pad := aes.BlockSize - len(data)%aes.BlockSize
				in := append(append([]byte(nil), data...), make([]byte, pad)...)
				for i := len(data); i < len(in); i++ {
					in[i] = byte(pad)
				}
				cipher.NewCBCEncrypter(block, iv).CryptBlocks(in, in)
				return in
			}
			if len(data) == 0 || len(data)%aes.BlockSize != 0 {
				cfail("OperationError", "the data isn't whole blocks")
			}
			out := make([]byte, len(data))
			cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
			pad := int(out[len(out)-1])
			if pad == 0 || pad > aes.BlockSize {
				cfail("OperationError", "bad padding")
			}
			for _, b := range out[len(out)-pad:] {
				if int(b) != pad {
					cfail("OperationError", "bad padding")
				}
			}
			return out[:len(out)-pad]
		default: // AES-CTR: the whole counter block counts
			ctr := a.bytes("counter")
			if len(ctr) != aes.BlockSize {
				cfail("OperationError", "AES-CTR's counter is 16 bytes")
			}
			out := make([]byte, len(data))
			cipher.NewCTR(block, ctr).XORKeyStream(out, data)
			return out
		}
	case "RSA-OAEP":
		h := cryptoHashes[k.hash]
		label := a.bytes("label")
		if enc {
			checkKey(k, name, "public")
			out, err := rsa.EncryptOAEP(h.New(), rand.Reader, k.rsaPub, data, label)
			if err != nil {
				fail(err)
			}
			return out
		}
		checkKey(k, name, "private")
		out, err := rsa.DecryptOAEP(h.New(), nil, k.rsaKey, data, label)
		if err != nil {
			fail(err)
		}
		return out
	}
	notSupported("encrypt and decrypt with " + name)
	return nil
}

func deriveBits(a algParams, k *cryptoKey, n int) []byte {
	name := a.name()
	if n >= 0 && n%8 != 0 {
		cfail("OperationError", "the length must be whole bytes")
	}
	switch name {
	case "HKDF", "PBKDF2":
		checkKey(k, name, "secret")
		if n <= 0 {
			cfail("OperationError", "a length is needed")
		}
		_, h := a.hash()
		var out []byte
		var err error
		if name == "HKDF" {
			out, err = hkdf.Key(h.New, k.secret, a.bytes("salt"), string(a.bytes("info")), n/8)
		} else {
			it, _ := a.num("iterations")
			if it <= 0 {
				cfail("OperationError", "iterations must be positive")
			}
			out, err = pbkdf2.Key(h.New, string(k.secret), a.bytes("salt"), it, n/8)
		}
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		return out
	case "ECDH":
		checkKey(k, name, "private")
		pk, _ := a["public"].(*cryptoKey)
		if pk == nil || pk.ecPub == nil || pk.name != "ECDH" || pk.curve != k.curve {
			cfail("InvalidAccessError", "public must be an ECDH public key on the same curve")
		}
		priv, err := k.ecKey.ECDH()
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		pub, err := pk.ecPub.ECDH()
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		var shared []byte
		shared, err = priv.ECDH(pub)
		if err != nil {
			cfail("OperationError", "%v", err)
		}
		if n >= 0 {
			if n/8 > len(shared) {
				cfail("OperationError", "the length is more than the secret")
			}
			shared = shared[:n/8]
		}
		return shared
	}
	notSupported("deriveBits with " + name)
	return nil
}
