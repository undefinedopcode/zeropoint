package web

import "testing"

func TestIntegrityMetadata(t *testing.T) {
	const good = "sha256-ungWv48Bz+pBQUDeXa4iI7ADYaOWF3qctBD/YfIAFa0=" // of "abc"
	for _, c := range []struct {
		meta string
		ok   bool
	}{
		{"", true}, {good, true}, {"sha256-ungWv48Bz-pBQUDeXa4iI7ADYaOWF3qctBD_YfIAFa0", true}, {good + "?opt", true},
		{"sha256-AAAA", false}, {"sha256-AAAA====", false}, {"sha256-AAAA " + good, true}, {good + " sha512-AAAA", false},
		{"sha256-...", true}, {"sha256-", true}, {"sha256", true}, {"-", true}, {"?-=", true}, {"md5-AAAA", true},
		{"sha256-a b", false}, {good + " sha512-...", true},
	} {
		if got := sriOK(c.meta, []byte("abc")); got != c.ok {
			t.Errorf("%q: %v", c.meta, got)
		}
	}
}
