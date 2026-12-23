package web

import (
	"bytes"
	"crypto/hpke"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func hexBytes(s string) []byte { b, _ := hex.DecodeString(strings.ReplaceAll(s, " ", "")); return b }

func op(t *testing.T, name string, args ...any) any {
	t.Helper()
	v, fail := cryptoOp(name, args)
	if fail != nil {
		t.Fatalf("%s: %s %s", name, fail.name, fail.msg)
	}
	return v
}

func TestAESKW(t *testing.T) { // RFC 3394 4.1, 4.6
	for _, c := range [][3]string{
		{"000102030405060708090A0B0C0D0E0F", "00112233445566778899AABBCCDDEEFF", "1FA68B0A8112B447AEF34BD8FB5A7B829D3E862371D2CFE5"},
		{"000102030405060708090A0B0C0D0E0F101112131415161718191A1B1C1D1E1F", "00112233445566778899AABBCCDDEEFF000102030405060708090A0B0C0D0E0F",
			"28C9F404C4B810F4CBCCB35CFB87F8263F5786E2D80ED326CBC7F0E71A99F43BFB988B9B7A02DD21"},
	} {
		k := op(t, "importKey", "raw", hexBytes(c[0]), map[string]any{"name": "AES-KW"}).(*cryptoKey)
		w := op(t, "wrapKey", nil, k, hexBytes(c[1])).([]byte)
		if !bytes.Equal(w, hexBytes(c[2])) {
			t.Errorf("wrapped %x", w)
		}
		if u := op(t, "unwrapKey", nil, k, w).([]byte); !bytes.Equal(u, hexBytes(c[1])) {
			t.Errorf("unwrapped %x", u)
		}
		w[3] ^= 1
		if _, fail := cryptoOp("unwrapKey", []any{nil, k, w}); fail == nil {
			t.Error("a changed key unwrapped")
		}
	}
}

func TestShortTagsAndCounters(t *testing.T) {
	k := op(t, "importKey", "raw", make([]byte, 16), map[string]any{"name": "AES-GCM"}).(*cryptoKey)
	msg := []byte("a message of more than one block, sealed")
	for _, iv := range []int{1, 12, 32} {
		for _, tag := range []int64{32, 64, 96, 128} {
			a := map[string]any{"name": "AES-GCM", "iv": make([]byte, iv), "tagLength": tag, "additionalData": []byte("x")}
			c := op(t, "encrypt", a, k, msg).([]byte)
			if len(c) != len(msg)+int(tag)/8 {
				t.Fatalf("%d bytes", len(c))
			}
			if p := op(t, "decrypt", a, k, c).([]byte); !bytes.Equal(p, msg) {
				t.Errorf("iv %d, tag %d: %q", iv, tag, p)
			}
			for _, i := range []int{0, len(c) - 1} {
				c[i] ^= 1
				if _, fail := cryptoOp("decrypt", []any{a, k, c}); fail == nil {
					t.Errorf("iv %d, tag %d: byte %d changed, and opened", iv, tag, i)
				}
				c[i] ^= 1
			}
		}
	}
	// A counter of 2 bits at 3: the second block's is 0, the rest kept.
	ck := op(t, "importKey", "raw", make([]byte, 16), map[string]any{"name": "AES-CTR"}).(*cryptoKey)
	ctr := func(last byte, bits int64, n int) []byte {
		c := bytes.Repeat([]byte{0xf0}, 16)
		c[15] = last
		return op(t, "encrypt", map[string]any{"name": "AES-CTR", "counter": c, "length": bits}, ck, make([]byte, n)).([]byte)
	}
	if got, want := ctr(0xf7, 2, 32), append(ctr(0xf7, 128, 16), ctr(0xf4, 128, 16)...); !bytes.Equal(got, want) {
		t.Errorf("wrapped to %x, not %x", got, want)
	}
}

func TestKEMs(t *testing.T) {
	for _, n := range []string{"ML-KEM-768", "ML-KEM-1024", "MLKEM768-X25519"} {
		ks := op(t, "generateKey", map[string]any{"name": n}).([]*cryptoKey)
		r := op(t, "encapsulate", nil, ks[0]).([][]byte)
		if got := op(t, "decapsulate", nil, ks[1], r[1]).([]byte); !bytes.Equal(got, r[0]) || len(got) != 32 {
			t.Errorf("%s: %x, not %x", n, got, r[0])
		}
	}
	// The hybrid's public key, as Go's hpke makes it of the same seed.
	seed := bytes.Repeat([]byte{7}, 32)
	hk, err := hpke.MLKEM768X25519().NewPrivateKey(seed)
	if err != nil {
		t.Fatal(err)
	}
	if k := seeded("MLKEM768-X25519", seed); !bytes.Equal(k.kemPub, hk.PublicKey().Bytes()) {
		t.Errorf("public key %x", k.kemPub[:16])
	}
}

// Signatures with a salt of no bytes, which Go's package has no way to
// ask for: its own verifying takes them, and ours takes only them.
func TestPSSNoSalt(t *testing.T) {
	for _, e := range [][]byte{{1, 0, 1}, {3}} {
		gen := map[string]any{"name": "RSA-PSS", "hash": "SHA-256", "modulusLength": int64(1024), "publicExponent": e}
		ks := op(t, "generateKey", gen).([]*cryptoKey)
		none, some := map[string]any{"name": "RSA-PSS", "saltLength": int64(0)}, map[string]any{"name": "RSA-PSS", "saltLength": int64(20)}
		msg := []byte("m")
		sum := sha256.Sum256(msg)
		bare, salted := op(t, "sign", none, ks[1], msg).([]byte), op(t, "sign", some, ks[1], msg).([]byte)
		if err := rsa.VerifyPSS(ks[0].rsaPub, 5, sum[:], bare, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthAuto}); err != nil {
			t.Error("Go says", err)
		}
		if !verify(none, ks[0], bare, msg) || verify(none, ks[0], salted, msg) || verify(some, ks[0], bare, msg) || !verify(some, ks[0], salted, msg) {
			t.Errorf("exponent %v: verified wrongly", e)
		}
	}
}

