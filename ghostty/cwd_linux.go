//go:build ghostty

package ghostty

import (
	"fmt"
	"os"
)

// processCwd is process pid's working directory, from /proc; "" if it
// can't be read.
func processCwd(pid int) string {
	dir, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	if err != nil {
		return ""
	}
	return dir
}
