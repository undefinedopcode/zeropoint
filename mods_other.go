//go:build !darwin

package zeropoint

// macCommand: Command takes Ctrl's place (macOS only; see mods_darwin.go).
const macCommand = false

// appMods are mods as the app's shortcuts and controls take them: as
// they are, here.
func appMods(m Mods) Mods { return m }