// A page's use of it: errors as Chrome words them, keys cloned, and
// nothing of it where the page isn't secure.
func TestSubtleCrypto(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	eval(t, z, `var out = {}, s = crypto.subtle, u = n => new Uint8Array(n);
const why = p => p.then(() => "ok", e => e.name + ": " + e.message);
(async () => {
  out.usage = await why(s.generateKey({ name: "AES-GCM", length: 128 }, true, ["sign"]));
  out.short = await why(s.importKey("raw", u(5), "AES-GCM", true, ["encrypt"]));
  const kw = await s.importKey("raw", u(16), "AES-KW", false, ["wrapKey", "unwrapKey"]), g = await s.generateKey({ name: "AES-GCM", length: 256 }, true, ["encrypt"]);
  const g2 = await s.unwrapKey("raw", await s.wrapKey("raw", g, kw, "AES-KW"), kw, "AES-KW", "AES-GCM", false, ["encrypt"]);
  out.wrap = g2.algorithm.length + " " + g2.extractable;
  const x = await s.generateKey("X25519", false, ["deriveBits"]), y = await s.generateKey("X25519", false, ["deriveBits"]);
  const a = await s.deriveBits({ name: "X25519", public: x.publicKey }, y.privateKey, 256), b = await s.deriveBits({ name: "X25519", public: y.publicKey }, x.privateKey, 256);
  out.x = u(a).length + " " + (new Uint8Array(a).join() === new Uint8Array(b).join()) + " " + y.privateKey.extractable;
  const q = await s.generateKey("ML-DSA-44", false, ["sign", "verify"]);
  out.q = await s.verify("ML-DSA-44", q.publicKey, await s.sign("ML-DSA-44", q.privateKey, u(3)), u(3));
  out.can = [SubtleCrypto.supports("digest", "SHA3-256"), SubtleCrypto.supports("encrypt", { name: "AES-CBC", iv: u(16) })].join();
  out.done = true;
})().catch(e => { out.fail = String(e); }); 0`)
	got := ""
	for range 50 {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		if got = eval(t, z, `JSON.stringify(out)`); strings.Contains(got, `"done"`) || strings.Contains(got, `"fail"`) {
			break
		}
	}
	for _, w := range []string{`"usage":"SyntaxError: Cannot create a key using the specified key usages."`, `"short":"DataError: AES key data must be 128 or 256 bits"`,
		`"wrap":"256 false"`, `"x":"32 true false"`, `"q":true`, `"can":"false,true"`} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s in %s", w, got)
		}
	}
	z = scripted(t, onePage(`<!doctype html><body>`), "http://e.com/")
	if got := eval(t, z, `[typeof crypto.subtle, typeof SubtleCrypto, typeof CryptoKey, "randomUUID" in crypto, typeof crypto.getRandomValues].join()`); got != "undefined,undefined,undefined,false,function" {
		t.Errorf("over http: %s", got)
	}
}
