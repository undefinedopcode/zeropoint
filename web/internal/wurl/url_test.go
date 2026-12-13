package wurl

import (
	"encoding/json"
	"os"
	"testing"
)

// The web-platform-tests' URL data (testdata/README.md): every case
// parses (or fails) as the standard says, with each component.
func TestURLTestData(t *testing.T) {
	var cases []json.RawMessage
	load(t, "testdata/urltestdata.json", &cases)
	n, bad := 0, 0
	for _, raw := range cases {
		var c struct {
			Input, Href, Origin, Protocol, Username, Password string
			Host, Hostname, Port, Pathname, Search, Hash      string
			Base                                              *string
			Failure                                           bool
		}
		if json.Unmarshal(raw, &c) != nil {
			continue // a comment
		}
		n++
		var base *URL
		if c.Base != nil {
			b, err := Parse(*c.Base, nil)
			if err != nil {
				if !c.Failure {
					t.Errorf("base %q didn't parse", *c.Base)
					bad++
				}
				continue
			}
			base = b
		}
		u, err := Parse(c.Input, base)
		if c.Failure {
			if err == nil {
				t.Errorf("%q against %v: parsed as %q, want failure", c.Input, c.Base, u.Href())
				bad++
			}
			continue
		}
		if err != nil {
			t.Errorf("%q against %v: failed, want %q", c.Input, deref(c.Base), c.Href)
			bad++
			continue
		}
		got := []string{u.Href(), u.Protocol(), u.Username, u.Password, u.HostPort(), u.Hostname(), u.PortString(), u.Pathname(), u.Search(), u.Hash()}
		want := []string{c.Href, c.Protocol, c.Username, c.Password, c.Host, c.Hostname, c.Port, c.Pathname, c.Search, c.Hash}
		if c.Origin != "" {
			got, want = append(got, u.Origin()), append(want, c.Origin)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%q against %v: got %q, want %q", c.Input, deref(c.Base), got, want)
				bad++
				break
			}
		}
	}
	t.Logf("%d cases, %d wrong", n, bad)
}

func TestSetters(t *testing.T) {
	var all map[string]json.RawMessage
	load(t, "testdata/setters_tests.json", &all)
	for setter, raw := range all {
		if setter == "comment" {
			continue
		}
		var cases []struct {
			Href     string
			NewValue string `json:"new_value"`
			Expected map[string]string
		}
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			u, err := Parse(c.Href, nil)
			if err != nil {
				t.Errorf("%s: %q didn't parse", setter, c.Href)
				continue
			}
			switch setter {
			case "protocol":
				u.SetProtocol(c.NewValue)
			case "username":
				u.SetUsername(c.NewValue)
			case "password":
				u.SetPassword(c.NewValue)
			case "host":
				u.SetHost(c.NewValue)
			case "hostname":
				u.SetHostname(c.NewValue)
			case "port":
				u.SetPort(c.NewValue)
			case "pathname":
				u.SetPathname(c.NewValue)
			case "search":
				u.SetSearch(c.NewValue)
			case "hash":
				u.SetHash(c.NewValue)
			default:
				continue
			}
			get := map[string]string{"href": u.Href(), "protocol": u.Protocol(), "username": u.Username, "password": u.Password,
				"host": u.HostPort(), "hostname": u.Hostname(), "port": u.PortString(), "pathname": u.Pathname(), "search": u.Search(), "hash": u.Hash()}
			for k, v := range c.Expected {
				if get[k] != v {
					t.Errorf("%s = %q on %q: %s %q, want %q", setter, c.NewValue, c.Href, k, get[k], v)
				}
			}
		}
	}
}

func TestToASCII(t *testing.T) {
	var cases []json.RawMessage
	load(t, "testdata/toascii.json", &cases)
	for _, raw := range cases {
		var c struct {
			Input  string
			Output *string
		}
		if json.Unmarshal(raw, &c) != nil {
			continue
		}
		u, err := Parse("https://"+c.Input+"/x", nil)
		switch {
		case c.Output == nil && err == nil:
			t.Errorf("%q: host %q, want failure", c.Input, u.Host)
		case c.Output != nil && err != nil:
			t.Errorf("%q: failed, want %q", c.Input, *c.Output)
		case c.Output != nil && u.Host != *c.Output:
			t.Errorf("%q: host %q, want %q", c.Input, u.Host, *c.Output)
		}
	}
}

func load(t *testing.T, name string, v any) {
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func deref(s *string) string {
	if s == nil {
		return "(none)"
	}
	return *s
}
