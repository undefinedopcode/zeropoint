//go:build ignore

// gen writes data.go from what Chrome and Mozilla publish: run it (go
// generate, in this directory) to bring the list up to date.
package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"go/format"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	chromium = "https://raw.githubusercontent.com/chromium/chromium/main/net/"
	mozilla  = "https://raw.githubusercontent.com/mozilla-firefox/firefox/main/security/nss/lib/ckfw/builtins/certdata.txt"
	// Firefox's old repository, no longer changed: roots removed since.
	mozillaOld = "https://raw.githubusercontent.com/mozilla/gecko-dev/master/security/nss/lib/ckfw/builtins/certdata.txt"
)

// removed are roots taken out of Chrome's and Mozilla's stores because
// they can't be trusted, rather than as unused: by their certificate's
// SHA-256.
var removed = map[string]string{
	// Eight intermediates' private keys could be guessed (October 2026):
	// https://blog.google/security/protecting-chrome-and-android-users-from-compromised-emudhra-intermediate-ca-certificates/
	"86a1ecba089c4a8d3bbe2734c612ba341d813e043cf9e8a862cd5c57a36bbe6b": "emSign ECC Root CA - G3",
}

func get(u string) []byte {
	r, err := http.Get(u)
	if err != nil {
		log.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil || r.StatusCode != 200 {
		log.Fatal(u, ": ", r.Status, " ", err)
	}
	return b
}

type root struct {
	name  string
	after int64 // (0: none of its certificates; trusted: all)
}

var roots = map[[32]byte]root{}

// trusted is for a root of Chrome's with no such date.
const trusted = 1<<63 - 1

// add notes a root distrusted for certificates made after a time (the
// earlier, if two say).
func add(c *x509.Certificate, after int64) {
	name := c.Subject.CommonName
	if name == "" {
		name = strings.Join(append(c.Subject.Organization, c.Subject.OrganizationalUnit...), " ")
	}
	k := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	if old, ok := roots[k]; !ok || after < old.after {
		roots[k] = root{name, after}
	}
}

// octal is certdata.txt's MULTILINE_OCTAL.
func octal(s string) []byte {
	var out []byte
	for _, m := range regexp.MustCompile(`\\([0-7]{3})`).FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseUint(m[1], 8, 8)
		out = append(out, byte(n))
	}
	return out
}

// nss calls f with each certificate of a certdata.txt, and its
// CKA_NSS_SERVER_DISTRUST_AFTER ("" if it has none).
func nss(b []byte, f func(c *x509.Certificate, after string)) {
	n := 0
	value := regexp.MustCompile(`(?s)CKA_VALUE MULTILINE_OCTAL\n(.*?)END`)
	distrust := regexp.MustCompile(`(?s)CKA_NSS_SERVER_DISTRUST_AFTER MULTILINE_OCTAL\n(.*?)END`)
	for _, part := range strings.Split(string(b), "CKA_CLASS CK_OBJECT_CLASS CKO_CERTIFICATE")[1:] {
		m := value.FindStringSubmatch(part)
		if m == nil {
			continue
		}
		c, err := x509.ParseCertificate(octal(m[1]))
		if err != nil {
			continue // (one or two with odd serial numbers)
		}
		n++
		after := ""
		if m := distrust.FindStringSubmatch(part); m != nil {
			after = string(octal(m[1]))
		}
		f(c, after)
	}
	if n < 100 {
		log.Fatal("certdata.txt: only ", n, " certificates read")
	}
}

