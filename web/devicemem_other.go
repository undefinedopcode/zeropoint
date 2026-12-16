//go:build !linux && !darwin

package web

// totalMemory is the machine's memory in bytes (0: it can't be told).
func totalMemory() uint64 { return 0 }
