package web

import (
	"os"
	"testing"
)

// TestMain fixes the user's language (DefaultLanguages reads the
// environment): tests format as en-US whatever the machine's locale.
func TestMain(m *testing.M) {
	os.Setenv("LANG", "en_US.UTF-8")
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANGUAGE"} {
		os.Unsetenv(k)
	}
	os.Exit(m.Run())
}
