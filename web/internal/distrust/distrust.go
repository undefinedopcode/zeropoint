// Package distrust is the certificate authorities browsers don't trust,
// though a system's list of roots may: those whose keys leaked or could
// be guessed, or that signed what they shouldn't have, as Chrome and
// Mozilla publish them (data.go, by gen.go). It's by public key, so a
// root the user added themselves is as trusted as ever.
package distrust

//go:generate go run gen.go

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"
)

// Error is a certificate refused for an authority in its chain.
type Error struct {
	Name  string    // the authority's (or the certificate's own)
	After time.Time // certificates made after this are refused (zero: all)
}

func (e *Error) Error() string {
	if e.After.IsZero() {
		return fmt.Sprintf("x509: certificate signed by an authority browsers have blocked: %q", e.Name)
	}
	return fmt.Sprintf("x509: certificate signed by an authority browsers don't trust for certificates made after %s: %q", e.After.Format(time.DateOnly), e.Name)
}

// trusted is the time of a root of Chrome's that's trusted whenever.
const trusted = math.MaxInt64

// Check is nil if chain (a certificate, those above it, and its root) is
// one a browser trusts, given that the system does.
//
// Chrome goes by when a certificate was logged (its earliest SCT), and
// Mozilla, as here, by when it says it's valid from.
//
// A root being retired often vouches for the one that takes its place,
// for systems that don't have that yet: a chain through a root Chrome
// has is as good as one that ends there.
func Check(chain []*x509.Certificate) error {
	if len(chain) == 0 {
		return nil
	}
	made, good := chain[0].NotBefore.Unix(), false
	var late *Error
	for i, c := range chain {
		h := sha256.Sum256(c.RawSubjectPublicKeyInfo)
		after, known := roots[hex.EncodeToString(h[:])]
		switch {
		case blocked[h] || known && after == 0:
			return &Error{Name: name(c)}
		case i == 0 || !known:
		case made <= after:
			good = true
		case i == len(chain)-1:
			late = &Error{Name: name(c), After: time.Unix(after, 0).UTC()}
		}
	}
	if late != nil && !good {
		return late
	}
	return nil
}

func name(c *x509.Certificate) string {
	if c.Subject.CommonName != "" {
		return c.Subject.CommonName
	}
	return c.Subject.String()
}

// keys are the hashes in s, one a line.
func keys(s string) map[[32]byte]bool {
	m := map[[32]byte]bool{}
	for _, l := range strings.Fields(s) {
		var k [32]byte
		if n, err := hex.Decode(k[:], []byte(l)); n != 32 || err != nil {
			panic("distrust: " + l)
		}
		m[k] = true
	}
	return m
}

// Block adds c's key to those blocked, till the function it gives is
// called (for tests; not while certificates are being checked).
func Block(c *x509.Certificate) func() {
	h := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	blocked[h] = true
	return func() { delete(blocked, h) }
}