func main() {
	// Keys Chrome blocks.
	inc := string(get(chromium + "cert/cert_verify_proc_blocklist.inc"))
	_, inc, ok := strings.Cut(inc, "kSPKIBlockList[][")
	inc, _, ok2 := strings.Cut(inc, "\n};")
	if !ok || !ok2 {
		log.Fatal("the blocklist isn't as it was")
	}
	var keys []string
	for _, m := range regexp.MustCompile(`(?s)\{((?:\s*0x[0-9a-f]{2},?){32})\s*\}`).FindAllStringSubmatch(inc, -1) {
		keys = append(keys, strings.Join(regexp.MustCompile(`0x([0-9a-f]{2})`).FindAllString(m[1], -1), ""))
	}
	for i := range keys {
		keys[i] = strings.ReplaceAll(keys[i], "0x", "")
	}
	if len(keys) < 100 || len(keys) != strings.Count(inc, "{0x") {
		log.Fatal("blocklist: ", len(keys), " keys read")
	}
	sort.Strings(keys)

	// Chrome's roots, some distrusted from a date.
	certs := map[string]*x509.Certificate{}
	for b := get(chromium + "data/ssl/chrome_root_store/root_store.certs"); ; {
		var p *pem.Block
		if p, b = pem.Decode(b); p == nil {
			break
		}
		if c, err := x509.ParseCertificate(p.Bytes); err == nil {
			h := sha256.Sum256(c.Raw)
			certs[hex.EncodeToString(h[:])] = c
		}
	}
	store := string(get(chromium + "data/ssl/chrome_root_store/root_store.textproto"))
	n := 0
	for _, e := range regexp.MustCompile(`(?ms)^trust_anchors \{\n(.*?)^\}`).FindAllStringSubmatch(store, -1) {
		s := regexp.MustCompile(`sct_not_after_sec: (\d+)`).FindAllStringSubmatch(e[1], -1)
		c := certs[regexp.MustCompile(`sha256_hex: "([0-9a-f]+)"`).FindStringSubmatch(e[1])[1]]
		if c == nil {
			log.Fatal("no certificate for ", e[1])
		}
		if s == nil {
			add(c, trusted)
			continue
		}
		for _, m := range s {
			after, _ := strconv.ParseInt(m[1], 10, 64)
			add(c, after)
		}
		n++
	}
	if n != strings.Count(store, "sct_not_after_sec") {
		log.Fatal("root_store.textproto isn't as it was")
	}

	// And Mozilla.
	nss(get(mozilla), func(c *x509.Certificate, after string) {
		if after == "" {
			return
		}
		t, err := time.Parse("060102150405Z", after)
		if err != nil {
			log.Fatal(err)
		}
		add(c, t.Unix())
	})
	found := 0
	nss(get(mozillaOld), func(c *x509.Certificate, _ string) {
		h := sha256.Sum256(c.Raw)
		if removed[hex.EncodeToString(h[:])] != "" {
			add(c, 0)
			found++
		}
	})
	if found != len(removed) {
		log.Fatal("roots removed: ", found, " found")
	}

	var out bytes.Buffer
	fmt.Fprintf(&out, "// Code generated by gen.go on %s; DO NOT EDIT.\n\npackage distrust\n\n", time.Now().UTC().Format(time.DateOnly))
	fmt.Fprint(&out, "// blocked are the SHA-256s of the public keys Chrome blocks\n// (net/data/ssl/blocklist says why, for each).\nvar blocked = keys(`\n")
	for _, k := range keys {
		fmt.Fprintln(&out, k)
	}
	fmt.Fprint(&out, "`)\n\n// roots are Chrome's, and others distrusted, by their public keys'\n// SHA-256s: when certificates made after aren't trusted (0: none are;\n// trusted: all are).\nvar roots = map[string]int64{\n")
	var ks [][32]byte
	for k := range roots {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return bytes.Compare(ks[i][:], ks[j][:]) < 0 })
	distrusted := 0
	for _, k := range ks {
		r := roots[k]
		when := "none"
		if r.after == trusted {
			fmt.Fprintf(&out, "\t%q: trusted, // %s\n", hex.EncodeToString(k[:]), r.name)
			continue
		}
		distrusted++
		if r.after != 0 {
			when = time.Unix(r.after, 0).UTC().Format(time.DateOnly)
		}
		fmt.Fprintf(&out, "\t%q: %d, // %s: %s\n", hex.EncodeToString(k[:]), r.after, r.name, when)
	}
	fmt.Fprint(&out, "}\n")
	src, err := format.Source(out.Bytes())
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("data.go", src, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println(len(keys), "keys blocked,", distrusted, "of", len(roots), "roots distrusted")
}
