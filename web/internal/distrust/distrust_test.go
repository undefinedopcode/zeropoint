package distrust

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	limit := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	cert := func(key string, from time.Time) *x509.Certificate {
		c := &x509.Certificate{RawSubjectPublicKeyInfo: []byte(key), NotBefore: from}
		c.Subject.CommonName = key
		return c
	}
	hash := func(key string) string { h := sha256.Sum256([]byte(key)); return hex.EncodeToString(h[:]) }
	blocked[sha256.Sum256([]byte("leaked"))] = true
	for k, v := range map[string]int64{"removed": 0, "retiring": limit.Unix(), "new": trusted} {
		roots[hash(k)] = v
		defer delete(roots, hash(k))
	}
	defer delete(blocked, sha256.Sum256([]byte("leaked")))
	old, late := limit.Add(-time.Hour), limit.Add(time.Hour)
	for _, c := range []struct {
		made  time.Time
		chain []string
		bad   string
	}{
		{late, []string{"mid", "the user's own"}, ""},
		{late, []string{"mid", "new"}, ""},
		{old, []string{"leaked", "new"}, "leaked"},
		{old, []string{"leaked", "the user's own"}, "leaked"},
		{old, []string{"mid", "removed"}, "removed"},
		{old, []string{"mid", "removed", "new"}, "removed"},
		{old, []string{"mid", "retiring"}, ""},
		{late, []string{"mid", "retiring"}, "retiring"},
		{late, []string{"mid", "new", "retiring"}, ""}, // (cross-signed)
		{late, []string{"mid", "retiring", "the user's own"}, ""},
	} {
		chain := []*x509.Certificate{cert("site", c.made)}
		for _, k := range c.chain {
			chain = append(chain, cert(k, old))
		}
		err := Check(chain)
		var e *Error
		if c.bad == "" && err != nil || c.bad != "" && (!errors.As(err, &e) || e.Name != c.bad) {
			t.Errorf("%v, late %v: %v, want %q", c.chain, c.made == late, err, c.bad)
		}
	}
	if len(blocked) < 100 || len(roots) < 90 {
		t.Errorf("%d keys, %d roots", len(blocked), len(roots))
	}
}
