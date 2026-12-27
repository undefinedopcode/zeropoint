// Package battery reads the system's battery: what it's charged to, and
// how long till it's full or empty.
package battery

import (
	"strconv"
	"strings"
	"time"
)

// Status is the batteries' state, taken together. ToFull and ToEmpty are
// negative where it isn't known (or isn't happening).
type Status struct {
	Charging        bool    // it's on mains power
	Level           float64 // 0 to 1
	ToFull, ToEmpty time.Duration
}

// None is a machine with no battery (or one that can't be read): always
// on mains, and full.
var None = Status{Charging: true, Level: 1, ToFull: 0, ToEmpty: -1}

// supply is one power supply, as Linux's /sys/class/power_supply has it.
type supply map[string]string

func parseSupply(uevent string) supply {
	s := supply{}
	for l := range strings.Lines(uevent) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			s[strings.TrimPrefix(k, "POWER_SUPPLY_")] = strings.TrimSpace(v)
		}
	}
	return s
}

func (s supply) num(k string) float64 {
	v, _ := strconv.ParseFloat(s[k], 64)
	return max(v, -v) // (some say a current that leaves it is negative)
}

// fromSupplies is the state of the machine's batteries among its power
// supplies (a mouse's battery is a device's, not the machine's).
func fromSupplies(all []supply) Status {
	var now, full, rate float64
	var charging, discharging, atAll bool
	for _, s := range all {
		if s["TYPE"] != "Battery" || s["SCOPE"] == "Device" || s["PRESENT"] == "0" {
			continue
		}
		n, f, r := s.num("ENERGY_NOW"), s.num("ENERGY_FULL"), s.num("POWER_NOW")
		if f == 0 {
			// (charge, in place of energy: as good, times its voltage)
			v := s.num("VOLTAGE_NOW") / 1e6
			if v == 0 {
				v = 1
			}
			n, f, r = s.num("CHARGE_NOW")*v, s.num("CHARGE_FULL")*v, s.num("CURRENT_NOW")*v
		}
		if f == 0 {
			if s["CAPACITY"] == "" {
				continue
			}
			n, f, r = s.num("CAPACITY"), 100, 0
		}
		atAll = true
		now, full, rate = now+n, full+f, rate+r
		charging = charging || s["STATUS"] == "Charging"
		discharging = discharging || s["STATUS"] == "Discharging"
	}
	if !atAll || full <= 0 {
		return None
	}
	st := Status{Charging: charging || !discharging, Level: min(1, now/full), ToFull: -1, ToEmpty: -1}
	left := func(of float64) time.Duration {
		if rate <= 0 {
			return -1
		}
		if h := of / rate; h < 1000 {
			return time.Duration(h * float64(time.Hour))
		}
		return -1
	}
	switch {
	case !st.Charging:
		st.ToEmpty = left(now)
	case st.Level >= 0.995:
		st.ToFull = 0
	case charging:
		st.ToFull = left(full - now)
	}
	return st
}

// fromPmset reads what macOS's pmset -g batt says.
func fromPmset(out string) Status {
	for l := range strings.Lines(out) {
		_, l, ok := strings.Cut(l, "\t")
		if !ok || !strings.Contains(l, "%") {
			continue
		}
		f := strings.Split(l, ";")
		pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(f[0]), "%"), 64)
		if err != nil || len(f) < 2 {
			continue
		}
		state := strings.TrimSpace(f[1])
		st := Status{Charging: state != "discharging", Level: min(1, pct/100), ToFull: -1, ToEmpty: -1}
		left := time.Duration(-1)
		if len(f) > 2 {
			t, _, _ := strings.Cut(strings.TrimSpace(f[2]), " ")
			if h, m, ok := strings.Cut(t, ":"); ok {
				hh, e1 := strconv.Atoi(h)
				mm, e2 := strconv.Atoi(m)
				if e1 == nil && e2 == nil {
					left = time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute
				}
			}
		}
		switch {
		case !st.Charging:
			if left > 0 { // (0:00 while it isn't known)
				st.ToEmpty = left
			}
		case state == "charged" || st.Level >= 1:
			st.ToFull = 0
		case left > 0:
			st.ToFull = left
		}
		return st
	}
	return None
}
