package battery

import (
	"os"
	"path/filepath"
)

// Read is the battery's state now.
func Read() Status { return readDir("/sys/class/power_supply") }

func readDir(dir string) Status {
	files, _ := filepath.Glob(filepath.Join(dir, "*", "uevent"))
	var all []supply
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			all = append(all, parseSupply(string(b)))
		}
	}
	return fromSupplies(all)
}
