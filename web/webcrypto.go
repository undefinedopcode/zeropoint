package web

// Web Crypto's algorithms, over Go's: what SubtleCrypto's operations do
// once zscript_crypto.js has read and checked what the page asked for
// (its algorithms' dictionaries, key usages and formats) as Chrome does.
// The algorithms are Chrome's too: ML-DSA, ML-KEM, its hybrid with X25519
// (X-Wing) and ChaCha20-Poly1305 among them.

import (
	"bytes"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/mldsa"
	"crypto/mlkem"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha1"
	_ "crypto/sha256"
	"crypto/sha3"
	_ "crypto/sha512"
	"crypto/subtle"
	"crypto/x509"
	_ "embed"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/big"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

// cryptoKey is a CryptoKey's material. It's never changed: clones of a
// key, in other threads too, share it.
type cryptoKey struct {
	typ    string // secret, public, private
	name   string // its algorithm's name, as Web Crypto spells it
	hash   string // HMAC's and RSA's
	curve  string // EC's
	secret []byte // (a KEM's private key's seed, too)
	bits   int    // an HMAC key's length
	rsaPub *rsa.PublicKey
	rsaKey *rsa.PrivateKey
	ecPub  *ecdsa.PublicKey
	ecKey  *ecdsa.PrivateKey
	edPub  ed25519.PublicKey
	edKey  ed25519.PrivateKey
	xPub   *ecdh.PublicKey
	xKey   *ecdh.PrivateKey
	mlPub  *mldsa.PublicKey
	mlKey  *mldsa.PrivateKey
	kemPub []byte
}

// cryptoErr rejects an operation with a DOMException of that name (or a
// TypeError).
type cryptoErr struct{ name, msg string }

func cfail(name, f string, a ...any) { panic(&cryptoErr{name, fmt.Sprintf(f, a...)}) }

// badData and badOp fail as Chrome does when the cryptography does: it
// doesn't say why.
func badData(err error) {
	if err != nil {
		cfail("DataError", "")
	}
}

func badOp(err error) {
	if err != nil {
		cfail("OperationError", "")
	}
}

func badFormat() { cfail("NotSupportedError", "Unsupported import key format for algorithm") }

var b64u = base64.RawURLEncoding.Strict()

var cryptoHashes = map[string]crypto.Hash{"SHA-1": crypto.SHA1, "SHA-256": crypto.SHA256, "SHA-384": crypto.SHA384, "SHA-512": crypto.SHA512}

// algParams is an algorithm as the script passes it: its name and
// parameters read, and of the right types.
type algParams map[string]any

func (a algParams) name() string { return a.str("name") }

func (a algParams) str(k string) string { s, _ := a[k].(string); return s }

func (a algParams) hash() (string, crypto.Hash) {
	s := a.str("hash")
	h, ok := cryptoHashes[s]
	if !ok {
		cfail("NotSupportedError", "Algorithm: Unrecognized name")
	}
	return s, h
}

func (a algParams) bytes(k string) []byte { b, _ := bytesOf(a[k]); return b }

func (a algParams) num(k string) (int, bool) {
	switch v := a[k].(type) {
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	}
	return 0, false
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
	cfail("NotSupportedError", "Unrecognized namedCurve")
	return nil
}

// cryptoOp does operation op; args are what follow it in host.subtle. A
// cryptoErr is its failure.
func cryptoOp(op string, args []any) (v any, fail *cryptoErr) {
	defer func() {
		if x := recover(); x != nil {
			if ce, ok := x.(*cryptoErr); ok {
				fail = ce
				return
			}
			fail = &cryptoErr{"OperationError", ""} // (the cryptography's own refusals)
		}
	}()
	arg := func(i int) any {
		if i < len(args) {
			return args[i]
		}
		return nil
	}
	alg := func(i int) algParams { m, _ := arg(i).(map[string]any); return m }
	key := func(i int) *cryptoKey { k, _ := arg(i).(*cryptoKey); return k }
	data := func(i int) []byte { b, _ := bytesOf(arg(i)); return b }
	str := func(i int) string { s, _ := arg(i).(string); return s }
	switch op {
	case "digest":
		h := cryptoHashes[alg(0).name()]
		return hashed(h, data(1)), nil
	case "generateKey":
		return generateKey(alg(0)), nil
	case "importKey":
		if str(0) == "jwk" {
			return importJWK(alg(1), alg(2)), nil
		}
		return importKey(str(0), data(1), alg(2)), nil
	case "exportKey":
		if str(0) == "jwk" {
			return exportJWK(key(1)), nil
		}
		return exportKey(str(0), key(1)), nil
	case "publicKey":
		return key(0).public(), nil
	case "sign":
		return sign(alg(0), key(1), data(2)), nil
	case "verify":
		return verify(alg(0), key(1), data(2), data(3)), nil
	case "encrypt", "decrypt":
		return cipherOp(op == "encrypt", alg(0), key(1), data(2)), nil
	case "wrapKey":
		return kwWrap(key(1), data(2)), nil
	case "unwrapKey":
		return kwUnwrap(key(1), data(2)), nil
	case "deriveBits":
		n := -1
		if f, ok := (algParams{"n": arg(2)}).num("n"); ok {
			n = f
		}
		return deriveBits(alg(0), key(1), n), nil
	case "encapsulate":
		shared, sent := key(1).encapsulate()
		return [][]byte{shared, sent}, nil
	case "decapsulate":
		return key(1).decapsulate(data(2)), nil
	}
	return nil, &cryptoErr{"NotSupportedError", op}
}

// cryptoSlow says op may take long enough to be felt, and is to be done
// off the page's thread.
func cryptoSlow(op string, args []any) bool {
	for _, a := range args {
		switch a := a.(type) {
		case map[string]any:
			n := algParams(a).name()
			if op == "generateKey" && strings.HasPrefix(n, "RSA") || n == "PBKDF2" && op == "deriveBits" {
				return true
			}
		case *cryptoKey:
			if a.rsaKey != nil && op != "exportKey" {
				return true
			}
		default:
			if b, ok := bytesOf(a); ok && len(b) > 1<<20 {
				return true
			}
		}
	}
	return false
}

// ------------------------------------------------------------- keys --

func hmacLength(hash string) int { return cryptoHashes[hash].New().BlockSize() * 8 }

func aesLength(n int, err string) {
	if n != 128 && n != 192 && n != 256 {
		if err == "DataError" {
			cfail(err, "AES key data must be 128 or 256 bits")
		}
		cfail(err, "AES key length must be 128 or 256 bits")
	}
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// pair is a private key and its public key, the public one first.
func (k *cryptoKey) pair() []*cryptoKey { return []*cryptoKey{k.public(), k} }

// public is a private key's public key.
func (k *cryptoKey) public() *cryptoKey {
	p := *k
	p.typ, p.secret = "public", nil
	p.rsaKey, p.ecKey, p.edKey, p.xKey, p.mlKey = nil, nil, nil, nil, nil
	return &p
}

func generateKey(a algParams) []*cryptoKey {
	name := a.name()
	k := &cryptoKey{typ: "private", name: name}
	switch name {
	case "HMAC":
		k.typ = "secret"
		k.hash, _ = a.hash()
		n, ok := a.num("length")
		if !ok {
			n = hmacLength(k.hash)
		}
		if n <= 0 {
			cfail("OperationError", "HMAC key length must not be zero")
		}
		if n > 1<<27 {
			cfail("OperationError", "")
		}
		k.bits, k.secret = n, maskBits(randomBytes((n+7)/8), n)
		return []*cryptoKey{k}
	case "AES-GCM", "AES-CBC", "AES-CTR", "AES-KW":
		n, _ := a.num("length")
		aesLength(n, "OperationError")
		k.typ, k.secret = "secret", randomBytes(n/8)
		return []*cryptoKey{k}
	case "ChaCha20-Poly1305":
		k.typ, k.secret = "secret", randomBytes(chacha20poly1305.KeySize)
		return []*cryptoKey{k}
	case "RSASSA-PKCS1-v1_5", "RSA-PSS", "RSA-OAEP":
		k.hash, _ = a.hash()
		bits, _ := a.num("modulusLength")
		if bits < 256 || bits > 8192 || bits%8 != 0 {
			cfail("OperationError", "The modulus length must be a multiple of 8 bits and >= 256 and <= 8192")
		}
		var err error
		switch e := new(big.Int).SetBytes(a.bytes("publicExponent")); {
		case e.Cmp(big.NewInt(65537)) == 0:
			k.rsaKey, err = rsa.GenerateKey(rand.Reader, bits)
		case e.Cmp(big.NewInt(3)) == 0:
			k.rsaKey, err = rsaExp3(bits)
		default:
			cfail("OperationError", `The "publicExponent" must be either 3 or 65537`)
		}
		badOp(err)
		k.rsaPub = &k.rsaKey.PublicKey
	case "ECDSA", "ECDH":
		k.curve = a.str("namedCurve")
		var err error
		k.ecKey, err = ecdsa.GenerateKey(curveOf(k.curve), rand.Reader)
		badOp(err)
		k.ecPub = &k.ecKey.PublicKey
	case "Ed25519":
		k.edPub, k.edKey, _ = ed25519.GenerateKey(rand.Reader)
	case "X25519":
		var err error
		k.xKey, err = ecdh.X25519().GenerateKey(rand.Reader)
		badOp(err)
		k.xPub = k.xKey.PublicKey()
	default:
		if n := seedSize(name); n > 0 {
			return seeded(name, randomBytes(n)).pair()
		}
		cfail("NotSupportedError", "%s: Unsupported operation: generateKey", name)
	}
	return k.pair()
}

// rsaExp3 is a key with the public exponent 3, which Go's own generator
// doesn't make.
func rsaExp3(bits int) (*rsa.PrivateKey, error) {
	e, one := big.NewInt(3), big.NewInt(1)
	prime := func(bits int) (*big.Int, error) {
		for {
			p, err := rand.Prime(rand.Reader, bits)
			// (p-1 and 3 to have no common factor)
			if err != nil || new(big.Int).Mod(p, e).Cmp(one) != 0 {
				return p, err
			}
		}
	}
	for {
		p, err := prime(bits - bits/2)
		if err != nil {
			return nil, err
		}
		q, err := prime(bits / 2)
		if err != nil {
			return nil, err
		}
		n := new(big.Int).Mul(p, q)
		if n.BitLen() != bits || p.Cmp(q) == 0 {
			continue
		}
		phi := new(big.Int).Mul(new(big.Int).Sub(p, one), new(big.Int).Sub(q, one))
		k := &rsa.PrivateKey{PublicKey: rsa.PublicKey{N: n, E: 3}, D: new(big.Int).ModInverse(e, phi), Primes: []*big.Int{p, q}}
		k.Precompute()
		return k, k.Validate()
	}
}

// maskBits clears the bits past n of the last byte.
func maskBits(b []byte, n int) []byte {
	if n%8 != 0 && len(b) > 0 {
		b[len(b)-1] &= 0xff << (8 - n%8)
	}
	return b
}

var mldsaParams = map[string]mldsa.Parameters{"ML-DSA-44": mldsa.MLDSA44(), "ML-DSA-65": mldsa.MLDSA65(), "ML-DSA-87": mldsa.MLDSA87()}

// kemOIDs are the KEMs with SPKI and PKCS#8 forms (RFC 9935).
var kemOIDs = map[string]asn1.ObjectIdentifier{
	"ML-KEM-768":  {2, 16, 840, 1, 101, 3, 4, 4, 2},
	"ML-KEM-1024": {2, 16, 840, 1, 101, 3, 4, 4, 3},
}

// seedSize is the size of the seed that's a post-quantum algorithm's
// private key (0: name isn't one).
func seedSize(name string) int {
	switch name {
	case "ML-KEM-768", "ML-KEM-1024":
		return mlkem.SeedSize
	case "MLKEM768-X25519":
		return 32
	}
	if _, ok := mldsaParams[name]; ok {
		return mldsa.PrivateKeySize
	}
	return 0
}

// seeded is the private key that a seed makes.
func seeded(name string, seed []byte) *cryptoKey {
	if len(seed) != seedSize(name) {
		cfail("DataError", "")
	}
	k := &cryptoKey{typ: "private", name: name, secret: seed}
	if p, ok := mldsaParams[name]; ok {
		var err error
		k.mlKey, err = mldsa.NewPrivateKey(p, seed)
		badData(err)
		k.mlPub = k.mlKey.PublicKey()
		return k
	}
	switch name {
	case "ML-KEM-768":
		dk, err := mlkem.NewDecapsulationKey768(seed)
		badData(err)
		k.kemPub = dk.EncapsulationKey().Bytes()
	case "ML-KEM-1024":
		dk, err := mlkem.NewDecapsulationKey1024(seed)
		badData(err)
		k.kemPub = dk.EncapsulationKey().Bytes()
	default:
		dk, x := xwingKeys(seed)
		k.kemPub = append(dk.EncapsulationKey().Bytes(), x.PublicKey().Bytes()...)
	}
	return k
}

// rawPublic is a post-quantum public key of its bytes.
func rawPublic(name string, b []byte) *cryptoKey {
	k := &cryptoKey{typ: "public", name: name}
	var err error
	if p, ok := mldsaParams[name]; ok {
		k.mlPub, err = mldsa.NewPublicKey(p, b)
		badData(err)
		return k
	}
	switch name {
	case "ML-KEM-768":
		_, err = mlkem.NewEncapsulationKey768(b)
	case "ML-KEM-1024":
		_, err = mlkem.NewEncapsulationKey1024(b)
	default:
		if len(b) != mlkem.EncapsulationKeySize768+32 {
			cfail("DataError", "")
		}
		_, err = mlkem.NewEncapsulationKey768(b[:mlkem.EncapsulationKeySize768])
	}
	badData(err)
	k.kemPub = b
	return k
}

// xwingKeys are the two keys an X-Wing seed makes
// (draft-connolly-cfrg-xwing-kem).
func xwingKeys(seed []byte) (*mlkem.DecapsulationKey768, *ecdh.PrivateKey) {
	b := sha3.SumSHAKE256(seed, mlkem.SeedSize+32)
	dk, err := mlkem.NewDecapsulationKey768(b[:mlkem.SeedSize])
	badOp(err)
	x, err := ecdh.X25519().NewPrivateKey(b[mlkem.SeedSize:])
	badOp(err)
	return dk, x
}

// xwingSecret combines the two shared secrets.
func xwingSecret(ssM, ssX, ctX, pkX []byte) []byte {
	h := sha3.New256()
	for _, b := range [][]byte{ssM, ssX, ctX, pkX, []byte(`\.//^\`)} {
		h.Write(b)
	}
	return h.Sum(nil)
}

func (k *cryptoKey) encapsulate() (shared, sent []byte) {
	switch k.name {
	case "ML-KEM-768":
		ek, err := mlkem.NewEncapsulationKey768(k.kemPub)
		badOp(err)
		return ek.Encapsulate()
	case "ML-KEM-1024":
		ek, err := mlkem.NewEncapsulationKey1024(k.kemPub)
		badOp(err)
		return ek.Encapsulate()
	}
	ek, err := mlkem.NewEncapsulationKey768(k.kemPub[:mlkem.EncapsulationKeySize768])
	badOp(err)
	pkX := k.kemPub[mlkem.EncapsulationKeySize768:]
	to, err := ecdh.X25519().NewPublicKey(pkX)
	badOp(err)
	x, err := ecdh.X25519().GenerateKey(rand.Reader)
	badOp(err)
	ssX, err := x.ECDH(to)
	badOp(err)
	ssM, ctM := ek.Encapsulate()
	ctX := x.PublicKey().Bytes()
	return xwingSecret(ssM, ssX, ctX, pkX), append(ctM, ctX...)
}

func (k *cryptoKey) decapsulate(sent []byte) []byte {
	var shared []byte
	var err error
	switch k.name {
	case "ML-KEM-768":
		dk, e := mlkem.NewDecapsulationKey768(k.secret)
		badOp(e)
		shared, err = dk.Decapsulate(sent)
	case "ML-KEM-1024":
		dk, e := mlkem.NewDecapsulationKey1024(k.secret)
		badOp(e)
		shared, err = dk.Decapsulate(sent)
	default:
		if len(sent) != mlkem.CiphertextSize768+32 {
			cfail("OperationError", "")
		}
		dk, x := xwingKeys(k.secret)
		ctX := sent[mlkem.CiphertextSize768:]
		from, e := ecdh.X25519().NewPublicKey(ctX)
		badOp(e)
		ssX, e := x.ECDH(from)
		badOp(e)
		ssM, e := dk.Decapsulate(sent[:mlkem.CiphertextSize768])
		badOp(e)
		return xwingSecret(ssM, ssX, ctX, x.PublicKey().Bytes())
	}
	badOp(err)
	return shared
}

// ----------------------------------------------- importing keys --

// spki is a SubjectPublicKeyInfo, and pkcs8 a PrivateKeyInfo.
type spki struct {
	Algorithm keyAlgorithm
	Key       asn1.BitString
}

type keyAlgorithm struct {
	OID    asn1.ObjectIdentifier
	Params asn1.RawValue `asn1:"optional"`
}

type pkcs8 struct {
	Version   int
	Algorithm keyAlgorithm
	Key       []byte
	Rest      []asn1.RawValue `asn1:"optional,tag:0"`
}

var (
	oidEC     = asn1.ObjectIdentifier{1, 2, 840, 10045, 2, 1}
	oidCurves = map[string]asn1.ObjectIdentifier{
		"P-256": {1, 2, 840, 10045, 3, 1, 7},
		"P-384": {1, 3, 132, 0, 34},
		"P-521": {1, 3, 132, 0, 35},
	}
)

func importKey(format string, b []byte, a algParams) *cryptoKey {
	name := a.name()
	k := &cryptoKey{typ: "secret", name: name, secret: b}
	switch name {
	case "HMAC":
		if format != "raw" {
			badFormat()
		}
		k.hash, _ = a.hash()
		if len(b) == 0 {
			cfail("DataError", "HMAC key data must not be empty")
		}
		k.bits = len(b) * 8
		if n, ok := a.num("length"); ok {
			if n > k.bits || n <= k.bits-8 {
				cfail("DataError", "The optional HMAC key length must be shorter than the key data, and by no more than 7 bits.")
			}
			k.bits = n
			maskBits(b, n)
		}
		return k
	case "AES-GCM", "AES-CBC", "AES-CTR", "AES-KW":
		if format != "raw" {
			badFormat()
		}
		aesLength(len(b)*8, "DataError")
		return k
	case "ChaCha20-Poly1305":
		if format != "raw-secret" {
			badFormat()
		}
		if len(b) != chacha20poly1305.KeySize {
			cfail("DataError", "ChaCha20-Poly1305 key data must be 256 bits")
		}
		return k
	case "HKDF", "PBKDF2":
		if format != "raw" {
			badFormat()
		}
		return k
	}
	k.typ, k.secret = "public", nil
	if n := seedSize(name); n > 0 {
		oid, listed := kemOIDs[name]
		_, sig := mldsaParams[name]
		switch {
		case format == "raw-public":
			return rawPublic(name, b)
		case format == "raw-seed":
			return seeded(name, b)
		case format == "spki" && sig:
			pub, err := x509.ParsePKIXPublicKey(b)
			badData(err)
			p, ok := pub.(*mldsa.PublicKey)
			if !ok || p.Parameters() != mldsaParams[name] {
				cfail("DataError", "")
			}
			return rawPublic(name, p.Bytes())
		case format == "spki" && listed:
			var s spki
			rest, err := asn1.Unmarshal(b, &s)
			badData(err)
			if len(rest) > 0 || !s.Algorithm.OID.Equal(oid) || len(s.Algorithm.Params.FullBytes) > 0 || s.Key.BitLength%8 != 0 {
				cfail("DataError", "")
			}
			return rawPublic(name, s.Key.Bytes)
		case format == "pkcs8" && (sig || listed):
			if sig {
				oid = mldsaOID(name)
			}
			var p pkcs8
			rest, err := asn1.Unmarshal(b, &p)
			badData(err)
			if len(rest) > 0 || p.Version != 0 || !p.Algorithm.OID.Equal(oid) || len(p.Algorithm.Params.FullBytes) > 0 {
				cfail("DataError", "")
			}
			// (the seed alone, [0] IMPLICIT; expanded keys aren't taken)
			var seed asn1.RawValue
			rest, err = asn1.Unmarshal(p.Key, &seed)
			badData(err)
			if len(rest) > 0 || seed.Class != asn1.ClassContextSpecific || seed.Tag != 0 || seed.IsCompound {
				cfail("NotSupportedError", "")
			}
			return seeded(name, seed.Bytes)
		}
		badFormat()
	}
	switch format {
	case "raw":
		var err error
		switch name {
		case "ECDSA", "ECDH":
			k.curve = a.str("namedCurve")
			k.ecPub = ecPoint(curveOf(k.curve), b)
		case "Ed25519":
			if len(b) != ed25519.PublicKeySize {
				cfail("DataError", "Ed25519 key data must be 256 bits")
			}
			k.edPub = b
		case "X25519":
			if len(b) != 32 {
				cfail("DataError", "X25519 key data must be 256 bits")
			}
			k.xPub, err = ecdh.X25519().NewPublicKey(b)
			badData(err)
		default:
			badFormat()
		}
		return k
	case "spki":
		if name == "ECDSA" || name == "ECDH" {
			// (Go's own parser takes no compressed points)
			k.curve = a.str("namedCurve")
			c := curveOf(k.curve)
			var s spki
			rest, err := asn1.Unmarshal(b, &s)
			badData(err)
			var oid asn1.ObjectIdentifier
			_, err = asn1.Unmarshal(s.Algorithm.Params.FullBytes, &oid)
			badData(err)
			if len(rest) > 0 || !s.Algorithm.OID.Equal(oidEC) || !oid.Equal(oidCurves[k.curve]) || s.Key.BitLength%8 != 0 {
				cfail("DataError", "")
			}
			k.ecPub = ecPoint(c, s.Key.Bytes)
			return k
		}
		pub, err := x509.ParsePKIXPublicKey(b)
		badData(err)
		return asymmetric(a, pub, nil)
	case "pkcs8":
		priv, err := x509.ParsePKCS8PrivateKey(b)
		badData(err)
		return asymmetric(a, nil, priv)
	}
	badFormat()
	return nil
}

func mldsaOID(name string) asn1.ObjectIdentifier {
	return asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 3, map[string]int{"ML-DSA-44": 17, "ML-DSA-65": 18, "ML-DSA-87": 19}[name]}
}

// ecPoint is the key of a point's bytes, compressed or not.
func ecPoint(c elliptic.Curve, b []byte) *ecdsa.PublicKey {
	if len(b) > 0 && (b[0] == 2 || b[0] == 3) {
		x, y := elliptic.UnmarshalCompressed(c, b)
		if x == nil {
			cfail("DataError", "")
		}
		n := (c.Params().BitSize + 7) / 8
		full := make([]byte, 1+2*n)
		full[0] = 4
		x.FillBytes(full[1 : 1+n])
		y.FillBytes(full[1+n:])
		b = full
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(c, b)
	badData(err)
	return pub
}

// asymmetric makes a key of a parsed public or private key, which must
// suit the algorithm.
func asymmetric(a algParams, pub, priv any) *cryptoKey {
	name := a.name()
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
		k.curve = a.str("namedCurve")
		if p, ok := priv.(*ecdsa.PrivateKey); ok && p.Curve == curveOf(k.curve) {
			k.ecKey, k.ecPub = p, &p.PublicKey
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
	case "X25519":
		if p, ok := priv.(*ecdh.PrivateKey); ok && p.Curve() == ecdh.X25519() {
			k.xKey, k.xPub = p, p.PublicKey()
		} else if p, ok := pub.(*ecdh.PublicKey); ok && p.Curve() == ecdh.X25519() {
			k.xPub = p
		}
		if k.xPub != nil {
			return k
		}
	}
	cfail("DataError", "")
	return nil
}

// importJWK makes a key of a JWK, whose kty, use, key_ops and ext the
// script has checked.
func importJWK(j, a algParams) *cryptoKey {
	name := a.name()
	field := func(k string) []byte {
		s, ok := j[k].(string)
		if !ok {
			cfail("DataError", `The required JWK member "%s" was missing`, k)
		}
		b, err := b64u.DecodeString(s)
		if err != nil || strings.ContainsAny(s, "\r\n") {
			cfail("DataError", `The JWK member "%s" could not be base64url decoded or contained padding`, k)
		}
		return b
	}
	has := func(k string) bool { _, ok := j[k].(string); return ok }
	alg, given := j["alg"].(string)
	badAlg := func() {
		cfail("DataError", `The JWK "alg" member was inconsistent with that specified by the Web Crypto call`)
	}
	// sized is a member that's n bytes.
	sized := func(k string, n int) []byte {
		b := field(k)
		if len(b) != n {
			cfail("DataError", `The JWK's "%s" member defines an octet string of length %d bytes but should be %d`, k, len(b), n)
		}
		return b
	}
	crv := func(want string) {
		if s, ok := j["crv"].(string); !ok {
			cfail("DataError", `The required JWK member "crv" was missing`)
		} else if s != want {
			cfail("DataError", `The JWK's "crv" member specifies a different curve than requested`)
		}
	}
	switch name {
	case "HMAC":
		hn, _ := a.hash()
		if given && alg != "HS"+strings.TrimPrefix(hn, "SHA-") {
			badAlg()
		}
		return importKey("raw", field("k"), a)
	case "AES-GCM", "AES-CBC", "AES-CTR", "AES-KW":
		suffix := strings.TrimPrefix(name, "AES-")
		if given && alg != "A128"+suffix && alg != "A192"+suffix && alg != "A256"+suffix {
			badAlg()
		}
		k := importKey("raw", field("k"), a)
		if given && alg != jwkAlg(k) {
			cfail("DataError", `The JWK "k" member did not include the right length of key data for the given algorithm.`)
		}
		return k
	case "ChaCha20-Poly1305":
		if given && alg != "C20P" {
			badAlg()
		}
		return importKey("raw-secret", field("k"), a)
	case "RSASSA-PKCS1-v1_5", "RSA-PSS", "RSA-OAEP":
		hn, _ := a.hash()
		if given && alg != jwkAlg(&cryptoKey{name: name, hash: hn}) {
			badAlg()
		}
		num := func(k string) *big.Int {
			b := field(k)
			if len(b) == 0 {
				cfail("DataError", `The JWK "%s" member was empty.`, k)
			}
			if b[0] == 0 {
				cfail("DataError", `The JWK "%s" member contained a leading zero.`, k)
			}
			return new(big.Int).SetBytes(b)
		}
		n, e := num("n"), num("e")
		if !e.IsInt64() || e.Int64() > 1<<31-1 {
			cfail("DataError", "")
		}
		pub := &rsa.PublicKey{N: n, E: int(e.Int64())}
		if !has("d") {
			return asymmetric(a, pub, nil)
		}
		priv := &rsa.PrivateKey{PublicKey: *pub, D: num("d"), Primes: []*big.Int{num("p"), num("q")}}
		dp, dq, qi := num("dp"), num("dq"), num("qi")
		badData(priv.Validate())
		priv.Precompute()
		if c := priv.Precomputed; c.Dp.Cmp(dp) != 0 || c.Dq.Cmp(dq) != 0 || c.Qinv.Cmp(qi) != 0 {
			cfail("DataError", "")
		}
		return asymmetric(a, nil, priv)
	case "ECDSA", "ECDH":
		curve := a.str("namedCurve")
		c := curveOf(curve)
		crv(curve)
		if name == "ECDSA" && given && alg != map[string]string{"P-256": "ES256", "P-384": "ES384", "P-521": "ES512"}[curve] {
			badAlg()
		}
		n := (c.Params().BitSize + 7) / 8
		pub := ecPoint(c, append(append([]byte{4}, sized("x", n)...), sized("y", n)...))
		k := &cryptoKey{typ: "public", name: name, curve: curve, ecPub: pub}
		if has("d") {
			priv, err := ecdsa.ParseRawPrivateKey(c, sized("d", n))
			badData(err)
			if !priv.PublicKey.Equal(pub) {
				cfail("DataError", "")
			}
			k.typ, k.ecKey = "private", priv
		}
		return k
	case "Ed25519", "X25519":
		crv(name)
		if name == "Ed25519" && given && alg != "Ed25519" && alg != "EdDSA" {
			badAlg()
		}
		x := sized("x", 32)
		if !has("d") {
			return importKey("raw", x, a)
		}
		var k *cryptoKey
		if d := sized("d", 32); name == "Ed25519" {
			k = asymmetric(a, nil, ed25519.NewKeyFromSeed(d))
			if !bytes.Equal(k.edPub, x) {
				cfail("DataError", "")
			}
		} else {
			priv, err := ecdh.X25519().NewPrivateKey(d)
			badData(err)
			k = asymmetric(a, nil, priv)
			if !bytes.Equal(k.xPub.Bytes(), x) {
				cfail("DataError", "")
			}
		}
		return k
	}
	// The post-quantum ones: AKP, whose alg says which.
	if !given {
		cfail("DataError", `The required JWK member "alg" was missing`)
	}
	if alg != name {
		badAlg()
	}
	pub := rawPublic(name, field("pub"))
	if !has("priv") {
		return pub
	}
	k := seeded(name, field("priv"))
	if !bytes.Equal(exportKey("raw-public", k.public()), exportKey("raw-public", pub)) {
		cfail("DataError", "")
	}
	return k
}

// ----------------------------------------------- exporting keys --

func exportKey(format string, k *cryptoKey) []byte {
	unsupported := func() { cfail("NotSupportedError", "Unsupported export key format for algorithm") }
	is := func(typ string) {
		if k.typ != typ {
			cfail("InvalidAccessError", "The key is not of the expected type")
		}
	}
	out := func(b []byte, err error) []byte { badOp(err); return b }
	if k.typ == "secret" {
		if k.name == "ChaCha20-Poly1305" && format != "raw-secret" || k.name != "ChaCha20-Poly1305" && format != "raw" {
			unsupported()
		}
		return bytes.Clone(k.secret)
	}
	if seedSize(k.name) > 0 {
		oid, listed := kemOIDs[k.name]
		pub := k.kemPub
		if k.mlPub != nil {
			oid, listed, pub = mldsaOID(k.name), true, k.mlPub.Bytes()
		}
		switch {
		case format == "raw-public":
			is("public")
			return bytes.Clone(pub)
		case format == "raw-seed":
			is("private")
			return bytes.Clone(k.secret)
		case format == "spki" && listed:
			is("public")
			return out(asn1.Marshal(spki{keyAlgorithm{OID: oid}, asn1.BitString{Bytes: pub, BitLength: len(pub) * 8}}))
		case format == "pkcs8" && listed:
			is("private")
			seed := append([]byte{0x80, byte(len(k.secret))}, k.secret...)
			return out(asn1.Marshal(struct {
				Version   int
				Algorithm keyAlgorithm
				Key       []byte
			}{0, keyAlgorithm{OID: oid}, seed}))
		}
		unsupported()
	}
	switch format {
	case "raw":
		if k.rsaPub != nil {
			unsupported()
		}
		is("public")
		switch {
		case k.ecPub != nil:
			return out(k.ecPub.Bytes())
		case k.xPub != nil:
			return k.xPub.Bytes()
		}
		return bytes.Clone(k.edPub)
	case "spki":
		is("public")
		var pub any = k.rsaPub
		switch {
		case k.ecPub != nil:
			pub = k.ecPub
		case k.edPub != nil:
			pub = k.edPub
		case k.xPub != nil:
			pub = k.xPub
		}
		return out(x509.MarshalPKIXPublicKey(pub))
	case "pkcs8":
		is("private")
		var priv any = k.rsaKey
		switch {
		case k.ecKey != nil:
			priv = k.ecKey
		case k.edKey != nil:
			priv = k.edKey
		case k.xKey != nil:
			priv = k.xKey
		}
		return out(x509.MarshalPKCS8PrivateKey(priv))
	}
	unsupported()
	return nil
}

// jwkAlg is a key's JWK "alg", if it has one.
func jwkAlg(k *cryptoKey) string {
	bits := func(h string) string { return strings.TrimPrefix(h, "SHA-") }
	switch k.name {
	case "HMAC":
		return "HS" + bits(k.hash)
	case "AES-GCM", "AES-CBC", "AES-CTR", "AES-KW":
		return fmt.Sprintf("A%d%s", len(k.secret)*8, strings.TrimPrefix(k.name, "AES-"))
	case "ChaCha20-Poly1305":
		return "C20P"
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
	if seedSize(k.name) > 0 {
		return k.name
	}
	return ""
}

func exportJWK(k *cryptoKey) map[string]any {
	j := map[string]any{}
	if a := jwkAlg(k); a != "" {
		j["alg"] = a
	}
	b64 := b64u.EncodeToString
	switch {
	case k.typ == "secret":
		j["kty"], j["k"] = "oct", b64(k.secret)
	case k.rsaPub != nil:
		j["kty"], j["n"], j["e"] = "RSA", b64(k.rsaPub.N.Bytes()), b64(big.NewInt(int64(k.rsaPub.E)).Bytes())
		if p := k.rsaKey; p != nil && len(p.Primes) == 2 {
			p.Precompute()
			j["d"], j["p"], j["q"] = b64(p.D.Bytes()), b64(p.Primes[0].Bytes()), b64(p.Primes[1].Bytes())
			j["dp"], j["dq"], j["qi"] = b64(p.Precomputed.Dp.Bytes()), b64(p.Precomputed.Dq.Bytes()), b64(p.Precomputed.Qinv.Bytes())
		}
	case k.ecPub != nil:
		pt, _ := k.ecPub.Bytes()
		n := (len(pt) - 1) / 2
		j["kty"], j["crv"], j["x"], j["y"] = "EC", k.curve, b64(pt[1:1+n]), b64(pt[1+n:])
		if k.ecKey != nil {
			d, _ := k.ecKey.Bytes()
			j["d"] = b64(d)
		}
	case k.edPub != nil:
		j["kty"], j["crv"], j["x"] = "OKP", "Ed25519", b64(k.edPub)
		if k.edKey != nil {
			j["d"] = b64(k.edKey.Seed())
		}
	case k.xPub != nil:
		j["kty"], j["crv"], j["x"] = "OKP", "X25519", b64(k.xPub.Bytes())
		if k.xKey != nil {
			j["d"] = b64(k.xKey.Bytes())
		}
	default:
		j["kty"], j["pub"] = "AKP", b64(exportKey("raw-public", k.public()))
		if k.typ == "private" {
			j["priv"] = b64(k.secret)
		}
	}
	return j
}

// ------------------------------------------------------ operations --

func hashed(h crypto.Hash, data []byte) []byte {
	hh := h.New()
	hh.Write(data)
	return hh.Sum(nil)
}

// keyType fails if k isn't the half of a pair an operation needs.
func keyType(k *cryptoKey, typ string) {
	if k.typ != typ {
		cfail("InvalidAccessError", "The key is not of the expected type")
	}
}

func sign(a algParams, k *cryptoKey, data []byte) []byte {
	if k.name != "HMAC" {
		keyType(k, "private")
	}
	switch k.name {
	case "HMAC":
		m := hmac.New(cryptoHashes[k.hash].New, k.secret)
		m.Write(data)
		return m.Sum(nil)
	case "RSASSA-PKCS1-v1_5":
		h := cryptoHashes[k.hash]
		sig, err := rsa.SignPKCS1v15(nil, k.rsaKey, h, hashed(h, data))
		badOp(err)
		return sig
	case "RSA-PSS":
		h := cryptoHashes[k.hash]
		salt, _ := a.num("saltLength")
		if salt == 0 {
			// (0 is "as long as fits" to Go)
			return pssNoSalt(k.rsaKey, h, hashed(h, data))
		}
		sig, err := rsa.SignPSS(rand.Reader, k.rsaKey, h, hashed(h, data), &rsa.PSSOptions{SaltLength: salt})
		badOp(err)
		return sig
	case "ECDSA":
		_, h := a.hash()
		r, s, err := ecdsa.Sign(rand.Reader, k.ecKey, hashed(h, data))
		badOp(err)
		n := (k.ecKey.Curve.Params().BitSize + 7) / 8
		sig := make([]byte, 2*n) // IEEE P1363: r then s
		r.FillBytes(sig[:n])
		s.FillBytes(sig[n:])
		return sig
	case "Ed25519":
		return ed25519.Sign(k.edKey, data)
	}
	sig, err := k.mlKey.Sign(rand.Reader, data, &mldsa.Options{Context: mlContext(a)})
	badOp(err)
	return sig
}

// mlContext is ML-DSA's context.
func mlContext(a algParams) string {
	c := a.bytes("context")
	if len(c) > 255 {
		cfail("OperationError", "")
	}
	return string(c)
}

// pssBare is what a signature of sum with a salt of no bytes holds:
// EMSA-PSS (RFC 8017 9.1.1), always the same.
func pssBare(n *big.Int, h crypto.Hash, sum []byte) *big.Int {
	emBits := n.BitLen() - 1
	emLen := (emBits + 7) / 8
	if emLen < h.Size()+2 {
		cfail("OperationError", "")
	}
	hh := h.New()
	hh.Write(make([]byte, 8))
	hh.Write(sum)
	mark := hh.Sum(nil)
	em := make([]byte, emLen)
	db := em[:emLen-h.Size()-1]
	db[len(db)-1] = 1
	for i, off := uint32(0), 0; off < len(db); i++ { // (MGF1)
		hh.Reset()
		hh.Write(mark)
		hh.Write(binary.BigEndian.AppendUint32(nil, i))
		for _, x := range hh.Sum(nil) {
			if off < len(db) {
				db[off] ^= x
				off++
			}
		}
	}
	db[0] &= 0xff >> (8*emLen - emBits)
	copy(em[len(db):], mark)
	em[emLen-1] = 0xbc
	return new(big.Int).SetBytes(em)
}

func pssNoSalt(k *rsa.PrivateKey, h crypto.Hash, sum []byte) []byte {
	c := pssBare(k.N, h, sum)
	// (blinded, as the exponentiation isn't constant-time)
	r, err := rand.Int(rand.Reader, k.N)
	badOp(err)
	inv := new(big.Int).ModInverse(r, k.N)
	if inv == nil {
		cfail("OperationError", "")
	}
	c.Mul(c, new(big.Int).Exp(r, big.NewInt(int64(k.E)), k.N)).Mod(c, k.N)
	c.Exp(c, k.D, k.N).Mul(c, inv).Mod(c, k.N)
	return c.FillBytes(make([]byte, k.Size()))
}

func verify(a algParams, k *cryptoKey, sig, data []byte) bool {
	if k.name != "HMAC" {
		keyType(k, "public")
	}
	switch k.name {
	case "HMAC":
		return subtle.ConstantTimeCompare(sign(a, k, data), sig) == 1
	case "RSASSA-PKCS1-v1_5":
		h := cryptoHashes[k.hash]
		return rsa.VerifyPKCS1v15(k.rsaPub, h, hashed(h, data), sig) == nil
	case "RSA-PSS":
		h := cryptoHashes[k.hash]
		salt, _ := a.num("saltLength")
		if salt == 0 {
			// (0 is "any length" to Go)
			c := new(big.Int).SetBytes(sig)
			if len(sig) != k.rsaPub.Size() || c.Cmp(k.rsaPub.N) >= 0 {
				return false
			}
			c.Exp(c, big.NewInt(int64(k.rsaPub.E)), k.rsaPub.N)
			return c.Cmp(pssBare(k.rsaPub.N, h, hashed(h, data))) == 0
		}
		return rsa.VerifyPSS(k.rsaPub, h, hashed(h, data), sig, &rsa.PSSOptions{SaltLength: salt}) == nil
	case "ECDSA":
		_, h := a.hash()
		n := (k.ecPub.Curve.Params().BitSize + 7) / 8
		if len(sig) != 2*n {
			return false
		}
		r, s := new(big.Int).SetBytes(sig[:n]), new(big.Int).SetBytes(sig[n:])
		return ecdsa.Verify(k.ecPub, hashed(h, data), r, s)
	case "Ed25519":
		return ed25519.Verify(k.edPub, data, sig)
	}
	return mldsa.Verify(k.mlPub, data, sig, &mldsa.Options{Context: mlContext(a)}) == nil
}

func cipherOp(enc bool, a algParams, k *cryptoKey, data []byte) []byte {
	block16 := func(b []byte, what string) {
		if len(b) != aes.BlockSize {
			cfail("OperationError", `The "%s" has an unexpected length -- must be 16 bytes`, what)
		}
	}
	switch k.name {
	case "AES-GCM", "ChaCha20-Poly1305":
		iv, tag := a.bytes("iv"), 128
		if n, ok := a.num("tagLength"); ok {
			tag = n
		}
		var g cipher.AEAD
		var err error
		if k.name == "AES-GCM" {
			switch tag {
			case 32, 64, 96, 104, 112, 120, 128:
			default:
				cfail("OperationError", "The tag length is invalid: Must be 32, 64, 96, 104, 112, 120, or 128 bits")
			}
			if len(iv) == 0 {
				cfail("OperationError", "")
			}
			block, e := aes.NewCipher(k.secret)
			badOp(e)
			g, err = cipher.NewGCMWithNonceSize(block, len(iv))
		} else {
			if tag != 128 {
				cfail("OperationError", "The tag length is invalid: Must be 128 bits")
			}
			if len(iv) != chacha20poly1305.NonceSize {
				cfail("OperationError", `The "iv" has an unexpected length -- must be 12 bytes`)
			}
			g, err = chacha20poly1305.New(k.secret)
		}
		badOp(err)
		tag /= 8
		ad := a.bytes("additionalData")
		if enc {
			out := g.Seal(nil, iv, data, ad)
			return out[:len(data)+tag] // (a short tag is the start of the whole one)
		}
		if len(data) < tag {
			cfail("OperationError", "The provided data is too small")
		}
		if tag == 16 {
			out, err := g.Open(nil, iv, data, ad)
			badOp(err)
			return out
		}
		// (a tag shorter than Go checks: sealing the data again gives
		// back what it was, and that sealed the tag it should have)
		n := len(data) - tag
		out := g.Seal(nil, iv, data[:n], ad)[:n]
		if subtle.ConstantTimeCompare(g.Seal(nil, iv, out, ad)[n:n+tag], data[n:]) != 1 {
			cfail("OperationError", "")
		}
		return out
	case "AES-CBC":
		block, err := aes.NewCipher(k.secret)
		badOp(err)
		iv := a.bytes("iv")
		block16(iv, "iv")
		if enc {
			pad := aes.BlockSize - len(data)%aes.BlockSize
			in := append(bytes.Clone(data), bytes.Repeat([]byte{byte(pad)}, pad)...)
			cipher.NewCBCEncrypter(block, iv).CryptBlocks(in, in)
			return in
		}
		if len(data) == 0 || len(data)%aes.BlockSize != 0 {
			cfail("OperationError", "")
		}
		out := make([]byte, len(data))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
		pad := int(out[len(out)-1])
		if pad == 0 || pad > aes.BlockSize || !bytes.Equal(out[len(out)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
			cfail("OperationError", "")
		}
		return out[:len(out)-pad]
	case "AES-CTR":
		block, err := aes.NewCipher(k.secret)
		badOp(err)
		ctr := a.bytes("counter")
		block16(ctr, "counter")
		n, _ := a.num("length")
		if n < 1 || n > 128 {
			cfail("OperationError", `The "length" member must be >= 1 and <= 128`)
		}
		// Only the counter's low n bits count, and wrap around.
		mask := new(big.Int).Lsh(big.NewInt(1), uint(n))
		at := new(big.Int).SetBytes(ctr)
		low := new(big.Int).Mod(at, mask)
		blocks := big.NewInt(int64((len(data) + aes.BlockSize - 1) / aes.BlockSize))
		if blocks.Cmp(mask) > 0 {
			cfail("DataError", "The input is too large for the counter length.")
		}
		out := make([]byte, len(data))
		first := len(data)
		if left := new(big.Int).Sub(mask, low); left.Cmp(blocks) < 0 {
			first = int(left.Int64()) * aes.BlockSize
		}
		cipher.NewCTR(block, ctr).XORKeyStream(out[:first], data[:first])
		if first < len(data) {
			at.Sub(at, low).FillBytes(ctr)
			cipher.NewCTR(block, ctr).XORKeyStream(out[first:], data[first:])
		}
		return out
	}
	// RSA-OAEP
	h, label := cryptoHashes[k.hash], a.bytes("label")
	if enc {
		keyType(k, "public")
		out, err := rsa.EncryptOAEP(h.New(), rand.Reader, k.rsaPub, data, label)
		badOp(err)
		return out
	}
	keyType(k, "private")
	out, err := rsa.DecryptOAEP(h.New(), nil, k.rsaKey, data, label)
	badOp(err)
	return out
}

// kwIV is AES-KW's check (RFC 3394).
var kwIV = bytes.Repeat([]byte{0xa6}, 8)

func kwWrap(k *cryptoKey, data []byte) []byte {
	if len(data) < 16 {
		cfail("OperationError", "The provided data is too small")
	}
	if len(data)%8 != 0 {
		cfail("OperationError", "The AES-KW input data length is invalid: not a multiple of 8 bytes")
	}
	block, err := aes.NewCipher(k.secret)
	badOp(err)
	out := append(bytes.Clone(kwIV), data...)
	n := len(data) / 8
	var b [16]byte
	copy(b[:8], kwIV)
	for t := 1; t <= 6*n; t++ {
		r := out[8*((t-1)%n+1):][:8]
		copy(b[8:], r)
		block.Encrypt(b[:], b[:])
		copy(r, b[8:])
		binary.BigEndian.PutUint64(b[:8], binary.BigEndian.Uint64(b[:8])^uint64(t))
	}
	copy(out, b[:8])
	return out
}

func kwUnwrap(k *cryptoKey, data []byte) []byte {
	if len(data) < 24 {
		cfail("OperationError", "The provided data is too small")
	}
	if len(data)%8 != 0 {
		cfail("OperationError", "The AES-KW input data length is invalid: not a multiple of 8 bytes")
	}
	block, err := aes.NewCipher(k.secret)
	badOp(err)
	out := bytes.Clone(data[8:])
	n := len(out) / 8
	var b [16]byte
	copy(b[:8], data)
	for t := 6 * n; t >= 1; t-- {
		r := out[8*((t-1)%n):][:8]
		copy(b[8:], r)
		binary.BigEndian.PutUint64(b[:8], binary.BigEndian.Uint64(b[:8])^uint64(t))
		block.Decrypt(b[:], b[:])
		copy(r, b[8:])
	}
	if subtle.ConstantTimeCompare(b[:8], kwIV) != 1 {
		cfail("OperationError", "")
	}
	return out
}

// deriveBits derives n bits (-1: as many as there are, if that's a
// number).
func deriveBits(a algParams, k *cryptoKey, n int) []byte {
	switch k.name {
	case "HKDF", "PBKDF2":
		_, h := a.hash()
		if n < 0 {
			cfail("OperationError", "No length was specified for the %s Derive Bits operation.", k.name)
		}
		if k.name == "HKDF" {
			if n%8 != 0 {
				cfail("OperationError", "The length provided for HKDF is not a multiple of 8 bits.")
			}
			if n/8 > 255*h.Size() {
				cfail("OperationError", "The length provided for HKDF is too large.")
			}
			if n == 0 {
				return []byte{}
			}
			out, err := hkdf.Key(h.New, k.secret, a.bytes("salt"), string(a.bytes("info")), n/8)
			badOp(err)
			return out
		}
		if n%8 != 0 {
			cfail("OperationError", "Length for PBKDF2 key derivation must be a multiple of 8 bits.")
		}
		it, _ := a.num("iterations")
		if it <= 0 {
			cfail("OperationError", "PBKDF2 requires iterations > 0")
		}
		if n == 0 {
			return []byte{}
		}
		out, err := pbkdf2.Key(h.New, string(k.secret), a.bytes("salt"), it, n/8)
		badOp(err)
		return out
	}
	// Diffie-Hellman
	pk, _ := a["public"].(*cryptoKey)
	what := "EC"
	if k.name == "X25519" {
		what = k.name
	}
	if k.typ != "private" {
		cfail("InvalidAccessError", "The key is not of the expected type")
	}
	if pk == nil || pk.typ != "public" || pk.name != k.name {
		cfail("InvalidAccessError", "The public parameter for %s key derivation is not a public %s key", k.name, what)
	}
	if pk.curve != k.curve {
		cfail("InvalidAccessError", "The public parameter for ECDH key derivation is for a different named curve")
	}
	priv, pub := k.xKey, pk.xPub
	if k.ecKey != nil {
		var err error
		priv, err = k.ecKey.ECDH()
		badOp(err)
		pub, err = pk.ecPub.ECDH()
		badOp(err)
	}
	size := len(pub.Bytes())
	if k.ecKey != nil {
		size = (size - 1) / 2
	}
	if n > size*8 {
		if k.ecKey != nil {
			cfail("OperationError", "Length specified for ECDH key derivation is too large. Maximum allowed is %d bits", size*8)
		}
		cfail("OperationError", "The length provided for X25519 is too large.")
	}
	shared, err := priv.ECDH(pub)
	badOp(err)
	if n >= 0 {
		shared = maskBits(shared[:(n+7)/8], n)
	}
	return shared
}

// scriptCrypto is SubtleCrypto and CryptoKey, over host.subtle.
//
//go:embed zscript_crypto.js
var scriptCrypto string
