package web

import (
	_ "embed"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

// intlZones is the time zones Chrome knows, a line each: the name it
// gives the zone, + (Intl.supportedValuesOf lists it) or - and the
// countries it is in, and its other names.
//
//go:embed intldata/zones.txt
var intlZones string

type zoneTable struct {
	names   map[string]string   // any name in lower case → the zone's
	also    map[string][]string // the zone's → its other names
	listed  []string
	regions map[string][]string
}

var zoneNames = sync.OnceValue(func() *zoneTable {
	t := &zoneTable{names: map[string]string{}, also: map[string][]string{}, regions: map[string][]string{}}
	for _, line := range strings.Split(strings.TrimSpace(intlZones), "\n") {
		f := strings.Fields(line)
		for _, n := range append(f[2:], f[0]) {
			t.names[strings.ToLower(n)] = f[0]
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

var offsetZoneRE = regexp.MustCompile(`^([+-])(\d\d):(\d\d)$`)

// loadZone is a time zone by name, in any case, or offset (+05:30), and
// the name Chrome gives it.
func loadZone(z string) (*time.Location, string, error) {
	if m := offsetZoneRE.FindStringSubmatch(z); m != nil {
		off := int(m[2][0]-'0')*36000 + int(m[2][1]-'0')*3600 + int(m[3][0]-'0')*600 + int(m[3][1]-'0')*60
		if m[1] == "-" {
			off = -off
		}
		return time.FixedZone(z, off), z, nil
	}
	t := zoneNames()
	name := t.names[strings.ToLower(z)]
	switch name {
	case "":
		return nil, "", errors.New("unknown time zone " + z)
	case "UTC", "GMT", "Etc/UTC", "Etc/GMT":
		return time.UTC, "UTC", nil
	}
	l, err := time.LoadLocation(name)
	for _, n := range t.also[name] {
		if err == nil {
			break
		}
		// (a system may have a zone by its newer name only)
		l, err = time.LoadLocation(n)
	}
	return l, name, err
}

// zonesOf is the zones of a country, or with "" those Intl lists.
func zonesOf(region string) []string {
	if region == "" {
		return zoneNames().listed
	}
	return append([]string{}, zoneNames().regions[region]...)
}
