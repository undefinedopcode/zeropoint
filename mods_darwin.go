package zeropoint

// On macOS, Command does what Ctrl does elsewhere: the app's shortcuts,
// copy and paste, select all, Command+click. The window swaps the two for
// everything but terminals, which get the keys as they are (Ctrl+C
// interrupts there; Command+C copies). So an app's Ctrl shortcuts are
// Command shortcuts here with no change, and its labels say ⌘.
const macCommand = true

// appMods are mods as the app's shortcuts and controls take them.
func appMods(m Mods) Mods {
	return m&^(ModCtrl|ModSuper) | swapBit(m, ModCtrl, ModSuper) | swapBit(m, ModSuper, ModCtrl)
}

func swapBit(m, from, to Mods) Mods {
	if m&from != 0 {
		return to
	}
	return 0
}
