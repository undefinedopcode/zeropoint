package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/text"

// FontFamily is an installed font family: its name, as El.Font takes it,
// and whether it's monospace (its narrow and wide Latin letters alike,
// as a terminal needs).
type FontFamily struct {
	Name string
	Mono bool
}

// FontFamilies are the installed font families, sorted by name, from
// zeropoint's own index of the system's fonts, so the same on every
// platform (no fontconfig needed). It reads a file a family: call it off
// the UI's goroutine.
func FontFamilies() ([]FontFamily, error) {
	fs, err := text.Families()
	if err != nil {
		return nil, err
	}
	out := make([]FontFamily, len(fs))
	for i, f := range fs {
		out[i] = FontFamily{Name: f.Name, Mono: f.Mono}
	}
	return out, nil
}
