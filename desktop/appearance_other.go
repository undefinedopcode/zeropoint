//go:build !darwin

package desktop

// nativeAppearance and watchNative are the system's own, where it has no
// settings portal: none here (ok false).
func nativeAppearance() (Appearance, bool, error)        { return Appearance{}, false, nil }
func watchNative(func(Appearance)) (func(), bool, error) { return nil, false, nil }
