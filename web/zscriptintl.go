package web

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/grafana/sobek"
)

//go:embed zscript_intl.js
var scriptIntl string

// setupIntl gives scripts Intl (sobek has none): en-US formatting in JS,
// over __tz, which gives a time's fields in a zone ("": the system's) from
// Go's zone database.
func (e *scriptEnv) setupIntl() {
	vm := e.vm
	vm.Set("__tz", func(ms float64, zone string) sobek.Value {
		loc, name := time.Local, localZone()
		if zone != "" {
			l, err := loadZone(zone)
			if err != nil {
				return sobek.Null()
			}
			loc, name = l, l.String()
		}
		t := time.UnixMilli(int64(ms)).In(loc)
		abbr, off := t.Zone()
		return vm.ToValue([]any{t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), int(t.Weekday()), abbr, name, off / 60})
	})
	e.run("intl", scriptIntl)
}

// loadZone is a time zone by IANA name (UTC's aliases too), case as given
// or canonical.
func loadZone(z string) (*time.Location, error) {
	switch strings.ToUpper(z) {
	case "UTC", "ETC/UTC", "GMT", "ETC/GMT", "Z":
		return time.UTC, nil
	}
	return time.LoadLocation(z)
}

var localZoneOnce = sync.OnceValue(func() string {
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

// localZone is the system's time zone's IANA name.
func localZone() string { return localZoneOnce() }
