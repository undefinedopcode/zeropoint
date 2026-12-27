//go:build !linux && !darwin

package battery

// Read is the battery's state now.
func Read() Status { return None }
