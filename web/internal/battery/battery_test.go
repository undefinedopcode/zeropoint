package battery

import (
	"testing"
	"time"
)

func TestSupplies(t *testing.T) {
	mains := "POWER_SUPPLY_NAME=AC\nPOWER_SUPPLY_TYPE=Mains\nPOWER_SUPPLY_ONLINE=1\n"
	bat := func(status, now, rate string) string {
		return "POWER_SUPPLY_TYPE=Battery\nPOWER_SUPPLY_PRESENT=1\nPOWER_SUPPLY_STATUS=" + status + "\nPOWER_SUPPLY_ENERGY_FULL=40000000\nPOWER_SUPPLY_ENERGY_NOW=" + now + "\nPOWER_SUPPLY_POWER_NOW=" + rate + "\n"
	}
	for _, c := range []struct {
		what string
		in   []string
		want Status
	}{
		{"none", []string{mains}, None},
		{"draining", []string{mains, bat("Discharging", "20000000", "10000000")}, Status{false, 0.5, -1, 2 * time.Hour}},
		{"charging", []string{bat("Charging", "30000000", "20000000")}, Status{true, 0.75, 30 * time.Minute, -1}},
		{"held where it is", []string{bat("Not charging", "32000000", "0")}, Status{true, 0.8, -1, -1}},
		{"full", []string{bat("Full", "40000000", "0")}, Status{true, 1, 0, -1}},
		{"two", []string{bat("Discharging", "20000000", "10000000"), bat("Not charging", "40000000", "0")}, Status{false, 0.75, -1, 6 * time.Hour}},
		{"a mouse's", []string{"POWER_SUPPLY_TYPE=Battery\nPOWER_SUPPLY_SCOPE=Device\nPOWER_SUPPLY_STATUS=Discharging\nPOWER_SUPPLY_CAPACITY=20\n"}, None},
		{"charge and current", []string{"POWER_SUPPLY_TYPE=Battery\nPOWER_SUPPLY_STATUS=Discharging\nPOWER_SUPPLY_CHARGE_FULL=4000000\nPOWER_SUPPLY_CHARGE_NOW=1000000\nPOWER_SUPPLY_CURRENT_NOW=-500000\nPOWER_SUPPLY_VOLTAGE_NOW=12000000\n"}, Status{false, 0.25, -1, 2 * time.Hour}},
	} {
		var all []supply
		for _, s := range c.in {
			all = append(all, parseSupply(s))
		}
		if got := fromSupplies(all); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.what, got, c.want)
		}
	}
}

func TestPmset(t *testing.T) {
	head := "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1234567)\t"
	for in, want := range map[string]Status{
		head + "85%; discharging; 3:42 remaining present: true\n": {false, 0.85, -1, 3*time.Hour + 42*time.Minute},
		head + "40%; discharging; (no estimate) present: true\n":  {false, 0.4, -1, -1},
		head + "60%; charging; 1:05 remaining present: true\n":    {true, 0.6, 65 * time.Minute, -1},
		head + "100%; charged; 0:00 remaining present: true\n":    {true, 1, 0, -1},
		head + "80%; AC attached; not charging present: true\n":   {true, 0.8, -1, -1},
		"Now drawing from 'AC Power'\n":                           None,
	} {
		if got := fromPmset(in); got != want {
			t.Errorf("%q: %+v, want %+v", in, got, want)
		}
	}
}
