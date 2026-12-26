package web

import (
	"regexp"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js/zones"
)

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
	return zones.Load(z)
}

// zonesOf is the zones of a country, or with "" those Intl lists.
func zonesOf(region string) []string {
	if region == "" {
		return zones.Listed()
	}
	return zones.Of(region)
}
