// Package zones is the time zones scripts know: their names, as Chrome
// has them (Intl's, Temporal's, Date's), over Go's zone database.
package zones

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// zonesTxt is a line for each zone: the name Chrome gives it, + (it's in
// Intl.supportedValuesOf's list) or - and the countries it is in, and
// its other names.
//
//go:embed zones.txt
var zonesTxt string

type table struct {
	cased   map[string]string   // any name in lower case → as it's written
	primary map[string]string   // any name in lower case → the zone's
	also    map[string][]string // the zone's → its other names
	listed  []string
	regions map[string][]string
}

var names = sync.OnceValue(func() *table {
	t := &table{cased: map[string]string{}, primary: map[string]string{}, also: map[string][]string{}, regions: map[string][]string{}}
	for _, line := range strings.Split(strings.TrimSpace(zonesTxt), "\n") {
		f := strings.Fields(line)
		for _, n := range append(f[2:], f[0]) {
			t.primary[Lower(n)] = f[0]
			t.cased[Lower(n)] = n
		}
		t.also[f[0]] = f[2:]
		if f[1][0] == '+' {
			t.listed = append(t.listed, f[0])
		}
		for _, r := range strings.Split(f[1][1:], ",") {
			if r != "" {
				t.regions[r] = append(t.regions[r], f[0])
			}
		}
	}
	return t
})

// Lower is s with its ASCII letters in lower case: names match in those
// only.
func Lower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	}, s)
}

// Name is a zone's name, in any case, as it's written ("": there's no
// such zone), Primary the name Chrome gives that zone.
func Name(n string) string    { return names().cased[Lower(n)] }
func Primary(n string) string { return names().primary[Lower(n)] }

// Listed is the zones Intl lists.
func Listed() []string { return names().listed }

// Of is the zones of a country.
func Of(region string) []string { return append([]string{}, names().regions[region]...) }

// Load is the zone named n, in any case, and the name Chrome gives it.
func Load(n string) (*time.Location, string, error) {
	t := names()
	name := t.primary[Lower(n)]
	switch name {
	case "":
		return nil, "", errors.New("unknown time zone " + n)
	case "UTC":
		return time.UTC, name, nil
	}
	l, err := time.LoadLocation(name)
	for _, a := range t.also[name] {
		if err == nil {
			break
		}
		// (a system may have a zone by its newer name only)
		l, err = time.LoadLocation(a)
	}
	return l, name, err
}

// Local is the system's time zone's IANA name.
var Local = sync.OnceValue(func() string {
	if tz := os.Getenv("TZ"); tz != "" {
		if _, err := time.LoadLocation(strings.TrimPrefix(tz, ":")); err == nil {
			return strings.TrimPrefix(tz, ":")
		}
	}
	if s := time.Local.String(); s != "Local" && s != "" {
		return s
	}
	if p, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, after, ok := strings.Cut(p, "zoneinfo/"); ok {
			return after
		}
	}
	return "UTC"
})
