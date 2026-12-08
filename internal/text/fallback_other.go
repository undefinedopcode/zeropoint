//go:build !darwin

package text

// systemFallbacks: none needed; fontscan's stand-ins for sans-serif
// (fontconfig's) already name the symbol fonts (see fallback_darwin.go).
var systemFallbacks []string

// systemFamilies are fams as asked for: only macOS's sans-serif differs.
func (s *System) systemFamilies(fams []string) []string { return fams }
