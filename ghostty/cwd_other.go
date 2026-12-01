//go:build ghostty && !linux && !darwin

package ghostty

// processCwd: no way to read another process's working directory here.
func processCwd(pid int) string { return "" }
