package wurl

import (
	"strings"
	"testing"
	"time"
)

// A long opaque path (a data: URL's) and fragment are parsed in linear
// time: a few megabytes don't take seconds.
func TestLongOpaquePath(t *testing.T) {
	body := strings.Repeat("eyJhIjoxfQ==", 300000) // 3.6 MB
	start := time.Now()
	u, err := Parse("data:application/json;base64,"+body+"#"+strings.Repeat("x ", 100000), nil)
	if err != nil {
		t.Fatal(err)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Errorf("took %v", el)
	}
	if u.Path[0] != "application/json;base64,"+body || len(u.Fragment) != 100000*4-3 { // (the trailing space is trimmed)
		t.Errorf("path %d bytes, fragment %d", len(u.Path[0]), len(u.Fragment))
	}
}
