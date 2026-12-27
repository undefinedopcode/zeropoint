package battery

import (
	"context"
	"os/exec"
	"time"
)

// Read is the battery's state now.
func Read() Status {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
	if err != nil {
		return None
	}
	return fromPmset(string(out))
}
