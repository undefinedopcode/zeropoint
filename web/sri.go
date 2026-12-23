package web

import (
	"cmp"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Subresource Integrity: what an integrity attribute (or fetch's option)
// says a resource's digest is, held to.

var errIntegrity = errors.New("Failed to find a valid digest in the 'integrity' attribute. The resource has been blocked.")

// sriHashes are the digests integrity metadata gives of the strongest
// algorithm in it, by name ("": it asks for nothing).
func sriHashes(meta string) (alg string, digests []string) {
	for _, m := range strings.Fields(meta) {
		m, _, _ = strings.Cut(m, "?")
		a, d, ok := strings.Cut(m, "-")
		a = strings.ToLower(a)
		if !ok || !base64ish(d) || a != "sha256" && a != "sha384" && a != "sha512" {
			continue
		}
		// (their names sort by strength)
		switch cmp.Compare(a, alg) {
		case 1:
			alg, digests = a, []string{d}
		case 0:
			digests = append(digests, d)
		}
	}
	return
}

// base64ish says whether d is written as a digest is: base64, or
// base64url. (Metadata that isn't is ignored, not failed.)
func base64ish(d string) bool {
	n := strings.TrimRight(d, "=")
	return n != "" && len(d)-len(n) <= 2 && strings.Trim(n, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/-_") == ""
}

// sriOK says whether body is what integrity metadata meta says.
func sriOK(meta string, body []byte) bool {
	alg, ds := sriHashes(meta)
	if alg == "" {
		return true
	}
	var sum []byte
	switch alg {
	case "sha256":
		h := sha256.Sum256(body)
		sum = h[:]
	case "sha384":
		h := sha512.Sum384(body)
		sum = h[:]
	default:
		h := sha512.Sum512(body)
		sum = h[:]
	}
	for _, d := range ds {
		// (base64, or base64url, padded or not)
		d = strings.TrimRight(strings.NewReplacer("-", "+", "_", "/").Replace(d), "=")
		if d == base64.RawStdEncoding.EncodeToString(sum) {
			return true
		}
	}
	return false
}

// sheetIntact says whether link n's sheet, src from u, is what its
// integrity says. Another origin's is only told if the link asks for it
// by CORS.
func sheetIntact(n *dom.Node, self, u *url.URL, src string) bool {
	meta := n.Attr("integrity")
	if alg, _ := sriHashes(meta); alg == "" {
		return true
	}
	if !n.HasAttr("crossorigin") && u != nil && u.Scheme != "data" && u.Scheme != "blob" && (self == nil || !sameOrigin(u, self)) {
		return false
	}
	return sriOK(meta, []byte(src))
}
